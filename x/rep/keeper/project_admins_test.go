package keeper_test

import (
	"context"
	"testing"
	"time"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// adminFixture is an ACTIVE budget-backed project of the Technical Council
// with a creator, three other active members and one open initiative.
type adminFixture struct {
	*fixture
	ms                             types.MsgServer
	creator, helper, worker, other sdk.AccAddress
	technicalOps                   sdk.AccAddress
	projectID, initID              uint64
}

func newAdminFixture(t *testing.T) *adminFixture {
	t.Helper()
	af := &adminFixture{
		creator:      sdk.AccAddress([]byte("admin-creator_____")),
		helper:       sdk.AccAddress([]byte("admin-helper______")),
		worker:       sdk.AccAddress([]byte("admin-worker______")),
		other:        sdk.AccAddress([]byte("admin-other_______")),
		technicalOps: sdk.AccAddress([]byte("admin-tech-ops____")),
	}
	// Only the Technical Operations Committee seat has committee standing,
	// and only on its own council.
	af.fixture = initFixture(t, WithAuthorizationPolicy(func(addr sdk.AccAddress, council, committee string) bool {
		return addr.Equals(af.technicalOps) && council == "technical" && committee == "operations"
	}))
	for _, addr := range []sdk.AccAddress{af.creator, af.helper, af.worker, af.other, af.technicalOps} {
		setupMemberWithStatus(t, af.fixture, addr, types.MemberStatus_MEMBER_STATUS_ACTIVE, types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
		require.NoError(t, af.keeper.MintDREAM(af.ctx, addr, math.NewInt(1_000_000_000)))
	}
	af.ms = keeper.NewMsgServerImpl(af.keeper)

	var err error
	af.projectID, err = af.keeper.CreateProject(af.ctx, af.creator, "Aurora", "d", []string{"backend"},
		types.ProjectCategoryInfrastructure, "technical", math.NewInt(100_000_000), math.ZeroInt(), false)
	require.NoError(t, err)
	require.NoError(t, af.keeper.ApproveProject(af.ctx, af.projectID, af.technicalOps, math.NewInt(100_000_000), math.ZeroInt()))

	af.initID = af.createInitiative(t, af.creator, "")
	return af
}

func (af *adminFixture) createInitiative(t *testing.T, by sdk.AccAddress, offerTo string) uint64 {
	t.Helper()
	res, err := af.ms.CreateInitiative(af.ctx, &types.MsgCreateInitiative{
		Creator: by.String(), ProjectId: af.projectID, Title: "Task", Description: "d", Tags: []string{"backend"},
		Budget: keeper.PtrInt(math.NewInt(1_000_000)), OfferTo: offerTo,
	})
	require.NoError(t, err)
	return res.InitiativeId
}

func (af *adminFixture) project(t *testing.T) types.Project {
	t.Helper()
	p, err := af.keeper.GetProject(af.ctx, af.projectID)
	require.NoError(t, err)
	return p
}

func (af *adminFixture) setAdmins(by sdk.AccAddress, admins ...sdk.AccAddress) error {
	list := make([]string, len(admins))
	for i, a := range admins {
		list[i] = a.String()
	}
	_, err := af.ms.SetProjectAdmins(af.ctx, &types.MsgSetProjectAdmins{Creator: by.String(), ProjectId: af.projectID, Admins: list})
	return err
}

func (af *adminFixture) accept(by sdk.AccAddress) error {
	_, err := af.ms.AcceptProjectAdmin(af.ctx, &types.MsgAcceptProjectAdmin{Creator: by.String(), ProjectId: af.projectID})
	return err
}

func (af *adminFixture) assign(by, to sdk.AccAddress, initID uint64) (bool, error) {
	res, err := af.ms.AssignInitiative(af.ctx, &types.MsgAssignInitiative{Creator: by.String(), InitiativeId: initID, Assignee: to.String()})
	if err != nil {
		return false, err
	}
	return res.Offered, nil
}

func TestProjectAdminsLifecycle(t *testing.T) {
	af := newAdminFixture(t)

	// Only the creator names admins, and only valid ones.
	require.ErrorIs(t, af.setAdmins(af.helper, af.helper), types.ErrUnauthorized)
	require.ErrorIs(t, af.setAdmins(af.creator, af.creator), types.ErrInvalidProjectAdmins)
	require.ErrorIs(t, af.setAdmins(af.creator, af.helper, af.helper), types.ErrInvalidProjectAdmins)
	require.ErrorIs(t, af.setAdmins(af.creator, sdk.AccAddress([]byte("not-a-member______"))), types.ErrInvalidProjectAdmins)
	six := make([]sdk.AccAddress, types.MaxProjectAdmins+1)
	for i := range six {
		six[i] = sdk.AccAddress([]byte{byte('a' + i), 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19})
	}
	require.ErrorIs(t, af.setAdmins(af.creator, six...), types.ErrInvalidProjectAdmins)

	// A named member is invited: no power and no conflict until they accept.
	require.NoError(t, af.setAdmins(af.creator, af.helper, af.other))
	p := af.project(t)
	require.Empty(t, p.Admins)
	require.Equal(t, []string{af.helper.String(), af.other.String()}, p.InvitedAdmins)
	_, err := af.ms.CreateInitiative(af.ctx, &types.MsgCreateInitiative{
		Creator: af.helper.String(), ProjectId: af.projectID, Title: "T", Tags: []string{"backend"},
		Budget: keeper.PtrInt(math.NewInt(1_000_000)),
	})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	initiative, err := af.keeper.GetInitiative(af.ctx, af.initID)
	require.NoError(t, err)
	require.False(t, af.keeper.IsAffiliatedWithProject(af.ctx, initiative, af.helper.String()))

	require.ErrorIs(t, af.accept(af.worker), types.ErrNotProjectAdmin)
	require.NoError(t, af.accept(af.helper))
	p = af.project(t)
	require.Equal(t, []string{af.helper.String()}, p.Admins)
	require.Equal(t, []string{af.other.String()}, p.InvitedAdmins)

	// An admin runs the project's work...
	adminInit := af.createInitiative(t, af.helper, "")
	offered, err := af.assign(af.helper, af.worker, adminInit)
	require.NoError(t, err)
	require.True(t, offered)
	_, err = af.ms.UpdateProject(af.ctx, &types.MsgUpdateProject{
		Creator: af.helper.String(), ProjectId: af.projectID, Name: "Aurora II", Description: "new", Tags: []string{"backend"},
		Milestones: []string{"draft"},
	})
	require.NoError(t, err)
	p = af.project(t)
	require.Equal(t, "Aurora II", p.Name)
	require.Equal(t, []string{"draft"}, p.Milestones)
	require.Equal(t, af.ctx.BlockHeight(), p.TextUpdatedAt)
	_, err = af.ms.CloseInitiative(af.ctx, &types.MsgCloseInitiative{Creator: af.helper.String(), InitiativeId: adminInit, Reason: "dropped"})
	require.NoError(t, err)

	// ...but not the project itself: admins, council, category and
	// withdrawal stay with the creator.
	require.ErrorIs(t, af.setAdmins(af.helper, af.helper, af.worker), types.ErrUnauthorized)
	_, err = af.ms.CancelProject(af.ctx, &types.MsgCancelProject{Creator: af.helper.String(), ProjectId: af.projectID, Reason: "no"})
	require.Error(t, err)

	// ...and is an insider wherever the creator is.
	require.True(t, af.keeper.IsAffiliatedWithProject(af.ctx, initiative, af.helper.String()))
	require.True(t, keeper.IsSelfAssigned(initiative, p, af.helper.String()))
	require.Contains(t, keeper.InitiativeAffiliates(initiative, p), af.helper.String())
	submitted := initiative
	submitted.Assignee, submitted.Status = af.worker.String(), types.InitiativeStatus_INITIATIVE_STATUS_SUBMITTED
	require.NoError(t, af.keeper.UpdateInitiative(af.ctx, submitted))
	_, err = af.ms.ApproveInitiative(af.ctx, &types.MsgApproveInitiative{Creator: af.helper.String(), InitiativeId: af.initID, Approved: true})
	require.ErrorIs(t, err, types.ErrConflictOfInterest)

	// A stranger still cannot update or commission.
	_, err = af.ms.UpdateProject(af.ctx, &types.MsgUpdateProject{Creator: af.worker.String(), ProjectId: af.projectID, Name: "x"})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	// Updates are checked like proposals.
	_, err = af.ms.UpdateProject(af.ctx, &types.MsgUpdateProject{Creator: af.creator.String(), ProjectId: af.projectID, Name: " "})
	require.ErrorIs(t, err, types.ErrInvalidProjectField)
	_, err = af.ms.UpdateProject(af.ctx, &types.MsgUpdateProject{Creator: af.creator.String(), ProjectId: af.projectID, Name: "x", Tags: []string{"no-such-tag"}})
	require.ErrorIs(t, err, types.ErrTagNotRegistered)

	// Rewriting the list keeps accepted admins, invites new names and drops
	// the rest.
	require.NoError(t, af.setAdmins(af.creator, af.helper, af.worker))
	p = af.project(t)
	require.Equal(t, []string{af.helper.String()}, p.Admins)
	require.Equal(t, []string{af.worker.String()}, p.InvitedAdmins)

	// Declining and stepping down.
	resign := af.resign
	require.ErrorIs(t, resign(af.other), types.ErrNotProjectAdmin)
	require.NoError(t, resign(af.worker))
	require.NoError(t, resign(af.helper))
	p = af.project(t)
	require.Empty(t, p.Admins)
	require.Empty(t, p.InvitedAdmins)
	_, err = af.ms.UpdateProject(af.ctx, &types.MsgUpdateProject{Creator: af.helper.String(), ProjectId: af.projectID, Name: "x"})
	require.ErrorIs(t, err, types.ErrUnauthorized)
}

// A member who holds open work of the project took it as an outsider and
// cannot become the party that hands that work out.
func TestProjectAdminCannotAcceptWhileHoldingWork(t *testing.T) {
	af := newAdminFixture(t)
	_, err := af.assign(af.worker, af.worker, af.initID)
	require.NoError(t, err)
	require.NoError(t, af.setAdmins(af.creator, af.worker))
	require.ErrorIs(t, af.accept(af.worker), types.ErrAdminHoldsProjectWork)
	_, err = af.ms.UnassignInitiative(af.ctx, &types.MsgUnassignInitiative{Creator: af.worker.String(), InitiativeId: af.initID, Reason: "stepping up"})
	require.NoError(t, err)
	require.NoError(t, af.accept(af.worker))
}

func TestInitiativeOffers(t *testing.T) {
	af := newAdminFixture(t)
	initiative := func(id uint64) types.Initiative {
		in, err := af.keeper.GetInitiative(af.ctx, id)
		require.NoError(t, err)
		return in
	}

	// A stranger cannot offer somebody else's project's work.
	_, err := af.assign(af.other, af.worker, af.initID)
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// The creator's assignment of another member is an offer: nothing is
	// assigned and the member's slots are untouched.
	offered, err := af.assign(af.creator, af.worker, af.initID)
	require.NoError(t, err)
	require.True(t, offered)
	in := initiative(af.initID)
	require.Equal(t, types.InitiativeStatus_INITIATIVE_STATUS_OPEN, in.Status)
	require.Empty(t, in.Assignee)
	require.Equal(t, af.worker.String(), in.OfferedTo)
	require.Equal(t, af.ctx.BlockTime().Unix()+types.InitiativeOfferTTL, in.OfferExpiresAt)

	// Reserved: nobody else can take it while the offer is live.
	_, err = af.assign(af.other, af.other, af.initID)
	require.ErrorIs(t, err, types.ErrInitiativeReserved)

	// The member accepts by taking it.
	offered, err = af.assign(af.worker, af.worker, af.initID)
	require.NoError(t, err)
	require.False(t, offered)
	in = initiative(af.initID)
	require.Equal(t, types.InitiativeStatus_INITIATIVE_STATUS_ASSIGNED, in.Status)
	require.Equal(t, af.worker.String(), in.Assignee)
	require.Empty(t, in.OfferedTo)
	require.Zero(t, in.OfferExpiresAt)

	// Reserved from creation, replaced by a later offer, and free for anyone
	// once it lapses.
	second := af.createInitiative(t, af.creator, af.worker.String())
	require.Equal(t, af.worker.String(), initiative(second).OfferedTo)
	_, err = af.assign(af.creator, af.other, second)
	require.NoError(t, err)
	require.Equal(t, af.other.String(), initiative(second).OfferedTo)
	_, err = af.assign(af.worker, af.worker, second)
	require.ErrorIs(t, err, types.ErrInitiativeReserved)
	later := af.ctx.WithBlockTime(af.ctx.BlockTime().Add(time.Duration(types.InitiativeOfferTTL) * time.Second))
	_, err = af.ms.AssignInitiative(later, &types.MsgAssignInitiative{Creator: af.worker.String(), InitiativeId: second, Assignee: af.worker.String()})
	require.NoError(t, err)

	// Work goes to active members only, offered or taken.
	inactive := sdk.AccAddress([]byte("admin-inactive____"))
	setupMemberWithStatus(t, af.fixture, inactive, types.MemberStatus_MEMBER_STATUS_INACTIVE, types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	third := af.createInitiative(t, af.creator, "")
	_, err = af.assign(af.creator, inactive, third)
	require.ErrorIs(t, err, types.ErrMemberNotActive)
	_, err = af.assign(inactive, inactive, third)
	require.ErrorIs(t, err, types.ErrMemberNotActive)
	_, err = af.ms.CreateInitiative(af.ctx, &types.MsgCreateInitiative{
		Creator: af.creator.String(), ProjectId: af.projectID, Title: "T", Tags: []string{"backend"},
		Budget: keeper.PtrInt(math.NewInt(1_000_000)), OfferTo: inactive.String(),
	})
	require.ErrorIs(t, err, types.ErrMemberNotActive)
}

// The committee escape hatch belongs to the Operations Committee of the
// council the project answers to.
func TestProjectOpsStandingFollowsCouncil(t *testing.T) {
	af := newAdminFixture(t)
	// The seat is on the Technical Operations Committee and the project is
	// the Technical Council's.
	offered, err := af.assign(af.technicalOps, af.worker, af.initID)
	require.NoError(t, err)
	require.True(t, offered)
	_, err = af.assign(af.worker, af.worker, af.initID)
	require.NoError(t, err)
	_, err = af.ms.UnassignInitiative(af.ctx, &types.MsgUnassignInitiative{Creator: af.technicalOps.String(), InitiativeId: af.initID, Reason: "stalled"})
	require.NoError(t, err)

	// Re-pointed at another council, the same seat has no standing.
	p := af.project(t)
	p.Council = "ecosystem"
	require.NoError(t, af.keeper.Project.Set(af.ctx, af.projectID, p))
	_, err = af.assign(af.technicalOps, af.worker, af.initID)
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = af.ms.CloseInitiative(af.ctx, &types.MsgCloseInitiative{Creator: af.technicalOps.String(), InitiativeId: af.initID, Reason: "x"})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = af.ms.CreateInitiative(af.ctx, &types.MsgCreateInitiative{
		Creator: af.technicalOps.String(), ProjectId: af.projectID, Title: "T", Tags: []string{"backend"},
		Budget: keeper.PtrInt(math.NewInt(1_000_000)),
	})
	require.ErrorIs(t, err, types.ErrUnauthorized)
}

// A council body may name admins only for an ACTIVE project whose creator is
// no longer an active member, and only through its policy.
func TestCouncilNamesAdminsForAbandonedProject(t *testing.T) {
	af := newAdminFixture(t)
	policy := sdk.AccAddress([]byte("tech-ops-policy___"))
	otherPolicy := sdk.AccAddress([]byte("eco-ops-policy____"))
	af.commonsKeeper.IsCouncilOrCommitteePolicyFn = func(_ context.Context, addr, council, committee string) bool {
		switch addr {
		case policy.String():
			return council == "technical" && committee == "operations"
		case otherPolicy.String():
			return council == "ecosystem" && committee == "operations"
		}
		return false
	}

	// The creator is active: the body has no say.
	require.ErrorIs(t, af.setAdmins(policy, af.helper), types.ErrProjectCreatorActive)
	// A committee member is not the policy.
	require.ErrorIs(t, af.setAdmins(af.technicalOps, af.helper), types.ErrUnauthorized)

	setStatus := func(status types.MemberStatus) {
		member, err := af.keeper.Member.Get(af.ctx, af.creator.String())
		require.NoError(t, err)
		member.Status = status
		require.NoError(t, af.keeper.Member.Set(af.ctx, af.creator.String(), member))
	}
	setStatus(types.MemberStatus_MEMBER_STATUS_ZEROED)

	// Another council's committee still has no say, nor does a member.
	require.ErrorIs(t, af.setAdmins(otherPolicy, af.helper), types.ErrUnauthorized)
	require.ErrorIs(t, af.setAdmins(af.technicalOps, af.helper), types.ErrUnauthorized)

	// The project's own committee names an admin, who still has to accept.
	require.NoError(t, af.setAdmins(policy, af.helper))
	project := af.project(t)
	require.Empty(t, project.Admins)
	require.Equal(t, []string{af.helper.String()}, project.InvitedAdmins)
	require.NoError(t, af.accept(af.helper))
	require.Equal(t, []string{af.helper.String()}, af.project(t).Admins)

	// The new admin runs the project.
	_, err := af.ms.UpdateProject(af.ctx, &types.MsgUpdateProject{
		Creator: af.helper.String(), ProjectId: af.projectID, Name: "Aurora II", Description: "d", Tags: []string{"backend"},
	})
	require.NoError(t, err)

	// The body cannot edit the project itself.
	_, err = af.ms.UpdateProject(af.ctx, &types.MsgUpdateProject{
		Creator: policy.String(), ProjectId: af.projectID, Name: "Zenith", Description: "d", Tags: []string{"backend"},
	})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// Once the creator is active again the path is closed.
	setStatus(types.MemberStatus_MEMBER_STATUS_ACTIVE)
	require.ErrorIs(t, af.setAdmins(policy), types.ErrProjectCreatorActive)
	require.NoError(t, af.setAdmins(af.creator))
	require.Empty(t, af.project(t).Admins)
}

// A PROPOSED project is not recovered: nothing is funded and it expires.
func TestCouncilCannotNameAdminsForProposal(t *testing.T) {
	af := newAdminFixture(t)
	policy := sdk.AccAddress([]byte("tech-ops-policy___"))
	af.commonsKeeper.IsCouncilOrCommitteePolicyFn = func(_ context.Context, addr, council, committee string) bool {
		return addr == policy.String() && council == "technical" && committee == "operations"
	}
	proposed, err := af.keeper.CreateProject(af.ctx, af.creator, "Zenith", "d", []string{"backend"},
		types.ProjectCategoryInfrastructure, "technical", math.NewInt(100_000_000), math.ZeroInt(), false)
	require.NoError(t, err)
	member, err := af.keeper.Member.Get(af.ctx, af.creator.String())
	require.NoError(t, err)
	member.Status = types.MemberStatus_MEMBER_STATUS_INACTIVE
	require.NoError(t, af.keeper.Member.Set(af.ctx, af.creator.String(), member))

	_, err = af.ms.SetProjectAdmins(af.ctx, &types.MsgSetProjectAdmins{
		Creator: policy.String(), ProjectId: proposed, Admins: []string{af.helper.String()},
	})
	require.ErrorIs(t, err, types.ErrInvalidProjectStatus)
}

// Completing an initiative for its assignee, resolving a review escalation
// and disapproving submitted work are the project's own committee's, like
// every other committee power over an initiative.
func TestInitiativeCommitteePowersFollowCouncil(t *testing.T) {
	af := newAdminFixture(t)
	setStatus := func(status types.InitiativeStatus) {
		in, err := af.keeper.GetInitiative(af.ctx, af.initID)
		require.NoError(t, err)
		in.Status = status
		require.NoError(t, af.keeper.UpdateInitiative(af.ctx, in))
	}
	_, err := af.assign(af.worker, af.worker, af.initID)
	require.NoError(t, err)
	setStatus(types.InitiativeStatus_INITIATIVE_STATUS_SUBMITTED)

	complete := func() error {
		_, err := af.ms.CompleteInitiative(af.ctx, &types.MsgCompleteInitiative{Creator: af.technicalOps.String(), InitiativeId: af.initID})
		return err
	}
	resolve := func() error {
		_, err := af.ms.ResolveReviewEscalation(af.ctx, &types.MsgResolveReviewEscalation{
			Creator: af.technicalOps.String(), InitiativeId: af.initID,
			Resolution: types.ReviewEscalation_REVIEW_ESCALATION_PASSED, Reason: "x",
		})
		return err
	}
	disapprove := func() error {
		_, err := af.ms.ApproveInitiative(af.ctx, &types.MsgApproveInitiative{
			Creator: af.technicalOps.String(), InitiativeId: af.initID, Approved: false, Comments: "not delivered",
		})
		return err
	}
	setCouncil := func(council string) {
		p := af.project(t)
		p.Council = council
		require.NoError(t, af.keeper.Project.Set(af.ctx, af.projectID, p))
	}

	// Another council's project: the Technical seat has no standing.
	setCouncil("ecosystem")
	require.ErrorIs(t, complete(), types.ErrUnauthorized)
	require.ErrorIs(t, resolve(), types.ErrUnauthorized)
	require.ErrorIs(t, disapprove(), types.ErrUnauthorized)

	// Its own council's project: the seat is heard. Completion and the
	// escalation fail on the state of the work, not on standing, and the
	// disapproval closes the initiative.
	setCouncil("technical")
	err = complete()
	require.Error(t, err)
	require.NotErrorIs(t, err, types.ErrUnauthorized)
	err = resolve()
	require.Error(t, err)
	require.NotErrorIs(t, err, types.ErrUnauthorized)
	require.NoError(t, disapprove())
	in, err := af.keeper.GetInitiative(af.ctx, af.initID)
	require.NoError(t, err)
	require.Equal(t, types.InitiativeStatus_INITIATIVE_STATUS_CLOSED, in.Status)
}

// A seat on any of the three Operations Committees counts for work that
// belongs to no one council, the Ecosystem one included.
func TestIsOperationsCommitteeCoversEveryCouncil(t *testing.T) {
	for _, council := range []string{"commons", "technical", "ecosystem"} {
		seat := sdk.AccAddress([]byte("ops-seat-" + council))
		f := initFixture(t, WithAuthorizationPolicy(func(addr sdk.AccAddress, c, committee string) bool {
			return addr.Equals(seat) && c == council && committee == "operations"
		}))
		require.True(t, f.keeper.IsOperationsCommittee(f.ctx, seat), council)
		require.False(t, f.keeper.IsOperationsCommittee(f.ctx, sdk.AccAddress([]byte("no-seat"))), council)
	}
}

func (af *adminFixture) setMemberStatus(t *testing.T, addr sdk.AccAddress, status types.MemberStatus) {
	t.Helper()
	member, err := af.keeper.Member.Get(af.ctx, addr.String())
	require.NoError(t, err)
	member.Status = status
	require.NoError(t, af.keeper.Member.Set(af.ctx, addr.String(), member))
}

func (af *adminFixture) resign(by sdk.AccAddress) error {
	_, err := af.ms.ResignProjectAdmin(af.ctx, &types.MsgResignProjectAdmin{Creator: by.String(), ProjectId: af.projectID})
	return err
}

// A creator or admin who is no longer an active member keeps the name on
// the record and none of the power, so the admins a council names for an
// abandoned project cannot be undone by the creator who left.
func TestInactiveCreatorAndAdminHaveNoProjectPower(t *testing.T) {
	af := newAdminFixture(t)
	policy := sdk.AccAddress([]byte("tech-ops-policy___"))
	af.commonsKeeper.IsCouncilOrCommitteePolicyFn = func(_ context.Context, addr, council, committee string) bool {
		return addr == policy.String() && council == "technical" && committee == "operations"
	}
	update := func(by sdk.AccAddress) error {
		_, err := af.ms.UpdateProject(af.ctx, &types.MsgUpdateProject{
			Creator: by.String(), ProjectId: af.projectID, Name: "Aurora II", Description: "d", Tags: []string{"backend"},
		})
		return err
	}

	af.setMemberStatus(t, af.creator, types.MemberStatus_MEMBER_STATUS_ZEROED)
	require.NoError(t, af.setAdmins(policy, af.helper))
	require.NoError(t, af.accept(af.helper))

	// The creator who left cannot replace the council's admin, edit the
	// project, commission work or loosen its review.
	require.ErrorIs(t, af.setAdmins(af.creator), types.ErrMemberNotActive)
	require.ErrorIs(t, af.setAdmins(af.creator, af.other), types.ErrMemberNotActive)
	require.Equal(t, []string{af.helper.String()}, af.project(t).Admins)
	require.ErrorIs(t, update(af.creator), types.ErrUnauthorized)
	_, err := af.ms.CreateInitiative(af.ctx, &types.MsgCreateInitiative{
		Creator: af.creator.String(), ProjectId: af.projectID, Title: "T", Tags: []string{"backend"},
		Budget: keeper.PtrInt(math.NewInt(1_000_000)),
	})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = af.ms.SetVerificationPolicy(af.ctx, &types.MsgSetVerificationPolicy{
		Creator: af.creator.String(), ProjectId: af.projectID,
	})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// The same holds for an admin.
	require.NoError(t, update(af.helper))
	af.setMemberStatus(t, af.helper, types.MemberStatus_MEMBER_STATUS_INACTIVE)
	require.ErrorIs(t, update(af.helper), types.ErrUnauthorized)

	// And for the creator of a proposal.
	proposed, err := af.keeper.CreateProject(af.ctx, af.other, "Zenith", "d", []string{"backend"},
		types.ProjectCategoryInfrastructure, "technical", math.NewInt(100_000_000), math.ZeroInt(), false)
	require.NoError(t, err)
	af.setMemberStatus(t, af.other, types.MemberStatus_MEMBER_STATUS_ZEROED)
	_, err = af.ms.AmendProject(af.ctx, &types.MsgAmendProject{
		Creator: af.other.String(), ProjectId: proposed, CategoryName: types.ProjectCategoryResearch,
	})
	require.ErrorIs(t, err, types.ErrMemberNotActive)
}

// Work taken as an insider is judged as an insider's: an admin who is the
// assignee of an open initiative of the project keeps the seat until the
// work is finished or released.
func TestAdminCannotLeaveWhileHoldingWork(t *testing.T) {
	af := newAdminFixture(t)
	require.NoError(t, af.setAdmins(af.creator, af.helper, af.other))
	require.NoError(t, af.accept(af.helper))
	_, err := af.assign(af.helper, af.helper, af.initID)
	require.NoError(t, err)
	initiative, err := af.keeper.GetInitiative(af.ctx, af.initID)
	require.NoError(t, err)
	require.Equal(t, af.helper.String(), initiative.Assignee)

	require.ErrorIs(t, af.resign(af.helper), types.ErrAdminHoldsProjectWork)
	require.ErrorIs(t, af.setAdmins(af.creator), types.ErrAdminHoldsProjectWork)
	require.ErrorIs(t, af.setAdmins(af.creator, af.other), types.ErrAdminHoldsProjectWork)
	require.Equal(t, []string{af.helper.String()}, af.project(t).Admins)

	// The list can still change around them, and an invitation is free.
	require.NoError(t, af.setAdmins(af.creator, af.helper))
	require.Empty(t, af.project(t).InvitedAdmins)
	require.NoError(t, af.setAdmins(af.creator, af.helper, af.other))
	require.NoError(t, af.resign(af.other))

	_, err = af.ms.UnassignInitiative(af.ctx, &types.MsgUnassignInitiative{Creator: af.helper.String(), InitiativeId: af.initID, Reason: "stepping down"})
	require.NoError(t, err)
	require.NoError(t, af.resign(af.helper))
	require.Empty(t, af.project(t).Admins)
}

// The project query shows the address a seat was accepted under. A creator
// who re-sends that list after the admin migrated is not refused, and the
// seat stays stored as it was. A new name must be a current address.
func TestSetProjectAdminsKeepsMigratedAdmin(t *testing.T) {
	af := newAdminFixture(t)
	require.NoError(t, af.setAdmins(af.creator, af.helper, af.worker))
	require.NoError(t, af.accept(af.helper))
	migrateMemberForTest(t, af.keeper, af.ctx, af.helper, sdk.AccAddress([]byte("admin-helper-new__")))
	migrateMemberForTest(t, af.keeper, af.ctx, af.worker, sdk.AccAddress([]byte("admin-worker-new__")))

	// Admin and invitee under their stored addresses, plus a new name.
	require.NoError(t, af.setAdmins(af.creator, af.helper, af.worker, af.other))
	p := af.project(t)
	require.Equal(t, []string{af.helper.String()}, p.Admins)
	require.Equal(t, []string{af.worker.String(), af.other.String()}, p.InvitedAdmins)

	// A member on neither list cannot be named by an address they left.
	migrateMemberForTest(t, af.keeper, af.ctx, af.technicalOps, sdk.AccAddress([]byte("admin-tech-ops-new")))
	require.ErrorIs(t, af.setAdmins(af.creator, af.helper, af.technicalOps), types.ErrInvalidProjectAdmins)
}

// An admin zeroed while holding open work of the project cannot be left out
// of the list, so the list must still be writable with them in it: the
// creator keeps the seat as it is and names a replacement beside it.
func TestZeroedAdminHoldingWorkDoesNotLockTheList(t *testing.T) {
	af := newAdminFixture(t)
	require.NoError(t, af.setAdmins(af.creator, af.helper))
	require.NoError(t, af.accept(af.helper))
	_, err := af.assign(af.helper, af.helper, af.initID)
	require.NoError(t, err)
	af.setMemberStatus(t, af.helper, types.MemberStatus_MEMBER_STATUS_ZEROED)

	require.ErrorIs(t, af.setAdmins(af.creator, af.other), types.ErrAdminHoldsProjectWork)
	require.NoError(t, af.setAdmins(af.creator, af.helper, af.other))
	p := af.project(t)
	require.Equal(t, []string{af.helper.String()}, p.Admins)
	require.Equal(t, []string{af.other.String()}, p.InvitedAdmins)

	// The seat gives the zeroed member no power, and they stay an insider.
	_, err = af.ms.UpdateProject(af.ctx, &types.MsgUpdateProject{
		Creator: af.helper.String(), ProjectId: af.projectID, Name: "Aurora II", Description: "d", Tags: []string{"backend"},
	})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	initiative, err := af.keeper.GetInitiative(af.ctx, af.initID)
	require.NoError(t, err)
	require.True(t, af.keeper.IsAffiliatedWithProject(af.ctx, initiative, af.helper.String()))

	// A zeroed member is still not invited.
	af.setMemberStatus(t, af.worker, types.MemberStatus_MEMBER_STATUS_ZEROED)
	require.ErrorIs(t, af.setAdmins(af.creator, af.helper, af.worker), types.ErrInvalidProjectAdmins)
}
