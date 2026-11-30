package types_test

import (
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/types"
)

// The per-tier max_spark caps the treasury SPARK one initiative may carry.
// The defaults are set in SPARK terms: they rise with the tier and are
// deliberately no constant multiple of the DREAM max_budget, which would
// read as a DREAM price in SPARK.
func TestDefaultTierMaxSpark(t *testing.T) {
	p := types.DefaultParams()
	tiers := []struct {
		tier types.InitiativeTier
		cfg  types.TierConfig
		want int64
	}{
		{types.InitiativeTier_INITIATIVE_TIER_APPRENTICE, p.ApprenticeTier, 20_000_000},
		{types.InitiativeTier_INITIATIVE_TIER_STANDARD, p.StandardTier, 200_000_000},
		{types.InitiativeTier_INITIATIVE_TIER_EXPERT, p.ExpertTier, 1_200_000_000},
		{types.InitiativeTier_INITIATIVE_TIER_EPIC, p.EpicTier, 8_000_000_000},
	}
	ratios := map[string]bool{}
	prev := math.ZeroInt()
	for _, tc := range tiers {
		require.Equal(t, math.NewInt(tc.want), tc.cfg.MaxSpark, tc.tier.String())
		require.Equal(t, tc.cfg.MaxSpark, p.TierMaxSpark(tc.tier), tc.tier.String())
		require.True(t, tc.cfg.MaxSpark.GT(prev), "%s: the cap rises with the tier", tc.tier)
		prev = tc.cfg.MaxSpark
		ratios[math.LegacyNewDecFromInt(tc.cfg.MaxSpark).QuoInt(tc.cfg.MaxBudget).String()] = true
	}
	require.Len(t, ratios, len(tiers), "no two tiers share a SPARK-per-DREAM ratio")
	// The largest cap fits what an Operations Committee may spend per epoch
	// (10,000 SPARK at the x/commons bootstrap values).
	require.True(t, p.EpicTier.MaxSpark.LTE(math.NewInt(10_000_000_000)))
	require.NoError(t, p.Validate())
}

func TestTierMaxSparkValidation(t *testing.T) {
	// Unset (a record from before the field existed) is valid and reads as
	// zero: the tier carries no treasury SPARK.
	p := types.DefaultParams()
	p.StandardTier.MaxSpark = math.Int{}
	require.NoError(t, p.Validate())
	require.True(t, p.TierMaxSpark(types.InitiativeTier_INITIATIVE_TIER_STANDARD).IsZero())

	p = types.DefaultParams()
	p.EpicTier.MaxSpark = math.ZeroInt()
	require.NoError(t, p.Validate(), "zero switches treasury SPARK off for the tier")

	p = types.DefaultParams()
	p.ExpertTier.MaxSpark = math.NewInt(-1)
	require.ErrorContains(t, p.Validate(), "tier max spark")

	// An unknown tier has no cap to borrow.
	require.True(t, types.DefaultParams().TierMaxSpark(types.InitiativeTier(99)).IsZero())
}

func TestMinInitiativeSponsorshipValidation(t *testing.T) {
	p := types.DefaultParams()
	require.Equal(t, math.NewInt(1_000_000), p.MinInitiativeSponsorship, "1 SPARK")
	op := types.DefaultRepOperationalParams()
	require.Equal(t, p.MinInitiativeSponsorship, op.MinInitiativeSponsorship)

	for name, v := range map[string]math.Int{"unset": {}, "zero (sponsorship off)": math.ZeroInt()} {
		p = types.DefaultParams()
		p.MinInitiativeSponsorship = v
		require.NoError(t, p.Validate(), name)
	}
	// An operational update replaces every operational field, so it must
	// carry this one: a message built without it would otherwise switch
	// sponsorship off. An explicit zero is still how it is switched off.
	op = types.DefaultRepOperationalParams()
	op.MinInitiativeSponsorship = math.ZeroInt()
	require.NoError(t, op.Validate(), "explicit zero")
	op = types.DefaultRepOperationalParams()
	op.MinInitiativeSponsorship = math.Int{}
	require.ErrorContains(t, op.Validate(), "min_initiative_sponsorship must be set")

	// min_appeals_for_accuracy divides in the reward distributions: zero is
	// refused in both views.
	p = types.DefaultParams()
	p.MinAppealsForAccuracy = 0
	require.ErrorContains(t, p.Validate(), "min appeals for accuracy")
	op = types.DefaultRepOperationalParams()
	op.MinAppealsForAccuracy = 0
	require.ErrorContains(t, op.Validate(), "min appeals for accuracy")

	p = types.DefaultParams()
	p.MinInitiativeSponsorship = math.NewInt(-1)
	require.ErrorContains(t, p.Validate(), "min initiative sponsorship")
	op = types.DefaultRepOperationalParams()
	op.MinInitiativeSponsorship = math.NewInt(-1)
	require.ErrorContains(t, op.Validate(), "min initiative sponsorship")

	// The operational view carries the value both ways.
	p = types.DefaultParams()
	op = p.ExtractOperationalParams()
	op.MinInitiativeSponsorship = math.NewInt(5_000_000)
	applied := p.ApplyOperationalParams(op)
	require.Equal(t, math.NewInt(5_000_000), applied.MinInitiativeSponsorship)
	require.Equal(t, math.NewInt(5_000_000), applied.ExtractOperationalParams().MinInitiativeSponsorship)
}
