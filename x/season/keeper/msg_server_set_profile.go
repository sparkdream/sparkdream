package keeper

import (
	"context"
	"errors"
	"fmt"

	"sparkdream/x/season/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// SetProfile sets the signer's profile pointers: the blog post shown as
// their bio, the collection shown as their links and the artifact token
// shown as their avatar (docs/x-season-spec.md "Profile pointers"). The
// message replaces all three; a pointer it leaves unset is cleared. Only an
// active member may set them, and each must name live content of their own.
func (k msgServer) SetProfile(ctx context.Context, msg *types.MsgSetProfile) (*types.MsgSetProfileResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	if !k.isActiveMemberAddr(ctx, msg.Creator) {
		return nil, errorsmod.Wrap(types.ErrNotMember, "only an active member has a profile")
	}

	if msg.BioPostId != 0 && !k.bioHolds(ctx, msg.Creator, msg.BioPostId) {
		return nil, errorsmod.Wrapf(types.ErrInvalidProfileBio, "blog post %d", msg.BioPostId)
	}
	if !msg.Links && msg.LinksCollectionId != 0 {
		return nil, errorsmod.Wrap(types.ErrInvalidProfileLinks, "links_collection_id is set but links is false")
	}
	if msg.Links && !k.linksHold(ctx, msg.Creator, msg.LinksCollectionId) {
		return nil, errorsmod.Wrapf(types.ErrInvalidProfileLinks, "collection %d", msg.LinksCollectionId)
	}
	if msg.AvatarClassId == 0 && msg.AvatarTokenId != 0 {
		return nil, errorsmod.Wrap(types.ErrInvalidProfileAvatar, "avatar_token_id is set but avatar_class_id is 0")
	}
	if msg.AvatarClassId != 0 && !k.avatarHolds(ctx, msg.Creator, msg.AvatarClassId, msg.AvatarTokenId) {
		return nil, errorsmod.Wrapf(types.ErrInvalidProfileAvatar, "token %d/%d", msg.AvatarClassId, msg.AvatarTokenId)
	}

	epoch := k.GetCurrentEpoch(ctx)
	profile, err := k.MemberProfile.Get(ctx, msg.Creator)
	if err != nil {
		// Only a missing record means "no profile yet": any other error
		// must not replace the member's stored profile with a blank one.
		if !errors.Is(err, collections.ErrNotFound) {
			return nil, errorsmod.Wrap(err, "failed to read the profile")
		}
		profile = types.MemberProfile{Address: msg.Creator, SeasonLevel: 1}
	}

	// x/blog marks the bio post so clients can leave it out of post feeds.
	// The mark follows the pointer: off the post the profile named before,
	// on the one it names now.
	if oldBio := profile.BioPostId; oldBio != msg.BioPostId && k.late.blogKeeper != nil {
		if oldBio != 0 {
			if err := k.late.blogKeeper.SetPostProfileBio(ctx, oldBio, false); err != nil {
				return nil, errorsmod.Wrap(err, "failed to unmark the previous bio post")
			}
		}
		if msg.BioPostId != 0 {
			if err := k.late.blogKeeper.SetPostProfileBio(ctx, msg.BioPostId, true); err != nil {
				return nil, errorsmod.Wrap(err, "failed to mark the bio post")
			}
		}
	}

	profile.BioPostId = msg.BioPostId
	profile.HasLinksCollection = msg.Links
	profile.LinksCollectionId = msg.LinksCollectionId
	profile.AvatarClassId = msg.AvatarClassId
	profile.AvatarTokenId = msg.AvatarTokenId
	profile.LastActiveEpoch = epoch

	if err := k.MemberProfile.Set(ctx, msg.Creator, profile); err != nil {
		return nil, errorsmod.Wrap(err, "failed to save profile")
	}

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(
		sdk.NewEvent(
			"profile_set",
			sdk.NewAttribute("member", msg.Creator),
			sdk.NewAttribute("bio_post_id", fmt.Sprintf("%d", msg.BioPostId)),
			sdk.NewAttribute("has_links_collection", fmt.Sprintf("%t", msg.Links)),
			sdk.NewAttribute("links_collection_id", fmt.Sprintf("%d", msg.LinksCollectionId)),
			sdk.NewAttribute("avatar_class_id", fmt.Sprintf("%d", msg.AvatarClassId)),
			sdk.NewAttribute("avatar_token_id", fmt.Sprintf("%d", msg.AvatarTokenId)),
		),
	)

	return &types.MsgSetProfileResponse{}, nil
}
