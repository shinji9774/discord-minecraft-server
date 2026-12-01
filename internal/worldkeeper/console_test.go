package worldkeeper_test

import (
	"context"
	"testing"

	"discord-minecraft-server/internal/worldkeeper"
)

type consoleResult struct {
	FailingCommandFailed bool
	SucceedingCommandErr error
}

// 条件: コマンドが終了コード 0 以外で終わる／0 で終わる
// 内容: 0 以外ならエラーを返し、0 なら nil を返す
func TestRconConsole_CommandFails_ReturnsError(t *testing.T) {
	ctx := context.Background()
	failing := worldkeeper.NewRconConsole("/bin/false")
	succeeding := worldkeeper.NewRconConsole("/bin/true")

	got := consoleResult{FailingCommandFailed: failing.SaveOff(ctx) != nil, SucceedingCommandErr: succeeding.SaveOff(ctx)}

	if want := (consoleResult{FailingCommandFailed: true}); got != want {
		t.Errorf("SaveOff results = %+v, want %+v", got, want)
	}
}
