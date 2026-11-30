package command

import "github.com/disgoorg/disgo/discord"

const (
	CommandName      = "mc"
	SubcommandStart  = "start"
	SubcommandStop   = "stop"
	SubcommandStatus = "status"
)

const (
	commandDescription = "Minecraft サーバの起動・停止・状態確認"
	startDescription   = "サーバを起動する"
	stopDescription    = "サーバを停止する"
	statusDescription  = "サーバの状態と接続先を確認する"
)

// Definition は /mc の登録内容を返す。
func Definition() discord.SlashCommandCreate {
	return discord.SlashCommandCreate{
		Name:        CommandName,
		Description: commandDescription,
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionSubCommand{Name: SubcommandStart, Description: startDescription},
			discord.ApplicationCommandOptionSubCommand{Name: SubcommandStop, Description: stopDescription},
			discord.ApplicationCommandOptionSubCommand{Name: SubcommandStatus, Description: statusDescription},
		},
	}
}
