package allowlist_test

import (
	"strings"
	"testing"
	"time"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowlist/allowlisttest"
)

// 条件: 発行直後、TokenLifetime ちょうど後、使用済みの 3 つの状態で判定する。
// 内容: 発行直後だけ使える。
func TestJoinTokenUsableAt_EachState_ReportsUsable(t *testing.T) {
	fresh := allowlist.NewJoinToken(allowlisttest.Token(1), "u1", now)
	used := fresh
	used.Used = true
	tests := []struct {
		name  string
		token allowlist.JoinToken
		at    time.Time
		want  bool
	}{
		{"発行直後", fresh, now, true},
		{"TokenLifetime ちょうど", fresh, now.Add(allowlist.TokenLifetime), false},
		{"使用済み", used, now, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.token.UsableAt(tc.at)

			if got != tc.want {
				t.Errorf("UsableAt = %v, want %v", got, tc.want)
			}
		})
	}
}

// 条件: 整形式、空、パス区切り、42 文字、使えない文字を含む 43 文字を渡す。
// 内容: 43 文字の URL 安全 Base64 だけが true になる。
func TestIsWellFormedToken_EachInput_ReportsShape(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{"整形式", allowlisttest.Token(1), true},
		{"空", "", false},
		{"パス区切り", "../x", false},
		{"42 文字", strings.Repeat("a", 42), false},
		{"+ を含む 43 文字", strings.Repeat("a", 42) + "+", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := allowlist.IsWellFormedToken(tc.value)

			if got != tc.want {
				t.Errorf("IsWellFormedToken(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

// 条件: 乱数のトークン源から 2 回続けて取る。
// 内容: どちらも整形式で、互いに異なる。
func TestCryptoTokenSourceNewToken_Twice_ReturnsDistinctWellFormedTokens(t *testing.T) {
	source := allowlist.CryptoTokenSource{}

	first, err1 := source.NewToken()
	second, err2 := source.NewToken()

	type facts struct {
		Errors     [2]error
		WellFormed [2]bool
		Distinct   bool
	}
	got := facts{[2]error{err1, err2}, [2]bool{allowlist.IsWellFormedToken(first), allowlist.IsWellFormedToken(second)}, first != second}
	want := facts{[2]error{}, [2]bool{true, true}, true}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
