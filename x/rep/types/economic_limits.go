package types

import (
	"fmt"

	"cosmossdk.io/math"
)

// The limits in this file keep one member, or a few, from taking what the
// module sizes for the whole membership (docs/x-rep-spec.md, "Per-member
// limits on shared budgets"). All are governance-only params.

// DefaultMaxMemberInitiativeRewardShare is one member's share of
// max_initiative_rewards_per_season: 15%, which is 15,000 DREAM against the
// default 100,000 cap, so one EPIC initiative (10,000) fits with room left
// and at least seven members are needed to use the season's cap.
var DefaultMaxMemberInitiativeRewardShare = math.LegacyNewDecWithPrec(15, 2)

// ProductionMaxRoleRewardPerHolderPerEpoch is the network value of
// max_role_reward_per_holder_per_epoch: 25 SPARK per rep epoch (a day). The
// four role pools together take in roughly 400 to 1,000 SPARK a day, so a
// role's pool is fully paid out once it has about four to ten active
// holders; below that the rest stays in the pool, which then draws less.
var ProductionMaxRoleRewardPerHolderPerEpoch = math.NewInt(25_000_000)

// Production weights of a NEW and a PROVISIONAL staker toward external
// conviction. With max_conviction_share_per_member at 35%, one NEW staker
// adds at most 8.75% of an initiative's required conviction to the external
// floor, so the default 50% floor takes six of them instead of two.
var (
	ProductionNewMemberExternalConvictionWeight         = math.LegacyNewDecWithPrec(25, 2)
	ProductionProvisionalMemberExternalConvictionWeight = math.LegacyNewDecWithPrec(5, 1)
)

// ValidateEconomicLimits checks the per-member limit params. An unset value
// is valid and means the limit is off, which is also how every reader takes
// it: params stored before the fields existed (a network between the binary
// swap and the migration, a chain restored from an older snapshot) must keep
// validating when another param is changed.
func ValidateEconomicLimits(roleRewardCap math.Int, memberInitiativeShare, newWeight, provisionalWeight math.LegacyDec) error {
	if !roleRewardCap.IsNil() && roleRewardCap.IsNegative() {
		return fmt.Errorf("max role reward per holder per epoch must be non-negative: %s", roleRewardCap)
	}
	if !memberInitiativeShare.IsNil() &&
		(memberInitiativeShare.IsNegative() || memberInitiativeShare.GT(math.LegacyOneDec())) {
		return fmt.Errorf("max member initiative reward share must be in [0,1]: %s", memberInitiativeShare)
	}
	if !newWeight.IsNil() && (!newWeight.IsPositive() || newWeight.GT(math.LegacyOneDec())) {
		return fmt.Errorf("new member external conviction weight must be in (0,1]: %s", newWeight)
	}
	if !provisionalWeight.IsNil() && (!provisionalWeight.IsPositive() || provisionalWeight.GT(math.LegacyOneDec())) {
		return fmt.Errorf("provisional member external conviction weight must be in (0,1]: %s", provisionalWeight)
	}
	// An unset weight counts in full, so compare what each one reads as.
	one := math.LegacyOneDec()
	effNew, effProv := one, one
	if !newWeight.IsNil() {
		effNew = newWeight
	}
	if !provisionalWeight.IsNil() {
		effProv = provisionalWeight
	}
	if effNew.GT(effProv) {
		return fmt.Errorf("new member external conviction weight (%s) must not exceed the provisional one (%s)",
			effNew, effProv)
	}
	return nil
}

// RoleRewardHolderCap is the most one holder may be paid in one payout of a
// role whose reward epoch is rewardEpochBlocks long: the per-rep-epoch cap
// scaled to the role's cadence. ok is false when there is no cap.
func (p Params) RoleRewardHolderCap(rewardEpochBlocks uint64) (limit math.Int, ok bool) {
	perEpoch := p.MaxRoleRewardPerHolderPerEpoch
	if perEpoch.IsNil() || !perEpoch.IsPositive() || p.EpochBlocks <= 0 || rewardEpochBlocks == 0 {
		return math.ZeroInt(), false
	}
	return perEpoch.Mul(math.NewIntFromUint64(rewardEpochBlocks)).Quo(math.NewInt(p.EpochBlocks)), true
}

// CapRoleReward bounds one holder's allocation from a role pool by
// RoleRewardHolderCap.
func (p Params) CapRoleReward(allocation math.Int, rewardEpochBlocks uint64) math.Int {
	if limit, ok := p.RoleRewardHolderCap(rewardEpochBlocks); ok && allocation.GT(limit) {
		return limit
	}
	return allocation
}

// MemberInitiativeRewardCap is the DREAM one member's completed initiatives
// may mint in a season. ok is false when there is no per-member cap.
func (p Params) MemberInitiativeRewardCap() (limit math.Int, ok bool) {
	share := p.MaxMemberInitiativeRewardShare
	if share.IsNil() || !share.IsPositive() || p.MaxInitiativeRewardsPerSeason.IsNil() {
		return math.ZeroInt(), false
	}
	return share.MulInt(p.MaxInitiativeRewardsPerSeason).TruncateInt(), true
}

// ExternalConvictionWeight is the share of a staker's capped conviction that
// counts toward the external floor, by trust level. An unset weight (params
// stored before the field existed) counts in full.
func (p Params) ExternalConvictionWeight(level TrustLevel) math.LegacyDec {
	w := math.LegacyOneDec()
	switch level {
	case TrustLevel_TRUST_LEVEL_NEW:
		w = p.NewMemberExternalConvictionWeight
	case TrustLevel_TRUST_LEVEL_PROVISIONAL:
		w = p.ProvisionalMemberExternalConvictionWeight
	}
	if w.IsNil() || !w.IsPositive() || w.GT(math.LegacyOneDec()) {
		return math.LegacyOneDec()
	}
	return w
}

// MaxSponsorConvictionBudgetMultiple bounds how far members' own sponsorship
// can raise the DREAM figure an initiative's required conviction is taken
// from: at most this many times its DREAM budget. Required conviction scales
// with the square root, so 4 means members' sponsorship can at most double
// it. Treasury SPARK (tier-capped) is outside the bound. A compiled constant:
// it limits what one unaffiliated member can do to someone else's work, not
// a budget to tune.
const MaxSponsorConvictionBudgetMultiple = 4
