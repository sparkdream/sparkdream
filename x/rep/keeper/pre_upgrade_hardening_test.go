package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

type stubSessionBudget struct {
	maxSparkPerExec math.Int
	maxSparkTotal   math.Int
	sparkSpent      math.Int
	maxDreamPerExec math.Int
	maxDreamTotal   math.Int
	dreamSpent      math.Int
}

func (s *stubSessionBudget) ConsumeSpark(amount math.Int) error {
	if s.maxSparkPerExec.IsPositive() && amount.GT(s.maxSparkPerExec) {
		return types.ErrSessionSparkCapExceeded
	}
	if s.maxSparkTotal.IsPositive() && s.sparkSpent.Add(amount).GT(s.maxSparkTotal) {
		return types.ErrSessionSparkCapExceeded
	}
	s.sparkSpent = s.sparkSpent.Add(amount)
	return nil
}

func (s *stubSessionBudget) ConsumeDream(amount math.Int) error {
	if s.maxDreamPerExec.IsPositive() && amount.GT(s.maxDreamPerExec) {
		return types.ErrSessionStakeCapExceeded
	}
	if s.maxDreamTotal.IsPositive() && s.dreamSpent.Add(amount).GT(s.maxDreamTotal) {
		return types.ErrSessionStakeCapExceeded
	}
	s.dreamSpent = s.dreamSpent.Add(amount)
	return nil
}

// Item 1: Mandatory review + SPARK-aware conviction on SPARK-bearing initiatives.
func TestSparkInitiativeMandatoryReviewAndConvictionScaling(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 500*sparkUnit)

	// Tiny 2-DREAM budget, 20-SPARK project (ratio 10 SPARK per DREAM).
	projID := sf.project(t, 20*dreamUnit, 200*sparkUnit)

	// Create a tiny 2-DREAM Apprentice initiative (normally exempt from review
	// because 2 DREAM < ReviewRequiredAboveBudget = 100 DREAM) with 20 SPARK.
	initID, err := k.CreateInitiative(ctx, sf.creator, projID, "SmallDreamBigSpark", "D", []string{"tag"},
		types.InitiativeTier_INITIATIVE_TIER_APPRENTICE,
		types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(2*dreamUnit))
	require.NoError(t, err)

	initBefore, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	convBefore := keeper.DerefDec(initBefore.RequiredConviction)

	// Before SPARK is attached, no review is required.
	proj, err := k.GetProject(ctx, projID)
	require.NoError(t, err)
	require.Equal(t, uint32(0), keeper.RequiredVerifiersFor(func() types.Params { p, _ := k.Params.Get(ctx); return p }(), initBefore, proj))

	// Reserve 20 SPARK -> triggers mandatory review AND ratchets RequiredConviction
	// up from sqrt(2M) to sqrt(20M * 10 = 200M).
	require.NoError(t, k.ReserveInitiativeSpark(ctx, initID, math.NewInt(20*sparkUnit)))

	initAfter, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, uint32(1), keeper.RequiredVerifiersFor(params, initAfter, proj),
		"any initiative with spark_reward > 0 must require at least 1 reviewer")
	require.True(t, keeper.DerefDec(initAfter.RequiredConviction).GT(convBefore),
		"required_conviction must scale up with spark_conviction_weight")
}

