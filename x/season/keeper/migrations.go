package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/season/types"
)

// MigrateRetroRecipientShare is the v1 -> v2 migration.
// retro_reward_max_recipient_share is a new param, which decodes as unset on
// a running network (read as no cap); it sets the param to this build's
// default.
func (k Keeper) MigrateRetroRecipientShare(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// No stored params: nothing to migrate.
		return nil
	}
	if err != nil {
		return err
	}
	params.RetroRewardMaxRecipientShare = types.DefaultRetroRewardMaxRecipientShare
	params.RetroRewardMinStakersForFullFloor = types.DefaultRetroRewardMinStakersForFullFloor
	return k.Params.Set(ctx, params)
}

// MigrateNominationSupport is the v2 -> v3 migration: nominations became
// one member, one voice (docs/x-season-spec.md "Retroactive Public Goods
// Funding").
//
//   - Every DREAM stake on a nomination is unlocked back to its staker and
//     its record removed. A stake whose lock is already gone (the staker was
//     zeroed) is dropped. A stake that cannot be returned for any other
//     reason never stops the upgrade: its record is kept, so the DREAM can
//     still be traced and returned later, and nomination_stake_return_failed
//     is emitted. The staker's support itself is not carried over: only the
//     nominator's is (below), so the upgrade is best applied outside a
//     nomination window.
//   - The (season, content_ref) set becomes a map to the nomination id.
//   - The per-member nomination counts now count support records, so they
//     are rebuilt: each nomination of the current season gets its
//     nominator's support, under the same rules a new nomination follows
//     (a nominator who is no longer an active member, or whom the rules
//     refuse, leaves the nomination without it).
//     Members who had only staked hold nothing and may nominate again.
//   - retro_reward_min_supporters and xp_nomination are new params, which
//     decode as zero; nomination_min_trust_level moves from ESTABLISHED to
//     PROVISIONAL where the network still holds the old default.
//
// A nomination already awarded but not yet paid keeps no payee and is paid
// to its nominator, as it was awarded.
//
// The same migration retires the season username: see the first step.
func (k Keeper) MigrateNominationSupport(ctx context.Context) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// The season username is retired (a member's handle is their x/name
	// primary name): drop its index. The usernames themselves were claimed
	// in x/name and stay there as names their members own. The username
	// fields of stored profiles and params are no longer decoded and go
	// with each record's next write.
	if err := k.LegacyUsernameOwner.Clear(ctx, nil); err != nil {
		return err
	}

	// Params.
	params, err := k.Params.Get(ctx)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	hasParams := err == nil
	if hasParams {
		params.RetroRewardMinSupporters = types.DefaultRetroRewardMinSupporters
		params.XpNomination = types.DefaultXpNomination
		if params.NominationMinTrustLevel == types.LegacyNominationMinTrustLevel {
			params.NominationMinTrustLevel = types.DefaultNominationMinTrustLevel
		}
		if err := k.Params.Set(ctx, params); err != nil {
			return err
		}
	}

	// Return the stakes.
	var stakes []types.NominationStake
	var stakeKeys []string
	if err := k.NominationStake.Walk(ctx, nil, func(key string, st types.NominationStake) (bool, error) {
		stakeKeys = append(stakeKeys, key)
		stakes = append(stakes, st)
		return false, nil
	}); err != nil {
		return err
	}
	for i, st := range stakes {
		if failure := k.returnLegacyNominationStake(sdkCtx, st); failure != "" {
			// Never halt the upgrade over one stake: keep the record and
			// say so.
			sdkCtx.Logger().Error("failed to return nomination stake at the v3 migration",
				"nomination_id", st.NominationId, "staker", st.Staker, "amount", st.Amount.String(), "error", failure)
			sdkCtx.EventManager().EmitEvent(sdk.NewEvent("nomination_stake_return_failed",
				sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", st.NominationId)),
				sdk.NewAttribute("staker", st.Staker),
				sdk.NewAttribute("amount", st.Amount.String()),
				sdk.NewAttribute("reason", failure),
			))
			continue
		}
		if err := commontypes.RemoveIndexed(ctx, k.NominationStake, stakeKeys[i]); err != nil {
			return err
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent("nomination_stake_returned",
			sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", st.NominationId)),
			sdk.NewAttribute("staker", st.Staker),
			sdk.NewAttribute("amount", st.Amount.String()),
		))
	}

	// Old derived state.
	if err := k.NominationsByRef.Clear(ctx, nil); err != nil {
		return err
	}
	if err := k.NominationCountBy.Clear(ctx, nil); err != nil {
		return err
	}

	season, err := k.Season.Get(ctx)
	currentSeason := uint64(0)
	if err == nil {
		currentSeason = season.Number
	} else if !errors.Is(err, collections.ErrNotFound) {
		return err
	}

	// A season whose retro rewards were already paid (an upgrade applied in
	// the middle of a transition) is settled: its nominations get the new
	// index and nothing else.
	open, err := k.nominationsOpen(ctx, currentSeason)
	if err != nil {
		return err
	}

	var noms []types.Nomination
	if err := k.Nomination.Walk(ctx, nil, func(_ uint64, nom types.Nomination) (bool, error) {
		noms = append(noms, nom)
		return false, nil
	}); err != nil {
		return err
	}
	for _, nom := range noms {
		if err := k.indexNewNomination(ctx, nom); err != nil {
			return err
		}
		if !hasParams || !open || nom.Season != currentSeason || nom.Rewarded || payoutOwed(nom) {
			continue
		}
		// Re-read: an earlier nomination's support may have moved this
		// one's count (traded support).
		cur, err := k.Nomination.Get(ctx, nom.Id)
		if err != nil {
			return err
		}
		// An open nomination names its author by canonical address, as
		// MsgNominate opens it: a pre-v3 author may be a key left outside
		// the dedup horizon, which the support rules no longer see. Saved
		// whether or not the nominator's support is added below, since
		// every later support record copies this author.
		if cur.Author != "" {
			if canon := k.canonical(ctx, cur.Author); canon != cur.Author {
				cur.Author = canon
				if err := k.SetNomination(ctx, cur); err != nil {
					return err
				}
			}
		}
		// Only a member who could nominate today becomes a supporter: a
		// nominator zeroed since has no voice, and the zeroing hook will
		// not run for them again.
		if !k.isActiveMemberAddr(ctx, nom.Nominator) {
			continue
		}
		cacheCtx, write := sdkCtx.CacheContext()
		// The nominator's support is recorded under their canonical
		// address too, for the same reason.
		if _, sErr := k.addSupport(cacheCtx, &cur, k.canonical(ctx, cur.Nominator), params.MaxNominationsPerMember); sErr != nil {
			// The rules refuse this nominator (one hop from the author, a
			// second nomination of the same author, over the limit). The
			// nomination stays open for others to support. Anything else
			// is a store failure and stops the upgrade.
			if errors.Is(sErr, types.ErrNominationNotIndependent) || errors.Is(sErr, types.ErrAuthorAlreadyNominated) ||
				errors.Is(sErr, types.ErrMaxNominationsReached) || errors.Is(sErr, types.ErrAlreadyNominated) {
				continue
			}
			return sErr
		}
		if err := k.SetNomination(cacheCtx, cur); err != nil {
			return err
		}
		write()
	}
	return nil
}

