package keeper

import (
	"context"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/artifact/types"
)

func (q queryServer) InscriptionsByInscriber(ctx context.Context, req *types.QueryInscriptionsByInscriberRequest) (*types.QueryInscriptionsByInscriberResponse, error) {
	if req == nil || req.Inscriber == "" {
		return nil, errInvalidRequest
	}
	// Inscriptions stay under the address that made them; a migrated
	// member's are read through the alias contract.
	addrs := q.k.allAddressesOf(ctx, req.Inscriber)
	list, page, err := query.CollectionPaginate(ctx, q.k.InscriptionsByInscriber, capPage(req.Pagination),
		func(key collections.Pair[string, uint64], _ collections.NoValue) (types.Inscription, error) {
			return q.k.Inscriptions.Get(ctx, key.K2())
		}, query.WithCollectionPaginationPairPrefix[string, uint64](addrs[0]))
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	if lastPage(page) {
		for _, a := range addrs[1:] {
			err = q.k.InscriptionsByInscriber.Walk(ctx, collections.NewPrefixedPairRange[string, uint64](a), func(key collections.Pair[string, uint64]) (bool, error) {
				ins, err := q.k.Inscriptions.Get(ctx, key.K2())
				if err != nil {
					return true, err
				}
				list = append(list, ins)
				return false, nil
			})
			if err != nil {
				return nil, status.Error(codes.Internal, err.Error())
			}
		}
	}
	return &types.QueryInscriptionsByInscriberResponse{Inscriptions: list, Pagination: page}, nil
}
