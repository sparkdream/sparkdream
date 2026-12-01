package keeper

import (
	"context"
	"errors"

	"sparkdream/x/commons/types"

	"cosmossdk.io/collections"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// GovTallyRecord returns the tally record of an x/gov proposal
// (gov_tally_record.go). A proposal tallied before the chain kept records
// has none.
func (q queryServer) GovTallyRecord(ctx context.Context, req *types.QueryGovTallyRecordRequest) (*types.QueryGovTallyRecordResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}

	record, err := q.k.GovTallyRecords.Get(ctx, req.ProposalId)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "no tally record for this proposal")
		}
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &types.QueryGovTallyRecordResponse{Record: record}, nil
}
