package lifecycle

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"discord-minecraft-server/internal/worldrecord"
)

var (
	// ErrStateConflict は、読んだあとに他の実行が状態を書き換えていたことを表す。
	ErrStateConflict = errors.New("state was changed by another execution")
	// ErrTaskNotFound は、タスクが ECS に見つからないことを表す。
	ErrTaskNotFound = errors.New("task not found")
	// ErrTaskNotRecorded は、状態にまだ TaskARN が記録されていないことを表す（停止イベントの再試行に任せる）。
	ErrTaskNotRecorded = errors.New("task ARN is not recorded yet")
)

// LaunchRejectedError は、RunTask がタスクの起動を受け付けなかったことを表す。
type LaunchRejectedError struct {
	Reason string
	// SpotCapacityUnavailable は、Spot の空き不足で起動できなかったときに true。
	SpotCapacityUnavailable bool
}

func (e *LaunchRejectedError) Error() string {
	return "launch rejected: " + e.Reason
}

type StateStore interface {
	// 状態オブジェクトが無ければ StoppedSnapshot を返す。
	Load(ctx context.Context) (Snapshot, error)
	// 状態オブジェクトが無いときだけ作る。既にあれば ErrStateConflict。
	Create(ctx context.Context, next State) (Snapshot, error)
	// prev を読んだあとに他者が書き換えていれば ErrStateConflict。
	Replace(ctx context.Context, prev Snapshot, next State) (Snapshot, error)
	// prev を読んだあとに他者が書き換えていれば ErrStateConflict。
	Delete(ctx context.Context, prev Snapshot) error
}

type TaskRunner interface {
	// 起動を開始できなければ *LaunchRejectedError を返す。
	Run(ctx context.Context) (taskARN string, err error)
	Stop(ctx context.Context, taskARN string) error
	// タスクが見つからなければ ErrTaskNotFound。
	Describe(ctx context.Context, taskARN string) (Task, error)
}

type Task struct {
	Stopping  bool // desiredStatus が STOPPED
	Stopped   bool // lastStatus が STOPPED
	StoppedAt time.Time
	PublicIP  string // まだ割り当てられていなければ空
	Healthy   bool   // コンテナのヘルスチェックが HEALTHY
}

type Notifier interface {
	Notify(ctx context.Context, channelID string, text string) error
}

type RunRecords interface {
	// Find は taskARN のタスクの稼働記録を返す。無ければ found=false。
	Find(ctx context.Context, taskARN string) (rec worldrecord.Record, found bool, err error)
}

// AccessPermits は接続許可を管理する。
type AccessPermits interface {
	// Prune は期限切れと紐づけのない接続許可を除き、Security Group のルールを記録に合わせる。
	Prune(ctx context.Context) error
}

// Clock は時刻の取得と待機を抽象化する（テストで 10 分を待たないため）。
type Clock interface {
	Now() time.Time
	// d だけ待つ。ctx が先に終われば ctx.Err() を返す。
	Sleep(ctx context.Context, d time.Duration) error
}

// Deps はユースケースが使うポートの組である。使わないポートは nil でよい。
type Deps struct {
	Store    StateStore
	Runner   TaskRunner
	Notifier Notifier
	Records  RunRecords
	Permits  AccessPermits
	Clock    Clock
	Logger   *slog.Logger
}
