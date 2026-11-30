package keeper_test

import (
	"testing"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// The idle-bond limits (max_bond, inactivity_unbond_epochs) must hold against
// the holder's own bond, unbond and cancel messages, and a release for the
// cap alone must not cost the holder the role. See "Idle-bond limits" in
// docs/x-rep-spec.md.

// overCapSentinel bonds 4500 with no cap, then sets the cap to 3000 and runs
// the sweep, which queues the 1500 excess. Returns the swept record.
func overCapSentinel(t *testing.T, f *fixture, addr sdk.AccAddress) types.BondedRole {
	t.Helper()
	bondSentinelForUnbond(t, f, addr, "4500")
	setBondLimits(t, f, "3000", 0)
	require.NoError(t, f.keeper.SweepRoleBonds(f.ctx)) // records where counting starts
	closeEpoch(t, f)
	br := sentinelRecord(t, f, addr)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, br.BondStatus)
	require.Equal(t, "1500", br.PendingUnbondAmount)
	require.Equal(t, "4500", br.CurrentBond)
	require.NotZero(t, br.UnbondCompletionTime)
	return br
}

// idleReleasedSentinel bonds two sentinels with a 2-epoch idle window, keeps
// one busy and returns the other after the sweep released it.
func idleReleasedSentinel(t *testing.T, f *fixture, idle, busy sdk.AccAddress, reserve int64) types.BondedRole {
	t.Helper()
	setBondLimits(t, f, "0", 2)
	bondSentinelForUnbond(t, f, idle, "2000")
	bondSentinelForUnbond(t, f, busy, "2000")
	if reserve > 0 {
		require.NoError(t, f.keeper.ReserveBond(f.ctx, sentinelRole, idle.String(), math.NewInt(reserve)))
	}
	require.NoError(t, f.keeper.SweepRoleBonds(f.ctx))
	closeEpoch(t, f)
	for i := 0; i < 2; i++ {
		act(t, f, busy)
		closeEpoch(t, f)
	}
	br := sentinelRecord(t, f, idle)
	require.Equal(t, uint64(2), br.ConsecutiveInactiveEpochs)
	return br
}

func later(f *fixture, d time.Duration) {
	f.ctx = f.ctx.WithBlockTime(f.ctx.BlockTime().Add(d))
}

// H4 part 1: alternating MsgBondRole and MsgUnbondRole used to build
// current_bond == pending_unbond_amount == K * max_bond, because the cap was
// checked against the staying bond only.
func TestMaxBond_AlternatingBondAndUnbondCannotExceedTheCap(t *testing.T) {
	f := initFixture(t)
	srv := keeper.NewMsgServerImpl(f.keeper)
	setBondLimits(t, f, "3000", 0)

	addr := sdk.AccAddress([]byte("alternator"))
	bondSentinelForUnbond(t, f, addr, "3000")

	for round := 0; round < 3; round++ {
		// Queue whatever is still staying; nothing more can be added behind it.
		if br := sentinelRecord(t, f, addr); br.PendingUnbondAmount != "3000" {
			_, err := srv.UnbondRole(f.ctx, &types.MsgUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "3000"})
			require.NoError(t, err)
		}
		for _, amount := range []string{"3000", "1"} {
			_, err := srv.BondRole(f.ctx, &types.MsgBondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: amount})
			require.ErrorIs(t, err, types.ErrBondAboveMax, "round %d amount %s", round, amount)
		}
	}
	br := sentinelRecord(t, f, addr)
	require.Equal(t, "3000", br.CurrentBond, "the whole bond, pending included, never passes the cap")
	require.Equal(t, "3000", br.PendingUnbondAmount)
}

