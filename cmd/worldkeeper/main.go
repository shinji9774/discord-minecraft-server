package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-minecraft-server/internal/envconfig"
	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/whiteliststore"
	"discord-minecraft-server/internal/worldkeeper"
	"discord-minecraft-server/internal/worldstore"
)

const (
	envWorldBucketName   = "WORLD_BUCKET_NAME"
	envMetadataURI       = "ECS_CONTAINER_METADATA_URI_V4"
	metadataTaskPath     = "/task"
	metadataRequestLimit = 10 * time.Second
	eventStartupFailed   = "worldkeeper.startup.failed"
	attrError            = "error"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	keeper, err := newKeeper(logger)
	if err != nil {
		logger.Error(eventStartupFailed, attrError, err.Error())
		os.Exit(worldkeeper.ExitFailure)
	}
	// SIGTERM では ctx を cancel しない。最終退避が Run の親 ctx で走るため。
	os.Exit(keeper.Run(context.Background(), terminateOnSigterm(), os.Args[1:]))
}

func newKeeper(logger *slog.Logger) (*worldkeeper.Keeper, error) {
	env, err := envconfig.Require(envWorldBucketName, envMetadataURI)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	taskARN, err := fetchTaskARN(ctx, env[envMetadataURI])
	if err != nil {
		return nil, fmt.Errorf("fetch task metadata: %w", err)
	}
	awsConfig, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}
	client := s3.NewFromConfig(awsConfig, s3state.ConfigureClient)
	bucket := env[envWorldBucketName]
	clock := worldkeeper.SystemClock{}
	deps := worldkeeper.Deps{
		Archive:  worldstore.NewArchive(client, bucket, clock.Now, logger),
		Recorder: worldstore.NewRunRecordStore(client, bucket),
		Process:  worldkeeper.NewRunnerProcess(worldkeeper.RunnerCommand),
		Console:  worldkeeper.NewRconConsole(worldkeeper.RconCommand),
		Clock:    clock,
		Logger:   logger,

		Whitelist:      whiteliststore.NewSource(client, bucket),
		WhitelistFile:  worldkeeper.NewOSWhitelistFile(worldkeeper.WhitelistPath),
		WhitelistClock: clock,
		SeedClock:      clock,
	}
	return worldkeeper.NewKeeper(deps, taskARN), nil
}

// terminateOnSigterm は SIGTERM を受けたとき 1 回だけ閉じるチャネルを返す。
func terminateOnSigterm() <-chan struct{} {
	terminate := make(chan struct{})
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM)
	go func() {
		<-signals
		close(terminate)
	}()
	return terminate
}

type taskMetadata struct {
	TaskARN string
}

func fetchTaskARN(ctx context.Context, metadataURI string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataRequestLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, metadataURI+metadataTaskPath, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	var meta taskMetadata
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return "", fmt.Errorf("decode: %w", err)
	}
	if meta.TaskARN == "" {
		return "", fmt.Errorf("TaskARN is empty")
	}
	return meta.TaskARN, nil
}
