package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// SimulateMsgAcceptProjectAdmin has a member accept an invitation to
// administer a live project.
func SimulateMsgAcceptProjectAdmin(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	label := &types.MsgAcceptProjectAdmin{}
	return operation(ak, bk, k, txGen, label, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		ps, err := e.liveProjects(func(p types.Project) bool { return len(p.InvitedAdmins) > 0 })
		if err != nil {
			return noOpErr(label, err)
		}
		var cands []candidate
		for _, p := range ps {
			for _, invited := range p.InvitedAdmins {
				if acc, ok := e.account(invited); ok {
					cands = append(cands, candidate{acc: acc, msg: &types.MsgAcceptProjectAdmin{
						Creator: invited, ProjectId: p.Id,
					}, spent: math.ZeroInt()})
				}
			}
		}
		return e.firstValid(label, cands, 4, "no invited project admin can accept")
	})
}
