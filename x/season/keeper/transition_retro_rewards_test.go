package keeper_test

import (
	"context"
	"fmt"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"

	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/season/keeper"
	module "sparkdream/x/season/module"
	"sparkdream/x/season/types"
)

// --- processRetroRewardsPhase tests (via BeginBlocker) ---

// statusRep is the mock rep keeper with a member status per address, for
// authors who are inactive or zeroed at payout.
type statusRep struct {
	*mockRepKeeper
	status map[string]reptypes.MemberStatus
}

func (r *statusRep) GetMember(ctx context.Context, addr sdk.AccAddress) (reptypes.Member, error) {
	m, err := r.mockRepKeeper.GetMember(ctx, addr)
	if s, ok := r.status[m.Address]; ok {
		m.Status = s
	}
	return m, err
}

// endingSeason puts season `number` in ENDING with the transition at
// RETRO_REWARDS, the state the BeginBlocker pays out from.
func endingSeason(t *testing.T, f *beginBlockFixture, number uint64) {
	t.Helper()
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: number, Name: "Phoenix", StartBlock: 0, EndBlock: 100,
		Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
	}))
}

func requireTransitionPhase(t *testing.T, f *beginBlockFixture, want types.TransitionPhase) {
	t.Helper()
	state, err := f.keeper.SeasonTransitionState.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, want, state.Phase)
}

// nominate sends MsgNominate for each member in turn and returns the
// responses.
func nominate(t *testing.T, f *beginBlockFixture, contentRef string, members ...string) []*types.MsgNominateResponse {
	t.Helper()
	ms := keeper.NewMsgServerImpl(f.keeper)
	out := make([]*types.MsgNominateResponse, 0, len(members))
	for _, m := range members {
		resp, err := ms.Nominate(f.ctx, &types.MsgNominate{Creator: m, ContentRef: contentRef, Rationale: "Great contribution"})
		require.NoError(t, err, "nominate %s by %s", contentRef, m)
		out = append(out, resp)
	}
	return out
}

func TestRetroRewards_NoNominations(t *testing.T) {
	f := initBeginBlockFixture(t)
	endingSeason(t, f, 1)

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))

	state, err := f.keeper.SeasonTransitionState.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT, state.Phase,
		"with no nominations, retro rewards completes and goes straight to SNAPSHOT")
	require.Equal(t, uint64(0), state.ProcessedCount)
}

// A nomination with fewer counted supporters than
// retro_reward_min_supporters is not rewarded.
func TestRetroRewards_NominationsBelowMinSupporters(t *testing.T) {
	tests := []struct {
		name         string
		minSupport   uint32
		supporters   int
		wantRewarded bool
	}{
		{name: "two supporters, three required", minSupport: 3, supporters: 2},
		{name: "no supporter, one required", minSupport: 1, supporters: 0},
		{name: "three supporters, three required", minSupport: 3, supporters: 3, wantRewarded: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initBeginBlockFixture(t)
			setRetroMinSupporters(t, f, tc.minSupport)
			endingSeason(t, f, 1)
			aurora := retroAddr("aurora")
			f.repKeeper.SetMember(aurora, 1000, nil, 0)
			seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
				Id: 1, Nominator: retroAddr("phoenix"), Author: aurora, ContentRef: "blog/post/1", Season: 1, CreatedAtBlock: 50,
			}, supporterAddrs("zenith", tc.supporters)...)

			require.NoError(t, f.keeper.BeginBlocker(f.ctx))
			requireTransitionPhase(t, f, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT)

			nom, err := f.keeper.Nomination.Get(f.ctx, 1)
			require.NoError(t, err)
			require.Equal(t, tc.wantRewarded, nom.Rewarded)
			has, err := f.keeper.RetroRewardRecord.Has(f.ctx, "1/1")
			require.NoError(t, err)
			require.Equal(t, tc.wantRewarded, has)
			if tc.wantRewarded {
				require.True(t, f.repKeeper.Balances[aurora].GT(math.NewInt(1000)))
			} else {
				require.Equal(t, int64(1000), f.repKeeper.Balances[aurora].Int64(), "nothing is paid below the minimum")
			}
		})
	}
}

