package worldkeeper_test

import (
	"context"
	"os"
	"path/filepath"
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

// writeFakeRconCli は固定の出力を返して終了コード 0 で終わる rcon-cli 代わりのスクリプトを置く。
func writeFakeRconCli(t *testing.T, output string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rcon-cli")
	script := "#!/bin/sh\nprintf '%s' '" + output + "'\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

type seedResult struct {
	Seed      string
	HasFailed bool
}

// 条件: seed コマンドが "Seed: [<数値>]" を出力する
// 内容: 角括弧の中の数値（負数を含む）を返す
func TestRconConsole_Seed_SeedOutput_ReturnsSeed(t *testing.T) {
	console := worldkeeper.NewRconConsole(writeFakeRconCli(t, "Seed: [-4172144997902289642]"))

	seed, err := console.Seed(context.Background())

	got := seedResult{Seed: seed, HasFailed: err != nil}
	if want := (seedResult{Seed: "-4172144997902289642"}); got != want {
		t.Errorf("Seed result = %+v, want %+v", got, want)
	}
}

// 条件: seed コマンドが想定外の出力で終了コード 0 になる（RCON 未接続の案内など）
// 内容: 出力を含むエラーを返す
func TestRconConsole_Seed_UnexpectedOutput_ReturnsError(t *testing.T) {
	console := worldkeeper.NewRconConsole(writeFakeRconCli(t, "Unknown command"))

	_, err := console.Seed(context.Background())

	const want = `unexpected seed output: "Unknown command"`
	if err == nil || err.Error() != want {
		t.Errorf("Seed error = %v, want %q", err, want)
	}
}
