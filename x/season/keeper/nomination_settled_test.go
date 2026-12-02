package keeper_test

import (
	"fmt"
	"testing"

	"cosmossdk.io/collections"
	"github.com/stretchr/testify/require"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// Once a season's retro rewards are paid, its nominations are history: the
// supporters and counts the payout used are not changed by a later zeroing,
// and pruning removes them whole without leaving the store inconsistent
// between blocks.

// settle moves the fixture's season past its payout: the next season is in
// progress, so everything nominated so far belongs to a settled one.
func (sf *supportFixture) settle(t *testing.T) {
	t.Helper()
	season, err := sf.keeper.Season.Get(sf.ctx)
	require.NoError(t, err)
	season.Number++
	season.Status = types.SeasonStatus_SEASON_STATUS_ACTIVE
	require.NoError(t, sf.keeper.Season.Set(sf.ctx, season))
}

func TestZeroingLeavesSettledNominationsAlone(t *testing.T) {
	sf := newSupportFixture(t)
	a, err := sf.nominate(t, 1, post(1)) // member 1 -> member 0's post
	require.NoError(t, err)
	b, err := sf.nominate(t, 0, post(2)) // member 0 -> member 1's post: traded
	require.NoError(t, err)
	_, err = sf.nominate(t, 2, post(1))
	require.NoError(t, err)

	hook := keeper.NewZeroingHook(&sf.keeper)

	tests := []struct {
		name        string
		prepare     func()
		wantDropped bool
	}{
		{
			name: "after the payout block of the season's transition",
			prepare: func() {
				require.NoError(t, sf.keeper.SeasonTransitionState.Set(sf.ctx, types.SeasonTransitionState{
					Phase: types.TransitionPhase_TRANSITION_PHASE_SNAPSHOT,
				}))
			},
		},
		{
			name: "in a later season",
			prepare: func() {
				require.NoError(t, sf.keeper.SeasonTransitionState.Remove(sf.ctx))
				sf.settle(t)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.prepare()
			require.NoError(t, hook.AfterMemberZeroed(sf.ctx, sf.members[1], []string{sf.members[1]}))

			// Member 1's support is still on record and the counts the
			// payout used are untouched, on both sides of the trade.
			has, err := sf.keeper.NominationSupport.Has(sf.ctx, collections.Join(a.NominationId, sf.members[1]))
			require.NoError(t, err)
			require.True(t, has)
			counted, total := sf.counts(t, a.NominationId)
			require.Equal(t, uint64(1), counted)
			require.Equal(t, uint64(2), total)
			counted, total = sf.counts(t, b.NominationId)
			require.Equal(t, uint64(0), counted)
			require.Equal(t, uint64(1), total)
			sf.requireInvariant(t)
		})
	}
}

func TestZeroingBeforeThePayoutBlockStillDropsSupport(t *testing.T) {
	sf := newSupportFixture(t)
	resp, err := sf.nominate(t, 1, post(1))
	require.NoError(t, err)

	// The transition has started but its payout block has not run.
	require.NoError(t, sf.keeper.SeasonTransitionState.Set(sf.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS,
	}))
	hook := keeper.NewZeroingHook(&sf.keeper)
	require.NoError(t, hook.AfterMemberZeroed(sf.ctx, sf.members[1], []string{sf.members[1]}))

	counted, total := sf.counts(t, resp.NominationId)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(0), total)
	sf.requireInvariant(t)
}

// A nomination with more support than one block's pruning budget is removed
// over several blocks. Between them the store must still pass the invariant
// and export a genesis that validates.
func TestPruningALargeNominationStaysConsistentBetweenBlocks(t *testing.T) {
	f := initBeginBlockFixture(t)
	const supporters = 450 // more than two blocks' budget of 200
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{Number: 1, EndBlock: 1 << 40, Status: types.SeasonStatus_SEASON_STATUS_NOMINATION}))
	many := make([]string, supporters)
	for i := range many {
		many[i] = retroAddr(fmt.Sprintf("prune-%04d", i))
	}
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{Id: 1, Season: 1, ContentRef: "blog/post/1"}, many...)
	// A second nomination of the same season: the cursor resumes and
	// reaches it once the first is gone.
	seedSupportedNomination(t, f.ctx, f.keeper, types.Nomination{Id: 2, Season: 1, ContentRef: "blog/post/2"}, many[:3]...)

	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	// Far enough ahead that season 1 is past its retention.
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1 + uint64(params.SnapshotRetentionSeasons) + 1, EndBlock: 1 << 40, Status: types.SeasonStatus_SEASON_STATUS_ACTIVE,
	}))

	left := func() int {
		n := 0
		require.NoError(t, f.keeper.NominationSupport.Walk(f.ctx, nil, func(collections.Pair[uint64, string], types.NominationSupport) (bool, error) {
			n++
			return false, nil
		}))
		return n
	}

	blocks := 0
	for left() > 0 || func() bool { has, _ := f.keeper.Nomination.Has(f.ctx, 1); return has }() {
		blocks++
		require.Less(t, blocks, 20, "pruning does not finish")
		f.ctx = f.ctx.WithBlockHeight(f.ctx.BlockHeight() + 1)
		require.NoError(t, f.keeper.BeginBlocker(f.ctx))

		// Consistent at every block boundary.
		msg, broken := keeper.NominationSupportInvariant(f.keeper)(f.ctx)
		require.False(t, broken, "after block %d: %s", blocks, msg)
		exported, err := f.keeper.ExportGenesis(f.ctx)
		require.NoError(t, err)
		require.NoError(t, exported.Validate(), "after block %d", blocks)
	}
	require.Greater(t, blocks, 2, "the large nomination takes more than one block")

	for _, id := range []uint64{1, 2} {
		has, err := f.keeper.Nomination.Has(f.ctx, id)
		require.NoError(t, err)
		require.False(t, has, "nomination %d is pruned", id)
	}
}

// An upgrade applied in the middle of a transition, after the season's
// payout, gives the settled nominations their index and no support.
func TestMigrateNominationSupportLeavesASettledSeasonAlone(t *testing.T) {
	ls := newLegacyNominationState(t)
	ls.addLegacyNomination(t, 1, 3, 1, 0, post(1))
	require.NoError(t, ls.keeper.SeasonTransitionState.Set(ls.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RETURN_NOMINATION_STAKES,
	}))

	require.NoError(t, ls.keeper.MigrateNominationSupport(ls.ctx))

	counted, total := ls.counts(t, 1)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(0), total)
	id, err := ls.keeper.NominationIDByRef.Get(ls.ctx, collections.Join(uint64(3), post(1)))
	require.NoError(t, err)
	require.Equal(t, uint64(1), id)
	ls.requireInvariant(t)
}
