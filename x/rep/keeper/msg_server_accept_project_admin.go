package keeper

import (
	"context"
	"fmt"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// AcceptProjectAdmin makes an invited member an admin of the project. The
// seat is accepted, never imposed, because it costs something: from here on
// the member is an insider of the project and may not approve, review,
// challenge or judge its work.
//
// A member who currently holds an open initiative of the project cannot
// accept: they took that work as an outsider, without the bond an insider
// locks, and would become the party who hands the project's work out.
func (k msgServer) AcceptProjectAdmin(ctx context.Context, msg *types.MsgAcceptProjectAdmin) (*types.MsgAcceptProjectAdminResponse, error) {
	signer, err := k.addressCodec.StringToBytes(msg.Creator)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	project, err := k.Keeper.GetProject(ctx, msg.ProjectId)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrProjectNotFound, "project %d", msg.ProjectId)
	}
	if !projectIsLive(project) {
		return nil, errorsmod.Wrapf(types.ErrInvalidProjectStatus,
			"project %d is %s; only a PROPOSED or ACTIVE project has admins", project.Id, project.Status)
	}

	invited := false
	var rest []string
	for _, a := range project.InvitedAdmins {
		if k.Keeper.CanActAs(ctx, msg.Creator, a) {
			invited = true
			continue
		}
		rest = append(rest, a)
	}
	if !invited {
		return nil, errorsmod.Wrapf(types.ErrNotProjectAdmin, "%s is not invited to administer project %d", msg.Creator, project.Id)
	}
	member, err := k.Keeper.GetMember(ctx, sdk.AccAddress(signer))
	if err != nil || member.Status != types.MemberStatus_MEMBER_STATUS_ACTIVE {
		return nil, errorsmod.Wrapf(types.ErrMemberNotActive, "%s is not an active member", msg.Creator)
	}
	holds, err := k.Keeper.memberHoldsProjectWork(ctx, project.Id, msg.Creator)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to read the project's initiatives")
	}
	if holds {
		return nil, errorsmod.Wrapf(types.ErrAdminHoldsProjectWork,
			"finish or release your initiative under project %d first", project.Id)
	}

	project.InvitedAdmins = rest
	project.Admins = append(project.Admins, msg.Creator)
	if err := k.Keeper.UpdateProject(ctx, project); err != nil {
		return nil, errorsmod.Wrap(err, "failed to store project")
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"project_admin_accepted",
		sdk.NewAttribute("project_id", fmt.Sprintf("%d", project.Id)),
		sdk.NewAttribute("admin", msg.Creator),
	))
	return &types.MsgAcceptProjectAdminResponse{}, nil
}
