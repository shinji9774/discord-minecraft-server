package allowliststore

import "strings"

// redactedError は Error() の文字列からトークンの値を伏せる。
// オブジェクトキーにトークンの値が入るため、SDK のエラーは URL 経由で値を含みうる。
// Unwrap で元のエラーを返すので、errors.Is と errors.As は効く。
type redactedError struct {
	err   error
	token string
}

func redactToken(err error, token string) error {
	return &redactedError{err: err, token: token}
}

func (e *redactedError) Error() string {
	if e.token == "" {
		return e.err.Error()
	}
	return strings.ReplaceAll(e.err.Error(), e.token, redactedToken)
}

func (e *redactedError) Unwrap() error { return e.err }
