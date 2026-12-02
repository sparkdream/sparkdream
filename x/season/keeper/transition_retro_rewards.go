package keeper

import (
	"context"
	"errors"
	"fmt"
	"sort"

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
// Each nomination already carries its counted supporters (kept in step by
// Nominate, WithdrawNomination and the zeroing hook), so the phase is one
// block: it reads the season's nominations once and pays out.
//
// SEA-01: nominations already marked Rewarded are never paid again, and
// MsgAbortSeasonTransition is refused once this phase has paid out.
func (k Keeper) processRetroRewardsPhase(ctx context.Context, state *types.SeasonTransitionState, _ int) (bool, error) {
	season, err := k.Season.Get(ctx)
	if err != nil {
		return false, err
	}
	if err := k.payRetroRewards(ctx, season); err != nil {
		return false, err
	}
	// The phase's item count was taken when it began; no second walk.
	state.ProcessedCount = state.TotalCount
	return true, nil
}

// retroPayee is the member a nomination's reward goes to: the content's
// author. A nomination with no recorded author (stored before the author
// field existed) pays its nominator.
func retroPayee(nom types.Nomination) string {
	if nom.Author != "" {
		return nom.Author
	}
	return nom.Nominator
}

// payRetroRewards pays the season's retro-PGF budget across the top
// nominations by counted supporters, to each nomination's author.
func (k Keeper) payRetroRewards(ctx context.Context, season types.Season) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	params, err := k.Params.Get(ctx)
	if err != nil {
		return err
	}

	// Order: counted supporters descending, ties by id for a stable order.
	less := func(a, b types.Nomination) bool {
		if a.SupporterCount != b.SupporterCount {
			return a.SupporterCount > b.SupporterCount
		}
		return a.Id < b.Id
	}

	// Keep only the top max_recipients eligible nominations while walking,
	// so the memory and sort cost of this block is bounded by the cap
	// rather than by every nomination of the season. Each insert is a
	// binary search plus a bounded shift.
	minSupporters := uint64(params.RetroRewardMinSupporters)
	if minSupporters == 0 {
		// A nomination nobody's support counts for is never rewarded.
		minSupporters = 1
	}
	maxRecipients := commontypes.Saturate[int](params.RetroRewardMaxRecipients)
	eligible := make([]types.Nomination, 0, maxRecipients)
	err = k.walkSeasonNominations(ctx, season.Number, 0, func(nom types.Nomination) (bool, error) {
		if nom.Rewarded {
			return false, nil // SEA-01: paid in an earlier (aborted) run
		}
		if maxRecipients == 0 || nom.SupporterCount < minSupporters {
			return false, nil
		}
		if len(eligible) == maxRecipients && !less(nom, eligible[len(eligible)-1]) {
			return false, nil
		}
		pos := sort.Search(len(eligible), func(i int) bool { return less(nom, eligible[i]) })
		if len(eligible) < maxRecipients {
			eligible = append(eligible, types.Nomination{})
		}
		copy(eligible[pos+1:], eligible[pos:len(eligible)-1])
		eligible[pos] = nom
		return false, nil
	})
	if err != nil {
		return err
	}

	// Total counted supporters for proportional distribution
	var totalSupporters uint64
	for _, n := range eligible {
		totalSupporters += n.SupporterCount
	}

	// Calculate activity-based retro PGF budget:
	// budget = ratio * season_initiative_minting, clamped to [effectiveMin, max].
	// When retro_reward_min_stakers_for_full_floor > 0, scale the budget floor
	// linearly by the distinct outside supporters of this season's qualifying
	// nominations, so a small ring cannot sweep 10,000 DREAM in a quiet
	// season. Outside means: the support counts, and the supporter is not
	// the author of any qualifying nomination. Without the second part,
	// authors who support each other's content in a circle would count as
	// each other's outside support.
	// SEA-12: the base is DREAM minted for completed initiatives only, not
	// every season mint (staking, referral and jury rewards, or an earlier
	// retro payout).
	effectiveMin := params.RetroRewardBudgetMin
	if params.RetroRewardMinStakersForFullFloor > 0 && effectiveMin.IsPositive() {
		// Prefix-bounded scan over only this season's top eligible nominations
		// (len(eligible) <= max_recipients), canonical dedup, and immediate
		// early exit once threshold is reached. A member supports a
		// nomination at most once and the authors are at most
		// max_recipients members, so this reads at most
		// max_recipients * (threshold + max_recipients) counted entries
		// plus the uncounted ones regardless of history size. The threshold
		// is governance-set (Validate caps it at
		// MaxRetroRewardMinStakersForFullFloor); it is never used to size an
		// allocation.
		threshold := params.RetroRewardMinStakersForFullFloor
		authors := make(map[string]struct{}, len(eligible))
		for _, n := range eligible {
			// The member paid: the author, or the nominator of a nomination
			// stored without one.
			if payee := retroPayee(n); payee != "" {
				authors[k.canonical(ctx, payee)] = struct{}{}
			}
		}
		distinct := make(map[string]struct{})
		for _, n := range eligible {
			if commontypes.Saturate[uint32](len(distinct)) >= threshold {
				break
			}
			if err := k.walkNominationSupport(ctx, n.Id, func(sup types.NominationSupport) (bool, error) {
				counts, err := k.supportCounts(ctx, sup)
				if err != nil {
					return true, err
				}
				if !counts {
					return false, nil
				}
				supporter := k.canonical(ctx, sup.Supporter)
				if _, isAuthor := authors[supporter]; isAuthor {
					return false, nil
				}
				distinct[supporter] = struct{}{}
				return commontypes.Saturate[uint32](len(distinct)) >= threshold, nil
			}); err != nil {
				return err
			}
		}
		if count := commontypes.Saturate[uint32](len(distinct)); count < threshold {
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
	// retro_reward_max_recipient_share of the budget across all the
	// nominations of their content; what the cap withholds is paid to
	// nobody and never minted, so a quiet season's budget floor cannot go
	// to one author.
	recipientCap, capped := retroRecipientCap(params, budget)
	type paidRecipient struct {
		addr string
		paid math.LegacyDec
	}
	var paid []paidRecipient // at most max_recipients entries
	if totalSupporters > 0 && len(eligible) > 0 {
		total := math.LegacyNewDec(commontypes.Saturate[int64](totalSupporters))
		for _, nom := range eligible {
			payee := retroPayee(nom)
			// reward_i = budget * (supporters_i / total_supporters)
			share := math.LegacyNewDec(commontypes.Saturate[int64](nom.SupporterCount)).Quo(total)
			reward := budget.Mul(share)

			// The reward is the author's for work this season. An author who
			// is no longer an active member (zeroed, or inactive) is not
			// paid, and the share is not redirected to anyone.
			if !k.isActiveMemberAddr(ctx, payee) {
				nom.RewardAmount = math.LegacyZeroDec()
				nom.Rewarded = false
				nom.Payee = payee
				if err := k.SetNomination(ctx, nom); err != nil {
					return err
				}
				sdkCtx.EventManager().EmitEvent(sdk.NewEvent("retro_reward_withheld",
					sdk.NewAttribute("season", fmt.Sprintf("%d", season.Number)),
					sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", nom.Id)),
					sdk.NewAttribute("recipient", payee),
					sdk.NewAttribute("reason", "author is not an active member"),
					sdk.NewAttribute("withheld_amount", reward.String()),
				))
				continue
			}

			if capped {
				// eligible is ordered by supporters, so a member's
				// strongest nominations are paid first.
				idx := -1
				for i := range paid {
					if k.sameMember(ctx, paid[i].addr, payee) {
						idx = i
						break
					}
				}
				if idx < 0 {
					paid = append(paid, paidRecipient{addr: payee, paid: math.LegacyZeroDec()})
					idx = len(paid) - 1
				}
				if left := recipientCap.Sub(paid[idx].paid); reward.GT(left) {
					reward = left
				}
				paid[idx].paid = paid[idx].paid.Add(reward)
			}

			nom.RewardAmount = reward
			nom.Payee = payee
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

// isActiveMemberAddr reports whether a stored address belongs to an active
// member. Without x/rep nothing can be paid, so it reads as false.
func (k Keeper) isActiveMemberAddr(ctx context.Context, addr string) bool {
	if k.late.repKeeper == nil {
		return false
	}
	bz, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return false
	}
	member, err := k.late.repKeeper.GetMember(ctx, bz)
	return err == nil && member.Address != "" && member.Status == reptypes.MemberStatus_MEMBER_STATUS_ACTIVE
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

// attemptRetroPayout pays nom.RewardAmount (truncated) to the member it was
// awarded to: nom.Payee, the content's author. A nomination awarded before
// the x/season v3 migration has no payee and is paid to its nominator, as
// it was awarded.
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
	payee := nom.Payee
	if payee == "" {
		payee = nom.Nominator
	}

	var treasuryPaid, minted math.Int
	var payErr error
	if k.late.repKeeper == nil {
		payErr = errors.New("rep keeper not wired")
	} else if addr, err := k.addressCodec.StringToBytes(payee); err != nil {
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
			"nomination_id", nom.Id, "recipient", payee,
			"amount", rewardInt.String(), "attempt", nom.PayoutAttempts, "error", payErr)
		evType := "retro_reward_mint_failed"
		if abandoned {
			evType = "retro_reward_abandoned"
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(evType,
			sdk.NewAttribute("season", fmt.Sprintf("%d", nom.Season)),
			sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", nom.Id)),
			sdk.NewAttribute("recipient", payee),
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
		Recipient:          payee,
		ContentRef:         nom.ContentRef,
		SupporterCount:     nom.SupporterCount,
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
			sdk.NewAttribute("recipient", payee),
			sdk.NewAttribute("content_ref", nom.ContentRef),
			sdk.NewAttribute("reward_amount", nom.RewardAmount.String()),
			sdk.NewAttribute("treasury_paid", treasuryPaid.String()),
			sdk.NewAttribute("minted", minted.String()),
			sdk.NewAttribute("supporter_count", fmt.Sprintf("%d", nom.SupporterCount)),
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

// lockGone reports whether an UnlockDREAM error means the locked DREAM no
// longer exists (the member was zeroed, which burns staked DREAM, or the
// member record is gone), as opposed to a transient or store failure.
func lockGone(err error) bool {
	return errors.Is(err, reptypes.ErrInsufficientStake) || errors.Is(err, reptypes.ErrMemberNotFound)
}
