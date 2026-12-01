package keeper_test

import (
	"testing"

	"sparkdream/x/commons/keeper"
	"sparkdream/x/commons/types"
	reptypes "sparkdream/x/rep/types"

	"cosmossdk.io/math"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The frozen tally counts what the decision counted: a recused member's vote
// stays listed but is in neither the tally nor the body weight.
func TestProposalResult_RecusedVoteLeftOut(t *testing.T) {
	k, ctx, _ := setupCommonsKeeper(t)
	ms := keeper.NewMsgServerImpl(k)
	qs := keeper.NewQueryServerImpl(k)

	const council = "Zenith Council"
	// The keeper's address codec is "cosmos" whatever prefix another test
	// left in the global config.
	addrOf := func(seed string) string {
		addr, err := sdk.Bech32ifyAddressBytes("cosmos", sdk.AccAddress([]byte(seed)))
		require.NoError(t, err)
		return addr
	}
	policy := addrOf("policy_recused_res__")
	creator := addrOf("creator_recused_res_")
	second := addrOf("second_recused_res__")
	third := addrOf("third_recused_res___")

	setupProposalState(t, k, ctx, council, policy, creator)
	require.NoError(t, k.AddMember(ctx, council, types.Member{Address: second, Weight: "1"}))
	require.NoError(t, k.AddMember(ctx, council, types.Member{Address: third, Weight: "1"}))
	require.NoError(t, k.PolicyPermissions.Set(ctx, policy, types.PolicyPermissions{
		PolicyAddress:   policy,
		AllowedMessages: []string{"/sparkdream.rep.v1.MsgApproveProjectBudget"},
	}))
	require.NoError(t, k.DecisionPolicies.Set(ctx, policy, types.DecisionPolicy{
		PolicyType: "percentage", Threshold: "0.5", VotingPeriod: 3600, MinExecutionPeriod: 600,
	}))
	k.SetRepKeeper(mockProjectCreatorRep{creators: map[uint64]string{7: creator}})

	budget, spark := math.NewInt(1000), math.NewInt(100)
	approve, err := codectypes.NewAnyWithValue(&reptypes.MsgApproveProjectBudget{
		Approver: policy, ProjectId: 7, ApprovedBudget: &budget, ApprovedSpark: &spark,
	})
	require.NoError(t, err)
	submitted, err := ms.SubmitProposal(ctx, &types.MsgSubmitProposal{
		Proposer: creator, PolicyAddress: policy, Messages: []*codectypes.Any{approve},
	})
	require.NoError(t, err)
	id := submitted.ProposalId

	// The creator's own YES does not count; one of the two others passes 0.5.
	for _, voter := range []string{creator, second} {
		_, err = ms.VoteProposal(ctx, &types.MsgVoteProposal{ProposalId: id, Voter: voter, Option: types.VoteOption_VOTE_OPTION_YES})
		require.NoError(t, err)
	}

	p, err := k.Proposals.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, p.Status)
	require.NotNil(t, p.Result)
	require.Equal(t, types.TallyResult{YesWeight: decOne, NoWeight: decZero, AbstainWeight: decZero, NoWithVetoWeight: decZero}, p.Result.Tally)
	require.Equal(t, decTwo, p.Result.BodyWeight, "the recused member is not in the body")

	// GetProposalVotes lists both votes and reports the frozen tally.
	votes, err := qs.GetProposalVotes(ctx, &types.QueryGetProposalVotesRequest{ProposalId: id})
	require.NoError(t, err)
	require.Len(t, votes.Votes, 2)
	require.Equal(t, p.Result.Tally, votes.Tally)
}

// A secret ballot freezes its anonymous counts at the snapshot's member
// weight, with the snapshot as the body.
func TestProposalResult_SecretBallot(t *testing.T) {
	k, ctx, _ := setupCommonsKeeper(t)
	policy, members := setupBallotGroup(t, k, ctx, "AuroraSecret", types.BallotMode_BALLOT_MODE_SECRET, 5, 5)

	pid, err := submitBallotProposal(t, k, ctx, members[0], policy, false)
	require.NoError(t, err)
	for _, option := range []types.VoteOption{
		types.VoteOption_VOTE_OPTION_YES, types.VoteOption_VOTE_OPTION_NO, types.VoteOption_VOTE_OPTION_YES,
	} {
		require.NoError(t, anonVote(k, ctx, pid, option))
	}
	p, err := k.Proposals.Get(ctx, pid)
	require.NoError(t, err)
	require.Nil(t, p.Result, "2 of 5 yes is below 0.51: still open")

	require.NoError(t, anonVote(k, ctx, pid, types.VoteOption_VOTE_OPTION_YES))
	p, err = k.Proposals.Get(ctx, pid)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, p.Status)
	require.NotNil(t, p.Result)
	require.Equal(t, types.TallyResult{YesWeight: decThree, NoWeight: decOne, AbstainWeight: decZero, NoWithVetoWeight: decZero}, p.Result.Tally)
	require.Equal(t, "5.000000000000000000", p.Result.BodyWeight, "the body is the voter snapshot")
	require.Equal(t, "percentage", p.Result.PolicyType)

	// The snapshot is gone and the members change: the tally still reads
	// from the result.
	require.NoError(t, k.RemoveMember(ctx, "AuroraSecret", members[4]))
	tally, err := k.TallyProposal(ctx, p)
	require.NoError(t, err)
	require.Equal(t, p.Result.Tally, tally)
}

