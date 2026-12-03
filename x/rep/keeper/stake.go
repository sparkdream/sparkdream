package keeper

import (
	"context"
	"fmt"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// CreateStake creates a new stake on a target (initiative, project, member, tag)
func (k Keeper) CreateStake(
	ctx context.Context,
	staker sdk.AccAddress,
	targetType types.StakeTargetType,
	targetID uint64,
	targetIdentifier string,
	amount math.Int,
) (uint64, error) {
	// Validate amount
	if amount.IsNegative() || amount.IsZero() {
		return 0, types.ErrInvalidAmount
	}

	// Validate member exists
	_, err := k.GetMember(ctx, staker)
	if err != nil {
		return 0, fmt.Errorf("staker is not a member: %w", err)
	}

	// A bonded reviewer who has already judged this initiative may not then take
	// a position on its outcome. QualifiedReviewer blocks the other order —
	// stake first, review second — and without this the same conflict is simply
	// acquired in reverse: approve the work, then stake and collect the
	// completion bonus. Holding conviction on something you passed is exactly
	// what the reviewer role exists to keep separate.
	if targetType == types.StakeTargetType_STAKE_TARGET_INITIATIVE {
		reviewed, rErr := k.HasReviewedInitiative(ctx, targetID, staker.String())
		if rErr != nil {
			return 0, rErr
		}
		if reviewed {
			return 0, fmt.Errorf("%w: %s has reviewed initiative %d and may not stake on it",
				types.ErrConflictOfInterest, staker.String(), targetID)
		}
	}

	// Get params for validation
	params, err := k.Params.Get(ctx)
	if err != nil {
		return 0, err
	}

	// Floor on the position, applied to every type MsgStake can open. There was
	// no floor at all, and every weighting a stake feeds is sqrt-scaled or
	// per-record: a member could open the ten tranches
	// MaxStakeTranchesPerTarget allows at one micro-DREAM each and still be
	// counted as a distinct participant in conviction and in the completion
	// bonus. The floor is what makes a stake record cost something
	// proportionate to the state slot it occupies.
	if params.MinStakeAmount.IsNil() || !params.MinStakeAmount.IsPositive() {
		// An unset floor is a stale param set, not permission to accept dust.
		return 0, fmt.Errorf("%w: min_stake_amount is unset", types.ErrStakeBelowMinimum)
	}
	if amount.LT(params.MinStakeAmount) {
		return 0, fmt.Errorf("%w: %s is below the %s minimum",
			types.ErrStakeBelowMinimum, amount, params.MinStakeAmount)
	}

	// Per-member record cap across every target (REP-E-10). Reward-bearing
	// records are decayed and rewritten every epoch, so at the
	// min_stake_amount floor an uncapped count let one member buy tens of
	// thousands of per-epoch writes for a refundable 100 DREAM. Read through
	// the by-staker index: the cost is the member's own records.
	held, err := k.stakesOfMember(ctx, k.Canonical(ctx, staker.String()))
	if err != nil {
		return 0, err
	}
	if len(held) >= types.MaxStakeRecordsPerMember {
		return 0, errorsmod.Wrapf(types.ErrTooManyStakes, "%d stake records, at most %d", len(held), types.MaxStakeRecordsPerMember)
	}

	// Self-stake prevention for member staking
	if targetType == types.StakeTargetType_STAKE_TARGET_MEMBER {
		if k.SameMember(ctx, targetIdentifier, staker.String()) && !params.AllowSelfMemberStake {
			return 0, fmt.Errorf("cannot stake on yourself")
		}
	}

	// Validate target exists based on type
	switch targetType {
	case types.StakeTargetType_STAKE_TARGET_INITIATIVE:
		initiative, err := k.GetInitiative(ctx, targetID)
		if err != nil {
			return 0, fmt.Errorf("initiative not found: %w", err)
		}
		// Terminal initiatives no longer accrue (stakeAccruing) and never will
		// again, so fresh DREAM locked against one is stranded in a position
		// that can only ever return principal. Mirrors the project rule below.
		if types.IsInitiativeTerminal(initiative.Status) {
			return 0, fmt.Errorf("%w: initiative %d is %s and can no longer accept stakes",
				types.ErrInitiativeTerminal, targetID, initiative.Status.String())
		}
		// Per-member cap: prevents reward pool extraction via disproportionate stakes
		memberTotal, tranches, err := k.stakerTotalsOnTarget(ctx, staker, targetType, targetID)
		if err != nil {
			return 0, err
		}
		if tranches >= types.MaxStakeTranchesPerTarget {
			return 0, types.ErrTooManyStakeTranches
		}
		if memberTotal.Add(amount).GT(params.MaxInitiativeStakePerMember) {
			return 0, types.ErrInitiativeStakeCap
		}
	case types.StakeTargetType_STAKE_TARGET_PROJECT:
		project, err := k.GetProject(ctx, targetID)
		if err != nil {
			return 0, fmt.Errorf("project not found: %w", err)
		}
		// Terminal projects no longer accrue seasonal rewards and never will
		// again; locking fresh DREAM against one would strand it in a position
		// that can only ever return principal. PROPOSED projects stay open for
		// early conviction — the approval path rebases those stakes' reward
		// debts so they accrue only from approval onward.
		if project.Status == types.ProjectStatus_PROJECT_STATUS_COMPLETED ||
			project.Status == types.ProjectStatus_PROJECT_STATUS_CANCELLED ||
			project.Status == types.ProjectStatus_PROJECT_STATUS_EXPIRED {
			return 0, fmt.Errorf("%w: project %d is %s and can no longer accept stakes",
				types.ErrProjectTerminal, targetID, project.Status.String())
		}
		// Reverse of QualifiedReviewer's project-stake conflict gate: block
		// opening a project stake while holding an unsettled review on a live
		// initiative under that project, closing the approve-then-stake race
		// without permanently banning future project stakes once settled.
		if params.BlockReviewerProjectStake {
			initID, hasReview, rErr := k.HasUnsettledReviewOnProject(ctx, staker.String(), targetID)
			if rErr != nil {
				return 0, rErr
			}
			if hasReview {
				return 0, fmt.Errorf("%w: %s has an unsettled review on initiative %d under project %d and may not stake on this project until it settles",
					types.ErrConflictOfInterest, staker.String(), initID, targetID)
			}
		}
		// Same per-member cap for projects (shared seasonal reward pool)
		memberTotal, tranches, err := k.stakerTotalsOnTarget(ctx, staker, targetType, targetID)
		if err != nil {
			return 0, err
		}
		if tranches >= types.MaxStakeTranchesPerTarget {
			return 0, types.ErrTooManyStakeTranches
		}
		if memberTotal.Add(amount).GT(params.MaxInitiativeStakePerMember) {
			return 0, types.ErrInitiativeStakeCap
		}
	case types.StakeTargetType_STAKE_TARGET_MEMBER:
		if targetIdentifier == "" {
			return 0, fmt.Errorf("member address required for member staking")
		}
		_, err := sdk.AccAddressFromBech32(targetIdentifier)
		if err != nil {
			return 0, fmt.Errorf("invalid member address: %w", err)
		}
		// A tombstoned address is no longer a member: the pool moved to the
		// canonical address at finalization, and a new stake must name the
		// address the member holds now.
		if k.IsTombstoned(ctx, targetIdentifier) {
			return 0, errorsmod.Wrapf(types.ErrStakeTargetTombstoned,
				"%s migrated to %s", targetIdentifier, k.Canonical(ctx, targetIdentifier))
		}
		// A member stake backs a member. An address with no active member
		// record earns nothing for its stakers, and a pool opened on one
		// would be overwritten if a member later migrated to that address
		// (FinalizeMigration moves the migrating member's pool onto it).
		if targetAddr, tErr := sdk.AccAddressFromBech32(targetIdentifier); tErr != nil || !k.IsActiveMember(ctx, targetAddr) {
			return 0, errorsmod.Wrapf(types.ErrStakeTargetNotMember, "%s", targetIdentifier)
		}
		// Reverse of QualifiedReviewer's assignee-member-stake conflict gate:
		// block opening a member stake on an assignee while holding an
		// unsettled review on any of their live initiatives, closing the
		// approve-then-stake race before CompleteInitiative distributes
		// member_stake_revenue_share.
		if params.BlockReviewerAssigneeMemberStake {
			initID, hasReview, rErr := k.HasUnsettledReviewOnAssignee(ctx, staker.String(), targetIdentifier)
			if rErr != nil {
				return 0, rErr
			}
			if hasReview {
				return 0, fmt.Errorf("%w: %s has an unsettled review on initiative %d assigned to %s and may not stake on this member until it settles",
					types.ErrConflictOfInterest, staker.String(), initID, targetIdentifier)
			}
		}
		// Circular staking prevention: check if target already has an active
		// member stake on the staker. This prevents A→B + B→A mutual inflation.
		hasReverse, err := k.HasMemberStakeOn(ctx, targetIdentifier, staker.String())
		if err != nil {
			return 0, fmt.Errorf("failed to check circular stake: %w", err)
		}
		if hasReverse {
			return 0, types.ErrCircularMemberStake
		}
		// MEMBER stakes all share target id 0, so the per-target tranche cap
		// that bounds the other types never applied (REP-E-10). Count this
		// member's records on the same target member instead.
		if n := countTranches(held, targetType, func(st types.Stake) bool {
			return k.SameMember(ctx, st.TargetIdentifier, targetIdentifier)
		}); n >= types.MaxStakeTranchesPerTarget {
			return 0, types.ErrTooManyStakeTranches
		}
	case types.StakeTargetType_STAKE_TARGET_TAG:
		if targetIdentifier == "" {
			return 0, fmt.Errorf("tag name required for tag staking")
		}
		// A tag stake must name a registered tag (REP-E-10): stakes on
		// arbitrary strings opened tag pools nothing could ever pay into.
		if ok, err := k.TagExists(ctx, targetIdentifier); err != nil {
			return 0, err
		} else if !ok {
			return 0, errorsmod.Wrapf(types.ErrTagNotFound, "tag %q is not registered", targetIdentifier)
		}
		if n := countTranches(held, targetType, func(st types.Stake) bool {
			return st.TargetIdentifier == targetIdentifier
		}); n >= types.MaxStakeTranchesPerTarget {
			return 0, types.ErrTooManyStakeTranches
		}
	case types.StakeTargetType_STAKE_TARGET_BLOG_CONTENT,
		types.StakeTargetType_STAKE_TARGET_BLOG_REPLY_CONTENT,
		types.StakeTargetType_STAKE_TARGET_FORUM_CONTENT,
		types.StakeTargetType_STAKE_TARGET_COLLECTION_CONTENT:
		if targetID == 0 {
			return 0, fmt.Errorf("content ID must be positive")
		}
		// Self-stake prevention: resolve the true author/owner from the owning
		// module's keeper. The user-supplied targetIdentifier cannot be trusted
		// for security checks (an empty or forged value would bypass).
		//
		// The content must exist (REP-E-18). A failed lookup used to read as
		// "unable to verify" and let the stake through, so a member could
		// stake on the next sequential id and then post the content: conviction
		// on their own item, which the spec forbids.
		author := k.resolveContentAuthor(ctx, targetType, targetID)
		if author == "" {
			return 0, errorsmod.Wrapf(types.ErrContentNotFound, "%s %d", targetType, targetID)
		}
		if k.SameMember(ctx, author, staker.String()) {
			return 0, types.ErrSelfContentStake
		}
		// Per-member cap: sum existing stakes by this member on this target
		memberTotal, tranches, err := k.stakerTotalsOnTarget(ctx, staker, targetType, targetID)
		if err != nil {
			return 0, err
		}
		if tranches >= types.MaxStakeTranchesPerTarget {
			return 0, types.ErrTooManyStakeTranches
		}
		if memberTotal.Add(amount).GT(params.MaxContentStakePerMember) {
			return 0, types.ErrContentStakeCap
		}
		// Aggregate cap across every content item combined. Without it the
		// per-item cap above only sets the granularity, not the total: one
		// member could park max_content_stake_per_member on every item ever
		// created. Content stakes earn no DREAM and are charged the lower
		// StakedDecayRate rather than the unstaked rate, so the position is
		// cheap to hold even though it is no longer free.
		// Read raw (not GetMember) — a cap check must not ride the lazy-decay
		// write path, and membership was already validated above.
		stakerRecord, err := k.Member.Get(ctx, k.Canonical(ctx, staker.String()))
		if err != nil {
			return 0, fmt.Errorf("failed to load member for content-stake cap: %w", err)
		}
		if DerefInt(stakerRecord.ContentStakedDream).Add(amount).GT(params.MaxTotalContentStakePerMember) {
			return 0, fmt.Errorf("%w: %s held across all content stakes would exceed %s",
				types.ErrContentStakeCap, DerefInt(stakerRecord.ContentStakedDream).Add(amount),
				params.MaxTotalContentStakePerMember)
		}
	case types.StakeTargetType_STAKE_TARGET_BLOG_AUTHOR_BOND,
		types.StakeTargetType_STAKE_TARGET_FORUM_AUTHOR_BOND,
		types.StakeTargetType_STAKE_TARGET_COLLECTION_AUTHOR_BOND,
		types.StakeTargetType_STAKE_TARGET_BLOG_REPLY_AUTHOR_BOND:
		// Author bonds must be created via keeper methods, not MsgStake
		return 0, types.ErrAuthorBondViaMsg
	default:
		return 0, types.ErrInvalidTargetType
	}

	// Lock DREAM from staker
	if err := k.LockDREAM(ctx, staker, amount); err != nil {
		return 0, fmt.Errorf("failed to lock DREAM: %w", err)
	}

	// Get next stake ID
	stakeID, err := k.StakeSeq.Next(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to get next stake ID: %w", err)
	}

	// Create stake with new fields
	stake := types.Stake{
		Id:               stakeID,
		Staker:           staker.String(),
		TargetType:       targetType,
		TargetId:         targetID,
		TargetIdentifier: targetIdentifier,
		Amount:           amount,
		CreatedAt:        sdk.UnwrapSDKContext(ctx).BlockTime().Unix(),
		LastClaimedAt:    0,
		RewardDebt:       math.ZeroInt(),
	}

	// Snapshot the pool accumulator as this stake's reward-debt baseline. This
	// is what makes the new staker's pending balance start at zero instead of
	// at the pool's entire accumulated history, and it is why a stake placed
	// just before a distribution earns nothing from it. It must be taken for
	// every reward-bearing target type — initiative and project stakes were
	// previously left at a permanent zero debt, which turned `pending` into a
	// pure function of stake size, repayable on every claim.
	//
	// Read before the denominator moves below: the accumulator is only advanced
	// by revenue, not by total_staked, but reading first keeps the ordering
	// obvious.
	rewardDebt, err := k.initialRewardDebt(ctx, stake, amount)
	if err != nil {
		return 0, fmt.Errorf("failed to compute initial reward debt: %w", err)
	}
	stake.RewardDebt = rewardDebt

	// Grow every denominator this stake will draw rewards from. Content
	// conviction and author bond types have no pool accounting and are no-ops.
	if err := k.updateStakePoolTotals(ctx, stake, amount); err != nil {
		return 0, fmt.Errorf("failed to update stake pool totals: %w", err)
	}

	// Store stake
	if err := k.Stake.Set(ctx, stakeID, stake); err != nil {
		return 0, fmt.Errorf("failed to store stake: %w", err)
	}

	// Add to target index for efficient lookups
	if err := k.AddStakeToTargetIndex(ctx, stake); err != nil {
		return 0, fmt.Errorf("failed to add stake to target index: %w", err)
	}

	// Refresh conviction for whatever this stake feeds into. The recompute is
	// synchronous here — it is gas-metered and the staker should see the effect
	// immediately — and the initiative is then re-armed on the queue so its
	// time-driven drift keeps being tracked.
	if err := k.refreshConvictionForStake(ctx, stake); err != nil {
		return 0, err
	}

	// Emit event
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"stake_created",
			sdk.NewAttribute("stake_id", fmt.Sprintf("%d", stakeID)),
			sdk.NewAttribute("staker", staker.String()),
			sdk.NewAttribute("target_type", targetType.String()),
			sdk.NewAttribute("target_id", fmt.Sprintf("%d", targetID)),
			sdk.NewAttribute("target_identifier", targetIdentifier),
			sdk.NewAttribute("amount", amount.String()),
		),
	)

	return stakeID, nil
}

