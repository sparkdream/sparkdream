package types_test

import (
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/types"
)

func TestValidateEconomicLimits(t *testing.T) {
	dec := math.LegacyMustNewDecFromStr
	ok := func(cap int64, share, newW, provW string) error {
		return types.ValidateEconomicLimits(math.NewInt(cap), dec(share), dec(newW), dec(provW))
	}
	require.NoError(t, ok(0, "0", "1", "1"), "everything off")
	require.NoError(t, ok(25_000_000, "0.15", "0.25", "0.5"))
	require.Error(t, ok(-1, "0.15", "0.25", "0.5"))
	require.Error(t, ok(0, "1.01", "0.25", "0.5"))
	require.Error(t, ok(0, "-0.1", "0.25", "0.5"))
	require.Error(t, ok(0, "0.15", "0", "0.5"), "a zero weight would shut new members out")
	require.Error(t, ok(0, "0.15", "0.25", "1.5"))
	require.Error(t, ok(0, "0.15", "0.6", "0.5"), "NEW must not outweigh PROVISIONAL")
	// Unset (params stored before the fields existed) is valid and reads as
	// the limit being off.
	require.NoError(t, types.ValidateEconomicLimits(math.Int{}, math.LegacyDec{}, math.LegacyDec{}, math.LegacyDec{}))
	require.NoError(t, types.ValidateEconomicLimits(math.Int{}, dec("0.15"), dec("0.25"), math.LegacyDec{}))
	// An unset NEW weight reads as 1, which may not exceed PROVISIONAL.
	require.Error(t, types.ValidateEconomicLimits(math.ZeroInt(), dec("0.15"), math.LegacyDec{}, dec("0.5")))
}

// The production values pass validation and keep one EPIC initiative within
// a member's share of the default season cap.
func TestProductionEconomicLimits(t *testing.T) {
	require.NoError(t, types.ValidateEconomicLimits(
		types.ProductionMaxRoleRewardPerHolderPerEpoch,
		types.DefaultMaxMemberInitiativeRewardShare,
		types.ProductionNewMemberExternalConvictionWeight,
		types.ProductionProvisionalMemberExternalConvictionWeight))

	p := types.DefaultParams()
	limit, capped := p.MemberInitiativeRewardCap()
	require.True(t, capped)
	require.True(t, limit.GTE(p.EpicTier.MaxBudget), "an EPIC initiative must fit in one member's share: %s < %s", limit, p.EpicTier.MaxBudget)
}

func TestRoleRewardHolderCap(t *testing.T) {
	p := types.DefaultParams()
	p.EpochBlocks = 14400

	p.MaxRoleRewardPerHolderPerEpoch = math.ZeroInt()
	_, capped := p.RoleRewardHolderCap(14400)
	require.False(t, capped)
	require.Equal(t, "999", p.CapRoleReward(math.NewInt(999), 14400).String())

	p.MaxRoleRewardPerHolderPerEpoch = math.NewInt(25_000_000)
	limit, capped := p.RoleRewardHolderCap(14400)
	require.True(t, capped)
	require.Equal(t, "25000000", limit.String())
	// A role paid weekly is allowed seven epochs' worth per payout.
	limit, _ = p.RoleRewardHolderCap(100800)
	require.Equal(t, "175000000", limit.String())
	require.Equal(t, "25000000", p.CapRoleReward(math.NewInt(40_000_000), 14400).String())
	require.Equal(t, "10", p.CapRoleReward(math.NewInt(10), 14400).String())
}

func TestExternalConvictionWeight(t *testing.T) {
	p := types.DefaultParams()
	p.NewMemberExternalConvictionWeight = math.LegacyNewDecWithPrec(25, 2)
	p.ProvisionalMemberExternalConvictionWeight = math.LegacyNewDecWithPrec(5, 1)
	require.Equal(t, "0.250000000000000000", p.ExternalConvictionWeight(types.TrustLevel_TRUST_LEVEL_NEW).String())
	require.Equal(t, "0.500000000000000000", p.ExternalConvictionWeight(types.TrustLevel_TRUST_LEVEL_PROVISIONAL).String())
	require.True(t, p.ExternalConvictionWeight(types.TrustLevel_TRUST_LEVEL_ESTABLISHED).Equal(math.LegacyOneDec()))
	require.True(t, p.ExternalConvictionWeight(types.TrustLevel_TRUST_LEVEL_TRUSTED).Equal(math.LegacyOneDec()))

	// Params stored before the fields existed decode as unset: full weight.
	p.NewMemberExternalConvictionWeight = math.LegacyDec{}
	require.True(t, p.ExternalConvictionWeight(types.TrustLevel_TRUST_LEVEL_NEW).Equal(math.LegacyOneDec()))
}
