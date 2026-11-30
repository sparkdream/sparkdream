package keeper

import (
	"context"
	"fmt"

	"cosmossdk.io/collections"

	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// UnbondRole initiates withdrawal of a portion of the caller's bond for the
// given role_type. If the role's BondedRoleConfig.UnbondCooldown is positive,
// the DREAM stays locked and slashable, the BondedRole.PendingUnbondAmount and
// UnbondCompletionTime are set, and bond_status flips to UNBONDING — the
// owning module's action gates must refuse on this status to contain new
// liability while the bond drains. The EndBlocker matures pending unbonds via
// MatureUnbonds: at that point the DREAM is unlocked, pending fields cleared,
// status flipped to DEMOTED, and demotion_cooldown starts gating re-bonding.
//
// When UnbondCooldown is zero, the behavior is the legacy immediate withdrawal:
// DREAM is unlocked immediately and status is recomputed from the new bond.
//
// Unbonds are INCREMENTAL: calling UnbondRole again on a role that is already
// UNBONDING accumulates into pending_unbond_amount and resets the single
// completion clock to now + cooldown, so a sentinel can correct or grow a
// withdrawal without first waiting out the cooldown. The invariant
// current_bond - total_committed_bond - pending_unbond_amount >= amount is
// enforced on every increment, so committed (reserved) bond stays fully
// collateralized and the pending total can never exceed the staying bond.
// Resetting the clock only ever lengthens the lock, never shortens it.
//
// The one exception to incremental unbonds: while an unbond is in flight on a
// bond the role's idle-bond limits are releasing (current_bond above max_bond,
// or the holder idle past inactivity_unbond_epochs), a further MsgUnbondRole
// is refused (ErrRoleReleaseInFlight) until it matures, because the clock
// reset would otherwise keep the released DREAM locked, and out of decay,
// indefinitely.
func (k msgServer) UnbondRole(ctx context.Context, msg *types.MsgUnbondRole) (*types.MsgUnbondRoleResponse, error) {
	if err := validateRoleType(msg.RoleType); err != nil {
		return nil, err
	}

	creatorAddr, err := sdk.AccAddressFromBech32(msg.Creator)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}

	amount, ok := math.NewIntFromString(msg.Amount)
	if !ok || amount.IsNegative() || amount.IsZero() {
		return nil, errorsmod.Wrap(types.ErrInvalidAmount, "invalid unbond amount")
	}

	key := bondedRoleKey(msg.RoleType, msg.Creator)
	br, err := k.BondedRoles.Get(ctx, key)
	if err != nil {
		return nil, errorsmod.Wrapf(types.ErrBondedRoleNotFound,
			"%s:%s", msg.RoleType.String(), msg.Creator)
	}

	currentBond, err := parseIntOrZero(br.CurrentBond)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid current_bond in bonded role record")
	}
	if amount.GT(currentBond) {
		return nil, errorsmod.Wrapf(types.ErrInsufficientBond,
			"cannot unbond %s, only %s bonded", amount.String(), currentBond.String())
	}

	committed, err := parseIntOrZero(br.TotalCommittedBond)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid total_committed_bond in bonded role record")
	}
	// Any amount already queued to unbond is subtracted too: an incremental
	// unbond can only draw on the staying, uncommitted bond.
	existingPending, err := parseIntOrZero(br.PendingUnbondAmount)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid pending_unbond_amount in bonded role record")
	}
	available := currentBond.Sub(committed).Sub(existingPending)
	if amount.GT(available) {
		return nil, errorsmod.Wrapf(types.ErrInsufficientBond,
			"only %s available to unbond (%s committed for pending actions, %s already unbonding)",
			available.String(), committed.String(), existingPending.String())
	}

	// An incremental unbond restarts the one maturity clock for the whole
	// pending amount. On a bond the role's limits are releasing (above
	// max_bond, or idle past the role's window) that would let the holder hold
	// the release open for good with a small unbond per cooldown, so the
	// increment is refused until the unbond in flight matures. The first
	// unbond (nothing pending) is always accepted.
	if existingPending.IsPositive() {
		if cfg, cfgErr := k.GetBondedRoleConfig(ctx, msg.RoleType); cfgErr == nil {
			maxBond, mErr := types.ParseMaxRoleBond(cfg.MaxBond)
			if mErr != nil {
				return nil, errorsmod.Wrap(mErr, "invalid max_bond in bonded role config")
			}
			if idleReleased(cfg, br) || (maxBond.IsPositive() && currentBond.GT(maxBond)) {
				return nil, errorsmod.Wrapf(types.ErrRoleReleaseInFlight,
					"%s pending until %d", existingPending, br.UnbondCompletionTime)
			}
		}
	}

	if err := k.unbondFromRole(ctx, key, br, creatorAddr, amount, currentBond, committed, existingPending, false); err != nil {
		return nil, err
	}
	return &types.MsgUnbondRoleResponse{}, nil
}

