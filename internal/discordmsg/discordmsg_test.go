package discordmsg_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/discordmsg"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/test/discordfake"
)

const (
	interactionToken = "interaction-token-secret"
	botToken         = "bot-token-secret"
	channelID        = "100"
	userID           = "300"
)

func newFake(t *testing.T) (*discordfake.Server, string) {
	t.Helper()
	fake := discordfake.New()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return fake, srv.URL
}

func invocation() command.Invocation {
	return command.Invocation{
		Subcommand:    command.SubcommandStart,
		ApplicationID: discordfake.FakeApplicationID,
		Token:         interactionToken,
		ChannelID:     channelID,
		UserID:        userID,
	}
}

// 条件: 受付済みの interaction の応答を更新する
// 内容: interaction token のパスへ本文を送る
func TestRespond_Accepted_UpdatesOriginalResponse(t *testing.T) {
	fake, baseURL := newFake(t)

	err := discordmsg.NewResponder(baseURL).Respond(context.Background(), invocation(), lifecycle.MsgStartAccepted)

	if err != nil {
		t.Fatal(err)
	}
	want := []discordfake.Response{{
		ApplicationID:      discordfake.FakeApplicationID,
		Token:              interactionToken,
		Content:            lifecycle.MsgStartAccepted,
		Files:              map[string]string{},
		SuppressesMentions: true,
	}}
	if got := fake.Responses(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: メンションを含む応答を Respond で更新する
// 内容: allowed_mentions を {"parse":[]} にして、誰にも通知しない
func TestRespond_Accepted_SuppressesMentions(t *testing.T) {
	fake, baseURL := newFake(t)

	err := discordmsg.NewResponder(baseURL).Respond(context.Background(), invocation(), "<@"+userID+"> を追加しました")

	if err != nil {
		t.Fatal(err)
	}
	var got []bool
	for _, response := range fake.Responses() {
		got = append(got, response.SuppressesMentions)
	}
	want := []bool{true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: チャンネルへ N1（メンションを含む）を投稿する
// 内容: Bot トークンで投稿し、メンションで誰にも通知しない
func TestNotify_Channel_PostsWithBotTokenAndSuppressesMentions(t *testing.T) {
	fake, baseURL := newFake(t)
	notice := lifecycle.NoticeStarting(userID)

	err := discordmsg.NewChannelNotifier(botToken, baseURL).Notify(context.Background(), channelID, notice)

	if err != nil {
		t.Fatal(err)
	}
	want := []discordfake.ChannelMessage{{
		ChannelID:          channelID,
		Authorization:      "Bot " + botToken,
		Content:            notice,
		Files:              map[string]string{},
		SuppressesMentions: true,
	}}
	if got := fake.ChannelMessages(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

type failureFacts struct {
	Failed     bool
	LeaksToken bool
}

// 条件: 応答の更新が失敗する（Discord が拒否する／接続できない）
// 内容: エラーを返し、エラー文に interaction token を含めない（URL に token が入っているため）
func TestRespond_Failure_ErrorDoesNotLeakToken(t *testing.T) {
	cases := []struct {
		name    string
		baseURL func(t *testing.T) string
	}{
		{"Discord が拒否する", func(t *testing.T) string {
			fake, baseURL := newFake(t)
			fake.FailWith(http.StatusNotFound)
			return baseURL
		}},
		{"接続できない", func(t *testing.T) string {
			srv := httptest.NewServer(http.NotFoundHandler())
			srv.Close()
			return srv.URL
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			responder := discordmsg.NewResponder(tc.baseURL(t))

			err := responder.Respond(context.Background(), invocation(), lifecycle.MsgStartAccepted)

			got := failureFacts{Failed: err != nil, LeaksToken: err != nil && strings.Contains(err.Error(), interactionToken)}
			if want := (failureFacts{Failed: true}); got != want {
				t.Errorf("got %+v (err = %v), want %+v", got, err, want)
			}
		})
	}
}
