package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// SimulateMsgUpdateProject has the creator or an admin of a live project
// rewrite its text.
func SimulateMsgUpdateProject(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	label := &types.MsgUpdateProject{}
	return operation(ak, bk, k, txGen, label, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		ps, err := e.liveProjects(nil)
		if err != nil {
			return noOpErr(label, err)
		}
		var cands []candidate
		for _, p := range ps {
			signers := append([]string{p.Creator}, p.Admins...)
			signer := signers[e.r.Intn(len(signers))]
			acc, ok := e.account(signer)
			if !ok {
				continue
			}
			var milestones []string
			if e.r.Intn(2) == 0 {
				milestones = []string{"draft", "final"}
			}
			cands = append(cands, candidate{acc: acc, msg: &types.MsgUpdateProject{
				Creator:      signer,
				ProjectId:    p.Id,
				Name:         randomName(e.r, "Project"),
				Description:  "Simulation updated project",
				Tags:         p.Tags,
				Deliverables: p.Deliverables,
				Milestones:   milestones,
			}, spent: math.ZeroInt()})
		}
		return e.firstValid(label, cands, 4, "no live project its creator or an admin can update")
	})
}
