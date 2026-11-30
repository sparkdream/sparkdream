//go:build testnet

package testnet_test

import (
	"os"
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	reptypes "sparkdream/x/rep/types"
	seasontypes "sparkdream/x/season/types"
)

// The testnet moves from 7.5-day to five-week seasons in the
// forum-category-index upgrade (reptypes.SeasonRescale): the migrations take
// a running testnet from the old values to the new ones, and config.yml plus
// the testnet build's defaults give a fresh testnet the new ones directly.
// The two must agree, and the season they produce must fit the limit this
// build compiles in.
func TestSeasonRescaleMatchesTestnetConfig(t *testing.T) {
	rescale, ok := reptypes.SeasonRescaleForUpgrade()
	require.True(t, ok, "the testnet build carries a season rescale")

	// What the running testnet was launched with, and so what the migrations
	// expect to find.
	require.EqualValues(t, 75, rescale.FromSeasonDurationEpochs)
	require.EqualValues(t, 75, rescale.FromInvitationAccountabilityEpochs)
	require.EqualValues(t, 2, rescale.FromTrustedMinSeasons)
	require.True(t, rescale.FromReputationDecayRate.Equal(reptypes.DefaultParams().ReputationDecayRate),
		"the old rate is the code default the testnet never overrode")

	raw, err := os.ReadFile("config.yml")
	require.NoError(t, err)
	var cfg struct {
		Genesis struct {
			AppState struct {
				Rep struct {
					Params map[string]any `yaml:"params"`
				} `yaml:"rep"`
				Season struct {
					Season map[string]any `yaml:"season"`
					Params map[string]any `yaml:"params"`
				} `yaml:"season"`
			} `yaml:"app_state"`
		} `yaml:"genesis"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &cfg))
	rep, season := cfg.Genesis.AppState.Rep.Params, cfg.Genesis.AppState.Season.Params

	// A fresh testnet starts where the migrations leave a running one.
	const epochBlocks = int64(1440)
	require.Equal(t, "1440", rep["epoch_blocks"])
	require.Equal(t, "1440", season["epoch_blocks"])
	require.Equal(t, "350", rep["season_duration_epochs"])
	require.Equal(t, "350", season["season_duration_epochs"])
	require.EqualValues(t, 350, rescale.ToSeasonDurationEpochs)
	require.Equal(t, "350", rep["invitation_accountability_epochs"])
	require.Equal(t, rescale.ToSeasonDurationEpochs, rescale.ToInvitationAccountabilityEpochs)
	pinnedDecay, err := math.LegacyNewDecFromStr(rep["reputation_decay_rate"].(string))
	require.NoError(t, err)
	require.True(t, pinnedDecay.Equal(rescale.ToReputationDecayRate))
	trust := reptypes.DefaultParams().TrustLevelConfig
	require.Equal(t, rescale.ToTrustedMinSeasons, trust.TrustedMinSeasons)
	require.EqualValues(t, 1, trust.TrustedMinSeasons)
	require.EqualValues(t, 2, trust.CoreMinSeasons)
	// The genesis season ends one season after it starts.
	require.EqualValues(t, epochBlocks*rescale.ToSeasonDurationEpochs+1, cfg.Genesis.AppState.Season.Season["end_block"])

	// Five weeks at 6-second blocks.
	const blocksPerDay = 14400
	require.EqualValues(t, 35, rescale.ToSeasonDurationEpochs*epochBlocks/blocksPerDay)

	// About half of the reputation a member holds at the start of a season
	// is left at its end, as in production (0.995^150 = 0.47); the old rate
	// would leave under a fifth.
	kept := func(rate math.LegacyDec, epochs int64) math.LegacyDec {
		return math.LegacyOneDec().Sub(rate).Power(uint64(epochs))
	}
	newKept := kept(rescale.ToReputationDecayRate, rescale.ToSeasonDurationEpochs)
	require.True(t, newKept.GT(math.LegacyNewDecWithPrec(45, 2)) && newKept.LT(math.LegacyNewDecWithPrec(55, 2)), newKept.String())
	require.True(t, kept(rescale.FromReputationDecayRate, rescale.ToSeasonDurationEpochs).LT(math.LegacyNewDecWithPrec(20, 2)))

	// The testnet's x/season params with the new duration pass validation:
	// the longest a season can run (duration, transition, every extension
	// and abort grace period) fits the compiled alias horizon. The
	// production horizon of 240 epochs would refuse it.
	params := seasontypes.DefaultParams()
	params.EpochBlocks = epochBlocks
	params.SeasonDurationEpochs = rescale.ToSeasonDurationEpochs
	params.TransitionGracePeriod = 7200
	require.Equal(t, "7200", season["transition_grace_period"])
	require.NoError(t, params.Validate())
	longest := params.MaxSeasonLengthEpochs()
	require.EqualValues(t, 409, longest)
	require.LessOrEqual(t, longest, reptypes.AliasDedupHorizonEpochs)
	require.Greater(t, longest, int64(240))
}
