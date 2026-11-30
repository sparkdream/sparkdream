package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// RequiredInvitationStakeForTest is the stake CreateInvitation requires of
// inviter now: the floor, escalated per credit already used on the network
// builds (InvitationCostMultiplier). Tests pass it instead of a fixed amount
// so they hold under every build tag.
func (k Keeper) RequiredInvitationStakeForTest(ctx context.Context, inviter sdk.AccAddress) math.Int {
	params, err := k.Params.Get(ctx)
	if err != nil {
		panic(err)
	}
	member, err := k.Member.Get(ctx, inviter.String())
	if err != nil {
		panic(err)
	}
	return computeRequiredInvitationStake(params, member)
}

// RoleRewardDailyAllowanceForTest exposes the unexported allowance computation
// so the share arithmetic can be asserted directly rather than inferred from a
// draw.
func (k Keeper) RoleRewardDailyAllowanceForTest(ctx context.Context, params types.Params) math.Int {
	return k.roleRewardDailyAllowance(ctx, params)
}

// SetSeasonalPoolRemainingForTest exposes the unexported remaining-budget
// writer so pool-budget tests can stage a specific unspent balance (carryover
// semantics, drain isolation) without driving 150 epochs of distribution.
func (k Keeper) SetSeasonalPoolRemainingForTest(ctx context.Context, val math.Int) error {
	return k.setSeasonalPoolRemaining(ctx, val)
}

// SetSeasonalPoolStartEpochForTest exposes the unexported drain-schedule anchor
// writer so the anchored slice arithmetic can be tested directly.
func (k Keeper) SetSeasonalPoolStartEpochForTest(ctx context.Context, epoch uint64) error {
	return k.SeasonalPoolStartEpoch.Set(ctx, epoch)
}

// SetBondedRoleForTest exposes the bonded-role collection's composite key so a
// test can stage an exact role record — a bond above min_bond sitting on an
// unexpired demotion cooldown, for instance, which is reachable in production
// only through a slash sequence.
func (k Keeper) SetBondedRoleForTest(ctx context.Context, br types.BondedRole) error {
	return k.BondedRoles.Set(ctx, bondedRoleKey(br.RoleType, br.Address), br)
}

// JurorCandidatesForTest lists the members a jury draw would read.
func (k Keeper) JurorCandidatesForTest(ctx context.Context, minRep math.LegacyDec) ([]string, error) {
	var out []string
	err := k.walkJurorCandidates(ctx, minRep, func(addr string, _ types.Member) error {
		out = append(out, addr)
		return nil
	})
	return out, err
}

// VoidPendingJuryReviewForChallengeForTest exposes the void path a cancelled
// project or a zeroed challenger takes, so expert settlement on a voided
// review can be asserted without staging either.
func (k Keeper) VoidPendingJuryReviewForChallengeForTest(ctx context.Context, challengeID uint64, reason string) error {
	return k.voidPendingJuryReviewForChallenge(ctx, challengeID, reason)
}

// RoleBacksNewWorkForTest exposes the standing rule shared by the reviewer
// gate and the reviewer, curator and verifier reward distributions.
func (k Keeper) RoleBacksNewWorkForTest(ctx context.Context, roleType types.RoleType, br types.BondedRole) bool {
	return k.roleBacksNewWork(ctx, roleType, br)
}

// SettleHeldInvitationStakeProvenForTest settles an invitation's held stake
// with the PROVEN outcome, the path a promotion to PROVISIONAL takes.
func (k Keeper) SettleHeldInvitationStakeProvenForTest(ctx context.Context, inv types.Invitation) error {
	return k.settleHeldInvitationStake(ctx, inv, invitationOutcomeProven, "test")
}

// SparkEffectiveBudgetForTest exposes the DREAM figure required conviction
// is taken from.
func SparkEffectiveBudgetForTest(params types.Params, budget, treasurySpark, memberSpark math.Int) math.Int {
	return sparkEffectiveBudget(params, budget, treasurySpark, memberSpark)
}

// Per-block and per-epoch caps the bounded sweeps are tested against.
const (
	MaxReviewSweepVisitsPerBlockForTest    = maxReviewSweepVisitsPerBlock
	MaxReviewEscalationsPerBlockForTest    = maxReviewEscalationsPerBlock
	MaxHeldStakeSettlementsPerEpochForTest = maxHeldStakeSettlementsPerEpoch
)

// BackfillVerifiedInitiativeCountsForTest runs the v1 -> v2 backfill of
// completed_verified_initiatives_count on its own.
func (k Keeper) BackfillVerifiedInitiativeCountsForTest(ctx context.Context) error {
	return k.backfillVerifiedInitiativeCounts(ctx)
}
