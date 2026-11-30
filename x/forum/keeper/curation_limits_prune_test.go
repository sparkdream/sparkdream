package keeper_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"github.com/stretchr/testify/require"
)

// pruneSeasonKeeper is a season keeper that only reports the season number.
type pruneSeasonKeeper struct{ season uint64 }

func (pruneSeasonKeeper) OnForumReplyReceived(context.Context, string, string, uint64) error {
	return nil
}

func (pruneSeasonKeeper) OnForumPostMarkedHelpful(context.Context, string, string, uint64, bool) error {
	return nil
}

func (p pruneSeasonKeeper) GetCurrentSeasonNumber(context.Context) (uint64, error) {
	return p.season, nil
}

// The EndBlocker pass drops the counts of finished seasons and the pair
// cooldowns that have run out, a capped batch per block, and keeps every
// record that still decides a reward.
func TestPruneCurationLimits(t *testing.T) {
	const day = int64(86400)
	const curEpoch = int64(100)
	const cooldown = uint64(7)
	const stalePairs, liveSeasonEntries, staleSeasonEntries = 60, 3, 40

	f := initFixture(t)
	f.ctx = f.sdkCtx().WithBlockTime(time.Unix(curEpoch*day, 0))
	f.keeper.SetSeasonKeeper(pruneSeasonKeeper{season: 2})

	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.CurationReciprocalCooldownEpochs = cooldown
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	// Pairs: 60 whose cooldown ran out (the boundary epoch included), and
	// three still inside it, spread through the key order.
	for i := 0; i < stalePairs; i++ {
		epoch := curEpoch - int64(cooldown) - int64(i%3)
		require.NoError(t, f.keeper.CurationPairCooldown.Set(f.ctx,
			collections.Join(fmt.Sprintf("member-%03d", i), "zenith"), epoch))
	}
	live := []collections.Pair[string, string]{
		collections.Join("member-000", "aurora"),
		collections.Join("member-030x", "aurora"),
		collections.Join("member-999", "aurora"),
	}
	for i, key := range live {
		require.NoError(t, f.keeper.CurationPairCooldown.Set(f.ctx, key, curEpoch-int64(i)))
	}
	// Season counts: seasons 0 and 1 are over, season 2 is current.
	for i := 0; i < staleSeasonEntries; i++ {
		require.NoError(t, f.keeper.CurationSeasonCount.Set(f.ctx,
			collections.Join(uint64(i%2), fmt.Sprintf("member-%03d", i)), 1))
	}
	for i := 0; i < liveSeasonEntries; i++ {
		require.NoError(t, f.keeper.CurationSeasonCount.Set(f.ctx,
			collections.Join(uint64(2), fmt.Sprintf("member-%03d", i)), uint32(i+1)))
	}

	count := func() (pairs, seasons int) {
		require.NoError(t, f.keeper.CurationPairCooldown.Walk(f.ctx, nil,
			func(collections.Pair[string, string], int64) (bool, error) { pairs++; return false, nil }))
		require.NoError(t, f.keeper.CurationSeasonCount.Walk(f.ctx, nil,
			func(collections.Pair[uint64, string], uint32) (bool, error) { seasons++; return false, nil }))
		return pairs, seasons
	}

	// One pass is capped: it cannot have removed everything.
	require.NoError(t, f.keeper.PruneCurationLimits(f.ctx, curEpoch*day))
	pairs, seasons := count()
	require.Greater(t, pairs, len(live))
	require.Greater(t, seasons, liveSeasonEntries)
	require.GreaterOrEqual(t, pairs, stalePairs+len(live)-25)
	require.GreaterOrEqual(t, seasons, staleSeasonEntries+liveSeasonEntries-25)

	for i := 0; i < 10; i++ {
		require.NoError(t, f.keeper.PruneCurationLimits(f.ctx, curEpoch*day))
	}
	pairs, seasons = count()
	require.Equal(t, len(live), pairs, "only the pairs still in cooldown remain")
	require.Equal(t, liveSeasonEntries, seasons, "only the current season's counts remain")
	for i, key := range live {
		epoch, gErr := f.keeper.CurationPairCooldown.Get(f.ctx, key)
		require.NoError(t, gErr)
		require.Equal(t, curEpoch-int64(i), epoch)
	}
	for i := 0; i < liveSeasonEntries; i++ {
		n, gErr := f.keeper.CurationSeasonCount.Get(f.ctx, collections.Join(uint64(2), fmt.Sprintf("member-%03d", i)))
		require.NoError(t, gErr)
		require.Equal(t, uint32(i+1), n)
	}

	// With the cooldown switched off no pair record is read, so all go.
	params.CurationReciprocalCooldownEpochs = 0
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	for i := 0; i < 2; i++ {
		require.NoError(t, f.keeper.PruneCurationLimits(f.ctx, curEpoch*day))
	}
	pairs, _ = count()
	require.Zero(t, pairs)
}
