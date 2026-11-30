package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// Tests for the x/rep findings of the combined review of the SPARK pay
// commit: stake records and pools read through the alias contract, the decay
// pass that commits nothing on an error, the invitation stake outcome, the
// bound on what a member's sponsorship adds to required conviction, and the
// capped review sweeps.

// migrateMemberForTest moves a member record from one address to another the
// way finalization does for the parts these tests read: the record, the
// member stake pool, the tombstone and the reverse alias index. Stake records
// are left under the old address, as finalization leaves them.
func migrateMemberForTest(t *testing.T, k keeper.Keeper, ctx sdk.Context, from, to sdk.AccAddress) {
	t.Helper()
	member, err := k.Member.Get(ctx, from.String())
	require.NoError(t, err)
	member.Address = to.String()
	require.NoError(t, k.Member.Remove(ctx, from.String()))
	require.NoError(t, k.Member.Set(ctx, to.String(), member))
	if pool, pErr := k.MemberStakePool.Get(ctx, from.String()); pErr == nil {
		pool.Member = to.String()
		require.NoError(t, k.MemberStakePool.Remove(ctx, from.String()))
		require.NoError(t, k.MemberStakePool.Set(ctx, to.String(), pool))
	}
	epoch, err := k.GetCurrentEpoch(ctx)
	require.NoError(t, err)
	require.NoError(t, k.Tombstones.Set(ctx, from.String(), types.Tombstone{
		Address: from.String(), Canonical: to.String(), FinalizedEpoch: epoch,
	}))
	require.NoError(t, k.MigratedFrom.Set(ctx, collections.Join3(to.String(), epoch, from.String())))
}

// seedStakeForTest stores a stake record and its indexes directly, without
// the target checks of CreateStake.
func seedStakeForTest(t *testing.T, k keeper.Keeper, ctx sdk.Context, staker string, targetType types.StakeTargetType, targetID uint64, identifier string, amount int64) uint64 {
	t.Helper()
	id, err := k.StakeSeq.Next(ctx)
	require.NoError(t, err)
	stake := types.Stake{
		Id: id, Staker: staker, TargetType: targetType, TargetId: targetID, TargetIdentifier: identifier,
		Amount: math.NewInt(amount), RewardDebt: math.ZeroInt(),
	}
	require.NoError(t, k.Stake.Set(ctx, id, stake))
	require.NoError(t, k.AddStakeToTargetIndex(ctx, stake))
	return id
}

func decayTestMember(t *testing.T, k keeper.Keeper, ctx sdk.Context, addr sdk.AccAddress, staked, content int64) {
	t.Helper()
	require.NoError(t, k.Member.Set(ctx, addr.String(), types.Member{
		Address:            addr.String(),
		DreamBalance:       PtrInt(math.NewInt(1_000_000_000)),
		StakedDream:        PtrInt(math.NewInt(staked)),
		ContentStakedDream: PtrInt(math.NewInt(content)),
		LifetimeEarned:     PtrInt(math.ZeroInt()),
		LifetimeBurned:     PtrInt(math.ZeroInt()),
		Status:             types.MemberStatus_MEMBER_STATUS_ACTIVE,
	}))
}

// P1. A content stake whose staker migrated (or whose staker has no member
// record at all) used to fail the decay batch after the stakes before it had
// been written, with the cursor left where it was: the same stakes were
// decayed again every block and bulk decay never finished.
func TestBulkDecaySurvivesAStakeItCannotCharge(t *testing.T) {
	const amount = int64(100_000_000)
	tests := []struct {
		name string
		// migrated: the content staker moved to a new address (decays, and
		// the aggregate moves on the member that now carries the address).
		// Otherwise the staker has no member record (skipped, logged).
		migrated bool
	}{
		{name: "content staker migrated", migrated: true},
		{name: "content staker has no member record", migrated: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			k := f.keeper
			params, err := k.Params.Get(f.ctx)
			require.NoError(t, err)
			params.EpochBlocks = 10
			params.NewMemberDecayGraceEpochs = 0
			params.UnstakedDecayRate = math.LegacyZeroDec()
			params.StakedDecayRate = math.LegacyNewDecWithPrec(10, 2) // 10% per epoch
			require.NoError(t, k.Params.Set(f.ctx, params))

			early := sdk.AccAddress([]byte("decay-early------"))
			old := sdk.AccAddress([]byte("decay-old-key----"))
			moved := sdk.AccAddress([]byte("decay-new-key----"))
			late := sdk.AccAddress([]byte("decay-late-------"))
			decayTestMember(t, k, f.ctx, early, amount, 0)
			decayTestMember(t, k, f.ctx, late, amount, 0)

			// Three stakes in id order: an ordinary one, the content stake
			// under test, another ordinary one behind it.
			first := seedStakeForTest(t, k, f.ctx, early.String(), types.StakeTargetType_STAKE_TARGET_TAG, 0, "tag", amount)
			content := seedStakeForTest(t, k, f.ctx, old.String(), types.StakeTargetType_STAKE_TARGET_BLOG_CONTENT, 7, "", amount)
			last := seedStakeForTest(t, k, f.ctx, late.String(), types.StakeTargetType_STAKE_TARGET_TAG, 0, "tag", amount)
			if tc.migrated {
				decayTestMember(t, k, f.ctx, old, amount, amount)
				migrateMemberForTest(t, k, f.ctx, old, moved)
			}

			amountOf := func(ctx sdk.Context, id uint64) int64 {
				s, err := k.Stake.Get(ctx, id)
				require.NoError(t, err)
				return s.Amount.Int64()
			}
			decayed := amount - amount/10

			// Several blocks of the same epoch: the pass runs once.
			for block := int64(30); block < 35; block++ {
				ctx := f.ctx.WithBlockHeight(block)
				require.NoError(t, k.MaybeApplyBulkDecay(ctx), "block %d", block)
				require.Equal(t, decayed, amountOf(ctx, first), "block %d: the stake before it is decayed once, not every block", block)
				require.Equal(t, decayed, amountOf(ctx, last), "block %d: the stake behind it is reached", block)
			}
			ctx := f.ctx.WithBlockHeight(34)
			done, err := k.DecayLastProcessedEpoch.Get(ctx)
			require.NoError(t, err)
			require.Equal(t, uint64(3), done, "the pass finished")
			has, err := k.DecayPassEpoch.Has(ctx)
			require.NoError(t, err)
			require.False(t, has, "no pass left open")

			for _, addr := range []sdk.AccAddress{early, late} {
				m, err := k.Member.Get(ctx, addr.String())
				require.NoError(t, err)
				require.Equal(t, decayed, m.StakedDream.Int64(), "the member aggregate follows its stake")
			}
			if tc.migrated {
				require.Equal(t, decayed, amountOf(ctx, content))
				m, err := k.Member.Get(ctx, moved.String())
				require.NoError(t, err)
				require.Equal(t, decayed, m.StakedDream.Int64(), "charged to the member that carries the address now")
				require.Equal(t, decayed, m.ContentStakedDream.Int64())
			} else {
				require.Equal(t, amount, amountOf(ctx, content), "a stake that cannot be charged is left whole")
			}
		})
	}
}

