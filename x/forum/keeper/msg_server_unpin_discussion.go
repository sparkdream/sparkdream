package keeper

import (
	"context"

	errorsmod "cosmossdk.io/errors"

	"sparkdream/x/forum/types"
)

func (k msgServer) UnpinDiscussion(ctx context.Context, msg *types.MsgUnpinDiscussion) (*types.MsgUnpinDiscussionResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	if err := k.unpinDiscussion(ctx, msg); err != nil {
		return nil, err
	}
	return &types.MsgUnpinDiscussionResponse{}, nil
}
