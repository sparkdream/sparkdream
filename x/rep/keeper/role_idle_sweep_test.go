package keeper_test

import (
	"testing"
	"time"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

const sentinelRole = types.RoleType_ROLE_TYPE_CONTENT_SENTINEL

// setBondLimits sets the sentinel role's bond cap and idle window on the
// seeded config (min bond 1000, demotion threshold 500, 14-day unbond).
func setBondLimits(t *testing.T, f *fixture, maxBond string, idleEpochs uint64) {
	t.Helper()
	cfg, err := f.keeper.GetBondedRoleConfig(f.ctx, sentinelRole)
	require.NoError(t, err)
	cfg.MaxBond = maxBond
	cfg.InactivityUnbondEpochs = idleEpochs
	require.NoError(t, f.keeper.SetBondedRoleConfig(f.ctx, cfg))
}

// closeEpoch moves the chain into the next epoch and runs the sweep, as the
// first EndBlocker of that epoch would.
func closeEpoch(t *testing.T, f *fixture) {
	t.Helper()
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	f.ctx = f.ctx.WithBlockHeight(f.ctx.BlockHeight() + params.EpochBlocks)
	require.NoError(t, f.keeper.SweepRoleBonds(f.ctx))
}

func sentinelRecord(t *testing.T, f *fixture, addr sdk.AccAddress) types.BondedRole {
	t.Helper()
	br, err := f.keeper.GetBondedRole(f.ctx, sentinelRole, addr.String())
	require.NoError(t, err)
	return br
}

func act(t *testing.T, f *fixture, addr sdk.AccAddress) {
	t.Helper()
	require.NoError(t, f.keeper.RecordRoleAction(f.ctx, sentinelRole, addr.String(), types.ActionKindForumHide))
}

func TestBondRole_RefusesDepositAboveMaxBond(t *testing.T) {
	f := initFixture(t)
	srv := keeper.NewMsgServerImpl(f.keeper)
	setBondLimits(t, f, "3000", 0)

	addr := sdk.AccAddress([]byte("capSentinel"))
	bondSentinelForUnbond(t, f, addr, "2000")

	_, err := srv.BondRole(f.ctx, &types.MsgBondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1001"})
	require.ErrorIs(t, err, types.ErrBondAboveMax)

	// Exactly the cap is allowed.
	_, err = srv.BondRole(f.ctx, &types.MsgBondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1000"})
	require.NoError(t, err)
	require.Equal(t, "3000", sentinelRecord(t, f, addr).CurrentBond)
}

// The cap is on the whole bond, pending included: DREAM queued to unbond is
// still locked and out of decay. A holder who queued too much cancels the
// unbond; a second deposit is refused.
func TestBondRole_MaxBondCountsPendingUnbond(t *testing.T) {
	f := initFixture(t)
	srv := keeper.NewMsgServerImpl(f.keeper)
	setBondLimits(t, f, "3000", 0)

	addr := sdk.AccAddress([]byte("capUnbonding"))
	bondSentinelForUnbond(t, f, addr, "3000")
	_, err := srv.UnbondRole(f.ctx, &types.MsgUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1000"})
	require.NoError(t, err)

	_, err = srv.BondRole(f.ctx, &types.MsgBondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1"})
	require.ErrorIs(t, err, types.ErrBondAboveMax)

	// The 1000 comes back through a cancel.
	_, err = srv.CancelUnbondRole(f.ctx, &types.MsgCancelUnbondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1000"})
	require.NoError(t, err)
	br := sentinelRecord(t, f, addr)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, br.BondStatus)
	require.Equal(t, "3000", br.CurrentBond)
	require.Equal(t, "0", br.PendingUnbondAmount)
}

func TestBondRole_NoCapWhenMaxBondUnset(t *testing.T) {
	f := initFixture(t)
	addr := sdk.AccAddress([]byte("noCap"))
	bondSentinelForUnbond(t, f, addr, "4500")
	require.Equal(t, "4500", sentinelRecord(t, f, addr).CurrentBond)
}

func TestSweepRoleBonds_ReleasesIdleHolderWhileOthersWork(t *testing.T) {
	f := initFixture(t)
	setBondLimits(t, f, "0", 2)

	idle := sdk.AccAddress([]byte("idleSentinel"))
	busy := sdk.AccAddress([]byte("busySentinel"))
	bondSentinelForUnbond(t, f, idle, "2000")
	bondSentinelForUnbond(t, f, busy, "2000")

	// The first run only records where counting starts.
	require.NoError(t, f.keeper.SweepRoleBonds(f.ctx))

	closeEpoch(t, f) // into the first watched epoch
	act(t, f, busy)
	closeEpoch(t, f) // idle: 1
	require.Equal(t, uint64(1), sentinelRecord(t, f, idle).ConsecutiveInactiveEpochs)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, sentinelRecord(t, f, idle).BondStatus)

	act(t, f, busy)
	closeEpoch(t, f) // idle: 2 -> released

	br := sentinelRecord(t, f, idle)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, br.BondStatus)
	require.Equal(t, "2000", br.PendingUnbondAmount)
	require.NotZero(t, br.UnbondCompletionTime)
	// Still locked and slashable until the cooldown ends.
	require.Equal(t, "2000", br.CurrentBond)

	working := sentinelRecord(t, f, busy)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, working.BondStatus)
	require.Zero(t, working.ConsecutiveInactiveEpochs)

	// Once the cooldown ends the DREAM is liquid again and the holder is
	// out of the role, behind the demotion cooldown.
	f.ctx = f.ctx.WithBlockTime(time.Unix(br.UnbondCompletionTime+1, 0))
	require.NoError(t, f.keeper.MatureUnbonds(f.ctx))
	br = sentinelRecord(t, f, idle)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_DEMOTED, br.BondStatus)
	require.Equal(t, "0", br.CurrentBond)
	require.Greater(t, br.DemotionCooldownUntil, f.ctx.BlockTime().Unix())
	member, err := f.keeper.Member.Get(f.ctx, idle.String())
	require.NoError(t, err)
	require.True(t, member.StakedDream.IsZero(), "the released bond is no longer locked")
}

func TestSweepRoleBonds_QuietRoleCountsNobodyIdle(t *testing.T) {
	f := initFixture(t)
	setBondLimits(t, f, "0", 2)

	a := sdk.AccAddress([]byte("quietA"))
	b := sdk.AccAddress([]byte("quietB"))
	bondSentinelForUnbond(t, f, a, "2000")
	bondSentinelForUnbond(t, f, b, "2000")
	require.NoError(t, f.keeper.SweepRoleBonds(f.ctx))

	for i := 0; i < 5; i++ {
		closeEpoch(t, f)
	}
	for _, addr := range []sdk.AccAddress{a, b} {
		br := sentinelRecord(t, f, addr)
		require.Zero(t, br.ConsecutiveInactiveEpochs)
		require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, br.BondStatus)
	}
}

