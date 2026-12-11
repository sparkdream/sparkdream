package app

import (
	"testing"
	"time"

	"cosmossdk.io/core/header"
	"cosmossdk.io/math"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	cosmos_ante "github.com/cosmos/cosmos-sdk/x/auth/ante"
	"github.com/stretchr/testify/require"
	protov2 "google.golang.org/protobuf/proto"

	commontypes "sparkdream/x/common/types"
	repante "sparkdream/x/rep/ante"
	reptypes "sparkdream/x/rep/types"
	shieldante "sparkdream/x/shield/ante"
)

type acceptTx struct {
	msg       *reptypes.MsgAcceptInvitation
	payer     sdk.AccAddress
	unordered bool
}

func (t acceptTx) GetMsgs() []sdk.Msg                    { return []sdk.Msg{t.msg} }
func (t acceptTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }
func (t acceptTx) GetFee() sdk.Coins                     { return nil }
func (t acceptTx) GetGas() uint64                        { return 300_000 }
func (t acceptTx) FeePayer() []byte                      { return t.payer }
func (t acceptTx) FeeGranter() []byte                    { return nil }
func (t acceptTx) GetUnordered() bool                    { return t.unordered }
func (t acceptTx) GetTimeoutTimeStamp() time.Time        { return time.Time{} }

// On a node that asks a gas price, the fee-less acceptance of a new invitee
// passes the fee checks, and every fee-less tx the waiver does not cover is
// refused by them. The local e2e chain asks no gas price, so this is where
// the waiver is shown to be what lets the tx through. The decorators are
// chained as in app.go.
func TestInvitationFeeWaiverPassesMinGasPrices(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(true, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10}).
		WithMinGasPrices(sdk.NewDecCoins(sdk.NewDecCoinFromDec(sdk.DefaultBondDenom, math.LegacyNewDecWithPrec(25, 3))))
	require.True(t, ctx.IsCheckTx())

	invitee := sdk.AccAddress([]byte("fresh-invitee_______"))
	used := sdk.AccAddress([]byte("used-invitee________"))
	app.AuthKeeper.SetAccount(ctx, app.AuthKeeper.NewAccountWithAddress(ctx, invitee))
	usedAcc := app.AuthKeeper.NewAccountWithAddress(ctx, used)
	require.NoError(t, usedAcc.SetSequence(1))
	app.AuthKeeper.SetAccount(ctx, usedAcc)

	pending := reptypes.InvitationStatus_INVITATION_STATUS_PENDING
	require.NoError(t, app.RepKeeper.Invitation.Set(ctx, 1, reptypes.Invitation{Id: 1, InviteeAddress: invitee.String(), Status: pending}))
	require.NoError(t, app.RepKeeper.Invitation.Set(ctx, 2, reptypes.Invitation{Id: 2, InviteeAddress: used.String(), Status: pending}))

	handler := sdk.ChainAnteDecorators(
		repante.NewInvitationFeeDecorator(app.RepKeeper, app.AuthKeeper),
		shieldante.NewSkipIfFeePaidDecorator(
			cosmos_ante.NewDeductFeeDecorator(app.AuthKeeper, app.BankKeeper, nil, nil),
		),
	)
	accept := func(who sdk.AccAddress, id uint64, license string) acceptTx {
		return acceptTx{payer: who, msg: &reptypes.MsgAcceptInvitation{
			Invitee: who.String(), InvitationId: id, AcceptedContentLicense: license,
		}}
	}
	license := commontypes.ChainContentLicense

	_, err := handler(ctx, accept(invitee, 1, license), false)
	require.NoError(t, err, "a new invitee's acceptance needs no fee")

	unordered := accept(invitee, 1, license)
	unordered.unordered = true
	for name, tx := range map[string]acceptTx{
		"unordered":                 unordered,
		"license not accepted":      accept(invitee, 1, ""),
		"account has signed":        accept(used, 2, license),
		"someone else's invitation": accept(invitee, 2, license),
	} {
		_, err := handler(ctx, tx, false)
		require.ErrorIs(t, err, sdkerrors.ErrInsufficientFee, name)
	}
}
