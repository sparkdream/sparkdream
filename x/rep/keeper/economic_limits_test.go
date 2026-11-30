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

// The per-member limits on shared budgets (types/economic_limits.go). The
// test build ships the role pay cap and the trust-level weights off, so each
// test sets the param it covers.

// A lone eligible sentinel is paid the per-holder cap, not the whole pool.
func TestRoleRewardCap_LoneHolderDoesNotTakeThePool(t *testing.T) {
	rf := newSentinelRewardFixture(t)
	rf.ctx = rf.ctx.WithBlockHeight(10)

	params, err := rf.keeper.Params.Get(rf.ctx)
	require.NoError(t, err)
	// 400 per sentinel reward epoch (10 blocks), expressed per rep epoch.
	params.MaxRoleRewardPerHolderPerEpoch = math.NewInt(400 * params.EpochBlocks / 10)
	require.NoError(t, rf.keeper.Params.Set(rf.ctx, params))

	addr := rf.seedSentinel(t, []byte("happy-sentinel-aaaa"),
		types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, happyCounters())

	rf.bankKeeper.GetBalanceFn = func(_ context.Context, _ sdk.AccAddress, denom string) sdk.Coin {
		return sdk.NewCoin(denom, math.NewInt(10_000))
	}
	sent := map[string]math.Int{}
	rf.bankKeeper.SendCoinsFn = func(_ context.Context, _ sdk.AccAddress, to sdk.AccAddress, amt sdk.Coins) error {
		sent[to.String()] = amt[0].Amount
		return nil
	}

	require.NoError(t, rf.keeper.DistributeSentinelRewards(rf.ctx))
	require.Len(t, sent, 1)
	require.Equal(t, "400", sent[addr].String(), "the rest of the 10,000 pool stays in the pool")
}

// With no cap the lone holder still takes the pool (the test-build default).
func TestRoleRewardCap_ZeroIsNoCap(t *testing.T) {
	rf := newSentinelRewardFixture(t)
	rf.ctx = rf.ctx.WithBlockHeight(10)

	addr := rf.seedSentinel(t, []byte("happy-sentinel-aaaa"),
		types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, happyCounters())
	rf.bankKeeper.GetBalanceFn = func(_ context.Context, _ sdk.AccAddress, denom string) sdk.Coin {
		return sdk.NewCoin(denom, math.NewInt(10_000))
	}
	sent := map[string]math.Int{}
	rf.bankKeeper.SendCoinsFn = func(_ context.Context, _ sdk.AccAddress, to sdk.AccAddress, amt sdk.Coins) error {
		sent[to.String()] = amt[0].Amount
		return nil
	}
	require.NoError(t, rf.keeper.DistributeSentinelRewards(rf.ctx))
	require.Equal(t, "10000", sent[addr].String())
}

// completableFor builds an initiative of the given budget that assignee can
// complete at once.
func completableFor(t *testing.T, k keeper.Keeper, ctx sdk.Context, assignee sdk.AccAddress, budget math.Int, suffix string) uint64 {
	t.Helper()
	blank := func(addr sdk.AccAddress, balance int64) types.Member {
		return types.Member{
			Address: addr.String(), DreamBalance: PtrInt(math.NewInt(balance)),
			StakedDream: PtrInt(math.ZeroInt()), LifetimeEarned: PtrInt(math.ZeroInt()),
			LifetimeBurned: PtrInt(math.ZeroInt()), ReputationScores: map[string]string{"backend": "100.0"},
			TrustLevel: types.TrustLevel_TRUST_LEVEL_ESTABLISHED,
		}
	}
	creator := sdk.AccAddress([]byte("creator" + suffix))
	require.NoError(t, k.Member.Set(ctx, creator.String(), blank(creator, 0)))
	if _, err := k.Member.Get(ctx, assignee.String()); err != nil {
		require.NoError(t, k.Member.Set(ctx, assignee.String(), blank(assignee, 0)))
	}
	staker := sdk.AccAddress([]byte("staker" + suffix))
	require.NoError(t, k.Member.Set(ctx, staker.String(), blank(staker, 100000)))

	projID, err := k.CreateProject(ctx, creator, "P"+suffix, "D", []string{"backend"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical", math.NewInt(100000), math.NewInt(1000), false)
	require.NoError(t, err)
	require.NoError(t, k.ApproveProject(ctx, projID, sdk.AccAddress([]byte("approver")), math.NewInt(100000), math.NewInt(1000)))
	initID, err := k.CreateInitiative(ctx, creator, projID, "T"+suffix, "D", []string{"backend"},
		types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, budget)
	require.NoError(t, err)
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, assignee))
	require.NoError(t, k.SubmitInitiativeWork(ctx, initID, assignee, "deliverable"))
	_, err = k.CreateStake(ctx, staker, types.StakeTargetType_STAKE_TARGET_INITIATIVE, initID, "", math.NewInt(10000))
	require.NoError(t, err)

	init, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	init.CurrentConviction = PtrDec(keeper.DerefDec(init.RequiredConviction).Mul(math.LegacyNewDec(3)))
	init.ExternalConviction = PtrDec(keeper.DerefDec(init.RequiredConviction).Mul(math.LegacyNewDec(3)))
	require.NoError(t, k.UpdateInitiative(ctx, init))
	advanceToCompletable(t, k, ctx, initID)
	return initID
}

