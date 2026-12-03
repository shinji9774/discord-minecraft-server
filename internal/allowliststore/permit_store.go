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

// PermitsKey は接続許可の一覧のキーである。
const PermitsKey = "allowlist/permits.json"

type PermitStore struct {
	client *s3.Client
	bucket string
}

var _ allowlist.PermitStore = (*PermitStore)(nil)

func NewPermitStore(client *s3.Client, bucket string) *PermitStore {
	return &PermitStore{client: client, bucket: bucket}
}

// Load は一覧を読む。無ければ空の一覧と ETag "" を返す。JSON が壊れていればエラーを返す。
func (s *PermitStore) Load(ctx context.Context) (allowlist.PermitSnapshot, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(PermitsKey)})
	if hasCode(err, codeNoSuchKey) {
		return allowlist.PermitSnapshot{Permits: allowlist.Permits{}}, nil
	}
	if err != nil {
		return allowlist.PermitSnapshot{}, fmt.Errorf(errorMessageGetPermits, err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return allowlist.PermitSnapshot{}, fmt.Errorf(errorMessageReadPermits, err)
	}
	permits := allowlist.Permits{}
	if err := json.Unmarshal(data, &permits); err != nil {
		return allowlist.PermitSnapshot{}, fmt.Errorf(errorMessageDecodePermits, err)
	}
	return allowlist.PermitSnapshot{Permits: permits, ETag: aws.ToString(out.ETag)}, nil
}

// Save は prevETag の版に対してだけ書く。prevETag が "" なら、一覧が無いときだけ書く。
func (s *PermitStore) Save(ctx context.Context, permits allowlist.Permits, prevETag string) error {
	if permits == nil {
		permits = allowlist.Permits{}
	}
	data, err := json.Marshal(permits)
	if err != nil {
		return fmt.Errorf(errorMessagePutPermits, err)
	}
	in := &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(PermitsKey),
		Body:        bytes.NewReader(data),
		ContentType: aws.String(contentTypeJSON),
	}
	if prevETag == "" {
		in.IfNoneMatch = aws.String(ifNoneMatchAny)
	} else {
		in.IfMatch = aws.String(prevETag)
	}
	_, err = s.client.PutObject(ctx, in)
	if s3state.IsConflict(err) {
		return allowlist.ErrConflict
	}
	if err != nil {
		return fmt.Errorf(errorMessagePutPermits, err)
	}
	return nil
}