// P1. The other stake paths that move the content aggregate also find the
// member through the alias: a migrated staker can unstake and be zeroed.
func TestMigratedContentStakerCanUnstakeAndBeZeroed(t *testing.T) {
	const amount = int64(100_000_000)
	for _, tc := range []string{"unstake", "zeroing"} {
		t.Run(tc, func(t *testing.T) {
			f := initFixture(t)
			k, ctx := f.keeper, f.ctx
			old := sdk.AccAddress([]byte("cstake-old-key---"))
			moved := sdk.AccAddress([]byte("cstake-new-key---"))
			decayTestMember(t, k, ctx, old, amount, amount)
			id := seedStakeForTest(t, k, ctx, old.String(), types.StakeTargetType_STAKE_TARGET_BLOG_CONTENT, 7, "", amount)
			migrateMemberForTest(t, k, ctx, old, moved)

			if tc == "unstake" {
				require.NoError(t, k.RemoveStake(ctx, id, moved, math.NewInt(amount)))
				m, err := k.Member.Get(ctx, moved.String())
				require.NoError(t, err)
				require.True(t, m.StakedDream.IsZero())
				require.True(t, m.ContentStakedDream.IsZero())
				return
			}
			require.NoError(t, k.ZeroMember(ctx, moved, "test"))
			_, err := k.Stake.Get(ctx, id)
			require.ErrorIs(t, err, collections.ErrNotFound)
		})
	}
}

// P1 / P3. Reconciliation at genesis import keys member pools and content
// aggregates by canonical address.
func TestReconcileStakePoolTotalsResolvesAliases(t *testing.T) {
	const amount = int64(100_000_000)
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	staker := sdk.AccAddress([]byte("recon-staker-old-"))
	stakerNew := sdk.AccAddress([]byte("recon-staker-new-"))
	target := sdk.AccAddress([]byte("recon-target-old-"))
	targetNew := sdk.AccAddress([]byte("recon-target-new-"))
	decayTestMember(t, k, ctx, staker, 2*amount, 0)
	decayTestMember(t, k, ctx, target, 0, 0)
	seedStakeForTest(t, k, ctx, staker.String(), types.StakeTargetType_STAKE_TARGET_BLOG_CONTENT, 7, "", amount)
	seedStakeForTest(t, k, ctx, staker.String(), types.StakeTargetType_STAKE_TARGET_MEMBER, 0, target.String(), amount)
	require.NoError(t, k.MemberStakePool.Set(ctx, target.String(), types.MemberStakePool{
		Member: target.String(), TotalStaked: math.NewInt(amount), PendingRevenue: math.ZeroInt(), AccRewardPerShare: math.LegacyZeroDec(),
	}))
	migrateMemberForTest(t, k, ctx, staker, stakerNew)
	migrateMemberForTest(t, k, ctx, target, targetNew)

	require.NoError(t, k.ReconcileStakePoolTotals(ctx))

	pool, err := k.MemberStakePool.Get(ctx, targetNew.String())
	require.NoError(t, err)
	require.Equal(t, amount, pool.TotalStaked.Int64(), "the pool that moved with the target keeps its denominator")
	has, err := k.MemberStakePool.Has(ctx, target.String())
	require.NoError(t, err)
	require.False(t, has, "no pool is created under the tombstone")
	m, err := k.Member.Get(ctx, stakerNew.String())
	require.NoError(t, err)
	require.Equal(t, amount, m.ContentStakedDream.Int64(), "the content aggregate is rebuilt on the member that carries the staker's address")
}

// P2. min_appeals_for_accuracy = 0 let a sentinel with nothing decided reach
// the accuracy rate, which divides by the decided count.
func TestSentinelRewardsWithZeroMinAppealsDoNotDivideByZero(t *testing.T) {
	tests := []struct {
		name     string
		counters sentinelCounters
	}{
		// No hides, so the appeal-rate gate does not apply and the sentinel
		// reaches the accuracy rate.
		{name: "locks only, nothing decided", counters: sentinelCounters{UpheldLocks: 1, EpochLocks: 3}},
		{name: "moves only, nothing decided", counters: sentinelCounters{UpheldMoves: 1, EpochMoves: 2}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rf := newSentinelRewardFixture(t)
			params, err := rf.keeper.Params.Get(rf.ctx)
			require.NoError(t, err)
			params.MinAppealsForAccuracy = 0 // a value stored before Validate refused it
			require.NoError(t, rf.keeper.Params.Set(rf.ctx, params))
			rf.ctx = rf.ctx.WithBlockHeight(10)
			rf.seedSentinel(t, []byte("zero-appeals-sentinl"), types.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL, tc.counters)
			rf.bankKeeper.GetBalanceFn = func(_ context.Context, _ sdk.AccAddress, denom string) sdk.Coin {
				return sdk.NewCoin(denom, math.NewInt(1_000))
			}
			sends := 0
			rf.bankKeeper.SendCoinsFn = func(context.Context, sdk.AccAddress, sdk.AccAddress, sdk.Coins) error {
				sends++
				return nil
			}
			require.NotPanics(t, func() {
				require.NoError(t, rf.keeper.DistributeSentinelRewards(rf.ctx))
			})
			require.Zero(t, sends, "a sentinel with no decided appeal has no accuracy and is not paid")
		})
	}
}