func TestSweepRoleBonds_ActivityResetsTheCount(t *testing.T) {
	f := initFixture(t)
	setBondLimits(t, f, "0", 2)

	slow := sdk.AccAddress([]byte("slowSentinel"))
	busy := sdk.AccAddress([]byte("busySentinel"))
	bondSentinelForUnbond(t, f, slow, "2000")
	bondSentinelForUnbond(t, f, busy, "2000")
	require.NoError(t, f.keeper.SweepRoleBonds(f.ctx))

	closeEpoch(t, f)
	act(t, f, busy)
	closeEpoch(t, f)
	require.Equal(t, uint64(1), sentinelRecord(t, f, slow).ConsecutiveInactiveEpochs)

	// One action in the next epoch clears the count.
	act(t, f, busy)
	act(t, f, slow)
	closeEpoch(t, f)
	br := sentinelRecord(t, f, slow)
	require.Zero(t, br.ConsecutiveInactiveEpochs)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, br.BondStatus)
}

func TestSweepRoleBonds_AppealFiledIsNotTheHoldersActivity(t *testing.T) {
	f := initFixture(t)
	addr := sdk.AccAddress([]byte("appealed"))
	bondSentinelForUnbond(t, f, addr, "2000")

	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	f.ctx = f.ctx.WithBlockHeight(f.ctx.BlockHeight() + 3*params.EpochBlocks)
	epoch, err := f.keeper.GetCurrentEpoch(f.ctx)
	require.NoError(t, err)

	require.NoError(t, f.keeper.RecordRoleAction(f.ctx, sentinelRole, addr.String(), types.ActionKindForumAppealFiled))
	require.NotEqual(t, epoch, sentinelRecord(t, f, addr).LastActiveEpoch)

	act(t, f, addr)
	require.Equal(t, epoch, sentinelRecord(t, f, addr).LastActiveEpoch)
}

