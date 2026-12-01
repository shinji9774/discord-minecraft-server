package worldkeeper_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"discord-minecraft-server/internal/worldkeeper"
)

const longSleep = time.Hour

// 条件: cancel 済みの ctx で長い Sleep を呼ぶ
// 内容: 待たずに ctx.Err() を返す
func TestSystemClock_ContextCanceled_SleepReturnsError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := worldkeeper.SystemClock{}.Sleep(ctx, longSleep)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Sleep() = %v, want %v", err, context.Canceled)
	}
}
