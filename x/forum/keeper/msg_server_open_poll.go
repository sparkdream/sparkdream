package keeper

import (
	"context"
	"strconv"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"
)

// OpenPoll creates a thread root and the member poll attached to it
// (docs/x-forum-spec.md §18.4). The thread is created through createPost,
// so every gate, fee and limit of MsgCreatePost applies to it.
func (k msgServer) OpenPoll(ctx context.Context, msg *types.MsgOpenPoll) (*types.MsgOpenPollResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}
	params, err := k.Params.Get(ctx)
	if err != nil {
		params = types.DefaultParams()
	}
	if params.ForumPaused {
		return nil, types.ErrForumPaused
	}

	// The creator of a poll is public: never the shield module account,
	// whose trust level is whatever a proof established.
	if k.isAnonymous(msg.Creator) {
		return nil, errorsmod.Wrap(types.ErrNotMember, "a poll cannot be opened anonymously")
	}
	if !k.IsActiveMember(ctx, msg.Creator) {
		return nil, errorsmod.Wrap(types.ErrNotMember, "only an active member can open a poll")
	}
	if level := k.GetTrustLevel(ctx, msg.Creator); level < uint64(params.PollMinTrustLevel) {
		return nil, errorsmod.Wrapf(types.ErrPollTrustLevel, "opening a poll requires %s, you are %s",
			reptypes.TrustLevel_name[commontypes.Saturate[int32](params.PollMinTrustLevel)],
			reptypes.TrustLevel_name[commontypes.Saturate[int32](level)])
	}

	if err := types.ValidatePollOptions(msg.Options); err != nil {
		return nil, err
	}
	if err := types.ValidatePollDuration(msg.DurationSeconds, msg.SecretBallot); err != nil {
		return nil, err
	}
	if err := types.ValidatePollAudience(msg.MinTrustLevel); err != nil {
		return nil, err
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().Unix()

	open, err := k.countOpenPollsOf(ctx, msg.Creator)
	if err != nil {
		return nil, err
	}
	if open >= types.MaxOpenPollsPerCreator {
		return nil, errorsmod.Wrapf(types.ErrTooManyOpenPolls, "you already have %d open polls", open)
	}

	// Refused before the thread is created; counted once it exists.
	opens, err := k.pollOpenBucket(ctx, msg.Creator, now)
	if err != nil {
		return nil, err
	}

	postID, err := k.createPost(ctx, &types.MsgCreatePost{
		Creator:     msg.Creator,
		CategoryId:  msg.CategoryId,
		Content:     msg.Content,
		Tags:        msg.Tags,
		ContentType: msg.ContentType,
		Subjects:    msg.Subjects,
	})
	if err != nil {
		return nil, err
	}
	// Never given back: cancelling the poll does not return the opening.
	if err := k.recordPollOpen(ctx, opens); err != nil {
		return nil, err
	}

	poll := types.Poll{
		PostId:        postID,
		Creator:       msg.Creator,
		Options:       msg.Options,
		MinTrustLevel: msg.MinTrustLevel,
		SecretBallot:  msg.SecretBallot,
		OpenedAt:      now,
		// The duration is bounded by ValidatePollDuration (30 days).
		Deadline: now + commontypes.Saturate[int64](msg.DurationSeconds),
		Status:   types.PollStatus_POLL_STATUS_OPEN,
		Tallies:  make([]uint64, len(msg.Options)),
	}
	if err := k.Polls.Set(ctx, postID, poll); err != nil {
		return nil, err
	}
	if err := k.indexPoll(ctx, poll); err != nil {
		return nil, err
	}

	sdkCtx.EventManager().EmitEvent(pollEvent("poll_opened", postID,
		sdk.NewAttribute("creator", msg.Creator),
		sdk.NewAttribute("min_trust_level", strconv.FormatUint(uint64(poll.MinTrustLevel), 10)),
		sdk.NewAttribute("secret_ballot", strconv.FormatBool(poll.SecretBallot)),
		sdk.NewAttribute("deadline", strconv.FormatInt(poll.Deadline, 10)),
	))
	return &types.MsgOpenPollResponse{PostId: postID}, nil
}
