package whitelist_test

import (
	"reflect"
	"testing"

	"discord-minecraft-server/internal/whitelist"
)

var (
	steve = whitelist.Entry{UUID: "01234567-89ab-cdef-0123-456789abcdef", Name: "Steve"}
	alex  = whitelist.Entry{UUID: "fedcba98-7654-3210-fedc-ba9876543210", Name: "Alex"}

	steveProfile = whitelist.Profile{UUID: steve.UUID, Name: steve.Name}
	// steveLinked は steve を Discord ユーザー steveDiscordUserID に紐づけたエントリ
	steveLinked = whitelist.Entry{UUID: steve.UUID, Name: steve.Name, DiscordUserID: steveDiscordUserID}
)

const steveDiscordUserID = "123"

const steveJSON = `[{"uuid":"01234567-89ab-cdef-0123-456789abcdef","name":"Steve"}]`

// 条件: 未登録のエントリを、{steve} の List に Added する
// 内容: 末尾に追加した List を返し、元の List は変わらない
func TestListAdded_NewEntry_AppendsWithoutChangingOriginal(t *testing.T) {
	original := whitelist.List{steve}

	got := original.Added(alex)

	type result struct{ Got, Original whitelist.List }
	want := result{Got: whitelist.List{steve, alex}, Original: whitelist.List{steve}}
	if actual := (result{got, original}); !reflect.DeepEqual(actual, want) {
		t.Errorf("got %+v, want %+v", actual, want)
	}
}

// 条件: List に載っている UUID を Removed する
// 内容: その UUID のエントリだけを除いた List を返し、元の List は変わらない
func TestListRemoved_ListedUUID_DropsOnlyThatEntry(t *testing.T) {
	original := whitelist.List{steve, alex}

	got := original.Removed(steve.UUID)

	type result struct{ Got, Original whitelist.List }
	want := result{Got: whitelist.List{alex}, Original: whitelist.List{steve, alex}}
	if actual := (result{got, original}); !reflect.DeepEqual(actual, want) {
		t.Errorf("got %+v, want %+v", actual, want)
	}
}

// 条件: 大文字小文字の違うアカウント名で FindByName する
// 内容: 大文字小文字を区別せずエントリを見つける
func TestListFindByName_DifferentCase_FindsEntry(t *testing.T) {
	list := whitelist.List{steve}

	entry, found := list.FindByName("sTEVE")

	type result struct {
		Entry whitelist.Entry
		Found bool
	}
	want := result{Entry: steve, Found: true}
	if actual := (result{entry, found}); actual != want {
		t.Errorf("got %+v, want %+v", actual, want)
	}
}

// 条件: List に載っていない UUID で FindByUUID する
// 内容: 空の Entry と false を返す
func TestListFindByUUID_Unlisted_ReportsMissing(t *testing.T) {
	list := whitelist.List{steve}

	entry, found := list.FindByUUID(alex.UUID)

	type result struct {
		Entry whitelist.Entry
		Found bool
	}
	want := result{Entry: whitelist.Entry{}, Found: false}
	if actual := (result{entry, found}); actual != want {
		t.Errorf("got %+v, want %+v", actual, want)
	}
}

// 条件: whitelist.json の JSON を Decode して Encode する
// 内容: 入力と同じ JSON に戻る
func TestDecode_WhitelistJSON_RoundTripsThroughEncode(t *testing.T) {
	list, err := whitelist.Decode([]byte(steveJSON))
	if err != nil {
		t.Fatal(err)
	}

	got := string(list.Encode())

	if got != steveJSON {
		t.Errorf("got %s, want %s", got, steveJSON)
	}
}

