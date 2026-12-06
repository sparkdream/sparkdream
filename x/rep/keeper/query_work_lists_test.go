package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/types/query"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

const (
	iniOpen      = types.InitiativeStatus_INITIATIVE_STATUS_OPEN
	iniAssigned  = types.InitiativeStatus_INITIATIVE_STATUS_ASSIGNED
	iniSubmitted = types.InitiativeStatus_INITIATIVE_STATUS_SUBMITTED
	projProposed = types.ProjectStatus_PROJECT_STATUS_PROPOSED
	projActive   = types.ProjectStatus_PROJECT_STATUS_ACTIVE
)

// putInitiative stores an initiative, edited by mut, with its status index
// entry.
func putInitiative(t *testing.T, f *fixture, id uint64, st types.InitiativeStatus, mut func(*types.Initiative)) {
	t.Helper()
	ini := createInitiativeForAssignee(f.keeper, f.ctx, id, "", st)
	if mut != nil {
		mut(&ini)
		require.NoError(t, f.keeper.Initiative.Set(f.ctx, id, ini))
	}
	require.NoError(t, f.keeper.InitiativesByStatus.Set(f.ctx, collections.Join(int32(st), id)))
}

func TestInitiativesByStatus(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	putInitiative(t, f, 1, iniOpen, nil)
	putInitiative(t, f, 2, iniSubmitted, nil)
	putInitiative(t, f, 3, iniSubmitted, nil)
	putInitiative(t, f, 4, iniAssigned, nil)
	// A stale index entry is skipped.
	require.NoError(t, f.keeper.InitiativesByStatus.Set(f.ctx, collections.Join(int32(iniSubmitted), uint64(99))))

	res, err := qs.InitiativesByStatus(f.ctx, &types.QueryInitiativesByStatusRequest{Status: iniSubmitted})
	require.NoError(t, err)
	require.Equal(t, []uint64{2, 3}, initiativeIDs(res.Initiatives))

	// OPEN is the enum's zero value: an unset status lists it.
	res, err = qs.InitiativesByStatus(f.ctx, &types.QueryInitiativesByStatusRequest{})
	require.NoError(t, err)
	require.Equal(t, []uint64{1}, initiativeIDs(res.Initiatives))

	res, err = qs.InitiativesByStatus(f.ctx, &types.QueryInitiativesByStatusRequest{
		Status: iniSubmitted, Pagination: &query.PageRequest{Limit: 1, CountTotal: true},
	})
	require.NoError(t, err)
	require.Equal(t, []uint64{2}, initiativeIDs(res.Initiatives))
	require.NotEmpty(t, res.Pagination.NextKey)

	res, err = qs.InitiativesByStatus(f.ctx, &types.QueryInitiativesByStatusRequest{Status: types.InitiativeStatus_INITIATIVE_STATUS_CLOSED})
	require.NoError(t, err)
	require.Empty(t, res.Initiatives)

	_, err = qs.InitiativesByStatus(f.ctx, &types.QueryInitiativesByStatusRequest{Status: types.InitiativeStatus(99)})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "unknown initiative status 99"))
	_, err = qs.InitiativesByStatus(f.ctx, nil)
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "invalid request"))
}

