package worldstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	ifNoneMatchAny = "*"
	dirMode        = 0o755
	fileMode       = 0o644
)

// Archive はワールドを、内容のハッシュで名付けたオブジェクトと 1 つのマニフェストで S3 に保管する。
// 直前に読み書きしたマニフェストと ETag を保持し、次の Save の条件と差分に使う。
type Archive struct {
	client *s3.Client
	bucket string
	now    func() time.Time
	logger *slog.Logger

	manifest Manifest
	etag     string
}

func NewArchive(client *s3.Client, bucket string, now func() time.Time, logger *slog.Logger) *Archive {
	return &Archive{client: client, bucket: bucket, now: now, logger: logger}
}

// Restore は保管先のワールドを dir へ書き出す。保管先にワールドが無ければ found=false を返す。
func (a *Archive) Restore(ctx context.Context, dir string) (savedAt time.Time, found bool, err error) {
	started := a.now()
	a.logger.Info("world.restore.started")
	manifest, found, err := a.restore(ctx, dir)
	elapsed := a.now().Sub(started)
	if err != nil {
		a.logger.Error("world.restore.failed", "elapsed", elapsed, "error", err)
		return time.Time{}, false, err
	}
	a.logger.Info("world.restore.succeeded",
		"found", found, "savedAt", manifest.SavedAt, "files", len(manifest.Files), "bytes", totalSize(manifest.Files), "elapsed", elapsed)
	return manifest.SavedAt, found, nil
}

func (a *Archive) restore(ctx context.Context, dir string) (Manifest, bool, error) {
	manifest, etag, found, err := a.getManifest(ctx)
	if err != nil || !found {
		a.manifest, a.etag = Manifest{}, ""
		return Manifest{}, false, err
	}
	err = transferAll(ctx, len(manifest.Files), func(ctx context.Context, i int) error {
		return a.download(ctx, dir, manifest.Files[i])
	})
	if err != nil {
		return Manifest{}, false, err
	}
	a.manifest, a.etag = manifest, etag
	return manifest, true, nil
}

func (a *Archive) getManifest(ctx context.Context) (manifest Manifest, etag string, found bool, err error) {
	out, err := a.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(a.bucket), Key: aws.String(ManifestKey)})
	if hasCode(err, codeNoSuchKey) {
		return Manifest{}, "", false, nil
	}
	if err != nil {
		return Manifest{}, "", false, fmt.Errorf("get manifest: %w", err)
	}
	defer out.Body.Close()
	if err := json.NewDecoder(out.Body).Decode(&manifest); err != nil {
		return Manifest{}, "", false, fmt.Errorf("decode manifest: %w", err)
	}
	return manifest, aws.ToString(out.ETag), true, nil
}

// download はオブジェクトを dir 配下へ書き、SHA-256 を照合して、更新時刻を合わせる。
func (a *Archive) download(ctx context.Context, dir string, entry FileEntry) error {
	out, err := a.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(a.bucket), Key: aws.String(objectKey(entry.SHA256))})
	if err != nil {
		return fmt.Errorf("get object %s: %w", entry.Path, err)
	}
	defer out.Body.Close()

	path := filepath.Join(dir, filepath.FromSlash(entry.Path))
	if err := writeVerified(path, out.Body, entry.SHA256); err != nil {
		return fmt.Errorf("restore %s: %w", entry.Path, err)
	}
	if err := os.Chtimes(path, entry.ModTime, entry.ModTime); err != nil {
		return fmt.Errorf("set modtime %s: %w", entry.Path, err)
	}
	return nil
}

func writeVerified(path string, body io.Reader, wantHash string) error {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fileMode)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, copyErr := io.Copy(f, io.TeeReader(body, h))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != wantHash {
		return fmt.Errorf("sha256 mismatch: got %s, want %s", got, wantHash)
	}
	return nil
}

