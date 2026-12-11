package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/address"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	icatypes "github.com/cosmos/ibc-go/v10/modules/apps/27-interchain-accounts/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/keeper"
	module "sparkdream/x/rep/module"
	"sparkdream/x/rep/types"
)

// accountsAuthKeeper serves fixed accounts by address.
type accountsAuthKeeper struct {
	codec    address.Codec
	accounts map[string]sdk.AccountI
}

func (a accountsAuthKeeper) AddressCodec() address.Codec { return a.codec }
func (a accountsAuthKeeper) GetAccount(_ context.Context, addr sdk.AccAddress) sdk.AccountI {
	return a.accounts[string(addr)]
}
func (a accountsAuthKeeper) NewAccountWithAddress(_ context.Context, addr sdk.AccAddress) sdk.AccountI {
	return authtypes.NewBaseAccountWithAddress(addr)
}
func (a accountsAuthKeeper) SetAccount(_ context.Context, acc sdk.AccountI) {
	a.accounts[string(acc.GetAddress())] = acc
}

// Part 4 handoff: an interchain account is not a person. It must not be
// invited, accept an invitation, sign a vault or be a migration target.
func TestIsPersonalAddress_RefusesInterchainAccounts(t *testing.T) {
	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	codec := addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)
	ctx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_personal")).Ctx

	ica := sdk.AccAddress([]byte("ica-account________"))
	person := sdk.AccAddress([]byte("person-account_____"))
	icaAcc := icatypes.NewInterchainAccount(authtypes.NewBaseAccountWithAddress(ica), "controller-owner")
	auth := accountsAuthKeeper{codec: codec, accounts: map[string]sdk.AccountI{
		string(ica):    icaAcc,
		string(person): authtypes.NewBaseAccountWithAddress(person),
	}}
	k := keeper.NewKeeper(runtime.NewKVStoreService(storeKey), encCfg.Codec, codec,
		authtypes.NewModuleAddress(types.GovModuleName), auth, &mockBankKeeper{}, nil)

	err := k.IsPersonalAddress(ctx, ica.String())
	require.Error(t, err)
	require.Contains(t, err.Error(), "interchain account")
	require.NoError(t, k.IsPersonalAddress(ctx, person.String()))
}

// Part 7 handoff: no identity moves while x/season is in maintenance mode;
// a due migration waits in the queue and finalizes once maintenance ends.
func TestMigrationFinalizationWaitsOutSeasonMaintenance(t *testing.T) {
	f := migrationFixture(t)
	a := sdk.AccAddress([]byte("maint-a____________"))
	b := sdk.AccAddress([]byte("maint-b____________"))
	seedMigrant(t, f, a, 1)
	id, err := f.keeper.RequestKeyMigration(f.ctx, a.String(), b.String())
	require.NoError(t, err)
	require.NoError(t, f.keeper.AcceptMigration(f.ctx, b.String(), id))
	advance(f, mustParams(t, f).KeyMigrationDelay+1, 1)

	f.seasonKeeper.MaintenanceMode = true
	f.keeper.ProcessMigrations(f.ctx)
	m, _ := f.keeper.GetMemberMigration(f.ctx, id)
	require.Equal(t, types.MigrationStatus_MIGRATION_STATUS_ACCEPTED, m.Status)
	require.False(t, f.keeper.IsTombstoned(f.ctx, a.String()))

	f.seasonKeeper.MaintenanceMode = false
	advance(f, 1, 1)
	f.keeper.ProcessMigrations(f.ctx)
	m, _ = f.keeper.GetMemberMigration(f.ctx, id)
	require.Equal(t, types.MigrationStatus_MIGRATION_STATUS_FINALIZED, m.Status, m.FailureReason)
}

