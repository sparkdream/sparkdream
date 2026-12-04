package types

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	errorsmod "cosmossdk.io/errors"

	commontypes "sparkdream/x/common/types"
	reptypes "sparkdream/x/rep/types"
)

// Member polls (docs/x-forum-spec.md §18): a non-binding, single-choice
// question a member puts to other members, attached to a thread root. These
// limits are compiled, as the x/commons poll limits are; the only parameter
// is poll_min_trust_level. MinPollDurationSeconds and
// PollVoteRetentionSeconds are build-tagged (params_vals_*.go).
const (
	MinPollOptions      = 2
	MaxPollOptions      = 10
	MaxPollOptionLength = 100
	// MaxPollDurationSeconds is the longest a poll stays open (30 days).
	MaxPollDurationSeconds int64 = 30 * 24 * 3600
	// MaxPollTrustLevel is the highest audience or creator level
	// (TRUST_LEVEL_CORE).
	MaxPollTrustLevel uint32 = 4
	// MaxOpenPollsPerCreator bounds the polls one member holds open: each
	// asks for the attention of every member it targets.
	MaxOpenPollsPerCreator = 3
	// MaxPollOpensPerCreatorPerDay caps the polls one creator opens per UTC
	// day, counted at opening and never given back, so an open/cancel loop
	// cannot churn threads without limit.
	MaxPollOpensPerCreatorPerDay = 3
	// MaxPollClosesPerBlock caps the polls EndBlock closes per block.
	MaxPollClosesPerBlock = 20
	// MaxPollVotePrunesPerBlock caps the vote records EndBlock deletes per
	// block.
	MaxPollVotePrunesPerBlock = 200
)

// MaxSecretPollDurationSeconds is the longest a secret poll may stay open.
// A secret vote is proven against the live member trust tree with a
// nullifier scoped to the poll, so a member who replaces their ZK key could
// vote again once the new key activates. x/rep keeps that activation delay
// above reptypes.MaxAnonymousActionWindow, so a poll no longer than the
// window has closed by then. Zero window (the test build) means no bound
// beyond MaxPollDurationSeconds.
func MaxSecretPollDurationSeconds() int64 {
	window := int64(reptypes.MaxAnonymousActionWindow.Seconds())
	if window <= 0 || window > MaxPollDurationSeconds {
		return MaxPollDurationSeconds
	}
	return window
}

// ValidatePollOptions checks a poll's options: 2-10 of them, each 1-100
// bytes, distinct, and plain text. Options are always shown, even where the
// thread's content would be withheld for carrying media, so an option the
// media labelling rules would flag is refused.
func ValidatePollOptions(options []string) error {
	if len(options) < MinPollOptions || len(options) > MaxPollOptions {
		return errorsmod.Wrapf(ErrInvalidPoll, "a poll needs %d-%d options, got %d", MinPollOptions, MaxPollOptions, len(options))
	}
	seen := make(map[string]bool, len(options))
	for i, o := range options {
		if strings.TrimSpace(o) == "" || len(o) > MaxPollOptionLength {
			return errorsmod.Wrapf(ErrInvalidPoll, "option %d must be 1-%d bytes", i, MaxPollOptionLength)
		}
		// Two options a voter cannot tell apart would split a tally: no
		// surrounding whitespace, no control or other non-printing characters.
		if o != strings.TrimSpace(o) || !utf8.ValidString(o) || strings.ContainsFunc(o, func(r rune) bool { return !unicode.IsPrint(r) }) {
			return errorsmod.Wrapf(ErrInvalidPoll, "option %d must be printable text without leading or trailing spaces", i)
		}
		if seen[o] {
			return errorsmod.Wrapf(ErrInvalidPoll, "option %q appears twice", o)
		}
		seen[o] = true
		if commontypes.ContainsDataURI(o) ||
			commontypes.LabelBody(commontypes.ContentType_CONTENT_TYPE_TEXT, o).Flags != 0 {
			return errorsmod.Wrapf(ErrInvalidPoll, "option %d must be plain text (no media, links to media or data URIs)", i)
		}
	}
	return nil
}

// ValidatePollDuration checks a poll's duration against the bounds for its
// ballot mode.
func ValidatePollDuration(durationSeconds uint64, secretBallot bool) error {
	maxSeconds := MaxPollDurationSeconds
	if secretBallot {
		maxSeconds = MaxSecretPollDurationSeconds()
	}
	if durationSeconds < uint64(MinPollDurationSeconds) || durationSeconds > commontypes.Saturate[uint64](maxSeconds) {
		kind := "a poll's"
		if secretBallot {
			kind = "a secret poll's"
		}
		return errorsmod.Wrapf(ErrInvalidPoll, "%s duration must be %d-%d seconds, got %d",
			kind, MinPollDurationSeconds, maxSeconds, durationSeconds)
	}
	return nil
}

// ValidatePollAudience checks a poll's min_trust_level.
func ValidatePollAudience(minTrustLevel uint32) error {
	if minTrustLevel > MaxPollTrustLevel {
		return errorsmod.Wrapf(ErrInvalidPoll, "min_trust_level must be 0-%d, got %d", MaxPollTrustLevel, minTrustLevel)
	}
	return nil
}

// Validate checks a stored poll (genesis).
func (p Poll) Validate() error {
	if p.PostId == 0 {
		return fmt.Errorf("poll has no post_id")
	}
	if p.Creator == "" {
		return fmt.Errorf("poll %d has no creator", p.PostId)
	}
	if err := ValidatePollOptions(p.Options); err != nil {
		return fmt.Errorf("poll %d: %w", p.PostId, err)
	}
	if err := ValidatePollAudience(p.MinTrustLevel); err != nil {
		return fmt.Errorf("poll %d: %w", p.PostId, err)
	}
	switch p.Status {
	case PollStatus_POLL_STATUS_OPEN:
		if p.ClosedAt != 0 {
			return fmt.Errorf("poll %d is open but has closed_at %d", p.PostId, p.ClosedAt)
		}
	case PollStatus_POLL_STATUS_CLOSED, PollStatus_POLL_STATUS_CANCELLED:
	default:
		return fmt.Errorf("poll %d has invalid status %s", p.PostId, p.Status)
	}
	if p.Deadline < p.OpenedAt {
		return fmt.Errorf("poll %d closes (%d) before it opened (%d)", p.PostId, p.Deadline, p.OpenedAt)
	}
	if len(p.Tallies) != len(p.Options) {
		return fmt.Errorf("poll %d has %d tallies for %d options", p.PostId, len(p.Tallies), len(p.Options))
	}
	var total uint64
	for _, t := range p.Tallies {
		if t > math.MaxUint64-total {
			return fmt.Errorf("poll %d: tallies overflow", p.PostId)
		}
		total += t
	}
	if total != p.TotalVotes {
		return fmt.Errorf("poll %d: tallies sum to %d, total_votes is %d", p.PostId, total, p.TotalVotes)
	}
	if p.Status == PollStatus_POLL_STATUS_CANCELLED && total != 0 {
		return fmt.Errorf("poll %d is cancelled but has %d votes", p.PostId, total)
	}
	return nil
}
