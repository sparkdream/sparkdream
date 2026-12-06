package keeper

import (
	"context"

	errorsmod "cosmossdk.io/errors"

	"sparkdream/x/forum/types"
)

func (k msgServer) SetThreadSubjects(ctx context.Context, msg *types.MsgSetThreadSubjects) (*types.MsgSetThreadSubjectsResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	if err := k.setThreadSubjects(ctx, msg); err != nil {
		return nil, err
	}
	return &types.MsgSetThreadSubjectsResponse{}, nil
}
