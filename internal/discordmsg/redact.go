package discordmsg

import (
	"errors"
	"fmt"
	"net/url"

	"github.com/disgoorg/disgo/rest"
)

// redactRESTError は、URL（interaction token を含む）・レスポンス本文・送った本文をエラー文から除く。
// Discord のステータス・コード・文言は残す。operation は失敗した操作の名前である。
func redactRESTError(err error, operation string) error {
	var restErr *rest.Error
	if errors.As(err, &restErr) && restErr.Response != nil {
		return fmt.Errorf("discord rejected the %s: status %d, code %d: %s", operation, restErr.Response.StatusCode, restErr.Code, restErr.Message)
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return fmt.Errorf("discord %s request failed: %w", operation, urlErr.Err)
	}
	return fmt.Errorf("discord %s failed", operation)
}
