package lifecycle_test

import (
	"context"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
)

func monitor(t *testing.T, env *lifecycletest.Env, started lifecycle.Snapshot) {
	t.Helper()
	if err := lifecycle.NewStartupMonitor(env.Deps()).WaitUntilReady(context.Background(), started); err != nil {
		t.Fatal(err)
	}
}

// 条件: 起動中のサーバが、2 回の確認では応答せず、3 回目で応答する
// 内容: 稼働中（接続先つき）になり、通知チャンネルへ N2 を 1 回送る
func TestWaitUntilReady_ReadyAfterRetries_MarksRunningAndNotifiesOnce(t *testing.T) {
	env := lifecycletest.NewEnv()
	started := seed(env, startingState())
	const failuresBeforeReady = 2
	env.Probe.ReadyAfter(failuresBeforeReady, lifecycle.Players{Online: 0, Max: 20})

	monitor(t, env, started)

	assertFacts(t, observe(env, lifecycle.Reply{}), facts{
		State:   ptr(runningState()),
		Notices: []lifecycletest.Notice{{ChannelID: channelID, Text: lifecycle.NoticeReady(endpoint)}},
	})
}

// 条件: StartTimeout を過ぎても接続を受け付けない
// 内容: 停止処理中（start_timeout）にしてタスクを止める。N6 は停止イベントで送るので、ここでは通知しない
func TestWaitUntilReady_NeverReady_ExpiresStart(t *testing.T) {
	env := lifecycletest.NewEnv()
	started := seed(env, startingState())

	monitor(t, env, started)

	assertFacts(t, observe(env, lifecycle.Reply{}), facts{
		State:   ptr(stoppingState(lifecycle.StopCauseStartTimeout)),
		Stopped: []string{lifecycletest.TaskARN(1)},
	})
}

// 条件: Server List Ping には応答するが、最大人数が 0（まだ準備中）のまま
// 内容: 接続可能とみなさず、時間切れになる
func TestWaitUntilReady_MaxPlayersZero_IsNotReady(t *testing.T) {
	env := lifecycletest.NewEnv()
	started := seed(env, startingState())
	env.Probe.ReadyAfter(0, lifecycle.Players{Online: 0, Max: 0})

	monitor(t, env, started)

	assertFacts(t, observe(env, lifecycle.Reply{}), facts{
		State:   ptr(stoppingState(lifecycle.StopCauseStartTimeout)),
		Stopped: []string{lifecycletest.TaskARN(1)},
	})
}

// 条件: 監視の途中でタスクの停止が始まった（/mc stop や中断）
// 内容: 監視をやめ、N2 を送らず、状態も変えない（通知は NotifyStopped が行う）
func TestWaitUntilReady_TaskStopping_EndsWithoutNotice(t *testing.T) {
	env := lifecycletest.NewEnv()
	started := seed(env, startingState())
	env.Runner.SetTask(lifecycletest.TaskARN(1), lifecycle.Task{Stopping: true, PublicIP: publicIP})
	env.Probe.ReadyAfter(0, lifecycle.Players{Online: 0, Max: 20})

	monitor(t, env, started)

	assertFacts(t, observe(env, lifecycle.Reply{}), facts{State: ptr(startingState())})
}
