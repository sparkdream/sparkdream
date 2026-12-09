package keeper

import "context"

// LegacyModeration opens the pre-v2 moderation state, so a test can write
// what a network held before the migration.
type LegacyModeration = legacyModeration

func NewLegacyModeration(k Keeper) (LegacyModeration, error) { return newLegacyModeration(k) }

// RawSet writes bytes under a raw store key (a record as an older release
// encoded it).
func (k Keeper) RawSet(ctx context.Context, key, value []byte) error {
	return k.storeService.OpenKVStore(ctx).Set(key, value)
}
