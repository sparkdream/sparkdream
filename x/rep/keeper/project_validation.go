package keeper

import (
	"context"
	"strings"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
)

// Checks on what a member writes into a project (MsgProposeProject,
// MsgAmendProject). They live beside the handlers, not in CreateProject:
// CreateProject is also the entry for modules that build a project from
// their own state (x/reveal).

// canonicalProjectCouncil returns the short name of the council a member
// named, or ErrUnknownCouncil. A project pointed at a name that is no
// council could be approved by nobody but governance, so the name is
// checked when it is written and stored in one form.
func canonicalProjectCouncil(council string) (string, error) {
	canonical, ok := commontypes.CanonicalCouncil(council)
	if !ok {
		return "", errorsmod.Wrapf(types.ErrUnknownCouncil, "got %q, want one of %s",
			council, strings.Join(commontypes.CouncilNames(), ", "))
	}
	return canonical, nil
}

// acceptedProjectCategory returns the normalized category name, or
// ErrUnknownProjectCategory when governance's list does not hold it.
func acceptedProjectCategory(params types.Params, name string) (string, error) {
	category := types.NormalizeProjectCategory(name)
	if !params.IsProjectCategory(category) {
		return "", errorsmod.Wrapf(types.ErrUnknownProjectCategory, "got %q, want one of %s",
			name, strings.Join(params.ProjectCategories, ", "))
	}
	return category, nil
}

// validateProjectText checks the name, description, deliverables and
// milestones of a proposal.
func validateProjectText(name, description string, deliverables, milestones []string) error {
	if strings.TrimSpace(name) == "" {
		return errorsmod.Wrap(types.ErrInvalidProjectField, "name is empty")
	}
	if len(name) > types.MaxProjectNameLen {
		return errorsmod.Wrapf(types.ErrInvalidProjectField, "name is %d bytes, max %d", len(name), types.MaxProjectNameLen)
	}
	if len(description) > types.MaxProjectDescriptionLen {
		return errorsmod.Wrapf(types.ErrInvalidProjectField, "description is %d bytes, max %d",
			len(description), types.MaxProjectDescriptionLen)
	}
	if err := types.ValidateProjectList("deliverables", deliverables); err != nil {
		return errorsmod.Wrap(types.ErrInvalidProjectField, err.Error())
	}
	if err := types.ValidateProjectList("milestones", milestones); err != nil {
		return errorsmod.Wrap(types.ErrInvalidProjectField, err.Error())
	}
	return nil
}

// validateProjectTags requires a bounded list of distinct, registered tags.
// An initiative may only carry registered tags, so a project tag outside
// the registry would describe work no initiative under it can be filed as.
func (k Keeper) validateProjectTags(ctx context.Context, tags []string) error {
	if len(tags) > types.MaxProjectTags {
		return errorsmod.Wrapf(types.ErrTooManyTags, "project has %d tags, max %d", len(tags), types.MaxProjectTags)
	}
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		if _, dup := seen[tag]; dup {
			return errorsmod.Wrapf(types.ErrInvalidProjectField, "tag %q is listed twice", tag)
		}
		seen[tag] = struct{}{}
		exists, err := k.TagExists(ctx, tag)
		if err != nil {
			return errorsmod.Wrapf(err, "failed to validate tag %q", tag)
		}
		if !exists {
			return errorsmod.Wrapf(types.ErrTagNotRegistered, "tag %q", tag)
		}
	}
	return nil
}
