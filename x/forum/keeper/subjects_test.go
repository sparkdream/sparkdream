package keeper_test

import (
	"context"
	"testing"
	"time"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"
	"github.com/stretchr/testify/require"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
)

// fakeSubjects answers for every subject kind in tests: a subject is known
// by its id, shown unless hidden, and managed by whoever the test names.
type fakeSubjects struct {
	hidden   map[uint64]bool
	missing  map[uint64]bool
	managers map[uint64][]string
}

func (s *fakeSubjects) SubjectVisible(_ context.Context, ids []uint64) bool {
	return !s.hidden[ids[0]] && !s.missing[ids[0]]
}

func (s *fakeSubjects) SubjectManagers(_ context.Context, ids []uint64) []string {
	return s.managers[ids[0]]
}

// subjectFixture wires one fake source for every kind and returns it with
// a category.
func subjectFixture(t *testing.T) (*fixture, *fakeSubjects, uint64) {
	t.Helper()
	f := initFixture(t)
	f.ctx = f.sdkCtx().WithBlockTime(time.Unix(1_800_000_000, 0))
	src := &fakeSubjects{hidden: map[uint64]bool{}, missing: map[uint64]bool{}, managers: map[uint64][]string{}}
	for _, kind := range types.SubjectKinds() {
		f.keeper.SetSubjectSource(kind, src)
	}
	return f, src, f.createTestCategory(t, "discussion").CategoryId
}

func (f *fixture) openThread(t *testing.T, creator string, cat uint64, subjects ...string) uint64 {
	t.Helper()
	before, err := f.keeper.PostSeq.Peek(f.ctx)
	require.NoError(t, err)
	_, err = f.msgServer.CreatePost(f.ctx, &types.MsgCreatePost{
		Creator: creator, CategoryId: cat, Content: "What do we think of this?", Subjects: subjects,
	})
	require.NoError(t, err)
	return before
}

func (f *fixture) discussions(t *testing.T, subject string) *types.QueryDiscussionsResponse {
	t.Helper()
	res, err := keeper.NewQueryServerImpl(f.keeper).Discussions(f.ctx, &types.QueryDiscussionsRequest{Subject: subject})
	require.NoError(t, err)
	return res
}

func threadIDs(threads []types.DiscussionThread) []uint64 {
	out := make([]uint64, 0, len(threads))
	for _, th := range threads {
		out = append(out, th.PostId)
	}
	return out
}

func TestParseSubject(t *testing.T) {
	for _, kind := range types.SubjectKinds() {
		good := kind + "/7"
		if kind == types.SubjectArtifactToken {
			good = kind + "/7/9"
		}
		_, ids, err := types.ParseSubject(good)
		require.NoError(t, err, good)
		require.NotEmpty(t, ids)
	}
	for _, bad := range []string{
		"", "blog/post", "blog/post/01", "blog/reply/3", "forum/post/3", "forum/poll/3",
		"rep/member/3", "rep/jury/3", "artifact/token/3", "artifact/class/3/4", "season/profile/1",
	} {
		_, _, err := types.ParseSubject(bad)
		require.ErrorIs(t, err, types.ErrInvalidSubject, bad)
	}
	// Id 0 is a spelling like any other: the first council proposal is 0.
	_, ids, err := types.ParseSubject("commons/proposal/0")
	require.NoError(t, err)
	require.Equal(t, []uint64{0}, ids)
	require.ErrorIs(t, types.ValidateSubjects([]string{"blog/post/1", "blog/post/1"}), types.ErrInvalidSubject)
	require.ErrorIs(t, types.ValidateSubjects([]string{"blog/post/1", "blog/post/2", "blog/post/3", "blog/post/4"}), types.ErrTooManySubjects)
}

