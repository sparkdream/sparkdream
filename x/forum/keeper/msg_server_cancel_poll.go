package keeper

import (
	"context"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/forum/types"
)

// CancelPoll lets the creator withdraw an open poll nobody has voted on
// (docs/x-forum-spec.md §18.4). The thread stays an ordinary thread and
// keeps the cancelled poll record, so it cannot get another poll.
func (k msgServer) CancelPoll(ctx context.Context, msg *types.MsgCancelPoll) (*types.MsgCancelPollResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	if err := k.requireForumNotPaused(ctx); err != nil {
		return nil, err
	}

	poll, ok, err := k.pollOf(ctx, msg.PostId)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errorsmod.Wrapf(types.ErrPollNotFound, "post %d", msg.PostId)
	}
	if !k.canActAs(ctx, msg.Creator, poll.Creator) {
		return nil, errorsmod.Wrap(types.ErrNotPostAuthor, "only the poll's creator can cancel it")
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	// Past its deadline a poll is over, as it is for a vote, even in the
	// blocks before the EndBlocker marks it CLOSED: it closes, it is not
	// cancelled.
	if poll.Status != types.PollStatus_POLL_STATUS_OPEN || sdkCtx.BlockTime().Unix() > poll.Deadline {
		return nil, errorsmod.Wrapf(types.ErrPollNotVotable, "poll %d is not open", msg.PostId)
	}
	if poll.TotalVotes > 0 {
		return nil, errorsmod.Wrapf(types.ErrPollHasVotes, "poll %d has %d votes", msg.PostId, poll.TotalVotes)
	}

	if err := k.endPoll(ctx, &poll, types.PollStatus_POLL_STATUS_CANCELLED, sdkCtx.BlockTime().Unix()); err != nil {
		return nil, err
	}
	sdkCtx.EventManager().EmitEvent(pollEvent("poll_cancelled", msg.PostId, sdk.NewAttribute("creator", msg.Creator)))
	return &types.MsgCancelPollResponse{}, nil
}
