package allowlist

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"regexp"
	"time"
)

var wellFormedTokenPattern = regexp.MustCompile(fmt.Sprintf(`^[A-Za-z0-9_-]{%d}$`, tokenLength)) // tokenLength 文字の URL 安全 Base64

// JoinToken は登録ページへのリンクに埋め込む使い切りのトークンである。Value は保存する記録に含めない。
type JoinToken struct {
	Value         string    `json:"-"`
	DiscordUserID string    `json:"discordUserId"`
	ExpiresAt     time.Time `json:"expiresAt"`
	Used          bool      `json:"used"`
}

func NewJoinToken(value, discordUserID string, now time.Time) JoinToken {
	return JoinToken{Value: value, DiscordUserID: discordUserID, ExpiresAt: now.Add(TokenLifetime)}
}

func (t JoinToken) UsableAt(now time.Time) bool {
	return !t.Used && now.Before(t.ExpiresAt)
}

// IsWellFormedToken は、保存先のキーに使う前に値の形を確かめる。
func IsWellFormedToken(value string) bool {
	return wellFormedTokenPattern.MatchString(value)
}

// CryptoTokenSource は crypto/rand で推測できないトークンを作る。
type CryptoTokenSource struct{}

func (CryptoTokenSource) NewToken() (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
