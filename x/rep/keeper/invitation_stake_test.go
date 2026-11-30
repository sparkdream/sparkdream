package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"
)

var (
	stakeInviter = sdk.AccAddress([]byte("stake_inviter"))
	stakeInvitee = sdk.AccAddress([]byte("stake_invitee"))
)

const (
	inviterBalance  = int64(1_000_000_000) // 1000 DREAM
	invitationStake = int64(100_000_000)   // 100 DREAM
)

// fullCredits is the PROVISIONAL inviter's credit count in this build. The
// inviter starts with all of them, so the first invitation costs the base
// stake in every build (the cost escalates per credit already used).
func fullCredits(t *testing.T, f *fixture) uint32 {
	t.Helper()
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	return params.TrustLevelConfig.ProvisionalInvitationCredits
}

// acceptedInvitation seeds an inviter with a full set of credits and has the
// invitee accept a 100 DREAM invitation. Returns the invitation id.
func acceptedInvitation(t *testing.T, f *fixture) uint64 {
	t.Helper()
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
	}))
	id, err := f.keeper.CreateInvitation(f.ctx, stakeInviter, stakeInvitee, math.NewInt(invitationStake), []string{"backend"})
	require.NoError(t, err)
	require.NoError(t, f.keeper.AcceptInvitation(f.ctx, id, stakeInvitee, commontypes.ChainContentLicense))
	return id
}

// qualifyForProvisional gives the invitee the reputation and the completed
// work PROVISIONAL needs, as initiatives or as interims.
func qualifyForProvisional(t *testing.T, f *fixture, initiatives, interims uint32) {
	t.Helper()
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	member, err := f.keeper.Member.Get(f.ctx, stakeInvitee.String())
	require.NoError(t, err)
	member.ReputationScores = map[string]string{"backend": params.TrustLevelConfig.ProvisionalMinRep.String()}
	member.CompletedInitiativesCount = initiatives
	member.CompletedInterimsCount = interims
	require.NoError(t, f.keeper.Member.Set(f.ctx, stakeInvitee.String(), member))
}

func inviterRecord(t *testing.T, f *fixture) types.Member {
	t.Helper()
	m, err := f.keeper.Member.Get(f.ctx, stakeInviter.String())
	require.NoError(t, err)
	return m
}

func heldIndexHas(t *testing.T, f *fixture, inv types.Invitation) bool {
	t.Helper()
	has, err := f.keeper.HeldInvitationStakes.Has(f.ctx, collections.Join(inv.AccountabilityEndEpoch, inv.Id))
	require.NoError(t, err)
	return has
}

func TestInvitationStake_HeldAtAcceptance(t *testing.T) {
	f := initFixture(t)
	id := acceptedInvitation(t, f)

	inv, err := f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	require.True(t, inv.StakeHeld)
	require.True(t, heldIndexHas(t, f, inv))

	inviter := inviterRecord(t, f)
	require.Equal(t, inviterBalance, inviter.DreamBalance.Int64(), "nothing burns at acceptance")
	require.Equal(t, invitationStake, inviter.StakedDream.Int64())
	require.Equal(t, fullCredits(t, f)-1, inviter.InvitationCredits)
}

func TestInvitationStake_ProvenInviteeReleasesStakeAndReturnsACredit(t *testing.T) {
	f := initFixture(t)
	id := acceptedInvitation(t, f)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)

	qualifyForProvisional(t, f, 0, params.TrustLevelConfig.ProvisionalMinInterims)
	require.NoError(t, f.keeper.UpdateTrustLevel(f.ctx, stakeInvitee))

	invitee, err := f.keeper.Member.Get(f.ctx, stakeInvitee.String())
	require.NoError(t, err)
	require.Equal(t, types.TrustLevel_TRUST_LEVEL_PROVISIONAL, invitee.TrustLevel)

	inviter := inviterRecord(t, f)
	require.Equal(t, inviterBalance, inviter.DreamBalance.Int64(), "a good invitation costs nothing")
	require.True(t, inviter.StakedDream.IsZero())
	require.Equal(t, fullCredits(t, f), inviter.InvitationCredits, "the credit comes back")

	inv, err := f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	require.False(t, inv.StakeHeld)
	require.False(t, heldIndexHas(t, f, inv))

	// A later promotion settles nothing twice.
	require.NoError(t, f.keeper.UpdateTrustLevel(f.ctx, stakeInvitee))
	require.Equal(t, fullCredits(t, f), inviterRecord(t, f).InvitationCredits)
}

