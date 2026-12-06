package keeper

import (
	"context"
	"fmt"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// UpdateProject replaces the text of a live project: name, description,
// tags, deliverables and milestones, each written as sent and checked as
// MsgProposeProject checks them. The creator or an admin signs.
//
// What a council decides on is not part of it: the council, the category
// (MsgAmendProject, creator only, PROPOSED only) and the requested and
// approved amounts. The text of a budget-backed project is what the council
// read when it approved, so every update stamps text_updated_at and emits
// project_updated: an edit after a vote opened is visible on the record.
func (k msgServer) UpdateProject(ctx context.Context, msg *types.MsgUpdateProject) (*types.MsgUpdateProjectResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	project, err := k.Keeper.GetProject(ctx, msg.ProjectId)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrProjectNotFound, "project %d", msg.ProjectId)
	}
	if !k.Keeper.canManageProject(ctx, msg.Creator, project) {
		return nil, errorsmod.Wrap(types.ErrUnauthorized, "only the project's creator or one of its admins may update it")
	}
	if !projectIsLive(project) {
		return nil, errorsmod.Wrapf(types.ErrInvalidProjectStatus,
			"project %d is %s; only a PROPOSED or ACTIVE project can be updated", project.Id, project.Status)
	}
	if err := validateProjectText(msg.Name, msg.Description, msg.Deliverables, msg.Milestones); err != nil {
		return nil, err
	}
	if err := k.Keeper.validateProjectTags(ctx, msg.Tags); err != nil {
		return nil, err
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	project.Name, project.Description = msg.Name, msg.Description
	project.Tags, project.Deliverables, project.Milestones = msg.Tags, msg.Deliverables, msg.Milestones
	project.TextUpdatedAt = sdkCtx.BlockHeight()
	if err := k.Keeper.UpdateProject(ctx, project); err != nil {
		return nil, errorsmod.Wrap(err, "failed to store project")
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		"project_updated",
		sdk.NewAttribute("project_id", fmt.Sprintf("%d", project.Id)),
		sdk.NewAttribute("updated_by", msg.Creator),
		sdk.NewAttribute("name", project.Name),
	))
	return &types.MsgUpdateProjectResponse{}, nil
}
