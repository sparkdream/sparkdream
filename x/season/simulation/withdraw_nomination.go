package simulation

import (
	"math/rand"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// SimulateMsgWithdrawNomination delivers MsgWithdrawNomination for a sim
// account's support of a current-season nomination during the season's
// NOMINATION phase. Skips every other phase (the simulated season never
// leaves ACTIVE, so this is normally a NoOp) and dry-runs the message
// through its handler before delivering.
func SimulateMsgWithdrawNomination(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txCfg client.TxConfig,
) simtypes.Operation {
	return func(r *rand.Rand, app *baseapp.BaseApp, ctx sdk.Context, accs []simtypes.Account, chainID string,
	) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		msg := &types.MsgWithdrawNomination{}

		if k.IsInMaintenanceMode(ctx) {
			return noOp(msg, "maintenance mode")
		}
		season, err := k.Season.Get(ctx)
		if err != nil || season.Status != types.SeasonStatus_SEASON_STATUS_NOMINATION {
			return noOp(msg, "season not in nomination phase")
		}
		var supports []types.NominationSupport
		if err := k.NominationSupport.Walk(ctx, nil, func(_ collections.Pair[uint64, string], sup types.NominationSupport) (bool, error) {
			if sup.Season != season.Number {
				return false, nil
			}
			if _, ok := getAccountForAddress(sup.Supporter, accs); ok {
				supports = append(supports, sup)
			}
			return false, nil
		}); err != nil {
			return noOpErr(msg, err)
		}
		sup, ok := pick(r, supports)
		if !ok {
			return noOp(msg, "no sim-account nomination support")
		}
		supporter, _ := getAccountForAddress(sup.Supporter, accs)
		msg.Creator, msg.NominationId = sup.Supporter, sup.NominationId
		if err := dryRunMsg(app, ctx, msg); err != nil {
			return noOp(msg, "handler would reject: "+err.Error())
		}

		return deliver(r, app, ctx, txCfg, ak, bk, supporter, msg)
	}
}
