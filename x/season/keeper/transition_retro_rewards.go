package keeper

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"

	commontypes "sparkdream/x/common/types"
	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/season/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// processRetroRewardsPhase distributes retroactive rewards to top nominations.
// This runs as a transition phase before the existing snapshot phase.
//
// SEA-04: the phase is batched. Each block refreshes the final conviction of
// up to batchSize of this season's nominations (walking the season index and
// each nomination's own stakes by prefix) and stores it on the nomination.
// The block that exhausts the season's nominations pays out from the stored
// convictions, so the payout reads each nomination once and no stakes.
//
// SEA-01: nominations already marked Rewarded are never paid again, and
// MsgAbortSeasonTransition is refused once this phase has paid out.
func (k Keeper) processRetroRewardsPhase(ctx context.Context, state *types.SeasonTransitionState, batchSize int) (bool, error) {
	season, err := k.Season.Get(ctx)
	if err != nil {
		return false, err
	}

	var after uint64
	if state.LastProcessed != "" {
		after, err = strconv.ParseUint(state.LastProcessed, 10, 64)
		if err != nil {
			return false, fmt.Errorf("invalid retro cursor %q: %w", state.LastProcessed, err)
		}
	}

	processed := 0
	var lastID uint64
	err = k.walkSeasonNominations(ctx, season.Number, after, func(nom types.Nomination) (bool, error) {
		if processed >= batchSize {
			return true, nil
		}
		conviction, err := k.CalculateNominationConviction(ctx, nom)
		if err != nil {
			return true, err
		}
		nom.Conviction = conviction
		if err := k.SetNomination(ctx, nom); err != nil {
			return true, err
		}
		lastID = nom.Id
		processed++
		return false, nil
	})
	if err != nil {
		return false, err
	}
	state.ProcessedCount += commontypes.Saturate[uint64](processed)
	if processed >= batchSize {
		// More may remain; resume after lastID next block.
		state.LastProcessed = strconv.FormatUint(lastID, 10)
		return false, nil
	}

	if err := k.payRetroRewards(ctx, season); err != nil {
		return false, err
	}
	return true, nil
}

