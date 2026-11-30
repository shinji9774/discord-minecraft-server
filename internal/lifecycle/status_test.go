package lifecycle_test

import (
	"context"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
)

// 条件: 状態（停止中・起動中・停止処理中・稼働中）ごとに /mc status を実行する（稼働中は人数を取れる場合と取れない場合）
// 内容: 状態に応じた応答を返し、状態は変えない
func TestReportStatus_EachState_RepliesState(t *testing.T) {
	players := lifecycle.Players{Online: 2, Max: 20}
	cases := []struct {
		name       string
		state      *lifecycle.State
		probeReady bool
		reply      string
	}{
		{"停止中", nil, false, lifecycle.MsgStatusStopped},
		{"起動中", ptr(startingState()), false, lifecycle.MsgStatusStarting},
		{"停止処理中", ptr(stoppingState(lifecycle.StopCauseUser)), false, lifecycle.MsgStatusStopping},
		{"稼働中で人数を取得できる", ptr(runningState()), true, lifecycle.MsgStatusRunning(endpoint, players)},
		{"稼働中で人数を取得できない", ptr(runningState()), false, lifecycle.MsgStatusRunningUnknownPlayers(endpoint)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			if tc.state != nil {
				seed(env, *tc.state)
			}
			if tc.probeReady {
				env.Probe.ReadyAfter(0, players)
			}

			reply, err := lifecycle.NewReportStatus(env.Deps()).Execute(context.Background())

			if err != nil {
				t.Fatal(err)
			}
			assertFacts(t, observe(env, reply), facts{Reply: tc.reply, State: tc.state})
		})
	}
}
