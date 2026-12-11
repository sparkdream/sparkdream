package ante_test

import (
	"context"
	"testing"
	"time"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	"github.com/stretchr/testify/require"
	protov2 "google.golang.org/protobuf/proto"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/ante"
	"sparkdream/x/rep/keeper"
	module "sparkdream/x/rep/module"
	"sparkdream/x/rep/types"
)

type feeTx struct {
	msgs      []sdk.Msg
	fee       sdk.Coins
	gas       uint64
	payer     []byte
	granter   []byte
	unordered bool
}

func (t feeTx) GetMsgs() []sdk.Msg                    { return t.msgs }
func (t feeTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }
func (t feeTx) GetFee() sdk.Coins                     { return t.fee }
func (t feeTx) GetGas() uint64                        { return t.gas }
func (t feeTx) FeePayer() []byte                      { return t.payer }
func (t feeTx) FeeGranter() []byte                    { return t.granter }
func (t feeTx) GetUnordered() bool                    { return t.unordered }
func (t feeTx) GetTimeoutTimeStamp() time.Time        { return time.Time{} }

type accounts map[string]sdk.AccountI

func (a accounts) GetAccount(_ context.Context, addr sdk.AccAddress) sdk.AccountI {
	return a[string(addr)]
}

// The fee of an acceptance is waived only for the pending invitation's own
// invitee, signing for the first time, in a tx that carries nothing else
// and declares no fee and bounded gas.
func TestInvitationFeeDecorator(t *testing.T) {
	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	codec := addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)
	ctx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_invfee")).Ctx
	k := keeper.NewKeeper(runtime.NewKVStoreService(storeKey), encCfg.Codec, codec,
		authtypes.NewModuleAddress(types.GovModuleName), nil, nil, nil)

	invitee := sdk.AccAddress([]byte("invitee-account____"))
	used := sdk.AccAddress([]byte("used-account_______"))
	noAccount := sdk.AccAddress([]byte("no-account_________"))
	keyed := sdk.AccAddress([]byte("keyed-account______"))
	// An unordered tx records the signer's key and leaves the sequence at 0.
	keyedAcc := authtypes.NewBaseAccountWithAddress(keyed)
	require.NoError(t, keyedAcc.SetPubKey(secp256k1.GenPrivKey().PubKey()))
	usedAcc := authtypes.NewBaseAccountWithAddress(used)
	require.NoError(t, usedAcc.SetSequence(1))
	ak := accounts{
		string(invitee): authtypes.NewBaseAccountWithAddress(invitee),
		string(used):    usedAcc,
		string(keyed):   keyedAcc,
	}

	pending := types.InvitationStatus_INVITATION_STATUS_PENDING
	for id, inv := range map[uint64]types.Invitation{
		1: {Id: 1, InviteeAddress: invitee.String(), Status: pending},
		2: {Id: 2, InviteeAddress: invitee.String(), Status: types.InvitationStatus_INVITATION_STATUS_ACCEPTED},
		3: {Id: 3, InviteeAddress: used.String(), Status: pending},
		4: {Id: 4, InviteeAddress: noAccount.String(), Status: pending},
		5: {Id: 5, InviteeAddress: keyed.String(), Status: pending},
	} {
		require.NoError(t, k.Invitation.Set(ctx, id, inv))
	}

	accept := func(who sdk.AccAddress, id uint64) sdk.Msg {
		return &types.MsgAcceptInvitation{Invitee: who.String(), InvitationId: id,
			AcceptedContentLicense: commontypes.ChainContentLicense}
	}
	with := func(edit func(*types.MsgAcceptInvitation)) sdk.Msg {
		msg := accept(invitee, 1).(*types.MsgAcceptInvitation)
		edit(msg)
		return msg
	}
	someFee := sdk.NewCoins(sdk.NewCoin("uspark", math.NewInt(1)))

	cases := []struct {
		name string
		tx   feeTx
		want bool
	}{
		{"new invitee, no fee", feeTx{msgs: []sdk.Msg{accept(invitee, 1)}, gas: 300_000}, true},
		{"a declared fee is charged as usual", feeTx{msgs: []sdk.Msg{accept(invitee, 1)}, fee: someFee, gas: 300_000}, false},
		{"too much gas", feeTx{msgs: []sdk.Msg{accept(invitee, 1)}, gas: ante.InvitationFeeWaiverMaxGas + 1}, false},
		{"invitation not pending", feeTx{msgs: []sdk.Msg{accept(invitee, 2)}, gas: 300_000}, false},
		{"unknown invitation", feeTx{msgs: []sdk.Msg{accept(invitee, 99)}, gas: 300_000}, false},
		{"someone else's invitation", feeTx{msgs: []sdk.Msg{accept(invitee, 3)}, gas: 300_000}, false},
		{"account has signed before", feeTx{msgs: []sdk.Msg{accept(used, 3)}, gas: 300_000}, false},
		{"no account", feeTx{msgs: []sdk.Msg{accept(noAccount, 4)}, gas: 300_000}, false},
		{"a second message", feeTx{msgs: []sdk.Msg{accept(invitee, 1), accept(invitee, 1)}, gas: 300_000}, false},
		{"another message", feeTx{msgs: []sdk.Msg{&banktypes.MsgSend{}}, gas: 300_000}, false},
		{"gas at the limit", feeTx{msgs: []sdk.Msg{accept(invitee, 1)}, gas: ante.InvitationFeeWaiverMaxGas}, true},
		{"with a recovery commitment", feeTx{msgs: []sdk.Msg{with(func(m *types.MsgAcceptInvitation) {
			m.RecoveryCommitment = make([]byte, types.RecoveryCommitmentSize)
		})}, gas: 300_000}, true},
		{"invitee named as fee payer", feeTx{msgs: []sdk.Msg{accept(invitee, 1)}, gas: 300_000, payer: invitee}, true},
		// An unordered tx never advances the sequence: waived, it would be free without end.
		{"unordered tx", feeTx{msgs: []sdk.Msg{accept(invitee, 1)}, gas: 300_000, unordered: true}, false},
		{"sequence 0 but a key on the account", feeTx{msgs: []sdk.Msg{accept(keyed, 5)}, gas: 300_000}, false},
		// What the handler would refuse must not spend the one free tx.
		{"content license not accepted", feeTx{msgs: []sdk.Msg{with(func(m *types.MsgAcceptInvitation) {
			m.AcceptedContentLicense = ""
		})}, gas: 300_000}, false},
		{"recovery commitment of the wrong size", feeTx{msgs: []sdk.Msg{with(func(m *types.MsgAcceptInvitation) {
			m.RecoveryCommitment = []byte{1, 2, 3}
		})}, gas: 300_000}, false},
		{"another fee payer", feeTx{msgs: []sdk.Msg{accept(invitee, 1)}, gas: 300_000, payer: used}, false},
		{"a fee granter", feeTx{msgs: []sdk.Msg{accept(invitee, 1)}, gas: 300_000, granter: used}, false},
	}
	d := ante.NewInvitationFeeDecorator(k, ak)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got bool
			_, err := d.AnteHandle(ctx, tc.tx, false, func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
				got, _ = ctx.Value(commontypes.ContextKeyFeePaid).(bool)
				return ctx, nil
			})
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
