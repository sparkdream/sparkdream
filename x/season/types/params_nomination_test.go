package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/season/types"
)

// The nomination params that came with one member, one voice: defaults,
// bounds, and the Operations Committee's reach over them.
func TestNominationParamDefaults(t *testing.T) {
	p := types.DefaultParams()
	require.NoError(t, p.Validate())
	require.Equal(t, types.DefaultRetroRewardMinSupporters, p.RetroRewardMinSupporters)
	require.Equal(t, types.DefaultXpNomination, p.XpNomination)
	// PROVISIONAL: nominating costs nothing, the trust level is the gate.
	require.Equal(t, uint32(1), p.NominationMinTrustLevel)
	require.NotEqual(t, types.LegacyNominationMinTrustLevel, p.NominationMinTrustLevel)

	op := types.DefaultSeasonOperationalParams()
	require.NoError(t, op.Validate())
	require.Equal(t, p.RetroRewardMinSupporters, op.RetroRewardMinSupporters)
	require.Equal(t, p.XpNomination, op.XpNomination)
	require.Equal(t, p.NominationMinTrustLevel, op.NominationMinTrustLevel)
}

func TestRetroRewardMinSupportersBounds(t *testing.T) {
	tests := []struct {
		name    string
		value   uint32
		wantErr bool
	}{
		{"zero would reward a nomination nobody backs", 0, true},
		{"one", 1, false},
		{"the compiled ceiling", types.MaxRetroRewardMinSupporters, false},
		{"above the ceiling", types.MaxRetroRewardMinSupporters + 1, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := types.DefaultParams()
			p.RetroRewardMinSupporters = tc.value
			op := types.DefaultSeasonOperationalParams()
			op.RetroRewardMinSupporters = tc.value
			if tc.wantErr {
				require.ErrorContains(t, p.Validate(), "retro_reward_min_supporters")
				require.ErrorContains(t, op.Validate(), "retro_reward_min_supporters")
				return
			}
			require.NoError(t, p.Validate())
			require.NoError(t, op.Validate())
		})
	}
}

// xp_nomination may be zero: that turns the XP off without touching the
// nominations.
func TestXpNominationMayBeZero(t *testing.T) {
	p := types.DefaultParams()
	p.XpNomination = 0
	require.NoError(t, p.Validate())
}

func TestOperationalParamsCarryNominationParams(t *testing.T) {
	p := types.DefaultParams()
	op := p.ExtractOperationalParams()
	op.RetroRewardMinSupporters = 7
	op.XpNomination = 11
	op.NominationMinTrustLevel = 2

	applied := p.ApplyOperationalParams(op)
	require.Equal(t, uint32(7), applied.RetroRewardMinSupporters)
	require.Equal(t, uint64(11), applied.XpNomination)
	require.Equal(t, uint32(2), applied.NominationMinTrustLevel)
	require.NoError(t, applied.Validate())

	// And back: what is applied is what a later extract reads.
	back := applied.ExtractOperationalParams()
	require.True(t, back.Equal(op))

	// The governance-only retro params are out of the committee's reach.
	require.True(t, applied.RetroRewardMaxRecipientShare.Equal(p.RetroRewardMaxRecipientShare))
	require.Equal(t, p.RetroRewardMinStakersForFullFloor, applied.RetroRewardMinStakersForFullFloor)
}