// unbondFromRole withdraws amount from a role's bond: queued behind the
// role's unbond cooldown (or behind an unbond already in flight), or unlocked
// at once when the role has no cooldown. The caller has checked that amount
// fits in the staying, uncommitted bond. Shared by MsgUnbondRole and the
// idle-bond sweep (role_idle_sweep.go), so both release bond the same way.
//
// forced marks a release the sweep makes, which differs in two ways:
//   - It joins an unbond already in flight on that unbond's clock instead of
//     restarting it. Otherwise anything that hands the sweep a little more to
//     release (a top-up, a freed reservation, a cancelled crumb) would push
//     back the maturity of everything already pending, every epoch.
//   - On a role with no unbond cooldown it may leave a holder DEMOTED with
//     bond still committed. The holder's own unbond refuses that; the sweep
//     must not, or it fails for that holder every epoch. The committed bond
//     stays locked either way, as it does when a queued release matures.
func (k Keeper) unbondFromRole(
	ctx context.Context,
	key collections.Pair[int32, string],
	br types.BondedRole,
	holder sdk.AccAddress,
	amount, currentBond, committed, existingPending math.Int,
	forced bool,
) error {
	roleType := types.RoleType(key.K1())
	holderStr := key.K2()

	// Load config to determine cooldown + thresholds. Graceful no-config
	// fallback preserves the legacy immediate-withdrawal behavior so test
	// harnesses without a config seed still pass.
	cfg, cfgErr := k.GetBondedRoleConfig(ctx, roleType)

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().Unix()

	// Queued path: a cooldown is configured, OR an unbond is already in flight
	// (incremental top-down withdrawal). The unbond is queued — DREAM stays
	// locked. Incremental unbonds ACCUMULATE into pending_unbond_amount so a
	// sentinel can correct or grow a withdrawal without waiting out the cooldown
	// first; the whole pending then matures on one clock reset to now + cooldown
	// (conservative — the staying bond is locked at least the full cooldown,
	// never less, so the liability tail can only lengthen).
	isUnbonding := br.BondStatus == types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING
	if (cfgErr == nil && cfg.UnbondCooldown > 0) || isUnbonding {
		cooldown := int64(0)
		if cfgErr == nil {
			cooldown = cfg.UnbondCooldown
		}
		newPending := existingPending.Add(amount)
		br.PendingUnbondAmount = newPending.String()
		if !forced || !isUnbonding || br.UnbondCompletionTime == 0 {
			br.UnbondCompletionTime = now + cooldown
		}
		br.BondStatus = types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING

		if err := k.setBondedRoleAt(ctx, key, br); err != nil {
			return errorsmod.Wrap(err, "failed to store bonded role")
		}

		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(
				"bonded_role_unbond_initiated",
				sdk.NewAttribute("role_type", roleType.String()),
				sdk.NewAttribute("address", holderStr),
				sdk.NewAttribute("amount", amount.String()),
				sdk.NewAttribute("pending_unbond_amount", newPending.String()),
				sdk.NewAttribute("completion_time", fmt.Sprintf("%d", br.UnbondCompletionTime)),
				sdk.NewAttribute("bond_status", br.BondStatus.String()),
			),
		)
		return nil
	}

	// Path B: no cooldown — legacy immediate unlock.
	if err := k.UnlockDREAM(ctx, holder, amount); err != nil {
		return errorsmod.Wrap(err, "failed to unlock DREAM bond")
	}

	newBond := currentBond.Sub(amount)
	br.CurrentBond = newBond.String()

	prevStatus := br.BondStatus
	newStatus := k.computeBondStatus(ctx, roleType, newBond)

	if !forced && newStatus == types.BondedRoleStatus_BONDED_ROLE_STATUS_DEMOTED && committed.IsPositive() {
		return errorsmod.Wrap(types.ErrInvalidRequest, "cannot unbond below required threshold while bond is committed")
	}
	br.BondStatus = newStatus

	if cfgErr == nil &&
		br.BondStatus == types.BondedRoleStatus_BONDED_ROLE_STATUS_DEMOTED &&
		prevStatus != types.BondedRoleStatus_BONDED_ROLE_STATUS_DEMOTED {
		br.DemotionCooldownUntil = now + cfg.DemotionCooldown
	}

	if err := k.setBondedRoleAt(ctx, key, br); err != nil {
		return errorsmod.Wrap(err, "failed to store bonded role")
	}

	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"bonded_role_unbonded",
			sdk.NewAttribute("role_type", roleType.String()),
			sdk.NewAttribute("address", holderStr),
			sdk.NewAttribute("amount", amount.String()),
			sdk.NewAttribute("remaining_bond", br.CurrentBond),
			sdk.NewAttribute("bond_status", br.BondStatus.String()),
		),
	)

	return nil
}