// Item 3 (Layers 1, 2, 3): Session-key SPARK/stake ceilings, non-delegable
// MsgReserveInitiativeSpark, and per-session budget debit.
func TestThreeLayerSessionKeySafety(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	ms := keeper.NewMsgServerImpl(k)
	sf.fund(sf.treasury, 5000*sparkUnit)

	projID := sf.project(t, 10000*dreamUnit, 5000*sparkUnit)

	// Layer 1: session-executed MsgCreateInitiative rejects spark_reward > 200 SPARK.
	sessCtx := sdk.UnwrapSDKContext(ctx).WithValue(commontypes.ContextKeySessionExec, sf.creator.String())
	bigSpark := math.NewInt(500 * sparkUnit)
	budget := math.NewInt(1000 * dreamUnit)
	_, err := ms.CreateInitiative(sessCtx, &types.MsgCreateInitiative{
		Creator:     sf.creator.String(),
		ProjectId:   projID,
		Title:       "TooMuchSpark",
		Description: "D",
		Tags:        []string{"tag"},
		Tier:        uint64(types.InitiativeTier_INITIATIVE_TIER_EXPERT),
		Category:    uint64(types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE),
		Budget:      &budget,
		SparkReward: &bigSpark,
	})
	require.ErrorIs(t, err, types.ErrSessionSparkCapExceeded)

	// Layer 3: user-chosen per-session cap stricter than Layer 1 blocks 100 SPARK
	// when session max_spark_per_exec is 50 SPARK.
	tracker := &stubSessionBudget{
		maxSparkPerExec: math.NewInt(50 * sparkUnit),
		maxSparkTotal:   math.NewInt(80 * sparkUnit),
		sparkSpent:      math.ZeroInt(),
		maxDreamPerExec: math.NewInt(100 * dreamUnit),
		maxDreamTotal:   math.NewInt(150 * dreamUnit),
		dreamSpent:      math.ZeroInt(),
	}
	budgetCtx := sessCtx.WithValue(commontypes.ContextKeySessionBudget, tracker)
	hundredSpark := math.NewInt(100 * sparkUnit)
	_, err = ms.CreateInitiative(budgetCtx, &types.MsgCreateInitiative{
		Creator:     sf.creator.String(),
		ProjectId:   projID,
		Title:       "OverSessionBudget",
		Description: "D",
		Tags:        []string{"tag"},
		Tier:        uint64(types.InitiativeTier_INITIATIVE_TIER_EXPERT),
		Category:    uint64(types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE),
		Budget:      &budget,
		SparkReward: &hundredSpark,
	})
	require.ErrorIs(t, err, types.ErrSessionSparkCapExceeded)

	// Within Layer 1 & Layer 3: 40 SPARK succeeds and debits tracker.
	fortySpark := math.NewInt(40 * sparkUnit)
	resp, err := ms.CreateInitiative(budgetCtx, &types.MsgCreateInitiative{
		Creator:     sf.creator.String(),
		ProjectId:   projID,
		Title:       "AgentDraft",
		Description: "D",
		Tags:        []string{"tag"},
		Tier:        uint64(types.InitiativeTier_INITIATIVE_TIER_EXPERT),
		Category:    uint64(types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE),
		Budget:      &budget,
		SparkReward: &fortySpark,
	})
	require.NoError(t, err)
	require.Equal(t, fortySpark, tracker.sparkSpent)

	// Layer 2: MsgReserveInitiativeSpark is refused under session execution...
	_, err = ms.ReserveInitiativeSpark(sessCtx, &types.MsgReserveInitiativeSpark{
		Creator:      sf.creator.String(),
		InitiativeId: resp.InitiativeId,
		Amount:       math.NewInt(200 * sparkUnit),
	})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// ...and succeeds from the main key, attaching additional SPARK cleanly.
	rResp, err := ms.ReserveInitiativeSpark(ctx, &types.MsgReserveInitiativeSpark{
		Creator:      sf.creator.String(),
		InitiativeId: resp.InitiativeId,
		Amount:       math.NewInt(200 * sparkUnit),
	})
	require.NoError(t, err)
	require.Equal(t, math.NewInt(240*sparkUnit), rResp.Total)

	// Layer 1 & 3 on MsgStake: session key rejects stake > MaxSessionStakeAmount
	// (500 DREAM) and rejects stake > user's max_dream_per_exec (100 DREAM).
	require.NoError(t, k.MintDREAM(ctx, sf.aurora, math.NewInt(1000*dreamUnit)))
	auroraSessCtx := sdk.UnwrapSDKContext(ctx).
		WithValue(commontypes.ContextKeySessionExec, sf.aurora.String()).
		WithValue(commontypes.ContextKeySessionBudget, tracker)
	hugeStake := math.NewInt(600 * dreamUnit)
	_, err = ms.Stake(auroraSessCtx, &types.MsgStake{
		Staker:     sf.aurora.String(),
		TargetType: types.StakeTargetType_STAKE_TARGET_INITIATIVE,
		TargetId:   resp.InitiativeId,
		Amount:     &hugeStake,
	})
	require.ErrorIs(t, err, types.ErrSessionStakeCapExceeded)

	overUserStake := math.NewInt(120 * dreamUnit)
	_, err = ms.Stake(auroraSessCtx, &types.MsgStake{
		Staker:     sf.aurora.String(),
		TargetType: types.StakeTargetType_STAKE_TARGET_INITIATIVE,
		TargetId:   resp.InitiativeId,
		Amount:     &overUserStake,
	})
	require.ErrorIs(t, err, types.ErrSessionStakeCapExceeded)

	okStake := math.NewInt(80 * dreamUnit)
	_, err = ms.Stake(auroraSessCtx, &types.MsgStake{
		Staker:     sf.aurora.String(),
		TargetType: types.StakeTargetType_STAKE_TARGET_INITIATIVE,
		TargetId:   resp.InitiativeId,
		Amount:     &okStake,
	})
	require.NoError(t, err)
	require.Equal(t, okStake, tracker.dreamSpent)
}

