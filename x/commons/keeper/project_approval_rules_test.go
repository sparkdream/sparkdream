package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/commons/keeper"
	"sparkdream/x/commons/types"
	reptypes "sparkdream/x/rep/types"
)

// approvalFixture is one body ("Zenith Council", percentage 0.51, five
// equal-weight members with ZK keys) allowed to approve projects, spend and
// change its members, with x/rep mocked.
type approvalFixture struct {
	k       keeper.Keeper
	ctx     sdk.Context
	ms      types.MsgServer
	policy  string
	members []string
	rep     mockProjectCreatorRep
	calls   *repCalls
}

const approvalCouncil = "Zenith Council"

func approvalAddr(t *testing.T, seed string) string {
	t.Helper()
	s, err := sdk.Bech32ifyAddressBytes("cosmos", sdk.AccAddress([]byte(seed)))
	require.NoError(t, err)
	return s
}

func newApprovalFixture(t *testing.T, memberCount int, mode types.BallotMode) *approvalFixture {
	t.Helper()
	k, ctx, _ := setupCommonsKeeper(t)
	f := &approvalFixture{
		k: k, ctx: ctx, ms: keeper.NewMsgServerImpl(k),
		policy: approvalAddr(t, "apr-zenith-policy"),
		calls:  &repCalls{},
	}
	require.NoError(t, k.Groups.Set(ctx, approvalCouncil, types.Group{
		Index: approvalCouncil, PolicyAddress: f.policy,
		CurrentTermExpiration: ctx.BlockTime().Unix() + 86400,
		BallotMode:            mode,
	}))
	require.NoError(t, k.PolicyToName.Set(ctx, f.policy, approvalCouncil))
	require.NoError(t, k.PolicyPermissions.Set(ctx, f.policy, types.PolicyPermissions{
		PolicyAddress: f.policy,
		AllowedMessages: []string{
			keeper.ProjectApprovalMsg,
			"/sparkdream.commons.v1.MsgSpendFromCommons",
			"/sparkdream.commons.v1.MsgUpdateGroupMembers",
		},
	}))
	require.NoError(t, k.DecisionPolicies.Set(ctx, f.policy, types.DecisionPolicy{
		PolicyType: "percentage", Threshold: "0.51", VotingPeriod: 3600, MinExecutionPeriod: 600,
	}))
	zkKeys := make(map[string][]byte, memberCount)
	for i := 0; i < memberCount; i++ {
		addr := approvalAddr(t, "apr-member-"+string(rune('a'+i))+"-----")
		f.members = append(f.members, addr)
		pk := make([]byte, 32)
		pk[31] = byte(i + 1)
		zkKeys[addr] = pk
		require.NoError(t, k.AddMember(ctx, approvalCouncil, types.Member{Address: addr, Weight: "1"}))
	}
	f.rep = mockProjectCreatorRep{
		creators:  map[uint64]string{},
		admins:    map[uint64][]string{},
		status:    map[uint64]reptypes.ProjectStatus{},
		canonical: map[string]string{},
		zkKeys:    zkKeys,
		calls:     f.calls,
	}
	k.SetRepKeeper(f.rep)
	return f
}

func (f *approvalFixture) approve(t *testing.T, projectID uint64) *codectypes.Any {
	t.Helper()
	zero := math.ZeroInt()
	a, err := codectypes.NewAnyWithValue(&reptypes.MsgApproveProjectBudget{
		Approver: f.policy, ProjectId: projectID, ApprovedBudget: &zero, ApprovedSpark: &zero,
	})
	require.NoError(t, err)
	return a
}

func (f *approvalFixture) spend(t *testing.T) *codectypes.Any {
	t.Helper()
	a, err := codectypes.NewAnyWithValue(&types.MsgSpendFromCommons{
		Authority: f.policy, Recipient: f.members[0],
		Amount: sdk.NewCoins(sdk.NewInt64Coin("uspark", 1)),
	})
	require.NoError(t, err)
	return a
}

func (f *approvalFixture) removeMembers(t *testing.T, addrs ...string) *codectypes.Any {
	t.Helper()
	a, err := codectypes.NewAnyWithValue(&types.MsgUpdateGroupMembers{
		Authority: f.policy, GroupPolicyAddress: f.policy, MembersToRemove: addrs,
	})
	require.NoError(t, err)
	return a
}

