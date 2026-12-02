package keeper_test

import (
	"fmt"
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// Item 2: EpochBlocks and SeasonDurationEpochs are gov-only and unaffected by
// MsgUpdateOperationalParams.
func TestOperationalParamsPreserveSeasonTiming(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)
	authorityStr, err := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	require.NoError(t, err)

	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.EpochBlocks = 7777
	params.SeasonDurationEpochs = 123
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	op := types.DefaultSeasonOperationalParams()
	op.SeasonTransitionEpochs = 9
	_, err = ms.UpdateOperationalParams(f.ctx, &types.MsgUpdateOperationalParams{
		Authority:         authorityStr,
		OperationalParams: op,
	})
	require.NoError(t, err)

	updated, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, int64(7777), updated.EpochBlocks)
	require.Equal(t, int64(123), updated.SeasonDurationEpochs)
	require.Equal(t, int64(9), updated.SeasonTransitionEpochs)
}

// Item 11a: RetroRewardMinStakersForFullFloor linearly scales the 10K DREAM
// Retro PGF floor in quiet seasons so a small Sybil ring cannot sweep 10K DREAM.
func TestRetroPgfFloorScalesWithDistinctSupporters(t *testing.T) {
	f := initBeginBlockFixture(t)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.RetroRewardBudgetMin = math.NewInt(10_000_000_000) // 10,000 DREAM
	params.RetroRewardBudgetMax = math.NewInt(75_000_000_000)
	params.RetroRewardMaxRecipientShare = math.LegacyOneDec() // isolate floor scaling
	params.RetroRewardMinStakersForFullFloor = 10
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	// Zero initiative minting this season so only the floor applies.
	zero := math.ZeroInt()
	f.repKeeper.InitiativeRewardsMinted = &zero

	author := retroAddr("retro-author-1")
	f.repKeeper.SetMember(author, 0, nil, 0)

	// Season 2 ends with 1 qualifying nomination backed by only 2 distinct
	// supporters (2/10 = 20% floor = 2,000 DREAM).
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 2, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
		Id: 1, Nominator: retroAddr("retro-nom-1"), Author: author, ContentRef: "blog/post/1", Season: 2,
	}, supporterAddrs("retro-supporter", 2)...)
	// Season 1's nomination 999 had 15 supporters: the floor counts the
	// ending season's support only, never history.
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{
		Id: 999, Nominator: retroAddr("retro-nom-1"), Author: author, ContentRef: "blog/post/999", Season: 1,
	}, supporterAddrs("hist-supporter", 15)...)
	requireNominationSupportInvariant(t, f.ctx, f.keeper)
	f.ctx = f.ctx.WithBlockHeight(200000)
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
	}))

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))

	// 2 distinct supporters / 10 required = 20% of 10,000 DREAM = 2,000 DREAM
	// (the 15 historical supporters of nomination 999 must not inflate the
	// count).
	require.Equal(t, int64(2_000_000_000), f.repKeeper.Balances[author].Int64())
}

