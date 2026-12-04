package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/forum/types"
)

// PollVote returns one member's open vote on a member poll. The member is
// matched through every address they have held (key migration).
func (q queryServer) PollVote(ctx context.Context, req *types.QueryPollVoteRequest) (*types.QueryPollVoteResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if _, err := q.k.addressCodec.StringToBytes(req.Voter); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid voter address")
	}
	for _, addr := range q.k.allAddressesOf(ctx, req.Voter) {
		vote, err := q.k.PollVotes.Get(ctx, collections.Join(req.PostId, addr))
		if err == nil {
			return &types.QueryPollVoteResponse{Vote: vote}, nil
		}
		if !errors.Is(err, collections.ErrNotFound) {
			return nil, status.Error(codes.Internal, err.Error())
		}
	}
	return nil, status.Error(codes.NotFound, "no vote by this member on this poll")
}
