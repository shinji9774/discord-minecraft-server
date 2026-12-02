// Package whitelisttest は whitelist のポートのインメモリ fake を提供する。
package whitelisttest

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"discord-minecraft-server/internal/whitelist"
)

// Store は条件付き書き込みを再現する whitelist.Store である。ETag は書き込みごとに "w<版>" になる。
type Store struct {
	mu      sync.Mutex
	list    whitelist.List
	version int // 0 は未保存
	pending []func(whitelist.List) whitelist.List
}

func NewStore() *Store {
	return &Store{}
}

// Seed は正本を直接置く（Arrange 用）。
func (s *Store) Seed(list whitelist.List) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.put(list)
}

// List は保存中の内容を返す。未保存なら空の List（Assert 用）。
func (s *Store) List() whitelist.List {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append(whitelist.List{}, s.list...)
}

// ConcurrentChangeBeforeSave は、以降の Save の直前に、別の書き手の変更を 1 回につき 1 つずつ適用して版を進める。
// 変更が適用された Save は ErrConflict になる。使い切ったら通常の Save に戻る。
func (s *Store) ConcurrentChangeBeforeSave(changes ...func(whitelist.List) whitelist.List) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, changes...)
}

func (s *Store) Load(context.Context) (whitelist.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return whitelist.Snapshot{List: append(whitelist.List{}, s.list...), ETag: s.etag()}, nil
}

func (s *Store) Save(_ context.Context, list whitelist.List, prevETag string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) > 0 {
		change := s.pending[0]
		s.pending = s.pending[1:]
		s.put(change(append(whitelist.List{}, s.list...)))
	}
	if prevETag != s.etag() {
		return whitelist.ErrConflict
	}
	s.put(list)
	return nil
}

func (s *Store) put(list whitelist.List) {
	s.version++
	s.list = append(whitelist.List{}, list...)
}

func (s *Store) etag() string {
	if s.version == 0 {
		return ""
	}
	return fmt.Sprintf("w%d", s.version)
}

// Profiles は Mojang の代わりに、登録した Profile だけを解決する ProfileLookup である。
type Profiles struct {
	mu      sync.Mutex
	known   []whitelist.Profile
	fail    error
	lookups []string
}

func NewProfiles() *Profiles {
	return &Profiles{lookups: []string{}}
}

// Add は解決できる Profile を登録する（Arrange 用）。照合は大文字と小文字を区別しない。
func (p *Profiles) Add(profile whitelist.Profile) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.known = append(p.known, profile)
}

// Fail は以降の Lookup を err で失敗させる。
func (p *Profiles) Fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fail = err
}

// Lookups は問い合わせた名前を順に返す。
func (p *Profiles) Lookups() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string{}, p.lookups...)
}

func (p *Profiles) Lookup(_ context.Context, name string) (whitelist.Profile, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lookups = append(p.lookups, name)
	if p.fail != nil {
		return whitelist.Profile{}, p.fail
	}
	for _, profile := range p.known {
		if strings.EqualFold(profile.Name, name) {
			return profile, nil
		}
	}
	return whitelist.Profile{}, whitelist.ErrProfileNotFound
}
