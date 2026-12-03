package whitelist_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/whitelist"
)

// 条件: 未登録のアカウントを、サーバの状態が (状態なし／停止中／停止処理中／起動中／稼働中) のときに追加する
// 内容: 正式表記で正本に加え、状態に応じた反映時期の一文つきで応答する
func TestAddAccountExecute_NewAccount_RepliesNoteForServerStatus(t *testing.T) {
	cases := []struct {
		name   string
		status lifecycle.Status // "" は状態なし
		note   string
	}{
		{"状態なし", "", whitelist.NoteOnNextStart},
		{"停止中", lifecycle.StatusStopped, whitelist.NoteOnNextStart},
		{"停止処理中", lifecycle.StatusStopping, whitelist.NoteOnNextStart},
		{"起動中", lifecycle.StatusStarting, whitelist.NoteAfterStarting},
		{"稼働中", lifecycle.StatusRunning, whitelist.NoteWithinAMinute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv()
			e.Profiles.Add(steveProfile)
			if tc.status != "" {
				e.seedStatus(tc.status)
			}

			reply := executeAdd(t, e, "steve")

			assertOutcome(t, e.outcome(reply), outcome{
				Reply:   lifecycle.Reply{Text: whitelist.MsgAccountAdded("Steve", steveDiscordUserID, tc.note)},
				Stored:  whitelist.List{steveLinked},
				Lookups: []string{"steve"},
			})
		})
	}
}

// 条件: サーバの状態が読めないときに追加する
// 内容: 追加はして、稼働中と停止中の両方の反映時期を応答する
func TestAddAccountExecute_StatusUnreadable_AddsAndRepliesBothTimings(t *testing.T) {
	e := newEnv()
	e.Profiles.Add(steveProfile)
	e.Status.FailLoad(errors.New("state unavailable"))

	reply := executeAdd(t, e, "steve")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgAccountAdded("Steve", steveDiscordUserID, whitelist.NoteStatusUnknown)},
		Stored:  whitelist.List{steveLinked},
		Lookups: []string{"steve"},
	})
}

// 条件: Mojang に存在しないアカウント名を追加する
// 内容: 見つからなかったと応答し、正本は変えない
func TestAddAccountExecute_UnknownAccount_RepliesNotFoundWithoutChange(t *testing.T) {
	e := newEnv()

	reply := executeAdd(t, e, "Nobody")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgAccountNotFound("Nobody")},
		Stored:  whitelist.List{},
		Lookups: []string{"Nobody"},
	})
}

// 条件: アカウント名に使えない形（空・17 文字・使えない文字）を追加する
// 内容: Mojang に問い合わせずに、見つからなかったと応答し、正本は変えない
func TestAddAccountExecute_MalformedName_RepliesNotFoundWithoutLookup(t *testing.T) {
	for _, name := range []string{"", "abcdefghijklmnopq", "bad name!"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv()

			reply := executeAdd(t, e, name)

			assertOutcome(t, e.outcome(reply), outcome{
				Reply:   lifecycle.Reply{Text: whitelist.MsgAccountNotFound(name)},
				Stored:  whitelist.List{},
				Lookups: []string{},
			})
		})
	}
}

// 条件: 既に登録済みのアカウントを、大文字小文字を変えて追加する
// 内容: 既に登録されていると、保存してある名前で応答し、正本は変えない
func TestAddAccountExecute_ListedUnderOtherCase_RepliesAlreadyListed(t *testing.T) {
	e := newEnv()
	e.Store.Seed(whitelist.List{steveLinked})
	e.Profiles.Add(steveProfile)

	reply := executeAdd(t, e, "STEVE")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgAlreadyListed("Steve")},
		Stored:  whitelist.List{steveLinked},
		Lookups: []string{"STEVE"},
	})
}

// 条件: Mojang への問い合わせが存在可否を返せない失敗になる
// 内容: 確かめられなかったため追加しなかったと応答し、正本は変えない
func TestAddAccountExecute_LookupFails_RepliesUnavailableWithoutChange(t *testing.T) {
	e := newEnv()
	e.Profiles.Fail(errors.New("mojang 503"))

	reply := executeAdd(t, e, "steve")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgLookupUnavailable("steve")},
		Stored:  whitelist.List{},
		Lookups: []string{"steve"},
	})
}

