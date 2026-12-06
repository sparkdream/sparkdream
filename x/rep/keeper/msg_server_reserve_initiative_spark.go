package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// ReserveInitiativeSpark attaches additional project SPARK to an OPEN or
// ASSIGNED initiative under a budget-backed project. Kept non-delegable (main
// key only) so an AI agent or session key can create and assign initiatives at
// zero or low SPARK while the founder's main key attaches full SPARK in one
// explicit approval transaction.
func (k msgServer) ReserveInitiativeSpark(ctx context.Context, msg *types.MsgReserveInitiativeSpark) (*types.MsgReserveInitiativeSparkResponse, error) {
	if err := k.assertNotInMaintenance(ctx); err != nil {
		return nil, err
	}
	if sessionDelegated(ctx) {
		return nil, errorsmod.Wrap(types.ErrUnauthorized, "MsgReserveInitiativeSpark cannot be executed via a session key")
	}
	creatorAddr, err := k.addressCodec.StringToBytes(msg.Creator)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	if _, err := k.GetMember(ctx, creatorAddr); err != nil {
		return nil, errorsmod.Wrap(types.ErrNotMember, "creator must be a member")
	}
	if msg.Amount.IsNil() || !msg.Amount.IsPositive() {
		return nil, errorsmod.Wrap(types.ErrInvalidAmount, "amount must be positive")
	}

	initiative, err := k.Keeper.GetInitiative(ctx, msg.InitiativeId)
	if err != nil {
		return nil, err
	}
	switch initiative.Status {
	case types.InitiativeStatus_INITIATIVE_STATUS_OPEN,
		types.InitiativeStatus_INITIATIVE_STATUS_ASSIGNED:
	default:
		return nil, errorsmod.Wrapf(types.ErrInvalidInitiativeStatus,
			"project SPARK can only be reserved while initiative is OPEN or ASSIGNED; %d is %s",
			msg.InitiativeId, initiative.Status)
	}

	project, err := k.Keeper.GetProject(ctx, initiative.ProjectId)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to get parent project")
	}
	if !k.Keeper.canManageProject(ctx, msg.Creator, project) &&
		!k.Keeper.projectOpsStanding(ctx, sdk.AccAddress(creatorAddr), project) {
		return nil, errorsmod.Wrapf(types.ErrUnauthorized,
			"only the creator or an admin of project %d, or its council's operations committee, may reserve project SPARK",
			initiative.ProjectId)
	}

	if err := k.Keeper.ReserveInitiativeSpark(ctx, msg.InitiativeId, msg.Amount); err != nil {
		return nil, err
	}
	updated, err := k.Keeper.GetInitiative(ctx, msg.InitiativeId)
	if err != nil {
		return nil, err
	}
	return &types.MsgReserveInitiativeSparkResponse{
		Total: DerefInt(updated.SparkReward),
	}, nil
}
