package worldkeeper_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"discord-minecraft-server/internal/worldkeeper"
	"discord-minecraft-server/internal/worldkeeper/worldkeepertest"
	"discord-minecraft-server/internal/worldrecord"
)

const (
	exitCodeKilled  = 137
	seedLabel       = "seed"
	firstSaveLabel  = "save#1"
	skipDelayFlag   = "--stop-server-skip-delay-when-empty"
	exitCodeFailure = 1
)

type keeperFacts struct {
	ExitCode    int
	StartedArgs []string
	Journal     []string
	LastRecord  worldrecord.Record
	Stored      worldkeepertest.World
}

func observeKeeper(env *worldkeepertest.Env, exitCode int) keeperFacts {
	var last worldrecord.Record
	if records := env.Recorder.Records(); len(records) > 0 {
		last = records[len(records)-1]
	}
	stored, _ := env.Archive.Stored()
	return keeperFacts{
		ExitCode:    exitCode,
		StartedArgs: env.Process.StartedArgs(),
		Journal:     env.Journal(),
		LastRecord:  last,
		Stored:      stored,
	}
}

func assertKeeperFacts(t *testing.T, got, want keeperFacts) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("facts mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

// seedWorld は保管先に、Clock の開始時刻より前に退避されたワールドを置く。
func seedWorld(env *worldkeepertest.Env) worldkeepertest.World {
	w := worldkeepertest.World{SavedAt: env.Clock.Now().Add(-time.Hour), Label: seedLabel}
	env.Archive.Seed(w)
	return w
}

func newKeeper(env *worldkeepertest.Env) *worldkeeper.Keeper {
	return worldkeeper.NewKeeper(env.Deps(), taskARN)
}

// 条件: 保管先にワールドがあり、起動直後に SIGTERM を受け、サーバが終了コード 0 で終わる
// 内容: 最終退避をして saved/terminated を記録し、終了コード 0 で終える
func TestKeeperRun_SigtermWhileRunning_SavesAndRecordsTerminated(t *testing.T) {
	env := worldkeepertest.NewEnv()
	seedWorld(env)
	terminate := make(chan struct{})
	env.Process.SignalOnStart(terminate)
	env.Process.ExitOnTerminate(0)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), terminate, nil)

	savedAt := env.Clock.Now()
	assertKeeperFacts(t, observeKeeper(env, exitCode), keeperFacts{
		ExitCode:    0,
		StartedArgs: []string{skipDelayFlag},
		Journal:     []string{"archive:restore", "record:running", "whitelist-file:write", "process:start", "process:terminate", "archive:save", "record:saved"},
		LastRecord: worldrecord.Record{
			TaskARN: taskARN, Outcome: worldrecord.OutcomeSaved, EndedBy: worldrecord.EndedByTerminated, WorldSavedAt: &savedAt,
		},
		Stored: worldkeepertest.World{SavedAt: savedAt, Label: firstSaveLabel},
	})
}

// 条件: SIGTERM を受けずに、サーバが終了コード 0 で自分から終わる
// 内容: 最終退避をして saved/idle を記録する
func TestKeeperRun_ServerExitsZeroWithoutSigterm_RecordsIdle(t *testing.T) {
	env := worldkeepertest.NewEnv()
	seedWorld(env)
	env.Process.ExitByItself(0)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), make(chan struct{}), nil)

	savedAt := env.Clock.Now()
	assertKeeperFacts(t, observeKeeper(env, exitCode), keeperFacts{
		ExitCode:    0,
		StartedArgs: []string{skipDelayFlag},
		Journal:     []string{"archive:restore", "record:running", "whitelist-file:write", "process:start", "archive:save", "record:saved"},
		LastRecord: worldrecord.Record{
			TaskARN: taskARN, Outcome: worldrecord.OutcomeSaved, EndedBy: worldrecord.EndedByIdle, WorldSavedAt: &savedAt,
		},
		Stored: worldkeepertest.World{SavedAt: savedAt, Label: firstSaveLabel},
	})
}

