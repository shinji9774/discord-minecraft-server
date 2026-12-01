package worldstore_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/worldstore"
	"discord-minecraft-server/test/s3fake"
)

const (
	levelDatPath   = "level.dat"
	regionPath     = "region/r.0.0.mca"
	playerDataPath = "playerdata/steve.dat"
	missingHash    = "0000000000000000000000000000000000000000000000000000000000000000"
	fileMode       = 0o644
	dirMode        = 0o755
)

var archiveNow = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

type storedFile struct {
	Content string
	ModTime time.Time
}

type restoreResult struct {
	SavedAt time.Time
	Found   bool
}

// newArchiveEnv は s3fake を httptest で起動する。wrap で handler を包むと失敗を注入できる。
func newArchiveEnv(t *testing.T, wrap func(http.Handler) http.Handler) (*s3fake.Server, *s3.Client) {
	t.Helper()
	fake := s3fake.New()
	var handler http.Handler = fake
	if wrap != nil {
		handler = wrap(fake)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	cfg := aws.Config{Region: "ap-northeast-1", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	client := s3.NewFromConfig(cfg,
		func(o *s3.Options) { o.BaseEndpoint = aws.String(srv.URL); o.RetryMaxAttempts = 1 },
		s3state.ConfigureClient)
	return fake, client
}

func newArchive(client *s3.Client) *worldstore.Archive {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return worldstore.NewArchive(client, bucket, func() time.Time { return archiveNow }, logger)
}

func writeWorldFile(t *testing.T, dir, path, content string, modTime time.Time) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), dirMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), fileMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(full, modTime, modTime); err != nil {
		t.Fatal(err)
	}
}

