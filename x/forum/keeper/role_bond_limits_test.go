package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
)

// The sentinel's bond cap and idle window are governance-only params, so
// MsgUpdateParams has to write the role config through to x/rep.
func TestUpdateParams_WritesSentinelBondLimitsThrough(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)
	authority, err := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	require.NoError(t, err)

	params := types.DefaultParams()
	params.MaxSentinelBond = "3000000000"
	params.SentinelInactivityUnbondEpochs = 12
	_, err = ms.UpdateParams(f.ctx, &types.MsgUpdateParams{Authority: authority, Params: params})
	require.NoError(t, err)

	require.NotNil(t, f.repKeeper.bondedRoleConfig)
	require.Equal(t, "3000000000", f.repKeeper.bondedRoleConfig.MaxBond)
	require.Equal(t, uint64(12), f.repKeeper.bondedRoleConfig.InactivityUnbondEpochs)
	require.Equal(t, params.MinSentinelBond, f.repKeeper.bondedRoleConfig.MinBond)
}

func TestUpdateParams_RefusesSentinelCapBelowMinBond(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)
	authority, err := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	require.NoError(t, err)

	params := types.DefaultParams()
	params.MaxSentinelBond = params.MinSentinelBondInt().SubRaw(1).String()
	_, err = ms.UpdateParams(f.ctx, &types.MsgUpdateParams{Authority: authority, Params: params})
	require.ErrorContains(t, err, "below the minimum bond")
}

func TestMigrateSentinelBondLimits(t *testing.T) {
	f := initFixture(t)

	// A network that predates the fields.
	params := types.DefaultParams()
	params.MaxSentinelBond = ""
	params.SentinelInactivityUnbondEpochs = 77
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	f.repKeeper.bondedRoleConfig = nil

	require.NoError(t, f.keeper.MigrateSentinelBondLimits(f.ctx))

	defaults := types.DefaultParams()
	got, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, defaults.MaxSentinelBond, got.MaxSentinelBond)
	require.Equal(t, defaults.SentinelInactivityUnbondEpochs, got.SentinelInactivityUnbondEpochs)
	require.NotNil(t, f.repKeeper.bondedRoleConfig)
	require.Equal(t, defaults.MaxSentinelBond, f.repKeeper.bondedRoleConfig.MaxBond)
}
