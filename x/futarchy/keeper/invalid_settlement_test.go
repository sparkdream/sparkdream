package keeper_test

import (
	"testing"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/futarchy/types"
)

// A market that resolves INVALID redeems at the time-weighted price, not at
// the LMSR price of the final pools. At the pool price the last trader was
// paid the marginal price for shares bought at the average one, out of the
// creator's residual: a last-block trade on a market that was going to be
// INVALID anyway (under its volume floor, or untraded) was a guaranteed
// profit. In the time-weighted price that trade weighs one block of the
// window, and redeems for less than it cost.
func TestInvalidMarketSettlesAtTWAPNotLastBlockPrice(t *testing.T) {
	const (
		liquidity = int64(1_000_000_000) // 1,000 SPARK
		start     = int64(100)
		duration  = int64(100) // end 200
	)
	type trade struct {
		who    string
		height int64
		yes    bool
		amount int64
	}
	tests := []struct {
		name  string
		floor int64 // min_resolution_volume (0 = none)
		// early trades by other holders, then the attacker's last-block trade.
		early  []trade
		attack trade
		// lastBlockOnly: nothing moved the price before the last block, so
		// the time-weighted price is 1/2 plus one block's weight of the move.
		lastBlockOnly bool
	}{
		{
			name:          "below the floor, untraded until the last block",
			floor:         100_000_000,
			attack:        trade{who: "mallory_zenith______", height: 199, yes: true, amount: 90_000_000},
			lastBlockOnly: true,
		},
		{
			name:   "below the floor, an earlier holder on the same side",
			floor:  100_000_000,
			early:  []trade{{who: "alice_aurora________", height: 110, yes: true, amount: 20_000_000}},
			attack: trade{who: "mallory_zenith______", height: 199, yes: true, amount: 70_000_000},
		},
		{
			name:   "below the floor, an earlier holder on the other side",
			floor:  100_000_000,
			early:  []trade{{who: "alice_aurora________", height: 150, yes: true, amount: 20_000_000}},
			attack: trade{who: "mallory_zenith______", height: 199, yes: false, amount: 70_000_000},
		},
		{
			name:          "below a large floor, a large last-block trade",
			floor:         50_000_000_000,
			attack:        trade{who: "mallory_zenith______", height: 199, yes: true, amount: 2_000_000_000},
			lastBlockOnly: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initLedgerFixture(t)
			params, err := f.k.Params.Get(f.ctx)
			require.NoError(t, err)
			params.MinResolutionVolume = math.NewInt(tc.floor)
			require.NoError(t, f.k.Params.Set(f.ctx, params))

			creator := sdk.AccAddress([]byte("creator_phoenix_____"))
			f.ctx = f.ctx.WithBlockHeight(start)
			id := f.createMarket(t, creator, liquidity, duration)
			paidIn := math.NewInt(liquidity)

			holders := map[string]sdk.AccAddress{}
			for _, tr := range append(append([]trade{}, tc.early...), tc.attack) {
				addr := sdk.AccAddress([]byte(tr.who))
				holders[tr.who] = addr
				f.ctx = f.ctx.WithBlockHeight(tr.height)
				_, err := f.trade(t, addr, id, tr.yes, tr.amount)
				require.NoError(t, err)
				paidIn = paidIn.AddRaw(tr.amount)
			}

			// The price the old rule settled at: the final pools' own price.
			pre, err := f.k.Market.Get(f.ctx, id)
			require.NoError(t, err)
			spot, err := types.SettlementPriceYes(f.ctx, *pre.BValue,
				math.LegacyNewDecFromInt(*pre.PoolYes), math.LegacyNewDecFromInt(*pre.PoolNo))
			require.NoError(t, err)

			f.endBlock(t, start+duration)
			m, err := f.k.Market.Get(f.ctx, id)
			require.NoError(t, err)
			require.Equal(t, "RESOLVED_INVALID", m.Status)
			require.NotNil(t, m.SettlementPriceYes)
			require.False(t, m.SettlementPriceYes.Equal(spot), "settled at the final pool price %s", spot)
			if tc.lastBlockOnly {
				// One block of the 100-block window carries the moved price.
				half := math.LegacyMustNewDecFromStr("0.5")
				want := half.Add(spot.Sub(half).QuoInt64(duration))
				requireDecNear(t, want.String(), *m.SettlementPriceYes, "0.000000000001")
			}
			// The last-block trade weighs one block of the window, so the
			// settlement price stays far short of the price it moved to.
			if tc.attack.yes {
				require.True(t, m.SettlementPriceYes.LT(spot))
			} else {
				require.True(t, m.SettlementPriceYes.GT(spot))
			}
			f.requireSolvent(t)

			// Everybody redeems; the creator's residual was paid at resolution.
			paidOut := f.bank.get(creator, f.denom)
			for who, addr := range holders {
				_, err := f.ms.Redeem(f.ctx, &types.MsgRedeem{Creator: addr.String(), MarketId: id})
				require.NoError(t, err, who)
				paidOut = paidOut.Add(f.bank.get(addr, f.denom))
				f.requireSolvent(t)
			}

			// The attacker gets back less than the trade cost.
			got := f.bank.get(holders[tc.attack.who], f.denom)
			require.True(t, got.LT(math.NewInt(tc.attack.amount)),
				"last-block trade of %d redeemed for %s", tc.attack.amount, got)

			// Payouts are conserved: nothing is paid that was not paid in, and
			// what stays in the module is rounding dust.
			require.True(t, paidOut.LTE(paidIn), "paid out %s of %s", paidOut, paidIn)
			left := f.bank.get(modAddr(types.ModuleName), f.denom)
			require.Equal(t, paidIn.Sub(paidOut).String(), left.String())
			require.True(t, left.LT(math.NewInt(10)), "module keeps %s after every claim", left)

			// Nothing further is owed to the creator.
			_, err = f.ms.WithdrawLiquidity(f.ctx, &types.MsgWithdrawLiquidity{Creator: creator.String(), MarketId: id})
			require.ErrorContains(t, err, "No liquidity available")
		})
	}
}

