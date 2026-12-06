package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// InitiativesByTag lists the initiatives that carry a tag. The tag is matched
// exactly against the initiative's own tags, not its project's.
func (q queryServer) InitiativesByTag(ctx context.Context, req *types.QueryInitiativesByTagRequest) (*types.QueryInitiativesByTagResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if req.Tag == "" {
		return nil, status.Error(codes.InvalidArgument, "tag cannot be empty")
	}
	keep, err := initiativeFilter(req.Statuses, req.Tiers, req.Categories)
	if err != nil {
		return nil, err
	}

	initiatives, err := q.collectInitiatives(ctx, func(ini types.Initiative) bool {
		return hasTag(ini.Tags, req.Tag) && keep(ini)
	})
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	reverse := req.Pagination != nil && req.Pagination.Reverse
	if err := sortInitiatives(initiatives, req.SortBy, reverse); err != nil {
		return nil, err
	}
	page, pageRes, err := paginateSorted(initiatives, req.Pagination)
	if err != nil {
		return nil, err
	}

	return &types.QueryInitiativesByTagResponse{Initiatives: page, Pagination: pageRes}, nil
}