// 条件: 保存の直前に、別の書き手が別のアカウントを加える
// 内容: 読み直してやり直し、両方のアカウントが残る
func TestAddAccountExecute_ConcurrentAddBeforeSave_KeepsBothAccounts(t *testing.T) {
	e := newEnv()
	e.Profiles.Add(steveProfile)
	e.Store.ConcurrentChangeBeforeSave(adding(alex))

	reply := executeAdd(t, e, "steve")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgAccountAdded("Steve", steveDiscordUserID, whitelist.NoteOnNextStart)},
		Stored:  whitelist.List{alex, steveLinked},
		Lookups: []string{"steve"},
	})
}

// 条件: 保存のたびに、別の書き手が変更を加え続ける（MaxUpdateAttempts 回）
// 内容: 諦めて ErrConflict を返し、自分のアカウントは加えない
func TestAddAccountExecute_ConflictsEveryAttempt_ReturnsConflictError(t *testing.T) {
	e := newEnv()
	e.Profiles.Add(steveProfile)
	others := []whitelist.Entry{
		{UUID: "00000000-0000-0000-0000-000000000001", Name: "Other1"},
		{UUID: "00000000-0000-0000-0000-000000000002", Name: "Other2"},
		{UUID: "00000000-0000-0000-0000-000000000003", Name: "Other3"},
	}
	changes := make([]func(whitelist.List) whitelist.List, 0, len(others))
	for _, other := range others {
		changes = append(changes, adding(other))
	}
	e.Store.ConcurrentChangeBeforeSave(changes...)

	_, err := whitelist.NewAddAccount(e.deps()).Execute(context.Background(), whitelist.Request{AccountName: "steve", DiscordUserID: steveDiscordUserID})

	if !errors.Is(err, whitelist.ErrConflict) {
		t.Errorf("err = %v, want ErrConflict", err)
	}
	want := whitelist.List{others[0], others[1], others[2]}
	if got := e.Store.List(); !reflect.DeepEqual(got, want) {
		t.Errorf("stored = %v, want %v", got, want)
	}
}

// 条件: 既に Discord ユーザー 111 に紐づいて登録済みのアカウントを、別の Discord ユーザー 222 を指定して追加する
// 内容: 紐づけは変えず、remove してから add し直す方法を案内する
func TestAddAccountExecute_AlreadyListed_KeepsLinkAndRepliesHowToRelink(t *testing.T) {
	e := newEnv()
	linkedTo111 := whitelist.Entry{UUID: steve.UUID, Name: steve.Name, DiscordUserID: "111"}
	e.Store.Seed(whitelist.List{linkedTo111})
	e.Profiles.Add(steveProfile)

	reply := executeAddFor(t, e, "Steve", "222")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgAlreadyListed("Steve")},
		Stored:  whitelist.List{linkedTo111},
		Lookups: []string{"Steve"},
	})
}

// 条件: Discord ユーザーを指定せずにアカウントを追加する
// 内容: 指定が必要だと応答し、Mojang に問い合わせず、正本も書かない
func TestAddAccountExecute_WithoutDiscordUser_RepliesRequiredAndWritesNothing(t *testing.T) {
	e := newEnv()
	e.Profiles.Add(steveProfile)

	reply := executeAddFor(t, e, "Steve", "")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgDiscordUserRequired},
		Stored:  whitelist.List{},
		Lookups: []string{},
	})
}

// 条件: 同じ Discord ユーザー 123 に、2 つのアカウントを続けて追加する
// 内容: 2 件とも 123 に紐づいて保存される
func TestAddAccountExecute_SecondAccountForSameUser_StoresBoth(t *testing.T) {
	e := newEnv()
	e.Profiles.Add(steveProfile)
	e.Profiles.Add(whitelist.Profile{UUID: alex.UUID, Name: alex.Name})
	executeAddFor(t, e, "Steve", "123")

	reply := executeAddFor(t, e, "Alex", "123")

	assertOutcome(t, e.outcome(reply), outcome{
		Reply:   lifecycle.Reply{Text: whitelist.MsgAccountAdded("Alex", "123", whitelist.NoteOnNextStart)},
		Stored:  whitelist.List{steveLinked, {UUID: alex.UUID, Name: alex.Name, DiscordUserID: "123"}},
		Lookups: []string{"Steve", "Alex"},
	})
}
