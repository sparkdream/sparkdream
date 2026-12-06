package keeper

import (
	"context"
	"sparkdream/x/rep/types"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ProjectsByStatus lists the projects in one status. It pages over the
// (status, id) index, so the cost is the page, not the project count.
func (q queryServer) ProjectsByStatus(ctx context.Context, req *types.QueryProjectsByStatusRequest) (*types.QueryProjectsByStatusResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if _, ok := types.ProjectStatus_name[int32(req.Status)]; !ok {
		return nil, status.Errorf(codes.InvalidArgument, "unknown project status %d", int32(req.Status))
	}

	projects, pageRes, err := query.CollectionFilteredPaginate(
		ctx,
		q.k.ProjectsByStatus,
		req.Pagination,
		// An index entry whose project is gone is skipped, as
		// IterateProjectsByStatus does, so one stale entry never fails a page.
		func(key collections.Pair[int32, uint64], _ collections.NoValue) (bool, error) {
			return q.k.Project.Has(ctx, key.K2())
		},
		func(key collections.Pair[int32, uint64], _ collections.NoValue) (types.Project, error) {
			return q.k.Project.Get(ctx, key.K2())
		},
		query.WithCollectionPaginationPairPrefix[int32, uint64](int32(req.Status)),
	)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &types.QueryProjectsByStatusResponse{Projects: projects, Pagination: pageRes}, nil
}
