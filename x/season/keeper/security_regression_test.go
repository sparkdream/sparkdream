package keeper_test

import (
	"context"
	"fmt"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// Regression tests for the Part 7 security review findings on x/season
// (SEA-01 .. SEA-19).

// retroSetup puts season 1 into the RETRO_REWARDS phase with n nominations,
// each with one counted supporter and no recorded author, so each pays its
// nominator. It returns the nominators.
func retroSetup(t *testing.T, f *beginBlockFixture, n int) []string {
	t.Helper()
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	addrs := make([]string, n)
	for i := 0; i < n; i++ {
		addr := sdk.AccAddress([]byte(fmt.Sprintf("aurora%d_________", i))).String()
		addrs[i] = addr
		f.repKeeper.SetMember(addr, 0, nil, 0)
		id := uint64(i + 1)
		supporter := sdk.AccAddress([]byte(fmt.Sprintf("zenith%d_________", i))).String()
		seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
			Id: id, Nominator: addr, ContentRef: fmt.Sprintf("blog/post/%d", id), Season: 1,
		}, supporter)
	}
	f.ctx = f.ctx.WithBlockHeight(200000)
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
	}))
	return addrs
}

func countEvents(ctx sdk.Context, typ string) int {
	n := 0
	for _, e := range ctx.EventManager().Events() {
		if e.Type == typ {
			n++
		}
	}
	return n
}

// SEA-01: once RETRO_REWARDS has paid, the transition cannot be aborted, and
// a re-run of the phase never pays a Rewarded nomination again.
func TestSEA01_RetroPaidOnlyOnce(t *testing.T) {
	f := initBeginBlockFixture(t)
	retroSetup(t, f, 2)

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	state, err := f.keeper.SeasonTransitionState.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT, state.Phase)
	require.Equal(t, 2, countEvents(f.ctx, "retro_reward_distributed"))

	// Abort after the payout is refused, even for governance.
	ms := keeper.NewMsgServerImpl(f.keeper)
	gov, err := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	require.NoError(t, err)
	_, err = ms.AbortSeasonTransition(f.ctx, &types.MsgAbortSeasonTransition{Authority: gov})
	require.ErrorIs(t, err, types.ErrTransitionTooFarToAbort)

	// A forced re-run of the phase pays nothing a second time.
	ctx2 := f.ctx.WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.keeper.SeasonTransitionState.Set(ctx2, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
	}))
	require.NoError(t, f.keeper.BeginBlocker(ctx2))
	require.Zero(t, countEvents(ctx2, "retro_reward_distributed"))
}

// SEA-01: abort is still possible before the payout block.
func TestSEA01_AbortAllowedBeforePayout(t *testing.T) {
	f := initBeginBlockFixture(t)
	retroSetup(t, f, 1)
	ms := keeper.NewMsgServerImpl(f.keeper)
	gov, _ := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	_, err := ms.AbortSeasonTransition(f.ctx, &types.MsgAbortSeasonTransition{Authority: gov})
	require.NoError(t, err)
	for _, phase := range []types.TransitionPhase{
		types.TransitionPhase_TRANSITION_PHASE_RETURN_NOMINATION_STAKES,
		types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT,
	} {
		require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{Phase: phase}))
		_, err = ms.AbortSeasonTransition(f.ctx, &types.MsgAbortSeasonTransition{Authority: gov})
		require.ErrorIs(t, err, types.ErrTransitionTooFarToAbort, phase.String())
	}
}

// failingMembersRep fails MembersAfter while fail is set: a deterministic
// failure of the RESET_REPUTATION batch.
type failingMembersRep struct {
	*mockRepKeeper
	fail bool
}

func (r *failingMembersRep) MembersAfter(ctx context.Context, after string, limit int) ([]string, bool, error) {
	if r.fail {
		return nil, false, fmt.Errorf("member store unavailable")
	}
	return r.mockRepKeeper.MembersAfter(ctx, after, limit)
}

