package keeper_test

import (
	"context"
	"strings"
	"testing"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// What a member writes into a proposal is checked before the fee is burned.
func TestProposeProjectValidatesInput(t *testing.T) {
	rf := newProjectReviewFixture(t, 2)
	before, err := rf.keeper.GetMember(rf.ctx, rf.creator)
	require.NoError(t, err)

	base := func() *types.MsgProposeProject {
		return &types.MsgProposeProject{
			Creator:         rf.creator.String(),
			Name:            "Aurora",
			Description:     "A budget-backed proposal",
			Tags:            []string{"backend"},
			CategoryName:    types.ProjectCategoryInfrastructure,
			Council:         "commons",
			RequestedBudget: keeper.PtrInt(math.NewInt(1000)),
			RequestedSpark:  keeper.PtrInt(math.ZeroInt()),
		}
	}
	long := strings.Repeat("x", types.MaxProjectListEntryLen+1)
	for name, tc := range map[string]struct {
		edit func(*types.MsgProposeProject)
		want error
	}{
		"unknown council":      {func(m *types.MsgProposeProject) { m.Council = "zenith" }, types.ErrUnknownCouncil},
		"committee as council": {func(m *types.MsgProposeProject) { m.Council = "technical_operations" }, types.ErrUnknownCouncil},
		"empty council":        {func(m *types.MsgProposeProject) { m.Council = "" }, types.ErrUnknownCouncil},
		"unknown category":     {func(m *types.MsgProposeProject) { m.CategoryName = "zenith" }, types.ErrUnknownProjectCategory},
		"empty category":       {func(m *types.MsgProposeProject) { m.CategoryName = "" }, types.ErrUnknownProjectCategory},
		"empty name":           {func(m *types.MsgProposeProject) { m.Name = "  " }, types.ErrInvalidProjectField},
		"long name": {func(m *types.MsgProposeProject) {
			m.Name = strings.Repeat("n", types.MaxProjectNameLen+1)
		}, types.ErrInvalidProjectField},
		"long description": {func(m *types.MsgProposeProject) {
			m.Description = strings.Repeat("d", types.MaxProjectDescriptionLen+1)
		}, types.ErrInvalidProjectField},
		"unregistered tag": {func(m *types.MsgProposeProject) { m.Tags = []string{"no-such-tag"} }, types.ErrTagNotRegistered},
		"duplicate tag":    {func(m *types.MsgProposeProject) { m.Tags = []string{"backend", "backend"} }, types.ErrInvalidProjectField},
		"too many tags": {func(m *types.MsgProposeProject) {
			m.Tags = make([]string, types.MaxProjectTags+1)
		}, types.ErrTooManyTags},
		"long deliverable": {func(m *types.MsgProposeProject) { m.Deliverables = []string{long} }, types.ErrInvalidProjectField},
		"empty milestone":  {func(m *types.MsgProposeProject) { m.Milestones = []string{""} }, types.ErrInvalidProjectField},
		"too many milestones": {func(m *types.MsgProposeProject) {
			m.Milestones = strings.Split(strings.Repeat("m,", types.MaxProjectListEntries+1), ",")[:types.MaxProjectListEntries+1]
		}, types.ErrInvalidProjectField},
	} {
		msg := base()
		tc.edit(msg)
		_, err := rf.ms.ProposeProject(rf.ctx, msg)
		require.ErrorIs(t, err, tc.want, name)
	}
	// Nothing was charged for the refused proposals.
	after, err := rf.keeper.GetMember(rf.ctx, rf.creator)
	require.NoError(t, err)
	require.Equal(t, before.DreamBalance.String(), after.DreamBalance.String())

	// Accepted: the council is stored under its short name whatever form
	// was sent, the category in lower case, and the lists are kept.
	msg := base()
	msg.Council, msg.CategoryName = " Commons Council ", "Research"
	msg.Deliverables, msg.Milestones = []string{"a report"}, []string{"draft", "final"}
	_, err = rf.ms.ProposeProject(rf.ctx, msg)
	require.NoError(t, err)
	project, err := rf.keeper.GetProject(rf.ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "commons", project.Council)
	require.Equal(t, types.ProjectCategoryResearch, project.CategoryName)
	require.Equal(t, []string{"a report"}, project.Deliverables)
	require.Equal(t, []string{"draft", "final"}, project.Milestones)
	require.NotZero(t, project.ApprovalInterimId)
}

// Governance decides which categories a proposal may carry.
func TestProjectCategoriesFollowParams(t *testing.T) {
	rf := newProjectReviewFixture(t, 2)
	params, err := rf.keeper.Params.Get(rf.ctx)
	require.NoError(t, err)
	params.ProjectCategories = []string{"education"}
	require.NoError(t, params.Validate())
	require.NoError(t, rf.keeper.Params.Set(rf.ctx, params))

	msg := &types.MsgProposeProject{
		Creator: rf.creator.String(), Name: "Aurora", Tags: []string{"backend"},
		CategoryName: types.ProjectCategoryInfrastructure, Council: "commons",
		RequestedBudget: keeper.PtrInt(math.NewInt(1000)), RequestedSpark: keeper.PtrInt(math.ZeroInt()),
	}
	_, err = rf.ms.ProposeProject(rf.ctx, msg)
	require.ErrorIs(t, err, types.ErrUnknownProjectCategory)
	msg.CategoryName = "education"
	_, err = rf.ms.ProposeProject(rf.ctx, msg)
	require.NoError(t, err)

	for _, bad := range [][]string{nil, {"Research"}, {"a", "a"}, {"1st"}, {"two words"}, {strings.Repeat("a", types.MaxProjectCategoryNameLen+1)}} {
		params.ProjectCategories = bad
		require.Error(t, params.Validate(), "%v", bad)
	}
}

func TestAmendProject(t *testing.T) {
	rf := newProjectReviewFixture(t, 2)
	// A second committee, for the council the project is re-pointed at.
	techMember := sdk.AccAddress([]byte("tech-ops-member___"))
	setupMemberWithStatus(t, rf.fixture, techMember, types.MemberStatus_MEMBER_STATUS_ACTIVE, types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	commonsOps := []string{rf.committee[0].String(), rf.committee[1].String()}
	rf.commonsKeeper.ListCommitteeMembersFn = func(_ context.Context, council, _ string) ([]string, error) {
		switch council {
		case "commons":
			return commonsOps, nil
		case "technical":
			return []string{techMember.String()}, nil
		}
		return nil, nil
	}

	project := rf.propose(t, 1000, 0)
	firstInterim := project.ApprovalInterimId
	require.NotZero(t, firstInterim)
	balance := func() string {
		m, err := rf.keeper.GetMember(rf.ctx, rf.creator)
		require.NoError(t, err)
		return m.DreamBalance.String()
	}
	paid := balance()
	amend := func(signer sdk.AccAddress, council, category string) error {
		_, err := rf.ms.AmendProject(rf.ctx, &types.MsgAmendProject{
			Creator: signer.String(), ProjectId: project.Id, Council: council, CategoryName: category,
		})
		return err
	}

	// Refusals.
	require.ErrorIs(t, amend(rf.committee[0], "technical", ""), types.ErrUnauthorized)
	require.ErrorIs(t, amend(rf.creator, "zenith", ""), types.ErrUnknownCouncil)
	require.ErrorIs(t, amend(rf.creator, "", "zenith"), types.ErrUnknownProjectCategory)
	require.ErrorIs(t, amend(rf.creator, "", ""), types.ErrNothingToAmend)
	require.ErrorIs(t, amend(rf.creator, "Commons Council", types.ProjectCategoryInfrastructure), types.ErrNothingToAmend)
	_, err := rf.ms.AmendProject(rf.ctx, &types.MsgAmendProject{Creator: rf.creator.String(), ProjectId: 99, Council: "technical"})
	require.ErrorIs(t, err, types.ErrProjectNotFound)

	// Category alone: the review stays where it is.
	require.NoError(t, amend(rf.creator, "", "Research"))
	project, err = rf.keeper.GetProject(rf.ctx, project.Id)
	require.NoError(t, err)
	require.Equal(t, types.ProjectCategoryResearch, project.CategoryName)
	require.Equal(t, "commons", project.Council)
	require.Equal(t, firstInterim, project.ApprovalInterimId)
	require.Zero(t, project.CouncilChanges)

	// Council: the old committee's review closes unpaid, the new one opens,
	// the expiry stays, and no second fee is charged.
	expiry := project.ExpiryBlockHeight
	require.NoError(t, amend(rf.creator, "Technical Council", ""))
	project, err = rf.keeper.GetProject(rf.ctx, project.Id)
	require.NoError(t, err)
	require.Equal(t, "technical", project.Council)
	require.Equal(t, uint32(1), project.CouncilChanges)
	require.Equal(t, expiry, project.ExpiryBlockHeight)
	require.Equal(t, types.ProjectStatus_PROJECT_STATUS_PROPOSED, project.Status)
	require.Equal(t, paid, balance())
	old := rf.interim(t, firstInterim)
	require.Equal(t, types.InterimStatus_INTERIM_STATUS_EXPIRED, old.Status)
	require.NotZero(t, project.ApprovalInterimId)
	require.NotEqual(t, firstInterim, project.ApprovalInterimId)
	fresh := rf.interim(t, project.ApprovalInterimId)
	require.Equal(t, []string{techMember.String()}, fresh.Assignees)
	require.Equal(t, "technical_operations", fresh.Committee)
	require.Equal(t, types.InterimStatus_INTERIM_STATUS_PENDING, fresh.Status)

	// The number of council changes is bounded.
	next := map[string]string{"technical": "commons", "commons": "technical"}
	for i := uint32(1); i < types.MaxProjectCouncilChanges; i++ {
		require.NoError(t, amend(rf.creator, next[project.Council], ""))
		project, err = rf.keeper.GetProject(rf.ctx, project.Id)
		require.NoError(t, err)
	}
	require.ErrorIs(t, amend(rf.creator, next[project.Council], ""), types.ErrProjectCouncilChangeLimit)
	// The category can still change.
	require.NoError(t, amend(rf.creator, "", types.ProjectCategoryCreative))

	// Only a PROPOSED project is amended.
	_, err = rf.ms.CancelProject(rf.ctx, &types.MsgCancelProject{Creator: rf.creator.String(), ProjectId: project.Id, Reason: "withdrawn"})
	require.NoError(t, err)
	require.ErrorIs(t, amend(rf.creator, "", types.ProjectCategoryEcosystem), types.ErrInvalidProjectStatus)
}
