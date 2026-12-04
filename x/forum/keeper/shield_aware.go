package keeper

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/forum/types"
)

// IsShieldCompatible implements the x/shield ShieldAware interface.
// Returns true if the message type is compatible with shield execution.
func (k Keeper) IsShieldCompatible(ctx context.Context, msg sdk.Msg) bool {
	switch m := msg.(type) {
	case *types.MsgCreatePost:
		return true
	case *types.MsgUpvotePost:
		return true
	case *types.MsgDownvotePost:
		return true
	case *types.MsgVotePoll:
		// A secret-ballot vote on a member poll (docs/x-forum-spec.md §18.5).
		// x/shield asks before it spends the voter's nullifier, and a member
		// has one nullifier per poll: a vote the handler would refuse must be
		// refused here, or the member could never vote on that poll again.
		return k.acceptsShieldedPollVote(ctx, m)
	default:
		return false
	}
}
