package keeper

import (
	"context"

	"sparkdream/x/forum/types"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Poll returns the member poll attached to a thread root. The options are
// withheld while the root is hidden.
func (q queryServer) Poll(ctx context.Context, req *types.QueryPollRequest) (*types.QueryPollResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	poll, ok, err := q.k.pollOf(ctx, req.PostId)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if !ok {
		return nil, status.Error(codes.NotFound, "the post has no poll")
	}
	return &types.QueryPollResponse{Poll: q.k.withholdPollOptions(ctx, poll)}, nil
}
