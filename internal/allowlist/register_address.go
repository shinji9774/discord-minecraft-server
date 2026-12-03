package allowlist

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"discord-minecraft-server/internal/lifecycle"
)

var errLimitReached = errors.New("permit limit reached")

// RegisterRequest は登録ページから届いた、リンクのトークンと接続元 IP（IPv4）である。
type RegisterRequest struct {
	Token  string
	Source netip.Addr
}

type Outcome int

const (
	OutcomeRegistered Outcome = iota
	OutcomeLinkInvalid
	OutcomeServerNotRunning
	OutcomeLimitReached
)

// Registration は登録の結果である。Permit と Endpoint は OutcomeRegistered のときだけ設定する。
type Registration struct {
	Outcome  Outcome
	Permit   Permit
	Endpoint string
}

// RegisterAddress はリンクのトークンと引き換えに、接続元 IP を許可する。
type RegisterAddress struct {
	d Deps
}

func NewRegisterAddress(d Deps) *RegisterAddress {
	return &RegisterAddress{d: d}
}

func (u *RegisterAddress) Execute(ctx context.Context, req RegisterRequest) (Registration, error) {
	found, usable, err := findUsableToken(ctx, u.d, req.Token)
	if err != nil {
		return Registration{}, u.fail(stageToken, err)
	}
	if !usable {
		return Registration{Outcome: OutcomeLinkInvalid}, nil
	}
	status, err := u.d.Status.Load(ctx)
	if err != nil {
		return Registration{}, fmt.Errorf("load server status: %w", err)
	}
	if status.State.Status != lifecycle.StatusRunning {
		return Registration{Outcome: OutcomeServerNotRunning}, nil
	}
	err = u.d.Tokens.MarkUsed(ctx, found)
	if errors.Is(err, ErrTokenAlreadyUsed) {
		return Registration{Outcome: OutcomeLinkInvalid}, nil
	}
	if err != nil {
		return Registration{}, u.fail(stageToken, fmt.Errorf("mark join token used: %w", err))
	}
	permit := Permit{DiscordUserID: found.Token.DiscordUserID, IP: req.Source, RegisteredAt: u.d.Clock.Now()}
	return u.register(ctx, permit, status.State.Endpoint)
}

func (u *RegisterAddress) register(ctx context.Context, permit Permit, endpoint string) (Registration, error) {
	update, err := updatePermits(ctx, u.d.Permits, func(current Permits) (Permits, bool, error) {
		if !current.CanAdd(permit.DiscordUserID) {
			return nil, false, errLimitReached
		}
		return current.With(permit), true, nil
	})
	if errors.Is(err, errLimitReached) {
		return Registration{Outcome: OutcomeLimitReached}, nil
	}
	if err != nil {
		return Registration{}, u.fail(stagePermits, err)
	}
	if err := u.updateFirewall(ctx, update, permit); err != nil {
		return Registration{}, u.fail(stageFirewall, err)
	}
	u.d.Logger.Info("address registered", "discordUserId", permit.DiscordUserID, "ip", permit.IP.String())
	return Registration{Outcome: OutcomeRegistered, Permit: permit, Endpoint: endpoint}, nil
}

// updateFirewall は旧 IP を、誰も使わなくなったときだけ取り消してから、新しい IP を許可する。
func (u *RegisterAddress) updateFirewall(ctx context.Context, update permitUpdate, permit Permit) error {
	if old, ok := update.Previous.Find(permit.DiscordUserID); ok && old.IP != permit.IP && !update.Next.UsesIP(old.IP) {
		if err := u.d.Firewall.Revoke(ctx, old.Source()); err != nil {
			return fmt.Errorf("revoke old source: %w", err)
		}
	}
	if err := u.d.Firewall.Allow(ctx, permit.Source()); err != nil {
		return fmt.Errorf("allow source: %w", err)
	}
	return nil
}

func (u *RegisterAddress) fail(stage string, err error) error {
	u.d.Logger.Error("failed to register address", "stage", stage, "error", err.Error())
	return err
}