// The floor counts distinct outside supporters: a supporter whose support
// does not count, or who is the author of any qualifying nomination, is not
// outside, so authors who support each other's content in a circle do not
// unlock the floor for themselves. Support goes through MsgNominate.
func TestRetroPgfFloorCountsOnlyOutsideSupporters(t *testing.T) {
	const floor = int64(10_000_000_000) // 10,000 DREAM
	authorA, authorB, authorC := retroAddr("retro-author-a"), retroAddr("retro-author-b"), retroAddr("retro-author-c")
	out1, out2 := retroAddr("retro-out-1"), retroAddr("retro-out-2")
	// Posts 1, 2 and 3 are by authors A, B and C.
	posts := map[uint64]string{1: authorA, 2: authorB, 3: authorC}

	type support struct {
		post      uint64
		supporter string
	}
	tests := []struct {
		name     string
		supports []support
		// wantOutside of the 10 required; the budget is floor * n / 10.
		wantOutside int64
	}{
		{
			name:        "two outside supporters",
			supports:    []support{{1, out1}, {2, out2}},
			wantOutside: 2,
		},
		{
			name:        "authors supporting each other in a circle are not outside",
			supports:    []support{{1, authorB}, {2, authorC}, {3, authorA}},
			wantOutside: 0,
		},
		{
			name:        "a circle plus one outside supporter counts one",
			supports:    []support{{1, authorB}, {2, authorC}, {3, authorA}, {2, out1}},
			wantOutside: 1,
		},
		{
			name:        "an author whose own content does not qualify is outside",
			supports:    []support{{3, authorC}, {1, authorC}, {2, out1}},
			wantOutside: 2,
		},
		{
			name: "traded support is not outside support",
			// A and B support each other, so neither counts; post 1 has no
			// other supporter and does not qualify, post 2 has out1.
			supports:    []support{{2, authorA}, {1, authorB}, {2, out1}},
			wantOutside: 1,
		},
		{
			name:        "an author's own support is not outside support",
			supports:    []support{{1, authorA}, {1, out1}},
			wantOutside: 1,
		},
		{
			name:        "one outside supporter on two nominations counts once",
			supports:    []support{{1, out1}, {2, out1}},
			wantOutside: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initBeginBlockFixture(t)
			params, err := f.keeper.Params.Get(f.ctx)
			require.NoError(t, err)
			params.RetroRewardBudgetMin = math.NewInt(floor)
			params.RetroRewardBudgetMax = math.NewInt(75_000_000_000)
			params.RetroRewardMaxRecipientShare = math.LegacyOneDec() // isolate floor scaling
			params.RetroRewardMinStakersForFullFloor = 10
			require.NoError(t, f.keeper.Params.Set(f.ctx, params))
			zero := math.ZeroInt()
			f.repKeeper.InitiativeRewardsMinted = &zero
			authors := []string{authorA, authorB, authorC}
			for _, m := range append([]string{out1, out2}, authors...) {
				f.repKeeper.SetMember(m, 0, nil, 0)
			}
			f.keeper.SetBlogKeeper(stubBlog{authors: posts})

			require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
				Number: 1, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_NOMINATION,
			}))
			for _, s := range tc.supports {
				nominate(t, f, fmt.Sprintf("blog/post/%d", s.post), s.supporter)
			}
			requireNominationSupportInvariant(t, f.ctx, f.keeper)

			f.ctx = f.ctx.WithBlockHeight(200000)
			endingSeason(t, f, 1)
			require.NoError(t, f.keeper.BeginBlocker(f.ctx))
			requireTransitionPhase(t, f, types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT)

			paid := math.ZeroInt()
			for _, author := range authors {
				paid = paid.Add(f.repKeeper.Balances[author])
			}
			for _, outsider := range []string{out1, out2} {
				require.True(t, f.repKeeper.Balances[outsider].IsZero(), "supporters are not paid")
			}
			want := floor * tc.wantOutside / 10
			// Each nomination's share is truncated to whole micro-DREAM.
			require.LessOrEqual(t, paid.Int64(), want)
			require.GreaterOrEqual(t, paid.Int64(), want-3)
		})
	}
}

// retro_reward_min_stakers_for_full_floor has a compiled ceiling.
func TestRetroMinStakersForFullFloorCeiling(t *testing.T) {
	tests := []struct {
		name    string
		value   uint32
		wantErr bool
	}{
		{name: "zero disables scaling", value: 0},
		{name: "production default", value: 10},
		{name: "at the ceiling", value: types.MaxRetroRewardMinStakersForFullFloor},
		{name: "above the ceiling", value: types.MaxRetroRewardMinStakersForFullFloor + 1, wantErr: true},
		{name: "largest uint32", value: ^uint32(0), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := types.DefaultParams()
			p.RetroRewardMinStakersForFullFloor = tc.value
			err := p.Validate()
			if tc.wantErr {
				require.ErrorContains(t, err, "retro_reward_min_stakers_for_full_floor")
				return
			}
			require.NoError(t, err)
		})
	}
}
