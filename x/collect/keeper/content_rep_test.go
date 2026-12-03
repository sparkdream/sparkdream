package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/collect/types"
	commontypes "sparkdream/x/common/types"
	reptypes "sparkdream/x/rep/types"
)

// requireCollectionClawBack asserts the reputation of exactly this
// collection was taken back, once.
func requireCollectionClawBack(t *testing.T, f *testFixture, collID uint64) {
	t.Helper()
	require.Len(t, f.repKeeper.clawBackContentRepCalls, 1)
	call := f.repKeeper.clawBackContentRepCalls[0]
	require.Equal(t, reptypes.StakeTargetType_STAKE_TARGET_COLLECTION_CONTENT, call.targetType)
	require.Equal(t, collID, call.targetID)
}

// An unappealed hide on a collection that stands takes back the reputation
// the collection's conviction stakes earned its owner.
func TestContentRep_UnappealedHideClawsBack(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	collID := f.createCollection(t, f.owner)
	_, err := f.msgServer.HideContent(f.ctx, &types.MsgHideContent{
		Creator:    f.sentinel,
		TargetType: types.FlagTargetType_FLAG_TARGET_TYPE_COLLECTION,
		TargetId:   collID,
		ReasonCode: commontypes.ModerationReason_MODERATION_REASON_SPAM,
	})
	require.NoError(t, err)
	require.Empty(t, f.repKeeper.clawBackContentRepCalls, "a hide that may still be appealed takes nothing back")

	f.setBlockHeight(100901) // past hide_expiry_blocks
	require.NoError(t, f.keeper.PruneExpired(f.ctx))
	_, err = f.keeper.Collection.Get(f.ctx, collID)
	require.Error(t, err, "the hidden collection is deleted")
	requireCollectionClawBack(t, f, collID)
}

// A hidden collection that reaches its TTL before the hide deadline is
// deleted by the TTL prune with the hide standing: the reputation is taken
// back on that path too.
func TestContentRep_HiddenCollectionAtTTLClawsBack(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	_, hideRecordID, _ := setupEndorsedHiddenCollection(t, f, 100)
	collID := collIDOf(t, f, hideRecordID)

	f.setBlockHeight(100201) // past the TTL, before the hide deadline
	require.NoError(t, f.keeper.PruneExpired(f.ctx))
	_, err := f.keeper.Collection.Get(f.ctx, collID)
	require.Error(t, err)
	requireCollectionClawBack(t, f, collID)
}

// While a hide appeal is in flight nothing is taken back.
func TestContentRep_NoClawBackWithoutStandingHide(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	setupEndorsedHiddenAppealedCollection(t, f, 1000, 701)
	f.setBlockHeight(1101)
	require.NoError(t, f.keeper.PruneExpired(f.ctx))
	require.Empty(t, f.repKeeper.clawBackContentRepCalls, "an appealed hide has not stood")

}

// An owner who deletes a live collection forfeits the reputation it earned.
func TestContentRep_OwnerDeleteForfeits(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	collID := f.createCollection(t, f.owner)
	_, err := f.msgServer.DeleteCollection(f.ctx, &types.MsgDeleteCollection{Creator: f.owner, Id: collID})
	require.NoError(t, err)
	requireCollectionClawBack(t, f, collID)
}

// ContentRepInfo describes a collection to x/rep: owner, tags, and live only
// while ACTIVE.
func TestContentRepInfo(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	collID := f.createCollection(t, f.owner)
	coll, err := f.keeper.Collection.Get(f.ctx, collID)
	require.NoError(t, err)
	coll.Tags = []string{"art", "history"}
	require.NoError(t, f.keeper.Collection.Set(f.ctx, collID, coll))

	target := reptypes.StakeTargetType_STAKE_TARGET_COLLECTION_CONTENT
	info, err := f.keeper.ContentRepInfo(f.ctx, target, collID)
	require.NoError(t, err)
	require.Equal(t, f.owner, info.Author)
	require.Equal(t, []string{"art", "history"}, info.Tags)
	require.True(t, info.Live)

	coll.Status = types.CollectionStatus_COLLECTION_STATUS_HIDDEN
	require.NoError(t, f.keeper.Collection.Set(f.ctx, collID, coll))
	info, err = f.keeper.ContentRepInfo(f.ctx, target, collID)
	require.NoError(t, err)
	require.False(t, info.Live)

	_, err = f.keeper.ContentRepInfo(f.ctx, target, 424242)
	require.Error(t, err)
	_, err = f.keeper.ContentRepInfo(f.ctx, reptypes.StakeTargetType_STAKE_TARGET_BLOG_CONTENT, collID)
	require.Error(t, err)
}
