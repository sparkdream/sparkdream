package keeper_test

import (
	"slices"
	"testing"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/commons/keeper"
	"sparkdream/x/commons/types"
)

// The v2 -> v3 migration gives the Commons Council and its Operations
// Committee the x/storage council messages, keeps what they held, skips a
// body that does not exist, and adds nothing twice.
func TestMigrateV2ToV3GrantsStorageMessages(t *testing.T) {
	f := initFixture(t)
	const council, committee, other = "council-policy", "committee-policy", "other-policy"
	require.NoError(t, f.keeper.Groups.Set(f.ctx, "Commons Council", types.Group{PolicyAddress: council}))
	require.NoError(t, f.keeper.Groups.Set(f.ctx, "Technical Council", types.Group{PolicyAddress: other}))
	require.NoError(t, f.keeper.PolicyPermissions.Set(f.ctx, council, types.PolicyPermissions{
		PolicyAddress:   council,
		AllowedMessages: []string{"/sparkdream.commons.v1.MsgSpendFromCommons", "/sparkdream.storage.v1.MsgVoidCompletion"},
	}))
	require.NoError(t, f.keeper.PolicyPermissions.Set(f.ctx, other, types.PolicyPermissions{
		PolicyAddress: other, AllowedMessages: []string{"/sparkdream.commons.v1.MsgRenewGroup"},
	}))

	// No Operations Committee yet: the migration must not fail.
	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	perms, err := f.keeper.PolicyPermissions.Get(f.ctx, council)
	require.NoError(t, err)
	require.Len(t, perms.AllowedMessages, 7) // the one it had, plus the six storage messages once each
	require.Equal(t, "/sparkdream.commons.v1.MsgSpendFromCommons", perms.AllowedMessages[0])
	for _, m := range []string{"MsgApproveOperator", "MsgRemoveOperator", "MsgApproveScanner", "MsgRemoveScanner", "MsgVoidCompletion", "MsgUnflagRemoved"} {
		require.Contains(t, perms.AllowedMessages, "/sparkdream.storage.v1."+m)
	}
	require.NotContains(t, perms.AllowedMessages, "/sparkdream.storage.v1.MsgUpdateOperationalParams")

	// Another council is not given them. (The Technical Council gets its
	// board seat messages, see TestMigrateV2ToV3GrantsBoardSeatMessages.)
	otherPerms, err := f.keeper.PolicyPermissions.Get(f.ctx, other)
	require.NoError(t, err)
	for _, m := range otherPerms.AllowedMessages {
		require.NotContains(t, m, "/sparkdream.storage.v1.")
	}

	// The committee, with no allowlist record yet, gets one; prices included.
	require.NoError(t, f.keeper.Groups.Set(f.ctx, "Commons Operations Committee", types.Group{PolicyAddress: committee}))
	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	cperms, err := f.keeper.PolicyPermissions.Get(f.ctx, committee)
	require.NoError(t, err)
	require.Len(t, cperms.AllowedMessages, 7)
	require.Contains(t, cperms.AllowedMessages, "/sparkdream.storage.v1.MsgUpdateOperationalParams")

	// Running it again changes nothing.
	perms2, err := f.keeper.PolicyPermissions.Get(f.ctx, council)
	require.NoError(t, err)
	require.Equal(t, perms, perms2)
}