// SEA-03: a failing batch never fails the block; failures are persisted and
// recovery mode halts processing until a retry.
func TestSEA03_TransitionErrorDoesNotHaltChain(t *testing.T) {
	f := initBeginBlockFixture(t)
	rep := &failingMembersRep{mockRepKeeper: f.repKeeper, fail: true}
	f.keeper.SetRepKeeper(rep)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	f.repKeeper.SetMember(retroAddr("aurora"), 0, nil, 0)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.TransitionMaxRetries = 2
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RESET_REPUTATION,
	}))

	require.NoError(t, f.keeper.BeginBlocker(f.ctx), "a transition error must not fail BeginBlock")
	rec, err := f.keeper.TransitionRecoveryState.Get(f.ctx)
	require.NoError(t, err, "the failure must be persisted")
	require.Equal(t, uint64(1), rec.FailureCount)
	require.False(t, rec.RecoveryMode)

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	rec, _ = f.keeper.TransitionRecoveryState.Get(f.ctx)
	require.True(t, rec.RecoveryMode)

	// In recovery mode nothing runs: the count stays put.
	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	rec, _ = f.keeper.TransitionRecoveryState.Get(f.ctx)
	require.Equal(t, uint64(2), rec.FailureCount)

	// Retry resets the cursor and the retry budget; the phase then completes.
	rep.fail = false
	ms := keeper.NewMsgServerImpl(f.keeper)
	gov, _ := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	_, err = ms.RetrySeasonTransition(f.ctx, &types.MsgRetrySeasonTransition{Authority: gov})
	require.NoError(t, err)
	rec, _ = f.keeper.TransitionRecoveryState.Get(f.ctx)
	require.Zero(t, rec.FailureCount)
	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	state, err := f.keeper.SeasonTransitionState.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, types.TransitionPhase_TRANSITION_PHASE_RESET_XP, state.Phase)
}

// SEA-04: the retro phase reads only the ending season's nominations, which
// already carry their counted supporters, so it is one block whatever the
// batch size: every eligible nomination is paid in the block that ends it.
func TestSEA04_RetroPhaseOneBlock(t *testing.T) {
	f := initBeginBlockFixture(t)
	liftRetroRecipientCap(t, f) // both of season 2's nominations pay one member
	retroSetup(t, f, 3)
	// retroSetup's three supported nominations belong to season 1; the
	// ending season is 2, with two of its own.
	old := retroAddr("ember")
	f.repKeeper.SetMember(old, 0, nil, 0)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 2, Name: "Aurora", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
		Id: 4, Nominator: old, ContentRef: "blog/post/4", Season: 2,
	}, retroAddr("nova"))
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
		Id: 5, Nominator: old, ContentRef: "blog/post/5", Season: 2,
	}, retroAddr("nova"))
	params, _ := f.keeper.Params.Get(f.ctx)
	params.TransitionBatchSize = 1
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	state, err := f.keeper.SeasonTransitionState.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT, state.Phase, "one block, whatever the batch size")
	require.Equal(t, 2, countEvents(f.ctx, "retro_reward_distributed"), "season 2's two nominations are paid")
	for id := uint64(1); id <= 3; id++ {
		nom, err := f.keeper.Nomination.Get(f.ctx, id)
		require.NoError(t, err)
		require.False(t, nom.Rewarded, "season 1's nomination %d is not read", id)
	}
}

