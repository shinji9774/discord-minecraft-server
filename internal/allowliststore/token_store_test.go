package allowliststore_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/allowliststore"
	"discord-minecraft-server/internal/s3state"
)

const tokenValue = "secret-token-value-0123456789abcdefghijklmnop"

func sampleToken() allowlist.JoinToken {
	return allowlist.NewJoinToken(tokenValue, discordUserID, registeredAt)
}

// 条件: トークンを作成してから探す
// 内容: 仕様に書いた JSON（値を含まない）で保存し、Find は引数の値を Token.Value に入れて返す
func TestTokenStoreCreate_ThenFind_ReturnsTokenWithValue(t *testing.T) {
	client, fake := newClient(t)
	store := allowliststore.NewTokenStore(client, bucket)
	ctx := context.Background()

	createErr := store.Create(ctx, sampleToken())
	found, findErr := store.Find(ctx, tokenValue)

	stored, _ := fake.Object(bucket, allowliststore.TokenKey(tokenValue))
	wantJSON := `{"discordUserId":"123456789012345678","expiresAt":"2026-12-03T12:10:00Z","used":false}`
	if createErr != nil || findErr != nil || string(stored) != wantJSON || !reflect.DeepEqual(found.Token, sampleToken()) {
		t.Errorf("Create() = %v, Find() = %+v, %v, stored %s; want nil, token %+v, nil, %s",
			createErr, found.Token, findErr, stored, sampleToken(), wantJSON)
	}
}

// 条件: トークンのオブジェクトが無い
// 内容: ErrTokenNotFound を返す
func TestTokenStoreFind_NoObject_ReturnsErrTokenNotFound(t *testing.T) {
	client, _ := newClient(t)
	store := allowliststore.NewTokenStore(client, bucket)

	_, err := store.Find(context.Background(), tokenValue)

	if !errors.Is(err, allowlist.ErrTokenNotFound) {
		t.Errorf("Find() error = %v; want ErrTokenNotFound", err)
	}
}

// 条件: 同じ TokenSnapshot で MarkUsed を 2 回呼ぶ
// 内容: 1 回目は成功し、2 回目は ErrTokenAlreadyUsed を返す。保存内容は used: true
func TestTokenStoreMarkUsed_SameSnapshotTwice_SecondReturnsAlreadyUsed(t *testing.T) {
	client, fake := newClient(t)
	store := allowliststore.NewTokenStore(client, bucket)
	ctx := context.Background()
	if err := store.Create(ctx, sampleToken()); err != nil {
		t.Fatal(err)
	}
	found, err := store.Find(ctx, tokenValue)
	if err != nil {
		t.Fatal(err)
	}

	first := store.MarkUsed(ctx, found)
	second := store.MarkUsed(ctx, found)

	stored, _ := fake.Object(bucket, allowliststore.TokenKey(tokenValue))
	wantJSON := `{"discordUserId":"123456789012345678","expiresAt":"2026-12-03T12:10:00Z","used":true}`
	if first != nil || !errors.Is(second, allowlist.ErrTokenAlreadyUsed) || string(stored) != wantJSON {
		t.Errorf("MarkUsed() = %v, %v, stored %s; want nil, ErrTokenAlreadyUsed, %s", first, second, stored, wantJSON)
	}
}

func newUnreachableClient(t *testing.T) *s3.Client {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	cfg := aws.Config{Region: "ap-northeast-1", Credentials: credentials.NewStaticCredentialsProvider("test", "test", "")}
	return s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(url)
		o.RetryMaxAttempts = 1
	}, s3state.ConfigureClient)
}

type transportErrorFacts struct {
	HasError         bool
	HidesToken       bool
	ShowsRedaction   bool
	IsOperationError bool
}

func factsOf(err error, token string) transportErrorFacts {
	var opErr *smithy.OperationError
	return transportErrorFacts{
		HasError:         err != nil,
		HidesToken:       err != nil && !strings.Contains(err.Error(), token),
		ShowsRedaction:   err != nil && strings.Contains(err.Error(), allowliststore.RedactedToken),
		IsOperationError: errors.As(err, &opErr),
	}
}

// 条件: S3 に接続できないエンドポイントへ向けて Create・Find・MarkUsed を呼ぶ
// 内容: 返るエラーの文字列にトークンの値が含まれず、伏せ字が入り、errors.As で元のエラーの型に届く
func TestTokenStore_TransportError_HidesTokenInError(t *testing.T) {
	store := allowliststore.NewTokenStore(newUnreachableClient(t), bucket)
	ctx := context.Background()
	cases := []struct {
		name string
		call func() error
	}{
		{"Create", func() error { return store.Create(ctx, sampleToken()) }},
		{"Find", func() error { _, err := store.Find(ctx, tokenValue); return err }},
		{"MarkUsed", func() error {
			return store.MarkUsed(ctx, allowlist.TokenSnapshot{Token: sampleToken(), ETag: `"etag"`})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()

			got := factsOf(err, tokenValue)
			want := transportErrorFacts{HasError: true, HidesToken: true, ShowsRedaction: true, IsOperationError: true}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s error = %v; facts %+v, want %+v", tc.name, err, got, want)
			}
		})
	}
}

// 条件: 空のトークンで Find を呼び、通信エラーになる
// 内容: エラー文は伏せ字で壊れず、伏せ字が入らない
func TestTokenStoreFind_EmptyToken_LeavesErrorMessageIntact(t *testing.T) {
	store := allowliststore.NewTokenStore(newUnreachableClient(t), bucket)

	_, err := store.Find(context.Background(), "")

	if err == nil || strings.Contains(err.Error(), allowliststore.RedactedToken) {
		t.Errorf("Find(\"\") error = %v; want non-nil error without the redaction mark", err)
	}
}
