package help_test

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"

	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/help"
)

const (
	docsIndexURL        = "https://shinji9774.github.io/discord-minecraft-server/"
	discordMessageLimit = 2000
)

// slashCommands は command.Definitions() を /コマンドの定義として取り出す。
func slashCommands(t *testing.T) []discord.SlashCommandCreate {
	t.Helper()
	var defs []discord.SlashCommandCreate
	for _, def := range command.Definitions() {
		slash, ok := def.(discord.SlashCommandCreate)
		if !ok {
			t.Fatalf("definition %T is not a discord.SlashCommandCreate", def)
		}
		defs = append(defs, slash)
	}
	return defs
}

// publicCommands は登録するコマンドのうち、管理者限定でないものを返す。
func publicCommands(t *testing.T) []discord.SlashCommandCreate {
	t.Helper()
	var defs []discord.SlashCommandCreate
	for _, def := range slashCommands(t) {
		if def.DefaultMemberPermissions.IsZero() {
			defs = append(defs, def)
		}
	}
	return defs
}

// administratorCommands は登録するコマンドのうち、管理者限定のものを返す。
func administratorCommands(t *testing.T) []discord.SlashCommandCreate {
	t.Helper()
	var defs []discord.SlashCommandCreate
	for _, def := range slashCommands(t) {
		if !def.DefaultMemberPermissions.IsZero() {
			defs = append(defs, def)
		}
	}
	return defs
}

// documentedPhrases は USAGE.md に載るべき表記を返す。サブコマンドがあれば "/mc start" の形を各サブコマンド分、無ければ "/" + Name の1つ。
func documentedPhrases(def discord.SlashCommandCreate) []string {
	var phrases []string
	for _, opt := range def.Options {
		if sub, ok := opt.(discord.ApplicationCommandOptionSubCommand); ok {
			phrases = append(phrases, "/"+def.Name+" "+sub.Name)
		}
	}
	if len(phrases) == 0 {
		return []string{"/" + def.Name}
	}
	return phrases
}

// 条件: 登録する管理者限定でない全コマンド（/mc の各サブコマンドと /help）
// 内容: USAGE.md に "/mc start" などの形で全て載っている
func TestUsage_PublicCommands_AllDocumented(t *testing.T) {
	var missing []string

	for _, def := range publicCommands(t) {
		for _, phrase := range documentedPhrases(def) {
			if !strings.Contains(help.Usage, phrase) {
				missing = append(missing, phrase)
			}
		}
	}

	if !reflect.DeepEqual(missing, []string(nil)) {
		t.Errorf("phrases missing from USAGE.md = %v", missing)
	}
}

// 条件: 登録する管理者限定のコマンド（現在は /whitelist）
// 内容: USAGE.md に "/whitelist" などのコマンド名が載っていない
func TestUsage_AdministratorCommands_NotDocumented(t *testing.T) {
	var leaked []string

	for _, def := range administratorCommands(t) {
		if strings.Contains(help.Usage, "/"+def.Name) {
			leaked = append(leaked, "/"+def.Name)
		}
	}

	if !reflect.DeepEqual(leaked, []string(nil)) {
		t.Errorf("administrator commands found in USAGE.md = %v", leaked)
	}
}

// 条件: USAGE.md の本文
// 内容: Discord のメッセージ上限 2000 文字（utf8.RuneCountInString）以内
func TestUsage_Length_FitsDiscordMessageLimit(t *testing.T) {
	got := utf8.RuneCountInString(help.Usage)

	if got > discordMessageLimit {
		t.Errorf("USAGE.md has %d characters, want at most %d", got, discordMessageLimit)
	}
}

// 条件: USAGE.md の本文
// 内容: URL は1つだけ（"://" の出現が1回）で、"<" + docsIndexURL + ">" を含む
func TestUsage_DocsLink_IsSingleSuppressedIndexURL(t *testing.T) {
	urlCount := strings.Count(help.Usage, "://")
	hasLink := strings.Contains(help.Usage, "<"+docsIndexURL+">")

	if urlCount != 1 || !hasLink {
		t.Errorf("URL count = %d (want 1), contains <%s> = %v (want true)", urlCount, docsIndexURL, hasLink)
	}
}
