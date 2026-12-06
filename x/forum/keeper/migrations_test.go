package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
)

// The v1 -> v2 migration removes every RootsByCategory entry that does not
// name a stored, non-deleted root of that category, and nothing else.
func TestPruneStaleCategoryRoots(t *testing.T) {
	f := initFixture(t)
	sdkCtx := sdk.UnwrapSDKContext(f.ctx)
	index := func(cat, id uint64) {
		require.NoError(t, f.keeper.RootsByCategory.Set(f.ctx, collections.Join(cat, id)))
	}
	indexed := func(cat, id uint64) bool {
		has, err := f.keeper.RootsByCategory.Has(f.ctx, collections.Join(cat, id))
		require.NoError(t, err)
		return has
	}
	const cat, other = uint64(1), uint64(2)

	live := f.createTestPost(t, testCreator, 0, cat)
	hidden := f.createTestPost(t, testCreator, 0, cat)
	hidden.Status = types.PostStatus_POST_STATUS_HIDDEN
	require.NoError(t, f.keeper.Post.Set(f.ctx, hidden.PostId, hidden))
	deleted := f.createTestPost(t, testCreator, 0, cat)
	deleted.Status = types.PostStatus_POST_STATUS_DELETED
	require.NoError(t, f.keeper.Post.Set(f.ctx, deleted.PostId, deleted))
	reply := f.createTestPost(t, testCreator, live.PostId, cat)
	const missing = uint64(999)

	// What a v1 chain can hold: the two live roots, the deleted root a
	// reversed move put back, and (defensively) a reply, a root listed under
	// a category it is not in, and a post that no longer exists.
	index(cat, live.PostId)
	index(cat, hidden.PostId)
	index(cat, deleted.PostId)
	index(cat, reply.PostId)
	index(other, live.PostId)
	index(cat, missing)

	msg, broken := keeper.CategoryRootIndexInvariant(f.keeper)(sdkCtx)
	require.True(t, broken, msg)

	removed, err := f.keeper.PruneStaleCategoryRoots(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 4, removed)

	require.True(t, indexed(cat, live.PostId))
	require.True(t, indexed(cat, hidden.PostId), "a hidden root can come back and stays indexed")
	require.False(t, indexed(cat, deleted.PostId))
	require.False(t, indexed(cat, reply.PostId))
	require.False(t, indexed(other, live.PostId))
	require.False(t, indexed(cat, missing))

	msg, broken = keeper.CategoryRootIndexInvariant(f.keeper)(sdkCtx)
	require.False(t, broken, msg)

	// Running it again changes nothing.
	removed, err = f.keeper.PruneStaleCategoryRoots(f.ctx)
	require.NoError(t, err)
	require.Zero(t, removed)
}

// A live root missing from the index breaks the invariant too: the index
// must be what InitGenesis would rebuild.
func TestCategoryRootIndexInvariantMissingEntry(t *testing.T) {
	f := initFixture(t)
	root := f.createTestPost(t, testCreator, 0, 1)
	require.NoError(t, f.keeper.RootsByCategory.Remove(f.ctx, collections.Join(uint64(1), root.PostId)))

	msg, broken := keeper.CategoryRootIndexInvariant(f.keeper)(sdk.UnwrapSDKContext(f.ctx))
	require.True(t, broken)
	require.Contains(t, msg, "is not indexed")
}

// The v2 -> v3 migration drops pinned-index entries a genesis import would
// not rebuild: a deleted root a reversed move put back, an unpinned root, a
// root listed under another category, a post that no longer exists.
func TestPruneStalePinnedRoots(t *testing.T) {
	f := initFixture(t)
	const cat, other = uint64(1), uint64(2)
	pin := func(categoryID, postID uint64) {
		require.NoError(t, f.keeper.PostsByPinned.Set(f.ctx, collections.Join(categoryID, postID)))
	}
	pinned := func(categoryID, postID uint64) bool {
		has, err := f.keeper.PostsByPinned.Has(f.ctx, collections.Join(categoryID, postID))
		require.NoError(t, err)
		return has
	}
	root := func(isPinned bool, status types.PostStatus) uint64 {
		p := f.createTestPost(t, testCreator, 0, cat)
		p.Pinned, p.Status = isPinned, status
		require.NoError(t, f.keeper.Post.Set(f.ctx, p.PostId, p))
		return p.PostId
	}
	live := root(true, types.PostStatus_POST_STATUS_ACTIVE)
	deleted := root(true, types.PostStatus_POST_STATUS_DELETED)
	unpinned := root(false, types.PostStatus_POST_STATUS_ACTIVE)
	const missing = uint64(999)

	pin(cat, live)
	pin(cat, deleted)
	pin(cat, unpinned)
	pin(other, live)
	pin(cat, missing)

	removed, err := f.keeper.PruneStalePinnedRoots(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 4, removed)
	require.True(t, pinned(cat, live))
	require.False(t, pinned(cat, deleted))
	require.False(t, pinned(cat, unpinned))
	require.False(t, pinned(other, live))
	require.False(t, pinned(cat, missing))

	removed, err = f.keeper.PruneStalePinnedRoots(f.ctx)
	require.NoError(t, err)
	require.Zero(t, removed)
}