// P2. The pending migration leaves a stored zero valid.
func TestMigrateSparkPayRepairsZeroMinAppeals(t *testing.T) {
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.MinAppealsForAccuracy = 0
	require.NoError(t, k.Params.Set(ctx, params))
	require.NoError(t, k.MigrateSparkPay(ctx))
	got, err := k.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, types.DefaultParams().MinAppealsForAccuracy, got.MinAppealsForAccuracy)
	require.NoError(t, got.Validate())

	// A value governance chose is kept.
	got.MinAppealsForAccuracy = 3
	require.NoError(t, k.Params.Set(ctx, got))
	require.NoError(t, k.MigrateSparkPay(ctx))
	got, err = k.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(3), got.MinAppealsForAccuracy)
}

// P3. A member-target stake opened before the target migrated keeps reading
// and moving the pool that moved with the target.
func TestMemberTargetStakeFollowsAMigratedTarget(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	staker, target := sf.phoenix, sf.aurora
	targetNew := sdk.AccAddress([]byte("spk-aurora-new---"))
	amount := math.NewInt(40 * dreamUnit)

	id, err := k.CreateStake(ctx, staker, types.StakeTargetType_STAKE_TARGET_MEMBER, 0, target.String(), amount)
	require.NoError(t, err)
	migrateMemberForTest(t, k, ctx, target, targetNew)

	poolTotal := func(addr sdk.AccAddress) math.Int {
		pool, err := k.GetMemberStakePool(ctx, addr)
		require.NoError(t, err)
		return pool.TotalStaked
	}
	phantom := func() bool {
		has, err := k.MemberStakePool.Has(ctx, target.String())
		require.NoError(t, err)
		return has
	}

	steps := []struct {
		name string
		run  func(t *testing.T)
	}{
		{"the pool is found under either address", func(t *testing.T) {
			require.Equal(t, amount, poolTotal(target))
			require.Equal(t, amount, poolTotal(targetNew))
		}},
		{"revenue for work assigned under the old address reaches the pool", func(t *testing.T) {
			accrued, err := k.AccumulateMemberStakeRevenue(ctx, target, math.NewInt(100*dreamUnit))
			require.NoError(t, err)
			require.True(t, accrued.IsPositive())
			pool, err := k.GetMemberStakePool(ctx, targetNew)
			require.NoError(t, err)
			require.True(t, pool.AccRewardPerShare.IsPositive())
			require.False(t, phantom())
		}},
		{"a partial unstake shrinks the real pool", func(t *testing.T) {
			require.NoError(t, k.RemoveStake(ctx, id, staker, math.NewInt(10*dreamUnit)))
			require.Equal(t, math.NewInt(30*dreamUnit), poolTotal(targetNew))
			require.False(t, phantom(), "no pool is created under the tombstone")
		}},
		{"reconciliation keeps the real pool", func(t *testing.T) {
			require.NoError(t, k.ReconcileStakePoolTotals(ctx))
			require.Equal(t, math.NewInt(30*dreamUnit), poolTotal(targetNew))
			require.False(t, phantom())
		}},
		{"a new stake cannot name the tombstone", func(t *testing.T) {
			_, err := k.CreateStake(ctx, sf.creator, types.StakeTargetType_STAKE_TARGET_MEMBER, 0, target.String(), amount)
			require.ErrorIs(t, err, types.ErrStakeTargetTombstoned)
			_, err = k.CreateStake(ctx, sf.creator, types.StakeTargetType_STAKE_TARGET_MEMBER, 0, targetNew.String(), amount)
			require.NoError(t, err)
			require.Equal(t, math.NewInt(70*dreamUnit), poolTotal(targetNew))
		}},
	}
	for _, step := range steps {
		t.Run(step.name, step.run)
	}
}

