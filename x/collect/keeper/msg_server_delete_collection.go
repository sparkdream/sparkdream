package keeper

import (
	"context"
	reptypes "sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"

	"sparkdream/x/collect/types"
)

func (k msgServer) DeleteCollection(ctx context.Context, msg *types.MsgDeleteCollection) (*types.MsgDeleteCollectionResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}

	// Get collection
	coll, err := k.Collection.Get(ctx, msg.Id)
	if err != nil {
		return nil, types.ErrCollectionNotFound
	}

	// Must be owner
	if !k.isCollectionOwner(ctx, coll, msg.Creator) {
		return nil, types.ErrUnauthorized
	}

	// Cannot self-delete a HIDDEN collection. A sentinel hide is currently
	// standing against it; allowing the owner to delete here would let them
	// dodge the endorsement-slash decision (forfeit-by-delete instead of
	// appeal). The owner's recourse is MsgAppealHide; if the appeal upholds,
	// status restores to ACTIVE and delete becomes available again.
	if coll.Status == types.CollectionStatus_COLLECTION_STATUS_HIDDEN {
		return nil, types.ErrCannotDeleteHidden
	}

	// An owner who deletes a collection forfeits the reputation its
	// conviction stakes earned them (x/rep's per-content record). A deleted
	// collection can no longer be hidden, so without this the owner could
	// keep that reputation by deleting before a sentinel acts. Only this
	// handler forfeits: a collection that simply reaches its TTL keeps what
	// it earned. It fails the delete when it cannot run.
	if k.late.repKeeper != nil {
		if err := k.late.repKeeper.ClawBackContentRep(ctx, reptypes.StakeTargetType_STAKE_TARGET_COLLECTION_CONTENT, coll.Id); err != nil {
			return nil, errorsmod.Wrap(err, "failed to forfeit content reputation")
		}
	}

	// Call deleteCollectionFull() helper
	if err := k.deleteCollectionFull(ctx, coll); err != nil {
		return nil, errorsmod.Wrap(err, "failed to delete collection")
	}

	return &types.MsgDeleteCollectionResponse{}, nil
}
