// Package worldrecord は稼働記録の型を定める。書く側（ラッパー）と読む側（Lambda）で共有するため I/O を持たない。
package worldrecord

import "time"

type Outcome string

const (
	OutcomeRunning       Outcome = "running"        // 復元が済み稼働中。最終退避はまだ記録されていない
	OutcomeSaved         Outcome = "saved"          // 最終退避が完了した
	OutcomeNotSaved      Outcome = "not_saved"      // 最終退避をしなかった、または失敗した
	OutcomeRestoreFailed Outcome = "restore_failed" // 復元できず起動を中止した
)

type EndedBy string

const (
	EndedByTerminated EndedBy = "terminated" // ラッパーが SIGTERM を受けた（手動停止・Spot 中断）
	EndedByIdle       EndedBy = "idle"       // SIGTERM を受けずにサーバが終了コード 0 で終わった（autostop）
	EndedByCrashed    EndedBy = "crashed"    // SIGTERM を受けずにサーバが 0 以外で終わった
)

type Record struct {
	TaskARN      string     `json:"taskArn"`
	Outcome      Outcome    `json:"outcome"`
	EndedBy      EndedBy    `json:"endedBy,omitempty"`      // saved / not_saved のときだけ
	WorldSavedAt *time.Time `json:"worldSavedAt,omitempty"` // 保管先のワールドを退避した時刻。保管先に無ければ nil
}
