package keeper

import (
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/forum/types"
)

// RegisterInvariants registers all forum module invariants.
func RegisterInvariants(ir sdk.InvariantRegistry, k Keeper) {
	ir.RegisterRoute(types.ModuleName, "post-counter", PostCounterInvariant(k))
	ir.RegisterRoute(types.ModuleName, "bounty-post-reference", BountyPostReferenceInvariant(k))
	ir.RegisterRoute(types.ModuleName, "thread-lock-consistency", ThreadLockConsistencyInvariant(k))
	ir.RegisterRoute(types.ModuleName, "category-root-index", CategoryRootIndexInvariant(k))
	ir.RegisterRoute(types.ModuleName, "hide-record-consistency", HideRecordConsistencyInvariant(k))
	ir.RegisterRoute(types.ModuleName, "poll-consistency", PollConsistencyInvariant(k))
	ir.RegisterRoute(types.ModuleName, "discussion-subjects", DiscussionSubjectsInvariant(k))
}

// DiscussionSubjectsInvariant checks the discussion index and the pinned
// lists (docs/x-forum-spec.md §19): only thread roots carry subjects, at
// most MaxThreadSubjects well-formed ones; ThreadsBySubject holds exactly
// the subjects of every root that is not DELETED, as InitGenesis rebuilds
// it; a pinned list is keyed by its subject, never empty, within
// MaxDiscussionPins and names each thread once. Whether a pin still counts
// is decided on read, so pins of threads that are gone are not a breach.
func DiscussionSubjectsInvariant(k Keeper) sdk.Invariant {
	const route = "discussion-subjects"
	return func(ctx sdk.Context) (string, bool) {
		var broken int
		var msg string
		fail := func(format string, args ...any) {
			broken++
			msg += "  " + fmt.Sprintf(format, args...) + "\n"
		}
		walkErr := func(what string, err error) (string, bool) {
			return sdk.FormatInvariant(types.ModuleName, route, fmt.Sprintf("error walking %s: %v", what, err)), true
		}

		// collections.Pair holds pointers, so it cannot key a map.
		type entry struct {
			subject string
			postID  uint64
		}
		want := map[entry]bool{}
		if err := k.Post.Walk(ctx, nil, func(id uint64, post types.Post) (bool, error) {
			if len(post.Subjects) == 0 {
				return false, nil
			}
			if post.ParentId != 0 {
				fail("reply %d carries subjects", id)
				return false, nil
			}
			if err := types.ValidateSubjects(post.Subjects); err != nil {
				fail("post %d: %v", id, err)
			}
			if post.Status != types.PostStatus_POST_STATUS_DELETED {
				for _, s := range post.Subjects {
					want[entry{s, id}] = true
				}
			}
			return false, nil
		}); err != nil {
			return walkErr("posts", err)
		}
		indexed := 0
		if err := k.ThreadsBySubject.Walk(ctx, nil, func(key collections.Pair[string, uint64]) (bool, error) {
			indexed++
			if !want[entry{key.K1(), key.K2()}] {
				fail("index entry (%s, %d) has no live root carrying the subject", key.K1(), key.K2())
			}
			return false, nil
		}); err != nil {
			return walkErr("the subject index", err)
		}
		if indexed < len(want) {
			fail("%d subject index entries for %d subjects on live roots", indexed, len(want))
		}

		if err := k.DiscussionPins.Walk(ctx, nil, func(subject string, pins types.DiscussionPins) (bool, error) {
			if pins.Subject != subject {
				fail("pinned list stored under %s names %s", subject, pins.Subject)
			}
			if _, _, err := types.ParseSubject(subject); err != nil {
				fail("pinned list %s: %v", subject, err)
			}
			if len(pins.Pins) == 0 || len(pins.Pins) > types.MaxDiscussionPins {
				fail("pinned list %s holds %d pins", subject, len(pins.Pins))
			}
			seen := map[uint64]bool{}
			for _, pin := range pins.Pins {
				if seen[pin.PostId] {
					fail("pinned list %s names post %d twice", subject, pin.PostId)
				}
				seen[pin.PostId] = true
			}
			return false, nil
		}); err != nil {
			return walkErr("the pinned lists", err)
		}

		return sdk.FormatInvariant(types.ModuleName, route,
			fmt.Sprintf("%d discussion subject inconsistencies\n%s", broken, msg)), broken > 0
	}
}

