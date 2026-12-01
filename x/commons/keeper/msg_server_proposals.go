package keeper

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	commontypes "sparkdream/x/common/types"
	"strconv"
	"strings"

	"sparkdream/x/commons/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/baseapp"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

func (k msgServer) SubmitProposal(goCtx context.Context, msg *types.MsgSubmitProposal) (*types.MsgSubmitProposalResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	// 1. Validate policy address exists
	councilName, err := k.PolicyToName.Get(ctx, msg.PolicyAddress)
	if err != nil {
		return nil, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest, "unknown policy address %s", msg.PolicyAddress)
	}

	// 2. Get extended group for term expiration check
	extGroup, err := k.Groups.Get(ctx, councilName)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to get group")
	}

	// 3. Check term expiration
	if isTermExpired(extGroup, ctx.BlockTime().Unix()) {
		// Allow only MsgRenewGroup when expired. A signaling proposal (no
		// executable messages) doesn't carry MsgRenewGroup either, so reject
		// it here rather than letting the empty for-loop below silently pass.
		if len(msg.Messages) == 0 {
			return nil, errorsmod.Wrapf(
				sdkerrors.ErrUnauthorized,
				"TERM EXPIRED: Group %s expired on %d. You can only submit MsgRenewGroup proposals.",
				councilName, extGroup.CurrentTermExpiration,
			)
		}
		for _, anyMsg := range msg.Messages {
			var sdkMsg sdk.Msg
			if err := k.cdc.UnpackAny(anyMsg, &sdkMsg); err != nil {
				return nil, err
			}
			if sdk.MsgTypeURL(sdkMsg) != "/sparkdream.commons.v1.MsgRenewGroup" {
				return nil, errorsmod.Wrapf(
					sdkerrors.ErrUnauthorized,
					"TERM EXPIRED: Group %s expired on %d. You can only submit MsgRenewGroup proposals.",
					councilName, extGroup.CurrentTermExpiration,
				)
			}
		}
	}

	if err := checkProposalSize(msg.Messages, msg.Metadata); err != nil {
		return nil, err
	}

	// 4. Check proposer is a member
	isMember, err := k.HasMember(ctx, councilName, msg.Proposer)
	if err != nil {
		return nil, err
	}
	if !isMember {
		// A council's veto policy may propose a pure veto for the seat its
		// council holds here (veto_seat.go).
		seat, err := k.vetoSeat(ctx, councilName, msg.Proposer, msg.Messages)
		if err != nil {
			return nil, err
		}
		if seat == "" {
			return nil, errorsmod.Wrapf(sdkerrors.ErrUnauthorized, "%s is not a member of %s", msg.Proposer, councilName)
		}
	}

	// 5. Check permissions for proposed messages
	perms, err := k.PolicyPermissions.Get(ctx, msg.PolicyAddress)
	if err != nil {
		return nil, errorsmod.Wrapf(sdkerrors.ErrUnauthorized, "no permissions found for %s", msg.PolicyAddress)
	}

	// Signaling proposals (no executable messages) are allowed — they record
	// council sentiment without changing state — but they must carry a
	// non-empty metadata so the vote isn't totally blank. Proposals with
	// executable messages are permission-checked in the loop below.
	if len(msg.Messages) == 0 && msg.Metadata == "" {
		return nil, errorsmod.Wrap(sdkerrors.ErrInvalidRequest, "signaling proposal requires non-empty metadata")
	}

	for _, anyMsg := range msg.Messages {
		var sdkMsg sdk.Msg
		if err := k.cdc.UnpackAny(anyMsg, &sdkMsg); err != nil {
			return nil, err
		}
		typeURL := sdk.MsgTypeURL(sdkMsg)

		// A forbidden message never runs, whatever the stored allowlist
		// says (it may predate the ban, or come from a genesis file).
		if types.ForbiddenMessages[typeURL] {
			return nil, errorsmod.Wrapf(sdkerrors.ErrUnauthorized, "msg %s is globally forbidden for group policies", typeURL)
		}

		isAllowed := false
		for _, allowedURL := range perms.AllowedMessages {
			if typeURL == allowedURL {
				isAllowed = true
				break
			}
		}
		if !isAllowed {
			return nil, errorsmod.Wrapf(sdkerrors.ErrUnauthorized, "msg %s not allowed for policy %s", typeURL, msg.PolicyAddress)
		}
	}

	// 5a. A project approval stands alone and names a PROPOSED project
	// (project_recusal.go).
	if err := k.checkProjectApprovalProposal(ctx, msg.Messages); err != nil {
		return nil, err
	}

	// 5b. Proposal fee: a top-level message was floored by the ante (credit
	// consumed here), a nested one pays from the proposer now
	// (proposal_fee.go).
	if err := k.chargeProposalFee(ctx, msg); err != nil {
		return nil, err
	}

	// 6. Get decision policy for timing
	decPolicy, err := k.DecisionPolicies.Get(ctx, msg.PolicyAddress)
	if err != nil {
		return nil, errorsmod.Wrap(err, "decision policy not found")
	}

	// 7. Get current policy version
	policyVersion, err := k.GetPolicyVersion(ctx, msg.PolicyAddress)
	if err != nil {
		return nil, err
	}

	// 8. Create proposal
	proposalID, err := k.ProposalSeq.Next(ctx)
	if err != nil {
		return nil, err
	}

	now := ctx.BlockTime().Unix()
	proposal := types.Proposal{
		Id:             proposalID,
		CouncilName:    councilName,
		PolicyAddress:  msg.PolicyAddress,
		Proposer:       msg.Proposer,
		Messages:       msg.Messages,
		Status:         types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED,
		SubmitTime:     now,
		VotingDeadline: now + decPolicy.VotingPeriod,
		PolicyVersion:  policyVersion,
		Metadata:       msg.Metadata,
		ExecutionTime:  now + decPolicy.VotingPeriod + decPolicy.MinExecutionPeriod,
	}

	// 8b. Secret ballot: snapshot the voters.
	if err := k.setupBallot(ctx, extGroup, &proposal, msg.SecretBallot); err != nil {
		return nil, err
	}

	if err := k.Proposals.Set(ctx, proposalID, proposal); err != nil {
		return nil, err
	}
	if err := k.enqueueProposal(ctx, proposal); err != nil {
		return nil, err
	}

	// 9. Index by council
	if proposerBytes, err := k.addressCodec.StringToBytes(msg.Proposer); err == nil {
		k.notifySeason(ctx, "OnProposalCreated", func(sk types.SeasonKeeper) error {
			return sk.OnProposalCreated(ctx, proposerBytes, proposalID)
		})
	}
	if err := k.ProposalsByCouncil.Set(ctx, collections.Join(councilName, proposalID)); err != nil {
		return nil, err
	}

	ctx.EventManager().EmitEvent(
		sdk.NewEvent(
			"submit_proposal",
			sdk.NewAttribute("proposal_id", fmt.Sprintf("%d", proposalID)),
			sdk.NewAttribute("council_name", councilName),
			sdk.NewAttribute("proposer", msg.Proposer),
			sdk.NewAttribute("secret_ballot", strconv.FormatBool(proposal.SecretBallot)),
		),
	)

	return &types.MsgSubmitProposalResponse{ProposalId: proposalID}, nil
}

