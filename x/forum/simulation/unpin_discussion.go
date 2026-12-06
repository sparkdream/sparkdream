package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
)

// SimulateMsgUnpinDiscussion removes a pin, signed by the member who set
// it (the handler refuses when that member no longer manages the subject).
func SimulateMsgUnpinDiscussion(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txGen client.TxConfig,
) simtypes.Operation {
	return operation(ak, bk, k, txGen, &types.MsgUnpinDiscussion{}, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		msg := &types.MsgUnpinDiscussion{}
		type candidate struct {
			subject string
			pin     types.DiscussionPin
		}
		var candidates []candidate
		err := e.k.DiscussionPins.Walk(e.ctx, nil, func(subject string, pins types.DiscussionPins) (bool, error) {
			for _, pin := range pins.Pins {
				if _, ok := e.account(pin.PinnedBy); ok {
					candidates = append(candidates, candidate{subject, pin})
				}
			}
			return false, nil
		})
		if err != nil {
			return noOpErr(msg, err)
		}
		c, ok := pick(e.r, candidates)
		if !ok {
			return noOp(msg, "no pin set by a sim account")
		}
		signer, _ := e.account(c.pin.PinnedBy)
		msg.Creator, msg.Subject, msg.PostId = c.pin.PinnedBy, c.subject, c.pin.PostId
		return e.submit(signer, msg, math.ZeroInt())
	})
}
