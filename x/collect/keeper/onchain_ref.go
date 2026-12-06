package keeper

import (
	"context"
	"fmt"

	errorsmod "cosmossdk.io/errors"

	"sparkdream/x/collect/types"
	commontypes "sparkdream/x/common/types"
)

// onChainRefKey builds the composite key for the ItemsByOnChainRef index.
// Format: "{module}:{entity_type}:{entity_id}", e.g. "blog:post:42".
func onChainRefKey(ref *types.OnChainReference) string {
	return fmt.Sprintf("%s:%s:%s", ref.Module, ref.EntityType, ref.EntityId)
}

// validateOnChainReference checks an on-chain reference when an item is
// added or updated.
//
// The three fields are one content reference in the chain-wide spelling
// (commontypes.ParseContentRef): "module/entity_type/entity_id", lower-case
// names and canonical decimal ids, the same spelling x/forum discussion
// subjects and x/season nominations use. A kind with two ids puts both in
// entity_id ("3/17" for artifact/token/3/17). One piece of content
// therefore has exactly one reference and one ItemsByOnChainRef key, which
// "blog/post/042" used to dodge.
//
// The content must exist and be shown. Each kind is answered by a
// ContentSource wired in app.go; blog and forum posts and replies fall back
// to the keepers this module has always asked (a nil keeper skips the
// check, for standalone tests). A kind nobody answers for is refused: a
// reference the chain cannot check is a custom reference
// (REFERENCE_TYPE_CUSTOM), not an on-chain one.
func (k Keeper) validateOnChainReference(ctx context.Context, ref *types.OnChainReference) error {
	parsed, err := commontypes.ParseContentRef(ref.Module + "/" + ref.EntityType + "/" + ref.EntityId)
	if err != nil {
		return errorsmod.Wrap(types.ErrInvalidOnChainRef, err.Error())
	}
	// Each field must hold its own part: a slash in module or entity_type
	// ("token/3" + "17") would parse to the same reference as the canonical
	// fields ("token" + "3/17") and be indexed under another key.
	if parsed.Module != ref.Module || parsed.Kind != ref.EntityType {
		return errorsmod.Wrapf(types.ErrInvalidOnChainRef,
			"module and entity_type are single names, ids go in entity_id: got %q, %q", ref.Module, ref.EntityType)
	}
	kind := parsed.KindKey()
	if src, ok := k.late.contentSources[kind]; ok {
		if len(parsed.IDs) != src.IDCount() {
			return errorsmod.Wrapf(types.ErrInvalidOnChainRef, "%s takes %d id(s)", kind, src.IDCount())
		}
		if !src.ContentVisible(ctx, parsed.IDs) {
			return errorsmod.Wrapf(types.ErrOnChainRefNotFound, "%s", parsed.String())
		}
		return nil
	}

	if len(parsed.IDs) != 1 {
		return errorsmod.Wrapf(types.ErrInvalidOnChainRef, "%s takes one id", kind)
	}
	id := parsed.IDs[0]
	switch kind {
	case "blog/post":
		if k.late.blogKeeper != nil && !k.late.blogKeeper.HasPost(ctx, id) {
			return types.ErrOnChainRefNotFound
		}
	case "blog/reply":
		if k.late.blogKeeper != nil && !k.late.blogKeeper.HasReply(ctx, id) {
			return types.ErrOnChainRefNotFound
		}
	case "forum/post", "forum/reply":
		// Forum replies are posts with ParentId > 0, stored together.
		if k.late.forumKeeper != nil && !k.late.forumKeeper.HasPost(ctx, id) {
			return types.ErrOnChainRefNotFound
		}
	default:
		return errorsmod.Wrapf(types.ErrInvalidOnChainRef,
			"%q is not a kind of on-chain content this chain can check; use a custom reference", kind)
	}
	return nil
}
