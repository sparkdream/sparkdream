package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"
)

// staleCategoryRoot reports whether a RootsByCategory entry names something
// other than a stored, non-deleted thread root of that category. This is the
// rule InitGenesis indexes by, read the other way round.
func (k Keeper) staleCategoryRoot(ctx context.Context, categoryID, postID uint64) (bool, error) {
	post, err := k.Post.Get(ctx, postID)
	if errors.Is(err, collections.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return post.ParentId != 0 ||
		post.CategoryId != categoryID ||
		post.Status == types.PostStatus_POST_STATUS_DELETED, nil
}

// PruneStaleCategoryRoots is the v1 -> v2 migration. Before v2 a reversed
// thread move re-indexed its root under the original category even when the
// root had been deleted in the meantime, so the deleted thread stayed in
// RootsByCategory. It removes every such entry and returns how many.
func (k Keeper) PruneStaleCategoryRoots(ctx context.Context) (int, error) {
	var stale []collections.Pair[uint64, uint64]
	err := k.RootsByCategory.Walk(ctx, nil, func(key collections.Pair[uint64, uint64]) (bool, error) {
		bad, err := k.staleCategoryRoot(ctx, key.K1(), key.K2())
		if err != nil {
			return true, err
		}
		if bad {
			stale = append(stale, key)
		}
		return false, nil
	})
	if err != nil {
		return 0, err
	}
	for _, key := range stale {
		if err := k.RootsByCategory.Remove(ctx, key); err != nil {
			return 0, err
		}
	}
	return len(stale), nil
}

// PruneStalePinnedRoots is part of the v2 -> v3 migration. A deleted root
// keeps its pinned flag, and before v3 a reversed thread move re-keyed the
// pinned index for it, which put the deleted thread back in PostsByPinned.
// It removes every entry that does not name a stored, pinned, non-deleted
// root of that category (the rule InitGenesis indexes by) and returns how
// many.
func (k Keeper) PruneStalePinnedRoots(ctx context.Context) (int, error) {
	var stale []collections.Pair[uint64, uint64]
	err := k.PostsByPinned.Walk(ctx, nil, func(key collections.Pair[uint64, uint64]) (bool, error) {
		bad, err := k.staleCategoryRoot(ctx, key.K1(), key.K2())
		if err != nil {
			return true, err
		}
		if !bad {
			post, err := k.Post.Get(ctx, key.K2())
			if err != nil {
				return true, err
			}
			bad = !post.Pinned
		}
		if bad {
			stale = append(stale, key)
		}
		return false, nil
	})
	if err != nil {
		return 0, err
	}
	for _, key := range stale {
		if err := k.PostsByPinned.Remove(ctx, key); err != nil {
			return 0, err
		}
	}
	return len(stale), nil
}

// MigrateSentinelBondLimits is part of the v1 -> v2 migration.
// max_sentinel_bond and sentinel_inactivity_unbond_epochs are new params,
// which decode as unset on a running network; it sets them to this build's
// defaults and writes the sentinel's BondedRoleConfig through to x/rep again.
// Bonds already above the cap are left to x/rep's per-epoch sweep, which
// queues the excess for unbonding.
func (k Keeper) MigrateSentinelBondLimits(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// No stored params: nothing to migrate.
		return nil
	}
	if err != nil {
		return err
	}
	defaults := types.DefaultParams()
	params.MaxSentinelBond = reptypes.MigratedMaxRoleBond(defaults.MaxSentinelBond, params.MinSentinelBondInt())
	params.SentinelInactivityUnbondEpochs = defaults.SentinelInactivityUnbondEpochs
	params.CurationReciprocalCooldownEpochs = defaults.CurationReciprocalCooldownEpochs
	params.MaxRewardedCurationsPerEpoch = defaults.MaxRewardedCurationsPerEpoch
	params.MaxRewardedCurationsPerSeason = defaults.MaxRewardedCurationsPerSeason
	if err := k.Params.Set(ctx, params); err != nil {
		return err
	}
	return k.SyncSentinelBondedRoleConfig(ctx, params)
}

// MigratePollMinTrustLevel is part of the v2 -> v3 migration.
// poll_min_trust_level is a new param, and its zero value is a real level
// (TRUST_LEVEL_NEW): unset, any active member could open a member poll. It
// sets the param to this build's default.
func (k Keeper) MigratePollMinTrustLevel(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// No stored params: nothing to migrate.
		return nil
	}
	if err != nil {
		return err
	}
	params.PollMinTrustLevel = types.DefaultPollMinTrustLevel
	return k.Params.Set(ctx, params)
}
