package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/forum/types"

	"github.com/stretchr/testify/require"
)

func TestGenesis(t *testing.T) {
	genesisState := types.GenesisState{
		Params:               types.DefaultParams(),
		PostMap:              []types.Post{{PostId: 0, MediaRulesVersion: commontypes.MediaRulesVersion}, {PostId: 1, MediaRulesVersion: commontypes.MediaRulesVersion}},
		UserRateLimitMap:     []types.UserRateLimit{{UserAddress: "addr0"}, {UserAddress: "addr1"}},
		UserReactionLimitMap: []types.UserReactionLimit{{UserAddress: "addr0"}, {UserAddress: "addr1"}},
		SentinelActivityMap:  []types.SentinelActivity{{Address: "sentinel0"}, {Address: "sentinel1"}},
		HideRecordMap:        []types.HideRecord{{PostId: 0}, {PostId: 1}},
		ThreadLockRecordMap:  []types.ThreadLockRecord{{RootId: 0}, {RootId: 1}},
		ThreadMoveRecordMap:  []types.ThreadMoveRecord{{RootId: 0}, {RootId: 1}},
		PostFlagMap:          []types.PostFlag{{PostId: 0}, {PostId: 1}},
		BountyList:           []types.Bounty{{Id: 0}, {Id: 1}},
		BountyCount:          2,
		ThreadMetadataMap:    []types.ThreadMetadata{{ThreadId: 0}, {ThreadId: 1}},
		ThreadFollowMap:      []types.ThreadFollow{{Follower: "follower0"}, {Follower: "follower1"}},
		ThreadFollowCountMap: []types.ThreadFollowCount{{ThreadId: 0}, {ThreadId: 1}},
		ArchiveMetadataMap:   []types.ArchiveMetadata{{RootId: 0}, {RootId: 1}},
	}
	f := initFixture(t)
	err := f.keeper.InitGenesis(f.ctx, genesisState)
	require.NoError(t, err)
	got, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)
	require.NotNil(t, got)

	require.EqualExportedValues(t, genesisState.Params, got.Params)
	require.EqualExportedValues(t, genesisState.PostMap, got.PostMap)
	require.EqualExportedValues(t, genesisState.UserRateLimitMap, got.UserRateLimitMap)
	require.EqualExportedValues(t, genesisState.UserReactionLimitMap, got.UserReactionLimitMap)
	require.EqualExportedValues(t, genesisState.SentinelActivityMap, got.SentinelActivityMap)
	require.EqualExportedValues(t, genesisState.HideRecordMap, got.HideRecordMap)
	require.EqualExportedValues(t, genesisState.ThreadLockRecordMap, got.ThreadLockRecordMap)
	require.EqualExportedValues(t, genesisState.ThreadMoveRecordMap, got.ThreadMoveRecordMap)
	require.EqualExportedValues(t, genesisState.PostFlagMap, got.PostFlagMap)
	require.EqualExportedValues(t, genesisState.BountyList, got.BountyList)
	require.Equal(t, genesisState.BountyCount, got.BountyCount)
	require.EqualExportedValues(t, genesisState.ThreadMetadataMap, got.ThreadMetadataMap)
	require.EqualExportedValues(t, genesisState.ThreadFollowMap, got.ThreadFollowMap)
	require.EqualExportedValues(t, genesisState.ThreadFollowCountMap, got.ThreadFollowCountMap)
	require.EqualExportedValues(t, genesisState.ArchiveMetadataMap, got.ArchiveMetadataMap)
}

// The promotion queue is hook-driven, so genesis carries it verbatim.
func TestGenesisKeepsPromotionQueue(t *testing.T) {
	f := initFixture(t)
	require.NoError(t, f.keeper.PromotionQueue.Set(f.ctx, "phoenix", 60))
	exported, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)
	require.Len(t, exported.PromotionQueue, 1)

	g := initFixture(t)
	require.NoError(t, g.keeper.InitGenesis(g.ctx, *exported))
	at, err := g.keeper.PromotionQueue.Get(g.ctx, "phoenix")
	require.NoError(t, err)
	require.Equal(t, int64(60), at)
}

// FRM-106: an in-flight tag prune survives export/import with its cursor,
// and Validate refuses a duplicated tag.
func TestGenesisKeepsTagPruneQueue(t *testing.T) {
	f := initFixture(t)
	require.NoError(t, f.keeper.TagPruneQueue.Set(f.ctx, "aurora", 42))
	exported, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)
	require.Equal(t, []types.TagPruneEntry{{Tag: "aurora", NextPostId: 42}}, exported.TagPruneQueue)
	require.NoError(t, exported.Validate())

	g := initFixture(t)
	require.NoError(t, g.keeper.InitGenesis(g.ctx, *exported))
	next, err := g.keeper.TagPruneQueue.Get(g.ctx, "aurora")
	require.NoError(t, err)
	require.Equal(t, uint64(42), next)

	dup := *exported
	dup.TagPruneQueue = append(dup.TagPruneQueue, types.TagPruneEntry{Tag: "aurora", NextPostId: 7})
	require.Error(t, dup.Validate())
}

