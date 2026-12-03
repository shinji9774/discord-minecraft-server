package allowlist_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowlist/allowlisttest"
)

type checkFacts struct {
	Valid   bool
	Lookups int
}

// 条件: 空文字列・パス区切りを含む値・42 文字の値を確認する。
// 内容: 無効と答え、トークンの保存先を引かない。
func TestCheckLink_MalformedToken_IsInvalidWithoutLookup(t *testing.T) {
	cases := []struct {
		name  string
		token string
	}{
		{"empty", ""},
		{"path traversal", "../x"},
		{"42 characters", strings.Repeat("a", 42)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := allowlisttest.NewEnv()

			valid, err := allowlist.NewCheckLink(env.Deps()).Execute(context.Background(), tc.token)

			got := checkFacts{valid, env.Tokens.Lookups()}
			want := checkFacts{false, 0}
			if err != nil || got != want {
				t.Errorf("got %+v (err %v), want %+v", got, err, want)
			}
		})
	}
}

// 条件: 有効・未発行・失効・使用済みのそれぞれのトークンを確認する。
// 内容: 有効なものだけ true と答え、どの場合も使用済みの印は変わらない。
func TestCheckLink_EachTokenState_ReportsValidity(t *testing.T) {
	now := allowlisttest.NewEnv().Clock.Now()
	valid := allowlist.NewJoinToken(allowlisttest.Token(1), registerUserID, now)
	expired := allowlist.NewJoinToken(allowlisttest.Token(1), registerUserID, now.Add(-2*allowlist.TokenLifetime))
	used := valid
	used.Used = true
	cases := []struct {
		name     string
		seed     *allowlist.JoinToken
		wantOK   bool
		wantUsed bool
	}{
		{"valid", &valid, true, false},
		{"not issued", nil, false, false},
		{"expired", &expired, false, false},
		{"used", &used, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := allowlisttest.NewEnv()
			if tc.seed != nil {
				env.Tokens.Seed(*tc.seed)
			}

			ok, err := allowlist.NewCheckLink(env.Deps()).Execute(context.Background(), allowlisttest.Token(1))

			stored, _ := env.Tokens.Token(allowlisttest.Token(1))
			got := struct {
				Valid bool
				Used  bool
			}{ok, stored.Used}
			want := struct {
				Valid bool
				Used  bool
			}{tc.wantOK, tc.wantUsed}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v (err %v), want %+v", got, err, want)
			}
		})
	}
}
