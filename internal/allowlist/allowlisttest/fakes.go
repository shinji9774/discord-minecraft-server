// Package allowlisttest は allowlist のポートのインメモリ fake を提供する。
package allowlisttest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"sync"

	"discord-minecraft-server/internal/allowlist"
	"discord-minecraft-server/internal/lifecycle/lifecycletest"
	"discord-minecraft-server/internal/whitelist/whitelisttest"
)

// Token は n から作る整形式（43 文字）のトークンである。
func Token(n int) string {
	return fmt.Sprintf("%043d", n)
}

// PermitStore は条件付き書き込みを再現する allowlist.PermitStore である。ETag は書き込みごとに "p<版>" になる。
type PermitStore struct {
	mu       sync.Mutex
	permits  allowlist.Permits
	version  int // 0 は未保存
	pending  []func(allowlist.Permits) allowlist.Permits
	loadFail error
}

func NewPermitStore() *PermitStore {
	return &PermitStore{}
}

// Seed は記録を直接置く（Arrange 用）。
func (s *PermitStore) Seed(permits allowlist.Permits) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.put(permits)
}

// Permits は保存中の内容を返す。未保存なら空（Assert 用）。
func (s *PermitStore) Permits() allowlist.Permits {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append(allowlist.Permits{}, s.permits...)
}

// ConcurrentChangeBeforeSave は、以降の Save の直前に、別の書き手の変更を 1 回につき 1 つずつ適用して版を進める。
// 変更が適用された Save は ErrConflict になる。使い切ったら通常の Save に戻る。
func (s *PermitStore) ConcurrentChangeBeforeSave(changes ...func(allowlist.Permits) allowlist.Permits) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, changes...)
}

// FailLoad は以降の Load を err で失敗させる。
func (s *PermitStore) FailLoad(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadFail = err
}

func (s *PermitStore) Load(context.Context) (allowlist.PermitSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadFail != nil {
		return allowlist.PermitSnapshot{}, s.loadFail
	}
	return allowlist.PermitSnapshot{Permits: append(allowlist.Permits{}, s.permits...), ETag: s.etag()}, nil
}

func (s *PermitStore) Save(_ context.Context, permits allowlist.Permits, prevETag string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) > 0 {
		change := s.pending[0]
		s.pending = s.pending[1:]
		s.put(change(append(allowlist.Permits{}, s.permits...)))
	}
	if prevETag != s.etag() {
		return allowlist.ErrConflict
	}
	s.put(permits)
	return nil
}

func (s *PermitStore) put(permits allowlist.Permits) {
	s.version++
	s.permits = append(allowlist.Permits{}, permits...)
}

func (s *PermitStore) etag() string {
	if s.version == 0 {
		return ""
	}
	return fmt.Sprintf("p%d", s.version)
}

// TokenStore は allowlist.TokenStore のインメモリ実装である。
type TokenStore struct {
	mu             sync.Mutex
	tokens         map[string]allowlist.JoinToken
	lookups        int
	usedBeforeMark map[string]bool
}

func NewTokenStore() *TokenStore {
	return &TokenStore{tokens: map[string]allowlist.JoinToken{}, usedBeforeMark: map[string]bool{}}
}

// Seed はトークンを直接置く（Arrange 用）。
func (s *TokenStore) Seed(token allowlist.JoinToken) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[token.Value] = token
}

// Token は保存中のトークンを返す（Assert 用）。
func (s *TokenStore) Token(value string) (allowlist.JoinToken, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, ok := s.tokens[value]
	return token, ok
}

// Lookups は Find を呼んだ回数である。
func (s *TokenStore) Lookups() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lookups
}

// UsedConcurrentlyBeforeMarkUsed は、value への次の MarkUsed の直前に別の利用者が使い切ったことにする。
func (s *TokenStore) UsedConcurrentlyBeforeMarkUsed(value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usedBeforeMark[value] = true
}

func (s *TokenStore) Create(_ context.Context, token allowlist.JoinToken) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[token.Value] = token
	return nil
}

func (s *TokenStore) Find(_ context.Context, value string) (allowlist.TokenSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lookups++
	token, ok := s.tokens[value]
	if !ok {
		return allowlist.TokenSnapshot{}, allowlist.ErrTokenNotFound
	}
	return allowlist.TokenSnapshot{Token: token}, nil
}

