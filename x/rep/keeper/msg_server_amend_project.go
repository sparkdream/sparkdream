package keeper

import (
	"context"
	"fmt"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// AmendProject lets the creator of a PROPOSED project correct the council it
// is pointed at, its category, or both, without withdrawing the proposal and
// paying the creation fee again. An empty field keeps the stored value.
//
// Re-pointing moves the review with the project: the old council's
// Operations Committee has its review interim closed unpaid (it decided
// nothing) and the new one's is opened. The proposal keeps its expiry, so
// amending never extends a proposal's life, and a project may be re-pointed
// at most MaxProjectCouncilChanges times, so one fee cannot walk a proposal
// around the committees without end.
//
// Only a PROPOSED project can be amended: once approved, the council that
// approved it holds its budget and its SPARK escrow.
func (k msgServer) AmendProject(ctx context.Context, msg *types.MsgAmendProject) (*types.MsgAmendProjectResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}

	project, err := k.Keeper.GetProject(ctx, msg.ProjectId)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrProjectNotFound, "project %d", msg.ProjectId)
	}
	if !k.Keeper.CanActAs(ctx, msg.Creator, project.Creator) {
		return nil, errorsmod.Wrap(types.ErrUnauthorized, "only the project creator may amend a project")
	}
	if !k.Keeper.signerIsActiveMember(ctx, msg.Creator) {
		return nil, errorsmod.Wrapf(types.ErrMemberNotActive, "%s is not an active member", msg.Creator)
	}
	if project.Status != types.ProjectStatus_PROJECT_STATUS_PROPOSED {
		return nil, errorsmod.Wrapf(types.ErrInvalidProjectStatus,
			"only a PROPOSED project can be amended, project %d is %s", project.Id, project.Status)
	}

	params, err := k.Params.Get(ctx)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to get params")
	}

	oldCouncil, oldCategory := project.Council, project.CategoryName
	newCouncil, newCategory := oldCouncil, oldCategory
	if msg.Council != "" {
		if newCouncil, err = canonicalProjectCouncil(msg.Council); err != nil {
			return nil, err
		}
	}
	if msg.CategoryName != "" {
		if newCategory, err = acceptedProjectCategory(params, msg.CategoryName); err != nil {
			return nil, err
		}
	}
	councilChanged := newCouncil != oldCouncil
	if !councilChanged && newCategory == oldCategory {
		return nil, errorsmod.Wrapf(types.ErrNothingToAmend,
			"project %d already has council %q and category %q", project.Id, oldCouncil, oldCategory)
	}

	if councilChanged {
		if project.CouncilChanges >= types.MaxProjectCouncilChanges {
			return nil, errorsmod.Wrapf(types.ErrProjectCouncilChangeLimit,
				"project %d was re-pointed %d times (max %d); cancel it and propose again",
				project.Id, project.CouncilChanges, types.MaxProjectCouncilChanges)
		}
		// The old committee's review ends without a decision, so without pay.
		if err := k.Keeper.cancelProjectApprovalInterim(ctx, project,
			fmt.Sprintf("project re-pointed at council %q before a decision", newCouncil)); err != nil {
			return nil, err
		}
		project.ApprovalInterimId = 0
		project.Council = newCouncil
		project.CouncilChanges++
	}
	project.CategoryName = newCategory
	if err := k.Keeper.UpdateProject(ctx, project); err != nil {
		return nil, errorsmod.Wrap(err, "failed to store project")
	}

	// The new committee's review, as at proposal time: best-effort, and only
	// for a budget-backed proposal (a permissionless project is never
	// PROPOSED, but the record decides).
	if councilChanged && !project.Permissionless {
		k.Keeper.openProjectApprovalInterim(ctx, project.Id, params)
	}

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"project_amended",
		sdk.NewAttribute("project_id", fmt.Sprintf("%d", project.Id)),
		sdk.NewAttribute("creator", msg.Creator),
		sdk.NewAttribute("council", newCouncil),
		sdk.NewAttribute("previous_council", oldCouncil),
		sdk.NewAttribute("category", newCategory),
		sdk.NewAttribute("previous_category", oldCategory),
	))

	return &types.MsgAmendProjectResponse{}, nil
}
