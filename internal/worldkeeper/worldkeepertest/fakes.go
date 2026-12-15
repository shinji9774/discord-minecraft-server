// Package worldkeepertest は worldkeeper のポートの fake を提供する。呼ばれた操作は共有の Journal に順に残る。
package worldkeepertest

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"discord-minecraft-server/internal/worldkeeper"
	"discord-minecraft-server/internal/worldrecord"
)

const (
	journalArchiveRestore         = "archive:restore"
	journalArchiveSave            = "archive:save"
	journalArchiveSaveCanceled    = "archive:save:canceled"
	journalRecordPrefix           = "record:"
	journalProcessStart           = "process:start"
	journalProcessTerminate       = "process:terminate"
	journalConsoleSaveOff         = "console:save-off"
	journalConsoleSaveAllFlush    = "console:save-all-flush"
	journalConsoleSaveOn          = "console:save-on"
	journalConsoleWhitelistReload = "console:whitelist-reload"
	journalConsoleSeed            = "console:seed"
	journalWhitelistFileWrite     = "whitelist-file:write"

	journalConsoleSaveOnCanceled = "console:save-on:canceled"
)

const saveLabelFormat = "save#%d"

// journal は全 fake が共有する操作の記録。
type journal struct {
	mu      sync.Mutex
	entries []string
}

func (j *journal) add(entry string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = append(j.entries, entry)
}

func (j *journal) snapshot() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.entries...)
}

// errSequence は呼ばれた順に返すエラーの列。尽きたら nil を返す。
type errSequence struct {
	mu   sync.Mutex
	errs []error
}

func (s *errSequence) set(errs []error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.errs = errs
}

func (s *errSequence) next() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.errs) == 0 {
		return nil
	}
	err := s.errs[0]
	s.errs = s.errs[1:]
	return err
}

// Env は fake 一式。
type Env struct {
	Archive  *Archive
	Recorder *Recorder
	Process  *Process
	Console  *Console
	Clock    *Clock

	Whitelist      *WhitelistSource
	WhitelistFile  *WhitelistFile
	WhitelistClock *Clock
	SeedClock      *Clock

	journal *journal
}

// epoch は NewEnv の Clock の開始時刻。
var epoch = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func NewEnv() *Env {
	j := &journal{}
	clock := NewClock(epoch)
	return &Env{
		Archive:  &Archive{journal: j, clock: clock},
		Recorder: &Recorder{journal: j},
		Process:  &Process{journal: j, done: make(chan struct{})},
		Console:  &Console{journal: j},
		Clock:    clock,
		journal:  j,

		Whitelist:      &WhitelistSource{},
		WhitelistFile:  &WhitelistFile{journal: j},
		WhitelistClock: NewClock(epoch),
		SeedClock:      NewClock(epoch),
	}
}

func (e *Env) Deps() worldkeeper.Deps {
	return worldkeeper.Deps{
		Archive:        e.Archive,
		Recorder:       e.Recorder,
		Process:        e.Process,
		Console:        e.Console,
		Clock:          e.Clock,
		Whitelist:      e.Whitelist,
		WhitelistFile:  e.WhitelistFile,
		WhitelistClock: e.WhitelistClock,
		SeedClock:      e.SeedClock,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func (e *Env) Journal() []string {
	return e.journal.snapshot()
}

// World は保管先のワールド。
type World struct {
	SavedAt time.Time
	Label   string
}

type Archive struct {
	journal *journal
	clock   *Clock

	mu             sync.Mutex
	stored         *World
	saveCount      int
	restoreErr     error
	blockRestore   bool
	saveErrs       errSequence
	signalOnSave   chan struct{}
	signalConsumed bool
}

func (a *Archive) Stored() (World, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stored == nil {
		return World{}, false
	}
	return *a.stored, true
}

func (a *Archive) Seed(w World) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stored = &w
}

func (a *Archive) FailRestore(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.restoreErr = err
}

func (a *Archive) FailSave(errs ...error) {
	a.saveErrs.set(errs)
}

// BlockRestore は Restore を、ctx が終わるまで待たせる。
func (a *Archive) BlockRestore() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.blockRestore = true
}

