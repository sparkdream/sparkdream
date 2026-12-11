package keeper

import (
	"context"
	"fmt"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// computeRequiredInvitationStake returns the effective minimum stake required
// for the next invitation by a member, applying InvitationCostMultiplier to
// MinInvitationStake based on how many credits the member has already spent
// this season:
//
//	required = floor( MinInvitationStake * CostMultiplier ^ invitations_used )
//
// where invitations_used = max_credits_for_trust_level - current_invitation_credits.
// This makes each successive invitation more expensive, deterring sybil farming
// while leaving the first invitation at the base floor.
func computeRequiredInvitationStake(params types.Params, member types.Member) math.Int {
	maxCredits := GetMaxInvitationCredits(params.TrustLevelConfig, member.TrustLevel)
	if maxCredits <= member.InvitationCredits {
		return params.MinInvitationStake
	}
	used := uint64(maxCredits - member.InvitationCredits)
	if used == 0 || params.InvitationCostMultiplier.LTE(math.LegacyOneDec()) {
		return params.MinInvitationStake
	}
	multiplier := params.InvitationCostMultiplier.Power(used)
	return multiplier.MulInt(params.MinInvitationStake).TruncateInt()
}

// CreateInvitation creates a new invitation from an inviter to an invitee.
// The inviter must stake DREAM tokens and have available invitation credits.
func (k Keeper) CreateInvitation(ctx context.Context, inviter, invitee sdk.AccAddress, stakedAmount math.Int, vouchedTags []string) (uint64, error) {
	// Validate amount
	if stakedAmount.IsNegative() || stakedAmount.IsZero() {
		return 0, types.ErrInvalidAmount
	}

	params, err := k.Params.Get(ctx)
	if err != nil {
		return 0, err
	}

	// Lazily reset invitation credits if we're in a new season
	// This is O(1) per inviter instead of O(n) per block
	if _, err := k.EnsureInvitationCreditsReset(ctx, inviter.String()); err != nil {
		return 0, err
	}

	// Get inviter member (re-fetch after potential credit reset)
	inviterMember, err := k.Member.Get(ctx, inviter.String())
	if err != nil {
		return 0, types.ErrMemberNotFound
	}

	// Only an ACTIVE member vouches for anyone (REP-E-14): a zeroed member
	// keeps its record, and credits returned by an old invitation must not
	// let it invite again once it is funded.
	if inviterMember.Status != types.MemberStatus_MEMBER_STATUS_ACTIVE {
		return 0, types.ErrMemberNotActive
	}

	// Vouched tags become reputation keys on the new member, so they are
	// bounded and must name registered tags (REP-E-16).
	if err := k.validateVouchedTags(ctx, vouchedTags); err != nil {
		return 0, err
	}

	// Check invitation credits
	if inviterMember.InvitationCredits == 0 {
		return 0, types.ErrNoInvitationCredits
	}

	// Enforce stake floor, escalated by InvitationCostMultiplier per credit used
	requiredStake := computeRequiredInvitationStake(params, inviterMember)
	if stakedAmount.LT(requiredStake) {
		return 0, fmt.Errorf("insufficient stake: %s, required: %s", stakedAmount, requiredStake)
	}

	// Check if invitee already exists or has pending invitation. A tombstone
	// (an address a member migrated away from, the inviter's own included)
	// can never be invited again.
	_, err = k.Member.Get(ctx, invitee.String())
	if err == nil || k.IsTombstoned(ctx, invitee.String()) {
		return 0, types.ErrMemberAlreadyExists
	}
	// Membership is a person: no module account, council policy, reserved
	// address or x/vault shared account can be invited.
	if err := k.IsPersonalAddress(ctx, invitee.String()); err != nil {
		return 0, errorsmod.Wrapf(types.ErrInvalidRequest, "invitee %v", err)
	}
	// An address a recovery or council migration is about to move an
	// identity into cannot be invited: a pending invitation would make the
	// target "not fresh" and void the migration (REP-R-02).
	if k.IsReservedMigrationTarget(ctx, invitee.String()) {
		return 0, errorsmod.Wrap(types.ErrMigrationTargetNotFresh, "invitee is the target of a pending migration")
	}

	// Check if there's already an invitation for this address (via secondary index)
	_, err = k.InvitationsByInvitee.Get(ctx, invitee.String())
	if err == nil {
		return 0, types.ErrInvitationAlreadyExists
	}

	// Apply decay and check balance
	if err := k.ApplyPendingDecay(ctx, &inviterMember); err != nil {
		return 0, err
	}

	if inviterMember.DreamBalance.LT(stakedAmount) {
		return 0, types.ErrInsufficientBalance
	}

	// Lock the staked DREAM
	if err := k.LockDREAM(ctx, inviter, stakedAmount); err != nil {
		return 0, err
	}

	// Reload inviter member to get updated balance/staked from LockDREAM
	inviterMember, err = k.Member.Get(ctx, inviter.String())
	if err != nil {
		return 0, types.ErrMemberNotFound
	}

	// Get current time
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	currentTime := sdkCtx.BlockTime().Unix()

	currentEpoch := epochAt(ctx, params)

	// The accountability / referral window is counted in epochs, which follow
	// block height (REP-E-16). The unix-time fields are display estimates at
	// a nominal 6 s per block; no check reads them for new invitations.
	accountabilityEndEpoch := currentEpoch + int64(params.InvitationAccountabilityEpochs)
	accountabilityEndTime := currentTime + (accountabilityEndEpoch-currentEpoch)*params.EpochBlocks*types.NominalBlockSeconds

	// Create invitation
	invitationID, err := k.InvitationSeq.Next(ctx)
	if err != nil {
		return 0, err
	}

	referralRate := params.ReferralRewardRate
	invitation := types.Invitation{
		Id:                invitationID,
		Inviter:           inviter.String(),
		InviteeAddress:    invitee.String(),
		StakedDream:       &stakedAmount,
		VouchedTags:       vouchedTags,
		AccountabilityEnd: accountabilityEndTime,
		ReferralRate:      &referralRate,
		ReferralEnd:       accountabilityEndTime,
		ReferralEarned:    new(math.Int),
		Status:            types.InvitationStatus_INVITATION_STATUS_PENDING,
		CreatedAt:         currentTime,
		AcceptedAt:        0,
		CreatedEpoch:      currentEpoch,
		// accountability_end_epoch is the last epoch inside the window.
		AccountabilityEndEpoch: accountabilityEndEpoch,
	}

	if err := k.Invitation.Set(ctx, invitationID, invitation); err != nil {
		return 0, err
	}
	if err := k.addPendingInvitation(ctx, invitation); err != nil {
		return 0, err
	}

	// Populate the invitee -> invitation ID secondary index
	if err := k.InvitationsByInvitee.Set(ctx, invitee.String(), invitationID); err != nil {
		return 0, err
	}

	// A new address needs an account to sign its acceptance.
	k.ensureInviteeAccount(ctx, invitee)

	// Decrement invitation credits
	inviterMember.InvitationCredits--
	if err := k.Member.Set(ctx, inviter.String(), inviterMember); err != nil {
		return 0, err
	}

	// Emit event
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"create_invitation",
			sdk.NewAttribute("invitation_id", fmt.Sprintf("%d", invitationID)),
			sdk.NewAttribute("inviter", inviter.String()),
			sdk.NewAttribute("invitee", invitee.String()),
			sdk.NewAttribute("staked_amount", stakedAmount.String()),
		),
	)

	return invitationID, nil
}

