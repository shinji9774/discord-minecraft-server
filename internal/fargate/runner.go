// Package fargate は lifecycle.TaskRunner を ECS（Fargate）と EC2 の API で実装する。
package fargate

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"

	"discord-minecraft-server/internal/lifecycle"
)

const (
	CapacityProviderSpot     = "FARGATE_SPOT"
	CapacityProviderOnDemand = "FARGATE"

	// StopReason は StopTask に付ける理由である（ECS のコンソールと停止イベントに残る）。
	StopReason = "Stopped by discord-minecraft-server"

	// spotCapacityReasonFragment は Spot の空き不足を表す failures の理由に含まれる語である（Task 21 で実機の文言を確かめる）。
	spotCapacityReasonFragment = "Capacity is unavailable"
	noTaskStartedReason        = "RunTask returned no task"

	desiredTaskCount         = 1
	capacityProviderWeight   = 1
	statusStopped            = "STOPPED"
	detailNetworkInterfaceID = "networkInterfaceId"
)

// Config は起動するタスクの置き場所である。
type Config struct {
	ClusterARN        string
	TaskDefinitionARN string
	SubnetIDs         []string
	SecurityGroupID   string
	CapacityProvider  string
}

type Runner struct {
	ecs *ecs.Client
	ec2 *ec2.Client
	cfg Config
}

var _ lifecycle.TaskRunner = (*Runner)(nil)

func NewRunner(ecsClient *ecs.Client, ec2Client *ec2.Client, cfg Config) *Runner {
	return &Runner{ecs: ecsClient, ec2: ec2Client, cfg: cfg}
}

func (r *Runner) Run(ctx context.Context) (string, error) {
	out, err := r.ecs.RunTask(ctx, &ecs.RunTaskInput{
		Cluster:        aws.String(r.cfg.ClusterARN),
		TaskDefinition: aws.String(r.cfg.TaskDefinitionARN),
		Count:          aws.Int32(desiredTaskCount),
		CapacityProviderStrategy: []types.CapacityProviderStrategyItem{
			{CapacityProvider: aws.String(r.cfg.CapacityProvider), Weight: capacityProviderWeight},
		},
		NetworkConfiguration: &types.NetworkConfiguration{AwsvpcConfiguration: &types.AwsVpcConfiguration{
			Subnets:        r.cfg.SubnetIDs,
			SecurityGroups: []string{r.cfg.SecurityGroupID},
			AssignPublicIp: types.AssignPublicIpEnabled,
		}},
	})
	if err != nil {
		return "", fmt.Errorf("run task: %w", err)
	}
	if len(out.Failures) > 0 {
		return "", r.rejected(out.Failures[0])
	}
	if len(out.Tasks) == 0 {
		return "", &lifecycle.LaunchRejectedError{Reason: noTaskStartedReason}
	}
	return aws.ToString(out.Tasks[0].TaskArn), nil
}

// rejected は配置の失敗を LaunchRejectedError にする。オンデマンドへは切り替えない。
func (r *Runner) rejected(failure types.Failure) *lifecycle.LaunchRejectedError {
	reason := aws.ToString(failure.Reason)
	if detail := aws.ToString(failure.Detail); detail != "" {
		reason += ": " + detail
	}
	spotShortage := r.cfg.CapacityProvider == CapacityProviderSpot && strings.Contains(reason, spotCapacityReasonFragment)
	return &lifecycle.LaunchRejectedError{Reason: reason, SpotCapacityUnavailable: spotShortage}
}

func (r *Runner) Stop(ctx context.Context, taskARN string) error {
	_, err := r.ecs.StopTask(ctx, &ecs.StopTaskInput{
		Cluster: aws.String(r.cfg.ClusterARN),
		Task:    aws.String(taskARN),
		Reason:  aws.String(StopReason),
	})
	if err != nil {
		return fmt.Errorf("stop task: %w", err)
	}
	return nil
}

func (r *Runner) Describe(ctx context.Context, taskARN string) (lifecycle.Task, error) {
	out, err := r.ecs.DescribeTasks(ctx, &ecs.DescribeTasksInput{
		Cluster: aws.String(r.cfg.ClusterARN),
		Tasks:   []string{taskARN},
	})
	if err != nil {
		return lifecycle.Task{}, fmt.Errorf("describe tasks: %w", err)
	}
	if len(out.Tasks) == 0 {
		return lifecycle.Task{}, lifecycle.ErrTaskNotFound
	}
	task := toTask(out.Tasks[0])
	eni := networkInterfaceID(out.Tasks[0])
	if task.Stopping || task.Stopped || eni == "" {
		return task, nil
	}
	task.PublicIP, err = r.publicIP(ctx, eni)
	if err != nil {
		return lifecycle.Task{}, err
	}
	return task, nil
}

// publicIP は ENI に割り当てられたパブリック IP を返す。まだ割り当てられていなければ空文字。
func (r *Runner) publicIP(ctx context.Context, eni string) (string, error) {
	out, err := r.ec2.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{NetworkInterfaceIds: []string{eni}})
	if err != nil {
		return "", fmt.Errorf("describe network interface: %w", err)
	}
	if len(out.NetworkInterfaces) == 0 || out.NetworkInterfaces[0].Association == nil {
		return "", nil
	}
	return aws.ToString(out.NetworkInterfaces[0].Association.PublicIp), nil
}

func toTask(t types.Task) lifecycle.Task {
	return lifecycle.Task{
		Stopping:  aws.ToString(t.DesiredStatus) == statusStopped,
		Stopped:   aws.ToString(t.LastStatus) == statusStopped,
		StoppedAt: aws.ToTime(t.StoppedAt).UTC(),
		Healthy:   t.HealthStatus == types.HealthStatusHealthy,
	}
}

func networkInterfaceID(t types.Task) string {
	for _, attachment := range t.Attachments {
		for _, detail := range attachment.Details {
			if aws.ToString(detail.Name) == detailNetworkInterfaceID {
				return aws.ToString(detail.Value)
			}
		}
	}
	return ""
}