// payRetroRewards pays the season's retro-PGF budget across the top
// nominations by the convictions stored in the batched pass.
func (k Keeper) payRetroRewards(ctx context.Context, season types.Season) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	params, err := k.Params.Get(ctx)
	if err != nil {
		return err
	}

	// Collect this season's unpaid nominations
	type nominationWithConviction struct {
		nomination types.Nomination
		conviction math.LegacyDec
	}
	// Order: conviction descending, ties by id for a stable order.
	less := func(a, b nominationWithConviction) bool {
		if !a.conviction.Equal(b.conviction) {
			return a.conviction.GT(b.conviction)
		}
		return a.nomination.Id < b.nomination.Id
	}

	// Keep only the top max_recipients eligible nominations while walking,
	// so the memory and sort cost of this block is bounded by the cap
	// rather than by every nomination of the season (members × max
	// nominations). Each insert is a binary search plus a bounded shift.
	minConviction := params.RetroRewardMinConviction
	maxRecipients := commontypes.Saturate[int](params.RetroRewardMaxRecipients)
	eligible := make([]nominationWithConviction, 0, maxRecipients)
	err = k.walkSeasonNominations(ctx, season.Number, 0, func(nom types.Nomination) (bool, error) {
		if nom.Rewarded {
			return false, nil // SEA-01: paid in an earlier (aborted) run
		}
		if maxRecipients == 0 || !nom.Conviction.GTE(minConviction) {
			return false, nil
		}
		cand := nominationWithConviction{nomination: nom, conviction: nom.Conviction}
		if len(eligible) == maxRecipients && !less(cand, eligible[len(eligible)-1]) {
			return false, nil
		}
		pos := sort.Search(len(eligible), func(i int) bool { return less(cand, eligible[i]) })
		if len(eligible) < maxRecipients {
			eligible = append(eligible, nominationWithConviction{})
		}
		copy(eligible[pos+1:], eligible[pos:len(eligible)-1])
		eligible[pos] = cand
		return false, nil
	})
	if err != nil {
		return err
	}

	// Calculate total conviction for proportional distribution
	totalConviction := math.LegacyZeroDec()
	for _, n := range eligible {
		totalConviction = totalConviction.Add(n.conviction)
	}

	// Calculate activity-based retro PGF budget:
	// budget = ratio * season_initiative_minting, clamped to [effectiveMin, max].
	// When retro_reward_min_stakers_for_full_floor > 0, scale the budget floor
	// linearly by the distinct external stakers on this season's qualifying
	// nominations, so a small Sybil ring cannot sweep 10,000 DREAM in a quiet
	// season. External means outside the qualifying nominations themselves:
	// a staker who is the nominator (the member the reward is paid to) or the
	// recorded content author of any qualifying nomination is not counted.
	// The stake rule already keeps a member off their own nomination; without
	// this, members who nominate each other's content and stake on each
	// other's nominations would count as each other's outside support.
	// SEA-12: the base is DREAM minted for completed initiatives only, not
	// every season mint (staking, referral and jury rewards, or an earlier
	// retro payout).
	effectiveMin := params.RetroRewardBudgetMin
	if params.RetroRewardMinStakersForFullFloor > 0 && effectiveMin.IsPositive() {
		// Prefix-bounded scan over only this season's top eligible nominations
		// (len(eligible) <= max_recipients), O(1) canonical dedup, and immediate
		// early exit once threshold is reached. StakeNomination allows at most
		// one stake per canonical member per nomination and the parties are at
		// most 2 * max_recipients members, so this reads at most
		// max_recipients * (threshold + 2 * max_recipients) entries regardless
		// of history size. The threshold is governance-set (Validate caps it
		// at MaxRetroRewardMinStakersForFullFloor); it is never used to size
		// an allocation.
		threshold := params.RetroRewardMinStakersForFullFloor
		parties := make(map[string]struct{}, 2*len(eligible))
		for _, n := range eligible {
			parties[k.canonical(ctx, n.nomination.Nominator)] = struct{}{}
			if n.nomination.Author != "" {
				parties[k.canonical(ctx, n.nomination.Author)] = struct{}{}
			}
		}
		distinctStakers := make(map[string]struct{})
		for _, n := range eligible {
			if commontypes.Saturate[uint32](len(distinctStakers)) >= threshold {
				break
			}
			if err := k.NominationStake.Walk(ctx, nominationStakeRange(n.nomination.Id), func(_ string, s types.NominationStake) (bool, error) {
				if !s.Amount.IsPositive() {
					return false, nil
				}
				staker := k.canonical(ctx, s.Staker)
				if _, isParty := parties[staker]; isParty {
					return false, nil
				}
				distinctStakers[staker] = struct{}{}
				if commontypes.Saturate[uint32](len(distinctStakers)) >= threshold {
					return true, nil
				}
				return false, nil
			}); err != nil {
				return err
			}
		}
		if count := commontypes.Saturate[uint32](len(distinctStakers)); count < threshold {
			effectiveMin = effectiveMin.MulRaw(int64(count)).QuoRaw(int64(threshold))
		}
	}

	var budget math.LegacyDec
	if k.late.repKeeper != nil {
		seasonMinted, getErr := k.late.repKeeper.GetSeasonInitiativeRewardsMinted(ctx)
		if getErr != nil {
			sdk.UnwrapSDKContext(ctx).Logger().Error("GetSeasonInitiativeRewardsMinted failed", "err", getErr)
		}
		rawBudget := params.RetroRewardBudgetRatio.MulInt(seasonMinted)
		budgetInt := rawBudget.TruncateInt()
		// Clamp to [effectiveMin, max]
		if budgetInt.LT(effectiveMin) {
			budgetInt = effectiveMin
		}
		if budgetInt.GT(params.RetroRewardBudgetMax) {
			budgetInt = params.RetroRewardBudgetMax
		}
		budget = math.LegacyNewDecFromInt(budgetInt)
	} else {
		budget = math.LegacyNewDecFromInt(effectiveMin) // fallback
	}

	// Distribute rewards. One member receives at most
	// retro_reward_max_recipient_share of the budget across all of their
	// nominations; what the cap withholds is paid to nobody and never
	// minted, so a quiet season's budget floor cannot go to one nominator.
	recipientCap, capped := retroRecipientCap(params, budget)
	type paidRecipient struct {
		addr string
		paid math.LegacyDec
	}
	var paid []paidRecipient // at most max_recipients entries
	if totalConviction.IsPositive() && len(eligible) > 0 {
		for _, n := range eligible {
			// reward_i = budget * (conviction_i / total_conviction)
			share := n.conviction.Quo(totalConviction)
			reward := budget.Mul(share)
			if capped {
				// eligible is ordered by conviction, so a member's
				// strongest nominations are paid first.
				idx := -1
				for i := range paid {
					if k.sameMember(ctx, paid[i].addr, n.nomination.Nominator) {
						idx = i
						break
					}
				}
				if idx < 0 {
					paid = append(paid, paidRecipient{addr: n.nomination.Nominator, paid: math.LegacyZeroDec()})
					idx = len(paid) - 1
				}
				if left := recipientCap.Sub(paid[idx].paid); reward.GT(left) {
					reward = left
				}
				paid[idx].paid = paid[idx].paid.Add(reward)
			}

			nom := n.nomination
			nom.RewardAmount = reward
			nom.Conviction = n.conviction
			if !reward.TruncateInt().IsPositive() {
				// A deliberate zero (the share truncates to nothing) is not
				// a failure and is never retried (SEA-21).
				nom.Rewarded = false
				if err := k.SetNomination(ctx, nom); err != nil {
					return err
				}
				sdkCtx.EventManager().EmitEvent(sdk.NewEvent("retro_reward_zero",
					sdk.NewAttribute("season", fmt.Sprintf("%d", season.Number)),
					sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", nom.Id)),
					sdk.NewAttribute("reward_amount", reward.String()),
				))
				continue
			}
			if err := k.attemptRetroPayout(ctx, nom); err != nil {
				return err
			}
		}
	}

	return nil
}