func (s *TokenStore) MarkUsed(_ context.Context, found allowlist.TokenSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	value := found.Token.Value
	token, ok := s.tokens[value]
	if !ok {
		return allowlist.ErrTokenNotFound
	}
	if s.usedBeforeMark[value] {
		delete(s.usedBeforeMark, value)
		token.Used = true
		s.tokens[value] = token
	}
	if token.Used {
		return allowlist.ErrTokenAlreadyUsed
	}
	token.Used = true
	s.tokens[value] = token
	return nil
}

// ErrFirewallFull は、Limit で決めた上限を超える Allow の失敗である。
var ErrFirewallFull = errors.New("firewall rule limit exceeded")

// Firewall は Security Group の inbound ルールの代わりに、許可した /32 を記録する。
type Firewall struct {
	mu      sync.Mutex
	allowed map[netip.Prefix]struct{}
	revoked []netip.Prefix
	fail    error
	limit   int // 0 は無制限
}

func NewFirewall() *Firewall {
	return &Firewall{allowed: map[netip.Prefix]struct{}{}}
}

// Seed はルールを直接置く（Arrange 用）。
func (f *Firewall) Seed(sources ...netip.Prefix) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, source := range sources {
		f.allowed[source] = struct{}{}
	}
}

// Sources は現在のルールを昇順で返す（Assert 用）。
func (f *Firewall) Sources() []netip.Prefix {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sorted()
}

// Revoked は取り消したルールを、取り消した順に返す（Assert 用）。
func (f *Firewall) Revoked() []netip.Prefix {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]netip.Prefix{}, f.revoked...)
}

// Limit はルール数の上限を n にする。上限を超える Allow は ErrFirewallFull で失敗する。
func (f *Firewall) Limit(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limit = n
}

// Fail は以降の Allowed・Allow・Revoke を err で失敗させる。
func (f *Firewall) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = err
}

func (f *Firewall) Allowed(context.Context) ([]netip.Prefix, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	return f.sorted(), nil
}

func (f *Firewall) Allow(_ context.Context, source netip.Prefix) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	if _, ok := f.allowed[source]; !ok && f.limit > 0 && len(f.allowed) >= f.limit {
		return ErrFirewallFull
	}
	f.allowed[source] = struct{}{}
	return nil
}

func (f *Firewall) Revoke(_ context.Context, source netip.Prefix) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	if _, ok := f.allowed[source]; !ok {
		return nil
	}
	delete(f.allowed, source)
	f.revoked = append(f.revoked, source)
	return nil
}

func (f *Firewall) sorted() []netip.Prefix {
	sources := make([]netip.Prefix, 0, len(f.allowed))
	for source := range f.allowed {
		sources = append(sources, source)
	}
	slices.SortFunc(sources, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })
	return sources
}

// TokenSource は Token(1)、Token(2)… を順に返す allowlist.TokenSource である。
type TokenSource struct {
	mu sync.Mutex
	n  int
}

func NewTokenSource() *TokenSource {
	return &TokenSource{}
}

func (s *TokenSource) NewToken() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	return Token(s.n), nil
}

// Env は fake の組である。Links・Status・Clock は既存の fake を流用する。
type Env struct {
	Permits     *PermitStore
	Tokens      *TokenStore
	Firewall    *Firewall
	Links       *whitelisttest.Store
	Status      *lifecycletest.Store
	Clock       *lifecycletest.Clock
	TokenSource *TokenSource
}

// NewEnv は、記録なし・時刻 lifecycletest.Epoch の fake の組を作る。
func NewEnv() *Env {
	return &Env{
		Permits:     NewPermitStore(),
		Tokens:      NewTokenStore(),
		Firewall:    NewFirewall(),
		Links:       whitelisttest.NewStore(),
		Status:      lifecycletest.NewStore(),
		Clock:       lifecycletest.NewClock(lifecycletest.Epoch),
		TokenSource: NewTokenSource(),
	}
}

// Deps は fake をつないだ allowlist.Deps を返す。ログは捨てる。
func (e *Env) Deps() allowlist.Deps {
	return allowlist.Deps{
		Permits:     e.Permits,
		Tokens:      e.Tokens,
		Firewall:    e.Firewall,
		Links:       e.Links,
		Status:      e.Status,
		Clock:       e.Clock,
		TokenSource: e.TokenSource,
		JoinBaseURL: "https://join.example.test",
		Logger:      slog.New(slog.DiscardHandler),
	}
}