// The budget is divided by counted supporters and paid to the content's
// author, never to the member who nominated it. Support goes through
// MsgNominate.
func TestRetroRewards_DistributesProportionally(t *testing.T) {
	f := initBeginBlockFixture(t)
	liftRetroRecipientCap(t, f)

	aurora, zenith := retroAddr("aurora"), retroAddr("zenith")
	supporters := supporterAddrs("phoenix", 3)
	for _, m := range append([]string{aurora, zenith}, supporters...) {
		f.repKeeper.SetMember(m, 0, nil, 0)
	}
	f.keeper.SetBlogKeeper(stubBlog{authors: map[uint64]string{1: aurora, 5: zenith}})
	f.ctx = f.ctx.WithBlockHeight(50)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_NOMINATION,
	}))

	// Post 1 gets two supporters, post 5 one.
	first := nominate(t, f, "blog/post/1", supporters[0], supporters[1])
	require.True(t, first[0].Created)
	require.True(t, first[0].Counted)
	require.False(t, first[1].Created, "the second nomination of a content supports the first")
	require.True(t, first[1].Counted)
	require.Equal(t, first[0].NominationId, first[1].NominationId)
	second := nominate(t, f, "blog/post/5", supporters[2])
	require.True(t, second[0].Created)
	nom1ID, nom2ID := first[0].NominationId, second[0].NominationId
	requireNominationSupportInvariant(t, f.ctx, f.keeper)

	f.ctx = f.ctx.WithBlockHeight(200000)
	endingSeason(t, f, 1)
	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	requireTransitionPhase(t, f, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT)

	nom1, err := f.keeper.Nomination.Get(f.ctx, nom1ID)
	require.NoError(t, err)
	require.True(t, nom1.Rewarded)
	require.Equal(t, aurora, nom1.Payee)
	require.Equal(t, uint64(2), nom1.SupporterCount)
	nom2, err := f.keeper.Nomination.Get(f.ctx, nom2ID)
	require.NoError(t, err)
	require.True(t, nom2.Rewarded)
	require.Equal(t, zenith, nom2.Payee)

	record1, err := f.keeper.RetroRewardRecord.Get(f.ctx, fmt.Sprintf("1/%d", nom1ID))
	require.NoError(t, err)
	require.Equal(t, uint64(1), record1.Season)
	require.Equal(t, nom1ID, record1.NominationId)
	require.Equal(t, aurora, record1.Recipient, "the record names the author")
	require.Equal(t, "blog/post/1", record1.ContentRef)
	require.Equal(t, uint64(2), record1.SupporterCount)
	require.Equal(t, int64(200000), record1.DistributedAtBlock)
	record2, err := f.keeper.RetroRewardRecord.Get(f.ctx, fmt.Sprintf("1/%d", nom2ID))
	require.NoError(t, err)
	require.Equal(t, zenith, record2.Recipient)
	require.Equal(t, uint64(1), record2.SupporterCount)

	// Budget = 0.25 * 60,000,000,000 (initiative minting) = 15,000,000,000,
	// inside [10B, 75B]. Three counted supporters in total:
	//   share1 = Dec(2).Quo(Dec(3)) = 0.666666666666666667 -> 10,000,000,000
	//   share2 = Dec(1).Quo(Dec(3)) = 0.333333333333333333 ->  4,999,999,999
	require.Equal(t, int64(10000000000), f.repKeeper.Balances[aurora].Int64())
	require.Equal(t, int64(4999999999), f.repKeeper.Balances[zenith].Int64())
	for _, s := range supporters {
		require.True(t, f.repKeeper.Balances[s].IsZero(), "a supporter is not paid")
	}
}

// A nomination stored without an author (before the author field existed)
// pays its nominator.
func TestRetroRewards_NoAuthorPaysNominator(t *testing.T) {
	f := initBeginBlockFixture(t)
	liftRetroRecipientCap(t, f)
	endingSeason(t, f, 1)
	phoenix := retroAddr("phoenix")
	f.repKeeper.SetMember(phoenix, 0, nil, 0)
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
		Id: 1, Nominator: phoenix, ContentRef: "blog/post/1", Season: 1,
	}, supporterAddrs("zenith", 1)...)

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))

	require.Equal(t, int64(15_000_000_000), f.repKeeper.Balances[phoenix].Int64())
	record, err := f.keeper.RetroRewardRecord.Get(f.ctx, "1/1")
	require.NoError(t, err)
	require.Equal(t, phoenix, record.Recipient)
}

