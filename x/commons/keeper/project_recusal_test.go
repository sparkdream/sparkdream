package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	zkcrypto "sparkdream/tools/crypto"
	"sparkdream/x/commons/keeper"
	"sparkdream/x/commons/types"
	reptypes "sparkdream/x/rep/types"
)

// mockProjectCreatorRep is the slice of x/rep the project-approval rules
// read. A project listed in creators exists; it is PROPOSED unless status
// says otherwise. calls, when set, counts the reads made through it.
type mockProjectCreatorRep struct {
	creators  map[uint64]string
	admins    map[uint64][]string
	status    map[uint64]reptypes.ProjectStatus
	canonical map[string]string
	zkKeys    map[string][]byte
	calls     *repCalls
}

type repCalls struct{ getProject, canonical int }

func (m mockProjectCreatorRep) CanActAs(_ context.Context, a, b string) bool { return a == b }
func (m mockProjectCreatorRep) Canonical(_ context.Context, a string) string {
	if m.calls != nil {
		m.calls.canonical++
	}
	if c, ok := m.canonical[a]; ok {
		return c
	}
	return a
}
func (m mockProjectCreatorRep) ActiveZkPublicKey(_ context.Context, addr string) []byte {
	return m.zkKeys[addr]
}
func (m mockProjectCreatorRep) GetProject(_ context.Context, id uint64) (reptypes.Project, error) {
	if m.calls != nil {
		m.calls.getProject++
	}
	creator, ok := m.creators[id]
	if !ok {
		return reptypes.Project{}, collections.ErrNotFound
	}
	return reptypes.Project{Id: id, Creator: creator, Admins: m.admins[id], Status: m.status[id]}, nil
}

