package worker_test

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"sync"
	"testing"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowlist/allowlisttest"
	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
	"discord-minecraft-server/internal/whitelist"
	"discord-minecraft-server/internal/whitelist/whitelisttest"
	"discord-minecraft-server/internal/worker"
)

const (
	channelID = "100"
	userID    = "300"

	steveUUID = "00000000-0000-0000-0000-0000000000a1"
)

// journal は、応答と監視が起きた順を記録する。
type journal struct {
	mu      sync.Mutex
	entries []string
}

func (j *journal) add(entry string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = append(j.entries, entry)
}

func (j *journal) list() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.entries...)
}

type recordingResponder struct {
	journal *journal
	err     error
}

func (r recordingResponder) Respond(_ context.Context, _ command.Invocation, text string) error {
	r.journal.add("respond: " + text)
	return r.err
}

type recordingMonitor struct {
	journal *journal
}

func (m recordingMonitor) WaitUntilReady(context.Context, lifecycle.Snapshot) error {
	m.journal.add("monitor")
	return nil
}

func invocation(subcommand string) command.Invocation {
	return command.Invocation{Command: command.CommandName, Subcommand: subcommand, ChannelID: channelID, UserID: userID}
}

type handleFacts struct {
	Journal []string
	Err     error
}

func handle(useCases map[command.Route]worker.UseCase, respondErr error, inv command.Invocation) handleFacts {
	j := &journal{}
	handler := worker.NewHandler(useCases, recordingResponder{journal: j, err: respondErr}, recordingMonitor{journal: j}, slog.New(slog.DiscardHandler))
	err := handler.Handle(context.Background(), inv)
	return handleFacts{Journal: j.list(), Err: err}
}

func replying(reply lifecycle.Reply, err error) worker.UseCase {
	return func(context.Context, command.Invocation) (lifecycle.Reply, error) {
		return reply, err
	}
}

// 条件: ユースケースの結果（監視の指示あり・エラー・未知のサブコマンド・応答の失敗）ごとに worker を実行する
// 内容: 応答してから監視する。エラーと未知のサブコマンドは R8 を応答する。応答に失敗しても監視は続け、エラーは返さない
func TestHandle_UseCaseOutcome_RespondsThenMonitors(t *testing.T) {
	accepted := lifecycle.Reply{Text: lifecycle.MsgStartAccepted, Monitor: &lifecycle.Snapshot{}}
	cases := []struct {
		name       string
		useCase    worker.UseCase
		subcommand string
		respondErr error
		want       []string
	}{
		{"起動を受け付けた", replying(accepted, nil), command.SubcommandStart, nil, []string{"respond: " + lifecycle.MsgStartAccepted, "monitor"}},
		{"ユースケースが失敗した", replying(lifecycle.Reply{}, errors.New("s3 unavailable")), command.SubcommandStart, nil, []string{"respond: " + lifecycle.MsgFailed}},
		{"未知のサブコマンド", replying(accepted, nil), "restart", nil, []string{"respond: " + lifecycle.MsgFailed}},
		{"応答に失敗した", replying(accepted, nil), command.SubcommandStart, errors.New("discord down"), []string{"respond: " + lifecycle.MsgStartAccepted, "monitor"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useCases := map[command.Route]worker.UseCase{{Command: command.CommandName, Subcommand: command.SubcommandStart}: tc.useCase}

			got := handle(useCases, tc.respondErr, invocation(tc.subcommand))

			if want := (handleFacts{Journal: tc.want}); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

// 条件: NewUseCases で組んだ本物のユースケースで、各サブコマンドを実行する（停止は稼働中から）
// 内容: サブコマンドごとに対応するユースケースが動き、その応答を返す
func TestNewUseCases_EachSubcommand_RunsMatchingUseCase(t *testing.T) {
	running := lifecycle.State{
		Status:          lifecycle.StatusRunning,
		TaskARN:         lifecycletest.TaskARN(1),
		NotifyChannelID: channelID,
		AcceptedAt:      lifecycletest.Epoch,
		Endpoint:        "203.0.113.10:25565",
	}
	cases := []struct {
		subcommand string
		state      *lifecycle.State
		want       []string
	}{
		{command.SubcommandStart, nil, []string{"respond: " + lifecycle.MsgStartAccepted, "monitor"}},
		{command.SubcommandStop, &running, []string{"respond: " + lifecycle.MsgStopAccepted}},
		{command.SubcommandStatus, nil, []string{"respond: " + lifecycle.MsgStatusStopped}},
		{command.SubcommandJoin, nil, []string{"respond: " + allowlist.MsgLinkRequired}},
	}
	for _, tc := range cases {
		t.Run(tc.subcommand, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			if tc.state != nil {
				env.Runner.SetTask(tc.state.TaskARN, lifecycle.Task{PublicIP: "203.0.113.10"})
				env.Store.Seed(*tc.state)
			}
			d := env.Deps()
			useCases := worker.NewUseCases(lifecycle.NewStartServer(d), lifecycle.NewStopServer(d), lifecycle.NewReportStatus(d),
				allowlist.NewIssueLink(allowlisttest.NewEnv().Deps()))

			got := handle(useCases, nil, invocation(tc.subcommand))

			if want := (handleFacts{Journal: tc.want}); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

// 条件: 本物の AddAccount を NewWhitelistUseCases で組み、/whitelist add で steve を追加する
// 内容: 追加した旨と次の起動時に反映される旨を応答する
func TestHandle_WhitelistAdd_RespondsAddedMessage(t *testing.T) {
	profiles := whitelisttest.NewProfiles()
	profiles.Add(whitelist.Profile{UUID: steveUUID, Name: "Steve"})
	d := whitelist.Deps{Store: whitelisttest.NewStore(), Profiles: profiles, Status: lifecycletest.NewStore(), Logger: slog.New(slog.DiscardHandler)}
	useCases := worker.NewWhitelistUseCases(whitelist.NewAddAccount(d), whitelist.NewRemoveAccount(d), whitelist.NewListAccounts(d))
	inv := command.Invocation{
		Command:    command.WhitelistCommandName,
		Subcommand: command.SubcommandAdd,
		Options:    map[string]string{command.OptionAccountName: "steve", command.OptionDiscordUser: "123"},
	}

	got := handle(useCases, nil, inv)

	want := handleFacts{Journal: []string{"respond: " + whitelist.MsgAccountAdded("Steve", "123", whitelist.NoteOnNextStart)}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: /whitelist に登録の無いサブコマンド ban を実行する
// 内容: R8 を応答する
func TestHandle_UnknownRoute_RespondsFailed(t *testing.T) {
	d := whitelist.Deps{Store: whitelisttest.NewStore(), Profiles: whitelisttest.NewProfiles(), Status: lifecycletest.NewStore(), Logger: slog.New(slog.DiscardHandler)}
	useCases := worker.NewWhitelistUseCases(whitelist.NewAddAccount(d), whitelist.NewRemoveAccount(d), whitelist.NewListAccounts(d))
	inv := command.Invocation{Command: command.WhitelistCommandName, Subcommand: "ban"}

	got := handle(useCases, nil, inv)

	want := handleFacts{Journal: []string{"respond: " + lifecycle.MsgFailed}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
