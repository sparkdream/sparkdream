package keeper_test

import (
	"fmt"
	"testing"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/season/types"
)

// retroCapSetup puts the season in RETRO_REWARDS with one matured nomination
// per entry of nominators (equal stakes) and 100,000 DREAM of initiative
// minting, so the budget is 25,000 DREAM and the default per-member cap
// (0.2) is 5,000 DREAM.
func retroCapSetup(t *testing.T, f *beginBlockFixture, nominators []string) {
	t.Helper()
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	const stake = 100_000_000
	for i, addr := range nominators {
		f.repKeeper.SetMember(addr, 0, nil, 0)
		id := uint64(i + 1)
		require.NoError(t, f.keeper.SetNomination(f.ctx, types.Nomination{
			Id: id, Nominator: addr, ContentRef: fmt.Sprintf("blog/post/%d", id), Season: 1,
			TotalStaked: math.LegacyNewDec(stake), Conviction: math.LegacyZeroDec(), RewardAmount: math.LegacyZeroDec(),
		}))
		staker := sdk.AccAddress([]byte(fmt.Sprintf("zenith%d_________", i))).String()
		require.NoError(t, f.keeper.NominationStake.Set(f.ctx, fmt.Sprintf("%d/%s", id, staker), types.NominationStake{
			NominationId: id, Staker: staker, Amount: math.LegacyNewDec(stake), StakedAtBlock: 0,
		}))
	}
	base := math.NewInt(100_000_000_000)
	f.repKeeper.InitiativeRewardsMinted = &base
	f.ctx = f.ctx.WithBlockHeight(200000) // all stakes fully matured
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
	}))
}

func retroAddr(name string) string {
	return sdk.AccAddress([]byte(fmt.Sprintf("%-20s", name))).String()
}

const retroCap = int64(5_000_000_000) // 0.2 of the 25,000 DREAM budget

// The only nominator of a quiet season is paid their share of the budget,
// not the budget.
func TestRetroRecipientCap_LoneNominator(t *testing.T) {
	f := initBeginBlockFixture(t)
	phoenix := retroAddr("phoenix")
	retroCapSetup(t, f, []string{phoenix})

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	require.Equal(t, retroCap, f.repKeeper.Balances[phoenix].Int64())
}

// The cap is per member, across all of their nominations: a member cannot
// collect more by nominating several items.
func TestRetroRecipientCap_AcrossOneMembersNominations(t *testing.T) {
	f := initBeginBlockFixture(t)
	phoenix, aurora := retroAddr("phoenix"), retroAddr("aurora")
	// Uncapped, each of the three nominations would take a third (8,333).
	retroCapSetup(t, f, []string{phoenix, phoenix, aurora})

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	require.Equal(t, retroCap, f.repKeeper.Balances[phoenix].Int64(), "two nominations, one cap")
	require.Equal(t, retroCap, f.repKeeper.Balances[aurora].Int64())

	// The second nomination of the capped member is recorded as a zero
	// reward, never queued for retry.
	second, err := f.keeper.Nomination.Get(f.ctx, 2)
	require.NoError(t, err)
	require.False(t, second.Rewarded)
	require.True(t, second.RewardAmount.IsZero())
	require.Equal(t, 1, countEvents(f.ctx, "retro_reward_zero"))
}

// A nomination filed under a member's earlier address counts against the
// same member.
func TestRetroRecipientCap_FollowsMigratedMember(t *testing.T) {
	f := initBeginBlockFixture(t)
	phoenix, old := retroAddr("phoenix"), retroAddr("phoenix-old")
	retroCapSetup(t, f, []string{phoenix, old})
	if f.repKeeper.CanonicalOf == nil {
		f.repKeeper.CanonicalOf = map[string]string{}
	}
	f.repKeeper.CanonicalOf[old] = phoenix

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	total := f.repKeeper.Balances[phoenix].Add(f.repKeeper.Balances[old])
	require.Equal(t, retroCap, total.Int64())
}

// A share of zero means no cap.
func TestRetroRecipientCap_ZeroIsNoCap(t *testing.T) {
	f := initBeginBlockFixture(t)
	liftRetroRecipientCap(t, f)
	phoenix := retroAddr("phoenix")
	retroCapSetup(t, f, []string{phoenix})

	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	require.Equal(t, int64(25_000_000_000), f.repKeeper.Balances[phoenix].Int64())
}

// The v1 -> v2 migration sets the param on a network that predates it.
func TestMigrateRetroRecipientShare(t *testing.T) {
	f := initBeginBlockFixture(t)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.RetroRewardMaxRecipientShare = math.LegacyDec{}
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.MigrateRetroRecipientShare(f.ctx))

	got, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.True(t, got.RetroRewardMaxRecipientShare.Equal(types.DefaultRetroRewardMaxRecipientShare))
	require.NoError(t, got.Validate())
}

func TestRetroRecipientShareValidation(t *testing.T) {
	p := types.DefaultParams()
	require.NoError(t, p.Validate())
	p.RetroRewardMaxRecipientShare = math.LegacyNewDecWithPrec(11, 1)
	require.Error(t, p.Validate())
	p.RetroRewardMaxRecipientShare = math.LegacyNewDec(-1)
	require.Error(t, p.Validate())
	p.RetroRewardMaxRecipientShare = math.LegacyZeroDec()
	require.NoError(t, p.Validate())
}