func TestInitiativesByTag(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	putInitiative(t, f, 1, iniOpen, func(i *types.Initiative) { i.Tags = []string{"golang", "docs"} })
	putInitiative(t, f, 2, iniAssigned, func(i *types.Initiative) { i.Tags = []string{"docs"} })
	putInitiative(t, f, 3, iniOpen, func(i *types.Initiative) { i.Tags = []string{"golang-tools"} })
	putInitiative(t, f, 4, iniOpen, nil)

	res, err := qs.InitiativesByTag(f.ctx, &types.QueryInitiativesByTagRequest{Tag: "docs"})
	require.NoError(t, err)
	require.Equal(t, []uint64{1, 2}, initiativeIDs(res.Initiatives))

	// Exact match: "golang" is not "golang-tools".
	res, err = qs.InitiativesByTag(f.ctx, &types.QueryInitiativesByTagRequest{Tag: "golang"})
	require.NoError(t, err)
	require.Equal(t, []uint64{1}, initiativeIDs(res.Initiatives))

	res, err = qs.InitiativesByTag(f.ctx, &types.QueryInitiativesByTagRequest{
		Tag: "docs", Statuses: []types.InitiativeStatus{iniAssigned},
	})
	require.NoError(t, err)
	require.Equal(t, []uint64{2}, initiativeIDs(res.Initiatives))

	res, err = qs.InitiativesByTag(f.ctx, &types.QueryInitiativesByTagRequest{
		Tag: "docs", SortBy: "id", Pagination: &query.PageRequest{Reverse: true},
	})
	require.NoError(t, err)
	require.Equal(t, []uint64{2, 1}, initiativeIDs(res.Initiatives))

	res, err = qs.InitiativesByTag(f.ctx, &types.QueryInitiativesByTagRequest{Tag: "rust"})
	require.NoError(t, err)
	require.Empty(t, res.Initiatives)

	_, err = qs.InitiativesByTag(f.ctx, &types.QueryInitiativesByTagRequest{})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "tag cannot be empty"))
	_, err = qs.InitiativesByTag(f.ctx, &types.QueryInitiativesByTagRequest{Tag: "docs", Statuses: []types.InitiativeStatus{42}})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "unknown initiative status 42"))
	_, err = qs.InitiativesByTag(f.ctx, nil)
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "invalid request"))
}

func TestProjectsByTag(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	put := func(id uint64, st types.ProjectStatus, tags ...string) {
		p := createProjectForCouncil(f.keeper, f.ctx, id, "commons", st)
		p.Tags = tags
		require.NoError(t, f.keeper.Project.Set(f.ctx, id, p))
	}
	put(1, projProposed, "docs")
	put(2, projActive, "docs", "golang")
	put(3, projActive, "golang")
	put(4, projActive)

	res, err := qs.ProjectsByTag(f.ctx, &types.QueryProjectsByTagRequest{Tag: "docs"})
	require.NoError(t, err)
	require.Equal(t, []uint64{1, 2}, projectIDs(res.Projects))

	res, err = qs.ProjectsByTag(f.ctx, &types.QueryProjectsByTagRequest{Tag: "docs", Statuses: []types.ProjectStatus{projActive}})
	require.NoError(t, err)
	require.Equal(t, []uint64{2}, projectIDs(res.Projects))

	// PROPOSED is the zero value and still filters when named.
	res, err = qs.ProjectsByTag(f.ctx, &types.QueryProjectsByTagRequest{Tag: "docs", Statuses: []types.ProjectStatus{projProposed}})
	require.NoError(t, err)
	require.Equal(t, []uint64{1}, projectIDs(res.Projects))

	_, err = qs.ProjectsByTag(f.ctx, &types.QueryProjectsByTagRequest{})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "tag cannot be empty"))
	_, err = qs.ProjectsByTag(f.ctx, &types.QueryProjectsByTagRequest{Tag: "docs", Statuses: []types.ProjectStatus{42}})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "unknown project status 42"))
	_, err = qs.ProjectsByTag(f.ctx, &types.QueryProjectsByTagRequest{Tag: "docs", SortBy: "bogus"})
	require.Error(t, err)
}

func TestInitiativesOfferedTo(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	now := f.ctx.BlockTime().Unix()
	offer := func(to string, expires int64) func(*types.Initiative) {
		return func(i *types.Initiative) { i.OfferedTo, i.OfferExpiresAt = to, expires }
	}
	putInitiative(t, f, 1, iniOpen, offer("learner", now+100))
	putInitiative(t, f, 2, iniOpen, offer("learner", now)) // lapsed
	putInitiative(t, f, 3, iniOpen, offer("other", now+100))
	putInitiative(t, f, 4, iniOpen, nil)
	putInitiative(t, f, 5, iniAssigned, offer("learner", now+100)) // not OPEN: no offer

	res, err := qs.InitiativesOfferedTo(f.ctx, &types.QueryInitiativesOfferedToRequest{Member: "learner"})
	require.NoError(t, err)
	require.Equal(t, []uint64{1}, initiativeIDs(res.Initiatives))

	_, err = qs.InitiativesOfferedTo(f.ctx, &types.QueryInitiativesOfferedToRequest{})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "member cannot be empty"))

	// An initiative reserved by a live offer is not available to everyone.
	avail, err := qs.AvailableInitiatives(f.ctx, &types.QueryAvailableInitiativesRequest{})
	require.NoError(t, err)
	require.Equal(t, []uint64{2, 4}, initiativeIDs(avail.Initiatives))
}

