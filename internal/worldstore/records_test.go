package worldstore_test

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/worldrecord"
	"discord-minecraft-server/internal/worldstore"
	"discord-minecraft-server/test/s3fake"
)

const (
	bucket       = "state-bucket"
	firstTaskARN = "arn:aws:ecs:ap-northeast-1:000000000000:task/c/1"
	nextTaskARN  = "arn:aws:ecs:ap-northeast-1:000000000000:task/c/2"
)

func newRunRecordStore(t *testing.T) *worldstore.RunRecordStore {
	t.Helper()
	srv := httptest.NewServer(s3fake.New())
	t.Cleanup(srv.Close)
	cfg := aws.Config{Region: "ap-northeast-1", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) { o.BaseEndpoint = aws.String(srv.URL) }, s3state.ConfigureClient)
	return worldstore.NewRunRecordStore(client, bucket)
}

func savedRecord() worldrecord.Record {
	savedAt := time.Date(2026, time.December, 1, 3, 0, 0, 0, time.UTC)
	return worldrecord.Record{
		TaskARN:      firstTaskARN,
		Outcome:      worldrecord.OutcomeSaved,
		EndedBy:      worldrecord.EndedByIdle,
		WorldSavedAt: &savedAt,
	}
}

type findResult struct {
	Record worldrecord.Record
	Found  bool
}

// 条件: 同じタスクの稼働記録を Put してから Find する
// 内容: Put した Record がそのまま found=true で返る
func TestRunRecordStore_PutThenFindSameTask_ReturnsRecord(t *testing.T) {
	ctx := context.Background()
	store := newRunRecordStore(t)
	if err := store.Put(ctx, savedRecord()); err != nil {
		t.Fatal(err)
	}

	rec, found, err := store.Find(ctx, firstTaskARN)

	if err != nil {
		t.Fatal(err)
	}
	got := findResult{Record: rec, Found: found}
	want := findResult{Record: savedRecord(), Found: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: 前のタスクの稼働記録があるときに、次のタスクの ARN で Find する
// 内容: found=false を返し、エラーにしない
func TestRunRecordStore_RecordOfPreviousTask_NotFound(t *testing.T) {
	ctx := context.Background()
	store := newRunRecordStore(t)
	if err := store.Put(ctx, savedRecord()); err != nil {
		t.Fatal(err)
	}

	rec, found, err := store.Find(ctx, nextTaskARN)

	if err != nil {
		t.Fatal(err)
	}
	got := findResult{Record: rec, Found: found}
	if want := (findResult{}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: 稼働記録のオブジェクトが無い
// 内容: found=false を返し、エラーにしない（NoSuchKey をエラーにしない）
func TestRunRecordStore_NoRecord_NotFound(t *testing.T) {
	store := newRunRecordStore(t)

	rec, found, err := store.Find(context.Background(), firstTaskARN)

	if err != nil {
		t.Fatal(err)
	}
	got := findResult{Record: rec, Found: found}
	if want := (findResult{}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
