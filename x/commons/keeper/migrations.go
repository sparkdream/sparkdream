package keeper

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/commons/types"
)

// storageCouncilMsgs are the x/storage messages a controller of storage
// operators and scanners signs through a proposal (docs/x-storage-spec.md).
var storageCouncilMsgs = []string{
	"/sparkdream.storage.v1.MsgApproveOperator",
	"/sparkdream.storage.v1.MsgRemoveOperator",
	"/sparkdream.storage.v1.MsgApproveScanner",
	"/sparkdream.storage.v1.MsgRemoveScanner",
	"/sparkdream.storage.v1.MsgVoidCompletion",
	"/sparkdream.storage.v1.MsgUnflagRemoved",
}

// MigrateV2ToV3 gives the Commons Council and the Commons Operations
// Committee the x/storage council messages on a chain that started before
// x/storage existed, and the committee the storage price message. It also
// gives the Technical and Ecosystem Councils, on both their standard and
// veto policies, the messages a council needs to hold its seat on the
// Commons Supervisory Board (BoardSeatMsgs): without them the board's two
// members could neither propose nor vote, so it could never veto the Commons
// Governance Committee. The genesis bootstrap seeds the same entries on a
// new chain. A body that no longer exists is skipped; entries already there
// are kept.
func (k Keeper) MigrateV2ToV3(ctx context.Context) error {
	grants := []struct {
		group string
		msgs  []string
		// veto: also grant the group's veto policy, when it has one.
		veto bool
	}{
		{group: "Commons Council", msgs: storageCouncilMsgs},
		{group: "Commons Operations Committee", msgs: append(append([]string(nil), storageCouncilMsgs...),
			"/sparkdream.storage.v1.MsgUpdateOperationalParams")},
		{group: "Technical Council", msgs: BoardSeatMsgs, veto: true},
		{group: "Ecosystem Council", msgs: BoardSeatMsgs, veto: true},
	}
	for _, g := range grants {
		group, err := k.Groups.Get(ctx, g.group)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return err
		}
		policies := []string{group.PolicyAddress}
		if g.veto {
			policies = append(policies, group.VetoPolicyAddress)
		}
		for _, policy := range policies {
			if policy == "" {
				continue
			}
			if err := k.grantMessages(ctx, policy, g.msgs); err != nil {
				return err
			}
		}
	}
	return nil
}

// TreasuryStakingMsgs are the x/commons messages a group signs through a
// proposal to stake its treasury (treasury_staking.go). Withdrawing rewards
// needs no permission: anyone may send MsgWithdrawTreasuryRewards.
var TreasuryStakingMsgs = []string{
	"/sparkdream.commons.v1.MsgDelegateTreasury",
	"/sparkdream.commons.v1.MsgUndelegateTreasury",
	"/sparkdream.commons.v1.MsgRedelegateTreasury",
}

// TreasuryStakingGroups are the genesis bodies that hold a treasury (a
// share of x/split revenue): the three councils and their Operations
// Committees. The governance committees and the Supervisory Board have no
// funds.
var TreasuryStakingGroups = []string{
	"Commons Council",
	"Technical Council",
	"Ecosystem Council",
	"Commons Operations Committee",
	"Technical Operations Committee",
	"Ecosystem Operations Committee",
}

// MigrateV3ToV4 gives the standard policy of every genesis body with a
// treasury the treasury staking messages, on a chain that started before
// they existed. The genesis bootstrap seeds the same entries on a new
// chain. A body that no longer exists is skipped; entries already there are
// kept. Groups registered later get the messages from their parent or
// x/gov with MsgUpdatePolicyPermissions.
//
// It also takes every forbidden message off every stored allowlist (the
// raw staking messages became forbidden with this version, and a grant made
// before that would otherwise survive), and indexes the groups that already
// hold a delegation in TreasuryStakers.
func (k Keeper) MigrateV3ToV4(ctx context.Context) error {
	if err := k.stripForbiddenMessages(ctx); err != nil {
		return err
	}
	if err := k.indexTreasuryStakers(ctx); err != nil {
		return err
	}
	for _, name := range TreasuryStakingGroups {
		group, err := k.Groups.Get(ctx, name)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return err
		}
		if group.PolicyAddress == "" {
			continue
		}
		if err := k.grantMessages(ctx, group.PolicyAddress, TreasuryStakingMsgs); err != nil {
			return err
		}
	}
	return nil
}