// One member's completions mint at most their share of the season cap; other
// members are not affected, and a new season starts the member at zero.
func TestMemberInitiativeRewardShare(t *testing.T) {
	fixture := initFixture(t)
	k := fixture.keeper
	ctx := fixture.ctx

	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.MaxInitiativeRewardsPerSeason = math.NewInt(1000)
	params.MaxMemberInitiativeRewardShare = math.LegacyNewDecWithPrec(15, 2) // 150 per member
	require.NoError(t, k.Params.Set(ctx, params))
	require.NoError(t, k.InitSeasonalPool(ctx, 1))

	phoenix := sdk.AccAddress([]byte("phoenix-assignee"))
	aurora := sdk.AccAddress([]byte("aurora-assignee-"))

	// 100 of 150: fits.
	require.NoError(t, k.CompleteInitiative(ctx, completableFor(t, k, ctx, phoenix, math.NewInt(100), "_a")))
	member, err := k.Member.Get(ctx, phoenix.String())
	require.NoError(t, err)
	used, err := k.MemberInitiativeRewardsThisSeason(ctx, member)
	require.NoError(t, err)
	require.Equal(t, "100", used.String())

	// 100 more would be 200 of 150: refused, although the season cap (1000)
	// has room.
	second := completableFor(t, k, ctx, phoenix, math.NewInt(100), "_b")
	cacheCtx, _ := ctx.CacheContext()
	err = k.CompleteInitiative(cacheCtx, second)
	require.ErrorIs(t, err, types.ErrMemberInitiativeRewardCap)

	// Another member still completes.
	require.NoError(t, k.CompleteInitiative(ctx, completableFor(t, k, ctx, aurora, math.NewInt(100), "_c")))

	// A new season: the counter left from season 1 reads as zero and the
	// refused initiative completes.
	fixture.seasonKeeper.GetCurrentSeasonFn = func(context.Context) (types.SeasonState, error) {
		return types.SeasonState{Number: 2}, nil
	}
	require.NoError(t, k.InitSeasonalPool(ctx, 2))
	require.NoError(t, k.CompleteInitiative(ctx, second))
	member, err = k.Member.Get(ctx, phoenix.String())
	require.NoError(t, err)
	used, err = k.MemberInitiativeRewardsThisSeason(ctx, member)
	require.NoError(t, err)
	require.Equal(t, "100", used.String())
}

// A share of zero means no per-member cap.
func TestMemberInitiativeRewardShare_ZeroIsNoCap(t *testing.T) {
	fixture := initFixture(t)
	k := fixture.keeper
	ctx := fixture.ctx

	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.MaxInitiativeRewardsPerSeason = math.NewInt(1000)
	params.MaxMemberInitiativeRewardShare = math.LegacyZeroDec()
	require.NoError(t, k.Params.Set(ctx, params))
	require.NoError(t, k.InitSeasonalPool(ctx, 1))

	phoenix := sdk.AccAddress([]byte("phoenix-assignee"))
	require.NoError(t, k.CompleteInitiative(ctx, completableFor(t, k, ctx, phoenix, math.NewInt(100), "_a")))
	require.NoError(t, k.CompleteInitiative(ctx, completableFor(t, k, ctx, phoenix, math.NewInt(100), "_b")))
}

// An external staker's conviction counts toward the external floor by trust
// level; total conviction does not change.
func TestExternalConvictionWeighsTrustLevel(t *testing.T) {
	fixture := initFixture(t)
	k := fixture.keeper
	ctx := fixture.ctx

	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.NewMemberExternalConvictionWeight = math.LegacyNewDecWithPrec(25, 2)
	params.ProvisionalMemberExternalConvictionWeight = math.LegacyNewDecWithPrec(5, 1)
	require.NoError(t, k.Params.Set(ctx, params))

	assignee := sdk.AccAddress([]byte("tw-assignee-addr"))
	backer := sdk.AccAddress([]byte("tw-backer-addr--"))
	mkInvitedMember(t, k, ctx, assignee, "")
	mkInvitedMember(t, k, ctx, backer, "")

	projectID, err := k.CreateProject(ctx, assignee, "Perm", "Desc", []string{"tag"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical",
		math.ZeroInt(), math.ZeroInt(), true)
	require.NoError(t, err)
	initID, err := k.CreateInitiative(ctx, assignee, projectID, "Task", "D", []string{"tag"},
		types.InitiativeTier_INITIATIVE_TIER_STANDARD,
		types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(1000))
	require.NoError(t, err)
	_, err = k.CreateStake(ctx, backer, types.StakeTargetType_STAKE_TARGET_INITIATIVE, initID, "", math.NewInt(5000))
	require.NoError(t, err)
	ctx = ctx.WithBlockTime(ctx.BlockTime().Add(14 * 24 * time.Hour))

	for _, tc := range []struct {
		level  types.TrustLevel
		weight math.LegacyDec
	}{
		{types.TrustLevel_TRUST_LEVEL_NEW, math.LegacyNewDecWithPrec(25, 2)},
		{types.TrustLevel_TRUST_LEVEL_PROVISIONAL, math.LegacyNewDecWithPrec(5, 1)},
		{types.TrustLevel_TRUST_LEVEL_ESTABLISHED, math.LegacyOneDec()},
		{types.TrustLevel_TRUST_LEVEL_CORE, math.LegacyOneDec()},
	} {
		member, err := k.Member.Get(ctx, backer.String())
		require.NoError(t, err)
		member.TrustLevel = tc.level
		require.NoError(t, k.Member.Set(ctx, backer.String(), member))
		require.NoError(t, k.UpdateInitiativeConviction(ctx, initID))

		initiative, err := k.GetInitiative(ctx, initID)
		require.NoError(t, err)
		total := keeper.DerefDec(initiative.CurrentConviction)
		require.True(t, total.IsPositive())
		require.Equal(t, total.Mul(tc.weight).String(), keeper.DerefDec(initiative.ExternalConviction).String(),
			"%s backer", tc.level)
	}
}
