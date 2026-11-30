package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"discord-minecraft-server/internal/bottoken"
	"discord-minecraft-server/internal/discordapi"
	"discord-minecraft-server/internal/discordmsg"
	"discord-minecraft-server/internal/envconfig"
	"discord-minecraft-server/internal/fargate"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/serverping"
	"discord-minecraft-server/internal/worker"
)

const (
	envBotTokenParameterName = "BOT_TOKEN_PARAMETER_NAME"
	envStateBucketName       = "STATE_BUCKET_NAME"
	envClusterARN            = "MINECRAFT_CLUSTER_ARN"
	envTaskDefinitionARN     = "MINECRAFT_TASK_DEFINITION_ARN"
	envSubnetIDs             = "MINECRAFT_SUBNET_IDS"
	envSecurityGroupID       = "MINECRAFT_SECURITY_GROUP_ID"
	envCapacityProvider      = "CAPACITY_PROVIDER"
	subnetSeparator          = ","
	exitCodeStartupFailure   = 1
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		os.Exit(exitCodeStartupFailure)
	}
}

func run(logger *slog.Logger) error {
	env, err := envconfig.Require(envBotTokenParameterName, envStateBucketName, envClusterARN, envTaskDefinitionARN,
		envSubnetIDs, envSecurityGroupID, envCapacityProvider)
	if err != nil {
		return err
	}
	ctx := context.Background()
	awsConfig, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}
	token, err := bottoken.Load(ctx, ssm.NewFromConfig(awsConfig), env[envBotTokenParameterName])
	if err != nil {
		return fmt.Errorf("load bot token: %w", err)
	}
	discordBaseURL := os.Getenv(discordapi.EnvBaseURL)
	deps := lifecycle.Deps{
		Store:    s3state.New(s3.NewFromConfig(awsConfig, s3state.ConfigureClient), env[envStateBucketName]),
		Runner:   fargate.NewRunner(ecs.NewFromConfig(awsConfig), ec2.NewFromConfig(awsConfig), fargateConfig(env)),
		Probe:    serverping.NewProbe(serverping.ProbeTimeout),
		Notifier: discordmsg.NewChannelNotifier(token, discordBaseURL),
		Clock:    lifecycle.SystemClock{},
		Logger:   logger,
	}
	useCases := worker.NewUseCases(lifecycle.NewStartServer(deps), lifecycle.NewStopServer(deps), lifecycle.NewReportStatus(deps))
	handler := worker.NewHandler(useCases, discordmsg.NewResponder(discordBaseURL), lifecycle.NewStartupMonitor(deps), logger)
	lambda.Start(handler.Handle)
	return nil
}

func fargateConfig(env map[string]string) fargate.Config {
	return fargate.Config{
		ClusterARN:        env[envClusterARN],
		TaskDefinitionARN: env[envTaskDefinitionARN],
		SubnetIDs:         strings.Split(env[envSubnetIDs], subnetSeparator),
		SecurityGroupID:   env[envSecurityGroupID],
		CapacityProvider:  env[envCapacityProvider],
	}
}