func TestCreateThreadWithSubjects(t *testing.T) {
	f, src, cat := subjectFixture(t)

	id := f.openThread(t, testCreator, cat, "collect/collection/12", "rep/initiative/5")
	post, err := f.keeper.Post.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, []string{"collect/collection/12", "rep/initiative/5"}, post.Subjects)
	require.Zero(t, post.SubjectsUpdatedAt)
	require.Equal(t, []uint64{id}, threadIDs(f.discussions(t, "collect/collection/12").Threads))
	require.Equal(t, []uint64{id}, threadIDs(f.discussions(t, "rep/initiative/5").Threads))
	require.Empty(t, f.discussions(t, "rep/initiative/6").Threads)

	create := func(mut func(*types.MsgCreatePost)) error {
		msg := &types.MsgCreatePost{Creator: testCreator, CategoryId: cat, Content: "hello", Subjects: []string{"blog/post/3"}}
		mut(msg)
		_, err := f.msgServer.CreatePost(f.ctx, msg)
		return err
	}
	// A reply has no subjects.
	require.ErrorIs(t, create(func(m *types.MsgCreatePost) { m.ParentId = id }), types.ErrSubjectsNotAllowed)
	// Malformed, unknown kind, too many, duplicate.
	require.ErrorIs(t, create(func(m *types.MsgCreatePost) { m.Subjects = []string{"blog/post/03"} }), types.ErrInvalidSubject)
	require.ErrorIs(t, create(func(m *types.MsgCreatePost) { m.Subjects = []string{"rep/member/3"} }), types.ErrInvalidSubject)
	require.ErrorIs(t, create(func(m *types.MsgCreatePost) {
		m.Subjects = []string{"blog/post/1", "blog/post/2", "blog/post/3", "blog/post/4"}
	}), types.ErrTooManySubjects)
	// A subject that is missing or withheld.
	src.missing[40] = true
	require.ErrorIs(t, create(func(m *types.MsgCreatePost) { m.Subjects = []string{"blog/post/40"} }), types.ErrSubjectNotFound)
	src.hidden[41] = true
	require.ErrorIs(t, create(func(m *types.MsgCreatePost) { m.Subjects = []string{"blog/post/41"} }), types.ErrSubjectNotFound)
	// A non-member posts, but not about a subject.
	f.repKeeper.IsMemberFn = func(_ context.Context, addr sdk.AccAddress) bool { return addr.String() != testCreator2 }
	require.ErrorIs(t, create(func(m *types.MsgCreatePost) { m.Creator = testCreator2 }), types.ErrNotMember)
	require.NoError(t, create(func(m *types.MsgCreatePost) { m.Creator = testCreator2; m.Subjects = nil }))
}

func TestSubjectKindWithoutSource(t *testing.T) {
	f := initFixture(t)
	cat := f.createTestCategory(t, "discussion").CategoryId
	_, err := f.msgServer.CreatePost(f.ctx, &types.MsgCreatePost{
		Creator: testCreator, CategoryId: cat, Content: "hello", Subjects: []string{"blog/post/3"},
	})
	require.ErrorIs(t, err, types.ErrSubjectNotFound)
}

