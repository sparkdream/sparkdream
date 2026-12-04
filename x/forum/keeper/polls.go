package keeper

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/forum/types"
	shieldtypes "sparkdream/x/shield/types"
)

// Member polls (docs/x-forum-spec.md §18): a non-binding, single-choice
// question a member puts to other members. A poll is attached to a thread
// root and keyed by the root's post id; the root's content is the question,
// so moderation, tags and media labels are the thread's own.

// removedPollPruneDue is the PollVotePruneQueue time of a removed poll's
// vote records: always due. A constant, so a genesis import (which cannot
// know when the poll was removed) rebuilds the same queue entry.
const removedPollPruneDue int64 = 0

// pollStatusIndexKey is a poll status as the first half of a PollsByStatus
// key. The enum is never negative.
func pollStatusIndexKey(status types.PollStatus) uint64 {
	return commontypes.Saturate[uint64](status)
}

// pollVotePruneDue is when a closed poll's vote records are pruned.
func pollVotePruneDue(p types.Poll) int64 {
	return p.ClosedAt + types.PollVoteRetentionSeconds
}

// pollHasVoteRecords reports whether any open vote is stored for the poll.
func (k Keeper) pollHasVoteRecords(ctx context.Context, postID uint64) (bool, error) {
	found := false
	err := k.PollVotes.Walk(ctx, collections.NewPrefixedPairRange[uint64, string](postID),
		func(collections.Pair[uint64, string], types.PollVote) (bool, error) {
			found = true
			return true, nil
		})
	return found, err
}

// countOpenPollsOf counts the open polls of a member across the addresses
// the member has signed with recently (key migration).
func (k Keeper) countOpenPollsOf(ctx context.Context, creator string) (int, error) {
	n := 0
	for _, addr := range k.recentAddressesOf(ctx, creator) {
		if n >= types.MaxOpenPollsPerCreator {
			break
		}
		err := k.OpenPollsByCreator.Walk(ctx, collections.NewPrefixedPairRange[string, uint64](addr),
			func(collections.Pair[string, uint64]) (bool, error) {
				n++
				return n >= types.MaxOpenPollsPerCreator, nil
			})
		if err != nil {
			return 0, err
		}
	}
	return n, nil
}

// pollOpenBucket returns the creator's poll-opening bucket for the current
// UTC day, and refuses with ErrPollRateLimit when it already holds
// MaxPollOpensPerCreatorPerDay. The bucket is keyed by the signing address
// and starts afresh when the day changes; cancelling never decrements it.
// OpenPoll reads it before it creates the thread, so a refused opening
// creates nothing, and stores it with recordPollOpen once the thread exists.
func (k Keeper) pollOpenBucket(ctx context.Context, creator string, now int64) (types.PollOpenCount, error) {
	day := now / 86400
	bucket, err := k.PollOpenCounts.Get(ctx, creator)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return types.PollOpenCount{}, err
	}
	if err != nil || bucket.UtcDay != day {
		bucket = types.PollOpenCount{Creator: creator, UtcDay: day}
	}
	if bucket.Count >= types.MaxPollOpensPerCreatorPerDay {
		return types.PollOpenCount{}, errorsmod.Wrapf(types.ErrPollRateLimit, "%s already opened %d polls today (limit %d per UTC day)",
			creator, bucket.Count, types.MaxPollOpensPerCreatorPerDay)
	}
	return bucket, nil
}

// recordPollOpen counts one opening in a bucket pollOpenBucket returned.
func (k Keeper) recordPollOpen(ctx context.Context, bucket types.PollOpenCount) error {
	bucket.Count++
	return k.PollOpenCounts.Set(ctx, bucket.Creator, bucket)
}

