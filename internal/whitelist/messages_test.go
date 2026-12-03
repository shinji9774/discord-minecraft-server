package whitelist_test

import (
	"testing"

	"discord-minecraft-server/internal/whitelist"
)

// 条件: 紐づけのあるアカウントと未紐づけのアカウントを一覧にする
// 内容: 件数の見出しに続けて、1 行に 1 つずつ、名前をバッククォートで囲み、メンションまたは「未紐づけ」を添えて並べる
func TestMsgList_LinkedAndUnlinked_FormatsOneEntryPerLine(t *testing.T) {
	entries := whitelist.List{{"u1", "Steve", "123"}, {"u2", "Alex", ""}}

	got := whitelist.MsgList(entries)

	if want := "ホワイトリスト（2 件）:\n- `Steve`: <@123>\n- `Alex`: 未紐づけ"; got != want {
		t.Errorf("MsgList = %q, want %q", got, want)
	}
}
