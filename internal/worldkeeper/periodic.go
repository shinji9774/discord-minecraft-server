package worldkeeper

import (
	"context"
	"time"

	"discord-minecraft-server/internal/worldrecord"
)

// PeriodicSaver は稼働中に、ある一時点のワールドを退避する。
type PeriodicSaver struct {
	deps    Deps
	taskARN string
	savedAt *time.Time
}

func NewPeriodicSaver(d Deps, taskARN string, savedAt *time.Time) *PeriodicSaver {
	return &PeriodicSaver{deps: d, taskARN: taskARN, savedAt: savedAt}
}

// LastSavedAt は最後に退避が完了した時刻を返す。Loop が終わってから読む。
func (p *PeriodicSaver) LastSavedAt() *time.Time {
	return p.savedAt
}

// Loop は ctx が終わるまで、SaveInterval ごとに SaveOnce を行う。
func (p *PeriodicSaver) Loop(ctx context.Context) {
	for {
		if err := p.deps.Clock.Sleep(ctx, SaveInterval); err != nil {
			return
		}
		p.SaveOnce(ctx)
	}
}

// SaveOnce は書き込みを止めて退避し、書き込みを戻す手順を 1 回行う。失敗はログに残し、次の回に再び試す。
func (p *PeriodicSaver) SaveOnce(ctx context.Context) {
	started := p.deps.Clock.Now()
	if err := p.deps.Console.SaveOff(ctx); err != nil {
		p.deps.Logger.Warn(eventSaveSkipped, attrKind, kindPeriodic, attrError, err)
		return
	}
	defer p.sendSaveOn(ctx, started)

	if err := p.deps.Console.SaveAllFlush(ctx); err != nil {
		logSaveFailed(p.deps, kindPeriodic, stepSaveAllFlush, started, err)
		return
	}
	savedAt, err := saveArchive(ctx, p.deps, kindPeriodic)
	if err != nil {
		return
	}
	p.savedAt = &savedAt

	rec := worldrecord.Record{TaskARN: p.taskARN, Outcome: worldrecord.OutcomeRunning, WorldSavedAt: &savedAt}
	if err := p.deps.Recorder.Put(ctx, rec); err != nil {
		logSaveFailed(p.deps, kindPeriodic, stepRecord, started, err)
	}
}

// sendSaveOn は ctx が終わっていても書き込みを戻せるよう、親の取り消しを切り離した ctx で送る。
func (p *PeriodicSaver) sendSaveOn(ctx context.Context, started time.Time) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ConsoleTimeout)
	defer cancel()
	if err := p.deps.Console.SaveOn(ctx); err != nil {
		logSaveFailed(p.deps, kindPeriodic, stepSaveOn, started, err)
	}
}