// H4 parts 1 and 2 on a bond the sweep is releasing for the cap.
func TestMaxBond_CapReleaseCannotBeUndoneOrStalled(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, f *fixture, srv types.MsgServer, addr sdk.AccAddress, swept types.BondedRole)
	}{
		{
			name: "a small unbond does not restart the clock of the pending excess",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, addr sdk.AccAddress, swept types.BondedRole) {
				later(f, 24*time.Hour)
				_, err := srv.UnbondRole(f.ctx, &types.MsgUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1"})
				require.ErrorIs(t, err, types.ErrRoleReleaseInFlight)
				br := sentinelRecord(t, f, addr)
				require.Equal(t, swept.UnbondCompletionTime, br.UnbondCompletionTime)
				require.Equal(t, "1500", br.PendingUnbondAmount)
			},
		},
		{
			name: "cancelling the release in full is refused",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, addr sdk.AccAddress, _ types.BondedRole) {
				_, err := srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1500"})
				require.ErrorIs(t, err, types.ErrBondAboveMax)
				require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, sentinelRecord(t, f, addr).BondStatus)
			},
		},
		{
			name: "cancelling a crumb is refused",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, addr sdk.AccAddress, _ types.BondedRole) {
				_, err := srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1"})
				require.ErrorIs(t, err, types.ErrBondAboveMax)
				require.Equal(t, "1500", sentinelRecord(t, f, addr).PendingUnbondAmount)
			},
		},
		{
			name: "a deposit behind the release is refused",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, addr sdk.AccAddress, _ types.BondedRole) {
				_, err := srv.BondRole(f.ctx, &types.MsgBondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1"})
				require.ErrorIs(t, err, types.ErrBondAboveMax)
			},
		},
		{
			name: "a cancel may refill the staying bond up to the cap after a slash",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, addr sdk.AccAddress, _ types.BondedRole) {
				require.NoError(t, f.keeper.SlashBond(f.ctx, sentinelRole, addr.String(), math.NewInt(500), "test"))
				// current 4000, pending 1500, staying 2500.
				_, err := srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "501"})
				require.ErrorIs(t, err, types.ErrBondAboveMax)
				_, err = srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "500"})
				require.NoError(t, err)
				br := sentinelRecord(t, f, addr)
				require.Equal(t, "1000", br.PendingUnbondAmount)
				require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, br.BondStatus)
			},
		},
		{
			name: "the release matures on its first clock and the holder is NORMAL at the cap",
			run: func(t *testing.T, f *fixture, _ types.MsgServer, addr sdk.AccAddress, swept types.BondedRole) {
				// Later sweeps find nothing more to release and leave the clock alone.
				closeEpoch(t, f)
				closeEpoch(t, f)
				require.Equal(t, swept.UnbondCompletionTime, sentinelRecord(t, f, addr).UnbondCompletionTime)

				f.ctx = f.ctx.WithBlockTime(time.Unix(swept.UnbondCompletionTime+1, 0))
				require.NoError(t, f.keeper.MatureUnbonds(f.ctx))
				br := sentinelRecord(t, f, addr)
				require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, br.BondStatus)
				require.Equal(t, "3000", br.CurrentBond)
				require.Equal(t, "0", br.PendingUnbondAmount)
				require.Zero(t, br.DemotionCooldownUntil)
				member, err := f.keeper.Member.Get(f.ctx, addr.String())
				require.NoError(t, err)
				require.Equal(t, math.NewInt(3000), keeper.DerefInt(member.StakedDream))
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			addr := sdk.AccAddress([]byte("overCap"))
			swept := overCapSentinel(t, f, addr)
			tc.run(t, f, keeper.NewMsgServerImpl(f.keeper), addr, swept)
		})
	}
}

// The limits leave the ordinary sentinel flows alone: incremental unbonds,
// a cancel of a voluntary unbond, and a deposit while an unbond is in flight.
func TestMaxBond_VoluntaryFlowsUnderTheCapStillWork(t *testing.T) {
	f := initFixture(t)
	srv := keeper.NewMsgServerImpl(f.keeper)
	setBondLimits(t, f, "3000", 30)

	addr := sdk.AccAddress([]byte("ordinary"))
	bondSentinelForUnbond(t, f, addr, "2500")

	_, err := srv.UnbondRole(f.ctx, &types.MsgUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "300"})
	require.NoError(t, err)
	first := sentinelRecord(t, f, addr).UnbondCompletionTime

	// Incremental unbond: accumulates and restarts the clock, as before.
	later(f, time.Hour)
	_, err = srv.UnbondRole(f.ctx, &types.MsgUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "200"})
	require.NoError(t, err)
	br := sentinelRecord(t, f, addr)
	require.Equal(t, "500", br.PendingUnbondAmount)
	require.Greater(t, br.UnbondCompletionTime, first)

	// Rebond while the unbond is in flight, up to the cap on the whole bond.
	_, err = srv.BondRole(f.ctx, &types.MsgBondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "500"})
	require.NoError(t, err)
	_, err = srv.BondRole(f.ctx, &types.MsgBondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1"})
	require.ErrorIs(t, err, types.ErrBondAboveMax)

	// Partial then full cancel.
	_, err = srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "100"})
	require.NoError(t, err)
	_, err = srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "400"})
	require.NoError(t, err)
	br = sentinelRecord(t, f, addr)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, br.BondStatus)
	require.Equal(t, "3000", br.CurrentBond)
	require.Equal(t, "0", br.PendingUnbondAmount)
}

