package types

import (
	"fmt"
)

// DefaultGenesis returns the default genesis state
func DefaultGenesis() *GenesisState {
	return &GenesisState{
		Params:               DefaultParams(),
		PostMap:              []Post{},
		UserRateLimitMap:     []UserRateLimit{},
		UserReactionLimitMap: []UserReactionLimit{},
		SentinelActivityMap:  []SentinelActivity{},
		HideRecordMap:        []HideRecord{},
		ThreadLockRecordMap:  []ThreadLockRecord{},
		ThreadMoveRecordMap:  []ThreadMoveRecord{},
		PostFlagMap:          []PostFlag{},
		BountyList:           []Bounty{},
		ThreadMetadataMap:    []ThreadMetadata{},
		ThreadFollowMap:      []ThreadFollow{},
		ThreadFollowCountMap: []ThreadFollowCount{},
		ArchiveMetadataMap:   []ArchiveMetadata{},
		// Post IDs start at 1; 0 is reserved (parent_id=0 means "no parent").
		PostCount: 1,
	}
}

// Validate performs basic genesis state validation returning an error upon any
// failure.
func (gs GenesisState) Validate() error {
	postIndexMap := make(map[string]struct{})

	for _, elem := range gs.PostMap {
		index := fmt.Sprint(elem.PostId)
		if _, ok := postIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for post")
		}
		postIndexMap[index] = struct{}{}
	}
	userRateLimitIndexMap := make(map[string]struct{})

	for _, elem := range gs.UserRateLimitMap {
		index := fmt.Sprint(elem.UserAddress)
		if _, ok := userRateLimitIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for userRateLimit")
		}
		userRateLimitIndexMap[index] = struct{}{}
	}
	userReactionLimitIndexMap := make(map[string]struct{})

	for _, elem := range gs.UserReactionLimitMap {
		index := elem.StoreKey()
		if _, ok := userReactionLimitIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for userReactionLimit")
		}
		userReactionLimitIndexMap[index] = struct{}{}
	}
	sentinelActivityIndexMap := make(map[string]struct{})

	for _, elem := range gs.SentinelActivityMap {
		index := fmt.Sprint(elem.Address)
		if _, ok := sentinelActivityIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for sentinelActivity")
		}
		sentinelActivityIndexMap[index] = struct{}{}
	}
	hideRecordIndexMap := make(map[string]struct{})

	for _, elem := range gs.HideRecordMap {
		index := fmt.Sprint(elem.PostId)
		if _, ok := hideRecordIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for hideRecord")
		}
		hideRecordIndexMap[index] = struct{}{}
	}
	threadLockRecordIndexMap := make(map[string]struct{})

	for _, elem := range gs.ThreadLockRecordMap {
		index := fmt.Sprint(elem.RootId)
		if _, ok := threadLockRecordIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for threadLockRecord")
		}
		threadLockRecordIndexMap[index] = struct{}{}
	}
	threadMoveRecordIndexMap := make(map[string]struct{})

	for _, elem := range gs.ThreadMoveRecordMap {
		index := fmt.Sprint(elem.RootId)
		if _, ok := threadMoveRecordIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for threadMoveRecord")
		}
		threadMoveRecordIndexMap[index] = struct{}{}
	}
	postFlagIndexMap := make(map[string]struct{})

	for _, elem := range gs.PostFlagMap {
		index := fmt.Sprint(elem.PostId)
		if _, ok := postFlagIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for postFlag")
		}
		postFlagIndexMap[index] = struct{}{}
	}
	bountyIdMap := make(map[uint64]bool)
	bountyCount := gs.GetBountyCount()
	for _, elem := range gs.BountyList {
		if _, ok := bountyIdMap[elem.Id]; ok {
			return fmt.Errorf("duplicated id for bounty")
		}
		if elem.Id >= bountyCount {
			return fmt.Errorf("bounty id should be lower or equal than the last id")
		}
		bountyIdMap[elem.Id] = true
	}
	threadMetadataIndexMap := make(map[string]struct{})

	for _, elem := range gs.ThreadMetadataMap {
		index := fmt.Sprint(elem.ThreadId)
		if _, ok := threadMetadataIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for threadMetadata")
		}
		threadMetadataIndexMap[index] = struct{}{}
	}
	threadFollowIndexMap := make(map[string]struct{})

	for _, elem := range gs.ThreadFollowMap {
		// Unique key is (Follower, ThreadId), not just Follower
		index := fmt.Sprintf("%s/%d", elem.Follower, elem.ThreadId)
		if _, ok := threadFollowIndexMap[index]; ok {
			return fmt.Errorf("duplicated threadFollow: follower=%s thread=%d", elem.Follower, elem.ThreadId)
		}
		threadFollowIndexMap[index] = struct{}{}
	}
	threadFollowCountIndexMap := make(map[string]struct{})

	for _, elem := range gs.ThreadFollowCountMap {
		index := fmt.Sprint(elem.ThreadId)
		if _, ok := threadFollowCountIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for threadFollowCount")
		}
		threadFollowCountIndexMap[index] = struct{}{}
	}
	archiveMetadataIndexMap := make(map[string]struct{})

	for _, elem := range gs.ArchiveMetadataMap {
		index := fmt.Sprint(elem.RootId)
		if _, ok := archiveMetadataIndexMap[index]; ok {
			return fmt.Errorf("duplicated index for archiveMetadata")
		}
		archiveMetadataIndexMap[index] = struct{}{}
	}
	proposalCountIndexMap := make(map[string]struct{})

	for _, elem := range gs.ProposalCountMap {
		// Unique key is (ThreadId, Sentinel).
		index := fmt.Sprintf("%d/%s", elem.ThreadId, elem.Sentinel)
		if _, ok := proposalCountIndexMap[index]; ok {
			return fmt.Errorf("duplicated proposalCount: thread=%d sentinel=%s", elem.ThreadId, elem.Sentinel)
		}
		proposalCountIndexMap[index] = struct{}{}
	}
	tagPruneIndexMap := make(map[string]struct{})

	for _, elem := range gs.TagPruneQueue {
		if elem.Tag == "" {
			return fmt.Errorf("tag prune entry with empty tag")
		}
		if _, ok := tagPruneIndexMap[elem.Tag]; ok {
			return fmt.Errorf("duplicated tagPrune: tag=%s", elem.Tag)
		}
		tagPruneIndexMap[elem.Tag] = struct{}{}
	}
	// --- Enhanced validation: cross-references and status checks ---

	// Build lookup maps for cross-referencing
	postIDs := make(map[uint64]bool, len(gs.PostMap))

	for _, post := range gs.PostMap {
		postIDs[post.PostId] = true
	}

	// Post status must not be UNSPECIFIED
	for _, post := range gs.PostMap {
		if post.PostId == 0 {
			return fmt.Errorf("post ID 0 is reserved (parent_id=0 means \"no parent\"; IDs start at 1)")
		}
		if post.Status == PostStatus_POST_STATUS_UNSPECIFIED {
			return fmt.Errorf("post %d has UNSPECIFIED status", post.PostId)
		}
		// Category existence is validated by x/commons — posts here only carry
		// the category_id reference.

		// Parent reference must exist (for replies)
		if post.ParentId != 0 {
			if !postIDs[post.ParentId] {
				return fmt.Errorf("post %d references non-existent parent %d", post.PostId, post.ParentId)
			}
		}
		// Root reference must exist (for replies)
		if post.RootId != 0 {
			if !postIDs[post.RootId] {
				return fmt.Errorf("post %d references non-existent root %d", post.PostId, post.RootId)
			}
		}
	}

	// An open bounty (ACTIVE, or suspended MODERATION_PENDING) must reference
	// an existing thread, and a thread holds at most one open bounty.
	openByThread := make(map[uint64]uint64)
	for _, bounty := range gs.BountyList {
		if !bounty.IsOpen() {
			continue
		}
		if bounty.ThreadId != 0 && !postIDs[bounty.ThreadId] {
			return fmt.Errorf("bounty %d references non-existent thread %d", bounty.Id, bounty.ThreadId)
		}
		if other, dup := openByThread[bounty.ThreadId]; dup {
			return fmt.Errorf("thread %d has two open bounties (%d and %d)", bounty.ThreadId, other, bounty.Id)
		}
		openByThread[bounty.ThreadId] = bounty.Id
	}

	// Hide records must reference existing posts
	for _, hr := range gs.HideRecordMap {
		if !postIDs[hr.PostId] {
			return fmt.Errorf("hide record references non-existent post %d", hr.PostId)
		}
	}

	// Thread lock records must reference existing root posts
	for _, tlr := range gs.ThreadLockRecordMap {
		if !postIDs[tlr.RootId] {
			return fmt.Errorf("thread lock record references non-existent root post %d", tlr.RootId)
		}
	}

	// Thread move records must reference existing root posts
	for _, tmr := range gs.ThreadMoveRecordMap {
		if !postIDs[tmr.RootId] {
			return fmt.Errorf("thread move record references non-existent root post %d", tmr.RootId)
		}
	}

	// Post flags must reference existing posts
	for _, pf := range gs.PostFlagMap {
		if !postIDs[pf.PostId] {
			return fmt.Errorf("post flag references non-existent post %d", pf.PostId)
		}
	}

	// Member polls: one per thread root, each on a stored post.
	polls := make(map[uint64]Poll, len(gs.Polls))
	for _, poll := range gs.Polls {
		if _, dup := polls[poll.PostId]; dup {
			return fmt.Errorf("duplicated poll for post %d", poll.PostId)
		}
		if !postIDs[poll.PostId] {
			return fmt.Errorf("poll references non-existent post %d", poll.PostId)
		}
		if err := poll.Validate(); err != nil {
			return err
		}
		polls[poll.PostId] = poll
	}
	// A poll belongs to a thread root, and goes when its root is deleted.
	for _, post := range gs.PostMap {
		if _, ok := polls[post.PostId]; !ok {
			continue
		}
		if post.ParentId != 0 {
			return fmt.Errorf("poll %d is on a reply, not a thread root", post.PostId)
		}
		if post.Status == PostStatus_POST_STATUS_DELETED {
			return fmt.Errorf("poll %d is on a deleted thread root", post.PostId)
		}
		// OpenPoll creates both under the signer, and neither is re-keyed.
		if creator := polls[post.PostId].Creator; creator != post.Author {
			return fmt.Errorf("poll %d is by %s on a thread by %s", post.PostId, creator, post.Author)
		}
	}
	// Tallies per (poll, option) as the vote records give them.
	storedVotes := make(map[uint64][]uint64, len(polls))
	// A vote may outlive its poll (the records of a removed poll are pruned
	// in batches), but never names an option its poll does not have.
	type pollVoteKey struct {
		postID uint64
		voter  string
	}
	pollVotes := make(map[pollVoteKey]struct{}, len(gs.PollVotes))
	for _, v := range gs.PollVotes {
		key := pollVoteKey{v.PostId, v.Voter}
		if _, dup := pollVotes[key]; dup {
			return fmt.Errorf("duplicated poll vote: post=%d voter=%s", v.PostId, v.Voter)
		}
		pollVotes[key] = struct{}{}
		if v.PostId == 0 {
			return fmt.Errorf("poll vote of %s has no post_id", v.Voter)
		}
		if v.Voter == "" {
			return fmt.Errorf("poll vote on post %d has no voter", v.PostId)
		}
		if poll, ok := polls[v.PostId]; ok {
			if poll.SecretBallot {
				return fmt.Errorf("secret poll %d has a stored vote", v.PostId)
			}
			if v.Option >= uint64(len(poll.Options)) {
				return fmt.Errorf("poll vote on post %d names option %d of %d", v.PostId, v.Option, len(poll.Options))
			}
			if storedVotes[v.PostId] == nil {
				storedVotes[v.PostId] = make([]uint64, len(poll.Options))
			}
			storedVotes[v.PostId][v.Option]++
		}
	}
	// An open poll has pruned nothing: every counted vote of an open-ballot
	// poll has its record. A closed poll's records are pruned in batches, so
	// it may hold fewer records than it counted, never more (and a cancelled
	// poll, which counted none, holds none).
	for id, poll := range polls {
		if poll.SecretBallot {
			continue
		}
		counted := storedVotes[id]
		if counted == nil {
			counted = make([]uint64, len(poll.Options))
		}
		open := poll.Status == PollStatus_POLL_STATUS_OPEN
		for i, tally := range poll.Tallies {
			if open && counted[i] != tally {
				return fmt.Errorf("open poll %d: option %d has %d vote records for a tally of %d", id, i, counted[i], tally)
			}
			if counted[i] > tally {
				return fmt.Errorf("poll %d: option %d has %d vote records for a tally of %d", id, i, counted[i], tally)
			}
		}
	}
	pollOpeners := make(map[string]struct{}, len(gs.PollOpenCounts))
	for _, c := range gs.PollOpenCounts {
		if _, dup := pollOpeners[c.Creator]; dup {
			return fmt.Errorf("duplicated poll open count for %s", c.Creator)
		}
		pollOpeners[c.Creator] = struct{}{}
		if c.Creator == "" {
			return fmt.Errorf("poll open count has no creator")
		}
	}

	// Discussion subjects (§19): only thread roots carry them, and a
	// pinned list names a subject once, holds at most MaxDiscussionPins
	// distinct threads and is never stored empty. Whether a pin still
	// counts is decided on read, so pins of threads that are gone pass.
	for _, post := range gs.PostMap {
		if len(post.Subjects) == 0 {
			continue
		}
		if post.ParentId != 0 {
			return fmt.Errorf("reply %d carries discussion subjects", post.PostId)
		}
		if err := ValidateSubjects(post.Subjects); err != nil {
			return fmt.Errorf("post %d: %w", post.PostId, err)
		}
	}
	pinnedSubjects := make(map[string]struct{}, len(gs.DiscussionPins))
	for _, pins := range gs.DiscussionPins {
		if _, _, err := ParseSubject(pins.Subject); err != nil {
			return fmt.Errorf("discussion pins: %w", err)
		}
		if _, dup := pinnedSubjects[pins.Subject]; dup {
			return fmt.Errorf("duplicated discussion pins for %s", pins.Subject)
		}
		pinnedSubjects[pins.Subject] = struct{}{}
		if len(pins.Pins) == 0 || len(pins.Pins) > MaxDiscussionPins {
			return fmt.Errorf("discussion pins for %s: %d pins, want 1 to %d", pins.Subject, len(pins.Pins), MaxDiscussionPins)
		}
		seen := make(map[uint64]struct{}, len(pins.Pins))
		for _, pin := range pins.Pins {
			if pin.PostId == 0 || pin.PinnedBy == "" {
				return fmt.Errorf("discussion pins for %s: pin without a thread or a member", pins.Subject)
			}
			if _, dup := seen[pin.PostId]; dup {
				return fmt.Errorf("discussion pins for %s: post %d pinned twice", pins.Subject, pin.PostId)
			}
			seen[pin.PostId] = struct{}{}
		}
	}

	return gs.Params.Validate()
}
