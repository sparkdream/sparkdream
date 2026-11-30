package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/futarchy/keeper"
	"sparkdream/x/futarchy/types"
)

type mockTargetCouncilCommons struct {
	members map[string]map[string]bool
}

func (m mockTargetCouncilCommons) IsCouncilAuthorized(context.Context, string, string, string) bool {
	return false
}
func (m mockTargetCouncilCommons) IsCouncilOrCommitteePolicy(context.Context, string, string, string) bool {
	return false
}
func (m mockTargetCouncilCommons) IsGroupPolicyMember(_ context.Context, policy, member string) (bool, error) {
	return m.members[policy][member], nil
}

// Item 8: Council self-trading ban, minimum resolution volume floor, and TWAP
// warmup window on x/futarchy markets.
func TestFutarchyConfidenceMarketHardening(t *testing.T) {
	f := initLedgerFixture(t)
	ms := keeper.NewMsgServerImpl(f.k)

	councilPolicy := sdk.AccAddress([]byte("fut-council-pol--")).String()
	councilMember := sdk.AccAddress([]byte("fut-council-mem--"))
	outsider := sdk.AccAddress([]byte("fut-outsider-----"))
	creator := sdk.AccAddress([]byte("fut-creator------"))

	f.bank.add(creator, sdk.NewInt64Coin(f.denom, 10_000_000))
	f.bank.add(councilMember, sdk.NewInt64Coin(f.denom, 10_000_000))
	f.bank.add(outsider, sdk.NewInt64Coin(f.denom, 10_000_000))

	f.k.SetCommonsKeeper(mockTargetCouncilCommons{
		members: map[string]map[string]bool{
			councilPolicy: {councilMember.String(): true},
		},
	})

	// Configure min volume = 500_000 and TWAP warmup = 20% (2000 bps).
	params, err := f.k.Params.Get(f.ctx)
	require.NoError(t, err)
	params.MinResolutionVolume = math.NewInt(500_000)
	params.TwapWarmupBps = 2000
	require.NoError(t, f.k.Params.Set(f.ctx, params))

	// Create Confidence Vote market (duration 100 blocks: warmup is blocks 1..21).
	f.ctx = f.ctx.WithBlockHeight(1)
	marketID, err := f.k.CreateMarketInternal(f.ctx, creator, "CONF-TEST", "Confidence?", 100, 10, sdk.NewInt64Coin(f.denom, 1_000_000))
	require.NoError(t, err)
	require.NoError(t, f.k.SetMarketTargetGroupPolicy(f.ctx, marketID, councilPolicy))

	// 1. Council member is blocked from trading in their own confidence market.
	amt := math.NewInt(100_000)
	_, err = ms.Trade(f.ctx, &types.MsgTrade{
		Creator: councilMember.String(), MarketId: marketID, IsYes: true, AmountIn: &amt,
	})
	require.ErrorIs(t, err, types.ErrCouncilMemberCannotTrade)

	// 2. Outsider places a dust trade (100_000 < 500_000 min_resolution_volume) ->
	// resolves RESOLVED_INVALID at end_block!
	_, err = ms.Trade(f.ctx, &types.MsgTrade{
		Creator: outsider.String(), MarketId: marketID, IsYes: true, AmountIn: &amt,
	})
	require.NoError(t, err)

	f.k.ResolveExpiredMarkets(f.ctx.WithBlockHeight(102))
	m, err := f.k.Market.Get(f.ctx, marketID)
	require.NoError(t, err)
	require.Equal(t, "RESOLVED_INVALID", m.Status,
		"market below MinResolutionVolume must resolve RESOLVED_INVALID")

	// 3. TWAP warmup ignores Block-1 YES spike reversed before warmup ends:
	// start=1, end=101, warmup=20 blocks (1..21). Trade YES at block 2, reverse
	// strongly NO at block 15 (still inside warmup) -> TWAP over [21, 101) is < 0.5 -> RESOLVED_NO.
	f.ctx = f.ctx.WithBlockHeight(1)
	m2ID, err := f.k.CreateMarketInternal(f.ctx, creator, "WARMUP", "Warmup?", 100, 10, sdk.NewInt64Coin(f.denom, 1_000_000))
	require.NoError(t, err)
	yesAmt := math.NewInt(300_000)
	_, err = ms.Trade(f.ctx.WithBlockHeight(2), &types.MsgTrade{
		Creator: outsider.String(), MarketId: m2ID, IsYes: true, AmountIn: &yesAmt,
	})
	require.NoError(t, err)
	noAmt := math.NewInt(600_000)
	_, err = ms.Trade(f.ctx.WithBlockHeight(15), &types.MsgTrade{
		Creator: outsider.String(), MarketId: m2ID, IsYes: false, AmountIn: &noAmt,
	})
	require.NoError(t, err)

	f.k.ResolveExpiredMarkets(f.ctx.WithBlockHeight(102))
	m2, err := f.k.Market.Get(f.ctx, m2ID)
	require.NoError(t, err)
	require.Equal(t, "RESOLVED_NO", m2.Status,
		"price spike reversed before TWAP warmup ends must not affect resolution")

	// 4. Pre-upgrade market (TwapStartHeight = StartHeight, MinResolutionVolume = 0)
	// resolves accurately after MigrateV1ToV2 even when params have a 10% warmup
	// and a 500_000 volume floor, and a mid-market param change does not skew it.
	preAcc := math.LegacyMustNewDecFromStr("47") // avg 0.47 over 100 blocks -> RESOLVED_NO
	poolYes := math.NewInt(1000)
	poolNo := math.NewInt(1200)
	bVal := math.LegacyNewDec(1_000_000)
	zero := math.ZeroInt()
	preID := uint64(999)
	require.NoError(t, f.k.Market.Set(f.ctx, preID, types.Market{
		Index:              preID,
		Creator:            creator.String(),
		Denom:              f.denom,
		Status:             "ACTIVE",
		StartHeight:        1,
		EndBlock:           101,
		TwapLastHeight:     101,
		TwapAccumulator:    &preAcc,
		BValue:             &bVal,
		PoolYes:            &poolYes,
		PoolNo:             &poolNo,
		InitialLiquidity:   &zero,
		LiquidityWithdrawn: &zero,
		TotalVolume:        math.Int{}, // pre-upgrade: unset
	}))
	require.NoError(t, f.k.ActiveMarkets.Set(f.ctx, collections.Join(int64(101), preID)))
	require.NoError(t, f.k.MigrateV1ToV2(f.ctx))

	// Flip live params to aggressive warmup (50%) and huge volume floor.
	params.TwapWarmupBps = 5000
	params.MinResolutionVolume = math.NewInt(999_999_999)
	require.NoError(t, f.k.Params.Set(f.ctx, params))

	f.k.ResolveExpiredMarkets(f.ctx.WithBlockHeight(102))
	preM, err := f.k.Market.Get(f.ctx, preID)
	require.NoError(t, err)
	require.Equal(t, "RESOLVED_NO", preM.Status,
		"pre-upgrade market with avg 0.47 must stay RESOLVED_NO (neither flipped by warmup divisor nor invalidated by volume floor)")
}
