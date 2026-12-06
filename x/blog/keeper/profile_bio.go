package keeper

import (
	"context"

	"sparkdream/x/blog/types"
)

// SetPostProfileBio marks or unmarks a post as its creator's profile bio
// (Post.profile_bio). x/season calls it when a member's profile starts or
// stops naming the post, so that clients can leave bios out of post feeds
// (docs/x-blog-spec.md "Profile bios"). The flag changes nothing else about
// the post: it is moderated, edited, backed and deleted like any other. A
// post that no longer exists is left alone.
func (k Keeper) SetPostProfileBio(ctx context.Context, id uint64, on bool) error {
	post, found := k.GetPost(ctx, id)
	if !found || post.ProfileBio == on {
		return nil
	}
	post.ProfileBio = on
	k.SetPost(ctx, post)
	return nil
}

// excludedAsBio reports whether a list query that asked to leave profile
// bios out skips this post.
func excludedAsBio(exclude bool, post types.Post) bool {
	return exclude && post.ProfileBio
}