// AcceptInvitation processes an invitation acceptance and creates a new member.
// contentLicense is the license the invitee signed (MsgAcceptInvitation's
// accepted_content_license); it is stored on the member record as the
// durable copy of the agreement.
func (k Keeper) AcceptInvitation(ctx context.Context, invitationID uint64, invitee sdk.AccAddress, contentLicense string) error {
	return k.AcceptInvitationWithRecovery(ctx, invitationID, invitee, contentLicense, nil)
}

// AcceptInvitationWithRecovery is AcceptInvitation with the optional
// onboarding recovery commitment (MsgAcceptInvitation.recovery_commitment).
// It is the only commitment that becomes active without waiting out
// recovery_change_delay: there is nothing to steal yet.
func (k Keeper) AcceptInvitationWithRecovery(ctx context.Context, invitationID uint64, invitee sdk.AccAddress, contentLicense string, recoveryCommitment []byte) error {
	if contentLicense != commontypes.ChainContentLicense {
		return errorsmod.Wrapf(types.ErrContentLicenseNotAccepted, "got %q", contentLicense)
	}
	if len(recoveryCommitment) > 0 && !validCommitment(recoveryCommitment) {
		return errorsmod.Wrapf(types.ErrRecoveryCommitmentInvalid, "recovery_commitment must be %d bytes", types.RecoveryCommitmentSize)
	}
	// A tombstone is forever: an address that migrated away can never be
	// invited again (plan §7.2).
	if k.IsTombstoned(ctx, invitee.String()) {
		return types.ErrMemberTombstoned
	}
	// The gate at invitation time is re-run at acceptance: a vault or policy
	// created in between, or an executed proposal signing as the invitee,
	// must not turn a non-person into a member.
	if err := k.IsPersonalAddress(ctx, invitee.String()); err != nil {
		return errorsmod.Wrapf(types.ErrInvalidRequest, "invitee %v", err)
	}
	if k.IsReservedMigrationTarget(ctx, invitee.String()) {
		return errorsmod.Wrap(types.ErrMigrationTargetNotFresh, "invitee is the target of a pending migration")
	}

	// Get invitation
	invitation, err := k.Invitation.Get(ctx, invitationID)
	if err != nil {
		return types.ErrInvitationNotFound
	}

	// Validate invitation status
	if invitation.Status != types.InvitationStatus_INVITATION_STATUS_PENDING {
		return types.ErrInvitationNotPending
	}

	// Validate invitee address matches
	if invitation.InviteeAddress != invitee.String() {
		return types.ErrInviteeAddressMismatch
	}

	// Check if member already exists
	_, err = k.Member.Get(ctx, invitee.String())
	if err == nil {
		return types.ErrMemberAlreadyExists
	}

	// Get inviter member to build invitation chain. The invitation keeps the
	// address it was sent from; the inviter may have migrated since
	// (REP-E-07), so the record is found through the alias.
	inviterMember, err := k.Member.Get(ctx, k.Canonical(ctx, invitation.Inviter))
	if err != nil {
		return types.ErrMemberNotFound
	}

	// Get current time, epoch, and season
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	currentTime := sdkCtx.BlockTime().Unix()
	currentEpoch, err := k.GetCurrentEpoch(ctx)
	if err != nil {
		return err
	}
	currentSeason, err := k.GetCurrentSeason(ctx)
	if err != nil {
		return err
	}

	// Build invitation chain (max 5 ancestors)
	invitationChain := make([]string, 0, 5)
	invitationChain = append(invitationChain, invitation.Inviter)
	for i := 0; i < len(inviterMember.InvitationChain) && i < 4; i++ {
		invitationChain = append(invitationChain, inviterMember.InvitationChain[i])
	}

	// Create new member
	newMember := types.Member{
		Address:             invitee.String(),
		DreamBalance:        new(math.Int),
		StakedDream:         new(math.Int),
		LifetimeEarned:      new(math.Int),
		LifetimeBurned:      new(math.Int),
		ReputationScores:    make(map[string]string),
		LifetimeReputation:  make(map[string]string),
		TrustLevel:          types.TrustLevel_TRUST_LEVEL_NEW,
		TrustLevelUpdatedAt: currentTime,
		JoinedSeason:        commontypes.Saturate[uint32](currentSeason),
		JoinedAt:            currentTime,
		// Height-domain twin of JoinedAt: the decay grace window is
		// denominated in epochs (height / epoch_blocks), so it must be
		// measured against the join height, not the unix timestamp.
		JoinedAtHeight:    sdkCtx.BlockHeight(),
		InvitedBy:         invitation.Inviter,
		InvitationChain:   invitationChain,
		InvitationCredits: 0, // New members start with 0 credits
		Status:            types.MemberStatus_MEMBER_STATUS_ACTIVE,
		ZeroedAt:          0,
		ZeroedCount:       0,
		LastDecayEpoch:    currentEpoch,
		ContentLicense:    contentLicense,
	}

	// Initialize vouched tag reputations
	for _, tag := range invitation.VouchedTags {
		newMember.ReputationScores[tag] = "0"
		newMember.LifetimeReputation[tag] = "0"
	}

	// Save new member
	if err := k.Member.Set(ctx, invitee.String(), newMember); err != nil {
		return err
	}

	// Mark trust tree dirty — new member joined
	k.MarkMemberDirty(ctx, invitee.String())

	if len(recoveryCommitment) > 0 {
		if err := k.SetRecoveryCommitment(ctx, invitee.String(), recoveryCommitment, nil, true); err != nil {
			return err
		}
	}

	// Update invitation status
	if err := k.removePendingInvitation(ctx, invitation); err != nil {
		return err
	}
	invitation.Status = types.InvitationStatus_INVITATION_STATUS_ACCEPTED
	invitation.AcceptedAt = currentTime

	// The stake stays locked until the outcome is known (invitation_stake.go):
	// nothing is burned or released here. It is settled when the invitee
	// reaches PROVISIONAL, is zeroed, or the accountability window closes.
	stakedAmount := DerefInt(invitation.StakedDream)
	invitation.StakeHeld = stakedAmount.IsPositive()
	// An invitation created before accountability_end_epoch existed carries
	// 0 there. The held-stake index is ordered by that epoch, so the stake
	// would be settled as lapsed at the next epoch end, before the invitee
	// had any time to prove or fail. Such a record gets a full window from
	// the epoch it is accepted in.
	if invitation.AccountabilityEndEpoch <= 0 {
		params, pErr := k.Params.Get(ctx)
		if pErr != nil {
			return pErr
		}
		invitation.AccountabilityEndEpoch = currentEpoch + params.InvitationAccountabilityEpochs
	}
	if err := k.Invitation.Set(ctx, invitationID, invitation); err != nil {
		return err
	}
	if invitation.StakeHeld {
		if err := k.HeldInvitationStakes.Set(ctx, heldInvitationStakeKey(invitation)); err != nil {
			return err
		}
	}

	// Emit event. stake_burned stays for clients that read it: nothing burns
	// at acceptance any more.
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"accept_invitation",
			sdk.NewAttribute("invitation_id", fmt.Sprintf("%d", invitationID)),
			sdk.NewAttribute("inviter", invitation.Inviter),
			sdk.NewAttribute("new_member", invitee.String()),
			sdk.NewAttribute("stake_burned", "0"),
			sdk.NewAttribute("stake_held", stakedAmount.String()),
		),
	)

	// Notify downstream subscribers. Hook errors are non-tx-halting: log and
	// continue so a buggy implementation cannot brick member admission.
	if err := k.Hooks().AfterMemberAdmitted(ctx, invitee); err != nil {
		sdkCtx.Logger().Error("AfterMemberAdmitted hook failed",
			"member", invitee.String(),
			"invitation_id", invitationID,
			"error", err,
		)
	}
	k.notifySeason(ctx, "OnMemberCreated", func(sk types.SeasonKeeper) error {
		return sk.OnMemberCreated(ctx, invitee)
	})

	return nil
}

