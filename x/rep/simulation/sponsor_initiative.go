package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// SimulateMsgSponsorInitiative has a member unaffiliated with an OPEN or
// ASSIGNED initiative escrow its own SPARK for the assignee. With no such
// initiative one is created first.
func SimulateMsgSponsorInitiative(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	label := &types.MsgSponsorInitiative{}
	return operation(ak, bk, k, txGen, label, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		floor := e.params.MinInitiativeSponsorship
		if floor.IsNil() || !floor.IsPositive() {
			return noOp(label, "sponsorship is disabled")
		}
		ins, err := e.initiatives(func(in types.Initiative) bool {
			return in.Status == types.InitiativeStatus_INITIATIVE_STATUS_OPEN ||
				in.Status == types.InitiativeStatus_INITIATIVE_STATUS_ASSIGNED
		})
		if err != nil {
			return noOpErr(label, err)
		}
		if len(ins) == 0 {
			in, ok, err := e.openInitiative(nil)
			if err != nil {
				return noOpErr(label, err)
			}
			if !ok {
				return noOp(label, "no OPEN or ASSIGNED initiative and none could be created")
			}
			ins = []types.Initiative{in}
		}
		// A sponsor keeps enough SPARK for the fee next to the escrow.
		sponsors, err := e.members(func(ma memberAcc) bool { return e.spendable(ma.acc).QuoRaw(4).GTE(floor) })
		if err != nil {
			return noOpErr(label, err)
		}
		var cands []candidate
		for _, in := range ins {
			ma, ok := pick(e.r, sponsors)
			if !ok {
				break
			}
			amt := randBetween(e.r, floor, math.MinInt(floor.MulRaw(5), e.spendable(ma.acc).QuoRaw(4)))
			cands = append(cands, candidate{acc: ma.acc, msg: &types.MsgSponsorInitiative{
				Sponsor: ma.addr(), InitiativeId: in.Id, Amount: amt,
			}, spent: amt})
		}
		return e.firstValid(label, cands, 6, "no member can sponsor an initiative")
	})
}
