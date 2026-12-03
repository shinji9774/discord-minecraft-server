package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowliststore"
	"discord-minecraft-server/internal/envconfig"
	"discord-minecraft-server/internal/joinpage"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/sgfirewall"
)

const (
	envStateBucketName     = "STATE_BUCKET_NAME"
	envSecurityGroupID     = "MINECRAFT_SECURITY_GROUP_ID"
	exitCodeStartupFailure = 1
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		fmt.Fprintln(os.Stderr, "join:", err)
		os.Exit(exitCodeStartupFailure)
	}
}

func run(logger *slog.Logger) error {
	env, err := envconfig.Require(envStateBucketName, envSecurityGroupID)
	if err != nil {
		return err
	}
	ctx := context.Background()
	awsConfig, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}
	s3Client := s3.NewFromConfig(awsConfig, s3state.ConfigureClient)
	deps := allowlist.Deps{
		Permits:  allowliststore.NewPermitStore(s3Client, env[envStateBucketName]),
		Tokens:   allowliststore.NewTokenStore(s3Client, env[envStateBucketName]),
		Firewall: sgfirewall.New(ec2.NewFromConfig(awsConfig), env[envSecurityGroupID]),
		Status:   s3state.New(s3Client, env[envStateBucketName]),
		Clock:    lifecycle.SystemClock{},
		Logger:   logger,
	}
	handler := joinpage.NewHandler(allowlist.NewCheckLink(deps), allowlist.NewRegisterAddress(deps), logger)
	lambda.Start(handler.Handle)
	return nil
}