// ProcessInviterAccountability slashes an inviter if their invitee fails during accountability period.
// This is called when an invitee is zeroed.
//
// An invitation whose stake is still held (every invitation accepted since
// the stake began to be held, see invitation_stake.go) loses that stake in
// full. The rest of this function is the path for an invitation accepted
// before then, whose stake was returned at acceptance.
//
// For those, the penalty is the original invitation stake, capped at the inviter's
// UNLOCKED balance (REP-E-03): it used to burn up to the whole balance, locks
// included, which left the inviter's escrows (challenge stakes, bonds,
// bounties) without DREAM behind them. What the inviter has locked stays with
// the escrows it backs.
func (k Keeper) ProcessInviterAccountability(ctx context.Context, invitee sdk.AccAddress, reason string) error {
	// Get invitee member
	_, err := k.Member.Get(ctx, k.Canonical(ctx, invitee.String()))
	if err != nil {
		return types.ErrMemberNotFound
	}

	// Check if still in accountability period
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	currentTime := sdkCtx.BlockTime().Unix()

	// Find the invitation via secondary index. It is keyed by the address the
	// invitee joined with, which a migrated member no longer signs with.
	var invitationID uint64
	err = types.ErrInvitationNotFound
	for _, addr := range k.AllAddressesOf(ctx, invitee.String()) {
		if id, gErr := k.InvitationsByInvitee.Get(ctx, addr); gErr == nil {
			invitationID, err = id, nil
			break
		}
	}
	if err != nil {
		return types.ErrInvitationNotFound
	}
	inv, err := k.Invitation.Get(ctx, invitationID)
	if err != nil {
		return types.ErrInvitationNotFound
	}
	if inv.Status != types.InvitationStatus_INVITATION_STATUS_ACCEPTED {
		return types.ErrInvitationNotFound
	}
	invitation := &inv

	// A stake still held is the penalty itself: the whole of it is burned
	// out of its own lock, whatever else the inviter has locked or spent
	// (invitation_stake.go). If the accountability window already closed before
	// the epoch sweep settled the held stake, settle as lapsed (not failed) so
	// sweep lag cannot charge a 100% penalty past the window.
	if invitation.StakeHeld {
		if k.invitationWindowClosed(ctx, *invitation, invitation.AccountabilityEnd, currentTime) {
			return k.settleHeldInvitationStake(ctx, *invitation, invitationOutcomeLapsed, "accountability window closed before zeroing")
		}
		return k.settleHeldInvitationStake(ctx, *invitation, invitationOutcomeFailed, reason)
	}

	// A stake that was held and has been settled has had its outcome (released
	// when the invitee proved, partly burned when the window lapsed, or gone
	// with a zeroed inviter). The path below is only for an invitation
	// accepted before the stake began to be held; without this check a
	// proven invitee zeroed later, still inside the window, cost the inviter
	// the stake again out of liquid DREAM.
	if invitation.StakeSettlement != types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_UNSPECIFIED {
		return nil
	}

	// Check if still in accountability period
	if k.invitationWindowClosed(ctx, *invitation, invitation.AccountabilityEnd, currentTime) {
		return nil // Accountability period has ended, no penalty
	}

	// Get inviter. The invitation records the address the inviter held at
	// the time; the liability follows the member to its current address.
	inviterAddr, err := sdk.AccAddressFromBech32(k.Canonical(ctx, invitation.Inviter))
	if err != nil {
		return err
	}

	inviterMember, err := k.Member.Get(ctx, inviterAddr.String())
	if err != nil {
		return types.ErrMemberNotFound
	}

	// Calculate penalty (burn the staked amount that was returned)
	penaltyAmount := DerefInt(invitation.StakedDream)

	// Apply decay before slashing
	if err := k.ApplyPendingDecay(ctx, &inviterMember); err != nil {
		return err
	}

	// Slash the inviter out of the unlocked balance only.
	burned := penaltyAmount
	unlocked := inviterMember.DreamBalance.Sub(DerefInt(inviterMember.StakedDream))
	if burned.GT(unlocked) {
		burned = math.MaxInt(unlocked, math.ZeroInt())
	}
	if burned.IsPositive() {
		if err := k.BurnDREAM(ctx, inviterAddr, burned); err != nil {
			return err
		}
	}

	// Emit event
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"inviter_accountability",
			sdk.NewAttribute("inviter", inviterAddr.String()),
			sdk.NewAttribute("failed_invitee", invitee.String()),
			sdk.NewAttribute("penalty", penaltyAmount.String()),
			sdk.NewAttribute("burned", burned.String()),
			sdk.NewAttribute("reason", reason),
		),
	)

	return nil
}