// H5. Zeroing the inviter closes the invitation stakes it still holds, so a
// zeroing that is later overturned cannot leave an invitation that settles
// against whatever the member locks afterwards.
func TestZeroedInviterHeldStakeIsClosedAndStaysClosedAfterAnOverturn(t *testing.T) {
	tests := []struct {
		name string
		// settle is what later tries to settle the invitation.
		settle func(t *testing.T, f *fixture, inv types.Invitation)
	}{
		{"invitee zeroed after the overturn", func(t *testing.T, f *fixture, _ types.Invitation) {
			require.NoError(t, f.keeper.ZeroMember(f.ctx, stakeInvitee, "test"))
		}},
		{"invitee promoted after the overturn", func(t *testing.T, f *fixture, _ types.Invitation) {
			params, err := f.keeper.Params.Get(f.ctx)
			require.NoError(t, err)
			qualifyForProvisional(t, f, params.TrustLevelConfig.ProvisionalMinInterims, 0)
			require.NoError(t, f.keeper.UpdateTrustLevel(f.ctx, stakeInvitee))
		}},
		{"window closes after the overturn", func(t *testing.T, f *fixture, inv types.Invitation) {
			params, err := f.keeper.Params.Get(f.ctx)
			require.NoError(t, err)
			f.ctx = f.ctx.WithBlockHeight((inv.AccountabilityEndEpoch + 1) * params.EpochBlocks)
			m := inviterRecord(t, f)
			m.LastDecayEpoch = inv.AccountabilityEndEpoch + 1
			require.NoError(t, f.keeper.Member.Set(f.ctx, stakeInviter.String(), m))
			require.NoError(t, f.keeper.SweepHeldInvitationStakes(f.ctx))
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			id := acceptedInvitation(t, f)
			inv, err := f.keeper.Invitation.Get(f.ctx, id)
			require.NoError(t, err)
			require.True(t, inv.StakeHeld)

			require.NoError(t, f.keeper.ZeroMember(f.ctx, stakeInviter, "test"))

			inv, err = f.keeper.Invitation.Get(f.ctx, id)
			require.NoError(t, err)
			require.False(t, inv.StakeHeld, "zeroing closes the held stake")
			require.Equal(t, types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_INVITER_ZEROED, inv.StakeSettlement)
			require.False(t, heldIndexHas(t, f, inv))

			// The zeroing is overturned: the burned DREAM comes back liquid
			// and the member is active again (member_action_appeal.go).
			m := inviterRecord(t, f)
			m.Status = types.MemberStatus_MEMBER_STATUS_ACTIVE
			m.DreamBalance = PtrInt(math.NewInt(inviterBalance))
			m.StakedDream = PtrInt(math.ZeroInt())
			require.NoError(t, f.keeper.Member.Set(f.ctx, stakeInviter.String(), m))

			// The member locks DREAM for something else, more than the old
			// invitation stake.
			otherLock := math.NewInt(invitationStake + 50_000_000)
			require.NoError(t, f.keeper.LockDREAM(f.ctx, stakeInviter, otherLock))
			before := inviterRecord(t, f)

			tc.settle(t, f, inv)

			after := inviterRecord(t, f)
			require.Equal(t, otherLock, *after.StakedDream, "the unrelated lock is untouched")
			require.Equal(t, before.DreamBalance.String(), after.DreamBalance.String(), "nothing is burned for an invitation that was already closed")
			inv, err = f.keeper.Invitation.Get(f.ctx, id)
			require.NoError(t, err)
			require.Equal(t, types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_INVITER_ZEROED, inv.StakeSettlement)
		})
	}
}

// M6. An invitation whose stake was settled is not penalised again when the
// invitee is zeroed later inside the window; one accepted before the stake
// was held still is.
func TestSettledInvitationIsNotPenalisedAgain(t *testing.T) {
	tests := []struct {
		name string
		// prepare leaves the invitation in the state under test.
		prepare func(t *testing.T, f *fixture, inv types.Invitation)
		// wantBurn is what zeroing the invitee takes from the inviter's
		// liquid DREAM.
		wantBurn   int64
		settlement types.InvitationStakeSettlement
	}{
		{
			name: "proven, then the invitee is zeroed",
			prepare: func(t *testing.T, f *fixture, inv types.Invitation) {
				require.NoError(t, f.keeper.SettleHeldInvitationStakeProvenForTest(f.ctx, inv))
			},
			wantBurn:   0,
			settlement: types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_PROVEN,
		},
		{
			name: "accepted before the stake was held",
			prepare: func(t *testing.T, f *fixture, inv types.Invitation) {
				require.NoError(t, f.keeper.HeldInvitationStakes.Remove(f.ctx, collections.Join(inv.AccountabilityEndEpoch, inv.Id)))
				inv.StakeHeld = false
				require.NoError(t, f.keeper.Invitation.Set(f.ctx, inv.Id, inv))
				require.NoError(t, f.keeper.UnlockDREAM(f.ctx, stakeInviter, math.NewInt(invitationStake)))
			},
			wantBurn:   invitationStake,
			settlement: types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_UNSPECIFIED,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			id := acceptedInvitation(t, f)
			inv, err := f.keeper.Invitation.Get(f.ctx, id)
			require.NoError(t, err)
			tc.prepare(t, f, inv)

			before := inviterRecord(t, f)
			require.True(t, before.StakedDream.IsZero(), "nothing is locked for the invitation any more")

			require.NoError(t, f.keeper.ZeroMember(f.ctx, stakeInvitee, "test"))

			after := inviterRecord(t, f)
			require.Equal(t, before.DreamBalance.Int64()-tc.wantBurn, after.DreamBalance.Int64())
			inv, err = f.keeper.Invitation.Get(f.ctx, id)
			require.NoError(t, err)
			require.Equal(t, tc.settlement, inv.StakeSettlement)
		})
	}
}

// The held-stake sweep drops entries nothing can settle and is not starved
// by them.
func TestHeldInvitationStakeSweepDropsStaleEntries(t *testing.T) {
	f := initFixture(t)
	id := acceptedInvitation(t, f)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	inv, err := f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)

	// More stale entries, all due before the real one, than one sweep
	// settles: entries with no invitation behind them, and one for an
	// invitation that is no longer held.
	settled := types.Invitation{
		Id: 9_000, Inviter: stakeInviter.String(), InviteeAddress: sdk.AccAddress([]byte("stale-invitee----")).String(),
		StakedDream: PtrInt(math.NewInt(invitationStake)), Status: types.InvitationStatus_INVITATION_STATUS_ACCEPTED,
		AccountabilityEndEpoch: 1,
	}
	require.NoError(t, f.keeper.Invitation.Set(f.ctx, settled.Id, settled))
	require.NoError(t, f.keeper.HeldInvitationStakes.Set(f.ctx, collections.Join(int64(1), settled.Id)))
	stale := keeper.MaxHeldStakeSettlementsPerEpochForTest + 10
	for i := 0; i < stale; i++ {
		require.NoError(t, f.keeper.HeldInvitationStakes.Set(f.ctx, collections.Join(int64(1), uint64(10_000+i))))
	}

	f.ctx = f.ctx.WithBlockHeight((inv.AccountabilityEndEpoch + 1) * params.EpochBlocks)
	m := inviterRecord(t, f)
	m.LastDecayEpoch = inv.AccountabilityEndEpoch + 1
	require.NoError(t, f.keeper.Member.Set(f.ctx, stakeInviter.String(), m))
	require.NoError(t, f.keeper.SweepHeldInvitationStakes(f.ctx))

	left := 0
	require.NoError(t, f.keeper.HeldInvitationStakes.Walk(f.ctx, nil, func(collections.Pair[int64, uint64]) (bool, error) {
		left++
		return false, nil
	}))
	require.Zero(t, left, "stale entries are dropped and the real one behind them is settled in the same sweep")
	inv, err = f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	require.False(t, inv.StakeHeld)
	require.Equal(t, types.InvitationStakeSettlement_INVITATION_STAKE_SETTLEMENT_LAPSED, inv.StakeSettlement)
}

