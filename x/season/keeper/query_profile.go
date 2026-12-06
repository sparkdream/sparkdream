package keeper

import (
	"context"
	"errors"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/season/types"

	"cosmossdk.io/collections"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Profile returns a member's profile as a client should show it: the stored
// record, the member's x/name primary name and trust level, and the profile
// pointers that hold at the time of the query (docs/x-season-spec.md
// "Profile pointers"). An address with no season profile yet is answered
// with an empty one, so its name and trust level can still be shown.
func (q queryServer) Profile(ctx context.Context, req *types.QueryProfileRequest) (*types.QueryProfileResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	if _, err := q.k.addressCodec.StringToBytes(req.Address); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid address")
	}

	// Profiles are re-keyed at migration; a predecessor address resolves to
	// the member it moved to.
	addr := q.k.canonical(ctx, req.Address)
	profile, err := q.k.MemberProfile.Get(ctx, addr)
	if err != nil {
		if !errors.Is(err, collections.ErrNotFound) {
			return nil, status.Error(codes.Internal, "internal error")
		}
		profile = types.MemberProfile{Address: addr}
	}

	resp := &types.QueryProfileResponse{Profile: profile}
	if q.k.late.nameKeeper != nil {
		resp.PrimaryName = q.k.late.nameKeeper.PrimaryNameOf(ctx, addr)
	}
	if q.k.isActiveMemberAddr(ctx, addr) {
		resp.ActiveMember = true
		if bz, err := q.k.addressCodec.StringToBytes(addr); err == nil {
			if level, err := q.k.late.repKeeper.GetTrustLevel(ctx, bz); err == nil && level > 0 {
				resp.TrustLevel = commontypes.Saturate[uint32](int32(level))
			}
		}
	}

	held := q.k.resolvePointers(ctx, profile)
	resp.BioPostId = held.bioPostID
	resp.HasLinksCollection = held.hasLinks
	resp.LinksCollectionId = held.linksCollectionID
	resp.AvatarClassId = held.avatarClassID
	resp.AvatarTokenId = held.avatarTokenID
	return resp, nil
}
