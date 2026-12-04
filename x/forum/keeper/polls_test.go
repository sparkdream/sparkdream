package keeper_test

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
	shieldtypes "sparkdream/x/shield/types"
)

// pollFixture is a fixture at a fixed block time with one category.
func pollFixture(t *testing.T) (*fixture, uint64) {
	t.Helper()
	f := initFixture(t)
	f.ctx = f.sdkCtx().WithBlockTime(time.Unix(1_800_000_000, 0))
	return f, f.createTestCategory(t, "polls").CategoryId
}

func (f *fixture) advance(d time.Duration) {
	f.ctx = f.sdkCtx().WithBlockTime(f.sdkCtx().BlockTime().Add(d))
}

func (f *fixture) openPollMsg(creator string, categoryID uint64) *types.MsgOpenPoll {
	return &types.MsgOpenPoll{
		Creator:         creator,
		CategoryId:      categoryID,
		Content:         "Which name for the garden?",
		Options:         []string{"phoenix", "aurora", "zenith"},
		DurationSeconds: 3600,
	}
}

func (f *fixture) openPoll(t *testing.T, creator string, categoryID uint64, mut func(*types.MsgOpenPoll)) uint64 {
	t.Helper()
	msg := f.openPollMsg(creator, categoryID)
	if mut != nil {
		mut(msg)
	}
	res, err := f.msgServer.OpenPoll(f.ctx, msg)
	require.NoError(t, err)
	return res.PostId
}

func (f *fixture) poll(t *testing.T, postID uint64) types.Poll {
	t.Helper()
	poll, err := f.keeper.Polls.Get(f.ctx, postID)
	require.NoError(t, err)
	return poll
}

func pollAddr(n byte) string {
	b := make([]byte, 20)
	for i := range b {
		b[i] = n
	}
	s, _ := testAddrCodec.BytesToString(b)
	return s
}

func shieldAddr() string {
	return authtypes.NewModuleAddress("shield").String()
}

func TestOpenPoll(t *testing.T) {
	f, cat := pollFixture(t)

	postID := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) { m.MinTrustLevel = 1 })

	root, err := f.keeper.Post.Get(f.ctx, postID)
	require.NoError(t, err)
	require.Equal(t, testCreator, root.Author)
	require.Equal(t, uint64(0), root.ParentId)
	require.Equal(t, "Which name for the garden?", root.Content)
	require.Zero(t, root.ExpirationTime, "a member's poll thread is permanent")

	poll := f.poll(t, postID)
	now := f.sdkCtx().BlockTime().Unix()
	require.Equal(t, types.Poll{
		PostId:        postID,
		Creator:       testCreator,
		Options:       []string{"phoenix", "aurora", "zenith"},
		MinTrustLevel: 1,
		OpenedAt:      now,
		Deadline:      now + 3600,
		Status:        types.PollStatus_POLL_STATUS_OPEN,
		Tallies:       []uint64{0, 0, 0},
	}, poll)

	has, err := f.keeper.PollQueue.Has(f.ctx, collections.Join(now+3600, postID))
	require.NoError(t, err)
	require.True(t, has)
	has, err = f.keeper.OpenPollsByCreator.Has(f.ctx, collections.Join(testCreator, postID))
	require.NoError(t, err)
	require.True(t, has)
}

func TestOpenPollRefusals(t *testing.T) {
	f, cat := pollFixture(t)

	cases := []struct {
		name string
		mut  func(*types.MsgOpenPoll)
		err  error
	}{
		{"one option", func(m *types.MsgOpenPoll) { m.Options = []string{"only"} }, types.ErrInvalidPoll},
		{"eleven options", func(m *types.MsgOpenPoll) {
			m.Options = nil
			for i := 0; i < 11; i++ {
				m.Options = append(m.Options, fmt.Sprintf("o%d", i))
			}
		}, types.ErrInvalidPoll},
		{"duplicate option", func(m *types.MsgOpenPoll) { m.Options = []string{"a", "a"} }, types.ErrInvalidPoll},
		{"blank option", func(m *types.MsgOpenPoll) { m.Options = []string{"a", "  "} }, types.ErrInvalidPoll},
		{"data URI option", func(m *types.MsgOpenPoll) { m.Options = []string{"a", "data:image/png;base64,AAAA"} }, types.ErrInvalidPoll},
		{"too short", func(m *types.MsgOpenPoll) { m.DurationSeconds = uint64(types.MinPollDurationSeconds) - 1 }, types.ErrInvalidPoll},
		{"too long", func(m *types.MsgOpenPoll) { m.DurationSeconds = uint64(types.MaxPollDurationSeconds) + 1 }, types.ErrInvalidPoll},
		{"audience above CORE", func(m *types.MsgOpenPoll) { m.MinTrustLevel = 5 }, types.ErrInvalidPoll},
		{"empty question", func(m *types.MsgOpenPoll) { m.Content = "" }, types.ErrEmptyContent},
		{"unknown category", func(m *types.MsgOpenPoll) { m.CategoryId = 999 }, types.ErrCategoryNotFound},
		{"anonymous creator", func(m *types.MsgOpenPoll) { m.Creator = shieldAddr() }, types.ErrNotMember},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := f.openPollMsg(testCreator, cat)
			tc.mut(msg)
			_, err := f.msgServer.OpenPoll(f.ctx, msg)
			require.ErrorIs(t, err, tc.err)
		})
	}

	// A refused opening spends no daily opening: the three allowed today
	// are all still there.
	for i := 0; i < types.MaxPollOpensPerCreatorPerDay; i++ {
		f.openPoll(t, testCreator, cat, nil)
	}
}

