package allowlist_test

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"strconv"
	"testing"
	"time"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowlist/allowlisttest"
	"discord-minecraft-server/internal/lifecycle"
)

const (
	registerUserID   = "u1"
	registerEndpoint = "203.0.113.10:25565"
	runningTaskARN   = "arn:aws:ecs:test:task/1" // 稼働中の状態に必要な、値に意味のないタスク ARN
	hostPrefixBits   = 32                        // 1 つの IPv4 アドレスだけを表すプレフィックス長
)

var (
	oldIP         = netip.MustParseAddr("198.51.100.1")
	newIP         = netip.MustParseAddr("198.51.100.20")
	errFirewallIO = errors.New("firewall unavailable")
)

type registerFacts struct {
	Outcome   allowlist.Outcome
	Permits   allowlist.Permits
	Sources   []netip.Prefix
	TokenUsed bool
}

func runningState() lifecycle.State {
	return lifecycle.State{Status: lifecycle.StatusRunning, TaskARN: runningTaskARN, Endpoint: registerEndpoint}
}

// registerEnv は稼働中のサーバと、利用者 u1 の有効なトークン Token(1) を持つ環境である。
func registerEnv() *allowlisttest.Env {
	env := allowlisttest.NewEnv()
	env.Status.Seed(runningState())
	env.Tokens.Seed(allowlist.NewJoinToken(allowlisttest.Token(1), registerUserID, env.Clock.Now()))
	return env
}

func permitOf(user string, ip netip.Addr, at time.Time) allowlist.Permit {
	return allowlist.Permit{DiscordUserID: user, IP: ip, RegisteredAt: at}
}

func prefixes(ips ...netip.Addr) []netip.Prefix {
	out := []netip.Prefix{}
	for _, ip := range ips {
		out = append(out, netip.PrefixFrom(ip, hostPrefixBits))
	}
	return out
}

func executeRegister(env *allowlisttest.Env, token string) (allowlist.Registration, error) {
	return allowlist.NewRegisterAddress(env.Deps()).Execute(context.Background(), allowlist.RegisterRequest{Token: token, Source: newIP})
}

func factsOf(env *allowlisttest.Env, reg allowlist.Registration) registerFacts {
	token, _ := env.Tokens.Token(allowlisttest.Token(1))
	return registerFacts{reg.Outcome, env.Permits.Permits(), env.Firewall.Sources(), token.Used}
}

