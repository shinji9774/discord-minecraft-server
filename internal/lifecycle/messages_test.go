package lifecycle_test

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
)

const (
	sampleEndpoint = "203.0.113.10:25565"
	sampleUserID   = "300"
	sampleReason   = "Essential container in task exited"
)

// allMessages は応答（R）と通知（N）の文面を、設計書の記号で引けるようにまとめる。
func allMessages() map[string]string {
	return map[string]string{
		"R1":            lifecycle.MsgStartAccepted,
		"R2":            lifecycle.MsgAlreadyStarting,
		"R3":            lifecycle.MsgAlreadyRunning(sampleEndpoint),
		"R4":            lifecycle.MsgStartWhileStopping,
		"R5":            lifecycle.MsgStopAccepted,
		"R6-stopped":    lifecycle.MsgAlreadyStopped,
		"R6-stopping":   lifecycle.MsgAlreadyStopping,
		"R6-unrecorded": lifecycle.MsgStopBeforeTaskRecorded,
		"R7-stopped":    lifecycle.MsgStatusStopped,
		"R7-starting":   lifecycle.MsgStatusStarting,
		"R7-stopping":   lifecycle.MsgStatusStopping,
		"R8":            lifecycle.MsgFailed,
		"R-cannot-post": lifecycle.MsgCannotPost,
		"N1":            lifecycle.NoticeStarting(sampleUserID),
		"N2":            lifecycle.NoticeReady(sampleEndpoint),
		"N3":            lifecycle.NoticeStopping(sampleUserID),
		"N4":            lifecycle.NoticeStopped,
		"N5":            lifecycle.NoticeLaunchFailed(sampleReason),
		"N6":            lifecycle.NoticeStartTimedOut(),
		"N7":            lifecycle.NoticeSpotCapacityUnavailable(sampleReason),
		"N8":            lifecycle.NoticeInterrupted,
		"N9":            lifecycle.NoticeUnexpectedStop(sampleReason),
	}
}

// 条件: すべての応答と通知の文面を調べる
// 内容: 中断の目印 SpotInterrupted を含むのは N8 だけである（運用者が Discord の検索で中断を数えるため）
func TestMessages_InterruptionMarker_AppearsOnlyInN8(t *testing.T) {
	messages := allMessages()

	var marked []string
	for name, text := range messages {
		if strings.Contains(text, lifecycle.InterruptionMarker) {
			marked = append(marked, name)
		}
	}
	sort.Strings(marked)

	if want := []string{"N8"}; !reflect.DeepEqual(marked, want) {
		t.Errorf("messages containing %q = %v, want %v", lifecycle.InterruptionMarker, marked, want)
	}
}

// 条件: 接続先・理由を埋め込む文面を作る
// 内容: 渡した値がそのまま文面に現れる
func TestMessages_WithArguments_EmbedValues(t *testing.T) {
	want := map[string]string{
		"R3": "サーバは稼働中です。接続先:\n```\n203.0.113.10:25565\n```",
		"N2": "サーバに接続できるようになりました。接続先:\n```\n203.0.113.10:25565\n```\n初めて接続する人、接続元の IP が変わった人、登録から 90 日を過ぎた人は、`/mc join` を実行してください。",
		"N1": "<@300> がサーバの起動を開始しました。",
		"N5": "サーバの起動に失敗しました。理由: Essential container in task exited",
		"N6": "サーバの起動に失敗しました。10 分以内に接続できるようになりませんでした。",
	}

	got := map[string]string{
		"R3": lifecycle.MsgAlreadyRunning(sampleEndpoint),
		"N2": lifecycle.NoticeReady(sampleEndpoint),
		"N1": lifecycle.NoticeStarting(sampleUserID),
		"N5": lifecycle.NoticeLaunchFailed(sampleReason),
		"N6": lifecycle.NoticeStartTimedOut(),
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}
