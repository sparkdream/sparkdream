package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// InitiativesOfferedTo lists the OPEN initiatives reserved for a member by
// an offer that has not lapsed: the work waiting for them to accept. Read
// through the status index, so the cost follows the open initiatives.
func (q queryServer) InitiativesOfferedTo(ctx context.Context, req *types.QueryInitiativesOfferedToRequest) (*types.QueryInitiativesOfferedToResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if req.Member == "" {
		return nil, status.Error(codes.InvalidArgument, "member cannot be empty")
	}

	now := sdk.UnwrapSDKContext(ctx).BlockTime().Unix()
	memberAddrs := q.k.AllAddressesOf(ctx, req.Member)
	var initiatives []types.Initiative
	err := q.k.IterateInitiativesByStatuses(ctx,
		[]types.InitiativeStatus{types.InitiativeStatus_INITIATIVE_STATUS_OPEN},
		func(_ uint64, ini types.Initiative) bool {
			if HasLiveOffer(ini, now) && AddressesMatch(memberAddrs, ini.OfferedTo) {
				initiatives = append(initiatives, ini)
			}
			return false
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
	return &types.QueryInitiativesOfferedToResponse{Initiatives: page, Pagination: pageRes}, nil
}
