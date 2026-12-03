package allowlist_test

import (
	"testing"
	"time"

	"discord-minecraft-server/internal/allowlist"
)

// 条件: 有効な接続許可（2026-12-03 20:00 UTC 登録、有効期限は日本時間の 2027-03-04 05:00）がある。
// 内容: リンクの案内に、接続元 IP と日本時間の有効期限が続く。
func TestMsgJoinLink_WithPermit_ShowsIPAndExpiry(t *testing.T) {
	permit := permitFor("u1", "203.0.113.7", time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC))

	got := allowlist.MsgJoinLink("https://join.example.test/join/abc", &permit)

	want := "次のリンクを開き、接続元の IP アドレスを登録してください。リンクは 10 分間有効で、1 回だけ使えます。\n" +
		"https://join.example.test/join/abc\n" +
		"現在の接続許可: `203.0.113.7`（有効期限 2027年3月4日）"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// 条件: 有効な接続許可がない。
// 内容: 最終行が「有効な接続許可はありません」になる。
func TestMsgJoinLink_WithoutPermit_ShowsNoValidPermit(t *testing.T) {
	got := allowlist.MsgJoinLink("https://join.example.test/join/abc", nil)

	want := "次のリンクを開き、接続元の IP アドレスを登録してください。リンクは 10 分間有効で、1 回だけ使えます。\n" +
		"https://join.example.test/join/abc\n" +
		"現在の接続許可: 有効な接続許可はありません"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
