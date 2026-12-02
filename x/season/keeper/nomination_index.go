package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	"sparkdream/x/season/types"
)

// SetNomination writes a nomination and its (season, id) index entry. Every
// nomination write goes through here so per-season walks (the retro phase,
// the list queries) never scan earlier seasons (SEA-04). It also keeps the
// failed-payout retry queue in step (SEA-21), so InitGenesis rebuilds it.
func (k Keeper) SetNomination(ctx context.Context, nom types.Nomination) error {
	if err := k.Nomination.Set(ctx, nom.Id, nom); err != nil {
		return err
	}
	if err := k.NominationsBySeason.Set(ctx, collections.Join(nom.Season, nom.Id)); err != nil {
		return err
	}
	retryKey := collections.Join(nom.Season, nom.Id)
	if payoutOwed(nom) {
		return k.RetroPayoutRetry.Set(ctx, retryKey)
	}
	return k.RetroPayoutRetry.Remove(ctx, retryKey)
}

// payoutOwed reports whether a nomination was awarded a positive retro
// reward that has not been paid and was not abandoned (SEA-21). A zero
// award (too few supporters, withheld, or truncated to zero) is never owed.
func payoutOwed(nom types.Nomination) bool {
	return !nom.Rewarded && !nom.PayoutAbandoned &&
		!nom.RewardAmount.IsNil() && nom.RewardAmount.TruncateInt().IsPositive()
}

// indexNewNomination records a freshly created nomination under its
// (season, content_ref), where Nominate looks for the nomination to support.
func (k Keeper) indexNewNomination(ctx context.Context, nom types.Nomination) error {
	return k.NominationIDByRef.Set(ctx, collections.Join(nom.Season, nom.ContentRef), nom.Id)
}

// unindexNomination reverses indexNewNomination when a nomination is
// pruned.
func (k Keeper) unindexNomination(ctx context.Context, nom types.Nomination) error {
	err := k.NominationIDByRef.Remove(ctx, collections.Join(nom.Season, nom.ContentRef))
	if errors.Is(err, collections.ErrNotFound) {
		return nil
	}
	return err
}

// walkSeasonNominations walks one season's nominations in id order,
// starting strictly after `after` when it is non-zero.
func (k Keeper) walkSeasonNominations(ctx context.Context, season, after uint64, fn func(types.Nomination) (bool, error)) error {
	rng := collections.NewPrefixedPairRange[uint64, uint64](season)
	if after > 0 {
		rng = rng.StartExclusive(after)
	}
	return k.NominationsBySeason.Walk(ctx, rng, func(key collections.Pair[uint64, uint64]) (bool, error) {
		nom, err := k.Nomination.Get(ctx, key.K2())
		if err != nil {
			// Stale index entry; skip.
			return false, nil
		}
		return fn(nom)
	})
}
