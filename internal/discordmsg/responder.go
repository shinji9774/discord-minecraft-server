// Package discordmsg は、interaction への応答とチャンネルへの通知を Discord の REST API で送る。
package discordmsg

import (
	"context"
	"fmt"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/discordapi"
)

const operationResponse = "interaction response"

// Responder は、受付応答（deferred）を本文で更新する。interaction token で認証するので Bot トークンは使わない。
type Responder struct {
	rest rest.Rest
}

func NewResponder(apiBaseURL string) *Responder {
	return &Responder{rest: rest.New(rest.NewClient("", discordapi.ClientOpts(apiBaseURL)...))}
}

func (r *Responder) Respond(ctx context.Context, inv command.Invocation, text string) error {
	applicationID, err := snowflake.Parse(inv.ApplicationID)
	if err != nil {
		return fmt.Errorf("parse application id: %w", err)
	}
	_, err = r.rest.UpdateInteractionResponse(applicationID, inv.Token, discord.MessageUpdate{Content: &text, AllowedMentions: &discord.AllowedMentions{Parse: []discord.AllowedMentionType{}}}, rest.WithCtx(ctx))
	if err != nil {
		return redactRESTError(err, operationResponse)
	}
	return nil
}
