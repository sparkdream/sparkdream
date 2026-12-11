package ante

import (
	"bytes"
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// InvitationFeeWaiverMaxGas is the most gas a fee-waived acceptance may
// declare. A free tx must not be able to reserve a whole block.
const InvitationFeeWaiverMaxGas = 1_000_000

// AccountKeeper is the part of x/auth the invitation fee waiver reads.
type AccountKeeper interface {
	GetAccount(context.Context, sdk.AccAddress) sdk.AccountI
}

// InvitationFeeDecorator waives the fee of a new invitee's acceptance. An
// invited address usually holds no SPARK, and without the waiver could not
// join until someone funded it. The waiver applies only when all of these
// hold, and otherwise the tx goes on to the standard fee checks:
//
//   - the tx carries exactly one message, a MsgAcceptInvitation, that
//     accepts the chain's content license and carries no recovery commitment
//     or one of the right size;
//   - it is an ordered tx, declares no fee and at most
//     InvitationFeeWaiverMaxGas gas, and names no fee granter and no fee
//     payer other than the invitee;
//   - the invitation it names is PENDING and addressed to the signer;
//   - the signer's account has never signed a tx (sequence 0, no public key).
//
// The last two bound the free txs to one per invitation, and an invitation
// costs its inviter a credit and locked DREAM: once the acceptance is in the
// mempool the sequence is 1 there, and once it runs the invitation is no
// longer PENDING. An unordered tx never advances the sequence, so it is never
// waived; it does record the signer's public key, which is why the key is
// checked too. The message checks keep a typo the handler would refuse from
// spending the invitee's one free tx: such a tx fails here for its fee and
// never reaches a block.
//
// It sets ContextKeyFeePaid, so it must run before SkipIfFeePaidDecorator.
// It deliberately does not enforce the node's minimum gas prices, which is
// the point of the waiver.
type InvitationFeeDecorator struct {
	k  keeper.Keeper
	ak AccountKeeper
}

// NewInvitationFeeDecorator constructs the decorator.
func NewInvitationFeeDecorator(k keeper.Keeper, ak AccountKeeper) InvitationFeeDecorator {
	return InvitationFeeDecorator{k: k, ak: ak}
}

// AnteHandle implements sdk.AnteDecorator.
func (d InvitationFeeDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if d.waived(ctx, tx) {
		ctx = ctx.WithValue(commontypes.ContextKeyFeePaid, true)
	}
	return next(ctx, tx, simulate)
}

func (d InvitationFeeDecorator) waived(ctx sdk.Context, tx sdk.Tx) bool {
	msgs := tx.GetMsgs()
	if len(msgs) != 1 {
		return false
	}
	msg, ok := msgs[0].(*types.MsgAcceptInvitation)
	if !ok {
		return false
	}
	if msg.AcceptedContentLicense != commontypes.ChainContentLicense {
		return false
	}
	if n := len(msg.RecoveryCommitment); n != 0 && n != types.RecoveryCommitmentSize {
		return false
	}
	if utx, ok := tx.(sdk.TxWithUnordered); ok && utx.GetUnordered() {
		return false
	}
	feeTx, ok := tx.(sdk.FeeTx)
	if !ok || !feeTx.GetFee().IsZero() || feeTx.GetGas() > InvitationFeeWaiverMaxGas {
		return false
	}
	if len(feeTx.FeeGranter()) != 0 {
		return false
	}
	inv, err := d.k.Invitation.Get(ctx, msg.InvitationId)
	if err != nil ||
		inv.Status != types.InvitationStatus_INVITATION_STATUS_PENDING ||
		inv.InviteeAddress != msg.Invitee {
		return false
	}
	addr, err := sdk.AccAddressFromBech32(msg.Invitee)
	if err != nil {
		return false
	}
	if payer := feeTx.FeePayer(); len(payer) != 0 && !bytes.Equal(payer, addr) {
		return false
	}
	acc := d.ak.GetAccount(ctx, addr)
	return acc != nil && acc.GetSequence() == 0 && acc.GetPubKey() == nil
}
