package keeper

import (
	"context"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/rep/types"
)

// ensureInviteeAccount creates the x/auth account of an invited address
// that has none. An address that never received coins has no account, and
// the SDK's SetPubKeyDecorator refuses a signer without one, so a new
// invitee could not sign MsgAcceptInvitation even with its fee waived
// (ante.InvitationFeeDecorator). Made here, in the inviter's tx, the account
// exists with a number the invitee's wallet reads like any other. The
// invitee already passed IsPersonalAddress, and this creates no account a
// MsgSend of one micro-unit could not.
func (k Keeper) ensureInviteeAccount(ctx context.Context, invitee sdk.AccAddress) {
	if k.authKeeper == nil || k.authKeeper.GetAccount(ctx, invitee) != nil {
		return
	}
	k.authKeeper.SetAccount(ctx, k.authKeeper.NewAccountWithAddress(ctx, invitee))
}

// MigrateInviteeAccounts creates the missing accounts of the invitees of
// every PENDING invitation made before invitations created them.
func (k Keeper) MigrateInviteeAccounts(ctx context.Context) error {
	return k.PendingInvitations.Walk(ctx, nil, func(key collections.Pair[int64, uint64]) (bool, error) {
		inv, err := k.Invitation.Get(ctx, key.K2())
		if err != nil {
			// An index entry without its record: nothing to create.
			return false, nil
		}
		if inv.Status != types.InvitationStatus_INVITATION_STATUS_PENDING {
			return false, nil
		}
		// An invitation made before invitees were checked may name a module
		// or reserved address: a plain account there would break the module
		// account made later.
		if k.IsPersonalAddress(ctx, inv.InviteeAddress) != nil {
			return false, nil
		}
		addr, err := k.addressCodec.StringToBytes(inv.InviteeAddress)
		if err != nil {
			return false, nil
		}
		k.ensureInviteeAccount(ctx, addr)
		return false, nil
	})
}
