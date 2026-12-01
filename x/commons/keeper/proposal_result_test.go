package keeper_test

import (
	"testing"

	"sparkdream/x/commons/keeper"
	"sparkdream/x/commons/types"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
)

const (
	decOne   = "1.000000000000000000"
	decTwo   = "2.000000000000000000"
	decThree = "3.000000000000000000"
	decZero  = "0.000000000000000000"
)

// resultFixture is a three-member body with one open proposal whose voting
// deadline has passed.
type resultFixture struct {
	k       keeper.Keeper
	ctx     sdk.Context
	council string
	policy  string
	voters  []string
	id      uint64
}

func newResultFixture(t *testing.T, policy types.DecisionPolicy, deadlineOffset int64) resultFixture {
	t.Helper()
	k, ctx, _ := setupCommonsKeeper(t)
	f := resultFixture{
		k: k, ctx: ctx, council: "Aurora Guild", id: 1,
		policy: sdk.AccAddress([]byte("policy_result_______")).String(),
		voters: []string{
			sdk.AccAddress([]byte("voter1_result_______")).String(),
			sdk.AccAddress([]byte("voter2_result_______")).String(),
			sdk.AccAddress([]byte("voter3_result_______")).String(),
		},
	}
	setupProposalState(t, k, ctx, f.council, f.policy, f.voters[0])
	require.NoError(t, k.AddMember(ctx, f.council, types.Member{Address: f.voters[1], Weight: "1"}))
	require.NoError(t, k.AddMember(ctx, f.council, types.Member{Address: f.voters[2], Weight: "1"}))
	require.NoError(t, k.DecisionPolicies.Set(ctx, f.policy, policy))
	require.NoError(t, k.SetProposalQueued(ctx, f.id, types.Proposal{
		Id: f.id, CouncilName: f.council, PolicyAddress: f.policy,
		Status:         types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED,
		VotingDeadline: ctx.BlockTime().Unix() + deadlineOffset,
	}))
	return f
}

func (f resultFixture) vote(t *testing.T, voter int, option types.VoteOption) {
	t.Helper()
	require.NoError(t, f.k.Votes.Set(f.ctx, collections.Join(f.id, f.voters[voter]), types.Vote{
		Voter: f.voters[voter], Option: option,
	}))
}

// The vote is frozen on the proposal when voting closes, and a later change
// to the group no longer moves the tally a query reports.
func TestProposalResult_FrozenAtDeadline(t *testing.T) {
	f := newResultFixture(t, types.DecisionPolicy{PolicyType: "percentage", Threshold: "0.66", VotingPeriod: 100}, -1)
	f.vote(t, 0, types.VoteOption_VOTE_OPTION_YES)
	f.vote(t, 1, types.VoteOption_VOTE_OPTION_YES)
	f.vote(t, 2, types.VoteOption_VOTE_OPTION_NO)

	// While voting is open there is no result, and the tally is live.
	open, err := f.k.Proposals.Get(f.ctx, f.id)
	require.NoError(t, err)
	require.Nil(t, open.Result)

	require.NoError(t, f.k.EndBlockProposals(f.ctx))
	p, err := f.k.Proposals.Get(f.ctx, f.id)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, p.Status)
	require.NotNil(t, p.Result)
	require.Equal(t, types.TallyResult{YesWeight: decTwo, NoWeight: decOne, AbstainWeight: decZero, NoWithVetoWeight: decZero}, p.Result.Tally)
	require.Equal(t, decThree, p.Result.BodyWeight)
	require.Equal(t, "percentage", p.Result.PolicyType)
	require.Equal(t, "0.66", p.Result.Threshold)
	require.False(t, p.Result.StrictMajority)
	require.Equal(t, f.ctx.BlockTime().Unix(), p.Result.DecidedAt)

	// The group changes: a yes voter leaves, the no voter's weight grows,
	// and the policy is rewritten.
	require.NoError(t, f.k.RemoveMember(f.ctx, f.council, f.voters[1]))
	require.NoError(t, f.k.Members.Set(f.ctx, collections.Join(f.council, f.voters[2]), types.Member{Address: f.voters[2], Weight: "5"}))
	require.NoError(t, f.k.DecisionPolicies.Set(f.ctx, f.policy, types.DecisionPolicy{PolicyType: "threshold", Threshold: "9"}))

	res, err := keeper.NewQueryServerImpl(f.k).GetProposal(f.ctx, &types.QueryGetProposalRequest{ProposalId: f.id})
	require.NoError(t, err)
	require.Equal(t, p.Result.Tally, res.Tally, "the query reports the vote as it was counted")
	require.Equal(t, p.Result, res.Proposal.Result)
}

