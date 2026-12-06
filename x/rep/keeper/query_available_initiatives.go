package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (q queryServer) AvailableInitiatives(ctx context.Context, req *types.QueryAvailableInitiativesRequest) (*types.QueryAvailableInitiativesResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	keep, err := initiativeFilter(nil, req.Tiers, req.Categories)
	if err != nil {
		return nil, err
	}

	// Available = status OPEN and not reserved for one member by a live
	// offer: exactly the set anyone qualified can still take.
	now := sdk.UnwrapSDKContext(ctx).BlockTime().Unix()
	//
	// Read through the (status, id) index, so the cost follows the number of
	// open initiatives, not the number ever created.
	var initiatives []types.Initiative
	err = q.k.IterateInitiativesByStatuses(ctx,
		[]types.InitiativeStatus{types.InitiativeStatus_INITIATIVE_STATUS_OPEN},
		func(_ uint64, ini types.Initiative) bool {
			if keep(ini) && !HasLiveOffer(ini, now) {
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

	return &types.QueryAvailableInitiativesResponse{
		Initiatives: page,
		Pagination:  pageRes,
	}, nil
}
