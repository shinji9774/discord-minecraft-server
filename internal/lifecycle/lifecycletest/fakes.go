// Package lifecycletest は lifecycle のポートのインメモリ fake を提供する。
package lifecycletest

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"discord-minecraft-server/internal/lifecycle"
	"discord-minecraft-server/internal/worldrecord"
)

// Epoch はテストの時刻の起点である。
var Epoch = time.Date(2026, time.November, 30, 12, 0, 0, 0, time.UTC)

// TaskARN は Runner が n 回目の Run で返すタスク ARN である。
func TaskARN(n int) string {
	return fmt.Sprintf("arn:aws:ecs:ap-northeast-1:000000000000:task/fake/%d", n)
}

// Store は条件付き書き込みを再現する StateStore である。ETag は書き込みごとに "v<版>" になる。
type Store struct {
	mu           sync.Mutex
	state        *lifecycle.State
	version      int
	replaceFails []error
	loadFails    []error
}

func NewStore() *Store {
	return &Store{}
}

// Seed は状態を直接置く（Arrange 用）。
func (s *Store) Seed(state lifecycle.State) lifecycle.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.put(state)
}

// FailReplace は以降の Replace を、渡した err で 1 回につき 1 つずつ順に失敗させる。
// 失敗した Replace は状態も版も変えない。使い切ったら通常の Replace に戻る。
func (s *Store) FailReplace(errs ...error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replaceFails = append(s.replaceFails, errs...)
}

// FailLoad は以降の Load を、渡した err で 1 回につき 1 つずつ順に失敗させる。
// 使い切ったら通常の Load に戻る。
func (s *Store) FailLoad(errs ...error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadFails = append(s.loadFails, errs...)
}

// State は保存中の状態を返す。無ければ nil（Assert 用）。
func (s *Store) State() *lifecycle.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return nil
	}
	copied := *s.state
	return &copied
}

func (s *Store) Load(context.Context) (lifecycle.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.loadFails) > 0 {
		err := s.loadFails[0]
		s.loadFails = s.loadFails[1:]
		return lifecycle.Snapshot{}, err
	}
	if s.state == nil {
		return lifecycle.StoppedSnapshot(), nil
	}
	return lifecycle.Snapshot{State: *s.state, ETag: s.etag()}, nil
}

func (s *Store) Create(_ context.Context, next lifecycle.State) (lifecycle.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != nil {
		return lifecycle.Snapshot{}, lifecycle.ErrStateConflict
	}
	return s.put(next), nil
}

func (s *Store) Replace(_ context.Context, prev lifecycle.Snapshot, next lifecycle.State) (lifecycle.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.replaceFails) > 0 {
		err := s.replaceFails[0]
		s.replaceFails = s.replaceFails[1:]
		return lifecycle.Snapshot{}, err
	}
	if !s.matches(prev) {
		return lifecycle.Snapshot{}, lifecycle.ErrStateConflict
	}
	return s.put(next), nil
}

func (s *Store) Delete(_ context.Context, prev lifecycle.Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.matches(prev) {
		return lifecycle.ErrStateConflict
	}
	s.state = nil
	s.version++
	return nil
}

func (s *Store) matches(prev lifecycle.Snapshot) bool {
	return s.state != nil && prev.ETag == s.etag()
}

func (s *Store) put(next lifecycle.State) lifecycle.Snapshot {
	s.version++
	stored := next
	s.state = &stored
	return lifecycle.Snapshot{State: next, ETag: s.etag()}
}

func (s *Store) etag() string {
	return fmt.Sprintf("v%d", s.version)
}

// Runner は ECS の代わりにタスクを記録する TaskRunner である。
type Runner struct {
	mu      sync.Mutex
	runs    int
	tasks   map[string]lifecycle.Task
	stopped []string
	reject  *lifecycle.LaunchRejectedError
	stopErr error
	// HealthyAfter の設定。healthyAfter が nil なら SetTask の値のまま返す。
	healthyAfter *int
	describes    int
}

func NewRunner() *Runner {
	return &Runner{tasks: map[string]lifecycle.Task{}}
}

// Reject は以降の Run を err で拒否させる。
func (r *Runner) Reject(err *lifecycle.LaunchRejectedError) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reject = err
}

// FailStop は次の Stop を 1 回だけ err で失敗させる（失敗した呼び出しは StoppedTasks に残らない）。
func (r *Runner) FailStop(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopErr = err
}

// SetTask はタスクの様子を置き換える（パブリック IP の割り当てや停止を再現する）。
func (r *Runner) SetTask(taskARN string, task lifecycle.Task) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tasks[taskARN] = task
}

// HealthyAfter は、describes 回の Describe までは Healthy を false、それ以降は true で返すようにする。
func (r *Runner) HealthyAfter(describes int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.healthyAfter = &describes
}

