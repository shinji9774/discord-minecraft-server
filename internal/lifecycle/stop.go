package lifecycle

import (
	"context"
	"errors"
	"fmt"
)

// maxStopAttempts は、状態の競合（起動の監視が同時に稼働中へ書き換えた等）で読み直す回数の上限である。
const maxStopAttempts = 3

// StopServer は、起動中・稼働中のときだけ停止を開始する。
type StopServer struct {
	d          Deps
	reconciler *Reconciler
}

func NewStopServer(d Deps) *StopServer {
	return &StopServer{d: d, reconciler: NewReconciler(d)}
}

func (s *StopServer) Execute(ctx context.Context, req Request) (Reply, error) {
	for attempt := 1; ; attempt++ {
		reply, err := s.tryStop(ctx, req)
		if !errors.Is(err, ErrStateConflict) || attempt == maxStopAttempts {
			return reply, err
		}
	}
}

func (s *StopServer) tryStop(ctx context.Context, req Request) (Reply, error) {
	current, err := s.reconciler.Current(ctx)
	if err != nil {
		return Reply{}, err
	}
	if current.State.Status == StatusStopping {
		return s.retryStop(ctx, current)
	}
	if reply, idle := replyForIdle(current); idle {
		return reply, nil
	}
	next := current.State
	next.Status = StatusStopping
	next.StopCause = StopCauseUser
	next.Endpoint = ""
	if _, err := s.d.Store.Replace(ctx, current, next); err != nil {
		return Reply{}, fmt.Errorf("mark stopping: %w", err)
	}
	s.d.Logger.Info("stop accepted", "taskArn", next.TaskARN, "channelId", req.ChannelID, "userId", req.UserID)
	if err := s.d.Notifier.Notify(ctx, req.ChannelID, NoticeStopping(req.UserID)); err != nil {
		s.d.Logger.Error("failed to notify stop", "channelId", req.ChannelID, "error", err.Error())
	}
	if err := s.d.Runner.Stop(ctx, next.TaskARN); err != nil {
		return Reply{}, fmt.Errorf("stop task: %w", err)
	}
	return Reply{Text: MsgStopAccepted}, nil
}

// retryStop は、停止処理中の再度の /mc stop で、タスクの停止だけを再要求する。
// 先の Runner.Stop が失敗して停止処理中のまま固着した状態から回復できるようにするため、状態の更新と N3 は行わない。
func (s *StopServer) retryStop(ctx context.Context, current Snapshot) (Reply, error) {
	if err := s.d.Runner.Stop(ctx, current.State.TaskARN); err != nil {
		return Reply{}, fmt.Errorf("stop task: %w", err)
	}
	return Reply{Text: MsgAlreadyStopping}, nil
}

// replyForIdle は、止めるものが無いときの応答を返す。止めるべきなら idle は false。
func replyForIdle(current Snapshot) (reply Reply, idle bool) {
	switch {
	case !current.Exists():
		return Reply{Text: MsgAlreadyStopped}, true
	case current.State.TaskARN == "":
		return Reply{Text: MsgStopBeforeTaskRecorded}, true
	default:
		return Reply{}, false
	}
}
