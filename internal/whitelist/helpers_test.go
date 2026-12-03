package whitelist_test

import (
	"context"
	"log/slog"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
	"discord-minecraft-server/internal/whitelist"
	"discord-minecraft-server/internal/whitelist/whitelisttest"
)

// env はユースケースが使う fake の組である。
type env struct {
	Store    *whitelisttest.Store
	Profiles *whitelisttest.Profiles
	Status   *lifecycletest.Store
}

func newEnv() *env {
	return &env{
		Store:    whitelisttest.NewStore(),
		Profiles: whitelisttest.NewProfiles(),
		Status:   lifecycletest.NewStore(),
	}
}

func (e *env) deps() whitelist.Deps {
	return whitelist.Deps{
		Store:    e.Store,
		Profiles: e.Profiles,
		Status:   e.Status,
		Logger:   slog.New(slog.DiscardHandler),
	}
}

// seedStatus はサーバの状態を status にする。
func (e *env) seedStatus(status lifecycle.Status) {
	e.Status.Seed(lifecycle.State{Status: status})
}

// outcome は追加・削除の結果として比べる組である。
type outcome struct {
	Reply   lifecycle.Reply
	Stored  whitelist.List
	Lookups []string
}

func (e *env) outcome(reply lifecycle.Reply) outcome {
	return outcome{Reply: reply, Stored: e.Store.List(), Lookups: e.Profiles.Lookups()}
}

// adding は List に e を足す、ConcurrentChangeBeforeSave 用の変更である。
func adding(e whitelist.Entry) func(whitelist.List) whitelist.List {
	return func(l whitelist.List) whitelist.List { return l.Added(e) }
}

func assertOutcome(t *testing.T, got, want outcome) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("outcome = %+v, want %+v", got, want)
	}
}

// executeAdd は Discord ユーザー steveDiscordUserID に紐づけて name を追加する。
func executeAdd(t *testing.T, e *env, name string) lifecycle.Reply {
	t.Helper()
	return executeAddFor(t, e, name, steveDiscordUserID)
}

func executeAddFor(t *testing.T, e *env, name, discordUserID string) lifecycle.Reply {
	t.Helper()
	reply, err := whitelist.NewAddAccount(e.deps()).Execute(context.Background(), whitelist.Request{AccountName: name, DiscordUserID: discordUserID})
	if err != nil {
		t.Fatal(err)
	}
	return reply
}
