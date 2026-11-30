package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	commontypes "sparkdream/x/common/types"
)

// maxCurationLimitPrunePerBlock caps how many records of each curation limit
// collection the EndBlocker visits per block.
const maxCurationLimitPrunePerBlock = 25

// PruneCurationLimits removes the curation limit records that can no longer
// change a decision, so neither collection grows with the life of the chain:
//
//   - CurationSeasonCount entries of a season before the current one. The key
//     is (season, sentinel), so they are the first entries of the collection.
//   - CurationPairCooldown entries whose cooldown has run out under the
//     current curation_reciprocal_cooldown_epochs (all of them while the
//     cooldown is off). The key is the address pair, so expired entries are
//     found by a round-robin pass from a stored cursor.
//
// A record is dropped by the same comparison that reads it
// (confirmProposedReply), so pruning never re-opens a reward that the record
// would have refused. Raising the cooldown later does not bring back pairs
// already pruned under the shorter one.
func (k Keeper) PruneCurationLimits(ctx context.Context, now int64) error {
	if err := k.pruneCurationSeasonCounts(ctx); err != nil {
		return err
	}
	return k.pruneCurationPairCooldowns(ctx, now)
}

func (k Keeper) pruneCurationSeasonCounts(ctx context.Context) error {
	type seasonNumberProvider interface {
		GetCurrentSeasonNumber(ctx context.Context) (uint64, error)
	}
	if k.late == nil || k.late.seasonKeeper == nil {
		return nil
	}
	sp, ok := k.late.seasonKeeper.(seasonNumberProvider)
	if !ok {
		return nil
	}
	season, err := sp.GetCurrentSeasonNumber(ctx)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return nil
		}
		return err
	}
	if season == 0 {
		return nil
	}
	rng := new(collections.Range[collections.Pair[uint64, string]]).
		EndExclusive(collections.Join(season, ""))
	var stale []collections.Pair[uint64, string]
	if err := k.CurationSeasonCount.Walk(ctx, rng, func(key collections.Pair[uint64, string], _ uint32) (bool, error) {
		stale = append(stale, key)
		return len(stale) >= maxCurationLimitPrunePerBlock, nil
	}); err != nil {
		return err
	}
	for _, key := range stale {
		if err := k.CurationSeasonCount.Remove(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

func (k Keeper) pruneCurationPairCooldowns(ctx context.Context, now int64) error {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return err
	}
	curEpoch, err := k.currentCurationEpoch(ctx, now)
	if err != nil {
		return err
	}
	cooldown := commontypes.Saturate[int64](params.CurationReciprocalCooldownEpochs)

	rng := new(collections.Range[collections.Pair[string, string]])
	cursor, err := k.CurationPairPruneCursor.Get(ctx)
	switch {
	case err == nil:
		rng = rng.StartExclusive(cursor)
	case !errors.Is(err, collections.ErrNotFound):
		return err
	}

	var expired []collections.Pair[string, string]
	var last collections.Pair[string, string]
	visited := 0
	reachedEnd := true
	if err := k.CurationPairCooldown.Walk(ctx, rng, func(key collections.Pair[string, string], lastEpoch int64) (bool, error) {
		if visited >= maxCurationLimitPrunePerBlock {
			reachedEnd = false
			return true, nil
		}
		visited++
		last = key
		// The reader refuses while curEpoch-lastEpoch < cooldown.
		if curEpoch-lastEpoch >= cooldown {
			expired = append(expired, key)
		}
		return false, nil
	}); err != nil {
		return err
	}
	for _, key := range expired {
		if err := k.CurationPairCooldown.Remove(ctx, key); err != nil {
			return err
		}
	}
	if reachedEnd {
		// Start again from the first pair on the next pass.
		return k.CurationPairPruneCursor.Remove(ctx)
	}
	return k.CurationPairPruneCursor.Set(ctx, last)
}
