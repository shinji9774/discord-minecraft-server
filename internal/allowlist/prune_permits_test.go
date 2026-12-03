package allowlist_test

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowlist/allowlisttest"
	"discord-minecraft-server/internal/whitelist"
)

const (
	pruneUserA = "user-a"
	pruneUserB = "user-b"
	pruneUserC = "user-c"
)

var (
	pruneIPA   = netip.MustParseAddr("198.51.100.1")
	pruneIPB   = netip.MustParseAddr("198.51.100.2")
	pruneIPC   = netip.MustParseAddr("198.51.100.3")
	openToAll  = netip.MustParsePrefix("0.0.0.0/0")
	pruneNames = map[string]string{pruneUserA: "alice", pruneUserB: "bob"}
)

type pruneFacts struct {
	Permits allowlist.Permits
	Sources []netip.Prefix
}

// pruneEnv は、指定した利用者が紐づけ済みの環境である。
func pruneEnv(linkedUsers ...string) *allowlisttest.Env {
	env := allowlisttest.NewEnv()
	list := whitelist.List{}
	for _, user := range linkedUsers {
		list = append(list, whitelist.Entry{UUID: "uuid-" + user, Name: pruneNames[user], DiscordUserID: user})
	}
	env.Links.Seed(list)
	return env
}

func executePrune(env *allowlisttest.Env) error {
	return allowlist.NewPrunePermits(env.Deps()).Prune(context.Background())
}

func pruneFactsOf(env *allowlisttest.Env) pruneFacts {
	return pruneFacts{env.Permits.Permits(), env.Firewall.Sources()}
}

// 条件: 期限内で紐づけあり（A）、期限切れ（B）、紐づけなし（C）の記録があり、3 つともルールがある。
// 内容: 記録は A だけになり、ルールも A の /32 だけになる。
func TestPrune_ExpiredAndUnlinked_RemovesThemAndTheirRules(t *testing.T) {
	env := pruneEnv(pruneUserA, pruneUserB)
	now := env.Clock.Now()
	a := permitOf(pruneUserA, pruneIPA, now.Add(-time.Hour))
	b := permitOf(pruneUserB, pruneIPB, now.Add(-2*allowlist.PermitLifetime))
	c := permitOf(pruneUserC, pruneIPC, now.Add(-time.Hour))
	env.Permits.Seed(allowlist.Permits{a, b, c})
	env.Firewall.Seed(prefixes(pruneIPA, pruneIPB, pruneIPC)...)

	err := executePrune(env)

	got := pruneFactsOf(env)
	want := pruneFacts{allowlist.Permits{a}, prefixes(pruneIPA)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 登録からちょうど PermitLifetime 経った記録と、その 1 ns 前の記録がある。
// 内容: ちょうどの記録は消え、1 ns 前の記録は残る。
func TestPrune_BoundaryAtLifetime_RemovesExactAndKeepsJustBefore(t *testing.T) {
	env := pruneEnv(pruneUserA, pruneUserB)
	now := env.Clock.Now()
	exact := permitOf(pruneUserA, pruneIPA, now.Add(-allowlist.PermitLifetime))
	justBefore := permitOf(pruneUserB, pruneIPB, now.Add(-allowlist.PermitLifetime+time.Nanosecond))
	env.Permits.Seed(allowlist.Permits{exact, justBefore})

	err := executePrune(env)

	got := pruneFactsOf(env)
	want := pruneFacts{allowlist.Permits{justBefore}, prefixes(pruneIPB)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 記録に無い 0.0.0.0/0 のルールが Security Group に残っている。
// 内容: そのルールは取り消され、ルールは記録由来だけになる。
func TestPrune_PreexistingOpenRule_RevokesIt(t *testing.T) {
	env := pruneEnv(pruneUserA)
	a := permitOf(pruneUserA, pruneIPA, env.Clock.Now())
	env.Permits.Seed(allowlist.Permits{a})
	env.Firewall.Seed(openToAll, netip.PrefixFrom(pruneIPA, hostPrefixBits))

	err := executePrune(env)

	got := pruneFactsOf(env)
	want := pruneFacts{allowlist.Permits{a}, prefixes(pruneIPA)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 記録はあるが Security Group にルールが無い。
// 内容: 次の起動時の同期で、記録どおりのルールが足される。
func TestPrune_MissingRule_AddsIt(t *testing.T) {
	env := pruneEnv(pruneUserA)
	a := permitOf(pruneUserA, pruneIPA, env.Clock.Now())
	env.Permits.Seed(allowlist.Permits{a})

	err := executePrune(env)

	got := pruneFactsOf(env)
	want := pruneFacts{allowlist.Permits{a}, prefixes(pruneIPA)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 期限内で紐づけのある 2 人が同じ IP を持ち、Security Group にルールが無い。
// 内容: 記録は 2 件とも残り、その IP の /32 が 1 つだけ足される。
func TestPrune_SharedIP_KeepsOneRule(t *testing.T) {
	env := pruneEnv(pruneUserA, pruneUserB)
	now := env.Clock.Now()
	a := permitOf(pruneUserA, pruneIPA, now)
	b := permitOf(pruneUserB, pruneIPA, now)
	env.Permits.Seed(allowlist.Permits{a, b})

	err := executePrune(env)

	got := pruneFactsOf(env)
	want := pruneFacts{allowlist.Permits{a, b}, prefixes(pruneIPA)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 2 人が同じ IP を持ち、片方だけ期限切れで、ルールは 1 つある。
// 内容: 期限内の利用者が使っているので、その IP のルールは残る。
func TestPrune_SharedIPWithOneExpired_KeepsRule(t *testing.T) {
	env := pruneEnv(pruneUserA, pruneUserB)
	now := env.Clock.Now()
	a := permitOf(pruneUserA, pruneIPA, now)
	b := permitOf(pruneUserB, pruneIPA, now.Add(-2*allowlist.PermitLifetime))
	env.Permits.Seed(allowlist.Permits{a, b})
	env.Firewall.Seed(prefixes(pruneIPA)...)

	err := executePrune(env)

	got := pruneFactsOf(env)
	want := pruneFacts{allowlist.Permits{a}, prefixes(pruneIPA)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: ルール数の上限が 1 で、記録に無いルールが 1 つあり、記録の IP にはルールが無い。
// 内容: 取り消しを先に行うので上限を超えず、成功してルールは記録の IP だけになる。
func TestPrune_AtRuleLimit_RevokesBeforeAllowing(t *testing.T) {
	env := pruneEnv(pruneUserA)
	a := permitOf(pruneUserA, pruneIPA, env.Clock.Now())
	env.Permits.Seed(allowlist.Permits{a})
	env.Firewall.Seed(prefixes(pruneIPB)...)
	env.Firewall.Limit(1)

	err := executePrune(env)

	got := pruneFactsOf(env)
	want := pruneFacts{allowlist.Permits{a}, prefixes(pruneIPA)}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: Security Group の操作が失敗する。
// 内容: エラーを返す。
func TestPrune_FirewallFails_ReturnsError(t *testing.T) {
	env := pruneEnv(pruneUserA)
	env.Permits.Seed(allowlist.Permits{permitOf(pruneUserA, pruneIPA, env.Clock.Now())})
	env.Firewall.Fail(errFirewallIO)

	err := executePrune(env)

	if !errors.Is(err, errFirewallIO) {
		t.Errorf("got err %v, want %v", err, errFirewallIO)
	}
}
