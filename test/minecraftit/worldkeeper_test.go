//go:build integration

// Package minecraftit は実際の Minecraft イメージ（worldkeeper 入り）を、ホストの fake の S3 とタスクメタデータにつないで動かす結合テスト。
// 4 つのテストは同じ保管先を共有し、ソースの順（初回起動と停止、再起動と復元、無人の自動停止、ホワイトリストの反映）に実行する。
package minecraftit_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"

	"discord-minecraft-server/internal/whiteliststore"
	"discord-minecraft-server/internal/worldkeeper"
	"discord-minecraft-server/internal/worldrecord"
	"discord-minecraft-server/internal/worldstore"
	"discord-minecraft-server/test/s3fake"
)

const (
	envImage     = "MINECRAFT_TEST_IMAGE"
	defaultImage = "discord-minecraft-server-minecraft:test"

	hostGatewayAlias = "host.docker.internal"
	hostGatewayEntry = hostGatewayAlias + ":host-gateway"

	worldBucket      = "world-bucket"
	metadataTaskPath = "/task"
	taskARNFormat    = "arn:aws:ecs:ap-northeast-1:000000000000:task/it/%d"
	awsRegion        = "ap-northeast-1"
	dummyCredential  = "test"
	heapForTest      = "1G"

	gamePort         = "25565"
	levelDatPath     = "level.dat"
	runnerWithFlag   = "mc-server-runner " + worldkeeper.SkipDelayWhenEmptyFlag
	saveOffCommand   = "save-off"
	restoreSucceeded = "world.restore.succeeded"

	envEula                = "EULA"
	envMemory              = "MEMORY"
	envWorldBucketName     = "WORLD_BUCKET_NAME"
	envMetadataURI         = "ECS_CONTAINER_METADATA_URI_V4"
	envS3Endpoint          = "AWS_ENDPOINT_URL_S3"
	envRegion              = "AWS_REGION"
	envAccessKeyID         = "AWS_ACCESS_KEY_ID"
	envSecretAccessKey     = "AWS_SECRET_ACCESS_KEY"
	envAutostopTimeoutInit = "AUTOSTOP_TIMEOUT_INIT"
	eulaAccepted           = "TRUE"

	shortInitTimeoutSeconds = "30"

	whitelistListCommand    = "whitelist list"
	steveWhitelist          = `[{"uuid":"01234567-89ab-cdef-0123-456789abcdef","name":"Steve"}]`
	steveAndAlexWhitelist   = `[{"uuid":"01234567-89ab-cdef-0123-456789abcdef","name":"Steve"},{"uuid":"fedcba98-7654-3210-fedc-ba9876543210","name":"Alex"}]`
	whitelistReflectTimeout = 60 * time.Second

	readyTimeout     = 10 * time.Minute
	idleExitTimeout  = 10 * time.Minute
	pollInterval     = 5 * time.Second
	commandTimeout   = 1 * time.Minute
	stopGracePeriod  = 120 * time.Second
	stopTimeout      = 3 * time.Minute
	maxEmptyStopTime = 20 * time.Second
	cleanupTimeout   = 1 * time.Minute
)

// 4 つのテストで共有する保管先と、タスクの連番。
var (
	s3F          = s3fake.New()
	taskSequence atomic.Int64
)

// worldkeeper が出す構造化ログの 1 行のうち、復元の結果を読むのに要る部分。
type restoreLog struct {
	Msg   string `json:"msg"`
	Found bool   `json:"found"`
	Files int    `json:"files"`
}

type whitelistResult struct {
	AtStartHasSteve bool
	AfterAddHasAlex bool
}

type restoreResult struct {
	Found bool
	Files int
}

