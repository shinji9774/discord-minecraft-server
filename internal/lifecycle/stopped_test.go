package lifecycle_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
	"discord-minecraft-server/internal/worldrecord"
)

const (
	userInitiated = "UserInitiated"
	essentialExit = "EssentialContainerExited"
	exitReason    = "Essential container in task exited"
	spotReason    = "Your Spot Task was interrupted."

	backupSaved       = "ワールドを保存しました。"
	backupNotSavedAt  = "ワールドを保存できませんでした。保存されているワールドは 2026-12-01 21:30（日本時間）時点のものです。"
	backupNotSavedNil = "ワールドを保存できませんでした。保存されているワールドはありません。"
)

// 保管先のワールドを退避した時刻（UTC）。日本時間では 2026-12-01 21:30 になる。
var worldSavedAt = time.Date(2026, time.December, 1, 12, 30, 0, 0, time.UTC)

func runRecord(outcome worldrecord.Outcome, endedBy worldrecord.EndedBy, savedAt *time.Time) worldrecord.Record {
	return worldrecord.Record{TaskARN: lifecycletest.TaskARN(1), Outcome: outcome, EndedBy: endedBy, WorldSavedAt: savedAt}
}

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

// 条件: 稼働記録（保存済み・稼働中のまま・未保存・復元失敗）と停止の原因の組み合わせごとに停止イベントを受ける
// 内容: 通知は 1 件だけ。復元失敗以外は通知文の後ろに退避の一文が付き、復元失敗は専用の文面だけになる
func TestNotifyStopped_WithRunRecord_NotifiesCauseAndBackupLine(t *testing.T) {
	cases := []struct {
		name   string
		state  lifecycle.State
		event  lifecycle.TaskStopped
		record worldrecord.Record
		notice string
	}{
		{"無人による停止で保存済み", runningState(), stoppedEvent(essentialExit, exitReason, true),
			runRecord(worldrecord.OutcomeSaved, worldrecord.EndedByIdle, &worldSavedAt),
			lifecycle.NoticeIdleStopped + "\n" + backupSaved},
		{"/mc stop による停止で保存済み", stoppingState(lifecycle.StopCauseUser), stoppedEvent(userInitiated, "Task stopped by user", true),
			runRecord(worldrecord.OutcomeSaved, worldrecord.EndedByTerminated, &worldSavedAt),
			lifecycle.NoticeStopped + "\n" + backupSaved},
		{"Spot 中断で記録が稼働中のまま", runningState(), stoppedEvent(lifecycle.StopCodeSpotInterruption, spotReason, true),
			runRecord(worldrecord.OutcomeRunning, "", &worldSavedAt),
			lifecycle.NoticeInterrupted + "\n" + backupNotSavedAt},
		{"クラッシュで保管先にワールドが無い", runningState(), stoppedEvent(essentialExit, exitReason, true),
			runRecord(worldrecord.OutcomeNotSaved, worldrecord.EndedByCrashed, nil),
			lifecycle.NoticeUnexpectedStop(exitReason) + "\n" + backupNotSavedNil},
		{"復元失敗は起動時間切れより優先され一文を付けない", stoppingState(lifecycle.StopCauseStartTimeout), stoppedEvent(userInitiated, "Task stopped by user", true),
			runRecord(worldrecord.OutcomeRestoreFailed, "", nil),
			lifecycle.NoticeRestoreFailed},
		{"/mc stop は無人停止より優先される", stoppingState(lifecycle.StopCauseUser), stoppedEvent(userInitiated, "Task stopped by user", true),
			runRecord(worldrecord.OutcomeSaved, worldrecord.EndedByIdle, &worldSavedAt),
			lifecycle.NoticeStopped + "\n" + backupSaved},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := lifecycletest.NewEnv()
			env.Store.Seed(tc.state)
			env.Records.Seed(tc.record)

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

// 条件: 稼働記録の読み取りが失敗する
// 内容: エラーを返し、状態を残し、何も通知しない（Lambda の再試行で同じ判定をやり直せる）
func TestNotifyStopped_RunRecordReadFails_ReturnsErrorAndKeepsState(t *testing.T) {
	env := lifecycletest.NewEnv()
	state := runningState()
	env.Store.Seed(state)
	readErr := errors.New("run record unavailable")
	env.Records.Fail(readErr)

	err := handleStopped(env, stoppedEvent(essentialExit, exitReason, true))

	if !errors.Is(err, readErr) {
		t.Errorf("got error %v, want it to wrap %v", err, readErr)
	}
	assertFacts(t, observe(env, lifecycle.Reply{}), facts{State: &state})
}
