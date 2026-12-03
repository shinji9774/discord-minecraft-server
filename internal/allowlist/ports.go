package allowlist

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"time"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/whitelist"
)

var (
	ErrConflict         = errors.New("permit record changed concurrently")
	ErrTokenNotFound    = errors.New("join token not found")
	ErrTokenAlreadyUsed = errors.New("join token already used")
)

type PermitSnapshot struct {
	Permits Permits
	ETag    string
}

type TokenSnapshot struct {
	Token JoinToken
	ETag  string
}

type PermitStore interface {
	// Load は記録を読む。無ければ空の一覧と ETag "" を返す。
	Load(ctx context.Context) (PermitSnapshot, error)
	// Save は prevETag の版に対して書く。前提が崩れていたら ErrConflict を返す。
	Save(ctx context.Context, permits Permits, prevETag string) error
}

type TokenStore interface {
	Create(ctx context.Context, token JoinToken) error
	// Find は無ければ ErrTokenNotFound を返す。
	Find(ctx context.Context, value string) (TokenSnapshot, error)
	// MarkUsed は先に使われていたら ErrTokenAlreadyUsed を返す。
	MarkUsed(ctx context.Context, found TokenSnapshot) error
}

type Firewall interface {
	Allowed(ctx context.Context) ([]netip.Prefix, error)
	// Allow は既にあれば成功する。
	Allow(ctx context.Context, source netip.Prefix) error
	// Revoke は無ければ成功する。
	Revoke(ctx context.Context, source netip.Prefix) error
}

type Links interface {
	Load(ctx context.Context) (whitelist.Snapshot, error)
}

type ServerStatus interface {
	Load(ctx context.Context) (lifecycle.Snapshot, error)
}

type Clock interface{ Now() time.Time }

type TokenSource interface{ NewToken() (string, error) }

// Deps はユースケースが使う依存である。
type Deps struct {
	Permits     PermitStore
	Tokens      TokenStore
	Firewall    Firewall
	Links       Links
	Status      ServerStatus
	Clock       Clock
	TokenSource TokenSource
	JoinBaseURL string // 使わないユースケースでは空でよい
	Logger      *slog.Logger
}
