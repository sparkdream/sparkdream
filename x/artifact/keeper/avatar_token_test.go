package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	"github.com/stretchr/testify/require"

	"sparkdream/x/artifact/types"
)

// TestAvatarToken: a member's profile may show a token as their avatar only
// while it is a visible token of a visible single-token class, and the
// owner returned is the current one.
func TestAvatarToken(t *testing.T) {
	f := initFixture(t)
	id := f.createClass(f.alice)
	f.mint(f.alice, id, f.alice, 1)

	owner, ok := f.keeper.AvatarToken(f.ctx, id, 1)
	require.True(t, ok)
	require.Equal(t, f.alice.String(), owner)

	_, ok = f.keeper.AvatarToken(f.ctx, id, 99)
	require.False(t, ok, "no such token")
	_, ok = f.keeper.AvatarToken(f.ctx, id+50, 1)
	require.False(t, ok, "no such class")

	// A transfer moves the avatar with the token.
	_, err := f.msg.Transfer(f.ctx, &types.MsgTransfer{
		Sender: f.alice.String(), Entries: []types.TransferEntry{{ClassId: id, TokenId: 1, Recipient: f.bob.String()}},
	})
	require.NoError(t, err)
	owner, ok = f.keeper.AvatarToken(f.ctx, id, 1)
	require.True(t, ok)
	require.Equal(t, f.bob.String(), owner)

	// A hidden token is not shown; nor is any token of a hidden class.
	tok := f.token(id, 1)
	tok.Status = types.ContentStatus_CONTENT_STATUS_HIDDEN
	require.NoError(t, f.keeper.Tokens.Set(f.ctx, collections.Join(id, uint64(1)), tok))
	_, ok = f.keeper.AvatarToken(f.ctx, id, 1)
	require.False(t, ok, "hidden token")
	tok.Status = types.ContentStatus_CONTENT_STATUS_ACTIVE
	require.NoError(t, f.keeper.Tokens.Set(f.ctx, collections.Join(id, uint64(1)), tok))
	c := f.class(id)
	c.Status = types.ContentStatus_CONTENT_STATUS_HIDDEN
	require.NoError(t, f.keeper.Classes.Set(f.ctx, id, c))
	_, ok = f.keeper.AvatarToken(f.ctx, id, 1)
	require.False(t, ok, "hidden class")

	// Editions are balances held by many members, never an avatar.
	editions := f.createEditionsClass(f.alice)
	edition := f.createEdition(f.alice, editions, 10, types.ImpactClaim{})
	_, ok = f.keeper.AvatarToken(f.ctx, editions, edition)
	require.False(t, ok, "an edition is not a single token")
}

// TestAvatarTokenNestedUnderHiddenParent: a nested token is withheld with
// its tree, so it stops being an avatar while an ancestor is hidden.
func TestAvatarTokenNestedUnderHiddenParent(t *testing.T) {
	f := initFixture(t)
	frames := f.createClass(f.alice)
	frame := f.mint(f.alice, frames, f.bob, 1)[0].TokenId
	gear := f.createClass(f.alice)
	badge := f.mint(f.alice, gear, f.bob, 1)[0].TokenId
	_, err := f.msg.Nest(f.ctx, &types.MsgNest{
		Owner: f.bob.String(), Child: types.TokenRef{ClassId: gear, TokenId: badge},
		Parent: types.TokenRef{ClassId: frames, TokenId: frame},
	})
	require.NoError(t, err)

	owner, ok := f.keeper.AvatarToken(f.ctx, gear, badge)
	require.True(t, ok, "a nested token of a visible tree can be an avatar")
	require.Equal(t, f.bob.String(), owner)

	parent := f.token(frames, frame)
	parent.Status = types.ContentStatus_CONTENT_STATUS_HIDDEN
	require.NoError(t, f.keeper.Tokens.Set(f.ctx, collections.Join(frames, frame), parent))
	_, ok = f.keeper.AvatarToken(f.ctx, gear, badge)
	require.False(t, ok, "hidden parent token")

	parent.Status = types.ContentStatus_CONTENT_STATUS_ACTIVE
	require.NoError(t, f.keeper.Tokens.Set(f.ctx, collections.Join(frames, frame), parent))
	c := f.class(frames)
	c.Status = types.ContentStatus_CONTENT_STATUS_HIDDEN
	require.NoError(t, f.keeper.Classes.Set(f.ctx, frames, c))
	_, ok = f.keeper.AvatarToken(f.ctx, gear, badge)
	require.False(t, ok, "hidden parent class")
}
