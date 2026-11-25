package keeper

import (
	"context"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/service/types"
)

// ResolveReportByJury applies a tier-2 jury verdict to an ESCALATED
// report. See x-service-spec.md §5.2 + §6.2.
//
// Who may send it follows the operator's own controller, so that each
// pillar's committee answers for its operators without another pillar's:
//
//   - Relaying the verdict as the jury gave it (ACCEPT at the proposed
//     slash, REJECT) takes a member of the operator's controller group,
//     that group's policy or its parent's, or governance. The resolver is
//     a low-trust relayer here: the on-chain integrity check is the
//     verdict cross-check against x/rep's JuryReview. A member of the
//     Commons Operations Committee may relay too, for any operator, as
//     before: a relay decides nothing, and it keeps a verdict from waiting
//     on a controller that has gone quiet.
//   - The two choices that depart from the jury's verdict (REDUCE,
//     dissolve) are a decision, not a relay: the controller's policy, its
//     parent's policy, or governance (SVC-101). No other body has a say,
//     unless the controller group has been deleted: then the Commons
//     Operations Committee or Commons Council policy decides.
//
// The controller is the one on the operator's record when the message
// arrives. After a controller transfer (itself a jury's decision), the new
// controller answers for the operator, open reports included.
//
// An UPHOLD nobody relays is applied by the EndBlocker at
// max_escalated_blocks (sweepEscalatedReports).
//
// Verdict semantics (mapping to x/rep verdicts in §6.2):
//   - ACCEPT: requires JuryReview verdict == VERDICT_UPHOLD_CHALLENGE.
//     Apply full proposed_slash_bps. dissolve=true ⇒ unconditional
//     SLASHED; dissolve needs the committee policy, not a member.
//   - REDUCE: also requires JuryReview verdict == VERDICT_UPHOLD_CHALLENGE.
//     Apply a smaller slash; remainder of any contested escrow returns
//     to bond. Needs the committee policy, not a member.
//   - REJECT: requires JuryReview verdict ∈ {VERDICT_REJECT_CHALLENGE,
//     VERDICT_INCONCLUSIVE}. No slash; contested escrow (if any)
//     returns to bond.
//
// On all paths the report transitions to RESOLVED_T2 and is removed
// from EscalatedReportsQueue. Reporter deposit is refunded on
// ACCEPT/REDUCE, forfeited to community pool on REJECT.
//
// Note: msg.JuryAuthority is the resolver's bech32 address. The
// proto field name is retained for backward compatibility with the
// scaffolded code; conceptually it means "the council member relaying
// the jury verdict" rather than "the x/rep module account."
func (k msgServer) ResolveReportByJury(ctx context.Context, msg *types.MsgResolveReportByJury) (*types.MsgResolveReportByJuryResponse, error) {
	report, err := k.Reports.Get(ctx, msg.ReportId)
	if err != nil {
		return nil, types.ErrReportNotFound.Wrap(err.Error())
	}
	// Authority gate: the operator's controller, or a relaying Commons
	// Operations Committee member (§5.2 + §6.2). An operator archived
	// since the escalation has no controller to ask; applyJuryVerdict
	// refuses the report below.
	controller := k.reportController(ctx, report)
	if err := k.assertVerdictRelayer(ctx, msg.JuryAuthority, controller); err != nil {
		return nil, err
	}
	if report.Status != types.ReportStatus_REPORT_STATUS_ESCALATED {
		return nil, types.ErrInvalidVerdict.Wrap("report is not ESCALATED")
	}

	// Verdict cross-check against the underlying JuryReview (§6.2).
	// Skipped in standalone-mode when repKeeper is not wired.
	if err := k.crossCheckSlashVerdict(ctx, report.JuryCaseId, msg.Verdict); err != nil {
		return nil, err
	}

	// Verdict ↔ slash_bps relationship (§5.2 table).
	switch msg.Verdict {
	case types.JuryVerdict_JURY_VERDICT_ACCEPT:
		if msg.SlashBps != report.ProposedSlashBps {
			return nil, types.ErrInvalidVerdict.Wrapf(
				"ACCEPT requires slash_bps==proposed (%d != %d)",
				msg.SlashBps, report.ProposedSlashBps,
			)
		}
	case types.JuryVerdict_JURY_VERDICT_REDUCE:
		if msg.SlashBps == 0 || msg.SlashBps >= report.ProposedSlashBps {
			return nil, types.ErrInvalidVerdict.Wrap("REDUCE requires 0 < slash_bps < proposed")
		}
		if msg.Dissolve {
			return nil, types.ErrInvalidVerdict.Wrap("REDUCE cannot dissolve")
		}
	case types.JuryVerdict_JURY_VERDICT_REJECT:
		if msg.SlashBps != 0 {
			return nil, types.ErrInvalidVerdict.Wrap("REJECT requires slash_bps == 0")
		}
		if msg.Dissolve {
			return nil, types.ErrInvalidVerdict.Wrap("REJECT cannot dissolve")
		}
	default:
		return nil, types.ErrInvalidVerdict.Wrap(msg.Verdict.String())
	}

	// SVC-101: the jury decided UPHOLD or not; a single member only relays
	// that. Departing from it (a REDUCE below the proposed slash, or
	// dissolving the operator outright) is a decision of the operator's
	// controller: its policy, its parent's policy, or governance.
	if msg.Verdict == types.JuryVerdict_JURY_VERDICT_REDUCE || msg.Dissolve {
		if err := k.assertControllerDecision(ctx, msg.JuryAuthority, controller); err != nil {
			return nil, err
		}
	}

	if err := k.applyJuryVerdict(ctx, report, msg.Verdict, msg.SlashBps, msg.Dissolve); err != nil {
		return nil, err
	}
	return &types.MsgResolveReportByJuryResponse{}, nil
}