// H4 part 3: a release for inactivity is undone only by role work.
func TestIdleRelease_CannotBeUndoneOrStalledWithoutRoleWork(t *testing.T) {
	tests := []struct {
		name    string
		reserve int64
		run     func(t *testing.T, f *fixture, srv types.MsgServer, idle, busy sdk.AccAddress, swept types.BondedRole)
	}{
		{
			name: "cancelling the release in full is refused",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, idle, _ sdk.AccAddress, _ types.BondedRole) {
				_, err := srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: idle.String(), RoleType: sentinelRole, Amount: "2000"})
				require.ErrorIs(t, err, types.ErrRoleIdleReleased)
				require.Equal(t, "2000", sentinelRecord(t, f, idle).PendingUnbondAmount)
			},
		},
		{
			name: "a token cancel is refused and the clock stays where it was",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, idle, busy sdk.AccAddress, swept types.BondedRole) {
				later(f, 24*time.Hour)
				_, err := srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: idle.String(), RoleType: sentinelRole, Amount: "1"})
				require.ErrorIs(t, err, types.ErrRoleIdleReleased)
				act(t, f, busy)
				closeEpoch(t, f)
				br := sentinelRecord(t, f, idle)
				require.Equal(t, swept.UnbondCompletionTime, br.UnbondCompletionTime)
				require.Equal(t, "2000", br.PendingUnbondAmount)
			},
		},
		{
			name: "a top-up is refused, so it cannot roll the idle bond over",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, idle, _ sdk.AccAddress, _ types.BondedRole) {
				_, err := srv.BondRole(f.ctx, &types.MsgBondRole{Creator: idle.String(), RoleType: sentinelRole, Amount: "1000"})
				require.ErrorIs(t, err, types.ErrRoleIdleReleased)
				require.Equal(t, "2000", sentinelRecord(t, f, idle).CurrentBond)
			},
		},
		{
			name:    "bond freed during the release joins it on the same clock",
			reserve: 600,
			run: func(t *testing.T, f *fixture, srv types.MsgServer, idle, busy sdk.AccAddress, swept types.BondedRole) {
				require.Equal(t, "1400", swept.PendingUnbondAmount, "committed bond is never released")
				later(f, 24*time.Hour)
				require.NoError(t, f.keeper.ReleaseBond(f.ctx, sentinelRole, idle.String(), math.NewInt(600)))

				// The holder cannot restart the clock with the freed bond.
				_, err := srv.UnbondRole(f.ctx, &types.MsgUnbondRole{Creator: idle.String(), RoleType: sentinelRole, Amount: "1"})
				require.ErrorIs(t, err, types.ErrRoleReleaseInFlight)

				// The sweep takes it, and the clock does not move.
				act(t, f, busy)
				closeEpoch(t, f)
				br := sentinelRecord(t, f, idle)
				require.Equal(t, "2000", br.PendingUnbondAmount)
				require.Equal(t, swept.UnbondCompletionTime, br.UnbondCompletionTime)
			},
		},
		{
			name: "role work clears the idle count and reopens the cancel",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, idle, _ sdk.AccAddress, _ types.BondedRole) {
				act(t, f, idle)
				require.Zero(t, sentinelRecord(t, f, idle).ConsecutiveInactiveEpochs)
				_, err := srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: idle.String(), RoleType: sentinelRole, Amount: "2000"})
				require.NoError(t, err)
				br := sentinelRecord(t, f, idle)
				require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, br.BondStatus)
				require.Equal(t, "0", br.PendingUnbondAmount)
			},
		},
		{
			name: "after the release matures a bond from nothing starts a clean count",
			run: func(t *testing.T, f *fixture, srv types.MsgServer, idle, _ sdk.AccAddress, swept types.BondedRole) {
				f.ctx = f.ctx.WithBlockTime(time.Unix(swept.UnbondCompletionTime+1, 0))
				require.NoError(t, f.keeper.MatureUnbonds(f.ctx))
				br := sentinelRecord(t, f, idle)
				require.Equal(t, "0", br.CurrentBond)
				require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_DEMOTED, br.BondStatus)

				_, err := srv.BondRole(f.ctx, &types.MsgBondRole{Creator: idle.String(), RoleType: sentinelRole, Amount: "2000"})
				require.ErrorIs(t, err, types.ErrDemotionCooldown)

				f.ctx = f.ctx.WithBlockTime(time.Unix(br.DemotionCooldownUntil+1, 0))
				_, err = srv.BondRole(f.ctx, &types.MsgBondRole{Creator: idle.String(), RoleType: sentinelRole, Amount: "2000"})
				require.NoError(t, err)
				br = sentinelRecord(t, f, idle)
				require.Zero(t, br.ConsecutiveInactiveEpochs)
				require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, br.BondStatus)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			idle := sdk.AccAddress([]byte("idleHolder"))
			busy := sdk.AccAddress([]byte("busyHolder"))
			swept := idleReleasedSentinel(t, f, idle, busy, tc.reserve)
			require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, swept.BondStatus)
			tc.run(t, f, keeper.NewMsgServerImpl(f.keeper), idle, busy, swept)
		})
	}
}

