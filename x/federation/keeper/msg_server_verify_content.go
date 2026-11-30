package keeper

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"sparkdream/x/federation/types"
	reptypes "sparkdream/x/rep/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

func (k msgServer) VerifyContent(ctx context.Context, msg *types.MsgVerifyContent) (*types.MsgVerifyContentResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}

	if k.late.repKeeper == nil {
		return nil, errorsmod.Wrap(types.ErrVerifierNotFound, "rep keeper not wired")
	}

	// 1. Verify creator is an eligible bonded verifier
	//    (ROLE_TYPE_FEDERATION_VERIFIER) through rep's shared
	//    EligibleForRole: NORMAL and RECOVERY verify outright; UNBONDING
	//    verifies only while the staying bond (current - pending) still
	//    covers the role minimum, so a partial unbond keeps the verifier
	//    working and a full exit does not; DEMOTED cannot verify. Same gate
	//    forum sentinels and collect curators use.
	role, err := k.late.repKeeper.EligibleForRole(ctx, reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, msg.Creator)
	if err != nil {
		if errors.Is(err, reptypes.ErrBondedRoleNotFound) {
			return nil, errorsmod.Wrapf(types.ErrVerifierNotFound, "verifier %s not bonded", msg.Creator)
		}
		return nil, errorsmod.Wrapf(types.ErrVerifierNotActive, "verifier bond status is %s: %v", role.BondStatus, err)
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	blockTime := sdkCtx.BlockTime().Unix()

	// 2. Verify not in the shared overturn cooldown. Owned by x/rep on the
	//    role's RoleActivity record, so a lockout applies to the role rather
	//    than to this one surface.
	cooldownUntil := k.late.repKeeper.RoleOverturnCooldownUntil(ctx,
		reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, msg.Creator)
	if cooldownUntil > 0 && blockTime < cooldownUntil {
		return nil, errorsmod.Wrapf(types.ErrVerifierOverturnCooldown, "cooldown until %d", cooldownUntil)
	}

	// 3. Verify content exists and is PENDING_VERIFICATION (first-verifier-wins)
	content, err := k.Content.Get(ctx, msg.ContentId)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrContentNotFound, "content ID %d not found", msg.ContentId)
	}
	if content.Status != types.FederatedContentStatus_FEDERATED_CONTENT_STATUS_PENDING_VERIFICATION {
		return nil, errorsmod.Wrapf(types.ErrContentNotPendingVerification, "content status is %s", content.Status)
	}

	// 4. Verify creator is NOT the bridge operator who submitted this content
	//    Alias-aware (SameMember), so a migrated key does not turn the
	//    submitting operator into an independent verifier. One person
	//    running a bridge from an unrelated fresh address and verifying
	//    from their member address is NOT caught here (spec §14.6).
	if k.sameMember(ctx, content.SubmittedBy, msg.Creator) {
		return nil, errorsmod.Wrap(types.ErrSelfVerification, "verifier cannot verify content submitted by their own bridge operator address")
	}
	// 4b. Nor the operator's inviter or invitee. Such a verification earns
	//     neither side anything (a member and the account they invited could
	//     otherwise pay each other), and verification is first-verifier-wins:
	//     accepting it uncredited took the operator's epoch_verified credit
	//     for the item away for good. Refused, the item stays open for a
	//     verifier at arm's length.
	if !k.isExternalToSubmitter(ctx, msg.Creator, content.SubmittedBy) {
		return nil, errorsmod.Wrap(types.ErrVerifierNotIndependent, "verifier and the submitting operator are one invitation apart")
	}

	params, err := k.Params.Get(ctx)
	if err != nil {
		return nil, err
	}

	// 5. Verify within verification_window
	verificationDeadline := content.ReceivedAt + int64(params.VerificationWindow.Seconds())
	if blockTime > verificationDeadline {
		return nil, errorsmod.Wrapf(types.ErrVerificationWindowExpired, "window expired at %d", verificationDeadline)
	}

	// 6. Reserve slash budget against the verifier's bonded role. Failure
	//    propagates as ErrInsufficientVerifierBond.
	if err := k.late.repKeeper.ReserveBond(ctx, reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER,
		msg.Creator, params.VerifierSlashAmount); err != nil {
		return nil, errorsmod.Wrapf(types.ErrInsufficientVerifierBond, "reserve bond: %s", err)
	}

	// 7. Compare content_hash
	hashMatch := bytes.Equal(msg.ContentHash, content.ContentHash)

	// Create VerificationRecord — bond snapshot is the verifier's current_bond
	// at verify time (parsed from the math.Int-string on BondedRole).
	bondSnapshot, _ := math.NewIntFromString(role.CurrentBond)
	if bondSnapshot.IsNil() {
		bondSnapshot = math.ZeroInt()
	}
	record := types.VerificationRecord{
		ContentId:            msg.ContentId,
		Verifier:             msg.Creator,
		VerifierHash:         msg.ContentHash,
		VerifiedAt:           blockTime,
		ChallengeWindowEnds:  blockTime + int64(params.ChallengeWindow.Seconds()),
		CommittedAmount:      params.VerifierSlashAmount,
		VerifierBondSnapshot: bondSnapshot,
		EscrowedChallengeFee: math.ZeroInt(),
	}

	if hashMatch {
		// Match: content → VERIFIED. A peer under require_review lands
		// verified content HIDDEN instead: the verification stands (the
		// record, the commitment and the challenge window are the same),
		// and an Operations Committee restore (MsgModerateContent to
		// ACTIVE) publishes it as VERIFIED (restoreStatus).
		content.Status = types.FederatedContentStatus_FEDERATED_CONTENT_STATUS_VERIFIED
		awaitingReview := false
		if policy, perr := k.PeerPolicies.Get(ctx, content.PeerId); perr == nil && policy.RequireReview {
			content.Status = types.FederatedContentStatus_FEDERATED_CONTENT_STATUS_HIDDEN
			awaitingReview = true
		}
		record.Outcome = types.VerificationOutcome_VERIFICATION_OUTCOME_PENDING

		// Add to ChallengeWindowQueue
		if err := k.ChallengeWindow.Set(ctx, collections.Join(record.ChallengeWindowEnds, msg.ContentId)); err != nil {
			return nil, err
		}

		// Update operator's content_verified count and epoch_verified, the
		// weight of the operator's SPARK reward. Every verification that
		// reaches this point is independent (step 4b).
		bridgeKey := collections.Join(content.SubmittedBy, content.PeerId)
		bridge, err := k.BridgeBindings.Get(ctx, bridgeKey)
		if err == nil {
			bridge.ContentVerified++
			bridge.EpochVerified++
			if err := k.BridgeBindings.Set(ctx, bridgeKey, bridge); err != nil {
				return nil, err
			}
		}

		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(types.EventTypeContentVerified,
				sdk.NewAttribute(types.AttributeKeyContentID, fmt.Sprintf("%d", msg.ContentId)),
				sdk.NewAttribute(types.AttributeKeyVerifier, msg.Creator),
				sdk.NewAttribute(types.AttributeKeyPeerID, content.PeerId)),
		)
		if awaitingReview {
			emitContentAwaitingReview(ctx, msg.ContentId, content.PeerId)
		}
	} else {
		// Mismatch: content → DISPUTED, initiate two-phase resolution
		content.Status = types.FederatedContentStatus_FEDERATED_CONTENT_STATUS_DISPUTED
		record.Outcome = types.VerificationOutcome_VERIFICATION_OUTCOME_CHALLENGED

		// Add to ArbiterResolutionQueue for two-phase resolution
		arbiterDeadline := blockTime + int64(params.ArbiterResolutionWindow.Seconds())
		record.ArbiterResolutionDeadline = arbiterDeadline
		if err := k.ArbiterResolutionQueue.Set(ctx, collections.Join(arbiterDeadline, msg.ContentId)); err != nil {
			return nil, err
		}

		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(types.EventTypeContentDisputed,
				sdk.NewAttribute(types.AttributeKeyContentID, fmt.Sprintf("%d", msg.ContentId)),
				sdk.NewAttribute(types.AttributeKeyVerifier, msg.Creator),
				sdk.NewAttribute(types.AttributeKeyPeerID, content.PeerId)),
		)
	}

	// Report the verification to x/rep: it owns the per-kind counters the
	// reward distribution reads, and last_active_epoch on the bonded role.
	//
	// Anti-collusion eligibility filter for MinEpochVerifications: credited
	// verifications are capped per (peer_id, creator_identity) source per
	// epoch (params.MaxVerificationsPerSourcePerEpoch), forcing verifiers to
	// verify distinct remote authors/peers. (The verifier's 1-hop invitation
	// neighborhood was refused at step 4b.)
	//
	// A record with no creator_identity has no author to cap, so each one is
	// its own source: keyed on the empty identity, all unattributed content
	// of a peer was one source and only the first verification an epoch
	// counted, whatever the verifier did.
	//
	// The per-source key uses content.CreatorIdentity, which the submitting
	// operator supplies: on an ActivityPub peer it is bound to the peer's
	// hosts, but nothing on chain ties it to the real remote author, so a
	// verifier colluding with an operator who varies it is not held by the
	// cap (the 1-hop filter and the operator's own gates still apply).
	// The counters are per epoch, pruned by the EndBlocker once the epoch
	// closes, and not part of genesis: an export and restart inside an epoch
	// starts that epoch's counts again.
	countedForReward := true
	if params.MaxVerificationsPerSourcePerEpoch > 0 {
		epoch := k.currentVerifierRewardEpoch(ctx, params)
		sourceKey := verificationSourceKey(content)
		addrs := k.recentMemberAddresses(ctx, msg.Creator)
		var totalCount, canonCount uint32
		for i, a := range addrs {
			c, gErr := k.VerifierEpochSourceCount.Get(ctx, collections.Join3(epoch, a, sourceKey))
			if gErr != nil && !errors.Is(gErr, collections.ErrNotFound) {
				return nil, gErr
			}
			totalCount += c
			if i == 0 {
				canonCount = c
			}
		}
		if totalCount >= params.MaxVerificationsPerSourcePerEpoch {
			countedForReward = false
		} else if len(addrs) > 0 {
			if err := k.VerifierEpochSourceCount.Set(ctx, collections.Join3(epoch, addrs[0], sourceKey), canonCount+1); err != nil {
				return nil, err
			}
		}
	}
	if countedForReward {
		if err := k.late.repKeeper.RecordRoleAction(ctx,
			reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, msg.Creator,
			reptypes.ActionKindFederationVerify); err != nil {
			return nil, err
		}
	}
	if err := k.late.repKeeper.RecordActivity(ctx, reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, msg.Creator); err != nil {
		return nil, err
	}

	// Save all state
	if err := k.Content.Set(ctx, msg.ContentId, content); err != nil {
		return nil, err
	}
	if err := k.VerificationRecords.Set(ctx, msg.ContentId, record); err != nil {
		return nil, err
	}

	return &types.MsgVerifyContentResponse{}, nil
}