// GetStake retrieves a stake by ID
func (k Keeper) GetStake(ctx context.Context, stakeID uint64) (types.Stake, error) {
	stake, err := k.Stake.Get(ctx, stakeID)
	if err != nil {
		return types.Stake{}, err
	}
	return stake, nil
}

// RemoveStake removes a stake (partially or fully) and returns DREAM to staker with time-based APY rewards
func (k Keeper) RemoveStake(ctx context.Context, stakeID uint64, stakerAddr sdk.AccAddress, amount math.Int) error {
	// Get stake
	stake, err := k.GetStake(ctx, stakeID)
	if err != nil {
		return err
	}

	// Validate staker
	if !k.CanActAs(ctx, stakerAddr.String(), stake.Staker) {
		return fmt.Errorf("only staker can remove stake")
	}

	currentStakeAmount := stake.Amount

	// Validate amount
	if amount.IsNegative() || amount.IsZero() {
		return types.ErrInvalidAmount
	}
	if amount.GT(currentStakeAmount) {
		return types.ErrInsufficientBalance
	}

	// Content conviction and author bond stakes earn no DREAM rewards
	if types.IsContentOrBondType(stake.TargetType) {
		// Prevent unstaking author bonds that are locked by an active content challenge
		if types.IsAuthorBondType(stake.TargetType) {
			if hasChallenge, _ := k.HasActiveContentChallenge(ctx, stake.TargetType, stake.TargetId); hasChallenge {
				return types.ErrBondLockedByChallenge
			}
		}

		// Simply unlock and return DREAM — no reward minting
		if err := k.UnlockDREAM(ctx, stakerAddr, amount); err != nil {
			return fmt.Errorf("failed to unlock DREAM: %w", err)
		}

		// Shrink the aggregate content-stake total through the same choke
		// point every other stake-amount mutation uses. The dispatch is a
		// no-op for pools (content stakes have none); what moves is the
		// member's ContentStakedDream aggregate, which CreateStake's
		// max_total_content_stake_per_member gate is measured against.
		if err := k.updateStakePoolTotals(ctx, stake, amount.Neg()); err != nil {
			return fmt.Errorf("failed to update stake pool totals: %w", err)
		}

		remainingAmount := currentStakeAmount.Sub(amount)
		// Content that earns only while bonded (a dream, a dream reply)
		// forfeits what it earned when its author takes the bond below
		// content_rep_min_author_bond. The bond is what makes the content
		// challengeable, so withdrawing it would otherwise put the
		// reputation out of every verdict's reach, and the same DREAM could
		// be recycled across dreams (content_rep.go). It fails the unstake
		// when it cannot run, so the forfeit cannot be skipped.
		if contentType := types.AuthorBondTypeToContentType(stake.TargetType); types.IsAuthorBondType(stake.TargetType) &&
			types.ContentRepRequiresBond(contentType) {
			bondParams, err := k.Params.Get(ctx)
			if err != nil {
				return err
			}
			minBond := bondParams.ContentRepMinAuthorBond
			if remainingAmount.IsZero() || (!minBond.IsNil() && remainingAmount.LT(minBond)) {
				if err := k.ClawBackContentRep(ctx, contentType, stake.TargetId); err != nil {
					return fmt.Errorf("failed to forfeit content reputation: %w", err)
				}
			}
		}
		if remainingAmount.IsZero() {
			if err := k.RemoveStakeFromTargetIndex(ctx, stake); err != nil {
				sdk.UnwrapSDKContext(ctx).Logger().Debug("failed to remove stake from target index", "error", err)
			}
			if err := k.Stake.Remove(ctx, stakeID); err != nil {
				return fmt.Errorf("failed to remove stake: %w", err)
			}
		} else {
			stake.Amount = remainingAmount
			if err := k.Stake.Set(ctx, stakeID, stake); err != nil {
				return fmt.Errorf("failed to update stake: %w", err)
			}
		}
		// Withdrawing content conviction lowers what propagates into any
		// initiative linking that content, so those need recomputing too.
		if err := k.refreshConvictionForStake(ctx, stake); err != nil {
			return err
		}

		sdkCtx := sdk.UnwrapSDKContext(ctx)
		eventType := "stake_removed"
		if !remainingAmount.IsZero() {
			eventType = "stake_reduced"
		}
		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(
				eventType,
				sdk.NewAttribute("stake_id", fmt.Sprintf("%d", stakeID)),
				sdk.NewAttribute("staker", stakerAddr.String()),
				sdk.NewAttribute("amount_removed", amount.String()),
				sdk.NewAttribute("amount_remaining", remainingAmount.String()),
				sdk.NewAttribute("reward", "0"),
			),
		)
		return nil
	}

	remainingAmount := currentStakeAmount.Sub(amount)

	// Settle the whole position against the accumulator that actually owns it.
	// The previous code ran CalculateStakingReward — the *seasonal* accumulator
	// — for every non-content type, so a member or tag staker who unstaked
	// without claiming first was paid from the wrong pool (in practice, zero)
	// and then lost the record that was their only claim ticket. settleStake
	// dispatches on target type, so member and tag stakes settle against their
	// own pool and initiative and project stakes against the seasonal one.
	//
	// Rewards are collectable only after MinStakeDurationSeconds. Leaving
	// earlier forfeits them: the debt is still rebased, so the unclaimed DREAM
	// is never minted and simply stays in the pool for the remaining stakers.
	eligible, err := k.stakeMeetsMinDuration(ctx, stake)
	if err != nil {
		return err
	}
	stake, settlement, err := k.settleStake(ctx, stake, remainingAmount, !eligible)
	if err != nil {
		return err
	}
	stakingReward := settlement.Minted

	// Unlock the removed principal DREAM
	if err := k.UnlockDREAM(ctx, stakerAddr, amount); err != nil {
		return fmt.Errorf("failed to unlock DREAM: %w", err)
	}

	// Shrink every denominator this stake was diluting. Without this the pool
	// keeps dividing incoming revenue by DREAM that has already left, silently
	// and permanently under-paying everyone who stayed.
	if err := k.updateStakePoolTotals(ctx, stake, amount.Neg()); err != nil {
		return fmt.Errorf("failed to update stake pool totals: %w", err)
	}

	// Update or Delete Stake
	if remainingAmount.IsZero() {
		// Full removal - also remove from target index
		if err := k.RemoveStakeFromTargetIndex(ctx, stake); err != nil {
			// Log but don't fail - index might not exist for old stakes
			sdk.UnwrapSDKContext(ctx).Logger().Debug("failed to remove stake from target index", "error", err)
		}
		if err := k.Stake.Remove(ctx, stakeID); err != nil {
			return fmt.Errorf("failed to remove stake: %w", err)
		}
	} else {
		// Partial removal - index key doesn't change, just the amount.
		// settleStake has already rebased reward_debt to remainingAmount, so
		// the shrunken stake no longer carries a debt sized for its original
		// principal (which would have clamped its future rewards to zero).
		stake.Amount = remainingAmount
		if err := k.Stake.Set(ctx, stakeID, stake); err != nil {
			return fmt.Errorf("failed to update stake: %w", err)
		}
	}

	// Trigger conviction update after store change
	if err := k.refreshConvictionForStake(ctx, stake); err != nil {
		return err
	}

	// Emit event
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	eventType := "stake_removed"
	if !remainingAmount.IsZero() {
		eventType = "stake_reduced"
	}

	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			eventType,
			sdk.NewAttribute("stake_id", fmt.Sprintf("%d", stakeID)),
			sdk.NewAttribute("staker", stakerAddr.String()),
			sdk.NewAttribute("amount_removed", amount.String()),
			sdk.NewAttribute("amount_remaining", remainingAmount.String()),
			sdk.NewAttribute("reward", stakingReward.String()),
			sdk.NewAttribute("reward_forfeited", settlement.Pending.Sub(stakingReward).String()),
		),
	)

	return nil
}

