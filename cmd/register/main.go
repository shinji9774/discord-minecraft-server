package main

import (
	"context"
	"fmt"
	"os"

	"github.com/disgoorg/disgo/rest"

	"discord-minecraft-server/internal/discordapi"
	"discord-minecraft-server/internal/envconfig"
	"discord-minecraft-server/internal/register"
)

const exitCodeFailure = 1

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "register:", err)
		os.Exit(exitCodeFailure)
	}
}

func run() error {
	env, err := envconfig.Require(register.EnvBotToken)
	if err != nil {
		return err
	}
	client := rest.NewClient(env[register.EnvBotToken], discordapi.ClientOpts(os.Getenv(discordapi.EnvBaseURL))...)
	if err := register.Run(context.Background(), rest.NewApplications(client)); err != nil {
		return err
	}
	fmt.Println("registered /mc, /whitelist and /help")
	return nil
}