// applyJuryVerdict applies a tier-2 verdict to an ESCALATED report: the
// slash (drawn from a contested escrow if one is still held, else from the
// bond), the reporter deposit, the reputation deduction and, on dissolve or
// an emptied bond, dissolution. Called by MsgResolveReportByJury after its
// checks, and by the escalated-report sweep, which applies a tallied
// UPHOLD as ACCEPT at the proposed slash when nobody relayed it (SVC-101).
func (k Keeper) applyJuryVerdict(ctx context.Context, report types.Report, verdict types.JuryVerdict, slashBps uint32, dissolve bool) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	currentHeight := sdkCtx.BlockHeight()

	opBytes, err := k.addrBytes(report.OperatorAddress)
	if err != nil {
		return err
	}
	op, exists := k.GetOperator(ctx, opBytes, report.ServiceType)
	if !exists {
		// Operator archived since escalation — shouldn't happen because
		// dissolution closes ESCALATED reports as CLOSED_OPERATOR_DISSOLVED,
		// but defensive guard.
		return types.ErrOperatorNotFound
	}

	cfg, err := k.resolveServiceTypeConfig(ctx, op.ServiceType)
	if err != nil {
		return err
	}

	// Find any escrow that may still be holding contested T1 funds for
	// this report. If found, we re-route it based on verdict; if not,
	// any slash is taken directly from bond.
	escrow, escrowID, hasEscrow, err := k.findTier1EscrowForReportK(ctx, opBytes, report.ServiceType, report.ReportId)
	if err != nil {
		return err
	}

	// Compute the slash amount the jury verdict imposes. Bond-blocks
	// settled BEFORE the bond change (§6.6).
	k.settleBondBlocks(&op, currentHeight)

	// Capture pre-mutation status so we can detect ACTIVE → UNDERFUNDED
	// or UNDERFUNDED → ACTIVE transitions for hook firing after the
	// state writes complete (Phase 0 federation→service migration).
	preStatus := op.Status
	underfundedTransition := false

	bondDenom := k.BondDenom(ctx)

	var slashAmount sdkmath.Int
	if verdict == types.JuryVerdict_JURY_VERDICT_REJECT {
		slashAmount = sdkmath.ZeroInt()
	} else {
		// ACCEPT or REDUCE — compute on whichever pool the slash is
		// drawn from. If we have a contested escrow, the slash is
		// bounded by the escrow amount; the difference returns to bond.
		// If no escrow, the slash debits the current bond directly.
		//
		// With a contested escrow still held (not reachable today —
		// ContestSlash returns the escrow to bond before escalating — but
		// kept correct for any path that holds it through the contest):
		// ACCEPT keeps the escrow as the slash, since it already IS the
		// proposed slash taken at tier 1; REDUCE recomputes on the bond
		// as it stood before the tier-1 slash (bond + escrow) and is
		// capped at the escrow. Applying bps to the escrow itself would
		// slash bps² of the bond.
		switch {
		case hasEscrow && verdict == types.JuryVerdict_JURY_VERDICT_ACCEPT:
			slashAmount = escrow.Amount
		case hasEscrow:
			slashAmount = computeSlashAmount(op.BondAmount.Add(escrow.Amount), slashBps)
		default:
			slashAmount = computeSlashAmount(op.BondAmount, slashBps)
		}
	}

	switch {
	case hasEscrow && slashAmount.IsZero():
		// REJECT (or zero-bps REDUCE — caught above): return full escrow
		// to operator's bond.
		op.BondAmount = op.BondAmount.Add(escrow.Amount)
	case hasEscrow:
		// Slash is bounded by the escrow. Pay slashAmount from module
		// account → community pool; return the rest (escrow.Amount - slash)
		// to operator's bond.
		if slashAmount.GT(escrow.Amount) {
			// Defensive: REDUCE constraint should have prevented this.
			slashAmount = escrow.Amount
		}
		if !slashAmount.IsZero() && k.distributionKeeper() != nil {
			payout := sdk.NewCoin(bondDenom, slashAmount)
			if err := k.distributionKeeper().FundCommunityPool(ctx, sdk.NewCoins(payout), k.bankModuleAddress()); err != nil {
				return err
			}
		}
		refund := escrow.Amount.Sub(slashAmount)
		if refund.IsPositive() {
			op.BondAmount = op.BondAmount.Add(refund)
		}
	default:
		// Direct escalation (no prior T1). Debit op.BondAmount and pay
		// slash to community pool.
		if !slashAmount.IsZero() {
			if slashAmount.GT(op.BondAmount) {
				slashAmount = op.BondAmount
			}
			op.BondAmount = op.BondAmount.Sub(slashAmount)
			clampPendingWithdrawal(&op)
			if k.distributionKeeper() != nil {
				if err := k.distributionKeeper().FundCommunityPool(
					ctx,
					sdk.NewCoins(sdk.NewCoin(bondDenom, slashAmount)),
					k.bankModuleAddress(),
				); err != nil {
					return err
				}
			}
			// Status may flip ACTIVE → UNDERFUNDED — borrow applySlashToBond's
			// rule rather than re-implementing.
			if op.Status == types.OperatorStatus_OPERATOR_STATUS_ACTIVE &&
				op.BondAmount.LT(cfg.MinBondAmount) {
				op.Status = types.OperatorStatus_OPERATOR_STATUS_UNDERFUNDED
				op.UnderfundedSince = currentHeight
				underfundedTransition = true
			}
		}
	}

	// Escrow returned to bond (REJECT, or the unslashed remainder of a
	// REDUCE): an UNDERFUNDED operator whose bond clears min_bond again
	// goes back to ACTIVE, exactly as a contest or top-up would.
	refundedTransition := false
	if hasEscrow && op.Status == types.OperatorStatus_OPERATOR_STATUS_UNDERFUNDED && op.BondAmount.GTE(cfg.MinBondAmount) {
		if op.UnderfundedSince > 0 {
			if err := k.removeUnderfundedQueueEntry(ctx, op.UnderfundedSince, opBytes, op.ServiceType); err != nil {
				return err
			}
		}
		op.Status = types.OperatorStatus_OPERATOR_STATUS_ACTIVE
		op.UnderfundedSince = 0
		refundedTransition = true
	}

	// Clean up the escrow row + indexes regardless of verdict (the
	// contested funds have been routed by this point).
	if hasEscrow {
		if err := k.Tier1Escrow.Remove(ctx, escrowID); err != nil {
			return err
		}
		if err := k.Tier1EscrowByOperator.Remove(ctx, collections.Join3(opBytes, op.ServiceType, escrowID)); err != nil {
			return err
		}
		if err := k.Tier1EscrowReleaseQueue.Remove(ctx, collections.Join(escrow.ReleaseAt, escrowID)); err != nil {
			return err
		}
	}

	// Dissolve check (§5.2): ACCEPT with dissolve=true OR bond → 0 ⇒
	// SLASHED + archive + dissolution hook + close any open reports.
	dissolveNow := dissolve || (verdict != types.JuryVerdict_JURY_VERDICT_REJECT && op.BondAmount.IsZero())

	// Update report.
	report.Status = types.ReportStatus_REPORT_STATUS_RESOLVED_T2
	report.SlashAmount = slashAmount
	if err := k.Reports.Set(ctx, report.ReportId, report); err != nil {
		return err
	}
	if err := k.EscalatedReportsQueue.Remove(ctx, collections.Join(report.EscalatedAt, report.ReportId)); err != nil {
		return err
	}

	// Reporter deposit: refund on ACCEPT/REDUCE, forfeit on REJECT.
	if verdict == types.JuryVerdict_JURY_VERDICT_REJECT {
		if err := k.forfeitDepositToCommunityPool(ctx, report.Deposit); err != nil {
			return err
		}
	} else {
		if err := k.refundDepositToReporter(ctx, report); err != nil {
			return err
		}
	}

	// §6.6: a jury slash is final on resolution. bondBefore reconstructs
	// the bond as it stood before any slash on this report: the bond now
	// held (escrow refund already folded in) plus what was just taken. A
	// dissolution confiscates whatever bond remains, and that remainder is
	// a slash too: the deduction covers the whole amount the operator
	// loses, not only the bps the verdict named.
	bondBefore := op.BondAmount.Add(slashAmount)
	deducted := slashAmount
	if dissolveNow && op.BondAmount.IsPositive() {
		deducted = deducted.Add(op.BondAmount)
	}
	if !deducted.IsZero() {
		if err := k.deductReputationOnSlash(ctx, op, opBytes, deducted, bondBefore, types.JurySlashReputationMultiplier); err != nil {
			sdkCtx.Logger().Warn(
				"x/service: reputation deduction on jury slash failed (non-fatal)",
				"operator", op.Address,
				"service_type", op.ServiceType,
				"error", err,
			)
		}
	}

	if !dissolveNow {
		if err := k.PutOperator(ctx, op); err != nil {
			return err
		}
	} else {
		if err := k.dissolveOperator(ctx, &op, currentHeight, report.ReportId); err != nil {
			return err
		}
	}

	verdictStr := verdict.String()
	slashCoin := sdk.NewCoin(bondDenom, slashAmount)
	events := sdk.Events{
		types.NewReportResolvedT2Event(report.ReportId, verdictStr, slashCoin, dissolve),
	}
	if !slashAmount.IsZero() {
		events = append(events, types.NewOperatorSlashedEvent(
			op.Address, op.ServiceType,
			slashCoin,
			sdk.NewCoin(bondDenom, op.BondAmount), types.TierTier2, report.ReportId,
		))
	}
	sdkCtx.EventManager().EmitEvents(events)
	emitReportResolved(report.ServiceType, types.TierTier2, verdictStr)
	if !slashAmount.IsZero() {
		emitSlashAmount(op.ServiceType, types.TierTier2, float32(slashAmount.Int64()))
	}

	// AfterOperatorUnderfunded fires after state writes complete so
	// consumer hooks see the post-transition state. Suppressed when the
	// operator dissolved this block (AfterOperatorDissolved already
	// covers that). Phase 0 federation→service migration.
	if refundedTransition && !dissolveNow && k.hooks() != nil {
		k.hooks().AfterOperatorReFunded(ctx, sdk.AccAddress(opBytes), op.ServiceType)
	}
	if underfundedTransition && !dissolveNow && k.hooks() != nil {
		_ = preStatus // captured at top for symmetry; not currently used post-dissolve gate
		k.hooks().AfterOperatorUnderfunded(ctx, sdk.AccAddress(opBytes), op.ServiceType)
	}

	return nil
}

