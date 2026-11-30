// Package register は /mc を Discord のグローバルコマンドとして登録する。
package register

import (
	"context"
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"

	"discord-minecraft-server/internal/command"
)

// EnvBotToken は Bot トークンを渡す環境変数である（Makefile の register ターゲットが SSM から読んで渡す）。
const EnvBotToken = "DISCORD_BOT_TOKEN"

func Run(ctx context.Context, applications rest.Applications) error {
	app, err := applications.GetCurrentApplication(rest.WithCtx(ctx))
	if err != nil {
		return fmt.Errorf("get bot application: %w", err)
	}
	commands := []discord.ApplicationCommandCreate{command.Definition()}
	if _, err := applications.SetGlobalCommands(app.ID, commands, rest.WithCtx(ctx)); err != nil {
		return fmt.Errorf("set global commands: %w", err)
	}
	return nil
}
