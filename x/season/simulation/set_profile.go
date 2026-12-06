package simulation

import (
	"math/rand"

	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// SimulateMsgSetProfile delivers MsgSetProfile from a random x/rep member.
// The simulation has no content of the member's own to point at (a blog
// post, a collection, an artifact token), so it delivers the message that
// names none, which clears the pointers; the handler's dry run skips a
// member it would refuse (not active).
func SimulateMsgSetProfile(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txGen client.TxConfig,
) simtypes.Operation {
	return func(r *rand.Rand, app *baseapp.BaseApp, ctx sdk.Context, accs []simtypes.Account, chainID string,
	) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		simAccount, ok := pick(r, accountsWhere(accs, func(a simtypes.Account) bool {
			return k.IsMember(ctx, a.Address.String())
		}))
		if !ok {
			return noOp(&types.MsgSetProfile{}, "no x/rep member")
		}
		msg := &types.MsgSetProfile{Creator: simAccount.Address.String()}
		if err := dryRunMsg(app, ctx, msg); err != nil {
			return noOp(msg, "handler would reject: "+err.Error())
		}
		return deliver(r, app, ctx, txGen, ak, bk, simAccount, msg)
	}
}
