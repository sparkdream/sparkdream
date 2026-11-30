package keeper_test

import (
	"context"
	"errors"
	"testing"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"
)

// SPARK pay moves real coins, so these tests run the keeper against a bank
// that keeps balances and refuses an overdraft, and a commons keeper that
// tells a treasury policy from a single committee member. Every assertion on
// money reads a balance, not a status field.

const sparkDenom = "uspark"

type sparkFixture struct {
	f        *fixture
	balances map[string]math.Int
	// spends records what each policy was charged through the spend gates.
	spends map[string]math.Int
	// groups maps a group policy to its members.
	groups map[string]map[string]bool
	// policies are the addresses accepted as the project council's or its
	// Operations Committee's policy.
	policies map[string]bool
	// gateErr, when set, is what the spend gates answer.
	gateErr error
	// council is what GetCouncilPolicyAddress resolves to; empty resolves to
	// nothing.
	council string
	// pool is what reached the community pool.
	pool math.Int

	treasury sdk.AccAddress // an Operations Committee policy
	creator  sdk.AccAddress
	assignee sdk.AccAddress
	phoenix  sdk.AccAddress // an unaffiliated member
	aurora   sdk.AccAddress // another one
}

type sparkDistr struct{ sf *sparkFixture }

func (d sparkDistr) DistributeFromFeePool(context.Context, sdk.Coins, sdk.AccAddress) error {
	return nil
}
func (d sparkDistr) SetWithdrawAddr(context.Context, sdk.AccAddress, sdk.AccAddress) error {
	return nil
}
func (d sparkDistr) GetCommunityPool(context.Context) (sdk.DecCoins, error) { return nil, nil }
func (d sparkDistr) GetCommunityTax(context.Context) (math.LegacyDec, error) {
	return math.LegacyZeroDec(), nil
}
func (d sparkDistr) FundCommunityPool(_ context.Context, amount sdk.Coins, sender sdk.AccAddress) error {
	amt := amount.AmountOf(sparkDenom)
	if d.sf.bal(sender).LT(amt) {
		return errors.New("insufficient funds")
	}
	d.sf.balances[sender.String()] = d.sf.bal(sender).Sub(amt)
	d.sf.pool = d.sf.pool.Add(amt)
	return nil
}

func (sf *sparkFixture) bal(addr sdk.AccAddress) math.Int {
	if b, ok := sf.balances[addr.String()]; ok {
		return b
	}
	return math.ZeroInt()
}

func (sf *sparkFixture) fund(addr sdk.AccAddress, amount int64) {
	sf.balances[addr.String()] = sf.bal(addr).AddRaw(amount)
}

func (sf *sparkFixture) spent(addr sdk.AccAddress) math.Int {
	if s, ok := sf.spends[addr.String()]; ok {
		return s
	}
	return math.ZeroInt()
}

func newSparkFixture(t *testing.T) *sparkFixture {
	t.Helper()
	f := initFixture(t)
	sf := &sparkFixture{
		f:        f,
		balances: map[string]math.Int{},
		spends:   map[string]math.Int{},
		groups:   map[string]map[string]bool{},
		policies: map[string]bool{},
		pool:     math.ZeroInt(),
		treasury: sdk.AccAddress([]byte("spk-ops-policy---")),
		creator:  sdk.AccAddress([]byte("spk-creator------")),
		assignee: sdk.AccAddress([]byte("spk-assignee-----")),
		phoenix:  sdk.AccAddress([]byte("spk-phoenix------")),
		aurora:   sdk.AccAddress([]byte("spk-aurora-------")),
	}
	sf.council = sdk.AccAddress([]byte("spk-council------")).String()
	sf.policies[sf.treasury.String()] = true
	sf.groups[sf.treasury.String()] = map[string]bool{}

	f.bankKeeper.SendCoinsFn = func(_ context.Context, from, to sdk.AccAddress, amt sdk.Coins) error {
		a := amt.AmountOf(sparkDenom)
		if sf.bal(from).LT(a) {
			return errors.New("insufficient funds")
		}
		sf.balances[from.String()] = sf.bal(from).Sub(a)
		sf.balances[to.String()] = sf.bal(to).Add(a)
		return nil
	}
	f.bankKeeper.GetBalanceFn = func(_ context.Context, addr sdk.AccAddress, denom string) sdk.Coin {
		return sdk.NewCoin(denom, sf.bal(addr))
	}
	f.commonsKeeper.IsCouncilOrCommitteePolicyFn = func(_ context.Context, addr, _, _ string) bool {
		return sf.policies[addr]
	}
	f.commonsKeeper.IsGroupPolicyAddressFn = func(_ context.Context, addr string) bool {
		_, ok := sf.groups[addr]
		return ok
	}
	f.commonsKeeper.IsGroupPolicyMemberFn = func(_ context.Context, policy, member string) (bool, error) {
		return sf.groups[policy][member], nil
	}
	f.commonsKeeper.CheckSpendPreconditionsFn = func(_ context.Context, authority string, amount sdk.Coins) error {
		if sf.gateErr != nil {
			return sf.gateErr
		}
		cur, ok := sf.spends[authority]
		if !ok {
			cur = math.ZeroInt()
		}
		sf.spends[authority] = cur.Add(amount.AmountOf(sparkDenom))
		return nil
	}
	f.commonsKeeper.GetCouncilPolicyAddressFn = func(context.Context, string, string) (string, bool) {
		return sf.council, sf.council != ""
	}
	f.keeper.SetDistrKeeper(sparkDistr{sf: sf})

	for _, a := range []sdk.AccAddress{sf.creator, sf.assignee, sf.phoenix, sf.aurora} {
		mkReviewMember(t, f.keeper, f.ctx, a, "500.0")
		setActive(t, f.keeper, f.ctx, a)
	}
	return sf
}

func setActive(t *testing.T, k keeper.Keeper, ctx sdk.Context, addr sdk.AccAddress) {
	t.Helper()
	m, err := k.Member.Get(ctx, addr.String())
	require.NoError(t, err)
	m.Status = types.MemberStatus_MEMBER_STATUS_ACTIVE
	require.NoError(t, k.Member.Set(ctx, addr.String(), m))
}

// project proposes a budget-backed project asking for budget DREAM and spark
// SPARK and has the treasury approve it in full.
func (sf *sparkFixture) project(t *testing.T, budget, spark int64) uint64 {
	t.Helper()
	k, ctx := sf.f.keeper, sf.f.ctx
	id, err := k.CreateProject(ctx, sf.creator, "Proj", "Desc", []string{"tag"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical",
		math.NewInt(budget), math.NewInt(spark), false)
	require.NoError(t, err)
	require.NoError(t, k.ApproveProject(ctx, id, sf.treasury, math.NewInt(budget), math.NewInt(spark)))
	return id
}

// initiative creates an OPEN initiative with a DREAM budget and reserves
// reward SPARK for it.
func (sf *sparkFixture) initiative(t *testing.T, projectID uint64, tier types.InitiativeTier, budget, reward int64) uint64 {
	t.Helper()
	k, ctx := sf.f.keeper, sf.f.ctx
	id, err := k.CreateInitiative(ctx, sf.creator, projectID, "T", "D", []string{"tag"}, tier,
		types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(budget))
	require.NoError(t, err)
	require.NoError(t, k.ReserveInitiativeSpark(ctx, id, math.NewInt(reward)))
	return id
}

// completable takes an OPEN initiative to the point CompleteInitiative
// accepts it: assigned, submitted, backed by an external stake, conviction
// met and both windows elapsed.
func (sf *sparkFixture) completable(t *testing.T, initID uint64) {
	t.Helper()
	k, ctx := sf.f.keeper, sf.f.ctx
	init, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	if init.Status == types.InitiativeStatus_INITIATIVE_STATUS_OPEN {
		require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))
	}
	require.NoError(t, k.SubmitInitiativeWork(ctx, initID, sf.assignee, "deliverable"))
	_, err = k.CreateStake(ctx, sf.aurora, types.StakeTargetType_STAKE_TARGET_INITIATIVE, initID, "", math.NewInt(10_000_000))
	require.NoError(t, err)
	init, err = k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	init.CurrentConviction = PtrDec(keeper.DerefDec(init.RequiredConviction).Mul(math.LegacyNewDec(3)))
	init.ExternalConviction = PtrDec(keeper.DerefDec(init.RequiredConviction).Mul(math.LegacyNewDec(3)))
	// SPARK-bearing initiatives require mandatory review sign-off; mark the
	// review gate approved for these SPARK payout flow tests.
	init.ReviewEscalation = types.ReviewEscalation_REVIEW_ESCALATION_APPROVED
	require.NoError(t, k.UpdateInitiative(ctx, init))
	advanceToCompletable(t, k, ctx, initID)
}

