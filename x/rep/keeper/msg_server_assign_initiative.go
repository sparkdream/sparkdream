package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// AssignInitiative gives an OPEN initiative to a member.
//
// A member who signs for themselves takes the work at once. Anyone else who
// may assign (the project's creator, one of its admins, a member of the
// project council's Operations Committee) only offers it: the initiative
// stays OPEN and reserved for the assignee, who accepts by sending this
// message themselves. Work, a slot of the member's active-initiative cap
// and, for self-commissioned work, a DREAM bond are never put on a member by
// somebody else's signature.
func (k msgServer) AssignInitiative(ctx context.Context, msg *types.MsgAssignInitiative) (*types.MsgAssignInitiativeResponse, error) {
	assigneeAddr, err := k.addressCodec.StringToBytes(msg.Assignee)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid assignee address")
	}

	creatorBytes, err := k.addressCodec.StringToBytes(msg.Creator)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}

	// Load initiative + parent project to check authorization.
	initiative, err := k.Keeper.GetInitiative(ctx, msg.InitiativeId)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to get initiative")
	}
	project, err := k.Keeper.GetProject(ctx, initiative.ProjectId)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to get parent project")
	}

	if msg.Creator == msg.Assignee {
		// Taking the work. A live offer reserves it for the member it names.
		now := sdk.UnwrapSDKContext(ctx).BlockTime().Unix()
		if HasLiveOffer(initiative, now) && !k.Keeper.SameMember(ctx, initiative.OfferedTo, msg.Assignee) {
			return nil, errorsmod.Wrapf(types.ErrInitiativeReserved,
				"initiative %d is offered to %s until %d", initiative.Id, initiative.OfferedTo, initiative.OfferExpiresAt)
		}
		if err := k.Keeper.AssignInitiativeToMember(ctx, msg.InitiativeId, assigneeAddr); err != nil {
			return nil, errorsmod.Wrap(err, "failed to assign initiative")
		}
		return &types.MsgAssignInitiativeResponse{}, nil
	}

	// Offering the work to someone else.
	if !k.Keeper.canManageProject(ctx, msg.Creator, project) {
		// The committee path is closed to session keys (see projectOpsStanding).
		if sessionDelegated(ctx) {
			return nil, errorsmod.Wrap(types.ErrUnauthorized, "a session key cannot act with operations committee standing")
		}
		if !k.Keeper.projectOpsStanding(ctx, sdk.AccAddress(creatorBytes), project) {
			return nil, errorsmod.Wrap(types.ErrUnauthorized,
				"only the assignee, the project's creator or admins, or its council's operations committee may assign")
		}
	}
	if err := k.Keeper.OfferInitiative(ctx, msg.InitiativeId, assigneeAddr); err != nil {
		return nil, errorsmod.Wrap(err, "failed to offer initiative")
	}
	return &types.MsgAssignInitiativeResponse{Offered: true}, nil
}