// assertCouncilResolver gates a jury-resolver msg to members of the
// Commons Council Operations Committee: a body that is no party to the
// case. MsgFinalizeControllerTransfer uses it alone (the controller losing
// or gaining the operator is a party there); for a report verdict it is the
// fallback relayer behind the operator's own controller
// (assertVerdictRelayer). In standalone-mode (commonsKeeper not wired) the gate is
// skipped — production wiring always supplies the keeper.
func (k Keeper) assertCouncilResolver(ctx context.Context, signer string) error {
	if _, err := k.addrBytes(signer); err != nil {
		return types.ErrUnauthorizedCouncilResolver.Wrap("invalid resolver address")
	}
	if k.commonsKeeper() == nil {
		// Standalone test mode — no gate enforceable. Production never
		// hits this branch because SetCrossModuleKeepers always supplies
		// commonsKeeper.
		return nil
	}
	if !k.commonsKeeper().IsCouncilAuthorized(ctx, signer, "commons", "operations") {
		return types.ErrUnauthorizedCouncilResolver.Wrap(signer)
	}
	return nil
}

// reportController returns the controller of the operator a report is
// against, or "" when the operator record is gone.
func (k Keeper) reportController(ctx context.Context, report types.Report) string {
	opBytes, err := k.addrBytes(report.OperatorAddress)
	if err != nil {
		return ""
	}
	op, exists := k.GetOperator(ctx, opBytes, report.ServiceType)
	if !exists {
		return ""
	}
	return op.Controller
}

