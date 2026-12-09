package keeper

import (
	"context"

	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/artifact/types"
)

func (q queryServer) Inscriptions(ctx context.Context, req *types.QueryInscriptionsRequest) (*types.QueryInscriptionsResponse, error) {
	if req == nil {
		return nil, errInvalidRequest
	}
	list, page, err := query.CollectionPaginate(ctx, q.k.Inscriptions, capPage(req.Pagination),
		func(_ uint64, ins types.Inscription) (types.Inscription, error) { return ins, nil })
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &types.QueryInscriptionsResponse{Inscriptions: list, Pagination: page}, nil
}
