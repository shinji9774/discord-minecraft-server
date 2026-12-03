package lifecycle_test

import (
	"context"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
)

// 条件: 状態（停止中・起動中・停止処理中・稼働中）ごとに /mc status を実行する
// 内容: 状態に応じた応答を返し、状態は変えない
func TestReportStatus_EachState_RepliesState(t *testing.T) {
	cases := []struct {
		name  string
		state *lifecycle.State
		reply string
	}{
		{"停止中", nil, lifecycle.MsgStatusStopped},
		{"起動中", ptr(startingState()), lifecycle.MsgStatusStarting},
		{"停止処理中", ptr(stoppingState(lifecycle.StopCauseUser)), lifecycle.MsgStatusStopping},
		{"稼働中", ptr(runningState()), lifecycle.MsgAlreadyRunning(endpoint)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			if tc.state != nil {
				seed(env, *tc.state)
			}

			reply, err := lifecycle.NewReportStatus(env.Deps()).Execute(context.Background())

			if err != nil {
				t.Fatal(err)
			}
			assertFacts(t, observe(env, reply), facts{Reply: tc.reply, State: tc.state})
		})
	}
}