// retroRecipientCap is the most one member may receive from a season's retro
// PGF budget. ok is false when there is no cap (share unset or zero).
func retroRecipientCap(params types.Params, budget math.LegacyDec) (limit math.LegacyDec, ok bool) {
	share := params.RetroRewardMaxRecipientShare
	if share.IsNil() || !share.IsPositive() {
		return math.LegacyZeroDec(), false
	}
	return budget.Mul(share), true
}

// MaxRetroPayoutAttempts bounds how often a failed retro-PGF payout is
// tried: once at the payout block, then once per epoch from the
// BeginBlocker until it is paid or abandoned (SEA-21).
const MaxRetroPayoutAttempts = 10

// maxRetroRetriesPerBlock bounds the retries processed in one block.
const maxRetroRetriesPerBlock = 10

// attemptRetroPayout pays nom.RewardAmount (truncated) to the nominator.
//
// SEA-21: the payment runs in its own cache context and commits only on
// success, so a mint that fails after a treasury draw never leaves a
// partial, unrecorded credit. On failure the nomination records the
// attempt and stays in RetroPayoutRetry (SetNomination keeps the queue);
// after MaxRetroPayoutAttempts it is abandoned with an event. Only a
// store error writing season state is returned.
func (k Keeper) attemptRetroPayout(ctx context.Context, nom types.Nomination) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	rewardInt := nom.RewardAmount.TruncateInt()

	var treasuryPaid, minted math.Int
	var payErr error
	if k.late.repKeeper == nil {
		payErr = errors.New("rep keeper not wired")
	} else if addr, err := k.addressCodec.StringToBytes(nom.Nominator); err != nil {
		payErr = err
	} else {
		cacheCtx, write := sdkCtx.CacheContext()
		treasuryPaid, minted, payErr = k.late.repKeeper.PayRetroPgfReward(cacheCtx, addr, rewardInt)
		if payErr == nil {
			write()
		}
	}

	if payErr != nil {
		nom.PayoutAttempts++
		abandoned := nom.PayoutAttempts >= MaxRetroPayoutAttempts
		nom.PayoutAbandoned = abandoned
		if err := k.SetNomination(ctx, nom); err != nil {
			return err
		}
		sdkCtx.Logger().Error("failed to pay DREAM for retro reward",
			"nomination_id", nom.Id, "nominator", nom.Nominator,
			"amount", rewardInt.String(), "attempt", nom.PayoutAttempts, "error", payErr)
		evType := "retro_reward_mint_failed"
		if abandoned {
			evType = "retro_reward_abandoned"
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(evType,
			sdk.NewAttribute("season", fmt.Sprintf("%d", nom.Season)),
			sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", nom.Id)),
			sdk.NewAttribute("recipient", nom.Nominator),
			sdk.NewAttribute("content_ref", nom.ContentRef),
			sdk.NewAttribute("reward_amount", nom.RewardAmount.String()),
			sdk.NewAttribute("attempt", fmt.Sprintf("%d", nom.PayoutAttempts)),
			sdk.NewAttribute("reason", payErr.Error()),
		))
		return nil
	}

	nom.Rewarded = true
	if err := k.SetNomination(ctx, nom); err != nil {
		return err
	}
	record := types.RetroRewardRecord{
		Season:             nom.Season,
		NominationId:       nom.Id,
		Recipient:          nom.Nominator,
		ContentRef:         nom.ContentRef,
		Conviction:         nom.Conviction,
		RewardAmount:       nom.RewardAmount,
		DistributedAtBlock: sdkCtx.BlockHeight(),
	}
	if err := k.RetroRewardRecord.Set(ctx, fmt.Sprintf("%d/%d", nom.Season, nom.Id), record); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"retro_reward_distributed",
			sdk.NewAttribute("season", fmt.Sprintf("%d", nom.Season)),
			sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", nom.Id)),
			sdk.NewAttribute("recipient", nom.Nominator),
			sdk.NewAttribute("content_ref", nom.ContentRef),
			sdk.NewAttribute("reward_amount", nom.RewardAmount.String()),
			sdk.NewAttribute("treasury_paid", treasuryPaid.String()),
			sdk.NewAttribute("minted", minted.String()),
			sdk.NewAttribute("conviction", nom.Conviction.String()),
			sdk.NewAttribute("attempt", fmt.Sprintf("%d", nom.PayoutAttempts+1)),
		),
	)
	return nil
}

