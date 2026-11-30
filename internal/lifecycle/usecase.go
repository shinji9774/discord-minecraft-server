package lifecycle

// Request はコマンドを実行したチャンネルと実行者である。
type Request struct{ ChannelID, UserID string }

// Reply はユースケースの結果である。
type Reply struct {
	Text    string    // 実行者だけに見える応答
	Monitor *Snapshot // 起動を開始したときだけ非 nil。worker は応答後に StartupMonitor へ渡す
}

// TaskStopped は ECS のタスク停止イベントから必要な項目だけを取り出したものである。
type TaskStopped struct {
	TaskARN       string
	StopCode      string // ECS の stopCode
	StoppedReason string
	Started       bool // イベントに startedAt があるか
}