// Import indexes still-ephemeral posts by author, but not a soft-deleted
// one: MsgDeletePost dropped its entry while the post kept its
// expiration_time for the TTL prune.
func TestGenesisSkipsDeletedEphemeralInAuthorIndex(t *testing.T) {
	f := initFixture(t)
	gs := types.DefaultGenesis()
	gs.PostMap = []types.Post{
		{PostId: 1, Author: "phoenix", ExpirationTime: 1000, Status: types.PostStatus_POST_STATUS_ACTIVE, MediaRulesVersion: commontypes.MediaRulesVersion},
		{PostId: 2, Author: "phoenix", ExpirationTime: 1000, Status: types.PostStatus_POST_STATUS_DELETED, MediaRulesVersion: commontypes.MediaRulesVersion},
	}
	require.NoError(t, f.keeper.InitGenesis(f.ctx, *gs))

	has, err := f.keeper.EphemeralByAuthor.Has(f.ctx, collections.Join("phoenix", uint64(1)))
	require.NoError(t, err)
	require.True(t, has, "active ephemeral post indexed")
	has, err = f.keeper.EphemeralByAuthor.Has(f.ctx, collections.Join("phoenix", uint64(2)))
	require.NoError(t, err)
	require.False(t, has, "deleted post not indexed")
	has, err = f.keeper.ExpirationQueue.Has(f.ctx, collections.Join(int64(1000), uint64(2)))
	require.NoError(t, err)
	require.True(t, has, "deleted post still queued for the TTL prune")
}

// A locked thread that was later soft-deleted keeps its entry in LockedRoots
// on the live chain: neither delete path unindexes it and the LockedThreads
// query filters on Locked alone. An import must rebuild that entry, or the
// imported store differs from the exported one (TestAppImportExport). The
// deleted root still leaves RootsByCategory, where DELETED is terminal.
func TestGenesisKeepsDeletedLockedRootInLockedIndex(t *testing.T) {
	f := initFixture(t)
	const categoryID = uint64(1)
	posts := []types.Post{
		{PostId: 1, CategoryId: categoryID, Locked: true, Status: types.PostStatus_POST_STATUS_DELETED, MediaRulesVersion: commontypes.MediaRulesVersion},
		{PostId: 2, CategoryId: categoryID, Locked: true, Status: types.PostStatus_POST_STATUS_ACTIVE, MediaRulesVersion: commontypes.MediaRulesVersion},
		{PostId: 3, CategoryId: categoryID, Status: types.PostStatus_POST_STATUS_ACTIVE, MediaRulesVersion: commontypes.MediaRulesVersion},
		// A locked flag on a reply is never indexed: only roots are threads.
		{PostId: 4, CategoryId: categoryID, ParentId: 2, RootId: 2, Locked: true, Status: types.PostStatus_POST_STATUS_ACTIVE, MediaRulesVersion: commontypes.MediaRulesVersion},
	}
	// The state a live chain reaches: posts 1 and 2 were locked, then post 1
	// was deleted, which took it out of the category index only.
	for _, p := range posts {
		require.NoError(t, f.keeper.Post.Set(f.ctx, p.PostId, p))
	}
	for _, id := range []uint64{1, 2} {
		require.NoError(t, f.keeper.LockedRoots.Set(f.ctx, id))
	}
	for _, id := range []uint64{2, 3} {
		require.NoError(t, f.keeper.RootsByCategory.Set(f.ctx, collections.Join(categoryID, id)))
	}

	exported, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)
	g := initFixture(t)
	require.NoError(t, g.keeper.InitGenesis(g.ctx, *exported))

	for id, want := range map[uint64]bool{1: true, 2: true, 3: false, 4: false} {
		has, err := g.keeper.LockedRoots.Has(g.ctx, id)
		require.NoError(t, err)
		require.Equal(t, want, has, "LockedRoots post %d", id)
	}
	for id, want := range map[uint64]bool{1: false, 2: true, 3: true, 4: false} {
		has, err := g.keeper.RootsByCategory.Has(g.ctx, collections.Join(categoryID, id))
		require.NoError(t, err)
		require.Equal(t, want, has, "RootsByCategory post %d", id)
	}
}
