package whiteliststore_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/whitelist"
	"discord-minecraft-server/internal/whiteliststore"
	"discord-minecraft-server/internal/worldkeeper"
	"discord-minecraft-server/test/s3fake"
)

const bucket = "state-bucket"

var (
	steve = whitelist.Entry{UUID: "069a79f4-44e9-4726-a5be-fca90e38aaf5", Name: "Steve"}
	alex  = whitelist.Entry{UUID: "61699b2e-d327-4a01-9f1e-0ea8c3f06bc6", Name: "Alex"}
)

func newClient(t *testing.T) (*s3.Client, *s3fake.Server) {
	t.Helper()
	fake := s3fake.New()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cfg := aws.Config{Region: "ap-northeast-1", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) { o.BaseEndpoint = aws.String(srv.URL) }, s3state.ConfigureClient)
	return client, fake
}

// 条件: 正本のオブジェクトが無い
// 内容: 空の List と空の ETag を返す（NoSuchKey をエラーにしない）
func TestStoreLoad_NoObject_ReturnsEmptyListWithoutETag(t *testing.T) {
	client, _ := newClient(t)
	store := whiteliststore.NewStore(client, bucket)

	got, err := store.Load(context.Background())

	want := whitelist.Snapshot{List: whitelist.List{}, ETag: ""}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Load() = %+v, %v; want %+v, nil", got, err, want)
	}
}

// 条件: 正本が無く、prevETag が空
// 内容: オブジェクトを作る
func TestStoreSave_NoObjectAndEmptyETag_CreatesObject(t *testing.T) {
	client, fake := newClient(t)
	store := whiteliststore.NewStore(client, bucket)
	list := whitelist.List{steve}

	err := store.Save(context.Background(), list, "")

	body, _ := fake.Object(bucket, whiteliststore.ObjectKey)
	if err != nil || string(body) != string(list.Encode()) {
		t.Errorf("Save() = %v, body %s; want nil, body %s", err, body, list.Encode())
	}
}

// 条件: prevETag が現在の版
// 内容: オブジェクトを置き換える
func TestStoreSave_CurrentETag_ReplacesObject(t *testing.T) {
	client, fake := newClient(t)
	store := whiteliststore.NewStore(client, bucket)
	ctx := context.Background()
	_ = store.Save(ctx, whitelist.List{steve}, "")
	snapshot, _ := store.Load(ctx)
	list := whitelist.List{steve, alex}

	err := store.Save(ctx, list, snapshot.ETag)

	body, _ := fake.Object(bucket, whiteliststore.ObjectKey)
	if err != nil || string(body) != string(list.Encode()) {
		t.Errorf("Save() = %v, body %s; want nil, body %s", err, body, list.Encode())
	}
}

// 条件: prevETag が古い、または既にあるのに ""
// 内容: whitelist.ErrConflict を返す
func TestStoreSave_StaleETag_ReturnsConflict(t *testing.T) {
	cases := []struct {
		name string
		etag func(firstETag string) string
	}{
		{"古い ETag", func(firstETag string) string { return firstETag }},
		{"既にあるのに空", func(string) string { return "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := newClient(t)
			store := whiteliststore.NewStore(client, bucket)
			ctx := context.Background()
			_ = store.Save(ctx, whitelist.List{steve}, "")
			first, _ := store.Load(ctx)
			_ = store.Save(ctx, whitelist.List{steve, alex}, first.ETag)

			err := store.Save(ctx, whitelist.List{alex}, tc.etag(first.ETag))

			if !errors.Is(err, whitelist.ErrConflict) {
				t.Errorf("Save() = %v; want ErrConflict", err)
			}
		})
	}
}

// 条件: 正本の JSON が壊れている（手で編集したなど）
// 内容: エラーを返す（空の一覧として扱わない）
func TestStoreLoad_BrokenJSON_ReturnsError(t *testing.T) {
	client, fake := newClient(t)
	fake.PutObject(bucket, whiteliststore.ObjectKey, []byte("{"))
	store := whiteliststore.NewStore(client, bucket)

	_, err := store.Load(context.Background())

	if err == nil {
		t.Error("Load() = nil error; want error")
	}
}

// 条件: ifNoneMatch が現在の版と同じ
// 内容: NotModified だけを返す
func TestSourceFetch_SameETag_ReportsNotModified(t *testing.T) {
	client, fake := newClient(t)
	fake.PutObject(bucket, whiteliststore.ObjectKey, whitelist.List{steve}.Encode())
	source := whiteliststore.NewSource(client, bucket)
	first, _ := source.Fetch(context.Background(), "")

	got, err := source.Fetch(context.Background(), first.ETag)

	want := worldkeeper.WhitelistDocument{NotModified: true}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Fetch() = %+v, %v; want %+v, nil", got, err, want)
	}
}

// 条件: 正本のオブジェクトが無い
// 内容: 空の配列と空の ETag を返す
func TestSourceFetch_NoObject_ReturnsEmptyArray(t *testing.T) {
	client, _ := newClient(t)
	source := whiteliststore.NewSource(client, bucket)

	got, err := source.Fetch(context.Background(), "")

	want := worldkeeper.WhitelistDocument{Data: []byte("[]"), ETag: ""}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Fetch() = %+v, %v; want %+v, nil", got, err, want)
	}
}

// 条件: ifNoneMatch の版から正本が変わっている
// 内容: 新しい本文と新しい ETag を返し、NotModified は false
func TestSourceFetch_ChangedObject_ReturnsBodyAndETag(t *testing.T) {
	client, fake := newClient(t)
	fake.PutObject(bucket, whiteliststore.ObjectKey, whitelist.List{steve}.Encode())
	source := whiteliststore.NewSource(client, bucket)
	first, _ := source.Fetch(context.Background(), "")
	changed := whitelist.List{steve, alex}.Encode()
	fake.PutObject(bucket, whiteliststore.ObjectKey, changed)

	got, err := source.Fetch(context.Background(), first.ETag)

	want := worldkeeper.WhitelistDocument{Data: changed, ETag: `"etag-2"`}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Fetch() = %+v, %v; want %+v, nil", got, err, want)
	}
}