func (sf *sparkFixture) getProject(t *testing.T, id uint64) types.Project {
	t.Helper()
	p, err := sf.f.keeper.GetProject(sf.f.ctx, id)
	require.NoError(t, err)
	return p
}

func (sf *sparkFixture) requireInvariants(t *testing.T) {
	t.Helper()
	msg, broken := keeper.ProjectSparkEscrowInvariant(sf.f.keeper)(sf.f.ctx)
	require.False(t, broken, msg)
	msg, broken = keeper.SponsorshipEscrowInvariant(sf.f.keeper)(sf.f.ctx)
	require.False(t, broken, msg)
}

const (
	sparkUnit = int64(1_000_000) // 1 SPARK
	dreamUnit = int64(1_000_000) // 1 DREAM
)

// ---------------------------------------------------------------------------
// Approval
// ---------------------------------------------------------------------------

func TestApproveProjectEscrowsSparkFromTheTreasury(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 500*sparkUnit)

	id := sf.project(t, 1000*dreamUnit, 300*sparkUnit)

	require.Equal(t, math.NewInt(200*sparkUnit), sf.bal(sf.treasury), "the treasury paid")
	require.Equal(t, math.NewInt(300*sparkUnit), sf.bal(keeper.ProjectSparkEscrowAddress()), "into the project escrow")
	require.Equal(t, math.NewInt(300*sparkUnit), sf.spent(sf.treasury), "and it counts against the epoch spend limit")
	p := sf.getProject(t, id)
	require.Equal(t, types.ProjectStatus_PROJECT_STATUS_ACTIVE, p.Status)
	require.Equal(t, "300000000", p.ApprovedSpark.String())
	require.Equal(t, sf.treasury.String(), p.SparkFunder)
	require.True(t, keeper.DerefInt(p.AllocatedSpark).IsZero())
	sf.requireInvariants(t)

	// An approval without SPARK touches no treasury and names no funder.
	plain, err := k.CreateProject(ctx, sf.creator, "Plain", "D", []string{"tag"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical", math.NewInt(1000*dreamUnit), math.ZeroInt(), false)
	require.NoError(t, err)
	require.NoError(t, k.ApproveProject(ctx, plain, sf.treasury, math.NewInt(1000*dreamUnit), math.ZeroInt()))
	require.Equal(t, math.NewInt(200*sparkUnit), sf.bal(sf.treasury))
	require.Empty(t, sf.getProject(t, plain).SparkFunder)
}

func TestApproveProjectWithSparkRefusals(t *testing.T) {
	gov := authtypes.NewModuleAddress(types.GovModuleName)
	member := sdk.AccAddress([]byte("spk-ops-member---"))

	cases := []struct {
		name     string
		approver func(sf *sparkFixture) sdk.AccAddress
		budget   int64
		setup    func(sf *sparkFixture)
		wantErr  error
		wantText string
	}{
		{
			name:     "a single committee member signs for no treasury",
			approver: func(*sparkFixture) sdk.AccAddress { return member },
			budget:   1000 * dreamUnit,
			wantErr:  types.ErrSparkNeedsTreasury,
		},
		{
			name:     "neither does the gov authority",
			approver: func(*sparkFixture) sdk.AccAddress { return gov },
			budget:   1000 * dreamUnit,
			wantErr:  types.ErrSparkNeedsTreasury,
		},
		{
			name:     "SPARK needs a DREAM budget to ride on",
			approver: func(sf *sparkFixture) sdk.AccAddress { return sf.treasury },
			budget:   0,
			wantErr:  types.ErrSparkNeedsTreasury,
		},
		{
			name:     "the treasury's spend gates refuse",
			approver: func(sf *sparkFixture) sdk.AccAddress { return sf.treasury },
			budget:   1000 * dreamUnit,
			setup:    func(sf *sparkFixture) { sf.gateErr = errors.New("epoch spend limit reached") },
			wantText: "epoch spend limit reached",
		},
		{
			name:     "the treasury cannot pay",
			approver: func(sf *sparkFixture) sdk.AccAddress { return sf.treasury },
			budget:   1000 * dreamUnit,
			setup:    func(sf *sparkFixture) { sf.balances[sf.treasury.String()] = math.NewInt(sparkUnit) },
			wantText: "insufficient funds",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sf := newSparkFixture(t)
			k, ctx := sf.f.keeper, sf.f.ctx
			sf.fund(sf.treasury, 500*sparkUnit)
			if tc.setup != nil {
				tc.setup(sf)
			}
			before := sf.bal(sf.treasury)
			id, err := k.CreateProject(ctx, sf.creator, "Proj", "Desc", []string{"tag"},
				types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical",
				math.NewInt(1000*dreamUnit), math.NewInt(300*sparkUnit), false)
			require.NoError(t, err)

			err = k.ApproveProject(ctx, id, tc.approver(sf), math.NewInt(tc.budget), math.NewInt(300*sparkUnit))
			require.Error(t, err)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
			if tc.wantText != "" {
				require.Contains(t, err.Error(), tc.wantText)
			}
			require.Equal(t, before, sf.bal(sf.treasury), "no SPARK moved")
			require.True(t, sf.bal(keeper.ProjectSparkEscrowAddress()).IsZero())
			require.Equal(t, types.ProjectStatus_PROJECT_STATUS_PROPOSED, sf.getProject(t, id).Status, "the project stays PROPOSED")
		})
	}

	// The member and gov may still approve the DREAM budget alone. The
	// member case needs the default fixture rule (a committee member).
	t.Run("without SPARK the member and gov approve", func(t *testing.T) {
		for _, approver := range []sdk.AccAddress{member, gov} {
			sf := newSparkFixture(t)
			k, ctx := sf.f.keeper, sf.f.ctx
			id, err := k.CreateProject(ctx, sf.creator, "Proj", "Desc", []string{"tag"},
				types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical",
				math.NewInt(1000*dreamUnit), math.NewInt(300*sparkUnit), false)
			require.NoError(t, err)
			require.NoError(t, k.ApproveProject(ctx, id, approver, math.NewInt(1000*dreamUnit), math.ZeroInt()))
			require.Equal(t, types.ProjectStatus_PROJECT_STATUS_ACTIVE, sf.getProject(t, id).Status)
		}
	})
}

// ---------------------------------------------------------------------------
// Reservation
// ---------------------------------------------------------------------------

