// Package allowliststore は接続許可とリンクのトークン（S3 のオブジェクト）の読み書きを実装する。
package allowliststore

import (
	"errors"

	"github.com/aws/smithy-go"
)

const (
	contentTypeJSON = "application/json"
	ifNoneMatchAny  = "*"
	codeNoSuchKey   = "NoSuchKey"
)

func hasCode(err error, code string) bool {
	var apiErr smithy.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorCode() == code
}

// redactedToken は、エラー文の中でトークンの値の代わりに出す伏せ字である。
const redactedToken = "[redacted-token]"
