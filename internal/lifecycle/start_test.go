package lifecycle_test

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
)

func startRequest() lifecycle.Request {
	return lifecycle.Request{ChannelID: channelID, UserID: userID}
}

func start(t *testing.T, env *lifecycletest.Env) lifecycle.Reply {
	t.Helper()
	reply, err := lifecycle.NewStartServer(env.Deps()).Execute(context.Background(), startRequest())
	if err != nil {
		t.Fatal(err)
	}
	return reply
}

// 条件: 停止中に /mc start を実行する
// 内容: 起動中の状態（TaskARN つき）を作り、N1 をチャンネルへ投稿し、RunTask を 1 回呼び、R1 と監視の指示を返す
func TestStartServer_Stopped_LaunchesOneTask(t *testing.T) {
	env := lifecycletest.NewEnv()

	reply := start(t, env)

	assertFacts(t, observe(env, reply), facts{
		Reply:      lifecycle.MsgStartAccepted,
		Monitoring: true,
		State:      ptr(startingState()),
		Runs:       1,
		Notices:    []lifecycletest.Notice{{ChannelID: channelID, Text: lifecycle.NoticeStarting(userID)}},
	})
}

// 条件: 起動中・稼働中・停止処理中に /mc start を実行する
// 内容: RunTask を呼ばず、状態も変えず、現在の状態を応答する（稼働中は接続先を含む）
func TestStartServer_Busy_RepliesCurrentStateWithoutLaunching(t *testing.T) {
	cases := []struct {
		name  string
		state lifecycle.State
		reply string
	}{
		{"起動中", startingState(), lifecycle.MsgAlreadyStarting},
		{"稼働中", runningState(), lifecycle.MsgAlreadyRunning(endpoint)},
		{"停止処理中", stoppingState(lifecycle.StopCauseUser), lifecycle.MsgStartWhileStopping},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			seed(env, tc.state)

			reply := start(t, env)

			assertFacts(t, observe(env, reply), facts{Reply: tc.reply, State: ptr(tc.state)})
		})
	}
}

// 条件: 停止中に 2 つの /mc start がほぼ同時に実行される
// 内容: RunTask は 1 回だけで、片方は R1、もう片方は R2 を受け取る
func TestStartServer_Concurrent_LaunchesOnlyOnce(t *testing.T) {
	env := lifecycletest.NewEnv()
	const executions = 2

	replies := startConcurrently(t, env, executions)

	got := struct {
		Replies []string
		Runs    int
	}{replies, env.Runner.RunCount()}
	want := struct {
		Replies []string
		Runs    int
	}{sorted(lifecycle.MsgAlreadyStarting, lifecycle.MsgStartAccepted), 1}
	if !reflectEqual(got, want) {
		t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(want))
	}
}

func startConcurrently(t *testing.T, env *lifecycletest.Env, executions int) []string {
	t.Helper()
	useCase := lifecycle.NewStartServer(env.Deps())
	replies := make([]string, executions)
	errs := make([]error, executions)
	var wg sync.WaitGroup
	for i := range executions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reply, err := useCase.Execute(context.Background(), startRequest())
			replies[i], errs[i] = reply.Text, err
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	sort.Strings(replies)
	return replies
}

func sorted(texts ...string) []string {
	sort.Strings(texts)
	return texts
}

// 条件: RunTask が起動を受け付けない（Spot の空き不足ではない）
// 内容: 理由つきの N5 を通知し、状態を消して停止中に戻し、実行者にも同じ文面を返す
func TestStartServer_LaunchRejected_NotifiesReasonAndDiscardsState(t *testing.T) {
	env := lifecycletest.NewEnv()
	const reason = "RESOURCE:ENI"
	env.Runner.Reject(&lifecycle.LaunchRejectedError{Reason: reason})

	reply := start(t, env)

	assertFacts(t, observe(env, reply), facts{
		Reply: lifecycle.NoticeLaunchFailed(reason),
		Notices: []lifecycletest.Notice{
			{ChannelID: channelID, Text: lifecycle.NoticeStarting(userID)},
			{ChannelID: channelID, Text: lifecycle.NoticeLaunchFailed(reason)},
		},
	})
}