// 条件: SIGTERM を受けずに、サーバが終了コード 1 で終わる
// 内容: 最終退避をせず not_saved/crashed を記録する。保管先は復元元のままで、終了コードは 1
func TestKeeperRun_ServerExitsNonZero_SkipsFinalSaveAndRecordsCrashed(t *testing.T) {
	env := worldkeepertest.NewEnv()
	seed := seedWorld(env)
	env.Process.ExitByItself(1)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), make(chan struct{}), nil)

	assertKeeperFacts(t, observeKeeper(env, exitCode), keeperFacts{
		ExitCode:    1,
		StartedArgs: []string{skipDelayFlag},
		Journal:     []string{"archive:restore", "record:running", "whitelist-file:write", "process:start", "record:not_saved"},
		LastRecord: worldrecord.Record{
			TaskARN: taskARN, Outcome: worldrecord.OutcomeNotSaved, EndedBy: worldrecord.EndedByCrashed, WorldSavedAt: &seed.SavedAt,
		},
		Stored: seed,
	})
}

// 条件: SIGTERM を受けたが、サーバが終了コード 137 で終わる
// 内容: 最終退避をせず not_saved/terminated を記録し、終了コード 137 で終える
func TestKeeperRun_SigtermButServerExitsNonZero_SkipsFinalSave(t *testing.T) {
	env := worldkeepertest.NewEnv()
	seed := seedWorld(env)
	terminate := make(chan struct{})
	env.Process.SignalOnStart(terminate)
	env.Process.ExitOnTerminate(exitCodeKilled)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), terminate, nil)

	assertKeeperFacts(t, observeKeeper(env, exitCode), keeperFacts{
		ExitCode:    exitCodeKilled,
		StartedArgs: []string{skipDelayFlag},
		Journal:     []string{"archive:restore", "record:running", "whitelist-file:write", "process:start", "process:terminate", "record:not_saved"},
		LastRecord: worldrecord.Record{
			TaskARN: taskARN, Outcome: worldrecord.OutcomeNotSaved, EndedBy: worldrecord.EndedByTerminated, WorldSavedAt: &seed.SavedAt,
		},
		Stored: seed,
	})
}

// 条件: 復元が失敗する
// 内容: サーバを起動せず、保管先にも書き込まず、restore_failed を記録して終了コード 1 で終える
func TestKeeperRun_RestoreFails_RecordsRestoreFailedWithoutStarting(t *testing.T) {
	env := worldkeepertest.NewEnv()
	seed := seedWorld(env)
	env.Archive.FailRestore(errInjected)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), make(chan struct{}), nil)

	assertKeeperFacts(t, observeKeeper(env, exitCode), keeperFacts{
		ExitCode:   exitCodeFailure,
		Journal:    []string{"archive:restore", "record:restore_failed"},
		LastRecord: worldrecord.Record{TaskARN: taskARN, Outcome: worldrecord.OutcomeRestoreFailed},
		Stored:     seed,
	})
}

// 条件: 復元の途中で SIGTERM を受ける
// 内容: 復元を中断し、記録を書かず、サーバも起動せずに終了コード 0 で終える
func TestKeeperRun_SigtermDuringRestore_ExitsWithoutRecord(t *testing.T) {
	env := worldkeepertest.NewEnv()
	seed := seedWorld(env)
	env.Archive.BlockRestore()
	terminate := make(chan struct{})
	close(terminate)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), terminate, nil)

	assertKeeperFacts(t, observeKeeper(env, exitCode), keeperFacts{
		ExitCode: 0,
		Journal:  []string{"archive:restore"},
		Stored:   seed,
	})
}

