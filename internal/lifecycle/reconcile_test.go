package lifecycle_test

import (
	"context"
	"testing"
	"time"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
)

// 条件: 状態とタスクの組み合わせごとに Diagnose する（境界は「猶予ちょうど」と「猶予を 1 秒過ぎた」）
// 内容: 設計書の Reconciler の表どおりの動作を返す
func TestDiagnose_StateAndTask_ReturnsAction(t *testing.T) {
	unrecorded := startingState()
	unrecorded.TaskARN = ""
	stoppedAt := lifecycletest.Epoch
	cases := []struct {
		name  string
		state lifecycle.State
		task  *lifecycle.Task
		now   time.Time
		want  lifecycle.Action
	}{
		{"TaskARN 未記録で猶予を過ぎた", unrecorded, nil, lifecycletest.Epoch.Add(lifecycle.StaleGrace + time.Second), lifecycle.ActionDiscard},
		{"TaskARN 未記録で猶予ちょうど", unrecorded, nil, lifecycletest.Epoch.Add(lifecycle.StaleGrace), lifecycle.ActionNone},
		{"タスクが見つからない", runningState(), nil, lifecycletest.Epoch, lifecycle.ActionDiscard},
		{"タスクが停止して猶予を過ぎた", runningState(), &lifecycle.Task{Stopped: true, StoppedAt: stoppedAt}, stoppedAt.Add(lifecycle.StaleGrace + time.Second), lifecycle.ActionDiscard},
		{"タスクが停止して猶予ちょうど", runningState(), &lifecycle.Task{Stopped: true, StoppedAt: stoppedAt}, stoppedAt.Add(lifecycle.StaleGrace), lifecycle.ActionNone},
		{"起動中のまま時間切れと猶予を過ぎた", startingState(), &lifecycle.Task{}, lifecycletest.Epoch.Add(lifecycle.StartTimeout + lifecycle.StaleGrace + time.Second), lifecycle.ActionExpireStart},
		{"起動中で時間切れと猶予ちょうど", startingState(), &lifecycle.Task{}, lifecycletest.Epoch.Add(lifecycle.StartTimeout + lifecycle.StaleGrace), lifecycle.ActionNone},
		{"稼働中でタスクが動いている", runningState(), &lifecycle.Task{PublicIP: publicIP}, lifecycletest.Epoch.Add(time.Hour), lifecycle.ActionNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := lifecycle.Diagnose(tc.state, tc.task, tc.now)

			if got != tc.want {
				t.Errorf("Diagnose = %v, want %v", got, tc.want)
			}
		})
	}
}

type reconcileFacts struct {
	Current lifecycle.Status
	World   facts
}

func reconcile(t *testing.T, env *lifecycletest.Env) reconcileFacts {
	t.Helper()
	current, err := lifecycle.NewReconciler(env.Deps()).Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return reconcileFacts{Current: current.State.Status, World: observe(env, lifecycle.Reply{})}
}

// 条件: TaskARN を記録しないまま worker が終わり、受付から猶予を過ぎた
// 内容: 状態を消し、停止中として返す
func TestCurrent_UnrecordedStateBeyondGrace_DiscardsState(t *testing.T) {
	env := lifecycletest.NewEnv()
	unrecorded := startingState()
	unrecorded.TaskARN = ""
	env.Store.Seed(unrecorded)
	env.Clock.Advance(lifecycle.StaleGrace + time.Second)

	got := reconcile(t, env)

	want := reconcileFacts{Current: lifecycle.StatusStopped}
	if !reflectEqual(got, want) {
		t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(want))
	}
}

// 条件: 起動の監視が途中で終わり、受付から StartTimeout と猶予を過ぎても起動中のまま
// 内容: 時間切れと同じく停止処理中（start_timeout）にしてタスクを止める
func TestCurrent_StartingBeyondTimeout_ExpiresStart(t *testing.T) {
	env := lifecycletest.NewEnv()
	seed(env, startingState())
	env.Clock.Advance(lifecycle.StartTimeout + lifecycle.StaleGrace + time.Second)

	got := reconcile(t, env)

	want := reconcileFacts{
		Current: lifecycle.StatusStopping,
		World: facts{
			State:   ptr(stoppingState(lifecycle.StopCauseStartTimeout)),
			Stopped: []string{lifecycletest.TaskARN(1)},
		},
	}
	if !reflectEqual(got, want) {
		t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(want))
	}
}

// 条件: 稼働中でタスクも動いている
// 内容: 何も変えずに現在の状態を返す
func TestCurrent_HealthyRunning_LeavesState(t *testing.T) {
	env := lifecycletest.NewEnv()
	seed(env, runningState())

	got := reconcile(t, env)

	want := reconcileFacts{Current: lifecycle.StatusRunning, World: facts{State: ptr(runningState())}}
	if !reflectEqual(got, want) {
		t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(want))
	}
}
