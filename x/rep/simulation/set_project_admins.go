package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// liveProjects returns the PROPOSED and ACTIVE projects accepted by keep.
func (e *simEnv) liveProjects(keep func(types.Project) bool) ([]types.Project, error) {
	return e.projects(func(p types.Project) bool {
		live := p.Status == types.ProjectStatus_PROJECT_STATUS_PROPOSED ||
			p.Status == types.ProjectStatus_PROJECT_STATUS_ACTIVE
		return live && (keep == nil || keep(p))
	})
}

// SimulateMsgSetProjectAdmins has the creator of a live project rewrite its
// admin list: it keeps some of the members already listed and names up to
// two more active members, who are invited.
func SimulateMsgSetProjectAdmins(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	label := &types.MsgSetProjectAdmins{}
	return operation(ak, bk, k, txGen, label, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		ps, err := e.liveProjects(func(p types.Project) bool {
			_, ok := e.account(p.Creator)
			return ok
		})
		if err != nil {
			return noOpErr(label, err)
		}
		ms, err := e.members(nil)
		if err != nil {
			return noOpErr(label, err)
		}
		cands := make([]candidate, 0, len(ps))
		for _, p := range ps {
			acc, _ := e.account(p.Creator)
			listed := map[string]bool{p.Creator: true}
			var admins []string
			for _, a := range append(append([]string{}, p.Admins...), p.InvitedAdmins...) {
				listed[a] = true
				if e.r.Intn(3) != 0 {
					admins = append(admins, a)
				}
			}
			for _, i := range e.r.Perm(len(ms)) {
				if len(admins) >= types.MaxProjectAdmins || e.r.Intn(2) == 0 {
					break
				}
				if addr := ms[i].addr(); !listed[addr] {
					listed[addr] = true
					admins = append(admins, addr)
				}
			}
			cands = append(cands, candidate{acc: acc, msg: &types.MsgSetProjectAdmins{
				Creator: p.Creator, ProjectId: p.Id, Admins: admins,
			}, spent: math.ZeroInt()})
		}
		return e.firstValid(label, cands, 4, "no live project whose creator can set admins")
	})
}