// SEA-05: SNAPSHOT resumes strictly after its cursor and builds TOP_XP
// eligibility incrementally across batches.
func TestSEA05_SnapshotBatchesAndTopXP(t *testing.T) {
	f := initBeginBlockFixture(t)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{Number: 1, Status: types.SeasonStatus_SEASON_STATUS_ENDING}))
	require.NoError(t, f.keeper.SetTitle(f.ctx, types.Title{
		TitleId: "champion", Name: "Champion", Seasonal: true,
		RequirementType: types.RequirementType_REQUIREMENT_TYPE_TOP_XP, RequirementThreshold: 2,
	}))
	xp := map[string]uint64{}
	for i, v := range []uint64{10, 30, 20} {
		addr := sdk.AccAddress([]byte(fmt.Sprintf("phoenix%d________", i))).String()
		xp[addr] = v
		require.NoError(t, f.keeper.MemberProfile.Set(f.ctx, addr, types.MemberProfile{Address: addr, SeasonXp: v, SeasonLevel: 1}))
	}
	params, _ := f.keeper.Params.Get(f.ctx)
	params.TransitionBatchSize = 1
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{Phase: types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT}))

	for i := 0; i < 3; i++ {
		require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	}
	state, _ := f.keeper.SeasonTransitionState.Get(f.ctx)
	require.Equal(t, types.TransitionPhase_TRANSITION_PHASE_ARCHIVE_REPUTATION, state.Phase)
	require.True(t, state.MaintenanceMode, "maintenance mode is on from SNAPSHOT (SEA-16)")

	elig, err := f.keeper.SeasonTitleEligibility.Get(f.ctx, 1)
	require.NoError(t, err)
	require.Len(t, elig.Grants, 1)
	var want []string
	for a, v := range xp {
		if v >= 20 {
			want = append(want, a)
		}
	}
	require.ElementsMatch(t, want, elig.Grants[0].EligibleMembers)
	require.IsIncreasing(t, elig.Grants[0].EligibleMembers, "sorted for the TITLES binary search")
	for a := range xp {
		_, err := f.keeper.MemberSeasonSnapshot.Get(f.ctx, "1/"+a)
		require.NoError(t, err, "every profile snapshotted exactly once")
	}
}

type stubBlog struct {
	authors map[uint64]string
	hidden  map[uint64]bool
	created map[uint64]int64
}

func (s stubBlog) HasPost(_ context.Context, id uint64) bool             { _, ok := s.authors[id]; return ok }
func (s stubBlog) HasReply(_ context.Context, _ uint64) bool             { return false }
func (s stubBlog) SetPostProfileBio(context.Context, uint64, bool) error { return nil }

func (s stubBlog) LivePost(_ context.Context, id uint64) (string, int64, bool) {
	a, ok := s.authors[id]
	if !ok || s.hidden[id] {
		return "", 0, false
	}
	return a, s.created[id], true
}
func (s stubBlog) GetPostAuthor(_ context.Context, id uint64) (string, error) {
	if a, ok := s.authors[id]; ok {
		return a, nil
	}
	return "", fmt.Errorf("post %d not found", id)
}

// SEA-08 / SEA-13: the author's own nomination of their content never
// counts, and a past season's nomination takes no change to its support.
func TestSEA08_SEA13_NominationGuards(t *testing.T) {
	f := initBeginBlockFixture(t)
	author := sdk.AccAddress([]byte("author__________")).String()
	nominator := sdk.AccAddress([]byte("nominator_______")).String()
	f.repKeeper.SetMember(author, 1_000_000_000, nil, 0)
	f.repKeeper.SetMember(nominator, 1_000_000_000, nil, 0)
	f.keeper.SetBlogKeeper(stubBlog{authors: map[uint64]string{7: author}})
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{Number: 2, Status: types.SeasonStatus_SEASON_STATUS_NOMINATION, EndBlock: 1_000_000}))
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
		Id: 1, Nominator: nominator, Author: author, ContentRef: "blog/post/7", Season: 2,
	}, nominator)
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
		Id: 2, Nominator: nominator, Author: author, ContentRef: "blog/post/8", Season: 1,
	}, sdk.AccAddress([]byte("zenith__________")).String())
	ms := keeper.NewMsgServerImpl(f.keeper)

	// The author may nominate their own content; it is recorded and does
	// not count.
	resp, err := ms.Nominate(f.ctx, &types.MsgNominate{Creator: author, ContentRef: "blog/post/7"})
	require.NoError(t, err)
	require.Equal(t, uint64(1), resp.NominationId)
	require.False(t, resp.Created)
	require.False(t, resp.Counted)
	sup, err := f.keeper.NominationSupport.Get(f.ctx, collections.Join(uint64(1), author))
	require.NoError(t, err)
	require.True(t, sup.Self)
	nom, err := f.keeper.Nomination.Get(f.ctx, 1)
	require.NoError(t, err)
	require.Equal(t, uint64(1), nom.SupporterCount)
	require.Equal(t, uint64(2), nom.TotalSupporters)
	requireNominationSupportInvariant(t, f.ctx, f.keeper)

	// Season 1's nomination is settled: its supporter cannot withdraw now.
	_, err = ms.WithdrawNomination(f.ctx, &types.MsgWithdrawNomination{
		Creator: sdk.AccAddress([]byte("zenith__________")).String(), NominationId: 2,
	})
	require.ErrorIs(t, err, types.ErrNominationNotFound)
}