// An author who is not an active member at payout gets nothing, and the
// share is not paid to anyone else.
func TestRetroRewards_InactiveAuthorWithheld(t *testing.T) {
	aurora, zenith := retroAddr("aurora"), retroAddr("zenith")
	tests := []struct {
		name  string
		setup func(rep *statusRep)
	}{
		{name: "not a member", setup: func(rep *statusRep) { delete(rep.Members, aurora) }},
		{name: "inactive", setup: func(rep *statusRep) { rep.status[aurora] = reptypes.MemberStatus_MEMBER_STATUS_INACTIVE }},
		{name: "zeroed", setup: func(rep *statusRep) { rep.status[aurora] = reptypes.MemberStatus_MEMBER_STATUS_ZEROED }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initBeginBlockFixture(t)
			liftRetroRecipientCap(t, f)
			rep := &statusRep{mockRepKeeper: f.repKeeper, status: map[string]reptypes.MemberStatus{}}
			f.keeper.SetRepKeeper(rep)
			f.repKeeper.SetMember(aurora, 0, nil, 0)
			f.repKeeper.SetMember(zenith, 0, nil, 0)
			nominator := retroAddr("phoenix")
			f.repKeeper.SetMember(nominator, 0, nil, 0)
			tc.setup(rep)
			endingSeason(t, f, 1)
			seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
				Id: 1, Nominator: nominator, Author: aurora, ContentRef: "blog/post/1", Season: 1,
			}, supporterAddrs("nova", 1)...)
			seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
				Id: 2, Nominator: nominator, Author: zenith, ContentRef: "blog/post/2", Season: 1,
			}, supporterAddrs("ember", 1)...)

			require.NoError(t, f.keeper.BeginBlocker(f.ctx))
			requireTransitionPhase(t, f, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT)

			withheld, err := f.keeper.Nomination.Get(f.ctx, 1)
			require.NoError(t, err)
			require.False(t, withheld.Rewarded)
			require.True(t, withheld.RewardAmount.IsZero())
			require.Equal(t, aurora, withheld.Payee)
			require.Equal(t, 1, countEvents(f.ctx, "retro_reward_withheld"))
			has, err := f.keeper.RetroRewardRecord.Has(f.ctx, "1/1")
			require.NoError(t, err)
			require.False(t, has)
			queued, err := f.keeper.RetroPayoutRetry.Has(f.ctx, collections.Join(uint64(1), uint64(1)))
			require.NoError(t, err)
			require.False(t, queued, "a withheld reward is never retried")

			// Half of the 15,000 DREAM budget each; the withheld half is
			// paid to nobody.
			require.True(t, f.repKeeper.Balances[aurora].IsZero())
			require.Equal(t, int64(7_500_000_000), f.repKeeper.Balances[zenith].Int64())
			require.True(t, f.repKeeper.Balances[nominator].IsZero(), "the nominator does not inherit the reward")
		})
	}
}

func TestRetroRewards_SkipsNominationsFromOtherSeasons(t *testing.T) {
	f := initBeginBlockFixture(t)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 2, Name: "Aurora", StartBlock: 1000, EndBlock: 2000,
		Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
	}))
	aurora := retroAddr("aurora")
	f.repKeeper.SetMember(aurora, 0, nil, 0)
	// A well-supported nomination of season 1, not the ending season 2.
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
		Id: 1, Nominator: retroAddr("phoenix"), Author: aurora, ContentRef: "blog/post/1", Season: 1, CreatedAtBlock: 50,
	}, supporterAddrs("zenith", 5)...)
	f.ctx = f.ctx.WithBlockHeight(200000)

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	requireTransitionPhase(t, f, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT)

	nom, err := f.keeper.Nomination.Get(f.ctx, 1)
	require.NoError(t, err)
	require.False(t, nom.Rewarded, "a nomination of another season is not rewarded")
	require.Equal(t, int64(0), f.repKeeper.Balances[aurora].Int64())
}

