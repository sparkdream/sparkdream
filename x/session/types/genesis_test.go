package types_test

import (
	"testing"
	"time"

	"sparkdream/x/session/types"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
)

func TestGenesisState_Validate(t *testing.T) {
	tests := []struct {
		desc     string
		genState *types.GenesisState
		valid    bool
	}{
		{
			desc:     "default is valid",
			genState: types.DefaultGenesis(),
			valid:    true,
		},
		{
			desc:     "empty genesis state is invalid",
			genState: &types.GenesisState{},
			valid:    false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.desc, func(t *testing.T) {
			err := tc.genState.Validate()
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

// session_budget_usages must name each session-key grant of the genesis at
// most once, with non-negative amounts.
func TestGenesisState_ValidateSessionBudgetUsages(t *testing.T) {
	granter := sdk.AccAddress([]byte("phoenix_granter______")).String()
	hotKey := sdk.AccAddress([]byte("aurora_hot_key_______")).String()
	payee := sdk.AccAddress([]byte("zenith_payee_________")).String()
	expires := time.Unix(2_000_000_000, 0).UTC()

	// Grant 1 is a session key, grant 2 a recurring pull.
	base := func() *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.GrantSeq = 2
		gs.Grants = []types.Grant{
			{
				Id: 1, Granter: granter, Grantee: hotKey,
				Type:      types.GrantType_GRANT_TYPE_SESSION_KEY,
				Status:    types.GrantStatus_GRANT_STATUS_ACTIVE,
				ExpiresAt: expires,
				Payload: &types.Grant_SessionKey{SessionKey: &types.SessionKeyPayload{
					AllowedMsgTypes: []string{"/sparkdream.blog.v1.MsgCreatePost"},
					SpendLimit:      sdk.NewInt64Coin("uspark", 1_000_000),
					Spent:           sdk.NewInt64Coin("uspark", 0),
					MaxSparkTotal:   math.NewInt(100),
					MaxDreamTotal:   math.NewInt(100),
				}},
			},
			{
				Id: 2, Granter: granter, Grantee: payee,
				Type:      types.GrantType_GRANT_TYPE_RECURRING_PULL,
				Status:    types.GrantStatus_GRANT_STATUS_ACTIVE,
				ExpiresAt: expires,
				Payload: &types.Grant_RecurringPull{RecurringPull: &types.RecurringPullPayload{
					AmountPerPeriod: sdk.NewInt64Coin("uspark", 1_000_000), PeriodSeconds: 86_400,
				}},
			},
		}
		return gs
	}
	usage := func(id uint64, spark, dream math.Int) types.SessionBudgetUsageEntry {
		return types.SessionBudgetUsageEntry{GrantId: id, SparkSpent: spark, DreamSpent: dream}
	}

	tests := []struct {
		name    string
		usages  []types.SessionBudgetUsageEntry
		wantErr string
	}{
		{name: "no usage entries"},
		{name: "one entry for the session key", usages: []types.SessionBudgetUsageEntry{usage(1, math.NewInt(40), math.NewInt(0))}},
		{name: "zero amounts are valid", usages: []types.SessionBudgetUsageEntry{usage(1, math.ZeroInt(), math.ZeroInt())}},
		{
			name:    "duplicate grant id",
			usages:  []types.SessionBudgetUsageEntry{usage(1, math.NewInt(1), math.NewInt(1)), usage(1, math.NewInt(2), math.NewInt(2))},
			wantErr: "duplicate grant 1",
		},
		{
			name:    "grant not in genesis",
			usages:  []types.SessionBudgetUsageEntry{usage(7, math.NewInt(1), math.NewInt(1))},
			wantErr: "grant 7 is not a session key in genesis",
		},
		{
			name:    "grant of another type",
			usages:  []types.SessionBudgetUsageEntry{usage(2, math.NewInt(1), math.NewInt(1))},
			wantErr: "grant 2 is not a session key in genesis",
		},
		{
			name:    "negative spark_spent",
			usages:  []types.SessionBudgetUsageEntry{usage(1, math.NewInt(-1), math.ZeroInt())},
			wantErr: "invalid spark_spent",
		},
		{
			name:    "negative dream_spent",
			usages:  []types.SessionBudgetUsageEntry{usage(1, math.ZeroInt(), math.NewInt(-5))},
			wantErr: "invalid dream_spent",
		},
		{
			name:    "unset spark_spent",
			usages:  []types.SessionBudgetUsageEntry{{GrantId: 1, DreamSpent: math.ZeroInt()}},
			wantErr: "invalid spark_spent",
		},
		{
			name:    "unset dream_spent",
			usages:  []types.SessionBudgetUsageEntry{{GrantId: 1, SparkSpent: math.ZeroInt()}},
			wantErr: "invalid dream_spent",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gs := base()
			gs.SessionBudgetUsages = tc.usages
			err := gs.Validate()
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