// SEA-09: resolved records ahead of an expired moderation no longer starve
// it out of the per-block budget.
func TestSEA09_ModerationQueueSkipsResolvedRecords(t *testing.T) {
	f := initBeginBlockFixture(t)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{Number: 1, EndBlock: 10_000_000, Status: types.SeasonStatus_SEASON_STATUS_ACTIVE}))
	// 250 closed moderations whose keys sort before the live one.
	for i := 0; i < 250; i++ {
		member := fmt.Sprintf("a%04d", i)
		require.NoError(t, f.keeper.SetDisplayNameModeration(f.ctx, member, types.DisplayNameModeration{
			Member: member, ModeratedAt: 1, Active: false,
		}))
	}
	target := sdk.AccAddress([]byte("zzzz_target_____")).String()
	require.NoError(t, f.keeper.SetDisplayNameModeration(f.ctx, target, types.DisplayNameModeration{
		Member: target, RejectedName: "Bad", ModeratedAt: 100, Active: true,
	}))
	params, _ := f.keeper.Params.Get(f.ctx)
	f.ctx = f.ctx.WithBlockHeight(100 + int64(params.DisplayNameAppealPeriodBlocks) + 1)

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	mod, err := f.keeper.DisplayNameModeration.Get(f.ctx, target)
	require.NoError(t, err)
	require.False(t, mod.Active, "expired moderation resolved despite 250 records ahead of it")
	has, err := f.keeper.ModerationQueue.Has(f.ctx, collections.Join(int64(100), target))
	require.NoError(t, err)
	require.False(t, has, "resolved moderation leaves the queue")
}

// SEA-10: an individual committee member cannot drive the transition or the
// season calendar; the council policy address can.
func TestSEA10_TransitionAuthorityNeedsPolicyAddress(t *testing.T) {
	member := sdk.AccAddress([]byte("committee_member")).String()
	council := sdk.AccAddress([]byte("council_policy__")).String()
	f := initFixtureWithCommons(t, newMockCommonsKeeperWithCouncil(council, member))
	ctx := sdk.UnwrapSDKContext(f.ctx)
	require.NoError(t, f.keeper.Season.Set(ctx, types.Season{Number: 1, EndBlock: 1000, Status: types.SeasonStatus_SEASON_STATUS_ACTIVE}))
	ms := keeper.NewMsgServerImpl(f.keeper)

	_, err := ms.ExtendSeason(ctx, &types.MsgExtendSeason{Authority: member, ExtensionEpochs: 1, Reason: "x"})
	require.ErrorIs(t, err, types.ErrNotCommonsCouncil)
	_, err = ms.ExtendSeason(ctx, &types.MsgExtendSeason{Authority: council, ExtensionEpochs: 1, Reason: "x"})
	require.NoError(t, err)

	require.NoError(t, f.keeper.SeasonTransitionState.Set(ctx, types.SeasonTransitionState{Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS}))
	_, err = ms.AbortSeasonTransition(ctx, &types.MsgAbortSeasonTransition{Authority: member})
	require.ErrorIs(t, err, types.ErrNotAuthorized)
	_, err = ms.SkipTransitionPhase(ctx, &types.MsgSkipTransitionPhase{Authority: member})
	require.ErrorIs(t, err, types.ErrNotAuthorized)
	_, err = ms.AbortSeasonTransition(ctx, &types.MsgAbortSeasonTransition{Authority: council})
	require.NoError(t, err)
}

