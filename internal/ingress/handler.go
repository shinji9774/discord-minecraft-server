// Package ingress は Discord Interactions Endpoint を受け、worker へ処理を渡す。
package ingress

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/events"

	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/help"
	"discord-minecraft-server/internal/lifecycle"
)

const (
	headerSignature = "x-signature-ed25519"
	headerTimestamp = "x-signature-timestamp"

	interactionTypePing    = 1
	interactionTypeCommand = 2
	optionTypeSubCommand   = 1
	optionTypeString       = 3
	optionTypeUser         = 6

	responseTypePong            = 1
	responseTypeChannelMessage  = 4
	responseTypeDeferredMessage = 5
	flagEphemeral               = 64

	contentTypeJSON = "application/json"
)

type interaction struct {
	Type          int    `json:"type"`
	ApplicationID string `json:"application_id"`
	Token         string `json:"token"`
	ChannelID     string `json:"channel_id"`
	GuildID       string `json:"guild_id"`
	Member        *struct {
		User discordUser `json:"user"`
	} `json:"member"`
	User *discordUser `json:"user"`
	Data struct {
		Name    string              `json:"name"`
		Options []interactionOption `json:"options"`
	} `json:"data"`
}

type interactionOption struct {
	Name    string              `json:"name"`
	Type    int                 `json:"type"`
	Value   json.RawMessage     `json:"value"`
	Options []interactionOption `json:"options"`
}

type discordUser struct {
	ID string `json:"id"`
}

type responseData struct {
	Content string `json:"content,omitempty"`
	Flags   int    `json:"flags"`
}

type interactionResponse struct {
	Type int           `json:"type"`
	Data *responseData `json:"data,omitempty"`
}

// Handler は Function URL への要求を処理する。
type Handler struct {
	publicKey ed25519.PublicKey
	invoker   WorkerInvoker
	logger    *slog.Logger
}

func NewHandler(publicKey ed25519.PublicKey, invoker WorkerInvoker, logger *slog.Logger) *Handler {
	return &Handler{publicKey: publicKey, invoker: invoker, logger: logger}
}

func (h *Handler) Handle(ctx context.Context, req events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	body, err := requestBody(req)
	if err != nil {
		return textResponse(http.StatusBadRequest, "invalid body"), nil
	}
	if err := VerifySignature(h.publicKey, headerValue(req.Headers, headerSignature), headerValue(req.Headers, headerTimestamp), body); err != nil {
		h.logger.Warn("rejected request with invalid signature", "reason", err.Error())
		return textResponse(http.StatusUnauthorized, "invalid request signature"), nil
	}
	var in interaction
	if err := json.Unmarshal(body, &in); err != nil {
		return textResponse(http.StatusBadRequest, "invalid interaction"), nil
	}
	switch in.Type {
	case interactionTypePing:
		return jsonResponse(interactionResponse{Type: responseTypePong}), nil
	case interactionTypeCommand:
		return h.handleCommand(ctx, in), nil
	default:
		return textResponse(http.StatusBadRequest, "unsupported interaction type"), nil
	}
}

func (h *Handler) handleCommand(ctx context.Context, in interaction) events.LambdaFunctionURLResponse {
	if in.Data.Name == help.CommandName {
		return jsonResponse(interactionResponse{
			Type: responseTypeChannelMessage,
			Data: &responseData{Content: help.Usage, Flags: flagEphemeral},
		})
	}
	inv := toInvocation(in)
	payload, err := json.Marshal(inv)
	if err == nil {
		err = h.invoker.InvokeAsync(ctx, payload)
	}
	if err != nil {
		h.logger.Error("failed to invoke worker", "subcommand", inv.Subcommand, "error", err.Error())
		return jsonResponse(interactionResponse{
			Type: responseTypeChannelMessage,
			Data: &responseData{Content: lifecycle.MsgFailed, Flags: flagEphemeral},
		})
	}
	h.logger.Info("accepted command", "command", inv.Command, "subcommand", inv.Subcommand, "guildId", inv.GuildID, "channelId", inv.ChannelID, "userId", inv.UserID)
	return jsonResponse(interactionResponse{Type: responseTypeDeferredMessage, Data: &responseData{Flags: flagEphemeral}})
}

func toInvocation(in interaction) command.Invocation {
	return command.Invocation{
		Command:       in.Data.Name,
		Subcommand:    subcommandOf(in),
		Options:       optionValuesOf(in),
		ApplicationID: in.ApplicationID,
		Token:         in.Token,
		ChannelID:     in.ChannelID,
		GuildID:       in.GuildID,
		UserID:        userIDOf(in),
	}
}

func subcommandOf(in interaction) string {
	return firstSubcommand(in).Name
}

func firstSubcommand(in interaction) interactionOption {
	for _, opt := range in.Data.Options {
		if opt.Type == optionTypeSubCommand {
			return opt
		}
	}
	return interactionOption{}
}

// optionValuesOf は最初のサブコマンドの文字列型とユーザー型のオプションを集める。無ければ nil を返す。
func optionValuesOf(in interaction) map[string]string {
	var options map[string]string
	for _, opt := range firstSubcommand(in).Options {
		var value string
		if !isValueOption(opt) || json.Unmarshal(opt.Value, &value) != nil {
			continue
		}
		if options == nil {
			options = map[string]string{}
		}
		options[opt.Name] = value
	}
	return options
}

func isValueOption(opt interactionOption) bool {
	return opt.Type == optionTypeString || opt.Type == optionTypeUser
}

// userIDOf は、サーバ内では member.user、DM では user から実行者を取り出す。
func userIDOf(in interaction) string {
	if in.Member != nil {
		return in.Member.User.ID
	}
	if in.User != nil {
		return in.User.ID
	}
	return ""
}

func requestBody(req events.LambdaFunctionURLRequest) ([]byte, error) {
	if req.IsBase64Encoded {
		return base64.StdEncoding.DecodeString(req.Body)
	}
	return []byte(req.Body), nil
}

func headerValue(headers map[string]string, name string) string {
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func jsonResponse(v interactionResponse) events.LambdaFunctionURLResponse {
	body, _ := json.Marshal(v)
	return events.LambdaFunctionURLResponse{
		StatusCode: http.StatusOK,
		Headers:    map[string]string{"Content-Type": contentTypeJSON},
		Body:       string(body),
	}
}

func textResponse(status int, text string) events.LambdaFunctionURLResponse {
	return events.LambdaFunctionURLResponse{StatusCode: status, Body: text}
}