func TestOpenPollTrustLevelAndMembership(t *testing.T) {
	f, cat := pollFixture(t)

	// Default poll_min_trust_level is ESTABLISHED (2).
	f.repKeeper.GetTrustLevelFn = func(sdk.AccAddress) uint64 { return 1 }
	_, err := f.msgServer.OpenPoll(f.ctx, f.openPollMsg(testCreator, cat))
	require.ErrorIs(t, err, types.ErrPollTrustLevel)

	f.repKeeper.GetTrustLevelFn = func(sdk.AccAddress) uint64 { return 2 }
	f.repKeeper.IsActiveMemberFn = func(context.Context, sdk.AccAddress) bool { return false }
	_, err = f.msgServer.OpenPoll(f.ctx, f.openPollMsg(testCreator, cat))
	require.ErrorIs(t, err, types.ErrNotMember)

	// A creator may target an audience above their own level.
	f.repKeeper.IsActiveMemberFn = nil
	f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) { m.MinTrustLevel = 4 })

	// The param moves the bar.
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.PollMinTrustLevel = 3
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	_, err = f.msgServer.OpenPoll(f.ctx, f.openPollMsg(testCreator, cat))
	require.ErrorIs(t, err, types.ErrPollTrustLevel)

	params.ForumPaused = true
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	_, err = f.msgServer.OpenPoll(f.ctx, f.openPollMsg(testCreator, cat))
	require.ErrorIs(t, err, types.ErrForumPaused)
}

func TestOpenPollCaps(t *testing.T) {
	f, cat := pollFixture(t)

	var ids []uint64
	for i := 0; i < types.MaxOpenPollsPerCreator; i++ {
		ids = append(ids, f.openPoll(t, testCreator, cat, nil))
	}
	_, err := f.msgServer.OpenPoll(f.ctx, f.openPollMsg(testCreator, cat))
	require.ErrorIs(t, err, types.ErrTooManyOpenPolls)

	// Cancelling frees the open slot but not the day's opening.
	_, err = f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: ids[0]})
	require.NoError(t, err)
	posts, err := f.keeper.PostSeq.Peek(f.ctx)
	require.NoError(t, err)
	_, err = f.msgServer.OpenPoll(f.ctx, f.openPollMsg(testCreator, cat))
	require.ErrorIs(t, err, types.ErrPollRateLimit)
	after, err := f.keeper.PostSeq.Peek(f.ctx)
	require.NoError(t, err)
	require.Equal(t, posts, after, "an opening refused by the daily limit creates no thread")

	// Another member is not affected, and a new UTC day starts afresh.
	f.openPoll(t, testCreator2, cat, nil)
	f.advance(24 * time.Hour)
	require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix()))
	f.openPoll(t, testCreator, cat, nil)

	// The open cap counts polls opened from an address the member migrated
	// away from.
	f.repKeeper.RecentAddressesOfFn = func(_ context.Context, a string) []string {
		if a == pollAddr(9) {
			return []string{a, testCreator}
		}
		return []string{a}
	}
	f.openPoll(t, testCreator, cat, nil)
	f.openPoll(t, testCreator, cat, nil)
	_, err = f.msgServer.OpenPoll(f.ctx, f.openPollMsg(pollAddr(9), cat))
	require.ErrorIs(t, err, types.ErrTooManyOpenPolls)
}

func TestSecretPollDurationFollowsAnonymousWindow(t *testing.T) {
	// The test build compiles no anonymous-action window, so a secret poll
	// is bounded like an open one.
	require.Equal(t, types.MaxPollDurationSeconds, types.MaxSecretPollDurationSeconds())
	require.NoError(t, types.ValidatePollDuration(uint64(types.MaxPollDurationSeconds), true))
	require.ErrorIs(t, types.ValidatePollDuration(uint64(types.MaxPollDurationSeconds)+1, true), types.ErrInvalidPoll)
}

func TestVotePoll(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) { m.MinTrustLevel = 2 })
	vote := func(voter string, option uint64) error {
		_, err := f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: voter, PostId: postID, Option: option})
		return err
	}

	require.ErrorIs(t, vote(testCreator2, 3), types.ErrInvalidPollOption)
	_, err := f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator2, PostId: 999})
	require.ErrorIs(t, err, types.ErrPollNotFound)

	require.NoError(t, vote(testCreator2, 1))
	require.ErrorIs(t, vote(testCreator2, 0), types.ErrAlreadyVotedPoll, "a vote is final")
	// The creator is in the audience and may vote.
	require.NoError(t, vote(testCreator, 1))

	poll := f.poll(t, postID)
	require.Equal(t, []uint64{0, 2, 0}, poll.Tallies)
	require.Equal(t, uint64(2), poll.TotalVotes)
	stored, err := f.keeper.PollVotes.Get(f.ctx, collections.Join(postID, testCreator2))
	require.NoError(t, err)
	require.Equal(t, types.PollVote{PostId: postID, Voter: testCreator2, Option: 1}, stored)

	// A member who migrated keys cannot vote again from the new address.
	f.repKeeper.RecentAddressesOfFn = func(_ context.Context, a string) []string {
		if a == pollAddr(9) {
			return []string{a, testCreator2}
		}
		return []string{a}
	}
	require.ErrorIs(t, vote(pollAddr(9), 0), types.ErrAlreadyVotedPoll)
	f.repKeeper.RecentAddressesOfFn = nil

	// Below the audience level, and not a member.
	f.repKeeper.GetTrustLevelFn = func(sdk.AccAddress) uint64 { return 1 }
	require.ErrorIs(t, vote(pollAddr(10), 0), types.ErrPollTrustLevel)
	f.repKeeper.GetTrustLevelFn = nil
	f.repKeeper.IsActiveMemberFn = func(context.Context, sdk.AccAddress) bool { return false }
	require.ErrorIs(t, vote(pollAddr(10), 0), types.ErrNotMember)
	f.repKeeper.IsActiveMemberFn = nil

	// A shielded vote on an open-ballot poll is refused.
	f.ctx = shieldtypes.WithProvenTrustLevel(f.sdkCtx(), 2)
	require.ErrorIs(t, vote(shieldAddr(), 0), types.ErrPollIsOpenBallot)

	// A hidden thread takes no votes; a locked one does.
	root, err := f.keeper.Post.Get(f.ctx, postID)
	require.NoError(t, err)
	root.Status = types.PostStatus_POST_STATUS_HIDDEN
	require.NoError(t, f.keeper.Post.Set(f.ctx, postID, root))
	require.ErrorIs(t, vote(pollAddr(10), 0), types.ErrPollNotVotable)
	root.Status, root.Locked = types.PostStatus_POST_STATUS_ACTIVE, true
	require.NoError(t, f.keeper.Post.Set(f.ctx, postID, root))
	require.NoError(t, vote(pollAddr(10), 0))

	// Voting is open through the deadline second, then closed.
	f.advance(time.Hour)
	require.NoError(t, vote(pollAddr(11), 2))
	f.advance(time.Second)
	require.ErrorIs(t, vote(pollAddr(12), 2), types.ErrPollNotVotable)

	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.ForumPaused = true
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.ErrorIs(t, vote(pollAddr(12), 2), types.ErrForumPaused)
}