// Item 4a: Assignee who sits on project.SparkFunder triggers self-assigned gates
// (self-assign bond + 75% external conviction) when initiative has spark_reward > 0.
func TestSparkFunderMemberTreatedAsSelfAssigned(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 500*sparkUnit)
	// Make sf.assignee a member of sf.treasury (project.SparkFunder).
	sf.groups[sf.treasury.String()][sf.assignee.String()] = true

	projID := sf.project(t, 1000*dreamUnit, 200*sparkUnit)
	initID := sf.initiative(t, projID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 500*dreamUnit, 50*sparkUnit)

	// Fund assignee so self-assign bond (10% of 500 = 50 DREAM) can be locked.
	require.NoError(t, k.MintDREAM(ctx, sf.assignee, math.NewInt(100*dreamUnit)))
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))

	init, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	require.True(t, keeper.DerefInt(init.SelfAssignBond).IsPositive(),
		"assignee belonging to project.SparkFunder must post self-assign bond when spark_reward > 0")
}

// Item 7: Anonymous whistleblower challenge via x/shield (zero stake, zero DREAM
// reward, max 1 per initiative, still slashes assignee and protects SPARK).
func TestAnonymousShieldedChallengeFlow(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	sf.fund(sf.treasury, 500*sparkUnit)

	projID := sf.project(t, 1000*dreamUnit, 200*sparkUnit)
	initID := sf.initiative(t, projID, types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, 100*dreamUnit, 20*sparkUnit)
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))
	require.NoError(t, k.SubmitInitiativeWork(ctx, initID, sf.assignee, "https://example.org/bad"))

	shieldAddr := authtypes.NewModuleAddress("shield")
	shieldCtx := sdk.UnwrapSDKContext(ctx).WithValue(commontypes.ContextKeyShieldExec, true)

	// Positive stake on an anonymous challenge is refused.
	_, err := k.CreateChallenge(shieldCtx, shieldAddr, initID, "bad work", nil, math.NewInt(50*dreamUnit))
	require.ErrorIs(t, err, types.ErrAnonymousChallengeZeroStake)

	// Zero-stake anonymous challenge succeeds through verified shield context.
	chalID, err := k.CreateChallenge(shieldCtx, shieldAddr, initID, "collusion whistleblow", nil, math.ZeroInt())
	require.NoError(t, err)

	chal, err := k.GetChallenge(ctx, chalID)
	require.NoError(t, err)
	require.True(t, chal.Anonymous)
	require.True(t, keeper.DerefInt(chal.StakedDream).IsZero())

	// Rejecting the anonymous challenge cleanly restores the initiative without
	// trying to BurnLockedDREAM on the shield module address.
	require.NoError(t, k.RejectChallenge(ctx, chalID))

	// A second anonymous challenge on the same initiative is refused (anti-grief).
	_, err = k.CreateChallenge(shieldCtx, shieldAddr, initID, "second anon try", nil, math.ZeroInt())
	require.ErrorIs(t, err, types.ErrAnonymousChallengeAlreadyFiled)

	// Test UpholdChallenge on a fresh anonymous challenge: assignee is slashed,
	// SPARK is refunded, and shield receives zero DREAM reward.
	initID2 := sf.initiative(t, projID, types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, 100*dreamUnit, 20*sparkUnit)
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID2, sf.assignee))
	require.NoError(t, k.SubmitInitiativeWork(ctx, initID2, sf.assignee, "https://example.org/bad2"))

	chalID2, err := k.CreateChallenge(shieldCtx, shieldAddr, initID2, "bad work 2", nil, math.ZeroInt())
	require.NoError(t, err)
	require.NoError(t, k.UpholdChallenge(ctx, chalID2))

	chal2, err := k.GetChallenge(ctx, chalID2)
	require.NoError(t, err)
	require.Equal(t, types.ChallengeStatus_CHALLENGE_STATUS_UPHELD, chal2.Status)
	_, mErr := k.Member.Get(ctx, shieldAddr.String())
	require.Error(t, mErr, "shield module address must never become a Member")
}

