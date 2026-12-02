package whitelist

import "regexp"

const MaxUpdateAttempts = 3 // 条件付き書き込みの競合で読み直す回数の上限

var accountNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`) // Minecraft のアカウント名に使える文字と長さ
