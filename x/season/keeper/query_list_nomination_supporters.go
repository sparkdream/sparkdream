package keeper

import (
	"context"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/season/types"
)

// ListNominationSupporters returns the members supporting a nomination, with
// whether each one's support counts.
func (q queryServer) ListNominationSupporters(ctx context.Context, req *types.QueryListNominationSupportersRequest) (*types.QueryListNominationSupportersResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if has, err := q.k.Nomination.Has(ctx, req.NominationId); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	} else if !has {
		return nil, status.Error(codes.NotFound, "nomination not found")
	}

	supporters, pageRes, err := query.CollectionPaginate(
		ctx,
		q.k.NominationSupport,
		req.Pagination,
		func(_ collections.Pair[uint64, string], sup types.NominationSupport) (types.NominationSupporter, error) {
			counted, err := q.k.supportCountsAll(ctx, sup)
			if err != nil {
				return types.NominationSupporter{}, err
			}
			return types.NominationSupporter{Support: sup, Counted: counted}, nil
		},
		query.WithCollectionPaginationPairPrefix[uint64, string](req.NominationId),
	)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &types.QueryListNominationSupportersResponse{Supporters: supporters, Pagination: pageRes}, nil
}
