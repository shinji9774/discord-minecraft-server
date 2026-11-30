package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Action は残留した状態への対処である。
type Action int

const (
	ActionNone        Action = iota // 何もしない
	ActionDiscard                   // 状態を消して停止中として扱う
	ActionExpireStart               // 起動の時間切れと同じ処理をする
)

// Diagnose は、状態とタスクの様子から残留への対処を決める。task が nil ならタスクが見つからない。
// StaleGrace の間は、停止イベントの処理（NotifyStopped）に任せて何もしない。
func Diagnose(state State, task *Task, now time.Time) Action {
	if state.TaskARN == "" {
		if now.Sub(state.AcceptedAt) > StaleGrace {
			return ActionDiscard
		}
		return ActionNone
	}
	if task == nil {
		return ActionDiscard
	}
	if task.Stopped && now.Sub(task.StoppedAt) > StaleGrace {
		return ActionDiscard
	}
	if state.Status == StatusStarting && now.Sub(state.AcceptedAt) > StartTimeout+StaleGrace {
		return ActionExpireStart
	}
	return ActionNone
}

// Reconciler は、Lambda の異常終了などで残った状態を次のコマンドで解消する。
type Reconciler struct {
	d Deps
}

func NewReconciler(d Deps) *Reconciler {
	return &Reconciler{d: d}
}

// Current は状態を読み、残留していれば解消したうえで、いまの状態を返す。
func (r *Reconciler) Current(ctx context.Context) (Snapshot, error) {
	snapshot, err := r.d.Store.Load(ctx)
	if err != nil || !snapshot.Exists() {
		return snapshot, err
	}
	task, err := r.describe(ctx, snapshot.State.TaskARN)
	if err != nil {
		return Snapshot{}, err
	}
	switch Diagnose(snapshot.State, task, r.d.Clock.Now()) {
	case ActionDiscard:
		return r.discard(ctx, snapshot)
	case ActionExpireStart:
		if err := expireStart(ctx, r.d, snapshot); err != nil {
			return Snapshot{}, err
		}
		return r.d.Store.Load(ctx)
	default:
		return snapshot, nil
	}
}

// describe はタスクの様子を返す。TaskARN が未記録、またはタスクが見つからなければ nil。
func (r *Reconciler) describe(ctx context.Context, taskARN string) (*Task, error) {
	if taskARN == "" {
		return nil, nil
	}
	task, err := r.d.Runner.Describe(ctx, taskARN)
	if errors.Is(err, ErrTaskNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("describe task: %w", err)
	}
	return &task, nil
}

func (r *Reconciler) discard(ctx context.Context, stale Snapshot) (Snapshot, error) {
	err := r.d.Store.Delete(ctx, stale)
	if errors.Is(err, ErrStateConflict) {
		return r.d.Store.Load(ctx)
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("discard stale state: %w", err)
	}
	r.d.Logger.Warn("discarded stale state", "status", stale.State.Status, "taskArn", stale.State.TaskARN, "acceptedAt", stale.State.AcceptedAt)
	return StoppedSnapshot(), nil
}