// A PENDING invitation written before accountability_end_epoch existed gets
// a full window when it is accepted, instead of lapsing at the next epoch
// end.
func TestAcceptingAnInvitationWithoutAnEndEpochOpensAFullWindow(t *testing.T) {
	f := initFixture(t)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	f.ctx = f.ctx.WithBlockHeight(7 * params.EpochBlocks)
	require.NoError(t, f.keeper.Member.Set(f.ctx, stakeInviter.String(), types.Member{
		Address:           stakeInviter.String(),
		DreamBalance:      PtrInt(math.NewInt(inviterBalance)),
		StakedDream:       PtrInt(math.ZeroInt()),
		LifetimeEarned:    PtrInt(math.ZeroInt()),
		LifetimeBurned:    PtrInt(math.ZeroInt()),
		ReputationScores:  map[string]string{"backend": "100.0"},
		InvitationCredits: fullCredits(t, f),
		TrustLevel:        types.TrustLevel_TRUST_LEVEL_PROVISIONAL,
		Status:            types.MemberStatus_MEMBER_STATUS_ACTIVE,
		LastDecayEpoch:    8,
	}))
	id, err := f.keeper.CreateInvitation(f.ctx, stakeInviter, stakeInvitee, math.NewInt(invitationStake), []string{"backend"})
	require.NoError(t, err)
	inv, err := f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	inv.AccountabilityEndEpoch = 0 // as an older record carries it
	require.NoError(t, f.keeper.Invitation.Set(f.ctx, id, inv))

	require.NoError(t, f.keeper.AcceptInvitation(f.ctx, id, stakeInvitee, "CC0-1.0"))

	inv, err = f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, 7+params.InvitationAccountabilityEpochs, inv.AccountabilityEndEpoch)
	require.True(t, heldIndexHas(t, f, inv))

	// The next epoch end does not settle it.
	f.ctx = f.ctx.WithBlockHeight(8 * params.EpochBlocks)
	require.NoError(t, f.keeper.SweepHeldInvitationStakes(f.ctx))
	inv, err = f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	require.True(t, inv.StakeHeld)
	require.Equal(t, invitationStake, inviterRecord(t, f).StakedDream.Int64())
}

// M2. What members' own sponsorship adds to the figure required conviction
// is taken from is bounded; treasury SPARK counts in full.
func TestSparkEffectiveBudgetBoundsMemberSponsorship(t *testing.T) {
	params := types.DefaultParams()
	params.SparkConvictionWeight = math.LegacyNewDec(10)
	multiple := int64(types.MaxSponsorConvictionBudgetMultiple)
	tests := []struct {
		name                     string
		budget, treasury, member int64
		want                     int64
	}{
		{"no SPARK", 500, 0, 0, 500},
		{"member SPARK below the budget changes nothing", 500, 0, 40, 500},
		{"member SPARK raises the figure", 500, 0, 100, 1000},
		{"member SPARK is bounded at the multiple", 500, 0, 5000, 500 * multiple},
		{"treasury SPARK counts in full", 500, 1000, 0, 10_000},
		{"member SPARK adds nothing above what the treasury SPARK requires", 500, 1000, 5000, 10_000},
		{"both below the bound add up", 500, 60, 100, 1600},
		{"member SPARK on top of treasury SPARK stops at the bound", 500, 60, 5000, 500 * multiple},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := keeper.SparkEffectiveBudgetForTest(params,
				math.NewInt(tc.budget), math.NewInt(tc.treasury), math.NewInt(tc.member))
			require.Equal(t, tc.want, got.Int64())
		})
	}

	// A zero or unset weight leaves the DREAM budget.
	for _, w := range []math.LegacyDec{{}, math.LegacyZeroDec()} {
		params.SparkConvictionWeight = w
		require.Equal(t, int64(500), keeper.SparkEffectiveBudgetForTest(params,
			math.NewInt(500), math.NewInt(1000), math.NewInt(1000)).Int64())
	}
}

// M2 end to end: an unaffiliated member's large sponsorship on assigned work
// raises required conviction by at most sqrt(multiple).
func TestLargeMemberSponsorshipCannotPutCompletionOutOfReach(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	initID := sf.sponsorable(t) // 50 DREAM, permissionless project
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))
	init, err := k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	base := keeper.DerefDec(init.RequiredConviction)
	require.True(t, base.IsPositive())

	sf.fund(sf.phoenix, 10_000*sparkUnit)
	_, err = k.EscrowSponsorship(ctx, sf.phoenix, initID, math.NewInt(5_000*sparkUnit))
	require.NoError(t, err)

	init, err = k.GetInitiative(ctx, initID)
	require.NoError(t, err)
	raised := keeper.DerefDec(init.RequiredConviction)
	require.True(t, raised.GT(base), "sponsorship still raises scrutiny")
	// sqrt(4) = 2: at most double, with room for the square-root rounding.
	require.True(t, raised.LTE(base.MulInt64(2).Add(math.LegacyNewDecWithPrec(1, 6))),
		"required conviction %s is more than twice the unsponsored %s", raised, base)
}

