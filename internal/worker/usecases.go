package worker

import (
	"context"

	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/lifecycle"
)

// NewUseCases はサブコマンドとユースケースの対応を作る。
func NewUseCases(start *lifecycle.StartServer, stop *lifecycle.StopServer, status *lifecycle.ReportStatus) map[string]UseCase {
	return map[string]UseCase{
		command.SubcommandStart: func(ctx context.Context, inv command.Invocation) (lifecycle.Reply, error) {
			return start.Execute(ctx, requestOf(inv))
		},
		command.SubcommandStop: func(ctx context.Context, inv command.Invocation) (lifecycle.Reply, error) {
			return stop.Execute(ctx, requestOf(inv))
		},
		command.SubcommandStatus: func(ctx context.Context, _ command.Invocation) (lifecycle.Reply, error) {
			return status.Execute(ctx)
		},
	}
}

func requestOf(inv command.Invocation) lifecycle.Request {
	return lifecycle.Request{ChannelID: inv.ChannelID, UserID: inv.UserID}
}
