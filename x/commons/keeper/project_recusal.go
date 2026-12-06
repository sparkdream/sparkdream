package keeper

import (
	"context"
	"errors"
	"slices"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"

	"sparkdream/x/commons/types"
	reptypes "sparkdream/x/rep/types"
)

// ProjectReader is the slice of x/rep the project-approval rules read. It is
// asserted on the late-wired rep keeper rather than added to
// types.MigrationRepKeeper, so the alias-contract mocks stay narrow. The
// rules fail closed when the wired keeper does not satisfy it;
// app/project_approval_wiring_test.go checks at compile time that x/rep's
// keeper does.
type ProjectReader interface {
	GetProject(ctx context.Context, projectID uint64) (reptypes.Project, error)
}

// hasProjectApproval reports whether msgs carry a MsgApproveProjectBudget.
// It reads the Any type URLs only (no unpack, no store read), so a vote on
// any other proposal pays nothing for the recusal.
func hasProjectApproval(msgs []*codectypes.Any) bool {
	for _, anyMsg := range msgs {
		if anyMsg != nil && anyMsg.TypeUrl == ProjectApprovalMsg {
			return true
		}
	}
	return false
}

// approvedProject returns the project a MsgApproveProjectBudget names. It
// fails closed: x/rep wired but unable to answer is an error, never "no
// project". ok is false only when x/rep is not wired at all (keeper unit
// tests), where there is no project to read.
func (k Keeper) approvedProject(ctx context.Context, anyMsg *codectypes.Any) (project reptypes.Project, ok bool, err error) {
	if k.late == nil || k.late.repKeeper == nil {
		return reptypes.Project{}, false, nil
	}
	reader, isReader := k.late.repKeeper.(ProjectReader)
	if !isReader {
		return reptypes.Project{}, false, errorsmod.Wrap(types.ErrProjectNotApprovable, "x/rep keeper cannot read projects")
	}
	var approveMsg reptypes.MsgApproveProjectBudget
	if err := approveMsg.Unmarshal(anyMsg.Value); err != nil {
		return reptypes.Project{}, false, errorsmod.Wrapf(types.ErrProjectNotApprovable, "cannot decode MsgApproveProjectBudget: %v", err)
	}
	project, err = reader.GetProject(ctx, approveMsg.ProjectId)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return reptypes.Project{}, false, errorsmod.Wrapf(types.ErrProjectNotApprovable, "project %d does not exist", approveMsg.ProjectId)
		}
		return reptypes.Project{}, false, errorsmod.Wrapf(err, "reading project %d", approveMsg.ProjectId)
	}
	return project, true, nil
}

// checkProjectApprovalProposal is the submit-time rule for proposals that
// carry a MsgApproveProjectBudget (both MsgSubmitProposal and
// MsgSubmitAnonymousProposal call it; no other path stores a proposal).
//
//   - The approval is the proposal's only message. The project creator is
//     recused from the whole proposal (projectCreatorRecusals), so an
//     approval bundled with anything else would let the proposer pick who is
//     removed from the vote on that other message: a zero-budget approval of
//     a colleague's project next to a spend or a membership change.
//   - The project exists and is PROPOSED. The recusal is resolved from the
//     project's creator, so a proposal naming a project that does not exist
//     yet would be tallied with nobody recused, and its proposer could
//     create the project afterwards. Project ids are never reused and the
//     creator never changes, so the creator read here is the one every later
//     tally reads (the admins are read as they stand at each tally); x/rep
//     re-checks the PROPOSED status when the approval executes.
func (k Keeper) checkProjectApprovalProposal(ctx context.Context, msgs []*codectypes.Any) error {
	if !hasProjectApproval(msgs) {
		return nil
	}
	if len(msgs) != 1 {
		return errorsmod.Wrapf(types.ErrProjectApprovalNotAlone,
			"proposal carries %d messages", len(msgs))
	}
	project, ok, err := k.approvedProject(ctx, msgs[0])
	if err != nil || !ok {
		return err
	}
	if project.Status != reptypes.ProjectStatus_PROJECT_STATUS_PROPOSED {
		return errorsmod.Wrapf(types.ErrProjectNotApprovable,
			"project %d is %s, not PROPOSED", project.Id, project.Status)
	}
	return nil
}

// projectCreatorRecusals returns the addresses recused from proposal because
// they run a project whose budget it approves (MsgApproveProjectBudget): the
// creator and every accepted admin, each as recorded on the project and
// under the address that member acts under today. A recused member is left
// out of the vote count and of the body the threshold is measured against,
// so a committee or council member cannot approve the budget or SPARK of a
// project they created or help run. The admins are read at each tally, so
// a member who accepts a seat after voting has that vote dropped; a secret
// ballot fixes its voter tree when it opens.
//
// members is the proposing body's current member list. A body of one member
// or fewer is exempt: an unstarted genesis committee seats its founder alone
// and has no second seat that could vote (the one-way MinMembers = 2 ratchet
// keeps an operational body from shrinking back to one). Every larger body
// is subject to the recusal, including one whose members are all recused,
// which then cannot pass the approval.
//
// Submission allows one approval per proposal and nothing beside it
// (checkProjectApprovalProposal); the loop still covers every approval
// message, so a proposal stored any other way (a genesis import) is tallied
// with all of its insiders recused rather than none. A project that cannot
// be read is an error: the proposal is not tallied without its recusal.
//
// Cost inside MsgVoteProposal: nothing without an approval message; with
// one, a project read and a tombstone read for the creator and for each
// admin (at most 5). Seats are compared by equality
// with the insider's recorded and canonical addresses rather than by
// resolving every member: a migration re-keys the member's seats to the
// canonical address (AfterMemberMigration), and a tombstoned address cannot
// sign a vote.
func (k Keeper) projectCreatorRecusals(ctx context.Context, proposal types.Proposal, members []types.Member) ([]string, error) {
	if len(members) <= 1 || k.late == nil || k.late.repKeeper == nil {
		return nil, nil
	}
	var recused []string
	for _, anyMsg := range proposal.Messages {
		if anyMsg == nil || anyMsg.TypeUrl != ProjectApprovalMsg {
			continue
		}
		project, ok, err := k.approvedProject(ctx, anyMsg)
		if err != nil {
			return nil, err
		}
		if !ok || project.Creator == "" {
			continue
		}
		// The creator and every accepted admin: x/rep treats both as
		// insiders of the project (isProjectInsider). An invited member who
		// has not accepted holds no seat and votes.
		for _, insider := range append([]string{project.Creator}, project.Admins...) {
			if insider == "" {
				continue
			}
			recused = appendUnique(recused, insider)
			if canonical := k.late.repKeeper.Canonical(ctx, insider); canonical != "" {
				recused = appendUnique(recused, canonical)
			}
		}
	}
	return recused, nil
}

func appendUnique(list []string, addr string) []string {
	if slices.Contains(list, addr) {
		return list
	}
	return append(list, addr)
}
