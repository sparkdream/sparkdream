package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"

	"sparkdream/x/rep/types"
)

// MemberInitiativeRewardsThisSeason is the DREAM minted this season by the
// initiatives a member completed (budget: completer and treasury shares). A
// counter left from an earlier season reads as zero.
func (k Keeper) MemberInitiativeRewardsThisSeason(ctx context.Context, m types.Member) (math.Int, error) {
	season, err := k.GetCurrentSeason(ctx)
	if err != nil {
		return math.ZeroInt(), err
	}
	if m.LastInitiativeRewardSeason != season {
		return math.ZeroInt(), nil
	}
	return DerefInt(m.InitiativeRewardsThisSeason), nil
}

// chargeMemberInitiativeReward counts amount, the DREAM a completion mints
// for the completer and the treasury, against the assignee's share of the
// season cap, and refuses the completion when it would pass that share. The
// counter sits on the member record with the season it belongs to, so a new
// season starts it at zero without a sweep.
//
// The share bounds how fast one member can draw on the cap that all members
// share. It does not bound a group of accounts: that is what the external
// conviction floor, the reviewers and the challenge window are for.
func (k Keeper) chargeMemberInitiativeReward(ctx context.Context, params types.Params, assignee string, amount math.Int) error {
	limit, capped := params.MemberInitiativeRewardCap()
	if !capped || !amount.IsPositive() {
		return nil
	}
	addr := k.Canonical(ctx, assignee)
	member, err := k.Member.Get(ctx, addr)
	if errors.Is(err, collections.ErrNotFound) {
		// No member record to count against; the mint that follows fails
		// on its own terms.
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to get assignee: %w", err)
	}
	season, err := k.GetCurrentSeason(ctx)
	if err != nil {
		return fmt.Errorf("failed to get current season: %w", err)
	}
	used, err := k.MemberInitiativeRewardsThisSeason(ctx, member)
	if err != nil {
		return fmt.Errorf("failed to get current season: %w", err)
	}
	if used.Add(amount).GT(limit) {
		return errorsmod.Wrapf(types.ErrMemberInitiativeRewardCap,
			"%s has %s of %s DREAM minted by completed initiatives this season; this completion mints %s",
			addr, used, limit, amount)
	}
	member.InitiativeRewardsThisSeason = PtrInt(used.Add(amount))
	member.LastInitiativeRewardSeason = season
	return k.Member.Set(ctx, addr, member)
}
