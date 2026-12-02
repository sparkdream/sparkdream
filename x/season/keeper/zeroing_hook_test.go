package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// A zeroed member's nomination support is removed, as if withdrawn: the
// nominations they backed lose the supporter, the member's held count and
// pair entries go, and support an author had traded with the member counts
// again.
func TestZeroingHookDropsNominationSupport(t *testing.T) {
	f := initBeginBlockFixture(t)
	aurora, zenith, nova := retroAddr("aurora"), retroAddr("zenith"), retroAddr("nova")
	for _, m := range []string{aurora, zenith, nova} {
		f.repKeeper.SetMember(m, 0, nil, 0)
	}
	f.keeper.SetBlogKeeper(stubBlog{authors: map[uint64]string{1: aurora, 2: zenith, 3: nova}})
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100000, Status: types.SeasonStatus_SEASON_STATUS_NOMINATION,
	}))

	// zenith and nova support aurora's post; aurora supports zenith's post,
	// which cancels against zenith's support of aurora; zenith also supports
	// nova's post.
	onAurora := nominate(t, f, "blog/post/1", zenith, nova)[0].NominationId
	traded := nominate(t, f, "blog/post/2", aurora)[0]
	require.False(t, traded.Counted, "support returned by the author does not count")
	onZenith := traded.NominationId
	onNova := nominate(t, f, "blog/post/3", zenith)[0].NominationId
	requireNominationSupportInvariant(t, f.ctx, f.keeper)

	counts := func(id uint64) (counted, total uint64) {
		nom, err := f.keeper.Nomination.Get(f.ctx, id)
		require.NoError(t, err)
		return nom.SupporterCount, nom.TotalSupporters
	}
	counted, total := counts(onAurora)
	require.Equal(t, []uint64{1, 2}, []uint64{counted, total}, "zenith's traded support does not count")
	counted, total = counts(onZenith)
	require.Equal(t, []uint64{0, 1}, []uint64{counted, total})

	f.ctx = f.ctx.WithEventManager(sdk.NewEventManager())
	hook := keeper.NewZeroingHook(&f.keeper)
	require.NoError(t, hook.AfterMemberZeroed(f.ctx, zenith, []string{zenith}))

	for _, id := range []uint64{onAurora, onNova} {
		has, err := f.keeper.NominationSupport.Has(f.ctx, collections.Join(id, zenith))
		require.NoError(t, err)
		require.False(t, has, "zenith's support of nomination %d is dropped", id)
	}
	has, err := f.keeper.NominationSupport.Has(f.ctx, collections.Join(onAurora, nova))
	require.NoError(t, err)
	require.True(t, has, "other members' support is kept")

	counted, total = counts(onAurora)
	require.Equal(t, []uint64{1, 1}, []uint64{counted, total})
	counted, total = counts(onNova)
	require.Equal(t, []uint64{0, 0}, []uint64{counted, total})
	counted, total = counts(onZenith)
	require.Equal(t, []uint64{1, 1}, []uint64{counted, total}, "aurora's support is no longer traded, so it counts")

	held, err := f.keeper.NominationCountBy.Has(f.ctx, collections.Join(uint64(1), zenith))
	require.NoError(t, err)
	require.False(t, held, "the zeroed member holds no nominations")
	paired, err := f.keeper.NominationSupportPair.Has(f.ctx, collections.Join3(uint64(1), zenith, aurora))
	require.NoError(t, err)
	require.False(t, paired)
	n := 0
	require.NoError(t, f.keeper.NominationSupport.Indexes.BySupporter.Walk(f.ctx,
		collections.NewPrefixedPairRange[string, collections.Pair[uint64, string]](zenith),
		func(string, collections.Pair[uint64, string]) (bool, error) { n++; return false, nil }))
	require.Zero(t, n, "removed support leaves the by-supporter index")
	requireNominationSupportInvariant(t, f.ctx, f.keeper)

	dropped := ""
	for _, e := range f.ctx.EventManager().Events() {
		if e.Type != "season_zeroed_stakes_dropped" {
			continue
		}
		for _, a := range e.Attributes {
			if a.Key == "nomination_support_dropped" {
				dropped = a.Value
			}
		}
	}
	require.Equal(t, "2", dropped)

	// A member with no support: nothing to drop, no event.
	f.ctx = f.ctx.WithEventManager(sdk.NewEventManager())
	require.NoError(t, hook.AfterMemberZeroed(f.ctx, retroAddr("ember"), []string{retroAddr("ember")}))
	require.Zero(t, countEvents(f.ctx, "season_zeroed_stakes_dropped"))
}

// SEA-06: the reputation reset walks x/rep's members, so a member with no
// season profile is reset too.
func TestResetReputationCoversMembersWithoutProfile(t *testing.T) {
	f := initBeginBlockFixture(t)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100, Status: types.SeasonStatus_SEASON_STATUS_ENDING,
	}))
	f.repKeeper.SetMember("cosmos1noprofile", 10, map[string]string{"tag": "40.0"}, 0)
	require.NoError(t, f.keeper.SeasonTransitionState.Set(f.ctx, types.SeasonTransitionState{
		Phase: types.TransitionPhase_TRANSITION_PHASE_RESET_REPUTATION,
	}))
	f.repKeeper.ArchiveCallCount = 0
	require.NoError(t, f.keeper.BeginBlocker(f.ctx))
	require.Contains(t, f.repKeeper.LastArchivedAddresses, "cosmos1noprofile")
}