// At the final pool price the same last-block trade is profitable: this pins
// the size of what the time-weighted settlement removes, on the 1,000 SPARK
// market of the review.
func TestLastBlockTradeProfitAtPoolPrice(t *testing.T) {
	f := initLedgerFixture(t)
	creator := sdk.AccAddress([]byte("creator_phoenix_____"))
	mallory := sdk.AccAddress([]byte("mallory_zenith______"))
	id := f.createMarket(t, creator, 1_000_000_000, 100)
	f.ctx = f.ctx.WithBlockHeight(199)
	shares, err := f.trade(t, mallory, id, true, 90_000_000)
	require.NoError(t, err)
	m, err := f.k.Market.Get(f.ctx, id)
	require.NoError(t, err)
	spot, err := types.SettlementPriceYes(f.ctx, *m.BValue,
		math.LegacyNewDecFromInt(*m.PoolYes), math.LegacyNewDecFromInt(*m.PoolNo))
	require.NoError(t, err)
	atSpot := spot.MulInt(shares).TruncateInt()
	atHalf := math.LegacyMustNewDecFromStr("0.5").MulInt(shares).TruncateInt()
	require.True(t, atSpot.GT(math.NewInt(90_000_000)), "pool-price redemption %s is a profit on 90 SPARK", atSpot)
	require.True(t, atHalf.LT(math.NewInt(90_000_000)), "time-weighted redemption %s is a loss on 90 SPARK", atHalf)
}

// min_resolution_volume has a compiled ceiling.
func TestMinResolutionVolumeCeiling(t *testing.T) {
	tests := []struct {
		name    string
		value   math.Int
		wantErr string
	}{
		{name: "zero", value: math.ZeroInt()},
		{name: "production default", value: math.NewInt(100_000_000)},
		{name: "at the ceiling", value: types.MaxMinResolutionVolume},
		{name: "above the ceiling", value: types.MaxMinResolutionVolume.AddRaw(1), wantErr: "compiled hard ceiling"},
		{name: "negative", value: math.NewInt(-1), wantErr: "cannot be negative"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := types.DefaultParams()
			p.MinResolutionVolume = tc.value
			err := p.Validate()
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
