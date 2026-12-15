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
	WhitelistPath         = "/data/whitelist.json" // サーバが読むホワイトリスト
	WhitelistPollInterval = 30 * time.Second       // 稼働中に正本を確かめる間隔
	WhitelistFetchTimeout = 10 * time.Second       // 1 回の確認の上限。起動前の適用が長く止まらないようにする
)

const (
	EventWhitelistSyncFailed = "whitelist sync failed"
	EventWhitelistApplied    = "whitelist applied"
)

const (
	StepFetch  = "fetch"
	StepDecode = "decode"
	StepWrite  = "write"
	StepReload = "reload"
)

const AttrETag = "etag"

const (
	SeedRetryInterval  = 10 * time.Second // 起動直後は RCON が未準備なので、seed の取得を間を空けて試す
	SeedLookupAttempts = 30               // 取得を試す回数の上限
)

const (
	eventSaveStarted   = "world.save.started"
	eventSaveSucceeded = "world.save.succeeded"
	eventSaveFailed    = "world.save.failed"
	eventSaveSkipped   = "world.save.skipped"
	eventServerExited  = "server.exited"
	eventKeeperFailed  = "keeper.failed"
	eventSeedFound     = "server.seed"
	eventSeedFailed    = "server.seed.failed"
)

const (
	attrKind     = "kind"
	attrStep     = "step"
	attrError    = "error"
	attrSavedAt  = "savedAt"
	attrElapsed  = "elapsed"
	attrExitCode = "exitCode"
	attrEndedBy  = "endedBy"
	attrSeed     = "seed"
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
