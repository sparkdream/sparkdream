package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/artifact/types"
)

// TestAvatarToken: a member's profile may show a token as their avatar only
// while it is a token of a single-token class, and the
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

	// Editions are balances held by many members, never an avatar.
	editions := f.createEditionsClass(f.alice)
	edition := f.createEdition(f.alice, editions, 10, types.ImpactClaim{})
	_, ok = f.keeper.AvatarToken(f.ctx, editions, edition)
	require.False(t, ok, "an edition is not a single token")
}

// TestAvatarTokenNested: a token nested in another is still its holder's
// avatar.
func TestAvatarTokenNested(t *testing.T) {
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
	require.True(t, ok, "a nested token can be an avatar")
	require.Equal(t, f.bob.String(), owner)

}
