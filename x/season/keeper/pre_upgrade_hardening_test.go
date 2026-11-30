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
func TestRetroPgfFloorScalesWithDistinctStakers(t *testing.T) {
	f := initBeginBlockFixture(t)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.RetroRewardBudgetMin = math.NewInt(10_000_000_000) // 10,000 DREAM
	params.RetroRewardBudgetMax = math.NewInt(75_000_000_000)
	params.RetroRewardMaxRecipientShare = math.LegacyOneDec() // isolate floor scaling
	params.RetroRewardMinConviction = math.LegacyNewDec(1)
	params.RetroRewardMinStakersForFullFloor = 10
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	// Zero initiative minting this season so only the floor applies.
	zero := math.ZeroInt()
	f.repKeeper.InitiativeRewardsMinted = &zero

	nominator := retroAddr("retro-nom-1")
	staker1 := retroAddr("retro-staker-1")
	staker2 := retroAddr("retro-staker-2")
	f.repKeeper.SetMember(nominator, 0, nil, 0)

	// Seed 1 qualifying nomination backed by only 2 distinct stakers (2/10 = 20% floor = 2,000 DREAM).
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	nom := types.Nomination{
		Id:           1,
		Nominator:    nominator,
		ContentRef:   "blog/post/1",
		Season:       1,
		TotalStaked:  math.LegacyNewDec(200_000_000),
		Conviction:   math.LegacyZeroDec(),
		RewardAmount: math.LegacyZeroDec(),
	}
	require.NoError(t, f.keeper.SetNomination(f.ctx, nom))
	require.NoError(t, f.keeper.NominationStake.Set(f.ctx, "1/"+staker1, types.NominationStake{
		NominationId: 1, Staker: staker1, Amount: math.LegacyNewDec(100_000_000), StakedAtBlock: 0,
	}))
	require.NoError(t, f.keeper.NominationStake.Set(f.ctx, "1/"+staker2, types.NominationStake{
		NominationId: 1, Staker: staker2, Amount: math.LegacyNewDec(100_000_000), StakedAtBlock: 0,
	}))
	// Seed historical stakes from an unrelated nomination (id 999) to verify
	// prefix-bounded scanning never counts historical stakes toward this season's floor.
	for i := 0; i < 15; i++ {
		histStaker := retroAddr("hist-staker-" + string(rune('a'+i)))
		require.NoError(t, f.keeper.NominationStake.Set(f.ctx, "999/"+histStaker, types.NominationStake{
			NominationId: 999, Staker: histStaker, Amount: math.LegacyNewDec(100_000_000), StakedAtBlock: 0,
		}))
	}
	f.ctx = f.ctx.WithBlockHeight(200000)
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
	}))

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))

	// 2 distinct stakers / 10 required = 20% of 10,000 DREAM = 2,000 DREAM
	// (the 15 historical stakes on nomination 999 must not inflate the count).
	require.Equal(t, int64(2_000_000_000), f.repKeeper.Balances[nominator].Int64())
}

// The floor counts distinct external stakers: a staker who is the nominator
// or the recorded author of any qualifying nomination is not external, so
// members who nominate each other's content and stake on each other's
// nominations do not unlock the floor for themselves.
func TestRetroPgfFloorCountsOnlyExternalStakers(t *testing.T) {
	const floor = int64(10_000_000_000) // 10,000 DREAM
	nomA, nomB := retroAddr("retro-nom-a"), retroAddr("retro-nom-b")
	authorA := retroAddr("retro-author-a")
	out1, out2 := retroAddr("retro-out-1"), retroAddr("retro-out-2")

	type stake struct {
		nomination uint64
		staker     string
	}
	tests := []struct {
		name   string
		stakes []stake
		// wantExternal of the 10 required; the budget is floor * n / 10.
		wantExternal int64
	}{
		{
			name:         "two outside stakers",
			stakes:       []stake{{1, out1}, {2, out2}},
			wantExternal: 2,
		},
		{
			name:         "nominators staking on each other's nominations are not external",
			stakes:       []stake{{1, nomB}, {2, nomA}},
			wantExternal: 0,
		},
		{
			name:         "a ring plus one outside staker counts one",
			stakes:       []stake{{1, nomB}, {2, nomA}, {2, out1}},
			wantExternal: 1,
		},
		{
			name:         "the author of one qualifying nomination staking on another is not external",
			stakes:       []stake{{2, authorA}, {1, out1}},
			wantExternal: 1,
		},
		{
			name:         "one outside staker on two nominations counts once",
			stakes:       []stake{{1, out1}, {2, out1}},
			wantExternal: 1,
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
			params.RetroRewardMinConviction = math.LegacyNewDec(1)
			params.RetroRewardMinStakersForFullFloor = 10
			require.NoError(t, f.keeper.Params.Set(f.ctx, params))
			zero := math.ZeroInt()
			f.repKeeper.InitiativeRewardsMinted = &zero
			f.repKeeper.SetMember(nomA, 0, nil, 0)
			f.repKeeper.SetMember(nomB, 0, nil, 0)

			require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
				Number: 1, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_ENDING,
			}))
			staked := map[uint64]int64{}
			for _, s := range tc.stakes {
				staked[s.nomination] += 100_000_000
			}
			for id, nom := range map[uint64]types.Nomination{
				1: {Id: 1, Nominator: nomA, Author: authorA, ContentRef: "blog/post/1"},
				2: {Id: 2, Nominator: nomB, ContentRef: "blog/post/2"},
			} {
				nom.Season = 1
				nom.TotalStaked = math.LegacyNewDec(staked[id])
				nom.Conviction = math.LegacyZeroDec()
				nom.RewardAmount = math.LegacyZeroDec()
				require.NoError(t, f.keeper.SetNomination(f.ctx, nom))
			}
			for _, s := range tc.stakes {
				require.NoError(t, f.keeper.NominationStake.Set(f.ctx, fmt.Sprintf("%d/%s", s.nomination, s.staker), types.NominationStake{
					NominationId: s.nomination, Staker: s.staker, Amount: math.LegacyNewDec(100_000_000), StakedAtBlock: 0,
				}))
			}
			f.ctx = f.ctx.WithBlockHeight(200000)
			require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
				Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
			}))
			require.NoError(t, f.keeper.BeginBlocker(f.ctx))

			paid := math.ZeroInt()
			for _, nominator := range []string{nomA, nomB} {
				if b, ok := f.repKeeper.Balances[nominator]; ok {
					paid = paid.Add(b)
				}
			}
			want := floor * tc.wantExternal / 10
			// Each nomination's share is truncated to whole micro-DREAM.
			require.LessOrEqual(t, paid.Int64(), want)
			require.GreaterOrEqual(t, paid.Int64(), want-2)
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
