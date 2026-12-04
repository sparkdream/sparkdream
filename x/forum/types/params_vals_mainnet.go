//go:build mainnet

package types

// hiddenExpirationDefault on mainnet keeps HIDDEN posts in place for 7 days
// before ExpireHiddenPosts soft-deletes them — long enough that an appeal
// can realistically be filed and resolved before the slash hooks fire.
func hiddenExpirationDefault() int64 { return 604800 } // 7 days

// opsClockFloorsEnabled applies the lower clock bounds of
// ValidateCommitteeBounds (network builds only).
const opsClockFloorsEnabled = true

// hideAppealCooldownDefault: 1 hour.
func hideAppealCooldownDefault() int64 { return 3600 }

func curationReciprocalCooldownDefault() uint64    { return 7 }
func maxRewardedCurationsPerEpochDefault() uint32  { return 5 }
func maxRewardedCurationsPerSeasonDefault() uint32 { return 100 }

// Member polls (docs/x-forum-spec.md §18): the shortest poll a creator may
// open and how long a closed poll's individual vote records are kept, both
// in seconds.
const (
	MinPollDurationSeconds   int64 = 3600           // 1 hour
	PollVoteRetentionSeconds int64 = 30 * 24 * 3600 // 30 days
)
