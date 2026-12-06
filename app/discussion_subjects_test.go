package app

import (
	"testing"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"github.com/stretchr/testify/require"

	collecttypes "sparkdream/x/collect/types"
	forumtypes "sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"
)

// TestDiscussionSubjectSources: every subject kind x/forum accepts has a
// source wired, and nothing is wired for a kind the forum does not know.
func TestDiscussionSubjectSources(t *testing.T) {
	sources := (&App{}).discussionSubjectSources()
	kinds := forumtypes.SubjectKinds()
	require.Len(t, sources, len(kinds))
	for _, kind := range kinds {
		require.Contains(t, sources, kind)
		subject := kind + "/1"
		if kind == forumtypes.SubjectArtifactToken {
			subject = kind + "/1/1"
		}
		got, _, err := forumtypes.ParseSubject(subject)
		require.NoError(t, err)
		require.Equal(t, kind, got)
	}
}

// A project's accepted admins manage its discussions, and those of its
// initiatives, as its creator does; a member who was only invited does not.
func TestProjectAdminsManageDiscussions(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10})
	require.NoError(t, app.RepKeeper.Project.Set(ctx, 7, reptypes.Project{
		Id: 7, Creator: "creator", Admins: []string{"admin"}, InvitedAdmins: []string{"invited"},
	}))
	require.NoError(t, app.RepKeeper.Initiative.Set(ctx, 3, reptypes.Initiative{
		Id: 3, ProjectId: 7, Creator: "author", Assignee: "assignee",
	}))
	sources := app.discussionSubjectSources()
	require.Equal(t, []string{"creator", "admin"},
		sources[forumtypes.SubjectProject].SubjectManagers(ctx, []uint64{7}))
	require.ElementsMatch(t, []string{"author", "assignee", "creator", "admin"},
		sources[forumtypes.SubjectInitiative].SubjectManagers(ctx, []uint64{3}))
}

// Content that exists and is withheld is not a visible subject, but still
// names its managers: they must be able to unpin its discussions
// (MsgUnpinDiscussion works while the subject is withheld).
func TestWithheldSubjectKeepsManagers(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10})
	src := app.discussionSubjectSources()[forumtypes.SubjectCollection]

	coll := collecttypes.Collection{
		Id: 4, Owner: "owner",
		Status:     collecttypes.CollectionStatus_COLLECTION_STATUS_ACTIVE,
		Visibility: collecttypes.Visibility_VISIBILITY_PUBLIC,
	}
	require.NoError(t, app.CollectKeeper.Collection.Set(ctx, 4, coll))
	require.True(t, src.SubjectVisible(ctx, []uint64{4}))
	require.Equal(t, []string{"owner"}, src.SubjectManagers(ctx, []uint64{4}))

	coll.Visibility = collecttypes.Visibility_VISIBILITY_PRIVATE
	require.NoError(t, app.CollectKeeper.Collection.Set(ctx, 4, coll))
	require.False(t, src.SubjectVisible(ctx, []uint64{4}))
	require.Equal(t, []string{"owner"}, src.SubjectManagers(ctx, []uint64{4}))

	require.False(t, src.SubjectVisible(ctx, []uint64{5}))
	require.Empty(t, src.SubjectManagers(ctx, []uint64{5}))
}