// SEA-11: history beyond its retention window and expired guild invites are
// pruned by the BeginBlocker.
func TestSEA11_HistoryPruning(t *testing.T) {
	f := initBeginBlockFixture(t)
	params, _ := f.keeper.Params.Get(f.ctx)
	params.EpochBlocks = 10
	params.EpochTrackerRetentionEpochs = 5
	params.InviteCleanupIntervalBlocks = 1
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{Number: 20, EndBlock: 10_000_000, Status: types.SeasonStatus_SEASON_STATUS_ACTIVE}))
	f.ctx = f.ctx.WithBlockHeight(1000) // epoch 100

	member := sdk.AccAddress([]byte("phoenix_________")).String()
	require.NoError(t, f.keeper.EpochXpTracker.Set(f.ctx, member+":10", types.EpochXpTracker{MemberEpoch: member + ":10"}))
	require.NoError(t, f.keeper.EpochXpTracker.Set(f.ctx, member+":99", types.EpochXpTracker{MemberEpoch: member + ":99"}))
	require.NoError(t, f.keeper.VoteXpRecord.Set(f.ctx, "3:"+member+":1", types.VoteXpRecord{SeasonMemberProposal: "3:" + member + ":1"}))
	require.NoError(t, f.keeper.VoteXpRecord.Set(f.ctx, "20:"+member+":1", types.VoteXpRecord{SeasonMemberProposal: "20:" + member + ":1"}))
	require.NoError(t, f.keeper.MemberSeasonSnapshot.Set(f.ctx, "2/"+member, types.MemberSeasonSnapshot{SeasonAddress: "2/" + member}))
	require.NoError(t, f.keeper.MemberSeasonSnapshot.Set(f.ctx, "19/"+member, types.MemberSeasonSnapshot{SeasonAddress: "19/" + member}))

	// An expired guild invite holding a slot.
	invitee := sdk.AccAddress([]byte("aurora__________")).String()
	require.NoError(t, f.keeper.Guild.Set(f.ctx, 1, types.Guild{Id: 1, PendingInvites: []string{invitee}}))
	require.NoError(t, f.keeper.GuildInvite.Set(f.ctx, "1:"+invitee, types.GuildInvite{GuildInvitee: invitee, ExpiresEpoch: 50}))

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))

	_, err := f.keeper.EpochXpTracker.Get(f.ctx, member+":10")
	require.Error(t, err, "old epoch tracker pruned")
	_, err = f.keeper.EpochXpTracker.Get(f.ctx, member+":99")
	require.NoError(t, err, "recent epoch tracker kept")
	_, err = f.keeper.VoteXpRecord.Get(f.ctx, "3:"+member+":1")
	require.Error(t, err)
	_, err = f.keeper.VoteXpRecord.Get(f.ctx, "20:"+member+":1")
	require.NoError(t, err)
	_, err = f.keeper.MemberSeasonSnapshot.Get(f.ctx, "2/"+member)
	require.Error(t, err)
	_, err = f.keeper.MemberSeasonSnapshot.Get(f.ctx, "19/"+member)
	require.NoError(t, err)
	_, err = f.keeper.GuildInvite.Get(f.ctx, "1:"+invitee)
	require.Error(t, err, "expired invite removed")
	g, _ := f.keeper.Guild.Get(f.ctx, 1)
	require.Empty(t, g.PendingInvites, "slot freed")
}

