package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/season/types"
)

// WithdrawNomination takes the signer's support off a nomination and frees
// the nomination slot it used. The nomination stays, with the support of
// others; support the author had traded with the signer counts again.
func (k msgServer) WithdrawNomination(ctx context.Context, msg *types.MsgWithdrawNomination) (*types.MsgWithdrawNominationResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}

	if k.IsInMaintenanceMode(ctx) {
		return nil, types.ErrMaintenanceMode
	}

	season, err := k.Season.Get(ctx)
	if err != nil {
		return nil, errorsmod.Wrap(types.ErrSeasonNotActive, "no active season found")
	}
	if season.Status != types.SeasonStatus_SEASON_STATUS_NOMINATION {
		return nil, types.ErrSeasonNotInNominationPhase
	}

	nomination, err := k.Nomination.Get(ctx, msg.NominationId)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrNominationNotFound, "nomination %d not found", msg.NominationId)
	}
	// A past season's nomination is settled; its supporters are history.
	if nomination.Season != season.Number {
		return nil, errorsmod.Wrapf(types.ErrNominationNotFound,
			"nomination %d belongs to season %d, not the current season %d", msg.NominationId, nomination.Season, season.Number)
	}

	// The record may sit under a predecessor address of a migrated member.
	var sup types.NominationSupport
	found := false
	for _, alias := range k.recentAddressesOf(ctx, msg.Creator) {
		s, gErr := k.NominationSupport.Get(ctx, collections.Join(msg.NominationId, alias))
		if gErr == nil {
			sup, found = s, true
			break
		}
		if !errors.Is(gErr, collections.ErrNotFound) {
			return nil, gErr
		}
	}
	if !found {
		return nil, types.ErrNominationSupportNotFound
	}

	if err := k.removeSupport(ctx, sup); err != nil {
		return nil, errorsmod.Wrap(err, "failed to withdraw nomination")
	}

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(
		sdk.NewEvent(
			"nomination_withdrawn",
			sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", msg.NominationId)),
			sdk.NewAttribute("supporter", msg.Creator),
		),
	)

	return &types.MsgWithdrawNominationResponse{}, nil
}