// The same migration gives the Technical and Ecosystem Councils, on their
// standard and veto policies, the messages a council needs to propose and
// vote as a member of the Commons Supervisory Board. Without them the board
// could never reach its threshold of two.
func TestMigrateV2ToV3GrantsBoardSeatMessages(t *testing.T) {
	f := initFixture(t)
	policies := map[string][2]string{
		"Technical Council": {"tech-policy", "tech-veto"},
		"Ecosystem Council": {"eco-policy", "eco-veto"},
		"Commons Council":   {"commons-policy", "commons-veto"},
	}
	for name, p := range policies {
		require.NoError(t, f.keeper.Groups.Set(f.ctx, name, types.Group{PolicyAddress: p[0], VetoPolicyAddress: p[1]}))
		require.NoError(t, f.keeper.PolicyPermissions.Set(f.ctx, p[0], types.PolicyPermissions{
			PolicyAddress: p[0], AllowedMessages: []string{"/sparkdream.commons.v1.MsgRenewGroup"},
		}))
		require.NoError(t, f.keeper.PolicyPermissions.Set(f.ctx, p[1], types.PolicyPermissions{
			PolicyAddress: p[1], AllowedMessages: []string{"/sparkdream.commons.v1.MsgVetoGroupProposals"},
		}))
	}

	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx)) // twice: nothing is added twice

	for _, name := range []string{"Technical Council", "Ecosystem Council"} {
		for _, policy := range policies[name] {
			perms, err := f.keeper.PolicyPermissions.Get(f.ctx, policy)
			require.NoError(t, err)
			require.Len(t, perms.AllowedMessages, 3, policy)
			require.Contains(t, perms.AllowedMessages, "/sparkdream.commons.v1.MsgSubmitProposal")
			require.Contains(t, perms.AllowedMessages, "/sparkdream.commons.v1.MsgVoteProposal")
		}
	}
	// The Commons Council holds no board seat: its veto policy is untouched.
	perms, err := f.keeper.PolicyPermissions.Get(f.ctx, "commons-veto")
	require.NoError(t, err)
	require.Equal(t, []string{"/sparkdream.commons.v1.MsgVetoGroupProposals"}, perms.AllowedMessages)
}

// The v4 -> v5 migration gives the Technical and Ecosystem Operations
// Committees the two x/service controller messages and their councils the
// jury one, and the Technical committee the operator side of x/storage. It
// keeps what each held, adds nothing twice (a network may have granted them
// by proposal first), takes the storage price message off the Commons
// Operations Committee, gives every body with a treasury the x/rep
// sponsorship messages, touches no other body, and does not fail on a chain
// without them.
func TestMigrateV4ToV5GrantsControllerMessages(t *testing.T) {
	f := initFixture(t)
	const resolve = "/sparkdream.service.v1.MsgResolveReport"
	const byJury = "/sparkdream.service.v1.MsgResolveReportByJury"
	const held = "/sparkdream.commons.v1.MsgSpendFromCommons"
	storageOps := []string{
		"/sparkdream.storage.v1.MsgApproveOperator",
		"/sparkdream.storage.v1.MsgRemoveOperator",
		"/sparkdream.storage.v1.MsgVoidCompletion",
		"/sparkdream.storage.v1.MsgUpdateOperationalParams",
	}
	const scannerSide = "/sparkdream.storage.v1.MsgUnflagRemoved"

	// None of the bodies yet.
	require.NoError(t, f.keeper.MigrateV4ToV5(f.ctx))

	const techOps, ecoOps, techCouncil, ecoCouncil, techGov, commonsOps = "Technical Operations Committee",
		"Ecosystem Operations Committee", "Technical Council", "Ecosystem Council",
		"Technical Governance Committee", "Commons Operations Committee"
	policy := func(name string) string { return "policy of " + name }
	set := func(name string, msgs ...string) {
		require.NoError(t, f.keeper.Groups.Set(f.ctx, name, types.Group{PolicyAddress: policy(name)}))
		require.NoError(t, f.keeper.PolicyPermissions.Set(f.ctx, policy(name),
			types.PolicyPermissions{PolicyAddress: policy(name), AllowedMessages: msgs}))
	}
	// The Technical committee was granted the first message by proposal already.
	set(techOps, held, resolve)
	set(ecoOps, held)
	set(techCouncil, held)
	set(ecoCouncil, held)
	set(techGov, held)
	set(commonsOps, held, resolve, scannerSide, keeper.StoragePriceMsg, byJury)

	// Every body with a treasury also gets the x/rep sponsorship messages,
	// after its controller grants; the governance committee has no funds
	// and gets nothing.
	sponsor := keeper.SponsorshipMsgs
	want := map[string][]string{
		techOps: append(append([]string{held, resolve, byJury}, storageOps...), sponsor...),
		ecoOps:  append([]string{held, resolve, byJury}, sponsor...),
		// A council also gets the project approval message its Operations
		// Committee always held.
		techCouncil: append(append([]string{held, byJury}, sponsor...), keeper.ProjectApprovalMsg),
		ecoCouncil:  append(append([]string{held, byJury}, sponsor...), keeper.ProjectApprovalMsg),
		techGov:     {held},
		commonsOps:  append([]string{held, resolve, scannerSide, byJury}, sponsor...),
	}
	for round := 0; round < 2; round++ { // running it again changes nothing
		require.NoError(t, f.keeper.MigrateV4ToV5(f.ctx))
		for name, msgs := range want {
			perms, err := f.keeper.PolicyPermissions.Get(f.ctx, policy(name))
			require.NoError(t, err)
			require.Equal(t, msgs, perms.AllowedMessages, name)
		}
	}
}

