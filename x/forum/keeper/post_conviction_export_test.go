package keeper

import (
	"context"

	"cosmossdk.io/collections"

	"sparkdream/x/forum/types"
)

// SeedLegacyPostConviction writes records of the retired post conviction
// stake mechanism at their old prefixes, as a store written before the v3
// migration holds them. Active stakes are indexed by post and by staker,
// released ones by post and in the collection queue.
//
// unindexed names stake ids written with no index entry: what a standing
// hide left behind when it slashed a stake (the record was kept, marked
// released, and never collected).
func (k Keeper) SeedLegacyPostConviction(ctx context.Context, stakes []types.PostConvictionStake, slashQueue map[uint64]string, unindexed map[uint64]bool) error {
	legacy := k.legacyPostConvictionStore()
	for _, stake := range stakes {
		if err := legacy.stakes.Set(ctx, stake.Id, stake); err != nil {
			return err
		}
		if unindexed[stake.Id] {
			continue
		}
		if stake.Released {
			if err := legacy.releasedByPost.Set(ctx, collections.Join(stake.PostId, stake.Id)); err != nil {
				return err
			}
			if err := legacy.releasedGc.Set(ctx, collections.Join(stake.UnlocksAt, stake.Id)); err != nil {
				return err
			}
			continue
		}
		if err := legacy.byPost.Set(ctx, collections.Join(stake.PostId, stake.Id)); err != nil {
			return err
		}
		if err := legacy.byStaker.Set(ctx, collections.Join(stake.Staker, stake.Id)); err != nil {
			return err
		}
	}
	for postID, author := range slashQueue {
		if err := legacy.slashQueue.Set(ctx, postID, author); err != nil {
			return err
		}
	}
	if err := legacy.stakeSeq.Set(ctx, uint64(len(stakes))+1); err != nil {
		return err
	}
	if err := legacy.accrualCursor.Set(ctx, 1); err != nil {
		return err
	}
	return legacy.repCounters.Set(ctx, collections.Join("author", "tag"), []byte{1})
}

// LegacyPostConvictionRecords counts what is left under the retired
// mechanism's prefixes.
func (k Keeper) LegacyPostConvictionRecords(ctx context.Context) (int, error) {
	legacy := k.legacyPostConvictionStore()
	n := 0
	count := func(it interface {
		Valid() bool
		Next()
		Close() error
	}, err error) error {
		if err != nil {
			return err
		}
		defer it.Close()
		for ; it.Valid(); it.Next() {
			n++
		}
		return nil
	}
	if it, err := legacy.stakes.Iterate(ctx, nil); count(&it, err) != nil {
		return 0, err
	}
	if it, err := legacy.byPost.Iterate(ctx, nil); count(&it, err) != nil {
		return 0, err
	}
	if it, err := legacy.byStaker.Iterate(ctx, nil); count(&it, err) != nil {
		return 0, err
	}
	if it, err := legacy.releasedByPost.Iterate(ctx, nil); count(&it, err) != nil {
		return 0, err
	}
	if it, err := legacy.releasedGc.Iterate(ctx, nil); count(&it, err) != nil {
		return 0, err
	}
	if it, err := legacy.slashQueue.Iterate(ctx, nil); count(&it, err) != nil {
		return 0, err
	}
	if it, err := legacy.repCounters.Iterate(ctx, nil); count(&it, err) != nil {
		return 0, err
	}
	if has, err := legacy.stakeSeq.Has(ctx); err != nil {
		return 0, err
	} else if has {
		n++
	}
	if has, err := legacy.accrualCursor.Has(ctx); err != nil {
		return 0, err
	} else if has {
		n++
	}
	return n, nil
}
