package keeper

import (
	"context"
	"errors"
	"strconv"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"
	shieldtypes "sparkdream/x/shield/types"
)

// VotePoll casts one final vote on a member poll (docs/x-forum-spec.md
// §18.4). Signed by a member it is an open vote. Run by x/shield (the voter
// is the shield module account) it is a secret-ballot vote: x/shield has
// verified the membership proof and spent the nullifier scoped to this
// poll, and no record of the voter is written.
func (k msgServer) VotePoll(ctx context.Context, msg *types.MsgVotePoll) (*types.MsgVotePollResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Voter); err != nil {
		return nil, errorsmod.Wrap(err, "invalid voter address")
	}
	if err := k.requireForumNotPaused(ctx); err != nil {
		return nil, err
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().Unix()

	poll, ok, err := k.pollOf(ctx, msg.PostId)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errorsmod.Wrapf(types.ErrPollNotFound, "post %d", msg.PostId)
	}
	if poll.Status != types.PollStatus_POLL_STATUS_OPEN || now > poll.Deadline {
		return nil, errorsmod.Wrapf(types.ErrPollNotVotable, "poll %d is closed", msg.PostId)
	}
	// A hidden thread takes no votes; a locked one still does (a lock stops
	// replies, not ballots).
	root, err := k.Post.Get(ctx, msg.PostId)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	if err != nil || root.Status != types.PostStatus_POST_STATUS_ACTIVE {
		return nil, errorsmod.Wrapf(types.ErrPollNotVotable, "the thread of poll %d is not active", msg.PostId)
	}
	if msg.Option >= uint64(len(poll.Options)) {
		return nil, errorsmod.Wrapf(types.ErrInvalidPollOption, "option %d (poll has %d options)", msg.Option, len(poll.Options))
	}

	anonymous := k.isAnonymous(msg.Voter)
	if anonymous {
		if !poll.SecretBallot {
			return nil, errorsmod.Wrapf(types.ErrPollIsOpenBallot, "poll %d", msg.PostId)
		}
		// The proof names a trust level publicly. It must be exactly the
		// poll's: a lower one does not qualify, and a higher one tells
		// everyone more about the voter than the poll asks for.
		proven, hasProof := shieldtypes.ProvenTrustLevel(ctx)
		if !hasProof || proven != poll.MinTrustLevel {
			return nil, errorsmod.Wrapf(types.ErrPollTrustLevel, "a vote on poll %d must prove exactly trust level %d", msg.PostId, poll.MinTrustLevel)
		}
	} else {
		if poll.SecretBallot {
			return nil, errorsmod.Wrapf(types.ErrPollIsSecret, "poll %d", msg.PostId)
		}
		if !k.IsActiveMember(ctx, msg.Voter) {
			return nil, errorsmod.Wrap(types.ErrNotMember, "only an active member can vote on a poll")
		}
		if level := k.GetTrustLevel(ctx, msg.Voter); level < uint64(poll.MinTrustLevel) {
			return nil, errorsmod.Wrapf(types.ErrPollTrustLevel, "poll %d is for members at %s or above",
				msg.PostId, reptypes.TrustLevel_name[commontypes.Saturate[int32](poll.MinTrustLevel)])
		}
		// A vote cast from a pre-migration address still counts.
		for _, alias := range k.recentAddressesOf(ctx, msg.Voter) {
			voted, err := k.PollVotes.Has(ctx, collections.Join(msg.PostId, alias))
			if err != nil {
				return nil, err
			}
			if voted {
				return nil, errorsmod.Wrapf(types.ErrAlreadyVotedPoll, "poll %d", msg.PostId)
			}
		}
		if err := k.PollVotes.Set(ctx, collections.Join(msg.PostId, msg.Voter), types.PollVote{
			PostId: msg.PostId,
			Voter:  msg.Voter,
			Option: msg.Option,
		}); err != nil {
			return nil, err
		}
	}

	poll.Tallies[msg.Option]++
	poll.TotalVotes++
	if err := k.Polls.Set(ctx, msg.PostId, poll); err != nil {
		return nil, err
	}

	attrs := []sdk.Attribute{sdk.NewAttribute("option", strconv.FormatUint(msg.Option, 10))}
	if !anonymous {
		attrs = append(attrs, sdk.NewAttribute("voter", msg.Voter))
	}
	sdkCtx.EventManager().EmitEvent(pollEvent("poll_vote_cast", msg.PostId, attrs...))
	return &types.MsgVotePollResponse{}, nil
}
