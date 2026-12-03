package allowlist

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"discord-minecraft-server/internal/lifecycle"
)

const joinPathSegment = "join"

// IssueRequest は /mc join を実行した利用者である。
type IssueRequest struct{ DiscordUserID string }

// IssueLink は接続元 IP を登録するためのリンクを発行する。
type IssueLink struct {
	d Deps
}

func NewIssueLink(d Deps) *IssueLink {
	return &IssueLink{d: d}
}

func (u *IssueLink) Execute(ctx context.Context, req IssueRequest) (lifecycle.Reply, error) {
	links, err := u.d.Links.Load(ctx)
	if err != nil {
		return lifecycle.Reply{}, fmt.Errorf("load whitelist: %w", err)
	}
	if !links.List.IsLinkedTo(req.DiscordUserID) {
		return lifecycle.Reply{Text: MsgLinkRequired}, nil
	}
	status, err := u.d.Status.Load(ctx)
	if err != nil {
		return lifecycle.Reply{}, fmt.Errorf("load server status: %w", err)
	}
	switch status.State.Status {
	case lifecycle.StatusRunning:
		return u.issue(ctx, req.DiscordUserID)
	case lifecycle.StatusStarting:
		return lifecycle.Reply{Text: MsgJoinWhileStarting}, nil
	case lifecycle.StatusStopping:
		return lifecycle.Reply{Text: MsgJoinWhileStopping}, nil
	default:
		return lifecycle.Reply{Text: MsgJoinWhileStopped}, nil
	}
}

func (u *IssueLink) issue(ctx context.Context, discordUserID string) (lifecycle.Reply, error) {
	now := u.d.Clock.Now()
	current, err := u.currentPermit(ctx, discordUserID, now)
	if err != nil {
		return lifecycle.Reply{}, err
	}
	value, err := u.d.TokenSource.NewToken()
	if err != nil {
		return lifecycle.Reply{}, fmt.Errorf("generate join token: %w", err)
	}
	if err := u.d.Tokens.Create(ctx, NewJoinToken(value, discordUserID, now)); err != nil {
		return lifecycle.Reply{}, fmt.Errorf("save join token: %w", err)
	}
	link, err := url.JoinPath(u.d.JoinBaseURL, joinPathSegment, value)
	if err != nil {
		return lifecycle.Reply{}, fmt.Errorf("build join link: %w", err)
	}
	return lifecycle.Reply{Text: MsgJoinLink(link, current)}, nil
}

// currentPermit は期限内の接続許可を返す。無い、または期限切れなら nil を返す。
func (u *IssueLink) currentPermit(ctx context.Context, discordUserID string, now time.Time) (*Permit, error) {
	snapshot, err := u.d.Permits.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("load permits: %w", err)
	}
	permit, ok := snapshot.Permits.Find(discordUserID)
	if !ok || permit.ExpiredAt(now) {
		return nil, nil
	}
	return &permit, nil
}
