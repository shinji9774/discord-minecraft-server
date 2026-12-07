package ingress_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"testing"

	"github.com/aws/aws-lambda-go/events"

	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/help"
	"discord-minecraft-server/internal/ingress"
)

const (
	timestamp     = "1764500000"
	applicationID = "111"
	token         = "interaction-token"
	channelID     = "222"
	guildID       = "333"
	userID        = "444"
)

// recordingInvoker は worker に渡した payload を記録する fake。
type recordingInvoker struct {
	payloads [][]byte
	err      error
}

func (r *recordingInvoker) InvokeAsync(_ context.Context, payload []byte) error {
	if r.err != nil {
		return r.err
	}
	r.payloads = append(r.payloads, payload)
	return nil
}

func (r *recordingInvoker) invocations(t *testing.T) []command.Invocation {
	t.Helper()
	var out []command.Invocation
	for _, p := range r.payloads {
		var inv command.Invocation
		if err := json.Unmarshal(p, &inv); err != nil {
			t.Fatalf("payload is not an Invocation: %v", err)
		}
		out = append(out, inv)
	}
	return out
}

type ingressFacts struct {
	Status      int
	Body        string
	Invocations []command.Invocation
}

func newKeys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func signedRequest(priv ed25519.PrivateKey, body string) events.LambdaFunctionURLRequest {
	sig := ed25519.Sign(priv, []byte(timestamp+body))
	return events.LambdaFunctionURLRequest{
		Headers: map[string]string{
			"x-signature-ed25519":   hexString(sig),
			"x-signature-timestamp": timestamp,
		},
		Body: body,
	}
}

func hexString(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&0x0f])
	}
	return string(out)
}

func commandBody(subcommand string) string {
	return commandBodyWithData(`{"name":"mc","options":[{"name":"` + subcommand + `","type":1}]}`)
}

func commandBodyWithData(data string) string {
	return `{"type":2,"application_id":"` + applicationID + `","token":"` + token +
		`","channel_id":"` + channelID + `","guild_id":"` + guildID +
		`","member":{"user":{"id":"` + userID + `"}},"data":` + data + `}`
}

