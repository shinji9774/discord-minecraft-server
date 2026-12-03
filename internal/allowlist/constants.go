package allowlist

import "time"

const (
	PermitLifetime    = 90 * 24 * time.Hour // 接続許可の有効期間
	MaxPermits        = 60                  // 記録できる接続許可の上限（Security Group のルール数の上限に備える）
	TokenLifetime     = 10 * time.Minute    // 登録リンクの有効期間
	MaxUpdateAttempts = 3                   // 条件付き書き込みの競合で読み直す回数の上限
)

const (
	tokenBytes   = 32 // crypto/rand から取るバイト数
	tokenLength  = 43 // tokenBytes を RawURLEncoding（パディングなし）にした文字数
	hostPrefixV4 = 32 // 1 つの IP だけを表すプレフィックス長
)

// ログの stage に付ける、失敗した段階の名前。
const (
	stageToken    = "token"
	stagePermits  = "permits"
	stageFirewall = "firewall"
)
