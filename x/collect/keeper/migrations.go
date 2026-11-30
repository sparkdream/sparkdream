package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	"sparkdream/x/collect/types"
	reptypes "sparkdream/x/rep/types"
)

// MigrateCuratorBondLimits is the v1 -> v2 migration. max_curator_bond and
// curator_inactivity_unbond_epochs are new params, which decode as unset on
// a running network; it sets them to this build's defaults and writes the
// curator's BondedRoleConfig through to x/rep again. Bonds already above the
// cap are left to x/rep's per-epoch sweep, which queues the excess for
// unbonding.
func (k Keeper) MigrateCuratorBondLimits(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// No stored params: nothing to migrate.
		return nil
	}
	if err != nil {
		return err
	}
	defaults := types.DefaultParams()
	params.MaxCuratorBond = reptypes.MigratedMaxRoleBond(defaults.MaxCuratorBond, params.MinCuratorBond)
	params.CuratorInactivityUnbondEpochs = defaults.CuratorInactivityUnbondEpochs
	if err := k.Params.Set(ctx, params); err != nil {
		return err
	}
	return k.SyncCuratorBondedRoleConfig(ctx, params)
}
