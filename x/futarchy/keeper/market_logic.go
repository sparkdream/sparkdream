package keeper

import (
	"fmt"
	"sparkdream/x/futarchy/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

// CreateMarketInternal allows other modules to create markets programmatically.
func (k Keeper) CreateMarketInternal(ctx sdk.Context, creator sdk.AccAddress, symbol string, question string, durationBlocks int64, redemptionBlocks int64, liquidity sdk.Coin) (uint64, error) {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return 0, err
	}

	// Validate liquidity meets minimum
	if liquidity.Amount.LT(params.MinLiquidity) {
		return 0, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest,
			"liquidity %s is below minimum %s", liquidity.Amount.String(), params.MinLiquidity.String())
	}

	// Validate duration
	if durationBlocks <= 0 {
		return 0, types.ErrInvalidDuration
	}
	if durationBlocks > params.MaxDuration {
		return 0, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest,
			"duration %d exceeds maximum %d", durationBlocks, params.MaxDuration)
	}

	// Validate redemption delay
	if redemptionBlocks < 0 {
		return 0, errorsmod.Wrap(sdkerrors.ErrInvalidRequest, "redemption_blocks must be non-negative")
	}
	if redemptionBlocks > params.MaxRedemptionDelay {
		return 0, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest,
			"redemption delay %d exceeds maximum %d", redemptionBlocks, params.MaxRedemptionDelay)
	}

	// 1. Transfer Subsidy (Creator -> Module)
	// For x/commons, 'creator' will be the x/commons Module Account
	if err := k.bankKeeper.SendCoinsFromAccountToModule(ctx, creator, types.ModuleName, sdk.NewCoins(liquidity)); err != nil {
		return 0, err
	}

	// 2. Calculate b (LMSR Constant)
	// b = L / ln(2) with ln(2) at full LegacyDec precision, so the initial
	// cost b*ln(2) equals the deposited subsidy to rounding (FUT-05).
	amountDec := math.LegacyNewDecFromInt(liquidity.Amount)
	bValue := amountDec.Quo(types.Ln2)

	// 3. Generate ID
	id, err := k.MarketSeq.Next(ctx)
	if err != nil {
		return 0, err
	}

	// 4. Initialize Market
	endBlock := ctx.BlockHeight() + durationBlocks
	// SECURITY: Use separate variables for each pool to avoid shared pointer aliasing.
	// If both PoolYes and PoolNo pointed to the same math.Int, mutating one would mutate both.
	poolYes := math.ZeroInt()
	poolNo := math.ZeroInt()
	liqWithdrawn := math.ZeroInt()
	twapAcc := math.LegacyZeroDec()

	minResVol := params.MinResolutionVolume
	if minResVol.IsNil() {
		minResVol = math.ZeroInt()
	}

	market := types.Market{
		Index:            id,
		Denom:            liquidity.Denom,
		Creator:          creator.String(),
		Symbol:           symbol,
		Question:         question,
		EndBlock:         endBlock,
		RedemptionBlocks: redemptionBlocks,
		ResolutionHeight: 0,

		BValue:             &bValue,
		PoolYes:            &poolYes,
		PoolNo:             &poolNo,
		MinTick:            &params.DefaultMinTick,
		Status:             "ACTIVE",
		InitialLiquidity:   &liquidity.Amount,
		LiquidityWithdrawn: &liqWithdrawn,

		// FUT-01: the resolution price is time-weighted from creation, with
		// warmup start and minimum resolution volume snapshotted at creation so
		// upgrades and mid-market param changes never skew live markets.
		TwapAccumulator:     &twapAcc,
		TwapLastHeight:      ctx.BlockHeight(),
		StartHeight:         ctx.BlockHeight(),
		TotalVolume:         math.ZeroInt(),
		MinResolutionVolume: minResVol,
	}
	market.TwapStartHeight = twapWindowStart(market, params.TwapWarmupBps)

	// 5. Save Market
	if err := k.Market.Set(ctx, id, market); err != nil {
		return 0, err
	}

	// 6. Add to Active Index (So it resolves automatically)
	if err := k.ActiveMarkets.Set(ctx, collections.Join(endBlock, id)); err != nil {
		return 0, err
	}

	// 7. Emit Event
	ctx.EventManager().EmitEvent(
		sdk.NewEvent(
			"market_created",
			sdk.NewAttribute("market_id", fmt.Sprintf("%d", id)),
			sdk.NewAttribute("creator", creator.String()),
			sdk.NewAttribute("symbol", symbol),
			sdk.NewAttribute("liquidity", liquidity.String()),
		),
	)

	return id, nil
}

// SetMarketTargetGroupPolicy tags a Confidence Vote governance market with its
// target council/group policy address so Trade can block members of that
// council from self-trading in their own confidence vote market.
func (k Keeper) SetMarketTargetGroupPolicy(ctx sdk.Context, marketID uint64, policyAddr string) error {
	market, err := k.Market.Get(ctx, marketID)
	if err != nil {
		return err
	}
	market.TargetGroupPolicy = policyAddr
	return k.Market.Set(ctx, marketID, market)
}
