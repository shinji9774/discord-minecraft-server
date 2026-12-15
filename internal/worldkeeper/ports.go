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
	WhitelistReload(ctx context.Context) error // rcon-cli whitelist reload
	Seed(ctx context.Context) (string, error)  // ワールドの seed を数値の文字列で返す
}

type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

// WhitelistDocument は正本の 1 回の読み取り結果。
type WhitelistDocument struct {
	Data        []byte // whitelist.json の内容。NotModified のときは nil
	ETag        string // 正本が無いときは ""
	NotModified bool   // ifNoneMatch と同じ版だった
}

// WhitelistSource は正本を読む。
type WhitelistSource interface {
	// Fetch は ifNoneMatch が空でなく、同じ版なら NotModified を返す。
	Fetch(ctx context.Context, ifNoneMatch string) (WhitelistDocument, error)
}

// WhitelistFile はサーバが読む whitelist.json を置き換える。
type WhitelistFile interface {
	// Write は内容を丸ごと置き換える。サーバが書きかけのファイルを読まないよう、一時ファイルからの rename で行う。
	Write(data []byte) error
}

type Deps struct {
	Archive        WorldArchive
	Recorder       RunRecorder
	Process        ServerProcess
	Console        ServerConsole
	Clock          Clock
	Whitelist      WhitelistSource
	WhitelistFile  WhitelistFile
	WhitelistClock Clock // 定期退避の時計とは別に進められるようにする。本番は Clock と同じものを渡す
	SeedClock      Clock // WhitelistClock と同じ理由で別に進められるようにする。本番は Clock と同じものを渡す
	Logger         *slog.Logger
}
