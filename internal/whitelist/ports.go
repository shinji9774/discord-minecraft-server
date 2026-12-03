package whitelist

import (
	"context"
	"errors"
	"log/slog"

	"discord-minecraft-server/internal/lifecycle"
)

// Snapshot は正本の内容と、その版。
type Snapshot struct {
	List List
	ETag string // 正本が無いときは ""
}

// ErrConflict は、読んでから書くまでの間に正本が変わっていたことを表す。
var ErrConflict = errors.New("whitelist changed concurrently")

// Store は正本を読み書きする。
type Store interface {
	// Load は正本を読む。無ければ空の List と ETag "" を返す。
	Load(ctx context.Context) (Snapshot, error)
	// Save は prevETag の版に対してだけ書く。prevETag が "" なら、正本が無いときだけ書く。
	// 前提が崩れていれば ErrConflict を返す。
	Save(ctx context.Context, list List, prevETag string) error
}

// Profile は Mojang アカウントの識別子。
type Profile struct {
	UUID string // ハイフン付き
	Name string // 正式表記
}

// ErrProfileNotFound は、Mojang に該当するアカウントが無いことを表す。
var ErrProfileNotFound = errors.New("minecraft profile not found")

// ProfileLookup はアカウント名を Profile に解決する。
type ProfileLookup interface {
	// Lookup は、存在しなければ ErrProfileNotFound を返す。
	// それ以外の失敗（通信、5xx、429 など）は別のエラーを返す。
	Lookup(ctx context.Context, name string) (Profile, error)
}

// ServerStatus はサーバの状態を読む。lifecycle.StateStore の Load と同じ形。
type ServerStatus interface {
	Load(ctx context.Context) (lifecycle.Snapshot, error)
}

// Request は追加・削除の依頼。
type Request struct {
	AccountName   string
	DiscordUserID string
}

// Deps はユースケースが使うポートの束。
type Deps struct {
	Store    Store
	Profiles ProfileLookup
	Status   ServerStatus
	Logger   *slog.Logger
}
