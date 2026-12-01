// Package worldkeeper はワールドの復元・定期退避・最終退避を伴って、Minecraft サーバの 1 回の稼働を進める。
package worldkeeper

import (
	"context"
	"log/slog"
	"time"

	"discord-minecraft-server/internal/worldrecord"
)

type WorldArchive interface {
	// Restore は保管先のワールドを dir に展開する。保管先にワールドが無ければ found=false を返し、dir には何もしない。
	Restore(ctx context.Context, dir string) (savedAt time.Time, found bool, err error)
	// Save は dir を保管先へ退避し、退避した時刻を返す。失敗したとき、保管先は直前に完了した状態のまま。
	Save(ctx context.Context, dir string) (savedAt time.Time, err error)
}

type RunRecorder interface {
	Put(ctx context.Context, rec worldrecord.Record) error
}

type ServerProcess interface {
	Start(args []string) error
	Terminate() error // SIGTERM を送る
	Wait() (exitCode int, err error)
}

type ServerConsole interface {
	SaveOff(ctx context.Context) error
	SaveAllFlush(ctx context.Context) error
	SaveOn(ctx context.Context) error
}

type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

type Deps struct {
	Archive  WorldArchive
	Recorder RunRecorder
	Process  ServerProcess
	Console  ServerConsole
	Clock    Clock
	Logger   *slog.Logger
}
