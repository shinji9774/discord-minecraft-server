package allowlist

import (
	"context"
	"errors"
	"fmt"
)

// permitUpdate は更新の前後の一覧である。
type permitUpdate struct{ Previous, Next Permits }

// updatePermits は記録を読み、change で変えて、読んだ版に対して書く。
// change が changed=false を返したら書かない。競合したら読み直して MaxUpdateAttempts 回までやり直す。
// change が返したエラーは、呼び出し側が errors.Is で見分けられるよう包まずに返す。
func updatePermits(ctx context.Context, store PermitStore,
	change func(current Permits) (next Permits, changed bool, err error)) (permitUpdate, error) {
	for range MaxUpdateAttempts {
		snapshot, err := store.Load(ctx)
		if err != nil {
			return permitUpdate{}, fmt.Errorf("load permits: %w", err)
		}
		next, changed, err := change(snapshot.Permits)
		if err != nil {
			return permitUpdate{}, err
		}
		if !changed {
			return permitUpdate{Previous: snapshot.Permits, Next: snapshot.Permits}, nil
		}
		err = store.Save(ctx, next, snapshot.ETag)
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return permitUpdate{}, fmt.Errorf("save permits: %w", err)
		}
		return permitUpdate{Previous: snapshot.Permits, Next: next}, nil
	}
	return permitUpdate{}, fmt.Errorf("update permits after %d attempts: %w", MaxUpdateAttempts, ErrConflict)
}
