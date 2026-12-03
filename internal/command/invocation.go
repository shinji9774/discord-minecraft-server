// Package command は Discord のコマンドと、ingress から worker へ渡す呼び出しの形を定義する。
package command

// Invocation は ingress が作り、worker が受け取る 1 回のコマンド実行である。
type Invocation struct {
	Command    string `json:"command"`
	Subcommand string `json:"subcommand"`
	// Options は文字列型とユーザー型のオプションの名前と値である。無ければ nil。
	Options       map[string]string `json:"options,omitempty"`
	ApplicationID string            `json:"applicationId"`
	// Token は interaction token。ログに出さない。
	Token     string `json:"token"`
	ChannelID string `json:"channelId"`
	GuildID   string `json:"guildId"`
	UserID    string `json:"userId"`
}

// Route は worker が処理を振り分けるときの鍵である。
type Route struct {
	Command, Subcommand string
}

func (i Invocation) Route() Route {
	return Route{Command: i.Command, Subcommand: i.Subcommand}
}