// Completed initiatives count toward the work PROVISIONAL needs, so a
// newcomer does not depend on a committee approving interims.
func TestUpdateTrustLevel_InitiativesCountAsCompletedWork(t *testing.T) {
	f := initFixture(t)
	acceptedInvitation(t, f)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	need := params.TrustLevelConfig.ProvisionalMinInterims
	require.Positive(t, need)

	// One short, in initiatives only: still NEW.
	qualifyForProvisional(t, f, need-1, 0)
	require.NoError(t, f.keeper.UpdateTrustLevel(f.ctx, stakeInvitee))
	invitee, err := f.keeper.Member.Get(f.ctx, stakeInvitee.String())
	require.NoError(t, err)
	require.Equal(t, types.TrustLevel_TRUST_LEVEL_NEW, invitee.TrustLevel)

	// Enough, with no interim at all.
	qualifyForProvisional(t, f, need, 0)
	require.NoError(t, f.keeper.UpdateTrustLevel(f.ctx, stakeInvitee))
	invitee, err = f.keeper.Member.Get(f.ctx, stakeInvitee.String())
	require.NoError(t, err)
	require.Equal(t, types.TrustLevel_TRUST_LEVEL_PROVISIONAL, invitee.TrustLevel)
}

func TestInvitationStake_ZeroedInviteeBurnsTheWholeStake(t *testing.T) {
	f := initFixture(t)
	id := acceptedInvitation(t, f)

	// The inviter has nothing liquid to spare: the penalty still lands,
	// because it is the locked stake itself.
	inviter := inviterRecord(t, f)
	inviter.DreamBalance = PtrInt(math.NewInt(invitationStake))
	require.NoError(t, f.keeper.Member.Set(f.ctx, stakeInviter.String(), inviter))

	require.NoError(t, f.keeper.ZeroMember(f.ctx, stakeInvitee, "test"))

	inviter = inviterRecord(t, f)
	require.True(t, inviter.DreamBalance.IsZero())
	require.True(t, inviter.StakedDream.IsZero())
	require.Equal(t, invitationStake, inviter.LifetimeBurned.Int64())
	require.Equal(t, fullCredits(t, f)-1, inviter.InvitationCredits, "no credit for a failed invitee")

	inv, err := f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	require.False(t, inv.StakeHeld)
	require.False(t, heldIndexHas(t, f, inv))
}

func TestInvitationStake_LapsedWindowBurnsTheRateAndReleasesTheRest(t *testing.T) {
	f := initFixture(t)
	id := acceptedInvitation(t, f)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	inv, err := f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)

	// The last epoch of the window: still held.
	f.ctx = f.ctx.WithBlockHeight(inv.AccountabilityEndEpoch * params.EpochBlocks)
	require.NoError(t, f.keeper.SweepHeldInvitationStakes(f.ctx))
	require.Equal(t, invitationStake, inviterRecord(t, f).StakedDream.Int64())

	// The epoch after it: settled. Decay is marked as applied up to here, so
	// the balance below moves only by the settlement.
	f.ctx = f.ctx.WithBlockHeight((inv.AccountabilityEndEpoch + 1) * params.EpochBlocks)
	settled := inviterRecord(t, f)
	settled.LastDecayEpoch = inv.AccountabilityEndEpoch + 1
	require.NoError(t, f.keeper.Member.Set(f.ctx, stakeInviter.String(), settled))
	require.NoError(t, f.keeper.SweepHeldInvitationStakes(f.ctx))

	burn := params.InvitationStakeBurnRate.MulInt64(invitationStake).TruncateInt64()
	require.Positive(t, burn)
	inviter := inviterRecord(t, f)
	require.Equal(t, inviterBalance-burn, inviter.DreamBalance.Int64())
	require.True(t, inviter.StakedDream.IsZero())
	require.Equal(t, fullCredits(t, f)-1, inviter.InvitationCredits)

	inv, err = f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	require.False(t, inv.StakeHeld)
	require.False(t, heldIndexHas(t, f, inv))

	// A promotion after the window closed returns nothing more.
	qualifyForProvisional(t, f, params.TrustLevelConfig.ProvisionalMinInterims, 0)
	require.NoError(t, f.keeper.UpdateTrustLevel(f.ctx, stakeInvitee))
	require.Equal(t, inviterBalance-burn, inviterRecord(t, f).DreamBalance.Int64())
	require.Equal(t, fullCredits(t, f)-1, inviterRecord(t, f).InvitationCredits)
}