// 条件: 保管先が空の状態で起動し、プレイヤーがいないまま save-off を送ってから手動停止（SIGTERM）する
// 内容: 停止予告を省いて 20 秒以内に止まり、稼働記録が saved/terminated になり、save-off 後に level.dat が退避される
func TestWorldkeeper_FirstStartThenStop_SavesWorldAndRecordsTerminated(t *testing.T) {
	arn := nextTaskARN()
	c := startServer(t, arn, nil)
	waitUntilReady(t, c)
	assertRunnerHasSkipFlag(t, c)
	saveOffAt := time.Now()
	execIn(t, c, "rcon-cli", saveOffCommand)

	stopDuration := stopContainer(t, c)

	if stopDuration > maxEmptyStopTime {
		t.Errorf("empty server took %s to stop (limit %s)", stopDuration, maxEmptyStopTime)
	}
	assertRecord(t, readRecord(t), worldrecord.Record{TaskARN: arn, Outcome: worldrecord.OutcomeSaved, EndedBy: worldrecord.EndedByTerminated})
	levelDat := findEntry(t, readManifest(t), levelDatPath)
	if !levelDat.ModTime.After(saveOffAt) {
		t.Errorf("level.dat modTime %s is not after save-off at %s", levelDat.ModTime, saveOffAt)
	}
}

// 条件: 1 つ目のテストが退避したワールドを持つ保管先で、再び起動する
// 内容: ログの world.restore.succeeded が found=true で、files がマニフェストの件数と一致する
func TestWorldkeeper_RestartWithSameBucket_RestoresWorld(t *testing.T) {
	saved := readManifest(t)
	c := startServer(t, nextTaskARN(), nil)
	waitUntilReady(t, c)

	got := readRestoreResult(t, c)

	want := restoreResult{Found: true, Files: len(saved.Files)}
	if got != want {
		t.Errorf("restore result = %+v, want %+v", got, want)
	}
}

// 条件: AUTOSTOP_TIMEOUT_INIT=30 で起動し、誰も接続しない
// 内容: コンテナが自ら終了コード 0 で終わり、稼働記録が saved/idle になる
func TestWorldkeeper_NoPlayersWithShortInitTimeout_StopsAsIdleAndSaves(t *testing.T) {
	arn := nextTaskARN()
	c := startServer(t, arn, map[string]string{envAutostopTimeoutInit: shortInitTimeoutSeconds})

	exitCode := waitForExit(t, c)

	if exitCode != 0 {
		t.Errorf("exit code = %d, want 0", exitCode)
	}
	assertRecord(t, readRecord(t), worldrecord.Record{TaskARN: arn, Outcome: worldrecord.OutcomeSaved, EndedBy: worldrecord.EndedByIdle})
}

// 条件: 保管先の whitelist.json に Steve を置いて起動し、稼働中に本文へ Alex を足す
// 内容: 起動後の whitelist list に Steve が含まれ、足してから 60 秒以内に whitelist list に Alex が含まれる
// 備考: 反映の待ち合わせを伴うため、Act は 1 行にならない
func TestWorldkeeper_PublishedWhitelist_AppliesAtStartAndWhileRunning(t *testing.T) {
	s3F.PutObject(worldBucket, whiteliststore.ObjectKey, []byte(steveWhitelist))
	c := startServer(t, nextTaskARN(), nil)
	waitUntilReady(t, c)
	atStart := whitelistNames(t, c)

	s3F.PutObject(worldBucket, whiteliststore.ObjectKey, []byte(steveAndAlexWhitelist))
	afterAdd := waitForWhitelistNames(t, c, "Alex")

	got := whitelistResult{AtStartHasSteve: strings.Contains(atStart, "Steve"), AfterAddHasAlex: strings.Contains(afterAdd, "Alex")}
	want := whitelistResult{AtStartHasSteve: true, AfterAddHasAlex: true}
	if got != want {
		t.Errorf("whitelist result = %+v, want %+v\n%s", got, want, containerLogs(t, c))
	}
}

func nextTaskARN() string {
	return fmt.Sprintf(taskARNFormat, taskSequence.Add(1))
}