// assertVerdictRelayer gates the relay of a jury's verdict as given
// (ACCEPT at the proposed slash, REJECT): a member of the operator's
// controller group, an executed decision of that group or its parent,
// governance, or anyone assertCouncilResolver accepts (the Commons
// Operations Committee and its members). Skipped in standalone mode.
func (k Keeper) assertVerdictRelayer(ctx context.Context, signer, controller string) error {
	if _, err := k.addrBytes(signer); err != nil {
		return types.ErrUnauthorizedCouncilResolver.Wrap("invalid resolver address")
	}
	if k.commonsKeeper() == nil {
		return nil
	}
	if controller != "" {
		if k.commonsKeeper().IsGroupPolicyOrParent(ctx, controller, signer) {
			return nil
		}
		if member, err := k.commonsKeeper().IsGroupPolicyMember(ctx, controller, signer); err == nil && member {
			return nil
		}
	}
	return k.assertCouncilResolver(ctx, signer)
}

// assertControllerDecision gates the resolver choices that depart from the
// jury's verdict (REDUCE, dissolve) to an executed decision of the
// operator's controller: its policy address, its parent's, or governance.
// Never one member's signature, and never another pillar's body.
//
// A controller whose group has been deleted since can decide nothing, and
// its parent is no longer on record. The Commons Operations Committee or
// Commons Council policy decides for such an operator (or governance), as
// they did for every operator before the rule followed the controller:
// otherwise only a full governance proposal could reduce a slash or
// dissolve an operator left without a controller. Skipped in standalone
// mode like assertCouncilResolver.
func (k Keeper) assertControllerDecision(ctx context.Context, signer, controller string) error {
	if k.commonsKeeper() == nil {
		return nil
	}
	if controller != "" && k.commonsKeeper().IsGroupPolicyAddress(ctx, controller) {
		if k.commonsKeeper().IsGroupPolicyOrParent(ctx, controller, signer) {
			return nil
		}
		return types.ErrUnauthorizedCouncilResolver.Wrapf(
			"%s: REDUCE and dissolve need the policy of the operator's controller or of its parent, or governance", signer)
	}
	if !k.commonsKeeper().IsCouncilOrCommitteePolicy(ctx, signer, "commons", "operations") {
		return types.ErrUnauthorizedCouncilResolver.Wrapf(
			"%s: the operator's controller is no longer a group, so REDUCE and dissolve need the Commons Operations Committee or Commons Council policy, or governance", signer)
	}
	return nil
}

