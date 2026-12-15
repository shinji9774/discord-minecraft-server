package worldkeeper

import "context"

// SeedReporter は起動したサーバのワールドの seed をログに残す。
type SeedReporter struct {
	deps Deps
}

func NewSeedReporter(d Deps) *SeedReporter {
	return &SeedReporter{deps: d}
}

// Loop は RCON が使えるようになるまで SeedRetryInterval ごとに最大 SeedLookupAttempts 回 seed を問い合わせ、結果を 1 行ログに残す。
// 取得できなくてもサーバの稼働には影響しない。ctx が終わったらログを残さず戻る。
func (r *SeedReporter) Loop(ctx context.Context) {
	var lastErr error
	for range SeedLookupAttempts {
		if err := r.deps.SeedClock.Sleep(ctx, SeedRetryInterval); err != nil {
			return
		}
		seed, err := r.deps.Console.Seed(ctx)
		if err == nil {
			r.deps.Logger.Info(eventSeedFound, attrSeed, seed)
			return
		}
		lastErr = err
	}
	r.deps.Logger.Warn(eventSeedFailed, attrError, lastErr)
}
