package types

import "cosmossdk.io/math"

// SeasonRescale is a change of season length that an upgrade applies on one
// network: the season duration and the values that only make sense relative
// to it. Each To value replaces the stored one only while the network still
// holds the matching From value, so a value governance already changed is
// left alone.
//
// Epoch counts are x/rep epochs. x/season keeps its own season_duration_epochs
// (the one that sizes the next season); x/rep's copy sizes the seasonal
// staking pool's per-epoch slice. Both migrations read this one record so the
// two copies move together.
type SeasonRescale struct {
	// Season duration, in both x/season and x/rep.
	FromSeasonDurationEpochs int64
	ToSeasonDurationEpochs   int64

	// The invitation accountability window is "one season" by convention.
	FromInvitationAccountabilityEpochs int64
	ToInvitationAccountabilityEpochs   int64

	// Seasons since joining required for TRUSTED.
	FromTrustedMinSeasons uint32
	ToTrustedMinSeasons   uint32

	// Reputation decay per epoch. It compounds over the season, so a longer
	// season at the same rate leaves much less of what was earned early.
	FromReputationDecayRate math.LegacyDec
	ToReputationDecayRate   math.LegacyDec
}

// SeasonRescaleForUpgrade returns the season rescale this build's network
// applies in the x/rep v1 -> v2 and x/season v1 -> v2 migrations, and false
// on a network whose season length does not change. Build-tagged: see
// getSeasonRescale in params_vals_*.go.
func SeasonRescaleForUpgrade() (SeasonRescale, bool) {
	return getSeasonRescale()
}