// PollConsistencyInvariant checks the member poll records against their
// thread roots, their vote records and the entries derived from them
// (docs/x-forum-spec.md §18): every poll sits on a live thread root of its
// creator, its tallies agree with its vote records, and the status index,
// the per-creator open index, the deadline queue and the vote prune queue
// hold exactly what the polls and votes call for, as InitGenesis rebuilds
// them.
func PollConsistencyInvariant(k Keeper) sdk.Invariant {
	const route = "poll-consistency"
	return func(ctx sdk.Context) (string, bool) {
		var broken int
		var msg string
		fail := func(format string, args ...any) {
			broken++
			msg += "  " + fmt.Sprintf(format, args...) + "\n"
		}
		walkErr := func(what string, err error) (string, bool) {
			return sdk.FormatInvariant(types.ModuleName, route, fmt.Sprintf("error walking %s: %v", what, err)), true
		}

		// Vote records per poll and option.
		votes := map[uint64]map[uint64]uint64{}
		if err := k.PollVotes.Walk(ctx, nil, func(key collections.Pair[uint64, string], v types.PollVote) (bool, error) {
			if v.PostId != key.K1() || v.Voter != key.K2() {
				fail("vote stored under (%d, %s) names (%d, %s)", key.K1(), key.K2(), v.PostId, v.Voter)
			}
			if votes[key.K1()] == nil {
				votes[key.K1()] = map[uint64]uint64{}
			}
			votes[key.K1()][v.Option]++
			return false, nil
		}); err != nil {
			return walkErr("poll votes", err)
		}

		polls := map[uint64]types.Poll{}
		if err := k.Polls.Walk(ctx, nil, func(id uint64, poll types.Poll) (bool, error) {
			polls[id] = poll
			if poll.PostId != id {
				fail("poll stored under %d names post %d", id, poll.PostId)
			}
			if err := poll.Validate(); err != nil {
				fail("%v", err)
				return false, nil
			}
			root, err := k.Post.Get(ctx, id)
			switch {
			case errors.Is(err, collections.ErrNotFound):
				fail("poll %d has no post", id)
			case err != nil:
				return true, err
			case root.ParentId != 0:
				fail("poll %d is on a reply", id)
			case root.Status == types.PostStatus_POST_STATUS_DELETED:
				fail("poll %d is on a deleted thread root", id)
			case root.Author != poll.Creator:
				fail("poll %d is by %s on a thread by %s", id, poll.Creator, root.Author)
			}

			open := poll.Status == types.PollStatus_POLL_STATUS_OPEN
			var records uint64
			for option, n := range votes[id] {
				records += n
				switch {
				case poll.SecretBallot:
					fail("secret poll %d has %d stored votes", id, n)
				case option >= uint64(len(poll.Tallies)):
					fail("poll %d has %d votes for option %d of %d", id, n, option, len(poll.Tallies))
				case n > poll.Tallies[option]:
					fail("poll %d: option %d has %d vote records for a tally of %d", id, option, n, poll.Tallies[option])
				}
			}
			if open && !poll.SecretBallot && records != poll.TotalVotes {
				fail("open poll %d has %d vote records for %d votes", id, records, poll.TotalVotes)
			}

			has, err := k.PollsByStatus.Has(ctx, collections.Join(pollStatusIndexKey(poll.Status), id))
			if err != nil {
				return true, err
			}
			if !has {
				fail("poll %d is missing from the status index under %s", id, poll.Status)
			}
			inCreator, err := k.OpenPollsByCreator.Has(ctx, collections.Join(poll.Creator, id))
			if err != nil {
				return true, err
			}
			inQueue, err := k.PollQueue.Has(ctx, collections.Join(poll.Deadline, id))
			if err != nil {
				return true, err
			}
			if inCreator != open || inQueue != open {
				fail("poll %d (%s): in the creator's open index %t, in the deadline queue %t", id, poll.Status, inCreator, inQueue)
			}
			if !open {
				queued, err := k.PollVotePruneQueue.Has(ctx, collections.Join(pollVotePruneDue(poll), id))
				if err != nil {
					return true, err
				}
				if queued != (records > 0) {
					fail("poll %d (%s) has %d vote records, queued for pruning %t", id, poll.Status, records, queued)
				}
			}
			return false, nil
		}); err != nil {
			return walkErr("polls", err)
		}

		// The votes of a removed poll wait in the prune queue, always due.
		for id, perOption := range votes {
			if _, stored := polls[id]; stored {
				continue
			}
			queued, err := k.PollVotePruneQueue.Has(ctx, collections.Join(removedPollPruneDue, id))
			if err != nil {
				return walkErr("the vote prune queue", err)
			}
			if !queued {
				fail("removed poll %d still has votes for %d options and is not queued for pruning", id, len(perOption))
			}
		}

		// No derived entry without its poll.
		if err := k.PollsByStatus.Walk(ctx, nil, func(key collections.Pair[uint64, uint64]) (bool, error) {
			if poll, ok := polls[key.K2()]; !ok || pollStatusIndexKey(poll.Status) != key.K1() {
				fail("status index entry (%d, %d) names no poll of that status", key.K1(), key.K2())
			}
			return false, nil
		}); err != nil {
			return walkErr("the status index", err)
		}
		if err := k.OpenPollsByCreator.Walk(ctx, nil, func(key collections.Pair[string, uint64]) (bool, error) {
			if poll, ok := polls[key.K2()]; !ok || poll.Creator != key.K1() || poll.Status != types.PollStatus_POLL_STATUS_OPEN {
				fail("open index entry (%s, %d) names no open poll of that creator", key.K1(), key.K2())
			}
			return false, nil
		}); err != nil {
			return walkErr("the open index", err)
		}
		if err := k.PollQueue.Walk(ctx, nil, func(key collections.Pair[int64, uint64]) (bool, error) {
			if poll, ok := polls[key.K2()]; !ok || poll.Deadline != key.K1() || poll.Status != types.PollStatus_POLL_STATUS_OPEN {
				fail("deadline queue entry (%d, %d) names no open poll with that deadline", key.K1(), key.K2())
			}
			return false, nil
		}); err != nil {
			return walkErr("the deadline queue", err)
		}
		if err := k.PollVotePruneQueue.Walk(ctx, nil, func(key collections.Pair[int64, uint64]) (bool, error) {
			poll, stored := polls[key.K2()]
			switch {
			case len(votes[key.K2()]) == 0:
				fail("prune queue entry (%d, %d) has no vote records left", key.K1(), key.K2())
			case !stored && key.K1() != removedPollPruneDue:
				fail("prune queue entry (%d, %d) of a removed poll is not due at once", key.K1(), key.K2())
			case stored && (poll.Status == types.PollStatus_POLL_STATUS_OPEN || pollVotePruneDue(poll) != key.K1()):
				fail("prune queue entry (%d, %d) does not match poll %d (%s)", key.K1(), key.K2(), key.K2(), poll.Status)
			}
			return false, nil
		}); err != nil {
			return walkErr("the vote prune queue", err)
		}

		return sdk.FormatInvariant(types.ModuleName, route,
			fmt.Sprintf("found %d poll consistency violations\n%s", broken, msg)), broken > 0
	}
}

