package s3state_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/test/s3fake"
)

const bucket = "state-bucket"

var acceptedAt = time.Date(2026, time.November, 30, 12, 0, 0, 0, time.UTC)

func newStore(t *testing.T) (*s3state.Store, *s3fake.Server) {
	t.Helper()
	fake := s3fake.New()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cfg := aws.Config{Region: "ap-northeast-1", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) { o.BaseEndpoint = aws.String(srv.URL) }, s3state.ConfigureClient)
	return s3state.New(client, bucket), fake
}

func startingState() lifecycle.State {
	return lifecycle.State{Status: lifecycle.StatusStarting, NotifyChannelID: "100", AcceptedAt: acceptedAt}
}

// 条件: 状態オブジェクトが無い
// 内容: 停止中の Snapshot を返す（NoSuchKey をエラーにしない）
func TestLoad_NoObject_ReturnsStopped(t *testing.T) {
	store, _ := newStore(t)

	got, err := store.Load(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if want := lifecycle.StoppedSnapshot(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

type createFacts struct {
	Loaded   lifecycle.State
	SameETag bool
	Keys     []string
}

// 条件: 状態オブジェクトが無いときに Create する
// 内容: server/state.json に保存され、読み直すと同じ状態と同じ ETag が得られる
func TestCreate_NoObject_StoresStateUnderStateKey(t *testing.T) {
	ctx := context.Background()
	store, fake := newStore(t)

	created, err := store.Create(ctx, startingState())

	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := createFacts{Loaded: loaded.State, SameETag: loaded.ETag != "" && loaded.ETag == created.ETag, Keys: fake.Keys(bucket)}
	want := createFacts{Loaded: startingState(), SameETag: true, Keys: []string{s3state.StateKey}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: 状態オブジェクトが既にあるときに Create する
// 内容: ErrStateConflict を返す
func TestCreate_ObjectExists_Conflicts(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	if _, err := store.Create(ctx, startingState()); err != nil {
		t.Fatal(err)
	}

	_, err := store.Create(ctx, startingState())

	if !errors.Is(err, lifecycle.ErrStateConflict) {
		t.Errorf("err = %v, want ErrStateConflict", err)
	}
}

type staleFacts struct {
	ReplaceConflict bool
	DeleteConflict  bool
	Remaining       lifecycle.State
}

// 条件: 読んだあとに他者が書き換えた Snapshot で Replace・Delete する
// 内容: どちらも ErrStateConflict を返し、他者の書き込みが残る
func TestReplaceAndDelete_StaleSnapshot_Conflict(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	stale, err := store.Create(ctx, startingState())
	if err != nil {
		t.Fatal(err)
	}
	newer := startingState()
	newer.TaskARN = "arn:aws:ecs:ap-northeast-1:000000000000:task/minecraft/1"
	if _, err := store.Replace(ctx, stale, newer); err != nil {
		t.Fatal(err)
	}

	_, replaceErr := store.Replace(ctx, stale, startingState())
	deleteErr := store.Delete(ctx, stale)

	remaining, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := staleFacts{
		ReplaceConflict: errors.Is(replaceErr, lifecycle.ErrStateConflict),
		DeleteConflict:  errors.Is(deleteErr, lifecycle.ErrStateConflict),
		Remaining:       remaining.State,
	}
	want := staleFacts{ReplaceConflict: true, DeleteConflict: true, Remaining: newer}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: 最新の Snapshot で Delete する
// 内容: 状態オブジェクトが消え、以後の Load は停止中を返す
func TestDelete_CurrentSnapshot_RemovesState(t *testing.T) {
	ctx := context.Background()
	store, _ := newStore(t)
	current, err := store.Create(ctx, startingState())
	if err != nil {
		t.Fatal(err)
	}

	err = store.Delete(ctx, current)

	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := lifecycle.StoppedSnapshot(); !reflect.DeepEqual(loaded, want) {
		t.Errorf("after delete got %+v, want %+v", loaded, want)
	}
}
