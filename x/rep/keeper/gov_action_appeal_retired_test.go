package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// A module that retires an action closes the appeals still open against it:
// the appellant gets the whole bond back, nobody is slashed, and appeals of
// other types are left alone.
func TestOverturnOpenAppeals(t *testing.T) {
	f := initFixture(t)
	f.commonsKeeper.IsCouncilAuthorizedFn = func(context.Context, string, string, string) bool { return true }
	f.keeper.SetForumKeeper(&mockForumKeeper{actionSentinels: map[string]string{}})
	collect := &recordingAppealTarget{committed: sdkmath.ZeroInt()}
	f.keeper.RegisterModerationAppealTarget(types.GovActionType_GOV_ACTION_TYPE_COLLECT_HIDE, collect)
	aurora := sdk.AccAddress([]byte("appellant_aurora__"))
	zenith := sdk.AccAddress([]byte("appellant_zenith__"))
	setActiveMember(t, f.keeper, f.ctx, aurora)
	setActiveMember(t, f.keeper, f.ctx, zenith)

	retired := types.GovActionType_GOV_ACTION_TYPE_ARTIFACT_HIDE
	first, _, err := f.keeper.CreateGovActionAppeal(f.ctx, retired, "7", aurora, "restore my token")
	require.NoError(t, err)
	second, _, err := f.keeper.CreateGovActionAppeal(f.ctx, retired, "8", zenith, "restore my class")
	require.NoError(t, err)
	other, _, err := f.keeper.CreateGovActionAppeal(f.ctx, types.GovActionType_GOV_ACTION_TYPE_COLLECT_HIDE, "3", aurora, "restore my collection")
	require.NoError(t, err)

	refunds := map[string]sdkmath.Int{}
	f.bankKeeper.SendCoinsFn = func(_ context.Context, from, to sdk.AccAddress, amt sdk.Coins) error {
		require.True(t, from.Equals(keeper.AppealBondEscrowAddress()))
		refunds[to.String()] = amt[0].Amount
		return nil
	}
	f.bankKeeper.BurnCoinsFn = func(context.Context, string, sdk.Coins) error {
		t.Fatal("nothing is burned when a retired action's appeals close")
		return nil
	}

	n, err := f.keeper.OverturnOpenAppeals(f.ctx, retired, "upgrade:test", "the action is retired")
	require.NoError(t, err)
	require.Equal(t, 2, n)

	for id, appellant := range map[uint64]sdk.AccAddress{first: aurora, second: zenith} {
		appeal, err := f.keeper.GovActionAppeal.Get(f.ctx, id)
		require.NoError(t, err)
		require.Equal(t, types.GovAppealStatus_GOV_APPEAL_STATUS_OVERTURNED, appeal.Status)
		require.Equal(t, appeal.AppealBond, refunds[appellant.String()].String(), "the whole bond goes back")
		pending, err := f.keeper.PendingGovActionAppeals.Has(f.ctx, collections.Join(appeal.Deadline, id))
		require.NoError(t, err)
		require.False(t, pending, "a closed appeal leaves the deadline queue")
	}

	untouched, err := f.keeper.GovActionAppeal.Get(f.ctx, other)
	require.NoError(t, err)
	require.Equal(t, types.GovAppealStatus_GOV_APPEAL_STATUS_PENDING, untouched.Status)
	require.Empty(t, collect.outcomes)

	// A second pass finds nothing.
	n, err = f.keeper.OverturnOpenAppeals(f.ctx, retired, "upgrade:test", "the action is retired")
	require.NoError(t, err)
	require.Zero(t, n)

	// A late jury verdict or manual resolution finds the appeal closed.
	_, err = keeper.NewMsgServerImpl(f.keeper).ResolveGovActionAppeal(f.ctx, &types.MsgResolveGovActionAppeal{
		Resolver: sdk.AccAddress([]byte("ops_resolver______")).String(), AppealId: first,
		Verdict: types.GovAppealStatus_GOV_APPEAL_STATUS_UPHELD, Reason: "late",
	})
	require.Error(t, err)
}