// indexPoll writes a stored poll's derived entries: its status index, and
// for an open poll the per-creator index and the deadline queue.
func (k Keeper) indexPoll(ctx context.Context, poll types.Poll) error {
	if err := k.PollsByStatus.Set(ctx, collections.Join(pollStatusIndexKey(poll.Status), poll.PostId)); err != nil {
		return err
	}
	if poll.Status != types.PollStatus_POLL_STATUS_OPEN {
		return nil
	}
	if err := k.OpenPollsByCreator.Set(ctx, collections.Join(poll.Creator, poll.PostId)); err != nil {
		return err
	}
	return k.PollQueue.Set(ctx, collections.Join(poll.Deadline, poll.PostId))
}

// unindexPoll removes the derived entries indexPoll wrote for poll.
func (k Keeper) unindexPoll(ctx context.Context, poll types.Poll) error {
	if err := k.PollsByStatus.Remove(ctx, collections.Join(pollStatusIndexKey(poll.Status), poll.PostId)); err != nil {
		return err
	}
	if poll.Status != types.PollStatus_POLL_STATUS_OPEN {
		return nil
	}
	if err := k.OpenPollsByCreator.Remove(ctx, collections.Join(poll.Creator, poll.PostId)); err != nil {
		return err
	}
	return k.PollQueue.Remove(ctx, collections.Join(poll.Deadline, poll.PostId))
}

// endPoll moves an open poll to CLOSED or CANCELLED now. A closed poll that
// holds vote records is queued for their pruning after the retention; the
// poll record itself stays as long as its thread.
func (k Keeper) endPoll(ctx context.Context, poll *types.Poll, status types.PollStatus, now int64) error {
	if err := k.unindexPoll(ctx, *poll); err != nil {
		return err
	}
	poll.Status = status
	poll.ClosedAt = now
	if err := k.Polls.Set(ctx, poll.PostId, *poll); err != nil {
		return err
	}
	if err := k.indexPoll(ctx, *poll); err != nil {
		return err
	}
	hasVotes, err := k.pollHasVoteRecords(ctx, poll.PostId)
	if err != nil || !hasVotes {
		return err
	}
	return k.PollVotePruneQueue.Set(ctx, collections.Join(pollVotePruneDue(*poll), poll.PostId))
}