// ControllerGrant is the messages one body gets so that it, or the committee
// under it, can be the controller of off-chain operators.
type ControllerGrant struct {
	Group string
	Msgs  []string
}

// StoragePriceMsg sets a storage backend's prices (x/storage
// MsgUpdateOperationalParams).
const StoragePriceMsg = "/sparkdream.storage.v1.MsgUpdateOperationalParams"

// ControllerGrants gives the Technical and Ecosystem Operations Committees
// what the Commons Operations Committee already holds to be a controller of
// x/service operators: MsgResolveReport, to answer a report (dismiss, slash
// up to the type's cap, send to a jury), and MsgResolveReportByJury, to
// decide what departs from a jury's verdict (REDUCE, dissolve). Their
// councils get the second, as the Commons Council holds it: x/service takes
// that decision from a controller's parent too.
//
// The Technical Operations Committee also gets the operator side of
// x/storage, whose operators it controls: approve and remove an operator,
// void a completion, and set the backend's prices (the copy fee is paid to
// it). The scanner side stays with the Commons bodies.
var ControllerGrants = []ControllerGrant{
	{"Technical Operations Committee", []string{
		"/sparkdream.service.v1.MsgResolveReport",
		"/sparkdream.service.v1.MsgResolveReportByJury",
		"/sparkdream.storage.v1.MsgApproveOperator",
		"/sparkdream.storage.v1.MsgRemoveOperator",
		"/sparkdream.storage.v1.MsgVoidCompletion",
		StoragePriceMsg,
	}},
	{"Ecosystem Operations Committee", []string{"/sparkdream.service.v1.MsgResolveReport", "/sparkdream.service.v1.MsgResolveReportByJury"}},
	{"Technical Council", []string{"/sparkdream.service.v1.MsgResolveReportByJury"}},
	{"Ecosystem Council", []string{"/sparkdream.service.v1.MsgResolveReportByJury"}},
}

// SponsorshipMsgs are the x/rep messages a group signs through a proposal to
// sponsor an initiative from its treasury and to take an unassigned
// sponsorship back (docs/x-rep-spec.md, "SPARK pay"). Every body with a
// treasury (TreasuryStakingGroups) holds them.
var SponsorshipMsgs = []string{
	"/sparkdream.rep.v1.MsgSponsorInitiative",
	"/sparkdream.rep.v1.MsgReclaimSponsorship",
}

// ProjectApprovalMsg approves a budget-backed x/rep project. The three
// Operations Committees have always held it; ProjectApprovalCouncils get it
// too, so a council can approve a project (and escrow its SPARK from the
// council treasury, inside the council's own MaxSpendPerEpoch) without going
// through its committee. x/rep already accepts the council's policy.
const ProjectApprovalMsg = "/sparkdream.rep.v1.MsgApproveProjectBudget"

// ProjectApprovalCouncils are the three top-level councils.
var ProjectApprovalCouncils = []string{"Commons Council", "Technical Council", "Ecosystem Council"}

// ProjectRecoveryMsg names the admins of an x/rep project. From a body's
// policy x/rep accepts it only for an ACTIVE project whose creator is no
// longer an active member (docs/x-rep-spec.md, "Project Admins"), so a
// funded project does not stay without anyone to run it.
const ProjectRecoveryMsg = "/sparkdream.rep.v1.MsgSetProjectAdmins"

// ProjectManagementMsgs are, with ProjectApprovalMsg, what a body needs to
// manage the x/rep projects of its council: cancel one, record one as
// complete, and name admins for an abandoned one. x/rep takes each from the
// policy of the project's council or of that council's Operations Committee.
var ProjectManagementMsgs = []string{
	"/sparkdream.rep.v1.MsgCancelProject",
	"/sparkdream.rep.v1.MsgCompleteProject",
	ProjectRecoveryMsg,
}

