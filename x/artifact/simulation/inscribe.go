package simulation

import (
	"math/rand"

	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/artifact/keeper"
	"sparkdream/x/artifact/types"
)

// SimulateMsgInscribe inscribes a small random PNG from a random account.
// The dry run in deliver turns an account that may not inscribe (not a
// member at the trust level, or over its daily quota) into a NoOp.
func SimulateMsgInscribe(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txGen client.TxConfig,
) simtypes.Operation {
	return func(r *rand.Rand, app *baseapp.BaseApp, ctx sdk.Context, accs []simtypes.Account, chainID string,
	) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		simAccount, _ := simtypes.RandomAcc(r, accs)
		w, h := 1+r.Intn(8), 1+r.Intn(8)
		seed := [3]byte{byte(r.Intn(256)), byte(r.Intn(256)), byte(r.Intn(256))}
		data := types.ProfilePNG(w, h, func(x, y int) [3]byte {
			return [3]byte{seed[0] + byte(x), seed[1] + byte(y), seed[2] + byte(x*y)}
		})
		msg := &types.MsgInscribe{
			Creator:                simAccount.Address.String(),
			ContentType:            types.ContentTypePNG,
			Data:                   data,
			AcceptedContentLicense: types.ContentLicense,
		}
		return deliver(r, app, ctx, ak, bk, txGen, simAccount, msg, keeper.InscriptionFee(len(data), k.GetParams(ctx)))
	}
}
