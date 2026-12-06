package keeper

import (
	"context"

	"sparkdream/x/rep/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// InitiativeSponsorship returns the SPARK sponsors escrowed against an
// initiative and, per sponsor, when it becomes reclaimable.
func (q queryServer) InitiativeSponsorship(ctx context.Context, req *types.QueryInitiativeSponsorshipRequest) (*types.QueryInitiativeSponsorshipResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	sponsorship := q.k.GetInitiativeSponsorship(ctx, req.InitiativeId)

	params, err := q.k.Params.Get(ctx)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	open := false
	if initiative, gErr := q.k.GetInitiative(ctx, req.InitiativeId); gErr == nil {
		open = initiative.Status == types.InitiativeStatus_INITIATIVE_STATUS_OPEN
	}
	height := sdk.UnwrapSDKContext(ctx).BlockHeight()

	statuses := make([]types.SponsorshipReclaimStatus, 0, len(sponsorship.Contributions))
	for _, c := range sponsorship.Contributions {
		statuses = append(statuses, sponsorshipReclaimStatus(c, params.InitiativeBountyReclaimDelay, open, height))
	}

	return &types.QueryInitiativeSponsorshipResponse{Sponsorship: sponsorship, ReclaimStatus: statuses}, nil
}
