package keeper

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// projectIsLive reports whether a project can still be run: PROPOSED or
// ACTIVE. A completed, cancelled or expired project has nothing to
// administer.
func projectIsLive(project types.Project) bool {
	return project.Status == types.ProjectStatus_PROJECT_STATUS_PROPOSED ||
		project.Status == types.ProjectStatus_PROJECT_STATUS_ACTIVE
}

// projectCreatorIsActive reports whether the project's creator, under the
// address they use now, is an ACTIVE member.
func (k Keeper) projectCreatorIsActive(ctx context.Context, project types.Project) bool {
	addr, err := k.addressCodec.StringToBytes(k.Canonical(ctx, project.Creator))
	if err != nil {
		return false
	}
	member, err := k.GetMember(ctx, sdk.AccAddress(addr))
	return err == nil && member.Status == types.MemberStatus_MEMBER_STATUS_ACTIVE
}

// storedAdminEntry returns the entry of list that belongs to the same member
// as addr, as it is stored.
func (k Keeper) storedAdminEntry(ctx context.Context, list []string, addr string) (string, bool) {
	for _, stored := range list {
		if k.SameMember(ctx, addr, stored) {
			return stored, true
		}
	}
	return "", false
}

// SetProjectAdmins applies the creator's list of admins. A member who is
// already an admin and is still named keeps the seat; a new name becomes an
// invitation; a name left out is removed from both lists.
//
// A member already on either list may be named by the address the list
// stores, even after they migrated away from it: that address is what the
// project query shows, so a creator who re-sends the list they read must
// not be refused. A new name must be the member's current address.
//
// An admin who is the assignee of an open initiative of the project cannot
// be left out (ErrAdminHoldsProjectWork): see adminMayLeave.
func (k Keeper) SetProjectAdmins(ctx context.Context, project types.Project, wanted []string) (types.Project, error) {
	if len(wanted) > types.MaxProjectAdmins {
		return project, errorsmod.Wrapf(types.ErrInvalidProjectAdmins, "%d admins, max %d", len(wanted), types.MaxProjectAdmins)
	}
	var admins, invited []string
	seen := make([]string, 0, len(wanted))
	for _, addr := range wanted {
		if _, err := k.addressCodec.StringToBytes(addr); err != nil {
			return project, errorsmod.Wrapf(types.ErrInvalidProjectAdmins, "invalid address %q", addr)
		}
		keptAdmin, isAdmin := k.storedAdminEntry(ctx, project.Admins, addr)
		keptInvite, isInvited := k.storedAdminEntry(ctx, project.InvitedAdmins, addr)
		if !isAdmin && !isInvited && k.IsTombstoned(ctx, addr) {
			return project, errorsmod.Wrapf(types.ErrInvalidProjectAdmins, "%s is an address its member has migrated away from", addr)
		}
		current, err := k.addressCodec.StringToBytes(k.Canonical(ctx, addr))
		if err != nil {
			return project, errorsmod.Wrapf(types.ErrInvalidProjectAdmins, "invalid address %q", addr)
		}
		// A seated admin may be kept whatever their status. One who was
		// zeroed while holding open work of the project cannot be left out
		// (adminMayLeave), so refusing to keep them too would lock the whole
		// list until that work resolves. The seat gives a non-active member
		// no power (canManageProject) and keeps them an insider.
		if !isAdmin {
			member, err := k.GetMember(ctx, sdk.AccAddress(current))
			if err != nil || member.Status != types.MemberStatus_MEMBER_STATUS_ACTIVE {
				return project, errorsmod.Wrapf(types.ErrInvalidProjectAdmins, "%s is not an active member", addr)
			}
		}
		if k.SameMember(ctx, addr, project.Creator) {
			return project, errorsmod.Wrap(types.ErrInvalidProjectAdmins, "the creator already runs the project")
		}
		for _, other := range seen {
			if k.SameMember(ctx, addr, other) {
				return project, errorsmod.Wrapf(types.ErrInvalidProjectAdmins, "%s is listed twice", addr)
			}
		}
		seen = append(seen, addr)

		// A seat or an invitation is kept under the address it is stored as.
		switch {
		case isAdmin:
			admins = append(admins, keptAdmin)
		case isInvited:
			invited = append(invited, keptInvite)
		default:
			invited = append(invited, addr)
		}
	}
	for _, current := range project.Admins {
		if slices.Contains(admins, current) {
			continue
		}
		if err := k.adminMayLeave(ctx, project.Id, current); err != nil {
			return project, err
		}
	}
	project.Admins, project.InvitedAdmins = admins, invited
	if err := k.UpdateProject(ctx, project); err != nil {
		return project, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"project_admins_set",
		sdk.NewAttribute("project_id", fmt.Sprintf("%d", project.Id)),
		sdk.NewAttribute("admins", strings.Join(admins, ",")),
		sdk.NewAttribute("invited_admins", strings.Join(invited, ",")),
	))
	return project, nil
}

// memberHoldsProjectWork reports whether addr is the assignee of a
// non-terminal initiative of the project. It reads the status index, so its
// cost follows the initiatives in progress, never the chain's history.
// Assignees are compared by canonical address, as isSelfAssigned and
// isProjectInsider compare them: exact over a member's whole migration
// history, where the recent-alias list forgets old addresses.
func (k Keeper) memberHoldsProjectWork(ctx context.Context, projectID uint64, addr string) (bool, error) {
	canonical := k.Canonical(ctx, addr)
	holds := false
	err := k.IterateInitiativesByStatuses(ctx, []types.InitiativeStatus{
		types.InitiativeStatus_INITIATIVE_STATUS_ASSIGNED,
		types.InitiativeStatus_INITIATIVE_STATUS_SUBMITTED,
		types.InitiativeStatus_INITIATIVE_STATUS_IN_REVIEW,
		types.InitiativeStatus_INITIATIVE_STATUS_CHALLENGED,
	}, func(_ uint64, initiative types.Initiative) bool {
		if initiative.ProjectId == projectID && initiative.Assignee != "" &&
			k.Canonical(ctx, initiative.Assignee) == canonical {
			holds = true
		}
		return holds
	})
	return holds, err
}

// adminMayLeave refuses to end the seat of an admin who is the assignee of
// an open initiative of the project. Whether work is self-assigned is read
// from the live admin list at assignment (the bond), at submission (the
// challenge window) and at completion (the external conviction ratio, the
// verified-work count), so an admin who left in between would lock the
// insider's bond and then be judged as an outsider. The seat ends once the
// work is finished or released. An invitation is not a seat and can always
// be declined or withdrawn.
func (k Keeper) adminMayLeave(ctx context.Context, projectID uint64, admin string) error {
	holds, err := k.memberHoldsProjectWork(ctx, projectID, admin)
	if err != nil {
		return errorsmod.Wrap(err, "failed to read the project's initiatives")
	}
	if holds {
		return errorsmod.Wrapf(types.ErrAdminHoldsProjectWork,
			"admin %s is assigned to an open initiative of project %d; the seat ends once that work is finished or released",
			admin, projectID)
	}
	return nil
}

// removeProjectAdmin drops signer from the project's admins and invitations.
// It reports whether anything was removed.
func (k Keeper) removeProjectAdmin(ctx context.Context, project *types.Project, signer string) bool {
	removed := false
	keep := func(list []string) []string {
		var out []string
		for _, a := range list {
			if k.CanActAs(ctx, signer, a) {
				removed = true
				continue
			}
			out = append(out, a)
		}
		return out
	}
	project.Admins = keep(project.Admins)
	project.InvitedAdmins = keep(project.InvitedAdmins)
	return removed
}
