package fargate_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecs"

	"discord-minecraft-server/internal/fargate"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/test/ec2fake"
	"discord-minecraft-server/test/ecsfake"
)

const (
	clusterARN        = "arn:aws:ecs:ap-northeast-1:000000000000:cluster/minecraft"
	taskDefinitionARN = "arn:aws:ecs:ap-northeast-1:000000000000:task-definition/minecraft:1"
	subnetA           = "subnet-aaaa"
	subnetB           = "subnet-bbbb"
	securityGroupID   = "sg-minecraft"
	publicIP          = "203.0.113.10"
)

type fakes struct {
	ECS *ecsfake.Server
	EC2 *ec2fake.Server
}

func newRunner(t *testing.T, capacityProvider string) (*fargate.Runner, fakes) {
	t.Helper()
	f := fakes{ECS: ecsfake.New(), EC2: ec2fake.New()}
	ecsServer := httptest.NewServer(f.ECS)
	ec2Server := httptest.NewServer(f.EC2)
	t.Cleanup(ecsServer.Close)
	t.Cleanup(ec2Server.Close)
	cfg := aws.Config{Region: "ap-northeast-1", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	ecsClient := ecs.NewFromConfig(cfg, func(o *ecs.Options) { o.BaseEndpoint = aws.String(ecsServer.URL) })
	ec2Client := ec2.NewFromConfig(cfg, func(o *ec2.Options) { o.BaseEndpoint = aws.String(ec2Server.URL) })
	runner := fargate.NewRunner(ecsClient, ec2Client, fargate.Config{
		ClusterARN:        clusterARN,
		TaskDefinitionARN: taskDefinitionARN,
		SubnetIDs:         []string{subnetA, subnetB},
		SecurityGroupID:   securityGroupID,
		CapacityProvider:  capacityProvider,
	})
	return runner, f
}

type runFacts struct {
	TaskARN  string
	Requests []ecsfake.RunTaskRequest
}

// 条件: 配置に成功する
// 内容: launchType を指定せず capacity provider で 1 つだけ、パブリック IP つきで起動し、タスク ARN を返す
func TestRun_Placed_LaunchesOneTaskWithCapacityProvider(t *testing.T) {
	runner, f := newRunner(t, fargate.CapacityProviderSpot)

	taskARN, err := runner.Run(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	got := runFacts{TaskARN: taskARN, Requests: f.ECS.RunTaskRequests()}
	want := runFacts{TaskARN: ecsfake.TaskARN(1), Requests: []ecsfake.RunTaskRequest{{
		Cluster:           clusterARN,
		TaskDefinition:    taskDefinitionARN,
		Count:             1,
		CapacityProviders: []string{fargate.CapacityProviderSpot},
		Subnets:           []string{subnetA, subnetB},
		SecurityGroups:    []string{securityGroupID},
		AssignPublicIP:    "ENABLED",
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: RunTask が failures を返す（capacity provider と理由の組み合わせごと）
// 内容: LaunchRejectedError を返す。Spot の空き不足と判定するのは、FARGATE_SPOT で理由が空き不足のときだけ
func TestRun_PlacementFailed_ReturnsLaunchRejected(t *testing.T) {
	const otherReason = "RESOURCE:ENI"
	cases := []struct {
		name             string
		capacityProvider string
		reason           string
		want             lifecycle.LaunchRejectedError
	}{
		{"Spot の空き不足", fargate.CapacityProviderSpot, ecsfake.FailureReasonCapacity, lifecycle.LaunchRejectedError{Reason: ecsfake.FailureReasonCapacity, SpotCapacityUnavailable: true}},
		{"オンデマンドの空き不足", fargate.CapacityProviderOnDemand, ecsfake.FailureReasonCapacity, lifecycle.LaunchRejectedError{Reason: ecsfake.FailureReasonCapacity}},
		{"Spot で別の理由", fargate.CapacityProviderSpot, otherReason, lifecycle.LaunchRejectedError{Reason: otherReason}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner, f := newRunner(t, tc.capacityProvider)
			f.ECS.RejectPlacement(tc.reason)

			_, err := runner.Run(context.Background())

			var rejected *lifecycle.LaunchRejectedError
			if !errors.As(err, &rejected) || *rejected != tc.want {
				t.Errorf("err = %v, want %+v", err, tc.want)
			}
		})
	}
}

type describeFacts struct {
	Task    lifecycle.Task
	Queried []string
}

// 条件: 動いているタスクを Describe する
// 内容: タスクの ENI から EC2 でパブリック IP を引いて返す
func TestDescribe_RunningTask_ReturnsPublicIPFromENI(t *testing.T) {
	ctx := context.Background()
	runner, f := newRunner(t, fargate.CapacityProviderSpot)
	f.EC2.SetPublicIP(publicIP)
	taskARN, err := runner.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}

	task, err := runner.Describe(ctx, taskARN)

	if err != nil {
		t.Fatal(err)
	}
	got := describeFacts{Task: task, Queried: f.EC2.Requests()}
	want := describeFacts{Task: lifecycle.Task{PublicIP: publicIP}, Queried: []string{ecsfake.NetworkInterfaceID(1)}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: ECS のヘルスステータスが HEALTHY・UNKNOWN・UNHEALTHY のタスクを Describe する
// 内容: HEALTHY のときだけ Healthy を true で返す
func TestDescribe_HealthStatus_ReportsHealthy(t *testing.T) {
	cases := []struct {
		healthStatus string
		want         bool
	}{
		{"HEALTHY", true},
		{"UNKNOWN", false},
		{"UNHEALTHY", false},
	}
	for _, tc := range cases {
		t.Run(tc.healthStatus, func(t *testing.T) {
			runner, f := newRunner(t, fargate.CapacityProviderSpot)
			f.ECS.SetTask(ecsfake.TaskARN(1), ecsfake.Task{LastStatus: "RUNNING", DesiredStatus: "RUNNING", HealthStatus: tc.healthStatus})

			task, err := runner.Describe(context.Background(), ecsfake.TaskARN(1))

			if err != nil {
				t.Fatal(err)
			}
			if task.Healthy != tc.want {
				t.Errorf("Healthy = %v, want %v", task.Healthy, tc.want)
			}
		})
	}
}

// 条件: 停止済みのタスクを Describe する
// 内容: 停止の様子と停止時刻を返し、EC2 には問い合わせない
func TestDescribe_StoppedTask_ReturnsStoppedWithoutLookup(t *testing.T) {
	runner, f := newRunner(t, fargate.CapacityProviderSpot)
	stoppedAt := time.Date(2026, time.November, 30, 12, 30, 0, 0, time.UTC)
	f.ECS.SetTask(ecsfake.TaskARN(1), ecsfake.Task{
		LastStatus: "STOPPED", DesiredStatus: "STOPPED", NetworkInterfaceID: ecsfake.NetworkInterfaceID(1), StoppedAt: stoppedAt,
	})

	task, err := runner.Describe(context.Background(), ecsfake.TaskARN(1))

	if err != nil {
		t.Fatal(err)
	}
	got := describeFacts{Task: task, Queried: f.EC2.Requests()}
	want := describeFacts{Task: lifecycle.Task{Stopping: true, Stopped: true, StoppedAt: stoppedAt}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: ECS に無いタスクを Describe する
// 内容: ErrTaskNotFound を返す
func TestDescribe_UnknownTask_ReturnsErrTaskNotFound(t *testing.T) {
	runner, _ := newRunner(t, fargate.CapacityProviderSpot)

	_, err := runner.Describe(context.Background(), ecsfake.TaskARN(9))

	if !errors.Is(err, lifecycle.ErrTaskNotFound) {
		t.Errorf("err = %v, want ErrTaskNotFound", err)
	}
}

// 条件: 起動したタスクを Stop する
// 内容: クラスタとタスク ARN と停止理由を付けて StopTask を呼ぶ
func TestStop_LaunchedTask_CallsStopTaskWithReason(t *testing.T) {
	ctx := context.Background()
	runner, f := newRunner(t, fargate.CapacityProviderSpot)
	taskARN, err := runner.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}

	err = runner.Stop(ctx, taskARN)

	if err != nil {
		t.Fatal(err)
	}
	want := []ecsfake.StopTaskRequest{{Cluster: clusterARN, Task: taskARN, Reason: fargate.StopReason}}
	if got := f.ECS.StopTaskRequests(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
