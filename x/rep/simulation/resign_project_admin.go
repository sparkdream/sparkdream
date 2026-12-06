package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// SimulateMsgResignProjectAdmin has a project admin step down or an invited
// member decline.
func SimulateMsgResignProjectAdmin(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	label := &types.MsgResignProjectAdmin{}
	return operation(ak, bk, k, txGen, label, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		ps, err := e.projects(func(p types.Project) bool { return len(p.Admins)+len(p.InvitedAdmins) > 0 })
		if err != nil {
			return noOpErr(label, err)
		}
		var cands []candidate
		for _, p := range ps {
			for _, a := range append(append([]string{}, p.Admins...), p.InvitedAdmins...) {
				if acc, ok := e.account(a); ok {
					cands = append(cands, candidate{acc: acc, msg: &types.MsgResignProjectAdmin{
						Creator: a, ProjectId: p.Id,
					}, spent: math.ZeroInt()})
				}
			}
		}
		return e.firstValid(label, cands, 4, "no project admin or invited member to resign")
	})
}
