package keeper_test

import (
	"context"
	"testing"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/session/keeper"
	"sparkdream/x/session/types"
)

// A session key's grantee gets its account when the grant is made, so a
// fresh, unfunded key signs its first exec with a known account number.

func granteeAccountGrantMsg(granter, grantee string, exp time.Time) *types.MsgCreateGrant {
	return &types.MsgCreateGrant{
		Granter:   granter,
		Grantee:   grantee,
		ExpiresAt: exp,
		Payload: &types.MsgCreateGrant_SessionKey{
			SessionKey: &types.SessionKeyPayload{
				AllowedMsgTypes: types.DefaultAllowedMsgTypes[:1],
				SpendLimit:      sdk.NewInt64Coin("uspark", 1_000_000),
				MaxExecCount:    10,
			},
		},
	}
}

func TestCreateGrant_SessionKeyCreatesGranteeAccount(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)
	exp := sdk.UnwrapSDKContext(f.ctx).BlockTime().Add(time.Hour)
	granter := testAddr("granter", f.addressCodec)

	// Unknown grantee, granter not allowed: the key is PENDING and the
	// account is still created, since the first exec accepts it.
	fresh := testAddr("fresh", f.addressCodec)
	_, err := ms.CreateGrant(f.ctx, granteeAccountGrantMsg(granter, fresh, exp))
	require.NoError(t, err)
	acc, ok := f.authKeeper.Created[fresh]
	require.True(t, ok, "grantee account created")
	require.Nil(t, acc.GetPubKey(), "the first signature sets the pub key")
	require.Zero(t, acc.GetSequence())

	// An existing account is left alone.
	existing := testAddr("existing", f.addressCodec)
	existingBz, err := f.addressCodec.StringToBytes(existing)
	require.NoError(t, err)
	f.authKeeper.GetAccountFn = func(_ context.Context, addr sdk.AccAddress) sdk.AccountI {
		if addr.Equals(sdk.AccAddress(existingBz)) {
			return authtypes.NewBaseAccount(addr, nil, 99, 7)
		}
		if a, ok := f.authKeeper.Created[addr.String()]; ok {
			return a
		}
		return nil
	}
	_, err = ms.CreateGrant(f.ctx, granteeAccountGrantMsg(granter, existing, exp))
	require.NoError(t, err)
	_, ok = f.authKeeper.Created[existing]
	require.False(t, ok, "existing account not rewritten")
}

func TestCreateGrant_BlockedGranteeGetsNoAccount(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)
	exp := sdk.UnwrapSDKContext(f.ctx).BlockTime().Add(time.Hour)
	granter := testAddr("granter", f.addressCodec)
	blocked := testAddr("blocked", f.addressCodec)
	f.bankKeeper.blocked = map[string]bool{blocked: true}

	_, err := ms.CreateGrant(f.ctx, granteeAccountGrantMsg(granter, blocked, exp))
	require.NoError(t, err)
	_, ok := f.authKeeper.Created[blocked]
	require.False(t, ok)
}

func TestCreateGrant_PayoutGranteeGetsNoAccount(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)
	exp := sdk.UnwrapSDKContext(f.ctx).BlockTime().Add(72 * time.Hour)
	granter := testAddr("granter", f.addressCodec)
	grantee := testAddr("grantee", f.addressCodec)

	_, err := ms.CreateGrant(f.ctx, &types.MsgCreateGrant{
		Granter:   granter,
		Grantee:   grantee,
		ExpiresAt: exp,
		Payload: &types.MsgCreateGrant_RecurringPull{
			RecurringPull: &types.RecurringPullPayload{
				AmountPerPeriod: sdk.NewInt64Coin("uspark", 1_000_000),
				PeriodSeconds:   86_400,
			},
		},
	})
	require.NoError(t, err)
	require.Empty(t, f.authKeeper.Created)
}

func TestCreateSession_CreatesGranteeAccount(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)
	exp := sdk.UnwrapSDKContext(f.ctx).BlockTime().Add(time.Hour)
	granter := testAddr("granter", f.addressCodec)
	grantee := testAddr("grantee", f.addressCodec)

	_, err := ms.CreateSession(f.ctx, &types.MsgCreateSession{
		Granter:         granter,
		Grantee:         grantee,
		AllowedMsgTypes: types.DefaultAllowedMsgTypes[:1],
		SpendLimit:      sdk.NewInt64Coin("uspark", 1_000_000),
		Expiration:      exp,
		MaxExecCount:    10,
	})
	require.NoError(t, err)
	_, ok := f.authKeeper.Created[grantee]
	require.True(t, ok)
}

