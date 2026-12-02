package worldkeeper_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/worldkeeper"
)

const (
	whitelistFileName = "whitelist.json"
	oldFileContent    = "old-long-content"
	newFileContent    = "[]"
)

// 条件: 古い内容のファイルがある
// 内容: 内容が丸ごと置き換わり、同じディレクトリに一時ファイルが残らない
func TestOSWhitelistFileWrite_ExistingFile_ReplacesWholeContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, whitelistFileName)
	if err := os.WriteFile(path, []byte(oldFileContent), 0o644); err != nil {
		t.Fatal(err)
	}
	file := worldkeeper.NewOSWhitelistFile(path)

	err := file.Write([]byte(newFileContent))

	type facts struct {
		Err     error
		Content string
		Entries []string
	}
	got := facts{Err: err}
	content, _ := os.ReadFile(path)
	got.Content = string(content)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		got.Entries = append(got.Entries, e.Name())
	}
	want := facts{Content: newFileContent, Entries: []string{whitelistFileName}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("facts mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

// 条件: 古い内容のファイルがある
// 内容: 置き換え後のファイルのモードが 0644 で、サーバが別ユーザーでも読める
func TestOSWhitelistFileWrite_ExistingFile_LeavesWorldReadableMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, whitelistFileName)
	if err := os.WriteFile(path, []byte(oldFileContent), 0o600); err != nil {
		t.Fatal(err)
	}
	file := worldkeeper.NewOSWhitelistFile(path)

	err := file.Write([]byte(newFileContent))

	info, statErr := os.Stat(path)
	type facts struct {
		Err     error
		StatErr error
		Mode    os.FileMode
	}
	got := facts{Err: err, StatErr: statErr}
	if info != nil {
		got.Mode = info.Mode().Perm()
	}
	want := facts{Mode: 0o644}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("facts mismatch\n got: %+v\nwant: %+v", got, want)
	}
}
