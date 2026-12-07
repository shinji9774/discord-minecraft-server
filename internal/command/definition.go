package command

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/omit"

	"discord-minecraft-server/internal/help"
)

const (
	CommandName      = "mc"
	SubcommandStart  = "start"
	SubcommandStop   = "stop"
	SubcommandStatus = "status"
	SubcommandJoin   = "join"

	WhitelistCommandName = "whitelist"
	SubcommandAdd        = "add"
	SubcommandRemove     = "remove"
	SubcommandList       = "list"
	OptionAccountName    = "name"
	OptionDiscordUser    = "user"
	// AccountNameMaxLength は Minecraft のアカウント名の最大文字数である。
	AccountNameMaxLength = 16
)

const (
	commandDescription = "Minecraft サーバの起動・停止・状態確認"
	startDescription   = "サーバを起動する"
	stopDescription    = "サーバを停止する"
	statusDescription  = "サーバの状態と接続先を確認する"
	joinDescription    = "接続元の IP アドレスを登録するリンクを受け取る"

	whitelistDescription   = "Minecraft サーバに参加できるアカウントを管理します"
	addDescription         = "アカウントをホワイトリストに追加します"
	removeDescription      = "アカウントをホワイトリストから外します"
	listDescription        = "ホワイトリストを表示します"
	accountNameDescription = "Minecraft のアカウント名"
	discordUserDescription = "紐づける Discord ユーザー"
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
			discord.ApplicationCommandOptionSubCommand{Name: SubcommandJoin, Description: joinDescription},
		},
	}
}

// WhitelistDefinition は /whitelist の登録内容を返す。既定では管理者だけが使える。
func WhitelistDefinition() discord.SlashCommandCreate {
	return discord.SlashCommandCreate{
		Name:                     WhitelistCommandName,
		Description:              whitelistDescription,
		DefaultMemberPermissions: omit.NewPtr(discord.PermissionAdministrator),
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionSubCommand{Name: SubcommandAdd, Description: addDescription, Options: []discord.ApplicationCommandOption{accountNameOption(), discordUserOption()}},
			discord.ApplicationCommandOptionSubCommand{Name: SubcommandRemove, Description: removeDescription, Options: []discord.ApplicationCommandOption{accountNameOption()}},
			discord.ApplicationCommandOptionSubCommand{Name: SubcommandList, Description: listDescription},
		},
	}
}

func accountNameOption() discord.ApplicationCommandOptionString {
	maxLength := AccountNameMaxLength
	return discord.ApplicationCommandOptionString{
		Name:        OptionAccountName,
		Description: accountNameDescription,
		Required:    true,
		MaxLength:   &maxLength,
	}
}

func discordUserOption() discord.ApplicationCommandOptionUser {
	return discord.ApplicationCommandOptionUser{
		Name:        OptionDiscordUser,
		Description: discordUserDescription,
		Required:    true,
	}
}

// Definitions は Discord へ登録するコマンドを、/mc、/whitelist、/help の順に返す。
func Definitions() []discord.ApplicationCommandCreate {
	return []discord.ApplicationCommandCreate{Definition(), WhitelistDefinition(), help.Definition()}
}