// ProjectManagementBodies hold ProjectApprovalMsg and ProjectManagementMsgs:
// the three councils and their Operations Committees. The genesis bootstrap
// seeds them on a new chain; on a running one the committees have always
// held the first two management messages and MigrateV5ToV6 adds the rest.
var ProjectManagementBodies = []string{
	"Commons Council", "Technical Council", "Ecosystem Council",
	"Commons Operations Committee", "Technical Operations Committee", "Ecosystem Operations Committee",
}

// storagePriceFormerHolder held StoragePriceMsg until x/storage took the
// price from the storage operators' controller instead.
const storagePriceFormerHolder = "Commons Operations Committee"

// MigrateV4ToV5 applies ControllerGrants. Before it only the Commons bodies
// held these messages, so a report against an operator under any other
// controller could only time out, and x/service asked the Commons
// Operations Committee about every operator's jury verdict; with this
// version it asks the operator's own controller
// (x/service/keeper/msg_server_resolve_report_by_jury.go). The genesis
// bootstrap seeds the same entries on a new chain. A body that does not
// exist is skipped; an entry already there (granted by an x/gov proposal
// ahead of the upgrade) is kept and not added twice.
//
// It also takes StoragePriceMsg off the Commons Operations Committee's
// list: x/storage now refuses the message from that committee, and an entry
// a body cannot use only misleads.
//
// And it gives every genesis body with a treasury SponsorshipMsgs, so a
// council or an Operations Committee can sponsor an x/rep initiative with
// SPARK from its treasury, and the three councils ProjectApprovalMsg, so a
// council can approve a project directly.
func (k Keeper) MigrateV4ToV5(ctx context.Context) error {
	for _, grant := range ControllerGrants {
		group, err := k.Groups.Get(ctx, grant.Group)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return err
		}
		if group.PolicyAddress == "" {
			continue
		}
		if err := k.grantMessages(ctx, group.PolicyAddress, grant.Msgs); err != nil {
			return err
		}
	}
	if err := k.revokeMessage(ctx, storagePriceFormerHolder, StoragePriceMsg); err != nil {
		return err
	}
	for _, name := range TreasuryStakingGroups {
		group, err := k.Groups.Get(ctx, name)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return err
		}
		if group.PolicyAddress == "" {
			continue
		}
		if err := k.grantMessages(ctx, group.PolicyAddress, SponsorshipMsgs); err != nil {
			return err
		}
	}
	for _, name := range ProjectApprovalCouncils {
		group, err := k.Groups.Get(ctx, name)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return err
		}
		if group.PolicyAddress == "" {
			continue
		}
		if err := k.grantMessages(ctx, group.PolicyAddress, []string{ProjectApprovalMsg}); err != nil {
			return err
		}
	}
	// Backfill GroupsByParent for every existing group so IsGroupOrRelatedMember
	// resolves direct children in O(children) without scanning the Groups table.
	var parentLinks []collections.Pair[string, string]
	if err := k.Groups.Walk(ctx, nil, func(name string, g types.Group) (bool, error) {
		if g.ParentPolicyAddress != "" {
			parentLinks = append(parentLinks, collections.Join(g.ParentPolicyAddress, name))
		}
		return false, nil
	}); err != nil {
		return err
	}
	for _, link := range parentLinks {
		if err := k.GroupsByParent.Set(ctx, link); err != nil {
			return err
		}
	}
	return k.backfillMarketTargetPolicies(ctx)
}

// UnusableGrant is an entry a body holds and cannot use.
type UnusableGrant struct {
	Group string
	Msg   string
}

// UnusableGrants are two entries from the first version of the bootstrap,
// which MigrateV5ToV6 takes away and the bootstrap no longer seeds:
//
//   - the Technical Operations Committee's MsgVoteProposal: a policy votes
//     only in a group it is a member of, and the committee's policy is a
//     member of none;
//   - the Ecosystem Operations Committee's MsgUpdateGroupConfig: only a
//     group's parent may change its config, and the committee is the parent
//     of no group.
//
// Neither sibling committee held the other's entry. Governance can grant
// either again if a committee ever gets a seat in a group or a child.
var UnusableGrants = []UnusableGrant{
	{Group: "Technical Operations Committee", Msg: "/sparkdream.commons.v1.MsgVoteProposal"},
	{Group: "Ecosystem Operations Committee", Msg: "/sparkdream.commons.v1.MsgUpdateGroupConfig"},
}

