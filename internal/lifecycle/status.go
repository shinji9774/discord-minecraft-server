package lifecycle

import "context"

// ReportStatus は現在の状態を応答する。
type ReportStatus struct {
	reconciler *Reconciler
}

func NewReportStatus(d Deps) *ReportStatus {
	return &ReportStatus{reconciler: NewReconciler(d)}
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
		return Reply{Text: MsgAlreadyRunning(current.State.Endpoint)}, nil
	case StatusStopping:
		return Reply{Text: MsgStatusStopping}, nil
	default:
		return Reply{Text: MsgStatusStopped}, nil
	}
}