func TestVoteSecretPoll(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) {
		m.SecretBallot = true
		m.MinTrustLevel = 2
	})
	vote := func(ctx context.Context, voter string) error {
		_, err := f.msgServer.VotePoll(ctx, &types.MsgVotePoll{Voter: voter, PostId: postID, Option: 2})
		return err
	}

	// An open vote on a secret poll is refused.
	require.ErrorIs(t, vote(f.ctx, testCreator2), types.ErrPollIsSecret)

	// The shield module account with no proof in the context did not come
	// through a shielded exec.
	require.ErrorIs(t, vote(f.ctx, shieldAddr()), types.ErrPollTrustLevel)
	// The proof must name exactly the poll's level: not lower, not higher.
	require.ErrorIs(t, vote(shieldtypes.WithProvenTrustLevel(f.sdkCtx(), 1), shieldAddr()), types.ErrPollTrustLevel)
	require.ErrorIs(t, vote(shieldtypes.WithProvenTrustLevel(f.sdkCtx(), 3), shieldAddr()), types.ErrPollTrustLevel)

	// x/shield's nullifier allows one exec per member per poll; the handler
	// counts each one and records nobody.
	exact := shieldtypes.WithProvenTrustLevel(f.sdkCtx(), 2)
	require.NoError(t, vote(exact, shieldAddr()))
	require.NoError(t, vote(exact, shieldAddr()))

	poll := f.poll(t, postID)
	require.Equal(t, []uint64{0, 0, 2}, poll.Tallies)
	require.Equal(t, uint64(2), poll.TotalVotes)
	res, err := keeper.NewQueryServerImpl(f.keeper).PollVotes(f.ctx, &types.QueryPollVotesRequest{PostId: postID})
	require.NoError(t, err)
	require.Empty(t, res.Votes)

	// Closing a poll with no vote records queues nothing for pruning.
	f.advance(2 * time.Hour)
	require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix()))
	require.Equal(t, types.PollStatus_POLL_STATUS_CLOSED, f.poll(t, postID).Status)
	require.Empty(t, f.pruneQueue(t))
}

func (f *fixture) pruneQueue(t *testing.T) []collections.Pair[int64, uint64] {
	t.Helper()
	var keys []collections.Pair[int64, uint64]
	require.NoError(t, f.keeper.PollVotePruneQueue.Walk(f.ctx, nil, func(k collections.Pair[int64, uint64]) (bool, error) {
		keys = append(keys, k)
		return false, nil
	}))
	return keys
}

func TestCancelPoll(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, nil)

	_, err := f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator2, PostId: postID})
	require.ErrorIs(t, err, types.ErrNotPostAuthor)
	_, err = f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: 999})
	require.ErrorIs(t, err, types.ErrPollNotFound)

	_, err = f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: postID})
	require.NoError(t, err)
	poll := f.poll(t, postID)
	require.Equal(t, types.PollStatus_POLL_STATUS_CANCELLED, poll.Status)
	require.Equal(t, f.sdkCtx().BlockTime().Unix(), poll.ClosedAt)
	has, err := f.keeper.PollQueue.Has(f.ctx, collections.Join(poll.Deadline, postID))
	require.NoError(t, err)
	require.False(t, has)
	has, err = f.keeper.OpenPollsByCreator.Has(f.ctx, collections.Join(testCreator, postID))
	require.NoError(t, err)
	require.False(t, has)

	// The thread stays; the cancelled poll takes no votes and no second cancel.
	root, err := f.keeper.Post.Get(f.ctx, postID)
	require.NoError(t, err)
	require.Equal(t, types.PostStatus_POST_STATUS_ACTIVE, root.Status)
	_, err = f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator2, PostId: postID})
	require.ErrorIs(t, err, types.ErrPollNotVotable)
	_, err = f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: postID})
	require.ErrorIs(t, err, types.ErrPollNotVotable)

	// A poll with a vote cannot be cancelled.
	voted := f.openPoll(t, testCreator, cat, nil)
	_, err = f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator2, PostId: voted})
	require.NoError(t, err)
	_, err = f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: voted})
	require.ErrorIs(t, err, types.ErrPollHasVotes)
}