// A role with no unbond cooldown releases at once. The idle sweep used to
// fail every epoch for a holder whose release left them DEMOTED with bond
// still committed, because it went through the holder's own unbond check.
func TestIdleRelease_ZeroCooldownRoleWithCommittedBond(t *testing.T) {
	f := initFixture(t)
	setUnbondCooldown(t, f, sentinelRole, 0)

	idle := sdk.AccAddress([]byte("idleNoCooldown"))
	busy := sdk.AccAddress([]byte("busyNoCooldown"))
	br := idleReleasedSentinel(t, f, idle, busy, 300) // 300 < demotion threshold 500

	require.Equal(t, "300", br.CurrentBond, "everything uncommitted was unlocked at once")
	require.Equal(t, "300", br.TotalCommittedBond)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_DEMOTED, br.BondStatus)
	member, err := f.keeper.Member.Get(f.ctx, idle.String())
	require.NoError(t, err)
	require.Equal(t, math.NewInt(300), keeper.DerefInt(member.StakedDream))

	// The holder's own unbond keeps its rule.
	other := sdk.AccAddress([]byte("ownUnbond"))
	bondSentinelForUnbond(t, f, other, "2000")
	require.NoError(t, f.keeper.ReserveBond(f.ctx, sentinelRole, other.String(), math.NewInt(300)))
	_, err = keeper.NewMsgServerImpl(f.keeper).UnbondRole(f.ctx,
		&types.MsgUnbondRole{Creator: other.String(), RoleType: sentinelRole, Amount: "1700"})
	require.ErrorIs(t, err, types.ErrInvalidRequest)
}

// The standing rule behind the reviewer gate and the reviewer, curator and
// verifier reward distributions.
func TestRoleBacksNewWork(t *testing.T) {
	f := initFixture(t)
	now := f.ctx.BlockTime().Unix()
	// Seeded sentinel config: min bond 1000.
	tests := []struct {
		name string
		br   types.BondedRole
		want bool
	}{
		{"normal", types.BondedRole{BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, CurrentBond: "1000"}, true},
		{"unbonding, staying bond above the minimum", types.BondedRole{BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, CurrentBond: "4500", PendingUnbondAmount: "1500"}, true},
		{"unbonding, staying bond at the minimum", types.BondedRole{BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, CurrentBond: "2500", PendingUnbondAmount: "1500"}, true},
		{"unbonding, staying bond below the minimum", types.BondedRole{BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, CurrentBond: "2499", PendingUnbondAmount: "1500"}, false},
		{"unbonding everything", types.BondedRole{BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, CurrentBond: "2000", PendingUnbondAmount: "2000"}, false},
		{"unbonding, demoted during the unbond", types.BondedRole{BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, CurrentBond: "4500", PendingUnbondAmount: "1500", DemotionCooldownUntil: now + 10}, false},
		{"unbonding, corrupt record", types.BondedRole{BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, CurrentBond: "x"}, false},
		{"recovery", types.BondedRole{BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_RECOVERY, CurrentBond: "800"}, false},
		{"demoted", types.BondedRole{BondStatus: types.BondedRoleStatus_BONDED_ROLE_STATUS_DEMOTED, CurrentBond: "100"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, f.keeper.RoleBacksNewWorkForTest(f.ctx, sentinelRole, tc.br))
		})
	}
}

