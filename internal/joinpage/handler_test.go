package joinpage_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowlist/allowlisttest"
	"discord-minecraft-server/internal/joinpage"
	"discord-minecraft-server/internal/lifecycle"
)

const (
	joinUserID     = "u1"
	joinEndpoint   = "203.0.113.10:25565"
	runningTaskARN = "arn:aws:ecs:test:task/1" // 稼働中の状態に必要な、値に意味のないタスク ARN
	sourceIPText   = "203.0.113.7"
	hostPrefixBits = 32 // 1 つの IPv4 アドレスだけを表すプレフィックス長
	markupEndpoint = "<b>host</b>:25565"
	limitMessage   = "登録できる上限に達しました。管理者に連絡してください。"
)

var errInjected = errors.New("injected failure")

var wantHeaders = map[string]string{
	"content-type":            "text/html; charset=utf-8",
	"cache-control":           "no-store",
	"referrer-policy":         "no-referrer",
	"content-security-policy": "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
}

type pageFacts struct {
	Status  int
	Headers map[string]string
}

// joinEnv は稼働中のサーバと、利用者 u1 の有効なトークン Token(1) を持つ環境である。
func joinEnv() *allowlisttest.Env {
	env := allowlisttest.NewEnv()
	env.Status.Seed(lifecycle.State{Status: lifecycle.StatusRunning, TaskARN: runningTaskARN, Endpoint: joinEndpoint})
	env.Tokens.Seed(allowlist.NewJoinToken(allowlisttest.Token(1), joinUserID, env.Clock.Now()))
	return env
}

func request(method, sourceIP string) events.APIGatewayV2HTTPRequest {
	return events.APIGatewayV2HTTPRequest{
		PathParameters: map[string]string{"token": allowlisttest.Token(1)},
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{Method: method, SourceIP: sourceIP},
		},
	}
}

func handle(env *allowlisttest.Env, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	deps := env.Deps()
	deps.Logger = slog.New(slog.DiscardHandler)
	return joinpage.NewHandler(allowlist.NewCheckLink(deps), allowlist.NewRegisterAddress(deps), deps.Logger).
		Handle(context.Background(), req)
}

func factsOf(resp events.APIGatewayV2HTTPResponse) pageFacts {
	return pageFacts{resp.StatusCode, resp.Headers}
}

func assertPage(t *testing.T, resp events.APIGatewayV2HTTPResponse, err error, wantStatus int) {
	t.Helper()
	want := pageFacts{wantStatus, wantHeaders}
	if got := factsOf(resp); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (err %v), want %+v", got, err, want)
	}
}

func assertBodyContains(t *testing.T, body string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(body, fragment) {
			t.Errorf("body does not contain %q:\n%s", fragment, body)
		}
	}
}

func assertBodyNotContains(t *testing.T, body string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if strings.Contains(body, fragment) {
			t.Errorf("body contains %q:\n%s", fragment, body)
		}
	}
}

func tokenUsed(env *allowlisttest.Env) bool {
	token, _ := env.Tokens.Token(allowlisttest.Token(1))
	return token.Used
}

func prefixOf(ip string) netip.Prefix {
	return netip.PrefixFrom(netip.MustParseAddr(ip), hostPrefixBits)
}

// 条件: 有効なリンクを GET で開く。
// 内容: 200 で送信元 IP と POST のフォームを表示し、トークンは使用済みにしない。
func TestHandle_GetValidLink_ShowsSourceIPAndPostForm(t *testing.T) {
	env := joinEnv()

	resp, err := handle(env, request(http.MethodGet, sourceIPText))

	assertPage(t, resp, err, http.StatusOK)
	assertBodyContains(t, resp.Body, sourceIPText, `method="post"`)
	if tokenUsed(env) {
		t.Error("token was used by GET")
	}
}

// 条件: 発行していないリンクを GET で開く。
// 内容: 404 を返す。
func TestHandle_GetInvalidLink_Returns404(t *testing.T) {
	env := allowlisttest.NewEnv()

	resp, err := handle(env, request(http.MethodGet, sourceIPText))

	assertPage(t, resp, err, http.StatusNotFound)
	assertBodyContains(t, resp.Body, "/mc join")
}

// 条件: 稼働中に有効なリンクへ POST する。
// 内容: 200 で登録した IP・有効期限（日本時間の日付）・接続先を表示する。
func TestHandle_PostValidLink_ShowsRegisteredIPExpiryAndEndpoint(t *testing.T) {
	env := joinEnv()

	resp, err := handle(env, request(http.MethodPost, sourceIPText))

	expiry := allowlist.FormatExpiryDate(env.Clock.Now().Add(allowlist.PermitLifetime))
	assertPage(t, resp, err, http.StatusOK)
	assertBodyContains(t, resp.Body, sourceIPText, expiry, joinEndpoint)
}

// 条件: サーバが稼働中でないときに有効なリンクへ POST する。
// 内容: 409 を返し、トークンは使用済みにしない。
func TestHandle_PostNotRunning_Returns409AndKeepsToken(t *testing.T) {
	env := joinEnv()
	env.Status.Seed(lifecycle.State{Status: lifecycle.StatusStopped})

	resp, err := handle(env, request(http.MethodPost, sourceIPText))

	assertPage(t, resp, err, http.StatusConflict)
	if tokenUsed(env) {
		t.Error("token was used while the server was not running")
	}
}

