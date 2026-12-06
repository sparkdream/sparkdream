package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
)

// SetProjectAdmins lets the creator of a live project name the members who
// help run it. An admin cannot add or remove admins.
//
// Recovery path: when the creator of an ACTIVE project is no longer an
// active member, nobody could name admins and the project would have no
// owner. The policy of the project's council or of that council's
// Operations Committee (an executed proposal, never one member), or x/gov,
// may then set the list. The members it names are invited and accept like
// any other. The body gets no power to edit the project itself, and the
// path closes again when the creator is an active member.
//
// The two paths never overlap: a creator who is not an active member cannot
// set the list, or they could drop the admins the council just named.
func (k msgServer) SetProjectAdmins(ctx context.Context, msg *types.MsgSetProjectAdmins) (*types.MsgSetProjectAdminsResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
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
	if k.Keeper.CanActAs(ctx, msg.Creator, project.Creator) {
		if !k.Keeper.signerIsActiveMember(ctx, msg.Creator) {
			return nil, errorsmod.Wrapf(types.ErrMemberNotActive,
				"the creator of project %d is not an active member and no longer names its admins", project.Id)
		}
	} else {
		if !k.Keeper.isCouncilOrCommitteePolicy(ctx, msg.Creator, project.Council, "operations") {
			return nil, errorsmod.Wrap(types.ErrUnauthorized, "only the project creator may set its admins")
		}
		if project.Status != types.ProjectStatus_PROJECT_STATUS_ACTIVE {
			return nil, errorsmod.Wrapf(types.ErrInvalidProjectStatus,
				"project %d is %s; a council names admins only for an ACTIVE project", project.Id, project.Status)
		}
		if k.Keeper.projectCreatorIsActive(ctx, project) {
			return nil, errorsmod.Wrapf(types.ErrProjectCreatorActive,
				"the creator of project %d is an active member and names its admins", project.Id)
		}
	}
	if _, err := k.Keeper.SetProjectAdmins(ctx, project, msg.Admins); err != nil {
		return nil, err
	}
	return &types.MsgSetProjectAdminsResponse{}, nil
}