func assertRegister(t *testing.T, got, want registerFacts, err error) {
	t.Helper()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 稼働中に有効なリンクで新しい利用者が登録する。
// 内容: 記録と /32 のルールが増え、トークンは使用済みになり、接続先を返す。
func TestRegisterAddress_ValidLinkWhileRunning_RecordsPermitAndAllowsSource(t *testing.T) {
	env := registerEnv()

	reg, err := executeRegister(env, allowlisttest.Token(1))

	permit := permitOf(registerUserID, newIP, env.Clock.Now())
	got := struct {
		Registration allowlist.Registration
		Facts        registerFacts
	}{reg, factsOf(env, reg)}
	want := struct {
		Registration allowlist.Registration
		Facts        registerFacts
	}{
		allowlist.Registration{Outcome: allowlist.OutcomeRegistered, Permit: permit, Endpoint: registerEndpoint},
		registerFacts{allowlist.OutcomeRegistered, allowlist.Permits{permit}, prefixes(newIP), true},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 既に別の IP の記録がある利用者が登録する。
// 内容: 記録は 1 件のまま新しい IP と登録時刻に置き換わり、旧 IP のルールは取り消される。
func TestRegisterAddress_ExistingPermit_ReplacesAndRevokesOldIP(t *testing.T) {
	env := registerEnv()
	env.Permits.Seed(allowlist.Permits{permitOf(registerUserID, oldIP, env.Clock.Now().Add(-time.Hour))})
	env.Firewall.Seed(prefixes(oldIP)...)

	reg, err := executeRegister(env, allowlisttest.Token(1))

	got := factsOf(env, reg)
	want := registerFacts{allowlist.OutcomeRegistered, allowlist.Permits{permitOf(registerUserID, newIP, env.Clock.Now())}, prefixes(newIP), true}
	assertRegister(t, got, want, err)
}

// 条件: 旧 IP を他の利用者も使っている状態で登録する。
// 内容: 旧 IP のルールは共有されているので残る。
func TestRegisterAddress_OldIPSharedByOther_KeepsSharedRule(t *testing.T) {
	env := registerEnv()
	at := env.Clock.Now().Add(-time.Hour)
	env.Permits.Seed(allowlist.Permits{permitOf(registerUserID, oldIP, at), permitOf("u2", oldIP, at)})
	env.Firewall.Seed(prefixes(oldIP)...)

	reg, err := executeRegister(env, allowlisttest.Token(1))

	got := factsOf(env, reg)
	want := registerFacts{
		allowlist.OutcomeRegistered,
		allowlist.Permits{permitOf(registerUserID, newIP, env.Clock.Now()), permitOf("u2", oldIP, at)},
		prefixes(oldIP, newIP),
		true,
	}
	assertRegister(t, got, want, err)
}

// 条件: 同じ利用者が同じ IP で登録し直す。
// 内容: ルールは取り消さず、同じ 1 件のまま残る。
func TestRegisterAddress_SameUserSameIP_KeepsRuleWithoutRevoke(t *testing.T) {
	env := registerEnv()
	env.Permits.Seed(allowlist.Permits{permitOf(registerUserID, newIP, env.Clock.Now().Add(-time.Hour))})
	env.Firewall.Seed(prefixes(newIP)...)

	reg, err := executeRegister(env, allowlisttest.Token(1))

	got := struct {
		Facts   registerFacts
		Revoked []netip.Prefix
	}{factsOf(env, reg), env.Firewall.Revoked()}
	want := struct {
		Facts   registerFacts
		Revoked []netip.Prefix
	}{
		registerFacts{allowlist.OutcomeRegistered, allowlist.Permits{permitOf(registerUserID, newIP, env.Clock.Now())}, prefixes(newIP), true},
		[]netip.Prefix{},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 未発行・失効・使用済み・形の崩れたトークンで登録する。
// 内容: 無効なリンクとして拒み、記録もルールも変えない。
func TestRegisterAddress_InvalidLink_RejectsWithoutChanges(t *testing.T) {
	cases := []struct {
		name        string
		token       string
		wantLookups int // 形の崩れた値では保存先を引かない
		setup       func(env *allowlisttest.Env)
	}{
		{"not issued", allowlisttest.Token(2), 1, func(*allowlisttest.Env) {}},
		{"expired", allowlisttest.Token(1), 1, func(env *allowlisttest.Env) {
			env.Tokens.Seed(allowlist.NewJoinToken(allowlisttest.Token(1), registerUserID, env.Clock.Now().Add(-2*allowlist.TokenLifetime)))
		}},
		{"used", allowlisttest.Token(1), 1, func(env *allowlisttest.Env) {
			token := allowlist.NewJoinToken(allowlisttest.Token(1), registerUserID, env.Clock.Now())
			token.Used = true
			env.Tokens.Seed(token)
		}},
		{"malformed", "../x", 0, func(*allowlisttest.Env) {}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := registerEnv()
			tc.setup(env)
			stored, _ := env.Tokens.Token(allowlisttest.Token(1))

			reg, err := executeRegister(env, tc.token)

			got := struct {
				Facts   registerFacts
				Lookups int
			}{factsOf(env, reg), env.Tokens.Lookups()}
			want := struct {
				Facts   registerFacts
				Lookups int
			}{registerFacts{allowlist.OutcomeLinkInvalid, allowlist.Permits{}, []netip.Prefix{}, stored.Used}, tc.wantLookups}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v (err %v), want %+v", got, err, want)
			}
		})
	}
}

// 条件: 同じリンクで 2 回登録する。
// 内容: 2 回目は無効なリンクとして拒まれる。
func TestRegisterAddress_SameTokenTwice_SecondIsInvalid(t *testing.T) {
	env := registerEnv()
	first, err := executeRegister(env, allowlisttest.Token(1))
	if err != nil || first.Outcome != allowlist.OutcomeRegistered {
		t.Fatalf("first registration: got %v (err %v), want Registered", first.Outcome, err)
	}

	reg, err := executeRegister(env, allowlisttest.Token(1))

	if err != nil || reg.Outcome != allowlist.OutcomeLinkInvalid {
		t.Errorf("got %v (err %v), want LinkInvalid", reg.Outcome, err)
	}
}

// 条件: 確認のあと、使用済みにする直前に別の利用者が同じリンクを使い切る。
// 内容: 無効なリンクとして拒み、記録は変えない。
func TestRegisterAddress_UsedConcurrently_IsInvalid(t *testing.T) {
	env := registerEnv()
	env.Tokens.UsedConcurrentlyBeforeMarkUsed(allowlisttest.Token(1))

	reg, err := executeRegister(env, allowlisttest.Token(1))

	got := factsOf(env, reg)
	want := registerFacts{allowlist.OutcomeLinkInvalid, allowlist.Permits{}, []netip.Prefix{}, true}
	assertRegister(t, got, want, err)
}

// 条件: サーバが停止中・起動中・停止処理中のときに有効なリンクで登録する。
// 内容: 稼働中でないと拒み、トークンは使用済みにせず、記録もルールも変えない。
func TestRegisterAddress_NotRunning_RejectsAndKeepsTokenUsable(t *testing.T) {
	cases := []struct {
		name   string
		status lifecycle.Status
	}{
		{"stopped", lifecycle.StatusStopped},
		{"starting", lifecycle.StatusStarting},
		{"stopping", lifecycle.StatusStopping},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := registerEnv()
			env.Status.Seed(lifecycle.State{Status: tc.status})

			reg, err := executeRegister(env, allowlisttest.Token(1))

			got := factsOf(env, reg)
			want := registerFacts{allowlist.OutcomeServerNotRunning, allowlist.Permits{}, []netip.Prefix{}, false}
			assertRegister(t, got, want, err)
		})
	}
}

func maxedPermits(now time.Time) allowlist.Permits {
	permits := allowlist.Permits{}
	for n := range allowlist.MaxPermits {
		ip := netip.AddrFrom4([4]byte{192, 0, 2, byte(n + 1)})
		permits = append(permits, permitOf("other-"+strconv.Itoa(n), ip, now.Add(-2*allowlist.PermitLifetime)))
	}
	return permits
}

// 条件: 期限切れを含めて上限の件数がある状態で、新しい利用者が登録する。
// 内容: 上限到達として拒み、記録は変えず、トークンは使用済みになる。
func TestRegisterAddress_AtMaxForNewUser_RejectsLimitReached(t *testing.T) {
	env := registerEnv()
	full := maxedPermits(env.Clock.Now())
	env.Permits.Seed(full)

	reg, err := executeRegister(env, allowlisttest.Token(1))

	got := factsOf(env, reg)
	want := registerFacts{allowlist.OutcomeLimitReached, full, []netip.Prefix{}, true}
	assertRegister(t, got, want, err)
}

// 条件: 上限の件数がある状態で、既に記録のある利用者が登録する。
// 内容: 件数が増えないので置き換えて成功し、60 件のままになる。
func TestRegisterAddress_AtMaxForExistingUser_Replaces(t *testing.T) {
	env := registerEnv()
	full := maxedPermits(env.Clock.Now())
	full[0].DiscordUserID = registerUserID
	env.Permits.Seed(full)

	reg, err := executeRegister(env, allowlisttest.Token(1))

	got := factsOf(env, reg)
	replaced := full.With(permitOf(registerUserID, newIP, env.Clock.Now()))
	want := registerFacts{allowlist.OutcomeRegistered, replaced, prefixes(newIP), true}
	assertRegister(t, got, want, err)
	if len(got.Permits) != allowlist.MaxPermits {
		t.Errorf("got %d permits, want %d", len(got.Permits), allowlist.MaxPermits)
	}
}

// 条件: 記録の保存後に Security Group への追加が失敗する。
// 内容: エラーを返し、記録は戻さない（fail closed）。
func TestRegisterAddress_FirewallFails_ReturnsErrorAfterRecording(t *testing.T) {
	env := registerEnv()
	env.Firewall.Fail(errFirewallIO)

	_, err := executeRegister(env, allowlisttest.Token(1))

	got := env.Permits.Permits()
	want := allowlist.Permits{permitOf(registerUserID, newIP, env.Clock.Now())}
	if !errors.Is(err, errFirewallIO) || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v with %v", got, err, want, errFirewallIO)
	}
}
