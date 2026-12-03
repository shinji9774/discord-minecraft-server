package whitelist

import (
	"context"
	"fmt"

	"discord-minecraft-server/internal/lifecycle"
)

// ListAccounts は正本のアカウントを、紐づく Discord ユーザーとともに追加した順に返す。
type ListAccounts struct{ d Deps }

func NewListAccounts(d Deps) *ListAccounts { return &ListAccounts{d: d} }

func (u *ListAccounts) Execute(ctx context.Context) (lifecycle.Reply, error) {
	snapshot, err := u.d.Store.Load(ctx)
	if err != nil {
		return lifecycle.Reply{}, fmt.Errorf("load whitelist: %w", err)
	}
	if len(snapshot.List) == 0 {
		return lifecycle.Reply{Text: MsgListEmpty}, nil
	}
	return lifecycle.Reply{Text: MsgList(snapshot.List)}, nil
}