// returnLegacyNominationStake unlocks one pre-v3 nomination stake back to
// its staker, in its own cache context so a failed unlock leaves nothing
// half written. It returns "" when the stake is settled (returned, or its
// lock already gone with a zeroed staker) and the reason otherwise.
func (k Keeper) returnLegacyNominationStake(ctx sdk.Context, st types.NominationStake) string {
	amount := st.Amount.TruncateInt()
	if !amount.IsPositive() {
		return ""
	}
	if k.late.repKeeper == nil {
		return "reputation module not available"
	}
	addr, err := k.addressCodec.StringToBytes(st.Staker)
	if err != nil {
		return "invalid staker address: " + err.Error()
	}
	cacheCtx, write := ctx.CacheContext()
	if err := k.late.repKeeper.UnlockDREAM(cacheCtx, addr, amount); err != nil {
		if lockGone(err) {
			return ""
		}
		return err.Error()
	}
	write()
	return ""
}

// MigrateSeasonRescale is part of the v1 -> v2 migration: it applies this
// build's season rescale, if the network has one (reptypes.SeasonRescale;
// the testnet moves from 7.5-day to five-week seasons). A no-op elsewhere.
func (k Keeper) MigrateSeasonRescale(ctx context.Context) error {
	rescale, ok := reptypes.SeasonRescaleForUpgrade()
	if !ok {
		return nil
	}
	return k.ApplySeasonRescale(ctx, rescale)
}

// ApplySeasonRescale writes the x/season side of a season rescale:
// season_duration_epochs, replaced only while the stored value is still the
// From value, so a duration governance already changed is kept.
//
// The param sizes the next season when it is created at the end of a
// transition. The season already running keeps its end block.
func (k Keeper) ApplySeasonRescale(ctx context.Context, r reptypes.SeasonRescale) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if r.ToSeasonDurationEpochs <= 0 || params.SeasonDurationEpochs != r.FromSeasonDurationEpochs {
		return nil
	}
	params.SeasonDurationEpochs = r.ToSeasonDurationEpochs
	// The longest a season can now run must still fit x/rep's alias dedup
	// horizon; a build that rescales without widening the horizon fails here
	// instead of storing params every later update would be refused against.
	if err := params.Validate(); err != nil {
		return err
	}
	return k.Params.Set(ctx, params)
}

// GetCurrentSeasonNumber returns the active season's number (0 if not set).
// Consumed optionally by x/forum for per-season curation caps.
func (k Keeper) GetCurrentSeasonNumber(ctx context.Context) (uint64, error) {
	season, err := k.Season.Get(ctx)
	if err != nil {
		return 0, err
	}
	return season.Number, nil
}
