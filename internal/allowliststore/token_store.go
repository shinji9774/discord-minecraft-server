package allowliststore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/s3state"
)

// TokensPrefix はトークンのキーの接頭辞である。
const TokensPrefix = "allowlist/tokens/"

// TokenKey は値に対応するトークンのキーである。
func TokenKey(value string) string {
	return TokensPrefix + value + ".json"
}

type TokenStore struct {
	client *s3.Client
	bucket string
}

var _ allowlist.TokenStore = (*TokenStore)(nil)

func NewTokenStore(client *s3.Client, bucket string) *TokenStore {
	return &TokenStore{client: client, bucket: bucket}
}

// Create は同じ値のトークンが無いときだけ作る。
func (s *TokenStore) Create(ctx context.Context, token allowlist.JoinToken) error {
	in, err := s.putInput(token)
	if err != nil {
		return err
	}
	in.IfNoneMatch = aws.String(ifNoneMatchAny)
	if _, err := s.client.PutObject(ctx, in); err != nil {
		return fmt.Errorf(errorMessagePutToken, redactToken(err, token.Value))
	}
	return nil
}

// Find は無ければ ErrTokenNotFound を返す。
func (s *TokenStore) Find(ctx context.Context, value string) (allowlist.TokenSnapshot, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(TokenKey(value))})
	if hasCode(err, codeNoSuchKey) {
		return allowlist.TokenSnapshot{}, allowlist.ErrTokenNotFound
	}
	if err != nil {
		return allowlist.TokenSnapshot{}, fmt.Errorf(errorMessageGetToken, redactToken(err, value))
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return allowlist.TokenSnapshot{}, fmt.Errorf(errorMessageReadToken, redactToken(err, value))
	}
	token := allowlist.JoinToken{}
	if err := json.Unmarshal(data, &token); err != nil {
		return allowlist.TokenSnapshot{}, fmt.Errorf(errorMessageDecodeToken, err)
	}
	token.Value = value
	return allowlist.TokenSnapshot{Token: token, ETag: aws.ToString(out.ETag)}, nil
}

// MarkUsed は found の版に対してだけ使用済みにする。先に使われていたら ErrTokenAlreadyUsed を返す。
func (s *TokenStore) MarkUsed(ctx context.Context, found allowlist.TokenSnapshot) error {
	used := found.Token
	used.Used = true
	in, err := s.putInput(used)
	if err != nil {
		return err
	}
	in.IfMatch = aws.String(found.ETag)
	_, err = s.client.PutObject(ctx, in)
	if s3state.IsConflict(err) {
		return allowlist.ErrTokenAlreadyUsed
	}
	if err != nil {
		return fmt.Errorf(errorMessagePutToken, redactToken(err, used.Value))
	}
	return nil
}

func (s *TokenStore) putInput(token allowlist.JoinToken) (*s3.PutObjectInput, error) {
	data, err := json.Marshal(token)
	if err != nil {
		return nil, fmt.Errorf(errorMessagePutToken, err)
	}
	return &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(TokenKey(token.Value)),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentTypeJSON),
	}, nil
}
