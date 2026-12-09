package keeper

import (
	"context"
	"fmt"
	"sort"
	"sparkdream/x/commons/types"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// 5 Months in Seconds (assuming 30-day months)
const TermDuration5Months = 12960000

// 1 Year in Seconds
const TermDuration1Year = 31536000

// --- PRODUCTION VOTING WINDOWS ---
const WindowCouncil = 120 * time.Hour     // 5 Days
const WindowCommittee = 120 * time.Hour   // 5 Days
const WindowGovernance = 120 * time.Hour  // 5 Days
const WindowSupervisory = 360 * time.Hour // 15 Days
const WindowVeto = 48 * time.Hour         // 2 Days

// Committee decision policies use PolicyType "percentage" with StandardValue
// "0.5" -- a simple majority that scales with the committee, rather than an
// absolute count.
//
// An absolute threshold of 1 never gains teeth: one member carries a vote
// however large the committee grows, so routing an action through the
// committee policy buys an audit record and a delay but never multi-party
// review. A percentage is evaluated as yes-weight over TOTAL committee weight
// with >= (see checkThreshold), so at weight 1 per member 0.5 means ceil(n/2):
// 1 of 1, 1 of 2, 2 of 3, 2 of 4, 3 of 5.
//
// 0.5 rather than 0.51 deliberately. Both leave a single-member committee
// unblocked -- which matters for bringing a chain up -- but 0.51 requires
// ceil((n+1)/2), making a two-member committee unanimous, where one absent
// member blocks every action on a body capped at five. The cost is that n=2
// still passes on one vote; the fix for that is a third member, not a
// stricter ratio.
//
// The Commons Supervisory Board keeps its absolute threshold of 2: it is a
// deliberately higher bar, and converting it to 0.5 would LOWER it.

// MemberRequest is a local replacement for group.MemberRequest
type MemberRequest struct {
	Address  string
	Weight   string
	Metadata string
}

// genesisFounders resolves the founder set the bootstrap runs on. The
// compiled-in GenesisNames / GenesisHandles / FounderName (per build tag) are
// the immutable defaults for the canonical networks; a genesis that provides
// founding_members overrides all three at once, so a chain launched from a
// shared build bootstraps governance around its own accounts. The founder is
// identified by address, which sidesteps the display-name collision the
// name-based FounderName match would otherwise allow.
func genesisFounders(overrides []types.FoundingMember) (names map[string]string, handles map[string][]string, founderAddr string) {
	if len(overrides) == 0 {
		names = GenesisNames
		handles = GenesisHandles
		for addr, name := range GenesisNames {
			if name == FounderName {
				founderAddr = addr
			}
		}
		return names, handles, founderAddr
	}
	names = make(map[string]string, len(overrides))
	handles = make(map[string][]string, len(overrides))
	for _, m := range overrides {
		names[m.Address] = m.DisplayName
		if len(m.Handles) > 0 {
			handles[m.Address] = m.Handles
		}
		if m.Founder {
			founderAddr = m.Address
		}
	}
	return names, handles, founderAddr
}

func (k Keeper) BootstrapGovernance(ctx context.Context, founders []types.FoundingMember) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	logger := sdkCtx.Logger().With("module", "x/commons")
	logger.Info("Bootstrapping 'Three Pillars' Governance...")

	genesisNames, genesisHandles, founderAddr := genesisFounders(founders)

	// 1. Gather Founding Members
	// Look up each address directly via GetAccount.
	// IterateAccounts may return empty results during InitGenesis in SDK v0.53
	// because the account iterator index is not yet flushed at that point.
	var foundingMembers []MemberRequest
	var founderMembers []MemberRequest

	// Address order, never map order: the member lists feed group creation.
	genesisAddrs := make([]string, 0, len(genesisNames))
	for addr := range genesisNames {
		genesisAddrs = append(genesisAddrs, addr)
	}
	sort.Strings(genesisAddrs)
	for _, addr := range genesisAddrs {
		name := genesisNames[addr]
		accAddr, err := sdk.AccAddressFromBech32(addr)
		if err != nil {
			logger.Error("Invalid address in GenesisNames", "address", addr, "error", err)
			continue
		}
		acc := k.authKeeper.GetAccount(ctx, accAddr)
		if acc == nil {
			logger.Warn("Account not found in auth store", "address", addr, "name", name)
			continue
		}

		// Member.metadata is generic per-membership context (matches the
		// other entries below: "Founder", "Lead Core Dev", "Tech Guardian",
		// etc.). It is bookkeeping for the membership row: the name a member
		// shows is the display name on their x/season profile.
		foundingMembers = append(foundingMembers, MemberRequest{Address: addr, Weight: "1", Metadata: name})

		if addr == founderAddr {
			founderMembers = append(founderMembers, MemberRequest{Address: addr, Weight: "1", Metadata: "Founder"})
		}
	}

	// Claim canonical x/name handles for each founder (per
	// GenesisHandles) so a squatter cannot snipe a founder's identity in the
	// open registration window. SetNameKeeper is wired in app.go after
	// depinject; if the keeper is missing (e.g. tests that don't wire it) we
	// skip silently and log.
	if k.late.nameKeeper != nil {
		// Claim canonical handles. Iterate the handle map in sorted order so
		// that, if two addresses ever request the same handle (a misconfig),
		// the earliest bech32 wins deterministically. The first handle in
		// each address's slice is set as that address's primary.
		handleAddrs := make([]string, 0, len(genesisHandles))
		for addr := range genesisHandles {
			handleAddrs = append(handleAddrs, addr)
		}
		sort.Strings(handleAddrs)
		for _, addr := range handleAddrs {
			handles := genesisHandles[addr]
			if len(handles) == 0 {
				continue
			}
			accAddr, err := sdk.AccAddressFromBech32(addr)
			if err != nil {
				logger.Error("invalid address in GenesisHandles", "address", addr, "error", err)
				continue
			}
			var firstClaimed string
			for _, handle := range handles {
				if err := k.late.nameKeeper.ClaimName(ctx, handle, addr, ""); err != nil {
					logger.Warn("failed to claim genesis handle", "address", addr, "handle", handle, "error", err)
					continue
				}
				if firstClaimed == "" {
					firstClaimed = handle
				}
			}
			if firstClaimed != "" {
				if err := k.late.nameKeeper.SetPrimaryName(ctx, accAddr, firstClaimed); err != nil {
					logger.Warn("failed to set genesis primary handle", "address", addr, "handle", firstClaimed, "error", err)
				}
			}
		}
	} else {
		logger.Warn("nameKeeper not wired; skipping genesis name seeding")
	}

	if len(foundingMembers) == 0 {
		logger.Error("No founding member accounts found in genesis!")
		return
	}
	if len(founderMembers) == 0 {
		panic("Bootstrap Failed: Founder not found in genesis accounts")
	}

	govAddr := k.authKeeper.GetModuleAddress(types.GovModuleName).String()

	// =========================================================================
	// STEP 1: CREATE THE COMMONS COUNCIL
	// =========================================================================

	commonsConfig := GroupConfig{
		Name:        "Commons Council",
		Description: "Culture, Arts, and Events (Top Level)",
		// Pillar share: 50% of community-pool inflow (475/1000). Of that,
		// 25/1000 (5% of the pillar) is diverted to the Commons Operations
		// Committee below so day-to-day spending has its own continuous
		// budget instead of needing a council MsgSpendFromCommons every time.
		FundingWeight: 475,
		ParentPolicy:  govAddr,

		PolicyType:           "percentage",
		StandardValue:        "0.51",
		StandardWindow:       WindowCouncil,
		StandardMinExecution: CommonsCouncilStandardMinExecution,

		VetoValue:        "0.49",
		VetoWindow:       WindowVeto,
		VetoMinExecution: 0,

		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgDeleteGroup",
			"/sparkdream.commons.v1.MsgRegisterGroup",
			"/sparkdream.commons.v1.MsgRenewGroup",
			"/sparkdream.commons.v1.MsgSpendFromCommons",
			// Treasury staking (treasury_staking.go): delegate treasury
			// SPARK to validators under the stake cap.
			"/sparkdream.commons.v1.MsgDelegateTreasury",
			"/sparkdream.commons.v1.MsgUndelegateTreasury",
			"/sparkdream.commons.v1.MsgRedelegateTreasury",
			// Sponsor an x/rep initiative from the treasury (SPARK paid to
			// the assignee on completion, docs/x-rep-spec.md "SPARK pay"),
			// and take an unassigned sponsorship back.
			"/sparkdream.rep.v1.MsgSponsorInitiative",
			"/sparkdream.rep.v1.MsgReclaimSponsorship",
			// Approve a budget-backed x/rep project directly. x/rep takes the
			// approval from the project council's own policy as well as from
			// its Operations Committee; with approved_spark the SPARK is
			// escrowed from this treasury, inside MaxSpendPerEpoch.
			"/sparkdream.rep.v1.MsgApproveProjectBudget",
			// The rest of project management, as its Operations Committee
			// holds it (ProjectManagementMsgs): cancel and complete a
			// project of this council, and name admins for one whose
			// creator is no longer an active member.
			"/sparkdream.rep.v1.MsgCancelProject",
			"/sparkdream.rep.v1.MsgCompleteProject",
			"/sparkdream.rep.v1.MsgSetProjectAdmins",
			"/sparkdream.commons.v1.MsgScheduleRecurringSpend",
			"/sparkdream.commons.v1.MsgCancelRecurringSpend",
			"/sparkdream.commons.v1.MsgUpdateGroupConfig",
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			"/sparkdream.commons.v1.MsgUpdatePolicyPermissions",
			"/sparkdream.name.v1.MsgResolveDispute",
			"/sparkdream.commons.v1.MsgVoteProposal",
			"/sparkdream.federation.v1.MsgRegisterPeer",
			"/sparkdream.federation.v1.MsgRemovePeer",
			"/sparkdream.federation.v1.MsgSuspendPeer",
			"/sparkdream.federation.v1.MsgResumePeer",
			"/sparkdream.federation.v1.MsgUpdatePeerPolicy",
			"/sparkdream.federation.v1.MsgUpdatePeerInfo",
			"/sparkdream.federation.v1.MsgRevokeIdentityLink",
			// Tier-2 service verdicts that depart from the jury's tally
			// (REDUCE, dissolve) need a council or committee policy in the
			// x/service keeper (SVC-201); without this entry the council
			// could never execute one.
			"/sparkdream.service.v1.MsgResolveReportByJury",
			"/sparkdream.reveal.v1.MsgApprove",
			"/sparkdream.reveal.v1.MsgReject",
			"/sparkdream.reveal.v1.MsgResolveDispute",
			// Council-issued x/artifact badge classes (docs/x-artifact-spec.md
			// §7.14): create and run a class, issue and revoke badges. Routine
			// issuance without a proposal per badge: add a minter key (or the
			// Operations Committee policy) with MsgSetMinters.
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
			// Council badge editions and retroactive funding of impact
			// certificates (docs/x-artifact-spec.md §5.8, §7.21).
			"/sparkdream.artifact.v1.MsgCreateEdition",
			"/sparkdream.artifact.v1.MsgMintUnits",
			"/sparkdream.artifact.v1.MsgRevokeUnits",
			"/sparkdream.artifact.v1.MsgFundEdition",
			// x/storage (docs/x-storage-spec.md): a body that holds these
			// can hire storage operators and scanners, void the completions
			// it is paid for, and lift its scanners' flags.
			"/sparkdream.storage.v1.MsgApproveOperator",
			"/sparkdream.storage.v1.MsgRemoveOperator",
			"/sparkdream.storage.v1.MsgApproveScanner",
			"/sparkdream.storage.v1.MsgRemoveScanner",
			"/sparkdream.storage.v1.MsgVoidCompletion",
			"/sparkdream.storage.v1.MsgUnflagRemoved",
			// Inscribe an image the body's classes name (§7.28).
			"/sparkdream.artifact.v1.MsgInscribe",
		},
		VetoPermissions: []string{
			"/sparkdream.commons.v1.MsgDeleteGroup",
			"/sparkdream.commons.v1.MsgEmergencyCancelGovProposal",
			"/sparkdream.commons.v1.MsgVetoGroupProposals",
		},

		MaxSpendPerEpoch: math.NewInt(500000000000),
		UpdateCooldown:   int64(CouncilUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       3,
		MaxMembers:       1000,
		TermDuration:     TermDuration1Year * 1000,
	}
	commonsPolicy := k.createGroup(ctx, commonsConfig, foundingMembers)

	// =========================================================================
	// STEP 2: CREATE TECH & ECO COUNCILS
	// =========================================================================

	// --- A. TECHNICAL COUNCIL ---
	techMembers := []MemberRequest{
		{Address: founderMembers[0].Address, Weight: "3", Metadata: "Lead Core Dev"},
		{Address: commonsPolicy, Weight: "3", Metadata: "Guardian Veto (Commons Council)"},
	}

	techConfig := GroupConfig{
		Name:        "Technical Council",
		Description: "Chain Upgrades & Security (Top Level)",
		// Pillar share: 30% of community-pool inflow (285/1000). Of that,
		// 15/1000 (5% of the pillar) goes to Technical Operations below.
		FundingWeight: 285,
		ParentPolicy:  govAddr,

		PolicyType:           "percentage",
		StandardValue:        "0.66",
		StandardWindow:       WindowCouncil,
		StandardMinExecution: TechCouncilStandardMinExecution,

		VetoValue:        "0.49",
		VetoWindow:       WindowVeto,
		VetoMinExecution: 0,

		// No MsgRegisterGroup: only x/gov and the Commons Council register
		// groups (spec §7). No "/cosmos.gov.v1.MsgUpdateParams" either: its
		// signer must be the gov authority, which a council policy never is.
		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgDeleteGroup",
			"/sparkdream.commons.v1.MsgRenewGroup",
			"/sparkdream.commons.v1.MsgSpendFromCommons",
			// Treasury staking (treasury_staking.go): delegate treasury
			// SPARK to validators under the stake cap.
			"/sparkdream.commons.v1.MsgDelegateTreasury",
			"/sparkdream.commons.v1.MsgUndelegateTreasury",
			"/sparkdream.commons.v1.MsgRedelegateTreasury",
			// Sponsor an x/rep initiative from the treasury (SPARK paid to
			// the assignee on completion, docs/x-rep-spec.md "SPARK pay"),
			// and take an unassigned sponsorship back.
			"/sparkdream.rep.v1.MsgSponsorInitiative",
			"/sparkdream.rep.v1.MsgReclaimSponsorship",
			// Approve a budget-backed x/rep project directly. x/rep takes the
			// approval from the project council's own policy as well as from
			// its Operations Committee; with approved_spark the SPARK is
			// escrowed from this treasury, inside MaxSpendPerEpoch.
			"/sparkdream.rep.v1.MsgApproveProjectBudget",
			// The rest of project management, as its Operations Committee
			// holds it (ProjectManagementMsgs): cancel and complete a
			// project of this council, and name admins for one whose
			// creator is no longer an active member.
			"/sparkdream.rep.v1.MsgCancelProject",
			"/sparkdream.rep.v1.MsgCompleteProject",
			"/sparkdream.rep.v1.MsgSetProjectAdmins",
			"/sparkdream.commons.v1.MsgScheduleRecurringSpend",
			"/sparkdream.commons.v1.MsgCancelRecurringSpend",
			"/sparkdream.commons.v1.MsgUpdateGroupConfig",
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			"/sparkdream.commons.v1.MsgUpdatePolicyPermissions",
			"/sparkdream.commons.v1.MsgForceUpgrade",
			// The council's seat on the Commons Supervisory Board: a policy
			// member proposes and votes by executing these (BoardSeatMsgs).
			"/sparkdream.commons.v1.MsgSubmitProposal",
			"/sparkdream.commons.v1.MsgVoteProposal",
			// Parent of a controller of x/service operators (this council's
			// Operations Committee): x/service also takes a REDUCE or a
			// dissolve after a jury's verdict from the controller's parent,
			// as it does from the Commons Council for its committee.
			"/sparkdream.service.v1.MsgResolveReportByJury",
			// x/artifact classes owned by the body (ArtifactIssuerMsgs,
			// docs/x-artifact-spec.md §7.14): create and run a class, issue
			// and revoke its tokens, inscribe an image. The body pays the
			// fees and deposits from its own policy address.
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
		},
		// The veto policy also holds the seat messages: it may cast the
		// council's board seat on a pure veto (veto_seat.go).
		VetoPermissions: []string{
			"/sparkdream.commons.v1.MsgDeleteGroup",
			"/sparkdream.commons.v1.MsgEmergencyCancelGovProposal",
			"/sparkdream.commons.v1.MsgVetoGroupProposals",
			"/sparkdream.commons.v1.MsgSubmitProposal",
			"/sparkdream.commons.v1.MsgVoteProposal",
		},
		MaxSpendPerEpoch: math.NewInt(500000000000),
		UpdateCooldown:   int64(CouncilUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       2,
		MaxMembers:       100,
		TermDuration:     TermDuration1Year * 1000,
	}
	techPolicy := k.createGroup(ctx, techConfig, techMembers)

	// Tech Committees
	k.createGroup(ctx, GroupConfig{
		Name:        "Technical Operations Committee",
		Description: "Operational arm for Tech",
		// 5% of the Technical pillar (15/1000 of community pool). Governance
		// committees keep FundingWeight=0 because their MaxSpendPerEpoch is
		// also 0 — only the operations arm needs a treasury.
		FundingWeight:        15,
		ParentPolicy:         techPolicy,
		PolicyType:           "percentage",
		StandardValue:        "0.5",
		StandardWindow:       WindowCommittee,
		StandardMinExecution: TechOpsMinExecution,
		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgSpendFromCommons",
			// Treasury staking (treasury_staking.go): delegate treasury
			// SPARK to validators under the stake cap.
			"/sparkdream.commons.v1.MsgDelegateTreasury",
			"/sparkdream.commons.v1.MsgUndelegateTreasury",
			"/sparkdream.commons.v1.MsgRedelegateTreasury",
			// Sponsor an x/rep initiative from the treasury (SPARK paid to
			// the assignee on completion, docs/x-rep-spec.md "SPARK pay"),
			// and take an unassigned sponsorship back.
			"/sparkdream.rep.v1.MsgSponsorInitiative",
			"/sparkdream.rep.v1.MsgReclaimSponsorship",
			"/sparkdream.commons.v1.MsgScheduleRecurringSpend",
			"/sparkdream.commons.v1.MsgCancelRecurringSpend",
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			"/sparkdream.rep.v1.MsgApproveProjectBudget",
			"/sparkdream.rep.v1.MsgCancelProject",
			"/sparkdream.rep.v1.MsgCompleteProject",
			// Naming admins for a project whose creator is no longer an
			// active member (ProjectRecoveryMsg).
			"/sparkdream.rep.v1.MsgSetProjectAdmins",
			// Controller of x/service operators (for the Technical
			// committee, the chain archivers: deploy/docs/archival-strategy.md).
			// A controller answers a report with MsgResolveReport (dismiss,
			// slash up to the type's cap, or send to a jury) and decides
			// what departs from a jury's verdict with MsgResolveReportByJury
			// (REDUCE, dissolve): x/service takes both from the operator's
			// own controller, so each pillar's committee answers for its
			// operators without another pillar's. A controller without the
			// first can never answer a report, which then only times out.
			"/sparkdream.service.v1.MsgResolveReport",
			"/sparkdream.service.v1.MsgResolveReportByJury",
			// Controller of the x/storage operators (docs/x-storage-spec.md):
			// approve and remove them, void a completion that was never
			// made, and set the backend's prices inside the governance
			// bounds. The copy fee is paid to this committee. The scanner
			// side (approve a scanner, lift a flag) is a content decision
			// and stays with the scanners' controller, a Commons body.
			"/sparkdream.storage.v1.MsgApproveOperator",
			"/sparkdream.storage.v1.MsgRemoveOperator",
			"/sparkdream.storage.v1.MsgVoidCompletion",
			"/sparkdream.storage.v1.MsgUpdateOperationalParams",
			// x/artifact classes owned by the body (ArtifactIssuerMsgs,
			// docs/x-artifact-spec.md §7.14): create and run a class, issue
			// and revoke its tokens, inscribe an image. The body pays the
			// fees and deposits from its own policy address.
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
		},
		MaxSpendPerEpoch: math.NewInt(10000000000),
		UpdateCooldown:   int64(CommitteeUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       2,
		MaxMembers:       5,
		TermDuration:     TermDuration5Months,
	}, founderMembers)

	techGovPolicy := k.createGroup(ctx, GroupConfig{
		Name:                 "Technical Governance Committee",
		Description:          "Membership management for Tech",
		FundingWeight:        0,
		ParentPolicy:         techPolicy,
		PolicyType:           "percentage",
		StandardValue:        "0.5",
		StandardWindow:       WindowGovernance,
		StandardMinExecution: TechMembershipMinExecution,
		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			// x/artifact classes owned by the body (ArtifactIssuerMsgs,
			// docs/x-artifact-spec.md §7.14): create and run a class, issue
			// and revoke its tokens, inscribe an image. The body pays the
			// fees and deposits from its own policy address.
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
		},
		MaxSpendPerEpoch: math.NewInt(0),
		UpdateCooldown:   int64(CommitteeUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       2,
		MaxMembers:       5,
		TermDuration:     TermDuration5Months,
	}, founderMembers)

	if err := k.SetElectoralDelegation(ctx, "Technical Council", techGovPolicy); err != nil {
		panic(err)
	}

	// --- B. ECOSYSTEM COUNCIL ---
	ecoMembers := []MemberRequest{
		{Address: founderMembers[0].Address, Weight: "3", Metadata: "Founder"},
		{Address: commonsPolicy, Weight: "3", Metadata: "Guardian Veto (Commons Council)"},
	}

	ecoConfig := GroupConfig{
		Name:        "Ecosystem Council",
		Description: "Treasury & Growth (Top Level)",
		// Pillar share: 20% of community-pool inflow (190/1000). Of that,
		// 10/1000 (5% of the pillar) goes to Ecosystem Operations below.
		FundingWeight: 190,
		ParentPolicy:  govAddr,

		PolicyType:           "percentage",
		StandardValue:        "0.66",
		StandardWindow:       WindowCouncil,
		StandardMinExecution: EcoCouncilStandardMinExecution,

		VetoValue:        "0.49",
		VetoWindow:       WindowVeto,
		VetoMinExecution: 0,

		// No MsgRegisterGroup: only x/gov and the Commons Council register
		// groups (spec §7).
		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgDeleteGroup",
			"/sparkdream.commons.v1.MsgRenewGroup",
			"/sparkdream.commons.v1.MsgSpendFromCommons",
			// Treasury staking (treasury_staking.go): delegate treasury
			// SPARK to validators under the stake cap.
			"/sparkdream.commons.v1.MsgDelegateTreasury",
			"/sparkdream.commons.v1.MsgUndelegateTreasury",
			"/sparkdream.commons.v1.MsgRedelegateTreasury",
			// Sponsor an x/rep initiative from the treasury (SPARK paid to
			// the assignee on completion, docs/x-rep-spec.md "SPARK pay"),
			// and take an unassigned sponsorship back.
			"/sparkdream.rep.v1.MsgSponsorInitiative",
			"/sparkdream.rep.v1.MsgReclaimSponsorship",
			// Approve a budget-backed x/rep project directly. x/rep takes the
			// approval from the project council's own policy as well as from
			// its Operations Committee; with approved_spark the SPARK is
			// escrowed from this treasury, inside MaxSpendPerEpoch.
			"/sparkdream.rep.v1.MsgApproveProjectBudget",
			// The rest of project management, as its Operations Committee
			// holds it (ProjectManagementMsgs): cancel and complete a
			// project of this council, and name admins for one whose
			// creator is no longer an active member.
			"/sparkdream.rep.v1.MsgCancelProject",
			"/sparkdream.rep.v1.MsgCompleteProject",
			"/sparkdream.rep.v1.MsgSetProjectAdmins",
			"/sparkdream.commons.v1.MsgScheduleRecurringSpend",
			"/sparkdream.commons.v1.MsgCancelRecurringSpend",
			"/sparkdream.commons.v1.MsgUpdateGroupConfig",
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			"/sparkdream.commons.v1.MsgUpdatePolicyPermissions",
			// The council's seat on the Commons Supervisory Board
			// (BoardSeatMsgs).
			"/sparkdream.commons.v1.MsgSubmitProposal",
			"/sparkdream.commons.v1.MsgVoteProposal",
			// Parent of a controller of x/service operators (this council's
			// Operations Committee): x/service also takes a REDUCE or a
			// dissolve after a jury's verdict from the controller's parent,
			// as it does from the Commons Council for its committee.
			"/sparkdream.service.v1.MsgResolveReportByJury",
			// x/artifact classes owned by the body (ArtifactIssuerMsgs,
			// docs/x-artifact-spec.md §7.14): create and run a class, issue
			// and revoke its tokens, inscribe an image. The body pays the
			// fees and deposits from its own policy address.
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
		},
		// As on the Technical Council: the veto policy may cast the
		// council's board seat on a pure veto (veto_seat.go).
		VetoPermissions: []string{
			"/sparkdream.commons.v1.MsgDeleteGroup",
			"/sparkdream.commons.v1.MsgEmergencyCancelGovProposal",
			"/sparkdream.commons.v1.MsgVetoGroupProposals",
			"/sparkdream.commons.v1.MsgSubmitProposal",
			"/sparkdream.commons.v1.MsgVoteProposal",
		},
		MaxSpendPerEpoch: math.NewInt(500000000000),
		UpdateCooldown:   int64(CouncilUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       2,
		MaxMembers:       1000,
		TermDuration:     TermDuration1Year * 1000,
	}
	ecoPolicy := k.createGroup(ctx, ecoConfig, ecoMembers)

	// Eco Committees
	k.createGroup(ctx, GroupConfig{
		Name:        "Ecosystem Operations Committee",
		Description: "Operational arm for Ecosystem",
		// 5% of the Ecosystem pillar (10/1000 of community pool).
		FundingWeight:        10,
		ParentPolicy:         ecoPolicy,
		PolicyType:           "percentage",
		StandardValue:        "0.5",
		StandardWindow:       WindowCommittee,
		StandardMinExecution: EcoOpsMinExecution,
		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgSpendFromCommons",
			// Treasury staking (treasury_staking.go): delegate treasury
			// SPARK to validators under the stake cap.
			"/sparkdream.commons.v1.MsgDelegateTreasury",
			"/sparkdream.commons.v1.MsgUndelegateTreasury",
			"/sparkdream.commons.v1.MsgRedelegateTreasury",
			// Sponsor an x/rep initiative from the treasury (SPARK paid to
			// the assignee on completion, docs/x-rep-spec.md "SPARK pay"),
			// and take an unassigned sponsorship back.
			"/sparkdream.rep.v1.MsgSponsorInitiative",
			"/sparkdream.rep.v1.MsgReclaimSponsorship",
			"/sparkdream.commons.v1.MsgScheduleRecurringSpend",
			"/sparkdream.commons.v1.MsgCancelRecurringSpend",
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			"/sparkdream.rep.v1.MsgApproveProjectBudget",
			"/sparkdream.rep.v1.MsgCancelProject",
			"/sparkdream.rep.v1.MsgCompleteProject",
			// Naming admins for a project whose creator is no longer an
			// active member (ProjectRecoveryMsg).
			"/sparkdream.rep.v1.MsgSetProjectAdmins",
			// Controller of x/service operators of the Ecosystem pillar (none
			// is registered under it yet): the two messages a controller
			// needs, as on the Technical Operations Committee above.
			"/sparkdream.service.v1.MsgResolveReport",
			"/sparkdream.service.v1.MsgResolveReportByJury",
			// x/artifact classes owned by the body (ArtifactIssuerMsgs,
			// docs/x-artifact-spec.md §7.14): create and run a class, issue
			// and revoke its tokens, inscribe an image. The body pays the
			// fees and deposits from its own policy address.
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
		},
		MaxSpendPerEpoch: math.NewInt(10000000000),
		UpdateCooldown:   int64(CommitteeUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       2,
		MaxMembers:       5,
		TermDuration:     TermDuration5Months,
	}, founderMembers)

	ecoGovPolicy := k.createGroup(ctx, GroupConfig{
		Name:                 "Ecosystem Governance Committee",
		Description:          "Membership management for Ecosystem",
		FundingWeight:        0,
		ParentPolicy:         ecoPolicy,
		PolicyType:           "percentage",
		StandardValue:        "0.5",
		StandardWindow:       WindowGovernance,
		StandardMinExecution: EcoMembershipMinExecution,
		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			// x/artifact classes owned by the body (ArtifactIssuerMsgs,
			// docs/x-artifact-spec.md §7.14): create and run a class, issue
			// and revoke its tokens, inscribe an image. The body pays the
			// fees and deposits from its own policy address.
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
		},
		MaxSpendPerEpoch: math.NewInt(0),
		UpdateCooldown:   int64(CommitteeUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       2,
		MaxMembers:       5,
		TermDuration:     TermDuration5Months,
	}, founderMembers)

	if err := k.SetElectoralDelegation(ctx, "Ecosystem Council", ecoGovPolicy); err != nil {
		panic(err)
	}

	// =========================================================================
	// STEP 3: CREATE THE COMMONS SUPERVISORY BOARD
	// =========================================================================

	supervisorMembers := []MemberRequest{
		{Address: techPolicy, Weight: "1", Metadata: "Tech Guardian"},
		{Address: ecoPolicy, Weight: "1", Metadata: "Eco Guardian"},
	}

	supervisorPolicy := k.createGroup(ctx, GroupConfig{
		Name:          "Commons Supervisory Board",
		Description:   "Oversees the Commons Governance Committee",
		FundingWeight: 0,
		ParentPolicy:  govAddr,

		PolicyType:           "threshold",
		StandardValue:        "2",
		StandardWindow:       WindowSupervisory,
		StandardMinExecution: SupervisoryMinExecution,

		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgDeleteGroup",
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			"/sparkdream.commons.v1.MsgVetoGroupProposals",
		},
		MaxSpendPerEpoch: math.NewInt(0),
		UpdateCooldown:   int64(SupervisoryUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       2,
		MaxMembers:       2,
		TermDuration:     TermDuration1Year * 1000,
	}, supervisorMembers)

	// =========================================================================
	// STEP 4: CREATE & WIRE COMMONS COMMITTEES
	// =========================================================================

	k.createGroup(ctx, GroupConfig{
		Name:        "Commons Operations Committee",
		Description: "Day-to-day spending for Commons",
		// 5% of the Commons pillar (25/1000 of community pool). Largest of
		// the three Ops budgets because Commons holds the biggest pillar
		// share and has the most operational mandates (categories, tag
		// budgets, federation moderation, name disputes, etc.).
		FundingWeight: 25,
		ParentPolicy:  commonsPolicy,

		PolicyType:           "percentage",
		StandardValue:        "0.5",
		StandardWindow:       WindowCommittee,
		StandardMinExecution: CommonsOpsMinExecution,

		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgSpendFromCommons",
			// Treasury staking (treasury_staking.go): delegate treasury
			// SPARK to validators under the stake cap.
			"/sparkdream.commons.v1.MsgDelegateTreasury",
			"/sparkdream.commons.v1.MsgUndelegateTreasury",
			"/sparkdream.commons.v1.MsgRedelegateTreasury",
			// Sponsor an x/rep initiative from the treasury (SPARK paid to
			// the assignee on completion, docs/x-rep-spec.md "SPARK pay"),
			// and take an unassigned sponsorship back.
			"/sparkdream.rep.v1.MsgSponsorInitiative",
			"/sparkdream.rep.v1.MsgReclaimSponsorship",
			"/sparkdream.commons.v1.MsgScheduleRecurringSpend",
			"/sparkdream.commons.v1.MsgCancelRecurringSpend",
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			"/sparkdream.commons.v1.MsgCreateCategory",
			"/sparkdream.commons.v1.MsgDeleteCategory",
			"/sparkdream.forum.v1.MsgUnhidePost",
			"/sparkdream.blog.v1.MsgUpdateOperationalParams",
			"/sparkdream.collect.v1.MsgUpdateOperationalParams",
			"/sparkdream.rep.v1.MsgCreateTagBudget",
			"/sparkdream.rep.v1.MsgToggleTagBudget",
			"/sparkdream.rep.v1.MsgWithdrawTagBudget",
			// Member-report and moderation-appeal resolutions zero members
			// and slash bonds; x/rep accepts them only from this committee's
			// policy address (or its council, or x/gov), never from a single
			// member.
			"/sparkdream.rep.v1.MsgResolveMemberReport",
			"/sparkdream.rep.v1.MsgResolveGovActionAppeal",
			// Interim payouts (MsgApproveInterim) and adjudication verdicts
			// (MsgCompleteInterim on an ADJUDICATION interim) are accepted
			// only from the same policy addresses.
			"/sparkdream.rep.v1.MsgApproveInterim",
			"/sparkdream.rep.v1.MsgCompleteInterim",
			// Project budget approval above large_project_budget_threshold,
			// cancellation of an approved project (closes its initiatives,
			// settles its stakes) and completion (mints the staker bonus)
			// are accepted only from the project council's or its
			// Operations Committee's policy (or x/gov).
			"/sparkdream.rep.v1.MsgApproveProjectBudget",
			"/sparkdream.rep.v1.MsgCancelProject",
			"/sparkdream.rep.v1.MsgCompleteProject",
			// Naming admins for a project whose creator is no longer an
			// active member (ProjectRecoveryMsg).
			"/sparkdream.rep.v1.MsgSetProjectAdmins",
			"/sparkdream.forum.v1.MsgUpdateOperationalParams",
			"/sparkdream.futarchy.v1.MsgUpdateOperationalParams",
			"/sparkdream.name.v1.MsgUpdateOperationalParams",
			"/sparkdream.rep.v1.MsgUpdateOperationalParams",
			"/sparkdream.season.v1.MsgUpdateOperationalParams",
			// x/session gates its operational params on this committee's
			// policy (or its council, or x/gov) exactly like the modules
			// above; the keeper gate alone does not let a committee
			// proposal carry the message.
			"/sparkdream.session.v1.MsgUpdateOperationalParams",
			// Season state machine and calendar. x/season accepts these
			// only from a committee/council policy address, never a single
			// member (x/season SEA-10), so the committee must be able to
			// execute them through a proposal.
			"/sparkdream.season.v1.MsgAbortSeasonTransition",
			"/sparkdream.season.v1.MsgSkipTransitionPhase",
			"/sparkdream.season.v1.MsgRetrySeasonTransition",
			"/sparkdream.season.v1.MsgExtendSeason",
			"/sparkdream.season.v1.MsgSetNextSeasonInfo",
			// Gamification definitions (quests, achievements, titles) and
			// display-name moderation resolutions: x/season accepts them
			// only from this committee's policy address (or its council,
			// or x/gov), never a single member (x/season SEA-23 decision).
			"/sparkdream.season.v1.MsgCreateQuest",
			"/sparkdream.season.v1.MsgUpdateQuest",
			"/sparkdream.season.v1.MsgDeactivateQuest",
			"/sparkdream.season.v1.MsgCreateAchievement",
			"/sparkdream.season.v1.MsgUpdateAchievement",
			"/sparkdream.season.v1.MsgDeleteAchievement",
			"/sparkdream.season.v1.MsgCreateTitle",
			"/sparkdream.season.v1.MsgUpdateTitle",
			"/sparkdream.season.v1.MsgDeleteTitle",
			"/sparkdream.season.v1.MsgResolveDisplayNameAppeal",
			"/sparkdream.season.v1.MsgResolveUnappealedModeration",
			"/sparkdream.federation.v1.MsgUpdateBridge",
			"/sparkdream.federation.v1.MsgUpdatePeerPolicy",
			"/sparkdream.federation.v1.MsgUpdatePeerInfo",
			"/sparkdream.federation.v1.MsgModerateContent",
			// FED-105: remove a falsely attested identity link
			// (keeper-gated to the committee policy).
			"/sparkdream.federation.v1.MsgRevokeIdentityLink",
			"/sparkdream.federation.v1.MsgUpdateOperationalParams",
			// Phase 5 federation→service migration: recovery / admin
			// messages owned by OpsComm. Slash + revoke went away (now
			// routed through x/service MsgReportOperator → MsgResolveReport),
			// and RegisterBridge moved to operator-signed in Phase 4.
			"/sparkdream.federation.v1.MsgResyncBridgeCount",
			"/sparkdream.federation.v1.MsgPruneOrphanBindings",
			// Peer ACTIVATION. MsgResumePeer is gated in the federation
			// keeper by IsCouncilOrCommitteePolicy, which accepts this
			// committee's policy address -- but the keeper check is only
			// half of it: a commons proposal also has to clear the
			// AllowedMessages gate in msg_server_proposals.go, and without
			// this entry the committee cannot execute the message it is
			// nominally authorized for.
			//
			// Leaving it out deadlocks activation entirely, because the
			// Commons Council (which also holds MsgResumePeer, for
			// escalation) needs 0.51 of its whole membership while a
			// committee needs one vote at n=1. That is not a theoretical
			// gap -- it blocked the devnet/testnet bring-up.
			// TestOpsCommitteeCanExecuteCommitteeGatedFederationMsgs pins it.
			"/sparkdream.federation.v1.MsgResumePeer",
			// Stranded-peer escape hatch (docs/x-federation-spec.md §6.2):
			// one committee proposal bundles MsgSuspendPeer and
			// MsgRemovePeer. The federation keeper accepts this policy for
			// removal (isCouncilPolicy) and any member for suspension, but
			// a proposal can carry neither without these entries (FED-203).
			"/sparkdream.federation.v1.MsgSuspendPeer",
			"/sparkdream.federation.v1.MsgRemovePeer",
			// Apply Phase 2 jury verdicts to escalated content
			// challenges. OpsComm-only per spec §6.25a; the proposal
			// dispatches via x/commons so the council vote is the
			// jury authorization signal.
			"/sparkdream.federation.v1.MsgResolveEscalatedChallenge",
			// Resolve service-side reports against bridge operators
			// (controllers are x/commons Group policy addresses).
			"/sparkdream.service.v1.MsgResolveReport",
			// Relay a tier-2 jury verdict. ACCEPT at the proposed slash and
			// REJECT may be relayed by a single member; REDUCE and dissolve
			// are gated in x/service on this committee's policy (or its
			// council, or x/gov) and need this entry to be executable at
			// all (SVC-201).
			"/sparkdream.service.v1.MsgResolveReportByJury",
			// Own a federation peer's author-curation list (PeerPolicy.
			// curation): the committee creates the x/collect collection and
			// adds members as editors, who curate it without a proposal per
			// author; the committee keeps item and collaborator edits for
			// disputes. x/collect gives a group policy address member
			// treatment for ownership (ownsAsMember).
			"/sparkdream.collect.v1.MsgCreateCollection",
			"/sparkdream.collect.v1.MsgUpdateCollection",
			"/sparkdream.collect.v1.MsgAddCollaborator",
			"/sparkdream.collect.v1.MsgRemoveCollaborator",
			"/sparkdream.collect.v1.MsgUpdateCollaboratorRole",
			"/sparkdream.collect.v1.MsgAddItem",
			"/sparkdream.collect.v1.MsgRemoveItem",
			// Deliver curation-challenge verdicts (x/collect gates the
			// message on IsCouncilOrCommitteePolicy).
			"/sparkdream.collect.v1.MsgResolveCurationChallenge",
			// x/artifact: badge issuance as a class owner or a minter of a
			// council class (docs/x-artifact-spec.md §7.14), plus the
			// operational params the artifact keeper authorizes via
			// IsCouncilAuthorized(commons, operations). x/artifact has no
			// moderation: nothing hides a class, a token or an edition.
			// The keeper check alone is not enough -- a committee proposal
			// must also clear this AllowedMessages gate.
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
			"/sparkdream.artifact.v1.MsgUpdateOperationalParams",
			// x/storage (docs/x-storage-spec.md): a body that holds these
			// can hire storage operators and scanners, void the completions
			// it is paid for, and lift its scanners' flags.
			"/sparkdream.storage.v1.MsgApproveOperator",
			"/sparkdream.storage.v1.MsgRemoveOperator",
			"/sparkdream.storage.v1.MsgApproveScanner",
			"/sparkdream.storage.v1.MsgRemoveScanner",
			"/sparkdream.storage.v1.MsgVoidCompletion",
			"/sparkdream.storage.v1.MsgUnflagRemoved",
			// Inscribe an image the body's classes name (§7.28).
			"/sparkdream.artifact.v1.MsgInscribe",
		},
		MaxSpendPerEpoch: math.NewInt(10000000000),
		UpdateCooldown:   int64(CommitteeUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       2,
		MaxMembers:       5,
		TermDuration:     TermDuration5Months,
	}, founderMembers)

	// No electoral delegation: the parent Commons Council elects this
	// committee (MsgUpdateGroupMembers / MsgRenewGroup from the council
	// policy). A committee that elected itself could let one member of a
	// two-member committee swap out the other.

	commonsGovPolicy := k.createGroup(ctx, GroupConfig{
		Name:          "Commons Governance Committee",
		Description:   "Membership management for Commons (HR)",
		FundingWeight: 0,
		ParentPolicy:  supervisorPolicy,

		PolicyType:           "percentage",
		StandardValue:        "0.5",
		StandardWindow:       WindowGovernance,
		StandardMinExecution: CommonsMembershipMinExecution,

		// The HR committee is also the council authority of the member key
		// migration (x/rep): it may force a migration for a member who lost
		// their key and cancel key or council migrations.
		StandardPermissions: []string{
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
			"/sparkdream.rep.v1.MsgForceMigration",
			"/sparkdream.rep.v1.MsgCancelMigration",
			// x/artifact classes owned by the body (ArtifactIssuerMsgs,
			// docs/x-artifact-spec.md §7.14): create and run a class, issue
			// and revoke its tokens, inscribe an image. The body pays the
			// fees and deposits from its own policy address.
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
		},
		MaxSpendPerEpoch: math.NewInt(0),
		UpdateCooldown:   int64(CommitteeUpdateCooldown.Seconds()),
		FutarchyEnabled:  false,
		MinMembers:       2,
		MaxMembers:       5,
		TermDuration:     TermDuration5Months,
	}, founderMembers)

	if err := k.SetElectoralDelegation(ctx, "Commons Council", commonsGovPolicy); err != nil {
		panic(err)
	}

	_ = supervisorPolicy
	logger.Info("Bootstrap Complete. Supervisory Structure Active.")
}