// The v6 migration gives the councils and their Operations Committees the
// project management messages, adding only what a body does not hold.
func TestMigrateV5ToV6GrantsProjectManagement(t *testing.T) {
	f := initFixture(t)
	const held = "/sparkdream.commons.v1.MsgSpendFromCommons"
	const cancel, complete = "/sparkdream.rep.v1.MsgCancelProject", "/sparkdream.rep.v1.MsgCompleteProject"
	require.Equal(t, []string{cancel, complete, keeper.ProjectRecoveryMsg}, keeper.ProjectManagementMsgs)
	require.NoError(t, f.keeper.MigrateV5ToV6(f.ctx)) // none of the bodies yet

	policy := func(name string) string { return "policy of " + name }
	set := func(name string, msgs ...string) {
		require.NoError(t, f.keeper.Groups.Set(f.ctx, name, types.Group{PolicyAddress: policy(name)}))
		require.NoError(t, f.keeper.PolicyPermissions.Set(f.ctx, policy(name),
			types.PolicyPermissions{PolicyAddress: policy(name), AllowedMessages: msgs}))
	}
	// A committee as a running network holds it, one that was granted the
	// new message by proposal already, and a council with none of them.
	set("Commons Operations Committee", held, cancel, complete)
	set("Technical Operations Committee", keeper.ProjectRecoveryMsg, held, cancel, complete)
	set("Technical Council", held)
	set("Technical Governance Committee", held)

	want := map[string][]string{
		"Commons Operations Committee":   {held, cancel, complete, keeper.ProjectRecoveryMsg},
		"Technical Operations Committee": {keeper.ProjectRecoveryMsg, held, cancel, complete},
		"Technical Council":              {held, cancel, complete, keeper.ProjectRecoveryMsg},
		"Technical Governance Committee": {held},
	}
	for round := 0; round < 2; round++ { // running it again changes nothing
		require.NoError(t, f.keeper.MigrateV5ToV6(f.ctx))
		for name, msgs := range want {
			perms, err := f.keeper.PolicyPermissions.Get(f.ctx, policy(name))
			require.NoError(t, err)
			require.Equal(t, msgs, perms.AllowedMessages, name)
		}
	}
}