// Save は dir のワールドを保管先へ退避し、マニフェストに記録した時刻を返す。
func (a *Archive) Save(ctx context.Context, dir string) (savedAt time.Time, err error) {
	started := a.now()
	plan, err := a.save(ctx, dir, started)
	if err != nil {
		return time.Time{}, err
	}
	a.logger.Info("world.save.transferred",
		"uploaded", len(plan.Upload), "deleted", len(plan.DeleteHashes), "elapsed", a.now().Sub(started))
	return plan.Next.SavedAt, nil
}

func (a *Archive) save(ctx context.Context, dir string, savedAt time.Time) (SavePlan, error) {
	scanned, err := ScanDir(dir)
	if err != nil {
		return SavePlan{}, err
	}
	hashInDir := func(path string) (string, error) { return HashFile(filepath.Join(dir, filepath.FromSlash(path))) }
	plan, err := PlanSave(a.manifest, scanned, hashInDir, savedAt)
	if err != nil {
		return SavePlan{}, err
	}
	err = transferAll(ctx, len(plan.Upload), func(ctx context.Context, i int) error {
		return a.upload(ctx, dir, plan.Upload[i])
	})
	if err != nil {
		return SavePlan{}, err
	}
	etag, err := a.putManifest(ctx, plan.Next)
	if err != nil {
		return SavePlan{}, err
	}
	a.manifest, a.etag = plan.Next, etag
	a.deleteOrphans(ctx, plan.DeleteHashes)
	return plan, nil
}

func (a *Archive) upload(ctx context.Context, dir string, entry FileEntry) error {
	f, err := os.Open(filepath.Join(dir, filepath.FromSlash(entry.Path)))
	if err != nil {
		return fmt.Errorf("open %s: %w", entry.Path, err)
	}
	defer f.Close()
	_, err = a.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(a.bucket),
		Key:    aws.String(objectKey(entry.SHA256)),
		Body:   f,
	})
	if err != nil {
		return fmt.Errorf("put object %s: %w", entry.Path, err)
	}
	return nil
}

// putManifest は直前の ETag があれば If-Match、無ければ If-None-Match: * を付けてマニフェストを書く。
func (a *Archive) putManifest(ctx context.Context, manifest Manifest) (etag string, err error) {
	body, err := json.Marshal(manifest)
	if err != nil {
		return "", fmt.Errorf("encode manifest: %w", err)
	}
	in := &s3.PutObjectInput{
		Bucket:      aws.String(a.bucket),
		Key:         aws.String(ManifestKey),
		Body:        bytes.NewReader(body),
		ContentType: aws.String(contentTypeJSON),
	}
	if a.etag == "" {
		in.IfNoneMatch = aws.String(ifNoneMatchAny)
	} else {
		in.IfMatch = aws.String(a.etag)
	}
	out, err := a.client.PutObject(ctx, in)
	if err != nil {
		return "", fmt.Errorf("put manifest: %w", err)
	}
	return aws.ToString(out.ETag), nil
}

// deleteOrphans は参照されなくなったオブジェクトを消す。失敗はログに残すだけで、Save の成否に影響させない。
func (a *Archive) deleteOrphans(ctx context.Context, hashes []string) {
	_ = transferAll(ctx, len(hashes), func(ctx context.Context, i int) error {
		_, err := a.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(a.bucket), Key: aws.String(objectKey(hashes[i]))})
		if err != nil {
			a.logger.Warn("world.save.delete_failed", "sha256", hashes[i], "error", err)
		}
		return nil
	})
}

// transferAll は 0..count-1 に対する transfer を TransferConcurrency 個まで並列に動かし、最初のエラーを返す。
// エラーが出たら残りの転送を中止する。
func transferAll(ctx context.Context, count int, transfer func(ctx context.Context, i int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		wg       sync.WaitGroup
		once     sync.Once
		firstErr error
		slots    = make(chan struct{}, TransferConcurrency)
	)
	for i := 0; i < count; i++ {
		slots <- struct{}{}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-slots }()
			if err := transfer(ctx, i); err != nil {
				once.Do(func() { firstErr = err; cancel() })
			}
		}(i)
	}
	wg.Wait()
	return firstErr
}

func totalSize(files []FileEntry) int64 {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	return total
}