func TestSetThreadSubjects(t *testing.T) {
	f, src, cat := subjectFixture(t)
	id := f.openThread(t, testCreator, cat)

	set := func(creator string, postID uint64, subjects ...string) error {
		_, err := f.msgServer.SetThreadSubjects(f.ctx, &types.MsgSetThreadSubjects{Creator: creator, PostId: postID, Subjects: subjects})
		return err
	}

	// Attach an existing thread after the fact.
	f.advance(time.Hour)
	require.NoError(t, set(testCreator, id, "commons/proposal/7"))
	post, err := f.keeper.Post.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, []string{"commons/proposal/7"}, post.Subjects)
	require.Equal(t, f.sdkCtx().BlockTime().Unix(), post.SubjectsUpdatedAt)
	listed := f.discussions(t, "commons/proposal/7").Threads
	require.Len(t, listed, 1)
	require.Equal(t, post.SubjectsUpdatedAt, listed[0].SubjectsUpdatedAt)

	// Re-point: the old subject's list loses the thread, the new one gains it.
	require.NoError(t, set(testCreator, id, "rep/project/2", "gov/proposal/1"))
	require.Empty(t, f.discussions(t, "commons/proposal/7").Threads)
	require.Equal(t, []uint64{id}, threadIDs(f.discussions(t, "rep/project/2").Threads))
	require.Equal(t, []uint64{id}, threadIDs(f.discussions(t, "gov/proposal/1").Threads))

	// Same set in another order changes nothing.
	require.ErrorIs(t, set(testCreator, id, "gov/proposal/1", "rep/project/2"), types.ErrNoSubjectChange)
	// A duplicate is a malformed list, not "no change".
	require.ErrorIs(t, set(testCreator, id, "rep/project/2", "rep/project/2"), types.ErrInvalidSubject)
	// Only the author.
	require.ErrorIs(t, set(testCreator2, id, "rep/project/2"), types.ErrNotPostAuthor)
	// A new subject must be visible; one that stays is not checked again,
	// so the author can still drop the other.
	src.hidden[2] = true
	require.ErrorIs(t, set(testCreator, id, "rep/project/2", "blog/post/2"), types.ErrSubjectNotFound)
	require.NoError(t, set(testCreator, id, "rep/project/2"))
	src.hidden[2] = false

	// Only a member adds; anyone takes away.
	f.repKeeper.IsMemberFn = func(_ context.Context, _ sdk.AccAddress) bool { return false }
	require.ErrorIs(t, set(testCreator, id, "rep/project/2", "blog/post/9"), types.ErrNotMember)
	require.NoError(t, set(testCreator, id))
	f.repKeeper.IsMemberFn = nil
	require.Empty(t, f.discussions(t, "rep/project/2").Threads)

	// Replies, missing posts, hidden threads.
	reply := f.createTestPost(t, testCreator, id, cat)
	require.ErrorIs(t, set(testCreator, reply.PostId, "blog/post/1"), types.ErrSubjectsNotAllowed)
	require.ErrorIs(t, set(testCreator, 9999, "blog/post/1"), types.ErrPostNotFound)
	post, err = f.keeper.Post.Get(f.ctx, id)
	require.NoError(t, err)
	post.Status = types.PostStatus_POST_STATUS_HIDDEN
	require.NoError(t, f.keeper.Post.Set(f.ctx, id, post))
	require.ErrorIs(t, set(testCreator, id, "blog/post/1"), types.ErrSubjectsNotAllowed)
}

func TestSetThreadSubjectsAnonymousAndPoll(t *testing.T) {
	f, _, cat := subjectFixture(t)

	// An anonymous thread keeps the subjects it was created with.
	anon := f.openThread(t, shieldAddr(), cat, "blog/post/1")
	_, err := f.msgServer.SetThreadSubjects(f.ctx, &types.MsgSetThreadSubjects{Creator: shieldAddr(), PostId: anon})
	require.ErrorIs(t, err, types.ErrSubjectsNotAllowed)

	// A poll's thread takes subjects at opening and is fixed while open.
	pollID := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) { m.Subjects = []string{"rep/initiative/5"} })
	res := f.discussions(t, "rep/initiative/5")
	require.Equal(t, []uint64{pollID}, threadIDs(res.Threads))
	require.True(t, res.Threads[0].HasPoll)
	_, err = f.msgServer.SetThreadSubjects(f.ctx, &types.MsgSetThreadSubjects{Creator: testCreator, PostId: pollID, Subjects: []string{"rep/initiative/6"}})
	require.ErrorIs(t, err, types.ErrPollOpen)
}

