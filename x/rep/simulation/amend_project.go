package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// SimulateMsgAmendProject has the creator of a PROPOSED project re-point it
// at another council, change its category, or both. A project that was
// already re-pointed the maximum number of times only changes category.
func SimulateMsgAmendProject(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	label := &types.MsgAmendProject{}
	return operation(ak, bk, k, txGen, label, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		ps, err := e.projects(func(p types.Project) bool {
			if _, ok := e.account(p.Creator); !ok {
				return false
			}
			return p.Status == types.ProjectStatus_PROJECT_STATUS_PROPOSED
		})
		if err != nil {
			return noOpErr(label, err)
		}
		if len(ps) == 0 {
			p, ok, err := e.proposeProject(false)
			if err != nil {
				return noOpErr(label, err)
			}
			if ok {
				ps = []types.Project{p}
			}
		}
		cands := make([]candidate, 0, len(ps))
		for _, p := range ps {
			acc, _ := e.account(p.Creator)
			msg := &types.MsgAmendProject{Creator: p.Creator, ProjectId: p.Id}
			if p.CouncilChanges < types.MaxProjectCouncilChanges && e.r.Intn(3) != 0 {
				msg.Council = otherThan(e.r, []string{"technical", "ecosystem", "commons"}, p.Council)
			}
			if msg.Council == "" || e.r.Intn(2) == 0 {
				msg.CategoryName = otherThan(e.r, e.params.ProjectCategories, p.CategoryName)
			}
			cands = append(cands, candidate{acc: acc, msg: msg, spent: math.ZeroInt()})
		}
		return e.firstValid(label, cands, 4, "no PROPOSED project its live creator may amend")
	})
}
