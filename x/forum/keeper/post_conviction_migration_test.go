package keeper_test

import (
	"errors"
	"testing"

	"cosmossdk.io/math"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"
)

// The v3 migration returns every post conviction stake that still holds its
// lock, carries the reputation each stake credited into x/rep's per-content
// record, takes it back at once for posts whose hide already stood, and
// leaves nothing of the mechanism in the store.
func TestMigratePostConvictionStakes(t *testing.T) {
	f := initFixture(t)
	f.at(reviewNow)
	cat := f.createTestCategory(t, "retire")
	live := f.createTestPost(t, testCreator, 0, cat.CategoryId)
	hidden := f.createTestPost(t, testCreator, 0, cat.CategoryId)
	anon := f.createTestPost(t, testCreator, 0, cat.CategoryId)
	anon.Author = authtypes.NewModuleAddress("shield").String()
	require.NoError(t, f.keeper.Post.Set(f.ctx, anon.PostId, anon))
	const prunedPostID = uint64(9_999) // a post already pruned, still queued for its slash

	stakes := []types.PostConvictionStake{
		// Active, lock still running: unlocked in full.
		{Id: 1, Staker: testCreator2, PostId: live.PostId, Amount: math.NewInt(50_000_000),
			StakedAt: reviewNow - 100, UnlocksAt: reviewNow + 1_000_000,
			AccruedRepPerTag: map[string]string{"go": "2.500000000000000000", "rust": "0.500000000000000000"}},
		// Active, lock expired but never released: unlocked too.
		{Id: 2, Staker: testCreator2, PostId: live.PostId, Amount: math.NewInt(10_000_000),
			StakedAt: reviewNow - 2_000_000, UnlocksAt: reviewNow - 10,
			AccruedRepPerTag: map[string]string{"go": "1.000000000000000000"}},
		// Released: the DREAM already went back, only the reputation carries over.
		{Id: 3, Staker: testCreator2, PostId: live.PostId, Amount: math.NewInt(30_000_000),
			StakedAt: reviewNow - 2_000_000, UnlocksAt: reviewNow - 10, Released: true,
			AccruedRepPerTag: map[string]string{"go": "0.250000000000000000"}},
		// On a post whose hide stood and was still being settled.
		{Id: 4, Staker: testCreator2, PostId: hidden.PostId, Amount: math.NewInt(20_000_000),
			StakedAt: reviewNow - 100, UnlocksAt: reviewNow + 1_000_000,
			AccruedRepPerTag: map[string]string{"go": "4.000000000000000000"}},
		// On a queued post that is gone: the author comes from the queue.
		{Id: 5, Staker: testCreator2, PostId: prunedPostID, Amount: math.NewInt(5_000_000),
			StakedAt: reviewNow - 100, UnlocksAt: reviewNow + 1_000_000,
			AccruedRepPerTag: map[string]string{"go": "1.000000000000000000"}},
		// On an anonymous post: nothing was ever credited, nothing to carry.
		{Id: 6, Staker: testCreator2, PostId: anon.PostId, Amount: math.NewInt(7_000_000),
			StakedAt: reviewNow - 100, UnlocksAt: reviewNow + 1_000_000},
		// A staker whose lock cannot be returned must not halt the upgrade.
		{Id: 7, Staker: testSentinel, PostId: live.PostId, Amount: math.NewInt(1_000_000),
			StakedAt: reviewNow - 100, UnlocksAt: reviewNow + 1_000_000},
		// Already slashed by a hide that stood, on the queued post: the
		// reputation it credited was taken back then, so it must not be
		// carried over (and deducted a second time).
		{Id: 8, Staker: testCreator2, PostId: hidden.PostId, Amount: math.ZeroInt(),
			StakedAt: reviewNow - 100, UnlocksAt: reviewNow + 1_000_000, Released: true,
			AccruedRepPerTag: map[string]string{"go": "9.000000000000000000"}},
		// Slashed, but the unlock of what was left failed back then: the
		// lock is still held and is returned now; nothing is carried over.
		{Id: 9, Staker: testCreator2, PostId: live.PostId, Amount: math.NewInt(3_000_000),
			StakedAt: reviewNow - 100, UnlocksAt: reviewNow + 1_000_000, Released: true,
			AccruedRepPerTag: map[string]string{"go": "9.000000000000000000"}},
	}
	require.NoError(t, f.keeper.SeedLegacyPostConviction(f.ctx, stakes, map[uint64]string{
		hidden.PostId: testCreator,
		prunedPostID:  testCreator,
	}, map[uint64]bool{8: true, 9: true}))
	left, err := f.keeper.LegacyPostConvictionRecords(f.ctx)
	require.NoError(t, err)
	require.NotZero(t, left)
	f.repKeeper.unlockDreamErr = map[string]error{testSentinel: errors.New("no such lock")}

	require.NoError(t, f.keeper.MigratePostConvictionStakes(f.ctx))

	// Every stake that held its lock is unlocked, in full; the released one
	// and the one that failed are not.
	unlocked := map[string]math.Int{}
	for _, call := range f.repKeeper.unlockDreamCalls {
		require.Equal(t, testCreator2, call.Addr)
		unlocked[call.Amount.String()] = call.Amount
	}
	require.Len(t, f.repKeeper.unlockDreamCalls, 6)
	for _, want := range []string{"50000000", "10000000", "20000000", "5000000", "7000000", "3000000"} {
		require.Contains(t, unlocked, want)
	}
	require.NotContains(t, unlocked, "30000000", "a released stake holds no lock")

	// The reputation each stake credited is carried over per post.
	adopted := map[uint64]math.LegacyDec{}
	for _, call := range f.repKeeper.adoptCalls {
		require.Equal(t, reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT, call.TargetType)
		require.Equal(t, testCreator, call.Author)
		sum, ok := adopted[call.TargetID]
		if !ok {
			sum = math.LegacyZeroDec()
		}
		for _, amount := range call.Amounts {
			sum = sum.Add(amount)
		}
		adopted[call.TargetID] = sum
	}
	require.True(t, math.LegacyMustNewDecFromStr("4.25").Equal(adopted[live.PostId]), "got %s", adopted[live.PostId])
	require.True(t, math.LegacyNewDec(4).Equal(adopted[hidden.PostId]))
	require.True(t, math.LegacyNewDec(1).Equal(adopted[prunedPostID]))
	require.NotContains(t, adopted, anon.PostId)

	// The posts whose hide already stood have it taken back at once.
	clawed := map[uint64]bool{}
	for _, call := range f.repKeeper.clawBackCalls {
		clawed[call.TargetID] = true
	}
	require.Equal(t, map[uint64]bool{hidden.PostId: true, prunedPostID: true}, clawed)

	left, err = f.keeper.LegacyPostConvictionRecords(f.ctx)
	require.NoError(t, err)
	require.Zero(t, left, "nothing of the mechanism is left in the store")

	// Running it again on the migrated store changes nothing.
	calls := len(f.repKeeper.unlockDreamCalls)
	require.NoError(t, f.keeper.MigratePostConvictionStakes(f.ctx))
	require.Len(t, f.repKeeper.unlockDreamCalls, calls)
}

