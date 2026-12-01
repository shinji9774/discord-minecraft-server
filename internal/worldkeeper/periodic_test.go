package worldkeeper_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"discord-minecraft-server/internal/worldkeeper"
	"discord-minecraft-server/internal/worldkeeper/worldkeepertest"
	"discord-minecraft-server/internal/worldrecord"
)

const taskARN = "arn:aws:ecs:ap-northeast-1:123456789012:task/cluster/1"

var errInjected = errors.New("injected failure")

type facts struct {
	Journal     []string
	Records     []worldrecord.Record
	LastSavedAt *time.Time
}

func observe(env *worldkeepertest.Env, saver *worldkeeper.PeriodicSaver) facts {
	return facts{Journal: env.Journal(), Records: env.Recorder.Records(), LastSavedAt: saver.LastSavedAt()}
}

func assertFacts(t *testing.T, got, want facts) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("facts mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

func timePtr(tm time.Time) *time.Time { return &tm }

func runningRecord(savedAt time.Time) worldrecord.Record {
	return worldrecord.Record{TaskARN: taskARN, Outcome: worldrecord.OutcomeRunning, WorldSavedAt: &savedAt}
}

// 条件: 全ての手順が成功する回を 1 回行う
// 内容: 書き込みを止め、退避し、running の記録を退避時刻で書き直してから、書き込みを戻す
func TestPeriodicSaver_SaveOnceSucceeds_FreezesWritesAndRecordsSavedAt(t *testing.T) {
	env := worldkeepertest.NewEnv()
	saver := worldkeeper.NewPeriodicSaver(env.Deps(), taskARN, nil)

	saver.SaveOnce(context.Background())

	savedAt := env.Clock.Now()
	assertFacts(t, observe(env, saver), facts{
		Journal:     []string{"console:save-off", "console:save-all-flush", "archive:save", "record:running", "console:save-on"},
		Records:     []worldrecord.Record{runningRecord(savedAt)},
		LastSavedAt: &savedAt,
	})
}

// 条件: 1 回目は save-off が失敗し、2 回目は成功する
// 内容: 1 回目は何も退避せず save-on も送らない。2 回目で退避し、LastSavedAt が 2 回目の時刻になる
func TestPeriodicSaver_SaveOffFails_SkipsRoundAndSavesNextRound(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Console.FailSaveOff(errInjected)
	saver := worldkeeper.NewPeriodicSaver(env.Deps(), taskARN, nil)

	saver.SaveOnce(context.Background())

	assertFacts(t, observe(env, saver), facts{Journal: []string{"console:save-off"}})

	env.Clock.Advance(worldkeeper.SaveInterval)
	saver.SaveOnce(context.Background())

	secondRoundAt := env.Clock.Now()
	assertFacts(t, observe(env, saver), facts{
		Journal: []string{
			"console:save-off",
			"console:save-off", "console:save-all-flush", "archive:save", "record:running", "console:save-on",
		},
		Records:     []worldrecord.Record{runningRecord(secondRoundAt)},
		LastSavedAt: &secondRoundAt,
	})
}

// 条件: 退避が失敗する
// 内容: 記録を書かず LastSavedAt は直前のままだが、書き込みを戻す save-on は必ず送る
func TestPeriodicSaver_ArchiveSaveFails_StillSendsSaveOnAndKeepsPreviousSavedAt(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Archive.FailSave(errInjected)
	previous := env.Clock.Now().Add(-worldkeeper.SaveInterval)
	saver := worldkeeper.NewPeriodicSaver(env.Deps(), taskARN, timePtr(previous))

	saver.SaveOnce(context.Background())

	assertFacts(t, observe(env, saver), facts{
		Journal:     []string{"console:save-off", "console:save-all-flush", "archive:save", "console:save-on"},
		LastSavedAt: &previous,
	})
}

// 条件: ctx が既に cancel されている状態で 1 回行う
// 内容: 退避は中断されるが、cancel を切り離した ctx で save-on が送られる
func TestPeriodicSaver_ContextCanceledDuringSave_StillSendsSaveOn(t *testing.T) {
	env := worldkeepertest.NewEnv()
	saver := worldkeeper.NewPeriodicSaver(env.Deps(), taskARN, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	saver.SaveOnce(ctx)

	assertFacts(t, observe(env, saver), facts{
		Journal: []string{"console:save-off", "console:save-all-flush", "archive:save:canceled", "console:save-on"},
	})
}