// crossCheckSlashVerdict verifies that the resolver's submitted
// service.slash verdict is consistent with the underlying x/rep
// JuryReview's tallied verdict (§6.2 mapping table). Returns
// ErrJuryVerdictMismatch on disagreement; skipped in standalone mode.
//
//   - ACCEPT or REDUCE requires JuryReview verdict == UPHOLD_CHALLENGE
//   - REJECT requires JuryReview verdict ∈ {REJECT_CHALLENGE, INCONCLUSIVE}
//   - PENDING (jury hasn't tallied yet) always rejects — the resolver
//     must wait until x/rep's TallyJuryVotes runs.
func (k Keeper) crossCheckSlashVerdict(ctx context.Context, juryCaseID uint64, submittedVerdict types.JuryVerdict) error {
	if k.repKeeper() == nil || juryCaseID == 0 {
		return nil
	}
	verdictName, err := k.repKeeper().GetJuryVerdictName(ctx, juryCaseID)
	if err != nil {
		return types.ErrJuryVerdictMismatch.Wrapf("could not fetch JuryReview %d: %v", juryCaseID, err)
	}
	switch submittedVerdict {
	case types.JuryVerdict_JURY_VERDICT_ACCEPT, types.JuryVerdict_JURY_VERDICT_REDUCE:
		if verdictName != types.JuryVerdictUpholdChallenge {
			return types.ErrJuryVerdictMismatch.Wrapf(
				"resolver submitted %s but jury voted %s", submittedVerdict, verdictName,
			)
		}
	case types.JuryVerdict_JURY_VERDICT_REJECT:
		if verdictName != types.JuryVerdictRejectChallenge && verdictName != types.JuryVerdictInconclusive {
			return types.ErrJuryVerdictMismatch.Wrapf(
				"resolver submitted REJECT but jury voted %s", verdictName,
			)
		}
	}
	return nil
}