func TestReserveInitiativeSparkBounds(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 10_000*sparkUnit)
	// 1,000 DREAM and 500 SPARK: one SPARK for every two DREAM.
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	newInit := func(tier types.InitiativeTier, budget int64) uint64 {
		id, err := k.CreateInitiative(ctx, sf.creator, projectID, "T", "D", []string{"tag"}, tier,
			types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(budget))
		require.NoError(t, err)
		return id
	}

	// The DREAM share: 100 of 1,000 DREAM is a tenth, so at most 50 SPARK.
	share := newInit(types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit)
	require.ErrorIs(t, k.ReserveInitiativeSpark(ctx, share, math.NewInt(50*sparkUnit+1)), types.ErrSparkRewardAboveShare)
	require.NoError(t, k.ReserveInitiativeSpark(ctx, share, math.NewInt(50*sparkUnit)), "exactly the share is allowed")
	init, err := k.GetInitiative(ctx, share)
	require.NoError(t, err)
	require.Equal(t, "50000000", init.SparkReward.String())
	require.Equal(t, "50000000", sf.getProject(t, projectID).AllocatedSpark.String())

	// The tier cap: an APPRENTICE initiative carries at most 20 SPARK, even
	// where its share would allow 50.
	capped := newInit(types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, 100*dreamUnit)
	require.ErrorIs(t, k.ReserveInitiativeSpark(ctx, capped, math.NewInt(20*sparkUnit+1)), types.ErrSparkAboveTierCap)
	require.NoError(t, k.ReserveInitiativeSpark(ctx, capped, math.NewInt(20*sparkUnit)))

	// A zero or absent reward reserves nothing; a negative one is refused.
	none := newInit(types.InitiativeTier_INITIATIVE_TIER_STANDARD, 10*dreamUnit)
	require.NoError(t, k.ReserveInitiativeSpark(ctx, none, math.ZeroInt()))
	require.NoError(t, k.ReserveInitiativeSpark(ctx, none, math.Int{}))
	require.ErrorIs(t, k.ReserveInitiativeSpark(ctx, none, math.NewInt(-1)), types.ErrInvalidAmount)
	require.Equal(t, "70000000", sf.getProject(t, projectID).AllocatedSpark.String(), "only the two reservations count")

	// What is unreserved: with a 1:1 project the share allows 200 SPARK, but
	// only 150 was escrowed.
	rich := sf.project(t, 200*dreamUnit, 150*sparkUnit)
	id, err := k.CreateInitiative(ctx, sf.creator, rich, "T", "D", []string{"tag"},
		types.InitiativeTier_INITIATIVE_TIER_STANDARD, types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(200*dreamUnit))
	require.NoError(t, err)
	require.ErrorIs(t, k.ReserveInitiativeSpark(ctx, id, math.NewInt(150*sparkUnit+1)), types.ErrInsufficientProjectSpark)

	// A permissionless project holds no SPARK at all.
	open, err := k.CreateProject(ctx, sf.creator, "Open", "D", []string{"tag"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical", math.ZeroInt(), math.ZeroInt(), true)
	require.NoError(t, err)
	perm, err := k.CreateInitiative(ctx, sf.creator, open, "T", "D", []string{"tag"},
		types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(10*dreamUnit))
	require.NoError(t, err)
	require.ErrorIs(t, k.ReserveInitiativeSpark(ctx, perm, math.NewInt(sparkUnit)), types.ErrInsufficientProjectSpark)
	sf.requireInvariants(t)
}

func TestMsgCreateInitiativeReservesSpark(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	ms := keeper.NewMsgServerImpl(k)
	msg := func(reward *math.Int) *types.MsgCreateInitiative {
		return &types.MsgCreateInitiative{
			Creator: sf.creator.String(), ProjectId: projectID, Title: "T", Description: "D", Tags: []string{"tag"},
			Tier:     uint64(types.InitiativeTier_INITIATIVE_TIER_STANDARD),
			Category: uint64(types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE),
			Budget:   PtrInt(math.NewInt(100 * dreamUnit)), SparkReward: reward,
		}
	}

	// A client that never heard of the field still creates an initiative.
	res, err := ms.CreateInitiative(ctx, msg(nil))
	require.NoError(t, err)
	plain, err := k.GetInitiative(ctx, res.InitiativeId)
	require.NoError(t, err)
	require.True(t, keeper.DerefInt(plain.SparkReward).IsZero())

	res, err = ms.CreateInitiative(ctx, msg(PtrInt(math.NewInt(40*sparkUnit))))
	require.NoError(t, err)
	paid, err := k.GetInitiative(ctx, res.InitiativeId)
	require.NoError(t, err)
	require.Equal(t, "40000000", paid.SparkReward.String())

	// A negative spark_reward is rejected instead of silently treated as zero.
	_, err = ms.CreateInitiative(ctx, msg(PtrInt(math.NewInt(-1))))
	require.ErrorIs(t, err, types.ErrInvalidAmount)

	// A refused reservation fails the whole message.
	_, err = ms.CreateInitiative(ctx, msg(PtrInt(math.NewInt(51*sparkUnit))))
	require.ErrorIs(t, err, types.ErrSparkRewardAboveShare)
	require.Equal(t, "40000000", sf.getProject(t, projectID).AllocatedSpark.String())
}

// ---------------------------------------------------------------------------
// Settlement of project SPARK
// ---------------------------------------------------------------------------

func TestCompletionPaysProjectSparkToTheAssignee(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	initID := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 50*sparkUnit)
	sf.completable(t, initID)

	require.True(t, sf.bal(sf.assignee).IsZero())
	require.NoError(t, k.CompleteInitiative(ctx, initID))

	require.Equal(t, math.NewInt(50*sparkUnit), sf.bal(sf.assignee), "paid in full, untaxed")
	require.Equal(t, math.NewInt(450*sparkUnit), sf.bal(keeper.ProjectSparkEscrowAddress()))
	p := sf.getProject(t, projectID)
	require.Equal(t, "50000000", p.SpentSpark.String())
	require.True(t, keeper.DerefInt(p.AllocatedSpark).IsZero(), "the reservation became a payment")
	sf.requireInvariants(t)

	// Completing the project returns what was never paid to the treasury.
	require.NoError(t, k.CompleteProject(ctx, projectID))
	require.Equal(t, math.NewInt(950*sparkUnit), sf.bal(sf.treasury))
	require.True(t, sf.bal(keeper.ProjectSparkEscrowAddress()).IsZero())
	p = sf.getProject(t, projectID)
	require.Equal(t, "500000000", p.ApprovedSpark.String(), "the record of what was escrowed stays")
	require.Equal(t, "50000000", p.SpentSpark.String())
	sf.requireInvariants(t)
}

func TestClosingAnInitiativeReleasesItsSpark(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	initID := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 50*sparkUnit)
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))

	require.NoError(t, k.CloseInitiative(ctx, initID, "not needed"))

	require.True(t, sf.bal(sf.assignee).IsZero(), "nothing is paid for work that was not delivered")
	require.Equal(t, math.NewInt(500*sparkUnit), sf.bal(keeper.ProjectSparkEscrowAddress()), "the SPARK stays with the project")
	p := sf.getProject(t, projectID)
	require.True(t, keeper.DerefInt(p.AllocatedSpark).IsZero())
	require.True(t, keeper.DerefInt(p.SpentSpark).IsZero())
	sf.requireInvariants(t)

	// And it is reservable again.
	again := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 50*sparkUnit)
	init, err := k.GetInitiative(ctx, again)
	require.NoError(t, err)
	require.Equal(t, "50000000", init.SparkReward.String())
}