// stakerTotalsOnTarget returns how much `staker` already has staked on a target
// and across how many separate stake records. Both feed CreateStake's limits:
// the total against the per-member DREAM cap, the count against
// MaxStakeTranchesPerTarget.
func (k Keeper) stakerTotalsOnTarget(
	ctx context.Context,
	staker sdk.AccAddress,
	targetType types.StakeTargetType,
	targetID uint64,
) (math.Int, int, error) {
	existingStakes, err := k.GetStakesByTarget(ctx, targetType, targetID)
	if err != nil {
		return math.ZeroInt(), 0, fmt.Errorf("failed to check existing stakes: %w", err)
	}

	// Per-member caps union over the staker's recent aliases, so a migration
	// does not reset the tranche count or the per-target cap.
	stakerAddrs := k.RecentAddressesOf(ctx, staker.String())
	total := math.ZeroInt()
	tranches := 0
	for _, s := range existingStakes {
		if !AddressesMatch(stakerAddrs, s.Staker) {
			continue
		}
		total = total.Add(s.Amount)
		tranches++
	}
	return total, tranches, nil
}

// GetInitiativeStakes returns all stakes for an initiative.
// Uses the StakesByTarget index for O(stakes_on_initiative) instead of O(all_stakes) complexity.
func (k Keeper) GetInitiativeStakes(ctx context.Context, initiativeID uint64) ([]types.Stake, error) {
	return k.GetStakesByTarget(ctx, types.StakeTargetType_STAKE_TARGET_INITIATIVE, initiativeID)
}