// Item 9: Separate group/treasury sponsor slots defeat 20x1 SPARK squatting.
func TestSeparateTreasurySponsorshipSlots(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.MaxInitiativeBountyContributions = 2
	params.MaxTreasurySponsorshipSlots = 2
	require.NoError(t, k.Params.Set(ctx, params))

	projID := sf.project(t, 1000*dreamUnit, 0)
	initID, err := k.CreateInitiative(ctx, sf.creator, projID, "SponsorTarget", "D", []string{"tag"},
		types.InitiativeTier_INITIATIVE_TIER_STANDARD,
		types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(100*dreamUnit))
	require.NoError(t, err)

	// Fill all 2 individual sponsor slots.
	sf.fund(sf.phoenix, 10*sparkUnit)
	sf.fund(sf.aurora, 10*sparkUnit)
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(1*sparkUnit))
	require.NoError(t, err)
	_, err = k.EscrowSponsorship(ctx, sf.aurora, initID, math.NewInt(1*sparkUnit))
	require.NoError(t, err)

	// A 3rd individual is rejected...
	third := sdk.AccAddress([]byte("spk-third-ind----"))
	require.NoError(t, k.Member.Set(ctx, third.String(), types.Member{
		Address: third.String(), DreamBalance: keeper.PtrInt(math.ZeroInt()),
		StakedDream: keeper.PtrInt(math.ZeroInt()), LifetimeEarned: keeper.PtrInt(math.ZeroInt()),
		LifetimeBurned: keeper.PtrInt(math.ZeroInt()),
	}))
	sf.fund(third, 10*sparkUnit)
	_, err = k.EscrowSponsorship(ctx, third, initID, math.NewInt(1*sparkUnit))
	require.ErrorIs(t, err, types.ErrInvalidSponsorship)

	// ...but the treasury group sponsor still gets its own dedicated slot!
	sf.fund(sf.treasury, 100*sparkUnit)
	_, err = k.EscrowSponsorship(ctx, sf.treasury, initID, math.NewInt(50*sparkUnit))
	require.NoError(t, err)
}

