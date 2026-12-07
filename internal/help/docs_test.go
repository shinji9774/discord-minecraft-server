package help_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/command"
	"discord-minecraft-server/internal/help"
	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/worldkeeper"
)

const (
	// docsDir は、利用者向けの詳細ページ（GitHub Pages の公開元）。テストの作業ディレクトリ internal/help からの相対パス。
	docsDir = "../../docs"

	indexPage = "index.md"

	// noDetailPage は、詳細ページを持たないコマンドに対応させる値。
	noDetailPage = ""

	hoursPerDay = 24

	permitLifetimePhraseFormat = "登録から %d 日"
	tokenLifetimePhraseFormat  = "リンクは %d 分間有効"
	startTimeoutPhraseFormat   = "%d 分以内に接続できるようになりませんでした"
	saveIntervalPhraseFormat   = "%d 分ごと"
)

// commandPages は、登録コマンドと詳細ページの対応。コマンドを足したら、ここと docs/ のページを足す。
var commandPages = map[string]string{
	command.CommandName: "mc.md",
	help.CommandName:    noDetailPage,
}

// markdownLinkTarget は、Markdown のリンク [文言](target) の target を取り出す。
var markdownLinkTarget = regexp.MustCompile(`\]\(([^)\s]+)\)`)

func readDoc(t *testing.T, page string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(docsDir, page))
	if err != nil {
		t.Fatalf("read %s: %v", page, err)
	}
	return string(content)
}

func docPages(t *testing.T) []string {
	t.Helper()
	pages, _ := filepath.Glob(filepath.Join(docsDir, "*.md"))
	if len(pages) == 0 {
		t.Fatalf("no pages in %s", docsDir)
	}
	return pages
}

func days(d time.Duration) int { return int(d.Hours() / hoursPerDay) }

func minutes(d time.Duration) int { return int(d.Minutes()) }

// 条件: 管理者限定でない全コマンド
// 内容: ページ対応表に載っていて、詳細ページを持つものは index.md から "](<page>)" でリンクされている
func TestDocs_PublicCommands_LinkedFromIndex(t *testing.T) {
	index := readDoc(t, indexPage)
	var problems []string

	for _, def := range publicCommands(t) {
		page, ok := commandPages[def.Name]
		if !ok {
			problems = append(problems, def.Name+": no entry in commandPages")
			continue
		}
		if page != noDetailPage && !strings.Contains(index, "]("+page+")") {
			problems = append(problems, def.Name+": index.md does not link "+page)
		}
	}

	if !reflect.DeepEqual(problems, []string(nil)) {
		t.Errorf("problems = %q, want none", problems)
	}
}

// 条件: docs/ の全ページ
// 内容: 管理者限定のコマンド名（"/whitelist" の形）がどのページにも載っていない
func TestDocs_AdministratorCommands_NotDocumented(t *testing.T) {
	var leaked []string

	for _, page := range docPages(t) {
		name := filepath.Base(page)
		content := readDoc(t, name)
		for _, def := range administratorCommands(t) {
			if strings.Contains(content, "/"+def.Name) {
				leaked = append(leaked, name+": /"+def.Name)
			}
		}
	}

	if !reflect.DeepEqual(leaked, []string(nil)) {
		t.Errorf("administrator commands found in docs = %q", leaked)
	}
}

// 条件: docs/ に書いた上限値
// 内容: Go の定数から作った文言が、決まったページに載っている
func TestDocs_Limits_MatchConstants(t *testing.T) {
	limitsByPage := map[string][]string{
		"join.md": {
			fmt.Sprintf(permitLifetimePhraseFormat, days(allowlist.PermitLifetime)),
			fmt.Sprintf(tokenLifetimePhraseFormat, minutes(allowlist.TokenLifetime)),
		},
		"privacy.md": {
			fmt.Sprintf(permitLifetimePhraseFormat, days(allowlist.PermitLifetime)),
		},
		"mc.md": {
			fmt.Sprintf(startTimeoutPhraseFormat, minutes(lifecycle.StartTimeout)),
		},
		"how-it-works.md": {
			fmt.Sprintf(saveIntervalPhraseFormat, minutes(worldkeeper.SaveInterval)),
		},
	}
	missing := map[string][]string{}

	for page, phrases := range limitsByPage {
		content := readDoc(t, page)
		for _, phrase := range phrases {
			if !strings.Contains(content, phrase) {
				missing[page] = append(missing[page], phrase)
			}
		}
	}

	if len(missing) != 0 {
		t.Errorf("limits missing from docs = %q, want none", missing)
	}
}

// 条件: docs/ の全ページ
// 内容: http(s):// と "#" だけのものを除く相対リンクが、docs/ に実在するファイルを指す
func TestDocs_RelativeLinks_PointToExistingFiles(t *testing.T) {
	var broken []string

	for _, page := range docPages(t) {
		name := filepath.Base(page)
		for _, match := range markdownLinkTarget.FindAllStringSubmatch(readDoc(t, name), -1) {
			target := match[1]
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
				continue
			}
			path, _, _ := strings.Cut(target, "#")
			if path == "" {
				continue
			}
			if _, err := os.Stat(filepath.Join(docsDir, path)); err != nil {
				broken = append(broken, name+" -> "+target)
			}
		}
	}

	if !reflect.DeepEqual(broken, []string(nil)) {
		t.Errorf("broken links = %q, want none", broken)
	}
}
