// Package whiteliststore はホワイトリストの正本（S3 の単一オブジェクト）の読み書きを実装する。
package whiteliststore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"discord-minecraft-server/internal/s3state"
	"discord-minecraft-server/internal/whitelist"
)

// ObjectKey は正本のキーである。
const ObjectKey = "whitelist/whitelist.json"

const (
	contentTypeJSON = "application/json"
	ifNoneMatchAny  = "*"
	codeNoSuchKey   = "NoSuchKey"
)

type Store struct {
	client *s3.Client
	bucket string
}

var _ whitelist.Store = (*Store)(nil)

func NewStore(client *s3.Client, bucket string) *Store {
	return &Store{client: client, bucket: bucket}
}

// Load は正本を読む。無ければ空の List と ETag "" を返す。JSON が壊れていればエラーを返す。
func (s *Store) Load(ctx context.Context) (whitelist.Snapshot, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(ObjectKey)})
	if hasCode(err, codeNoSuchKey) {
		return whitelist.Snapshot{List: whitelist.List{}}, nil
	}
	if err != nil {
		return whitelist.Snapshot{}, fmt.Errorf("get whitelist: %w", err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return whitelist.Snapshot{}, fmt.Errorf("read whitelist: %w", err)
	}
	list, err := whitelist.Decode(data)
	if err != nil {
		return whitelist.Snapshot{}, err
	}
	return whitelist.Snapshot{List: list, ETag: aws.ToString(out.ETag)}, nil
}

// Save は prevETag の版に対してだけ書く。prevETag が "" なら、正本が無いときだけ書く。
func (s *Store) Save(ctx context.Context, list whitelist.List, prevETag string) error {
	in := &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(ObjectKey),
		Body:        bytes.NewReader(list.Encode()),
		ContentType: aws.String(contentTypeJSON),
	}
	if prevETag == "" {
		in.IfNoneMatch = aws.String(ifNoneMatchAny)
	} else {
		in.IfMatch = aws.String(prevETag)
	}
	_, err := s.client.PutObject(ctx, in)
	if s3state.IsConflict(err) {
		return whitelist.ErrConflict
	}
	if err != nil {
		return fmt.Errorf("put whitelist: %w", err)
	}
	return nil
}

func hasCode(err error, code string) bool {
	var apiErr smithy.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorCode() == code
}
