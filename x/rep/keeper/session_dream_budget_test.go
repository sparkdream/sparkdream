package keeper_test

import (
	"testing"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
)

// Under a session key, every amount of the granter's own DREAM that an
// initiative message burns or locks counts against the key's DREAM budget:
// the permissionless creation fee, the permissionless minimum review bounty
// and the self-assignment bond. DREAM another member puts up does not.
func TestSessionDreamBudgetCountsFeeBountyAndBond(t *testing.T) {
	const big = int64(1_000_000_000_000)

	type env struct {
		k       keeper.Keeper
		ctx     sdk.Context
		granter sdk.AccAddress
		other   sdk.AccAddress
		params  types.Params
		project uint64
	}
	setup := func(t *testing.T) env {
		t.Helper()
		f := initFixture(t)
		e := env{k: f.keeper, ctx: sdk.UnwrapSDKContext(f.ctx)}
		e.granter = sdk.AccAddress([]byte("phoenix-granter-ad"))
		e.other = sdk.AccAddress([]byte("aurora-other-addr-"))
		mkFundedMember(t, e.k, e.ctx, e.granter, big)
		mkFundedMember(t, e.k, e.ctx, e.other, big)
		var err error
		e.params, err = e.k.Params.Get(e.ctx)
		require.NoError(t, err)
		e.project, err = e.k.CreateProject(e.ctx, e.granter, "Open", "Desc", []string{"tag"},
			types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical",
			math.ZeroInt(), math.ZeroInt(), true)
		require.NoError(t, err)
		return e
	}
	// session returns a context dispatched by granter's session key with a
	// DREAM budget of total (0 = no ceiling) and the tracker behind it.
	session := func(e env, granter sdk.AccAddress, total math.Int) (sdk.Context, *stubSessionBudget) {
		tracker := &stubSessionBudget{
			maxSparkPerExec: math.ZeroInt(), maxSparkTotal: math.ZeroInt(), sparkSpent: math.ZeroInt(),
			maxDreamPerExec: math.ZeroInt(), maxDreamTotal: total, dreamSpent: math.ZeroInt(),
		}
		return e.ctx.
			WithValue(commontypes.ContextKeySessionExec, granter.String()).
			WithValue(commontypes.ContextKeySessionBudget, tracker), tracker
	}
	create := func(e env, ctx sdk.Context, creator sdk.AccAddress, budget math.Int) (uint64, error) {
		return e.k.CreateInitiative(ctx, creator, e.project, "Task", "D", []string{"tag"},
			types.InitiativeTier_INITIATIVE_TIER_STANDARD,
			types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, budget)
	}

	t.Run("creation fee is debited", func(t *testing.T) {
		e := setup(t)
		fee := e.params.InitiativeCreationFeeStandard
		require.True(t, fee.IsPositive(), "the test build must charge a standard creation fee")
		ctx, tracker := session(e, e.granter, math.ZeroInt())
		_, err := create(e, ctx, e.granter, math.NewInt(1000))
		require.NoError(t, err)
		require.Equal(t, fee.String(), tracker.dreamSpent.String())
	})

	t.Run("creation fee above the budget is refused", func(t *testing.T) {
		e := setup(t)
		fee := e.params.InitiativeCreationFeeStandard
		ctx, tracker := session(e, e.granter, fee.SubRaw(1))
		_, err := create(e, ctx, e.granter, math.NewInt(1000))
		require.ErrorIs(t, err, types.ErrSessionDreamBudgetExceeded)
		require.True(t, tracker.dreamSpent.IsZero())
	})

	t.Run("minimum review bounty is debited with the fee", func(t *testing.T) {
		e := setup(t)
		budget := e.params.ReviewRequiredAboveBudget.MulRaw(2)
		bounty := e.params.PermissionlessMinReviewBountyRate.MulInt(budget).TruncateInt()
		require.True(t, bounty.IsPositive())
		fee := e.params.InitiativeCreationFeeStandard

		ctx, tracker := session(e, e.granter, math.ZeroInt())
		_, err := create(e, ctx, e.granter, budget)
		require.NoError(t, err)
		require.Equal(t, fee.Add(bounty).String(), tracker.dreamSpent.String())

		// A budget that covers the fee but not the bounty refuses the creation.
		ctx, _ = session(e, e.granter, fee.Add(bounty).SubRaw(1))
		_, err = create(e, ctx, e.granter, budget)
		require.ErrorIs(t, err, types.ErrSessionDreamBudgetExceeded)
	})

	t.Run("self-assignment bond of the granter is debited", func(t *testing.T) {
		e := setup(t)
		id, err := create(e, e.ctx, e.granter, math.NewInt(1000))
		require.NoError(t, err)
		bond := e.params.PermissionlessSelfAssignedBondRate.MulInt(math.NewInt(1000)).TruncateInt()
		require.True(t, bond.IsPositive())

		ctx, _ := session(e, e.granter, bond.SubRaw(1))
		require.ErrorIs(t, e.k.AssignInitiativeToMember(ctx, id, e.granter), types.ErrSessionDreamBudgetExceeded)

		ctx, tracker := session(e, e.granter, bond)
		require.NoError(t, e.k.AssignInitiativeToMember(ctx, id, e.granter))
		require.Equal(t, bond.String(), tracker.dreamSpent.String())
	})

	t.Run("a bond another member puts up is not debited", func(t *testing.T) {
		e := setup(t)
		// The other member authored the initiative and takes it: the bond is
		// theirs, locked while the project owner's session key assigns.
		id, err := create(e, e.ctx, e.other, math.NewInt(1000))
		require.NoError(t, err)
		ctx, tracker := session(e, e.granter, math.NewInt(1))
		require.NoError(t, e.k.AssignInitiativeToMember(ctx, id, e.other))
		require.True(t, tracker.dreamSpent.IsZero())
		initiative, err := e.k.GetInitiative(e.ctx, id)
		require.NoError(t, err)
		require.True(t, keeper.DerefInt(initiative.SelfAssignBond).IsPositive(), "the bond is still locked")
	})

	t.Run("outside a session nothing is debited", func(t *testing.T) {
		e := setup(t)
		tracker := &stubSessionBudget{
			maxSparkPerExec: math.ZeroInt(), maxSparkTotal: math.ZeroInt(), sparkSpent: math.ZeroInt(),
			maxDreamPerExec: math.ZeroInt(), maxDreamTotal: math.NewInt(1), dreamSpent: math.ZeroInt(),
		}
		// A budget consumer without the session-exec marker is ignored.
		ctx := e.ctx.WithValue(commontypes.ContextKeySessionBudget, tracker)
		id, err := create(e, ctx, e.granter, math.NewInt(1000))
		require.NoError(t, err)
		require.NoError(t, e.k.AssignInitiativeToMember(ctx, id, e.granter))
		require.True(t, tracker.dreamSpent.IsZero())
	})
}