// The v6 migration takes away the two entries their holders cannot use, and
// the bootstrap no longer seeds them. The same message on another body stays.
func TestMigrateV5ToV6RevokesUnusableGrants(t *testing.T) {
	f := initFixture(t)
	const held = "/sparkdream.commons.v1.MsgSpendFromCommons"
	const vote, config = "/sparkdream.commons.v1.MsgVoteProposal", "/sparkdream.commons.v1.MsgUpdateGroupConfig"
	require.Equal(t, []keeper.UnusableGrant{
		{Group: "Technical Operations Committee", Msg: vote},
		{Group: "Ecosystem Operations Committee", Msg: config},
	}, keeper.UnusableGrants)
	for _, grant := range keeper.UnusableGrants {
		require.NotContains(t, bootstrapMsgs(t, grant.Group), grant.Msg, grant.Group)
	}
	// The councils keep both: a council is the parent of its committees and
	// votes its Supervisory Board seat.
	require.Contains(t, bootstrapMsgs(t, "Technical Council"), vote)
	require.Contains(t, bootstrapMsgs(t, "Technical Council"), config)

	policy := func(name string) string { return "policy of " + name }
	set := func(name string, msgs ...string) {
		require.NoError(t, f.keeper.Groups.Set(f.ctx, name, types.Group{PolicyAddress: policy(name)}))
		require.NoError(t, f.keeper.PolicyPermissions.Set(f.ctx, policy(name),
			types.PolicyPermissions{PolicyAddress: policy(name), AllowedMessages: msgs}))
	}
	set("Technical Operations Committee", vote, held, config)
	set("Ecosystem Operations Committee", vote, held, config)
	set("Technical Governance Committee", vote, config)

	for round := 0; round < 2; round++ {
		require.NoError(t, f.keeper.MigrateV5ToV6(f.ctx))
		for name, kept := range map[string][]string{
			"Technical Operations Committee": {held, config},
			"Ecosystem Operations Committee": {vote, held},
			"Technical Governance Committee": {vote, config},
		} {
			perms, err := f.keeper.PolicyPermissions.Get(f.ctx, policy(name))
			require.NoError(t, err)
			got := slices.DeleteFunc(slices.Clone(perms.AllowedMessages), func(m string) bool {
				return slices.Contains(keeper.ProjectManagementMsgs, m)
			})
			require.Equal(t, kept, got, name)
		}
	}
}

// Every project management body holds the whole set in the genesis
// bootstrap, so a new chain and an upgraded one agree.
func TestProjectManagementBodiesHoldTheirMessages(t *testing.T) {
	for _, name := range keeper.ProjectManagementBodies {
		msgs := bootstrapMsgs(t, name)
		require.Contains(t, msgs, keeper.ProjectApprovalMsg, name)
		for _, m := range keeper.ProjectManagementMsgs {
			require.Contains(t, msgs, m, name)
		}
	}
}

// IsGroupPolicyOrParent accepts governance, the group's own standard policy
// and its parent's, and nothing else: not a member, not a sibling, not the
// parent's parent.
func TestIsGroupPolicyOrParent(t *testing.T) {
	f := initFixture(t)
	addr := func(seed string) string {
		s, err := f.addressCodec.BytesToString([]byte(seed + "____________________")[:20])
		require.NoError(t, err)
		return s
	}
	gov, err := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	require.NoError(t, err)
	council, committee, sibling, grand, member := addr("council"), addr("committee"), addr("sibling"), addr("grand"), addr("member")
	for name, g := range map[string]types.Group{
		"phoenix council":   {PolicyAddress: council, ParentPolicyAddress: grand},
		"phoenix committee": {PolicyAddress: committee, ParentPolicyAddress: council},
		"aurora committee":  {PolicyAddress: sibling, ParentPolicyAddress: council},
	} {
		require.NoError(t, f.keeper.Groups.Set(f.ctx, name, g))
		require.NoError(t, f.keeper.PolicyToName.Set(f.ctx, g.PolicyAddress, name))
	}

	for signer, want := range map[string]bool{
		gov: true, committee: true, council: true,
		sibling: false, grand: false, member: false, "not an address": false,
	} {
		require.Equal(t, want, f.keeper.IsGroupPolicyOrParent(f.ctx, committee, signer), signer)
	}
	// An address that is no group policy has no controller's decision to make.
	require.False(t, f.keeper.IsGroupPolicyOrParent(f.ctx, member, member))
	require.True(t, f.keeper.IsGroupPolicyOrParent(f.ctx, member, gov))
}