// CategoryRootIndexInvariant checks that RootsByCategory holds exactly the
// stored thread roots that are not DELETED, each under its own category:
// what InitGenesis rebuilds from the posts.
func CategoryRootIndexInvariant(k Keeper) sdk.Invariant {
	const route = "category-root-index"
	return func(ctx sdk.Context) (string, bool) {
		var broken int
		var msg string

		err := k.RootsByCategory.Walk(ctx, nil, func(key collections.Pair[uint64, uint64]) (bool, error) {
			stale, err := k.staleCategoryRoot(ctx, key.K1(), key.K2())
			if err != nil {
				return true, err
			}
			if stale {
				broken++
				msg += fmt.Sprintf("  entry (category %d, post %d) names no live root of that category\n", key.K1(), key.K2())
			}
			return false, nil
		})
		if err != nil {
			return sdk.FormatInvariant(types.ModuleName, route, fmt.Sprintf("error walking index: %v", err)), true
		}

		err = k.Post.Walk(ctx, nil, func(id uint64, post types.Post) (bool, error) {
			if post.ParentId != 0 || post.Status == types.PostStatus_POST_STATUS_DELETED {
				return false, nil
			}
			has, err := k.RootsByCategory.Has(ctx, collections.Join(post.CategoryId, id))
			if err != nil {
				return true, err
			}
			if !has {
				broken++
				msg += fmt.Sprintf("  root %d is not indexed under category %d\n", id, post.CategoryId)
			}
			return false, nil
		})
		if err != nil {
			return sdk.FormatInvariant(types.ModuleName, route, fmt.Sprintf("error walking posts: %v", err)), true
		}

		return sdk.FormatInvariant(types.ModuleName, route,
			fmt.Sprintf("found %d category root index violations\n%s", broken, msg)), broken > 0
	}
}

// PostCounterInvariant checks that the PostSeq counter is greater than every
// stored post ID (no post ID >= the counter value).
func PostCounterInvariant(k Keeper) sdk.Invariant {
	return func(ctx sdk.Context) (string, bool) {
		postSeq, err := k.PostSeq.Peek(ctx)
		if err != nil {
			return sdk.FormatInvariant(types.ModuleName, "post-counter",
				fmt.Sprintf("failed to read post sequence: %v", err)), true
		}

		var broken int
		var msg string

		err = k.Post.Walk(ctx, nil, func(id uint64, post types.Post) (bool, error) {
			if post.PostId >= postSeq {
				broken++
				msg += fmt.Sprintf("  post ID %d >= PostSeq %d\n", post.PostId, postSeq)
			}
			return false, nil
		})
		if err != nil {
			return sdk.FormatInvariant(types.ModuleName, "post-counter",
				fmt.Sprintf("error walking posts: %v", err)), true
		}

		return sdk.FormatInvariant(types.ModuleName, "post-counter",
			fmt.Sprintf("found %d post counter violations\n%s", broken, msg)), broken > 0
	}
}