func TestPollFixesItsThread(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, nil)
	edit := func() error {
		_, err := f.msgServer.EditPost(f.ctx, &types.MsgEditPost{Creator: testCreator, PostId: postID, NewContent: "A different question?"})
		return err
	}
	freeze := func() error {
		_, err := f.msgServer.FreezeThread(f.ctx, &types.MsgFreezeThread{Creator: testAuthority, RootId: postID})
		return err
	}

	// The question is fixed while the poll is open, even before the first
	// vote: a vote already signed or sealed in a batch answers it as it is.
	require.ErrorIs(t, edit(), types.ErrPollOpen)
	require.ErrorIs(t, freeze(), types.ErrPollOpen)

	_, err := f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator2, PostId: postID})
	require.NoError(t, err)
	require.ErrorIs(t, edit(), types.ErrPollOpen)
	_, err = f.msgServer.DeletePost(f.ctx, &types.MsgDeletePost{Creator: testCreator, PostId: postID})
	require.ErrorIs(t, err, types.ErrPollHasVotes)

	// Once closed the question stays fixed, the thread may be archived (the
	// freeze no longer fails on the poll) and the author may delete it.
	f.advance(2 * time.Hour)
	require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix()))
	require.ErrorIs(t, edit(), types.ErrPollHasVotes)
	require.NotErrorIs(t, freeze(), types.ErrPollOpen)

	closed := f.poll(t, postID)
	_, err = f.msgServer.DeletePost(f.ctx, &types.MsgDeletePost{Creator: testCreator, PostId: postID})
	require.NoError(t, err)
	_, err = f.keeper.Polls.Get(f.ctx, postID)
	require.ErrorIs(t, err, collections.ErrNotFound)
	has, err := f.keeper.PollsByStatus.Has(f.ctx, collections.Join(uint64(types.PollStatus_POLL_STATUS_CLOSED), postID))
	require.NoError(t, err)
	require.False(t, has)
	// The vote record is re-queued for pruning at once.
	require.Equal(t, []collections.Pair[int64, uint64]{collections.Join(int64(0), postID)}, f.pruneQueue(t))
	require.NotEqual(t, int64(0), closed.ClosedAt+types.PollVoteRetentionSeconds)
	require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix()))
	require.Empty(t, f.pruneQueue(t))
	has, err = f.keeper.PollVotes.Has(f.ctx, collections.Join(postID, testCreator2))
	require.NoError(t, err)
	require.False(t, has)
}

func TestDeleteThreadWithUnvotedOpenPoll(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, nil)
	poll := f.poll(t, postID)

	_, err := f.msgServer.DeletePost(f.ctx, &types.MsgDeletePost{Creator: testCreator, PostId: postID})
	require.NoError(t, err)
	_, err = f.keeper.Polls.Get(f.ctx, postID)
	require.ErrorIs(t, err, collections.ErrNotFound)
	for _, check := range []func() (bool, error){
		func() (bool, error) { return f.keeper.PollQueue.Has(f.ctx, collections.Join(poll.Deadline, postID)) },
		func() (bool, error) {
			return f.keeper.OpenPollsByCreator.Has(f.ctx, collections.Join(testCreator, postID))
		},
		func() (bool, error) {
			return f.keeper.PollsByStatus.Has(f.ctx, collections.Join(uint64(types.PollStatus_POLL_STATUS_OPEN), postID))
		},
	} {
		has, err := check()
		require.NoError(t, err)
		require.False(t, has)
	}
	require.Empty(t, f.pruneQueue(t))
}

func TestEndBlockPolls(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) { m.DurationSeconds = 60 })
	const voters = types.MaxPollVotePrunesPerBlock + 5
	for i := 0; i < voters; i++ {
		addr := sdk.AccAddress(fmt.Sprintf("poll-voter-%09d", i)).String()
		_, err := f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: addr, PostId: postID, Option: uint64(i % 3)})
		require.NoError(t, err)
	}
	end := func() { require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix())) }
	countVotes := func() int {
		n := 0
		require.NoError(t, f.keeper.PollVotes.Walk(f.ctx, collections.NewPrefixedPairRange[uint64, string](postID),
			func(collections.Pair[uint64, string], types.PollVote) (bool, error) { n++; return false, nil }))
		return n
	}

	// Still open in the deadline second.
	f.advance(60 * time.Second)
	end()
	require.Equal(t, types.PollStatus_POLL_STATUS_OPEN, f.poll(t, postID).Status)

	// Closes the second after, even while the forum is paused.
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.ForumPaused = true
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	f.advance(time.Second)
	end()
	poll := f.poll(t, postID)
	require.Equal(t, types.PollStatus_POLL_STATUS_CLOSED, poll.Status)
	require.Equal(t, f.sdkCtx().BlockTime().Unix(), poll.ClosedAt)
	require.Equal(t, uint64(voters), poll.TotalVotes)
	due := poll.ClosedAt + types.PollVoteRetentionSeconds
	require.Equal(t, []collections.Pair[int64, uint64]{collections.Join(due, postID)}, f.pruneQueue(t))

	// Votes are kept through the retention, then pruned in capped batches;
	// the tallies stay.
	f.advance(time.Duration(types.PollVoteRetentionSeconds-1) * time.Second)
	end()
	require.Equal(t, voters, countVotes())
	f.advance(time.Second)
	end()
	require.Equal(t, 5, countVotes())
	require.Len(t, f.pruneQueue(t), 1)
	end()
	require.Zero(t, countVotes())
	require.Empty(t, f.pruneQueue(t))
	require.Equal(t, uint64(voters), f.poll(t, postID).TotalVotes)
}

func TestHiddenPostTombstoneRemovesPoll(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, nil)
	_, err := f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator2, PostId: postID})
	require.NoError(t, err)

	root, err := f.keeper.Post.Get(f.ctx, postID)
	require.NoError(t, err)
	root.Status = types.PostStatus_POST_STATUS_HIDDEN
	require.NoError(t, f.keeper.Post.Set(f.ctx, postID, root))
	require.NoError(t, f.keeper.SoftDeleteHiddenPostForTest(f.ctx, postID))

	_, err = f.keeper.Polls.Get(f.ctx, postID)
	require.ErrorIs(t, err, collections.ErrNotFound)
	require.Equal(t, []collections.Pair[int64, uint64]{collections.Join(int64(0), postID)}, f.pruneQueue(t))
}

