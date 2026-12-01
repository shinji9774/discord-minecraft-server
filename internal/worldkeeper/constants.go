package worldkeeper

import "time"

const (
	WorldDir               = "/data/world"                         // itzg の既定のワールド（LEVEL 未指定）
	SaveInterval           = 10 * time.Minute                      // 定期退避の間隔
	ConsoleTimeout         = 30 * time.Second                      // rcon-cli 1 回の上限
	SkipDelayWhenEmptyFlag = "--stop-server-skip-delay-when-empty" // 無人なら停止予告を省く mc-server-runner のフラグ
	ExitFailure            = 1                                     // ラッパー自身が失敗したときの終了コード
)

const (
	eventSaveStarted   = "world.save.started"
	eventSaveSucceeded = "world.save.succeeded"
	eventSaveFailed    = "world.save.failed"
	eventSaveSkipped   = "world.save.skipped"
	eventServerExited  = "server.exited"
	eventKeeperFailed  = "keeper.failed"
)

const (
	attrKind     = "kind"
	attrStep     = "step"
	attrError    = "error"
	attrSavedAt  = "savedAt"
	attrElapsed  = "elapsed"
	attrExitCode = "exitCode"
	attrEndedBy  = "endedBy"
)

const (
	kindPeriodic = "periodic"
	kindFinal    = "final"
)

const (
	stepSaveAllFlush = "save-all-flush"
	stepArchiveSave  = "archive-save"
	stepRecord       = "record"
	stepSaveOn       = "save-on"
	stepStart        = "start"
	stepTerminate    = "terminate"
	stepWait         = "wait"
)