// BountyPostReferenceInvariant checks that every open bounty (ACTIVE or
// suspended) references an existing root post and is the one its thread
// index points to (FRM-25: a suspended bounty without its index entry is
// unreachable by moderation reconciliation).
func BountyPostReferenceInvariant(k Keeper) sdk.Invariant {
	return func(ctx sdk.Context) (string, bool) {
		var broken int
		var msg string

		err := k.Bounty.Walk(ctx, nil, func(id uint64, bounty types.Bounty) (bool, error) {
			if !bounty.IsOpen() {
				return false, nil
			}

			_, err := k.Post.Get(ctx, bounty.ThreadId)
			if err != nil {
				broken++
				msg += fmt.Sprintf("  bounty %d references non-existent root post %d\n",
					id, bounty.ThreadId)
			}
			if indexed, err := k.ActiveBountyByThread.Get(ctx, bounty.ThreadId); err != nil || indexed != id {
				broken++
				msg += fmt.Sprintf("  open bounty %d is not the thread index entry of thread %d\n",
					id, bounty.ThreadId)
			}
			return false, nil
		})
		if err != nil {
			return sdk.FormatInvariant(types.ModuleName, "bounty-post-reference",
				fmt.Sprintf("error walking bounties: %v", err)), true
		}

		return sdk.FormatInvariant(types.ModuleName, "bounty-post-reference",
			fmt.Sprintf("found %d bounty reference violations\n%s", broken, msg)), broken > 0
	}
}

// ThreadLockConsistencyInvariant checks that every ThreadLockRecord
// references an existing root post that is locked by the record's sentinel
// (an authority record from a committee or council lock has no sentinel).
func ThreadLockConsistencyInvariant(k Keeper) sdk.Invariant {
	return func(ctx sdk.Context) (string, bool) {
		var broken int
		var msg string

		err := k.ThreadLockRecord.Walk(ctx, nil, func(rootID uint64, tlr types.ThreadLockRecord) (bool, error) {
			post, err := k.Post.Get(ctx, rootID)
			if err != nil {
				broken++
				msg += fmt.Sprintf("  lock record for non-existent root post %d\n", rootID)
				return false, nil
			}
			if !post.Locked {
				broken++
				msg += fmt.Sprintf("  lock record exists for root post %d but post.Locked=false\n", rootID)
			} else if tlr.Sentinel != "" && tlr.Sentinel != post.LockedBy {
				broken++
				msg += fmt.Sprintf("  lock record for root post %d names sentinel %s but post.LockedBy=%s\n",
					rootID, tlr.Sentinel, post.LockedBy)
			}
			if post.ParentId != 0 {
				broken++
				msg += fmt.Sprintf("  lock record references non-root post %d (parent_id=%d)\n",
					rootID, post.ParentId)
			}
			return false, nil
		})
		if err != nil {
			return sdk.FormatInvariant(types.ModuleName, "thread-lock-consistency",
				fmt.Sprintf("error walking thread lock records: %v", err)), true
		}

		// No reverse check: a locked root without a record is legitimate. A
		// sentinel or authority lock whose appeal window closed (or whose
		// appeal was UPHELD) drops its record while the thread stays locked.

		return sdk.FormatInvariant(types.ModuleName, "thread-lock-consistency",
			fmt.Sprintf("found %d thread lock consistency violations\n%s", broken, msg)), broken > 0
	}
}

// HideRecordConsistencyInvariant checks that every HideRecord references
// an existing post that is in HIDDEN status.
func HideRecordConsistencyInvariant(k Keeper) sdk.Invariant {
	return func(ctx sdk.Context) (string, bool) {
		var broken int
		var msg string

		err := k.HideRecord.Walk(ctx, nil, func(postID uint64, hr types.HideRecord) (bool, error) {
			post, err := k.Post.Get(ctx, postID)
			if err != nil {
				broken++
				msg += fmt.Sprintf("  hide record for non-existent post %d\n", postID)
				return false, nil
			}
			// HideRecord should only exist for HIDDEN posts (or posts pending appeal)
			if post.Status != types.PostStatus_POST_STATUS_HIDDEN {
				broken++
				msg += fmt.Sprintf("  hide record exists for post %d but status is %s\n",
					postID, post.Status.String())
			}
			return false, nil
		})
		if err != nil {
			return sdk.FormatInvariant(types.ModuleName, "hide-record-consistency",
				fmt.Sprintf("error walking hide records: %v", err)), true
		}

		return sdk.FormatInvariant(types.ModuleName, "hide-record-consistency",
			fmt.Sprintf("found %d hide record consistency violations\n%s", broken, msg)), broken > 0
	}
}