// ephemeralMessageBody は実行者だけに見える通常メッセージ応答（type 4、flags 64）の JSON を作る。
func ephemeralMessageBody(t *testing.T, content string) string {
	t.Helper()
	// map は鍵順が変わるため、応答と同じ並びになる struct で組み立てる
	type data struct {
		Content string `json:"content"`
		Flags   int    `json:"flags"`
	}
	body, err := json.Marshal(struct {
		Type int  `json:"type"`
		Data data `json:"data"`
	}{Type: 4, Data: data{Content: content, Flags: 64}})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func newHandler(pub ed25519.PublicKey, invoker ingress.WorkerInvoker) *ingress.Handler {
	return ingress.NewHandler(pub, invoker, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// 条件: 正しい署名の /mc start を受ける
// 内容: 実行者だけに見える deferred 応答を返し、サブコマンドと実行者つきで worker を 1 回呼ぶ
func TestHandle_SignedCommand_DefersPrivatelyAndInvokesWorker(t *testing.T) {
	pub, priv := newKeys(t)
	invoker := &recordingInvoker{}
	handler := newHandler(pub, invoker)

	resp, err := handler.Handle(context.Background(), signedRequest(priv, commandBody(command.SubcommandStart)))

	if err != nil {
		t.Fatal(err)
	}
	got := ingressFacts{Status: resp.StatusCode, Body: resp.Body, Invocations: invoker.invocations(t)}
	want := ingressFacts{
		Status: http.StatusOK,
		Body:   `{"type":5,"data":{"flags":64}}`,
		Invocations: []command.Invocation{{
			Command: command.CommandName, Subcommand: command.SubcommandStart, ApplicationID: applicationID, Token: token,
			ChannelID: channelID, GuildID: guildID, UserID: userID,
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// 条件: 正しい署名の /whitelist add name:Steve を受ける
// 内容: コマンド名・サブコマンド・文字列オプションつきで worker を 1 回呼ぶ
func TestHandle_WhitelistAddCommand_InvokesWorkerWithCommandAndOptions(t *testing.T) {
	pub, priv := newKeys(t)
	invoker := &recordingInvoker{}
	handler := newHandler(pub, invoker)
	body := commandBodyWithData(`{"name":"whitelist","options":[{"name":"add","type":1,"options":[{"name":"name","type":3,"value":"Steve"}]}]}`)

	resp, err := handler.Handle(context.Background(), signedRequest(priv, body))

	if err != nil {
		t.Fatal(err)
	}
	got := ingressFacts{Status: resp.StatusCode, Body: resp.Body, Invocations: invoker.invocations(t)}
	want := ingressFacts{
		Status: http.StatusOK,
		Body:   `{"type":5,"data":{"flags":64}}`,
		Invocations: []command.Invocation{{
			Command: command.WhitelistCommandName, Subcommand: command.SubcommandAdd, Options: map[string]string{"name": "Steve"},
			ApplicationID: applicationID, Token: token, ChannelID: channelID, GuildID: guildID, UserID: userID,
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// 条件: 正しい署名の /whitelist add name:Steve user:（ユーザー型）を受ける
// 内容: 文字列オプションとユーザー型オプション（ユーザー ID）の両方を worker に渡す
func TestHandle_WhitelistAddWithUser_InvokesWorkerWithUserOption(t *testing.T) {
	pub, priv := newKeys(t)
	invoker := &recordingInvoker{}
	handler := newHandler(pub, invoker)
	body := commandBodyWithData(`{"name":"whitelist","options":[{"name":"add","type":1,"options":[{"name":"name","type":3,"value":"Steve"},{"name":"user","type":6,"value":"123456789012345678"}]}]}`)

	resp, err := handler.Handle(context.Background(), signedRequest(priv, body))

	if err != nil {
		t.Fatal(err)
	}
	got := ingressFacts{Status: resp.StatusCode, Body: resp.Body, Invocations: invoker.invocations(t)}
	want := ingressFacts{
		Status: http.StatusOK,
		Body:   `{"type":5,"data":{"flags":64}}`,
		Invocations: []command.Invocation{{
			Command: command.WhitelistCommandName, Subcommand: command.SubcommandAdd,
			Options:       map[string]string{"name": "Steve", "user": "123456789012345678"},
			ApplicationID: applicationID, Token: token, ChannelID: channelID, GuildID: guildID, UserID: userID,
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// 条件: 別の鍵で署名された要求を受ける
// 内容: 401 を返し、worker を呼ばない
func TestHandle_WrongSignature_RejectsWithoutInvoking(t *testing.T) {
	pub, _ := newKeys(t)
	_, otherPriv := newKeys(t)
	invoker := &recordingInvoker{}
	handler := newHandler(pub, invoker)

	resp, err := handler.Handle(context.Background(), signedRequest(otherPriv, commandBody(command.SubcommandStart)))

	if err != nil {
		t.Fatal(err)
	}
	got := ingressFacts{Status: resp.StatusCode, Invocations: invoker.invocations(t)}
	want := ingressFacts{Status: http.StatusUnauthorized}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// 条件: 正しい署名の PING を受ける
// 内容: {"type":1} を返し、worker を呼ばない
func TestHandle_Ping_ReturnsPong(t *testing.T) {
	pub, priv := newKeys(t)
	invoker := &recordingInvoker{}
	handler := newHandler(pub, invoker)

	resp, err := handler.Handle(context.Background(), signedRequest(priv, `{"type":1}`))

	if err != nil {
		t.Fatal(err)
	}
	got := ingressFacts{Status: resp.StatusCode, Body: resp.Body, Invocations: invoker.invocations(t)}
	want := ingressFacts{Status: http.StatusOK, Body: `{"type":1}`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// 条件: worker の呼び出しに失敗する
// 内容: 実行者だけに見える失敗の文面（type 4、flags 64）を返す
func TestHandle_WorkerUnavailable_RepliesFailurePrivately(t *testing.T) {
	pub, priv := newKeys(t)
	handler := newHandler(pub, &recordingInvoker{err: errors.New("lambda unavailable")})

	resp, err := handler.Handle(context.Background(), signedRequest(priv, commandBody(command.SubcommandStop)))

	if err != nil {
		t.Fatal(err)
	}
	got := ingressFacts{Status: resp.StatusCode, Body: resp.Body}
	want := ingressFacts{
		Status: http.StatusOK,
		Body:   `{"type":4,"data":{"content":"処理に失敗しました。時間をおいて、もう一度実行してください。","flags":64}}`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// 条件: 署名が正しい /help コマンド。worker の呼び出しは失敗する状態
// 内容: worker を呼ばずに、USAGE.md の本文を本人だけに即答する（type 4、flags 64）
func TestHandle_HelpCommand_RepliesUsagePrivatelyWithoutInvokingWorker(t *testing.T) {
	pub, priv := newKeys(t)
	invoker := &recordingInvoker{err: errors.New("unavailable")}
	handler := newHandler(pub, invoker)

	resp, err := handler.Handle(context.Background(), signedRequest(priv, commandBodyWithData(`{"name":"`+help.CommandName+`"}`)))

	if err != nil {
		t.Fatal(err)
	}
	got := ingressFacts{Status: resp.StatusCode, Body: resp.Body, Invocations: invoker.invocations(t)}
	want := ingressFacts{Status: http.StatusOK, Body: ephemeralMessageBody(t, help.Usage)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