// An invitation creates the invitee's account when it has none, so a new
// address can sign its acceptance, and leaves an existing account alone.
// The migration does the same for invitations already pending.
func TestInviteeAccounts(t *testing.T) {
	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	codec := addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)
	ctx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_invitee")).Ctx

	fresh := sdk.AccAddress([]byte("fresh-invitee______"))
	known := sdk.AccAddress([]byte("known-invitee______"))
	knownAcc := authtypes.NewBaseAccountWithAddress(known)
	require.NoError(t, knownAcc.SetSequence(7))
	auth := accountsAuthKeeper{codec: codec, accounts: map[string]sdk.AccountI{string(known): knownAcc}}
	k := keeper.NewKeeper(runtime.NewKVStoreService(storeKey), encCfg.Codec, codec,
		authtypes.NewModuleAddress(types.GovModuleName), auth, &mockBankKeeper{}, nil)

	pending := types.InvitationStatus_INVITATION_STATUS_PENDING
	for _, inv := range []types.Invitation{
		{Id: 1, InviteeAddress: fresh.String(), Status: pending, CreatedEpoch: 3},
		{Id: 2, InviteeAddress: known.String(), Status: pending, CreatedEpoch: 4},
	} {
		require.NoError(t, k.Invitation.Set(ctx, inv.Id, inv))
		require.NoError(t, k.PendingInvitations.Set(ctx, collections.Join(inv.CreatedEpoch, inv.Id)))
	}

	// Entries that must create nothing: a reserved address (a plain account
	// there would break the module account made later) and an index entry
	// whose invitation is no longer pending.
	reserved := sdk.AccAddress([]byte("reserved-address___"))
	k.AddReservedAddress(reserved.String())
	closed := sdk.AccAddress([]byte("closed-invitee_____"))
	for _, inv := range []types.Invitation{
		{Id: 3, InviteeAddress: reserved.String(), Status: pending, CreatedEpoch: 5},
		{Id: 4, InviteeAddress: closed.String(), Status: types.InvitationStatus_INVITATION_STATUS_REVOKED, CreatedEpoch: 5},
	} {
		require.NoError(t, k.Invitation.Set(ctx, inv.Id, inv))
		require.NoError(t, k.PendingInvitations.Set(ctx, collections.Join(inv.CreatedEpoch, inv.Id)))
	}

	require.NoError(t, k.MigrateInviteeAccounts(ctx))
	require.NotNil(t, auth.GetAccount(ctx, fresh))
	require.Nil(t, auth.GetAccount(ctx, reserved))
	require.Nil(t, auth.GetAccount(ctx, closed))
	require.Equal(t, uint64(7), auth.GetAccount(ctx, known).GetSequence())
}

// MsgInviteMember's keeper path creates the account of an invitee that has
// none, in the inviter's tx, and does not touch one that exists.
func TestCreateInvitationCreatesInviteeAccount(t *testing.T) {
	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	codec := addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)
	ctx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_invite_acc")).Ctx
	ctx = ctx.WithBlockHeight(1)

	inviter := sdk.AccAddress([]byte("inviter-account____"))
	fresh := sdk.AccAddress([]byte("fresh-invitee______"))
	known := sdk.AccAddress([]byte("known-invitee______"))
	knownAcc := authtypes.NewBaseAccountWithAddress(known)
	require.NoError(t, knownAcc.SetSequence(7))
	auth := accountsAuthKeeper{codec: codec, accounts: map[string]sdk.AccountI{
		string(inviter): authtypes.NewBaseAccountWithAddress(inviter),
		string(known):   knownAcc,
	}}
	k := keeper.NewKeeper(runtime.NewKVStoreService(storeKey), encCfg.Codec, codec,
		authtypes.NewModuleAddress(types.GovModuleName), auth, &mockBankKeeper{}, nil)
	k.SetSeasonKeeper(&mockSeasonKeeper{
		GetCurrentSeasonFn: func(context.Context) (types.SeasonState, error) {
			return types.SeasonState{}, nil
		},
	})
	k.SetIdentityKeeper(mockIdentityKeeper{})
	gen := types.DefaultGenesis()
	gen.Params = pinnedCreditsParams()
	require.NoError(t, k.InitGenesis(ctx, *gen))

	require.NoError(t, k.Member.Set(ctx, inviter.String(), types.Member{
		Address:           inviter.String(),
		DreamBalance:      keeper.PtrInt(math.NewInt(1_000_000_000)),
		StakedDream:       keeper.PtrInt(math.ZeroInt()),
		LifetimeEarned:    keeper.PtrInt(math.ZeroInt()),
		LifetimeBurned:    keeper.PtrInt(math.ZeroInt()),
		InvitationCredits: 5,
		TrustLevel:        types.TrustLevel_TRUST_LEVEL_ESTABLISHED,
	}))

	require.Nil(t, auth.GetAccount(ctx, fresh), "no account before the invitation")
	_, err := k.CreateInvitation(ctx, inviter, fresh, math.NewInt(200_000_000), nil)
	require.NoError(t, err)
	acc := auth.GetAccount(ctx, fresh)
	require.NotNil(t, acc, "the invitation creates the account")
	require.Equal(t, uint64(0), acc.GetSequence(), "never signed: the acceptance fee is waived")

	_, err = k.CreateInvitation(ctx, inviter, known, math.NewInt(200_000_000), nil)
	require.NoError(t, err)
	require.Equal(t, uint64(7), auth.GetAccount(ctx, known).GetSequence(), "an existing account is left alone")

	// A refused invitation creates nothing.
	refused := sdk.AccAddress([]byte("refused-invitee____"))
	_, err = k.CreateInvitation(ctx, inviter, refused, math.NewInt(1), nil)
	require.Error(t, err)
	require.Nil(t, auth.GetAccount(ctx, refused))
}