// refundDepositToReporter pays the report's deposit back to its
// reporter from the module account. No-op on zero deposit.
func (k Keeper) refundDepositToReporter(ctx context.Context, report types.Report) error {
	if report.Deposit.IsNil() || report.Deposit.IsZero() {
		return nil
	}
	reporterBytes, err := k.addrBytes(report.Reporter)
	if err != nil {
		return err
	}
	depositCoin := sdk.NewCoin(k.BondDenom(ctx), report.Deposit)
	return k.bankKeeper.SendCoinsFromModuleToAccount(
		ctx, types.ModuleName, sdk.AccAddress(reporterBytes), sdk.NewCoins(depositCoin),
	)
}

// forfeitDepositToCommunityPool routes the deposit amount to the
// community pool (REJECT verdict, §3.4.6). No-op on zero deposit or
// when distributionKeeper is unwired (standalone dev mode).
func (k Keeper) forfeitDepositToCommunityPool(ctx context.Context, depositAmount sdkmath.Int) error {
	if depositAmount.IsNil() || depositAmount.IsZero() {
		return nil
	}
	if k.distributionKeeper() == nil {
		return nil
	}
	depositCoin := sdk.NewCoin(k.BondDenom(ctx), depositAmount)
	return k.distributionKeeper().FundCommunityPool(ctx, sdk.NewCoins(depositCoin), k.bankModuleAddress())
}

// dissolveOperator transitions an operator to SLASHED and archives the
// record. Used by:
//   - MsgResolveReportByJury ACCEPT + dissolve=true (or bond → 0);
//   - the public TerminateOperator keeper method (§6.7).
//
// Side effects per §3.4.9:
//   - any remaining bond is transferred to the community pool;
//   - all open reports against the operator are closed as
//     CLOSED_OPERATOR_DISSOLVED (deposits refunded);
//   - record archived as SLASHED;
//   - ServiceHooks.AfterOperatorDissolved fires (so x/commons cancels
//     RecurringSpend schedules — §6.1);
//   - emits service.operator_dissolved + service.operator_archived events.
func (k Keeper) dissolveOperator(ctx context.Context, op *types.Operator, currentHeight int64, causingReportID uint64) error {
	// Capture confiscated amount BEFORE zeroing for the event.
	bondDenom := k.BondDenom(ctx)
	confiscated := sdk.NewCoin(bondDenom, op.BondAmount)

	// Transfer remaining bond to community pool.
	if !op.BondAmount.IsZero() && k.distributionKeeper() != nil {
		if err := k.distributionKeeper().FundCommunityPool(ctx, sdk.NewCoins(confiscated), k.bankModuleAddress()); err != nil {
			return err
		}
	}

	op.BondAmount = sdkmath.ZeroInt()
	op.Status = types.OperatorStatus_OPERATOR_STATUS_SLASHED
	op.RetiredAt = currentHeight
	clearPendingWithdrawal(op)

	// Close any open reports against this operator with deposit refunds
	// (§3.4.9).
	opBytes, err := k.addrBytes(op.Address)
	if err != nil {
		return err
	}
	if err := k.closeOpenReportsOnDissolve(ctx, opBytes, op.ServiceType); err != nil {
		return err
	}

	if err := k.ArchiveOperator(ctx, *op); err != nil {
		return err
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	sdkCtx.EventManager().EmitEvents(sdk.Events{
		types.NewOperatorDissolvedEvent(op.Address, op.ServiceType, confiscated, causingReportID),
		types.NewOperatorArchivedEvent(op.Address, op.ServiceType, "SLASHED", currentHeight),
	})
	emitOperatorDissolved(op.ServiceType, types.TierTier2)

	if k.hooks() != nil {
		k.hooks().AfterOperatorDissolved(ctx, sdk.AccAddress(opBytes), op.ServiceType)
	}

	return nil
}
