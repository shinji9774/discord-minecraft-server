package worker_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/lifecycle"
)

const (
	hoursPerDay     = 24
	noticeEndpoint  = "203.0.113.10:25565"
	permitDaysLabel = "%d 日"
)

// 条件: allowlist.PermitLifetime から日数を計算する
// 内容: 起動完了の通知に、その日数を使った「<N> 日」が含まれる（通知文の日数と有効期間の乖離を検出する）
func TestNoticeReady_PermitLifetime_MentionsSameDays(t *testing.T) {
	wantDays := fmt.Sprintf(permitDaysLabel, allowlist.PermitLifetime/(hoursPerDay*time.Hour))

	got := lifecycle.NoticeReady(noticeEndpoint)

	if !strings.Contains(got, wantDays) {
		t.Errorf("notice %q does not contain %q", got, wantDays)
	}
}
