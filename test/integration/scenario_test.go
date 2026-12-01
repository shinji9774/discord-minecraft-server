//go:build integration

package integration

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/fargate"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/worldrecord"
	"discord-minecraft-server/internal/worldstore"
	"discord-minecraft-server/test/discordfake"
	"discord-minecraft-server/test/ecsfake"
)

const (
	interactionToken = "interaction-token"
	channelID        = "222"
	guildID          = "333"
	userID           = "444"
	waitTimeout      = 30 * time.Second
	pollInterval     = 100 * time.Millisecond
	testTimestamp    = "1700000000"
)

// endpoint は、worker が ec2fake から受け取るパブリック IP と GamePort の組である。
var endpoint = net.JoinHostPort(hostGatewayAlias, strconv.Itoa(lifecycle.GamePort))

func resetFakes() {
	discord.Reset()
	lambdaF.Reset()
	forwardToWorker()
	s3F.Reset()
	ecsF.Reset()
	ec2F.Reset()
	ec2F.SetPublicIP(hostGatewayAlias)
	minecraft.SetPlayers(0, 20)
}

func slashCommandBody(subcommand string) string {
	return `{"type":2,"application_id":"` + discordfake.FakeApplicationID + `","token":"` + interactionToken +
		`","channel_id":"` + channelID + `","guild_id":"` + guildID +
		`","member":{"user":{"id":"` + userID + `"}},` +
		`"data":{"name":"mc","options":[{"name":"` + subcommand + `","type":1}]}}`
}

// runMC は /mc <subcommand> を実行し、count 件目の応答の本文を返す。
func runMC(t *testing.T, subcommand string, count int) string {
	t.Helper()
	invokeIngress(t, slashCommandBody(subcommand), ingressPrivateKey)
	responses := waitFor(t, func() []discordfake.Response { return discord.Responses() }, count)
	return responses[count-1].Content
}

// channelNotices は、チャンネルへの投稿が count 件そろうまで待ち、本文を順に返す。
func channelNotices(t *testing.T, count int) []string {
	t.Helper()
	messages := waitFor(t, func() []discordfake.ChannelMessage { return discord.ChannelMessages() }, count)
	var texts []string
	for _, m := range messages {
		texts = append(texts, m.Content)
	}
	return texts
}

func waitFor[T any](t *testing.T, list func() []T, count int) []T {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for time.Now().Before(deadline) {
		if items := list(); len(items) >= count {
			return items
		}
		time.Sleep(pollInterval)
	}
	t.Fatalf("timed out waiting for %d items; got %d", count, len(list()))
	return nil
}

// startUntilReady は起動を実行し、N1 と N2 が届くまで待つ（Arrange 用）。
func startUntilReady(t *testing.T) {
	t.Helper()
	runMC(t, command.SubcommandStart, 1)
	channelNotices(t, 2)
}

// storedState は状態オブジェクトの要点を返す。無ければ nil。
func storedState(t *testing.T) *stateSummary {
	t.Helper()
	body, ok := s3F.Object(stateBucket, s3state.StateKey)
	if !ok {
		return nil
	}
	var state lifecycle.State
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatal(err)
	}
	return &stateSummary{Status: state.Status, TaskARN: state.TaskARN, Endpoint: state.Endpoint, StopCause: state.StopCause}
}

// stateSummary は状態のうち、実行ごとに変わらない項目である（AcceptedAt は実時刻なので比べない）。
type stateSummary struct {
	Status    lifecycle.Status
	TaskARN   string
	Endpoint  string
	StopCause lifecycle.StopCause
}