// A reply with no tags of its own is credited under its thread root's tags;
// a post with neither reports none, and x/rep uses its untagged bucket.
func TestContentRepInfo_EffectiveTags(t *testing.T) {
	f := initFixture(t)
	f.at(reviewNow)
	cat := f.createTestCategory(t, "tags")
	root := f.createTestPost(t, testCreator, 0, cat.CategoryId)
	root.Tags = []string{"go", "testing"}
	require.NoError(t, f.keeper.Post.Set(f.ctx, root.PostId, root))
	reply := f.createTestPost(t, testCreator2, root.PostId, cat.CategoryId)
	nested := f.createTestPost(t, testCreator2, reply.PostId, cat.CategoryId)
	tagged := f.createTestPost(t, testCreator2, root.PostId, cat.CategoryId)
	tagged.Tags = []string{"rust"}
	require.NoError(t, f.keeper.Post.Set(f.ctx, tagged.PostId, tagged))
	bare := f.createTestPost(t, testCreator, 0, cat.CategoryId)

	forum := reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT
	info, err := f.keeper.ContentRepInfo(f.ctx, forum, root.PostId)
	require.NoError(t, err)
	require.Equal(t, testCreator, info.Author)
	require.Equal(t, []string{"go", "testing"}, info.Tags)
	require.True(t, info.Live)

	for _, id := range []uint64{reply.PostId, nested.PostId} {
		info, err = f.keeper.ContentRepInfo(f.ctx, forum, id)
		require.NoError(t, err)
		require.Equal(t, testCreator2, info.Author)
		require.Equal(t, []string{"go", "testing"}, info.Tags, "an untagged reply takes the root's tags")
	}

	info, err = f.keeper.ContentRepInfo(f.ctx, forum, tagged.PostId)
	require.NoError(t, err)
	require.Equal(t, []string{"rust"}, info.Tags, "a reply's own tags win")

	info, err = f.keeper.ContentRepInfo(f.ctx, forum, bare.PostId)
	require.NoError(t, err)
	require.Empty(t, info.Tags)

	// A reply is live only while its thread root is: hiding or deleting the
	// root leaves the replies ACTIVE, and they must not go on earning.
	for _, status := range []types.PostStatus{types.PostStatus_POST_STATUS_HIDDEN, types.PostStatus_POST_STATUS_DELETED} {
		root.Status = status
		require.NoError(t, f.keeper.Post.Set(f.ctx, root.PostId, root))
		for _, id := range []uint64{reply.PostId, nested.PostId, tagged.PostId} {
			info, err = f.keeper.ContentRepInfo(f.ctx, forum, id)
			require.NoError(t, err)
			require.False(t, info.Live, "reply %d under a %s root", id, status)
		}
	}
	root.Status = types.PostStatus_POST_STATUS_ACTIVE
	require.NoError(t, f.keeper.Post.Set(f.ctx, root.PostId, root))
	info, err = f.keeper.ContentRepInfo(f.ctx, forum, reply.PostId)
	require.NoError(t, err)
	require.True(t, info.Live, "live again once the root is")

	// A hidden post is not live.
	bare.Status = types.PostStatus_POST_STATUS_HIDDEN
	require.NoError(t, f.keeper.Post.Set(f.ctx, bare.PostId, bare))
	info, err = f.keeper.ContentRepInfo(f.ctx, forum, bare.PostId)
	require.NoError(t, err)
	require.False(t, info.Live)

	_, err = f.keeper.ContentRepInfo(f.ctx, forum, 424242)
	require.Error(t, err)
	_, err = f.keeper.ContentRepInfo(f.ctx, reptypes.StakeTargetType_STAKE_TARGET_BLOG_CONTENT, root.PostId)
	require.Error(t, err)
}

// An author who deletes their own post forfeits the reputation it earned.
func TestDeletePostForfeitsContentRep(t *testing.T) {
	f := initFixture(t)
	f.at(reviewNow)
	cat := f.createTestCategory(t, "forfeit")
	post := f.createTestPost(t, testCreator, 0, cat.CategoryId)

	_, err := f.msgServer.DeletePost(f.ctx, &types.MsgDeletePost{Creator: testCreator, PostId: post.PostId})
	require.NoError(t, err)
	require.Len(t, f.repKeeper.clawBackCalls, 1)
	require.Equal(t, reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT, f.repKeeper.clawBackCalls[0].TargetType)
	require.Equal(t, post.PostId, f.repKeeper.clawBackCalls[0].TargetID)
}
