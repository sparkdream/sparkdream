package keeper

import (
	"context"
	"slices"

	"sparkdream/x/rep/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// InitiativeSponsorshipsBySponsor lists the live SPARK sponsorships of a
// member or group policy, in initiative id order, with the reclaim status the
// per-initiative InitiativeSponsorship query reports.
func (q queryServer) InitiativeSponsorshipsBySponsor(ctx context.Context, req *types.QueryInitiativeSponsorshipsBySponsorRequest) (*types.QueryInitiativeSponsorshipsBySponsorResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if req.Sponsor == "" {
		return nil, status.Error(codes.InvalidArgument, "sponsor cannot be empty")
	}
	params, err := q.k.Params.Get(ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	height := sdk.UnwrapSDKContext(ctx).BlockHeight()

	// A contribution stays under the address that made it, so a migrated
	// member is matched under every address they have used.
	addrs := q.k.AllAddressesOf(ctx, req.Sponsor)
	var out []types.SponsoredInitiative
	err = q.k.InitiativeSponsorship.Walk(ctx, nil, func(initiativeID uint64, record types.InitiativeSponsorship) (bool, error) {
		read, open := false, false
		for _, c := range record.Contributions {
			if !AddressesMatch(addrs, c.Sponsor) {
				continue
			}
			// One initiative read per record, however many contributions
			// of the member it holds.
			if !read {
				read = true
				if initiative, gErr := q.k.GetInitiative(ctx, initiativeID); gErr == nil {
					open = initiative.Status == types.InitiativeStatus_INITIATIVE_STATUS_OPEN
				}
			}
			out = append(out, types.SponsoredInitiative{
				InitiativeId: initiativeID,
				Contribution: sponsorshipReclaimStatus(c, params.InitiativeBountyReclaimDelay, open, height),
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
	return &types.QueryInitiativeSponsorshipsBySponsorResponse{Sponsorships: page, Pagination: pageRes}, nil
}
