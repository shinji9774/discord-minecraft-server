package main

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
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
	"discord-minecraft-server/internal/mojang"
	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/serverping"
	"discord-minecraft-server/internal/whitelist"
	"discord-minecraft-server/internal/whiteliststore"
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
	s3Client := s3.NewFromConfig(awsConfig, s3state.ConfigureClient)
	stateStore := s3state.New(s3Client, env[envStateBucketName])
	deps := lifecycle.Deps{
		Store:    stateStore,
		Runner:   fargate.NewRunner(ecs.NewFromConfig(awsConfig), ec2.NewFromConfig(awsConfig), fargateConfig(env)),
		Probe:    serverping.NewProbe(serverping.ProbeTimeout),
		Notifier: discordmsg.NewChannelNotifier(token, discordBaseURL),
		Clock:    lifecycle.SystemClock{},
		Logger:   logger,
	}
	whitelistDeps := whitelist.Deps{
		Store:    whiteliststore.NewStore(s3Client, env[envStateBucketName]),
		Profiles: mojang.NewProfileClient(os.Getenv(mojang.EnvBaseURL), &http.Client{}),
		Status:   stateStore,
		Logger:   logger,
	}
	useCases := worker.NewUseCases(lifecycle.NewStartServer(deps), lifecycle.NewStopServer(deps), lifecycle.NewReportStatus(deps))
	maps.Copy(useCases, worker.NewWhitelistUseCases(
		whitelist.NewAddAccount(whitelistDeps), whitelist.NewRemoveAccount(whitelistDeps), whitelist.NewListAccounts(whitelistDeps)))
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
