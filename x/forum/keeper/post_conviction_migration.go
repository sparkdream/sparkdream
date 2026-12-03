package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"

	reptypes "sparkdream/x/rep/types"

	"sparkdream/x/forum/types"
)

// MigratePostConvictionStakes is the v2 -> v3 migration. It retires forum's
// own "back author" stake (PostConvictionStake): backing a post is now the
// x/rep content conviction stake, which earns the author reputation under
// x/rep's rules (docs/x-rep-spec.md, "Content reputation").
//
// For every stored stake it
//   - unlocks the DREAM still locked behind it, in full and whatever lock
//     time was left (a stake already released, or closed when its staker was
//     zeroed, holds no lock);
//   - adds the reputation the stake credited the post's author, per tag, to
//     x/rep's per-content record, so a hide that stands on the post after
//     the upgrade still takes it back. Only for a stake still to be settled
//     (in the active or the released index): one a standing hide already
//     slashed had that reputation taken back then. x/rep bounds what it
//     adopts by what the author holds this season;
//   - deletes the record.
//
// A post whose stood hide was still being settled against its stakes
// (StakeSlashQueue) has that reputation taken back here; its remaining
// stakes are returned without the staker slash, which the new design does
// not have. The migration then clears every collection of the mechanism and
// rewrites the params, dropping the five removed values from the store.
//
// A stake that cannot be unlocked or carried over is logged and removed all
// the same: an upgrade must not halt on one record. It reads no x/rep
// params, so it does not depend on x/rep's own migration having run.
func (k Keeper) MigratePostConvictionStakes(ctx context.Context) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	legacy := k.legacyPostConvictionStore()
	stakes, slashQueue := legacy.stakes, legacy.slashQueue

	// Posts whose stood hide was still being settled, with the author the
	// reputation is taken from (the post itself may be gone).
	queued := make(map[uint64]string)
	var queuedOrder []uint64
	if err := slashQueue.Walk(ctx, nil, func(postID uint64, author string) (bool, error) {
		queued[postID] = author
		queuedOrder = append(queuedOrder, postID)
		return false, nil
	}); err != nil {
		return err
	}

	var all []types.PostConvictionStake
	if err := stakes.Walk(ctx, nil, func(_ uint64, stake types.PostConvictionStake) (bool, error) {
		all = append(all, stake)
		return false, nil
	}); err != nil {
		return err
	}

	// A stake that is still to be settled sits in one of two indexes: active
	// by post, or released by post. A record in neither was already slashed
	// by a hide that stood (the reputation it had credited was taken back
	// then; the record was only never collected), so its reputation must
	// not be carried over: that would deduct it a second time for a post
	// still in the slash queue, and leave a record for a post long gone.
	indexed := make(map[uint64]bool, len(all))
	releasedIndexed := make(map[uint64]bool)
	if err := legacy.byPost.Walk(ctx, nil, func(key collections.Pair[uint64, uint64]) (bool, error) {
		indexed[key.K2()] = true
		return false, nil
	}); err != nil {
		return err
	}
	if err := legacy.releasedByPost.Walk(ctx, nil, func(key collections.Pair[uint64, uint64]) (bool, error) {
		indexed[key.K2()] = true
		releasedIndexed[key.K2()] = true
		return false, nil
	}); err != nil {
		return err
	}

	unlocked := 0
	unlockedTotal := math.ZeroInt()
	for _, stake := range all {
		// Return the DREAM of a stake that still holds its lock: one never
		// released, or one a slash closed without managing to unlock what
		// was left (marked released with an amount, in no index; a stake its
		// staker released, or closed when the staker was zeroed, is in the
		// released index and holds no lock).
		holdsLock := !stake.Released || !releasedIndexed[stake.Id]
		if holdsLock && !stake.Amount.IsNil() && stake.Amount.IsPositive() && k.repKeeper != nil {
			stakerBytes, err := k.addressCodec.StringToBytes(stake.Staker)
			if err == nil {
				err = k.repKeeper.UnlockDREAM(ctx, sdk.AccAddress(stakerBytes), stake.Amount)
			}
			if err != nil {
				sdkCtx.Logger().Error("forum v3: post conviction stake could not be unlocked",
					"stake_id", stake.Id, "staker", stake.Staker, "amount", stake.Amount.String(), "error", err)
			} else {
				unlocked++
				unlockedTotal = unlockedTotal.Add(stake.Amount)
			}
		}

		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
			"post_conviction_stake_retired",
			sdk.NewAttribute("stake_id", fmt.Sprintf("%d", stake.Id)),
			sdk.NewAttribute("post_id", fmt.Sprintf("%d", stake.PostId)),
			sdk.NewAttribute("staker", stake.Staker),
			sdk.NewAttribute("amount", stake.Amount.String()),
			sdk.NewAttribute("released", fmt.Sprintf("%t", stake.Released)),
		))
	}

	// Carry the reputation each stake credited into its post's record, the
	// posts whose hide already stood first: x/rep bounds what it adopts by
	// what the author holds in the tag, so a live post adopted earlier could
	// claim the headroom a queued post is about to have taken back.
	isQueued := func(stake types.PostConvictionStake) bool {
		_, ok := queued[stake.PostId]
		return ok
	}
	for _, stake := range all {
		if indexed[stake.Id] && isQueued(stake) {
			k.adoptStakeRep(ctx, stake, queued)
		}
	}

	// The hide on these posts already stood: take the reputation back now.
	if k.repKeeper != nil {
		for _, postID := range queuedOrder {
			if err := k.repKeeper.ClawBackContentRep(ctx, reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT, postID); err != nil {
				sdkCtx.Logger().Error("forum v3: content reputation clawback failed for a queued post",
					"post_id", postID, "error", err)
			}
		}
	}

	// Then the stakes on every other post.
	for _, stake := range all {
		if indexed[stake.Id] && !isQueued(stake) {
			k.adoptStakeRep(ctx, stake, queued)
		}
	}

	// Drop everything the mechanism kept.
	if err := legacy.clear(ctx); err != nil {
		return err
	}

	// Rewrite the params: the five removed fields are still in the stored
	// bytes until the params are written again.
	params, err := k.Params.Get(ctx)
	if err == nil {
		if err := k.Params.Set(ctx, params); err != nil {
			return err
		}
	} else if !errors.Is(err, collections.ErrNotFound) {
		return err
	}

	sdkCtx.Logger().Info("forum v3: retired post conviction stakes",
		"stakes", len(all), "unlocked", unlocked, "unlocked_udream", unlockedTotal.String(), "queued_posts", len(queuedOrder))
	return nil
}

