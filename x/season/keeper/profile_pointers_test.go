package keeper_test

import (
	"context"
	"testing"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	nametypes "sparkdream/x/name/types"
)

// profileBlog is an x/blog stand-in: live posts by author, and the bio
// marks x/season asked for.
type profileBlog struct {
	authors map[uint64]string
	hidden  map[uint64]bool
	bios    map[uint64]bool
}

func (b *profileBlog) HasPost(_ context.Context, id uint64) bool { _, ok := b.authors[id]; return ok }
func (b *profileBlog) HasReply(context.Context, uint64) bool     { return false }
func (b *profileBlog) GetPostAuthor(_ context.Context, id uint64) (string, error) {
	return b.authors[id], nil
}
func (b *profileBlog) LivePost(_ context.Context, id uint64) (string, int64, bool) {
	a, ok := b.authors[id]
	if !ok || b.hidden[id] {
		return "", 0, false
	}
	return a, 0, true
}
func (b *profileBlog) SetPostProfileBio(_ context.Context, id uint64, on bool) error {
	if on {
		b.bios[id] = true
	} else {
		delete(b.bios, id)
	}
	return nil
}

// profileCollect is an x/collect stand-in: owner of each collection a
// profile may show as links (ACTIVE, public, no collaborators).
type profileCollect map[uint64]string

func (c profileCollect) HasCollection(_ context.Context, id uint64) bool { _, ok := c[id]; return ok }
func (c profileCollect) LiveCollection(_ context.Context, id uint64) (string, int64, bool) {
	o, ok := c[id]
	return o, 0, ok
}
func (c profileCollect) ProfileLinksCollection(_ context.Context, id uint64) (string, bool) {
	o, ok := c[id]
	return o, ok
}

// profileArtifact is an x/artifact stand-in: owner of each token a profile
// may show as an avatar.
type profileArtifact map[[2]uint64]string

func (a profileArtifact) ImpactCertificateInfo(context.Context, uint64, uint64) (string, int64, bool) {
	return "", 0, false
}
func (a profileArtifact) AvatarToken(_ context.Context, classID, tokenID uint64) (string, bool) {
	o, ok := a[[2]uint64{classID, tokenID}]
	return o, ok
}

// profileNames is an x/name stand-in holding primary names.
type profileNames map[string]string

func (n profileNames) GetName(context.Context, string) (nametypes.NameRecord, bool) {
	return nametypes.NameRecord{}, false
}
func (n profileNames) SetName(context.Context, nametypes.NameRecord) error     { return nil }
func (n profileNames) ReleaseName(context.Context, string, string) error       { return nil }
func (n profileNames) IsNameAvailable(context.Context, string) bool            { return true }
func (n profileNames) ClaimName(context.Context, string, string, string) error { return nil }
func (n profileNames) PrimaryNameOf(_ context.Context, addr string) string     { return n[addr] }

type profileFixture struct {
	*fixture
	ctx      sdk.Context
	ms       types.MsgServer
	qs       types.QueryServer
	rep      *mockRepKeeper
	blog     *profileBlog
	collect  profileCollect
	artifact profileArtifact
	names    profileNames
	member   string
	other    string
}

func newProfileFixture(t *testing.T) *profileFixture {
	t.Helper()
	f := initFixture(t)
	member, _ := f.addressCodec.BytesToString(TestAddrMember1)
	other, _ := f.addressCodec.BytesToString(TestAddrMember2)
	rep := newMockRepKeeper()
	rep.Members[member] = true
	rep.Members[other] = true
	f.keeper.SetRepKeeper(rep)

	pf := &profileFixture{
		fixture: f,
		ctx:     sdk.UnwrapSDKContext(f.ctx),
		ms:      keeper.NewMsgServerImpl(f.keeper),
		qs:      keeper.NewQueryServerImpl(f.keeper),
		rep:     rep,
		blog: &profileBlog{
			authors: map[uint64]string{1: member, 2: member, 9: other},
			hidden:  map[uint64]bool{},
			bios:    map[uint64]bool{},
		},
		// Collection 0 is a real id: ids start at 0.
		collect:  profileCollect{0: member, 4: other},
		artifact: profileArtifact{{3, 7}: member, {3, 8}: other},
		names:    profileNames{member: "phoenix"},
		member:   member,
		other:    other,
	}
	f.keeper.SetBlogKeeper(pf.blog)
	f.keeper.SetCollectKeeper(pf.collect)
	f.keeper.SetArtifactKeeper(pf.artifact)
	f.keeper.SetNameKeeper(pf.names)
	return pf
}