func TestProjectsByAdmin(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	put := func(id uint64, st types.ProjectStatus, admins, invited []string) {
		p := createProjectForCouncil(f.keeper, f.ctx, id, "commons", st)
		p.Admins, p.InvitedAdmins = admins, invited
		require.NoError(t, f.keeper.Project.Set(f.ctx, id, p))
	}
	put(1, projActive, []string{"helper"}, nil)
	put(2, projProposed, []string{"other", "helper"}, []string{"guest"})
	put(3, projActive, nil, []string{"helper"})

	res, err := qs.ProjectsByAdmin(f.ctx, &types.QueryProjectsByAdminRequest{Admin: "helper"})
	require.NoError(t, err)
	require.Equal(t, []uint64{1, 2}, projectIDs(res.Projects))
	res, err = qs.ProjectsByAdmin(f.ctx, &types.QueryProjectsByAdminRequest{Admin: "helper", Statuses: []types.ProjectStatus{projProposed}})
	require.NoError(t, err)
	require.Equal(t, []uint64{2}, projectIDs(res.Projects))
	res, err = qs.ProjectsByAdmin(f.ctx, &types.QueryProjectsByAdminRequest{Admin: "helper", Invited: true})
	require.NoError(t, err)
	require.Equal(t, []uint64{3}, projectIDs(res.Projects))

	_, err = qs.ProjectsByAdmin(f.ctx, &types.QueryProjectsByAdminRequest{})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "admin cannot be empty"))
}

// The status filter added to the existing filtered lists.
func TestFilteredListsTakeStatuses(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	createProjectForCouncil(f.keeper, f.ctx, 1, "commons", projProposed)
	createProjectForCouncil(f.keeper, f.ctx, 2, "commons", projActive)
	createProjectForCouncil(f.keeper, f.ctx, 3, "technical", projActive)

	byCouncil, err := qs.ProjectsByCouncil(f.ctx, &types.QueryProjectsByCouncilRequest{Council: "commons", Statuses: []types.ProjectStatus{projActive}})
	require.NoError(t, err)
	require.Equal(t, []uint64{2}, projectIDs(byCouncil.Projects))

	byCreator, err := qs.ProjectsByCreator(f.ctx, &types.QueryProjectsByCreatorRequest{Creator: "creator", Statuses: []types.ProjectStatus{projProposed}})
	require.NoError(t, err)
	require.Equal(t, []uint64{1}, projectIDs(byCreator.Projects))

	both, err := qs.ProjectsByCreator(f.ctx, &types.QueryProjectsByCreatorRequest{Creator: "creator", Statuses: []types.ProjectStatus{projProposed, projActive}})
	require.NoError(t, err)
	require.Equal(t, []uint64{1, 2, 3}, projectIDs(both.Projects))

	_, err = qs.ProjectsByCouncil(f.ctx, &types.QueryProjectsByCouncilRequest{Council: "commons", Statuses: []types.ProjectStatus{42}})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "unknown project status 42"))

	putInitiative(t, f, 1, iniOpen, func(i *types.Initiative) { i.ProjectId = 7; i.Creator = "maker" })
	putInitiative(t, f, 2, iniSubmitted, func(i *types.Initiative) { i.ProjectId = 7; i.Creator = "maker"; i.Assignee = "worker" })
	putInitiative(t, f, 3, iniAssigned, func(i *types.Initiative) { i.ProjectId = 7; i.Creator = "maker"; i.Assignee = "worker" })

	byProject, err := qs.InitiativesByProject(f.ctx, &types.QueryInitiativesByProjectRequest{ProjectId: 7, Statuses: []types.InitiativeStatus{iniOpen}})
	require.NoError(t, err)
	require.Len(t, byProject.Initiatives, 1)
	require.Equal(t, uint64(1), byProject.Initiatives[0].Id)

	byAssignee, err := qs.InitiativesByAssignee(f.ctx, &types.QueryInitiativesByAssigneeRequest{Assignee: "worker", Statuses: []types.InitiativeStatus{iniSubmitted}})
	require.NoError(t, err)
	require.Equal(t, []uint64{2}, initiativeIDs(byAssignee.Initiatives))

	byIniCreator, err := qs.InitiativesByCreator(f.ctx, &types.QueryInitiativesByCreatorRequest{Creator: "maker", Statuses: []types.InitiativeStatus{iniSubmitted, iniAssigned}})
	require.NoError(t, err)
	require.Equal(t, []uint64{2, 3}, initiativeIDs(byIniCreator.Initiatives))

	_, err = qs.InitiativesByProject(f.ctx, &types.QueryInitiativesByProjectRequest{ProjectId: 7, Statuses: []types.InitiativeStatus{42}})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "unknown initiative status 42"))
}

