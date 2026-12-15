package worldkeeper_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/worldkeeper"
	"discord-minecraft-server/internal/worldkeeper/worldkeepertest"
)

const journalConsoleSeed = "console:seed"

var errRconNotReady = errors.New("rcon not ready")

type seedFacts struct {
	Journal []string
	Log     string
}

// newSeedReporter はログを buf に書く SeedReporter を作る。時刻は比較の邪魔なので落とす。
func newSeedReporter(env *worldkeepertest.Env, buf *bytes.Buffer) *worldkeeper.SeedReporter {
	deps := env.Deps()
	deps.Logger = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) == 0 && a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	return worldkeeper.NewSeedReporter(deps)
}

func assertSeedFacts(t *testing.T, env *worldkeepertest.Env, buf *bytes.Buffer, want seedFacts) {
	t.Helper()
	got := seedFacts{Journal: env.Journal(), Log: buf.String()}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("facts mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

// 条件: RCON がすぐ使え、seed を返す
// 内容: 1 回の問い合わせで seed を Info で 1 行ログに残す
func TestSeedReporter_SeedAvailable_LogsSeed(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Console.SetSeed("-4172144997902289642")
	env.SeedClock.WakeTimes(1)
	var buf bytes.Buffer
	reporter := newSeedReporter(env, &buf)

	reporter.Loop(context.Background())

	assertSeedFacts(t, env, &buf, seedFacts{
		Journal: []string{journalConsoleSeed},
		Log:     "level=INFO msg=server.seed seed=-4172144997902289642\n",
	})
}

// 条件: 最初の 2 回は RCON が未準備で失敗し、3 回目に成功する
// 内容: 問い合わせを 3 回行い、成功した seed だけを Info で 1 行ログに残す
func TestSeedReporter_RconNotReadyThenReady_LogsSeedAfterRetry(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Console.FailSeed(errRconNotReady, errRconNotReady)
	env.Console.SetSeed("42")
	env.SeedClock.WakeTimes(3)
	var buf bytes.Buffer
	reporter := newSeedReporter(env, &buf)

	reporter.Loop(context.Background())

	assertSeedFacts(t, env, &buf, seedFacts{
		Journal: []string{journalConsoleSeed, journalConsoleSeed, journalConsoleSeed},
		Log:     "level=INFO msg=server.seed seed=42\n",
	})
}

// 条件: RCON が最後まで使えず、全ての試行が失敗する
// 内容: SeedLookupAttempts 回問い合わせ、最後のエラー付きの Warn を 1 行だけログに残す
func TestSeedReporter_RconNeverReady_LogsFailureAfterAllAttempts(t *testing.T) {
	env := worldkeepertest.NewEnv()
	errs := make([]error, worldkeeper.SeedLookupAttempts)
	for i := range errs {
		errs[i] = errRconNotReady
	}
	env.Console.FailSeed(errs...)
	env.SeedClock.WakeTimes(worldkeeper.SeedLookupAttempts)
	var buf bytes.Buffer
	reporter := newSeedReporter(env, &buf)

	reporter.Loop(context.Background())

	assertSeedFacts(t, env, &buf, seedFacts{
		Journal: repeat(journalConsoleSeed, worldkeeper.SeedLookupAttempts),
		Log:     "level=WARN msg=server.seed.failed error=\"rcon not ready\"\n",
	})
}

// 条件: 待機中に ctx が終わる
// 内容: 問い合わせもログもなしで戻る
func TestSeedReporter_ContextCanceled_ReturnsWithoutLog(t *testing.T) {
	env := worldkeepertest.NewEnv()
	var buf bytes.Buffer
	reporter := newSeedReporter(env, &buf)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	reporter.Loop(ctx)

	assertSeedFacts(t, env, &buf, seedFacts{Journal: nil, Log: ""})
}

func repeat(entry string, n int) []string {
	entries := make([]string, n)
	for i := range entries {
		entries[i] = entry
	}
	return entries
}
