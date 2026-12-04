package keeper

import (
	"context"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/forum/types"
)

// PollVotes lists the open votes stored for a member poll. A secret poll
// has none, and a closed poll's are pruned after the retention.
func (q queryServer) PollVotes(ctx context.Context, req *types.QueryPollVotesRequest) (*types.QueryPollVotesResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	votes, pageRes, err := query.CollectionPaginate(
		ctx,
		q.k.PollVotes,
		req.Pagination,
		func(_ collections.Pair[uint64, string], vote types.PollVote) (types.PollVote, error) {
			return vote, nil
		},
		query.WithCollectionPaginationPairPrefix[uint64, string](req.PostId),
	)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &types.QueryPollVotesResponse{Votes: votes, Pagination: pageRes}, nil
}
