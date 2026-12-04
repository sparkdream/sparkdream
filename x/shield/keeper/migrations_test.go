package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/shield/types"
)

// The v2 -> v3 migration registers the secret-ballot vote on an x/forum
// member poll on a chain that started before it, and leaves a registration
// governance made ahead of the upgrade alone.
func TestMigrateV2ToV3RegistersForumPollVote(t *testing.T) {
	want := types.ForumPollVoteShieldedOp()
	require.Equal(t, "/sparkdream.forum.v1.MsgVotePoll", want.MessageTypeUrl)
	require.Equal(t, "post_id", want.ScopeFieldPath)

	// The default genesis carries it, and nothing else uses its domain.
	inDefaults := 0
	for _, op := range types.DefaultGenesis().RegisteredOps {
		if op.NullifierDomain == want.NullifierDomain {
			inDefaults++
			require.Equal(t, want, op)
		}
	}
	require.Equal(t, 1, inDefaults)

	f := initFixtureEmpty(t)
	_, found := f.keeper.GetShieldedOp(f.ctx, want.MessageTypeUrl)
	require.False(t, found)
	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	got, found := f.keeper.GetShieldedOp(f.ctx, want.MessageTypeUrl)
	require.True(t, found)
	require.Equal(t, want, got)

	// A registration already there is kept as it is.
	own := want
	own.Active = false
	require.NoError(t, f.keeper.SetShieldedOp(f.ctx, own))
	require.NoError(t, f.keeper.MigrateV2ToV3(f.ctx))
	got, _ = f.keeper.GetShieldedOp(f.ctx, want.MessageTypeUrl)
	require.Equal(t, own, got)
}
