package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/rep/types"
)

// MigrateSeasonRescale is part of the v1 -> v2 migration: it applies this
// build's season rescale, if the network has one (types.SeasonRescale; the
// testnet moves from 7.5-day to five-week seasons). A no-op elsewhere.
func (k Keeper) MigrateSeasonRescale(ctx context.Context) error {
	rescale, ok := types.SeasonRescaleForUpgrade()
	if !ok {
		return nil
	}
	return k.ApplySeasonRescale(ctx, rescale)
}

// ApplySeasonRescale writes the x/rep side of a season rescale. Each value
// is replaced only while the stored one is still the From value: a network
// where governance already moved it keeps what governance chose.
//
// x/rep's season_duration_epochs sizes the seasonal staking pool's per-epoch
// slice (pool remaining / epochs remaining). Raising it during a season
// makes the slices of that season smaller, so part of its pool stays
// undistributed until the rollover re-initializes the pool; nothing is
// minted in excess. x/season's copy only takes effect when the next season
// is created.
func (k Keeper) ApplySeasonRescale(ctx context.Context, r types.SeasonRescale) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	changed := false
	if r.ToSeasonDurationEpochs > 0 && params.SeasonDurationEpochs == r.FromSeasonDurationEpochs {
		params.SeasonDurationEpochs = r.ToSeasonDurationEpochs
		changed = true
	}
	if r.ToInvitationAccountabilityEpochs > 0 && params.InvitationAccountabilityEpochs == r.FromInvitationAccountabilityEpochs {
		params.InvitationAccountabilityEpochs = r.ToInvitationAccountabilityEpochs
		changed = true
	}
	if r.ToTrustedMinSeasons > 0 && params.TrustLevelConfig.TrustedMinSeasons == r.FromTrustedMinSeasons {
		params.TrustLevelConfig.TrustedMinSeasons = r.ToTrustedMinSeasons
		changed = true
	}
	if !r.ToReputationDecayRate.IsNil() && !r.FromReputationDecayRate.IsNil() &&
		!params.ReputationDecayRate.IsNil() && params.ReputationDecayRate.Equal(r.FromReputationDecayRate) {
		params.ReputationDecayRate = r.ToReputationDecayRate
		changed = true
	}
	if !changed {
		return nil
	}
	if err := params.Validate(); err != nil {
		return err
	}
	if err := k.Params.Set(ctx, params); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).Logger().Info("season rescale applied to x/rep params",
		"season_duration_epochs", params.SeasonDurationEpochs,
		"invitation_accountability_epochs", params.InvitationAccountabilityEpochs,
		"trusted_min_seasons", params.TrustLevelConfig.TrustedMinSeasons,
		"reputation_decay_rate", params.ReputationDecayRate.String())
	return nil
}
