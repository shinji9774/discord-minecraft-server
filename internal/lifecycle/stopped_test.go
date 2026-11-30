package lifecycle_test

import (
	"context"
	"errors"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
)

const (
	userInitiated = "UserInitiated"
	essentialExit = "EssentialContainerExited"
	exitReason    = "Essential container in task exited"
	spotReason    = "Your Spot Task was interrupted."
)

func stoppedEvent(stopCode, reason string, started bool) lifecycle.TaskStopped {
	return lifecycle.TaskStopped{TaskARN: lifecycletest.TaskARN(1), StopCode: stopCode, StoppedReason: reason, Started: started}
}

func handleStopped(env *lifecycletest.Env, ev lifecycle.TaskStopped) error {
	return lifecycle.NewNotifyStopped(env.Deps()).Handle(context.Background(), ev)
}

// 条件: 停止の原因（状態の StopCause・イベントの stopCode・開始済みか）の組み合わせごとに停止イベントを受ける
// 内容: 設計書の分類表の順で 1 つの通知を通知チャンネルへ送り、状態を消して停止中に戻す
func TestNotifyStopped_EachCause_NotifiesClassifiedMessage(t *testing.T) {
	cases := []struct {
		name   string
		state  lifecycle.State
		event  lifecycle.TaskStopped
		notice string
	}{
		{"1: /mc stop による停止", stoppingState(lifecycle.StopCauseUser), stoppedEvent(userInitiated, "Task stopped by user", true), lifecycle.NoticeStopped},
		{"2: 起動の時間切れ", stoppingState(lifecycle.StopCauseStartTimeout), stoppedEvent(userInitiated, "Task stopped by user", true), lifecycle.NoticeStartTimedOut()},
		{"3: 稼働後の Spot 中断", runningState(), stoppedEvent(lifecycle.StopCodeSpotInterruption, spotReason, true), lifecycle.NoticeInterrupted},
		{"4: 開始前の Spot 中断", startingState(), stoppedEvent(lifecycle.StopCodeSpotInterruption, spotReason, false), lifecycle.NoticeSpotCapacityUnavailable(spotReason)},
		{"5: 起動中の異常終了", startingState(), stoppedEvent(essentialExit, exitReason, true), lifecycle.NoticeLaunchFailed(exitReason)},
		{"6: 稼働中の異常終了", runningState(), stoppedEvent(essentialExit, exitReason, true), lifecycle.NoticeUnexpectedStop(exitReason)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			env.Store.Seed(tc.state)

			err := handleStopped(env, tc.event)

			if err != nil {
				t.Fatal(err)
			}
			assertFacts(t, observe(env, lifecycle.Reply{}), facts{
				Notices: []lifecycletest.Notice{{ChannelID: channelID, Text: tc.notice}},
			})
		})
	}
}

// 条件: 同じ停止イベントが 2 回届く（EventBridge の再送）
// 内容: 通知は 1 回だけ
func TestNotifyStopped_DuplicateEvent_NotifiesOnce(t *testing.T) {
	env := lifecycletest.NewEnv()
	env.Store.Seed(stoppingState(lifecycle.StopCauseUser))
	ev := stoppedEvent(userInitiated, "Task stopped by user", true)
	if err := handleStopped(env, ev); err != nil {
		t.Fatal(err)
	}

	err := handleStopped(env, ev)

	if err != nil {
		t.Fatal(err)
	}
	assertFacts(t, observe(env, lifecycle.Reply{}), facts{
		Notices: []lifecycletest.Notice{{ChannelID: channelID, Text: lifecycle.NoticeStopped}},
	})
}

type ignoredFacts struct {
	ErrNotRecorded bool
	World          facts
}

// 条件: 状態が無い・別のタスクの状態がある・TaskARN がまだ記録されていない
// 内容: 何も通知せず状態も変えない。記録前のときだけ ErrTaskNotRecorded を返して Lambda の再試行に任せる
func TestNotifyStopped_UnrelatedOrUnrecorded_LeavesState(t *testing.T) {
	otherTask := runningState()
	otherTask.TaskARN = lifecycletest.TaskARN(2)
	unrecorded := startingState()
	unrecorded.TaskARN = ""
	cases := []struct {
		name  string
		state *lifecycle.State
		want  ignoredFacts
	}{
		{"状態が無い", nil, ignoredFacts{}},
		{"別のタスクの状態", &otherTask, ignoredFacts{World: facts{State: &otherTask}}},
		{"TaskARN の記録前", &unrecorded, ignoredFacts{ErrNotRecorded: true, World: facts{State: &unrecorded}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			if tc.state != nil {
				env.Store.Seed(*tc.state)
			}

			err := handleStopped(env, stoppedEvent(essentialExit, exitReason, true))

			got := ignoredFacts{ErrNotRecorded: errors.Is(err, lifecycle.ErrTaskNotRecorded), World: observe(env, lifecycle.Reply{})}
			if !reflectEqual(got, tc.want) {
				t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(tc.want))
			}
		})
	}
}