// retryRetroPayouts retries queued failed payouts (SEA-21): only on epoch
// boundaries (the x/rep mint ceiling is per epoch), never while a season
// transition runs, at most maxRetroRetriesPerBlock per block, each in its
// own cache context.
func (k Keeper) retryRetroPayouts(ctx context.Context) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	params, err := k.Params.Get(ctx)
	if err != nil || params.EpochBlocks <= 0 || sdkCtx.BlockHeight()%params.EpochBlocks != 0 {
		return
	}
	if st, err := k.SeasonTransitionState.Get(ctx); err == nil && st.Phase != types.TransitionPhase_TRANSITION_PHASE_UNSPECIFIED {
		return
	}
	var due []collections.Pair[uint64, uint64]
	if err := k.RetroPayoutRetry.Walk(ctx, nil, func(key collections.Pair[uint64, uint64]) (bool, error) {
		due = append(due, key)
		return len(due) >= maxRetroRetriesPerBlock, nil
	}); err != nil {
		sdkCtx.Logger().Error("failed to walk retro payout retries", "error", err)
		return
	}
	for _, key := range due {
		nom, err := k.Nomination.Get(ctx, key.K2())
		if err != nil || !payoutOwed(nom) {
			if err := k.RetroPayoutRetry.Remove(ctx, key); err != nil {
				sdk.UnwrapSDKContext(ctx).Logger().Error("retryRetroPayouts: RetroPayoutRetry.Remove failed", "err", err)
			}
			continue
		}
		cacheCtx, write := sdkCtx.CacheContext()
		if err := k.attemptRetroPayout(cacheCtx, nom); err != nil {
			sdkCtx.Logger().Error("retro payout retry failed", "nomination_id", nom.Id, "error", err)
			continue
		}
		write()
	}
}