func (k msgServer) VoteProposal(goCtx context.Context, msg *types.MsgVoteProposal) (*types.MsgVoteProposalResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	proposal, err := k.Proposals.Get(ctx, msg.ProposalId)
	if err != nil {
		return nil, errorsmod.Wrapf(sdkerrors.ErrNotFound, "proposal %d not found", msg.ProposalId)
	}

	if proposal.Status != types.ProposalStatus_PROPOSAL_STATUS_SUBMITTED {
		return nil, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest, "proposal %d is not open for voting (status: %s)", msg.ProposalId, proposal.Status)
	}

	// Check voting deadline
	if ctx.BlockTime().Unix() > proposal.VotingDeadline {
		return nil, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest, "voting period has ended for proposal %d", msg.ProposalId)
	}

	// A secret ballot takes only anonymous votes: an open vote on top of an
	// anonymous one would count the member twice.
	if proposal.SecretBallot {
		return nil, errorsmod.Wrapf(types.ErrBallotMode, "proposal %d is a secret ballot; vote with MsgAnonymousVoteProposal through x/shield", msg.ProposalId)
	}

	if err := k.refuseInvalidatedVote(ctx, proposal); err != nil {
		return nil, err
	}

	// Check voter is a member
	isMember, err := k.HasMember(ctx, proposal.CouncilName, msg.Voter)
	if err != nil {
		return nil, err
	}
	// The vote is recorded under the member it counts for: the voter, or the
	// seat a council's veto policy casts on a pure veto (veto_seat.go).
	voter := msg.Voter
	if !isMember {
		seat, err := k.vetoSeat(ctx, proposal.CouncilName, msg.Voter, proposal.Messages)
		if err != nil {
			return nil, err
		}
		if seat == "" {
			return nil, errorsmod.Wrapf(sdkerrors.ErrUnauthorized, "%s is not a member of %s", msg.Voter, proposal.CouncilName)
		}
		// One cast per seat on this path: the council's standard policy
		// (its majority) can still vote or change the vote, the veto policy
		// (a minority) cannot overwrite what the seat already said.
		has, err := k.Votes.Has(ctx, collections.Join(msg.ProposalId, seat))
		if err != nil {
			return nil, err
		}
		if has {
			return nil, errorsmod.Wrapf(sdkerrors.ErrUnauthorized,
				"seat %s already voted on proposal %d; only its standard policy can change the vote", seat, msg.ProposalId)
		}
		voter = seat
	}

	// Store vote (overwrites previous vote)
	vote := types.Vote{
		Voter:      voter,
		Option:     msg.Option,
		Metadata:   msg.Metadata,
		SubmitTime: ctx.BlockTime().Unix(),
	}
	if err := k.Votes.Set(ctx, collections.Join(msg.ProposalId, voter), vote); err != nil {
		return nil, err
	}
	if voterBytes, err := k.addressCodec.StringToBytes(voter); err == nil {
		k.notifySeason(ctx, "OnVoteCast", func(sk types.SeasonKeeper) error {
			return sk.OnVoteCast(ctx, voterBytes, msg.ProposalId)
		})
	}

	if err := k.acceptIfThresholdMet(ctx, proposal); err != nil {
		return nil, err
	}

	ctx.EventManager().EmitEvent(
		sdk.NewEvent(
			"vote_proposal",
			sdk.NewAttribute("proposal_id", fmt.Sprintf("%d", msg.ProposalId)),
			sdk.NewAttribute("voter", voter),
			sdk.NewAttribute("cast_by", msg.Voter),
			sdk.NewAttribute("option", msg.Option.String()),
		),
	)

	return &types.MsgVoteProposalResponse{}, nil
}

