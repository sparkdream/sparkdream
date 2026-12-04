package keeper

import (
	"context"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/forum/types"
)

// Polls lists member polls of one status in post id order
// (pagination.reverse for newest first). An unspecified status lists open
// polls.
func (q queryServer) Polls(ctx context.Context, req *types.QueryPollsRequest) (*types.QueryPollsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	pollStatus := req.Status
	if pollStatus == types.PollStatus_POLL_STATUS_UNSPECIFIED {
		pollStatus = types.PollStatus_POLL_STATUS_OPEN
	}
	if _, ok := types.PollStatus_name[int32(pollStatus)]; !ok {
		return nil, status.Error(codes.InvalidArgument, "unknown poll status")
	}

	polls, pageRes, err := query.CollectionPaginate(
		ctx,
		q.k.PollsByStatus,
		req.Pagination,
		func(key collections.Pair[uint64, uint64], _ collections.NoValue) (types.Poll, error) {
			poll, err := q.k.Polls.Get(ctx, key.K2())
			if err != nil {
				return types.Poll{}, err
			}
			return q.k.withholdPollOptions(ctx, poll), nil
		},
		query.WithCollectionPaginationPairPrefix[uint64, uint64](pollStatusIndexKey(pollStatus)),
	)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &types.QueryPollsResponse{Polls: polls, Pagination: pageRes}, nil
}