func TestEscrowsByFunder(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.InitiativeBountyReclaimDelay = 10
	params.ReviewBountyReclaimDelay = 10
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	height := f.ctx.BlockHeight()

	// Initiative 1 is OPEN, 2 is ASSIGNED; 3 has no contribution from funder.
	putInitiative(t, f, 1, iniOpen, nil)
	putInitiative(t, f, 2, iniAssigned, nil)
	putInitiative(t, f, 3, iniOpen, nil)
	matured := height - 10
	fresh := height

	for id, contributions := range map[uint64][]types.InitiativeBountyContribution{
		1: {{Funder: "funder", Amount: math.NewInt(5), FundedAt: matured}, {Funder: "other", Amount: math.NewInt(9), FundedAt: matured}},
		2: {{Funder: "funder", Amount: math.NewInt(7), FundedAt: matured}},
		3: {{Funder: "other", Amount: math.NewInt(1), FundedAt: matured}},
	} {
		require.NoError(t, f.keeper.InitiativeBounty.Set(f.ctx, id, types.InitiativeBounty{InitiativeId: id, Amount: math.NewInt(1), Contributions: contributions}))
	}
	bounties, err := qs.InitiativeBountiesByFunder(f.ctx, &types.QueryInitiativeBountiesByFunderRequest{Funder: "funder"})
	require.NoError(t, err)
	require.Len(t, bounties.Bounties, 2)
	require.Equal(t, uint64(1), bounties.Bounties[0].InitiativeId)
	require.Equal(t, "funder", bounties.Bounties[0].Contribution.Funder)
	require.Equal(t, math.NewInt(5), bounties.Bounties[0].Contribution.Amount)
	require.True(t, bounties.Bounties[0].Contribution.Reclaimable)
	// Assigned work is not reclaimable, however old the contribution.
	require.Equal(t, uint64(2), bounties.Bounties[1].InitiativeId)
	require.False(t, bounties.Bounties[1].Contribution.Reclaimable)

	// The list agrees with the per-initiative query.
	one, err := qs.InitiativeBounty(f.ctx, &types.QueryInitiativeBountyRequest{InitiativeId: 1})
	require.NoError(t, err)
	require.Equal(t, one.ReclaimStatus[0], bounties.Bounties[0].Contribution)

	paged, err := qs.InitiativeBountiesByFunder(f.ctx, &types.QueryInitiativeBountiesByFunderRequest{Funder: "funder", Pagination: &query.PageRequest{Limit: 1}})
	require.NoError(t, err)
	require.Len(t, paged.Bounties, 1)
	require.Equal(t, uint64(2), paged.Pagination.Total)
	require.NotEmpty(t, paged.Pagination.NextKey)

	// pagination.reverse lists the newest initiative first.
	reversed, err := qs.InitiativeBountiesByFunder(f.ctx, &types.QueryInitiativeBountiesByFunderRequest{Funder: "funder", Pagination: &query.PageRequest{Reverse: true}})
	require.NoError(t, err)
	require.Len(t, reversed.Bounties, 2)
	require.Equal(t, uint64(2), reversed.Bounties[0].InitiativeId)
	require.Equal(t, uint64(1), reversed.Bounties[1].InitiativeId)

	none, err := qs.InitiativeBountiesByFunder(f.ctx, &types.QueryInitiativeBountiesByFunderRequest{Funder: "nobody"})
	require.NoError(t, err)
	require.Empty(t, none.Bounties)
	_, err = qs.InitiativeBountiesByFunder(f.ctx, &types.QueryInitiativeBountiesByFunderRequest{})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "funder cannot be empty"))

	// Sponsorships: same rules, SPARK side.
	require.NoError(t, f.keeper.InitiativeSponsorship.Set(f.ctx, 1, types.InitiativeSponsorship{
		InitiativeId: 1, Amount: math.NewInt(3), TreasuryAmount: math.ZeroInt(),
		Contributions: []types.SponsorshipContribution{{Sponsor: "funder", Amount: math.NewInt(3), FundedAt: fresh}},
	}))
	require.NoError(t, f.keeper.InitiativeSponsorship.Set(f.ctx, 3, types.InitiativeSponsorship{
		InitiativeId: 3, Amount: math.NewInt(4), TreasuryAmount: math.ZeroInt(),
		Contributions: []types.SponsorshipContribution{{Sponsor: "other", Amount: math.NewInt(4), FundedAt: matured}},
	}))
	sponsored, err := qs.InitiativeSponsorshipsBySponsor(f.ctx, &types.QueryInitiativeSponsorshipsBySponsorRequest{Sponsor: "funder"})
	require.NoError(t, err)
	require.Len(t, sponsored.Sponsorships, 1)
	require.Equal(t, uint64(1), sponsored.Sponsorships[0].InitiativeId)
	require.Equal(t, math.NewInt(3), sponsored.Sponsorships[0].Contribution.Amount)
	// OPEN, but the delay has not elapsed.
	require.False(t, sponsored.Sponsorships[0].Contribution.Reclaimable)
	require.Equal(t, fresh+10, sponsored.Sponsorships[0].Contribution.ReclaimableAtHeight)
	// Two contributions of the member on one initiative are both listed,
	// and reverse turns the whole list.
	require.NoError(t, f.keeper.InitiativeSponsorship.Set(f.ctx, 2, types.InitiativeSponsorship{
		InitiativeId: 2, Amount: math.NewInt(9), TreasuryAmount: math.ZeroInt(),
		Contributions: []types.SponsorshipContribution{
			{Sponsor: "funder", Amount: math.NewInt(4), FundedAt: matured},
			{Sponsor: "funder", Amount: math.NewInt(5), FundedAt: matured},
		},
	}))
	sponsoredRev, err := qs.InitiativeSponsorshipsBySponsor(f.ctx, &types.QueryInitiativeSponsorshipsBySponsorRequest{Sponsor: "funder", Pagination: &query.PageRequest{Reverse: true}})
	require.NoError(t, err)
	require.Len(t, sponsoredRev.Sponsorships, 3)
	require.Equal(t, uint64(2), sponsoredRev.Sponsorships[0].InitiativeId)
	require.Equal(t, math.NewInt(5), sponsoredRev.Sponsorships[0].Contribution.Amount)
	require.Equal(t, uint64(1), sponsoredRev.Sponsorships[2].InitiativeId)
	_, err = qs.InitiativeSponsorshipsBySponsor(f.ctx, &types.QueryInitiativeSponsorshipsBySponsorRequest{})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "sponsor cannot be empty"))

	// Review bounties: a committed escrow is never reclaimable.
	require.NoError(t, f.keeper.ReviewBounty.Set(f.ctx, 1, types.ReviewBounty{
		InitiativeId: 1, Amount: math.NewInt(2),
		Contributions: []types.ReviewBountyContribution{{Funder: "funder", Amount: math.NewInt(2), FundedAt: matured}},
	}))
	require.NoError(t, f.keeper.ReviewBounty.Set(f.ctx, 2, types.ReviewBounty{
		InitiativeId: 2, Amount: math.NewInt(6), Committed: true,
		Contributions: []types.ReviewBountyContribution{{Funder: "funder", Amount: math.NewInt(6), FundedAt: matured}},
	}))
	review, err := qs.ReviewBountiesByFunder(f.ctx, &types.QueryReviewBountiesByFunderRequest{Funder: "funder"})
	require.NoError(t, err)
	require.Len(t, review.Bounties, 2)
	require.True(t, review.Bounties[0].Contribution.Reclaimable)
	require.False(t, review.Bounties[1].Contribution.Reclaimable)
	reviewRev, err := qs.ReviewBountiesByFunder(f.ctx, &types.QueryReviewBountiesByFunderRequest{Funder: "funder", Pagination: &query.PageRequest{Reverse: true}})
	require.NoError(t, err)
	require.Len(t, reviewRev.Bounties, 2)
	require.Equal(t, uint64(2), reviewRev.Bounties[0].InitiativeId)
	_, err = qs.ReviewBountiesByFunder(f.ctx, &types.QueryReviewBountiesByFunderRequest{})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "funder cannot be empty"))
}

