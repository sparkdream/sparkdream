package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

func (k msgServer) CloseInitiative(ctx context.Context, msg *types.MsgCloseInitiative) (*types.MsgCloseInitiativeResponse, error) {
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

	if !k.Keeper.canManageProject(ctx, msg.Creator, project) {
		// The committee path is closed to session keys (see projectOpsStanding).
		if sessionDelegated(ctx) {
			return nil, errorsmod.Wrap(types.ErrUnauthorized, "a session key cannot act with operations committee standing")
		}
		if !k.Keeper.projectOpsStanding(ctx, sdk.AccAddress(creatorBytes), project) {
			return nil, errorsmod.Wrap(types.ErrUnauthorized,
				"only the project's creator or admins, or its council's operations committee, may close an initiative")
		}
	}

	if err := k.Keeper.CloseInitiative(ctx, msg.InitiativeId, msg.Reason); err != nil {
		return nil, errorsmod.Wrap(err, "failed to close initiative")
	}

	return &types.MsgCloseInitiativeResponse{}, nil
}