// A group sponsor's refund follows the group's treasury to its parent when
// the group is deleted, before falling back to the project's council.
func TestDeletedGroupSponsorIsRefundedToItsParent(t *testing.T) {
	tests := []struct {
		name string
		// parentLive: the recorded parent is still a group policy.
		parentLive bool
	}{
		{"parent still exists", true},
		{"parent is gone too", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sf := newSparkFixture(t)
			k, ctx := sf.f.keeper, sf.f.ctx
			parent := sdk.AccAddress([]byte("spk-parent-policy"))
			sf.groups[parent.String()] = map[string]bool{}
			sf.f.commonsKeeper.GroupParentPolicyFn = func(_ context.Context, policy string) (string, bool) {
				if policy == sf.treasury.String() {
					return parent.String(), true
				}
				return "", false
			}
			sf.fund(sf.treasury, 100*sparkUnit)
			initID := sf.sponsorable(t)
			_, err := k.EscrowSponsorship(ctx, sf.treasury, initID, math.NewInt(12*sparkUnit))
			require.NoError(t, err)
			require.Equal(t, parent.String(), k.GetInitiativeSponsorship(ctx, initID).Contributions[0].RefundParent)

			delete(sf.groups, sf.treasury.String())
			if !tc.parentLive {
				delete(sf.groups, parent.String())
			}
			require.NoError(t, k.CloseInitiative(ctx, initID, "not needed"))

			council, err := sdk.AccAddressFromBech32(sf.council)
			require.NoError(t, err)
			if tc.parentLive {
				require.Equal(t, math.NewInt(12*sparkUnit), sf.bal(parent))
				require.True(t, sf.bal(council).IsZero())
			} else {
				require.True(t, sf.bal(parent).IsZero())
				require.Equal(t, math.NewInt(12*sparkUnit), sf.bal(council))
			}
			sf.requireInvariants(t)
		})
	}
}

// M11. Reserving project SPARK after the assignment turns an assignee who
// sits on the funding body self-assigned: the bond is locked then.
func TestReservingSparkAfterAssignmentLocksTheSelfAssignBond(t *testing.T) {
	tests := []struct {
		name string
		// onFunder: the assignee sits on the body that funded the SPARK.
		onFunder bool
		// dream is minted to the assignee before the reservation.
		dream    int64
		wantErr  bool
		wantBond bool
	}{
		{name: "assignee on the funding body", onFunder: true, dream: 100, wantBond: true},
		{name: "assignee on the funding body cannot cover the bond", onFunder: true, dream: -1, wantErr: true},
		{name: "unaffiliated assignee", onFunder: false, dream: 100},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sf := newSparkFixture(t)
			k, ctx := sf.f.keeper, sf.f.ctx
			sf.fund(sf.treasury, 500*sparkUnit)
			if tc.onFunder {
				sf.groups[sf.treasury.String()][sf.assignee.String()] = true
			}
			projID := sf.project(t, 1000*dreamUnit, 200*sparkUnit)
			initID := sf.initiative(t, projID, types.InitiativeTier_INITIATIVE_TIER_STANDARD, 500*dreamUnit, 0)

			// Assigned while the initiative carries no SPARK: not
			// self-assigned, no bond.
			require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))
			init, err := k.GetInitiative(ctx, initID)
			require.NoError(t, err)
			require.False(t, keeper.DerefInt(init.SelfAssignBond).IsPositive())

			m, err := k.Member.Get(ctx, sf.assignee.String())
			require.NoError(t, err)
			if tc.dream < 0 {
				m.DreamBalance = PtrInt(math.ZeroInt())
			} else {
				m.DreamBalance = PtrInt(math.NewInt(tc.dream * dreamUnit))
			}
			m.StakedDream = PtrInt(math.ZeroInt())
			require.NoError(t, k.Member.Set(ctx, sf.assignee.String(), m))

			err = k.ReserveInitiativeSpark(ctx, initID, math.NewInt(50*sparkUnit))
			init, gErr := k.GetInitiative(ctx, initID)
			require.NoError(t, gErr)
			if tc.wantErr {
				require.Error(t, err)
				require.True(t, keeper.DerefInt(init.SparkReward).IsZero(), "no SPARK is reserved without the bond")
				return
			}
			require.NoError(t, err)
			require.Equal(t, math.NewInt(50*sparkUnit), keeper.DerefInt(init.SparkReward))

			params, err := k.Params.Get(ctx)
			require.NoError(t, err)
			wantBond := math.ZeroInt()
			if tc.wantBond {
				wantBond = params.SelfAssignedBondRate.MulInt(math.NewInt(500 * dreamUnit)).TruncateInt()
				require.True(t, wantBond.IsPositive())
			}
			require.Equal(t, wantBond.String(), keeper.DerefInt(init.SelfAssignBond).String())
			m, err = k.Member.Get(ctx, sf.assignee.String())
			require.NoError(t, err)
			require.Equal(t, wantBond.String(), m.StakedDream.String(), "the bond is locked on the assignee")

			// A second reservation does not lock it twice.
			require.NoError(t, k.ReserveInitiativeSpark(ctx, initID, math.NewInt(10*sparkUnit)))
			m, err = k.Member.Get(ctx, sf.assignee.String())
			require.NoError(t, err)
			require.Equal(t, wantBond.String(), m.StakedDream.String())
		})
	}
}

// reviewSweepInitiative stores a SUBMITTED initiative that carries project
// SPARK (so the review gate applies) with the given review deadline.
func reviewSweepInitiative(t *testing.T, k keeper.Keeper, ctx sdk.Context, id, projectID uint64, deadline int64) {
	t.Helper()
	init := types.Initiative{
		Id: id, ProjectId: projectID, Status: types.InitiativeStatus_INITIATIVE_STATUS_SUBMITTED,
		Budget: PtrInt(math.NewInt(50 * dreamUnit)), SparkReward: PtrInt(math.NewInt(sparkUnit)),
		ReviewDeadline: deadline, ReviewRound: 1,
		Tier: types.InitiativeTier_INITIATIVE_TIER_APPRENTICE,
	}
	require.NoError(t, k.Initiative.Set(ctx, id, init))
	require.NoError(t, k.AddInitiativeToStatusIndex(ctx, init))
}

