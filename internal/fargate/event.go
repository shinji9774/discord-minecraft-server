package fargate

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"discord-minecraft-server/internal/lifecycle"
)

var errMissingTaskARN = errors.New("task state change has no taskArn")

// stoppedDetail は EventBridge の ECS Task State Change の detail のうち、使う項目である。
type stoppedDetail struct {
	TaskARN       string     `json:"taskArn"`
	StopCode      string     `json:"stopCode"`
	StoppedReason string     `json:"stoppedReason"`
	StartedAt     *time.Time `json:"startedAt"`
}

// ParseStoppedEvent は停止イベントの detail を TaskStopped にする。startedAt があれば開始済みとする。
func ParseStoppedEvent(detail json.RawMessage) (lifecycle.TaskStopped, error) {
	var d stoppedDetail
	if err := json.Unmarshal(detail, &d); err != nil {
		return lifecycle.TaskStopped{}, fmt.Errorf("decode task state change: %w", err)
	}
	if d.TaskARN == "" {
		return lifecycle.TaskStopped{}, errMissingTaskARN
	}
	return lifecycle.TaskStopped{
		TaskARN:       d.TaskARN,
		StopCode:      d.StopCode,
		StoppedReason: d.StoppedReason,
		Started:       d.StartedAt != nil,
	}, nil
}
