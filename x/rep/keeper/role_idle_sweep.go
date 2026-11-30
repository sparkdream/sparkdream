package keeper

import (
	"context"
	"errors"
	"sort"

	"sparkdream/x/rep/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Idle-bond limits (docs/x-rep-spec.md, "Idle-bond limits").
//
// A role bond is escrow, so it does not decay, and role pay is scored on
// activity and accuracy, never on the size of the bond. Left alone, that made
// a bond a free and unlimited place to keep DREAM out of decay: bond a role,
// never act, and the DREAM sits at face value while every stake on real work
// is charged staked_decay_rate. Two per-role limits close it, both projected
// from the owning module's params into BondedRoleConfig:
//
//   - max_bond: MsgBondRole refuses a deposit past it, and the sweep below
//     queues any excess for unbonding (a bond that predates the cap, or a cap
//     governance lowered).
//   - inactivity_unbond_epochs: a holder who records no role action for that
//     many consecutive epochs has the whole uncommitted bond queued for
//     unbonding.
//
// Released bond goes through the ordinary unbond: it stays locked and
// slashable for the role's unbond cooldown, then returns to the holder's
// liquid balance, where it decays like any other idle DREAM. Bond reserved
// against open actions is never released.
//
// A holder released for the cap alone keeps the role: the status reads
// UNBONDING until the excess matures, and every gate and reward distribution
// accepts UNBONDING while the staying bond covers the role's minimum
// (EligibleForRole, roleBacksNewWork).
//
// The holder cannot undo or stall a release:
//   - MsgBondRole caps the whole of current_bond, pending included, and
//     refuses a top-up from a holder released for inactivity.
//   - MsgCancelUnbondRole may not leave the staying bond above max_bond, and
//     is refused while the idle count stands at or past the window.
//   - MsgUnbondRole is refused while an unbond is in flight on an over-cap or
//     idle-released bond, since it would restart the maturity clock.
//   - A release the sweep adds to an unbond already in flight keeps that
//     unbond's clock.
//
// An epoch counts against a holder only if some holder of the same role acted
// in it. A role with nothing to do (no content to moderate, no initiative in
// review) therefore never counts anyone idle, and a quiet chain keeps its
// role-holders.

// SweepRoleBonds runs once per epoch, in the first EndBlocker of the new
// epoch, and applies both limits to every bonded role for the epoch that
// just closed. A failure on one holder is logged and the pass continues.
func (k Keeper) SweepRoleBonds(ctx context.Context) error {
	currentEpoch, err := k.GetCurrentEpoch(ctx)
	if err != nil {
		return err
	}
	last, err := k.RoleBondSweepEpoch.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// First run (genesis, import or the upgrade that adds the sweep):
		// start counting from here, so nobody is charged for an epoch the
		// sweep did not watch.
		return k.RoleBondSweepEpoch.Set(ctx, currentEpoch)
	}
	if err != nil {
		return err
	}
	if currentEpoch <= last {
		return nil
	}
	closed := currentEpoch - 1

	roleTypes := make([]int32, 0, len(types.RoleType_name))
	for rt := range types.RoleType_name {
		if rt != int32(types.RoleType_ROLE_TYPE_UNSPECIFIED) {
			roleTypes = append(roleTypes, rt)
		}
	}
	sort.Slice(roleTypes, func(i, j int) bool { return roleTypes[i] < roleTypes[j] })

	for _, rt := range roleTypes {
		if err := k.sweepRoleBondsOf(ctx, types.RoleType(rt), closed); err != nil {
			sdk.UnwrapSDKContext(ctx).Logger().Error("role bond sweep failed",
				"role_type", types.RoleType(rt).String(), "error", err)
		}
	}
	return k.RoleBondSweepEpoch.Set(ctx, currentEpoch)
}