// SetElectoralDelegation wires up electoral delegations
func (k Keeper) SetElectoralDelegation(ctx context.Context, parentName string, childPolicy string) error {
	group, err := k.Groups.Get(ctx, parentName)
	if err != nil {
		return err
	}
	group.ElectoralPolicyAddress = childPolicy
	return k.Groups.Set(ctx, parentName, group)
}

// GroupConfig struct
type GroupConfig struct {
	Name          string
	Description   string
	FundingWeight uint64
	ParentPolicy  string
	PolicyType    string

	// Standard Policy
	StandardValue        string
	StandardWindow       time.Duration
	StandardMinExecution time.Duration
	StandardPermissions  []string

	// Veto Policy
	VetoValue        string
	VetoWindow       time.Duration
	VetoMinExecution time.Duration
	VetoPermissions  []string

	// Custom Constraints
	MaxSpendPerEpoch math.Int
	UpdateCooldown   int64
	FutarchyEnabled  bool
	MinMembers       uint64
	MaxMembers       uint64
	TermDuration     int64
}

// createGroup creates a council/committee, allocates its standard and (if
// configured) veto policy addresses, seeds members, decision policies, and
// per-policy permissions, and indexes the resulting Group entry by name.
// Returns the standard policy address so callers can wire it as a parent
// for downstream committees.
func (k Keeper) createGroup(ctx context.Context, cfg GroupConfig, members []MemberRequest) string {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// 1. Get next council ID
	councilID, err := k.CouncilSeq.Next(ctx)
	if err != nil {
		panic(fmt.Sprintf("Failed to get next council ID for %s: %v", cfg.Name, err))
	}

	// 2. Derive deterministic policy address
	policyAddr := DeriveCouncilAddress(councilID, "standard")
	mainPolicyAddr := policyAddr.String()

	// 3. Store members in native collection
	for _, m := range members {
		member := types.Member{
			Address:  m.Address,
			Weight:   m.Weight,
			Metadata: m.Metadata,
			AddedAt:  sdkCtx.BlockTime().Unix(),
		}
		if err := k.AddMember(ctx, cfg.Name, member); err != nil {
			panic(fmt.Sprintf("Failed to add member %s to %s: %v", m.Address, cfg.Name, err))
		}
	}

	// 4. Store decision policy
	stdPolicy := types.DecisionPolicy{
		PolicyType:         cfg.PolicyType,
		Threshold:          cfg.StandardValue,
		VotingPeriod:       int64(cfg.StandardWindow.Seconds()),
		MinExecutionPeriod: int64(cfg.StandardMinExecution.Seconds()),
	}
	if err := k.DecisionPolicies.Set(ctx, mainPolicyAddr, stdPolicy); err != nil {
		panic(err)
	}

	// 5. Initialize policy version
	if err := k.PolicyVersion.Set(ctx, mainPolicyAddr, 0); err != nil {
		panic(err)
	}

	// 6. Register Standard Permissions
	if len(cfg.StandardPermissions) > 0 {
		if err := k.PolicyPermissions.Set(ctx, mainPolicyAddr, types.PolicyPermissions{
			PolicyAddress:   mainPolicyAddr,
			AllowedMessages: cfg.StandardPermissions,
		}); err != nil {
			panic(err)
		}
	}

	// 7. Create Veto Policy if needed
	if len(cfg.VetoPermissions) > 0 {
		vetoPolicyAddr := DeriveCouncilAddress(councilID, "veto")
		vetoAddr := vetoPolicyAddr.String()

		vetoPolicy := types.DecisionPolicy{
			PolicyType:         cfg.PolicyType,
			Threshold:          cfg.VetoValue,
			VotingPeriod:       int64(cfg.VetoWindow.Seconds()),
			MinExecutionPeriod: int64(cfg.VetoMinExecution.Seconds()),
		}
		if err := k.DecisionPolicies.Set(ctx, vetoAddr, vetoPolicy); err != nil {
			panic(err)
		}

		if err := k.PolicyVersion.Set(ctx, vetoAddr, 0); err != nil {
			panic(err)
		}

		if err := k.PolicyPermissions.Set(ctx, vetoAddr, types.PolicyPermissions{
			PolicyAddress:   vetoAddr,
			AllowedMessages: cfg.VetoPermissions,
		}); err != nil {
			panic(err)
		}

		// Map this council's veto policy for sibling lookups
		if err := k.VetoPolicies.Set(ctx, cfg.Name, vetoAddr); err != nil {
			panic(err)
		}

		// Also index the veto policy -> council name
		if err := k.PolicyToName.Set(ctx, vetoAddr, cfg.Name); err != nil {
			panic(err)
		}
	}

	// 8. Funding
	if cfg.FundingWeight > 0 {
		if err := k.splitKeeper.SetShareByAddress(ctx, mainPolicyAddr, cfg.FundingWeight); err != nil {
			panic(fmt.Sprintf("Failed to register split share for %s: %v", cfg.Name, err))
		}
	}

	// 9. Store Group
	var vetoPolicyAddr string
	if len(cfg.VetoPermissions) > 0 {
		vetoPolicyAddr = DeriveCouncilAddress(councilID, "veto").String()
	}
	group := types.Group{
		Index:                 cfg.Name,
		GroupId:               councilID,
		PolicyAddress:         mainPolicyAddr,
		ParentPolicyAddress:   cfg.ParentPolicy,
		VetoPolicyAddress:     vetoPolicyAddr,
		FundingWeight:         cfg.FundingWeight,
		MaxSpendPerEpoch:      &cfg.MaxSpendPerEpoch,
		UpdateCooldown:        cfg.UpdateCooldown,
		FutarchyEnabled:       cfg.FutarchyEnabled,
		MinMembers:            cfg.MinMembers,
		MaxMembers:            cfg.MaxMembers,
		TermDuration:          cfg.TermDuration,
		CurrentTermExpiration: sdkCtx.BlockTime().Unix() + cfg.TermDuration,
		ActivationTime:        0,
	}

	if err := k.Groups.Set(ctx, cfg.Name, group); err != nil {
		panic(err)
	}

	// 10. Index: Policy Address -> Council Name and Parent -> Child
	if err := k.PolicyToName.Set(ctx, mainPolicyAddr, cfg.Name); err != nil {
		panic(err)
	}
	if cfg.ParentPolicy != "" {
		if err := k.GroupsByParent.Set(ctx, collections.Join(cfg.ParentPolicy, cfg.Name)); err != nil {
			panic(err)
		}
	}

	return mainPolicyAddr
}