// startServer は fake を立ててからイメージを起動する。overrides は既定の環境変数を上書きする。
func startServer(t *testing.T, arn string, overrides map[string]string) testcontainers.Container {
	t.Helper()
	env := map[string]string{
		envEula:            eulaAccepted,
		envMemory:          heapForTest,
		envWorldBucketName: worldBucket,
		envMetadataURI:     serveFake(t, taskMetadataHandler(arn)),
		envS3Endpoint:      serveFake(t, s3F),
		envRegion:          awsRegion,
		envAccessKeyID:     dummyCredential,
		envSecretAccessKey: dummyCredential,
	}
	for k, v := range overrides {
		env[k] = v
	}
	image := os.Getenv(envImage)
	if image == "" {
		image = defaultImage
	}
	ctx := context.Background()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: image,
			Env:   env,
			HostConfigModifier: func(hostConfig *container.HostConfig) {
				hostConfig.ExtraHosts = append(hostConfig.ExtraHosts, hostGatewayEntry)
			},
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("start %s: %v", image, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		_ = testcontainers.TerminateContainer(c, testcontainers.StopContext(ctx), testcontainers.StopTimeout(stopGracePeriod))
	})
	return c
}

// taskMetadataHandler は ECS のタスクメタデータの fake。/task で TaskARN だけを返す。
func taskMetadataHandler(arn string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(metadataTaskPath, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"TaskARN": arn})
	})
	return mux
}

// serveFake は handler を 0.0.0.0 の空きポートで待ち受けさせ、コンテナから見える URL を返す。
func serveFake(t *testing.T, handler http.Handler) string {
	t.Helper()
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := httptest.NewUnstartedServer(handler)
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	port := listener.Addr().(*net.TCPAddr).Port
	return fmt.Sprintf("http://%s:%d", hostGatewayAlias, port)
}

// waitUntilReady は mc-monitor status が通る（サーバが接続を受け付ける）まで、readyTimeout を上限に待つ。
func waitUntilReady(t *testing.T, c testcontainers.Container) {
	t.Helper()
	deadline := time.Now().Add(readyTimeout)
	for time.Now().Before(deadline) {
		if code, _, err := execOnce(c, "mc-monitor", "status", "--host", "localhost", "--port", gamePort); err == nil && code == 0 {
			return
		}
		time.Sleep(pollInterval)
	}
	t.Fatalf("server did not accept connections within %s\n%s", readyTimeout, containerLogs(t, c))
}

// assertRunnerHasSkipFlag は、起動中のプロセスに worldkeeper 経由のフラグ付き mc-server-runner があることを確かめる。
func assertRunnerHasSkipFlag(t *testing.T, c testcontainers.Container) {
	t.Helper()
	commands := execIn(t, c, "sh", "-c", `for f in /proc/[0-9]*/cmdline; do tr "\0" " " < "$f"; echo; done`)
	if !strings.Contains(commands, runnerWithFlag) {
		t.Errorf("no process runs %q", runnerWithFlag)
	}
}

// whitelistNames は rcon-cli の whitelist list の出力を返す。
func whitelistNames(t *testing.T, c testcontainers.Container) string {
	t.Helper()
	return execIn(t, c, "rcon-cli", whitelistListCommand)
}

// waitForWhitelistNames は whitelist list の出力が name を含むまで whitelistReflectTimeout を上限に待ち、その出力を返す。
func waitForWhitelistNames(t *testing.T, c testcontainers.Container, name string) string {
	t.Helper()
	deadline := time.Now().Add(whitelistReflectTimeout)
	for time.Now().Before(deadline) {
		if out := whitelistNames(t, c); strings.Contains(out, name) {
			return out
		}
		time.Sleep(pollInterval)
	}
	t.Fatalf("whitelist did not include %s within %s\n%s", name, whitelistReflectTimeout, containerLogs(t, c))
	return ""
}

func execOnce(c testcontainers.Container, cmd ...string) (int, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	code, reader, err := c.Exec(ctx, cmd, tcexec.Multiplexed())
	if err != nil {
		return 0, "", err
	}
	out, err := io.ReadAll(reader)
	return code, string(out), err
}

