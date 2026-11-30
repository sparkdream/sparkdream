package types_test

import (
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/types"
)

func TestValidateRoleBondLimits(t *testing.T) {
	min := math.NewInt(500)
	tests := []struct {
		name    string
		max     string
		epochs  uint64
		wantErr bool
	}{
		{"unset means no cap", "", 0, false},
		{"zero means no cap", "0", 0, false},
		{"cap equal to the minimum", "500", 30, false},
		{"cap above the minimum", "2500", 30, false},
		{"cap below the minimum", "499", 0, true},
		{"negative cap", "-1", 0, true},
		{"not a number", "lots", 0, true},
		{"idle window at the bound", "0", types.MaxRoleInactivityUnbondEpochs, false},
		{"idle window past the bound", "0", types.MaxRoleInactivityUnbondEpochs + 1, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := types.ValidateRoleBondLimits("role", tc.max, min, tc.epochs)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestMigratedMaxRoleBond(t *testing.T) {
	// The default stands when it covers the network's minimum bond.
	require.Equal(t, "2500", types.MigratedMaxRoleBond("2500", math.NewInt(500)))
	// A network that raised its minimum above the default keeps the role
	// holdable: five times the minimum.
	require.Equal(t, "15000", types.MigratedMaxRoleBond("2500", math.NewInt(3000)))
	// No cap stays no cap.
	require.Equal(t, "0", types.MigratedMaxRoleBond("0", math.NewInt(3000)))
}