func TestCancellingAProjectReturnsAllItsSpark(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	open := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 50*sparkUnit)
	assigned := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 30*sparkUnit)
	require.NoError(t, k.AssignInitiativeToMember(ctx, assigned, sf.assignee))
	// A member sponsored the open one.
	sf.fund(sf.phoenix, 10*sparkUnit)
	_, err := k.EscrowSponsorship(ctx, sf.phoenix, open, math.NewInt(4*sparkUnit))
	require.NoError(t, err)

	require.NoError(t, k.CancelProject(ctx, projectID, "withdrawn"))

	require.Equal(t, math.NewInt(1000*sparkUnit), sf.bal(sf.treasury), "every SPARK is back in the treasury")
	require.True(t, sf.bal(keeper.ProjectSparkEscrowAddress()).IsZero())
	require.Equal(t, math.NewInt(10*sparkUnit), sf.bal(sf.phoenix), "and the sponsor has theirs")
	require.True(t, sf.bal(keeper.SponsorshipEscrowAddress()).IsZero())
	require.True(t, sf.bal(sf.assignee).IsZero())
	sf.requireInvariants(t)
}

func TestProjectSparkGoesToTheCouncilThenThePoolWhenTheFunderIsGone(t *testing.T) {
	for _, tc := range []struct {
		name    string
		council bool
	}{{"council policy", true}, {"community pool", false}} {
		t.Run(tc.name, func(t *testing.T) {
			sf := newSparkFixture(t)
			k, ctx := sf.f.keeper, sf.f.ctx
			sf.fund(sf.treasury, 500*sparkUnit)
			projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
			// The committee that paid was deleted.
			delete(sf.groups, sf.treasury.String())
			if !tc.council {
				sf.council = ""
			}

			require.NoError(t, k.CancelProject(ctx, projectID, "withdrawn"))

			require.True(t, sf.bal(sf.treasury).IsZero(), "a deleted policy is paid nothing: nobody could spend it")
			require.True(t, sf.bal(keeper.ProjectSparkEscrowAddress()).IsZero())
			if tc.council {
				council, err := sdk.AccAddressFromBech32(sf.council)
				require.NoError(t, err)
				require.Equal(t, math.NewInt(500*sparkUnit), sf.bal(council))
			} else {
				require.Equal(t, math.NewInt(500*sparkUnit), sf.pool)
			}
		})
	}
}

func TestRefundInitiativeSparkOnAnUpheldChallenge(t *testing.T) {
	// The upheld-challenge path calls RefundInitiativeSpark with the
	// initiative it is about to store as REJECTED.
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	sf.fund(sf.phoenix, 10*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	initID := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 50*sparkUnit)
	_, err := k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(4*sparkUnit))
	require.NoError(t, err)
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))
	init, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)

	require.NoError(t, k.RefundInitiativeSpark(ctx, init, "challenge upheld"))
	init.Status = types.InitiativeStatus_INITIATIVE_STATUS_REJECTED
	require.NoError(t, k.UpdateInitiative(ctx, init))

	require.True(t, sf.bal(sf.assignee).IsZero())
	require.Equal(t, math.NewInt(10*sparkUnit), sf.bal(sf.phoenix))
	require.True(t, keeper.DerefInt(sf.getProject(t, projectID).AllocatedSpark).IsZero())
	_, gErr := k.InitiativeSponsorship.Get(ctx, initID)
	require.Error(t, gErr, "the sponsorship record is cleared")
	sf.requireInvariants(t)
}

// ---------------------------------------------------------------------------
// Sponsorship
// ---------------------------------------------------------------------------

// sponsorable builds an OPEN initiative under a permissionless project: the
// case sponsorship exists for.
func (sf *sparkFixture) sponsorable(t *testing.T) uint64 {
	t.Helper()
	k, ctx := sf.f.keeper, sf.f.ctx
	projectID, err := k.CreateProject(ctx, sf.creator, "Open", "D", []string{"tag"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical", math.ZeroInt(), math.ZeroInt(), true)
	require.NoError(t, err)
	id, err := k.CreateInitiative(ctx, sf.creator, projectID, "T", "D", []string{"tag"},
		types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(50*dreamUnit))
	require.NoError(t, err)
	return id
}

func TestMemberSponsorshipIsPaidOnCompletion(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	initID := sf.sponsorable(t)
	sf.fund(sf.phoenix, 100*sparkUnit)

	total, err := k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(30*sparkUnit))
	require.NoError(t, err)
	require.Equal(t, "30000000", total.String())
	require.Equal(t, math.NewInt(70*sparkUnit), sf.bal(sf.phoenix))
	require.Equal(t, math.NewInt(30*sparkUnit), sf.bal(keeper.SponsorshipEscrowAddress()))
	require.True(t, sf.spent(sf.phoenix).IsZero(), "a member's own money passes no treasury gate")

	// A second contribution joins the first entry; the tier cap does not
	// apply to a member (an APPRENTICE initiative caps treasury SPARK at 20).
	total, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(15*sparkUnit))
	require.NoError(t, err)
	require.Equal(t, "45000000", total.String())
	s := k.GetInitiativeSponsorship(ctx, initID)
	require.Len(t, s.Contributions, 1)
	require.False(t, s.Contributions[0].Group)
	require.True(t, s.TreasuryAmount.IsZero())
	sf.requireInvariants(t)

	sf.completable(t, initID)
	require.NoError(t, k.CompleteInitiative(ctx, initID))
	require.Equal(t, math.NewInt(45*sparkUnit), sf.bal(sf.assignee), "paid in full")
	require.True(t, sf.bal(keeper.SponsorshipEscrowAddress()).IsZero())
	_, gErr := k.InitiativeSponsorship.Get(ctx, initID)
	require.Error(t, gErr)
	sf.requireInvariants(t)
}

func TestSponsorshipFundingRules(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	initID := sf.sponsorable(t)
	for _, a := range []sdk.AccAddress{sf.creator, sf.assignee, sf.phoenix, sf.aurora} {
		sf.fund(a, 100*sparkUnit)
	}
	amount := math.NewInt(5 * sparkUnit)

	// Nobody affiliated with the work may sponsor it.
	_, err := k.EscrowSponsorship(ctx, sf.creator, initID, amount)
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// Below the floor, and not positive.
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(sparkUnit-1))
	require.ErrorIs(t, err, types.ErrInvalidSponsorship)
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.ZeroInt())
	require.ErrorIs(t, err, types.ErrInvalidAmount)

	// Neither a member nor a group: an outsider, and a member who is not active.
	outsider := sdk.AccAddress([]byte("spk-outsider-----"))
	sf.fund(outsider, 100*sparkUnit)
	_, err = k.EscrowSponsorship(ctx, outsider, initID, amount)
	require.ErrorIs(t, err, types.ErrInvalidSponsorship)
	zenith := sdk.AccAddress([]byte("spk-zenith-------"))
	mkReviewMember(t, k, ctx, zenith, "500.0")
	m, err := k.Member.Get(ctx, zenith.String())
	require.NoError(t, err)
	m.Status = types.MemberStatus_MEMBER_STATUS_INACTIVE
	require.NoError(t, k.Member.Set(ctx, zenith.String(), m))
	sf.fund(zenith, 100*sparkUnit)
	_, err = k.EscrowSponsorship(ctx, zenith, initID, amount)
	require.ErrorIs(t, err, types.ErrInvalidSponsorship)

	// A sponsor cannot pay more than they hold.
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(101*sparkUnit))
	require.ErrorContains(t, err, "insufficient funds")
	require.True(t, sf.bal(keeper.SponsorshipEscrowAddress()).IsZero(), "nothing was escrowed by a refused sponsor")

	// A sponsor cannot then take the work.
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, amount)
	require.NoError(t, err)
	require.ErrorIs(t, k.AssignInitiativeToMember(ctx, initID, sf.phoenix), types.ErrUnauthorized)

	// Once assigned, the assignee cannot sponsor; once submitted, nobody can.
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))
	_, err = k.EscrowSponsorship(ctx, sf.assignee, initID, amount)
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = k.EscrowSponsorship(ctx, sf.aurora, initID, amount)
	require.NoError(t, err, "an ASSIGNED initiative can still be sponsored")
	require.NoError(t, k.SubmitInitiativeWork(ctx, initID, sf.assignee, "deliverable"))
	_, err = k.EscrowSponsorship(ctx, sf.aurora, initID, amount)
	require.ErrorIs(t, err, types.ErrInvalidInitiativeStatus)

	// With the floor at zero, sponsorship is off.
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.MinInitiativeSponsorship = math.ZeroInt()
	require.NoError(t, k.Params.Set(ctx, params))
	other := sf.sponsorable(t)
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, other, amount)
	require.ErrorIs(t, err, types.ErrInvalidSponsorship)
}

