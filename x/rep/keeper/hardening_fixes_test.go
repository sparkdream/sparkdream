package keeper_test

import (
	"context"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// TestPropagatedConviction_DampenedAndCapped verifies that conviction
// propagated from linked content is folded into per-canonical-staker sqrt
// dampening and the 35% MaxConvictionSharePerMember cap:
//
//  1. A single 0.2 DREAM content stake on an Epic (10,000 DREAM) initiative
//     produces ~141 conviction (sqrt(200_000 * 0.10)), NOT 20,000, so it cannot
//     single-handedly clear required_conviction.
//  2. Even a huge 10,000 DREAM content stake from one staker is capped at 35%
//     of required_conviction.
//  3. One staker staking both directly and on linked content shares ONE 35% cap
//     (cannot stack 35% direct + 35% propagated = 70%).
//  4. Splitting content stakes across multiple linked posts by the same staker
//     gives zero sqrt(N) advantage.
func TestPropagatedConviction_DampenedAndCapped(t *testing.T) {
	f := initFixture(t, WithAuthorizationPolicy(AlwaysAuthorized))
	k := f.keeper
	sdkCtx := sdk.UnwrapSDKContext(f.ctx)

	createdAt := int64(1_000_000)
	// Far enough past createdAt that both initiative and content timeFactor == 1.0.
	sdkCtx = sdkCtx.WithBlockTime(time.Unix(createdAt+30*86400, 0)).WithBlockHeight(500)

	SetupMember(t, &k, sdkCtx, DefaultMemberConfig(TestAddrCreator))
	stakerCfg := DefaultMemberConfig(TestAddrStaker)
	stakerCfg.TrustLevel = types.TrustLevel_TRUST_LEVEL_ESTABLISHED
	SetupMember(t, &k, sdkCtx, stakerCfg)

	// Epic initiative: 10,000 DREAM budget -> required_conviction = 0.2 * sqrt(1e10) = 20,000.
	epicBudget := math.NewInt(10_000_000_000)
	projectID := SetupBasicProject(t, &k, sdkCtx, TestAddrCreator)
	project, err := k.GetProject(sdkCtx, projectID)
	require.NoError(t, err)
	project.ApprovedBudget = keeper.PtrInt(epicBudget.MulRaw(2))
	require.NoError(t, k.UpdateProject(sdkCtx, project))

	initCfg := DefaultInitiativeConfig(TestAddrCreator, projectID)
	initCfg.Tier = types.InitiativeTier_INITIATIVE_TIER_EPIC
	initCfg.RewardAmount = epicBudget.Int64()
	initiativeID := SetupInitiative(t, &k, sdkCtx, initCfg)

	blogType := types.StakeTargetType_STAKE_TARGET_BLOG_CONTENT
	require.NoError(t, k.RegisterContentInitiativeLink(sdkCtx, initiativeID, int32(blogType), 10))
	require.NoError(t, k.RegisterContentInitiativeLink(sdkCtx, initiativeID, int32(blogType), 20))

	// Case 1: 0.2 DREAM (200,000 micro-DREAM) on blog post 10 -> raw propagated = 20,000 -> sqrt = ~141.42 << 20,000.
	smallStake := types.Stake{
		Id:         100,
		Staker:     TestAddrStaker.String(),
		TargetType: blogType,
		TargetId:   10,
		Amount:     math.NewInt(200_000),
		CreatedAt:  createdAt,
	}
	require.NoError(t, k.Stake.Set(sdkCtx, smallStake.Id, smallStake))
	require.NoError(t, k.AddStakeToTargetIndex(sdkCtx, smallStake))

	require.NoError(t, k.UpdateInitiativeConvictionLazy(sdkCtx, initiativeID))
	initAfterSmall, err := k.GetInitiative(sdkCtx, initiativeID)
	require.NoError(t, err)

	expectedSmall, err := math.LegacyNewDec(20_000).ApproxSqrt()
	require.NoError(t, err)
	require.True(t, initAfterSmall.PropagatedConviction.Equal(expectedSmall),
		"0.2 DREAM content stake should yield sqrt(20,000) ~= 141.42, got %s", initAfterSmall.PropagatedConviction)
	require.True(t, initAfterSmall.CurrentConviction.LT(*initAfterSmall.RequiredConviction),
		"a single 0.2 DREAM content stake must not clear an Epic initiative's required conviction")

	// Case 2: Split the same 200,000 micro-DREAM into two 100,000 stakes across two linked posts -> identical conviction.
	smallStake.Amount = math.NewInt(100_000)
	require.NoError(t, k.Stake.Set(sdkCtx, smallStake.Id, smallStake))
	splitStake := types.Stake{
		Id:         101,
		Staker:     TestAddrStaker.String(),
		TargetType: blogType,
		TargetId:   20,
		Amount:     math.NewInt(100_000),
		CreatedAt:  createdAt,
	}
	require.NoError(t, k.Stake.Set(sdkCtx, splitStake.Id, splitStake))
	require.NoError(t, k.AddStakeToTargetIndex(sdkCtx, splitStake))

	require.NoError(t, k.UpdateInitiativeConvictionLazy(sdkCtx, initiativeID))
	initAfterSplit, err := k.GetInitiative(sdkCtx, initiativeID)
	require.NoError(t, err)
	require.True(t, initAfterSplit.CurrentConviction.Equal(*initAfterSmall.CurrentConviction),
		"splitting content stakes across linked posts must give zero sqrt(N) boost")

	// Case 3: Huge 10,000 DREAM content stake from one staker -> capped at 35% of required_conviction (7,000).
	params, err := k.Params.Get(sdkCtx)
	require.NoError(t, err)
	maxPerMember := initAfterSmall.RequiredConviction.Mul(params.MaxConvictionSharePerMember)

	smallStake.Amount = math.NewInt(10_000_000_000)
	require.NoError(t, k.Stake.Set(sdkCtx, smallStake.Id, smallStake))
	require.NoError(t, k.UpdateInitiativeConvictionLazy(sdkCtx, initiativeID))
	initAfterWhale, err := k.GetInitiative(sdkCtx, initiativeID)
	require.NoError(t, err)
	require.True(t, initAfterWhale.CurrentConviction.Equal(maxPerMember),
		"one staker's propagated conviction must be capped at 35%% (%s), got %s", maxPerMember, initAfterWhale.CurrentConviction)
	require.True(t, initAfterWhale.ExternalConviction.Equal(maxPerMember))

	// Case 4: Same staker adds a huge direct initiative stake too -> STILL capped at ONE 35% share (not 70%).
	directStake := types.Stake{
		Id:         102,
		Staker:     TestAddrStaker.String(),
		TargetType: types.StakeTargetType_STAKE_TARGET_INITIATIVE,
		TargetId:   initiativeID,
		Amount:     math.NewInt(10_000_000_000),
		CreatedAt:  createdAt,
	}
	require.NoError(t, k.Stake.Set(sdkCtx, directStake.Id, directStake))
	require.NoError(t, k.AddStakeToTargetIndex(sdkCtx, directStake))

	require.NoError(t, k.UpdateInitiativeConvictionLazy(sdkCtx, initiativeID))
	initAfterBoth, err := k.GetInitiative(sdkCtx, initiativeID)
	require.NoError(t, err)
	require.True(t, initAfterBoth.CurrentConviction.Equal(maxPerMember),
		"direct + propagated stakes from one staker must share ONE 35%% cap (%s), got %s",
		maxPerMember, initAfterBoth.CurrentConviction)
	require.True(t, initAfterBoth.PropagatedConviction.IsZero(),
		"propagated delta should be zero once the staker already hits the 35%% cap via direct stake")
}

// TestMigrationStakeCanonicalization_ConvictionAndBonus verifies that stakes
// placed before and after a member key migration (linked by a Tombstone) are
// aggregated under ONE canonical member in both UpdateInitiativeConvictionLazy
// and DistributeInitiativeCompletionBonus, so migration cannot split stakes to
// gain a sqrt(2) boost or breach the 35% per-member cap.
func TestMigrationStakeCanonicalization_ConvictionAndBonus(t *testing.T) {
	f := initFixture(t, WithAuthorizationPolicy(AlwaysAuthorized))
	k := f.keeper
	sdkCtx := sdk.UnwrapSDKContext(f.ctx)

	createdAt := int64(1_000_000)
	sdkCtx = sdkCtx.WithBlockTime(time.Unix(createdAt+30*86400, 0)).WithBlockHeight(500)

	oldKey := sdk.AccAddress([]byte("mig-old-staker--"))
	newKey := sdk.AccAddress([]byte("mig-new-staker--"))
	peer := sdk.AccAddress([]byte("mig-peer-staker-"))

	SetupMember(t, &k, sdkCtx, DefaultMemberConfig(TestAddrCreator))
	newCfg := DefaultMemberConfig(newKey)
	newCfg.TrustLevel = types.TrustLevel_TRUST_LEVEL_ESTABLISHED
	SetupMember(t, &k, sdkCtx, newCfg)
	peerCfg := DefaultMemberConfig(peer)
	peerCfg.TrustLevel = types.TrustLevel_TRUST_LEVEL_ESTABLISHED
	SetupMember(t, &k, sdkCtx, peerCfg)

	// Record tombstone: oldKey migrated to newKey.
	require.NoError(t, k.Tombstones.Set(sdkCtx, oldKey.String(), types.Tombstone{
		Canonical: newKey.String(),
	}))

	_, initiativeID := SetupProjectWithInitiative(t, &k, sdkCtx, TestAddrCreator)
	initiative, err := k.GetInitiative(sdkCtx, initiativeID)
	require.NoError(t, err)
	params, err := k.Params.Get(sdkCtx)
	require.NoError(t, err)
	maxPerMember := initiative.RequiredConviction.Mul(params.MaxConvictionSharePerMember)

	// Place a large stake under oldKey and a large stake under newKey.
	// Without canonicalization these would be treated as two stakers and yield 2 * maxPerMember (70%).
	huge := math.NewInt(5_000_000_000)
	for i, staker := range []string{oldKey.String(), newKey.String()} {
		st := types.Stake{
			Id:         uint64(200 + i),
			Staker:     staker,
			TargetType: types.StakeTargetType_STAKE_TARGET_INITIATIVE,
			TargetId:   initiativeID,
			Amount:     huge,
			CreatedAt:  createdAt,
		}
		require.NoError(t, k.Stake.Set(sdkCtx, st.Id, st))
		require.NoError(t, k.AddStakeToTargetIndex(sdkCtx, st))
	}

	require.NoError(t, k.UpdateInitiativeConvictionLazy(sdkCtx, initiativeID))
	updated, err := k.GetInitiative(sdkCtx, initiativeID)
	require.NoError(t, err)
	require.True(t, updated.CurrentConviction.Equal(maxPerMember),
		"pre- and post-migration stakes must share ONE 35%% cap (%s), got %s", maxPerMember, updated.CurrentConviction)
	require.True(t, updated.ExternalConviction.Equal(maxPerMember))

	// Add an independent peer with the same huge stake -> both cap at maxPerMember (1:1 equal bonus split).
	peerStake := types.Stake{
		Id:         202,
		Staker:     peer.String(),
		TargetType: types.StakeTargetType_STAKE_TARGET_INITIATIVE,
		TargetId:   initiativeID,
		Amount:     huge,
		CreatedAt:  createdAt,
	}
	require.NoError(t, k.Stake.Set(sdkCtx, peerStake.Id, peerStake))
	require.NoError(t, k.AddStakeToTargetIndex(sdkCtx, peerStake))

	newBefore, err := k.GetMember(sdkCtx, newKey)
	require.NoError(t, err)
	peerBefore, err := k.GetMember(sdkCtx, peer)
	require.NoError(t, err)

	require.NoError(t, k.DistributeInitiativeCompletionBonus(sdkCtx, initiativeID, *initiative.Budget))

	newAfter, err := k.GetMember(sdkCtx, newKey)
	require.NoError(t, err)
	peerAfter, err := k.GetMember(sdkCtx, peer)
	require.NoError(t, err)

	newGain := newAfter.DreamBalance.Sub(*newBefore.DreamBalance)
	peerGain := peerAfter.DreamBalance.Sub(*peerBefore.DreamBalance)
	require.True(t, newGain.IsPositive(), "migrated member should receive bonus at canonical address")
	require.Equal(t, peerGain.String(), newGain.String(),
		"migrated member with 2 alias stakes must earn the exact same bonus as peer with 1 capped stake, not 2x")
}

// TestSentinelCurationCannotManufactureAccuracyForSparkPool verifies that
// confirmed forum curation proposals (ActionKindForumCuration) do NOT credit
// the contested-verdict accuracy ring or EpochAppealsResolved, so a sentinel
// colluding with a 2-hop thread author cannot qualify for the sentinel SPARK
// pool with zero moderation work and zero juries.
func TestSentinelCurationCannotManufactureAccuracyForSparkPool(t *testing.T) {
	rf := newSentinelRewardFixture(t)
	rf.ctx = rf.ctx.WithBlockHeight(10)

	addr := sdk.AccAddress([]byte("cur-farm-sentinel---"))
	addrStr, err := rf.addressCodec.BytesToString(addr)
	require.NoError(t, err)

	key := collections.Join(int32(types.RoleType_ROLE_TYPE_CONTENT_SENTINEL), addrStr)
	require.NoError(t, rf.keeper.BondedRoles.Set(rf.ctx, key, types.BondedRole{
		Address:    addrStr,
		RoleType:   types.RoleType_ROLE_TYPE_CONTENT_SENTINEL,
		BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL,
	}))

	// Record 15 confirmed curations (more than MinAppealsForAccuracy=10) with zero hides/moderation appeals.
	for i := 0; i < 15; i++ {
		require.NoError(t, rf.keeper.RecordRoleAction(rf.ctx, types.RoleType_ROLE_TYPE_CONTENT_SENTINEL, addrStr, types.ActionKindForumCuration))
		require.NoError(t, rf.keeper.RecordRoleOutcome(rf.ctx, types.RoleType_ROLE_TYPE_CONTENT_SENTINEL, addrStr, types.ActionKindForumCuration, true))
	}

	ra, err := rf.keeper.GetRoleActivity(rf.ctx, types.RoleType_ROLE_TYPE_CONTENT_SENTINEL, addrStr)
	require.NoError(t, err)
	require.Equal(t, uint64(15), ra.UpheldActions[types.ActionKindForumCuration], "lifetime curation count kept for audit")
	require.Zero(t, ra.EpochAppealsResolved, "curations must not inflate EpochAppealsResolved")

	upheld, overturned := rf.keeper.GetRoleWindowedAccuracy(rf.ctx, types.RoleType_ROLE_TYPE_CONTENT_SENTINEL, addrStr, 1, 6)
	require.Zero(t, upheld+overturned, "curations must not populate the contested-verdict accuracy window")

	rf.bankKeeper.GetBalanceFn = func(_ context.Context, _ sdk.AccAddress, denom string) sdk.Coin {
		return sdk.NewCoin(denom, math.NewInt(1_000_000))
	}
	sendCount := 0
	rf.bankKeeper.SendCoinsFn = func(_ context.Context, _ sdk.AccAddress, _ sdk.AccAddress, _ sdk.Coins) error {
		sendCount++
		return nil
	}

	require.NoError(t, rf.keeper.DistributeSentinelRewards(rf.ctx))
	require.Zero(t, sendCount, "curation-only sentinel with zero moderation appeals must earn 0 SPARK")
}

// TestCuratorAndReviewerRequireEpochActivityAndMinDecided verifies that neither
// the curator pool nor the reviewer pool pays out on a single staged challenge
// (below MinAppealsForAccuracy) or passively in an epoch with zero role work.
func TestCuratorAndReviewerRequireEpochActivityAndMinDecided(t *testing.T) {
	t.Run("curator with 1 upheld challenge earns nothing", func(t *testing.T) {
		f := initFixture(t)
		k := f.keeper
		addr := sdk.AccAddress([]byte("cur-one-chal----"))
		mkReviewMember(t, k, f.ctx, addr, "500.0")
		mkScoredCurator(t, f, addr, 1, 0) // 1 decided < MinAppealsForAccuracy (10)

		ledger := installLedger(f)
		fundCuratorPool(f, ledger, math.NewInt(1_000_000))
		ctx := curatorEpochCtx(t, f)

		require.NoError(t, k.DistributeCuratorRewards(ctx))
		require.True(t, f.bankKeeper.GetBalance(ctx, addr, k.BondDenom(ctx)).Amount.IsZero(),
			"1 decided challenge must not unlock curator SPARK pool")
	})

	t.Run("curator with 10 upheld challenges but 0 epoch activity earns nothing", func(t *testing.T) {
		f := initFixture(t)
		k := f.keeper
		addr := sdk.AccAddress([]byte("cur-idle-ep-----"))
		mkReviewMember(t, k, f.ctx, addr, "500.0")
		bondCurator(t, k, f.ctx, addr, 100_000_000)
		// 10 decided outcomes in the window, NO RecordRoleAction this epoch.
		for i := 0; i < 10; i++ {
			require.NoError(t, k.RecordRoleOutcome(f.ctx,
				types.RoleType_ROLE_TYPE_COLLECT_CURATOR, addr.String(), types.ActionKindCollectCuration, true))
		}

		ledger := installLedger(f)
		fundCuratorPool(f, ledger, math.NewInt(1_000_000))
		ctx := curatorEpochCtx(t, f)

		require.NoError(t, k.DistributeCuratorRewards(ctx))
		require.True(t, f.bankKeeper.GetBalance(ctx, addr, k.BondDenom(ctx)).Amount.IsZero(),
			"idle curator with zero epoch ratings must earn nothing")
	})

	t.Run("reviewer with 1 upheld challenge earns nothing", func(t *testing.T) {
		f := initFixture(t)
		k := f.keeper
		addr := sdk.AccAddress([]byte("rw-one-chal-----"))
		mkReviewMember(t, k, f.ctx, addr, "500.0")
		mkScoredReviewer(t, f, addr, 1, 0) // 1 decided < MinAppealsForAccuracy (10)

		ledger := installLedger(f)
		fundReviewerPool(f, ledger, math.NewInt(1_000_000))
		params, err := k.Params.Get(f.ctx)
		require.NoError(t, err)
		ctx := f.ctx.WithBlockHeight(int64(params.ReviewerRewardEpochBlocks))

		require.NoError(t, k.DistributeReviewerRewards(ctx))
		require.True(t, f.bankKeeper.GetBalance(ctx, addr, k.BondDenom(ctx)).Amount.IsZero(),
			"1 decided challenge must not unlock reviewer SPARK pool")
	})

	t.Run("reviewer with 10 upheld challenges but 0 epoch activity earns nothing", func(t *testing.T) {
		f := initFixture(t)
		k := f.keeper
		addr := sdk.AccAddress([]byte("rw-idle-ep------"))
		mkReviewMember(t, k, f.ctx, addr, "500.0")
		bondReviewer(t, k, f.ctx, addr, 100_000_000)
		// 10 decided outcomes in the window, NO RecordRoleAction this epoch.
		for i := 0; i < 10; i++ {
			require.NoError(t, k.RecordRoleOutcome(f.ctx,
				types.RoleType_ROLE_TYPE_INITIATIVE_REVIEWER, addr.String(), types.ActionKindInitiativeReview, true))
		}

		ledger := installLedger(f)
		fundReviewerPool(f, ledger, math.NewInt(1_000_000))
		params, err := k.Params.Get(f.ctx)
		require.NoError(t, err)
		ctx := f.ctx.WithBlockHeight(int64(params.ReviewerRewardEpochBlocks))

		require.NoError(t, k.DistributeReviewerRewards(ctx))
		require.True(t, f.bankKeeper.GetBalance(ctx, addr, k.BondDenom(ctx)).Amount.IsZero(),
			"idle reviewer with zero epoch verdicts must earn nothing")
	})
}
