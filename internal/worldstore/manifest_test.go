package worldstore_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"discord-minecraft-server/internal/worldstore"
)

var (
	savedAt  = time.Date(2026, 12, 1, 12, 30, 0, 0, time.UTC)
	modTime1 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	modTime2 = time.Date(2026, 12, 1, 12, 10, 0, 0, time.UTC)
)

// recordingHash は呼ばれたパスを記録し、パスごとに決めたハッシュを返す fake である。
type recordingHash struct {
	hashes map[string]string
	called []string
}

func (r *recordingHash) hash(path string) (string, error) {
	r.called = append(r.called, path)
	return r.hashes[path], nil
}

func assertEqual[T any](t *testing.T, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: 前回のマニフェストと同じパス・サイズ・更新時刻のファイルが走査結果にある
// 内容: 前回のハッシュを使い、hash を呼ばない。Upload と DeleteHashes は空になる
func TestPlanSave_UnchangedFile_ReusesHashWithoutRehash(t *testing.T) {
	prev := worldstore.Manifest{Files: []worldstore.FileEntry{{Path: "level.dat", Size: 10, ModTime: modTime1, SHA256: "h1"}}}
	scanned := []worldstore.ScannedFile{{Path: "level.dat", Size: 10, ModTime: modTime1}}
	fake := &recordingHash{}

	plan, err := worldstore.PlanSave(prev, scanned, fake.hash, savedAt)

	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, plan, worldstore.SavePlan{
		Next: worldstore.Manifest{SavedAt: savedAt, Files: []worldstore.FileEntry{{Path: "level.dat", Size: 10, ModTime: modTime1, SHA256: "h1"}}},
	})
	assertEqual(t, fake.called, []string(nil))
}

// 条件: 前回が {a:h1, b:h2}、今回の走査結果が {a（更新時刻が変化）→h3, c→h4}
// 内容: Next は {a:h3, c:h4}、Upload は [h3, h4]、DeleteHashes は [h1, h2] になる
func TestPlanSave_ChangedAndRemovedFiles_UploadsNewAndDeletesOrphans(t *testing.T) {
	prev := worldstore.Manifest{Files: []worldstore.FileEntry{
		{Path: "a", Size: 1, ModTime: modTime1, SHA256: "h1"},
		{Path: "b", Size: 2, ModTime: modTime1, SHA256: "h2"},
	}}
	scanned := []worldstore.ScannedFile{
		{Path: "a", Size: 1, ModTime: modTime2},
		{Path: "c", Size: 3, ModTime: modTime1},
	}
	fake := &recordingHash{hashes: map[string]string{"a": "h3", "c": "h4"}}

	plan, err := worldstore.PlanSave(prev, scanned, fake.hash, savedAt)

	if err != nil {
		t.Fatal(err)
	}
	entryA := worldstore.FileEntry{Path: "a", Size: 1, ModTime: modTime2, SHA256: "h3"}
	entryC := worldstore.FileEntry{Path: "c", Size: 3, ModTime: modTime1, SHA256: "h4"}
	assertEqual(t, plan, worldstore.SavePlan{
		Next:         worldstore.Manifest{SavedAt: savedAt, Files: []worldstore.FileEntry{entryA, entryC}},
		Upload:       []worldstore.FileEntry{entryA, entryC},
		DeleteHashes: []string{"h1", "h2"},
	})
}

// 条件: 2 つのパスが同じ中身（同じハッシュ h5）を持つ
// 内容: Upload は h5 の 1 件だけになる
func TestPlanSave_SameContentInTwoPaths_UploadsOnce(t *testing.T) {
	scanned := []worldstore.ScannedFile{
		{Path: "x", Size: 1, ModTime: modTime1},
		{Path: "y", Size: 1, ModTime: modTime1},
	}
	fake := &recordingHash{hashes: map[string]string{"x": "h5", "y": "h5"}}

	plan, err := worldstore.PlanSave(worldstore.Manifest{}, scanned, fake.hash, savedAt)

	if err != nil {
		t.Fatal(err)
	}
	entryX := worldstore.FileEntry{Path: "x", Size: 1, ModTime: modTime1, SHA256: "h5"}
	entryY := worldstore.FileEntry{Path: "y", Size: 1, ModTime: modTime1, SHA256: "h5"}
	assertEqual(t, plan, worldstore.SavePlan{
		Next:   worldstore.Manifest{SavedAt: savedAt, Files: []worldstore.FileEntry{entryX, entryY}},
		Upload: []worldstore.FileEntry{entryX},
	})
}

// 条件: ディレクトリに level.dat、session.lock、region/r.0.0.mca がある
// 内容: session.lock は除かれ、level.dat と region/r.0.0.mca が相対パス（/ 区切り）で返る
func TestScanDir_SessionLockAndDirectories_Excluded(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "level.dat"))
	writeFile(t, filepath.Join(dir, "session.lock"))
	writeFile(t, filepath.Join(dir, "region", "r.0.0.mca"))

	scanned, err := worldstore.ScanDir(dir)

	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range scanned {
		paths = append(paths, f.Path)
	}
	sort.Strings(paths)
	assertEqual(t, paths, []string{"level.dat", "region/r.0.0.mca"})
}

// 条件: 走査するディレクトリが存在しない
// 内容: エラーにならず空を返す
func TestScanDir_MissingDirectory_ReturnsEmpty(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent")

	scanned, err := worldstore.ScanDir(missing)

	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, len(scanned), 0)
}

// 条件: 存在するディレクトリの走査中に、1 件目の後で fs.ErrNotExist が起きる（稼働中のサーバが一時ファイルを消した場合）
// 内容: 空を返さず、fs.ErrNotExist を包んだエラーを返す
func TestScanDir_FileVanishesDuringWalk_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "level.dat"))
	restore := worldstore.SetWalkDir(func(root string, fn fs.WalkDirFunc) error {
		if err := filepath.WalkDir(root, fn); err != nil {
			return err
		}
		return fn(filepath.Join(root, "level.dat_new"), nil, fs.ErrNotExist)
	})
	t.Cleanup(restore)

	scanned, err := worldstore.ScanDir(dir)

	assertEqual(t, []any{scanned == nil, errors.Is(err, fs.ErrNotExist)}, []any{true, true})
}

// 条件: 中身が "abc" のファイルをハッシュする
// 内容: "abc" の SHA-256（16 進小文字）を返す
func TestHashFile_KnownContent_ReturnsLowerHexSHA256(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := worldstore.HashFile(path)

	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, got, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}