// taggingFutarchyKeeper records the target policy the migration writes on
// each market; market 9 is missing from x/futarchy.
type taggingFutarchyKeeper struct {
	mockFutarchyKeeper
	tagged map[uint64]string
}

func (m taggingFutarchyKeeper) SetMarketTargetGroupPolicy(_ sdk.Context, marketID uint64, policyAddr string) error {
	if marketID == 9 {
		return collections.ErrNotFound
	}
	m.tagged[marketID] = policyAddr
	return nil
}

// The v4 -> v5 migration tags the Confidence Vote markets that are open at
// the upgrade with their council's policy address, so x/futarchy refuses a
// council member's trade on them as it does on a market opened afterwards. A
// link to a group or a market that is gone is skipped.
func TestMigrateV4ToV5TagsOpenConfidenceMarkets(t *testing.T) {
	fk := taggingFutarchyKeeper{tagged: map[uint64]string{}}
	k, ctx, _, _ := setupCommonsKeeperWithFutarchy(t, fk)
	require.NoError(t, k.Groups.Set(ctx, "Technical Council", types.Group{PolicyAddress: "technical-policy"}))
	require.NoError(t, k.Groups.Set(ctx, "Ecosystem Council", types.Group{PolicyAddress: "ecosystem-policy"}))
	require.NoError(t, k.MarketToGroup.Set(ctx, 3, "Technical Council"))
	require.NoError(t, k.MarketToGroup.Set(ctx, 4, "Ecosystem Council"))
	require.NoError(t, k.MarketToGroup.Set(ctx, 5, "Deleted Council"))
	require.NoError(t, k.MarketToGroup.Set(ctx, 9, "Technical Council"))

	require.NoError(t, k.MigrateV4ToV5(ctx))
	require.Equal(t, map[uint64]string{3: "technical-policy", 4: "ecosystem-policy"}, fk.tagged)
}

// The v5 -> v6 migration takes a message the chain no longer has out of every
// stored proposal. The proposal record stays; one that was still open is
// closed FAILED, since the rest of it must not run alone.
func TestMigrateV5ToV6RemovesRetiredMessages(t *testing.T) {
	useCosmosPrefix(t)
	k, ctx, _ := setupCommonsKeeper(t)
	policy, alice, bob := setupTwoMemberCommittee(t, k, ctx)

	// What a pre-upgrade chain holds: proposals carrying the x/name
	// display-name message this release removed.
	const retiredURL = "/sparkdream.name.v1.MsgSetDisplayName"
	retire := func(p types.Proposal, status types.ProposalStatus, only bool) types.Proposal {
		gone := &codectypes.Any{TypeUrl: retiredURL, Value: []byte{0x0a, 0x01, 0x41}}
		if only {
			p.Messages = []*codectypes.Any{gone}
		} else {
			p.Messages = append(p.Messages, gone)
		}
		p.Status = status
		require.NoError(t, k.Proposals.Set(ctx, p.Id, p))
		return p
	}
	change := func() sdk.Msg {
		return &types.MsgUpdateGroupMembers{
			Authority: policy, GroupPolicyAddress: policy,
			MembersToAdd: []string{addr("zenith")}, WeightsToAdd: []string{"1"}, MembersToRemove: []string{bob},
		}
	}
	spend := func() sdk.Msg {
		return &types.MsgSpendFromCommons{Authority: policy, Recipient: addr("zenith"), Amount: sdk.NewCoins(sdk.NewInt64Coin("uspark", 1))}
	}

	untouched := submitAndVote(t, k, ctx, policy, alice, change())
	voting := submitAndVote(t, k, ctx, policy, alice, change())
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED, voting.Status)
	voting = retire(voting, voting.Status, false)
	accepted := submitAndVote(t, k, ctx, policy, alice, spend())
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, accepted.Status)
	accepted = retire(accepted, accepted.Status, false)
	executed := submitAndVote(t, k, ctx, policy, alice, spend())
	executed = retire(executed, types.ProposalStatus_PROPOSAL_STATUS_EXECUTED, true)

	require.NoError(t, k.MigrateV5ToV6(ctx))

	reg := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(reg)
	cdc := codec.NewProtoCodec(reg)
	get := func(id uint64) types.Proposal {
		p, err := k.Proposals.Get(ctx, id)
		require.NoError(t, err)
		for _, m := range p.Messages {
			require.NotEqual(t, retiredURL, m.TypeUrl)
		}
		_, err = cdc.MarshalJSON(&p)
		require.NoError(t, err, "the record marshals to JSON again")
		return p
	}

	gotVoting := get(voting.Id)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_FAILED, gotVoting.Status)
	require.Contains(t, gotVoting.FailedReason, "removed from the chain")
	require.Len(t, gotVoting.Messages, 1, "the message that still exists stays on the record")
	require.NotNil(t, gotVoting.Result, "leaving SUBMITTED keeps the count as it stood")

	gotAccepted := get(accepted.Id)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_FAILED, gotAccepted.Status)
	require.Equal(t, accepted.Result, gotAccepted.Result, "the result frozen at acceptance is kept")

	gotExecuted := get(executed.Id)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_EXECUTED, gotExecuted.Status, "a closed proposal keeps its status")
	require.Empty(t, gotExecuted.FailedReason)
	require.Empty(t, gotExecuted.Messages)

	require.Equal(t, untouched, get(untouched.Id))

	// The proposals the migration closed are off the queue and cannot run.
	var queued []uint64
	require.NoError(t, k.ProposalQueue.Walk(ctx, nil, func(key collections.Pair[int64, uint64]) (bool, error) {
		queued = append(queued, key.K2())
		return false, nil
	}))
	require.Contains(t, queued, untouched.Id)
	require.NotContains(t, queued, voting.Id)
	require.NotContains(t, queued, accepted.Id)
	_, err := keeper.NewMsgServerImpl(k).ExecuteProposal(ctx, &types.MsgExecuteProposal{Executor: alice, ProposalId: accepted.Id})
	require.Error(t, err)

	require.NoError(t, k.MigrateV5ToV6(ctx), "running it again changes nothing")
	require.Equal(t, gotVoting, get(voting.Id))
}

