package whitelist

import (
	"context"
	"errors"
	"fmt"
)

// updateList は正本を読み、change で変えて、読んだ版に対して書く。
// change が false を返したら書かない。競合したら読み直して MaxUpdateAttempts 回までやり直す。
func updateList(ctx context.Context, store Store, change func(List) (List, bool)) (List, bool, error) {
	for range MaxUpdateAttempts {
		snapshot, err := store.Load(ctx)
		if err != nil {
			return nil, false, fmt.Errorf("load whitelist: %w", err)
		}
		next, changed := change(snapshot.List)
		if !changed {
			return snapshot.List, false, nil
		}
		err = store.Save(ctx, next, snapshot.ETag)
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return nil, false, fmt.Errorf("save whitelist: %w", err)
		}
		return next, true, nil
	}
	return nil, false, fmt.Errorf("update whitelist after %d attempts: %w", MaxUpdateAttempts, ErrConflict)
}
