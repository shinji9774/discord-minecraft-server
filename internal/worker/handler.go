// Package worker は、サブコマンドをユースケースへ振り分け、結果を応答し、必要なら起動を監視する。
package worker

import (
	"context"
	"log/slog"

	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/lifecycle"
)

// UseCase は 1 つのサブコマンドの処理である。
type UseCase func(ctx context.Context, inv command.Invocation) (lifecycle.Reply, error)

// Responder は受付応答（deferred）を本文で更新する。
type Responder interface {
	Respond(ctx context.Context, inv command.Invocation, text string) error
}

// Monitor は起動の完了を待って通知する。
type Monitor interface {
	WaitUntilReady(ctx context.Context, started lifecycle.Snapshot) error
}

type Handler struct {
	useCases  map[command.Route]UseCase
	responder Responder
	monitor   Monitor
	logger    *slog.Logger
}

func NewHandler(useCases map[command.Route]UseCase, responder Responder, monitor Monitor, logger *slog.Logger) *Handler {
	return &Handler{useCases: useCases, responder: responder, monitor: monitor, logger: logger}
}

// Handle は worker Lambda の入口である。非同期呼び出しを再試行させないため、エラーは返さずログに残す。
func (h *Handler) Handle(ctx context.Context, inv command.Invocation) error {
	reply := h.execute(ctx, inv)
	if err := h.responder.Respond(ctx, inv, reply.Text); err != nil {
		h.logger.Error("failed to respond", "command", inv.Command, "subcommand", inv.Subcommand, "error", err.Error())
	}
	if reply.Monitor == nil {
		return nil
	}
	if err := h.monitor.WaitUntilReady(ctx, *reply.Monitor); err != nil {
		h.logger.Error("startup monitor failed", "taskArn", reply.Monitor.State.TaskARN, "error", err.Error())
	}
	return nil
}

func (h *Handler) execute(ctx context.Context, inv command.Invocation) lifecycle.Reply {
	useCase, ok := h.useCases[inv.Route()]
	if !ok {
		h.logger.Error("unknown route", "command", inv.Command, "subcommand", inv.Subcommand)
		return lifecycle.Reply{Text: lifecycle.MsgFailed}
	}
	reply, err := useCase(ctx, inv)
	if err != nil {
		h.logger.Error("command failed", "command", inv.Command, "subcommand", inv.Subcommand, "channelId", inv.ChannelID, "userId", inv.UserID, "error", err.Error())
		return lifecycle.Reply{Text: lifecycle.MsgFailed}
	}
	return reply
}
