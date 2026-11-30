package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/season/types"
)

func TestApplySeasonRescale(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	// 100 epochs fits the alias horizon of every build; the testnet's own
	// 350 only fits the testnet's wider one (checked under the testnet tag
	// in deploy/config/network/testnet/season_rescale_test.go).
	const to = int64(100)
	r := reptypes.SeasonRescale{FromSeasonDurationEpochs: 75, ToSeasonDurationEpochs: to}

	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.SeasonDurationEpochs = 75
	require.NoError(t, k.Params.Set(ctx, params))
	// The season already running keeps its end block.
	season := types.Season{Number: 1, Name: "aurora", StartBlock: 1, EndBlock: 75*params.EpochBlocks + 1, Status: types.SeasonStatus_SEASON_STATUS_ACTIVE}
	require.NoError(t, k.Season.Set(ctx, season))

	for round := 0; round < 2; round++ { // running it again changes nothing
		require.NoError(t, k.ApplySeasonRescale(ctx, r))
		got, err := k.Params.Get(ctx)
		require.NoError(t, err)
		require.EqualValues(t, to, got.SeasonDurationEpochs)
		require.NoError(t, got.Validate())
		after, err := k.Season.Get(ctx)
		require.NoError(t, err)
		require.Equal(t, season, after)
	}

	// A duration governance already changed is kept.
	params.SeasonDurationEpochs = 120
	require.NoError(t, k.Params.Set(ctx, params))
	require.NoError(t, k.ApplySeasonRescale(ctx, r))
	got, err := k.Params.Get(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 120, got.SeasonDurationEpochs)
}

// Only the testnet build carries a rescale: elsewhere the migration step
// leaves the duration alone, even one equal to the testnet's old value.
func TestMigrateSeasonRescaleIsANoOpOffTestnet(t *testing.T) {
	if _, ok := reptypes.SeasonRescaleForUpgrade(); ok {
		t.Skip("this build carries a season rescale (testnet); see deploy/config/network/testnet/season_rescale_test.go")
	}

	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.SeasonDurationEpochs = 75
	require.NoError(t, k.Params.Set(ctx, params))

	require.NoError(t, k.MigrateSeasonRescale(ctx))
	got, err := k.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, params, got)
}

// A rescale that would make the longest possible season exceed x/rep's
// alias dedup horizon is refused, not stored.
func TestApplySeasonRescaleRefusesASeasonPastTheHorizon(t *testing.T) {
	if reptypes.AliasDedupHorizonEpochs >= 1<<40 {
		t.Skip("the test build widens the horizon; the bound is checked on the network builds (deploy/config/network/testnet)")
	}
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.SeasonDurationEpochs = 75
	require.NoError(t, k.Params.Set(ctx, params))
	tooLong := reptypes.AliasDedupHorizonEpochs + 1
	require.ErrorIs(t, k.ApplySeasonRescale(ctx, reptypes.SeasonRescale{
		FromSeasonDurationEpochs: 75, ToSeasonDurationEpochs: tooLong,
	}), types.ErrInvalidParams)
}