// CalculateReferralReward calculates and pays referral rewards to an inviter.
// This is called when an invitee earns DREAM during the referral period.
func (k Keeper) CalculateReferralReward(ctx context.Context, invitee sdk.AccAddress, earnedAmount math.Int) error {
	// Get invitee member
	inviteeMember, err := k.Member.Get(ctx, invitee.String())
	if err != nil {
		return types.ErrMemberNotFound
	}

	if inviteeMember.InvitedBy == "" {
		return nil // Not an invited member
	}

	// Find the invitation via secondary index. It is keyed by the address
	// the invitee joined with; a migrated invitee earns under a new one
	// (REP-E-07), so the bounded recent-alias set is searched too.
	invitationID, err := k.InvitationsByInvitee.Get(ctx, invitee.String())
	if err != nil {
		found := false
		for _, alias := range k.RecentAddressesOf(ctx, invitee.String()) {
			if id, gErr := k.InvitationsByInvitee.Get(ctx, alias); gErr == nil {
				invitationID, found = id, true
				break
			}
		}
		if !found {
			return nil // No invitation found
		}
	}
	inv, err := k.Invitation.Get(ctx, invitationID)
	if err != nil {
		return nil // No invitation found
	}
	if inv.Status != types.InvitationStatus_INVITATION_STATUS_ACCEPTED {
		return nil // Invitation not accepted
	}
	invitation := &inv

	// Check if still in referral period
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	currentTime := sdkCtx.BlockTime().Unix()
	if k.invitationWindowClosed(ctx, *invitation, invitation.ReferralEnd, currentTime) {
		return nil // Referral period has ended
	}

	// Check if ReferralRate is set
	if invitation.ReferralRate == nil || invitation.ReferralRate.IsZero() {
		return nil // No referral rate configured
	}

	// Calculate referral reward (based on ReferralRewardRate param)
	referralReward := invitation.ReferralRate.MulInt(earnedAmount).TruncateInt()

	if referralReward.IsZero() {
		return nil
	}

	// Mint reward to inviter
	inviterAddr, err := sdk.AccAddressFromBech32(invitation.Inviter)
	if err != nil {
		return err
	}

	if err := k.MintDREAM(ctx, inviterAddr, referralReward); err != nil {
		return err
	}

	// Update invitation record
	if invitation.ReferralEarned != nil {
		newEarned := invitation.ReferralEarned.Add(referralReward)
		invitation.ReferralEarned = &newEarned
	} else {
		invitation.ReferralEarned = &referralReward
	}
	if err := k.Invitation.Set(ctx, invitation.Id, *invitation); err != nil {
		return err
	}

	// Emit event
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"referral_reward",
			sdk.NewAttribute("inviter", inviterAddr.String()),
			sdk.NewAttribute("invitee", invitee.String()),
			sdk.NewAttribute("reward", referralReward.String()),
			sdk.NewAttribute("from_earnings", earnedAmount.String()),
		),
	)

	return nil
}