func TestSweepRoleBonds_NeverReleasesCommittedBond(t *testing.T) {
	f := initFixture(t)
	setBondLimits(t, f, "0", 1)

	idle := sdk.AccAddress([]byte("idleCommitted"))
	busy := sdk.AccAddress([]byte("busySentinel"))
	bondSentinelForUnbond(t, f, idle, "2000")
	bondSentinelForUnbond(t, f, busy, "2000")
	require.NoError(t, f.keeper.ReserveBond(f.ctx, sentinelRole, idle.String(), math.NewInt(300)))
	require.NoError(t, f.keeper.SweepRoleBonds(f.ctx))

	closeEpoch(t, f)
	act(t, f, busy)
	closeEpoch(t, f)

	br := sentinelRecord(t, f, idle)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, br.BondStatus)
	require.Equal(t, "1700", br.PendingUnbondAmount)
	require.Equal(t, "300", br.TotalCommittedBond)
}

func TestSweepRoleBonds_QueuesBondAboveALoweredCap(t *testing.T) {
	f := initFixture(t)
	addr := sdk.AccAddress([]byte("overCap"))
	bondSentinelForUnbond(t, f, addr, "2000")
	require.NoError(t, f.keeper.SweepRoleBonds(f.ctx))

	// Governance lowers the cap under an existing bond.
	setBondLimits(t, f, "1500", 0)
	closeEpoch(t, f)

	br := sentinelRecord(t, f, addr)
	require.Equal(t, "500", br.PendingUnbondAmount)
	require.Equal(t, types.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING, br.BondStatus)
	// The holder keeps working: the staying bond still covers the minimum.
	_, err := f.keeper.EligibleForRole(f.ctx, sentinelRole, addr.String())
	require.NoError(t, err)

	// A second sweep finds nothing more to release.
	closeEpoch(t, f)
	require.Equal(t, "500", sentinelRecord(t, f, addr).PendingUnbondAmount)
}

func TestSweepRoleBonds_RunsOncePerEpoch(t *testing.T) {
	f := initFixture(t)
	setBondLimits(t, f, "0", 5)

	idle := sdk.AccAddress([]byte("idleOnce"))
	busy := sdk.AccAddress([]byte("busySentinel"))
	bondSentinelForUnbond(t, f, idle, "2000")
	bondSentinelForUnbond(t, f, busy, "2000")
	require.NoError(t, f.keeper.SweepRoleBonds(f.ctx))

	closeEpoch(t, f)
	act(t, f, busy)
	closeEpoch(t, f)
	// Later blocks of the same epoch change nothing.
	for i := 0; i < 3; i++ {
		f.ctx = f.ctx.WithBlockHeight(f.ctx.BlockHeight() + 1)
		require.NoError(t, f.keeper.SweepRoleBonds(f.ctx))
	}
	require.Equal(t, uint64(1), sentinelRecord(t, f, idle).ConsecutiveInactiveEpochs)
}

func TestBondRole_RebondFromZeroStartsACleanIdleCount(t *testing.T) {
	f := initFixture(t)
	srv := keeper.NewMsgServerImpl(f.keeper)
	addr := sdk.AccAddress([]byte("rebond"))
	bondSentinelForUnbond(t, f, addr, "2000")

	br := sentinelRecord(t, f, addr)
	br.CurrentBond = "0"
	br.ConsecutiveInactiveEpochs = 9
	br.BondStatus = types.BondedRoleStatus_BONDED_ROLE_STATUS_DEMOTED
	require.NoError(t, f.keeper.SetBondedRole(f.ctx, br))

	_, err := srv.BondRole(f.ctx, &types.MsgBondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "1000"})
	require.NoError(t, err)
	require.Zero(t, sentinelRecord(t, f, addr).ConsecutiveInactiveEpochs)

	// A top-up does not buy a clean count.
	br = sentinelRecord(t, f, addr)
	br.ConsecutiveInactiveEpochs = 4
	require.NoError(t, f.keeper.SetBondedRole(f.ctx, br))
	_, err = srv.BondRole(f.ctx, &types.MsgBondRole{Creator: addr.String(), RoleType: sentinelRole, Amount: "100"})
	require.NoError(t, err)
	require.Equal(t, uint64(4), sentinelRecord(t, f, addr).ConsecutiveInactiveEpochs)
}