func TestSponsorCountIsCappedPerSponsorNotPerContribution(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	initID := sf.sponsorable(t)
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.MaxInitiativeBountyContributions = 2
	require.NoError(t, k.Params.Set(ctx, params))
	for _, a := range []sdk.AccAddress{sf.phoenix, sf.aurora, sf.assignee} {
		sf.fund(a, 100*sparkUnit)
	}
	amount := math.NewInt(sparkUnit)

	for i := 0; i < 5; i++ { // one sponsor never fills the slots
		_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, amount)
		require.NoError(t, err)
	}
	_, err = k.EscrowSponsorship(ctx, sf.aurora, initID, amount)
	require.NoError(t, err)
	_, err = k.EscrowSponsorship(ctx, sf.assignee, initID, amount)
	require.ErrorIs(t, err, types.ErrInvalidSponsorship, "a third sponsor is one too many")
	require.Len(t, k.GetInitiativeSponsorship(ctx, initID).Contributions, 2)
}

func TestGroupSponsorship(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 10_000*sparkUnit)
	insider := sdk.AccAddress([]byte("spk-insider------"))
	mkReviewMember(t, k, ctx, insider, "500.0")
	setActive(t, k, ctx, insider)
	sf.groups[sf.treasury.String()][insider.String()] = true

	// 1:1 project so the share rule is out of the way; the STANDARD tier
	// caps treasury SPARK at 200.
	projectID := sf.project(t, 1000*dreamUnit, 1000*sparkUnit)
	initID := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 200*dreamUnit, 150*sparkUnit)
	spentBefore := sf.spent(sf.treasury)

	// The tier cap counts the reservation and what groups sponsored.
	_, err := k.EscrowSponsorship(ctx, sf.treasury, initID, math.NewInt(50*sparkUnit+1))
	require.ErrorIs(t, err, types.ErrSparkAboveTierCap)
	total, err := k.EscrowSponsorship(ctx, sf.treasury, initID, math.NewInt(50*sparkUnit))
	require.NoError(t, err)
	require.Equal(t, "50000000", total.String())
	require.Equal(t, spentBefore.AddRaw(50*sparkUnit), sf.spent(sf.treasury), "a sponsorship counts against the epoch spend limit")
	s := k.GetInitiativeSponsorship(ctx, initID)
	require.True(t, s.Contributions[0].Group)
	require.Equal(t, "50000000", s.TreasuryAmount.String())
	_, err = k.EscrowSponsorship(ctx, sf.treasury, initID, math.NewInt(sparkUnit))
	require.ErrorIs(t, err, types.ErrSparkAboveTierCap, "the cap is full")

	// A member's own SPARK is outside that cap.
	sf.fund(sf.phoenix, 100*sparkUnit)
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(60*sparkUnit))
	require.NoError(t, err)
	sf.requireInvariants(t)

	// A member of the sponsoring group cannot take the work; anyone else can.
	require.ErrorIs(t, k.AssignInitiativeToMember(ctx, initID, insider), types.ErrUnauthorized)
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))

	// And a group cannot sponsor work one of its members already holds.
	held := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 0)
	require.NoError(t, k.AssignInitiativeToMember(ctx, held, insider))
	_, err = k.EscrowSponsorship(ctx, sf.treasury, held, math.NewInt(sparkUnit))
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// The spend gates can refuse a sponsorship.
	other := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 0)
	sf.gateErr = errors.New("epoch spend limit reached")
	before := sf.bal(sf.treasury)
	_, err = k.EscrowSponsorship(ctx, sf.treasury, other, math.NewInt(sparkUnit))
	require.ErrorContains(t, err, "epoch spend limit reached")
	require.Equal(t, before, sf.bal(sf.treasury))
}

// A treasury body cannot sponsor an initiative that one of its members
// created, or whose project one of them created: the creator would be voting
// the body's SPARK into their own project.
func TestGroupSponsorshipRefusesOwnMembersProject(t *testing.T) {
	cases := []struct {
		name string
		// seat returns the address to seat on the sponsoring group.
		seat    func(sf *sparkFixture, initiative types.Initiative, project types.Project) string
		refused bool
	}{
		{
			name:    "no creator on the body",
			seat:    func(*sparkFixture, types.Initiative, types.Project) string { return "" },
			refused: false,
		},
		{
			name:    "project creator on the body",
			seat:    func(_ *sparkFixture, _ types.Initiative, p types.Project) string { return p.Creator },
			refused: true,
		},
		{
			name:    "initiative creator on the body",
			seat:    func(_ *sparkFixture, i types.Initiative, _ types.Project) string { return i.Creator },
			refused: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sf := newSparkFixture(t)
			k, ctx := sf.f.keeper, sf.f.ctx
			sf.fund(sf.treasury, 10_000*sparkUnit)
			// The project and the initiative have different creators, so
			// each case tests one of the two checks.
			projectID, err := k.CreateProject(ctx, sf.creator, "Open", "D", []string{"tag"},
				types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical", math.ZeroInt(), math.ZeroInt(), true)
			require.NoError(t, err)
			initID, err := k.CreateInitiative(ctx, sf.phoenix, projectID, "T", "D", []string{"tag"},
				types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(50*dreamUnit))
			require.NoError(t, err)
			initiative, err := k.GetInitiative(ctx, initID)
			require.NoError(t, err)
			project, err := k.GetProject(ctx, initiative.ProjectId)
			require.NoError(t, err)
			require.NotEmpty(t, project.Creator)
			require.NotEmpty(t, initiative.Creator)
			require.NotEqual(t, project.Creator, initiative.Creator)

			if member := tc.seat(sf, initiative, project); member != "" {
				sf.groups[sf.treasury.String()][member] = true
			}
			before := sf.bal(sf.treasury)
			_, err = k.EscrowSponsorship(ctx, sf.treasury, initID, math.NewInt(sparkUnit))
			if tc.refused {
				require.ErrorIs(t, err, types.ErrUnauthorized)
				require.Equal(t, before, sf.bal(sf.treasury), "nothing leaves the treasury")
				require.Empty(t, k.GetInitiativeSponsorship(ctx, initID).Contributions)
				return
			}
			require.NoError(t, err)
			require.Equal(t, before.SubRaw(sparkUnit), sf.bal(sf.treasury))
		})
	}
}

