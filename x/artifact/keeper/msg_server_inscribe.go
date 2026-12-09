package keeper

import (
	"context"

	"sparkdream/x/artifact/types"
)

// Inscribe stores an image file on chain as an immutable Inscription and
// burns the per-byte fee (docs/x-artifact-spec.md §5.14).
func (k msgServer) Inscribe(ctx context.Context, msg *types.MsgInscribe) (*types.MsgInscribeResponse, error) {
	ins, err := k.inscribe(ctx, msg)
	if err != nil {
		return nil, err
	}
	return &types.MsgInscribeResponse{Id: ins.Id, Hash: ins.Hash, Fee: ins.Fee}, nil
}