// Item 11b: EstablishedMinReviewedInitiatives blocks unreviewed self-assigned
// work from unlocking ESTABLISHED.
func TestEstablishedRequiresVerifiedWork(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.EstablishedMinReviewedInitiatives = 2
	require.NoError(t, k.Params.Set(ctx, params))

	addr := sdk.AccAddress([]byte("est-sybil-member-"))
	require.NoError(t, k.Member.Set(ctx, addr.String(), types.Member{
		Address:                   addr.String(),
		TrustLevel:                types.TrustLevel_TRUST_LEVEL_PROVISIONAL,
		DreamBalance:              keeper.PtrInt(math.ZeroInt()),
		StakedDream:               keeper.PtrInt(math.ZeroInt()),
		LifetimeEarned:            keeper.PtrInt(math.ZeroInt()),
		LifetimeBurned:            keeper.PtrInt(math.ZeroInt()),
		ReputationScores:          map[string]string{"tag": "500.0"},
		CompletedInitiativesCount: 10, // all unreviewed self-assigned
		CompletedInterimsCount:    0,
	}))

	require.NoError(t, k.UpdateTrustLevel(ctx, addr))
	m, err := k.GetMember(ctx, addr)
	require.NoError(t, err)
	require.Equal(t, types.TrustLevel_TRUST_LEVEL_PROVISIONAL, m.TrustLevel,
		"10 unreviewed self-assigned initiatives must not unlock ESTABLISHED")

	// Once 2 verified/reviewed initiatives are recorded, ESTABLISHED unlocks.
	m.CompletedVerifiedInitiativesCount = 2
	require.NoError(t, k.Member.Set(ctx, addr.String(), m))
	require.NoError(t, k.UpdateTrustLevel(ctx, addr))
	m, err = k.GetMember(ctx, addr)
	require.NoError(t, err)
	require.Equal(t, types.TrustLevel_TRUST_LEVEL_ESTABLISHED, m.TrustLevel)
}

// Item 12a: Reclaiming a long-held DREAM escrow burns staked decay.
func TestReleaseEscrowWithStakedDecay(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.EpochBlocks = 10
	params.NewMemberDecayGraceEpochs = 0
	params.StakedDecayRate = math.LegacyNewDecWithPrec(1, 2) // 1% per epoch
	require.NoError(t, k.Params.Set(ctx, params))

	owner := sdk.AccAddress([]byte("escrow-decay-own-"))
	require.NoError(t, k.Member.Set(ctx, owner.String(), types.Member{
		Address:        owner.String(),
		DreamBalance:   keeper.PtrInt(math.ZeroInt()),
		StakedDream:    keeper.PtrInt(math.ZeroInt()),
		LifetimeEarned: keeper.PtrInt(math.ZeroInt()),
		LifetimeBurned: keeper.PtrInt(math.ZeroInt()),
	}))
	require.NoError(t, k.MintDREAM(ctx, owner, math.NewInt(1000*dreamUnit)))
	require.NoError(t, k.LockDREAM(ctx, owner, math.NewInt(1000*dreamUnit)))

	// Advance 10 epochs (100 blocks) past fundedAtHeight = 10 -> ~9.56% staked decay.
	laterCtx := sdk.UnwrapSDKContext(ctx).WithBlockHeight(110)
	net, decay, err := k.ReleaseEscrowWithStakedDecay(laterCtx, owner, math.NewInt(1000*dreamUnit), 10)
	require.NoError(t, err)
	require.True(t, decay.IsPositive(), "long-held refundable escrow must burn staked decay")
	require.Equal(t, math.NewInt(1000*dreamUnit), net.Add(decay))
}

