package keeper_test

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/blog/keeper"
	"sparkdream/x/blog/types"
	reptypes "sparkdream/x/rep/types"
)

// ContentRepInfo describes a post or a reply to x/rep's content reputation:
// the author, the tags the reputation is credited under (a reply uses its
// post's) and whether the content is live.
func TestContentRepInfo(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	author := sdk.AccAddress([]byte("content_rep_author__")).String()
	replier := sdk.AccAddress([]byte("content_rep_replier_")).String()

	postID := k.AppendPost(ctx, types.Post{
		Creator: author, Title: "Phoenix", Body: "body",
		Status: types.PostStatus_POST_STATUS_ACTIVE, Tags: []string{"art", "history"},
	})
	replyID := k.AppendReply(ctx, types.Reply{
		PostId: postID, Creator: replier, Body: "reply", Status: types.ReplyStatus_REPLY_STATUS_ACTIVE,
	})

	post := reptypes.StakeTargetType_STAKE_TARGET_BLOG_CONTENT
	reply := reptypes.StakeTargetType_STAKE_TARGET_BLOG_REPLY_CONTENT

	info, err := k.ContentRepInfo(ctx, post, postID)
	require.NoError(t, err)
	require.Equal(t, author, info.Author)
	require.Equal(t, []string{"art", "history"}, info.Tags)
	require.True(t, info.Live)

	info, err = k.ContentRepInfo(ctx, reply, replyID)
	require.NoError(t, err)
	require.Equal(t, replier, info.Author)
	require.Equal(t, []string{"art", "history"}, info.Tags, "a reply is credited under its post's tags")
	require.True(t, info.Live)

	// A reply is live only while its post is.
	stored, found := k.GetPost(ctx, postID)
	require.True(t, found)
	stored.Status = types.PostStatus_POST_STATUS_HIDDEN
	k.SetPost(ctx, stored)
	info, err = k.ContentRepInfo(ctx, post, postID)
	require.NoError(t, err)
	require.False(t, info.Live)
	info, err = k.ContentRepInfo(ctx, reply, replyID)
	require.NoError(t, err)
	require.False(t, info.Live)

	_, err = k.ContentRepInfo(ctx, post, 424242)
	require.Error(t, err)
	_, err = k.ContentRepInfo(ctx, reply, 424242)
	require.Error(t, err)
	_, err = k.ContentRepInfo(ctx, reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT, postID)
	require.Error(t, err)
}

// An author who deletes their own post or reply forfeits the reputation it
// earned. A reply deleted by the post's author does not cost the reply's
// author anything.
func TestDeleteForfeitsContentRep(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	srv := keeper.NewMsgServerImpl(k)
	author := sdk.AccAddress([]byte("content_rep_author__")).String()
	replier := sdk.AccAddress([]byte("content_rep_replier_")).String()

	postID := k.AppendPost(ctx, types.Post{Creator: author, Title: "Phoenix", Body: "body", Status: types.PostStatus_POST_STATUS_ACTIVE})
	ownReply := k.AppendReply(ctx, types.Reply{PostId: postID, Creator: replier, Body: "mine", Status: types.ReplyStatus_REPLY_STATUS_ACTIVE})
	moderated := k.AppendReply(ctx, types.Reply{PostId: postID, Creator: replier, Body: "theirs", Status: types.ReplyStatus_REPLY_STATUS_ACTIVE})

	// The post's author removes someone else's reply: nothing is forfeited.
	_, err := srv.DeleteReply(ctx, &types.MsgDeleteReply{Creator: author, Id: moderated})
	require.NoError(t, err)
	require.Empty(t, f.repKeeper.clawBackContentRepCalls)

	// The reply's own author deletes it: that reply's reputation is forfeited.
	_, err = srv.DeleteReply(ctx, &types.MsgDeleteReply{Creator: replier, Id: ownReply})
	require.NoError(t, err)
	require.Equal(t, []clawBackContentRepCall{
		{targetType: reptypes.StakeTargetType_STAKE_TARGET_BLOG_REPLY_CONTENT, targetID: ownReply},
	}, f.repKeeper.clawBackContentRepCalls)

	// A forfeit that cannot run fails the delete, so it cannot be skipped.
	f.repKeeper.clawBackContentRepErr = types.ErrUnauthorized
	_, err = srv.DeletePost(ctx, &types.MsgDeletePost{Creator: author, Id: postID})
	require.Error(t, err)
	stored, found := k.GetPost(ctx, postID)
	require.True(t, found)
	require.Equal(t, types.PostStatus_POST_STATUS_ACTIVE, stored.Status)

	f.repKeeper.clawBackContentRepErr = nil
	f.repKeeper.clawBackContentRepCalls = nil
	_, err = srv.DeletePost(ctx, &types.MsgDeletePost{Creator: author, Id: postID})
	require.NoError(t, err)
	require.Equal(t, []clawBackContentRepCall{
		{targetType: reptypes.StakeTargetType_STAKE_TARGET_BLOG_CONTENT, targetID: postID},
	}, f.repKeeper.clawBackContentRepCalls)
}