// GetProjectStakes returns all stakes for a project.
// Uses the StakesByTarget index for O(stakes_on_project) instead of O(all_stakes) complexity.
func (k Keeper) GetProjectStakes(ctx context.Context, projectID uint64) ([]types.Stake, error) {
	return k.GetStakesByTarget(ctx, types.StakeTargetType_STAKE_TARGET_PROJECT, projectID)
}

// HasMemberStakeOn checks if `stakerAddr` has an active MEMBER-type stake targeting `targetAddr`.
// Used for circular staking prevention: if B already stakes on A, A cannot stake on B.
//
// Reads the staker's own records through the by-staker index (REP-E-10): the
// old walk over every MEMBER stake on the chain, with two alias lookups per
// record, ran on every member stake and grew with everyone's positions.
func (k Keeper) HasMemberStakeOn(ctx context.Context, stakerAddr, targetAddr string) (bool, error) {
	// Compare canonical addresses so a migration on either side cannot open
	// an A->B + B->A loop.
	targetCanon := k.Canonical(ctx, targetAddr)
	stakes, err := k.stakesOfMember(ctx, k.Canonical(ctx, stakerAddr))
	if err != nil {
		return false, err
	}
	for _, stake := range stakes {
		if stake.TargetType == types.StakeTargetType_STAKE_TARGET_MEMBER &&
			k.Canonical(ctx, stake.TargetIdentifier) == targetCanon {
			return true, nil
		}
	}
	return false, nil
}

