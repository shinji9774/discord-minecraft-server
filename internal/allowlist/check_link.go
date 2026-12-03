package allowlist

import (
	"context"
	"errors"
	"fmt"
)

// CheckLink は登録ページを開く前に、リンクがまだ使えるかを確かめる。トークンは使用済みにしない。
type CheckLink struct {
	d Deps
}

func NewCheckLink(d Deps) *CheckLink {
	return &CheckLink{d: d}
}

func (u *CheckLink) Execute(ctx context.Context, token string) (bool, error) {
	_, usable, err := findUsableToken(ctx, u.d, token)
	return usable, err
}

// findUsableToken は、形が整い、記録があり、期限内で未使用のトークンだけ usable=true で返す。
// 形が崩れた値では保存先を引かない。
func findUsableToken(ctx context.Context, d Deps, value string) (found TokenSnapshot, usable bool, err error) {
	if !IsWellFormedToken(value) {
		return TokenSnapshot{}, false, nil
	}
	found, err = d.Tokens.Find(ctx, value)
	if errors.Is(err, ErrTokenNotFound) {
		return TokenSnapshot{}, false, nil
	}
	if err != nil {
		return TokenSnapshot{}, false, fmt.Errorf("find join token: %w", err)
	}
	return found, found.Token.UsableAt(d.Clock.Now()), nil
}
