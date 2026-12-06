package keeper

import (
	"context"
	"slices"

	"sparkdream/x/rep/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ReviewBountiesByFunder lists a member's live contributions to review
// bounties, in initiative id order, with the reclaim status the
// per-initiative ReviewBounty query reports.
func (q queryServer) ReviewBountiesByFunder(ctx context.Context, req *types.QueryReviewBountiesByFunderRequest) (*types.QueryReviewBountiesByFunderResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if req.Funder == "" {
		return nil, status.Error(codes.InvalidArgument, "funder cannot be empty")
	}
	params, err := q.k.Params.Get(ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	height := sdk.UnwrapSDKContext(ctx).BlockHeight()

	// A contribution stays under the address that made it, so a migrated
	// member is matched under every address they have used.
	addrs := q.k.AllAddressesOf(ctx, req.Funder)
	var out []types.FundedReviewBounty
	err = q.k.ReviewBounty.Walk(ctx, nil, func(initiativeID uint64, record types.ReviewBounty) (bool, error) {
		for _, c := range record.Contributions {
			if !AddressesMatch(addrs, c.Funder) {
				continue
			}
			out = append(out, types.FundedReviewBounty{
				InitiativeId: initiativeID,
				Contribution: reviewBountyReclaimStatus(c, params.ReviewBountyReclaimDelay, record.Committed, height),
			})
		}
		return false, nil
	})
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	// paginateSorted pages the slice as given: the order is the caller's.
	if req.Pagination != nil && req.Pagination.Reverse {
		slices.Reverse(out)
	}
	page, pageRes, err := paginateSorted(out, req.Pagination)
	if err != nil {
		return nil, err
	}
	return &types.QueryReviewBountiesByFunderResponse{Bounties: page, Pagination: pageRes}, nil
}
