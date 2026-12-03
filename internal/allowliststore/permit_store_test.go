package allowliststore_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowliststore"
	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/test/s3fake"
)

const (
	bucket        = "state-bucket"
	discordUserID = "123456789012345678"
)

var registeredAt = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func newClient(t *testing.T) (*s3.Client, *s3fake.Server) {
	t.Helper()
	fake := s3fake.New()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cfg := aws.Config{Region: "ap-northeast-1", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) { o.BaseEndpoint = aws.String(srv.URL) }, s3state.ConfigureClient)
	return client, fake
}

func samplePermits() allowlist.Permits {
	return allowlist.Permits{{DiscordUserID: discordUserID, IP: netip.MustParseAddr("203.0.113.7"), RegisteredAt: registeredAt}}
}

// 条件: 接続許可のオブジェクトが無い
// 内容: 空の一覧と空の ETag を返す（NoSuchKey をエラーにしない）
func TestPermitStoreLoad_NoObject_ReturnsEmptyWithoutETag(t *testing.T) {
	client, _ := newClient(t)
	store := allowliststore.NewPermitStore(client, bucket)

	got, err := store.Load(context.Background())

	want := allowlist.PermitSnapshot{Permits: allowlist.Permits{}, ETag: ""}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Load() = %+v, %v; want %+v, nil", got, err, want)
	}
}

// 条件: オブジェクトが無く、prevETag が空
// 内容: 仕様に書いた JSON のバイト列で保存する
func TestPermitStoreSave_NewObject_WritesDocumentedJSON(t *testing.T) {
	client, fake := newClient(t)
	store := allowliststore.NewPermitStore(client, bucket)

	err := store.Save(context.Background(), samplePermits(), "")

	got, _ := fake.Object(bucket, allowliststore.PermitsKey)
	want := `[{"discordUserId":"123456789012345678","ip":"203.0.113.7","registeredAt":"2026-12-03T12:00:00Z"}]`
	if err != nil || string(got) != want {
		t.Errorf("Save() = %v, stored %s; want nil, %s", err, got, want)
	}
}

// 条件: 古い ETag を前提に保存する
// 内容: ErrConflict を返し、保存内容は変わらない
func TestPermitStoreSave_StaleETag_ReturnsErrConflict(t *testing.T) {
	client, fake := newClient(t)
	store := allowliststore.NewPermitStore(client, bucket)
	ctx := context.Background()
	if err := store.Save(ctx, samplePermits(), ""); err != nil {
		t.Fatal(err)
	}
	stale, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, allowlist.Permits{}, stale.ETag); err != nil {
		t.Fatal(err)
	}

	err = store.Save(ctx, samplePermits(), stale.ETag)

	got, _ := fake.Object(bucket, allowliststore.PermitsKey)
	if !errors.Is(err, allowlist.ErrConflict) || string(got) != "[]" {
		t.Errorf("Save() = %v, stored %s; want ErrConflict, []", err, got)
	}
}

// 条件: nil の Permits を保存する
// 内容: null ではなく空配列 [] を書く
func TestPermitStoreSave_NilPermits_WritesEmptyArray(t *testing.T) {
	client, fake := newClient(t)
	store := allowliststore.NewPermitStore(client, bucket)

	err := store.Save(context.Background(), nil, "")

	got, _ := fake.Object(bucket, allowliststore.PermitsKey)
	if err != nil || string(got) != "[]" {
		t.Errorf("Save() = %v, stored %s; want nil, []", err, got)
	}
}
