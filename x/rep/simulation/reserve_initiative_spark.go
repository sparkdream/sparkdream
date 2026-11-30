package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// SimulateMsgReserveInitiativeSpark attaches additional project SPARK to an
// OPEN or ASSIGNED initiative under a budget-backed project that still holds
// unreserved SPARK.
func SimulateMsgReserveInitiativeSpark(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txGen client.TxConfig,
) simtypes.Operation {
	label := &types.MsgReserveInitiativeSpark{}
	return operation(ak, bk, k, txGen, label, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		ps, err := e.projects(func(p types.Project) bool {
			if p.Status != types.ProjectStatus_PROJECT_STATUS_ACTIVE || p.Permissionless {
				return false
			}
			approvedSpark := keeper.DerefInt(p.ApprovedSpark)
			if !approvedSpark.IsPositive() || !keeper.DerefInt(p.ApprovedBudget).IsPositive() {
				return false
			}
			left := approvedSpark.Sub(keeper.DerefInt(p.SpentSpark)).Sub(keeper.DerefInt(p.AllocatedSpark))
			return left.IsPositive()
		})
		if err != nil {
			return noOpErr(label, err)
		}
		if len(ps) == 0 {
			return noOp(label, "no ACTIVE project with unreserved SPARK")
		}
		byID := make(map[uint64]types.Project, len(ps))
		for _, p := range ps {
			byID[p.Id] = p
		}

		ins, err := e.initiatives(func(in types.Initiative) bool {
			if in.Status != types.InitiativeStatus_INITIATIVE_STATUS_OPEN &&
				in.Status != types.InitiativeStatus_INITIATIVE_STATUS_ASSIGNED {
				return false
			}
			_, ok := byID[in.ProjectId]
			return ok
		})
		if err != nil {
			return noOpErr(label, err)
		}
		if len(ins) == 0 {
			return noOp(label, "no OPEN or ASSIGNED initiative under a SPARK-funded project")
		}

		var cands []candidate
		for _, in := range ins {
			p := byID[in.ProjectId]
			approvedBudget := keeper.DerefInt(p.ApprovedBudget)
			approvedSpark := keeper.DerefInt(p.ApprovedSpark)
			left := approvedSpark.Sub(keeper.DerefInt(p.SpentSpark)).Sub(keeper.DerefInt(p.AllocatedSpark))
			existing := keeper.DerefInt(in.SparkReward)
			shareLeft := keeper.DerefInt(in.Budget).Mul(approvedSpark).Quo(approvedBudget).Sub(existing)
			sponsorship := e.k.GetInitiativeSponsorship(e.ctx, in.Id)
			tierLeft := e.params.TierMaxSpark(in.Tier).Sub(existing).Sub(sponsorship.TreasuryAmount)

			maxAdd := math.MinInt(math.MinInt(left, shareLeft), tierLeft)
			if !maxAdd.IsPositive() {
				continue
			}
			signers := e.initiativeSigners(p)
			signer, ok := pick(e.r, signers)
			if !ok {
				continue
			}
			amt := randBetween(e.r, math.OneInt(), maxAdd)
			cands = append(cands, candidate{
				acc: signer.acc,
				msg: &types.MsgReserveInitiativeSpark{
					Creator:      signer.addr(),
					InitiativeId: in.Id,
					Amount:       amt,
				},
				spent: math.ZeroInt(),
			})
		}
		return e.firstValid(label, cands, 6, "no initiative eligible for additional project SPARK")
	})
}
