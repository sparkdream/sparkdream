package keeper_test

import (
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"sparkdream/x/federation/types"
	reptypes "sparkdream/x/rep/types"
)

func TestSyncVerifierBondedRoleConfig_WritesBondLimitsThrough(t *testing.T) {
	f := initFixture(t)

	params := types.DefaultParams()
	params.MaxVerifierBond = "3000000000"
	params.VerifierInactivityUnbondEpochs = 12
	require.NoError(t, params.Validate())
	require.NoError(t, f.keeper.SyncVerifierBondedRoleConfig(f.ctx, params))

	cfg, ok := f.repKeeper.bondedRoleConfigs[reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER]
	require.True(t, ok)
	require.Equal(t, "3000000000", cfg.MaxBond)
	require.Equal(t, uint64(12), cfg.InactivityUnbondEpochs)
}

func TestParamsValidate_RefusesVerifierCapBelowMinBond(t *testing.T) {
	params := types.DefaultParams()
	params.MaxVerifierBond = params.MinVerifierBond.SubRaw(1).String()
	require.ErrorContains(t, params.Validate(), "below the minimum bond")
}

func TestMigrateVerifierBondLimits(t *testing.T) {
	f := initFixture(t)

	// A network that predates the fields.
	params := types.DefaultParams()
	params.MaxVerifierBond = ""
	params.VerifierInactivityUnbondEpochs = 77
	params.MaxOperatorRewardPerEpoch = math.NewInt(999)
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.MigrateVerifierBondLimits(f.ctx))

	defaults := types.DefaultParams()
	got, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, defaults.MaxVerifierBond, got.MaxVerifierBond)
	require.Equal(t, defaults.VerifierInactivityUnbondEpochs, got.VerifierInactivityUnbondEpochs)
	require.Equal(t, defaults.MaxOperatorRewardPerEpoch, got.MaxOperatorRewardPerEpoch)
	cfg := f.repKeeper.bondedRoleConfigs[reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER]
	require.Equal(t, defaults.MaxVerifierBond, cfg.MaxBond)
}
