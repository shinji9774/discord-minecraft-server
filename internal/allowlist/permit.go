package allowlist

import (
	"net/netip"
	"slices"
	"time"
)

// Permit は 1 人の利用者に許した接続元 IP である。
type Permit struct {
	DiscordUserID string     `json:"discordUserId"`
	IP            netip.Addr `json:"ip"`
	RegisteredAt  time.Time  `json:"registeredAt"`
}

func (p Permit) ExpiresAt() time.Time {
	return p.RegisteredAt.Add(PermitLifetime)
}

func (p Permit) ExpiredAt(now time.Time) bool {
	return !now.Before(p.ExpiresAt())
}

// Source は Security Group に登録する、この IP だけの /32 である。
func (p Permit) Source() netip.Prefix {
	return netip.PrefixFrom(p.IP, hostPrefixV4)
}

// Permits は利用者ごとに 1 件の接続許可の一覧である。
type Permits []Permit

func (ps Permits) Find(discordUserID string) (Permit, bool) {
	for _, p := range ps {
		if p.DiscordUserID == discordUserID {
			return p, true
		}
	}
	return Permit{}, false
}

// CanAdd は、既存の利用者なら件数が増えないので常に true、新規なら上限に達していないときだけ true を返す。
func (ps Permits) CanAdd(discordUserID string) bool {
	if _, ok := ps.Find(discordUserID); ok {
		return true
	}
	return len(ps) < MaxPermits
}

// With は同じ利用者の接続許可を p で置き換える。無ければ末尾に足す。元の一覧は変えない。
func (ps Permits) With(p Permit) Permits {
	next := make(Permits, 0, len(ps)+1)
	replaced := false
	for _, existing := range ps {
		if existing.DiscordUserID == p.DiscordUserID {
			next = append(next, p)
			replaced = true
			continue
		}
		next = append(next, existing)
	}
	if !replaced {
		next = append(next, p)
	}
	return next
}

func (ps Permits) UsesIP(ip netip.Addr) bool {
	for _, p := range ps {
		if p.IP == ip {
			return true
		}
	}
	return false
}

// Pruned は期限切れの接続許可と、紐づけ（linked）を持たない利用者の接続許可を除いた一覧を返す。
func (ps Permits) Pruned(now time.Time, linked map[string]struct{}) Permits {
	kept := Permits{}
	for _, p := range ps {
		if p.ExpiredAt(now) {
			continue
		}
		if _, ok := linked[p.DiscordUserID]; !ok {
			continue
		}
		kept = append(kept, p)
	}
	return kept
}

// Sources は重複を除いた /32 を昇順で返す。
func (ps Permits) Sources() []netip.Prefix {
	sources := make([]netip.Prefix, 0, len(ps))
	for _, p := range ps {
		sources = append(sources, p.Source())
	}
	slices.SortFunc(sources, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })
	return slices.Compact(sources)
}
