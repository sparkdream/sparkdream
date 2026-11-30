package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/season/types"
)

// MigrateRetroRecipientShare is the v1 -> v2 migration.
// retro_reward_max_recipient_share is a new param, which decodes as unset on
// a running network (read as no cap); it sets the param to this build's
// default.
func (k Keeper) MigrateRetroRecipientShare(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// No stored params: nothing to migrate.
		return nil
	}
	if err != nil {
		return err
	}
	params.RetroRewardMaxRecipientShare = types.DefaultRetroRewardMaxRecipientShare
	params.RetroRewardMinStakersForFullFloor = types.DefaultRetroRewardMinStakersForFullFloor
	return k.Params.Set(ctx, params)
}

// MigrateSeasonRescale is part of the v1 -> v2 migration: it applies this
// build's season rescale, if the network has one (reptypes.SeasonRescale;
// the testnet moves from 7.5-day to five-week seasons). A no-op elsewhere.
func (k Keeper) MigrateSeasonRescale(ctx context.Context) error {
	rescale, ok := reptypes.SeasonRescaleForUpgrade()
	if !ok {
		return nil
	}
	return k.ApplySeasonRescale(ctx, rescale)
}

// ApplySeasonRescale writes the x/season side of a season rescale:
// season_duration_epochs, replaced only while the stored value is still the
// From value, so a duration governance already changed is kept.
//
// The param sizes the next season when it is created at the end of a
// transition. The season already running keeps its end block.
func (k Keeper) ApplySeasonRescale(ctx context.Context, r reptypes.SeasonRescale) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if r.ToSeasonDurationEpochs <= 0 || params.SeasonDurationEpochs != r.FromSeasonDurationEpochs {
		return nil
	}
	params.SeasonDurationEpochs = r.ToSeasonDurationEpochs
	// The longest a season can now run must still fit x/rep's alias dedup
	// horizon; a build that rescales without widening the horizon fails here
	// instead of storing params every later update would be refused against.
	if err := params.Validate(); err != nil {
		return err
	}
	return k.Params.Set(ctx, params)
}

// GetCurrentSeasonNumber returns the active season's number (0 if not set).
// Consumed optionally by x/forum for per-season curation caps.
func (k Keeper) GetCurrentSeasonNumber(ctx context.Context) (uint64, error) {
	season, err := k.Season.Get(ctx)
	if err != nil {
		return 0, err
	}
	return season.Number, nil
}