// A message that wraps a removed one goes with it; a wrapper of a message
// that still exists stays.
func TestMigrateV5ToV6RemovesWrappersOfRetiredMessages(t *testing.T) {
	useCosmosPrefix(t)
	k, ctx, _ := setupCommonsKeeper(t)
	policy, alice, _ := setupTwoMemberCommittee(t, k, ctx)
	spend := &types.MsgSpendFromCommons{Authority: policy, Recipient: addr("zenith"), Amount: sdk.NewCoins(sdk.NewInt64Coin("uspark", 1))}

	wrap := func(inner *codectypes.Any) *codectypes.Any {
		a, err := codectypes.NewAnyWithValue(&types.MsgSubmitProposal{Proposer: policy, PolicyAddress: policy, Messages: []*codectypes.Any{inner}})
		require.NoError(t, err)
		return a
	}
	live, err := codectypes.NewAnyWithValue(spend)
	require.NoError(t, err)

	p := submitAndVote(t, k, ctx, policy, alice, spend)
	p.Status = types.ProposalStatus_PROPOSAL_STATUS_EXECUTED
	p.Messages = []*codectypes.Any{
		wrap(&codectypes.Any{TypeUrl: "/sparkdream.name.v1.MsgSetDisplayName", Value: []byte{0x0a, 0x01, 0x41}}),
		wrap(live),
	}
	require.NoError(t, k.Proposals.Set(ctx, p.Id, p))

	require.NoError(t, k.MigrateV5ToV6(ctx))

	got, err := k.Proposals.Get(ctx, p.Id)
	require.NoError(t, err)
	require.Len(t, got.Messages, 1)
	require.Equal(t, wrap(live).TypeUrl, got.Messages[0].TypeUrl)
	require.Equal(t, wrap(live).Value, got.Messages[0].Value)
}

