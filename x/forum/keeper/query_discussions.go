package keeper

import (
	"context"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/forum/types"
)

// Discussions lists the live threads about a subject. A subject that is
// missing or withheld has no list: its threads stay in the forum but are
// not shown as its discussion.
func (q queryServer) Discussions(ctx context.Context, req *types.QueryDiscussionsRequest) (*types.QueryDiscussionsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if _, _, err := types.ParseSubject(req.Subject); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	resp := &types.QueryDiscussionsResponse{Pagination: &query.PageResponse{}}
	if !q.k.subjectVisible(ctx, req.Subject) {
		return resp, nil
	}

	managers := q.k.subjectManagers(ctx, req.Subject)
	pins, err := q.k.countedPins(ctx, req.Subject)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	pinned := make(map[uint64]bool, len(pins))
	for _, pin := range pins {
		post, err := q.k.Post.Get(ctx, pin.PostId)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		pinned[pin.PostId] = true
		thread, err := q.k.discussionThread(ctx, post, managers, true)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		resp.Pinned = append(resp.Pinned, thread)
	}

	// Hidden and archived threads keep their index entry (they may come
	// back) and are skipped here. The paginator counts only the threads it
	// keeps, so a page is full while live threads remain.
	threads, pageRes, err := query.CollectionFilteredPaginate(ctx, q.k.ThreadsBySubject, req.Pagination,
		func(key collections.Pair[string, uint64], _ collections.NoValue) (bool, error) {
			post, err := q.k.Post.Get(ctx, key.K2())
			if err != nil {
				return false, nil
			}
			return liveDiscussion(post, req.Subject), nil
		},
		func(key collections.Pair[string, uint64], _ collections.NoValue) (types.DiscussionThread, error) {
			post, err := q.k.Post.Get(ctx, key.K2())
			if err != nil {
				return types.DiscussionThread{}, err
			}
			return q.k.discussionThread(ctx, post, managers, pinned[post.PostId])
		},
		query.WithCollectionPaginationPairPrefix[string, uint64](req.Subject),
	)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	resp.Threads = threads
	resp.Pagination = pageRes
	return resp, nil
}
