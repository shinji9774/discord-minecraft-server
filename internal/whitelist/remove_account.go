package whitelist

import (
	"context"

	"discord-minecraft-server/internal/lifecycle"
)

// RemoveAccount は名前で正本から除く。Mojang には問い合わせない。
type RemoveAccount struct{ d Deps }

func NewRemoveAccount(d Deps) *RemoveAccount { return &RemoveAccount{d: d} }

func (u *RemoveAccount) Execute(ctx context.Context, req Request) (lifecycle.Reply, error) {
	var removed Entry
	_, changed, err := updateList(ctx, u.d.Store, func(l List) (List, bool) {
		var found bool
		if removed, found = l.FindByName(req.AccountName); !found {
			return l, false
		}
		return l.Removed(removed.UUID), true
	})
	if err != nil {
		return lifecycle.Reply{}, err
	}
	if !changed {
		return lifecycle.Reply{Text: MsgNotListed(req.AccountName)}, nil
	}
	return lifecycle.Reply{Text: MsgAccountRemoved(removed.Name, reflectionNoteNow(ctx, u.d))}, nil
}
