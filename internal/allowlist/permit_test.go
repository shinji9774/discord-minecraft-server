package allowlist_test

import (
	"net/netip"
	"reflect"
	"strconv"
	"testing"
	"time"

	"discord-minecraft-server/internal/allowlist"
)

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func permitFor(user string, ip string, registeredAt time.Time) allowlist.Permit {
	return allowlist.Permit{DiscordUserID: user, IP: netip.MustParseAddr(ip), RegisteredAt: registeredAt}
}

// 条件: 登録からちょうど PermitLifetime 後の時刻で判定する。
// 内容: 期限切れになる。
func TestPermitExpiredAt_ExactlyLifetimeAfterRegistration_IsExpired(t *testing.T) {
	permit := permitFor("u1", "203.0.113.7", now)

	got := permit.ExpiredAt(now.Add(allowlist.PermitLifetime))

	if !got {
		t.Errorf("ExpiredAt = %v, want true", got)
	}
}

// 条件: 登録から PermitLifetime の 1 ナノ秒前の時刻で判定する。
// 内容: 期限切れにならない。
func TestPermitExpiredAt_JustBeforeLifetime_IsNotExpired(t *testing.T) {
	permit := permitFor("u1", "203.0.113.7", now)

	got := permit.ExpiredAt(now.Add(allowlist.PermitLifetime - time.Nanosecond))

	if got {
		t.Errorf("ExpiredAt = %v, want false", got)
	}
}

// 条件: 2 件のうち 1 件の利用者に新しい IP と時刻の接続許可を渡す。
// 内容: 件数は 2 のまま、その利用者の要素だけが新しい値になる。
func TestPermitsWith_ExistingUser_ReplacesIPAndRegisteredAt(t *testing.T) {
	later := now.Add(time.Hour)
	permits := allowlist.Permits{permitFor("u1", "203.0.113.1", now), permitFor("u2", "203.0.113.2", now)}

	got := permits.With(permitFor("u2", "203.0.113.99", later))

	want := allowlist.Permits{permitFor("u1", "203.0.113.1", now), permitFor("u2", "203.0.113.99", later)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("With = %v, want %v", got, want)
	}
}

func fullPermits() allowlist.Permits {
	permits := allowlist.Permits{}
	for i := range allowlist.MaxPermits {
		registeredAt := now
		if i%2 == 0 {
			registeredAt = now.Add(-2 * allowlist.PermitLifetime) // 期限切れも件数に数える
		}
		permits = append(permits, permitFor("u"+strconv.Itoa(i), "203.0.113.7", registeredAt))
	}
	return permits
}

// 条件: 上限（期限切れを含む）まで埋まっていて、新規の利用者を加える。
// 内容: 加えられない。
func TestPermitsCanAdd_AtMaxForNewUser_IsFalse(t *testing.T) {
	permits := fullPermits()

	got := permits.CanAdd("new-user")

	if got {
		t.Errorf("CanAdd = %v, want false", got)
	}
}

// 条件: 上限まで埋まっていて、既に記録にある利用者が更新する。
// 内容: 件数が増えないので加えられる。
func TestPermitsCanAdd_AtMaxForExistingUser_IsTrue(t *testing.T) {
	permits := fullPermits()

	got := permits.CanAdd("u0")

	if !got {
		t.Errorf("CanAdd = %v, want true", got)
	}
}

// 条件: 期限内・紐づけあり、期限切れ・紐づけあり、期限内・紐づけなしの 3 件。
// 内容: 期限内・紐づけありの 1 件だけが残る。
func TestPermitsPruned_ExpiredAndUnlinked_KeepsOnlyValidLinked(t *testing.T) {
	valid := permitFor("linked-valid", "203.0.113.1", now)
	expired := permitFor("linked-expired", "203.0.113.2", now.Add(-allowlist.PermitLifetime))
	unlinked := permitFor("unlinked", "203.0.113.3", now)
	linked := map[string]struct{}{"linked-valid": {}, "linked-expired": {}}

	got := allowlist.Permits{valid, expired, unlinked}.Pruned(now, linked)

	want := allowlist.Permits{valid}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Pruned = %v, want %v", got, want)
	}
}

// 条件: 2 人が同じ IP を使っている。
// 内容: その IP の /32 が 1 つだけ返る。
func TestPermitsSources_SharedIP_ReturnsOnePrefix(t *testing.T) {
	permits := allowlist.Permits{permitFor("u1", "203.0.113.7", now), permitFor("u2", "203.0.113.7", now)}

	got := permits.Sources()

	want := []netip.Prefix{netip.MustParsePrefix("203.0.113.7/32")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Sources = %v, want %v", got, want)
	}
}

// 条件: 昇順でない IP（重複あり）の接続許可を渡す。
// 内容: 重複を除いた /32 が昇順で返る。
func TestPermitsSources_UnorderedIPs_ReturnsAscendingPrefixes(t *testing.T) {
	permits := allowlist.Permits{
		permitFor("u1", "203.0.113.9", now),
		permitFor("u2", "203.0.113.7", now),
		permitFor("u3", "203.0.113.9", now),
	}

	got := permits.Sources()

	want := []netip.Prefix{netip.MustParsePrefix("203.0.113.7/32"), netip.MustParsePrefix("203.0.113.9/32")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Sources = %v, want %v", got, want)
	}
}
