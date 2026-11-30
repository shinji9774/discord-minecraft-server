// Package s3state は lifecycle.StateStore を S3 の単一オブジェクトと条件付き書き込みで実装する。
package s3state

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"discord-minecraft-server/internal/lifecycle"
)

// StateKey は状態オブジェクトのキーである（配備 1 つにつき 1 つ）。
const StateKey = "server/state.json"

const (
	contentTypeJSON = "application/json"
	ifNoneMatchAny  = "*"

	codeNoSuchKey                  = "NoSuchKey"
	codePreconditionFailed         = "PreconditionFailed"
	codeConditionalRequestConflict = "ConditionalRequestConflict"
)

// ConfigureClient は s3.NewFromConfig の optFn。チェックサムを必要時だけにし、
// エンドポイントが差し替えられている（o.BaseEndpoint != nil）ときは path-style にする。
// 差し替え先（テストの fake）は仮想ホスト形式の名前を解決できないため。
func ConfigureClient(o *s3.Options) {
	o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
	o.UsePathStyle = o.BaseEndpoint != nil
}

type Store struct {
	client *s3.Client
	bucket string
}

var _ lifecycle.StateStore = (*Store)(nil)

func New(client *s3.Client, bucket string) *Store {
	return &Store{client: client, bucket: bucket}
}

func (s *Store) Load(ctx context.Context) (lifecycle.Snapshot, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(StateKey)})
	if hasCode(err, codeNoSuchKey) {
		return lifecycle.StoppedSnapshot(), nil
	}
	if err != nil {
		return lifecycle.Snapshot{}, fmt.Errorf("get state: %w", err)
	}
	defer out.Body.Close()
	var state lifecycle.State
	if err := json.NewDecoder(out.Body).Decode(&state); err != nil {
		return lifecycle.Snapshot{}, fmt.Errorf("decode state: %w", err)
	}
	return lifecycle.Snapshot{State: state, ETag: aws.ToString(out.ETag)}, nil
}

func (s *Store) Create(ctx context.Context, next lifecycle.State) (lifecycle.Snapshot, error) {
	return s.put(ctx, next, func(in *s3.PutObjectInput) { in.IfNoneMatch = aws.String(ifNoneMatchAny) })
}

func (s *Store) Replace(ctx context.Context, prev lifecycle.Snapshot, next lifecycle.State) (lifecycle.Snapshot, error) {
	return s.put(ctx, next, func(in *s3.PutObjectInput) { in.IfMatch = aws.String(prev.ETag) })
}

func (s *Store) Delete(ctx context.Context, prev lifecycle.Snapshot) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket:  aws.String(s.bucket),
		Key:     aws.String(StateKey),
		IfMatch: aws.String(prev.ETag),
	})
	if isConflict(err) {
		return lifecycle.ErrStateConflict
	}
	if err != nil {
		return fmt.Errorf("delete state: %w", err)
	}
	return nil
}

// put は condition で条件を付けて状態を書く。
func (s *Store) put(ctx context.Context, next lifecycle.State, condition func(*s3.PutObjectInput)) (lifecycle.Snapshot, error) {
	body, err := json.Marshal(next)
	if err != nil {
		return lifecycle.Snapshot{}, fmt.Errorf("encode state: %w", err)
	}
	in := &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(StateKey),
		Body:        bytes.NewReader(body),
		ContentType: aws.String(contentTypeJSON),
	}
	condition(in)
	out, err := s.client.PutObject(ctx, in)
	if isConflict(err) {
		return lifecycle.Snapshot{}, lifecycle.ErrStateConflict
	}
	if err != nil {
		return lifecycle.Snapshot{}, fmt.Errorf("put state: %w", err)
	}
	return lifecycle.Snapshot{State: next, ETag: aws.ToString(out.ETag)}, nil
}

// isConflict は、条件が満たされなかった（他者が先に書いた・消した）ことを表すエラーかを返す。
func isConflict(err error) bool {
	return hasCode(err, codePreconditionFailed) || hasCode(err, codeConditionalRequestConflict) || hasCode(err, codeNoSuchKey)
}

func hasCode(err error, code string) bool {
	var apiErr smithy.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorCode() == code
}