// The top retro_reward_max_recipients nominations by counted supporters are
// paid, ties going to the lower id.
func TestRetroRewards_RespectsMaxRecipients(t *testing.T) {
	tests := []struct {
		name          string
		supporters    []int // per nomination, ids 1..n
		maxRecipients uint64
		wantRewarded  []uint64
	}{
		{name: "top two of three", supporters: []int{3, 2, 1}, maxRecipients: 2, wantRewarded: []uint64{1, 2}},
		{name: "order of ids does not matter", supporters: []int{1, 2, 3}, maxRecipients: 2, wantRewarded: []uint64{2, 3}},
		{name: "a tie goes to the lower id", supporters: []int{2, 2, 2}, maxRecipients: 1, wantRewarded: []uint64{1}},
		{name: "a tie for the last place", supporters: []int{1, 3, 1}, maxRecipients: 2, wantRewarded: []uint64{1, 2}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initBeginBlockFixture(t)
			params, err := f.keeper.Params.Get(f.ctx)
			require.NoError(t, err)
			params.RetroRewardMaxRecipients = tc.maxRecipients
			require.NoError(t, f.keeper.Params.Set(f.ctx, params))
			endingSeason(t, f, 1)

			authors := make([]string, len(tc.supporters))
			for i, n := range tc.supporters {
				id := uint64(i + 1)
				authors[i] = retroAddr(fmt.Sprintf("aurora-%d", id))
				f.repKeeper.SetMember(authors[i], 0, nil, 0)
				seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
					Id: id, Nominator: retroAddr("phoenix"), Author: authors[i],
					ContentRef: fmt.Sprintf("blog/post/%d", id), Season: 1,
				}, supporterAddrs(fmt.Sprintf("zenith-%d", id), n)...)
			}
			requireNominationSupportInvariant(t, f.ctx, f.keeper)

			require.NoError(t, f.keeper.BeginBlocker(f.ctx))

			rewarded := map[uint64]bool{}
			for _, id := range tc.wantRewarded {
				rewarded[id] = true
			}
			for i := range tc.supporters {
				id := uint64(i + 1)
				nom, err := f.keeper.Nomination.Get(f.ctx, id)
				require.NoError(t, err)
				require.Equal(t, rewarded[id], nom.Rewarded, "nomination %d", id)
				require.Equal(t, rewarded[id], f.repKeeper.Balances[authors[i]].IsPositive(), "author of nomination %d", id)
			}
		})
	}
}

func TestRetroRewards_NoRepKeeper(t *testing.T) {
	// The phase completes without a rep keeper: nominations may exist but
	// no DREAM can be paid, and no author can be shown to be active.
	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	addressCodec := addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)
	storeService := runtime.NewKVStoreService(storeKey)
	ctx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_test")).Ctx
	authority := authtypes.NewModuleAddress(types.GovModuleName)

	k := keeper.NewKeeper(
		storeService, encCfg.Codec, addressCodec, authority,
		nil, // bankKeeper
	)
	require.NoError(t, k.Params.Set(ctx, types.DefaultParams()))
	require.NoError(t, k.Season.Set(ctx, types.Season{
		Number: 1, Name: "Phoenix", StartBlock: 0, EndBlock: 100,
		Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	seedSupportedNomination(t, ctx, k, types.Nomination{
		Id: 1, Nominator: retroAddr("phoenix"), ContentRef: "blog/post/1", Season: 1,
	}, supporterAddrs("zenith", 2)...)
	ctx = ctx.WithBlockHeight(200000)
	require.NoError(t, k.SeasonTransitionState.Set(ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
	}))

	// Should not panic or error even without rep keeper
	require.NoError(t, k.BeginBlocker(ctx))

	state, err := k.SeasonTransitionState.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT, state.Phase)
	nom, err := k.Nomination.Get(ctx, 1)
	require.NoError(t, err)
	require.False(t, nom.Rewarded)
	require.True(t, nom.RewardAmount.IsZero())
}

// RETURN_NOMINATION_STAKES is retired: nominations lock no DREAM. A
// transition found in it (a chain upgraded mid-transition) does nothing and
// continues at SNAPSHOT.
func TestReturnNominationStakesPhase_RetiredContinuesAtSnapshot(t *testing.T) {
	f := initBeginBlockFixture(t)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", StartBlock: 0, EndBlock: 100,
		Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	aurora := retroAddr("aurora")
	f.repKeeper.SetMember(aurora, 500, nil, 0)
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
		Id: 1, Nominator: retroAddr("phoenix"), Author: aurora, ContentRef: "blog/post/1", Season: 1,
	}, supporterAddrs("zenith", 2)...)
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETURN_NOMINATION_STAKES,
	}))

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))

	requireTransitionPhase(t, f, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT)
	require.Equal(t, int64(500), f.repKeeper.Balances[aurora].Int64(), "the retired phase pays nothing")
	nom, err := f.keeper.Nomination.Get(f.ctx, 1)
	require.NoError(t, err)
	require.False(t, nom.Rewarded)
	require.Equal(t, uint64(2), nom.SupporterCount, "support is left as it was")
	requireNominationSupportInvariant(t, f.ctx, f.keeper)
}