func TestPollQueries(t *testing.T) {
	f, cat := pollFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	first := f.openPoll(t, testCreator, cat, nil)
	second := f.openPoll(t, testCreator2, cat, nil)
	cancelled := f.openPoll(t, testCreator, cat, nil)
	_, err := f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: cancelled})
	require.NoError(t, err)
	_, err = f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator2, PostId: first, Option: 2})
	require.NoError(t, err)

	got, err := qs.Poll(f.ctx, &types.QueryPollRequest{PostId: first})
	require.NoError(t, err)
	require.Equal(t, f.poll(t, first), got.Poll)
	_, err = qs.Poll(f.ctx, &types.QueryPollRequest{PostId: 999})
	require.Error(t, err)

	// Unspecified lists open polls; reverse gives newest first.
	open, err := qs.Polls(f.ctx, &types.QueryPollsRequest{})
	require.NoError(t, err)
	require.Len(t, open.Polls, 2)
	require.Equal(t, first, open.Polls[0].PostId)
	newest, err := qs.Polls(f.ctx, &types.QueryPollsRequest{Pagination: &query.PageRequest{Reverse: true, Limit: 1}})
	require.NoError(t, err)
	require.Len(t, newest.Polls, 1)
	require.Equal(t, second, newest.Polls[0].PostId)
	gone, err := qs.Polls(f.ctx, &types.QueryPollsRequest{Status: types.PollStatus_POLL_STATUS_CANCELLED})
	require.NoError(t, err)
	require.Len(t, gone.Polls, 1)
	require.Equal(t, cancelled, gone.Polls[0].PostId)

	votes, err := qs.PollVotes(f.ctx, &types.QueryPollVotesRequest{PostId: first})
	require.NoError(t, err)
	require.Equal(t, []types.PollVote{{PostId: first, Voter: testCreator2, Option: 2}}, votes.Votes)
	one, err := qs.PollVote(f.ctx, &types.QueryPollVoteRequest{PostId: first, Voter: testCreator2})
	require.NoError(t, err)
	require.Equal(t, uint64(2), one.Vote.Option)
	_, err = qs.PollVote(f.ctx, &types.QueryPollVoteRequest{PostId: first, Voter: testCreator})
	require.Error(t, err)

	// A hidden thread withholds the options, not the tallies.
	root, err := f.keeper.Post.Get(f.ctx, first)
	require.NoError(t, err)
	root.Status = types.PostStatus_POST_STATUS_HIDDEN
	require.NoError(t, f.keeper.Post.Set(f.ctx, first, root))
	got, err = qs.Poll(f.ctx, &types.QueryPollRequest{PostId: first})
	require.NoError(t, err)
	require.Equal(t, []string{"", "", ""}, got.Poll.Options)
	require.Equal(t, []uint64{0, 0, 1}, got.Poll.Tallies)
	open, err = qs.Polls(f.ctx, &types.QueryPollsRequest{})
	require.NoError(t, err)
	require.Equal(t, []string{"", "", ""}, open.Polls[0].Options)
	require.Equal(t, []string{"phoenix", "aurora", "zenith"}, open.Polls[1].Options)
}

// TestPollGenesisRoundTrip checks that an import rebuilds exactly the
// derived poll state the live chain holds: an open poll, a closed one with
// votes waiting for the retention, a cancelled one, and the orphaned votes
// of a removed poll.
func TestPollGenesisRoundTrip(t *testing.T) {
	f, cat := pollFixture(t)
	end := func() { require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix())) }

	closed := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) { m.DurationSeconds = 30 })
	removed := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) { m.DurationSeconds = 30 })
	for _, id := range []uint64{closed, removed} {
		_, err := f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator2, PostId: id})
		require.NoError(t, err)
	}
	f.advance(31 * time.Second)
	end()
	_, err := f.msgServer.DeletePost(f.ctx, &types.MsgDeletePost{Creator: testCreator, PostId: removed})
	require.NoError(t, err)
	cancelled := f.openPoll(t, testCreator2, cat, nil)
	_, err = f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator2, PostId: cancelled})
	require.NoError(t, err)
	open := f.openPoll(t, testCreator2, cat, nil)
	_, err = f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator, PostId: open})
	require.NoError(t, err)

	exported, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	require.Len(t, exported.Polls, 3)
	require.Len(t, exported.PollVotes, 3)
	require.Len(t, exported.PollOpenCounts, 2)

	g := initFixture(t)
	require.NoError(t, g.keeper.InitGenesis(g.ctx, *exported))
	again, err := g.keeper.ExportGenesis(g.ctx)
	require.NoError(t, err)
	require.Equal(t, exported.Polls, again.Polls)
	require.Equal(t, exported.PollVotes, again.PollVotes)
	require.Equal(t, exported.PollOpenCounts, again.PollOpenCounts)

	pairs := func(k keeper.Keeper, ctx context.Context) (out [][]string) {
		for _, set := range []collections.KeySet[collections.Pair[int64, uint64]]{k.PollQueue, k.PollVotePruneQueue} {
			var keys []string
			require.NoError(t, set.Walk(ctx, nil, func(key collections.Pair[int64, uint64]) (bool, error) {
				keys = append(keys, fmt.Sprintf("%d/%d", key.K1(), key.K2()))
				return false, nil
			}))
			out = append(out, keys)
		}
		var keys []string
		require.NoError(t, k.PollsByStatus.Walk(ctx, nil, func(key collections.Pair[uint64, uint64]) (bool, error) {
			keys = append(keys, fmt.Sprintf("%d/%d", key.K1(), key.K2()))
			return false, nil
		}))
		out = append(out, keys)
		keys = nil
		require.NoError(t, k.OpenPollsByCreator.Walk(ctx, nil, func(key collections.Pair[string, uint64]) (bool, error) {
			keys = append(keys, fmt.Sprintf("%s/%d", key.K1(), key.K2()))
			return false, nil
		}))
		return append(out, keys)
	}
	live := pairs(f.keeper, f.ctx)
	require.Len(t, live[0], 1, "one open poll is queued for its deadline")
	require.Len(t, live[1], 2, "the closed and the removed poll have votes to prune")
	require.Equal(t, live, pairs(g.keeper, g.ctx))
}

