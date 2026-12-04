package simulation

import (
	"fmt"

	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"
)

// SimulateMsgOpenPoll delivers MsgOpenPoll from a live member at
// poll_min_trust_level: a new thread in a category the signer may write to,
// with an open-ballot poll of 2-4 options for a random audience level. (A
// secret poll is voted through x/shield, which the simulator has no proofs
// for.) The per-creator caps are left to the dry-run.
func SimulateMsgOpenPoll(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txGen client.TxConfig,
) simtypes.Operation {
	return operation(ak, bk, k, txGen, &types.MsgOpenPoll{}, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		msg := &types.MsgOpenPoll{}
		if e.params.ForumPaused {
			return noOp(msg, "forum is paused")
		}
		level := reptypes.TrustLevel(commontypes.Saturate[int32](e.params.PollMinTrustLevel))
		creators := accountsWhere(e.live(), func(a simtypes.Account) bool {
			return e.trustAtLeast(a.Address.String(), level) && e.canPost(a, nil)
		})
		creator, ok := pick(e.r, creators)
		if !ok {
			return noOp(msg, "no member at poll_min_trust_level who may start a thread")
		}
		post, spent, reason := e.newPostMsg(creator, postOpts{})
		if reason != "" {
			return noOp(msg, reason)
		}
		msg.Creator = post.Creator
		msg.CategoryId = post.CategoryId
		msg.Content = post.Content
		msg.Tags = post.Tags
		msg.ContentType = post.ContentType
		options := 2 + e.r.Intn(3)
		for i := 0; i < options; i++ {
			msg.Options = append(msg.Options, fmt.Sprintf("option %d", i+1))
		}
		// Short enough that the simulation sees polls close.
		msg.DurationSeconds = commontypes.Saturate[uint64](types.MinPollDurationSeconds) + commontypes.Saturate[uint64](e.r.Intn(600))
		msg.MinTrustLevel = commontypes.Saturate[uint32](e.r.Intn(3))
		return e.submit(creator, msg, spent)
	})
}

// openPolls returns the open polls accepted by keep.
func (e *simEnv) openPolls(keep func(types.Poll) bool) ([]types.Poll, error) {
	var polls []types.Poll
	err := e.k.Polls.Walk(e.ctx, nil, func(_ uint64, poll types.Poll) (bool, error) {
		if poll.Status == types.PollStatus_POLL_STATUS_OPEN && poll.Deadline >= e.now() && keep(poll) {
			polls = append(polls, poll)
		}
		return false, nil
	})
	return polls, err
}
