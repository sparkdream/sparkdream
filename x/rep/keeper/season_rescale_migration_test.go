package keeper_test

import (
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/types"
)

// sampleSeasonRescale is the shape of the testnet's rescale: 75 -> 350
// epochs, one season of accountability, TRUSTED after one season, slower
// reputation decay.
func sampleSeasonRescale() types.SeasonRescale {
	return types.SeasonRescale{
		FromSeasonDurationEpochs:           75,
		ToSeasonDurationEpochs:             350,
		FromInvitationAccountabilityEpochs: 75,
		ToInvitationAccountabilityEpochs:   350,
		FromTrustedMinSeasons:              2,
		ToTrustedMinSeasons:                1,
		FromReputationDecayRate:            math.LegacyNewDecWithPrec(5, 3),
		ToReputationDecayRate:              math.LegacyNewDecWithPrec(2, 3),
	}
}

func TestApplySeasonRescale(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	r := sampleSeasonRescale()

	// A network still on the old values.
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.SeasonDurationEpochs = 75
	params.InvitationAccountabilityEpochs = 75
	params.TrustLevelConfig.TrustedMinSeasons = 2
	params.ReputationDecayRate = math.LegacyNewDecWithPrec(5, 3)
	coreSeasons := params.TrustLevelConfig.CoreMinSeasons
	stakingPool := params.MaxStakingRewardsPerSeason
	require.NoError(t, k.Params.Set(ctx, params))

	for round := 0; round < 2; round++ { // running it again changes nothing
		require.NoError(t, k.ApplySeasonRescale(ctx, r))
		got, err := k.Params.Get(ctx)
		require.NoError(t, err)
		require.EqualValues(t, 350, got.SeasonDurationEpochs)
		require.EqualValues(t, 350, got.InvitationAccountabilityEpochs)
		require.EqualValues(t, 1, got.TrustLevelConfig.TrustedMinSeasons)
		require.True(t, got.ReputationDecayRate.Equal(math.LegacyNewDecWithPrec(2, 3)))
		// What the rescale does not name is untouched.
		require.Equal(t, coreSeasons, got.TrustLevelConfig.CoreMinSeasons)
		require.Equal(t, stakingPool, got.MaxStakingRewardsPerSeason)
		require.NoError(t, got.Validate())
	}
}

func TestApplySeasonRescaleKeepsWhatGovernanceChanged(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx

	// Governance already moved two of the values; the other two are still
	// the old ones.
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.SeasonDurationEpochs = 100
	params.InvitationAccountabilityEpochs = 75
	params.TrustLevelConfig.TrustedMinSeasons = 3
	params.ReputationDecayRate = math.LegacyNewDecWithPrec(5, 3)
	require.NoError(t, k.Params.Set(ctx, params))

	require.NoError(t, k.ApplySeasonRescale(ctx, sampleSeasonRescale()))
	got, err := k.Params.Get(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 100, got.SeasonDurationEpochs, "governance's season duration is kept")
	require.EqualValues(t, 3, got.TrustLevelConfig.TrustedMinSeasons, "and its TRUSTED requirement")
	require.EqualValues(t, 350, got.InvitationAccountabilityEpochs, "an untouched value still moves")
	require.True(t, got.ReputationDecayRate.Equal(math.LegacyNewDecWithPrec(2, 3)))

	// A network that matches nothing is left exactly as it was.
	params.SeasonDurationEpochs = 150
	params.InvitationAccountabilityEpochs = 150
	params.TrustLevelConfig.TrustedMinSeasons = 1
	params.ReputationDecayRate = math.LegacyNewDecWithPrec(4, 3)
	require.NoError(t, k.Params.Set(ctx, params))
	require.NoError(t, k.ApplySeasonRescale(ctx, sampleSeasonRescale()))
	got, err = k.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, params, got)
}

// Only the testnet build carries a rescale. On every other build the
// migration step is a no-op, whatever the network holds.
func TestMigrateSeasonRescaleIsANoOpOffTestnet(t *testing.T) {
	if _, ok := types.SeasonRescaleForUpgrade(); ok {
		t.Skip("this build carries a season rescale (testnet); see deploy/config/network/testnet/season_rescale_test.go")
	}

	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.SeasonDurationEpochs = 75 // the testnet's old value, on purpose
	params.InvitationAccountabilityEpochs = 75
	require.NoError(t, k.Params.Set(ctx, params))

	require.NoError(t, k.MigrateSeasonRescale(ctx))
	got, err := k.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, params, got)
}
