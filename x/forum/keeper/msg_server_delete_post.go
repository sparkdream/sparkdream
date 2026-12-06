package keeper

import (
	"context"
	"fmt"

	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

func (k msgServer) DeletePost(ctx context.Context, msg *types.MsgDeletePost) (*types.MsgDeletePostResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	if err := k.requireForumNotPaused(ctx); err != nil {
		return nil, err
	}

	// Load post
	post, err := k.Post.Get(ctx, msg.PostId)
	if err != nil {
		return nil, errorsmod.Wrap(types.ErrPostNotFound, fmt.Sprintf("post %d not found", msg.PostId))
	}

	// Verify author ownership
	if !k.canActAs(ctx, msg.Creator, post.Author) {
		return nil, errorsmod.Wrap(types.ErrNotPostAuthor, "only the author can delete their post")
	}

	// Check post status - cannot delete hidden or already deleted posts
	switch post.Status {
	case types.PostStatus_POST_STATUS_HIDDEN:
		return nil, types.ErrCannotDeleteHiddenPost
	case types.PostStatus_POST_STATUS_DELETED:
		return nil, types.ErrPostDeleted
	case types.PostStatus_POST_STATUS_ARCHIVED:
		return nil, types.ErrPostArchived
	}

	// A thread whose poll is open and has votes stays until the poll closes.
	if err := k.checkPollAllowsDelete(ctx, post); err != nil {
		return nil, err
	}

	// Deleting a post forfeits the reputation its conviction stakes earned
	// the author (x/rep's per-content record). A deleted post can no longer
	// be hidden, so without this an author could keep that reputation by
	// deleting the post before a sentinel acts on it. It fails the delete
	// when it cannot run, so the forfeit cannot be skipped.
	if k.repKeeper != nil {
		if err := k.repKeeper.ClawBackContentRep(ctx, reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT, msg.PostId); err != nil {
			return nil, errorsmod.Wrap(err, "failed to forfeit content reputation")
		}
	}

	// Remove initiative link if post references an initiative
	if post.InitiativeId > 0 && k.repKeeper != nil {
		sdkCtx := sdk.UnwrapSDKContext(ctx)
		if err := k.repKeeper.RemoveContentInitiativeLink(ctx, post.InitiativeId, int32(reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT), msg.PostId); err != nil {
			sdkCtx.Logger().Error("failed to remove content initiative link on delete", "post_id", msg.PostId, "error", err)
		}
	}

	// FORUM-S2-8: drop secondary index entries for the now-DELETED post.
	if post.ParentId == 0 {
		if err := k.PostsByUpvotes.Remove(ctx, collections.Join(post.UpvoteCount, post.PostId)); err != nil {
			return nil, err
		}
		if post.Pinned {
			if err := k.PostsByPinned.Remove(ctx, collections.Join(post.CategoryId, post.PostId)); err != nil {
				return nil, err
			}
		}
	}

	// Drop the EphemeralByAuthor entry — the post is being soft-deleted, so
	// the membership-driven promotion queue should no longer try to flip it.
	k.RemoveEphemeralAuthorIndex(ctx, post.Author, msg.PostId)

	// Drop rep-registry UsageCount for every tag the post carried — the post
	// is being soft-deleted and no longer "uses" those tags. Without this,
	// delete leaks UsageCount and ExpireTags stops reclaiming idle tags.
	k.decrementTagUsages(ctx, msg.PostId, post.Tags)

	// Soft delete: update status, clear content, drop tag references.
	post.Status = types.PostStatus_POST_STATUS_DELETED
	post.Content = "[deleted]"
	applyPostMediaLabels(&post)
	post.Tags = nil

	// Store updated post
	if err := k.Post.Set(ctx, msg.PostId, post); err != nil {
		return nil, errorsmod.Wrap(err, "failed to update post")
	}
	// DELETED is terminal: a deleted root no longer counts toward its
	// category (HasPostInCategory), so it leaves the index.
	if post.ParentId == 0 {
		if err := k.RootsByCategory.Remove(ctx, collections.Join(post.CategoryId, msg.PostId)); err != nil {
			return nil, errorsmod.Wrap(err, "failed to update category index")
		}
		// The thread's poll goes with it.
		if err := k.removePoll(ctx, msg.PostId); err != nil {
			return nil, errorsmod.Wrap(err, "failed to remove the thread's poll")
		}
		// So do its entries in the discussion lists of its subjects.
		if err := k.removeSubjectIndex(ctx, post); err != nil {
			return nil, errorsmod.Wrap(err, "failed to remove the thread's subject index")
		}
	}

	// Emit event
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"post_deleted",
			sdk.NewAttribute("post_id", fmt.Sprintf("%d", msg.PostId)),
			sdk.NewAttribute("author", msg.Creator),
		),
	)

	return &types.MsgDeletePostResponse{}, nil
}
