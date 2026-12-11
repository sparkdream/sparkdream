package keeper_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"cosmossdk.io/collections"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	"github.com/stretchr/testify/require"

	blogtypes "sparkdream/x/blog/types"
	"sparkdream/x/session/keeper"
	module "sparkdream/x/session/module"
	"sparkdream/x/session/types"
)

// The v1 -> v2 migration admits the x/rep work messages and the x/storage
// worker messages on a chain whose allowlist predates them, keeps what was
// there, and is harmless to run on a list that already holds them.
func TestMigrateV1ToV2AdmitsRepAndStorageMessages(t *testing.T) {
	f := initFixture(t)
	added := map[string]bool{}
	for _, list := range [][]string{types.RepWorkMsgTypes, types.StorageWorkerMsgTypes} {
		for _, m := range list {
			added[m] = true
		}
	}
	require.Len(t, types.StorageWorkerMsgTypes, 5)

	// A pre-upgrade chain: the defaults without the new entries, and an
	// active list the Operations Committee had narrowed.
	params := types.DefaultParams()
	var old []string
	for _, m := range params.MaxAllowedMsgTypes {
		if !added[m] {
			old = append(old, m)
		}
	}
	params.MaxAllowedMsgTypes = old
	params.AllowedMsgTypes = append([]string(nil), old[:3]...)
	require.NoError(t, params.Validate())
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.MigrateV1ToV2(f.ctx))
	got, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Len(t, got.MaxAllowedMsgTypes, len(old)+len(added))
	require.Len(t, got.AllowedMsgTypes, 3+len(added))
	require.Equal(t, old, got.MaxAllowedMsgTypes[:len(old)])
	for m := range added {
		require.Contains(t, got.MaxAllowedMsgTypes, m)
		require.Contains(t, got.AllowedMsgTypes, m)
	}

	require.NoError(t, f.keeper.MigrateV1ToV2(f.ctx))
	again, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, got, again)
}

// The v2 -> v3 migration admits the x/forum member poll messages and the
// x/season profile message on a chain whose allowlist predates them, keeps what was there, and is harmless to
// run on a list that already holds them.
func TestMigrateV2ToV3AdmitsPollAndProfileMessages(t *testing.T) {
	f := initFixture(t)
	news := append(append(append([]string(nil), types.ForumPollMsgTypes...), types.ForumDiscussionMsgTypes...), types.SeasonProfileMsgTypes...)
	added := map[string]bool{}
	for _, m := range news {
		added[m] = true
	}
	require.Len(t, added, 7)

	params := types.DefaultParams()
	var old []string
	for _, m := range params.MaxAllowedMsgTypes {
		if !added[m] {
			old = append(old, m)
		}
	}
	require.Len(t, old, len(params.MaxAllowedMsgTypes)-len(added), "the new messages are in the default ceiling")
	// A list from before the upgrade also names the messages it retired.
	params.MaxAllowedMsgTypes = append(append([]string(nil), types.RetiredMsgTypes...), old...)
	params.AllowedMsgTypes = append(append([]string(nil), types.RetiredMsgTypes...), old[:3]...)
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	got, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, append(append([]string(nil), old...), news...), got.MaxAllowedMsgTypes)
	require.Equal(t, append(append([]string(nil), old[:3]...), news...), got.AllowedMsgTypes)

	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	again, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, got, again)
}

// The v3 -> v4 migration admits x/artifact's MsgInscribe on a chain whose
// allowlist predates it, keeps what was there (a narrowed active list stays
// narrowed), and is harmless to run twice.
func TestMigrateV3ToV4AdmitsInscribe(t *testing.T) {
	f := initFixture(t)
	require.Len(t, types.ArtifactInscribeMsgTypes, 1)
	inscribe := types.ArtifactInscribeMsgTypes[0]

	params := types.DefaultParams()
	var old []string
	for _, m := range params.MaxAllowedMsgTypes {
		if m != inscribe {
			old = append(old, m)
		}
	}
	require.Len(t, old, len(params.MaxAllowedMsgTypes)-1, "MsgInscribe is in the default ceiling")
	params.MaxAllowedMsgTypes = append([]string(nil), old...)
	params.AllowedMsgTypes = append([]string(nil), old[:3]...)
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.MigrateV3ToV4(f.ctx))
	got, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, append(append([]string(nil), old...), inscribe), got.MaxAllowedMsgTypes)
	require.Equal(t, append(append([]string(nil), old[:3]...), inscribe), got.AllowedMsgTypes)

	require.NoError(t, f.keeper.MigrateV3ToV4(f.ctx))
	again, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, got, again)
}