func TestSetProfile(t *testing.T) {
	t.Run("sets all three pointers and marks the bio post", func(t *testing.T) {
		f := newProfileFixture(t)
		_, err := f.ms.SetProfile(f.ctx, &types.MsgSetProfile{
			Creator: f.member, BioPostId: 1, Links: true, LinksCollectionId: 0, AvatarClassId: 3, AvatarTokenId: 7,
		})
		require.NoError(t, err)

		p, err := f.keeper.MemberProfile.Get(f.ctx, f.member)
		require.NoError(t, err)
		require.Equal(t, uint64(1), p.BioPostId)
		require.True(t, p.HasLinksCollection)
		require.Equal(t, uint64(0), p.LinksCollectionId)
		require.Equal(t, uint64(3), p.AvatarClassId)
		require.Equal(t, uint64(7), p.AvatarTokenId)
		require.Equal(t, uint64(1), p.SeasonLevel, "a profile created here starts like any other")
		require.Equal(t, map[uint64]bool{1: true}, f.blog.bios)
	})

	t.Run("replaces: a pointer left out is cleared and the bio mark moves", func(t *testing.T) {
		f := newProfileFixture(t)
		_, err := f.ms.SetProfile(f.ctx, &types.MsgSetProfile{
			Creator: f.member, BioPostId: 1, Links: true, AvatarClassId: 3, AvatarTokenId: 7,
		})
		require.NoError(t, err)
		_, err = f.ms.SetProfile(f.ctx, &types.MsgSetProfile{Creator: f.member, BioPostId: 2})
		require.NoError(t, err)

		p, err := f.keeper.MemberProfile.Get(f.ctx, f.member)
		require.NoError(t, err)
		require.Equal(t, uint64(2), p.BioPostId)
		require.False(t, p.HasLinksCollection)
		require.Zero(t, p.AvatarClassId)
		require.Zero(t, p.AvatarTokenId)
		require.Equal(t, map[uint64]bool{2: true}, f.blog.bios)

		_, err = f.ms.SetProfile(f.ctx, &types.MsgSetProfile{Creator: f.member})
		require.NoError(t, err)
		require.Empty(t, f.blog.bios)
	})

	t.Run("keeps the rest of an existing profile", func(t *testing.T) {
		f := newProfileFixture(t)
		require.NoError(t, f.keeper.MemberProfile.Set(f.ctx, f.member, types.MemberProfile{
			Address: f.member, DisplayName: "Phoenix", SeasonXp: 40, SeasonLevel: 3,
		}))
		_, err := f.ms.SetProfile(f.ctx, &types.MsgSetProfile{Creator: f.member, BioPostId: 1})
		require.NoError(t, err)
		p, err := f.keeper.MemberProfile.Get(f.ctx, f.member)
		require.NoError(t, err)
		require.Equal(t, "Phoenix", p.DisplayName)
		require.Equal(t, uint64(40), p.SeasonXp)
		require.Equal(t, uint64(3), p.SeasonLevel)
	})

	refused := []struct {
		name    string
		msg     types.MsgSetProfile
		prepare func(f *profileFixture)
		wantErr error
	}{
		{name: "bio: someone else's post", msg: types.MsgSetProfile{BioPostId: 9}, wantErr: types.ErrInvalidProfileBio},
		{name: "bio: no such post", msg: types.MsgSetProfile{BioPostId: 77}, wantErr: types.ErrInvalidProfileBio},
		{
			name: "bio: hidden post", msg: types.MsgSetProfile{BioPostId: 1},
			prepare: func(f *profileFixture) { f.blog.hidden[1] = true }, wantErr: types.ErrInvalidProfileBio,
		},
		{name: "links: someone else's collection", msg: types.MsgSetProfile{Links: true, LinksCollectionId: 4}, wantErr: types.ErrInvalidProfileLinks},
		{
			// A collection with collaborators, a private one and a hidden
			// one all read as "not offered" from x/collect.
			name: "links: collection x/collect does not offer", msg: types.MsgSetProfile{Links: true, LinksCollectionId: 0},
			prepare: func(f *profileFixture) { delete(f.collect, 0) }, wantErr: types.ErrInvalidProfileLinks,
		},
		{name: "links: id without the flag", msg: types.MsgSetProfile{LinksCollectionId: 4}, wantErr: types.ErrInvalidProfileLinks},
		{name: "avatar: someone else's token", msg: types.MsgSetProfile{AvatarClassId: 3, AvatarTokenId: 8}, wantErr: types.ErrInvalidProfileAvatar},
		{name: "avatar: no such token", msg: types.MsgSetProfile{AvatarClassId: 3, AvatarTokenId: 99}, wantErr: types.ErrInvalidProfileAvatar},
		{name: "avatar: token id without a class", msg: types.MsgSetProfile{AvatarTokenId: 7}, wantErr: types.ErrInvalidProfileAvatar},
		{
			name: "not an active member", msg: types.MsgSetProfile{BioPostId: 1},
			prepare: func(f *profileFixture) { delete(f.rep.Members, f.member) }, wantErr: types.ErrNotMember,
		},
	}
	for _, tc := range refused {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			f := newProfileFixture(t)
			if tc.prepare != nil {
				tc.prepare(f)
			}
			msg := tc.msg
			msg.Creator = f.member
			_, err := f.ms.SetProfile(f.ctx, &msg)
			require.ErrorIs(t, err, tc.wantErr)
			_, err = f.keeper.MemberProfile.Get(f.ctx, f.member)
			require.Error(t, err, "a refused message writes no profile")
			require.Empty(t, f.blog.bios)
		})
	}

	t.Run("content created before a key migration still counts as the member's", func(t *testing.T) {
		f := newProfileFixture(t)
		old := sdk.AccAddress([]byte("member1_old_____")).String()
		f.rep.CanonicalOf = map[string]string{old: f.member}
		f.blog.authors[5] = old
		_, err := f.ms.SetProfile(f.ctx, &types.MsgSetProfile{Creator: f.member, BioPostId: 5})
		require.NoError(t, err)
	})
}

