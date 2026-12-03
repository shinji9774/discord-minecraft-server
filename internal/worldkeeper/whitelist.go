package worldkeeper

import (
	"context"

	"discord-minecraft-server/internal/whitelist"
)

// WhitelistSync は正本のホワイトリストをサーバへ適用する。起動前に 1 回書き出し、稼働中は定期的に変化を反映する。
type WhitelistSync struct {
	deps        Deps
	appliedETag string
	applied     bool
}

func NewWhitelistSync(d Deps) *WhitelistSync {
	return &WhitelistSync{deps: d}
}

// ApplyInitial は起動前に正本を書き出す。reload は送らない。失敗してもサーバの起動は止めず、Loop がやり直す。
func (s *WhitelistSync) ApplyInitial(ctx context.Context) {
	s.sync(ctx, false)
}

// Poll は正本を 1 回確かめ、変わっていれば書き出して reload を送る。
func (s *WhitelistSync) Poll(ctx context.Context) {
	s.sync(ctx, true)
}

// Loop は ctx が終わるまで WhitelistPollInterval ごとに Poll を呼ぶ。
func (s *WhitelistSync) Loop(ctx context.Context) {
	for s.deps.WhitelistClock.Sleep(ctx, WhitelistPollInterval) == nil {
		s.Poll(ctx)
	}
}

// sync は 1 回分の手順。途中で失敗したら状態を変えず、次の回にやり直す。
func (s *WhitelistSync) sync(ctx context.Context, reload bool) {
	doc, err := s.fetch(ctx)
	if err != nil {
		s.logFailed(StepFetch, err)
		return
	}
	if doc.NotModified || (s.applied && doc.ETag == s.appliedETag) {
		return
	}
	list, err := whitelist.Decode(doc.Data)
	if err != nil {
		s.logFailed(StepDecode, err)
		return
	}
	if err := s.deps.WhitelistFile.Write(list.EncodeForServer()); err != nil {
		s.logFailed(StepWrite, err)
		return
	}
	if reload {
		if err := s.deps.Console.WhitelistReload(ctx); err != nil {
			s.logFailed(StepReload, err)
			return
		}
	}
	s.appliedETag, s.applied = doc.ETag, true
	s.deps.Logger.Info(EventWhitelistApplied, AttrETag, doc.ETag)
}

func (s *WhitelistSync) fetch(ctx context.Context) (WhitelistDocument, error) {
	ctx, cancel := context.WithTimeout(ctx, WhitelistFetchTimeout)
	defer cancel()
	ifNoneMatch := ""
	if s.applied {
		ifNoneMatch = s.appliedETag
	}
	return s.deps.Whitelist.Fetch(ctx, ifNoneMatch)
}

func (s *WhitelistSync) logFailed(step string, err error) {
	s.deps.Logger.Warn(EventWhitelistSyncFailed, attrStep, step, attrError, err)
}