// MigrateV5ToV6 gives every body in ProjectManagementBodies
// ProjectManagementMsgs: the three councils get all of them, their
// Operations Committees the one they did not hold. A body that does not
// exist is skipped; an entry already there is kept and not added twice.
//
// It also takes away UnusableGrants, and takes the messages the chain no
// longer has out of stored proposals (removeRetiredProposalMessages).
func (k Keeper) MigrateV5ToV6(ctx context.Context) error {
	for _, grant := range UnusableGrants {
		if err := k.revokeMessage(ctx, grant.Group, grant.Msg); err != nil {
			return err
		}
	}
	for _, name := range ProjectManagementBodies {
		group, err := k.Groups.Get(ctx, name)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return err
		}
		if group.PolicyAddress == "" {
			continue
		}
		if err := k.grantMessages(ctx, group.PolicyAddress, ProjectManagementMsgs); err != nil {
			return err
		}
	}
	return k.removeRetiredProposalMessages(ctx)
}

// backfillMarketTargetPolicies tags every Confidence Vote market still open
// at the upgrade with its council's policy address, as TriggerGovernanceMarket
// does for a new one. x/futarchy refuses a council member's trade only on a
// tagged market, so without this the members of a council whose market was
// opened before the upgrade could still trade on their own term until it
// resolved. MarketToGroup holds only unresolved markets. A link whose group or
// market is gone is skipped.
func (k Keeper) backfillMarketTargetPolicies(ctx context.Context) error {
	type marketTargetTagger interface {
		SetMarketTargetGroupPolicy(ctx sdk.Context, marketID uint64, policyAddr string) error
	}
	tagger, ok := k.futarchyKeeper.(marketTargetTagger)
	if !ok {
		return nil
	}
	type link struct {
		marketID uint64
		group    string
	}
	var links []link
	if err := k.MarketToGroup.Walk(ctx, nil, func(id uint64, group string) (bool, error) {
		links = append(links, link{marketID: id, group: group})
		return false, nil
	}); err != nil {
		return err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, l := range links {
		group, err := k.Groups.Get(ctx, l.group)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return err
		}
		if group.PolicyAddress == "" {
			continue
		}
		if err := tagger.SetMarketTargetGroupPolicy(sdkCtx, l.marketID, group.PolicyAddress); err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return err
		}
	}
	return nil
}

// revokeMessage takes msg off the allowlist of the named body, if the body
// and the entry exist.
func (k Keeper) revokeMessage(ctx context.Context, groupName, msg string) error {
	group, err := k.Groups.Get(ctx, groupName)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return nil
		}
		return err
	}
	perms, err := k.PolicyPermissions.Get(ctx, group.PolicyAddress)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return nil
		}
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(perms.AllowedMessages), func(m string) bool { return m == msg })
	if len(kept) == len(perms.AllowedMessages) {
		return nil
	}
	perms.AllowedMessages = kept
	return k.PolicyPermissions.Set(ctx, group.PolicyAddress, perms)
}

// RetiredArtifactModerationMsgs are the x/artifact messages a council body
// could carry in a proposal to hide content or lift a hide. x/artifact has no
// moderation any more (docs/x-artifact-spec.md §7.11): the messages have no
// handler, the bootstrap no longer seeds them and MigrateV6ToV7 takes them
// out of every stored allowlist.
var RetiredArtifactModerationMsgs = []string{
	"/sparkdream.artifact.v1.MsgHideContent",
	"/sparkdream.artifact.v1.MsgUnhideContent",
}