func TestQueryProfile(t *testing.T) {
	set := func(t *testing.T) *profileFixture {
		f := newProfileFixture(t)
		_, err := f.ms.SetProfile(f.ctx, &types.MsgSetProfile{
			Creator: f.member, BioPostId: 1, Links: true, LinksCollectionId: 0, AvatarClassId: 3, AvatarTokenId: 7,
		})
		require.NoError(t, err)
		return f
	}

	t.Run("returns the record, the name, the trust level and the pointers that hold", func(t *testing.T) {
		f := set(t)
		resp, err := f.qs.Profile(f.ctx, &types.QueryProfileRequest{Address: f.member})
		require.NoError(t, err)
		require.Equal(t, f.member, resp.Profile.Address)
		require.Equal(t, "phoenix", resp.PrimaryName)
		require.True(t, resp.ActiveMember)
		require.Equal(t, uint32(2), resp.TrustLevel)
		require.Equal(t, uint64(1), resp.BioPostId)
		require.True(t, resp.HasLinksCollection)
		require.Equal(t, uint64(0), resp.LinksCollectionId)
		require.Equal(t, uint64(3), resp.AvatarClassId)
		require.Equal(t, uint64(7), resp.AvatarTokenId)
	})

	t.Run("a pointer that stops holding reads as unset and comes back", func(t *testing.T) {
		f := set(t)
		f.blog.hidden[1] = true               // the bio post is hidden
		delete(f.collect, 0)                  // the collection got a collaborator
		f.artifact[[2]uint64{3, 7}] = f.other // the token was sold

		resp, err := f.qs.Profile(f.ctx, &types.QueryProfileRequest{Address: f.member})
		require.NoError(t, err)
		require.Zero(t, resp.BioPostId)
		require.False(t, resp.HasLinksCollection)
		require.Zero(t, resp.LinksCollectionId)
		require.Zero(t, resp.AvatarClassId)
		require.Zero(t, resp.AvatarTokenId)
		// The stored pointers are untouched.
		require.Equal(t, uint64(1), resp.Profile.BioPostId)
		require.True(t, resp.Profile.HasLinksCollection)
		require.Equal(t, uint64(3), resp.Profile.AvatarClassId)

		delete(f.blog.hidden, 1) // the hide is lifted
		resp, err = f.qs.Profile(f.ctx, &types.QueryProfileRequest{Address: f.member})
		require.NoError(t, err)
		require.Equal(t, uint64(1), resp.BioPostId)
	})

	t.Run("an address without a season profile gets an empty one", func(t *testing.T) {
		f := newProfileFixture(t)
		resp, err := f.qs.Profile(f.ctx, &types.QueryProfileRequest{Address: f.other})
		require.NoError(t, err)
		require.Equal(t, f.other, resp.Profile.Address)
		require.Empty(t, resp.PrimaryName)
		require.True(t, resp.ActiveMember)
		require.False(t, resp.HasLinksCollection, "collection 0 is not everyone's links")
	})

	t.Run("refuses a bad request", func(t *testing.T) {
		f := newProfileFixture(t)
		_, err := f.qs.Profile(f.ctx, nil)
		require.Error(t, err)
		_, err = f.qs.Profile(f.ctx, &types.QueryProfileRequest{Address: "not-an-address"})
		require.Error(t, err)
	})
}

