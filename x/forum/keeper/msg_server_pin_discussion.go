package keeper

import (
	"context"

	errorsmod "cosmossdk.io/errors"

	"sparkdream/x/forum/types"
)

func (k msgServer) PinDiscussion(ctx context.Context, msg *types.MsgPinDiscussion) (*types.MsgPinDiscussionResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	if err := k.pinDiscussion(ctx, msg); err != nil {
		return nil, err
	}
	return &types.MsgPinDiscussionResponse{}, nil
}