func TestReclaimSponsorship(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	initID := sf.sponsorable(t)
	sf.fund(sf.phoenix, 100*sparkUnit)
	sf.fund(sf.aurora, 100*sparkUnit)
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	delay := int64(params.InitiativeBountyReclaimDelay)
	require.Positive(t, delay)

	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(10*sparkUnit))
	require.NoError(t, err)
	_, err = k.EscrowSponsorship(ctx, sf.aurora, initID, math.NewInt(7*sparkUnit))
	require.NoError(t, err)

	// Not before the delay, and never someone else's.
	_, err = k.WithdrawSponsorship(ctx, sf.phoenix, initID)
	require.ErrorIs(t, err, types.ErrInvalidRequest)
	later := ctx.WithBlockHeight(ctx.BlockHeight() + delay)
	_, err = k.WithdrawSponsorship(later, sf.creator, initID)
	require.ErrorIs(t, err, types.ErrInvalidRequest)

	refunded, err := k.WithdrawSponsorship(later, sf.phoenix, initID)
	require.NoError(t, err)
	require.Equal(t, "10000000", refunded.String())
	require.Equal(t, math.NewInt(100*sparkUnit), sf.bal(sf.phoenix))
	require.Equal(t, math.NewInt(7*sparkUnit), sf.bal(keeper.SponsorshipEscrowAddress()), "the other sponsor's stays")
	require.Len(t, k.GetInitiativeSponsorship(later, initID).Contributions, 1)

	// Once someone is assigned, the advertised amount cannot be pulled.
	require.NoError(t, k.AssignInitiativeToMember(later, initID, sf.assignee))
	_, err = k.WithdrawSponsorship(later, sf.aurora, initID)
	require.ErrorIs(t, err, types.ErrInvalidInitiativeStatus)

	// The query reports the same eligibility.
	qs := keeper.NewQueryServerImpl(k)
	res, err := qs.InitiativeSponsorship(later, &types.QueryInitiativeSponsorshipRequest{InitiativeId: initID})
	require.NoError(t, err)
	require.Equal(t, "7000000", res.Sponsorship.Amount.String())
	require.Len(t, res.ReclaimStatus, 1)
	require.Equal(t, sf.aurora.String(), res.ReclaimStatus[0].Sponsor)
	require.False(t, res.ReclaimStatus[0].Reclaimable, "assigned: not reclaimable whatever the height")
	sf.requireInvariants(t)
}

func TestMemberSponsorKeepsTheClaimAfterZeroingAndMigration(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	initID := sf.sponsorable(t)
	sf.fund(sf.phoenix, 100*sparkUnit)
	sf.fund(sf.aurora, 100*sparkUnit)
	_, err := k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(10*sparkUnit))
	require.NoError(t, err)
	_, err = k.EscrowSponsorship(ctx, sf.aurora, initID, math.NewInt(7*sparkUnit))
	require.NoError(t, err)

	// phoenix is zeroed: DREAM is burned, the SPARK claim is untouched.
	require.NoError(t, k.ZeroMember(ctx, sf.phoenix, "test"))
	require.Len(t, k.GetInitiativeSponsorship(ctx, initID).Contributions, 2)

	// aurora migrates to a new key: the refund follows the member.
	moved := sdk.AccAddress([]byte("spk-aurora-new---"))
	require.NoError(t, k.Tombstones.Set(ctx, sf.aurora.String(), types.Tombstone{
		Address: sf.aurora.String(), Canonical: moved.String(),
	}))

	require.NoError(t, k.CloseInitiative(ctx, initID, "not needed"))

	require.Equal(t, math.NewInt(100*sparkUnit), sf.bal(sf.phoenix), "a zeroed sponsor is refunded their own SPARK")
	require.Equal(t, math.NewInt(7*sparkUnit), sf.bal(moved), "a migrated sponsor is refunded at the new address")
	require.Equal(t, math.NewInt(93*sparkUnit), sf.bal(sf.aurora))
	require.True(t, sf.bal(keeper.SponsorshipEscrowAddress()).IsZero())
	sf.requireInvariants(t)
}

func TestMigratedSponsorCannotTakeTheWorkAndMigratedAssigneeIsPaid(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	initID := sf.sponsorable(t)
	sf.fund(sf.phoenix, 100*sparkUnit)
	_, err := k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(10*sparkUnit))
	require.NoError(t, err)

	// phoenix's new key is the same member: still a sponsor.
	phoenixNew := sdk.AccAddress([]byte("spk-phoenix-new--"))
	mkReviewMember(t, k, ctx, phoenixNew, "500.0")
	require.NoError(t, k.Tombstones.Set(ctx, sf.phoenix.String(), types.Tombstone{
		Address: sf.phoenix.String(), Canonical: phoenixNew.String(),
	}))
	require.ErrorIs(t, k.AssignInitiativeToMember(ctx, initID, phoenixNew), types.ErrUnauthorized)

	// The assignee migrates after taking the work: the SPARK is paid to the
	// member that now carries the assignment.
	sf.completable(t, initID)
	assigneeNew := sdk.AccAddress([]byte("spk-assignee-new-"))
	old, err := k.Member.Get(ctx, sf.assignee.String())
	require.NoError(t, err)
	old.Address = assigneeNew.String()
	require.NoError(t, k.Member.Set(ctx, assigneeNew.String(), old))
	require.NoError(t, k.Tombstones.Set(ctx, sf.assignee.String(), types.Tombstone{
		Address: sf.assignee.String(), Canonical: assigneeNew.String(),
	}))
	init, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)

	require.NoError(t, k.PayInitiativeSpark(ctx, init))
	require.Equal(t, math.NewInt(10*sparkUnit), sf.bal(assigneeNew))
	require.True(t, sf.bal(sf.assignee).IsZero())
}

func TestSparkIsRefundedWhenThereIsNoPayableAssignee(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	sf.fund(sf.phoenix, 100*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	initID := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 50*sparkUnit)
	_, err := k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(10*sparkUnit))
	require.NoError(t, err)
	init, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	init.Assignee = sdk.AccAddress([]byte("spk-not-a-member-")).String()

	require.NoError(t, k.PayInitiativeSpark(ctx, init))

	require.Equal(t, math.NewInt(100*sparkUnit), sf.bal(sf.phoenix), "the sponsor is refunded")
	p := sf.getProject(t, projectID)
	require.True(t, keeper.DerefInt(p.AllocatedSpark).IsZero(), "the reservation is released")
	require.True(t, keeper.DerefInt(p.SpentSpark).IsZero())
	require.Equal(t, math.NewInt(500*sparkUnit), sf.bal(keeper.ProjectSparkEscrowAddress()))
}

// ---------------------------------------------------------------------------
// Messages, invariants, genesis, migration
// ---------------------------------------------------------------------------

func TestSponsorshipMessages(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	initID := sf.sponsorable(t)
	sf.fund(sf.phoenix, 100*sparkUnit)
	ms := keeper.NewMsgServerImpl(k)

	_, err := ms.SponsorInitiative(ctx, &types.MsgSponsorInitiative{Sponsor: "not-an-address", InitiativeId: initID, Amount: math.NewInt(sparkUnit)})
	require.ErrorIs(t, err, types.ErrInvalidRequest)

	res, err := ms.SponsorInitiative(ctx, &types.MsgSponsorInitiative{
		Sponsor: sf.phoenix.String(), InitiativeId: initID, Amount: math.NewInt(10 * sparkUnit),
	})
	require.NoError(t, err)
	require.Equal(t, "10000000", res.Total.String())

	// Sponsoring is refused during season maintenance; reclaiming is not.
	sf.f.seasonKeeper.MaintenanceMode = true
	_, err = ms.SponsorInitiative(ctx, &types.MsgSponsorInitiative{
		Sponsor: sf.phoenix.String(), InitiativeId: initID, Amount: math.NewInt(sparkUnit),
	})
	require.Error(t, err)
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	later := ctx.WithBlockHeight(ctx.BlockHeight() + int64(params.InitiativeBountyReclaimDelay))
	out, err := ms.ReclaimSponsorship(later, &types.MsgReclaimSponsorship{Sponsor: sf.phoenix.String(), InitiativeId: initID})
	require.NoError(t, err)
	require.Equal(t, "10000000", out.Refunded.String())
	require.Equal(t, math.NewInt(100*sparkUnit), sf.bal(sf.phoenix))

	_, err = ms.ReclaimSponsorship(later, &types.MsgReclaimSponsorship{Sponsor: sf.phoenix.String(), InitiativeId: initID})
	require.ErrorIs(t, err, types.ErrInvalidRequest, "nothing left to reclaim")
}

