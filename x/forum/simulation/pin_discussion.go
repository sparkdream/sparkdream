package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
)

// maxPinSignerTries bounds the accounts tried as the subject's manager.
const maxPinSignerTries = 8

// SimulateMsgPinDiscussion pins a live thread for one of its subjects. Who
// manages a subject is the owning module's knowledge, so the operation
// dry-runs a few accounts and delivers from the first the handler accepts.
func SimulateMsgPinDiscussion(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txGen client.TxConfig,
) simtypes.Operation {
	return operation(ak, bk, k, txGen, &types.MsgPinDiscussion{}, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		msg := &types.MsgPinDiscussion{}
		threads, err := e.postsWhere(func(p types.Post) bool { return activeRoot(p) && len(p.Subjects) > 0 })
		if err != nil {
			return noOpErr(msg, err)
		}
		thread, ok := pick(e.r, threads)
		if !ok {
			return noOp(msg, "no live thread with a subject")
		}
		msg.PostId = thread.PostId
		msg.Subject, _ = pick(e.r, thread.Subjects)
		accs := e.live()
		for tries, i := range e.r.Perm(len(accs)) {
			if tries == maxPinSignerTries {
				break
			}
			msg.Creator = accs[i].Address.String()
			if e.tombstoned(msg.Creator) || e.dryRun(msg) != nil {
				continue
			}
			return e.deliver(accs[i], msg, math.ZeroInt())
		}
		return noOp(msg, "no sim account tried manages the subject")
	})
}