func readWorld(t *testing.T, dir string) map[string]storedFile {
	t.Helper()
	files := map[string]storedFile{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = storedFile{Content: string(body), ModTime: info.ModTime().UTC()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func hashOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func putManifest(t *testing.T, fake *s3fake.Server, manifest worldstore.Manifest) {
	t.Helper()
	body, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	fake.PutObject(bucket, worldstore.ManifestKey, body)
}

func objectKeyOf(content string) string {
	return worldstore.ObjectKeyPrefix + hashOf(content)
}

func sortedKeys(keys ...string) []string {
	sort.Strings(keys)
	return keys
}

// 条件: サブディレクトリを含む 3 ファイルを Save し、別の Archive で空のディレクトリへ Restore する
// 内容: 内容と更新時刻が同じ 3 ファイルが復元され、found=true、savedAt が Save の戻り値と等しい
func TestArchive_SaveThenRestoreIntoEmptyDir_ReproducesFiles(t *testing.T) {
	ctx := context.Background()
	_, client := newArchiveEnv(t, nil)
	srcDir, dstDir := t.TempDir(), t.TempDir()
	modTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	writeWorldFile(t, srcDir, levelDatPath, "level", modTime)
	writeWorldFile(t, srcDir, regionPath, "region", modTime.Add(time.Minute))
	writeWorldFile(t, srcDir, playerDataPath, "steve", modTime.Add(2*time.Minute))
	savedAt, err := newArchive(client).Save(ctx, srcDir)
	if err != nil {
		t.Fatal(err)
	}

	restoredAt, found, err := newArchive(client).Restore(ctx, dstDir)

	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, readWorld(t, dstDir), map[string]storedFile{
		levelDatPath:   {Content: "level", ModTime: modTime},
		regionPath:     {Content: "region", ModTime: modTime.Add(time.Minute)},
		playerDataPath: {Content: "steve", ModTime: modTime.Add(2 * time.Minute)},
	})
	assertEqual(t, restoreResult{SavedAt: restoredAt, Found: found}, restoreResult{SavedAt: savedAt, Found: true})
}

// 条件: 保管先にマニフェストが無い
// 内容: found=false を返し、エラーにせず、ディレクトリにファイルを作らない
func TestArchive_NoManifest_RestoreReportsNotFound(t *testing.T) {
	_, client := newArchiveEnv(t, nil)
	dir := t.TempDir()

	savedAt, found, err := newArchive(client).Restore(context.Background(), dir)

	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, restoreResult{SavedAt: savedAt, Found: found}, restoreResult{})
	assertEqual(t, readWorld(t, dir), map[string]storedFile{})
}

// 条件: 1 回目の Save が成功した後にファイルを変え、world/objects/ への PUT を 500 にして 2 回目の Save をする
// 内容: Save がエラーになり、world/manifest.json は 1 回目の内容のまま
func TestArchive_ObjectUploadFails_KeepsPreviousWorld(t *testing.T) {
	ctx := context.Background()
	failUploads := false
	fake, client := newArchiveEnv(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if failUploads && r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/"+worldstore.ObjectKeyPrefix) {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	dir := t.TempDir()
	modTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	writeWorldFile(t, dir, levelDatPath, "before", modTime)
	archive := newArchive(client)
	if _, err := archive.Save(ctx, dir); err != nil {
		t.Fatal(err)
	}
	manifestBefore, _ := fake.Object(bucket, worldstore.ManifestKey)
	writeWorldFile(t, dir, levelDatPath, "after!", modTime.Add(time.Hour))
	failUploads = true

	_, err := archive.Save(ctx, dir)

	if err == nil {
		t.Fatal("Save succeeded, want error")
	}
	manifestAfter, _ := fake.Object(bucket, worldstore.ManifestKey)
	assertEqual(t, string(manifestAfter), string(manifestBefore))
}

// 条件: 1 回目の Save の後に 1 ファイルを変更し、1 ファイルを消して 2 回目の Save をする
// 内容: 保管先のキーが、新しいマニフェストの参照するオブジェクトとマニフェストだけになる
func TestArchive_SecondSave_UploadsOnlyChangedAndDeletesOrphans(t *testing.T) {
	ctx := context.Background()
	fake, client := newArchiveEnv(t, nil)
	dir := t.TempDir()
	modTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	writeWorldFile(t, dir, levelDatPath, "level", modTime)
	writeWorldFile(t, dir, regionPath, "region-1", modTime)
	writeWorldFile(t, dir, playerDataPath, "steve", modTime)
	archive := newArchive(client)
	if _, err := archive.Save(ctx, dir); err != nil {
		t.Fatal(err)
	}
	writeWorldFile(t, dir, regionPath, "region-2", modTime.Add(time.Hour))
	if err := os.Remove(filepath.Join(dir, playerDataPath)); err != nil {
		t.Fatal(err)
	}

	_, err := archive.Save(ctx, dir)

	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, fake.Keys(bucket), sortedKeys(
		worldstore.ManifestKey, objectKeyOf("level"), objectKeyOf("region-2")))
}

// 条件: マニフェストが、保管先に存在しないハッシュのオブジェクトを指している
// 内容: Restore がエラーになる
func TestArchive_ManifestReferencesMissingObject_RestoreFails(t *testing.T) {
	fake, client := newArchiveEnv(t, nil)
	putManifest(t, fake, worldstore.Manifest{
		SavedAt: archiveNow,
		Files:   []worldstore.FileEntry{{Path: levelDatPath, Size: 5, ModTime: archiveNow, SHA256: missingHash}},
	})

	_, _, err := newArchive(client).Restore(context.Background(), t.TempDir())

	if err == nil {
		t.Fatal("Restore succeeded, want error")
	}
}

// 条件: オブジェクトの中身が、マニフェストのハッシュと合わない別のバイト列に差し替えられている
// 内容: Restore がエラーになる
func TestArchive_ObjectContentMismatch_RestoreFails(t *testing.T) {
	ctx := context.Background()
	fake, client := newArchiveEnv(t, nil)
	srcDir := t.TempDir()
	writeWorldFile(t, srcDir, levelDatPath, "level", time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	if _, err := newArchive(client).Save(ctx, srcDir); err != nil {
		t.Fatal(err)
	}
	fake.PutObject(bucket, objectKeyOf("level"), []byte("tampered"))

	_, _, err := newArchive(client).Restore(ctx, t.TempDir())

	if err == nil {
		t.Fatal("Restore succeeded, want error")
	}
}

// 条件: Restore の後に、別の書き手がマニフェストを書き換えてから Save をする
// 内容: Save がエラーになり、マニフェストは書き換えられた内容のまま
func TestArchive_ManifestChangedByAnotherWriter_SaveFailsWithoutOverwrite(t *testing.T) {
	ctx := context.Background()
	fake, client := newArchiveEnv(t, nil)
	dir := t.TempDir()
	writeWorldFile(t, dir, levelDatPath, "level", time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	if _, err := newArchive(client).Save(ctx, dir); err != nil {
		t.Fatal(err)
	}
	archive := newArchive(client)
	if _, _, err := archive.Restore(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	otherWriter := []byte(`{"savedAt":"2026-12-01T16:00:00Z","files":[]}`)
	fake.PutObject(bucket, worldstore.ManifestKey, otherWriter)

	_, err := archive.Save(ctx, dir)

	if err == nil {
		t.Fatal("Save succeeded, want error")
	}
	manifest, _ := fake.Object(bucket, worldstore.ManifestKey)
	assertEqual(t, string(manifest), string(otherWriter))
}