// removePoll deletes the poll of a thread root that became DELETED, if it
// has one: the record and its index entries go, and its vote records are
// queued for pruning at once. Every path that deletes a root calls it.
func (k Keeper) removePoll(ctx context.Context, postID uint64) error {
	poll, err := k.Polls.Get(ctx, postID)
	if errors.Is(err, collections.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := k.unindexPoll(ctx, poll); err != nil {
		return err
	}
	if err := k.Polls.Remove(ctx, postID); err != nil {
		return err
	}
	// A closed poll may already be queued at the end of its retention.
	if poll.Status == types.PollStatus_POLL_STATUS_CLOSED {
		if err := k.PollVotePruneQueue.Remove(ctx, collections.Join(pollVotePruneDue(poll), postID)); err != nil {
			return err
		}
	}
	hasVotes, err := k.pollHasVoteRecords(ctx, postID)
	if err != nil {
		return err
	}
	if hasVotes {
		if err := k.PollVotePruneQueue.Set(ctx, collections.Join(removedPollPruneDue, postID)); err != nil {
			return err
		}
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(pollEvent("poll_removed", postID,
		sdk.NewAttribute("tallies", formatTallies(poll.Tallies)),
		sdk.NewAttribute("total_votes", strconv.FormatUint(poll.TotalVotes, 10)),
	))
	return nil
}

// pollOf returns the poll of a thread root, if it has one. Replies never
// carry a poll, so callers pass roots only.
func (k Keeper) pollOf(ctx context.Context, postID uint64) (types.Poll, bool, error) {
	poll, err := k.Polls.Get(ctx, postID)
	if errors.Is(err, collections.ErrNotFound) {
		return types.Poll{}, false, nil
	}
	if err != nil {
		return types.Poll{}, false, err
	}
	return poll, true, nil
}

// acceptsShieldedPollVote reports whether a secret-ballot vote would pass
// every check of the VotePoll handler that state already decides: the forum
// is not paused, the voter is the shield module account, the poll is an open
// secret poll before its deadline on an active root, the option exists and,
// where x/shield supplied it, the proven trust level is exactly the poll's.
// x/shield calls it (through IsShieldCompatible) before spending the voter's
// nullifier. Every refusal VotePoll gains must be added here too.
func (k Keeper) acceptsShieldedPollVote(ctx context.Context, msg *types.MsgVotePoll) bool {
	if k.requireForumNotPaused(ctx) != nil || !k.isAnonymous(msg.Voter) {
		return false
	}
	poll, ok, err := k.pollOf(ctx, msg.PostId)
	if err != nil || !ok {
		return false
	}
	if !poll.SecretBallot || poll.Status != types.PollStatus_POLL_STATUS_OPEN ||
		sdk.UnwrapSDKContext(ctx).BlockTime().Unix() > poll.Deadline ||
		msg.Option >= uint64(len(poll.Options)) {
		return false
	}
	root, err := k.Post.Get(ctx, msg.PostId)
	if err != nil || root.Status != types.PostStatus_POST_STATUS_ACTIVE {
		return false
	}
	if proven, hasProof := shieldtypes.ProvenTrustLevel(ctx); hasProof && proven != poll.MinTrustLevel {
		return false
	}
	return true
}

// checkPollAllowsEdit refuses an edit of a thread root while its poll is
// open, and afterwards once the poll has a vote: the content is the question
// the votes answer. An open poll is closed to edits even before its first
// vote, because a vote already signed (or sealed in an encrypted batch) was
// cast on the content as it stood; a question opened by mistake is cancelled
// and asked again.
func (k Keeper) checkPollAllowsEdit(ctx context.Context, post types.Post) error {
	if post.ParentId != 0 {
		return nil
	}
	poll, ok, err := k.pollOf(ctx, post.PostId)
	if err != nil || !ok {
		return err
	}
	if poll.Status == types.PollStatus_POLL_STATUS_OPEN {
		return errorsmod.Wrapf(types.ErrPollOpen, "post %d is the question of an open poll; cancel the poll to change it", post.PostId)
	}
	if poll.TotalVotes > 0 {
		return errorsmod.Wrapf(types.ErrPollHasVotes, "post %d is the question of a poll with %d votes", post.PostId, poll.TotalVotes)
	}
	return nil
}

// checkPollAllowsDelete refuses the author's delete of a thread root whose
// poll is open and has votes. A poll with no votes, or one that has closed,
// goes with the thread.
func (k Keeper) checkPollAllowsDelete(ctx context.Context, post types.Post) error {
	if post.ParentId != 0 {
		return nil
	}
	poll, ok, err := k.pollOf(ctx, post.PostId)
	if err != nil || !ok {
		return err
	}
	if poll.Status == types.PollStatus_POLL_STATUS_OPEN && poll.TotalVotes > 0 {
		return errorsmod.Wrapf(types.ErrPollHasVotes, "post %d has an open poll with %d votes; delete it after the poll closes", post.PostId, poll.TotalVotes)
	}
	return nil
}

// checkPollAllowsFreeze refuses archiving a thread whose poll is open.
func (k Keeper) checkPollAllowsFreeze(ctx context.Context, rootID uint64) error {
	poll, ok, err := k.pollOf(ctx, rootID)
	if err != nil || !ok {
		return err
	}
	if poll.Status == types.PollStatus_POLL_STATUS_OPEN {
		return errorsmod.Wrapf(types.ErrPollOpen, "thread %d; archive it after the poll closes", rootID)
	}
	return nil
}

// EndBlockPolls closes polls whose deadline has passed and prunes the vote
// records of closed or removed polls, each pass capped per block. Voting
// stays open through the deadline second. It runs while the forum is
// paused: a pause stops votes, never the clock.
func (k Keeper) EndBlockPolls(ctx context.Context, now int64) error {
	if err := k.closeDuePolls(ctx, now); err != nil {
		return err
	}
	return k.pruneDuePollVotes(ctx, now)
}

func (k Keeper) closeDuePolls(ctx context.Context, now int64) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	rng := new(collections.Range[collections.Pair[int64, uint64]]).
		EndExclusive(collections.Join(now, uint64(0)))
	var due []collections.Pair[int64, uint64]
	if err := k.PollQueue.Walk(ctx, rng, func(key collections.Pair[int64, uint64]) (bool, error) {
		due = append(due, key)
		return len(due) >= types.MaxPollClosesPerBlock, nil
	}); err != nil {
		return err
	}
	for _, key := range due {
		poll, found, err := k.pollOf(ctx, key.K2())
		if err != nil {
			return err
		}
		if !found || poll.Status != types.PollStatus_POLL_STATUS_OPEN || poll.Deadline != key.K1() {
			// Stale entry: the poll moved on or is gone.
			if err := k.PollQueue.Remove(ctx, key); err != nil {
				return err
			}
			continue
		}
		if err := k.endPoll(ctx, &poll, types.PollStatus_POLL_STATUS_CLOSED, now); err != nil {
			return err
		}
		sdkCtx.EventManager().EmitEvent(pollEvent("poll_closed", poll.PostId,
			sdk.NewAttribute("tallies", formatTallies(poll.Tallies)),
			sdk.NewAttribute("total_votes", strconv.FormatUint(poll.TotalVotes, 10)),
		))
	}
	return nil
}

func (k Keeper) pruneDuePollVotes(ctx context.Context, now int64) error {
	budget := types.MaxPollVotePrunesPerBlock
	rng := new(collections.Range[collections.Pair[int64, uint64]]).
		EndInclusive(collections.Join(now, uint64(math.MaxUint64)))
	var due []collections.Pair[int64, uint64]
	if err := k.PollVotePruneQueue.Walk(ctx, rng, func(key collections.Pair[int64, uint64]) (bool, error) {
		due = append(due, key)
		// Each entry holds at least one vote, so no more than budget
		// entries can be served this block.
		return len(due) >= budget, nil
	}); err != nil {
		return err
	}
	for _, key := range due {
		if budget <= 0 {
			break
		}
		var votes []collections.Pair[uint64, string]
		if err := k.PollVotes.Walk(ctx, collections.NewPrefixedPairRange[uint64, string](key.K2()),
			func(voteKey collections.Pair[uint64, string], _ types.PollVote) (bool, error) {
				votes = append(votes, voteKey)
				// One past the budget tells whether any remain.
				return len(votes) > budget, nil
			}); err != nil {
			return err
		}
		remain := len(votes) > budget
		if remain {
			votes = votes[:budget]
		}
		for _, voteKey := range votes {
			if err := k.PollVotes.Remove(ctx, voteKey); err != nil {
				return err
			}
		}
		budget -= len(votes)
		if !remain {
			if err := k.PollVotePruneQueue.Remove(ctx, key); err != nil {
				return err
			}
		}
	}
	return nil
}

// withholdPollOptions blanks a poll's options for a query while its thread
// root is hidden: a hide withholds the question, and the options with it.
// The tallies stay.
func (k Keeper) withholdPollOptions(ctx context.Context, poll types.Poll) types.Poll {
	root, err := k.Post.Get(ctx, poll.PostId)
	if err == nil && root.Status != types.PostStatus_POST_STATUS_HIDDEN {
		return poll
	}
	poll.Options = make([]string, len(poll.Options))
	return poll
}

func formatTallies(tallies []uint64) string {
	parts := make([]string, len(tallies))
	for i, t := range tallies {
		parts[i] = strconv.FormatUint(t, 10)
	}
	return strings.Join(parts, ",")
}

// pollEvent builds a poll event with the poll's post id.
func pollEvent(kind string, postID uint64, attrs ...sdk.Attribute) sdk.Event {
	return sdk.NewEvent(kind, append([]sdk.Attribute{sdk.NewAttribute("post_id", fmt.Sprintf("%d", postID))}, attrs...)...)
}
