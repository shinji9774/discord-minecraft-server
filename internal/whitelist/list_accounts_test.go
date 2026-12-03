package whitelist_test

import (
	"context"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/whitelist"
)

func executeList(t *testing.T, e *env) lifecycle.Reply {
	t.Helper()
	reply, err := whitelist.NewListAccounts(e.deps()).Execute(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return reply
}

// 条件: 正本が空のときに一覧を見る
// 内容: 追加のしかたを案内する
func TestListAccountsExecute_EmptyStore_RepliesEmptyGuide(t *testing.T) {
	e := newEnv()

	reply := executeList(t, e)

	assertReply(t, reply, whitelist.MsgListEmpty)
}

// 条件: 登録済みのアカウントがあるときに一覧を見る
// 内容: 追加した順に、紐づく Discord ユーザーのメンションまたは「未紐づけ」を添えて並べて応答する
func TestListAccountsExecute_LinkedAndUnlinked_ShowsMentionOrUnlinked(t *testing.T) {
	e := newEnv()
	e.Store.Seed(whitelist.List{steveLinked, alex})

	reply := executeList(t, e)

	assertReply(t, reply, "ホワイトリスト（2 件）:\n- `Steve`: <@123>\n- `Alex`: 未紐づけ")
}

// 条件: アカウントを追加した直後に、同じ正本で一覧を見る
// 内容: サーバへの反映を待たず、追加したアカウントが含まれる
func TestListAccountsExecute_AfterAdd_IncludesAddedAccount(t *testing.T) {
	e := newEnv()
	e.Profiles.Add(steveProfile)
	executeAdd(t, e, "steve")

	reply := executeList(t, e)

	assertReply(t, reply, whitelist.MsgList(whitelist.List{steveLinked}))
}

func assertReply(t *testing.T, got lifecycle.Reply, wantText string) {
	t.Helper()
	if want := (lifecycle.Reply{Text: wantText}); !reflect.DeepEqual(got, want) {
		t.Errorf("reply = %+v, want %+v", got, want)
	}
}