func (k msgServer) ExecuteProposal(goCtx context.Context, msg *types.MsgExecuteProposal) (*types.MsgExecuteProposalResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)

	proposal, err := k.Proposals.Get(ctx, msg.ProposalId)
	if err != nil {
		return nil, errorsmod.Wrapf(sdkerrors.ErrNotFound, "proposal %d not found", msg.ProposalId)
	}

	if proposal.Status != types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED {
		return nil, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest, "proposal %d is not accepted (status: %s)", msg.ProposalId, proposal.Status)
	}

	// Check min execution period
	if ctx.BlockTime().Unix() < proposal.ExecutionTime {
		return nil, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest,
			"min execution period has not elapsed (execution_time: %d, current: %d)",
			proposal.ExecutionTime, ctx.BlockTime().Unix())
	}

	// An accepted proposal is executable only within its execution window;
	// the EndBlocker then marks it EXPIRED.
	if ctx.BlockTime().Unix() > executionDeadline(proposal) {
		return nil, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest,
			"execution window of proposal %d closed at %d", msg.ProposalId, executionDeadline(proposal))
	}

	// A proposal that can never execute is closed with a terminal status
	// (VETOED or FAILED) that persists: the tx succeeds and carries the
	// outcome in its execute_proposal event. Returning an error would roll
	// the status back with the rest of the tx, and the proposal would read
	// ACCEPTED until its execution window expired (CMN-108). Every such
	// check runs before any inner message, so nothing executes first.
	terminate := func(status types.ProposalStatus, reason string) (*types.MsgExecuteProposalResponse, error) {
		if err := k.dequeueProposal(ctx, proposal); err != nil {
			return nil, err
		}
		proposal.Status = status
		proposal.FailedReason = reason
		if err := k.Proposals.Set(ctx, msg.ProposalId, proposal); err != nil {
			return nil, err
		}
		ctx.EventManager().EmitEvent(sdk.NewEvent(
			"execute_proposal",
			sdk.NewAttribute("proposal_id", fmt.Sprintf("%d", msg.ProposalId)),
			sdk.NewAttribute("executor", msg.Executor),
			sdk.NewAttribute("status", strings.TrimPrefix(status.String(), "PROPOSAL_STATUS_")),
			sdk.NewAttribute("reason", reason),
		))
		return &types.MsgExecuteProposalResponse{Status: status}, nil
	}

	// A proposal accepted before a veto (or other policy change) closes here.
	invalidated, err := k.proposalInvalidated(ctx, proposal)
	if err != nil {
		return nil, err
	}
	if invalidated {
		return terminate(types.ProposalStatus_PROPOSAL_STATUS_VETOED, "policy version changed (vetoed)")
	}

	// Check term expiration
	councilName := proposal.CouncilName
	extGroup, err := k.Groups.Get(ctx, councilName)
	if err == nil && isTermExpired(extGroup, ctx.BlockTime().Unix()) {
		// Allow MsgRenewGroup execution even when expired
		allowExecution := true
		for _, anyMsg := range proposal.Messages {
			var sdkMsg sdk.Msg
			if err := k.cdc.UnpackAny(anyMsg, &sdkMsg); err != nil {
				allowExecution = false
				break
			}
			if sdk.MsgTypeURL(sdkMsg) != "/sparkdream.commons.v1.MsgRenewGroup" {
				allowExecution = false
				break
			}
		}
		if !allowExecution {
			return nil, errorsmod.Wrapf(sdkerrors.ErrUnauthorized,
				"TERM EXPIRED: Group %s expired on %d. Cannot execute pending proposal %d.",
				councilName, extGroup.CurrentTermExpiration, msg.ProposalId)
		}
	}

	// Re-check the policy's allowlist: permissions narrowed or deleted since
	// the proposal was submitted must stop it, or an emergency de-scoping
	// leaves every accepted proposal able to run the removed messages.
	if len(proposal.Messages) > 0 {
		if err := k.checkProposalPermissions(ctx, proposal); err != nil {
			return terminate(types.ProposalStatus_PROPOSAL_STATUS_FAILED, err.Error())
		}
	}

	// Execute messages as the policy address via msg router
	if len(proposal.Messages) > 0 && k.late.router == nil {
		return nil, errorsmod.Wrap(sdkerrors.ErrLogic, "msg router not wired into commons keeper")
	}

	// Pre-flight every message: unpack, signer and handler. These fail the
	// same way on every attempt, so they end the proposal.
	sdkMsgs := make([]sdk.Msg, len(proposal.Messages))
	handlers := make([]baseapp.MsgServiceHandler, len(proposal.Messages))
	for i, anyMsg := range proposal.Messages {
		var sdkMsg sdk.Msg
		if err := k.cdc.UnpackAny(anyMsg, &sdkMsg); err != nil {
			return terminate(types.ProposalStatus_PROPOSAL_STATUS_FAILED, fmt.Sprintf("failed to unpack message %d: %v", i, err))
		}

		// SECURITY: Verify that the message's authority/signer matches the
		// proposal's policy address. This prevents privilege escalation where
		// a malicious proposer crafts messages with Authority set to a
		// higher-privilege address (e.g., x/gov).
		if err := k.validateMsgAuthority(sdkMsg, proposal.PolicyAddress); err != nil {
			return terminate(types.ProposalStatus_PROPOSAL_STATUS_FAILED, fmt.Sprintf("message %d authority mismatch: %v", i, err))
		}

		handler := k.late.router.Handler(sdkMsg)
		if handler == nil {
			return terminate(types.ProposalStatus_PROPOSAL_STATUS_FAILED, fmt.Sprintf("no handler for message %d: %s", i, sdk.MsgTypeURL(sdkMsg)))
		}
		sdkMsgs[i], handlers[i] = sdkMsg, handler
	}

	// Inner handlers can read which proposal dispatched them
	// (commontypes.ExecutingProposalID): x/rep attributes a project approval
	// to the members who voted on this proposal when it pays the review.
	execCtx := ctx.WithValue(commontypes.ContextKeyExecutingProposal, proposal.Id)
	for i, sdkMsg := range sdkMsgs {
		// baseapp's MsgServiceRouter wraps the context with a fresh
		// EventManager before calling the handler, so events emitted by the
		// inner message are isolated to res.GetEvents() and don't propagate
		// to the tx event stream automatically. Re-emit them on the parent
		// context here, otherwise downstream observers (e.g. e2e tests
		// scraping a tx for `grant_created` from a proposal-executed
		// MsgScheduleRecurringSpend) never see the event.
		//
		// A handler error reverts the whole tx and leaves the proposal
		// ACCEPTED: it may be transient (an unfunded treasury, a cooldown),
		// so the proposal can be executed again until its execution window
		// closes.
		res, err := handlers[i](execCtx, sdkMsg)
		if err != nil {
			return nil, errorsmod.Wrapf(err, "message %d execution failed", i)
		}
		if res != nil {
			ctx.EventManager().EmitEvents(res.GetEvents())
		}
	}

	if err := k.dequeueProposal(ctx, proposal); err != nil {
		return nil, err
	}
	proposal.Status = types.ProposalStatus_PROPOSAL_STATUS_EXECUTED
	if err := k.Proposals.Set(ctx, msg.ProposalId, proposal); err != nil {
		return nil, err
	}

	ctx.EventManager().EmitEvent(
		sdk.NewEvent(
			"execute_proposal",
			sdk.NewAttribute("proposal_id", fmt.Sprintf("%d", msg.ProposalId)),
			sdk.NewAttribute("executor", msg.Executor),
			sdk.NewAttribute("status", "EXECUTED"),
		),
	)

	return &types.MsgExecuteProposalResponse{Status: proposal.Status}, nil
}

