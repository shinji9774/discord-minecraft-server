package lifecycle

import "time"

const (
	// StartTimeout は、起動の受付から接続可能になるまでの上限である。
	StartTimeout = 10 * time.Minute
	// PollInterval は、起動の監視でタスクとサーバを確かめる間隔である。
	PollInterval = 5 * time.Second
	// StaleGrace は、状態が残留しているとみなすまでの猶予である。
	StaleGrace = 5 * time.Minute
	// GamePort はゲーム接続のポートである。
	GamePort = 25565
	// InterruptionMarker は中断の通知（N8）だけに含める語である。
	InterruptionMarker = "SpotInterrupted"
	// StopCodeSpotInterruption は ECS の停止イベントで Spot の中断を表す stopCode である。
	StopCodeSpotInterruption = "SpotInterruption"
)