// resolveContentAuthor returns the on-chain author/owner address for the given
// content stake target by querying the owning module. Returns "" when the
// owning keeper is not wired or the lookup fails; CreateStake refuses the
// stake then (the content must exist).
func (k Keeper) resolveContentAuthor(ctx context.Context, targetType types.StakeTargetType, targetID uint64) string {
	switch targetType {
	case types.StakeTargetType_STAKE_TARGET_BLOG_CONTENT:
		if k.late.blogKeeper == nil {
			return ""
		}
		author, err := k.late.blogKeeper.GetPostAuthor(ctx, targetID)
		if err != nil {
			return ""
		}
		return author
	case types.StakeTargetType_STAKE_TARGET_BLOG_REPLY_CONTENT:
		if k.late.blogKeeper == nil {
			return ""
		}
		author, err := k.late.blogKeeper.GetReplyAuthor(ctx, targetID)
		if err != nil {
			return ""
		}
		return author
	case types.StakeTargetType_STAKE_TARGET_FORUM_CONTENT:
		if k.late.forumKeeper == nil {
			return ""
		}
		author, err := k.late.forumKeeper.GetPostAuthor(ctx, targetID)
		if err != nil {
			return ""
		}
		return author
	case types.StakeTargetType_STAKE_TARGET_COLLECTION_CONTENT:
		if k.late.collectKeeper == nil {
			return ""
		}
		owner, err := k.late.collectKeeper.GetCollectionOwner(ctx, targetID)
		if err != nil {
			return ""
		}
		return owner
	}
	return ""
}

// countTranches counts the records in stakes of the given type that match.
func countTranches(stakes []types.Stake, targetType types.StakeTargetType, match func(types.Stake) bool) int {
	n := 0
	for _, st := range stakes {
		if st.TargetType == targetType && match(st) {
			n++
		}
	}
	return n
}
