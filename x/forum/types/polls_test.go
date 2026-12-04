package types_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/forum/types"
)

func TestValidatePollOptions(t *testing.T) {
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("option %d", i)
		}
		return out
	}
	cases := []struct {
		name    string
		options []string
		ok      bool
	}{
		{"two options", []string{"phoenix", "aurora"}, true},
		{"the maximum", many(types.MaxPollOptions), true},
		{"an option at the length limit", []string{strings.Repeat("a", types.MaxPollOptionLength), "aurora"}, true},
		{"none", nil, false},
		{"one", []string{"phoenix"}, false},
		{"one too many", many(types.MaxPollOptions + 1), false},
		{"empty option", []string{"phoenix", ""}, false},
		{"blank option", []string{"phoenix", "   "}, false},
		{"option over the length limit", []string{strings.Repeat("a", types.MaxPollOptionLength+1), "aurora"}, false},
		{"duplicate", []string{"phoenix", "phoenix"}, false},
		{"data URI", []string{"phoenix", "data:image/png;base64,AAAA"}, false},
		{"trailing space twin", []string{"phoenix", "phoenix "}, false},
		{"leading space", []string{" phoenix", "aurora"}, false},
		{"embedded newline", []string{"phoe\nnix", "aurora"}, false},
		{"zero-width character", []string{"phoenix", "phoenix\u200b"}, false},
		{"invalid UTF-8", []string{"phoenix", "\xff\xfe"}, false},
		{"inner spaces and non-ASCII letters", []string{"new garden", "jardín"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := types.ValidatePollOptions(tc.options)
			if tc.ok {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, types.ErrInvalidPoll)
			}
		})
	}
}

func TestValidatePollDuration(t *testing.T) {
	minSeconds := uint64(types.MinPollDurationSeconds)
	maxSeconds := uint64(types.MaxPollDurationSeconds)
	require.NoError(t, types.ValidatePollDuration(minSeconds, false))
	require.NoError(t, types.ValidatePollDuration(maxSeconds, false))
	require.ErrorIs(t, types.ValidatePollDuration(minSeconds-1, false), types.ErrInvalidPoll)
	require.ErrorIs(t, types.ValidatePollDuration(maxSeconds+1, false), types.ErrInvalidPoll)
	require.ErrorIs(t, types.ValidatePollDuration(0, false), types.ErrInvalidPoll)

	// A secret poll's ceiling never exceeds an open poll's.
	secretMax := uint64(types.MaxSecretPollDurationSeconds())
	require.LessOrEqual(t, secretMax, maxSeconds)
	require.GreaterOrEqual(t, secretMax, minSeconds)
	require.NoError(t, types.ValidatePollDuration(secretMax, true))
	require.ErrorIs(t, types.ValidatePollDuration(secretMax+1, true), types.ErrInvalidPoll)
}

func TestValidatePollAudience(t *testing.T) {
	for level := uint32(0); level <= types.MaxPollTrustLevel; level++ {
		require.NoError(t, types.ValidatePollAudience(level))
	}
	require.ErrorIs(t, types.ValidatePollAudience(types.MaxPollTrustLevel+1), types.ErrInvalidPoll)
}

func TestPollValidate(t *testing.T) {
	valid := func() types.Poll {
		return types.Poll{
			PostId: 7, Creator: "creator", Options: []string{"phoenix", "aurora"},
			OpenedAt: 100, Deadline: 200, Status: types.PollStatus_POLL_STATUS_OPEN,
			Tallies: []uint64{2, 1}, TotalVotes: 3,
		}
	}
	require.NoError(t, valid().Validate())

	cases := []struct {
		name string
		mut  func(*types.Poll)
	}{
		{"no post id", func(p *types.Poll) { p.PostId = 0 }},
		{"no creator", func(p *types.Poll) { p.Creator = "" }},
		{"bad options", func(p *types.Poll) { p.Options = []string{"phoenix"}; p.Tallies = []uint64{3} }},
		{"audience out of range", func(p *types.Poll) { p.MinTrustLevel = 5 }},
		{"unspecified status", func(p *types.Poll) { p.Status = types.PollStatus_POLL_STATUS_UNSPECIFIED }},
		{"open with closed_at", func(p *types.Poll) { p.ClosedAt = 150 }},
		{"deadline before opening", func(p *types.Poll) { p.Deadline = 50 }},
		{"tallies do not match options", func(p *types.Poll) { p.Tallies = []uint64{3} }},
		{"tallies do not sum to total", func(p *types.Poll) { p.TotalVotes = 4 }},
		{"cancelled with votes", func(p *types.Poll) { p.Status = types.PollStatus_POLL_STATUS_CANCELLED; p.ClosedAt = 150 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := valid()
			tc.mut(&p)
			require.Error(t, p.Validate())
		})
	}

	closed := valid()
	closed.Status, closed.ClosedAt = types.PollStatus_POLL_STATUS_CLOSED, 200
	require.NoError(t, closed.Validate())
	cancelled := valid()
	cancelled.Status, cancelled.ClosedAt = types.PollStatus_POLL_STATUS_CANCELLED, 150
	cancelled.Tallies, cancelled.TotalVotes = []uint64{0, 0}, 0
	require.NoError(t, cancelled.Validate())
}

func TestPollMinTrustLevelParam(t *testing.T) {
	p := types.DefaultParams()
	require.Equal(t, types.DefaultPollMinTrustLevel, p.PollMinTrustLevel)
	require.Equal(t, uint32(2), p.PollMinTrustLevel, "ESTABLISHED")
	op := types.DefaultForumOperationalParams()
	require.Equal(t, types.DefaultPollMinTrustLevel, op.PollMinTrustLevel)

	for level := uint32(0); level <= 4; level++ {
		p.PollMinTrustLevel, op.PollMinTrustLevel = level, level
		require.NoError(t, p.Validate())
		require.NoError(t, op.Validate())
	}
	p.PollMinTrustLevel, op.PollMinTrustLevel = 5, 5
	require.ErrorContains(t, p.Validate(), "poll_min_trust_level")
	require.ErrorContains(t, op.Validate(), "poll_min_trust_level")

	// The operational subset carries it both ways.
	base := types.DefaultParams()
	op = base.ExtractOperationalParams()
	require.Equal(t, base.PollMinTrustLevel, op.PollMinTrustLevel)
	op.PollMinTrustLevel = 4
	require.Equal(t, uint32(4), base.ApplyOperationalParams(op).PollMinTrustLevel)
}
