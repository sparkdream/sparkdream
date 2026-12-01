package keeper_test

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/commons/keeper"
	"sparkdream/x/commons/types"
)

func TestMsgUpdateParams(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)

	// The prefix is global: put it back, or every test that runs after this
	// one builds addresses the keeper's "cosmos" codec refuses.
	config := sdk.GetConfig()
	prevAcc, prevPub := config.GetBech32AccountAddrPrefix(), config.GetBech32AccountPubPrefix()
	config.SetBech32PrefixForAccount("sprkdrm", "sprkdrmpub")
	t.Cleanup(func() { config.SetBech32PrefixForAccount(prevAcc, prevPub) })

	// 1. Setup Valid Params
	// We must override the default empty address to pass Validate()
	params := types.DefaultParams()
	params.ProposalFee = "50000000uspark"

	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	// Get the Governance Module Address (The Authority)
	authorityStr, err := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	require.NoError(t, err)

	testCases := []struct {
		name      string
		input     *types.MsgUpdateParams
		expErr    bool
		expErrMsg string
	}{
		{
			name: "invalid authority",
			input: &types.MsgUpdateParams{
				Authority: "invalid",
				Params:    params,
			},
			expErr:    true,
			expErrMsg: "invalid authority",
		},
		{
			name: "valid params update",
			input: &types.MsgUpdateParams{
				Authority: authorityStr,
				Params:    params,
			},
			expErr: false,
		},
		{
			name: "all good",
			input: &types.MsgUpdateParams{
				Authority: authorityStr,
				Params:    params,
			},
			expErr: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ms.UpdateParams(f.ctx, tc.input)

			if tc.expErr {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.expErrMsg)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