func TestPinDiscussion(t *testing.T) {
	f, src, cat := subjectFixture(t)
	const subject = "collect/collection/12"
	src.managers[12] = []string{testCreator}

	var ids []uint64
	for i := 0; i < types.MaxDiscussionPins+1; i++ {
		ids = append(ids, f.openThread(t, testCreator2, cat, subject))
	}
	other := f.openThread(t, testCreator2, cat, "blog/post/1")

	pin := func(creator string, postID uint64) error {
		_, err := f.msgServer.PinDiscussion(f.ctx, &types.MsgPinDiscussion{Creator: creator, Subject: subject, PostId: postID})
		return err
	}
	unpin := func(creator string, postID uint64) error {
		_, err := f.msgServer.UnpinDiscussion(f.ctx, &types.MsgUnpinDiscussion{Creator: creator, Subject: subject, PostId: postID})
		return err
	}

	// Only a manager pins; the thread's author has no say over the list.
	require.ErrorIs(t, pin(testCreator2, ids[0]), types.ErrNotSubjectManager)
	// The thread must be a live discussion of this subject.
	require.ErrorIs(t, pin(testCreator, other), types.ErrThreadNotAboutSubject)
	require.ErrorIs(t, pin(testCreator, 9999), types.ErrPostNotFound)

	require.NoError(t, pin(testCreator, ids[1]))
	require.ErrorIs(t, pin(testCreator, ids[1]), types.ErrDiscussionAlreadyPinned)
	res := f.discussions(t, subject)
	require.Equal(t, []uint64{ids[1]}, threadIDs(res.Pinned))
	require.Equal(t, ids, threadIDs(res.Threads))
	for _, th := range res.Threads {
		require.Equal(t, th.PostId == ids[1], th.Pinned)
		require.False(t, th.ByManager)
	}

	// The list is full at MaxDiscussionPins.
	for _, id := range []uint64{ids[0], ids[2], ids[3], ids[4]} {
		require.NoError(t, pin(testCreator, id))
	}
	require.ErrorIs(t, pin(testCreator, ids[5]), types.ErrTooManyDiscussionPins)

	// A pinned thread that is re-pointed, hidden or deleted stops counting
	// and gives its seat back, with no cleanup.
	_, err := f.msgServer.SetThreadSubjects(f.ctx, &types.MsgSetThreadSubjects{Creator: testCreator2, PostId: ids[0], Subjects: []string{"blog/post/1"}})
	require.NoError(t, err)
	require.Equal(t, []uint64{ids[1], ids[2], ids[3], ids[4]}, threadIDs(f.discussions(t, subject).Pinned))
	require.NoError(t, pin(testCreator, ids[5]))
	require.Equal(t, []uint64{ids[1], ids[2], ids[3], ids[4], ids[5]}, threadIDs(f.discussions(t, subject).Pinned))

	_, err = f.msgServer.DeletePost(f.ctx, &types.MsgDeletePost{Creator: testCreator2, PostId: ids[2]})
	require.NoError(t, err)
	res = f.discussions(t, subject)
	require.Equal(t, []uint64{ids[1], ids[3], ids[4], ids[5]}, threadIDs(res.Pinned))
	require.Equal(t, []uint64{ids[1], ids[3], ids[4], ids[5]}, threadIDs(res.Threads))

	// Unpin: managers only, and only what is pinned.
	require.ErrorIs(t, unpin(testCreator2, ids[1]), types.ErrNotSubjectManager)
	require.ErrorIs(t, unpin(testCreator, ids[0]), types.ErrDiscussionNotPinned)
	require.NoError(t, unpin(testCreator, ids[1]))
	require.Equal(t, []uint64{ids[3], ids[4], ids[5]}, threadIDs(f.discussions(t, subject).Pinned))

	// Ownership moves: the old manager's pins stop counting and the new
	// manager pins and unpins; the old one can do neither.
	src.managers[12] = []string{testCreator2}
	res = f.discussions(t, subject)
	require.Empty(t, res.Pinned)
	for _, th := range res.Threads {
		require.True(t, th.ByManager)
		require.False(t, th.Pinned)
	}
	require.ErrorIs(t, pin(testCreator, ids[1]), types.ErrNotSubjectManager)
	require.NoError(t, pin(testCreator2, ids[1]))
	require.Equal(t, []uint64{ids[1]}, threadIDs(f.discussions(t, subject).Pinned))
	stored, err := f.keeper.DiscussionPins.Get(f.ctx, subject)
	require.NoError(t, err)
	require.Len(t, stored.Pins, 1, "pins that no longer count are dropped on the next pin")

	// A withheld subject has no list and takes no pins.
	pin2 := func(postID uint64) error { // pinned while shown, for the unpin below
		src.hidden[12] = false
		defer func() { src.hidden[12] = true }()
		return pin(testCreator2, postID)
	}
	src.hidden[12] = true
	res = f.discussions(t, subject)
	require.Empty(t, res.Pinned)
	require.Empty(t, res.Threads)
	require.ErrorIs(t, pin(testCreator2, ids[3]), types.ErrSubjectNotFound)
	// Its managers still unpin, and only they do.
	require.NoError(t, pin2(ids[3]))
	require.ErrorIs(t, unpin(testCreator, ids[3]), types.ErrNotSubjectManager)
	require.NoError(t, unpin(testCreator2, ids[3]))
	src.hidden[12] = false
	require.Equal(t, []uint64{ids[1]}, threadIDs(f.discussions(t, subject).Pinned))

	// The emergency stop covers both messages.
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.ForumPaused = true
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.ErrorIs(t, pin(testCreator2, ids[3]), types.ErrForumPaused)
	require.ErrorIs(t, unpin(testCreator2, ids[1]), types.ErrForumPaused)
	params.ForumPaused = false
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	// The last unpin removes the record.
	require.NoError(t, unpin(testCreator2, ids[1]))
	has, err := f.keeper.DiscussionPins.Has(f.ctx, subject)
	require.NoError(t, err)
	require.False(t, has)
}

