// Package lifecycle は Minecraft サーバの起動・停止・状態確認のユースケースを持つ。
// AWS・Discord・Minecraft への I/O はポートの背後に置き、このパッケージからは import しない。
package lifecycle

import "time"

type Status string

const (
	StatusStopped  Status = "stopped" // 状態オブジェクトが無いことで表す
	StatusStarting Status = "starting"
	StatusRunning  Status = "running"
	StatusStopping Status = "stopping"
)

type StopCause string

const (
	StopCauseNone         StopCause = ""
	StopCauseUser         StopCause = "user"
	StopCauseStartTimeout StopCause = "start_timeout"
)

// State は状態オブジェクト（S3 の server/state.json）の中身である。
// 不変条件: running のとき Endpoint と TaskARN は空でない。stopping のとき TaskARN は空でない。
// StopCause は stopping のときだけ設定する。
type State struct {
	Status          Status    `json:"status"`
	TaskARN         string    `json:"taskArn,omitempty"`
	NotifyChannelID string    `json:"notifyChannelId"`
	AcceptedAt      time.Time `json:"acceptedAt"`
	Endpoint        string    `json:"endpoint,omitempty"`
	StopCause       StopCause `json:"stopCause,omitempty"`
}

// Snapshot は読んだ時点の状態と、条件付き書き込みに使う ETag の組である。
type Snapshot struct {
	State State
	ETag  string // 状態オブジェクトが無いときは空
}

// Exists は状態オブジェクトがあるかを返す。
func (s Snapshot) Exists() bool {
	return s.ETag != ""
}

// StoppedSnapshot は状態オブジェクトが無いとき（停止中）の Snapshot である。
func StoppedSnapshot() Snapshot {
	return Snapshot{State: State{Status: StatusStopped}}
}