// ArtifactIssuerMsgs are what a body needs to own an x/artifact class
// (docs/x-artifact-spec.md §7.14): create and run it, issue and revoke its
// tokens and editions, and inscribe an image for it. The body pays every
// fee and deposit from its own policy address.
var ArtifactIssuerMsgs = []string{
	"/sparkdream.artifact.v1.MsgCreateClass",
	"/sparkdream.artifact.v1.MsgMint",
	"/sparkdream.artifact.v1.MsgRevoke",
	"/sparkdream.artifact.v1.MsgSetMinters",
	"/sparkdream.artifact.v1.MsgCloseMinting",
	"/sparkdream.artifact.v1.MsgCancelOutgoing",
	"/sparkdream.artifact.v1.MsgIssue",
	"/sparkdream.artifact.v1.MsgRedeem",
	"/sparkdream.artifact.v1.MsgRenew",
	"/sparkdream.artifact.v1.MsgLockRoyalty",
	"/sparkdream.artifact.v1.MsgReveal",
	"/sparkdream.artifact.v1.MsgRevealSeed",
	"/sparkdream.artifact.v1.MsgProposeMedia",
	"/sparkdream.artifact.v1.MsgCreateEdition",
	"/sparkdream.artifact.v1.MsgMintUnits",
	"/sparkdream.artifact.v1.MsgRevokeUnits",
	"/sparkdream.artifact.v1.MsgFundEdition",
	"/sparkdream.artifact.v1.MsgInscribe",
}

// ArtifactIssuerBodies hold ArtifactIssuerMsgs: the three councils and
// their Operations and Governance Committees, which are the bodies
// x/artifact accepts as a council body (IsCouncilBodyPolicy). The genesis
// bootstrap seeds them on a new chain and MigrateV6ToV7 grants them on a
// running one, where only the two Commons bodies held most of them.
var ArtifactIssuerBodies = []string{
	"Commons Council",
	"Technical Council",
	"Ecosystem Council",
	"Commons Operations Committee",
	"Technical Operations Committee",
	"Ecosystem Operations Committee",
	"Commons Governance Committee",
	"Technical Governance Committee",
	"Ecosystem Governance Committee",
}

// MigrateV6ToV7 takes RetiredArtifactModerationMsgs out of every stored
// allowlist, whichever body holds them: the bootstrap gave them to the
// Commons Operations Committee and governance could have granted them
// elsewhere. A proposal that still carries one stays as it is; it decodes
// (the types are still registered) and fails at execution for want of a
// handler, like any message the chain cannot route.
//
// It then gives every body in ArtifactIssuerBodies ArtifactIssuerMsgs. A
// body that does not exist is skipped; an entry already there is kept and
// not added twice.
func (k Keeper) MigrateV6ToV7(ctx context.Context) error {
	if err := k.stripAllowedMessages(ctx, func(m string) bool { return slices.Contains(RetiredArtifactModerationMsgs, m) }); err != nil {
		return err
	}
	for _, name := range ArtifactIssuerBodies {
		group, err := k.Groups.Get(ctx, name)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return err
		}
		if group.PolicyAddress == "" {
			continue
		}
		if err := k.grantMessages(ctx, group.PolicyAddress, ArtifactIssuerMsgs); err != nil {
			return err
		}
	}
	return nil
}

// stripForbiddenMessages removes every types.ForbiddenMessages entry from
// every stored allowlist.
func (k Keeper) stripForbiddenMessages(ctx context.Context) error {
	return k.stripAllowedMessages(ctx, func(m string) bool { return types.ForbiddenMessages[m] })
}

// stripAllowedMessages removes the entries drop names from every stored
// allowlist.
func (k Keeper) stripAllowedMessages(ctx context.Context, drop func(string) bool) error {
	var changed []types.PolicyPermissions
	if err := k.PolicyPermissions.Walk(ctx, nil, func(_ string, perms types.PolicyPermissions) (bool, error) {
		kept := slices.DeleteFunc(slices.Clone(perms.AllowedMessages), drop)
		if len(kept) != len(perms.AllowedMessages) {
			perms.AllowedMessages = kept
			changed = append(changed, perms)
		}
		return false, nil
	}); err != nil {
		return err
	}
	for _, perms := range changed {
		if err := k.PolicyPermissions.Set(ctx, perms.PolicyAddress, perms); err != nil {
			return err
		}
	}
	return nil
}