// TestMigrationClearsUsernameIndex: the v3 migration drops the index of the
// retired season username.
func TestMigrationClearsUsernameIndex(t *testing.T) {
	f := initFixture(t)
	require.NoError(t, f.keeper.LegacyUsernameOwner.Set(f.ctx, "phoenix", "addr1"))
	require.NoError(t, f.keeper.LegacyUsernameOwner.Set(f.ctx, "aurora", "addr2"))
	require.NoError(t, f.keeper.MigrateNominationSupport(f.ctx))
	it, err := f.keeper.LegacyUsernameOwner.Iterate(f.ctx, nil)
	require.NoError(t, err)
	defer it.Close()
	require.False(t, it.Valid(), "the username index is empty after the migration")
}

// TestZeroingClearsProfilePointers: a zeroed member can no longer send
// MsgSetProfile, so the zeroing hook takes the mark off their bio post and
// unsets the pointers itself.
func TestZeroingClearsProfilePointers(t *testing.T) {
	f := newProfileFixture(t)
	_, err := f.ms.SetProfile(f.ctx, &types.MsgSetProfile{
		Creator: f.member, BioPostId: 1, Links: true, LinksCollectionId: 0, AvatarClassId: 3, AvatarTokenId: 7,
	})
	require.NoError(t, err)
	require.True(t, f.blog.bios[1])

	require.NoError(t, f.keeper.OnMemberZeroed(f.ctx, TestAddrMember1))

	require.Empty(t, f.blog.bios, "the bio post is an ordinary post again")
	profile, err := f.keeper.MemberProfile.Get(f.ctx, f.member)
	require.NoError(t, err)
	require.Zero(t, profile.BioPostId)
	require.False(t, profile.HasLinksCollection)
	require.Zero(t, profile.LinksCollectionId)
	require.Zero(t, profile.AvatarClassId)
	require.Zero(t, profile.AvatarTokenId)
}

// TestQueryProfileOfInactiveMember: only an active member has a profile to
// show. The stored pointers of an address that is no longer one read as
// unset, whatever state its content is in.
func TestQueryProfileOfInactiveMember(t *testing.T) {
	f := newProfileFixture(t)
	_, err := f.ms.SetProfile(f.ctx, &types.MsgSetProfile{
		Creator: f.member, BioPostId: 1, Links: true, LinksCollectionId: 0, AvatarClassId: 3, AvatarTokenId: 7,
	})
	require.NoError(t, err)

	f.rep.Members[f.member] = false
	resp, err := f.qs.Profile(f.ctx, &types.QueryProfileRequest{Address: f.member})
	require.NoError(t, err)
	require.False(t, resp.ActiveMember)
	require.Zero(t, resp.BioPostId)
	require.False(t, resp.HasLinksCollection)
	require.Zero(t, resp.AvatarClassId)
	require.Zero(t, resp.AvatarTokenId)
	require.Equal(t, uint64(1), resp.Profile.BioPostId, "the stored record is returned as it is")

	f.rep.Members[f.member] = true
	resp, err = f.qs.Profile(f.ctx, &types.QueryProfileRequest{Address: f.member})
	require.NoError(t, err)
	require.Equal(t, uint64(1), resp.BioPostId)
}

// TestProfileWritesKeepAnUnreadableRecord: a profile record that fails to
// read is not "no profile yet". Neither handler may write a blank profile
// over it.
func TestProfileWritesKeepAnUnreadableRecord(t *testing.T) {
	f := newProfileFixture(t)
	key, err := collections.EncodeKeyWithPrefix(types.MemberProfileKey.Bytes(), collections.StringKey, f.member)
	require.NoError(t, err)
	store := f.ctx.KVStore(f.storeKey)
	unreadable := []byte{0xff, 0xff, 0xff}
	store.Set(key, unreadable)
	_, err = f.keeper.MemberProfile.Get(f.ctx, f.member)
	require.Error(t, err)
	require.NotErrorIs(t, err, collections.ErrNotFound)

	_, err = f.ms.SetProfile(f.ctx, &types.MsgSetProfile{Creator: f.member, BioPostId: 1})
	require.ErrorContains(t, err, "failed to read the profile")
	require.Empty(t, f.blog.bios, "nothing is marked when the handler fails")

	_, err = f.ms.SetDisplayName(f.ctx, &types.MsgSetDisplayName{Creator: f.member, Name: "Phoenix"})
	require.ErrorContains(t, err, "failed to read the profile")

	require.Equal(t, unreadable, store.Get(key), "the stored record is untouched")
}
