package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// InitiativesByStatus lists the initiatives in one status. It pages over the
// (status, id) index, so the cost is the page, not the initiative count.
func (q queryServer) InitiativesByStatus(ctx context.Context, req *types.QueryInitiativesByStatusRequest) (*types.QueryInitiativesByStatusResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if _, ok := types.InitiativeStatus_name[int32(req.Status)]; !ok {
		return nil, status.Errorf(codes.InvalidArgument, "unknown initiative status %d", int32(req.Status))
	}

	initiatives, pageRes, err := query.CollectionFilteredPaginate(
		ctx,
		q.k.InitiativesByStatus,
		req.Pagination,
		// An index entry whose initiative is gone is skipped, as
		// IterateInitiativesByStatuses does, so one stale entry never fails
		// a page.
		func(key collections.Pair[int32, uint64], _ collections.NoValue) (bool, error) {
			return q.k.Initiative.Has(ctx, key.K2())
		},
		func(key collections.Pair[int32, uint64], _ collections.NoValue) (types.Initiative, error) {
			return q.k.Initiative.Get(ctx, key.K2())
		},
		query.WithCollectionPaginationPairPrefix[int32, uint64](int32(req.Status)),
	)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &types.QueryInitiativesByStatusResponse{Initiatives: initiatives, Pagination: pageRes}, nil
}
