package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
)

// SimulateMsgCancelPoll delivers MsgCancelPoll from the creator of an open
// poll nobody has voted on.
func SimulateMsgCancelPoll(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txGen client.TxConfig,
) simtypes.Operation {
	return operation(ak, bk, k, txGen, &types.MsgCancelPoll{}, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		msg := &types.MsgCancelPoll{}
		if e.params.ForumPaused {
			return noOp(msg, "forum is paused")
		}
		polls, err := e.openPolls(func(p types.Poll) bool {
			_, ok := e.account(p.Creator)
			return p.TotalVotes == 0 && ok
		})
		if err != nil {
			return noOpErr(msg, err)
		}
		poll, ok := pick(e.r, polls)
		if !ok {
			return noOp(msg, "no open poll without votes")
		}
		creator, _ := e.account(poll.Creator)
		msg.Creator, msg.PostId = poll.Creator, poll.PostId
		return e.submit(creator, msg, math.ZeroInt())
	})
}