// H3: the cap sweep releases a reviewer's excess and nothing else. The
// reviewer still qualifies, files a verdict backed by the staying bond, is
// paid from the reviewer pool, and is NORMAL again when the excess matures.
func TestCapRelease_ReviewerKeepsWorkingAndIsPaid(t *testing.T) {
	rf := setupReview(t, 1)
	f, k := rf.f, rf.f.keeper
	const reviewerRole = types.RoleType_ROLE_TYPE_INITIATIVE_REVIEWER

	cfg, err := k.GetBondedRoleConfig(f.ctx, reviewerRole)
	require.NoError(t, err)
	minBond, ok := math.NewIntFromString(cfg.MinBond)
	require.True(t, ok)
	require.True(t, minBond.IsPositive())
	maxBond := minBond.MulRaw(2)
	bond := minBond.MulRaw(3)

	// A bond that predates the cap, really locked so the release can mature.
	require.NoError(t, k.MintDREAM(f.ctx, rf.reviewer, bond))
	require.NoError(t, k.LockDREAM(f.ctx, rf.reviewer, bond))
	role, err := k.GetBondedRole(f.ctx, reviewerRole, rf.reviewer.String())
	require.NoError(t, err)
	role.CurrentBond = bond.String()
	require.NoError(t, k.SetBondedRole(f.ctx, role))

	cfg.MaxBond = maxBond.String()
	require.NoError(t, k.SetBondedRoleConfig(f.ctx, cfg))
	require.NoError(t, k.SweepRoleBonds(f.ctx))
	closeEpoch(t, f)

	role, err = k.GetBondedRole(f.ctx, reviewerRole, rf.reviewer.String())
	require.NoError(t, err)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, role.BondStatus)
	require.Equal(t, minBond.String(), role.PendingUnbondAmount, "only the excess is released")

	// Still a reviewer: qualifies and files a verdict.
	initiative, err := k.GetInitiative(f.ctx, rf.initiative)
	require.NoError(t, err)
	project, err := k.GetProject(f.ctx, rf.projectID)
	require.NoError(t, err)
	require.NoError(t, k.QualifiedReviewer(f.ctx, initiative, project, rf.reviewer.String()))
	require.NoError(t, k.SubmitInitiativeReview(f.ctx, rf.initiative, rf.reviewer.String(), true, nil, "looks done"))

	// Still paid: an accuracy record above the bar earns from the pool.
	for i := 0; i < 10; i++ {
		require.NoError(t, k.RecordRoleOutcome(f.ctx, reviewerRole, rf.reviewer.String(), types.ActionKindInitiativeReview, true))
	}
	ledger := installLedger(f)
	fundReviewerPool(f, ledger, math.NewInt(1_000_000))
	params, err := k.Params.Get(f.ctx)
	require.NoError(t, err)
	rewardEpoch := int64(params.ReviewerRewardEpochBlocks)
	payCtx := f.ctx.WithBlockHeight((f.ctx.BlockHeight()/rewardEpoch + 1) * rewardEpoch) // next boundary
	require.True(t, k.IsReviewerRewardEpoch(payCtx))
	require.NoError(t, k.DistributeReviewerRewards(payCtx))
	require.True(t, f.bankKeeper.GetBalance(payCtx, rf.reviewer, k.BondDenom(payCtx)).Amount.IsPositive(),
		"a reviewer released for the cap alone is still paid")

	// A cancel cannot put the excess back.
	_, err = keeper.NewMsgServerImpl(k).CancelUnbondRole(f.ctx,
		&types.MsgCancelUnbondRole{Creator: rf.reviewer.String(), RoleType: reviewerRole, Amount: role.PendingUnbondAmount})
	require.ErrorIs(t, err, types.ErrBondAboveMax)

	// The excess matures and the role is NORMAL at the cap, the verdict's
	// reserve intact.
	committed := mustRole(t, k, f.ctx, reviewerRole, rf.reviewer).TotalCommittedBond
	f.ctx = f.ctx.WithBlockTime(time.Unix(role.UnbondCompletionTime+1, 0))
	require.NoError(t, k.MatureUnbonds(f.ctx))
	role = mustRole(t, k, f.ctx, reviewerRole, rf.reviewer)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, role.BondStatus)
	require.Equal(t, maxBond.String(), role.CurrentBond)
	require.Equal(t, "0", role.PendingUnbondAmount)
	require.Equal(t, committed, role.TotalCommittedBond)
}

