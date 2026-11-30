package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"sparkdream/x/futarchy/types"
)

// MigrateV1ToV2 sets the new min_resolution_volume and twap_warmup_bps params
// to this build's defaults and backfills zero TotalVolume on any stored market.
func (k Keeper) MigrateV1ToV2(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	if err == nil {
		defaults := types.DefaultParams()
		params.MinResolutionVolume = defaults.MinResolutionVolume
		params.TwapWarmupBps = defaults.TwapWarmupBps
		if err := k.Params.Set(ctx, params); err != nil {
			return err
		}
	}
	var toUpdate []types.Market
	if err := k.Market.Walk(ctx, nil, func(_ uint64, m types.Market) (bool, error) {
		changed := false
		if m.TotalVolume.IsNil() {
			m.TotalVolume = math.ZeroInt()
			changed = true
		}
		// Pre-v2 markets already accumulated TWAP from StartHeight and never
		// tracked TotalVolume, so snapshot TwapStartHeight = StartHeight and
		// MinResolutionVolume = 0 to exempt live pre-upgrade markets from both.
		if m.TwapStartHeight == 0 && m.StartHeight > 0 {
			m.TwapStartHeight = m.StartHeight
			changed = true
		}
		if m.MinResolutionVolume.IsNil() {
			m.MinResolutionVolume = math.ZeroInt()
			changed = true
		}
		if changed {
			toUpdate = append(toUpdate, m)
		}
		return false, nil
	}); err != nil {
		return err
	}
	for _, m := range toUpdate {
		if err := k.Market.Set(ctx, m.Index, m); err != nil {
			return err
		}
	}
	return nil
}