// SignalDuringSave は最初の Save で terminate を閉じ、ctx が終わるまで待たせる。
func (a *Archive) SignalDuringSave(terminate chan struct{}) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.signalOnSave = terminate
}

func (a *Archive) Restore(ctx context.Context, dir string) (time.Time, bool, error) {
	a.journal.add(journalArchiveRestore)
	a.mu.Lock()
	block, err, stored := a.blockRestore, a.restoreErr, a.stored
	a.mu.Unlock()
	if block {
		<-ctx.Done()
		return time.Time{}, false, ctx.Err()
	}
	if err != nil {
		return time.Time{}, false, err
	}
	if stored == nil {
		return time.Time{}, false, nil
	}
	return stored.SavedAt, true, nil
}

func (a *Archive) Save(ctx context.Context, dir string) (time.Time, error) {
	if ctx.Err() != nil {
		a.journal.add(journalArchiveSaveCanceled)
		return time.Time{}, ctx.Err()
	}
	a.journal.add(journalArchiveSave)
	if a.signalDuringFirstSave() {
		<-ctx.Done()
		return time.Time{}, ctx.Err()
	}
	if err := a.saveErrs.next(); err != nil {
		return time.Time{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.saveCount++
	savedAt := a.clock.Now()
	a.stored = &World{SavedAt: savedAt, Label: fmt.Sprintf(saveLabelFormat, a.saveCount)}
	return savedAt, nil
}

// signalDuringFirstSave は SignalDuringSave が仕掛けられていれば最初の 1 回だけ terminate を閉じて true を返す。
func (a *Archive) signalDuringFirstSave() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.signalOnSave == nil || a.signalConsumed {
		return false
	}
	a.signalConsumed = true
	close(a.signalOnSave)
	return true
}

type Recorder struct {
	journal *journal

	mu      sync.Mutex
	records []worldrecord.Record
	errs    errSequence
}

func (r *Recorder) Records() []worldrecord.Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]worldrecord.Record(nil), r.records...)
}

func (r *Recorder) Fail(errs ...error) {
	r.errs.set(errs)
}

func (r *Recorder) Put(ctx context.Context, rec worldrecord.Record) error {
	r.journal.add(journalRecordPrefix + string(rec.Outcome))
	if err := r.errs.next(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec)
	return nil
}

// Process の既定は「Terminate されたら終了コード 0 で Wait が返る」。
type Process struct {
	journal *journal

	mu            sync.Mutex
	started       []string
	exitByItself  bool
	exitCode      int
	signalOnStart chan struct{}

	exitOnce   sync.Once
	done       chan struct{}
	resultCode int
}

func (p *Process) ExitOnTerminate(code int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.exitByItself, p.exitCode = false, code
}

// ExitByItself は Start の直後にサーバが自分で終了するようにする。
func (p *Process) ExitByItself(code int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.exitByItself, p.exitCode = true, code
}

// SignalOnStart は Start が呼ばれた時点で terminate を閉じる。
func (p *Process) SignalOnStart(terminate chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signalOnStart = terminate
}

func (p *Process) StartedArgs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.started...)
}

func (p *Process) Start(args []string) error {
	p.journal.add(journalProcessStart)
	p.mu.Lock()
	p.started = append([]string(nil), args...)
	byItself, code, signal := p.exitByItself, p.exitCode, p.signalOnStart
	p.mu.Unlock()
	if byItself {
		p.finish(code)
	}
	if signal != nil {
		close(signal)
	}
	return nil
}

func (p *Process) Terminate() error {
	p.journal.add(journalProcessTerminate)
	p.mu.Lock()
	byItself, code := p.exitByItself, p.exitCode
	p.mu.Unlock()
	if !byItself {
		p.finish(code)
	}
	return nil
}

func (p *Process) Wait() (int, error) {
	<-p.done
	return p.resultCode, nil
}

func (p *Process) finish(code int) {
	p.exitOnce.Do(func() {
		p.resultCode = code
		close(p.done)
	})
}

type Console struct {
	journal *journal

	saveOffErrs         errSequence
	saveAllFlushErrs    errSequence
	whitelistReloadErrs errSequence
	seedErrs            errSequence

	mu   sync.Mutex
	seed string
}