// The pin of a thread that is hidden waits for the thread: it holds no seat
// and is not dropped when the manager pins something else, unless the list
// is full and its place is needed.
func TestPinOfHiddenThreadWaits(t *testing.T) {
	f, src, cat := subjectFixture(t)
	const subject = "collect/collection/12"
	src.managers[12] = []string{testCreator}
	var ids []uint64
	for i := 0; i < types.MaxDiscussionPins+2; i++ {
		ids = append(ids, f.openThread(t, testCreator2, cat, subject))
	}
	pin := func(postID uint64) error {
		_, err := f.msgServer.PinDiscussion(f.ctx, &types.MsgPinDiscussion{Creator: testCreator, Subject: subject, PostId: postID})
		return err
	}
	setStatus := func(postID uint64, status types.PostStatus) {
		post, err := f.keeper.Post.Get(f.ctx, postID)
		require.NoError(t, err)
		post.Status = status
		require.NoError(t, f.keeper.Post.Set(f.ctx, postID, post))
	}
	storedPins := func() []uint64 {
		stored, err := f.keeper.DiscussionPins.Get(f.ctx, subject)
		require.NoError(t, err)
		out := make([]uint64, 0, len(stored.Pins))
		for _, p := range stored.Pins {
			out = append(out, p.PostId)
		}
		return out
	}

	require.NoError(t, pin(ids[0]))
	setStatus(ids[0], types.PostStatus_POST_STATUS_HIDDEN)
	require.Empty(t, f.discussions(t, subject).Pinned)
	require.NoError(t, pin(ids[1]))
	require.Equal(t, []uint64{ids[0], ids[1]}, storedPins(), "the hidden thread's pin is kept")
	require.ErrorIs(t, pin(ids[0]), types.ErrThreadNotAboutSubject, "a hidden thread takes no new pin")

	// The thread comes back (an appeal restored it) with its pin.
	setStatus(ids[0], types.PostStatus_POST_STATUS_ACTIVE)
	require.Equal(t, []uint64{ids[0], ids[1]}, threadIDs(f.discussions(t, subject).Pinned))

	// Hidden again, it holds no seat: five live pins fit beside it, and the
	// fifth takes its place in the stored list, which never exceeds the
	// limit.
	setStatus(ids[0], types.PostStatus_POST_STATUS_HIDDEN)
	for _, id := range ids[2:5] {
		require.NoError(t, pin(id))
	}
	require.Equal(t, []uint64{ids[0], ids[1], ids[2], ids[3], ids[4]}, storedPins())
	require.NoError(t, pin(ids[5]))
	require.Equal(t, []uint64{ids[1], ids[2], ids[3], ids[4], ids[5]}, storedPins())
	require.ErrorIs(t, pin(ids[6]), types.ErrTooManyDiscussionPins)
	_, broken := keeper.DiscussionSubjectsInvariant(f.keeper)(f.sdkCtx())
	require.False(t, broken)
}