func TestProposeProjectRefusesSparkWithoutDream(t *testing.T) {
	sf := newSparkFixture(t)
	ms := keeper.NewMsgServerImpl(sf.f.keeper)
	_, err := ms.ProposeProject(sf.f.ctx, &types.MsgProposeProject{
		Creator: sf.creator.String(), Name: "SPARK only", Description: "D", Tags: []string{"tag"},
		Category: types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, Council: "technical",
		RequestedBudget: PtrInt(math.ZeroInt()), RequestedSpark: PtrInt(math.NewInt(sparkUnit)),
	})
	require.ErrorIs(t, err, types.ErrSparkNeedsTreasury)
}

func TestSparkEscrowInvariantsCatchDrift(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	sf.fund(sf.phoenix, 100*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	initID := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 50*sparkUnit)
	_, err := k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(10*sparkUnit))
	require.NoError(t, err)
	sf.requireInvariants(t)

	// A reservation the project does not know about.
	p := sf.getProject(t, projectID)
	p.AllocatedSpark = PtrInt(math.ZeroInt())
	require.NoError(t, k.UpdateProject(ctx, p))
	msg, broken := keeper.ProjectSparkEscrowInvariant(k)(ctx)
	require.True(t, broken)
	require.Contains(t, msg, "allocated_spark")
	p.AllocatedSpark = PtrInt(math.NewInt(50 * sparkUnit))
	require.NoError(t, k.UpdateProject(ctx, p))

	// SPARK missing from the project escrow.
	sf.balances[keeper.ProjectSparkEscrowAddress().String()] = math.NewInt(499 * sparkUnit)
	_, broken = keeper.ProjectSparkEscrowInvariant(k)(ctx)
	require.True(t, broken)
	sf.balances[keeper.ProjectSparkEscrowAddress().String()] = math.NewInt(500 * sparkUnit)

	// More spent and reserved than was escrowed.
	p.SpentSpark = PtrInt(math.NewInt(451 * sparkUnit))
	require.NoError(t, k.UpdateProject(ctx, p))
	_, broken = keeper.ProjectSparkEscrowInvariant(k)(ctx)
	require.True(t, broken)

	// A sponsorship total that is not the sum of its contributions, and an
	// escrow that does not cover it.
	s := k.GetInitiativeSponsorship(ctx, initID)
	s.Amount = s.Amount.AddRaw(1)
	require.NoError(t, k.InitiativeSponsorship.Set(ctx, initID, s))
	msg, broken = keeper.SponsorshipEscrowInvariant(k)(ctx)
	require.True(t, broken)
	require.Contains(t, msg, "contributions sum")
	s.Amount = s.Amount.SubRaw(1)
	require.NoError(t, k.InitiativeSponsorship.Set(ctx, initID, s))
	sf.balances[keeper.SponsorshipEscrowAddress().String()] = math.NewInt(sparkUnit)
	_, broken = keeper.SponsorshipEscrowInvariant(k)(ctx)
	require.True(t, broken)
}

func TestGenesisRoundTripsSparkPay(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	sf.fund(sf.phoenix, 100*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	initID := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 50*sparkUnit)
	_, err := k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(10*sparkUnit))
	require.NoError(t, err)

	exported, err := k.ExportGenesis(ctx)
	require.NoError(t, err)
	require.Len(t, exported.InitiativeSponsorshipList, 1)

	fresh := initFixture(t)
	require.NoError(t, fresh.keeper.InitGenesis(fresh.ctx, *exported))
	s, err := fresh.keeper.InitiativeSponsorship.Get(fresh.ctx, initID)
	require.NoError(t, err)
	require.Equal(t, "10000000", s.Amount.String())
	require.Equal(t, sf.phoenix.String(), s.Contributions[0].Sponsor)
	p, err := fresh.keeper.GetProject(fresh.ctx, projectID)
	require.NoError(t, err)
	require.Equal(t, "500000000", p.ApprovedSpark.String())
	require.Equal(t, "50000000", p.AllocatedSpark.String())
	require.Equal(t, sf.treasury.String(), p.SparkFunder)
	init, err := fresh.keeper.GetInitiative(fresh.ctx, initID)
	require.NoError(t, err)
	require.Equal(t, "50000000", init.SparkReward.String())
}

