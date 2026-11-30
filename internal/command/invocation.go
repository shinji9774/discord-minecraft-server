// Package command は Discord のコマンドと、ingress から worker へ渡す呼び出しの形を定義する。
package command

// Invocation は ingress が作り、worker が受け取る 1 回のコマンド実行である。
type Invocation struct {
	Subcommand    string `json:"subcommand"`
	ApplicationID string `json:"applicationId"`
	// Token は interaction token。ログに出さない。
	Token     string `json:"token"`
	ChannelID string `json:"channelId"`
	GuildID   string `json:"guildId"`
	UserID    string `json:"userId"`
}