// submitVia are the entry points that store a proposal.
var submitVia = []struct {
	name   string
	secret bool
	submit func(f *approvalFixture, msgs []*codectypes.Any, secret bool) (uint64, error)
}{
	{name: "MsgSubmitProposal open", submit: submitOpen},
	{name: "MsgSubmitProposal secret ballot", secret: true, submit: submitOpen},
	{name: "MsgSubmitAnonymousProposal open", submit: submitAnonymous},
	{name: "MsgSubmitAnonymousProposal secret ballot", secret: true, submit: submitAnonymous},
}

func submitOpen(f *approvalFixture, msgs []*codectypes.Any, secret bool) (uint64, error) {
	resp, err := f.ms.SubmitProposal(f.ctx, &types.MsgSubmitProposal{
		Proposer: f.members[0], PolicyAddress: f.policy, Messages: msgs, SecretBallot: secret,
	})
	if err != nil {
		return 0, err
	}
	return resp.ProposalId, nil
}

func submitAnonymous(f *approvalFixture, msgs []*codectypes.Any, secret bool) (uint64, error) {
	resp, err := f.ms.SubmitAnonymousProposal(f.ctx, &types.MsgSubmitAnonymousProposal{
		Proposer:      shieldModuleAddr(),
		PolicyAddress: f.policy, Messages: msgs, SecretBallot: secret, Metadata: "approval",
	})
	if err != nil {
		return 0, err
	}
	return resp.ProposalId, nil
}

// H1: a project approval is the only message of its proposal. Bundled with
// anything else, the recusal of the named projects' creators would remove
// them from the vote on the other message too.
func TestProjectApprovalStandsAlone(t *testing.T) {
	cases := []struct {
		name string
		// msgs builds the proposal; projects 1 and 2 belong to members 2 and 3.
		msgs    func(t *testing.T, f *approvalFixture) []*codectypes.Any
		wantErr error
	}{
		{
			name:    "one approval",
			msgs:    func(t *testing.T, f *approvalFixture) []*codectypes.Any { return []*codectypes.Any{f.approve(t, 1)} },
			wantErr: nil,
		},
		{
			name: "no approval",
			msgs: func(t *testing.T, f *approvalFixture) []*codectypes.Any {
				return []*codectypes.Any{f.spend(t), f.spend(t)}
			},
			wantErr: nil,
		},
		{
			name: "approval with a spend",
			msgs: func(t *testing.T, f *approvalFixture) []*codectypes.Any {
				return []*codectypes.Any{f.approve(t, 1), f.spend(t)}
			},
			wantErr: types.ErrProjectApprovalNotAlone,
		},
		{
			name: "spend then approval",
			msgs: func(t *testing.T, f *approvalFixture) []*codectypes.Any {
				return []*codectypes.Any{f.spend(t), f.approve(t, 1)}
			},
			wantErr: types.ErrProjectApprovalNotAlone,
		},
		{
			name: "two approvals",
			msgs: func(t *testing.T, f *approvalFixture) []*codectypes.Any {
				return []*codectypes.Any{f.approve(t, 1), f.approve(t, 2)}
			},
			wantErr: types.ErrProjectApprovalNotAlone,
		},
		{
			name: "the same approval twice",
			msgs: func(t *testing.T, f *approvalFixture) []*codectypes.Any {
				return []*codectypes.Any{f.approve(t, 1), f.approve(t, 1)}
			},
			wantErr: types.ErrProjectApprovalNotAlone,
		},
		{
			name: "approvals of two colleagues' projects with their removal",
			msgs: func(t *testing.T, f *approvalFixture) []*codectypes.Any {
				return []*codectypes.Any{f.approve(t, 1), f.approve(t, 2), f.removeMembers(t, f.members[2], f.members[3])}
			},
			wantErr: types.ErrProjectApprovalNotAlone,
		},
	}
	for _, via := range submitVia {
		for _, tc := range cases {
			t.Run(via.name+"/"+tc.name, func(t *testing.T) {
				mode := types.BallotMode_BALLOT_MODE_OPEN
				if via.secret {
					mode = types.BallotMode_BALLOT_MODE_PROPOSER_CHOICE
				}
				f := newApprovalFixture(t, 5, mode)
				f.rep.creators[1] = f.members[2]
				f.rep.creators[2] = f.members[3]

				id, err := via.submit(f, tc.msgs(t, f), via.secret)
				if tc.wantErr != nil {
					require.ErrorIs(t, err, tc.wantErr)
					_, getErr := f.k.Proposals.Get(f.ctx, 1)
					require.Error(t, getErr, "a refused proposal is not stored")
					return
				}
				require.NoError(t, err)
				prop, err := f.k.Proposals.Get(f.ctx, id)
				require.NoError(t, err)
				require.Equal(t, via.secret, prop.SecretBallot)
			})
		}
	}
}