func TestProjectListFilters(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	put := func(id uint64, st types.ProjectStatus, cat string, permissionless bool) {
		p := createProjectForCouncil(f.keeper, f.ctx, id, "commons", st)
		p.CategoryName = cat
		p.Permissionless = permissionless
		require.NoError(t, f.keeper.Project.Set(f.ctx, id, p))
	}
	const (
		infra    = types.ProjectCategoryInfrastructure
		research = types.ProjectCategoryResearch
		any      = types.ProjectOriginFilter_PROJECT_ORIGIN_FILTER_ANY
		open     = types.ProjectOriginFilter_PROJECT_ORIGIN_FILTER_PERMISSIONLESS
		budgeted = types.ProjectOriginFilter_PROJECT_ORIGIN_FILTER_BUDGETED
	)
	put(1, projProposed, infra, false)
	put(2, projActive, infra, true)
	put(3, projActive, research, false)
	put(4, projActive, research, true)

	list := func(req *types.QueryAllProjectRequest) []uint64 {
		res, err := qs.ListProject(f.ctx, req)
		require.NoError(t, err)
		return projectIDs(res.Project)
	}
	require.Equal(t, []uint64{1, 2, 3, 4}, list(&types.QueryAllProjectRequest{}))
	require.Equal(t, []uint64{1, 2}, list(&types.QueryAllProjectRequest{Categories: []string{infra}}))
	require.Equal(t, []uint64{3, 4}, list(&types.QueryAllProjectRequest{Categories: []string{research}}))
	require.Equal(t, []uint64{2, 4}, list(&types.QueryAllProjectRequest{Origin: open}))
	require.Equal(t, []uint64{1, 3}, list(&types.QueryAllProjectRequest{Origin: budgeted}))
	require.Equal(t, []uint64{3}, list(&types.QueryAllProjectRequest{
		Statuses: []types.ProjectStatus{projActive}, Categories: []string{research}, Origin: budgeted,
	}))
	// A filtered list pages by offset.
	res, err := qs.ListProject(f.ctx, &types.QueryAllProjectRequest{Origin: open, Pagination: &query.PageRequest{Limit: 1}})
	require.NoError(t, err)
	require.Equal(t, []uint64{2}, projectIDs(res.Project))
	require.Equal(t, "1", string(res.Pagination.NextKey))

	// Names are matched in any case; one no project carries matches nothing.
	require.Equal(t, []uint64{3, 4}, list(&types.QueryAllProjectRequest{Categories: []string{" Research "}}))
	require.Empty(t, list(&types.QueryAllProjectRequest{Categories: []string{"zenith"}}))
	_, err = qs.ListProject(f.ctx, &types.QueryAllProjectRequest{Origin: 42})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "unknown project origin filter 42"))

	byCouncil, err := qs.ProjectsByCouncil(f.ctx, &types.QueryProjectsByCouncilRequest{
		Council: "commons", Categories: []string{infra}, Origin: open,
	})
	require.NoError(t, err)
	require.Equal(t, []uint64{2}, projectIDs(byCouncil.Projects))
	byCreator, err := qs.ProjectsByCreator(f.ctx, &types.QueryProjectsByCreatorRequest{Creator: "creator", Origin: any, Categories: []string{research}})
	require.NoError(t, err)
	require.Equal(t, []uint64{3, 4}, projectIDs(byCreator.Projects))
}

