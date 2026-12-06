package keeper

import (
	"context"
	"fmt"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// ResignProjectAdmin lets an admin step down, or an invited member decline.
// It works in any project status, so nobody stays listed against their will,
// with one wait: an admin who is the assignee of an open initiative of the
// project finishes or releases that work first (adminMayLeave), so work
// taken as an insider is never judged as an outsider's.
// A former admin is still an insider of every initiative they created
// (Initiative.creator), which is where their own commissions are recorded.
func (k msgServer) ResignProjectAdmin(ctx context.Context, msg *types.MsgResignProjectAdmin) (*types.MsgResignProjectAdminResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	project, err := k.Keeper.GetProject(ctx, msg.ProjectId)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrProjectNotFound, "project %d", msg.ProjectId)
	}
	if k.Keeper.isProjectAdmin(ctx, project, msg.Creator) {
		if err := k.Keeper.adminMayLeave(ctx, project.Id, msg.Creator); err != nil {
			return nil, err
		}
	}
	if !k.Keeper.removeProjectAdmin(ctx, &project, msg.Creator) {
		return nil, errorsmod.Wrapf(types.ErrNotProjectAdmin,
			"%s is neither an admin of project %d nor invited to be one", msg.Creator, project.Id)
	}
	if err := k.Keeper.UpdateProject(ctx, project); err != nil {
		return nil, errorsmod.Wrap(err, "failed to store project")
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"project_admin_resigned",
		sdk.NewAttribute("project_id", fmt.Sprintf("%d", project.Id)),
		sdk.NewAttribute("admin", msg.Creator),
	))
	return &types.MsgResignProjectAdminResponse{}, nil
}
