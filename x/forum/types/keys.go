package types

import "cosmossdk.io/collections"

const (
	// ModuleName defines the module name
	ModuleName = "forum"

	// StoreKey defines the primary module store key
	StoreKey = ModuleName

	// GovModuleName duplicates the gov module's name to avoid a dependency with x/gov.
	// It should be synced with the gov module's name if it is ever changed.
	// See: https://github.com/cosmos/cosmos-sdk/blob/v0.52.0-beta.2/x/gov/types/keys.go#L9
	GovModuleName = "gov"
)

// ParamsKey is the prefix to retrieve all Params
var ParamsKey = collections.NewPrefix("p_forum")

var (
	BountyKey      = collections.NewPrefix("bounty/value/")
	BountyCountKey = collections.NewPrefix("bounty/count/")
)

// Sequence keys for auto-incrementing IDs
var (
	PostSeqKey = collections.NewPrefix("post/seq/")
)

// ExpirationQueueKey is the prefix for the ephemeral post expiration queue
var ExpirationQueueKey = collections.NewPrefix("expiration_queue/")

// EphemeralByAuthorKey indexes still-ephemeral posts by (author, post_id) so
// the EndBlocker promotion drain can locate a queued author's pending content
// without scanning ExpirationQueue. Forum unifies root posts and replies under
// one Post record, so a single key set covers both. Maintained in lockstep
// with ExpirationQueue.
var EphemeralByAuthorKey = collections.NewPrefix("ephemeral_by_author/")

// ProposalAutoConfirmQueueKey holds the time-ordered queue of pending sentinel
// accepted-reply proposals awaiting author action. Key = (fire_at unix seconds,
// thread_id); the EndBlocker walks entries with fire_at <= now and either
// auto-confirms the proposal or grants the one-time inactivity extension.
// Transient/derived — rebuilt from ThreadMetadata pending proposals at genesis
// import rather than carried as a genesis field.
var ProposalAutoConfirmQueueKey = collections.NewPrefix("proposal_auto_confirm_queue/")

// ProposalCountByThreadSentinelKey counts how many accepted-reply proposals a
// sentinel has made on a given thread (counting all proposals, confirmed or
// rejected). Key = (thread_id, sentinel bech32), value = count. Enforces the
// per-sentinel-per-thread proposal cap so a sentinel cannot grief an author by
// re-proposing after each rejection. GC'd when the thread resolves/prunes.
var ProposalCountByThreadSentinelKey = collections.NewPrefix("proposal_count_by_thread_sentinel/")

// PromotionQueueKey holds the set of authors with ephemeral posts awaiting
// eager promotion to permanent (enqueued when the author becomes a member).
// Key = author bech32 string, value = enqueue block-height (8B big-endian) for
// telemetry only. Drained by the EndBlocker; transient (not persisted to
// genesis).
var PromotionQueueKey = collections.NewPrefix("promotion_queue/")

// FORUM-S2-8 secondary indexes — replace unbounded full-store walks with
// prefix lookups maintained on every relevant write path. See keeper write
// sites (upvote/downvote, pin/unpin, follow/unfollow, bounty lifecycle) for
// where these get inserted/removed.
var (
	// PostsByPinned: (categoryID, postID) — for PinnedPosts query.
	PostsByPinnedKey = collections.NewPrefix("idx/posts_pinned/")
	// PostsByUpvotes: (upvoteCount, postID), iterated in descending order
	// to find the top post. Maintained on upvote/downvote/post-status change.
	PostsByUpvotesKey = collections.NewPrefix("idx/posts_upvotes/")
	// FollowersByThread: (threadID, follower) — for ThreadFollowers query.
	FollowersByThreadKey = collections.NewPrefix("idx/followers_thread/")
	// ThreadsByFollower: (follower, threadID) — for UserFollowedThreads query.
	ThreadsByFollowerKey = collections.NewPrefix("idx/threads_follower/")
	// BountiesByCreator: (creator, bountyID) — for UserBounties query.
	BountiesByCreatorKey = collections.NewPrefix("idx/bounties_creator/")
	// BountiesByExpiry: (expiresAt, bountyID) — for BountyExpiringSoon query.
	BountiesByExpiryKey = collections.NewPrefix("idx/bounties_expiry/")
)

// Prefixes of forum's retired post conviction stakes ("back author"). The
// x/forum v3 migration (keeper/post_conviction_migration.go) returns every
// stake and clears them; nothing else reads or writes them. They stay listed
// so the migration can find the records and so no new collection reuses a
// prefix that old state may sit under.
var (
	// (stake_id) -> PostConvictionStake.
	LegacyPostConvictionStakeKey    = collections.NewPrefix("post_conviction/value/")
	LegacyPostConvictionStakeSeqKey = collections.NewPrefix("post_conviction/seq/")
	// (post_id, stake_id) and (staker, stake_id) for active stakes.
	LegacyPostConvictionStakesByPostKey   = collections.NewPrefix("idx/post_conviction_by_post/")
	LegacyPostConvictionStakesByStakerKey = collections.NewPrefix("idx/post_conviction_by_staker/")
	// (author, tag) -> the per-tag daily cap counter.
	LegacyForumRepEpochCounterKey = collections.NewPrefix("forum_rep_epoch/")
	// The accrual pass's resume cursor.
	LegacyPostConvictionAccrualCursorKey = collections.NewPrefix("post_conviction/accrual_cursor/")
	// (post_id, stake_id) for released stakes and their (gc_at, stake_id)
	// collection queue.
	LegacyReleasedStakesByPostKey = collections.NewPrefix("idx/released_stakes_by_post/")
	LegacyReleasedStakeGcKey      = collections.NewPrefix("idx/released_stake_gc/")
	// post_id -> author for posts whose stood hide was still being settled
	// against their stakes.
	LegacyStakeSlashQueueKey = collections.NewPrefix("stake_slash_queue/")
)

