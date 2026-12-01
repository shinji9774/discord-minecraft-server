package worldstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"discord-minecraft-server/internal/worldrecord"
)

const (
	contentTypeJSON = "application/json"
	codeNoSuchKey   = "NoSuchKey"
)

// RunRecordStore は稼働記録を S3 の単一オブジェクトとして読み書きする。
type RunRecordStore struct {
	client *s3.Client
	bucket string
}

func NewRunRecordStore(client *s3.Client, bucket string) *RunRecordStore {
	return &RunRecordStore{client: client, bucket: bucket}
}

// Put は条件を付けずに稼働記録を書く。
func (s *RunRecordStore) Put(ctx context.Context, rec worldrecord.Record) error {
	body, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode run record: %w", err)
	}
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(s.bucket),
		Key:         aws.String(RunRecordKey),
		Body:        bytes.NewReader(body),
		ContentType: aws.String(contentTypeJSON),
	})
	if err != nil {
		return fmt.Errorf("put run record: %w", err)
	}
	return nil
}

// Find は taskARN の稼働記録を返す。記録が無い、または別のタスクの記録なら found=false を返す。
func (s *RunRecordStore) Find(ctx context.Context, taskARN string) (worldrecord.Record, bool, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(RunRecordKey)})
	if hasCode(err, codeNoSuchKey) {
		return worldrecord.Record{}, false, nil
	}
	if err != nil {
		return worldrecord.Record{}, false, fmt.Errorf("get run record: %w", err)
	}
	defer out.Body.Close()
	var rec worldrecord.Record
	if err := json.NewDecoder(out.Body).Decode(&rec); err != nil {
		return worldrecord.Record{}, false, fmt.Errorf("decode run record: %w", err)
	}
	if rec.TaskARN != taskARN {
		return worldrecord.Record{}, false, nil
	}
	return rec, true, nil
}

func hasCode(err error, code string) bool {
	var apiErr smithy.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorCode() == code
}
