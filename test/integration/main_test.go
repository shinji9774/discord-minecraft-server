//go:build integration

// Package integration は Lambda RIE 上の ingress・worker・taskstopped・join を fake の外部サービスにつないで動かす結合テスト。
package integration

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"discord-minecraft-server/internal/mojang"
	"discord-minecraft-server/test/discordfake"
	"discord-minecraft-server/test/ec2fake"
	"discord-minecraft-server/test/ecsfake"
	"discord-minecraft-server/test/lambdafake"
	"discord-minecraft-server/test/mojangfake"
	"discord-minecraft-server/test/s3fake"
	"discord-minecraft-server/test/ssmfake"
)

const (
	envImage     = "IT_IMAGE"
	defaultImage = "discord-minecraft-server:it"

	rieBinaryPath     = "/usr/local/bin/aws-lambda-rie"
	rieContainerPort  = "8080/tcp"
	rieInvocationPath = "/2015-03-31/functions/function/invocations"

	hostGatewayAlias = "host.docker.internal"
	hostGatewayEntry = hostGatewayAlias + ":host-gateway"

	botTokenParameterName = "/discord-minecraft-server/bot-token"
	botTokenValue         = "bot-token-secret"
	workerFunctionName    = "worker"
	stateBucket           = "state-bucket"
	clusterARN            = "arn:aws:ecs:ap-northeast-1:000000000000:cluster/minecraft"
	taskDefinitionARN     = "arn:aws:ecs:ap-northeast-1:000000000000:task-definition/minecraft:1"
	subnetIDs             = "subnet-aaaa,subnet-bbbb"
	securityGroupID       = "sg-minecraft"
	capacityProvider      = "FARGATE_SPOT"
	// joinBaseURL は worker が /mc join で発行するリンクの基点。RIE は API Gateway のパスを解釈しないので、実在しなくてよい。
	joinBaseURL = "https://join.example.test"
)

// rieInvocationMu は RIE への呼び出し（worker・taskstopped）を 1 件ずつにする。
var rieInvocationMu sync.Mutex

// 結合テスト全体で共有する、fake と RIE コンテナ。
var (
	discord *discordfake.Server
	lambdaF *lambdafake.Server
	ssm     *ssmfake.Server
	s3F     *s3fake.Server
	ecsF    *ecsfake.Server
	ec2F    *ec2fake.Server
	mojangF *mojangfake.Server

	ingressPrivateKey ed25519.PrivateKey
	ingressURL        string
	workerURL         string
	taskStoppedURL    string
	joinURL           string
	containers        []testcontainers.Container
)

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	ctx := context.Background()
	defer tearDown(ctx)
	if err := setUp(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "integration setup:", err)
		return 1
	}
	return m.Run()
}

func setUp(ctx context.Context) error {
	discord, lambdaF, ssm = discordfake.New(), lambdafake.New(), ssmfake.New()
	s3F, ecsF, ec2F = s3fake.New(), ecsfake.New(), ec2fake.New()
	mojangF = mojangfake.New()
	ssm.SetParameter(botTokenParameterName, botTokenValue)
	ec2F.SetPublicIP(hostGatewayAlias)
	var err error
	urls := map[string]string{}
	for name, fake := range map[string]http.Handler{"discord": discord, "lambda": lambdaF, "ssm": ssm, "s3": s3F, "mojang": mojangF, "ecs": ecsF, "ec2": ec2F} {
		if urls[name], err = serveFake(fake); err != nil {
			return fmt.Errorf("serve %s fake: %w", name, err)
		}
	}
	discordAndState := map[string]string{
		"BOT_TOKEN_PARAMETER_NAME": botTokenParameterName,
		"AWS_ENDPOINT_URL_SSM":     urls["ssm"],
		"DISCORD_API_BASE_URL":     urls["discord"],
		"STATE_BUCKET_NAME":        stateBucket,
		"AWS_ENDPOINT_URL_S3":      urls["s3"],
	}
	joinEnv := map[string]string{
		"STATE_BUCKET_NAME":           stateBucket,
		"AWS_ENDPOINT_URL_S3":         urls["s3"],
		"MINECRAFT_SECURITY_GROUP_ID": securityGroupID,
		"AWS_ENDPOINT_URL_EC2":        urls["ec2"],
	}
	workerEnv := merge(discordAndState, map[string]string{
		"MINECRAFT_CLUSTER_ARN":         clusterARN,
		"MINECRAFT_TASK_DEFINITION_ARN": taskDefinitionARN,
		"MINECRAFT_SUBNET_IDS":          subnetIDs,
		"MINECRAFT_SECURITY_GROUP_ID":   securityGroupID,
		"CAPACITY_PROVIDER":             capacityProvider,
		"AWS_ENDPOINT_URL_ECS":          urls["ecs"],
		"AWS_ENDPOINT_URL_EC2":          urls["ec2"],
		"JOIN_BASE_URL":                 joinBaseURL,
		mojang.EnvBaseURL:               urls["mojang"],
	})
	if workerURL, err = startLambda(ctx, "/worker", workerEnv); err != nil {
		return err
	}
	forwardToWorker()
	if taskStoppedURL, err = startLambda(ctx, "/taskstopped", discordAndState); err != nil {
		return err
	}
	if joinURL, err = startLambda(ctx, "/join", joinEnv); err != nil {
		return err
	}
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	ingressPrivateKey = privateKey
	ingressURL, err = startLambda(ctx, "/ingress", map[string]string{
		"DISCORD_PUBLIC_KEY":      hex.EncodeToString(publicKey),
		"WORKER_FUNCTION_NAME":    workerFunctionName,
		"AWS_ENDPOINT_URL_LAMBDA": urls["lambda"],
	})
	return err
}

