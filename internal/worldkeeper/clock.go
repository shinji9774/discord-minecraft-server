package worldkeeper

import (
	"context"
	"time"
)

// SystemClock は実時間で動く Clock。
type SystemClock struct{}

var _ Clock = SystemClock{}

func (SystemClock) Now() time.Time { return time.Now() }

// Sleep は d だけ待つ。ctx が先に終われば ctx.Err() を返す。
func (SystemClock) Sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
