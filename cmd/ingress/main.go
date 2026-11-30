package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awslambda "github.com/aws/aws-sdk-go-v2/service/lambda"

	"discord-minecraft-server/internal/envconfig"
	"discord-minecraft-server/internal/ingress"
)

const (
	envPublicKey           = "DISCORD_PUBLIC_KEY"
	envWorkerFunctionName  = "WORKER_FUNCTION_NAME"
	exitCodeStartupFailure = 1
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		fmt.Fprintln(os.Stderr, "ingress:", err)
		os.Exit(exitCodeStartupFailure)
	}
}

func run(logger *slog.Logger) error {
	env, err := envconfig.Require(envPublicKey, envWorkerFunctionName)
	if err != nil {
		return err
	}
	publicKey, err := ingress.ParsePublicKey(env[envPublicKey])
	if err != nil {
		return err
	}
	awsConfig, err := awsconfig.LoadDefaultConfig(context.Background())
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}
	invoker := ingress.NewLambdaInvoker(awslambda.NewFromConfig(awsConfig), env[envWorkerFunctionName])
	lambda.Start(ingress.NewHandler(publicKey, invoker, logger).Handle)
	return nil
}
