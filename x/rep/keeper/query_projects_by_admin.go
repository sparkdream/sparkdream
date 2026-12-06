package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ProjectsByAdmin lists the projects a member administers, or with invited
// set the ones they are invited to administer, under every address the
// member has used.
func (q queryServer) ProjectsByAdmin(ctx context.Context, req *types.QueryProjectsByAdminRequest) (*types.QueryProjectsByAdminResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if req.Admin == "" {
		return nil, status.Error(codes.InvalidArgument, "admin cannot be empty")
	}
	keep, err := projectFilter(req.Statuses, nil, types.ProjectOriginFilter_PROJECT_ORIGIN_FILTER_ANY)
	if err != nil {
		return nil, err
	}

	adminAddrs := q.k.AllAddressesOf(ctx, req.Admin)
	projects, err := q.collectProjects(ctx, func(p types.Project) bool {
		list := p.Admins
		if req.Invited {
			list = p.InvitedAdmins
		}
		for _, a := range list {
			if AddressesMatch(adminAddrs, a) {
				return keep(p)
			}
		}
		return false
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
	return &types.QueryProjectsByAdminResponse{Projects: page, Pagination: pageRes}, nil
}