// sweepRoleBondsOf applies one role's limits for the epoch that closed.
func (k Keeper) sweepRoleBondsOf(ctx context.Context, roleType types.RoleType, closed int64) error {
	cfg, err := k.BondedRoleConfigs.Get(ctx, int32(roleType))
	if err != nil {
		return nil // no config, no limits
	}
	maxBond, err := types.ParseMaxRoleBond(cfg.MaxBond)
	if err != nil {
		return err
	}
	idleLimit := cfg.InactivityUnbondEpochs
	if !maxBond.IsPositive() && idleLimit == 0 {
		return nil
	}

	// Collect first; mutate after the iterator closes.
	var holders []types.BondedRole
	roleActive := false
	rng := collections.NewPrefixedPairRange[int32, string](int32(roleType))
	if err := k.BondedRoles.Walk(ctx, rng, func(_ collections.Pair[int32, string], br types.BondedRole) (bool, error) {
		if br.LastActiveEpoch >= closed {
			roleActive = true
		}
		// An emptied record (fully unbonded or slashed to nothing) has no
		// bond to limit. Records are kept for their cooldown and reward
		// history, so the walk still reads them; they cost nothing more.
		if current, pErr := parseIntOrZero(br.CurrentBond); pErr == nil && !current.IsPositive() {
			return false, nil
		}
		holders = append(holders, br)
		return false, nil
	}); err != nil {
		return err
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, br := range holders {
		// One holder's release is all or nothing: the no-cooldown unbond
		// path unlocks DREAM before its last check, and this is not a tx
		// that would revert on the error.
		cacheCtx, write := sdkCtx.CacheContext()
		if err := k.sweepRoleBond(cacheCtx, roleType, br, closed, roleActive, maxBond, idleLimit); err != nil {
			sdkCtx.Logger().Error("role bond sweep failed for holder",
				"role_type", roleType.String(), "address", br.Address, "error", err)
			continue
		}
		write()
	}
	return nil
}

// sweepRoleBond counts the closed epoch against one holder if it was idle,
// then queues for unbonding whatever the two limits no longer allow.
func (k Keeper) sweepRoleBond(
	ctx context.Context,
	roleType types.RoleType,
	br types.BondedRole,
	closed int64,
	roleActive bool,
	maxBond math.Int,
	idleLimit uint64,
) error {
	current, err := parseIntOrZero(br.CurrentBond)
	if err != nil {
		return err
	}
	if !current.IsPositive() {
		return nil
	}
	committed, err := parseIntOrZero(br.TotalCommittedBond)
	if err != nil {
		return err
	}
	pending, err := parseIntOrZero(br.PendingUnbondAmount)
	if err != nil {
		return err
	}
	key := bondedRoleKey(roleType, br.Address)

	// The holder was idle in the closed epoch while the role had work.
	if idleLimit > 0 && roleActive && br.LastActiveEpoch < closed {
		br.ConsecutiveInactiveEpochs++
		if err := k.BondedRoles.Set(ctx, key, br); err != nil {
			return err
		}
	}

	available := current.Sub(committed).Sub(pending)
	if !available.IsPositive() {
		return nil
	}

	release := math.ZeroInt()
	reason := ""
	switch {
	case idleLimit > 0 && br.ConsecutiveInactiveEpochs >= idleLimit:
		release, reason = available, "inactive"
	case maxBond.IsPositive() && current.Sub(pending).GT(maxBond):
		release, reason = math.MinInt(current.Sub(pending).Sub(maxBond), available), "above_max_bond"
	}
	if !release.IsPositive() {
		return nil
	}

	holder, err := sdk.AccAddressFromBech32(br.Address)
	if err != nil {
		return err
	}
	if err := k.unbondFromRole(ctx, key, br, holder, release, current, committed, pending, true); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(
		sdk.NewEvent(
			"bonded_role_auto_unbond",
			sdk.NewAttribute("role_type", roleType.String()),
			sdk.NewAttribute("address", br.Address),
			sdk.NewAttribute("amount", release.String()),
			sdk.NewAttribute("reason", reason),
		),
	)
	return nil
}

// idleReleased reports whether a holder's idle count has reached the role's
// window. From that epoch the sweep queues the holder's uncommitted bond, and
// only role work (RecordActivity) or a bond started again from nothing clears
// the count.
func idleReleased(cfg types.BondedRoleConfig, br types.BondedRole) bool {
	return cfg.InactivityUnbondEpochs > 0 && br.ConsecutiveInactiveEpochs >= cfg.InactivityUnbondEpochs
}
