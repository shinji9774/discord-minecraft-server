package whiteliststore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"discord-minecraft-server/internal/worldkeeper"
)

// emptyWhitelist は正本が無いときに返す内容（導入直後は空の一覧と同じに扱う）。
const emptyWhitelist = "[]"

type Source struct {
	client *s3.Client
	bucket string
}

var _ worldkeeper.WhitelistSource = (*Source)(nil)

func NewSource(client *s3.Client, bucket string) *Source {
	return &Source{client: client, bucket: bucket}
}

// Fetch は正本を読む。ifNoneMatch が空でなく同じ版なら NotModified を返す。
func (s *Source) Fetch(ctx context.Context, ifNoneMatch string) (worldkeeper.WhitelistDocument, error) {
	in := &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(ObjectKey)}
	if ifNoneMatch != "" {
		in.IfNoneMatch = aws.String(ifNoneMatch)
	}
	out, err := s.client.GetObject(ctx, in)
	if isNotModified(err) {
		return worldkeeper.WhitelistDocument{NotModified: true}, nil
	}
	if hasCode(err, codeNoSuchKey) {
		return worldkeeper.WhitelistDocument{Data: []byte(emptyWhitelist)}, nil
	}
	if err != nil {
		return worldkeeper.WhitelistDocument{}, fmt.Errorf("get whitelist: %w", err)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(out.Body)
	if err != nil {
		return worldkeeper.WhitelistDocument{}, fmt.Errorf("read whitelist: %w", err)
	}
	return worldkeeper.WhitelistDocument{Data: data, ETag: aws.ToString(out.ETag)}, nil
}

func isNotModified(err error) bool {
	var respErr *awshttp.ResponseError
	return errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusNotModified
}