// Zeroing an inviter burns every lock with the balance. The invitee's
// promotion must still go through and close the invitation.
func TestInvitationStake_ZeroedInviterDoesNotBlockTheInvitee(t *testing.T) {
	f := initFixture(t)
	id := acceptedInvitation(t, f)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)

	require.NoError(t, f.keeper.ZeroMember(f.ctx, stakeInviter, "test"))

	qualifyForProvisional(t, f, params.TrustLevelConfig.ProvisionalMinInterims, 0)
	require.NoError(t, f.keeper.UpdateTrustLevel(f.ctx, stakeInvitee))
	invitee, err := f.keeper.Member.Get(f.ctx, stakeInvitee.String())
	require.NoError(t, err)
	require.Equal(t, types.TrustLevel_TRUST_LEVEL_PROVISIONAL, invitee.TrustLevel)

	inv, err := f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	require.False(t, inv.StakeHeld)
	inviter := inviterRecord(t, f)
	require.True(t, inviter.DreamBalance.IsZero())
	require.Zero(t, inviter.InvitationCredits)
}

// An invitation accepted before stakes were held has nothing locked: its
// stake was settled at acceptance, so a promotion returns neither DREAM nor
// a credit.
func TestInvitationStake_InvitationAcceptedBeforeTheRuleIsLeftAlone(t *testing.T) {
	f := initFixture(t)
	id := acceptedInvitation(t, f)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)

	// Rewrite the record as the old rule left it.
	inv, err := f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)
	require.NoError(t, f.keeper.HeldInvitationStakes.Remove(f.ctx, collections.Join(inv.AccountabilityEndEpoch, inv.Id)))
	inv.StakeHeld = false
	require.NoError(t, f.keeper.Invitation.Set(f.ctx, id, inv))
	require.NoError(t, f.keeper.UnlockDREAM(f.ctx, stakeInviter, math.NewInt(invitationStake)))

	qualifyForProvisional(t, f, params.TrustLevelConfig.ProvisionalMinInterims, 0)
	require.NoError(t, f.keeper.UpdateTrustLevel(f.ctx, stakeInvitee))

	inviter := inviterRecord(t, f)
	require.Equal(t, inviterBalance, inviter.DreamBalance.Int64())
	require.Equal(t, fullCredits(t, f)-1, inviter.InvitationCredits)
}

func TestInvitationStake_GenesisRoundTripKeepsTheHeldIndex(t *testing.T) {
	f := initFixture(t)
	id := acceptedInvitation(t, f)
	inv, err := f.keeper.Invitation.Get(f.ctx, id)
	require.NoError(t, err)

	exported, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)

	fresh := initFixture(t)
	require.NoError(t, fresh.keeper.InitGenesis(fresh.ctx, *exported))
	require.True(t, heldIndexHas(t, fresh, inv))
}

// The upgrade moves a network still on the old 10% default to the new one and
// leaves a rate governance chose alone.
func TestMigrate_InvitationStakeBurnRateFollowsTheDefault(t *testing.T) {
	newDefault := types.DefaultParams().InvitationStakeBurnRate
	require.Equal(t, math.LegacyNewDecWithPrec(15, 2), newDefault)

	for _, tc := range []struct {
		name   string
		stored math.LegacyDec
		want   math.LegacyDec
	}{
		{"old default follows", math.LegacyNewDecWithPrec(10, 2), newDefault},
		{"a governance value stays", math.LegacyNewDecWithPrec(25, 2), math.LegacyNewDecWithPrec(25, 2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			params, err := f.keeper.Params.Get(f.ctx)
			require.NoError(t, err)
			params.InvitationStakeBurnRate = tc.stored
			require.NoError(t, f.keeper.Params.Set(f.ctx, params))

			require.NoError(t, f.keeper.MigrateReviewerBondLimits(f.ctx))

			got, err := f.keeper.Params.Get(f.ctx)
			require.NoError(t, err)
			require.True(t, tc.want.Equal(got.InvitationStakeBurnRate), got.InvitationStakeBurnRate.String())
		})
	}
}

// The burn rate is governance only: an operational-params update carries no
// such field and leaves the stored rate as it was.
func TestInvitationStakeBurnRate_IsNotAnOperationalParam(t *testing.T) {
	params := types.DefaultParams()
	params.InvitationStakeBurnRate = math.LegacyNewDecWithPrec(40, 2)

	merged := params.ApplyOperationalParams(types.DefaultRepOperationalParams())
	require.True(t, merged.InvitationStakeBurnRate.Equal(math.LegacyNewDecWithPrec(40, 2)))
}
