package command_test

import (
	"reflect"
	"testing"

	"github.com/disgoorg/disgo/discord"

	"discord-minecraft-server/internal/command"
)

// 条件: /mc の定義を取り出す
// 内容: 名前が mc で、サブコマンド start・stop・status をこの順に持つ
func TestDefinition_Always_HasMcWithThreeSubcommands(t *testing.T) {
	want := commandShape{Name: "mc", Subcommands: []string{"start", "stop", "status"}}

	def := command.Definition()

	if got := shapeOf(def); !reflect.DeepEqual(got, want) {
		t.Errorf("definition = %+v, want %+v", got, want)
	}
}

type commandShape struct {
	Name        string
	Subcommands []string
}

func shapeOf(def discord.SlashCommandCreate) commandShape {
	shape := commandShape{Name: def.Name}
	for _, opt := range def.Options {
		if sub, ok := opt.(discord.ApplicationCommandOptionSubCommand); ok {
			shape.Subcommands = append(shape.Subcommands, sub.Name)
		}
	}
	return shape
}
