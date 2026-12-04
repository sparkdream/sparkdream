//go:build testnet

package types

// hiddenExpirationDefault on testnet matches mainnet (7 days) so the appeal
// flow runs against realistic windows.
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