// Item 4b & 4c: Project creator vote recusal on MsgApproveProjectBudget AND
// parent/child membership check (IsGroupOrRelatedMember).
func TestProjectCreatorRecusalAndGroupHierarchy(t *testing.T) {
	k, ctx, _ := setupCommonsKeeper(t)
	ms := keeper.NewMsgServerImpl(k)

	addrOf := func(seed string) string {
		s, err := sdk.Bech32ifyAddressBytes("cosmos", sdk.AccAddress([]byte(seed)))
		require.NoError(t, err)
		return s
	}
	councilPolicy := addrOf("rec-council-pol--")
	opsPolicy := addrOf("rec-ops-policy---")
	alice := addrOf("rec-alice--------")
	bob := addrOf("rec-bob----------")
	carol := addrOf("rec-carol--------")
	expiry := ctx.BlockTime().Unix() + 86400

	require.NoError(t, k.Groups.Set(ctx, "Tech Council", types.Group{
		PolicyAddress: councilPolicy, CurrentTermExpiration: expiry,
	}))
	require.NoError(t, k.PolicyToName.Set(ctx, councilPolicy, "Tech Council"))
	require.NoError(t, k.AddMember(ctx, "Tech Council", types.Member{Address: alice, Weight: "1"}))
	require.NoError(t, k.AddMember(ctx, "Tech Council", types.Member{Address: bob, Weight: "1"}))

	require.NoError(t, k.Groups.Set(ctx, "Tech Ops", types.Group{
		PolicyAddress: opsPolicy, ParentPolicyAddress: councilPolicy, CurrentTermExpiration: expiry,
	}))
	require.NoError(t, k.PolicyToName.Set(ctx, opsPolicy, "Tech Ops"))
	require.NoError(t, k.GroupsByParent.Set(ctx, collections.Join(councilPolicy, "Tech Ops")))
	require.NoError(t, k.AddMember(ctx, "Tech Ops", types.Member{Address: carol, Weight: "1"}))

	// Item 4c: IsGroupOrRelatedMember catches direct, parent, and child members.
	isRel, err := k.IsGroupOrRelatedMember(ctx, opsPolicy, alice)
	require.NoError(t, err)
	require.True(t, isRel, "parent council member must match child ops committee")
	isRel, err = k.IsGroupOrRelatedMember(ctx, councilPolicy, carol)
	require.NoError(t, err)
	require.True(t, isRel, "child ops member must match parent council")

	// Item 4b: Wire project creator = alice on project 42.
	k.SetRepKeeper(mockProjectCreatorRep{creators: map[uint64]string{42: alice}})
	require.NoError(t, k.PolicyPermissions.Set(ctx, councilPolicy, types.PolicyPermissions{
		PolicyAddress:   councilPolicy,
		AllowedMessages: []string{"/sparkdream.rep.v1.MsgApproveProjectBudget"},
	}))
	require.NoError(t, k.DecisionPolicies.Set(ctx, councilPolicy, types.DecisionPolicy{
		PolicyType: "percentage", Threshold: "0.5", VotingPeriod: 3600, MinExecutionPeriod: 600,
	}))

	budget := math.NewInt(1000)
	spark := math.NewInt(100)
	approveAny, err := codectypes.NewAnyWithValue(&reptypes.MsgApproveProjectBudget{
		Approver:       councilPolicy,
		ProjectId:      42,
		ApprovedBudget: &budget,
		ApprovedSpark:  &spark,
	})
	require.NoError(t, err)

	propResp, err := ms.SubmitProposal(ctx, &types.MsgSubmitProposal{
		Proposer:      alice,
		PolicyAddress: councilPolicy,
		Messages:      []*codectypes.Any{approveAny},
	})
	require.NoError(t, err)

	// Alice (project creator) votes YES: recused, so proposal stays SUBMITTED!
	_, err = ms.VoteProposal(ctx, &types.MsgVoteProposal{
		ProposalId: propResp.ProposalId, Voter: alice, Option: types.VoteOption_VOTE_OPTION_YES,
	})
	require.NoError(t, err)
	prop, err := k.Proposals.Get(ctx, propResp.ProposalId)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED, prop.Status,
		"project creator's YES vote must not pass their own MsgApproveProjectBudget proposal")

	// Bob (non-creator member) votes YES: now proposal passes!
	_, err = ms.VoteProposal(ctx, &types.MsgVoteProposal{
		ProposalId: propResp.ProposalId, Voter: bob, Option: types.VoteOption_VOTE_OPTION_YES,
	})
	require.NoError(t, err)
	prop, err = k.Proposals.Get(ctx, propResp.ProposalId)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, prop.Status)

	// 1-member genesis bootstrap exemption: Tech Ops has only carol seated;
	// approving a project carol created is not deadlocked during bootstrap.
	k.SetRepKeeper(mockProjectCreatorRep{creators: map[uint64]string{42: alice, 43: carol}})
	require.NoError(t, k.PolicyPermissions.Set(ctx, opsPolicy, types.PolicyPermissions{
		PolicyAddress:   opsPolicy,
		AllowedMessages: []string{"/sparkdream.rep.v1.MsgApproveProjectBudget"},
	}))
	require.NoError(t, k.DecisionPolicies.Set(ctx, opsPolicy, types.DecisionPolicy{
		PolicyType: "percentage", Threshold: "0.5", VotingPeriod: 3600, MinExecutionPeriod: 600,
	}))
	opsApproveAny, err := codectypes.NewAnyWithValue(&reptypes.MsgApproveProjectBudget{
		Approver:       opsPolicy,
		ProjectId:      43,
		ApprovedBudget: &budget,
		ApprovedSpark:  &spark,
	})
	require.NoError(t, err)
	opsProp, err := ms.SubmitProposal(ctx, &types.MsgSubmitProposal{
		Proposer:      carol,
		PolicyAddress: opsPolicy,
		Messages:      []*codectypes.Any{opsApproveAny},
	})
	require.NoError(t, err)
	_, err = ms.VoteProposal(ctx, &types.MsgVoteProposal{
		ProposalId: opsProp.ProposalId, Voter: carol, Option: types.VoteOption_VOTE_OPTION_YES,
	})
	require.NoError(t, err)
	opsPropGot, err := k.Proposals.Get(ctx, opsProp.ProposalId)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, opsPropGot.Status,
		"1-member unstarted bootstrap committee should not deadlock on its founder's project")
}

