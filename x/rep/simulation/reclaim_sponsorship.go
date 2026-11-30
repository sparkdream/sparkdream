package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// SimulateMsgReclaimSponsorship has a sponsor take back its matured
// contribution (past initiative_bounty_reclaim_delay) to the sponsorship of
// an initiative that is still OPEN.
func SimulateMsgReclaimSponsorship(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	label := &types.MsgReclaimSponsorship{}
	return operation(ak, bk, k, txGen, label, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		var cands []candidate
		err := e.k.InitiativeSponsorship.Walk(e.ctx, nil, func(id uint64, s types.InitiativeSponsorship) (bool, error) {
			in, ok := e.initiative(id)
			if !ok || in.Status != types.InitiativeStatus_INITIATIVE_STATUS_OPEN {
				return false, nil
			}
			for _, c := range s.Contributions {
				if c.Group || e.ctx.BlockHeight() < c.FundedAt+commontypes.Saturate[int64](e.params.InitiativeBountyReclaimDelay) {
					continue
				}
				if acc, ok := e.account(c.Sponsor); ok {
					cands = append(cands, candidate{acc: acc, msg: &types.MsgReclaimSponsorship{
						Sponsor: c.Sponsor, InitiativeId: id,
					}, spent: math.ZeroInt()})
				}
			}
			return false, nil
		})
		if err != nil {
			return noOpErr(label, err)
		}
		return e.firstValid(label, cands, 4, "no live sponsor of an OPEN initiative")
	})
}
