package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	"sparkdream/x/federation/types"
	reptypes "sparkdream/x/rep/types"
)

// MigrateVerifierBondLimits is the v1 -> v2 migration. max_verifier_bond and
// verifier_inactivity_unbond_epochs are new params, which decode as unset on
// a running network; it sets them to this build's defaults and writes the
// verifier's BondedRoleConfig through to x/rep again. Bonds already above the
// cap are left to x/rep's per-epoch sweep, which queues the excess for
// unbonding.
func (k Keeper) MigrateVerifierBondLimits(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// No stored params: nothing to migrate.
		return nil
	}
	if err != nil {
		return err
	}
	defaults := types.DefaultParams()
	params.MaxVerifierBond = reptypes.MigratedMaxRoleBond(defaults.MaxVerifierBond, params.MinVerifierBond)
	params.VerifierInactivityUnbondEpochs = defaults.VerifierInactivityUnbondEpochs
	params.MaxOperatorRewardPerEpoch = defaults.MaxOperatorRewardPerEpoch
	params.MaxVerificationsPerSourcePerEpoch = defaults.MaxVerificationsPerSourcePerEpoch
	if err := k.Params.Set(ctx, params); err != nil {
		return err
	}
	return k.SyncVerifierBondedRoleConfig(ctx, params)
}
