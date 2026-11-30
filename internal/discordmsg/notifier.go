package discordmsg

import (
	"context"
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"discord-minecraft-server/internal/discordapi"
)

const operationChannelPost = "channel post"

// ChannelNotifier は Bot としてチャンネルへ通知を投稿する。本文のメンションでは誰にも通知しない。
type ChannelNotifier struct {
	rest rest.Rest
}

func NewChannelNotifier(botToken, apiBaseURL string) *ChannelNotifier {
	return &ChannelNotifier{rest: rest.New(rest.NewClient(botToken, discordapi.ClientOpts(apiBaseURL)...))}
}

func (n *ChannelNotifier) Notify(ctx context.Context, channelID string, text string) error {
	id, err := snowflake.Parse(channelID)
	if err != nil {
		return fmt.Errorf("parse channel id: %w", err)
	}
	message := discord.MessageCreate{
		Content:         text,
		AllowedMentions: &discord.AllowedMentions{Parse: []discord.AllowedMentionType{}},
	}
	if _, err := n.rest.CreateMessage(id, message, rest.WithCtx(ctx)); err != nil {
		return redactRESTError(err, operationChannelPost)
	}
	return nil
}
