package keeper

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"
)

// ContentRep returns the reputation the conviction stakes on a content item
// have earned its author this season, per tag: what a standing verdict
// against the content would take back.
func (q queryServer) ContentRep(ctx context.Context, req *types.QueryContentRepRequest) (*types.QueryContentRepResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	targetType := commontypes.Saturate[types.StakeTargetType](req.TargetType)
	if !types.IsContentConvictionType(targetType) {
		return nil, status.Errorf(codes.InvalidArgument, "target_type must be a content conviction type (4, 5, 6 or 11), got %d", req.TargetType)
	}

	record, _, err := q.k.GetContentRepRecord(ctx, targetType, req.TargetId)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &types.QueryContentRepResponse{Record: record, Total: record.Total()}, nil
}