func (c *Console) FailSaveOff(errs ...error) {
	c.saveOffErrs.set(errs)
}

func (c *Console) FailSaveAllFlush(errs ...error) {
	c.saveAllFlushErrs.set(errs)
}

func (c *Console) FailWhitelistReload(errs ...error) {
	c.whitelistReloadErrs.set(errs)
}

func (c *Console) FailSeed(errs ...error) {
	c.seedErrs.set(errs)
}

// SetSeed は Seed が返す値を決める。
func (c *Console) SetSeed(seed string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seed = seed
}

func (c *Console) Seed(ctx context.Context) (string, error) {
	c.journal.add(journalConsoleSeed)
	if err := c.seedErrs.next(); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seed, nil
}

func (c *Console) WhitelistReload(ctx context.Context) error {
	c.journal.add(journalConsoleWhitelistReload)
	return c.whitelistReloadErrs.next()
}

func (c *Console) SaveOff(ctx context.Context) error {
	c.journal.add(journalConsoleSaveOff)
	return c.saveOffErrs.next()
}

func (c *Console) SaveAllFlush(ctx context.Context) error {
	c.journal.add(journalConsoleSaveAllFlush)
	return c.saveAllFlushErrs.next()
}

func (c *Console) SaveOn(ctx context.Context) error {
	if ctx.Err() != nil {
		c.journal.add(journalConsoleSaveOnCanceled)
		return ctx.Err()
	}
	c.journal.add(journalConsoleSaveOn)
	return nil
}

// WhitelistSource は正本の fake。Publish するたびに ETag が "wl-<n>" に変わる。
type WhitelistSource struct {
	mu        sync.Mutex
	version   int
	data      string
	fetchErrs errSequence
}

const (
	unpublishedWhitelist = "[]"
	whitelistETagFormat  = "wl-%d"
)

// Publish は新しい版を置き、その ETag を返す。
func (s *WhitelistSource) Publish(data string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version++
	s.data = data
	return s.etag()
}

func (s *WhitelistSource) FailFetch(errs ...error) {
	s.fetchErrs.set(errs)
}

func (s *WhitelistSource) Fetch(ctx context.Context, ifNoneMatch string) (worldkeeper.WhitelistDocument, error) {
	if err := s.fetchErrs.next(); err != nil {
		return worldkeeper.WhitelistDocument{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.version == 0 {
		return worldkeeper.WhitelistDocument{Data: []byte(unpublishedWhitelist)}, nil
	}
	if ifNoneMatch == s.etag() {
		return worldkeeper.WhitelistDocument{NotModified: true}, nil
	}
	return worldkeeper.WhitelistDocument{Data: []byte(s.data), ETag: s.etag()}, nil
}

// etag は mu を持った状態で呼ぶ。未公開なら ""。
func (s *WhitelistSource) etag() string {
	if s.version == 0 {
		return ""
	}
	return fmt.Sprintf(whitelistETagFormat, s.version)
}

// WhitelistFile は書かれた内容を覚える fake。
type WhitelistFile struct {
	journal *journal

	mu       sync.Mutex
	contents string
}

func (f *WhitelistFile) Write(data []byte) error {
	f.journal.add(journalWhitelistFileWrite)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.contents = string(data)
	return nil
}

// Contents は最後に書いた内容。
func (f *WhitelistFile) Contents() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.contents
}

// Clock の Sleep は WakeTimes で許した回数まですぐ返り、それ以降は ctx が終わるまで待つ。
type Clock struct {
	mu    sync.Mutex
	now   time.Time
	wakes int
}

func NewClock(start time.Time) *Clock {
	return &Clock{now: start}
}

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *Clock) WakeTimes(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wakes = n
}

func (c *Clock) Sleep(ctx context.Context, d time.Duration) error {
	if c.wakeNow(d) {
		return nil
	}
	<-ctx.Done()
	return ctx.Err()
}

func (c *Clock) wakeNow(d time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.wakes == 0 {
		return false
	}
	c.wakes--
	c.now = c.now.Add(d)
	return true
}
