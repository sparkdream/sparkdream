package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/artifact/types"
)

func (q queryServer) InscriptionByHash(ctx context.Context, req *types.QueryInscriptionByHashRequest) (*types.QueryInscriptionByHashResponse, error) {
	if req == nil || req.Hash == "" {
		return nil, errInvalidRequest
	}
	id, err := q.k.InscriptionByHash.Get(ctx, req.Hash)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, status.Error(codes.NotFound, "inscription not found")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "internal error")
	}
	ins, err := q.k.getInscription(ctx, id)
	if err != nil {
		return nil, inscriptionNotFound(err)
	}
	return &types.QueryInscriptionByHashResponse{Inscription: ins}, nil
}
