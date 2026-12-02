package worldkeeper

import (
	"context"
	"fmt"
	"os/exec"
)

const RconCommand = "rcon-cli"

const (
	rconSaveOff      = "save-off"
	rconSaveAll      = "save-all"
	rconSaveAllFlush = "flush"
	rconSaveOn       = "save-on"
	rconWhitelist    = "whitelist"
	rconReload       = "reload"
)

// RconConsole は rcon-cli でサーバのコンソールコマンドを実行する。
type RconConsole struct {
	path string
}

var _ ServerConsole = (*RconConsole)(nil)

func NewRconConsole(path string) *RconConsole {
	return &RconConsole{path: path}
}

func (c *RconConsole) SaveOff(ctx context.Context) error {
	return c.run(ctx, rconSaveOff)
}

func (c *RconConsole) SaveAllFlush(ctx context.Context) error {
	return c.run(ctx, rconSaveAll, rconSaveAllFlush)
}

func (c *RconConsole) SaveOn(ctx context.Context) error {
	return c.run(ctx, rconSaveOn)
}

func (c *RconConsole) WhitelistReload(ctx context.Context) error {
	return c.run(ctx, rconWhitelist, rconReload)
}

// run は ConsoleTimeout 付きで rcon-cli を 1 回実行する。終了コードが 0 以外ならエラーを返す。
func (c *RconConsole) run(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, ConsoleTimeout)
	defer cancel()
	if out, err := exec.CommandContext(ctx, c.path, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s %v: %w: %s", c.path, args, err, out)
	}
	return nil
}