// SEA-12: the retro budget base is initiative-completion minting only.
func TestSEA12_RetroBudgetUsesInitiativeMinting(t *testing.T) {
	f := initBeginBlockFixture(t)
	liftRetroRecipientCap(t, f) // the lone nomination then shows the whole budget
	retroSetup(t, f, 1)
	base := math.NewInt(100_000_000_000) // 100,000 DREAM of initiative minting
	f.repKeeper.InitiativeRewardsMinted = &base
	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	nom, err := f.keeper.Nomination.Get(f.ctx, 1)
	require.NoError(t, err)
	// 25% of 100,000 DREAM, inside [10,000, 75,000]; GetSeasonMinted (60,000)
	// would have given 15,000.
	require.True(t, nom.RewardAmount.Equal(math.LegacyNewDec(25_000_000_000)), "got %s", nom.RewardAmount)
}

// SEA-14: aborts are capped per season and the horizon check counts every
// extension and abort.
func TestSEA14_AbortCapAndHorizon(t *testing.T) {
	f := initBeginBlockFixture(t)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{Number: 1, EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_ENDING}))
	ms := keeper.NewMsgServerImpl(f.keeper)
	gov, _ := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	for i := 0; i < types.MaxTransitionAbortsPerSeason; i++ {
		require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS}))
		_, err := ms.AbortSeasonTransition(f.ctx, &types.MsgAbortSeasonTransition{Authority: gov})
		require.NoError(t, err)
	}
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS}))
	_, err := ms.AbortSeasonTransition(f.ctx, &types.MsgAbortSeasonTransition{Authority: gov})
	require.ErrorIs(t, err, types.ErrTransitionTooFarToAbort)

	p := types.DefaultParams()
	require.NoError(t, p.Validate())
	p.MaxSeasonExtensions = 1000
	if reptypes.AliasDedupHorizonEpochs < 1<<40 { // production horizon only
		require.Error(t, p.Validate(), "extensions x max_extension_epochs must count against the horizon")
	}
	require.Equal(t, p.SeasonDurationEpochs+p.SeasonTransitionEpochs+int64(p.MaxSeasonExtensions)*int64(p.MaxExtensionEpochs)+
		int64(types.MaxTransitionAbortsPerSeason)*((int64(p.TransitionGracePeriod)+p.EpochBlocks-1)/p.EpochBlocks),
		p.MaxSeasonLengthEpochs())
}

// SEA-19: the watchdog flags an overdue transition, and quest prerequisites
// must exist.
func TestSEA19_WatchdogAndQuestPrerequisites(t *testing.T) {
	f := initBeginBlockFixture(t)
	params, _ := f.keeper.Params.Get(f.ctx)
	params.EpochBlocks = 10
	params.MaxTransitionEpochs = 2
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{Number: 1, Status: types.SeasonStatus_SEASON_STATUS_ENDING}))
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS, TransitionStart: 100,
	}))
	ctx := f.ctx.WithBlockHeight(100 + 20 + 1)
	require.NoError(t, f.keeper.BeginBlocker(ctx))
	require.Equal(t, 1, countEvents(ctx, "season_transition_overdue"))

	ms := keeper.NewMsgServerImpl(f.keeper)
	gov, _ := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	_, err := ms.CreateQuest(f.ctx, &types.MsgCreateQuest{Authority: gov, QuestId: "q1", Name: "Q", PrerequisiteQuest: "missing"})
	require.ErrorIs(t, err, types.ErrInvalidQuestObjective)
	_, err = ms.CreateQuest(f.ctx, &types.MsgCreateQuest{Authority: gov, QuestId: "q1", Name: "Q", RequiredAchievement: "missing"})
	require.ErrorIs(t, err, types.ErrInvalidQuestObjective)
	_, err = ms.CreateQuest(f.ctx, &types.MsgCreateQuest{Authority: gov, QuestId: "q1", Name: "Q", PrerequisiteQuest: "q1"})
	require.ErrorIs(t, err, types.ErrInvalidQuestObjective, "self-prerequisite is a cycle")
}

