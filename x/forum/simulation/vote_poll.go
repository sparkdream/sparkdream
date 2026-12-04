package simulation

import (
	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"
)

// SimulateMsgVotePoll delivers MsgVotePoll from a live member on an open,
// open-ballot poll whose thread is active, at the poll's audience level and
// with no vote of its own on it yet.
func SimulateMsgVotePoll(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txGen client.TxConfig,
) simtypes.Operation {
	return operation(ak, bk, k, txGen, &types.MsgVotePoll{}, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		msg := &types.MsgVotePoll{}
		if e.params.ForumPaused {
			return noOp(msg, "forum is paused")
		}
		polls, err := e.openPolls(func(p types.Poll) bool {
			root, ok := e.post(p.PostId)
			return !p.SecretBallot && ok && root.Status == types.PostStatus_POST_STATUS_ACTIVE
		})
		if err != nil {
			return noOpErr(msg, err)
		}
		poll, ok := pick(e.r, polls)
		if !ok {
			return noOp(msg, "no open poll on an active thread")
		}
		level := reptypes.TrustLevel(commontypes.Saturate[int32](poll.MinTrustLevel))
		voters := accountsWhere(e.live(), func(a simtypes.Account) bool {
			addr := a.Address.String()
			voted, err := e.k.PollVotes.Has(e.ctx, collections.Join(poll.PostId, addr))
			return err == nil && !voted && e.trustAtLeast(addr, level)
		})
		voter, ok := pick(e.r, voters)
		if !ok {
			return noOp(msg, "no member in the poll's audience who has not voted")
		}
		msg.Voter = voter.Address.String()
		msg.PostId = poll.PostId
		msg.Option = commontypes.Saturate[uint64](e.r.Intn(len(poll.Options)))
		return e.submit(voter, msg, math.ZeroInt())
	})
}
