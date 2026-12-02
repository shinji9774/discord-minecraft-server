package whitelist_test

import (
	"reflect"
	"testing"

	"discord-minecraft-server/internal/whitelist"
)

var (
	steve = whitelist.Entry{UUID: "01234567-89ab-cdef-0123-456789abcdef", Name: "Steve"}
	alex  = whitelist.Entry{UUID: "fedcba98-7654-3210-fedc-ba9876543210", Name: "Alex"}
)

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