// legacyPostConvictionStore is the retired mechanism's collections, opened
// at their old prefixes. They are not part of the keeper's schema any more.
type legacyPostConvictionStore struct {
	stakes         collections.Map[uint64, types.PostConvictionStake]
	stakeSeq       collections.Item[uint64]
	byPost         collections.KeySet[collections.Pair[uint64, uint64]]
	byStaker       collections.KeySet[collections.Pair[string, uint64]]
	releasedByPost collections.KeySet[collections.Pair[uint64, uint64]]
	releasedGc     collections.KeySet[collections.Pair[int64, uint64]]
	slashQueue     collections.Map[uint64, string]
	accrualCursor  collections.Item[uint64]
	// The counter values are never decoded, only removed.
	repCounters collections.Map[collections.Pair[string, string], []byte]
}

func (k Keeper) legacyPostConvictionStore() legacyPostConvictionStore {
	sb := collections.NewSchemaBuilder(k.storeService)
	return legacyPostConvictionStore{
		stakes: collections.NewMap(sb, types.LegacyPostConvictionStakeKey, "legacyPostConvictionStake",
			collections.Uint64Key, codec.CollValue[types.PostConvictionStake](k.cdc)),
		stakeSeq: collections.NewItem(sb, types.LegacyPostConvictionStakeSeqKey, "legacyPostConvictionStakeSeq", collections.Uint64Value),
		byPost: collections.NewKeySet(sb, types.LegacyPostConvictionStakesByPostKey, "legacyPostConvictionStakesByPost",
			collections.PairKeyCodec(collections.Uint64Key, collections.Uint64Key)),
		byStaker: collections.NewKeySet(sb, types.LegacyPostConvictionStakesByStakerKey, "legacyPostConvictionStakesByStaker",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key)),
		releasedByPost: collections.NewKeySet(sb, types.LegacyReleasedStakesByPostKey, "legacyReleasedStakesByPost",
			collections.PairKeyCodec(collections.Uint64Key, collections.Uint64Key)),
		releasedGc: collections.NewKeySet(sb, types.LegacyReleasedStakeGcKey, "legacyReleasedStakeGc",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		slashQueue: collections.NewMap(sb, types.LegacyStakeSlashQueueKey, "legacyStakeSlashQueue",
			collections.Uint64Key, collections.StringValue),
		accrualCursor: collections.NewItem(sb, types.LegacyPostConvictionAccrualCursorKey, "legacyPostConvictionAccrualCursor", collections.Uint64Value),
		repCounters: collections.NewMap(sb, types.LegacyForumRepEpochCounterKey, "legacyForumRepEpochCounter",
			collections.PairKeyCodec(collections.StringKey, collections.StringKey), collections.BytesValue),
	}
}

// clear removes every record of the retired mechanism.
func (l legacyPostConvictionStore) clear(ctx context.Context) error {
	if err := l.stakes.Clear(ctx, nil); err != nil {
		return err
	}
	if err := l.byPost.Clear(ctx, nil); err != nil {
		return err
	}
	if err := l.byStaker.Clear(ctx, nil); err != nil {
		return err
	}
	if err := l.releasedByPost.Clear(ctx, nil); err != nil {
		return err
	}
	if err := l.releasedGc.Clear(ctx, nil); err != nil {
		return err
	}
	if err := l.slashQueue.Clear(ctx, nil); err != nil {
		return err
	}
	if err := l.repCounters.Clear(ctx, nil); err != nil {
		return err
	}
	if err := l.stakeSeq.Remove(ctx); err != nil {
		return err
	}
	return l.accrualCursor.Remove(ctx)
}

// adoptStakeRep adds the reputation a retired stake credited its post's
// author to x/rep's record for the post. The author is the post's, or for a
// post already gone the one its pending slash recorded. Best effort.
func (k Keeper) adoptStakeRep(ctx context.Context, stake types.PostConvictionStake, queued map[uint64]string) {
	if k.repKeeper == nil || len(stake.AccruedRepPerTag) == 0 {
		return
	}
	author := queued[stake.PostId]
	if post, err := k.Post.Get(ctx, stake.PostId); err == nil && post.Author != "" {
		author = post.Author
	}
	if author == "" || k.isAnonymous(author) {
		return
	}
	amounts := make(map[string]math.LegacyDec, len(stake.AccruedRepPerTag))
	for tag, raw := range stake.AccruedRepPerTag {
		amount, err := math.LegacyNewDecFromStr(raw)
		if err != nil || !amount.IsPositive() {
			continue
		}
		amounts[tag] = amount
	}
	if len(amounts) == 0 {
		return
	}
	if err := k.repKeeper.AdoptContentRep(ctx, reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT, stake.PostId, author, amounts); err != nil {
		sdk.UnwrapSDKContext(ctx).Logger().Error("forum v3: stake reputation could not be carried over",
			"stake_id", stake.Id, "post_id", stake.PostId, "error", err)
	}
}
