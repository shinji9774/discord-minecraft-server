package lifecycle

import (
	"context"
	"fmt"

	"discord-minecraft-server/internal/worldrecord"
)

// NotifyStopped は、停止イベントを分類して 1 回だけ通知し、停止中に戻す。
type NotifyStopped struct {
	d Deps
}

func NewNotifyStopped(d Deps) *NotifyStopped {
	return &NotifyStopped{d: d}
}

// Handle は状態を消してから通知する。同じイベントが再送されても、2 回目は状態が無いので通知しない。
// 状態に TaskARN がまだ記録されていなければ ErrTaskNotRecorded を返す（Lambda の再試行に任せる）。
func (n *NotifyStopped) Handle(ctx context.Context, ev TaskStopped) error {
	current, err := n.d.Store.Load(ctx)
	if err != nil {
		return fmt.Errorf("load state: %w", err)
	}
	if !current.Exists() {
		n.d.Logger.Info("ignored stop event without state", "taskArn", ev.TaskARN)
		return nil
	}
	if current.State.TaskARN == "" {
		return ErrTaskNotRecorded
	}
	if current.State.TaskARN != ev.TaskARN {
		n.d.Logger.Info("ignored stop event of another task", "taskArn", ev.TaskARN, "currentTaskArn", current.State.TaskARN)
		return nil
	}
	rec, found, err := n.d.Records.Find(ctx, ev.TaskARN)
	if err != nil {
		return fmt.Errorf("find run record: %w", err)
	}
	if err := n.d.Store.Delete(ctx, current); err != nil {
		return fmt.Errorf("delete state: %w", err)
	}
	notice := classifyStop(current.State, ev, rec, found)
	if found && rec.Outcome != worldrecord.OutcomeRestoreFailed {
		notice += "\n" + backupLine(rec)
	}
	n.d.Logger.Info("task stopped", "taskArn", ev.TaskARN, "status", current.State.Status, "stopCause", current.State.StopCause,
		"stopCode", ev.StopCode, "stoppedReason", ev.StoppedReason, "started", ev.Started, "notice", notice)
	if err := n.d.Notifier.Notify(ctx, current.State.NotifyChannelID, notice); err != nil {
		n.d.Logger.Error("failed to notify stop", "taskArn", ev.TaskARN, "error", err.Error())
	}
	return nil
}

// classifyStop は設計書の分類表を上から順に当てはめる。
func classifyStop(state State, ev TaskStopped, rec worldrecord.Record, found bool) string {
	spotInterrupted := ev.StopCode == StopCodeSpotInterruption
	switch {
	case found && rec.Outcome == worldrecord.OutcomeRestoreFailed:
		return NoticeRestoreFailed
	case state.StopCause == StopCauseUser:
		return NoticeStopped
	case state.StopCause == StopCauseStartTimeout:
		return NoticeStartTimedOut()
	case spotInterrupted && ev.Started:
		return NoticeInterrupted
	case spotInterrupted:
		return NoticeSpotCapacityUnavailable(ev.StoppedReason)
	case found && rec.EndedBy == worldrecord.EndedByIdle:
		return NoticeIdleStopped
	case state.Status == StatusStarting:
		return NoticeLaunchFailed(ev.StoppedReason)
	default:
		return NoticeUnexpectedStop(ev.StoppedReason)
	}
}