// H1, secret ballot: the voter snapshot of a lone approval leaves out the
// project's creator and nobody else.
func TestProjectApprovalSecretBallotSnapshot(t *testing.T) {
	for _, via := range submitVia {
		if !via.secret {
			continue
		}
		t.Run(via.name, func(t *testing.T) {
			f := newApprovalFixture(t, 5, types.BallotMode_BALLOT_MODE_PROPOSER_CHOICE)
			f.rep.creators[1] = f.members[2]

			id, err := via.submit(f, []*codectypes.Any{f.approve(t, 1)}, true)
			require.NoError(t, err)
			prop, err := f.k.Proposals.Get(f.ctx, id)
			require.NoError(t, err)
			require.Equal(t, uint64(4), prop.BallotMemberCount)
			tree, err := f.k.ProposalVoterTrees.Get(f.ctx, id)
			require.NoError(t, err)
			require.Len(t, tree.Leaves, 4)

			// A proposal without an approval snapshots the whole body.
			id, err = via.submit(f, []*codectypes.Any{f.spend(t)}, true)
			require.NoError(t, err)
			prop, err = f.k.Proposals.Get(f.ctx, id)
			require.NoError(t, err)
			require.Equal(t, uint64(5), prop.BallotMemberCount)
		})
	}
}

// H1, defence in depth: a bundled proposal that reached the store without
// passing submission (a genesis import) is still tallied with every named
// creator recused, never with none.
func TestStoredBundledApprovalKeepsRecusal(t *testing.T) {
	f := newApprovalFixture(t, 3, types.BallotMode_BALLOT_MODE_OPEN)
	f.rep.creators[1] = f.members[0]
	f.rep.creators[2] = f.members[1]
	now := f.ctx.BlockTime().Unix()
	proposal := types.Proposal{
		Id: 77, CouncilName: approvalCouncil, PolicyAddress: f.policy, Proposer: f.members[0],
		Messages:       []*codectypes.Any{f.approve(t, 1), f.approve(t, 2)},
		Status:         types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED,
		SubmitTime:     now,
		VotingDeadline: now + 3600,
		ExecutionTime:  now + 4200,
	}
	require.NoError(t, f.k.Proposals.Set(f.ctx, proposal.Id, proposal))

	for _, creator := range []string{f.members[0], f.members[1]} {
		_, err := f.ms.VoteProposal(f.ctx, &types.MsgVoteProposal{
			ProposalId: proposal.Id, Voter: creator, Option: types.VoteOption_VOTE_OPTION_YES,
		})
		require.NoError(t, err)
	}
	got, err := f.k.Proposals.Get(f.ctx, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED, got.Status,
		"two recused creators cannot pass their own approvals")
}

// repWithoutProjects is an x/rep that cannot read projects.
type repWithoutProjects struct{}

func (repWithoutProjects) CanActAs(_ context.Context, a, b string) bool         { return a == b }
func (repWithoutProjects) Canonical(_ context.Context, a string) string         { return a }
func (repWithoutProjects) ActiveZkPublicKey(_ context.Context, _ string) []byte { return nil }

