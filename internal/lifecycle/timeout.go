package lifecycle

import (
	"context"
	"errors"
	"fmt"
)

// expireStart は起動の時間切れを処理する。状態を停止処理中（start_timeout）にできた実行だけがタスクを止める。
// 他の実行が先に状態を変えていれば何もしない。N6 は停止イベントを受けた NotifyStopped が送る。
func expireStart(ctx context.Context, d Deps, started Snapshot) error {
	next := started.State
	next.Status = StatusStopping
	next.StopCause = StopCauseStartTimeout
	next.Endpoint = ""
	_, err := d.Store.Replace(ctx, started, next)
	if errors.Is(err, ErrStateConflict) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mark start timeout: %w", err)
	}
	d.Logger.Warn("start timed out", "taskArn", next.TaskARN, "acceptedAt", next.AcceptedAt)
	if err := d.Runner.Stop(ctx, next.TaskARN); err != nil {
		return fmt.Errorf("stop timed-out task: %w", err)
	}
	return nil
}
