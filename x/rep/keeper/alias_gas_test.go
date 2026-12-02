package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/types"
)

// RecentAddressesOf runs inside other modules' gas-tight handlers, several
// times a message. A member who never migrated has no predecessor to date,
// so the lookup must not read rep's params (several KB) for the epoch; a
// member who did still gets exactly the predecessors inside the horizon.
func TestRecentAddressesOfGas(t *testing.T) {
	f := migrationFixture(t)
	p := mustParams(t, f)
	p.EpochBlocks = 10
	require.NoError(t, f.keeper.Params.Set(f.ctx, p))
	epoch := 3*types.AliasDedupHorizonEpochs + 5
	f.ctx = sdk.UnwrapSDKContext(f.ctx).WithBlockHeight(epoch * p.EpochBlocks)

	plain := sdk.AccAddress([]byte("never-migrated_____")).String()
	gctx := sdk.UnwrapSDKContext(f.ctx).WithGasMeter(storetypes.NewInfiniteGasMeter())
	require.Equal(t, []string{plain}, f.keeper.RecentAddressesOf(gctx, plain))
	used := gctx.GasMeter().GasConsumed()
	t.Logf("RecentAddressesOf gas, never migrated: %d", used)
	require.Less(t, used, uint64(3000), "no params read for a member who never migrated")

	current := sdk.AccAddress([]byte("current-key________")).String()
	recent := sdk.AccAddress([]byte("recent-key_________")).String()
	old := sdk.AccAddress([]byte("old-key____________")).String()
	require.NoError(t, f.keeper.MigratedFrom.Set(f.ctx, collections.Join3(current, epoch-1, recent)))
	require.NoError(t, f.keeper.MigratedFrom.Set(f.ctx, collections.Join3(current, epoch-types.AliasDedupHorizonEpochs-1, old)))
	require.Equal(t, []string{current, recent}, f.keeper.RecentAddressesOf(f.ctx, current),
		"a predecessor older than the horizon is left out")
}
