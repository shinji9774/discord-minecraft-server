package whitelist

import (
	"context"
	"errors"

	"discord-minecraft-server/internal/lifecycle"
)

// AddAccount は名前を Mojang で解決し、正本に加える。
type AddAccount struct{ d Deps }

func NewAddAccount(d Deps) *AddAccount { return &AddAccount{d: d} }

func (u *AddAccount) Execute(ctx context.Context, req Request) (lifecycle.Reply, error) {
	if req.DiscordUserID == "" {
		return lifecycle.Reply{Text: MsgDiscordUserRequired}, nil
	}
	if !accountNamePattern.MatchString(req.AccountName) {
		return lifecycle.Reply{Text: MsgAccountNotFound(req.AccountName)}, nil
	}
	profile, err := u.d.Profiles.Lookup(ctx, req.AccountName)
	if errors.Is(err, ErrProfileNotFound) {
		return lifecycle.Reply{Text: MsgAccountNotFound(req.AccountName)}, nil
	}
	if err != nil {
		u.d.Logger.Warn("failed to look up minecraft profile", "name", req.AccountName, "error", err.Error())
		return lifecycle.Reply{Text: MsgLookupUnavailable(req.AccountName)}, nil
	}

	var listed Entry
	_, changed, err := updateList(ctx, u.d.Store, func(l List) (List, bool) {
		var found bool
		if listed, found = l.FindByUUID(profile.UUID); found {
			return l, false
		}
		return l.Added(Entry{UUID: profile.UUID, Name: profile.Name, DiscordUserID: req.DiscordUserID}), true
	})
	if err != nil {
		return lifecycle.Reply{}, err
	}
	if !changed {
		return lifecycle.Reply{Text: MsgAlreadyListed(listed.Name)}, nil
	}
	return lifecycle.Reply{Text: MsgAccountAdded(profile.Name, req.DiscordUserID, reflectionNoteNow(ctx, u.d))}, nil
}
