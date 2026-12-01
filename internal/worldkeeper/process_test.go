package worldkeeper_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"discord-minecraft-server/internal/worldkeeper"
)

const (
	shellPath          = "/bin/sh"
	trapReadyMarker    = "trap-ready"
	markerPollInterval = 10 * time.Millisecond
	markerPollLimit    = 10 * time.Second
)

type exitResult struct {
	ExitCode int
	Err      error
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(markerPollLimit)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(markerPollInterval)
	}
	t.Fatalf("marker file %s did not appear within %s", path, markerPollLimit)
}

// 条件: 子プロセスが終了コード 3 で終わる
// 内容: Wait は (3, nil) を返す
func TestRunnerProcess_ChildExitsWithCode_WaitReturnsThatCode(t *testing.T) {
	process := worldkeeper.NewRunnerProcess(shellPath)
	if err := process.Start([]string{"-c", "exit 3"}); err != nil {
		t.Fatal(err)
	}

	exitCode, err := process.Wait()

	if got, want := (exitResult{exitCode, err}), (exitResult{ExitCode: 3}); got != want {
		t.Errorf("Wait() = %+v, want %+v", got, want)
	}
}

// 条件: SIGTERM で終了コード 7 を返す trap を持つ子プロセスを起動し、trap の設定後に Terminate する
// 内容: 子プロセスが SIGTERM を受け、Wait は (7, nil) を返す
func TestRunnerProcess_Terminate_DeliversSigterm(t *testing.T) {
	marker := filepath.Join(t.TempDir(), trapReadyMarker)
	script := `trap "exit 7" TERM; : > "` + marker + `"; while :; do sleep 0.1; done`
	process := worldkeeper.NewRunnerProcess(shellPath)
	if err := process.Start([]string{"-c", script}); err != nil {
		t.Fatal(err)
	}
	waitForFile(t, marker)
	if err := process.Terminate(); err != nil {
		t.Fatal(err)
	}

	exitCode, err := process.Wait()

	if got, want := (exitResult{exitCode, err}), (exitResult{ExitCode: 7}); got != want {
		t.Errorf("Wait() = %+v, want %+v", got, want)
	}
}