// A manager who migrates their key keeps their pins and the by_manager mark
// of the threads they wrote: both are stored under the old address, which
// can no longer sign.
func TestPinsFollowMemberKeyMigration(t *testing.T) {
	f, src, cat := subjectFixture(t)
	const subject = "collect/collection/12"
	oldAddr, newAddr := testCreator, testCreator2
	src.managers[12] = []string{oldAddr}
	id := f.openThread(t, oldAddr, cat, subject)
	_, err := f.msgServer.PinDiscussion(f.ctx, &types.MsgPinDiscussion{Creator: oldAddr, Subject: subject, PostId: id})
	require.NoError(t, err)

	// oldAddr -> newAddr: the collection is re-keyed to the new address,
	// the old one is a tombstone that passes no signer check.
	src.managers[12] = []string{newAddr}
	f.repKeeper.CanActAsFn = func(_ context.Context, signer, stored string) bool {
		return signer == newAddr && (stored == newAddr || stored == oldAddr)
	}
	f.repKeeper.SameMemberFn = func(_ context.Context, a, b string) bool {
		same := func(x string) bool { return x == oldAddr || x == newAddr }
		return a == b || (same(a) && same(b))
	}

	res := f.discussions(t, subject)
	require.Equal(t, []uint64{id}, threadIDs(res.Pinned))
	require.True(t, res.Pinned[0].ByManager)

	// The next pin keeps the one set before the migration.
	second := f.openThread(t, newAddr, cat, subject)
	_, err = f.msgServer.PinDiscussion(f.ctx, &types.MsgPinDiscussion{Creator: newAddr, Subject: subject, PostId: second})
	require.NoError(t, err)
	require.Equal(t, []uint64{id, second}, threadIDs(f.discussions(t, subject).Pinned))
	_, err = f.msgServer.PinDiscussion(f.ctx, &types.MsgPinDiscussion{Creator: oldAddr, Subject: subject, PostId: second})
	require.ErrorIs(t, err, types.ErrNotSubjectManager)
}

func TestDiscussionsSkipsHiddenAndPages(t *testing.T) {
	f, _, cat := subjectFixture(t)
	const subject = "reveal/contribution/3"
	var ids []uint64
	for i := 0; i < 4; i++ {
		ids = append(ids, f.openThread(t, testCreator, cat, subject))
	}
	post, err := f.keeper.Post.Get(f.ctx, ids[1])
	require.NoError(t, err)
	post.Status = types.PostStatus_POST_STATUS_HIDDEN
	require.NoError(t, f.keeper.Post.Set(f.ctx, ids[1], post))

	require.Equal(t, []uint64{ids[0], ids[2], ids[3]}, threadIDs(f.discussions(t, subject).Threads))

	qs := keeper.NewQueryServerImpl(f.keeper)
	page, err := qs.Discussions(f.ctx, &types.QueryDiscussionsRequest{Subject: subject, Pagination: &query.PageRequest{Limit: 2}})
	require.NoError(t, err)
	require.Equal(t, []uint64{ids[0], ids[2]}, threadIDs(page.Threads))
	require.NotEmpty(t, page.Pagination.NextKey)
	page, err = qs.Discussions(f.ctx, &types.QueryDiscussionsRequest{Subject: subject, Pagination: &query.PageRequest{Key: page.Pagination.NextKey, Limit: 2}})
	require.NoError(t, err)
	require.Equal(t, []uint64{ids[3]}, threadIDs(page.Threads))

	_, err = qs.Discussions(f.ctx, &types.QueryDiscussionsRequest{Subject: "rep/member/1"})
	require.Error(t, err)
}

