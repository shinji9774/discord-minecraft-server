package whitelist

import (
	"context"
	"fmt"

	"discord-minecraft-server/internal/lifecycle"
)

// ListAccounts は正本の名前を、追加した順に返す。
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
	names := make([]string, 0, len(snapshot.List))
	for _, e := range snapshot.List {
		names = append(names, e.Name)
	}
	return lifecycle.Reply{Text: MsgList(names)}, nil
}