// RunCount は受け付けた Run の回数である。
func (r *Runner) RunCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.runs
}

// StoppedTasks は Stop に渡されたタスク ARN を呼ばれた順に返す。
func (r *Runner) StoppedTasks() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.stopped...)
}

func (r *Runner) Run(context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reject != nil {
		return "", r.reject
	}
	r.runs++
	taskARN := TaskARN(r.runs)
	r.tasks[taskARN] = lifecycle.Task{}
	return taskARN, nil
}

func (r *Runner) Stop(_ context.Context, taskARN string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopErr != nil {
		err := r.stopErr
		r.stopErr = nil
		return err
	}
	r.stopped = append(r.stopped, taskARN)
	if task, ok := r.tasks[taskARN]; ok {
		task.Stopping = true
		r.tasks[taskARN] = task
	}
	return nil
}

func (r *Runner) Describe(_ context.Context, taskARN string) (lifecycle.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskARN]
	if !ok {
		return lifecycle.Task{}, lifecycle.ErrTaskNotFound
	}
	if r.healthyAfter != nil {
		r.describes++
		task.Healthy = r.describes > *r.healthyAfter
	}
	return task, nil
}

// Notice は Notifier が受け取った 1 件の通知である。
type Notice struct {
	ChannelID string
	Text      string
}

// Notifier は通知を記録する。
type Notifier struct {
	mu      sync.Mutex
	notices []Notice
	fail    error
}

func NewNotifier() *Notifier {
	return &Notifier{}
}

// Fail は以降の Notify を err で失敗させる。
func (n *Notifier) Fail(err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.fail = err
}

// Notices は受け取った通知を順に返す。
func (n *Notifier) Notices() []Notice {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]Notice(nil), n.notices...)
}

func (n *Notifier) Notify(_ context.Context, channelID string, text string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.fail != nil {
		return n.fail
	}
	n.notices = append(n.notices, Notice{ChannelID: channelID, Text: text})
	return nil
}

// RunRecords は稼働記録を 1 件だけ持つ RunRecords である。
type RunRecords struct {
	mu   sync.Mutex
	rec  *worldrecord.Record
	fail error
}

func NewRunRecords() *RunRecords {
	return &RunRecords{}
}

// Seed は稼働記録を直接置く（Arrange 用）。
func (r *RunRecords) Seed(rec worldrecord.Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec = &rec
}

// Fail は以降の Find を err で失敗させる。
func (r *RunRecords) Fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail = err
}

// Find は、置いた記録の TaskARN が taskARN と同じときだけ found=true を返す。
func (r *RunRecords) Find(_ context.Context, taskARN string) (worldrecord.Record, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail != nil {
		return worldrecord.Record{}, false, r.fail
	}
	if r.rec == nil || r.rec.TaskARN != taskARN {
		return worldrecord.Record{}, false, nil
	}
	return *r.rec, true, nil
}

// Permits は掃除の回数を数える AccessPermits である。
type Permits struct {
	mu     sync.Mutex
	prunes int
	fail   error
}

func NewPermits() *Permits {
	return &Permits{}
}

// Fail は以降の Prune を err で失敗させる。
func (p *Permits) Fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fail = err
}

// PruneCount は受け付けた Prune の回数である（失敗させた呼び出しも数える）。
func (p *Permits) PruneCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.prunes
}

func (p *Permits) Prune(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prunes++
	return p.fail
}

// Clock は Sleep で時刻が進む Clock である（実時間は待たない）。
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

func NewClock(start time.Time) *Clock {
	return &Clock{now: start}
}

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *Clock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.Advance(d)
	return nil
}

// Advance は時刻を d だけ進める（Arrange 用）。
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// Env は fake の組である。
type Env struct {
	Store    *Store
	Runner   *Runner
	Notifier *Notifier
	Records  *RunRecords
	Permits  *Permits
	Clock    *Clock
}

// NewEnv は、状態なし・時刻 Epoch の fake の組を作る。
func NewEnv() *Env {
	return &Env{
		Store:    NewStore(),
		Runner:   NewRunner(),
		Notifier: NewNotifier(),
		Records:  NewRunRecords(),
		Permits:  NewPermits(),
		Clock:    NewClock(Epoch),
	}
}

// Deps は fake をつないだ lifecycle.Deps を返す。ログは捨てる。
func (e *Env) Deps() lifecycle.Deps {
	return lifecycle.Deps{
		Store:    e.Store,
		Runner:   e.Runner,
		Notifier: e.Notifier,
		Records:  e.Records,
		Permits:  e.Permits,
		Clock:    e.Clock,
		Logger:   slog.New(slog.DiscardHandler),
	}
}