// M12. The review-deadline sweep reads a bounded number of initiatives per
// block and reaches the rest on the following blocks.
func TestReviewDeadlineSweepIsBoundedAndReachesEveryInitiative(t *testing.T) {
	sf := newSparkFixture(t)
	k := sf.f.keeper
	sf.fund(sf.treasury, 500*sparkUnit)
	projID := sf.project(t, 1000*dreamUnit, 200*sparkUnit)
	params, err := k.Params.Get(sf.f.ctx)
	require.NoError(t, err)
	now := int64(1_000)
	ctx := sf.f.ctx.WithBlockHeight(now)

	// More SUBMITTED initiatives than one block reads. Only the last one is
	// past its deadline; the others are still inside their window.
	total := keeper.MaxReviewSweepVisitsPerBlockForTest + 20
	const firstID = uint64(5_000)
	for i := 0; i < total; i++ {
		deadline := now + 10_000
		if i == total-1 {
			deadline = now - 1
		}
		reviewSweepInitiative(t, k, ctx, firstID+uint64(i), projID, deadline)
	}
	dueID := firstID + uint64(total-1)
	escalated := func(ctx sdk.Context) bool {
		has, err := k.EscalatedReviews.Has(ctx, dueID)
		require.NoError(t, err)
		return has
	}

	require.NoError(t, k.SweepReviewDeadlines(ctx))
	require.False(t, escalated(ctx), "the first block reads only its share")
	cursor, err := k.ReviewSweepCursors.Get(ctx, int32(types.InitiativeStatus_INITIATIVE_STATUS_SUBMITTED))
	require.NoError(t, err)
	require.Equal(t, firstID+uint64(keeper.MaxReviewSweepVisitsPerBlockForTest-1), cursor, "the sweep resumes after the last initiative it read")

	next := ctx.WithBlockHeight(now + 1)
	require.NoError(t, k.SweepReviewDeadlines(next))
	require.True(t, escalated(next), "the next block reaches the rest")
	cursor, err = k.ReviewSweepCursors.Get(next, int32(types.InitiativeStatus_INITIATIVE_STATUS_SUBMITTED))
	require.NoError(t, err)
	require.Zero(t, cursor, "after the end the sweep starts over")
	init, err := k.GetInitiative(next, dueID)
	require.NoError(t, err)
	require.Equal(t, now+1+params.DefaultReviewPeriodEpochs*params.EpochBlocks, init.ReviewDeadline, "the committee gets its own window")

	// The escalation-timeout pass is bounded the same way: with more
	// escalated reviews than one block reads, each is still resolved.
	for i := 0; i < total-1; i++ {
		require.NoError(t, k.EscalatedReviews.Set(next, firstID+uint64(i)))
	}
	later := next.WithBlockHeight(init.ReviewDeadline + 20_000) // past every deadline
	remaining := func(ctx sdk.Context) int {
		n := 0
		require.NoError(t, k.EscalatedReviews.Walk(ctx, nil, func(uint64) (bool, error) {
			n++
			return false, nil
		}))
		return n
	}
	require.Equal(t, total, remaining(later))
	blocks := 0
	for remaining(later) > 0 {
		blocks++
		require.LessOrEqual(t, blocks, total, "the sweep must make progress every block")
		before := remaining(later)
		require.NoError(t, k.SweepReviewDeadlines(later))
		require.LessOrEqual(t, before-remaining(later), keeper.MaxReviewEscalationsPerBlockForTest,
			"at most the per-block cap is resolved in one block")
		later = later.WithBlockHeight(later.BlockHeight() + 1)
	}
	require.Greater(t, blocks, 1, "the work was spread over several blocks")
}

