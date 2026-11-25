package simulation

import (
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/service/keeper"
	"sparkdream/x/service/types"
)

// SimulateMsgResolveReportByJury applies an x/rep jury verdict to an
// ESCALATED report. While the jury is undecided its seated live sim jurors
// vote first (real MsgSubmitJurorVote txs); once it has decided, a member
// of the operator's controller group or of the Commons Operations Committee
// relays the matching verdict: ACCEPT at the proposed slash after an upheld
// challenge, REJECT after a rejected or inconclusive one. The two choices
// that depart from the verdict (REDUCE, dissolve) take the controller's
// policy, an executed proposal, and are not simulated: sending them as a
// member was refused every time and left half the upheld verdicts
// unrelayed. Reports reach ESCALATED through MsgResolveReport or
// MsgContestSlash.
func SimulateMsgResolveReportByJury(ak types.AuthKeeper, bk types.BankKeeper, k keeper.Keeper, txGen client.TxConfig) simtypes.Operation {
	label := &types.MsgResolveReportByJury{}
	return operation(ak, bk, k, txGen, label, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		escalated, err := e.reports(types.ReportStatus_REPORT_STATUS_ESCALATED, nil)
		if err != nil {
			return noOpErr(label, err)
		}
		rep, ok := pick(e.r, escalated)
		if !ok {
			return noOp(label, "no escalated report")
		}
		verdict, vote, why, err := e.juryVerdict(rep.JuryCaseId)
		if err != nil {
			return noOpErr(label, err)
		}
		if verdict == reptypes.Verdict_VERDICT_PENDING {
			if vote.OK {
				return relabel(vote, sdk.MsgTypeURL(label), "jurors vote on the case behind"), nil, nil
			}
			return noOp(label, "jury undecided: "+why)
		}
		controller := ""
		if op, found := e.operator(rep.OperatorAddress, rep.ServiceType); found {
			controller = op.Controller
		}
		relayer, ok := pick(e.r, e.verdictRelayers(controller))
		if !ok {
			return noOp(label, "no live member of the controller or of the Commons Operations Committee to relay the verdict")
		}
		msg := &types.MsgResolveReportByJury{JuryAuthority: relayer.Address.String(), ReportId: rep.ReportId}
		if verdict != reptypes.Verdict_VERDICT_UPHOLD_CHALLENGE {
			msg.Verdict = types.JuryVerdict_JURY_VERDICT_REJECT
		} else {
			msg.Verdict = types.JuryVerdict_JURY_VERDICT_ACCEPT
			msg.SlashBps = rep.ProposedSlashBps
		}
		return e.submit(relayer, msg, math.ZeroInt())
	})
}
