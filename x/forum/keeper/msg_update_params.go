package keeper

import (
	"bytes"
	"context"

	errorsmod "cosmossdk.io/errors"

	"sparkdream/x/forum/types"
)

func (k msgServer) UpdateParams(ctx context.Context, req *types.MsgUpdateParams) (*types.MsgUpdateParamsResponse, error) {
	authority, err := k.addressCodec.StringToBytes(req.Authority)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid authority address")
	}

	if !bytes.Equal(k.GetAuthority(), authority) {
		expectedAuthorityStr, _ := k.addressCodec.BytesToString(k.GetAuthority())
		return nil, errorsmod.Wrapf(types.ErrInvalidSigner, "invalid authority; expected %s, got %s", expectedAuthorityStr, req.Authority)
	}

	if err := req.Params.Validate(); err != nil {
		return nil, err
	}

	if err := k.Params.Set(ctx, req.Params); err != nil {
		return nil, err
	}

	// The sentinel's BondedRoleConfig in x/rep is a projection of these
	// params; max_sentinel_bond and sentinel_inactivity_unbond_epochs can
	// only change here.
	if err := k.SyncSentinelBondedRoleConfig(ctx, req.Params); err != nil {
		return nil, errorsmod.Wrap(err, "failed to sync sentinel bonded role config")
	}

	return &types.MsgUpdateParamsResponse{}, nil
}
