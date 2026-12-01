package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"discord-minecraft-server/internal/bottoken"
	"discord-minecraft-server/internal/discordapi"
	"discord-minecraft-server/internal/discordmsg"
	"discord-minecraft-server/internal/envconfig"
	"discord-minecraft-server/internal/fargate"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/worldstore"
)

const (
	envBotTokenParameterName = "BOT_TOKEN_PARAMETER_NAME"
	envStateBucketName       = "STATE_BUCKET_NAME"
	exitCodeStartupFailure   = 1
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		fmt.Fprintln(os.Stderr, "taskstopped:", err)
		os.Exit(exitCodeStartupFailure)
	}
}

func run(logger *slog.Logger) error {
	env, err := envconfig.Require(envBotTokenParameterName, envStateBucketName)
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
	s3Client := s3.NewFromConfig(awsConfig, s3state.ConfigureClient)
	deps := lifecycle.Deps{
		Store:    s3state.New(s3Client, env[envStateBucketName]),
		Notifier: discordmsg.NewChannelNotifier(token, os.Getenv(discordapi.EnvBaseURL)),
		Records:  worldstore.NewRunRecordStore(s3Client, env[envStateBucketName]),
		Clock:    lifecycle.SystemClock{},
		Logger:   logger,
	}
	handler := stoppedHandler{notify: lifecycle.NewNotifyStopped(deps), logger: logger}
	lambda.Start(handler.Handle)
	return nil
}

// stoppedHandler は EventBridge の停止イベントを NotifyStopped へ渡す。
type stoppedHandler struct {
	notify *lifecycle.NotifyStopped
	logger *slog.Logger
}

// Handle は、解釈できないイベントをログに残して捨てる（再試行しても直らないため）。
// NotifyStopped のエラーは返して Lambda に再試行させる。
func (h stoppedHandler) Handle(ctx context.Context, ev events.CloudWatchEvent) error {
	stopped, err := fargate.ParseStoppedEvent(ev.Detail)
	if err != nil {
		h.logger.Error("ignored malformed task state change", "eventId", ev.ID, "error", err.Error())
		return nil
	}
	return h.notify.Handle(ctx, stopped)
}