// The v7 migration takes the two retired x/artifact moderation messages out
// of every stored allowlist and leaves everything else.
func TestMigrateV6ToV7RemovesArtifactModerationMsgs(t *testing.T) {
	f := initFixture(t)
	const held = "/sparkdream.artifact.v1.MsgUpdateOperationalParams"
	require.Equal(t, []string{"/sparkdream.artifact.v1.MsgHideContent", "/sparkdream.artifact.v1.MsgUnhideContent"},
		keeper.RetiredArtifactModerationMsgs)
	set := func(policy string, msgs ...string) {
		require.NoError(t, f.keeper.PolicyPermissions.Set(f.ctx, policy,
			types.PolicyPermissions{PolicyAddress: policy, AllowedMessages: msgs}))
	}
	set("ops policy", "/sparkdream.artifact.v1.MsgMint", keeper.RetiredArtifactModerationMsgs[0], held, keeper.RetiredArtifactModerationMsgs[1])
	set("another policy", keeper.RetiredArtifactModerationMsgs[1])
	set("untouched policy", held)

	for round := 0; round < 2; round++ {
		require.NoError(t, f.keeper.MigrateV6ToV7(f.ctx))
		for policy, want := range map[string][]string{
			"ops policy":       {"/sparkdream.artifact.v1.MsgMint", held},
			"another policy":   {},
			"untouched policy": {held},
		} {
			perms, err := f.keeper.PolicyPermissions.Get(f.ctx, policy)
			require.NoError(t, err)
			require.ElementsMatch(t, want, perms.AllowedMessages, policy)
		}
	}
}

// The v7 migration gives every council and standing committee the messages
// to own an x/artifact class and inscribe an image, keeps what a body
// already holds without doubling it, and leaves every other body alone.
func TestMigrateV6ToV7GrantsArtifactIssuerMsgs(t *testing.T) {
	f := initFixture(t)
	const held = "/sparkdream.commons.v1.MsgUpdateGroupMembers"
	const mint, inscribe = "/sparkdream.artifact.v1.MsgMint", "/sparkdream.artifact.v1.MsgInscribe"
	require.Contains(t, keeper.ArtifactIssuerMsgs, mint)
	require.Contains(t, keeper.ArtifactIssuerMsgs, inscribe)
	require.NoError(t, f.keeper.MigrateV6ToV7(f.ctx)) // none of the bodies yet

	policy := func(name string) string { return "policy of " + name }
	set := func(name string, msgs ...string) {
		require.NoError(t, f.keeper.Groups.Set(f.ctx, name, types.Group{PolicyAddress: policy(name)}))
		require.NoError(t, f.keeper.PolicyPermissions.Set(f.ctx, policy(name),
			types.PolicyPermissions{PolicyAddress: policy(name), AllowedMessages: msgs}))
	}
	// A body that held part of the set (and a retired hide message), one
	// that held none, and two bodies the grant is not for.
	set("Commons Operations Committee", held, mint, keeper.RetiredArtifactModerationMsgs[0])
	set("Technical Governance Committee", held)
	set("Commons Supervisory Board", held)
	set("Aurora Working Group", held)

	rest := slices.DeleteFunc(slices.Clone(keeper.ArtifactIssuerMsgs), func(m string) bool { return m == mint })
	want := map[string][]string{
		"Commons Operations Committee":   append([]string{held, mint}, rest...),
		"Technical Governance Committee": append([]string{held}, keeper.ArtifactIssuerMsgs...),
		"Commons Supervisory Board":      {held},
		"Aurora Working Group":           {held},
	}
	for round := 0; round < 2; round++ { // running it again changes nothing
		require.NoError(t, f.keeper.MigrateV6ToV7(f.ctx))
		for name, msgs := range want {
			perms, err := f.keeper.PolicyPermissions.Get(f.ctx, policy(name))
			require.NoError(t, err)
			require.Equal(t, msgs, perms.AllowedMessages, name)
		}
	}
}