// --- Integration: nominate, support, withdraw, pay ---

func TestRetroRewards_FullFlow(t *testing.T) {
	f := initBeginBlockFixture(t)

	aurora := retroAddr("aurora")
	phoenix, zenith, nova := retroAddr("phoenix"), retroAddr("zenith"), retroAddr("nova")
	for _, m := range []string{aurora, phoenix, zenith, nova} {
		f.repKeeper.SetMember(m, 0, nil, 0)
	}
	f.keeper.SetBlogKeeper(stubBlog{authors: map[uint64]string{42: aurora}})
	f.ctx = f.ctx.WithBlockHeight(10)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_NOMINATION,
	}))

	// phoenix opens the nomination, zenith and nova support it, the author
	// adds their own support (recorded, never counted), nova withdraws.
	resps := nominate(t, f, "blog/post/42", phoenix, zenith, nova, aurora)
	id := resps[0].NominationId
	require.True(t, resps[0].Created)
	require.False(t, resps[3].Created)
	require.False(t, resps[3].Counted, "the author's own support does not count")
	ms := keeper.NewMsgServerImpl(f.keeper)
	_, err := ms.WithdrawNomination(f.ctx, &types.MsgWithdrawNomination{Creator: nova, NominationId: id})
	require.NoError(t, err)
	_, err = ms.WithdrawNomination(f.ctx, &types.MsgWithdrawNomination{Creator: nova, NominationId: id})
	require.ErrorIs(t, err, types.ErrNominationSupportNotFound)

	nom, err := f.keeper.Nomination.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, uint64(2), nom.SupporterCount)
	require.Equal(t, uint64(3), nom.TotalSupporters)
	requireNominationSupportInvariant(t, f.ctx, f.keeper)

	f.ctx = f.ctx.WithBlockHeight(200000)
	endingSeason(t, f, 1)
	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	requireTransitionPhase(t, f, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT)

	// Budget = 0.25 * 60,000,000,000 = 15,000,000,000 micro-DREAM and one
	// eligible nomination; one member receives at most
	// retro_reward_max_recipient_share (0.2) of the budget, the rest is not
	// paid to anyone.
	require.Equal(t, int64(3000000000), f.repKeeper.Balances[aurora].Int64(),
		"the author receives the per-member share of the budget, not all of it")
	for _, m := range []string{phoenix, zenith, nova} {
		require.True(t, f.repKeeper.Balances[m].IsZero(), "nominating pays nothing")
	}

	// The payout leaves the support records in place.
	has, err := f.keeper.NominationSupport.Has(f.ctx, collections.Join(id, zenith))
	require.NoError(t, err)
	require.True(t, has)
	requireNominationSupportInvariant(t, f.ctx, f.keeper)
}

// retro_reward_min_supporters is at least 1 and has a compiled ceiling.
func TestRetroRewardMinSupportersValidation(t *testing.T) {
	tests := []struct {
		name    string
		value   uint32
		wantErr bool
	}{
		{name: "zero", value: 0, wantErr: true},
		{name: "one", value: 1},
		{name: "network default", value: 3},
		{name: "at the ceiling", value: types.MaxRetroRewardMinSupporters},
		{name: "above the ceiling", value: types.MaxRetroRewardMinSupporters + 1, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := types.DefaultParams()
			p.RetroRewardMinSupporters = tc.value
			err := p.Validate()
			if tc.wantErr {
				require.ErrorContains(t, err, "retro_reward_min_supporters")
				return
			}
			require.NoError(t, err)
		})
	}
}

// liftRetroRecipientCap removes the per-member share cap, for tests about how
// the budget is sized or divided.
func liftRetroRecipientCap(t *testing.T, f *beginBlockFixture) {
	t.Helper()
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.RetroRewardMaxRecipientShare = math.LegacyZeroDec()
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
}
