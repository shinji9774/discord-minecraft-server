package lifecycle

import (
	"fmt"
	"time"

	"discord-minecraft-server/internal/worldrecord"
)

const (
	backupLineSaved            = "ワールドを保存しました。"
	backupLineNotSavedAt       = "ワールドを保存できませんでした。保存されているワールドは %s（日本時間）時点のものです。"
	backupLineNotSavedNoWorld  = "ワールドを保存できませんでした。保存されているワールドはありません。"
	backupTimeLayout           = "2006-01-02 15:04"
	japanStandardTimeName      = "JST"
	japanStandardTimeOffsetSec = 9 * 60 * 60
)

var japanStandardTime = time.FixedZone(japanStandardTimeName, japanStandardTimeOffsetSec)

// 実行者だけに見える応答（設計書の R1〜R8）。
const (
	MsgStartAccepted          = "サーバの起動を開始しました。接続できるようになったら、このチャンネルに接続先を通知します。"                               // R1
	MsgAlreadyStarting        = "サーバは起動中です。接続できるようになったら、起動を実行したチャンネルに接続先を通知します。"                              // R2
	MsgStartWhileStopping     = "サーバは停止処理中です。停止が完了してから、もう一度実行してください。"                                         // R4
	MsgStopAccepted           = "サーバの停止を開始しました。"                                                              // R5
	MsgAlreadyStopped         = "サーバは既に停止しています。"                                                              // R6
	MsgAlreadyStopping        = "サーバは既に停止処理中です。"                                                              // R6
	MsgStopBeforeTaskRecorded = "サーバの起動処理の途中です。数秒待ってから、もう一度実行してください。"                                         // R6 の補足（TaskARN の記録前）
	MsgStatusStopped          = "サーバは停止中です。`/mc start` で起動できます。"                                              // R7
	MsgStatusStarting         = "サーバは起動中です。"                                                                  // R7
	MsgStatusStopping         = "サーバは停止処理中です。"                                                                // R7
	MsgFailed                 = "処理に失敗しました。時間をおいて、もう一度実行してください。"                                              // R8
	MsgCannotPost             = "このチャンネルに Bot が投稿できないため、起動しませんでした。Bot に「チャンネルを見る」と「メッセージを送信」の権限があるか確認してください。" // 設定の誤り
)

// R3
func MsgAlreadyRunning(endpoint string) string {
	return fmt.Sprintf("サーバは稼働中です。接続先:\n```\n%s\n```", endpoint)
}

// R7（稼働中）
func MsgStatusRunning(endpoint string, players Players) string {
	return fmt.Sprintf("サーバは稼働中です。接続先:\n```\n%s\n```\n（接続中 %d/%d 人）", endpoint, players.Online, players.Max)
}

// R7（稼働中。人数を取得できなかった）
func MsgStatusRunningUnknownPlayers(endpoint string) string {
	return fmt.Sprintf("サーバは稼働中です。接続先:\n```\n%s\n```\n（接続中の人数は取得できませんでした）", endpoint)
}

// チャンネルの全員に見える通知（設計書の N1〜N9）。
// 実行者の表記 <@id> は名前として表示される。通知側でメンションを無効にするので、呼び出しは飛ばない。

// N1
func NoticeStarting(userID string) string {
	return fmt.Sprintf("<@%s> がサーバの起動を開始しました。", userID)
}

// N2
func NoticeReady(endpoint string) string {
	return fmt.Sprintf("サーバに接続できるようになりました。接続先:\n```\n%s\n```", endpoint)
}

// N3
func NoticeStopping(userID string) string {
	return fmt.Sprintf("<@%s> がサーバの停止を開始しました。", userID)
}

// N4
const NoticeStopped = "サーバが停止しました。"

// N5
func NoticeLaunchFailed(reason string) string {
	return fmt.Sprintf("サーバの起動に失敗しました。理由: %s", reason)
}

// N6
func NoticeStartTimedOut() string {
	return fmt.Sprintf("サーバの起動に失敗しました。%d 分以内に接続できるようになりませんでした。", int(StartTimeout.Minutes()))
}

// N7（InterruptionMarker を含めない）
func NoticeSpotCapacityUnavailable(reason string) string {
	return fmt.Sprintf("Spot の空きが不足しているため、サーバを起動できませんでした。通常の実行基盤へは自動で切り替えません。理由: %s", reason)
}

// N8（InterruptionMarker を含む唯一の文面）
const NoticeInterrupted = InterruptionMarker + ": 実行基盤の中断により、サーバが停止しました。"

// N9
func NoticeUnexpectedStop(reason string) string {
	return fmt.Sprintf("サーバが予期せず停止しました。理由: %s", reason)
}

// 無人による停止の通知
const NoticeIdleStopped = "プレイヤーが10分間いなかったため、サーバを停止しました。"

// 復元失敗による起動中止の通知
const NoticeRestoreFailed = "ワールドを復元できなかったため、起動を中止しました。保存されているワールドは変更していません。"

// backupLine は稼働記録から、停止通知に付ける退避の一文を作る。
func backupLine(rec worldrecord.Record) string {
	if rec.Outcome == worldrecord.OutcomeSaved {
		return backupLineSaved
	}
	if rec.WorldSavedAt == nil {
		return backupLineNotSavedNoWorld
	}
	return fmt.Sprintf(backupLineNotSavedAt, rec.WorldSavedAt.In(japanStandardTime).Format(backupTimeLayout))
}