// Finding 1: Secret ballots must exclude recused project creators from both the
// voter Merkle tree snapshot and BallotMemberCount so the creator cannot cast an
// anonymous vote on their own MsgApproveProjectBudget proposal.
func TestSecretBallotExcludesRecusedProjectCreator(t *testing.T) {
	k, ctx, _ := setupCommonsKeeper(t)
	ms := keeper.NewMsgServerImpl(k)

	addrOf := func(seed string) string {
		s, err := sdk.Bech32ifyAddressBytes("cosmos", sdk.AccAddress([]byte(seed)))
		require.NoError(t, err)
		return s
	}
	policy := addrOf("sb-rec-council---")
	expiry := ctx.BlockTime().Unix() + 86400

	require.NoError(t, k.Groups.Set(ctx, "SecretCouncil", types.Group{
		Index:                 "SecretCouncil",
		PolicyAddress:         policy,
		CurrentTermExpiration: expiry,
		BallotMode:            types.BallotMode_BALLOT_MODE_SECRET,
	}))
	require.NoError(t, k.PolicyToName.Set(ctx, policy, "SecretCouncil"))
	require.NoError(t, k.PolicyPermissions.Set(ctx, policy, types.PolicyPermissions{
		PolicyAddress:   policy,
		AllowedMessages: []string{"/sparkdream.rep.v1.MsgApproveProjectBudget"},
	}))
	require.NoError(t, k.DecisionPolicies.Set(ctx, policy, types.DecisionPolicy{
		PolicyType: "percentage", Threshold: "0.5", VotingPeriod: 3600, MinExecutionPeriod: 600,
	}))

	// MinSecretBallotVoters+1 equal-weight members, each with a distinct ZK key:
	// excluding the recused creator leaves exactly MinSecretBallotVoters eligible.
	minVoters := int(keeper.MinSecretBallotVoters)
	totalMembers := minVoters + 1
	members := make([]string, totalMembers)
	zkKeys := make(map[string][]byte, totalMembers)
	for i := 0; i < totalMembers; i++ {
		addr := addrOf("sb-rec-member-" + string(rune('a'+i)) + "--")
		members[i] = addr
		pk := make([]byte, 32)
		pk[31] = byte(i + 1)
		zkKeys[addr] = pk
		require.NoError(t, k.AddMember(ctx, "SecretCouncil", types.Member{Address: addr, Weight: "1"}))
	}

	creator := members[0]
	creatorLeaf := zkcrypto.ComputeLeaf(zkKeys[creator], 0)
	k.SetRepKeeper(mockProjectCreatorRep{
		creators: map[uint64]string{99: creator},
		zkKeys:   zkKeys,
	})

	budget := math.NewInt(1000)
	spark := math.NewInt(100)
	approveAny, err := codectypes.NewAnyWithValue(&reptypes.MsgApproveProjectBudget{
		Approver:       policy,
		ProjectId:      99,
		ApprovedBudget: &budget,
		ApprovedSpark:  &spark,
	})
	require.NoError(t, err)

	propResp, err := ms.SubmitProposal(ctx, &types.MsgSubmitProposal{
		Proposer:      members[1],
		PolicyAddress: policy,
		Messages:      []*codectypes.Any{approveAny},
		SecretBallot:  true,
	})
	require.NoError(t, err)

	prop, err := k.Proposals.Get(ctx, propResp.ProposalId)
	require.NoError(t, err)
	require.True(t, prop.SecretBallot)
	require.Equal(t, keeper.MinSecretBallotVoters, prop.BallotMemberCount,
		"recused project creator must be excluded from BallotMemberCount")

	tree, err := k.ProposalVoterTrees.Get(ctx, propResp.ProposalId)
	require.NoError(t, err)
	require.Len(t, tree.Leaves, minVoters, "recused project creator must be excluded from voter tree")
	for _, leaf := range tree.Leaves {
		require.NotEqual(t, creatorLeaf, leaf.Hash,
			"project creator's ZK leaf must not appear in secret ballot Merkle tree")
	}

	// Removing one non-creator leaves MinSecretBallotVoters total (MinSecretBallotVoters-1
	// eligible after recusal): secret ballot submission must be rejected.
	require.NoError(t, k.RemoveMember(ctx, "SecretCouncil", members[totalMembers-1]))
	_, err = ms.SubmitProposal(ctx, &types.MsgSubmitProposal{
		Proposer:      members[1],
		PolicyAddress: policy,
		Messages:      []*codectypes.Any{approveAny},
		SecretBallot:  true,
	})
	require.ErrorIs(t, err, types.ErrSecretBallotUnavailable)
}
