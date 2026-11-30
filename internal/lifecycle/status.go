package lifecycle

import "context"

// ReportStatus は現在の状態を応答する。
type ReportStatus struct {
	d          Deps
	reconciler *Reconciler
}

func NewReportStatus(d Deps) *ReportStatus {
	return &ReportStatus{d: d, reconciler: NewReconciler(d)}
}

func (r *ReportStatus) Execute(ctx context.Context) (Reply, error) {
	current, err := r.reconciler.Current(ctx)
	if err != nil {
		return Reply{}, err
	}
	switch current.State.Status {
	case StatusStarting:
		return Reply{Text: MsgStatusStarting}, nil
	case StatusRunning:
		return r.running(ctx, current.State.Endpoint), nil
	case StatusStopping:
		return Reply{Text: MsgStatusStopping}, nil
	default:
		return Reply{Text: MsgStatusStopped}, nil
	}
}

// running は接続先と人数を応答する。人数を取得できなければ、その旨を添える。
func (r *ReportStatus) running(ctx context.Context, endpoint string) Reply {
	players, err := r.d.Probe.Probe(ctx, endpoint)
	if err != nil {
		r.d.Logger.Warn("failed to get players", "endpoint", endpoint, "error", err.Error())
		return Reply{Text: MsgStatusRunningUnknownPlayers(endpoint)}
	}
	return Reply{Text: MsgStatusRunning(endpoint, players)}
}
