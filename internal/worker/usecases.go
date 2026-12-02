package worker

import (
	"context"

	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/whitelist"
)

// NewUseCases は /mc のサブコマンドとユースケースの対応を作る。
func NewUseCases(start *lifecycle.StartServer, stop *lifecycle.StopServer, status *lifecycle.ReportStatus) map[command.Route]UseCase {
	return map[command.Route]UseCase{
		{Command: command.CommandName, Subcommand: command.SubcommandStart}: func(ctx context.Context, inv command.Invocation) (lifecycle.Reply, error) {
			return start.Execute(ctx, requestOf(inv))
		},
		{Command: command.CommandName, Subcommand: command.SubcommandStop}: func(ctx context.Context, inv command.Invocation) (lifecycle.Reply, error) {
			return stop.Execute(ctx, requestOf(inv))
		},
		{Command: command.CommandName, Subcommand: command.SubcommandStatus}: func(ctx context.Context, _ command.Invocation) (lifecycle.Reply, error) {
			return status.Execute(ctx)
		},
	}
}

// NewWhitelistUseCases は /whitelist のサブコマンドとユースケースの対応を作る。
func NewWhitelistUseCases(add *whitelist.AddAccount, remove *whitelist.RemoveAccount, list *whitelist.ListAccounts) map[command.Route]UseCase {
	return map[command.Route]UseCase{
		{Command: command.WhitelistCommandName, Subcommand: command.SubcommandAdd}: func(ctx context.Context, inv command.Invocation) (lifecycle.Reply, error) {
			return add.Execute(ctx, whitelistRequestOf(inv))
		},
		{Command: command.WhitelistCommandName, Subcommand: command.SubcommandRemove}: func(ctx context.Context, inv command.Invocation) (lifecycle.Reply, error) {
			return remove.Execute(ctx, whitelistRequestOf(inv))
		},
		{Command: command.WhitelistCommandName, Subcommand: command.SubcommandList}: func(ctx context.Context, _ command.Invocation) (lifecycle.Reply, error) {
			return list.Execute(ctx)
		},
	}
}

func requestOf(inv command.Invocation) lifecycle.Request {
	return lifecycle.Request{ChannelID: inv.ChannelID, UserID: inv.UserID}
}

func whitelistRequestOf(inv command.Invocation) whitelist.Request {
	return whitelist.Request{AccountName: inv.Options[command.OptionAccountName]}
}
