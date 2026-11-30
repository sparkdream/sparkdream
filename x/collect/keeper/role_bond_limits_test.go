package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/collect/types"
	reptypes "sparkdream/x/rep/types"
)

// The curator's bond cap and idle window are governance-only params, so
// MsgUpdateParams has to write the role config through to x/rep.
func TestUpdateParams_WritesCuratorBondLimitsThrough(t *testing.T) {
	f := initTestFixture(t)

	params := types.DefaultParams()
	params.MaxCuratorBond = "3000000000"
	params.CuratorInactivityUnbondEpochs = 12
	_, err := f.msgServer.UpdateParams(f.ctx, &types.MsgUpdateParams{Authority: f.authority, Params: params})
	require.NoError(t, err)

	cfg, ok := f.repKeeper.bondedRoleConfigs[reptypes.RoleType_ROLE_TYPE_COLLECT_CURATOR]
	require.True(t, ok)
	require.Equal(t, "3000000000", cfg.MaxBond)
	require.Equal(t, uint64(12), cfg.InactivityUnbondEpochs)
}

func TestUpdateParams_RefusesCuratorCapBelowMinBond(t *testing.T) {
	f := initTestFixture(t)

	params := types.DefaultParams()
	params.MaxCuratorBond = params.MinCuratorBond.SubRaw(1).String()
	_, err := f.msgServer.UpdateParams(f.ctx, &types.MsgUpdateParams{Authority: f.authority, Params: params})
	require.ErrorContains(t, err, "below the minimum bond")
}

func TestMigrateCuratorBondLimits(t *testing.T) {
	f := initTestFixture(t)

	// A network that predates the fields.
	params := types.DefaultParams()
	params.MaxCuratorBond = ""
	params.CuratorInactivityUnbondEpochs = 77
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.MigrateCuratorBondLimits(f.ctx))

	defaults := types.DefaultParams()
	got, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, defaults.MaxCuratorBond, got.MaxCuratorBond)
	require.Equal(t, defaults.CuratorInactivityUnbondEpochs, got.CuratorInactivityUnbondEpochs)
	cfg := f.repKeeper.bondedRoleConfigs[reptypes.RoleType_ROLE_TYPE_COLLECT_CURATOR]
	require.Equal(t, defaults.MaxCuratorBond, cfg.MaxBond)
}