// startLambda は binary を RIE で起動し、呼び出し先の URL を返す。
func startLambda(ctx context.Context, binary string, env map[string]string) (string, error) {
	container, err := startRIE(ctx, binary, env)
	if err != nil {
		return "", fmt.Errorf("start %s: %w", binary, err)
	}
	containers = append(containers, container)
	return containerURL(ctx, container)
}

func merge(base, extra map[string]string) map[string]string {
	merged := map[string]string{}
	for _, m := range []map[string]string{base, extra} {
		for k, v := range m {
			merged[k] = v
		}
	}
	return merged
}

func tearDown(ctx context.Context) {
	for _, container := range containers {
		_ = testcontainers.TerminateContainer(container, testcontainers.StopContext(ctx))
	}
}

// serveFake は fake を 0.0.0.0 の空きポートで待ち受けさせ、コンテナから見える URL を返す。
func serveFake(handler http.Handler) (string, error) {
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		return "", err
	}
	go func() { _ = http.Serve(listener, handler) }()
	port := listener.Addr().(*net.TCPAddr).Port
	return fmt.Sprintf("http://%s:%d", hostGatewayAlias, port), nil
}

func startRIE(ctx context.Context, binary string, env map[string]string) (testcontainers.Container, error) {
	image := os.Getenv(envImage)
	if image == "" {
		image = defaultImage
	}
	env["AWS_REGION"] = "ap-northeast-1"
	env["AWS_ACCESS_KEY_ID"] = "test"
	env["AWS_SECRET_ACCESS_KEY"] = "test"
	return testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        image,
			Entrypoint:   []string{rieBinaryPath, binary},
			ExposedPorts: []string{rieContainerPort},
			Env:          env,
			HostConfigModifier: func(hostConfig *container.HostConfig) {
				hostConfig.ExtraHosts = append(hostConfig.ExtraHosts, hostGatewayEntry)
			},
			WaitingFor: wait.ForListeningPort(rieContainerPort),
		},
		Started: true,
	})
}

func containerURL(ctx context.Context, c testcontainers.Container) (string, error) {
	host, err := c.Host(ctx)
	if err != nil {
		return "", err
	}
	port, err := c.MappedPort(ctx, rieContainerPort)
	if err != nil {
		return "", err
	}
	return "http://" + net.JoinHostPort(host, port.Port()) + rieInvocationPath, nil
}

// forwardToWorker は lambdafake が受けた依頼を worker のコンテナへ転送するよう設定する。
func forwardToWorker() {
	lambdaF.OnInvoke(func(payload []byte) { postToRIE(workerURL, payload) })
}

// postToRIE は payload を RIE の invocations エンドポイントへ送り、応答を読み捨てる。
// RIE は同時に 1 件しか処理できず（重なるとプロセスが落ちる）、返信は呼び出しの完了より先に届くので、
// 前の呼び出しが終わるまで待ってから送る。
func postToRIE(url string, payload []byte) {
	rieInvocationMu.Lock()
	defer rieInvocationMu.Unlock()
	resp, err := http.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		fmt.Fprintln(os.Stderr, "forward to worker:", err)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
}

// waitForRIEIdle は、進行中の RIE への呼び出しが終わるまで待つ。
// worker は Discord への返信のあとにもログを出すので、ログを調べる前に呼ぶ。
func waitForRIEIdle() {
	rieInvocationMu.Lock()
	defer rieInvocationMu.Unlock()
}