// proposalInvalidated reports whether the proposal's policy version has
// changed since it was submitted (a veto, a config change, narrowed
// permissions, a renewal). The version only grows, so an invalidated
// proposal can never pass or run again: tallies end it VETOED, votes on it
// are refused, and execution closes it VETOED.
func (k Keeper) proposalInvalidated(ctx context.Context, proposal types.Proposal) (bool, error) {
	current, err := k.GetPolicyVersion(ctx, proposal.PolicyAddress)
	if err != nil {
		return false, err
	}
	return current != proposal.PolicyVersion, nil
}

// refuseInvalidatedVote refuses a vote on a proposal whose policy version
// has changed; the EndBlocker closes it VETOED at its voting deadline.
func (k Keeper) refuseInvalidatedVote(ctx context.Context, proposal types.Proposal) error {
	invalidated, err := k.proposalInvalidated(ctx, proposal)
	if err != nil {
		return err
	}
	if invalidated {
		return errorsmod.Wrapf(sdkerrors.ErrInvalidRequest,
			"proposal %d was invalidated by a policy change (vetoed); it closes VETOED at its voting deadline", proposal.Id)
	}
	return nil
}

// acceptIfThresholdMet accepts a proposal early once its threshold is met
// (after a vote, open or anonymous).
func (k Keeper) acceptIfThresholdMet(ctx sdk.Context, proposal types.Proposal) error {
	eval, err := k.checkThreshold(ctx, proposal)
	if err != nil || !eval.met {
		return err
	}
	if err := k.dequeueProposal(ctx, proposal); err != nil {
		return err
	}
	proposal.Status = types.ProposalStatus_PROPOSAL_STATUS_ACCEPTED
	proposal.Result = k.proposalResult(ctx, eval)
	// For early acceptance, set execution_time to now + min_execution_period
	// instead of waiting for the full voting period to elapse.
	proposal.ExecutionTime = ctx.BlockTime().Unix() + eval.policy.MinExecutionPeriod
	if err := k.Proposals.Set(ctx, proposal.Id, proposal); err != nil {
		return err
	}
	k.dropProposalVoterTree(ctx, proposal.Id)
	return k.enqueueProposal(ctx, proposal)
}

