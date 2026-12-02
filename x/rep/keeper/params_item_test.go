package keeper_test

import (
	"testing"

	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// Every params write keeps the copy of epoch_blocks in step, so the epoch is
// a small read; a store written before the copy existed reads the params
// until the v3 migration writes it.
func TestEpochBlocksCopy(t *testing.T) {
	f := initFixture(t)
	ctx := sdk.UnwrapSDKContext(f.ctx).WithBlockHeight(1000)
	invariant := keeper.EpochBlocksCopyInvariant(f.keeper)

	p, err := f.keeper.Params.Get(ctx)
	require.NoError(t, err)
	p.EpochBlocks = 25
	require.NoError(t, f.keeper.Params.Set(ctx, p))
	epoch, err := f.keeper.GetCurrentEpoch(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(40), epoch)
	_, broken := invariant(ctx)
	require.False(t, broken)

	// The epoch no longer reads the params (several KB): one small read.
	gctx := ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	_, err = f.keeper.GetCurrentEpoch(gctx)
	require.NoError(t, err)
	t.Logf("GetCurrentEpoch gas: %d", gctx.GasMeter().GasConsumed())
	require.Less(t, gctx.GasMeter().GasConsumed(), uint64(1200))

	// A store from before this release: no copy. The epoch comes from the
	// params, the invariant reports the missing copy, the migration writes it.
	store := ctx.KVStore(f.storeKey)
	store.Delete(types.EpochBlocksKey)
	epoch, err = f.keeper.GetCurrentEpoch(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(40), epoch)
	_, broken = invariant(ctx)
	require.True(t, broken)
	require.NoError(t, f.keeper.MigrateEpochBlocksCopy(ctx))
	_, broken = invariant(ctx)
	require.False(t, broken)
	epoch, err = f.keeper.GetCurrentEpoch(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(40), epoch)
}