// 条件: 接続許可が上限の件数ある状態で、新しい利用者が POST する。
// 内容: 409 で上限に達した旨の固定文を表示する。
func TestHandle_PostAtLimit_Returns409WithLimitMessage(t *testing.T) {
	env := joinEnv()
	env.Permits.Seed(maxedPermits(env.Clock.Now()))

	resp, err := handle(env, request(http.MethodPost, sourceIPText))

	assertPage(t, resp, err, http.StatusConflict)
	assertBodyContains(t, resp.Body, limitMessage)
}

func maxedPermits(now time.Time) allowlist.Permits {
	permits := allowlist.Permits{}
	for n := range allowlist.MaxPermits {
		ip := netip.AddrFrom4([4]byte{192, 0, 2, byte(n + 1)})
		permits = append(permits, allowlist.Permit{DiscordUserID: "other-" + strconv.Itoa(n), IP: ip, RegisteredAt: now})
	}
	return permits
}

// 条件: 送信元が IPv6 で GET と POST を行う。
// 内容: どちらも 400 を返し、トークンは使用済みにしない。
func TestHandle_NonIPv4Source_Returns400WithoutUsingToken(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			env := joinEnv()

			resp, err := handle(env, request(method, "2001:db8::1"))

			assertPage(t, resp, err, http.StatusBadRequest)
			if tokenUsed(env) {
				t.Error("token was used for a non-IPv4 source")
			}
		})
	}
}

// 条件: 送信元が IPv4 射影の IPv6 表記（::ffff:203.0.113.7）で POST する。
// 内容: 素の IPv4 の /32 を Security Group に登録する。
func TestHandle_PostMappedIPv4Source_RegistersPlainIPv4(t *testing.T) {
	env := joinEnv()

	resp, err := handle(env, request(http.MethodPost, "::ffff:203.0.113.7"))

	assertPage(t, resp, err, http.StatusOK)
	if got, want := env.Firewall.Sources(), []netip.Prefix{prefixOf(sourceIPText)}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// 条件: X-Forwarded-For に別の IP を付けて POST する。
// 内容: ヘッダは読まず、requestContext の送信元を登録する。
func TestHandle_ForwardedForHeader_IsIgnored(t *testing.T) {
	env := joinEnv()
	req := request(http.MethodPost, sourceIPText)
	req.Headers = map[string]string{"X-Forwarded-For": "198.51.100.1"}

	resp, err := handle(env, req)

	assertPage(t, resp, err, http.StatusOK)
	if got, want := env.Firewall.Sources(), []netip.Prefix{prefixOf(sourceIPText)}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// 条件: Security Group の更新が失敗する状態で POST する。
// 内容: 500 のページを返し、Lambda のエラーは返さない。
func TestHandle_UseCaseFails_Returns500AndNoLambdaError(t *testing.T) {
	env := joinEnv()
	env.Firewall.Fail(errInjected)

	resp, err := handle(env, request(http.MethodPost, sourceIPText))

	assertPage(t, resp, err, http.StatusInternalServerError)
	assertBodyContains(t, resp.Body, "/mc join")
}

// 条件: 発行していないリンクへ POST する。
// 内容: 404 で `/mc join` の再実行を促す。
func TestHandle_PostInvalidLink_Returns404(t *testing.T) {
	env := allowlisttest.NewEnv()

	resp, err := handle(env, request(http.MethodPost, sourceIPText))

	assertPage(t, resp, err, http.StatusNotFound)
	assertBodyContains(t, resp.Body, "/mc join")
}

// 条件: 有効なリンクへ GET と POST 以外のメソッド（PUT）で要求する。
// 内容: 404 を返し、トークンは使用済みにしない。
func TestHandle_OtherMethod_Returns404(t *testing.T) {
	env := joinEnv()

	resp, err := handle(env, request(http.MethodPut, sourceIPText))

	assertPage(t, resp, err, http.StatusNotFound)
	if tokenUsed(env) {
		t.Error("token was used by an unsupported method")
	}
}

// 条件: 有効なリンクの確認ページを GET で開く。
// 内容: 本文にトークンの値を含めない。
func TestHandle_GetValidLink_DoesNotShowToken(t *testing.T) {
	env := joinEnv()

	resp, err := handle(env, request(http.MethodGet, sourceIPText))

	assertPage(t, resp, err, http.StatusOK)
	assertBodyNotContains(t, resp.Body, allowlisttest.Token(1))
}

// 条件: 接続先にマークアップを含む値が入った状態で登録する。
// 内容: 本文にはそのまま出ず、エスケープされた形で出る。
func TestHandle_PostEndpointWithMarkup_EscapesIt(t *testing.T) {
	env := joinEnv()
	env.Status.Seed(lifecycle.State{Status: lifecycle.StatusRunning, TaskARN: runningTaskARN, Endpoint: markupEndpoint})

	resp, err := handle(env, request(http.MethodPost, sourceIPText))

	assertPage(t, resp, err, http.StatusOK)
	assertBodyContains(t, resp.Body, "&lt;b&gt;")
	assertBodyNotContains(t, resp.Body, markupEndpoint)
}