// SEA-08: a hidden or deleted post cannot be nominated.
func TestSEA08_HiddenContentRefused(t *testing.T) {
	f := initBeginBlockFixture(t)
	author := sdk.AccAddress([]byte("author__________")).String()
	f.keeper.SetBlogKeeper(stubBlog{authors: map[uint64]string{7: author, 8: author}, hidden: map[uint64]bool{8: true}})
	require.NoError(t, f.keeper.ValidateContentRef(f.ctx, "blog/post/7"))
	require.ErrorIs(t, f.keeper.ValidateContentRef(f.ctx, "blog/post/8"), types.ErrInvalidContentRef)

	// Content older than the current season is refused.
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{Number: 2, Status: types.SeasonStatus_SEASON_STATUS_ACTIVE, StartTime: 5_000, EndBlock: 1_000_000}))
	f.keeper.SetBlogKeeper(stubBlog{authors: map[uint64]string{7: author, 9: author}, created: map[uint64]int64{7: 4_999, 9: 5_000}})
	require.ErrorIs(t, f.keeper.ValidateContentRef(f.ctx, "blog/post/7"), types.ErrInvalidContentRef)
	require.NoError(t, f.keeper.ValidateContentRef(f.ctx, "blog/post/9"))
}

// SEA-11 (remainder): old nominations, old retro reward records and
// long-closed display-name moderations are pruned. A nomination goes with
// its support records, their pair entries and the supporters' held counts.
func TestSEA11_RetroAndModerationPruning(t *testing.T) {
	f := initBeginBlockFixture(t)
	params, _ := f.keeper.Params.Get(f.ctx)
	params.SnapshotRetentionSeasons = 2
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{Number: 20, EndBlock: 100_000_000, Status: types.SeasonStatus_SEASON_STATUS_ACTIVE}))
	f.ctx = f.ctx.WithBlockHeight(2_000_000)

	zero := math.LegacyZeroDec()
	author := sdk.AccAddress([]byte("aurora__________")).String()
	supporter := sdk.AccAddress([]byte("zenith__________")).String()
	nom := func(id, season uint64) types.Nomination {
		return types.Nomination{Id: id, Season: season, Author: author, ContentRef: fmt.Sprintf("blog/post/%d", id)}
	}
	seedSupportedNomination(t, f.ctx, f.keeper, nom(1, 3))             // old, no support: pruned
	seedSupportedNomination(t, f.ctx, f.keeper, nom(2, 3), supporter)  // old, supported: pruned with its support
	seedSupportedNomination(t, f.ctx, f.keeper, nom(3, 19), supporter) // recent: kept
	require.NoError(t, f.keeper.NominationXpGrants.Set(f.ctx, collections.Join(uint64(3), supporter), 1))
	require.NoError(t, f.keeper.NominationXpGrants.Set(f.ctx, collections.Join(uint64(19), supporter), 1))
	require.NoError(t, f.keeper.RetroRewardRecord.Set(f.ctx, "3/1", types.RetroRewardRecord{Season: 3, NominationId: 1, RewardAmount: zero}))
	require.NoError(t, f.keeper.RetroRewardRecord.Set(f.ctx, "19/3", types.RetroRewardRecord{Season: 19, NominationId: 3, RewardAmount: zero}))
	closed := sdk.AccAddress([]byte("closed__________")).String()
	recent := sdk.AccAddress([]byte("recent__________")).String()
	require.NoError(t, f.keeper.DisplayNameModeration.Set(f.ctx, closed, types.DisplayNameModeration{Member: closed, ModeratedAt: 100}))
	require.NoError(t, f.keeper.DisplayNameModeration.Set(f.ctx, recent, types.DisplayNameModeration{Member: recent, ModeratedAt: 1_999_000}))

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))

	for _, id := range []uint64{1, 2} {
		_, err := f.keeper.Nomination.Get(f.ctx, id)
		require.ErrorIs(t, err, collections.ErrNotFound, "old nomination %d pruned", id)
		has, err := f.keeper.NominationsBySeason.Has(f.ctx, collections.Join(uint64(3), id))
		require.NoError(t, err)
		require.False(t, has)
		has, err = f.keeper.NominationIDByRef.Has(f.ctx, collections.Join(uint64(3), fmt.Sprintf("blog/post/%d", id)))
		require.NoError(t, err)
		require.False(t, has, "the content-ref index entry goes with the nomination")
	}
	has, err := f.keeper.NominationSupport.Has(f.ctx, collections.Join(uint64(2), supporter))
	require.NoError(t, err)
	require.False(t, has, "a pruned nomination's support is pruned")
	has, err = f.keeper.NominationSupportPair.Has(f.ctx, collections.Join3(uint64(3), supporter, author))
	require.NoError(t, err)
	require.False(t, has)
	has, err = f.keeper.NominationCountBy.Has(f.ctx, collections.Join(uint64(3), supporter))
	require.NoError(t, err)
	require.False(t, has)
	has, err = f.keeper.NominationXpGrants.Has(f.ctx, collections.Join(uint64(3), supporter))
	require.NoError(t, err)
	require.False(t, has, "old XP grant counters are pruned")

	_, err = f.keeper.Nomination.Get(f.ctx, 3)
	require.NoError(t, err)
	for name, kept := range map[string]func() (bool, error){
		"support": func() (bool, error) {
			return f.keeper.NominationSupport.Has(f.ctx, collections.Join(uint64(3), supporter))
		},
		"pair": func() (bool, error) {
			return f.keeper.NominationSupportPair.Has(f.ctx, collections.Join3(uint64(19), supporter, author))
		},
		"held": func() (bool, error) {
			return f.keeper.NominationCountBy.Has(f.ctx, collections.Join(uint64(19), supporter))
		},
		"xp grants": func() (bool, error) {
			return f.keeper.NominationXpGrants.Has(f.ctx, collections.Join(uint64(19), supporter))
		},
	} {
		has, err := kept()
		require.NoError(t, err)
		require.True(t, has, "a recent season's %s record is kept", name)
	}
	requireNominationSupportInvariant(t, f.ctx, f.keeper)

	_, err = f.keeper.RetroRewardRecord.Get(f.ctx, "3/1")
	require.Error(t, err)
	_, err = f.keeper.RetroRewardRecord.Get(f.ctx, "19/3")
	require.NoError(t, err)
	_, err = f.keeper.DisplayNameModeration.Get(f.ctx, closed)
	require.Error(t, err)
	_, err = f.keeper.DisplayNameModeration.Get(f.ctx, recent)
	require.NoError(t, err)
}

