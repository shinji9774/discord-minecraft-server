package worldkeeper

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
)

const RconCommand = "rcon-cli"

const (
	rconSaveOff      = "save-off"
	rconSaveAll      = "save-all"
	rconSaveAllFlush = "flush"
	rconSaveOn       = "save-on"
	rconWhitelist    = "whitelist"
	rconReload       = "reload"
	rconSeed         = "seed"
)

// RconConsole は rcon-cli でサーバのコンソールコマンドを実行する。
type RconConsole struct {
	path string
}

// seedOutputPattern は seed コマンドの出力 "Seed: [<数値>]" から数値を取り出す。
var seedOutputPattern = regexp.MustCompile(`Seed: \[(-?\d+)\]`)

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

func (c *RconConsole) Seed(ctx context.Context) (string, error) {
	out, err := c.output(ctx, rconSeed)
	if err != nil {
		return "", err
	}
	return parseSeed(out)
}

func parseSeed(out []byte) (string, error) {
	match := seedOutputPattern.FindSubmatch(out)
	if match == nil {
		return "", fmt.Errorf("unexpected seed output: %q", out)
	}
	return string(match[1]), nil
}

// run は output の出力を捨てる。
func (c *RconConsole) run(ctx context.Context, args ...string) error {
	_, err := c.output(ctx, args...)
	return err
}

// output は ConsoleTimeout 付きで rcon-cli を 1 回実行し、出力を返す。終了コードが 0 以外ならエラーを返す。
func (c *RconConsole) output(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, ConsoleTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, c.path, args...).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s %v: %w: %s", c.path, args, err, out)
	}
	return out, nil
}
