package allowlist_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowlist/allowlisttest"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/whitelist"
)

const (
	issueUserID = "u1"
	issueLink   = "https://join.example.test/join/"
)

type issueFacts struct {
	Reply  lifecycle.Reply
	Tokens []allowlist.JoinToken
}

// savedTokens は TokenSource が順に返す Token(1)..Token(count) のうち、保存されているものを返す。
func savedTokens(env *allowlisttest.Env, count int) []allowlist.JoinToken {
	tokens := []allowlist.JoinToken{}
	for n := 1; n <= count; n++ {
		if token, ok := env.Tokens.Token(allowlisttest.Token(n)); ok {
			tokens = append(tokens, token)
		}
	}
	return tokens
}

func linkedEnv(status lifecycle.Status) *allowlisttest.Env {
	env := allowlisttest.NewEnv()
	env.Links.Seed(whitelist.List{{UUID: "uuid-1", Name: "steve", DiscordUserID: issueUserID}})
	env.Status.Seed(lifecycle.State{Status: status})
	return env
}

func issueTokenFor(n int, issuedAt time.Time) allowlist.JoinToken {
	return allowlist.JoinToken{
		Value:         allowlisttest.Token(n),
		DiscordUserID: issueUserID,
		ExpiresAt:     issuedAt.Add(allowlist.TokenLifetime),
	}
}

func executeIssue(env *allowlisttest.Env) (lifecycle.Reply, error) {
	return allowlist.NewIssueLink(env.Deps()).Execute(context.Background(), allowlist.IssueRequest{DiscordUserID: issueUserID})
}

// 条件: 紐づけのない利用者が、停止中・稼働中のそれぞれで実行する。
// 内容: どの状態でも登録が必要と応答し、トークンは発行しない。
func TestIssueLink_Unlinked_RepliesRegistrationRequiredInAnyState(t *testing.T) {
	cases := []struct {
		name   string
		status lifecycle.Status
	}{
		{"stopped", lifecycle.StatusStopped},
		{"running", lifecycle.StatusRunning},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := allowlisttest.NewEnv()
			env.Status.Seed(lifecycle.State{Status: tc.status})

			reply, err := executeIssue(env)

			got := issueFacts{reply, savedTokens(env, 1)}
			want := issueFacts{lifecycle.Reply{Text: allowlist.MsgLinkRequired}, []allowlist.JoinToken{}}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v (err %v), want %+v", got, err, want)
			}
		})
	}
}

// 条件: 紐づけのある利用者が、稼働中以外の状態で実行する。
// 内容: 状態に応じた案内を応答し、トークンは発行しない。
func TestIssueLink_LinkedNotRunning_RepliesGuideWithoutToken(t *testing.T) {
	cases := []struct {
		name   string
		status lifecycle.Status
		text   string
	}{
		{"stopped", lifecycle.StatusStopped, allowlist.MsgJoinWhileStopped},
		{"starting", lifecycle.StatusStarting, allowlist.MsgJoinWhileStarting},
		{"stopping", lifecycle.StatusStopping, allowlist.MsgJoinWhileStopping},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := linkedEnv(tc.status)

			reply, err := executeIssue(env)

			got := issueFacts{reply, savedTokens(env, 1)}
			want := issueFacts{lifecycle.Reply{Text: tc.text}, []allowlist.JoinToken{}}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v (err %v), want %+v", got, err, want)
			}
		})
	}
}

// 条件: 紐づけのある利用者が、稼働中に、有効な接続許可を持って実行する。
// 内容: リンクと現在の接続許可を応答し、使い切りのトークンを有効期間つきで保存する。
func TestIssueLink_LinkedRunningWithValidPermit_RepliesLinkAndPermit(t *testing.T) {
	env := linkedEnv(lifecycle.StatusRunning)
	issuedAt := env.Clock.Now()
	permit := permitFor(issueUserID, "203.0.113.7", issuedAt.Add(-time.Hour))
	env.Permits.Seed(allowlist.Permits{permit})

	reply, err := executeIssue(env)

	got := issueFacts{reply, savedTokens(env, 1)}
	want := issueFacts{
		lifecycle.Reply{Text: allowlist.MsgJoinLink(issueLink+allowlisttest.Token(1), &permit)},
		[]allowlist.JoinToken{issueTokenFor(1, issuedAt)},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 紐づけのある利用者が、稼働中に、接続許可を持たずに実行する。
// 内容: 有効な接続許可なしとしてリンクを応答する。
func TestIssueLink_LinkedRunningWithoutPermit_ShowsNoValidPermit(t *testing.T) {
	env := linkedEnv(lifecycle.StatusRunning)

	reply, err := executeIssue(env)

	got := issueFacts{reply, savedTokens(env, 1)}
	want := issueFacts{
		lifecycle.Reply{Text: allowlist.MsgJoinLink(issueLink+allowlisttest.Token(1), nil)},
		[]allowlist.JoinToken{issueTokenFor(1, env.Clock.Now())},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

// 条件: 登録からちょうど PermitLifetime 経った接続許可を持つ利用者が実行する。
// 内容: 期限切れとして扱い、有効な接続許可なしと応答する。
func TestIssueLink_PermitExactlyAtLifetime_ShowsNoValidPermit(t *testing.T) {
	env := linkedEnv(lifecycle.StatusRunning)
	issuedAt := env.Clock.Now()
	env.Permits.Seed(allowlist.Permits{permitFor(issueUserID, "203.0.113.7", issuedAt.Add(-allowlist.PermitLifetime))})

	reply, err := executeIssue(env)

	want := lifecycle.Reply{Text: allowlist.MsgJoinLink(issueLink+allowlisttest.Token(1), nil)}
	if err != nil || !reflect.DeepEqual(reply, want) {
		t.Errorf("got %+v (err %v), want %+v", reply, err, want)
	}
}

// 条件: 稼働中に同じ利用者が 2 回続けて実行する。
// 内容: 異なる 2 つのトークンが発行され、どちらも使える。
func TestIssueLink_RunTwice_IssuesTwoUsableTokens(t *testing.T) {
	env := linkedEnv(lifecycle.StatusRunning)
	issuedAt := env.Clock.Now()
	useCase := allowlist.NewIssueLink(env.Deps())
	request := allowlist.IssueRequest{DiscordUserID: issueUserID}
	_, firstErr := useCase.Execute(context.Background(), request)

	_, secondErr := useCase.Execute(context.Background(), request)

	type facts struct {
		Errs   [2]error
		Tokens []allowlist.JoinToken
		Usable []bool
	}
	tokens := savedTokens(env, 2)
	got := facts{[2]error{firstErr, secondErr}, tokens, []bool{tokens[0].UsableAt(issuedAt), tokens[1].UsableAt(issuedAt)}}
	want := facts{
		[2]error{nil, nil},
		[]allowlist.JoinToken{issueTokenFor(1, issuedAt), issueTokenFor(2, issuedAt)},
		[]bool{true, true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: UTC 20:00（日本時間では翌日）に登録した接続許可の有効期限を整形する。
// 内容: 日本時間の日付で表示する。
func TestFormatExpiryDate_UTCEveningRegistration_ShowsJSTDate(t *testing.T) {
	expiresAt := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC).Add(allowlist.PermitLifetime)

	got := allowlist.FormatExpiryDate(expiresAt)

	if want := "2027年3月4日"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
