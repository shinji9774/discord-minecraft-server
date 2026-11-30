package lifecycle_test

import (
	"context"
	"errors"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
)

// stopRequest は、起動を実行したのとは別のチャンネルからの /mc stop である（N3 の宛先を区別するため）。
func stopRequest() lifecycle.Request {
	return lifecycle.Request{ChannelID: otherChannelID, UserID: userID}
}

func stop(t *testing.T, env *lifecycletest.Env) lifecycle.Reply {
	t.Helper()
	reply, err := lifecycle.NewStopServer(env.Deps()).Execute(context.Background(), stopRequest())
	if err != nil {
		t.Fatal(err)
	}
	return reply
}

// 条件: 起動中・稼働中に /mc stop を実行する
// 内容: 停止処理中（user）にし、実行されたチャンネルへ N3 を送り、タスクを止め、R5 を返す
func TestStopServer_StartingOrRunning_StopsTask(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state lifecycle.State
	}{
		{"起動中", startingState()},
		{"稼働中", runningState()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			seed(env, tc.state)

			reply := stop(t, env)

			assertFacts(t, observe(env, reply), facts{
				Reply:   lifecycle.MsgStopAccepted,
				State:   ptr(stoppingState(lifecycle.StopCauseUser)),
				Stopped: []string{lifecycletest.TaskARN(1)},
				Notices: []lifecycletest.Notice{{ChannelID: otherChannelID, Text: lifecycle.NoticeStopping(userID)}},
			})
		})
	}
}

// 条件: 停止中・TaskARN の記録前に /mc stop を実行する
// 内容: 状態を変えず、タスクも止めず、それぞれの応答を返す（エラーにしない）
func TestStopServer_NothingToStop_RepliesWithoutChange(t *testing.T) {
	unrecorded := startingState()
	unrecorded.TaskARN = ""
	cases := []struct {
		name  string
		state *lifecycle.State
		reply string
	}{
		{"停止中", nil, lifecycle.MsgAlreadyStopped},
		{"TaskARN の記録前", &unrecorded, lifecycle.MsgStopBeforeTaskRecorded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			if tc.state != nil {
				seed(env, *tc.state)
			}

			reply := stop(t, env)

			assertFacts(t, observe(env, reply), facts{Reply: tc.reply, State: tc.state})
		})
	}
}

// 条件: 停止処理中に /mc stop を実行する
// 内容: 状態は変えず、N3 も送らず、タスクの停止を再要求し、R5 相当の MsgAlreadyStopping を返す
func TestStopServer_Stopping_RequestsTaskStopAgain(t *testing.T) {
	env := lifecycletest.NewEnv()
	seed(env, stoppingState(lifecycle.StopCauseUser))

	reply := stop(t, env)

	assertFacts(t, observe(env, reply), facts{
		Reply:   lifecycle.MsgAlreadyStopping,
		State:   ptr(stoppingState(lifecycle.StopCauseUser)),
		Stopped: []string{lifecycletest.TaskARN(1)},
	})
}

// 条件: 稼働中の /mc stop で Runner.Stop が失敗し、続けてもう一度 /mc stop を実行する
// 内容: 1 回目はエラーを返して停止処理中になり、2 回目は Stop を再度呼んで MsgAlreadyStopping を返す（固着から回復する）。N3 は 1 回目の分だけ
func TestStopServer_RunnerStopFailedOnce_RecoversOnNextStop(t *testing.T) {
	env := lifecycletest.NewEnv()
	seed(env, runningState())
	env.Runner.FailStop(errors.New("ecs stop task: throttled"))
	_, firstErr := lifecycle.NewStopServer(env.Deps()).Execute(context.Background(), stopRequest())

	reply, err := lifecycle.NewStopServer(env.Deps()).Execute(context.Background(), stopRequest())

	type result struct {
		FirstFailed bool
		SecondErr   error
		Facts       facts
	}
	got := result{FirstFailed: firstErr != nil, SecondErr: err, Facts: observe(env, reply)}
	want := result{FirstFailed: true, Facts: facts{
		Reply:   lifecycle.MsgAlreadyStopping,
		State:   ptr(stoppingState(lifecycle.StopCauseUser)),
		Stopped: []string{lifecycletest.TaskARN(1)},
		Notices: []lifecycletest.Notice{{ChannelID: otherChannelID, Text: lifecycle.NoticeStopping(userID)}},
	}}
	if !reflectEqual(got, want) {
		t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(want))
	}
}

// 条件: N3 を投稿できない
// 内容: 停止は続ける（状態を停止処理中にしてタスクを止める）
func TestStopServer_CannotPost_StillStops(t *testing.T) {
	env := lifecycletest.NewEnv()
	seed(env, runningState())
	env.Notifier.Fail(errors.New("discord rejected the channel post: status 403"))

	reply := stop(t, env)

	assertFacts(t, observe(env, reply), facts{
		Reply:   lifecycle.MsgStopAccepted,
		State:   ptr(stoppingState(lifecycle.StopCauseUser)),
		Stopped: []string{lifecycletest.TaskARN(1)},
	})
}

// 条件: 稼働中に /mc stop を実行し、状態の書き込み（Replace）が 1 回だけ競合する
// 内容: 状態を読み直して再試行し、停止処理中にしてタスクを止め、R5 を返す。N3 は成功した 1 回分だけ送る
func TestStopServer_StateConflictOnce_RetriesAndStops(t *testing.T) {
	env := lifecycletest.NewEnv()
	seed(env, runningState())
	env.Store.FailReplace(lifecycle.ErrStateConflict)

	reply := stop(t, env)

	assertFacts(t, observe(env, reply), facts{
		Reply:   lifecycle.MsgStopAccepted,
		State:   ptr(stoppingState(lifecycle.StopCauseUser)),
		Stopped: []string{lifecycletest.TaskARN(1)},
		Notices: []lifecycletest.Notice{{ChannelID: otherChannelID, Text: lifecycle.NoticeStopping(userID)}},
	})
}

// stopAttemptLimit は StopServer が競合で試みる回数の上限（stop.go の maxStopAttempts）である。
const stopAttemptLimit = 3

// 条件: 稼働中に /mc stop を実行し、Replace が上限（stopAttemptLimit）回続けて競合する
// 内容: 上限で打ち切って ErrStateConflict を返す。状態は稼働中のまま、タスクも止めず、通知もしない。
// 競合は上限と同じ回数だけ仕込むので、打ち切らずに 4 回目を試せば成功してしまう。状態が変わらないことで打ち切りを確かめる
func TestStopServer_StateConflictPersists_GivesUpAfterMaxAttempts(t *testing.T) {
	env := lifecycletest.NewEnv()
	seed(env, runningState())
	conflicts := make([]error, stopAttemptLimit)
	for i := range conflicts {
		conflicts[i] = lifecycle.ErrStateConflict
	}
	env.Store.FailReplace(conflicts...)

	reply, err := lifecycle.NewStopServer(env.Deps()).Execute(context.Background(), stopRequest())

	type result struct {
		IsStateConflict bool
		Facts           facts
	}
	got := result{IsStateConflict: errors.Is(err, lifecycle.ErrStateConflict), Facts: observe(env, reply)}
	want := result{IsStateConflict: true, Facts: facts{State: ptr(runningState())}}
	if !reflectEqual(got, want) {
		t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(want))
	}
}