// 条件: Spot の空き不足で RunTask が起動を受け付けない
// 内容: オンデマンドへ切り替えず、N7 を通知して停止中に戻す
func TestStartServer_SpotCapacityUnavailable_NotifiesN7WithoutFallback(t *testing.T) {
	env := lifecycletest.NewEnv()
	const reason = "Capacity is unavailable at this time."
	env.Runner.Reject(&lifecycle.LaunchRejectedError{Reason: reason, SpotCapacityUnavailable: true})

	reply := start(t, env)

	assertFacts(t, observe(env, reply), facts{
		Reply: lifecycle.NoticeSpotCapacityUnavailable(reason),
		Notices: []lifecycletest.Notice{
			{ChannelID: channelID, Text: lifecycle.NoticeStarting(userID)},
			{ChannelID: channelID, Text: lifecycle.NoticeSpotCapacityUnavailable(reason)},
		},
	})
}

// 条件: Bot がチャンネルに投稿できない（N1 の投稿に失敗する）
// 内容: RunTask を呼ばずに状態を消し、権限の確認を案内する
func TestStartServer_CannotPostToChannel_DoesNotLaunch(t *testing.T) {
	env := lifecycletest.NewEnv()
	env.Notifier.Fail(errors.New("discord rejected the channel post: status 403"))

	reply := start(t, env)

	assertFacts(t, observe(env, reply), facts{Reply: lifecycle.MsgCannotPost})
}

// 条件: RunTask は成功したが、直後の TaskARN の記録（Replace）が失敗する
// 内容: 起動したタスクを 1 回 Stop し、エラーを返す。状態は TaskARN 未記録の起動中のまま残り、通知は N1 だけになる
func TestStartServer_RecordTaskFails_StopsLaunchedTaskAndReturnsError(t *testing.T) {
	env := lifecycletest.NewEnv()
	env.Store.FailReplace(errors.New("state store unavailable"))

	reply, err := lifecycle.NewStartServer(env.Deps()).Execute(context.Background(), startRequest())

	unrecorded := startingState()
	unrecorded.TaskARN = ""
	type result struct {
		Failed bool
		Facts  facts
	}
	got := result{Failed: err != nil, Facts: observe(env, reply)}
	want := result{Failed: true, Facts: facts{
		State:   ptr(unrecorded),
		Runs:    1,
		Stopped: []string{lifecycletest.TaskARN(1)},
		Notices: []lifecycletest.Notice{{ChannelID: channelID, Text: lifecycle.NoticeStarting(userID)}},
	}}
	if !reflectEqual(got, want) {
		t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(want))
	}
}

// 条件: 停止中に /mc start を実行する
// 内容: 接続許可の掃除を 1 回だけ行い、タスクを 1 つ起動する
func TestStartServer_Stopped_PrunesOnceAndLaunches(t *testing.T) {
	env := lifecycletest.NewEnv()

	reply := start(t, env)

	type result struct {
		Prunes int
		Runs   int
		Reply  string
	}
	got := result{Prunes: env.Permits.PruneCount(), Runs: env.Runner.RunCount(), Reply: reply.Text}
	want := result{Prunes: 1, Runs: 1, Reply: lifecycle.MsgStartAccepted}
	if !reflectEqual(got, want) {
		t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(want))
	}
}

// 条件: 停止中に /mc start を実行したが、接続許可の掃除に失敗する
// 内容: R8 を返し、状態を消し、RunTask も通知も行わない（通知より前に掃除する）
func TestStartServer_PruneFails_DeletesStateAndDoesNotLaunch(t *testing.T) {
	env := lifecycletest.NewEnv()
	env.Permits.Fail(errors.New("security group unavailable"))

	reply := start(t, env)

	assertFacts(t, observe(env, reply), facts{Reply: lifecycle.MsgFailed})
}

// 条件: 起動中・稼働中・停止処理中に /mc start を実行する
// 内容: 接続許可の掃除を行わない
func TestStartServer_Busy_DoesNotPrune(t *testing.T) {
	cases := []struct {
		name  string
		state lifecycle.State
	}{
		{"起動中", startingState()},
		{"稼働中", runningState()},
		{"停止処理中", stoppingState(lifecycle.StopCauseUser)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			seed(env, tc.state)

			start(t, env)

			if got := env.Permits.PruneCount(); got != 0 {
				t.Errorf("PruneCount = %d, want 0", got)
			}
		})
	}
}