// 条件: 保管先にワールドが無い
// 内容: 最初に書く稼働記録は WorldSavedAt が無い running で、サーバを起動する
func TestKeeperRun_NoStoredWorld_StartsWithRunningRecordWithoutSavedAt(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Process.ExitByItself(0)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), make(chan struct{}), nil)

	firstRecord := env.Recorder.Records()[0]
	wantFirst := worldrecord.Record{TaskARN: taskARN, Outcome: worldrecord.OutcomeRunning}
	if !reflect.DeepEqual(firstRecord, wantFirst) {
		t.Errorf("first record mismatch\n got: %+v\nwant: %+v", firstRecord, wantFirst)
	}
	if exitCode != 0 || !reflect.DeepEqual(env.Process.StartedArgs(), []string{skipDelayFlag}) {
		t.Errorf("exitCode=%d startedArgs=%v, want 0 and [%s]", exitCode, env.Process.StartedArgs(), skipDelayFlag)
	}
}

// 条件: 起動前の running の記録が書けない
// 内容: サーバを起動せず、終了コード 1 で終える
func TestKeeperRun_RunningRecordCannotBeWritten_DoesNotStart(t *testing.T) {
	env := worldkeepertest.NewEnv()
	seed := seedWorld(env)
	env.Recorder.Fail(errInjected)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), make(chan struct{}), nil)

	assertKeeperFacts(t, observeKeeper(env, exitCode), keeperFacts{
		ExitCode: exitCodeFailure,
		Journal:  []string{"archive:restore", "record:running"},
		Stored:   seed,
	})
}

// 条件: 定期退避の退避中に SIGTERM を受ける
// 内容: 定期退避を止めて save-on を送ってから、サーバへ SIGTERM を送り、最終退避をする
func TestKeeperRun_SigtermDuringPeriodicSave_SendsSaveOnBeforeTerminate(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Clock.WakeTimes(1)
	terminate := make(chan struct{})
	env.Archive.SignalDuringSave(terminate)
	env.Process.ExitOnTerminate(0)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), terminate, nil)

	savedAt := env.Clock.Now()
	assertKeeperFacts(t, observeKeeper(env, exitCode), keeperFacts{
		ExitCode:    0,
		StartedArgs: []string{skipDelayFlag},
		Journal: []string{
			"archive:restore", "record:running", "whitelist-file:write", "process:start",
			"console:save-off", "console:save-all-flush", "archive:save",
			"console:save-on", "process:terminate", "archive:save", "record:saved",
		},
		LastRecord: worldrecord.Record{
			TaskARN: taskARN, Outcome: worldrecord.OutcomeSaved, EndedBy: worldrecord.EndedByTerminated, WorldSavedAt: &savedAt,
		},
		Stored: worldkeepertest.World{SavedAt: savedAt, Label: firstSaveLabel},
	})
}

// 条件: 起動前のホワイトリスト取得が失敗する
// 内容: ホワイトリストを書き出さずに、サーバは起動し、終了コード 0 で終える
func TestKeeperRun_InitialWhitelistFetchFails_StillStartsServer(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Whitelist.FailFetch(errInjected)
	terminate := make(chan struct{})
	env.Process.SignalOnStart(terminate)
	env.Process.ExitOnTerminate(0)
	keeper := newKeeper(env)

	exitCode := keeper.Run(context.Background(), terminate, nil)

	savedAt := env.Clock.Now()
	assertKeeperFacts(t, observeKeeper(env, exitCode), keeperFacts{
		ExitCode:    0,
		StartedArgs: []string{skipDelayFlag},
		Journal:     []string{"archive:restore", "record:running", "process:start", "process:terminate", "archive:save", "record:saved"},
		LastRecord: worldrecord.Record{
			TaskARN: taskARN, Outcome: worldrecord.OutcomeSaved, EndedBy: worldrecord.EndedByTerminated, WorldSavedAt: &savedAt,
		},
		Stored: worldkeepertest.World{SavedAt: savedAt, Label: firstSaveLabel},
	})
}
