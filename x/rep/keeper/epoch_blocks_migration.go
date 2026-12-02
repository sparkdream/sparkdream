package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
)

// MigrateEpochBlocksCopy is the v2 -> v3 migration: it writes the copy of
// params.epoch_blocks that GetCurrentEpoch reads (params_item.go), which a
// store written before this release does not hold. Rewriting the params
// through paramsItem.Set writes it. Until then GetCurrentEpoch falls back to
// the params, so the result is the same either way; the copy only makes it
// cheaper.
func (k Keeper) MigrateEpochBlocksCopy(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// No stored params: nothing to migrate.
		return nil
	}
	if err != nil {
		return err
	}
	return k.Params.Set(ctx, params)
}
