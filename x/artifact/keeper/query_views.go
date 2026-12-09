package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/artifact/types"
)

// Page limit cap for every list query (docs/x-artifact-spec.md §6).
const maxPageLimit = 100

// ClassView is the client view of a class.
func ClassView(c types.Class) types.ClassView { return types.ClassView{Class: c} }

// TokenView is the client view of a token in a list: the displayed metadata
// comes from stored state (media version, schedule stage or stored
// metadata). Renderers run only in the single-token query
// (Keeper.tokenView).
func TokenView(ctx context.Context, t types.Token) types.TokenView {
	view := types.TokenView{Token: t, MetadataHash: types.MetadataHash(t.Metadata), Expired: types.IsExpired(t, now(ctx))}
	view.DisplayedMetadata, view.DisplaySource = types.StoredDisplay(t, now(ctx))
	return view
}

// inboxItem builds the client view of a pending item, or false if the item
// is gone or already expired (queries never write state, so expired items
// the EndBlocker has not drained are filtered here).
func (q queryServer) inboxItem(ctx context.Context, classID, tokenID uint64, kind types.InboxKind) (types.InboxItem, bool) {
	t := now(ctx)
	key := collections.Join(classID, tokenID)
	item := types.InboxItem{Kind: kind, ClassId: classID, TokenId: tokenID}
	switch kind {
	case types.InboxKind_INBOX_KIND_UNIT_TRANSFER, types.InboxKind_INBOX_KIND_UNIT_MINT:
		pu, err := q.k.PendingUnits.Get(ctx, tokenID)
		if err != nil || pu.ExpiresAt <= t {
			return item, false
		}
		e, err := q.k.Editions.Get(ctx, collections.Join(pu.ClassId, pu.EditionId))
		if err != nil {
			return item, false
		}
		view := EditionView(e)
		item.From, item.To, item.CreatedAt, item.ExpiresAt = pu.From, pu.To, pu.CreatedAt, pu.ExpiresAt
		item.UnitClassId, item.EditionId, item.Amount = pu.ClassId, pu.EditionId, pu.Amount
		item.Metadata, item.MetadataHash = view.Edition.Metadata, view.MetadataHash
	case types.InboxKind_INBOX_KIND_TRANSFER:
		pt, err := q.k.PendingTransfers.Get(ctx, key)
		if err != nil || pt.ExpiresAt <= t {
			return item, false
		}
		tok, err := q.k.Tokens.Get(ctx, key)
		if err != nil {
			return item, false
		}
		view := TokenView(ctx, tok)
		item.From, item.To, item.CreatedAt, item.ExpiresAt = pt.From, pt.To, pt.CreatedAt, pt.ExpiresAt
		item.Metadata, item.MetadataHash = view.Token.Metadata, view.MetadataHash
	default:
		pm, err := q.k.PendingMints.Get(ctx, key)
		if err != nil || pm.ExpiresAt <= t {
			return item, false
		}
		item.From, item.To, item.CreatedAt, item.ExpiresAt = pm.Minter, pm.To, pm.CreatedAt, pm.ExpiresAt
		item.Metadata, item.MetadataHash = pm.Metadata, types.MetadataHash(pm.Metadata)
	}
	return item, true
}

func notFound(err error, what string) error {
	if errors.Is(err, collections.ErrNotFound) {
		return status.Errorf(codes.NotFound, "%s not found", what)
	}
	return status.Error(codes.Internal, err.Error())
}

// inscriptionNotFound maps a getInscription error to a gRPC status.
func inscriptionNotFound(err error) error {
	if errors.Is(err, types.ErrInscriptionNotFound) {
		return status.Error(codes.NotFound, "inscription not found")
	}
	return status.Error(codes.Internal, err.Error())
}

var errInvalidRequest = status.Error(codes.InvalidArgument, "invalid request")