// execIn はコンテナ内でコマンドを実行し、終了コードが 0 でなければテストを止める。
func execIn(t *testing.T, c testcontainers.Container, cmd ...string) string {
	t.Helper()
	code, out, err := execOnce(c, cmd...)
	if err != nil || code != 0 {
		t.Fatalf("exec %v: code=%d err=%v out=%s", cmd, code, err, out)
	}
	return out
}

// stopContainer は docker stop（猶予 120 秒）で止め、かかった時間を返す。
func stopContainer(t *testing.T, c testcontainers.Container) time.Duration {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	grace := stopGracePeriod
	started := time.Now()
	if err := c.Stop(ctx, &grace); err != nil {
		t.Fatalf("stop: %v", err)
	}
	return time.Since(started)
}

// waitForExit はコンテナが終わるまで idleExitTimeout を上限に待ち、終了コードを返す。
func waitForExit(t *testing.T, c testcontainers.Container) int {
	t.Helper()
	deadline := time.Now().Add(idleExitTimeout)
	for time.Now().Before(deadline) {
		state, err := c.State(context.Background())
		if err != nil {
			t.Fatalf("inspect: %v", err)
		}
		if !state.Running {
			return state.ExitCode
		}
		time.Sleep(pollInterval)
	}
	t.Fatalf("container did not exit within %s\n%s", idleExitTimeout, containerLogs(t, c))
	return 0
}

func containerLogs(t *testing.T, c testcontainers.Container) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	reader, err := c.Logs(ctx)
	if err != nil {
		return fmt.Sprintf("(logs unavailable: %v)", err)
	}
	defer reader.Close()
	out, _ := io.ReadAll(reader)
	return string(out)
}

// readRestoreResult はログから world.restore.succeeded の行を探し、その found と files を返す。
func readRestoreResult(t *testing.T, c testcontainers.Container) restoreResult {
	t.Helper()
	logs := containerLogs(t, c)
	scanner := bufio.NewScanner(strings.NewReader(logs))
	scanner.Buffer(nil, len(logs)+1)
	for scanner.Scan() {
		var line restoreLog
		if json.Unmarshal(scanner.Bytes(), &line) == nil && line.Msg == restoreSucceeded {
			return restoreResult{Found: line.Found, Files: line.Files}
		}
	}
	t.Fatalf("no %s in logs\n%s", restoreSucceeded, logs)
	return restoreResult{}
}

func readRecord(t *testing.T) worldrecord.Record {
	t.Helper()
	var record worldrecord.Record
	readJSONObject(t, worldstore.RunRecordKey, &record)
	return record
}

func readManifest(t *testing.T) worldstore.Manifest {
	t.Helper()
	var manifest worldstore.Manifest
	readJSONObject(t, worldstore.ManifestKey, &manifest)
	return manifest
}

func readJSONObject(t *testing.T, key string, into any) {
	t.Helper()
	body, ok := s3F.Object(worldBucket, key)
	if !ok {
		t.Fatalf("%s is not in the bucket; keys: %v", key, s3F.Keys(worldBucket))
	}
	if err := json.Unmarshal(body, into); err != nil {
		t.Fatalf("decode %s: %v", key, err)
	}
}

func findEntry(t *testing.T, manifest worldstore.Manifest, path string) worldstore.FileEntry {
	t.Helper()
	for _, entry := range manifest.Files {
		if entry.Path == path {
			return entry
		}
	}
	t.Fatalf("%s is not in the manifest", path)
	return worldstore.FileEntry{}
}

// assertRecord は稼働記録を構造体ごと比べる。WorldSavedAt は時刻の値が毎回変わるため、あることだけを確かめて比較から外す。
func assertRecord(t *testing.T, got, want worldrecord.Record) {
	t.Helper()
	if got.WorldSavedAt == nil {
		t.Errorf("record has no worldSavedAt: %+v", got)
	}
	got.WorldSavedAt = nil
	if got != want {
		t.Errorf("record = %+v, want %+v", got, want)
	}
}
