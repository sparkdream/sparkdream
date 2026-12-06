package keeper

import (
	"context"

	"sparkdream/x/season/types"
)

// Profile pointers (docs/x-season-spec.md "Profile pointers"): a profile
// names a blog post as the member's bio, a collection as their links and an
// artifact token as their avatar. The content stays where it is and under
// its own module's moderation. A pointer is checked when MsgSetProfile sets
// it and again on every Query/Profile read, so nothing has to be cleaned up
// when the content is hidden, deleted, transferred or shared: it stops
// showing, and shows again if the condition is lifted.
//
// Ownership is compared through the alias contract (sameMember), so content
// a member created before a key migration still counts as theirs.

// bioHolds reports whether postID can be shown as member's bio: a live
// (ACTIVE) blog post the member created. An anonymous post is created by the
// x/shield module account and so is never anyone's bio.
func (k Keeper) bioHolds(ctx context.Context, member string, postID uint64) bool {
	if postID == 0 || k.late.blogKeeper == nil {
		return false
	}
	author, _, live := k.late.blogKeeper.LivePost(ctx, postID)
	return live && k.sameMember(ctx, author, member)
}

// linksHold reports whether collectionID can be shown as member's links: a
// live public collection they own, without collaborators.
func (k Keeper) linksHold(ctx context.Context, member string, collectionID uint64) bool {
	if k.late.collectKeeper == nil {
		return false
	}
	owner, ok := k.late.collectKeeper.ProfileLinksCollection(ctx, collectionID)
	return ok && k.sameMember(ctx, owner, member)
}

// avatarHolds reports whether the token can be shown as member's avatar: a
// visible token of a single-token class that they own right now.
func (k Keeper) avatarHolds(ctx context.Context, member string, classID, tokenID uint64) bool {
	if classID == 0 || k.late.artifactKeeper == nil {
		return false
	}
	owner, ok := k.late.artifactKeeper.AvatarToken(ctx, classID, tokenID)
	return ok && k.sameMember(ctx, owner, member)
}

// resolvedPointers is the part of a stored profile's pointers that holds
// right now; a pointer that does not hold reads as unset.
type resolvedPointers struct {
	bioPostID         uint64
	hasLinks          bool
	linksCollectionID uint64
	avatarClassID     uint64
	avatarTokenID     uint64
}

func (k Keeper) resolvePointers(ctx context.Context, profile types.MemberProfile) resolvedPointers {
	var r resolvedPointers
	// Only an active member has a profile to show: the pointers of a zeroed
	// member read as unset, like MsgSetProfile would refuse them.
	if !k.isActiveMemberAddr(ctx, profile.Address) {
		return r
	}
	if k.bioHolds(ctx, profile.Address, profile.BioPostId) {
		r.bioPostID = profile.BioPostId
	}
	if profile.HasLinksCollection && k.linksHold(ctx, profile.Address, profile.LinksCollectionId) {
		r.hasLinks = true
		r.linksCollectionID = profile.LinksCollectionId
	}
	if k.avatarHolds(ctx, profile.Address, profile.AvatarClassId, profile.AvatarTokenId) {
		r.avatarClassID = profile.AvatarClassId
		r.avatarTokenID = profile.AvatarTokenId
	}
	return r
}

// clearProfilePointers unsets the three pointers of a profile and takes the
// profile mark off its bio post. A zeroed member can no longer send
// MsgSetProfile, the only other writer of the mark, so without this the post
// would stay out of every exclude_profile_bios feed for good. The caller
// persists the profile.
func (k Keeper) clearProfilePointers(ctx context.Context, profile *types.MemberProfile) error {
	if profile.BioPostId != 0 && k.late.blogKeeper != nil {
		if err := k.late.blogKeeper.SetPostProfileBio(ctx, profile.BioPostId, false); err != nil {
			return err
		}
	}
	profile.BioPostId = 0
	profile.HasLinksCollection = false
	profile.LinksCollectionId = 0
	profile.AvatarClassId = 0
	profile.AvatarTokenId = 0
	return nil
}