// A membership change needs a strict majority of the body on top of the
// policy; the result says so, and carries the body that rule was measured
// against.
func TestProposalResult_StrictMajority(t *testing.T) {
	f := newResultFixture(t, types.DecisionPolicy{PolicyType: "threshold", Threshold: "1", VotingPeriod: 100}, -1)
	p, err := f.k.Proposals.Get(f.ctx, f.id)
	require.NoError(t, err)
	p.Messages = []*codectypes.Any{{TypeUrl: "/sparkdream.commons.v1.MsgUpdateGroupMembers"}}
	require.NoError(t, f.k.Proposals.Set(f.ctx, f.id, p))
	f.vote(t, 0, types.VoteOption_VOTE_OPTION_YES)

	require.NoError(t, f.k.EndBlockProposals(f.ctx))
	p, err = f.k.Proposals.Get(f.ctx, f.id)
	require.NoError(t, err)
	// One yes meets the absolute threshold of 1 but is not more than half
	// of three.
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_REJECTED, p.Status)
	require.NotNil(t, p.Result)
	require.True(t, p.Result.StrictMajority)
	require.Equal(t, decOne, p.Result.Tally.YesWeight)
	require.Equal(t, decThree, p.Result.BodyWeight)
}

// A proposal invalidated by a policy change still closes with the vote as it
// stood at the deadline.
func TestProposalResult_InvalidatedAtDeadline(t *testing.T) {
	f := newResultFixture(t, types.DecisionPolicy{PolicyType: "percentage", Threshold: "0.5", VotingPeriod: 100}, -1)
	f.vote(t, 0, types.VoteOption_VOTE_OPTION_YES)
	f.vote(t, 1, types.VoteOption_VOTE_OPTION_NO_WITH_VETO)
	_, err := f.k.BumpPolicyVersion(f.ctx, f.policy)
	require.NoError(t, err)

	require.NoError(t, f.k.EndBlockProposals(f.ctx))
	p, err := f.k.Proposals.Get(f.ctx, f.id)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_VETOED, p.Status)
	require.NotNil(t, p.Result)
	require.Equal(t, types.TallyResult{YesWeight: decOne, NoWeight: decZero, AbstainWeight: decZero, NoWithVetoWeight: decOne}, p.Result.Tally)
	require.Equal(t, decThree, p.Result.BodyWeight)
}

// The query refuses a nil request, and genesis validation refuses a record
// without valid bonded tokens.
func TestGovTallyRecord_QueryAndGenesisRefusals(t *testing.T) {
	k, ctx, _ := setupCommonsKeeper(t)
	_, err := keeper.NewQueryServerImpl(k).GovTallyRecord(ctx, nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	for name, bonded := range map[string]math.Int{"unset": {}, "negative": math.NewInt(-1)} {
		gs := types.DefaultGenesis()
		gs.GovTallyRecords = []types.GovTallyRecord{{ProposalId: 3, BondedTokens: bonded}}
		require.ErrorContains(t, gs.Validate(), "invalid bonded tokens", name)
	}
	gs := types.DefaultGenesis()
	gs.GovTallyRecords = []types.GovTallyRecord{{ProposalId: 3, BondedTokens: math.NewInt(10)}}
	require.NoError(t, gs.Validate())

	prev := &codectypes.Any{TypeUrl: "/sparkdream.rep.v1.MsgUpdateParams"}
	for want, record := range map[string]types.GovTallyRecord{
		"proposal 0":      {ProposalId: 0, BondedTokens: math.NewInt(10)},
		"negative height": {ProposalId: 3, Height: -1, BondedTokens: math.NewInt(10)},
		"lists message 1 twice": {ProposalId: 3, BondedTokens: math.NewInt(10), ReplacedParams: []types.ReplacedParams{
			{MessageIndex: 1, Previous: prev}, {MessageIndex: 1, Previous: prev},
		}},
	} {
		gs := types.DefaultGenesis()
		gs.GovTallyRecords = []types.GovTallyRecord{record}
		require.ErrorContains(t, gs.Validate(), want)
	}
}
