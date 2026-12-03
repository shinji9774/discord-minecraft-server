package worldkeeper_test

import (
	"context"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/worldkeeper"
	"discord-minecraft-server/internal/worldkeeper/worldkeepertest"
)

const (
	whitelistV1 = `[{"uuid":"u-1","name":"Steve"}]`
	whitelistV2 = `[{"uuid":"u-1","name":"Steve"},{"uuid":"u-2","name":"Alex"}]`

	journalFileWrite       = "whitelist-file:write"
	journalWhitelistReload = "console:whitelist-reload"
)

type syncFacts struct {
	Journal []string
	File    string
}

func observeSync(env *worldkeepertest.Env) syncFacts {
	return syncFacts{Journal: env.Journal(), File: env.WhitelistFile.Contents()}
}

func assertSyncFacts(t *testing.T, got, want syncFacts) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("facts mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

// 条件: 正本が公開されている
// 内容: ファイルへ書き出し、reload は送らない
func TestWhitelistSyncApplyInitial_Published_WritesWithoutReload(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Whitelist.Publish(whitelistV1)
	sync := worldkeeper.NewWhitelistSync(env.Deps())

	sync.ApplyInitial(context.Background())

	assertSyncFacts(t, observeSync(env), syncFacts{Journal: []string{journalFileWrite}, File: whitelistV1})
}

// 条件: 正本がまだ公開されていない
// 内容: 空の配列を書き出す
func TestWhitelistSyncApplyInitial_NothingPublished_WritesEmptyArray(t *testing.T) {
	env := worldkeepertest.NewEnv()
	sync := worldkeeper.NewWhitelistSync(env.Deps())

	sync.ApplyInitial(context.Background())

	assertSyncFacts(t, observeSync(env), syncFacts{Journal: []string{journalFileWrite}, File: "[]"})
}

// 条件: 適用済みの版から正本が変わっていない
// 内容: 何も書かず、reload も送らない
func TestWhitelistSyncPoll_Unchanged_DoesNothing(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Whitelist.Publish(whitelistV1)
	sync := worldkeeper.NewWhitelistSync(env.Deps())
	sync.ApplyInitial(context.Background())

	sync.Poll(context.Background())

	assertSyncFacts(t, observeSync(env), syncFacts{Journal: []string{journalFileWrite}, File: whitelistV1})
}

// 条件: 起動前の適用の後に正本が新しい版になる
// 内容: 書き出してから reload を送る
func TestWhitelistSyncPoll_Changed_WritesThenReloads(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Whitelist.Publish(whitelistV1)
	sync := worldkeeper.NewWhitelistSync(env.Deps())
	sync.ApplyInitial(context.Background())
	env.Whitelist.Publish(whitelistV2)

	sync.Poll(context.Background())

	assertSyncFacts(t, observeSync(env), syncFacts{
		Journal: []string{journalFileWrite, journalFileWrite, journalWhitelistReload},
		File:    whitelistV2,
	})
}

// 条件: 前回の reload が失敗した
// 内容: 適用済みにせず、次の回に書き出しと reload をやり直す
func TestWhitelistSyncPoll_ReloadFailedLastTime_RewritesAndReloads(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Whitelist.Publish(whitelistV1)
	sync := worldkeeper.NewWhitelistSync(env.Deps())
	sync.ApplyInitial(context.Background())
	env.Whitelist.Publish(whitelistV2)
	env.Console.FailWhitelistReload(errInjected)
	sync.Poll(context.Background())

	sync.Poll(context.Background())

	assertSyncFacts(t, observeSync(env), syncFacts{
		Journal: []string{
			journalFileWrite, journalFileWrite, journalWhitelistReload,
			journalFileWrite, journalWhitelistReload,
		},
		File: whitelistV2,
	})
}

// 条件: 起動前の取得が失敗し、その後に取得できる
// 内容: 未適用なので書き出して reload を送る
func TestWhitelistSyncPoll_InitialFetchFailed_WritesAndReloads(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Whitelist.Publish(whitelistV1)
	env.Whitelist.FailFetch(errInjected)
	sync := worldkeeper.NewWhitelistSync(env.Deps())
	sync.ApplyInitial(context.Background())

	sync.Poll(context.Background())

	assertSyncFacts(t, observeSync(env), syncFacts{
		Journal: []string{journalFileWrite, journalWhitelistReload},
		File:    whitelistV1,
	})
}

// 条件: 公開された正本に Discord ユーザー ID が付いたエントリがある
// 内容: ファイルには uuid と name だけを書き出す
func TestWhitelistSyncApplyInitial_LinkedEntries_WritesUUIDAndNameOnly(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Whitelist.Publish(`[{"uuid":"u1","name":"Steve","discordUserId":"123"}]`)
	sync := worldkeeper.NewWhitelistSync(env.Deps())

	sync.ApplyInitial(context.Background())

	assertSyncFacts(t, observeSync(env), syncFacts{
		Journal: []string{journalFileWrite},
		File:    `[{"uuid":"u1","name":"Steve"}]`,
	})
}

// 条件: 初回の適用の後に、読み取れない正本が公開される
// 内容: ファイルは初回の内容のまま、書き出しも reload も増えない
func TestWhitelistSyncPoll_UndecodableDocument_KeepsFileAndSkipsReload(t *testing.T) {
	env := worldkeepertest.NewEnv()
	env.Whitelist.Publish(whitelistV1)
	sync := worldkeeper.NewWhitelistSync(env.Deps())
	sync.ApplyInitial(context.Background())
	env.Whitelist.Publish(`{`)

	sync.Poll(context.Background())

	assertSyncFacts(t, observeSync(env), syncFacts{Journal: []string{journalFileWrite}, File: whitelistV1})
}
