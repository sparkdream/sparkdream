package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// seedSupportedNomination stores nom with one support record per supporter,
// the way MsgNominate leaves them: the support records, the nominations-held
// count of each supporter, the (season, supporter, author) pair entry, the
// content-ref index, the id sequence and the two counters on the nomination
// all agree, so NominationSupportInvariant holds.
//
// A supporter equal to nom.Author is recorded as the author's own support
// (self, never counted). The helper does not model traded support (two
// members supporting each other's content); tests of that go through the
// message server.
func seedSupportedNomination(t testing.TB, ctx context.Context, k keeper.Keeper, nom types.Nomination, supporters ...string) types.Nomination {
	t.Helper()
	if nom.RewardAmount.IsNil() {
		nom.RewardAmount = math.LegacyZeroDec()
	}
	nom.TotalSupporters = 0
	nom.SupporterCount = 0
	for _, supporter := range supporters {
		self := nom.Author != "" && supporter == nom.Author
		require.NoError(t, k.NominationSupport.Set(ctx, collections.Join(nom.Id, supporter), types.NominationSupport{
			NominationId:   nom.Id,
			Supporter:      supporter,
			Author:         nom.Author,
			Season:         nom.Season,
			CreatedAtBlock: nom.CreatedAtBlock,
			Self:           self,
		}))
		heldKey := collections.Join(nom.Season, supporter)
		held, err := k.NominationCountBy.Get(ctx, heldKey)
		if err != nil {
			require.ErrorIs(t, err, collections.ErrNotFound)
		}
		require.NoError(t, k.NominationCountBy.Set(ctx, heldKey, held+1))
		nom.TotalSupporters++
		if self {
			continue
		}
		nom.SupporterCount++
		if nom.Author != "" {
			require.NoError(t, k.NominationSupportPair.Set(ctx, collections.Join3(nom.Season, supporter, nom.Author), nom.Id))
		}
	}
	require.NoError(t, k.SetNomination(ctx, nom))
	// Keep the id sequence ahead of seeded ids, so a later MsgNominate
	// opens a nomination of its own.
	next, err := k.NominationSeq.Peek(ctx)
	require.NoError(t, err)
	if next < nom.Id {
		require.NoError(t, k.NominationSeq.Set(ctx, nom.Id))
	}
	if nom.ContentRef != "" {
		require.NoError(t, k.IndexNewNominationForTest(ctx, nom))
	}
	return nom
}

// requireNominationSupportInvariant fails the test when the stored support
// records and the counters on the nominations disagree.
func requireNominationSupportInvariant(t testing.TB, ctx context.Context, k keeper.Keeper) {
	t.Helper()
	msg, broken := keeper.NominationSupportInvariant(k)(sdk.UnwrapSDKContext(ctx))
	require.False(t, broken, msg)
}

// setRetroMinSupporters sets retro_reward_min_supporters (1 in the test
// build, 3 on networks).
func setRetroMinSupporters(t *testing.T, f *beginBlockFixture, n uint32) {
	t.Helper()
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.RetroRewardMinSupporters = n
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
}

// supporterAddrs returns n distinct addresses named after prefix.
func supporterAddrs(prefix string, n int) []string {
	addrs := make([]string, n)
	for i := range addrs {
		addrs[i] = retroAddr(prefix + "-" + string(rune('a'+i)))
	}
	return addrs
}