func TestMigrateSparkPay(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx

	// A network from before SPARK pay: the new values decode as unset, and
	// one project recorded an approved_spark nobody escrowed.
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.ApprenticeTier.MaxSpark = math.Int{}
	params.StandardTier.MaxSpark = math.Int{}
	params.ExpertTier.MaxSpark = math.Int{}
	params.EpicTier.MaxSpark = math.Int{}
	params.MinInitiativeSponsorship = math.Int{}
	require.NoError(t, params.Validate(), "unset values are a valid stored state")
	require.NoError(t, k.Params.Set(ctx, params))
	require.True(t, params.TierMaxSpark(types.InitiativeTier_INITIATIVE_TIER_EPIC).IsZero(), "unset reads as no treasury SPARK")

	creator := sdk.AccAddress([]byte("mig-creator------"))
	recorded, err := k.CreateProject(ctx, creator, "Old", "D", []string{"tag"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical", math.NewInt(1000), math.NewInt(700), false)
	require.NoError(t, err)
	p, err := k.GetProject(ctx, recorded)
	require.NoError(t, err)
	p.Status = types.ProjectStatus_PROJECT_STATUS_ACTIVE
	p.ApprovedBudget = PtrInt(math.NewInt(1000))
	p.ApprovedSpark = PtrInt(math.NewInt(700))
	require.NoError(t, k.Project.Set(ctx, recorded, p))
	plain, err := k.CreateProject(ctx, creator, "Plain", "D", []string{"tag"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical", math.NewInt(1000), math.ZeroInt(), false)
	require.NoError(t, err)

	for round := 0; round < 2; round++ { // running it again changes nothing
		require.NoError(t, k.MigrateSparkPay(ctx))

		got, err := k.Params.Get(ctx)
		require.NoError(t, err)
		defaults := types.DefaultParams()
		require.Equal(t, defaults.ApprenticeTier.MaxSpark, got.ApprenticeTier.MaxSpark)
		require.Equal(t, defaults.StandardTier.MaxSpark, got.StandardTier.MaxSpark)
		require.Equal(t, defaults.ExpertTier.MaxSpark, got.ExpertTier.MaxSpark)
		require.Equal(t, defaults.EpicTier.MaxSpark, got.EpicTier.MaxSpark)
		require.Equal(t, defaults.MinInitiativeSponsorship, got.MinInitiativeSponsorship)
		require.NoError(t, got.Validate())

		p, err = k.GetProject(ctx, recorded)
		require.NoError(t, err)
		require.True(t, keeper.DerefInt(p.ApprovedSpark).IsZero(), "an unbacked figure is cleared")
		require.Equal(t, "700", p.RequestedSpark.String(), "what was asked for is kept")
		require.Equal(t, "1000", p.ApprovedBudget.String(), "the DREAM budget is untouched")
		other, err := k.GetProject(ctx, plain)
		require.NoError(t, err)
		require.True(t, keeper.DerefInt(other.ApprovedSpark).IsZero())
	}
	msg, broken := keeper.ProjectSparkEscrowInvariant(k)(ctx)
	require.False(t, broken, msg)
}

// ---------------------------------------------------------------------------
// Edges: group reclaim and refund, ledger drift, unwired keepers, the query
// ---------------------------------------------------------------------------

func TestGroupSponsorshipReclaimAndRefund(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	sf.fund(sf.phoenix, 100*sparkUnit)
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	later := ctx.WithBlockHeight(ctx.BlockHeight() + int64(params.InitiativeBountyReclaimDelay))

	// A group takes its own sponsorship back while the initiative is OPEN;
	// the member's contribution and the treasury subtotal follow.
	initID := sf.sponsorable(t)
	_, err = k.EscrowSponsorship(ctx, sf.treasury, initID, math.NewInt(15*sparkUnit))
	require.NoError(t, err)
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(5*sparkUnit))
	require.NoError(t, err)
	require.Equal(t, "15000000", k.GetInitiativeSponsorship(ctx, initID).TreasuryAmount.String())

	refunded, err := k.WithdrawSponsorship(later, sf.treasury, initID)
	require.NoError(t, err)
	require.Equal(t, "15000000", refunded.String())
	require.Equal(t, math.NewInt(1000*sparkUnit), sf.bal(sf.treasury))
	s := k.GetInitiativeSponsorship(later, initID)
	require.True(t, s.TreasuryAmount.IsZero(), "the tier cap is free again")
	require.Equal(t, "5000000", s.Amount.String())
	sf.requireInvariants(t)

	// A group that sponsored and was then deleted: on a refund its SPARK goes
	// to the project's council, since nobody can spend from a deleted policy.
	other := sf.sponsorable(t)
	_, err = k.EscrowSponsorship(ctx, sf.treasury, other, math.NewInt(12*sparkUnit))
	require.NoError(t, err)
	delete(sf.groups, sf.treasury.String())
	before := sf.bal(sf.treasury)
	require.NoError(t, k.CloseInitiative(ctx, other, "not needed"))
	council, err := sdk.AccAddressFromBech32(sf.council)
	require.NoError(t, err)
	require.Equal(t, math.NewInt(12*sparkUnit), sf.bal(council))
	require.Equal(t, before, sf.bal(sf.treasury))
}

func TestSparkWithNoLivePayerAndNoDistributionKeeperFails(t *testing.T) {
	// Production always wires the distribution keeper. Without it, and with
	// neither the funder nor the council left, the SPARK must not vanish: the
	// cancellation fails and the escrow keeps it.
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 500*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	delete(sf.groups, sf.treasury.String())
	sf.council = ""
	k.SetDistrKeeper(nil)

	cacheCtx, _ := ctx.CacheContext()
	require.Error(t, k.CancelProject(cacheCtx, projectID, "withdrawn"))
	require.Equal(t, math.NewInt(500*sparkUnit), sf.bal(keeper.ProjectSparkEscrowAddress()))
	require.Equal(t, types.ProjectStatus_PROJECT_STATUS_ACTIVE, sf.getProject(t, projectID).Status)
}

func TestSparkLedgerDriftNeverPaysAnotherInitiativesSpark(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 1000*sparkUnit)
	projectID := sf.project(t, 1000*dreamUnit, 500*sparkUnit)
	initID := sf.initiative(t, projectID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 100*dreamUnit, 50*sparkUnit)
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))
	init, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)

	// The project's ledger lost the reservation (it never should).
	p := sf.getProject(t, projectID)
	p.AllocatedSpark = PtrInt(math.NewInt(10 * sparkUnit))
	require.NoError(t, k.UpdateProject(ctx, p))

	// Paying would draw on SPARK other initiatives may have reserved: pay nothing.
	require.NoError(t, k.PayInitiativeSpark(ctx, init))
	require.True(t, sf.bal(sf.assignee).IsZero())
	require.Equal(t, math.NewInt(500*sparkUnit), sf.bal(keeper.ProjectSparkEscrowAddress()))

	// Releasing is clamped at what the ledger holds, never below zero.
	require.NoError(t, k.RefundInitiativeSpark(ctx, init, "initiative closed"))
	require.True(t, keeper.DerefInt(sf.getProject(t, projectID).AllocatedSpark).IsZero())
}

func TestAnAddressCommonsDoesNotKnowIsNoTreasury(t *testing.T) {
	// When x/commons recognises no policy, nothing is a treasury: no approval
	// may escrow SPARK, and no signer is taken for a group.
	sf := newSparkFixture(t)
	sf.f.commonsKeeper.IsCouncilOrCommitteePolicyFn = func(context.Context, string, string, string) bool { return false }
	sf.f.commonsKeeper.IsGroupPolicyAddressFn = func(context.Context, string) bool { return false }
	sf.fund(sf.treasury, 500*sparkUnit)
	kk, ctx := sf.f.keeper, sf.f.ctx
	id, err := kk.CreateProject(ctx, sf.creator, "Proj", "Desc", []string{"tag"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical",
		math.NewInt(1000*dreamUnit), math.NewInt(300*sparkUnit), false)
	require.NoError(t, err)
	err = kk.ApproveProject(ctx, id, sf.treasury, math.NewInt(1000*dreamUnit), math.NewInt(300*sparkUnit))
	require.Error(t, err)
	require.Equal(t, math.NewInt(500*sparkUnit), sf.bal(sf.treasury))

	// The former policy is now just an account: not a member, so not a sponsor.
	initID := sf.sponsorable(t)
	_, err = kk.EscrowSponsorship(ctx, sf.treasury, initID, math.NewInt(sparkUnit))
	require.ErrorIs(t, err, types.ErrInvalidSponsorship)
}

func TestInitiativeSponsorshipQuery(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	qs := keeper.NewQueryServerImpl(k)

	_, err := qs.InitiativeSponsorship(ctx, nil)
	require.Error(t, err)

	// Nothing sponsored: a zero record, not an error.
	initID := sf.sponsorable(t)
	res, err := qs.InitiativeSponsorship(ctx, &types.QueryInitiativeSponsorshipRequest{InitiativeId: initID})
	require.NoError(t, err)
	require.True(t, res.Sponsorship.Amount.IsZero())
	require.True(t, res.Sponsorship.TreasuryAmount.IsZero())
	require.Empty(t, res.ReclaimStatus)

	sf.fund(sf.phoenix, 100*sparkUnit)
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(10*sparkUnit))
	require.NoError(t, err)
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	delay := int64(params.InitiativeBountyReclaimDelay)

	res, err = qs.InitiativeSponsorship(ctx, &types.QueryInitiativeSponsorshipRequest{InitiativeId: initID})
	require.NoError(t, err)
	require.Len(t, res.ReclaimStatus, 1)
	require.Equal(t, ctx.BlockHeight()+delay, res.ReclaimStatus[0].ReclaimableAtHeight)
	require.False(t, res.ReclaimStatus[0].Reclaimable, "before the delay")

	later := ctx.WithBlockHeight(ctx.BlockHeight() + delay)
	res, err = qs.InitiativeSponsorship(later, &types.QueryInitiativeSponsorshipRequest{InitiativeId: initID})
	require.NoError(t, err)
	require.True(t, res.ReclaimStatus[0].Reclaimable, "OPEN and past the delay")
}