// setupBallot decides whether a new proposal to g is a secret ballot and,
// if so, snapshots its voters onto it and stores the tree under its ID.
func (k Keeper) setupBallot(ctx context.Context, g types.Group, proposal *types.Proposal, requested bool) error {
	secret, err := resolveSecretBallot(g, requested)
	if err != nil || !secret {
		return err
	}
	tree, err := k.startSecretBallot(ctx, proposal)
	if err != nil {
		return err
	}
	return k.ProposalVoterTrees.Set(ctx, proposal.Id, tree)
}

// checkProposalPermissions reports whether every message in proposal is on
// its policy's current allowlist.
func (k Keeper) checkProposalPermissions(ctx context.Context, proposal types.Proposal) error {
	perms, err := k.PolicyPermissions.Get(ctx, proposal.PolicyAddress)
	if err != nil {
		return errorsmod.Wrapf(sdkerrors.ErrUnauthorized, "no permissions found for %s", proposal.PolicyAddress)
	}
	for i, anyMsg := range proposal.Messages {
		var sdkMsg sdk.Msg
		if err := k.cdc.UnpackAny(anyMsg, &sdkMsg); err != nil {
			return err
		}
		typeURL := sdk.MsgTypeURL(sdkMsg)
		if types.ForbiddenMessages[typeURL] {
			return errorsmod.Wrapf(sdkerrors.ErrUnauthorized, "message %d: %s is globally forbidden for group policies", i, typeURL)
		}
		if !slices.Contains(perms.AllowedMessages, typeURL) {
			return errorsmod.Wrapf(sdkerrors.ErrUnauthorized, "message %d: %s is no longer allowed for policy %s", i, typeURL, proposal.PolicyAddress)
		}
	}
	return nil
}

