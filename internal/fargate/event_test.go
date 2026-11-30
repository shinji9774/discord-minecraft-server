package fargate_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/fargate"
	"discord-minecraft-server/internal/lifecycle"
)

const stoppedTaskARN = "arn:aws:ecs:ap-northeast-1:000000000000:task/minecraft/1"

type parseResult struct {
	Event  lifecycle.TaskStopped
	Failed bool
}

// 条件: EventBridge の ECS Task State Change（STOPPED）の detail を解釈する
// 内容: タスク ARN・stopCode・stoppedReason を取り出し、startedAt があれば開始済みとする。壊れた JSON はエラー
func TestParseStoppedEvent_Detail_ReturnsTaskStopped(t *testing.T) {
	cases := []struct {
		name   string
		detail string
		want   parseResult
	}{
		{
			"開始後の Spot 中断",
			`{"taskArn":"` + stoppedTaskARN + `","lastStatus":"STOPPED","stopCode":"SpotInterruption","stoppedReason":"Your Spot Task was interrupted.","startedAt":"2026-11-30T12:01:00.123Z"}`,
			parseResult{Event: lifecycle.TaskStopped{TaskARN: stoppedTaskARN, StopCode: "SpotInterruption", StoppedReason: "Your Spot Task was interrupted.", Started: true}},
		},
		{
			"開始前の停止",
			`{"taskArn":"` + stoppedTaskARN + `","lastStatus":"STOPPED","stopCode":"TaskFailedToStart","stoppedReason":"CannotPullContainerError"}`,
			parseResult{Event: lifecycle.TaskStopped{TaskARN: stoppedTaskARN, StopCode: "TaskFailedToStart", StoppedReason: "CannotPullContainerError"}},
		},
		{"taskArn が無い", `{"lastStatus":"STOPPED"}`, parseResult{Failed: true}},
		{"壊れた JSON", `{`, parseResult{Failed: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event, err := fargate.ParseStoppedEvent(json.RawMessage(tc.detail))

			if got := (parseResult{Event: event, Failed: err != nil}); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
