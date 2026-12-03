package allowlist_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowlist/allowlisttest"
)

func addConcurrentUser(user string) func(allowlist.Permits) allowlist.Permits {
	return func(current allowlist.Permits) allowlist.Permits {
		return current.With(permitFor(user, "198.51.100.1", now))
	}
}

func addUser(user string) func(allowlist.Permits) (allowlist.Permits, bool, error) {
	return func(current allowlist.Permits) (allowlist.Permits, bool, error) {
		return current.With(permitFor(user, "203.0.113.7", now)), true, nil
	}
}

// 条件: 保存の直前に別の書き手が 2 回続けて記録を変える。
// 内容: 3 回目の試行で保存され、別の書き手の変更も残る。
func TestUpdatePermits_ConflictTwice_SavesOnThirdAttempt(t *testing.T) {
	store := allowlisttest.NewPermitStore()
	store.ConcurrentChangeBeforeSave(addConcurrentUser("other1"), addConcurrentUser("other2"))

	_, err := allowlist.UpdatePermits(context.Background(), store, addUser("u1"))

	type facts struct {
		Err     error
		Permits allowlist.Permits
	}
	got := facts{err, store.Permits()}
	want := facts{nil, allowlist.Permits{
		permitFor("other1", "198.51.100.1", now),
		permitFor("other2", "198.51.100.1", now),
		permitFor("u1", "203.0.113.7", now),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 条件: 保存の直前に別の書き手が 3 回続けて記録を変える。
// 内容: ErrConflict を返し、自分の変更は保存されない。
func TestUpdatePermits_ConflictThreeTimes_ReturnsErrConflict(t *testing.T) {
	store := allowlisttest.NewPermitStore()
	store.ConcurrentChangeBeforeSave(addConcurrentUser("o1"), addConcurrentUser("o2"), addConcurrentUser("o3"))

	_, err := allowlist.UpdatePermits(context.Background(), store, addUser("u1"))

	if !errors.Is(err, allowlist.ErrConflict) {
		t.Errorf("err = %v, want ErrConflict", err)
	}
	if _, saved := store.Permits().Find("u1"); saved {
		t.Errorf("u1 was saved despite conflicts")
	}
}
