package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"sparkdream/x/rep/types"
)

// MigrateReviewerBondLimits is the v1 -> v2 migration. The reviewer's
// max_reviewer_bond and reviewer_inactivity_unbond_epochs are new params,
// which decode as unset on a running network; it sets them to this build's
// defaults and writes the reviewer's BondedRoleConfig through again. It also
// moves invitation_stake_burn_rate from the old default to the new one. Bonds
// already above the cap are not touched here: the per-epoch sweep queues the
// excess for unbonding (role_idle_sweep.go). It also sets the four
// per-member limit params (role pay cap, member share of the initiative
// season cap, trust-level weights of external conviction).
func (k Keeper) MigrateReviewerBondLimits(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// No stored params: nothing to migrate.
		return nil
	}
	if err != nil {
		return err
	}
	defaults := types.DefaultParams()
	params.MaxReviewerBond = types.MigratedMaxRoleBond(defaults.MaxReviewerBond, params.MinReviewerBond)
	params.ReviewerInactivityUnbondEpochs = defaults.ReviewerInactivityUnbondEpochs
	// invitation_stake_burn_rate: the default moved from 10% to 15% when
	// the stake began to be held until the outcome. A network still on the
	// old default follows it; one that governance set to something else
	// keeps its value.
	if oldDefault := math.LegacyNewDecWithPrec(10, 2); !params.InvitationStakeBurnRate.IsNil() &&
		params.InvitationStakeBurnRate.Equal(oldDefault) {
		params.InvitationStakeBurnRate = defaults.InvitationStakeBurnRate
	}
	// Per-member limits on shared budgets (types/economic_limits.go): four
	// new params, set to this build's defaults. Unset, they would read as no
	// role pay cap, no per-member initiative share and full external weight
	// at every trust level.
	params.MaxRoleRewardPerHolderPerEpoch = defaults.MaxRoleRewardPerHolderPerEpoch
	params.MaxMemberInitiativeRewardShare = defaults.MaxMemberInitiativeRewardShare
	params.NewMemberExternalConvictionWeight = defaults.NewMemberExternalConvictionWeight
	params.ProvisionalMemberExternalConvictionWeight = defaults.ProvisionalMemberExternalConvictionWeight
	if err := k.Params.Set(ctx, params); err != nil {
		return err
	}
	return k.SyncReviewerBondedRoleConfig(ctx, params)
}
