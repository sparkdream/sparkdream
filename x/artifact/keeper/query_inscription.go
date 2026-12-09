package keeper

import (
	"context"

	"sparkdream/x/artifact/types"
)

func (q queryServer) Inscription(ctx context.Context, req *types.QueryInscriptionRequest) (*types.QueryInscriptionResponse, error) {
	if req == nil || req.Id == 0 {
		return nil, errInvalidRequest
	}
	ins, err := q.k.getInscription(ctx, req.Id)
	if err != nil {
		return nil, inscriptionNotFound(err)
	}
	return &types.QueryInscriptionResponse{Inscription: ins}, nil
}