// Lifecycle indexes added by the 2026-10 security review. All are derived
// state: InitGenesis rebuilds each from the records it indexes, so none is a
// genesis field.
var (
	// PostsByRoot: (root_id, post_id) for every reply in a thread. Lets
	// thread-wide operations (freeze / unarchive) walk one thread instead of
	// the whole Post store. Root posts are not indexed under themselves.
	PostsByRootKey = collections.NewPrefix("idx/posts_by_root/")
	// HideRecordExpiry: (hidden_at + hidden_expiration, post_id) for every
	// unappealed HideRecord. ExpireHiddenPosts walks it up to now instead of
	// scanning every HideRecord each block. Appealed hides leave the index
	// (their verdict finalizes them).
	HideRecordExpiryKey = collections.NewPrefix("idx/hide_record_expiry/")
	// LockRecordExpiry / MoveRecordExpiry: (action_at + appeal deadline,
	// root_id) for every sentinel lock / move record with no appeal filed.
	// At the deadline the reservation is released and the record dropped
	// (the action stood unchallenged).
	LockRecordExpiryKey = collections.NewPrefix("idx/lock_record_expiry/")
	MoveRecordExpiryKey = collections.NewPrefix("idx/move_record_expiry/")
	// RootsByCategory: (category_id, root_post_id) for every thread root, so
	// category-deletion checks walk one category's threads, not every post.
	// Derived; rebuilt at genesis.
	RootsByCategoryKey = collections.NewPrefix("idx/roots_by_category/")
	// LockedRoots: root post ids of locked threads (LockedThreads query).
	LockedRootsKey = collections.NewPrefix("idx/locked_roots/")
)

// Member polls (docs/x-forum-spec.md §18). A poll is keyed by its thread
// root's post id.
var (
	// Polls: post_id -> Poll.
	PollsKey = collections.NewPrefix("poll/value/")
	// PollVotes: (post_id, voter) -> PollVote, the open votes.
	PollVotesKey = collections.NewPrefix("poll/vote/")
	// PollsByStatus: (status, post_id), for the Polls query. Derived.
	PollsByStatusKey = collections.NewPrefix("idx/polls_by_status/")
	// OpenPollsByCreator: (creator, post_id) for open polls only: the
	// per-creator open-poll cap. Derived.
	OpenPollsByCreatorKey = collections.NewPrefix("idx/open_polls_by_creator/")
	// PollOpenCounts: creator -> PollOpenCount, the daily opening limit.
	PollOpenCountsKey = collections.NewPrefix("poll/open_count/")
	// PollQueue: (deadline, post_id) for open polls. Derived.
	PollQueueKey = collections.NewPrefix("poll/queue/")
	// PollVotePruneQueue: (due_time, post_id): when the vote records of a
	// closed or removed poll are deleted. Derived.
	PollVotePruneQueueKey = collections.NewPrefix("poll/vote_prune_queue/")
)

// TagPruneQueue: tag name -> next post id to scan. A tag x/rep removed from
// the registry is queued here and the EndBlocker strips it from posts in
// capped batches (maxTagPruneScanPerBlock), so neither the removing tx nor
// a single block pays for a walk of every post. Not a genesis field: a
// reference left behind by an export is a harmless stale label (the tag no
// longer resolves).
var TagPruneQueueKey = collections.NewPrefix("tag_prune_queue/")

// CurationPairCooldownKey maps (sentinel, thread_author) -> last rewarded UTC
// day epoch to prevent pairwise curation DREAM farming.
var CurationPairCooldownKey = collections.NewPrefix("curation_pair_cooldown/")

// CurationSeasonCountKey maps (season, sentinel) -> count of rewarded curations
// in that season to bound total seasonal curation DREAM minting.
var CurationSeasonCountKey = collections.NewPrefix("curation_season_count/")

// CurationPairPruneCursorKey holds the last CurationPairCooldown key the
// EndBlocker's capped prune pass visited. Not a genesis field: after an
// import the pass starts again from the first pair.
var CurationPairPruneCursorKey = collections.NewPrefix("curation_pair_prune_cursor/")

// Discussion subjects (docs/x-forum-spec.md §19).
var (
	// ThreadsBySubjectKey: (subject, root_post_id) for every stored thread
	// root that carries the subject and is not DELETED. Derived from
	// Post.subjects; rebuilt in InitGenesis.
	ThreadsBySubjectKey = collections.NewPrefix("idx/threads_by_subject/")
	// DiscussionPinsKey: subject -> DiscussionPins.
	DiscussionPinsKey = collections.NewPrefix("discussion/pins/")
)
