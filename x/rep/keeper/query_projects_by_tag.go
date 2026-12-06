package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ProjectsByTag lists the projects that carry a tag, matched exactly.
func (q queryServer) ProjectsByTag(ctx context.Context, req *types.QueryProjectsByTagRequest) (*types.QueryProjectsByTagResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if req.Tag == "" {
		return nil, status.Error(codes.InvalidArgument, "tag cannot be empty")
	}
	keep, err := projectFilter(req.Statuses, req.Categories, req.Origin)
	if err != nil {
		return nil, err
	}

	projects, err := q.collectProjects(ctx, func(p types.Project) bool {
		return hasTag(p.Tags, req.Tag) && keep(p)
	})
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	reverse := req.Pagination != nil && req.Pagination.Reverse
	if err := sortProjects(projects, req.SortBy, reverse); err != nil {
		return nil, err
	}
	page, pageRes, err := paginateSorted(projects, req.Pagination)
	if err != nil {
		return nil, err
	}

	return &types.QueryProjectsByTagResponse{Projects: page, Pagination: pageRes}, nil
}
