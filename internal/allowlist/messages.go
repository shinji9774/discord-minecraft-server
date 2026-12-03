package allowlist

import (
	"fmt"
	"time"
)

const (
	jstOffsetSeconds = 9 * 60 * 60 // 日本時間は UTC+9
	expiryDateLayout = "2006年1月2日"
)

var jst = time.FixedZone("Asia/Tokyo", jstOffsetSeconds)

// 実行者だけに見える応答。
const (
	MsgLinkRequired      = "接続するには管理者による登録が必要です。Minecraft の名前を管理者に伝えてください。"
	MsgJoinWhileStopped  = "サーバは停止中です。`/mc start` で起動してから、もう一度 `/mc join` を実行してください。"
	MsgJoinWhileStarting = "サーバは起動中です。起動完了の通知が届いてから、もう一度 `/mc join` を実行してください。"
	MsgJoinWhileStopping = "サーバは停止処理中のため、リンクを発行できません。"
	MsgNoValidPermit     = "有効な接続許可はありません"

	msgJoinLinkFormat      = "次のリンクを開き、接続元の IP アドレスを登録してください。リンクは %d 分間有効で、1 回だけ使えます。\n%s\n現在の接続許可: %s"
	msgCurrentPermitFormat = "`%s`（有効期限 %s）"
)

// FormatExpiryDate は t を日本時間の日付（例: 2027年3月4日）で表す。
func FormatExpiryDate(t time.Time) string {
	return t.In(jst).Format(expiryDateLayout)
}

// MsgJoinLink は登録リンクと、現在の接続許可（無ければ nil）を案内する。
func MsgJoinLink(link string, current *Permit) string {
	currentText := MsgNoValidPermit
	if current != nil {
		currentText = fmt.Sprintf(msgCurrentPermitFormat, current.IP, FormatExpiryDate(current.ExpiresAt()))
	}
	return fmt.Sprintf(msgJoinLinkFormat, int(TokenLifetime/time.Minute), link, currentText)
}