// stoppedEvent は EventBridge が taskstopped へ渡す ECS Task State Change（STOPPED）である。
func stoppedEvent(t *testing.T, stopCode, reason string) []byte {
	t.Helper()
	event := map[string]any{
		"version":     "0",
		"id":          "event-1",
		"detail-type": "ECS Task State Change",
		"source":      "aws.ecs",
		"account":     "000000000000",
		"time":        "2026-11-30T12:30:00Z",
		"region":      "ap-northeast-1",
		"resources":   []string{ecsfake.TaskARN(1)},
		"detail": map[string]any{
			"taskArn":       ecsfake.TaskARN(1),
			"clusterArn":    clusterARN,
			"lastStatus":    "STOPPED",
			"desiredStatus": "STOPPED",
			"stopCode":      stopCode,
			"stoppedReason": reason,
			"startedAt":     "2026-11-30T12:01:00Z",
		},
	}
	body, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func invokeIngress(t *testing.T, body string, privateKey ed25519.PrivateKey) events.LambdaFunctionURLResponse {
	t.Helper()
	signature := ed25519.Sign(privateKey, []byte(testTimestamp+body))
	event := events.LambdaFunctionURLRequest{
		Headers: map[string]string{
			"X-Signature-Ed25519":   hex.EncodeToString(signature),
			"X-Signature-Timestamp": testTimestamp,
		},
		Body: body,
	}
	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(ingressURL, "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var got events.LambdaFunctionURLResponse
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("ingress の応答が解釈できない: %v: %s", err, raw)
	}
	return got
}

func invokeRIE(t *testing.T, url string, payload []byte) string {
	t.Helper()
	rieInvocationMu.Lock()
	defer rieInvocationMu.Unlock()
	resp, err := http.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

type startFacts struct {
	Reply             string
	Notices           []string
	CapacityProviders [][]string
	State             *stateSummary
}

// 条件: 停止中に /mc start を実行する
// 内容: R1 を応答し、Spot で 1 つ起動し、N1 と接続先つきの N2 を通知し、稼働中になる
func TestStart_Stopped_NotifiesEndpointWhenReady(t *testing.T) {
	resetFakes()

	reply := runMC(t, command.SubcommandStart, 1)

	var providers [][]string
	notices := channelNotices(t, 2)
	for _, req := range ecsF.RunTaskRequests() {
		providers = append(providers, req.CapacityProviders)
	}
	got := startFacts{Reply: reply, Notices: notices, CapacityProviders: providers, State: storedState(t)}
	want := startFacts{
		Reply:             lifecycle.MsgStartAccepted,
		Notices:           []string{lifecycle.NoticeStarting(userID), lifecycle.NoticeReady(endpoint)},
		CapacityProviders: [][]string{{fargate.CapacityProviderSpot}},
		State:             &stateSummary{Status: lifecycle.StatusRunning, TaskARN: ecsfake.TaskARN(1), Endpoint: endpoint},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// 条件: 稼働中に 2/20 人が接続していて /mc status を実行する
// 内容: 接続先と人数を応答する
func TestStatus_Running_RepliesEndpointAndPlayers(t *testing.T) {
	resetFakes()
	startUntilReady(t)
	players := lifecycle.Players{Online: 2, Max: 20}
	minecraft.SetPlayers(players.Online, players.Max)

	reply := runMC(t, command.SubcommandStatus, 2)

	if want := lifecycle.MsgStatusRunning(endpoint, players); reply != want {
		t.Errorf("got %q, want %q", reply, want)
	}
}

type stopFacts struct {
	Reply   string
	Notices []string
	Stopped []string
	State   *stateSummary
}

// 条件: 稼働中に /mc stop を実行する
// 内容: R5 を応答し、N3 を通知し、タスクを止め、停止処理中（user）になる
func TestStop_Running_StopsTask(t *testing.T) {
	resetFakes()
	startUntilReady(t)

	reply := runMC(t, command.SubcommandStop, 2)

	var stopped []string
	notices := channelNotices(t, 3)
	for _, req := range ecsF.StopTaskRequests() {
		stopped = append(stopped, req.Task)
	}
	got := stopFacts{Reply: reply, Notices: notices[2:], Stopped: stopped, State: storedState(t)}
	want := stopFacts{
		Reply:   lifecycle.MsgStopAccepted,
		Notices: []string{lifecycle.NoticeStopping(userID)},
		Stopped: []string{ecsfake.TaskARN(1)},
		State:   &stateSummary{Status: lifecycle.StatusStopping, TaskARN: ecsfake.TaskARN(1), StopCause: lifecycle.StopCauseUser},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

type stoppedFacts struct {
	LastNotice string
	State      *stateSummary
}

// 条件: 停止イベント（/mc stop による停止・稼働後の Spot 中断）を taskstopped が受ける
// 内容: 停止の原因に応じた通知（N4・N8）を送り、状態を消して停止中に戻す
func TestTaskStopped_StopEvent_NotifiesCauseAndClearsState(t *testing.T) {
	cases := []struct {
		name      string
		stopFirst bool
		stopCode  string
		reason    string
		notice    string
	}{
		{"/mc stop による停止", true, "UserInitiated", fargate.StopReason, lifecycle.NoticeStopped},
		{"稼働後の Spot 中断", false, lifecycle.StopCodeSpotInterruption, "Your Spot Task was interrupted.", lifecycle.NoticeInterrupted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetFakes()
			startUntilReady(t)
			noticesBefore := 2
			if tc.stopFirst {
				runMC(t, command.SubcommandStop, 2)
				noticesBefore = 3
				channelNotices(t, noticesBefore)
			}

			invokeRIE(t, taskStoppedURL, stoppedEvent(t, tc.stopCode, tc.reason))

			notices := channelNotices(t, noticesBefore+1)
			got := stoppedFacts{LastNotice: notices[len(notices)-1], State: storedState(t)}
			if want := (stoppedFacts{LastNotice: tc.notice}); !reflect.DeepEqual(got, want) {
				t.Errorf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

// 条件: 稼働中に最終退避まで済ませた無人停止（saved/idle の稼働記録）の停止イベントを taskstopped が受ける
// 内容: 無人停止の通知に退避の一文を付けた 1 件だけを送り、状態を消して停止中に戻す
func TestTaskStopped_IdleStopWithSavedWorld_NotifiesIdleAndBackupOnce(t *testing.T) {
	resetFakes()
	startUntilReady(t)
	savedAt := time.Date(2026, time.December, 1, 12, 30, 0, 0, time.UTC)
	record, err := json.Marshal(worldrecord.Record{TaskARN: ecsfake.TaskARN(1), Outcome: worldrecord.OutcomeSaved, EndedBy: worldrecord.EndedByIdle, WorldSavedAt: &savedAt})
	if err != nil {
		t.Fatal(err)
	}
	s3F.PutObject(stateBucket, worldstore.RunRecordKey, record)
	noticesBefore := 2

	invokeRIE(t, taskStoppedURL, stoppedEvent(t, "EssentialContainerExited", "Essential container in task exited"))

	notices := channelNotices(t, noticesBefore+1)
	got := stoppedFacts{LastNotice: notices[len(notices)-1], State: storedState(t)}
	if want := (stoppedFacts{LastNotice: lifecycle.NoticeIdleStopped + "\nワールドを保存しました。"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if len(notices) != noticesBefore+1 {
		t.Errorf("got %d notices, want %d", len(notices), noticesBefore+1)
	}
}
