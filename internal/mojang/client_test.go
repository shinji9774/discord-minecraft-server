package mojang_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"discord-minecraft-server/internal/mojang"
	"discord-minecraft-server/internal/whitelist"
	"discord-minecraft-server/test/mojangfake"
)

const unansweredDeadline = 50 * time.Millisecond

// 上限（64 KiB）を十分に超える名前の長さ。
const oversizedNameLength = 1 << 20

func newClient(t *testing.T, handler http.Handler) *mojang.ProfileClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return mojang.NewProfileClient(srv.URL, srv.Client())
}

func TestLookup_RegisteredName_ReturnsHyphenatedUUIDAndOfficialName(t *testing.T) {
	// 条件: 大文字小文字の違う表記で Steve が登録されている。
	// 期待: ハイフン付きの UUID と、登録された正式表記の名前が返る。
	fake := mojangfake.New()
	fake.Register("Steve", "0123456789abcdef0123456789abcdef")
	client := newClient(t, fake)

	got, err := client.Lookup(context.Background(), "steve")

	want := whitelist.Profile{UUID: "01234567-89ab-cdef-0123-456789abcdef", Name: "Steve"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Lookup = (%+v, %v), want (%+v, nil)", got, err, want)
	}
}

func TestLookup_UnknownName_ReturnsProfileNotFound(t *testing.T) {
	// 条件: 何も登録されていない。
	// 期待: ErrProfileNotFound になる。
	client := newClient(t, mojangfake.New())

	_, err := client.Lookup(context.Background(), "Nobody")

	if !errors.Is(err, whitelist.ErrProfileNotFound) {
		t.Errorf("err = %v, want ErrProfileNotFound", err)
	}
}

func TestLookup_ErrorStatus_ReturnsOtherErrorWithStatus(t *testing.T) {
	// 条件: Mojang が 500 または 429 を返す。
	// 期待: ErrProfileNotFound ではないエラーになり、文字列に状態コードを含む。
	for _, status := range []int{http.StatusInternalServerError, http.StatusTooManyRequests} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			fake := mojangfake.New()
			fake.FailWith(status)
			client := newClient(t, fake)

			_, err := client.Lookup(context.Background(), "Steve")

			if err == nil || errors.Is(err, whitelist.ErrProfileNotFound) || !strings.Contains(err.Error(), fmt.Sprint(status)) {
				t.Errorf("err = %v, want non-NotFound error containing %d", err, status)
			}
		})
	}
}

func TestLookup_ServerNeverAnswers_ReturnsOtherErrorAtDeadline(t *testing.T) {
	// 条件: サーバが応答せず、ctx の期限が先に切れる。
	// 期待: ErrProfileNotFound ではないエラーになる。
	client := newClient(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	ctx, cancel := context.WithTimeout(context.Background(), unansweredDeadline)
	defer cancel()

	_, err := client.Lookup(ctx, "Steve")

	if err == nil || errors.Is(err, whitelist.ErrProfileNotFound) {
		t.Errorf("err = %v, want non-NotFound error", err)
	}
}

func TestLookup_ReservedCharacters_EscapesPath(t *testing.T) {
	// 条件: 名前に / と空白を含む。
	// 期待: パスの 1 区間としてエスケープされて送られる。
	fake := mojangfake.New()
	client := newClient(t, fake)

	_, _ = client.Lookup(context.Background(), "a/b c")

	want := []string{"/minecraft/profile/lookup/name/a%2Fb%20c"}
	if got := fake.Paths(); !reflect.DeepEqual(got, want) {
		t.Errorf("Paths = %v, want %v", got, want)
	}
}

func TestLookup_MalformedID_ReturnsOtherError(t *testing.T) {
	// 条件: 200 だが id が 32 桁の 16 進ではない。
	// 期待: 存在しない扱いにせず、ErrProfileNotFound ではないエラーになる。
	fake := mojangfake.New()
	fake.Register("Steve", "xyz")
	client := newClient(t, fake)

	_, err := client.Lookup(context.Background(), "Steve")

	if err == nil || errors.Is(err, whitelist.ErrProfileNotFound) {
		t.Errorf("err = %v, want non-NotFound error", err)
	}
}

func TestLookup_OversizedBody_ReturnsOtherError(t *testing.T) {
	// 条件: 200 だが本文が上限を超えて続く（上限内では JSON が閉じない）。
	// 期待: 上限で打ち切られて JSON のデコードに失敗し、ErrProfileNotFound ではないエラーになる。
	oversized := `{"id":"0123456789abcdef0123456789abcdef","name":"` + strings.Repeat("a", oversizedNameLength) + `"}`
	client := newClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(oversized))
	}))

	_, err := client.Lookup(context.Background(), "Steve")

	if err == nil || errors.Is(err, whitelist.ErrProfileNotFound) {
		t.Errorf("err = %v, want non-NotFound error", err)
	}
}

func TestLookup_BaseURLWithTrailingSlash_QueriesWithoutDoubleSlash(t *testing.T) {
	// 条件: baseURL の末尾にスラッシュがあり、Steve が登録されている。
	// 期待: パスが // にならず照会が成功し、Profile と送られたパスが得られる。
	type result struct {
		Profile whitelist.Profile
		Paths   []string
	}
	fake := mojangfake.New()
	fake.Register("Steve", "0123456789abcdef0123456789abcdef")
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	client := mojang.NewProfileClient(srv.URL+"/", srv.Client())

	profile, _ := client.Lookup(context.Background(), "Steve")

	got := result{Profile: profile, Paths: fake.Paths()}
	want := result{
		Profile: whitelist.Profile{UUID: "01234567-89ab-cdef-0123-456789abcdef", Name: "Steve"},
		Paths:   []string{"/minecraft/profile/lookup/name/Steve"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