func TestDiscussionGenesisRoundTrip(t *testing.T) {
	f, src, cat := subjectFixture(t)
	src.managers[12] = []string{testCreator}
	const subject = "collect/collection/12"
	kept := f.openThread(t, testCreator2, cat, subject, "blog/post/4")
	gone := f.openThread(t, testCreator2, cat, subject)
	_, err := f.msgServer.PinDiscussion(f.ctx, &types.MsgPinDiscussion{Creator: testCreator, Subject: subject, PostId: kept})
	require.NoError(t, err)
	_, err = f.msgServer.DeletePost(f.ctx, &types.MsgDeletePost{Creator: testCreator2, PostId: gone})
	require.NoError(t, err)

	exported, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	require.Len(t, exported.DiscussionPins, 1)

	g, gsrc, _ := subjectFixture(t)
	gsrc.managers[12] = []string{testCreator}
	require.NoError(t, g.keeper.InitGenesis(g.ctx, *exported))
	res := g.discussions(t, subject)
	require.Equal(t, []uint64{kept}, threadIDs(res.Threads))
	require.Equal(t, []uint64{kept}, threadIDs(res.Pinned))
	require.Equal(t, []uint64{kept}, threadIDs(g.discussions(t, "blog/post/4").Threads))
	again, err := g.keeper.ExportGenesis(g.ctx)
	require.NoError(t, err)
	require.Equal(t, exported.DiscussionPins, again.DiscussionPins)

	// Validation.
	bad := *exported
	bad.DiscussionPins = append([]types.DiscussionPins(nil), exported.DiscussionPins...)
	bad.DiscussionPins = append(bad.DiscussionPins, exported.DiscussionPins[0])
	require.Error(t, bad.Validate())
	bad.DiscussionPins = []types.DiscussionPins{{Subject: "rep/member/1", Pins: []types.DiscussionPin{{PostId: 1, PinnedBy: testCreator}}}}
	require.Error(t, bad.Validate())
	bad.DiscussionPins = []types.DiscussionPins{{Subject: subject}}
	require.Error(t, bad.Validate())
}

func TestDiscussionSubjectsInvariant(t *testing.T) {
	f, src, cat := subjectFixture(t)
	src.managers[12] = []string{testCreator}
	const subject = "collect/collection/12"
	kept := f.openThread(t, testCreator2, cat, subject, "blog/post/4")
	gone := f.openThread(t, testCreator2, cat, subject)
	_, err := f.msgServer.PinDiscussion(f.ctx, &types.MsgPinDiscussion{Creator: testCreator, Subject: subject, PostId: gone})
	require.NoError(t, err)
	_, err = f.msgServer.DeletePost(f.ctx, &types.MsgDeletePost{Creator: testCreator2, PostId: gone})
	require.NoError(t, err)
	_, err = f.msgServer.SetThreadSubjects(f.ctx, &types.MsgSetThreadSubjects{Creator: testCreator2, PostId: kept, Subjects: []string{"blog/post/4", "rep/project/1"}})
	require.NoError(t, err)

	inv := keeper.DiscussionSubjectsInvariant(f.keeper)
	msg, broken := inv(f.sdkCtx())
	require.False(t, broken, msg)

	// A stray index entry and a missing one are both breaches.
	require.NoError(t, f.keeper.ThreadsBySubject.Set(f.ctx, collections.Join("blog/post/9", kept)))
	_, broken = inv(f.sdkCtx())
	require.True(t, broken)
	require.NoError(t, f.keeper.ThreadsBySubject.Remove(f.ctx, collections.Join("blog/post/9", kept)))
	require.NoError(t, f.keeper.ThreadsBySubject.Remove(f.ctx, collections.Join("blog/post/4", kept)))
	_, broken = inv(f.sdkCtx())
	require.True(t, broken)
}