// indexTreasuryStakers writes a TreasuryStakers entry for every group whose
// standard policy address holds a delegation.
func (k Keeper) indexTreasuryStakers(ctx context.Context) error {
	sk := k.late.stakingKeeper
	if sk == nil {
		return nil
	}
	var policies []string
	if err := k.Groups.Walk(ctx, nil, func(_ string, g types.Group) (bool, error) {
		if g.PolicyAddress != "" {
			policies = append(policies, g.PolicyAddress)
		}
		return false, nil
	}); err != nil {
		return err
	}
	for _, policy := range policies {
		bz, err := k.addressCodec.StringToBytes(policy)
		if err != nil {
			continue
		}
		delegations, err := sk.GetDelegatorDelegations(ctx, bz, 1)
		if err != nil {
			return err
		}
		if len(delegations) == 0 {
			continue
		}
		if err := k.TreasuryStakers.Set(ctx, policy); err != nil {
			return err
		}
	}
	return nil
}

// grantMessages adds msgs to a policy's allowlist, keeping what it holds and
// adding nothing twice. A policy with no allowlist record gets one.
func (k Keeper) grantMessages(ctx context.Context, policy string, msgs []string) error {
	perms, err := k.PolicyPermissions.Get(ctx, policy)
	if err != nil {
		if !errors.Is(err, collections.ErrNotFound) {
			return err
		}
		perms = types.PolicyPermissions{PolicyAddress: policy}
	}
	have := make(map[string]bool, len(perms.AllowedMessages))
	for _, m := range perms.AllowedMessages {
		have[m] = true
	}
	for _, m := range msgs {
		if !have[m] {
			perms.AllowedMessages = append(perms.AllowedMessages, m)
			have[m] = true
		}
	}
	return k.PolicyPermissions.Set(ctx, policy, perms)
}

// retiredMessageReason is the failed_reason of a proposal the v5 -> v6
// migration closed.
const retiredMessageReason = "carried a message removed from the chain by an upgrade"

// removeRetiredProposalMessages, part of MigrateV5ToV6, takes the messages
// the chain no longer has (commontypes.RetiredMsgTypeURLs) out of every stored proposal. A record
// that carries one decodes from the store but no longer marshals to JSON,
// which would fail the proposal queries that return it and a genesis export.
// A message that wraps a removed one (commontypes.CarriesRetiredMsg) goes
// with it.
//
// Proposals are a permanent record, so the proposal stays and only the
// unreadable message goes; the proposal_retired_messages_removed event names
// what was removed. A proposal that was still open (voting, or accepted and
// not yet executed) is closed FAILED: what its voters decided on can no
// longer run, and the rest of it must not run alone. One that was voting
// keeps its count as it stood (Proposal.result), like every other path out
// of SUBMITTED.
func (k Keeper) removeRetiredProposalMessages(ctx context.Context) error {
	var affected []types.Proposal
	err := k.Proposals.Walk(ctx, nil, func(_ uint64, p types.Proposal) (bool, error) {
		for _, m := range p.Messages {
			if commontypes.CarriesRetiredMsg(m, k.cdc.InterfaceRegistry()) {
				affected = append(affected, p)
				break
			}
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, p := range affected {
		before := p.Status
		open := before == types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED ||
			before == types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED
		if open {
			// The queue entry is keyed by the status the proposal has now.
			if err := k.dequeueProposal(ctx, p); err != nil {
				return err
			}
			if before == types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED {
				// Nothing to keep when the vote cannot be counted.
				if eval, err := k.checkThreshold(ctx, p); err == nil {
					p.Result = k.proposalResult(ctx, eval)
				}
				k.dropProposalVoterTree(ctx, p.Id)
			}
			p.Status = types.ProposalStatus_PROPOSAL_STATUS_FAILED
			p.FailedReason = retiredMessageReason
		}
		var removed []string
		kept := p.Messages[:0:0]
		for _, m := range p.Messages {
			if commontypes.CarriesRetiredMsg(m, k.cdc.InterfaceRegistry()) {
				removed = append(removed, m.TypeUrl)
				continue
			}
			kept = append(kept, m)
		}
		p.Messages = kept
		if err := k.Proposals.Set(ctx, p.Id, p); err != nil {
			return err
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent("proposal_retired_messages_removed",
			sdk.NewAttribute("proposal_id", strconv.FormatUint(p.Id, 10)),
			sdk.NewAttribute("removed", strings.Join(removed, ",")),
			sdk.NewAttribute("status_before", before.String()),
			sdk.NewAttribute("status", p.Status.String()),
		))
	}
	return nil
}