// SEA-15: the quest hook reads a member's open quests through the Open
// index; completed records do not cost gas on the vote path.
func TestSEA15_QuestHookReadsOpenQuestsOnly(t *testing.T) {
	f := initBeginBlockFixture(t)
	member := sdk.AccAddress([]byte("phoenix_________"))
	m := member.String()
	set := func(quest string, completed bool) {
		key := m + ":" + quest
		require.NoError(t, f.keeper.MemberQuestProgress.Set(f.ctx, key, types.MemberQuestProgress{MemberQuest: key, Completed: completed}))
	}
	for i := 0; i < 30; i++ {
		set(fmt.Sprintf("done%02d", i), true)
	}
	set("open", false)
	count := func() int {
		n := 0
		require.NoError(t, f.keeper.MemberQuestProgress.Indexes.Open.Walk(f.ctx,
			collections.NewPrefixedPairRange[string, string](m+"|open"),
			func(string, string) (bool, error) { n++; return false, nil }))
		return n
	}
	require.Equal(t, 1, count())

	sdkCtx := f.ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	require.NoError(t, f.keeper.OnQuestObjectiveProgress(sdkCtx, member, types.QuestObjectiveType_QUEST_OBJECTIVE_TYPE_VOTES_CAST, 1))
	require.Less(t, sdkCtx.GasMeter().GasConsumed(), uint64(10_000), "30 completed quests must not be read")

	set("open", true)
	require.Equal(t, 0, count())
}