// Item 13: Random post-completion audit creates INTERIM_TYPE_AUDIT on
// unchallenged SPARK-paying initiatives when PostCompletionAuditBps = 10000.
func TestPostCompletionAuditTriggeredOnUnchallengedSparkInitiative(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.PostCompletionAuditBps = 10000 // 100% deterministic trigger
	require.NoError(t, k.Params.Set(ctx, params))

	sf.fund(sf.treasury, 500*sparkUnit)
	projID := sf.project(t, 1000*dreamUnit, 200*sparkUnit)
	initID := sf.initiative(t, projID, types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, 100*dreamUnit, 20*sparkUnit)
	sf.completable(t, initID)

	require.NoError(t, k.CompleteInitiative(ctx, initID))

	// Verify an INTERIM_TYPE_AUDIT referencing initID was created.
	foundAudit := false
	_ = k.Interim.Walk(ctx, nil, func(_ uint64, im types.Interim) (bool, error) {
		if im.Type == types.InterimType_INTERIM_TYPE_AUDIT &&
			im.ReferenceType == "initiative_audit" &&
			im.ReferenceId == initID {
			foundAudit = true
			return true, nil
		}
		return false, nil
	})
	require.True(t, foundAudit, "expected INTERIM_TYPE_AUDIT for unchallenged SPARK-paying initiative")
}

// Review Finding 1: Reclaiming a sponsorship recomputes RequiredConviction back
// down so sponsoring and reclaiming cannot permanently raise conviction for free.
func TestWithdrawSponsorshipRestoresRequiredConviction(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.SparkConvictionWeight = math.LegacyNewDec(10)
	params.InitiativeBountyReclaimDelay = 5
	require.NoError(t, k.Params.Set(ctx, params))

	projID := sf.project(t, 1000*dreamUnit, 0)
	initID := sf.initiative(t, projID, types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, 10*dreamUnit, 0)
	before, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)

	sponsor := sf.phoenix
	sf.fund(sponsor, 500*sparkUnit)

	_, err = k.EscrowSponsorship(ctx, sponsor, initID, math.NewInt(100*sparkUnit))
	require.NoError(t, err)
	sponsored, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	require.True(t, keeper.DerefDec(sponsored.RequiredConviction).GT(keeper.DerefDec(before.RequiredConviction)),
		"sponsorship must raise RequiredConviction")

	// Advance past reclaim delay and withdraw sponsorship while initiative is OPEN.
	laterCtx := sdk.UnwrapSDKContext(ctx).WithBlockHeight(sdk.UnwrapSDKContext(ctx).BlockHeight() + 10)
	_, err = k.WithdrawSponsorship(laterCtx, sponsor, initID)
	require.NoError(t, err)

	after, err := k.GetInitiative(laterCtx, initID)
	require.NoError(t, err)
	require.True(t, keeper.DerefDec(after.RequiredConviction).Equal(keeper.DerefDec(before.RequiredConviction)),
		"reclaiming sponsorship must restore RequiredConviction to base budget threshold")
}

// Review Finding 4: Anonymous challenge cap is scoped per review round and
// backed by ChallengesByInitiative.
func TestAnonymousChallengeScopedPerReviewRound(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	shieldAddr := authtypes.NewModuleAddress("shield")
	shieldCtx := sdk.UnwrapSDKContext(ctx).WithValue(commontypes.ContextKeyShieldExec, true)

	projID := sf.project(t, 1000*dreamUnit, 0)
	initID := sf.initiative(t, projID, types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, 50*dreamUnit, 0)
	initObj, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	initObj.Status = types.InitiativeStatus_INITIATIVE_STATUS_IN_REVIEW
	initObj.ReviewRound = 0
	require.NoError(t, k.UpdateInitiative(ctx, initObj))

	c1, err := k.CreateChallenge(shieldCtx, shieldAddr, initID, "round 0 issue", nil, math.ZeroInt())
	require.NoError(t, err)
	hasIdx, err := k.ChallengesByInitiative.Has(ctx, collections.Join(initID, c1))
	require.NoError(t, err)
	require.True(t, hasIdx, "challenge must be indexed in ChallengesByInitiative")

	// Second anonymous challenge in the SAME review round (0) is blocked.
	initObj.Status = types.InitiativeStatus_INITIATIVE_STATUS_IN_REVIEW
	require.NoError(t, k.UpdateInitiative(ctx, initObj))
	_, err = k.CreateChallenge(shieldCtx, shieldAddr, initID, "duplicate round 0", nil, math.ZeroInt())
	require.ErrorIs(t, err, types.ErrAnonymousChallengeAlreadyFiled)

	// After advancing to review round 1, a fresh anonymous challenge is allowed.
	initObj.ReviewRound = 1
	require.NoError(t, k.UpdateInitiative(ctx, initObj))
	c2, err := k.CreateChallenge(shieldCtx, shieldAddr, initID, "round 1 issue", nil, math.ZeroInt())
	require.NoError(t, err)
	require.NotEqual(t, c1, c2)
}