func TestInitiativeListFilters(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	const (
		apprentice = types.InitiativeTier_INITIATIVE_TIER_APPRENTICE
		expert     = types.InitiativeTier_INITIATIVE_TIER_EXPERT
		feature    = types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE
		docs       = types.InitiativeCategory_INITIATIVE_CATEGORY_DOCUMENTATION
	)
	put := func(id uint64, st types.InitiativeStatus, tier types.InitiativeTier, cat types.InitiativeCategory) {
		putInitiative(t, f, id, st, func(i *types.Initiative) { i.ProjectId = 7; i.Tier = tier; i.Category = cat })
	}
	put(1, iniOpen, apprentice, feature)
	put(2, iniOpen, expert, docs)
	put(3, iniAssigned, expert, feature)
	put(4, iniOpen, apprentice, docs)

	list := func(req *types.QueryAllInitiativeRequest) []uint64 {
		res, err := qs.ListInitiative(f.ctx, req)
		require.NoError(t, err)
		return initiativeIDs(res.Initiative)
	}
	// APPRENTICE and FEATURE are zero values and still filter when named.
	require.Equal(t, []uint64{1, 4}, list(&types.QueryAllInitiativeRequest{Tiers: []types.InitiativeTier{apprentice}}))
	require.Equal(t, []uint64{1, 3}, list(&types.QueryAllInitiativeRequest{Categories: []types.InitiativeCategory{feature}}))
	require.Equal(t, []uint64{2}, list(&types.QueryAllInitiativeRequest{
		Statuses: []types.InitiativeStatus{iniOpen}, Tiers: []types.InitiativeTier{expert}, Categories: []types.InitiativeCategory{docs},
	}))
	_, err := qs.ListInitiative(f.ctx, &types.QueryAllInitiativeRequest{Tiers: []types.InitiativeTier{42}})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "unknown initiative tier 42"))
	_, err = qs.ListInitiative(f.ctx, &types.QueryAllInitiativeRequest{Categories: []types.InitiativeCategory{42}})
	require.ErrorIs(t, err, status.Error(codes.InvalidArgument, "unknown initiative category 42"))

	// AvailableInitiatives reads the status index and takes the same filters.
	avail, err := qs.AvailableInitiatives(f.ctx, &types.QueryAvailableInitiativesRequest{})
	require.NoError(t, err)
	require.Equal(t, []uint64{1, 2, 4}, initiativeIDs(avail.Initiatives))
	avail, err = qs.AvailableInitiatives(f.ctx, &types.QueryAvailableInitiativesRequest{Tiers: []types.InitiativeTier{apprentice}, Categories: []types.InitiativeCategory{docs}})
	require.NoError(t, err)
	require.Equal(t, []uint64{4}, initiativeIDs(avail.Initiatives))
	// An OPEN initiative missing from the index is not listed: the index is
	// the source of truth for this query.
	createInitiativeForAssignee(f.keeper, f.ctx, 9, "", iniOpen)
	avail, err = qs.AvailableInitiatives(f.ctx, &types.QueryAvailableInitiativesRequest{})
	require.NoError(t, err)
	require.Equal(t, []uint64{1, 2, 4}, initiativeIDs(avail.Initiatives))

	byProject, err := qs.InitiativesByProject(f.ctx, &types.QueryInitiativesByProjectRequest{ProjectId: 7, Tiers: []types.InitiativeTier{expert}})
	require.NoError(t, err)
	require.Len(t, byProject.Initiatives, 2)
}