// 条件: 空のバイト列を Decode する
// 内容: nil ではない空の List とエラーなしを返す
func TestDecode_EmptyBytes_ReturnsEmptyList(t *testing.T) {
	list, err := whitelist.Decode(nil)

	type result struct {
		List whitelist.List
		Err  error
	}
	want := result{List: whitelist.List{}, Err: nil}
	if actual := (result{list, err}); !reflect.DeepEqual(actual, want) {
		t.Errorf("got %#v, want %#v", actual, want)
	}
}

// 条件: 壊れた JSON を Decode する
// 内容: エラーを返す
func TestDecode_BrokenJSON_ReturnsError(t *testing.T) {
	_, err := whitelist.Decode([]byte("{"))

	if err == nil {
		t.Error("got nil error, want error")
	}
}

// 条件: nil の List を Encode する
// 内容: 空の JSON 配列 [] を返す
func TestEncode_NilList_WritesEmptyArray(t *testing.T) {
	got := string(whitelist.List(nil).Encode())

	if got != "[]" {
		t.Errorf("got %s, want []", got)
	}
}

// 条件: discordUserId を持たない旧形式のエントリを Decode する
// 内容: 未紐づけ（DiscordUserID が空）のエントリとして読める
func TestDecode_LegacyEntryWithoutDiscordUser_ReadsAsUnlinked(t *testing.T) {
	list, err := whitelist.Decode([]byte(`[{"uuid":"u1","name":"Alex"}]`))

	type result struct {
		List whitelist.List
		Err  error
	}
	want := result{List: whitelist.List{{UUID: "u1", Name: "Alex"}}, Err: nil}
	if actual := (result{list, err}); !reflect.DeepEqual(actual, want) {
		t.Errorf("got %#v, want %#v", actual, want)
	}
}

// 条件: 紐づけのあるエントリと無いエントリを持つ List を EncodeForServer する
// 内容: discordUserId を含まない、uuid と name だけの JSON 配列になる
func TestListEncodeForServer_LinkedEntries_OmitsDiscordUser(t *testing.T) {
	list := whitelist.List{{"u1", "Steve", "123"}, {"u2", "Alex", ""}}

	got := string(list.EncodeForServer())

	if want := `[{"uuid":"u1","name":"Steve"},{"uuid":"u2","name":"Alex"}]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// 条件: nil の List を EncodeForServer する
// 内容: 空の JSON 配列 [] を返す
func TestListEncodeForServer_NilList_WritesEmptyArray(t *testing.T) {
	got := string(whitelist.List(nil).EncodeForServer())

	if got != "[]" {
		t.Errorf("got %s, want []", got)
	}
}

// 条件: 同じ Discord ユーザーに紐づく 2 件と未紐づけ 1 件の List で LinkedUserIDs を呼ぶ
// 内容: 空でない ID を 1 度だけ含む集合を返す
func TestListLinkedUserIDs_MixedEntries_ReturnsNonEmptyIDsOnce(t *testing.T) {
	list := whitelist.List{{"u1", "Steve", "123"}, {"u2", "Alex", ""}, {"u3", "Herobrine", "123"}}

	got := list.LinkedUserIDs()

	if want := map[string]struct{}{"123": {}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// 条件: 未紐づけのエントリがある List で、空の ID を IsLinkedTo に渡す
// 内容: false を返す
func TestListIsLinkedTo_EmptyID_IsFalse(t *testing.T) {
	list := whitelist.List{{"u2", "Alex", ""}}

	got := list.IsLinkedTo("")

	if got {
		t.Error("IsLinkedTo(\"\") = true, want false")
	}
}

// 条件: 紐づけのある List で、紐づいている ID と紐づいていない ID を IsLinkedTo に渡す
// 内容: 紐づいている ID だけ true を返す
func TestListIsLinkedTo_LinkedAndOtherID_IsTrueOnlyForLinked(t *testing.T) {
	list := whitelist.List{{"u1", "Steve", "123"}}

	got := map[string]bool{"123": list.IsLinkedTo("123"), "456": list.IsLinkedTo("456")}

	if want := map[string]bool{"123": true, "456": false}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