// M13. The migration credits reviewed or externally assigned initiatives
// completed before the counter existed.
func TestBackfillVerifiedInitiativeCounts(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	projID, err := k.CreateProject(ctx, sf.creator, "Open", "D", []string{"tag"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical", math.ZeroInt(), math.ZeroInt(), true)
	require.NoError(t, err)

	oldKey := sdk.AccAddress([]byte("bf-assignee-old--"))
	newKey := sdk.AccAddress([]byte("bf-assignee-new--"))
	mkReviewMember(t, k, ctx, oldKey, "500.0")
	gone := sdk.AccAddress([]byte("bf-not-a-member--"))

	completed := func(id uint64, creator, assignee sdk.AccAddress, approvingReview bool, status types.InitiativeStatus) {
		init := types.Initiative{
			Id: id, ProjectId: projID, Status: status, Creator: creator.String(), Assignee: assignee.String(),
			Budget: PtrInt(math.NewInt(50 * dreamUnit)), ReviewRound: 1,
		}
		require.NoError(t, k.Initiative.Set(ctx, id, init))
		require.NoError(t, k.AddInitiativeToStatusIndex(ctx, init))
		if approvingReview {
			require.NoError(t, k.InitiativeReview.Set(ctx, collections.Join3(id, uint32(1), sf.aurora.String()),
				types.InitiativeReview{InitiativeId: id, Round: 1, Reviewer: sf.aurora.String(), Approved: true}))
		}
	}
	done := types.InitiativeStatus_INITIATIVE_STATUS_COMPLETED
	// The project creator (sf.creator) taking work under their own project
	// is self-assigned.
	completed(7_001, sf.phoenix, sf.assignee, false, done)                                          // externally assigned: counts
	completed(7_002, sf.assignee, sf.assignee, false, done)                                         // self-assigned, unreviewed: does not
	completed(7_003, sf.assignee, sf.assignee, true, done)                                          // self-assigned, approved: counts
	completed(7_004, sf.phoenix, sf.creator, false, done)                                           // project creator, unreviewed: does not
	completed(7_005, sf.phoenix, sf.assignee, false, types.InitiativeStatus_INITIATIVE_STATUS_OPEN) // not completed: does not
	completed(7_006, sf.phoenix, oldKey, false, done)                                               // assignee migrated since: counts for the new key
	completed(7_007, sf.phoenix, gone, false, done)                                                 // assignee is no longer a member: skipped
	migrateMemberForTest(t, k, ctx, oldKey, newKey)

	setCompleted := func(addr sdk.AccAddress, n uint32) {
		m, err := k.Member.Get(ctx, addr.String())
		require.NoError(t, err)
		m.CompletedInitiativesCount = n
		require.NoError(t, k.Member.Set(ctx, addr.String(), m))
	}
	setCompleted(sf.assignee, 3)
	setCompleted(sf.creator, 1)
	setCompleted(newKey, 1)

	tests := []struct {
		name string
		addr sdk.AccAddress
		want uint32
	}{
		{"externally assigned and reviewed work is credited", sf.assignee, 2},
		{"unreviewed self-assigned work is not", sf.creator, 0},
		{"a migrated assignee is credited at the new address", newKey, 1},
		{"a member with no completed work is untouched", sf.phoenix, 0},
	}
	for round := 0; round < 2; round++ { // running it again changes nothing
		require.NoError(t, k.BackfillVerifiedInitiativeCountsForTest(ctx))
		for _, tc := range tests {
			m, err := k.Member.Get(ctx, tc.addr.String())
			require.NoError(t, err)
			require.Equal(t, tc.want, m.CompletedVerifiedInitiativesCount, tc.name)
		}
	}

	// Never above the member's completed-initiative counter (a member zeroed
	// since had it reset).
	setCompleted(sf.assignee, 1)
	require.NoError(t, k.BackfillVerifiedInitiativeCountsForTest(ctx))
	m, err := k.Member.Get(ctx, sf.assignee.String())
	require.NoError(t, err)
	require.Equal(t, uint32(1), m.CompletedVerifiedInitiativesCount)
}

// Session staking: a zero or unset max_session_stake_amount disables staking
// under a session key.
func TestZeroSessionStakeCeilingDisablesSessionStaking(t *testing.T) {
	for name, ceiling := range map[string]math.Int{"zero": math.ZeroInt(), "unset": {}} {
		t.Run(name, func(t *testing.T) {
			sf := newSparkFixture(t)
			k, ctx := sf.f.keeper, sf.f.ctx
			params, err := k.Params.Get(ctx)
			require.NoError(t, err)
			params.MaxSessionStakeAmount = ceiling
			require.NoError(t, k.Params.Set(ctx, params))
			ms := keeper.NewMsgServerImpl(k)
			amount := math.NewInt(10 * dreamUnit)
			msg := &types.MsgStake{
				Staker: sf.phoenix.String(), TargetType: types.StakeTargetType_STAKE_TARGET_MEMBER,
				TargetIdentifier: sf.aurora.String(), Amount: &amount,
			}
			sessCtx := sdk.UnwrapSDKContext(ctx).WithValue(commontypes.ContextKeySessionExec, sf.phoenix.String())
			_, err = ms.Stake(sessCtx, msg)
			require.ErrorIs(t, err, types.ErrSessionStakeCapExceeded)
			// The main key is not affected.
			_, err = ms.Stake(ctx, msg)
			require.NoError(t, err)
		})
	}
}

// A member stake must name an active member. A pool opened on any other
// address would be overwritten when a member later migrated onto it.
func TestMemberStakeNeedsAnActiveMemberTarget(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	amount := math.NewInt(10 * dreamUnit)

	stranger := sdk.AccAddress([]byte("spk-stranger-----"))
	zeroed := sdk.AccAddress([]byte("spk-zeroed-------"))
	require.NoError(t, k.Member.Set(ctx, zeroed.String(), types.Member{
		Address:        zeroed.String(),
		Status:         types.MemberStatus_MEMBER_STATUS_ZEROED,
		DreamBalance:   keeper.PtrInt(math.ZeroInt()),
		StakedDream:    keeper.PtrInt(math.ZeroInt()),
		LifetimeEarned: keeper.PtrInt(math.ZeroInt()),
		LifetimeBurned: keeper.PtrInt(math.ZeroInt()),
	}))

	cases := []struct {
		name    string
		target  sdk.AccAddress
		wantErr error
	}{
		{"an address that is not a member", stranger, types.ErrStakeTargetNotMember},
		{"a zeroed member", zeroed, types.ErrStakeTargetNotMember},
		{"an active member", sf.aurora, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := k.CreateStake(ctx, sf.phoenix, types.StakeTargetType_STAKE_TARGET_MEMBER, 0, tc.target.String(), amount)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				has, hErr := k.MemberStakePool.Has(ctx, tc.target.String())
				require.NoError(t, hErr)
				require.False(t, has, "no pool is opened on a refused target")
				return
			}
			require.NoError(t, err)
		})
	}
}

// A pool opened on a non-member address before CreateStake refused such
// targets must not be overwritten by a migration onto that address.
func TestMigrationTargetWithStakedPoolIsNotFresh(t *testing.T) {
	sf := newSparkFixture(t)
	k, ctx := sf.f.keeper, sf.f.ctx
	from := sf.aurora

	cases := []struct {
		name    string
		staked  *math.Int
		wantErr bool
	}{
		{"no pool", nil, false},
		{"an emptied pool", ptr(math.ZeroInt()), false},
		{"a pool with stake in it", ptr(math.NewInt(5 * dreamUnit)), true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			to := sdk.AccAddress([]byte{'s', 'p', 'k', '-', 'f', 'r', 'e', 's', 'h', '-', 't', 'o', '-', '-', '-', '-', byte('0' + i)})
			if tc.staked != nil {
				require.NoError(t, k.MemberStakePool.Set(ctx, to.String(), types.MemberStakePool{
					Member:            to.String(),
					TotalStaked:       *tc.staked,
					PendingRevenue:    math.ZeroInt(),
					AccRewardPerShare: math.LegacyZeroDec(),
				}))
			}
			err := k.CheckTargetFreshForTest(ctx, from.String(), to.String())
			if tc.wantErr {
				require.ErrorIs(t, err, types.ErrMigrationTargetNotFresh)
				return
			}
			require.NoError(t, err)
		})
	}
}

func ptr[T any](v T) *T { return &v }