// thresholdEval is one evaluation of a proposal against its decision
// policy: whether it passes, and the figures that decided it, which
// proposalResult freezes onto the proposal when voting closes.
type thresholdEval struct {
	met    bool
	policy types.DecisionPolicy
	// strictMajority: the proposal changes membership.
	strictMajority bool
	// tally holds the weight counted per option (recused votes left out).
	tally types.TallyResult
	// body is the weight of the members entitled to vote. It is loaded only
	// when the decision needs it; bodyWeight loads it otherwise.
	body       math.LegacyDec
	bodyLoaded bool
	bodyWeight func() (math.LegacyDec, error)
}

// checkThreshold checks if a proposal has met its decision policy
// threshold (eval.met) and returns the figures behind the answer.
// An open proposal counts its member votes; a secret ballot counts its
// anonymous tally at the snapshot's member weight, against the snapshot's
// body (spec §11). A proposal that changes membership additionally needs a
// strict majority of the body's total weight.
func (k Keeper) checkThreshold(ctx context.Context, proposal types.Proposal) (thresholdEval, error) {
	decPolicy, err := k.DecisionPolicies.Get(ctx, proposal.PolicyAddress)
	if err != nil {
		return thresholdEval{}, err
	}
	eval := thresholdEval{policy: decPolicy, strictMajority: proposalChangesMembership(proposal)}

	if proposal.SecretBallot {
		yes, cast, body, err := k.secretBallotWeights(ctx, proposal)
		if err != nil {
			return thresholdEval{}, err
		}
		// The secret branch of TallyProposal reads the same counts.
		if eval.tally, err = k.liveTally(ctx, proposal); err != nil {
			return thresholdEval{}, err
		}
		eval.body, eval.bodyLoaded = body, true
		if cast.IsZero() || body.IsZero() {
			return eval, nil
		}
		eval.met = thresholdMet(decPolicy, eval.strictMajority, yes, body)
		return eval, nil
	}

	// A council's decision about its Supervisory Board seat is its own
	// members': the golden-share seat sits it out (veto_seat.go).
	// Likewise, a project creator is recused from voting on a proposal that
	// approves their own project's budget/SPARK (MsgApproveProjectBudget).
	recused, err := k.boardSeatRecusal(ctx, proposal)
	if err != nil {
		return thresholdEval{}, err
	}
	// The member list is read once: here when the proposal carries an
	// approval (the recusal exempts a one-member body), and below for a
	// percentage policy or a membership change. A proposal without an
	// approval message does no recusal work at all.
	var allMembers []types.Member
	membersLoaded := false
	loadMembers := func() error {
		if membersLoaded {
			return nil
		}
		allMembers, err = k.GetCouncilMembers(ctx, proposal.CouncilName)
		if err != nil {
			return err
		}
		membersLoaded = true
		return nil
	}
	var creatorRecusals []string
	if hasProjectApproval(proposal.Messages) {
		if err := loadMembers(); err != nil {
			return thresholdEval{}, err
		}
		creatorRecusals, err = k.projectCreatorRecusals(ctx, proposal, allMembers)
		if err != nil {
			return thresholdEval{}, err
		}
	}
	isRecused := func(addr string) bool {
		if recused != "" && addr == recused {
			return true
		}
		return slices.Contains(creatorRecusals, addr)
	}
	// The summed weight of every current member entitled to vote.
	eval.bodyWeight = func() (math.LegacyDec, error) {
		if err := loadMembers(); err != nil {
			return math.LegacyDec{}, err
		}
		voting := allMembers
		if recused != "" || len(creatorRecusals) > 0 {
			voting = allMembers[:0:0]
			for _, m := range allMembers {
				if !isRecused(m.Address) {
					voting = append(voting, m)
				}
			}
		}
		return totalMemberWeight(voting), nil
	}

	// Tally regular (council member) votes
	yesWeight := math.LegacyZeroDec()
	noWeight := math.LegacyZeroDec()
	abstainWeight := math.LegacyZeroDec()
	vetoWeight := math.LegacyZeroDec()
	totalWeight := math.LegacyZeroDec()

	rng := collections.NewPrefixedPairRange[uint64, string](proposal.Id)
	err = k.Votes.Walk(ctx, rng, func(_ collections.Pair[uint64, string], vote types.Vote) (bool, error) {
		if isRecused(vote.Voter) {
			return false, nil
		}
		// Get member weight
		member, err := k.GetMember(ctx, proposal.CouncilName, vote.Voter)
		if err != nil {
			return false, nil // Member may have been removed since voting
		}

		weight, err := math.LegacyNewDecFromStr(member.Weight)
		if err != nil {
			return false, nil
		}

		totalWeight = totalWeight.Add(weight)
		switch vote.Option {
		case types.VoteOption_VOTE_OPTION_YES:
			yesWeight = yesWeight.Add(weight)
		case types.VoteOption_VOTE_OPTION_NO:
			noWeight = noWeight.Add(weight)
		case types.VoteOption_VOTE_OPTION_ABSTAIN:
			abstainWeight = abstainWeight.Add(weight)
		case types.VoteOption_VOTE_OPTION_NO_WITH_VETO:
			vetoWeight = vetoWeight.Add(weight)
		}
		return false, nil
	})
	if err != nil {
		return thresholdEval{}, err
	}
	eval.tally = types.TallyResult{
		YesWeight:        yesWeight.String(),
		NoWeight:         noWeight.String(),
		AbstainWeight:    abstainWeight.String(),
		NoWithVetoWeight: vetoWeight.String(),
	}

	if totalWeight.IsZero() {
		return eval, nil
	}

	// groupWeight is the summed weight of every current member. Needed for a
	// percentage policy, and for the strict-majority rule on membership
	// changes under either policy type.
	groupWeight := math.LegacyZeroDec()
	if decPolicy.PolicyType == "percentage" || eval.strictMajority {
		groupWeight, err = eval.bodyWeight()
		if err != nil {
			return thresholdEval{}, err
		}
		eval.body, eval.bodyLoaded = groupWeight, true
		if groupWeight.IsZero() {
			return eval, nil
		}
	}
	eval.met = thresholdMet(decPolicy, eval.strictMajority, yesWeight, groupWeight)
	return eval, nil
}

