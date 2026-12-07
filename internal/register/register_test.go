package register_test

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/disgoorg/disgo/rest"

	"discord-minecraft-server/internal/discordapi"
	"discord-minecraft-server/internal/register"
	"discord-minecraft-server/test/discordfake"
)

const botToken = "bot-token-secret"

// 条件: Bot トークンで登録を実行する
// 内容: Bot のアプリケーションに /mc、/whitelist、/help をグローバルコマンドとして登録する
func TestRun_BotToken_RegistersMcWhitelistAndHelpCommands(t *testing.T) {
	fake := discordfake.New()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	applications := rest.NewApplications(rest.NewClient(botToken, discordapi.ClientOpts(srv.URL)...))

	err := register.Run(context.Background(), applications)

	if err != nil {
		t.Fatal(err)
	}
	want := []discordfake.Registration{{
		ApplicationID: discordfake.FakeApplicationID,
		Authorization: "Bot " + botToken,
		CommandNames:  []string{"mc", "whitelist", "help"},
	}}
	if got := fake.Registrations(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
