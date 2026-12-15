package worldkeeper

import (
	"context"
	"time"

	"discord-minecraft-server/internal/worldrecord"
)

// Keeper は 1 回の稼働（復元 → 起動 → 定期退避 → 終了処理 → 最終退避 → 記録）を進める。
type Keeper struct {
	deps      Deps
	taskARN   string
	whitelist *WhitelistSync
}

func NewKeeper(d Deps, taskARN string) *Keeper {
	return &Keeper{deps: d, taskARN: taskARN, whitelist: NewWhitelistSync(d)}
}

type waitResult struct {
	exitCode int
	err      error
}

// Run は 1 回の稼働を進め、ラッパーの終了コードを返す。terminate は SIGTERM を受けたときに閉じる。
func (k *Keeper) Run(ctx context.Context, terminate <-chan struct{}, args []string) int {
	restoredAt, found, err := k.restore(ctx, terminate)
	if err != nil {
		return k.restoreFailedExitCode(ctx, terminate)
	}
	var savedAt *time.Time
	if found {
		savedAt = &restoredAt
	}
	if err := k.record(ctx, worldrecord.Record{TaskARN: k.taskARN, Outcome: worldrecord.OutcomeRunning, WorldSavedAt: savedAt}); err != nil {
		k.logFailed(stepRecord, err)
		return ExitFailure
	}
	k.whitelist.ApplyInitial(ctx)
	if err := k.deps.Process.Start(append([]string{SkipDelayWhenEmptyFlag}, args...)); err != nil {
		k.logFailed(stepStart, err)
		return ExitFailure
	}

	saver := NewPeriodicSaver(k.deps, k.taskARN, savedAt)
	stopSaver := runInBackground(ctx, saver.Loop)
	stopWhitelist := runInBackground(ctx, k.whitelist.Loop)
	stopSeed := runInBackground(ctx, NewSeedReporter(k.deps).Loop)
	stopBackground := func() {
		stopSeed()
		stopWhitelist()
		stopSaver()
	}
	waited := k.waitAsync()

	terminated := false
	var result waitResult
	select {
	case <-terminate:
		terminated = true
		stopBackground()
		if err := k.deps.Process.Terminate(); err != nil {
			k.logFailed(stepTerminate, err)
		}
		result = <-waited
	case result = <-waited:
		stopBackground()
		terminated = terminateReceived(terminate)
	}

	exitCode := result.exitCode
	if result.err != nil {
		k.logFailed(stepWait, result.err)
		exitCode = ExitFailure
	}
	endedBy := endedByOf(terminated, exitCode)
	k.deps.Logger.Info(eventServerExited, attrExitCode, exitCode, attrEndedBy, endedBy)

	final := k.finish(ctx, saver, endedBy, exitCode)
	if err := k.record(ctx, final); err != nil {
		k.logFailed(stepRecord, err)
	}
	return exitCode
}

// terminateReceived は terminate が既に閉じているかを、待たずに確認する。
func terminateReceived(terminate <-chan struct{}) bool {
	select {
	case <-terminate:
		return true
	default:
		return false
	}
}

// restore は terminate が来たら中断できる ctx で Restore を行う。
func (k *Keeper) restore(ctx context.Context, terminate <-chan struct{}) (time.Time, bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-terminate:
			cancel()
		case <-ctx.Done():
		}
	}()
	return k.deps.Archive.Restore(ctx, WorldDir)
}

// restoreFailedExitCode は復元失敗を記録して終了コードを返す。復元中に terminate が来ていたら、記録せず 0 を返す。
func (k *Keeper) restoreFailedExitCode(ctx context.Context, terminate <-chan struct{}) int {
	select {
	case <-terminate:
		return 0
	default:
	}
	rec := worldrecord.Record{TaskARN: k.taskARN, Outcome: worldrecord.OutcomeRestoreFailed}
	if err := k.record(ctx, rec); err != nil {
		k.logFailed(stepRecord, err)
	}
	return ExitFailure
}

// runInBackground は loop を別ゴルーチンで動かし、止めて終了を待つ関数を返す。
func runInBackground(ctx context.Context, loop func(context.Context)) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		loop(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}

func (k *Keeper) waitAsync() <-chan waitResult {
	waited := make(chan waitResult, 1)
	go func() {
		exitCode, err := k.deps.Process.Wait()
		waited <- waitResult{exitCode: exitCode, err: err}
	}()
	return waited
}

func endedByOf(terminated bool, exitCode int) worldrecord.EndedBy {
	if terminated {
		return worldrecord.EndedByTerminated
	}
	if exitCode == 0 {
		return worldrecord.EndedByIdle
	}
	return worldrecord.EndedByCrashed
}

// finish は終了コードが 0 のときだけ最終退避を行い、最終の記録を組み立てる。
func (k *Keeper) finish(ctx context.Context, saver *PeriodicSaver, endedBy worldrecord.EndedBy, exitCode int) worldrecord.Record {
	rec := worldrecord.Record{TaskARN: k.taskARN, Outcome: worldrecord.OutcomeNotSaved, EndedBy: endedBy, WorldSavedAt: saver.LastSavedAt()}
	if exitCode != 0 {
		return rec
	}
	savedAt, err := saveArchive(ctx, k.deps, kindFinal)
	if err != nil {
		return rec
	}
	rec.Outcome = worldrecord.OutcomeSaved
	rec.WorldSavedAt = &savedAt
	return rec
}

func (k *Keeper) record(ctx context.Context, rec worldrecord.Record) error {
	return k.deps.Recorder.Put(ctx, rec)
}

func (k *Keeper) logFailed(step string, err error) {
	k.deps.Logger.Error(eventKeeperFailed, attrStep, step, attrError, err)
}

// saveArchive は kind の退避を 1 回行い、開始・成功・失敗をログに残す。
func saveArchive(ctx context.Context, d Deps, kind string) (time.Time, error) {
	started := d.Clock.Now()
	d.Logger.Info(eventSaveStarted, attrKind, kind)
	savedAt, err := d.Archive.Save(ctx, WorldDir)
	if err != nil {
		logSaveFailed(d, kind, stepArchiveSave, started, err)
		return time.Time{}, err
	}
	d.Logger.Info(eventSaveSucceeded, attrKind, kind, attrSavedAt, savedAt, attrElapsed, d.Clock.Now().Sub(started))
	return savedAt, nil
}

func logSaveFailed(d Deps, kind, step string, started time.Time, err error) {
	d.Logger.Warn(eventSaveFailed, attrKind, kind, attrStep, step, attrElapsed, d.Clock.Now().Sub(started), attrError, err)
}