// proposalResult freezes an evaluation as the proposal's result
// (ProposalResult). The body weight is loaded here when the decision did not
// need it (an absolute threshold, or nobody voted); a failure to load it
// leaves the field empty and never fails the transition.
func (k Keeper) proposalResult(ctx context.Context, eval thresholdEval) *types.ProposalResult {
	result := &types.ProposalResult{
		Tally:          eval.tally,
		PolicyType:     eval.policy.PolicyType,
		Threshold:      eval.policy.Threshold,
		StrictMajority: eval.strictMajority,
		DecidedAt:      sdk.UnwrapSDKContext(ctx).BlockTime().Unix(),
	}
	// A zero-value tally (no votes walked) still reads as zeros.
	if result.Tally.YesWeight == "" {
		zero := math.LegacyZeroDec().String()
		result.Tally = types.TallyResult{YesWeight: zero, NoWeight: zero, AbstainWeight: zero, NoWithVetoWeight: zero}
	}
	body, loaded := eval.body, eval.bodyLoaded
	if !loaded && eval.bodyWeight != nil {
		if w, err := eval.bodyWeight(); err == nil {
			body, loaded = w, true
		} else {
			sdk.UnwrapSDKContext(ctx).Logger().Error("proposalResult: body weight not loaded", "err", err)
		}
	}
	if loaded && !body.IsNil() {
		result.BodyWeight = body.String()
	}
	return result
}

