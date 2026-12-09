package keeper

import (
	"context"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/artifact/types"
)

// InscriptionBody is the only query that returns an inscription's bytes.
// The chain keeps every inscription for good; withheld = true with no data
// means this node's operator does not serve the file (takedown.go).
func (q queryServer) InscriptionBody(ctx context.Context, req *types.QueryInscriptionBodyRequest) (*types.QueryInscriptionBodyResponse, error) {
	if req == nil || req.Id == 0 {
		return nil, errInvalidRequest
	}
	ins, err := q.k.getInscription(ctx, req.Id)
	if err != nil {
		return nil, inscriptionNotFound(err)
	}
	resp := &types.QueryInscriptionBodyResponse{ContentType: ins.ContentType, Hash: ins.Hash}
	withheld, reloadErr := q.k.late.takedown.withholds(ins.Hash)
	if reloadErr != nil {
		sdk.UnwrapSDKContext(ctx).Logger().Error("inscription takedown file could not be read again; the last list stays in force", "err", reloadErr)
	}
	if withheld {
		resp.Withheld = true
		return resp, nil
	}
	data, err := q.k.InscriptionData.Get(ctx, req.Id)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	resp.Data = data
	return resp, nil
}