func mustRole(t *testing.T, k keeper.Keeper, ctx sdk.Context, roleType types.RoleType, addr sdk.AccAddress) types.BondedRole {
	t.Helper()
	br, err := k.GetBondedRole(ctx, roleType, addr.String())
	require.NoError(t, err)
	return br
}

// The reviewer gate accepts UNBONDING only with a full staying bond.
func TestQualifiedReviewerAcceptsUnbondingWithAFullStayingBond(t *testing.T) {
	rf := setupReview(t, 1)
	k, ctx := rf.f.keeper, rf.f.ctx
	const reviewerRole = types.RoleType_ROLE_TYPE_INITIATIVE_REVIEWER
	cfg, err := k.GetBondedRoleConfig(ctx, reviewerRole)
	require.NoError(t, err)
	minBond, ok := math.NewIntFromString(cfg.MinBond)
	require.True(t, ok)
	initiative, err := k.GetInitiative(ctx, rf.initiative)
	require.NoError(t, err)
	project, err := k.GetProject(ctx, rf.projectID)
	require.NoError(t, err)

	tests := []struct {
		name    string
		pending math.Int
		wantErr error
	}{
		{"staying bond above the minimum", minBond, nil},
		{"staying bond at the minimum", minBond.MulRaw(2), nil},
		{"staying bond below the minimum", minBond.MulRaw(2).AddRaw(1), types.ErrRoleUnbondingBelowMin},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			role := mustRole(t, k, ctx, reviewerRole, rf.reviewer)
			role.BondStatus = types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING
			role.CurrentBond = minBond.MulRaw(3).String()
			role.PendingUnbondAmount = tc.pending.String()
			require.NoError(t, k.BondedRoles.Set(ctx, collections.Join(int32(reviewerRole), rf.reviewer.String()), role))
			err := k.QualifiedReviewer(ctx, initiative, project, rf.reviewer.String())
			if tc.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

// IncreaseBond (reward auto-bond) follows MsgBondRole's rules: the cap on the
// whole bond, and a top-up during an unbond that leaves the unbond in place.
func TestIncreaseBond_RespectsMaxBondAndAcceptsUnbonding(t *testing.T) {
	tests := []struct {
		name       string
		unbond     string
		amount     int64
		wantErr    error
		wantBond   string
		wantStatus types.BondedRoleStatus
	}{
		{"under the cap", "", 500, nil, "2500", types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL},
		{"to the cap", "", 1000, nil, "3000", types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL},
		{"past the cap", "", 1001, types.ErrBondAboveMax, "2000", types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL},
		{"during an unbond", "500", 400, nil, "2400", types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING},
		{"during an unbond, past the cap with pending counted", "500", 1001, types.ErrBondAboveMax, "2000", types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			setBondLimits(t, f, "3000", 0)
			addr := sdk.AccAddress([]byte("autoBond"))
			bondSentinelForUnbond(t, f, addr, "2000")
			if tc.unbond != "" {
				_, err := keeper.NewMsgServerImpl(f.keeper).UnbondRole(f.ctx,
					&types.MsgUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: tc.unbond})
				require.NoError(t, err)
			}
			before := sentinelRecord(t, f, addr)

			err := f.keeper.IncreaseBond(f.ctx, sentinelRole, addr.String(), math.NewInt(tc.amount))
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			br := sentinelRecord(t, f, addr)
			require.Equal(t, tc.wantBond, br.CurrentBond)
			require.Equal(t, tc.wantStatus, br.BondStatus)
			require.Equal(t, before.PendingUnbondAmount, br.PendingUnbondAmount)
			require.Equal(t, before.UnbondCompletionTime, br.UnbondCompletionTime)
			if tc.unbond != "" && tc.wantErr == nil {
				// The unbond still matures.
				f.ctx = f.ctx.WithBlockTime(time.Unix(br.UnbondCompletionTime+1, 0))
				require.NoError(t, f.keeper.MatureUnbonds(f.ctx))
				br = sentinelRecord(t, f, addr)
				require.Equal(t, "1900", br.CurrentBond)
				require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, br.BondStatus)
			}
		})
	}
}
