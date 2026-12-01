package worldkeeper

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

const RunnerCommand = "mc-server-runner"

// RunnerProcess は mc-server-runner を子プロセスとして動かす。stdio はラッパーのものを引き継ぐ。
type RunnerProcess struct {
	path string
	cmd  *exec.Cmd
}

var _ ServerProcess = (*RunnerProcess)(nil)

func NewRunnerProcess(path string) *RunnerProcess {
	return &RunnerProcess{path: path}
}

func (p *RunnerProcess) Start(args []string) error {
	cmd := exec.Command(p.path, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", p.path, err)
	}
	p.cmd = cmd
	return nil
}

func (p *RunnerProcess) Terminate() error {
	return p.cmd.Process.Signal(syscall.SIGTERM)
}

// Wait は子プロセスの終了を待つ。0 以外の終了は終了コードで返し、err は nil にする。
func (p *RunnerProcess) Wait() (int, error) {
	err := p.cmd.Wait()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	if err != nil {
		return 0, fmt.Errorf("wait %s: %w", p.path, err)
	}
	return 0, nil
}
