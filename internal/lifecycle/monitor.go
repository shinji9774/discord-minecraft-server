package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
)

// StartupMonitor は、接続可能になったら接続先を通知する。StartTimeout で時間切れにする。
type StartupMonitor struct {
	d Deps
}

func NewStartupMonitor(d Deps) *StartupMonitor {
	return &StartupMonitor{d: d}
}

// WaitUntilReady は、started（TaskARN を記録した起動中の状態）から監視する。
func (m *StartupMonitor) WaitUntilReady(ctx context.Context, started Snapshot) error {
	deadline := started.State.AcceptedAt.Add(StartTimeout)
	for {
		if !m.d.Clock.Now().Before(deadline) {
			return expireStart(ctx, m.d, started)
		}
		done, err := m.check(ctx, started)
		if done || err != nil {
			return err
		}
		if err := m.d.Clock.Sleep(ctx, PollInterval); err != nil {
			return err
		}
	}
}

// check はタスクとサーバを 1 回確かめる。監視を終えるときは done を true にする。
func (m *StartupMonitor) check(ctx context.Context, started Snapshot) (done bool, err error) {
	taskARN := started.State.TaskARN
	task, err := m.d.Runner.Describe(ctx, taskARN)
	if err != nil {
		m.d.Logger.Warn("failed to describe task while waiting", "taskArn", taskARN, "error", err.Error())
		return false, nil
	}
	if task.Stopping || task.Stopped {
		m.d.Logger.Info("task is stopping; monitor ends", "taskArn", taskARN)
		return true, nil
	}
	if task.PublicIP == "" {
		return false, nil
	}
	endpoint := net.JoinHostPort(task.PublicIP, strconv.Itoa(GamePort))
	players, err := m.d.Probe.Probe(ctx, endpoint)
	if err != nil || players.Max == 0 {
		return false, nil
	}
	return true, m.markRunning(ctx, started, endpoint)
}

// markRunning は、状態を稼働中にできた実行だけが N2 を送る。
func (m *StartupMonitor) markRunning(ctx context.Context, started Snapshot, endpoint string) error {
	next := started.State
	next.Status = StatusRunning
	next.Endpoint = endpoint
	_, err := m.d.Store.Replace(ctx, started, next)
	if errors.Is(err, ErrStateConflict) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mark running: %w", err)
	}
	m.d.Logger.Info("server ready", "taskArn", next.TaskARN, "endpoint", endpoint)
	if err := m.d.Notifier.Notify(ctx, next.NotifyChannelID, NoticeReady(endpoint)); err != nil {
		return fmt.Errorf("notify ready: %w", err)
	}
	return nil
}