// The v2 -> v3 migration creates the accounts of grantees of live session
// keys granted before the upgrade, and of no other grant.
func TestMigrateV2ToV3CreatesSessionGranteeAccounts(t *testing.T) {
	f := initFixture(t)
	now := sdk.UnwrapSDKContext(f.ctx).BlockTime()
	granter := testAddr("granter", f.addressCodec)
	live := testAddr("live", f.addressCodec)
	pending := testAddr("pending", f.addressCodec)
	expired := testAddr("expired", f.addressCodec)
	revoked := testAddr("revoked", f.addressCodec)
	payout := testAddr("payout", f.addressCodec)

	grants := []types.Grant{
		{Id: 1, Type: types.GrantType_GRANT_TYPE_SESSION_KEY, Status: types.GrantStatus_GRANT_STATUS_ACTIVE, Grantee: live, ExpiresAt: now.Add(time.Hour)},
		{Id: 2, Type: types.GrantType_GRANT_TYPE_SESSION_KEY, Status: types.GrantStatus_GRANT_STATUS_PENDING, Grantee: pending, ExpiresAt: now.Add(time.Hour)},
		{Id: 3, Type: types.GrantType_GRANT_TYPE_SESSION_KEY, Status: types.GrantStatus_GRANT_STATUS_ACTIVE, Grantee: expired, ExpiresAt: now.Add(-time.Second)},
		{Id: 4, Type: types.GrantType_GRANT_TYPE_SESSION_KEY, Status: types.GrantStatus_GRANT_STATUS_REVOKED, Grantee: revoked, ExpiresAt: now.Add(time.Hour)},
		{Id: 5, Type: types.GrantType_GRANT_TYPE_RECURRING_PULL, Status: types.GrantStatus_GRANT_STATUS_ACTIVE, Grantee: payout, ExpiresAt: now.Add(time.Hour)},
	}
	for _, g := range grants {
		g.Granter = granter
		require.NoError(t, f.keeper.Grants.Set(f.ctx, g.Id, g))
	}
	require.NoError(t, f.keeper.Params.Set(f.ctx, types.DefaultParams()))

	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	require.Len(t, f.authKeeper.Created, 2)
	require.Contains(t, f.authKeeper.Created, live)
	require.Contains(t, f.authKeeper.Created, pending)

	// Running it again recreates nothing: the accounts keep their numbers.
	liveNum := f.authKeeper.Created[live].GetAccountNumber()
	pendingNum := f.authKeeper.Created[pending].GetAccountNumber()
	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	require.Len(t, f.authKeeper.Created, 2)
	require.Equal(t, liveNum, f.authKeeper.Created[live].GetAccountNumber())
	require.Equal(t, pendingNum, f.authKeeper.Created[pending].GetAccountNumber())
}

// A sign-in never signs on chain with the granter's fee budget, so its
// grantee gets no account, at creation or in the migration.
func TestCreateGrant_SignInGranteeGetsNoAccount(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)
	exp := sdk.UnwrapSDKContext(f.ctx).BlockTime().Add(time.Hour)
	granter := testAddr("granter", f.addressCodec)
	grantee := testAddr("grantee", f.addressCodec)

	_, err := ms.CreateGrant(f.ctx, signInGrant(granter, grantee, "app.example.org", exp))
	require.NoError(t, err)
	require.Empty(t, f.authKeeper.Created)

	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	require.Empty(t, f.authKeeper.Created)
}

// The module bypass creates the account like the message does.
func TestCreateGrantOnBehalfOf_SessionKeyCreatesGranteeAccount(t *testing.T) {
	f := initFixture(t)
	exp := sdk.UnwrapSDKContext(f.ctx).BlockTime().Add(time.Hour)
	caller := authtypes.NewModuleAddress("commons").String()
	setAllowlist(t, f, caller)
	granter := testAddr("granter", f.addressCodec)
	grantee := testAddr("grantee", f.addressCodec)

	_, err := f.keeper.CreateGrantOnBehalfOf(f.ctx, caller, granteeAccountGrantMsg(granter, grantee, exp))
	require.NoError(t, err)
	require.Contains(t, f.authKeeper.Created, grantee)
}
