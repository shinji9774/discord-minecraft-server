package lifecycle_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
)

const (
	channelID      = "100" // コマンドを実行したチャンネル（通知チャンネル）
	otherChannelID = "200" // 別のチャンネル
	userID         = "300"
	publicIP       = "203.0.113.10"
	endpoint       = "203.0.113.10:25565" // publicIP と GamePort の組
)

// startingState は、RunTask を終えて TaskARN を記録した起動中の状態である。
func startingState() lifecycle.State {
	return lifecycle.State{
		Status:          lifecycle.StatusStarting,
		TaskARN:         lifecycletest.TaskARN(1),
		NotifyChannelID: channelID,
		AcceptedAt:      lifecycletest.Epoch,
	}
}

func runningState() lifecycle.State {
	state := startingState()
	state.Status = lifecycle.StatusRunning
	state.Endpoint = endpoint
	return state
}

func stoppingState(cause lifecycle.StopCause) lifecycle.State {
	state := startingState()
	state.Status = lifecycle.StatusStopping
	state.StopCause = cause
	return state
}

// seed は状態を置き、TaskARN があれば ECS 上の動いているタスク（パブリック IP つき）も置く。
func seed(env *lifecycletest.Env, state lifecycle.State) lifecycle.Snapshot {
	if state.TaskARN != "" {
		env.Runner.SetTask(state.TaskARN, lifecycle.Task{PublicIP: publicIP})
	}
	return env.Store.Seed(state)
}

// facts はユースケースを実行したあとの、外から観測できる結果の全体である。
type facts struct {
	Reply      string
	Monitoring bool
	State      *lifecycle.State
	Runs       int
	Stopped    []string
	Notices    []lifecycletest.Notice
}

func observe(env *lifecycletest.Env, reply lifecycle.Reply) facts {
	return facts{
		Reply:      reply.Text,
		Monitoring: reply.Monitor != nil,
		State:      env.Store.State(),
		Runs:       env.Runner.RunCount(),
		Stopped:    env.Runner.StoppedTasks(),
		Notices:    env.Notifier.Notices(),
	}
}

func assertFacts(t *testing.T, got, want facts) {
	t.Helper()
	if !reflectEqual(got, want) {
		t.Errorf("got  %s\nwant %s", toJSON(got), toJSON(want))
	}
}

// reflectEqual は、facts 以外の結果の組（テストごとの小さな struct）を一括で比べる。
func reflectEqual(got, want any) bool {
	return reflect.DeepEqual(got, want)
}

func toJSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err.Error()
	}
	return string(b)
}

// ptr は値のポインタを返す（facts.State の期待値用）。
func ptr[T any](v T) *T {
	return &v
}