func TestPollGenesisValidation(t *testing.T) {
	post := types.Post{PostId: 1, Author: testCreator, Status: types.PostStatus_POST_STATUS_ACTIVE, Content: "q"}
	valid := types.Poll{
		PostId: 1, Creator: testCreator, Options: []string{"a", "b"}, OpenedAt: 10, Deadline: 20,
		Status: types.PollStatus_POLL_STATUS_OPEN, Tallies: []uint64{1, 0}, TotalVotes: 1,
	}
	gen := func(poll types.Poll, votes ...types.PollVote) types.GenesisState {
		gs := *types.DefaultGenesis()
		gs.PostMap = []types.Post{post}
		gs.Polls = []types.Poll{poll}
		gs.PollVotes = votes
		return gs
	}
	require.NoError(t, gen(valid, types.PollVote{PostId: 1, Voter: testCreator2}).Validate())

	bad := valid
	bad.PostId = 7
	require.ErrorContains(t, gen(bad).Validate(), "non-existent post")
	bad = valid
	bad.TotalVotes = 5
	require.ErrorContains(t, gen(bad).Validate(), "tallies sum")
	bad = valid
	bad.Tallies = []uint64{1}
	require.ErrorContains(t, gen(bad).Validate(), "tallies for")
	bad = valid
	bad.Status = types.PollStatus_POLL_STATUS_UNSPECIFIED
	require.ErrorContains(t, gen(bad).Validate(), "invalid status")
	bad = valid
	bad.SecretBallot = true
	require.ErrorContains(t, gen(bad, types.PollVote{PostId: 1, Voter: testCreator2}).Validate(), "secret poll")
	require.ErrorContains(t, gen(valid, types.PollVote{PostId: 1, Voter: testCreator2, Option: 2}).Validate(), "names option")
	dup := gen(valid)
	dup.Polls = append(dup.Polls, valid)
	require.ErrorContains(t, dup.Validate(), "duplicated poll")

	// An open open-ballot poll has a record for every counted vote.
	require.ErrorContains(t, gen(valid).Validate(), "vote records for a tally")
	require.ErrorContains(t, gen(valid, types.PollVote{PostId: 1, Voter: testCreator2, Option: 1}).Validate(), "vote records for a tally")
	// A closed poll's records may already be pruned.
	closed := valid
	closed.Status, closed.ClosedAt = types.PollStatus_POLL_STATUS_CLOSED, 20
	require.NoError(t, gen(closed).Validate())

	// It never holds more records than it counted, and a cancelled one none.
	require.NoError(t, gen(closed, types.PollVote{PostId: 1, Voter: testCreator2}).Validate())
	require.ErrorContains(t, gen(closed, types.PollVote{PostId: 1, Voter: testCreator2, Option: 1}).Validate(), "vote records for a tally")
	cancelled := valid
	cancelled.Status, cancelled.ClosedAt = types.PollStatus_POLL_STATUS_CANCELLED, 15
	cancelled.Tallies, cancelled.TotalVotes = []uint64{0, 0}, 0
	require.NoError(t, gen(cancelled).Validate())
	require.ErrorContains(t, gen(cancelled, types.PollVote{PostId: 1, Voter: testCreator2}).Validate(), "vote records for a tally")

	// Tallies that wrap around are refused, not summed.
	bad = valid
	bad.Tallies, bad.TotalVotes = []uint64{math.MaxUint64, 2}, 1
	require.ErrorContains(t, gen(bad).Validate(), "overflow")
	// The poll is its thread author's.
	bad = valid
	bad.Creator = testCreator2
	require.ErrorContains(t, gen(bad, types.PollVote{PostId: 1, Voter: testCreator2}).Validate(), "on a thread by")
	// Records without a key.
	require.ErrorContains(t, gen(valid, types.PollVote{PostId: 1, Voter: testCreator2}, types.PollVote{Voter: testCreator2}).Validate(), "no post_id")
	noCreator := gen(valid, types.PollVote{PostId: 1, Voter: testCreator2})
	noCreator.PollOpenCounts = []types.PollOpenCount{{Count: 1}}
	require.ErrorContains(t, noCreator.Validate(), "no creator")

	// A poll sits on a live thread root.
	vote := types.PollVote{PostId: 1, Voter: testCreator2}
	onReply := gen(valid, vote)
	onReply.PostMap = []types.Post{
		{PostId: 2, Author: testCreator, Status: types.PostStatus_POST_STATUS_ACTIVE, Content: "root"},
		{PostId: 1, ParentId: 2, RootId: 2, Author: testCreator, Status: types.PostStatus_POST_STATUS_ACTIVE, Content: "q"},
	}
	require.ErrorContains(t, onReply.Validate(), "on a reply")
	onDeleted := gen(valid, vote)
	onDeleted.PostMap[0].Status = types.PostStatus_POST_STATUS_DELETED
	require.ErrorContains(t, onDeleted.Validate(), "deleted thread root")
}

func TestMigratePollMinTrustLevel(t *testing.T) {
	f := initFixture(t)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	// A network that upgrades decodes the new param as zero.
	params.PollMinTrustLevel = 0
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.MigratePollMinTrustLevel(f.ctx))
	params, err = f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, types.DefaultPollMinTrustLevel, params.PollMinTrustLevel)
	require.NoError(t, params.Validate())
}

