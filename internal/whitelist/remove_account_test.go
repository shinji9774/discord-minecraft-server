package whitelist_test

import (
	"context"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/whitelist"
)

func executeRemove(t *testing.T, e *env, name string) lifecycle.Reply {
	t.Helper()
	reply, err := whitelist.NewRemoveAccount(e.deps()).Execute(context.Background(), whitelist.Request{AccountName: name})
	if err != nil {
		t.Fatal(err)
	}
	return reply
}

// 条件: 登録済みのアカウントを、大文字小文字を変えて削除する（稼働中）
// 内容: 保存してある名前で外したと応答し、正本から除く。Mojang には問い合わせない
func TestRemoveAccountExecute_ListedUnderOtherCase_RemovesAndRepliesStoredName(t *testing.T) {
	e := newEnv()
	e.seedStatus(lifecycle.StatusRunning)
	e.Store.Seed(whitelist.List{steve, alex})

	reply := executeRemove(t, e, "steve")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgAccountRemoved("Steve", whitelist.NoteWithinAMinute)},
		Stored:  whitelist.List{alex},
		Lookups: []string{},
	})
}

// 条件: 登録されていないアカウントを削除する
// 内容: 登録されていないと応答し、正本は変えない
func TestRemoveAccountExecute_NotListed_RepliesNotListedWithoutChange(t *testing.T) {
	e := newEnv()
	e.seedStatus(lifecycle.StatusRunning)
	e.Store.Seed(whitelist.List{alex})

	reply := executeRemove(t, e, "Steve")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgNotListed("Steve")},
		Stored:  whitelist.List{alex},
		Lookups: []string{},
	})
}

// 条件: 保存の直前に、別の書き手が別のアカウントを加える
// 内容: 読み直してやり直し、別の書き手の追加を残したまま削除する
func TestRemoveAccountExecute_ConcurrentAddBeforeSave_KeepsConcurrentAddition(t *testing.T) {
	e := newEnv()
	e.seedStatus(lifecycle.StatusRunning)
	e.Store.Seed(whitelist.List{steve})
	e.Store.ConcurrentChangeBeforeSave(adding(alex))

	reply := executeRemove(t, e, "Steve")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgAccountRemoved("Steve", whitelist.NoteWithinAMinute)},
		Stored:  whitelist.List{alex},
		Lookups: []string{},
	})
}