func TestMigrateReviewerBondLimits_WritesParamsAndConfig(t *testing.T) {
	f := initFixture(t)

	// A network that predates the fields: both decode as unset.
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.MaxReviewerBond = ""
	params.ReviewerInactivityUnbondEpochs = 77
	// The per-member limit params are new too.
	params.MaxRoleRewardPerHolderPerEpoch = math.Int{}
	params.MaxMemberInitiativeRewardShare = math.LegacyDec{}
	params.NewMemberExternalConvictionWeight = math.LegacyDec{}
	params.ProvisionalMemberExternalConvictionWeight = math.LegacyDec{}
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.MigrateReviewerBondLimits(f.ctx))

	defaults := types.DefaultParams()
	got, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.NoError(t, got.Validate())
	require.True(t, got.MaxRoleRewardPerHolderPerEpoch.Equal(defaults.MaxRoleRewardPerHolderPerEpoch))
	require.True(t, got.MaxMemberInitiativeRewardShare.Equal(defaults.MaxMemberInitiativeRewardShare))
	require.True(t, got.NewMemberExternalConvictionWeight.Equal(defaults.NewMemberExternalConvictionWeight))
	require.True(t, got.ProvisionalMemberExternalConvictionWeight.Equal(defaults.ProvisionalMemberExternalConvictionWeight))
	require.Equal(t, defaults.MaxReviewerBond, got.MaxReviewerBond)
	require.Equal(t, defaults.ReviewerInactivityUnbondEpochs, got.ReviewerInactivityUnbondEpochs)

	cfg, err := f.keeper.GetBondedRoleConfig(f.ctx, types.RoleType_ROLE_TYPE_INITIATIVE_REVIEWER)
	require.NoError(t, err)
	require.Equal(t, defaults.MaxReviewerBond, cfg.MaxBond)
	require.Equal(t, defaults.ReviewerInactivityUnbondEpochs, cfg.InactivityUnbondEpochs)
}

func TestSetBondedRoleConfig_NormalizesAndChecksMaxBond(t *testing.T) {
	f := initFixture(t)
	cfg, err := f.keeper.GetBondedRoleConfig(f.ctx, sentinelRole)
	require.NoError(t, err)

	// An unset cap is stored as "0", so every reader sees one spelling of
	// "no cap".
	cfg.MaxBond = ""
	require.NoError(t, f.keeper.SetBondedRoleConfig(f.ctx, cfg))
	stored, err := f.keeper.GetBondedRoleConfig(f.ctx, sentinelRole)
	require.NoError(t, err)
	require.Equal(t, "0", stored.MaxBond)

	for _, bad := range []string{"lots", "-1"} {
		cfg.MaxBond = bad
		require.ErrorIs(t, f.keeper.SetBondedRoleConfig(f.ctx, cfg), types.ErrInvalidAmount, bad)
	}
}

func TestSyncReviewerBondedRoleConfig_WritesBondLimitsThrough(t *testing.T) {
	f := initFixture(t)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.MaxReviewerBond = params.MinReviewerBond.MulRaw(4).String()
	params.ReviewerInactivityUnbondEpochs = 21
	require.NoError(t, params.Validate())
	require.NoError(t, f.keeper.SyncReviewerBondedRoleConfig(f.ctx, params))

	cfg, err := f.keeper.GetBondedRoleConfig(f.ctx, types.RoleType_ROLE_TYPE_INITIATIVE_REVIEWER)
	require.NoError(t, err)
	require.Equal(t, params.MaxReviewerBond, cfg.MaxBond)
	require.Equal(t, uint64(21), cfg.InactivityUnbondEpochs)
}

func TestParamsValidate_RefusesReviewerCapBelowMinBond(t *testing.T) {
	params := types.DefaultParams()
	params.MaxReviewerBond = params.MinReviewerBond.SubRaw(1).String()
	require.Error(t, params.Validate())

	params = types.DefaultParams()
	params.ReviewerInactivityUnbondEpochs = types.MaxRoleInactivityUnbondEpochs + 1
	require.Error(t, params.Validate())
}