// validateVouchedTags bounds an invitation's vouched tags: at most
// types.MaxVouchedTags, no duplicates, each a registered tag.
func (k Keeper) validateVouchedTags(ctx context.Context, tags []string) error {
	if len(tags) > types.MaxVouchedTags {
		return errorsmod.Wrapf(types.ErrTooManyVouchedTags, "%d vouched tags, at most %d", len(tags), types.MaxVouchedTags)
	}
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		if _, dup := seen[tag]; dup {
			return errorsmod.Wrapf(types.ErrInvalidTag, "vouched tag %q listed twice", tag)
		}
		seen[tag] = struct{}{}
		ok, err := k.TagExists(ctx, tag)
		if err != nil {
			return err
		}
		if !ok {
			return errorsmod.Wrapf(types.ErrTagNotFound, "vouched tag %q is not registered", tag)
		}
	}
	return nil
}

// invitationWindowClosed reports whether the invitation's accountability /
// referral window is over. It is counted in epochs (block height) through
// accountability_end_epoch; a record without one (written before the field
// existed) falls back to its unix-time end.
func (k Keeper) invitationWindowClosed(ctx context.Context, inv types.Invitation, timeEnd, now int64) bool {
	if inv.AccountabilityEndEpoch > 0 {
		epoch, err := k.GetCurrentEpoch(ctx)
		if err != nil {
			return true
		}
		return epoch > inv.AccountabilityEndEpoch
	}
	return now > timeEnd
}
