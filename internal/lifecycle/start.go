package lifecycle

import (
	"context"
	"errors"
	"fmt"
)

// StartServer は、停止中のときだけ起動を 1 つ開始する。
// 不変条件: StateStore.Create に成功した実行だけが TaskRunner.Run を呼ぶ。
type StartServer struct {
	d          Deps
	reconciler *Reconciler
}

func NewStartServer(d Deps) *StartServer {
	return &StartServer{d: d, reconciler: NewReconciler(d)}
}

func (s *StartServer) Execute(ctx context.Context, req Request) (Reply, error) {
	current, err := s.reconciler.Current(ctx)
	if err != nil {
		return Reply{}, err
	}
	if current.Exists() {
		return replyForBusy(current.State), nil
	}
	accepted, err := s.d.Store.Create(ctx, State{Status: StatusStarting, NotifyChannelID: req.ChannelID, AcceptedAt: s.d.Clock.Now()})
	if errors.Is(err, ErrStateConflict) {
		return s.replyForLatest(ctx)
	}
	if err != nil {
		return Reply{}, fmt.Errorf("create state: %w", err)
	}
	if err := s.d.Permits.Prune(ctx); err != nil {
		return s.abandonPrune(ctx, accepted, err)
	}
	s.d.Logger.Info("start accepted", "channelId", req.ChannelID, "userId", req.UserID)
	if err := s.d.Notifier.Notify(ctx, req.ChannelID, NoticeStarting(req.UserID)); err != nil {
		return s.abandon(ctx, accepted, err)
	}
	return s.launch(ctx, accepted)
}

// launch はタスクを起動し、TaskARN を状態に記録する。
func (s *StartServer) launch(ctx context.Context, accepted Snapshot) (Reply, error) {
	taskARN, err := s.d.Runner.Run(ctx)
	var rejected *LaunchRejectedError
	if errors.As(err, &rejected) {
		return s.reportRejected(ctx, accepted, rejected)
	}
	if err != nil {
		// 状態は TaskARN 未記録のまま残る。StaleGrace のあとに Reconciler が消す。
		return Reply{}, fmt.Errorf("run task: %w", err)
	}
	next := accepted.State
	next.TaskARN = taskARN
	recorded, err := s.d.Store.Replace(ctx, accepted, next)
	if err != nil {
		return Reply{}, s.stopUnrecorded(ctx, taskARN, err)
	}
	s.d.Logger.Info("task launched", "taskArn", taskARN)
	return Reply{Text: MsgStartAccepted, Monitor: &recorded}, nil
}

// stopUnrecorded は、状態に記録できなかったタスクを止める（誰も止められないタスクを残さない）。
func (s *StartServer) stopUnrecorded(ctx context.Context, taskARN string, recordErr error) error {
	s.d.Logger.Error("failed to record task; stopping it", "taskArn", taskARN, "error", recordErr.Error())
	if err := s.d.Runner.Stop(ctx, taskARN); err != nil {
		return errors.Join(fmt.Errorf("record task: %w", recordErr), fmt.Errorf("stop unrecorded task: %w", err))
	}
	return fmt.Errorf("record task: %w", recordErr)
}

func (s *StartServer) reportRejected(ctx context.Context, accepted Snapshot, rejected *LaunchRejectedError) (Reply, error) {
	if err := s.d.Store.Delete(ctx, accepted); err != nil {
		return Reply{}, fmt.Errorf("delete state after rejected launch: %w", err)
	}
	notice := NoticeLaunchFailed(rejected.Reason)
	if rejected.SpotCapacityUnavailable {
		notice = NoticeSpotCapacityUnavailable(rejected.Reason)
	}
	s.d.Logger.Warn("launch rejected", "reason", rejected.Reason, "spotCapacityUnavailable", rejected.SpotCapacityUnavailable)
	if err := s.d.Notifier.Notify(ctx, accepted.State.NotifyChannelID, notice); err != nil {
		s.d.Logger.Error("failed to notify launch failure", "error", err.Error())
	}
	return Reply{Text: notice}, nil
}

// abandon は、N1 を投稿できなかったときに起動をやめる。接続先を誰にも伝えられない状態を作らないため。
func (s *StartServer) abandon(ctx context.Context, accepted Snapshot, notifyErr error) (Reply, error) {
	s.d.Logger.Error("cannot post to channel; start abandoned", "channelId", accepted.State.NotifyChannelID, "error", notifyErr.Error())
	if err := s.d.Store.Delete(ctx, accepted); err != nil {
		return Reply{}, fmt.Errorf("delete state after notify failure: %w", err)
	}
	return Reply{Text: MsgCannotPost}, nil
}

// abandonPrune は、接続許可を掃除できなかったときに起動をやめる。古いルールが残ったまま公開しないため。
func (s *StartServer) abandonPrune(ctx context.Context, accepted Snapshot, pruneErr error) (Reply, error) {
	s.d.Logger.Error("failed to prune permits; start abandoned", "error", pruneErr.Error())
	if err := s.d.Store.Delete(ctx, accepted); err != nil {
		s.d.Logger.Error("failed to delete state after prune failure", "error", err.Error())
	}
	return Reply{Text: MsgFailed}, nil
}

// replyForLatest は、他の実行が先に起動を始めたときに、読み直した状態を応答する。
func (s *StartServer) replyForLatest(ctx context.Context) (Reply, error) {
	latest, err := s.d.Store.Load(ctx)
	if err != nil {
		return Reply{}, fmt.Errorf("reload state: %w", err)
	}
	return replyForBusy(latest.State), nil
}

func replyForBusy(state State) Reply {
	switch state.Status {
	case StatusRunning:
		return Reply{Text: MsgAlreadyRunning(state.Endpoint)}
	case StatusStopping:
		return Reply{Text: MsgStartWhileStopping}
	default:
		return Reply{Text: MsgAlreadyStarting}
	}
}
