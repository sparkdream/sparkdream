package keeper

import (
	"context"
	"fmt"

	"sparkdream/x/blog/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	reptypes "sparkdream/x/rep/types"
)

func (k msgServer) DeletePost(ctx context.Context, msg *types.MsgDeletePost) (*types.MsgDeletePostResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}

	val, found := k.GetPost(ctx, msg.Id)
	if !found {
		return nil, errorsmod.Wrap(types.ErrPostNotFound, fmt.Sprintf("post %d doesn't exist", msg.Id))
	}
	if !k.canActAs(ctx, msg.Creator, val.Creator) {
		return nil, errorsmod.Wrap(types.ErrUnauthorized, "incorrect owner")
	}
	if val.Status == types.PostStatus_POST_STATUS_DELETED {
		return nil, errorsmod.Wrap(types.ErrPostDeleted, "post is already deleted")
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// Remove from expiry index if ephemeral
	if val.ExpiresAt > 0 {
		k.RemoveFromExpiryIndex(ctx, val.ExpiresAt, "post", val.Id)
		k.RemoveEphemeralAuthorIndex(ctx, val.Creator, EphemeralKindPost, val.Id)
	}

	// Deleting a post forfeits the reputation its conviction stakes earned
	// the author (x/rep's per-content record). Nobody but the author can
	// remove a dream, so without this the author could keep that reputation
	// by deleting the dream before a challenge is filed. Replies under the
	// post stop earning with it but keep what they earned: their authors
	// did not delete them. It fails the delete when it cannot run.
	if k.hasRep() {
		if err := k.late.repKeeper.ClawBackContentRep(ctx, reptypes.StakeTargetType_STAKE_TARGET_BLOG_CONTENT, val.Id); err != nil {
			return nil, errorsmod.Wrap(err, "failed to forfeit content reputation")
		}
	}

	// Remove initiative link if post references an initiative
	if val.InitiativeId > 0 && k.hasRep() {
		if err := k.late.repKeeper.RemoveContentInitiativeLink(ctx, val.InitiativeId, int32(reptypes.StakeTargetType_STAKE_TARGET_BLOG_CONTENT), val.Id); err != nil {
			// Log but don't fail — link may already be removed
			sdkCtx.Logger().Error("failed to remove content initiative link on delete", "post_id", val.Id, "error", err)
		}
	}

	// The creator post index entry stays: ListPostsByCreator lists tombstones
	// (empty title/body) like ListPosts, and genesis rebuilds the index from
	// every post, tombstones included.

	// Remove tag secondary index entries — tombstoned posts are excluded from
	// ListPostsByTag results — AND drop rep-registry UsageCount for each tag
	// the post used to carry. Without the decrement, repeatedly creating and
	// deleting tagged posts drives UsageCount up monotonically and ExpireTags
	// stops being able to reclaim slots.
	k.removeTagIndexEntries(ctx, val.Id, val.Tags)
	k.decrementTagUsages(ctx, val.Id, val.Tags)

	// Tombstone the post instead of hard delete
	val.Title = ""
	val.Body = ""
	applyPostMediaLabels(&val)
	val.Status = types.PostStatus_POST_STATUS_DELETED
	val.UpdatedAt = sdkCtx.BlockTime().Unix()
	val.HiddenBy = ""
	val.HiddenAt = 0
	val.ExpiresAt = 0
	val.Tags = nil
	k.SetPost(ctx, val)

	// Emit event
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent("blog.post.deleted",
		sdk.NewAttribute("post_id", fmt.Sprintf("%d", msg.Id)),
		sdk.NewAttribute("creator", msg.Creator),
	))

	return &types.MsgDeletePostResponse{}, nil
}
