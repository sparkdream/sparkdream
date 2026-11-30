package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// ReclaimSponsorship returns the sponsor's own matured contribution while the
// initiative is still unassigned. Not gated on season maintenance: it only
// gives a sponsor their own SPARK back.
func (k msgServer) ReclaimSponsorship(ctx context.Context, msg *types.MsgReclaimSponsorship) (*types.MsgReclaimSponsorshipResponse, error) {
	sponsor, err := k.addressCodec.StringToBytes(msg.Sponsor)
	if err != nil {
		return nil, errorsmod.Wrap(types.ErrInvalidRequest, "invalid sponsor address")
	}
	refunded, err := k.Keeper.WithdrawSponsorship(ctx, sdk.AccAddress(sponsor), msg.InitiativeId)
	if err != nil {
		return nil, err
	}
	return &types.MsgReclaimSponsorshipResponse{Refunded: refunded}, nil
}
