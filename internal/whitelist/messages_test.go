package whitelist_test

import (
	"testing"

	"discord-minecraft-server/internal/whitelist"
)

// 条件: 2 つの名前を一覧にする
// 内容: 件数の見出しに続けて、1 行に 1 つずつ、名前をバッククォートで囲んで並べる
func TestMsgList_TwoNames_FormatsOneNamePerLine(t *testing.T) {
	names := []string{"Steve", "Alex"}

	got := whitelist.MsgList(names)

	if want := "ホワイトリスト（2 件）:\n- `Steve`\n- `Alex`"; got != want {
		t.Errorf("MsgList = %q, want %q", got, want)
	}
}