// M1: the named project exists and is PROPOSED when the proposal is
// submitted, so the creator the recusal reads is known before any vote.
func TestProjectApprovalNeedsProposedProject(t *testing.T) {
	const projectID = 7
	cases := []struct {
		name    string
		prepare func(f *approvalFixture)
		wantErr error
	}{
		{
			name:    "proposed project",
			prepare: func(f *approvalFixture) { f.rep.creators[projectID] = f.members[1] },
		},
		{
			name:    "project does not exist yet",
			prepare: func(*approvalFixture) {},
			wantErr: types.ErrProjectNotApprovable,
		},
		{
			name: "project already active",
			prepare: func(f *approvalFixture) {
				f.rep.creators[projectID] = f.members[1]
				f.rep.status[projectID] = reptypes.ProjectStatus_PROJECT_STATUS_ACTIVE
			},
			wantErr: types.ErrProjectNotApprovable,
		},
		{
			name: "project cancelled",
			prepare: func(f *approvalFixture) {
				f.rep.creators[projectID] = f.members[1]
				f.rep.status[projectID] = reptypes.ProjectStatus_PROJECT_STATUS_CANCELLED
			},
			wantErr: types.ErrProjectNotApprovable,
		},
		{
			name:    "x/rep wired but unable to read projects",
			prepare: func(f *approvalFixture) { f.k.SetRepKeeper(repWithoutProjects{}) },
			wantErr: types.ErrProjectNotApprovable,
		},
	}
	for _, via := range submitVia {
		if via.secret {
			continue
		}
		for _, tc := range cases {
			t.Run(via.name+"/"+tc.name, func(t *testing.T) {
				f := newApprovalFixture(t, 2, types.BallotMode_BALLOT_MODE_OPEN)
				tc.prepare(f)
				_, err := via.submit(f, []*codectypes.Any{f.approve(t, projectID)}, false)
				if tc.wantErr != nil {
					require.ErrorIs(t, err, tc.wantErr)
					return
				}
				require.NoError(t, err)
			})
		}
	}
}

// M1, the reviewed scenario: on a two-member committee a member can no
// longer have an approval of a project they have yet to propose accepted on
// their own vote.
func TestApprovalOfFutureProjectCannotBePreVoted(t *testing.T) {
	f := newApprovalFixture(t, 2, types.BallotMode_BALLOT_MODE_OPEN)
	require.NoError(t, f.k.DecisionPolicies.Set(f.ctx, f.policy, types.DecisionPolicy{
		PolicyType: "percentage", Threshold: "0.5", VotingPeriod: 3600, MinExecutionPeriod: 600,
	}))
	const next = 12
	_, err := submitOpen(f, []*codectypes.Any{f.approve(t, next)}, false)
	require.ErrorIs(t, err, types.ErrProjectNotApprovable)

	// Once the project exists its creator is recused: their YES alone does
	// not pass it, the other member's does.
	f.rep.creators[next] = f.members[0]
	id, err := submitOpen(f, []*codectypes.Any{f.approve(t, next)}, false)
	require.NoError(t, err)
	vote := func(voter string) types.ProposalStatus {
		_, err := f.ms.VoteProposal(f.ctx, &types.MsgVoteProposal{
			ProposalId: id, Voter: voter, Option: types.VoteOption_VOTE_OPTION_YES,
		})
		require.NoError(t, err)
		prop, err := f.k.Proposals.Get(f.ctx, id)
		require.NoError(t, err)
		return prop.Status
	}
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED, vote(f.members[0]))
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, vote(f.members[1]))
}

// A project that can no longer be read is not tallied without its recusal:
// the vote is refused rather than counted with nobody recused.
func TestApprovalTallyFailsClosedWithoutProject(t *testing.T) {
	f := newApprovalFixture(t, 2, types.BallotMode_BALLOT_MODE_OPEN)
	f.rep.creators[3] = f.members[0]
	id, err := submitOpen(f, []*codectypes.Any{f.approve(t, 3)}, false)
	require.NoError(t, err)

	delete(f.rep.creators, 3)
	_, err = f.ms.VoteProposal(f.ctx, &types.MsgVoteProposal{
		ProposalId: id, Voter: f.members[0], Option: types.VoteOption_VOTE_OPTION_YES,
	})
	require.ErrorIs(t, err, types.ErrProjectNotApprovable)
}

// The recusal follows a creator who migrated: the project still records the
// old address, the seat was re-keyed to the new one.
func TestApprovalRecusesMigratedCreator(t *testing.T) {
	f := newApprovalFixture(t, 2, types.BallotMode_BALLOT_MODE_OPEN)
	oldKey := approvalAddr(t, "apr-old-key------")
	f.rep.creators[5] = oldKey
	f.rep.canonical[oldKey] = f.members[0]
	id, err := submitOpen(f, []*codectypes.Any{f.approve(t, 5)}, false)
	require.NoError(t, err)
	_, err = f.ms.VoteProposal(f.ctx, &types.MsgVoteProposal{
		ProposalId: id, Voter: f.members[0], Option: types.VoteOption_VOTE_OPTION_YES,
	})
	require.NoError(t, err)
	prop, err := f.k.Proposals.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED, prop.Status)
}

