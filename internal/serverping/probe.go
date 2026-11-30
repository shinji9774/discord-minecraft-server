// Package serverping は lifecycle.ServerProbe を Minecraft の Server List Ping で実装する。
package serverping

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"

	mcpinger "github.com/Raqbit/mc-pinger"

	"discord-minecraft-server/internal/lifecycle"
)

// ProbeTimeout は 1 回の確認にかける時間の上限である。
const ProbeTimeout = 3 * time.Second

const (
	portBase    = 10
	portBitSize = 16
)

type Probe struct {
	timeout time.Duration
}

var _ lifecycle.ServerProbe = (*Probe)(nil)

func NewProbe(timeout time.Duration) *Probe {
	return &Probe{timeout: timeout}
}

// Probe は endpoint（host:port）のサーバの人数を返す。応答が無ければ ErrServerNotReady を包んで返す。
func (p *Probe) Probe(ctx context.Context, endpoint string) (lifecycle.Players, error) {
	host, portText, err := net.SplitHostPort(endpoint)
	if err != nil {
		return lifecycle.Players{}, fmt.Errorf("parse endpoint %q: %w", endpoint, err)
	}
	port, err := strconv.ParseUint(portText, portBase, portBitSize)
	if err != nil {
		return lifecycle.Players{}, fmt.Errorf("parse port %q: %w", portText, err)
	}
	info, err := mcpinger.New(host, uint16(port), mcpinger.WithTimeout(p.timeout), mcpinger.WithContext(ctx)).Ping()
	if err != nil {
		return lifecycle.Players{}, fmt.Errorf("%w: %v", lifecycle.ErrServerNotReady, err)
	}
	return lifecycle.Players{Online: int(info.Players.Online), Max: int(info.Players.Max)}, nil
}