// x/shield asks IsShieldCompatible before it spends the voter's nullifier,
// and a member has one nullifier per poll: every refusal the handler would
// make from state must already be made here.
func TestVotePollIsShieldCompatible(t *testing.T) {
	f, cat := pollFixture(t)
	require.False(t, f.keeper.IsShieldCompatible(f.ctx, &types.MsgOpenPoll{}))
	require.False(t, f.keeper.IsShieldCompatible(f.ctx, &types.MsgCancelPoll{}))

	secret := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) {
		m.SecretBallot = true
		m.MinTrustLevel = 2
	})
	open := f.openPoll(t, testCreator, cat, nil)
	ok := func(ctx context.Context, postID, option uint64) bool {
		return f.keeper.IsShieldCompatible(ctx, &types.MsgVotePoll{Voter: shieldAddr(), PostId: postID, Option: option})
	}
	proving := func(level uint32) context.Context { return shieldtypes.WithProvenTrustLevel(f.sdkCtx(), level) }

	require.True(t, ok(proving(2), secret, 0))
	require.True(t, ok(f.ctx, secret, 0), "without a level in the context only state is checked")
	require.False(t, ok(proving(3), secret, 0), "a higher level than the poll's")
	require.False(t, ok(proving(1), secret, 0), "a lower level than the poll's")
	require.False(t, ok(proving(2), secret, 3), "option out of range")
	require.False(t, ok(proving(0), open, 0), "an open-ballot poll")
	require.False(t, ok(proving(2), 999, 0), "no such poll")
	require.False(t, f.keeper.IsShieldCompatible(proving(2), &types.MsgVotePoll{Voter: testCreator2, PostId: secret}),
		"a voter that is not the shield account")

	// A paused forum takes no votes, and the pause spends no nullifier.
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.ForumPaused = true
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.False(t, ok(proving(2), secret, 0), "forum paused")
	params.ForumPaused = false
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.True(t, ok(proving(2), secret, 0))

	// A hidden root takes no votes; an overturned hide takes them again, and
	// the member's nullifier is still unspent.
	root, err := f.keeper.Post.Get(f.ctx, secret)
	require.NoError(t, err)
	root.Status = types.PostStatus_POST_STATUS_HIDDEN
	require.NoError(t, f.keeper.Post.Set(f.ctx, secret, root))
	require.False(t, ok(proving(2), secret, 0), "hidden root")
	root.Status = types.PostStatus_POST_STATUS_ACTIVE
	require.NoError(t, f.keeper.Post.Set(f.ctx, secret, root))
	require.True(t, ok(proving(2), secret, 0))

	// Past the deadline, and once closed.
	f.advance(2 * time.Hour)
	require.False(t, ok(proving(2), secret, 0), "past the deadline")
	require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix()))
	require.False(t, ok(proving(2), secret, 0), "closed")
}

// An open poll's question is fixed; cancelling it (possible only before the
// first vote) makes the thread an ordinary, editable one again.
func TestCancelledPollFreesTheQuestion(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, nil)
	_, err := f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: postID})
	require.NoError(t, err)
	_, err = f.msgServer.EditPost(f.ctx, &types.MsgEditPost{Creator: testCreator, PostId: postID, NewContent: "An ordinary thread now."})
	require.NoError(t, err)
}

// A member who moved keys is matched to the vote cast from the old address:
// the vote stays stored under the address that signed it, and the one-vote
// check and the PollVote query read every address of the member.
func TestVotePollAfterKeyMigration(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, nil)
	oldAddr, newAddr := pollAddr(21), pollAddr(22)

	_, err := f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: oldAddr, PostId: postID, Option: 2})
	require.NoError(t, err)

	f.repKeeper.RecentAddressesOfFn = func(_ context.Context, member string) []string {
		if member == newAddr {
			return []string{newAddr, oldAddr}
		}
		return []string{member}
	}
	_, err = f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: newAddr, PostId: postID, Option: 0})
	require.ErrorIs(t, err, types.ErrAlreadyVotedPoll, "the migrated key cannot vote again")
	require.Equal(t, uint64(1), f.poll(t, postID).TotalVotes)

	// Another member is not caught by the alias check.
	_, err = f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: pollAddr(23), PostId: postID, Option: 0})
	require.NoError(t, err)
	require.Equal(t, []uint64{1, 0, 1}, f.poll(t, postID).Tallies)
}

// The open-poll cap counts the polls a member opened from an earlier
// address too.
func TestOpenPollCapCountsMigratedAddresses(t *testing.T) {
	f, cat := pollFixture(t)
	oldAddr, newAddr := pollAddr(31), pollAddr(32)
	for i := 0; i < types.MaxOpenPollsPerCreator; i++ {
		f.openPoll(t, oldAddr, cat, nil)
	}
	f.repKeeper.RecentAddressesOfFn = func(_ context.Context, member string) []string {
		if member == newAddr {
			return []string{newAddr, oldAddr}
		}
		return []string{member}
	}
	_, err := f.msgServer.OpenPoll(f.ctx, f.openPollMsg(newAddr, cat))
	require.ErrorIs(t, err, types.ErrTooManyOpenPolls)
}

// An ephemeral thread that reaches its TTL is hard-deleted by the EndBlocker,
// and its poll goes with it.
func TestExpiredThreadRemovesPoll(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, nil)
	_, err := f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator2, PostId: postID, Option: 0})
	require.NoError(t, err)

	// The author left the membership, so the root is ephemeral and due.
	markNonMember(f)
	now := f.sdkCtx().BlockTime().Unix()
	post, err := f.keeper.Post.Get(f.ctx, postID)
	require.NoError(t, err)
	post.ExpirationTime = now - 1
	require.NoError(t, f.keeper.Post.Set(f.ctx, postID, post))
	require.NoError(t, f.keeper.ExpirationQueue.Set(f.ctx, collections.Join(post.ExpirationTime, postID)))

	require.NoError(t, f.keeper.EndBlocker(f.ctx))

	_, err = f.keeper.Post.Get(f.ctx, postID)
	require.Error(t, err, "the expired root is gone")
	has, err := f.keeper.Polls.Has(f.ctx, postID)
	require.NoError(t, err)
	require.False(t, has, "the poll went with its thread")
	for _, st := range []types.PollStatus{types.PollStatus_POLL_STATUS_OPEN, types.PollStatus_POLL_STATUS_CLOSED} {
		res, err := keeper.NewQueryServerImpl(f.keeper).Polls(f.ctx, &types.QueryPollsRequest{Status: st})
		require.NoError(t, err)
		require.Empty(t, res.Polls)
	}
	// Its vote record is pruned at once: either already, or queued at time 0.
	voted, err := f.keeper.PollVotes.Has(f.ctx, collections.Join(postID, testCreator2))
	require.NoError(t, err)
	if voted {
		require.Equal(t, []collections.Pair[int64, uint64]{collections.Join(int64(0), postID)}, f.pruneQueue(t))
	} else {
		require.Empty(t, f.pruneQueue(t))
	}
}