// thresholdMet applies a decision policy to a yes weight. groupWeight is
// the whole body's weight; it is read only by a percentage policy and by the
// strict-majority rule on membership changes.
func thresholdMet(decPolicy types.DecisionPolicy, changesMembership bool, yesWeight, groupWeight math.LegacyDec) bool {
	threshold, err := math.LegacyNewDecFromStr(decPolicy.Threshold)
	if err != nil {
		return false
	}

	// Membership changes (who sits on a body, or on a body this one
	// elects) need a strict majority of the whole body's weight. Under the
	// committees' 0.5 policy a single member of a two-member committee
	// could otherwise pass them alone: replace their peer with a second key
	// of their own, or pack the council the committee elects.
	if changesMembership && !yesWeight.MulInt64(2).GT(groupWeight) {
		return false
	}

	if decPolicy.PolicyType == "percentage" {
		// Percentage: yesWeight / totalGroupWeight >= threshold
		if groupWeight.IsZero() {
			return false
		}
		return yesWeight.Quo(groupWeight).GTE(threshold)
	}

	// Threshold: yesWeight >= threshold
	thresholdInt, err := strconv.ParseUint(decPolicy.Threshold, 10, 64)
	if err != nil {
		return false
	}
	return yesWeight.GTE(math.LegacyNewDec(commontypes.Saturate[int64](thresholdInt)))
}

// membershipMsgTypeURLs are the messages that change who sits on a body.
// x/rep's MsgForceMigration is one: a COUNCIL-path migration re-keys the
// member's whole identity, every commons seat included, so one member of a
// two-member HR committee could otherwise move a peer's (or any council
// member's) seats to a key of their own (CMN-102).
var membershipMsgTypeURLs = map[string]bool{
	"/sparkdream.commons.v1.MsgUpdateGroupMembers": true,
	"/sparkdream.commons.v1.MsgRenewGroup":         true,
	"/sparkdream.rep.v1.MsgForceMigration":         true,
}

// proposalChangesMembership reports whether the proposal carries a
// membership-changing message. It reads the Any type URLs only (no unpack),
// so it stays cheap inside MsgVoteProposal.
func proposalChangesMembership(proposal types.Proposal) bool {
	for _, anyMsg := range proposal.Messages {
		if anyMsg != nil && membershipMsgTypeURLs[anyMsg.TypeUrl] {
			return true
		}
	}
	return false
}

// validateMsgAuthority checks that every signer declared on a proposal message
// (via the proto `cosmos.msg.v1.signer` option) matches the proposal's policy
// address. This prevents privilege escalation where a malicious proposer crafts
// messages with the signer set to a higher-privilege address (e.g., x/gov).
//
// Uses the SDK signing context directly rather than reflection so the check
// works uniformly across every signer field name (authority, voter, proposer,
// creator, submitter, staker, juror, ...).
func (k Keeper) validateMsgAuthority(sdkMsg sdk.Msg, policyAddress string) error {
	signers, _, err := k.cdc.GetMsgV1Signers(sdkMsg)
	if err != nil {
		return fmt.Errorf("could not extract signers from %s: %w", sdk.MsgTypeURL(sdkMsg), err)
	}
	if len(signers) == 0 {
		return fmt.Errorf("message %s has no declared signer", sdk.MsgTypeURL(sdkMsg))
	}

	policyBytes, err := k.addressCodec.StringToBytes(policyAddress)
	if err != nil {
		return fmt.Errorf("invalid policy address %s: %w", policyAddress, err)
	}

	for i, s := range signers {
		if !bytes.Equal(s, policyBytes) {
			return fmt.Errorf("signer[%d] %s does not match policy address %s",
				i, sdk.AccAddress(s).String(), policyAddress)
		}
	}
	return nil
}