// verificationSourceKey is the source a verification is counted against for
// max_verifications_per_source_per_epoch: the remote author on the peer, or
// the record itself when it names no author. An identity cannot contain the
// 0x00 separator twice, so the two forms never collide.
func verificationSourceKey(content types.FederatedContent) string {
	if content.CreatorIdentity == "" {
		return fmt.Sprintf("%s\x00\x00%d", content.PeerId, content.Id)
	}
	return content.PeerId + "\x00" + content.CreatorIdentity
}

type externalStakerChecker interface {
	IsStakerExternal(ctx context.Context, stakerAddr string, affiliated ...string) bool
}

type verifierEpochProvider interface {
	CurrentVerifierRewardEpoch(ctx context.Context) uint64
}

// currentVerifierRewardEpoch returns x/rep's verifier reward epoch number so
// per-source verification caps align with the exact epoch window x/rep resets
// and pays verifiers on. Falls back to OperatorRewardEpochBlocks only when a
// standalone test mock does not implement CurrentVerifierRewardEpoch.
func (k Keeper) currentVerifierRewardEpoch(ctx context.Context, params types.Params) uint64 {
	if k.late != nil && k.late.repKeeper != nil {
		if vp, ok := k.late.repKeeper.(verifierEpochProvider); ok {
			return vp.CurrentVerifierRewardEpoch(ctx)
		}
	}
	epochBlocks := params.OperatorRewardEpochBlocks
	if epochBlocks == 0 {
		epochBlocks = 1
	}
	h := sdk.UnwrapSDKContext(ctx).BlockHeight()
	if h <= 0 {
		return 0
	}
	return uint64(h) / epochBlocks
}

// isExternalToSubmitter reports whether verifier is outside submitter's 1-hop
// invitation neighborhood (neither invited the other, and not the same member).
func (k Keeper) isExternalToSubmitter(ctx context.Context, verifier, submitter string) bool {
	if submitter == "" {
		return true
	}
	if k.sameMember(ctx, verifier, submitter) {
		return false
	}
	if ext, ok := k.late.repKeeper.(externalStakerChecker); ok {
		return ext.IsStakerExternal(ctx, verifier, submitter)
	}
	if rm, ok := k.repMembers(); ok {
		if vAddr, err := sdk.AccAddressFromBech32(verifier); err == nil {
			if vm, vErr := rm.GetMember(ctx, vAddr); vErr == nil && vm.InvitedBy != "" && rm.SameMember(ctx, vm.InvitedBy, submitter) {
				return false
			}
		}
		if sAddr, err := sdk.AccAddressFromBech32(submitter); err == nil {
			if sm, sErr := rm.GetMember(ctx, sAddr); sErr == nil && sm.InvitedBy != "" && rm.SameMember(ctx, sm.InvitedBy, verifier) {
				return false
			}
		}
	}
	return true
}
