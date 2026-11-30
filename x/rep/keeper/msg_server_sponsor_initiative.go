package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// SponsorInitiative escrows the sponsor's own SPARK against an initiative,
// paid to its assignee if it completes and refunded otherwise. The sponsor
// is an active member or a registered group policy (spark_pay.go).
func (k msgServer) SponsorInitiative(ctx context.Context, msg *types.MsgSponsorInitiative) (*types.MsgSponsorInitiativeResponse, error) {
	if err := k.assertNotInMaintenance(ctx); err != nil {
		return nil, err
	}
	sponsor, err := k.addressCodec.StringToBytes(msg.Sponsor)
	if err != nil {
		return nil, errorsmod.Wrap(types.ErrInvalidRequest, "invalid sponsor address")
	}
	total, err := k.Keeper.EscrowSponsorship(ctx, sdk.AccAddress(sponsor), msg.InitiativeId, msg.Amount)
	if err != nil {
		return nil, err
	}
	return &types.MsgSponsorInitiativeResponse{Total: total}, nil
}
