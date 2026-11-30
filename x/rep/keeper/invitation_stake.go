package keeper

import (
	"context"
	"errors"
	"fmt"

	"sparkdream/x/rep/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Invitation stake settlement (docs/x-rep-spec.md, "Invitation stake").
//
// The stake an inviter locks behind an invitation stays locked after the
// invitee accepts, and is settled on what the invitee does:
//
//   - PROVEN: the invitee leaves NEW (reaches PROVISIONAL). The whole stake
//     is released and the inviter gets one invitation credit back.
//   - FAILED: the invitee is zeroed inside the accountability window. The
//     whole stake is burned.
//   - LAPSED: the window closes with neither. invitation_stake_burn_rate of
//     the stake is burned and the rest is released.
//   - INVITER_ZEROED: the inviter is zeroed while the stake is held. Zeroing
//     burns the lock with the rest of the balance, so the record is closed
//     with nothing burned or released here (zeroing.go).
//
// The outcome is written to the invitation (stake_settlement). stake_held
// alone cannot tell "accepted before the rule" from "already settled", and
// only the first still owes the old liquid-balance penalty when the invitee
// is zeroed (ProcessInviterAccountability).
//
// It used to be settled at acceptance: 10% burned, 90% returned at once, and
// a later penalty collected only from the inviter's liquid DREAM. A good
// invitation and a bad one therefore cost the same up front, and since decay
// pushes members to keep their DREAM locked, the penalty usually found
// nothing to burn. Holding the stake makes a good invitation free and a bad
// one certain to cost.

type invitationOutcome int

const (
	invitationOutcomeProven invitationOutcome = iota
	invitationOutcomeFailed
	invitationOutcomeLapsed
	invitationOutcomeInviterZeroed
)

func (o invitationOutcome) String() string {
	switch o {
	case invitationOutcomeProven:
		return "proven"
	case invitationOutcomeFailed:
		return "failed"
	case invitationOutcomeInviterZeroed:
		return "inviter_zeroed"
	default:
		return "lapsed"
	}
}

// settlement is the value stored on the invitation for the outcome.
func (o invitationOutcome) settlement() types.InvitationStakeSettlement {
	switch o {
	case invitationOutcomeProven:
		return types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_PROVEN
	case invitationOutcomeFailed:
		return types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_FAILED
	case invitationOutcomeInviterZeroed:
		return types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_INVITER_ZEROED
	default:
		return types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_LAPSED
	}
}

// maxHeldStakeSettlementsPerEpoch bounds the window-close sweep; a backlog
// drains over the following epochs.
const maxHeldStakeSettlementsPerEpoch = 200

// maxHeldStakeSweepVisitsPerEpoch bounds how many due entries one sweep
// reads. It is larger than the settlement cap so that entries which fail to
// settle, and so stay at the head of the queue, cannot use up the whole cap
// and starve the ones behind them.
const maxHeldStakeSweepVisitsPerEpoch = 2 * maxHeldStakeSettlementsPerEpoch

func heldInvitationStakeKey(inv types.Invitation) collections.Pair[int64, uint64] {
	return collections.Join(inv.AccountabilityEndEpoch, inv.Id)
}

// acceptedInvitationOf finds the ACCEPTED invitation an invitee joined with.
// The index is keyed by the address the invitee joined with, which a
// migrated member no longer signs with.
func (k Keeper) acceptedInvitationOf(ctx context.Context, invitee string) (types.Invitation, bool) {
	for _, addr := range k.AllAddressesOf(ctx, invitee) {
		id, err := k.InvitationsByInvitee.Get(ctx, addr)
		if err != nil {
			continue
		}
		inv, err := k.Invitation.Get(ctx, id)
		if err != nil || inv.Status != types.InvitationStatus_INVITATION_STATUS_ACCEPTED {
			return types.Invitation{}, false
		}
		return inv, true
	}
	return types.Invitation{}, false
}

// settleInvitationStakeOfInvitee settles the stake behind the invitation an
// invitee joined with, if it is still held. It never returns an error and
// never leaves a partial settlement: it runs inside txs that belong to the
// invitee (the completion that promoted them), which a fault on the
// inviter's side must not fail.
func (k Keeper) settleInvitationStakeOfInvitee(ctx context.Context, invitee sdk.AccAddress, outcome invitationOutcome, reason string) {
	inv, ok := k.acceptedInvitationOf(ctx, invitee.String())
	if !ok || !inv.StakeHeld {
		return
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	cacheCtx, write := sdkCtx.CacheContext()
	if err := k.settleHeldInvitationStake(cacheCtx, inv, outcome, reason); err != nil {
		sdkCtx.Logger().Error("failed to settle invitation stake",
			"invitation_id", inv.Id, "outcome", outcome.String(), "error", err)
		return
	}
	write()
}

// settleHeldInvitationStake burns and releases a held stake according to the
// outcome, clears stake_held and, for a proven invitee, returns a credit to
// the inviter. Callers that are not a tx of the inviter's wrap it in a cache
// context.
func (k Keeper) settleHeldInvitationStake(ctx context.Context, inv types.Invitation, outcome invitationOutcome, reason string) error {
	if !inv.StakeHeld {
		// Nothing is held: an index entry that still names the invitation is
		// stale. Drop it, or the sweep would read it again every epoch.
		// (KeySet.Remove of an absent key is not an error.)
		return k.HeldInvitationStakes.Remove(ctx, heldInvitationStakeKey(inv))
	}
	stake := DerefInt(inv.StakedDream)
	burn, release := math.ZeroInt(), math.ZeroInt()
	switch outcome {
	case invitationOutcomeProven:
		release = stake
	case invitationOutcomeFailed:
		burn = stake
	case invitationOutcomeInviterZeroed:
		// The lock is burned with the inviter's balance by the zeroing that
		// called this; only the record is closed.
	default:
		params, err := k.Params.Get(ctx)
		if err != nil {
			return err
		}
		if !params.InvitationStakeBurnRate.IsNil() && params.InvitationStakeBurnRate.IsPositive() {
			burn = math.MinInt(params.InvitationStakeBurnRate.MulInt(stake).TruncateInt(), stake)
		}
		release = stake.Sub(burn)
	}

	inviterAddr, err := sdk.AccAddressFromBech32(inv.Inviter)
	if err != nil {
		return err
	}
	// The lock is gone only when the inviter was zeroed (zeroing burns every
	// lock with the balance) or left. The invitation is settled either way;
	// any other failure leaves it held for a retry.
	lockGone := func(err error) bool {
		return errors.Is(err, types.ErrInsufficientStake) || errors.Is(err, types.ErrMemberNotFound)
	}
	if burn.IsPositive() {
		if err := k.BurnLockedDREAM(ctx, inviterAddr, burn); err != nil {
			if !lockGone(err) {
				return err
			}
			burn, release = math.ZeroInt(), math.ZeroInt()
		}
	}
	if release.IsPositive() {
		if err := k.UnlockDREAM(ctx, inviterAddr, release); err != nil {
			if !lockGone(err) {
				return err
			}
			release = math.ZeroInt()
		}
	}

	if err := k.HeldInvitationStakes.Remove(ctx, heldInvitationStakeKey(inv)); err != nil {
		return err
	}
	inv.StakeHeld = false
	inv.StakeSettlement = outcome.settlement()
	if err := k.Invitation.Set(ctx, inv.Id, inv); err != nil {
		return err
	}

	// A proven invitee returns the credit the invitation used, so a member
	// who vouches well can keep inviting. It may take the balance above the
	// trust level's count; the season reset brings it back to that count.
	creditGranted := false
	if outcome == invitationOutcomeProven {
		canonical := k.Canonical(ctx, inv.Inviter)
		if inviter, err := k.Member.Get(ctx, canonical); err == nil &&
			inviter.Status == types.MemberStatus_MEMBER_STATUS_ACTIVE {
			inviter.InvitationCredits++
			if err := k.Member.Set(ctx, canonical, inviter); err != nil {
				return err
			}
			creditGranted = true
		}
	}

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(
		sdk.NewEvent(
			"invitation_stake_settled",
			sdk.NewAttribute("invitation_id", fmt.Sprintf("%d", inv.Id)),
			sdk.NewAttribute("inviter", inv.Inviter),
			sdk.NewAttribute("invitee", inv.InviteeAddress),
			sdk.NewAttribute("outcome", outcome.String()),
			sdk.NewAttribute("stake_burned", burn.String()),
			sdk.NewAttribute("stake_released", release.String()),
			sdk.NewAttribute("credit_granted", fmt.Sprintf("%t", creditGranted)),
			sdk.NewAttribute("reason", reason),
		),
	)
	return nil
}

// SweepHeldInvitationStakes settles, as LAPSED, the held stakes whose
// accountability window has closed. Runs once per epoch (at the epoch-end
// block), reads the due prefix of the index and settles at most
// maxHeldStakeSettlementsPerEpoch. Each settlement runs in its own cache
// context, so a failure leaves that invitation held for the next epoch.
//
// An entry whose invitation is gone or no longer held is removed. An entry
// that fails to settle stays for the next epoch; the sweep reads up to
// maxHeldStakeSweepVisitsPerEpoch due entries so that such entries at the
// head of the queue do not take the settlement cap from the ones behind.
func (k Keeper) SweepHeldInvitationStakes(ctx context.Context) error {
	isEnd, err := k.IsEpochEnd(ctx)
	if err != nil || !isEnd {
		return err
	}
	currentEpoch, err := k.GetCurrentEpoch(ctx)
	if err != nil {
		return err
	}

	var due []collections.Pair[int64, uint64]
	if err := k.HeldInvitationStakes.Walk(ctx, nil, func(key collections.Pair[int64, uint64]) (bool, error) {
		if key.K1() >= currentEpoch {
			return true, nil // ordered by window end: everything after is still open
		}
		due = append(due, key)
		return len(due) >= maxHeldStakeSweepVisitsPerEpoch, nil
	}); err != nil {
		return err
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	settled := 0
	for _, key := range due {
		if settled >= maxHeldStakeSettlementsPerEpoch {
			break
		}
		id := key.K2()
		inv, err := k.Invitation.Get(ctx, id)
		if err != nil {
			if !errors.Is(err, collections.ErrNotFound) {
				sdkCtx.Logger().Error("failed to read the invitation of a held stake", "invitation_id", id, "error", err)
				continue
			}
			// No invitation behind the entry: nothing can ever settle it.
			sdkCtx.Logger().Error("held invitation stake names a missing invitation; dropping the entry", "invitation_id", id)
			if rErr := k.HeldInvitationStakes.Remove(ctx, key); rErr != nil {
				sdkCtx.Logger().Error("failed to drop a stale held invitation stake entry", "invitation_id", id, "error", rErr)
			}
			continue
		}
		if inv.AccountabilityEndEpoch != key.K1() {
			// The entry is filed under a window end the invitation no longer
			// has; the invitation's own key, if it is still held, is settled
			// when that one comes due.
			sdkCtx.Logger().Error("held invitation stake entry does not match its invitation; dropping the entry",
				"invitation_id", id, "entry_epoch", key.K1(), "invitation_epoch", inv.AccountabilityEndEpoch)
			if rErr := k.HeldInvitationStakes.Remove(ctx, key); rErr != nil {
				sdkCtx.Logger().Error("failed to drop a stale held invitation stake entry", "invitation_id", id, "error", rErr)
			}
			continue
		}
		cacheCtx, write := sdkCtx.CacheContext()
		if err := k.settleHeldInvitationStake(cacheCtx, inv, invitationOutcomeLapsed, "accountability_window_closed"); err != nil {
			sdkCtx.Logger().Error("failed to settle lapsed invitation stake", "invitation_id", id, "error", err)
			continue
		}
		write()
		settled++
	}
	return nil
}

// settleHeldInvitationStakesForZeroing closes every held invitation stake of
// a member who is being zeroed (addrs = every address of the member). Zeroing
// burns the whole balance, the lock behind these stakes included; left
// marked as held, a later settlement would unlock or burn against whatever
// the member locked afterwards (possible once an overturned zeroing restores
// the balance), taking DREAM that backs another record.
//
// There is no by-inviter index, so this reads the whole held-stake index: one
// entry per invitation accepted and not yet settled, which is at most the
// members who joined within the last invitation_accountability_epochs. The
// same order of work as the PENDING walk beside it, in a path that runs only
// when a member is zeroed.
func (k Keeper) settleHeldInvitationStakesForZeroing(ctx context.Context, addrs []string) error {
	var held []types.Invitation
	if err := k.HeldInvitationStakes.Walk(ctx, nil, func(key collections.Pair[int64, uint64]) (bool, error) {
		inv, err := k.Invitation.Get(ctx, key.K2())
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				return false, nil
			}
			return true, err
		}
		if inv.StakeHeld && AddressesMatch(addrs, inv.Inviter) {
			held = append(held, inv)
		}
		return false, nil
	}); err != nil {
		return err
	}
	for _, inv := range held {
		if err := k.settleHeldInvitationStake(ctx, inv, invitationOutcomeInviterZeroed, "inviter zeroed"); err != nil {
			return err
		}
	}
	return nil
}
