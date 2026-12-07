package command_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/disgoorg/disgo/discord"

	"discord-minecraft-server/internal/command"
)

// 条件: /mc の定義を取り出す
// 内容: 名前が mc で、サブコマンド start・stop・status・join をこの順に持つ
func TestDefinition_Always_HasMcWithFourSubcommands(t *testing.T) {
	want := commandShape{Name: "mc", Subcommands: []subcommandShape{{Name: "start"}, {Name: "stop"}, {Name: "status"}, {Name: "join"}}}

	def := command.Definition()

	if got := shapeOf(def); !reflect.DeepEqual(got, want) {
		t.Errorf("definition = %+v, want %+v", got, want)
	}
}

type commandShape struct {
	Name                     string
	DefaultMemberPermissions string
	Subcommands              []subcommandShape
}

func shapeOf(def discord.SlashCommandCreate) commandShape {
	shape := commandShape{Name: def.Name}
	for _, opt := range def.Options {
		if sub, ok := opt.(discord.ApplicationCommandOptionSubCommand); ok {
			shape.Subcommands = append(shape.Subcommands, subcommandShape{Name: sub.Name})
		}
	}
	return shape
}

// 条件: 登録するコマンドの一覧を JSON にして読み戻す
// 内容: /mc と /help（サブコマンドなし）は権限指定なし、/whitelist は管理者権限（"8"）で add（必須の name、最大 16 文字と、必須の Discord ユーザー user）・remove（必須の name）・list を持つ
func TestDefinitions_Always_RegistersMcAndHelpOpenAndWhitelistForAdministrators(t *testing.T) {
	nameOption := optionShape{Name: "name", Type: 3, Required: true, MaxLength: 16}
	userOption := optionShape{Name: "user", Type: 6, Required: true}
	want := []commandShape{
		{Name: "mc", DefaultMemberPermissions: "", Subcommands: []subcommandShape{{Name: "start"}, {Name: "stop"}, {Name: "status"}, {Name: "join"}}},
		{Name: "whitelist", DefaultMemberPermissions: "8", Subcommands: []subcommandShape{
			{Name: "add", Options: []optionShape{nameOption, userOption}},
			{Name: "remove", Options: []optionShape{nameOption}},
			{Name: "list"},
		}},
		{Name: "help", DefaultMemberPermissions: ""},
	}

	got := registeredShapes(t, command.Definitions())

	if !reflect.DeepEqual(got, want) {
		t.Errorf("definitions = %+v, want %+v", got, want)
	}
}

type subcommandShape struct {
	Name    string
	Options []optionShape
}

type optionShape struct {
	Name      string
	Type      int
	Required  bool
	MaxLength int
}

// registeredShapes は Discord へ送る JSON を読み戻して、検証したい形だけを取り出す。
func registeredShapes(t *testing.T, defs []discord.ApplicationCommandCreate) []commandShape {
	t.Helper()
	raw, err := json.Marshal(defs)
	if err != nil {
		t.Fatal(err)
	}
	var decoded []struct {
		Name                     string `json:"name"`
		DefaultMemberPermissions string `json:"default_member_permissions"`
		Options                  []struct {
			Name    string `json:"name"`
			Options []struct {
				Name      string `json:"name"`
				Type      int    `json:"type"`
				Required  bool   `json:"required"`
				MaxLength int    `json:"max_length"`
			} `json:"options"`
		} `json:"options"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	var shapes []commandShape
	for _, c := range decoded {
		shape := commandShape{Name: c.Name, DefaultMemberPermissions: c.DefaultMemberPermissions}
		for _, sub := range c.Options {
			subShape := subcommandShape{Name: sub.Name}
			for _, o := range sub.Options {
				subShape.Options = append(subShape.Options, optionShape{Name: o.Name, Type: o.Type, Required: o.Required, MaxLength: o.MaxLength})
			}
			shape.Subcommands = append(shape.Subcommands, subShape)
		}
		shapes = append(shapes, shape)
	}
	return shapes
}