// poll_min_trust_level is an operational param: the Commons Operations
// Committee path moves it, and it is bounded like any trust level.
func TestPollMinTrustLevelIsOperational(t *testing.T) {
	f, cat := pollFixture(t)
	authority, err := f.addressCodec.BytesToString(f.keeper.GetAuthority())
	require.NoError(t, err)

	op := types.DefaultForumOperationalParams()
	op.PollMinTrustLevel = 5
	_, err = f.msgServer.UpdateOperationalParams(f.ctx, &types.MsgUpdateOperationalParams{Authority: authority, OperationalParams: op})
	require.Error(t, err)

	op.PollMinTrustLevel = 0
	_, err = f.msgServer.UpdateOperationalParams(f.ctx, &types.MsgUpdateOperationalParams{Authority: authority, OperationalParams: op})
	require.NoError(t, err)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, uint32(0), params.PollMinTrustLevel)

	// With the bar at NEW, a NEW member opens a poll.
	f.repKeeper.GetTrustLevelFn = func(sdk.AccAddress) uint64 { return 0 }
	f.openPoll(t, testCreator, cat, nil)
}

// A poll past its deadline closes; its creator can no longer cancel it, even
// before the EndBlocker has marked it CLOSED.
func TestCancelPollPastDeadline(t *testing.T) {
	f, cat := pollFixture(t)
	postID := f.openPoll(t, testCreator, cat, nil)

	f.advance(time.Hour)
	// The deadline second is still open.
	other := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) { m.DurationSeconds = 7200 })
	f.advance(time.Second)
	_, err := f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: postID})
	require.ErrorIs(t, err, types.ErrPollNotVotable)
	_, err = f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: other})
	require.NoError(t, err)

	require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix()))
	require.Equal(t, types.PollStatus_POLL_STATUS_CLOSED, f.poll(t, postID).Status)
}

// The poll invariant holds through a poll's whole life, vote pruning and
// thread removal included, and catches a derived entry out of step.
func TestPollConsistencyInvariant(t *testing.T) {
	f, cat := pollFixture(t)
	holds := func(step string) {
		t.Helper()
		msg, broken := keeper.PollConsistencyInvariant(f.keeper)(f.sdkCtx())
		require.False(t, broken, "%s: %s", step, msg)
	}
	holds("empty")

	voted := f.openPoll(t, testCreator, cat, nil)
	secret := f.openPoll(t, testCreator, cat, func(m *types.MsgOpenPoll) { m.SecretBallot = true })
	withdrawn := f.openPoll(t, testCreator, cat, nil)
	removed := f.openPoll(t, testCreator2, cat, nil)
	holds("opened")

	for _, id := range []uint64{voted, removed} {
		_, err := f.msgServer.VotePoll(f.ctx, &types.MsgVotePoll{Voter: testCreator2, PostId: id, Option: 1})
		require.NoError(t, err)
	}
	_, err := f.msgServer.VotePoll(shieldtypes.WithProvenTrustLevel(f.sdkCtx(), 0), &types.MsgVotePoll{Voter: shieldAddr(), PostId: secret})
	require.NoError(t, err)
	_, err = f.msgServer.CancelPoll(f.ctx, &types.MsgCancelPoll{Creator: testCreator, PostId: withdrawn})
	require.NoError(t, err)
	holds("voted and cancelled")

	f.advance(2 * time.Hour)
	require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix()))
	holds("closed")

	// A closed poll's thread is deleted with votes still stored.
	_, err = f.msgServer.DeletePost(f.ctx, &types.MsgDeletePost{Creator: testCreator2, PostId: removed})
	require.NoError(t, err)
	holds("thread deleted")
	require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix()))
	holds("removed poll's votes pruned")

	f.advance(time.Duration(types.PollVoteRetentionSeconds+1) * time.Second)
	require.NoError(t, f.keeper.EndBlockPolls(f.ctx, f.sdkCtx().BlockTime().Unix()))
	holds("retention over")
	has, err := f.keeper.PollVotes.Has(f.ctx, collections.Join(voted, testCreator2))
	require.NoError(t, err)
	require.False(t, has)

	// A tally with no vote behind it on an open poll, and a stale queue entry.
	open := f.openPoll(t, testCreator2, cat, nil)
	poll := f.poll(t, open)
	poll.Tallies[0], poll.TotalVotes = 1, 1
	require.NoError(t, f.keeper.Polls.Set(f.ctx, open, poll))
	msg, broken := keeper.PollConsistencyInvariant(f.keeper)(f.sdkCtx())
	require.True(t, broken)
	require.Contains(t, msg, "vote records")
	poll.Tallies[0], poll.TotalVotes = 0, 0
	require.NoError(t, f.keeper.Polls.Set(f.ctx, open, poll))
	holds("restored")
	require.NoError(t, f.keeper.PollQueue.Set(f.ctx, collections.Join(int64(5), voted)))
	msg, broken = keeper.PollConsistencyInvariant(f.keeper)(f.sdkCtx())
	require.True(t, broken)
	require.Contains(t, msg, "deadline queue entry")
}
