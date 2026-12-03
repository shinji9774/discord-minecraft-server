package allowlist

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
)

// PrunePermits は起動時に、期限切れと紐づけのない接続許可を記録から除き、Security Group のルールを記録に合わせる。
type PrunePermits struct {
	d Deps
}

func NewPrunePermits(d Deps) *PrunePermits {
	return &PrunePermits{d: d}
}

func (u *PrunePermits) Prune(ctx context.Context) error {
	update, err := u.prunePermits(ctx)
	if err != nil {
		return u.fail(stagePermits, err)
	}
	revoked, allowed, err := u.syncFirewall(ctx, update.Next.Sources())
	if err != nil {
		return u.fail(stageFirewall, err)
	}
	u.d.Logger.Info("permits pruned",
		"removedPermits", len(update.Previous)-len(update.Next), "revokedRules", revoked, "allowedRules", allowed)
	return nil
}

func (u *PrunePermits) prunePermits(ctx context.Context) (permitUpdate, error) {
	links, err := u.d.Links.Load(ctx)
	if err != nil {
		return permitUpdate{}, fmt.Errorf("load whitelist: %w", err)
	}
	linked := links.List.LinkedUserIDs()
	now := u.d.Clock.Now()
	return updatePermits(ctx, u.d.Permits, func(current Permits) (Permits, bool, error) {
		kept := current.Pruned(now, linked)
		return kept, len(kept) != len(current), nil
	})
}

// syncFirewall は、記録に無いルールを取り消してから、足りないルールを許可する（ルール数の上限を一時的に超えないため）。
func (u *PrunePermits) syncFirewall(ctx context.Context, wanted []netip.Prefix) (revoked, allowed int, err error) {
	current, err := u.d.Firewall.Allowed(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("list allowed sources: %w", err)
	}
	stale := without(current, wanted)
	missing := without(wanted, current)
	for _, source := range stale {
		if err := u.d.Firewall.Revoke(ctx, source); err != nil {
			return 0, 0, fmt.Errorf("revoke source: %w", err)
		}
	}
	for _, source := range missing {
		if err := u.d.Firewall.Allow(ctx, source); err != nil {
			return 0, 0, fmt.Errorf("allow source: %w", err)
		}
	}
	return len(stale), len(missing), nil
}

// without は from のうち excluded に無いものを、from の並びのまま返す。
func without(from, excluded []netip.Prefix) []netip.Prefix {
	var rest []netip.Prefix
	for _, source := range from {
		if !slices.Contains(excluded, source) {
			rest = append(rest, source)
		}
	}
	return rest
}

func (u *PrunePermits) fail(stage string, err error) error {
	u.d.Logger.Error("failed to prune permits", "stage", stage, "error", err.Error())
	return err
}