// An accepted admin of the project is an insider like its creator: the seat
// is recused under the address the project stores and under the one the
// member acts under today, and a seat accepted after the vote drops it.
func TestApprovalRecusesProjectAdmins(t *testing.T) {
	f := newApprovalFixture(t, 3, types.BallotMode_BALLOT_MODE_OPEN)
	oldKey := approvalAddr(t, "apr-admin-old-key")
	f.rep.creators[6] = approvalAddr(t, "apr-outside-maker")
	f.rep.admins[6] = []string{oldKey}
	f.rep.canonical[oldKey] = f.members[0]
	id, err := submitOpen(f, []*codectypes.Any{f.approve(t, 6)}, false)
	require.NoError(t, err)
	vote := func(voter string) types.ProposalStatus {
		_, err := f.ms.VoteProposal(f.ctx, &types.MsgVoteProposal{
			ProposalId: id, Voter: voter, Option: types.VoteOption_VOTE_OPTION_YES,
		})
		require.NoError(t, err)
		prop, err := f.k.Proposals.Get(f.ctx, id)
		require.NoError(t, err)
		return prop.Status
	}
	// With the admin counted, two of three would pass. Recused, the body is
	// the two other seats and one yes is short of 51%.
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED, vote(f.members[0]))
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED, vote(f.members[1]))

	// A second member accepts a seat after voting: that vote is dropped, and
	// the last seat decides alone.
	f.rep.admins[6] = append(f.rep.admins[6], f.members[1])
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, vote(f.members[2]))
}

// Gas: a council vote has about 50k gas of headroom under the 200000
// default. The recusal must cost a vote nothing on a proposal without an
// approval message, and one project read plus one alias read on a proposal
// with one, whatever the size of the body.
func TestVoteRecusalCost(t *testing.T) {
	voteGas := func(t *testing.T, members int, withApproval bool) (gas uint64, calls repCalls) {
		t.Helper()
		f := newApprovalFixture(t, members, types.BallotMode_BALLOT_MODE_OPEN)
		// The creator holds no seat, so nobody's vote is skipped and both
		// tallies read the same member records.
		f.rep.creators[1] = approvalAddr(t, "apr-outsider-----")
		msg := f.spend(t)
		if withApproval {
			msg = f.approve(t, 1)
		}
		id, err := submitOpen(f, []*codectypes.Any{msg}, false)
		require.NoError(t, err)
		// Every member but the last has voted NO, so the measured vote
		// tallies a full body and does not accept the proposal.
		for _, m := range f.members[:members-1] {
			_, err := f.ms.VoteProposal(f.ctx, &types.MsgVoteProposal{
				ProposalId: id, Voter: m, Option: types.VoteOption_VOTE_OPTION_NO,
			})
			require.NoError(t, err)
		}
		*f.calls = repCalls{}
		gctx := f.ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		_, err = f.ms.VoteProposal(gctx, &types.MsgVoteProposal{
			ProposalId: id, Voter: f.members[members-1], Option: types.VoteOption_VOTE_OPTION_NO,
		})
		require.NoError(t, err)
		return gctx.GasMeter().GasConsumed(), *f.calls
	}

	for _, members := range []int{2, 5, 15} {
		plainGas, plainCalls := voteGas(t, members, false)
		approvalGas, approvalCalls := voteGas(t, members, true)
		t.Logf("members=%d vote gas: plain=%d approval=%d (x/rep reads not metered by the mock)", members, plainGas, approvalGas)

		require.Equal(t, repCalls{}, plainCalls, "no recusal work without an approval message")
		require.Equal(t, repCalls{getProject: 1, canonical: 1}, approvalCalls,
			"one project read and one alias read, independent of the body size")
		// In x/commons the two votes read the same records (the member list
		// is loaded once); the stored proposals differ by a few bytes.
		require.InDelta(t, float64(plainGas), float64(approvalGas), 1000,
			"the recusal adds no x/commons store reads to a vote")
	}
}