// The v2 -> v3 migration removes a scheduled exec whose inner message no
// longer exists and refunds its gas deposit: the record cannot fire and no
// longer marshals to JSON. Other grants are left alone.
func TestMigrateV2ToV3RemovesRetiredOneshots(t *testing.T) {
	f := initFixture(t)
	f.keeper.SetRouter(eventRouter{})
	ms := keeper.NewMsgServerImpl(f.keeper)
	now := sdk.UnwrapSDKContext(f.ctx).BlockTime()
	granter, grantee := testAddr("granter", f.addressCodec), testAddr("grantee", f.addressCodec)
	fireAt := now.Add(2 * time.Hour).Unix()

	kept := execOneshot(t, f, ms, granter, grantee, fireAt, now.Add(24*time.Hour))
	gone := execOneshot(t, f, ms, granter, grantee, fireAt, now.Add(24*time.Hour))

	// What a pre-upgrade chain holds: the same grant, carrying the x/name
	// display-name message this release removed.
	g, err := f.keeper.Grants.Get(f.ctx, gone)
	require.NoError(t, err)
	g.GetScheduledOneshot().GetExec().Msg = &codectypes.Any{
		TypeUrl: "/sparkdream.name.v1.MsgSetDisplayName",
		Value:   []byte{0x0a, 0x01, 0x41},
	}
	require.NoError(t, f.keeper.Grants.Set(f.ctx, gone, g))
	deposit, err := f.keeper.OneshotGasDeposit.Get(f.ctx, gone)
	require.NoError(t, err)
	require.False(t, deposit.IsZero())

	var refunded sdk.Coins
	var refundedTo string
	f.bankKeeper.SendCoinsFromModuleToAccountFn = func(_ context.Context, _ string, to sdk.AccAddress, amt sdk.Coins) error {
		s, err := f.addressCodec.BytesToString(to)
		require.NoError(t, err)
		refundedTo, refunded = s, refunded.Add(amt...)
		return nil
	}

	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))

	_, err = f.keeper.Grants.Get(f.ctx, gone)
	require.ErrorIs(t, err, collections.ErrNotFound)
	_, err = f.keeper.OneshotGasDeposit.Get(f.ctx, gone)
	require.ErrorIs(t, err, collections.ErrNotFound)
	has, err := f.keeper.GrantsByFireTime.Has(f.ctx, collections.Join(fireAt, gone))
	require.NoError(t, err)
	require.False(t, has, "the fire index entry goes with the grant")
	require.Equal(t, sdk.NewCoins(deposit), refunded)
	require.Equal(t, granter, refundedTo)

	_, err = f.keeper.Grants.Get(f.ctx, kept)
	require.NoError(t, err, "a scheduled exec of a live message stays")
	has, err = f.keeper.GrantsByFireTime.Has(f.ctx, collections.Join(fireAt, kept))
	require.NoError(t, err)
	require.True(t, has)

	// Every grant left marshals to JSON, as the list queries and a genesis
	// export need.
	gs, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)
	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	blogtypes.RegisterInterfaces(encCfg.InterfaceRegistry)
	_, err = encCfg.Codec.MarshalJSON(gs)
	require.NoError(t, err)
}

// A deposit refund the bank refuses does not stop the upgrade: the grant is
// removed all the same.
func TestMigrateV2ToV3SurvivesAFailedRefund(t *testing.T) {
	f := initFixture(t)
	f.keeper.SetRouter(eventRouter{})
	ms := keeper.NewMsgServerImpl(f.keeper)
	now := sdk.UnwrapSDKContext(f.ctx).BlockTime()
	granter, grantee := testAddr("granter", f.addressCodec), testAddr("grantee", f.addressCodec)
	fireAt := now.Add(2 * time.Hour).Unix()

	id := execOneshot(t, f, ms, granter, grantee, fireAt, now.Add(24*time.Hour))
	g, err := f.keeper.Grants.Get(f.ctx, id)
	require.NoError(t, err)
	g.GetScheduledOneshot().GetExec().Msg = &codectypes.Any{
		TypeUrl: "/sparkdream.name.v1.MsgSetDisplayName",
		Value:   []byte{0x0a, 0x01, 0x41},
	}
	require.NoError(t, f.keeper.Grants.Set(f.ctx, id, g))

	f.bankKeeper.SendCoinsFromModuleToAccountFn = func(context.Context, string, sdk.AccAddress, sdk.Coins) error {
		return errors.New("bank refused")
	}

	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))

	_, err = f.keeper.Grants.Get(f.ctx, id)
	require.ErrorIs(t, err, collections.ErrNotFound)
	_, err = f.keeper.OneshotGasDeposit.Get(f.ctx, id)
	require.ErrorIs(t, err, collections.ErrNotFound)

	var failed string
	for _, e := range sdk.UnwrapSDKContext(f.ctx).EventManager().Events() {
		if e.Type != "grant_revoked" {
			continue
		}
		for _, a := range e.Attributes {
			if a.Key == "refund_failed" {
				failed = a.Value
			}
		}
	}
	require.NotEmpty(t, failed, "the event names the deposit that was not refunded")
}