// An absolute threshold does not need the body's weight to decide, but the
// result still carries it (it is the measure of turnout).
func TestProposalResult_ThresholdPolicyKeepsBody(t *testing.T) {
	f := newResultFixture(t, types.DecisionPolicy{PolicyType: "threshold", Threshold: "2", VotingPeriod: 100}, -1)
	f.vote(t, 0, types.VoteOption_VOTE_OPTION_YES)
	f.vote(t, 1, types.VoteOption_VOTE_OPTION_ABSTAIN)

	require.NoError(t, f.k.EndBlockProposals(f.ctx))
	p, err := f.k.Proposals.Get(f.ctx, f.id)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_REJECTED, p.Status)
	require.NotNil(t, p.Result)
	require.Equal(t, types.TallyResult{YesWeight: decOne, NoWeight: decZero, AbstainWeight: decOne, NoWithVetoWeight: decZero}, p.Result.Tally)
	require.Equal(t, decThree, p.Result.BodyWeight)
	require.Equal(t, "threshold", p.Result.PolicyType)
	require.Equal(t, "2", p.Result.Threshold)
}

// A proposal nobody voted on closes with a result of zeros.
func TestProposalResult_NoVotes(t *testing.T) {
	f := newResultFixture(t, types.DecisionPolicy{PolicyType: "percentage", Threshold: "0.5", VotingPeriod: 100}, -1)
	require.NoError(t, f.k.EndBlockProposals(f.ctx))
	p, err := f.k.Proposals.Get(f.ctx, f.id)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_REJECTED, p.Status)
	require.NotNil(t, p.Result)
	require.Equal(t, types.TallyResult{YesWeight: decZero, NoWeight: decZero, AbstainWeight: decZero, NoWithVetoWeight: decZero}, p.Result.Tally)
	require.Equal(t, decThree, p.Result.BodyWeight)
}

// The vote that meets the threshold closes voting early and freezes the
// result in the same transaction; later steps of the lifecycle keep it.
func TestProposalResult_EarlyAcceptance(t *testing.T) {
	f := newResultFixture(t, types.DecisionPolicy{PolicyType: "percentage", Threshold: "0.66", VotingPeriod: 3600}, 3600)
	ms := keeper.NewMsgServerImpl(f.k)
	for i, option := range []types.VoteOption{types.VoteOption_VOTE_OPTION_NO, types.VoteOption_VOTE_OPTION_YES} {
		_, err := ms.VoteProposal(f.ctx, &types.MsgVoteProposal{Voter: f.voters[i], ProposalId: f.id, Option: option})
		require.NoError(t, err)
		p, err := f.k.Proposals.Get(f.ctx, f.id)
		require.NoError(t, err)
		require.Nil(t, p.Result, "still open after vote %d", i)
	}
	_, err := ms.VoteProposal(f.ctx, &types.MsgVoteProposal{Voter: f.voters[2], ProposalId: f.id, Option: types.VoteOption_VOTE_OPTION_YES})
	require.NoError(t, err)

	p, err := f.k.Proposals.Get(f.ctx, f.id)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, p.Status)
	require.NotNil(t, p.Result)
	require.Equal(t, types.TallyResult{YesWeight: decTwo, NoWeight: decOne, AbstainWeight: decZero, NoWithVetoWeight: decZero}, p.Result.Tally)
	require.Equal(t, decThree, p.Result.BodyWeight)
	frozen := *p.Result

	// Never executed: the EndBlocker expires it, and the result stands.
	require.NoError(t, f.k.RemoveMember(f.ctx, f.council, f.voters[2]))
	later := f.ctx.WithBlockTime(f.ctx.BlockTime().AddDate(1, 0, 0))
	require.NoError(t, f.k.EndBlockProposals(later))
	p, err = f.k.Proposals.Get(later, f.id)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_EXPIRED, p.Status)
	require.Equal(t, frozen, *p.Result)
}

// A proposal that closed before results were kept is still counted live.
func TestProposalResult_LegacyProposalCountedLive(t *testing.T) {
	f := newResultFixture(t, types.DecisionPolicy{PolicyType: "percentage", Threshold: "0.5", VotingPeriod: 100}, -1)
	f.vote(t, 0, types.VoteOption_VOTE_OPTION_YES)
	f.vote(t, 1, types.VoteOption_VOTE_OPTION_YES)
	legacy := types.Proposal{Id: f.id, CouncilName: f.council, PolicyAddress: f.policy, Status: types.ProposalStatus_PROPOSAL_STATUS_EXECUTED}
	require.NoError(t, f.k.RemoveMember(f.ctx, f.council, f.voters[1]))
	tally, err := f.k.TallyProposal(f.ctx, legacy)
	require.NoError(t, err)
	require.Equal(t, decOne, tally.YesWeight)
}