// Review Finding 6: If an invitee is zeroed after the accountability window
// closed while the inviter's held stake has not yet been swept, settle as
// LAPSED (partial burn) rather than FAILED (100% burn).
func TestHeldInvitationStakePastWindowSettlesAsLapsed(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.EpochBlocks = 10
	params.InvitationAccountabilityEpochs = 5
	params.InvitationStakeBurnRate = math.LegacyNewDecWithPrec(15, 2) // 15%
	require.NoError(t, k.Params.Set(ctx, params))

	inviter := sdk.AccAddress([]byte("inv-window-invtr-"))
	invitee := sdk.AccAddress([]byte("inv-window-invte-"))
	stakeAmt := math.NewInt(100 * dreamUnit)
	require.NoError(t, k.Member.Set(ctx, inviter.String(), types.Member{
		Address:        inviter.String(),
		DreamBalance:   keeper.PtrInt(stakeAmt),
		StakedDream:    keeper.PtrInt(stakeAmt),
		LifetimeEarned: keeper.PtrInt(stakeAmt),
		LifetimeBurned: keeper.PtrInt(math.ZeroInt()),
		Status:         types.MemberStatus_MEMBER_STATUS_ACTIVE,
	}))
	require.NoError(t, k.Member.Set(ctx, invitee.String(), types.Member{
		Address:        invitee.String(),
		InvitedBy:      inviter.String(),
		DreamBalance:   keeper.PtrInt(math.ZeroInt()),
		StakedDream:    keeper.PtrInt(math.ZeroInt()),
		LifetimeEarned: keeper.PtrInt(math.ZeroInt()),
		LifetimeBurned: keeper.PtrInt(math.ZeroInt()),
		Status:         types.MemberStatus_MEMBER_STATUS_ACTIVE,
	}))

	inv := types.Invitation{
		Id:                     1,
		Inviter:                inviter.String(),
		InviteeAddress:         invitee.String(),
		StakedDream:            keeper.PtrInt(stakeAmt),
		Status:                 types.InvitationStatus_INVITATION_STATUS_ACCEPTED,
		StakeHeld:              true,
		AccountabilityEndEpoch: 5,
		AccountabilityEnd:      100,
	}
	require.NoError(t, k.Invitation.Set(ctx, inv.Id, inv))
	require.NoError(t, k.InvitationsByInvitee.Set(ctx, invitee.String(), inv.Id))
	require.NoError(t, k.HeldInvitationStakes.Set(ctx, collections.Join(inv.AccountabilityEndEpoch, inv.Id)))

	// Block height 60 -> epoch 6 > AccountabilityEndEpoch (5), so window is closed!
	pastCtx := sdk.UnwrapSDKContext(ctx).WithBlockHeight(60)
	require.NoError(t, k.ProcessInviterAccountability(pastCtx, invitee, "zeroed after window"))

	gotInviter, err := k.GetMember(pastCtx, inviter)
	require.NoError(t, err)
	// 15% burned (15 DREAM), 85 DREAM remains unlocked (NOT 0 from a 100% FAILED burn).
	require.Equal(t, math.NewInt(85*dreamUnit), keeper.DerefInt(gotInviter.DreamBalance))
	require.True(t, keeper.DerefInt(gotInviter.StakedDream).IsZero())
}

// Compile-time check that context import is used.
var _ context.Context = nil