// processReturnNominationStakesPhase returns all nomination stakes to stakers.
// Uses a cursor (state.LastProcessed) to stream stakes without loading all into memory.
//
// Stakes on nominations from earlier seasons (strays left by an unlock that
// failed in an earlier transition) are returned too, so nothing stays
// locked past one extra season (SEA-13).
//
// SEA-17: an unlock failure is never reported as a return. When x/rep says
// the lock is already gone (the staker was zeroed or no longer exists, so
// the DREAM was burned with them) the record is deleted; any other error
// keeps the record for the next transition and emits
// nomination_stake_return_failed.
func (k Keeper) processReturnNominationStakesPhase(ctx context.Context, state *types.SeasonTransitionState, batchSize int) (bool, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	season, err := k.Season.Get(ctx)
	if err != nil {
		return false, err
	}

	processed := 0
	var lastKey string

	err = k.NominationStake.Walk(ctx, cursorAfter(state.LastProcessed), func(key string, stake types.NominationStake) (bool, error) {
		lastKey = key
		// Check if this stake belongs to a nomination in this or an earlier season
		nom, nomErr := k.Nomination.Get(ctx, stake.NominationId)
		if nomErr != nil {
			// Nomination not found — clean up orphaned stake
			if err := k.NominationStake.Remove(ctx, key); err != nil {
				sdk.UnwrapSDKContext(ctx).Logger().Error("processReturnNominationStakesPhase: NominationStake.Remove failed", "err", err)
			}
			return false, nil
		}
		if nom.Season > season.Number {
			return false, nil
		}

		// Return the stake
		returned := true
		var failReason string
		if k.late.repKeeper != nil {
			addr, addrErr := k.addressCodec.StringToBytes(stake.Staker)
			if addrErr == nil {
				amountInt := stake.Amount.TruncateInt()
				if amountInt.IsPositive() {
					if uErr := k.late.repKeeper.UnlockDREAM(ctx, addr, amountInt); uErr != nil {
						returned = false
						failReason = uErr.Error()
						if lockGone(uErr) {
							// Nothing left to return; drop the stale record.
							if err := k.NominationStake.Remove(ctx, key); err != nil {
								sdk.UnwrapSDKContext(ctx).Logger().Error("processReturnNominationStakesPhase: NominationStake.Remove failed", "err", err)
							}
						}
					}
				}
			}
		}

		if returned {
			if err := k.NominationStake.Remove(ctx, key); err != nil {
				sdk.UnwrapSDKContext(ctx).Logger().Error("processReturnNominationStakesPhase: NominationStake.Remove failed", "err", err)
			}
			sdkCtx.EventManager().EmitEvent(
				sdk.NewEvent(
					"nomination_stake_returned",
					sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", stake.NominationId)),
					sdk.NewAttribute("staker", stake.Staker),
					sdk.NewAttribute("amount", stake.Amount.String()),
				),
			)
		} else {
			sdkCtx.Logger().Error("failed to return nomination stake",
				"nomination_id", stake.NominationId, "staker", stake.Staker, "error", failReason)
			sdkCtx.EventManager().EmitEvent(
				sdk.NewEvent(
					"nomination_stake_return_failed",
					sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", stake.NominationId)),
					sdk.NewAttribute("staker", stake.Staker),
					sdk.NewAttribute("amount", stake.Amount.String()),
					sdk.NewAttribute("reason", failReason),
				),
			)
		}

		processed++
		state.ProcessedCount++

		// Stop after processing batchSize stakes
		if processed >= batchSize {
			return true, nil // stop iteration
		}
		return false, nil
	})
	if err != nil {
		return false, err
	}

	// Update cursor for next batch
	if lastKey != "" {
		state.LastProcessed = lastKey
	}

	// If we processed fewer than batchSize, we've exhausted the iterator
	return processed < batchSize, nil
}

// lockGone reports whether an UnlockDREAM error means the locked DREAM no
// longer exists (the member was zeroed, which burns staked DREAM, or the
// member record is gone), as opposed to a transient or store failure.
func lockGone(err error) bool {
	return errors.Is(err, reptypes.ErrInsufficientStake) || errors.Is(err, reptypes.ErrMemberNotFound)
}
