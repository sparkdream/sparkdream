package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/blog/keeper"
	"sparkdream/x/blog/types"
)

// TestProfileBioMarkAndFilters: x/season marks the post a profile names as
// its bio, and the list queries leave marked posts out on request.
func TestProfileBioMarkAndFilters(t *testing.T) {
	k, _, ctx, _ := setupMsgServer(t)
	qs := keeper.NewQueryServerImpl(k)
	creator := "sprkdrm1afyuna8gqe55t7jztxcg0aleg0k5txep72pfan"

	post := func(title string) uint64 {
		return k.AppendPost(ctx, types.Post{
			Creator: creator, Title: title, Body: "body", Status: types.PostStatus_POST_STATUS_ACTIVE,
		})
	}
	bio, other := post("About me"), post("A post")

	require.NoError(t, k.SetPostProfileBio(ctx, bio, true))
	got, found := k.GetPost(ctx, bio)
	require.True(t, found)
	require.True(t, got.ProfileBio)
	require.Equal(t, "About me", got.Title, "the mark changes nothing else")
	// A post that does not exist is left alone.
	require.NoError(t, k.SetPostProfileBio(ctx, 9999, true))
	_, found = k.GetPost(ctx, 9999)
	require.False(t, found)

	all, err := qs.ListPost(ctx, &types.QueryListPostRequest{})
	require.NoError(t, err)
	require.Len(t, all.Post, 2, "bios are listed unless the client asks otherwise")
	feed, err := qs.ListPost(ctx, &types.QueryListPostRequest{ExcludeProfileBios: true})
	require.NoError(t, err)
	require.Len(t, feed.Post, 1)
	require.Equal(t, other, feed.Post[0].Id)

	mine, err := qs.ListPostsByCreator(ctx, &types.QueryListPostsByCreatorRequest{Creator: creator})
	require.NoError(t, err)
	require.Len(t, mine.Posts, 2)
	mine, err = qs.ListPostsByCreator(ctx, &types.QueryListPostsByCreatorRequest{Creator: creator, ExcludeProfileBios: true})
	require.NoError(t, err)
	require.Len(t, mine.Posts, 1)
	require.Equal(t, other, mine.Posts[0].Id)

	require.NoError(t, k.SetPostProfileBio(ctx, bio, false))
	feed, err = qs.ListPost(ctx, &types.QueryListPostRequest{ExcludeProfileBios: true})
	require.NoError(t, err)
	require.Len(t, feed.Post, 2)
}

// TestProfileBioFilterByTag: the tag feed leaves a bio out on request too.
func TestProfileBioFilterByTag(t *testing.T) {
	k, ms, ctx, _, rep := setupMsgServerWithRep(t)
	qs := keeper.NewQueryServerImpl(k)
	rep.KnownTags = map[string]bool{"phoenix": true}

	create := func(title string) uint64 {
		resp, err := ms.CreatePost(ctx, &types.MsgCreatePost{
			Creator: tagTestCreator, Title: title, Body: "b", Tags: []string{"phoenix"},
		})
		require.NoError(t, err)
		return resp.Id
	}
	bio, other := create("About me"), create("A post")
	require.NoError(t, k.SetPostProfileBio(ctx, bio, true))

	all, err := qs.ListPostsByTag(ctx, &types.QueryListPostsByTagRequest{Tag: "phoenix"})
	require.NoError(t, err)
	require.Len(t, all.Posts, 2, "bios are listed unless the client asks otherwise")

	feed, err := qs.ListPostsByTag(ctx, &types.QueryListPostsByTagRequest{Tag: "phoenix", ExcludeProfileBios: true})
	require.NoError(t, err)
	require.Len(t, feed.Posts, 1)
	require.Equal(t, other, feed.Posts[0].Id)

	// Editing the bio keeps the mark: only x/season writes it.
	_, err = ms.UpdatePost(ctx, &types.MsgUpdatePost{
		Creator: tagTestCreator, Id: bio, Title: "About me, again", Body: "b2", Tags: []string{"phoenix"},
	})
	require.NoError(t, err)
	got, found := k.GetPost(ctx, bio)
	require.True(t, found)
	require.True(t, got.ProfileBio, "an edit must not clear the profile mark")
}
