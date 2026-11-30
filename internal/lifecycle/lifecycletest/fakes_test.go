package lifecycletest_test

import (
	"context"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
)

func startingState() lifecycle.State {
	return lifecycle.State{Status: lifecycle.StatusStarting, NotifyChannelID: "100", AcceptedAt: lifecycletest.Epoch}
}

type storeFacts struct {
	Err   string
	State *lifecycle.State
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// 条件: 状態が無いときに Load する
// 内容: 停止中の Snapshot（ETag なし）を返す
func TestStore_Empty_LoadsStoppedSnapshot(t *testing.T) {
	store := lifecycletest.NewStore()

	got, err := store.Load(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if want := lifecycle.StoppedSnapshot(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: 状態があるときに Create する
// 内容: ErrStateConflict を返し、状態は変わらない
func TestStore_CreateWhenExists_Conflicts(t *testing.T) {
	store := lifecycletest.NewStore()
	existing := startingState()
	store.Seed(existing)

	_, err := store.Create(context.Background(), lifecycle.State{Status: lifecycle.StatusStarting, NotifyChannelID: "200"})

	got := storeFacts{Err: errText(err), State: store.State()}
	want := storeFacts{Err: lifecycle.ErrStateConflict.Error(), State: &existing}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: 読んだあとに他者が書き換えた Snapshot で Replace・Delete する
// 内容: どちらも ErrStateConflict を返し、他者の書き込みが残る
func TestStore_StaleSnapshot_ReplaceAndDeleteConflict(t *testing.T) {
	ctx := context.Background()
	store := lifecycletest.NewStore()
	stale := store.Seed(startingState())
	newer := startingState()
	newer.TaskARN = lifecycletest.TaskARN(1)
	if _, err := store.Replace(ctx, stale, newer); err != nil {
		t.Fatal(err)
	}

	_, replaceErr := store.Replace(ctx, stale, startingState())
	deleteErr := store.Delete(ctx, stale)

	got := []storeFacts{{Err: errText(replaceErr)}, {Err: errText(deleteErr), State: store.State()}}
	want := []storeFacts{{Err: lifecycle.ErrStateConflict.Error()}, {Err: lifecycle.ErrStateConflict.Error(), State: &newer}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: FailReplace(ErrStateConflict) のあとに Replace を 2 回呼ぶ
// 内容: 1 回目は ErrStateConflict を返して状態を変えず、2 回目は通常どおり成功する
func TestStore_FailReplace_FailsOnceThenSucceeds(t *testing.T) {
	ctx := context.Background()
	store := lifecycletest.NewStore()
	seeded := startingState()
	snapshot := store.Seed(seeded)
	next := startingState()
	next.TaskARN = lifecycletest.TaskARN(1)
	store.FailReplace(lifecycle.ErrStateConflict)

	_, firstErr := store.Replace(ctx, snapshot, next)
	afterFirst := store.State()
	_, secondErr := store.Replace(ctx, snapshot, next)

	got := []storeFacts{{Err: errText(firstErr), State: afterFirst}, {Err: errText(secondErr), State: store.State()}}
	want := []storeFacts{{Err: lifecycle.ErrStateConflict.Error(), State: &seeded}, {State: &next}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
