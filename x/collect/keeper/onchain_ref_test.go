package keeper_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"sparkdream/x/collect/keeper"
	"sparkdream/x/collect/types"
)

// mockBlogKeeperForRef implements types.BlogKeeper for onchain ref tests.
type mockBlogKeeperForRef struct {
	hasPostFn  func(ctx context.Context, id uint64) bool
	hasReplyFn func(ctx context.Context, id uint64) bool
}

func (m *mockBlogKeeperForRef) HasPost(ctx context.Context, id uint64) bool {
	if m.hasPostFn != nil {
		return m.hasPostFn(ctx, id)
	}
	return true
}

func (m *mockBlogKeeperForRef) HasReply(ctx context.Context, id uint64) bool {
	if m.hasReplyFn != nil {
		return m.hasReplyFn(ctx, id)
	}
	return true
}

// Tests for validateOnChainReference are done indirectly through AddItem
// since validateOnChainReference is unexported.
// AddItem calls validateOnChainReference when ReferenceType is ON_CHAIN.

func TestOnChainRef_BlogPost_Exists(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)

	bk := &mockBlogKeeperForRef{
		hasPostFn: func(_ context.Context, id uint64) bool { return id == 42 },
	}
	f.keeper.SetBlogKeeper(bk)
	f.msgServer = keeper.NewMsgServerImpl(f.keeper)

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "blog-ref-item",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "blog",
			EntityType: "post",
			EntityId:   "42",
		},
	})
	require.NoError(t, err)
}

func TestOnChainRef_BlogPost_NotFound(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)

	bk := &mockBlogKeeperForRef{
		hasPostFn: func(_ context.Context, id uint64) bool { return false },
	}
	f.keeper.SetBlogKeeper(bk)
	f.msgServer = keeper.NewMsgServerImpl(f.keeper)

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "missing-ref",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "blog",
			EntityType: "post",
			EntityId:   "999",
		},
	})
	require.ErrorIs(t, err, types.ErrOnChainRefNotFound)
}

func TestOnChainRef_BlogReply_Exists(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)

	bk := &mockBlogKeeperForRef{
		hasReplyFn: func(_ context.Context, id uint64) bool { return id == 10 },
	}
	f.keeper.SetBlogKeeper(bk)
	f.msgServer = keeper.NewMsgServerImpl(f.keeper)

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "reply-ref",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "blog",
			EntityType: "reply",
			EntityId:   "10",
		},
	})
	require.NoError(t, err)
}

func TestOnChainRef_BlogReply_NotFound(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)

	bk := &mockBlogKeeperForRef{
		hasReplyFn: func(_ context.Context, id uint64) bool { return false },
	}
	f.keeper.SetBlogKeeper(bk)
	f.msgServer = keeper.NewMsgServerImpl(f.keeper)

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "missing-reply-ref",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "blog",
			EntityType: "reply",
			EntityId:   "55",
		},
	})
	require.ErrorIs(t, err, types.ErrOnChainRefNotFound)
}

func TestOnChainRef_Blog_InvalidEntityType(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)

	bk := &mockBlogKeeperForRef{}
	f.keeper.SetBlogKeeper(bk)
	f.msgServer = keeper.NewMsgServerImpl(f.keeper)

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "bad-entity-type",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "blog",
			EntityType: "comment", // invalid for blog
			EntityId:   "1",
		},
	})
	require.ErrorIs(t, err, types.ErrInvalidOnChainRef)
}

func TestOnChainRef_Blog_InvalidEntityId(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)

	bk := &mockBlogKeeperForRef{}
	f.keeper.SetBlogKeeper(bk)
	f.msgServer = keeper.NewMsgServerImpl(f.keeper)

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "bad-id",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "blog",
			EntityType: "post",
			EntityId:   "not_a_number",
		},
	})
	require.ErrorIs(t, err, types.ErrInvalidOnChainRef)
}

func TestOnChainRef_Blog_NilKeeper(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	// Do NOT set blog keeper - leave nil

	collID := f.createCollection(t, f.owner)

	// Should pass (skip validation when keeper is nil)
	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "nil-blog-keeper",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "blog",
			EntityType: "post",
			EntityId:   "42",
		},
	})
	require.NoError(t, err)
}

func TestOnChainRef_ForumPost_Exists(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	// forumKeeper is already set in initTestFixture; HasPost returns true by default

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "forum-ref",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "forum",
			EntityType: "post",
			EntityId:   "1",
		},
	})
	require.NoError(t, err)
}

func TestOnChainRef_ForumReply_Exists(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "forum-reply-ref",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "forum",
			EntityType: "reply",
			EntityId:   "1",
		},
	})
	require.NoError(t, err)
}

func TestOnChainRef_Forum_InvalidEntityType(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "bad-forum-entity",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "forum",
			EntityType: "thread", // invalid
			EntityId:   "1",
		},
	})
	require.ErrorIs(t, err, types.ErrInvalidOnChainRef)
}

func TestOnChainRef_Forum_InvalidEntityId(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)

	collID := f.createCollection(t, f.owner)

	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "bad-forum-id",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain: &types.OnChainReference{
			Module:     "forum",
			EntityType: "post",
			EntityId:   "abc",
		},
	})
	require.ErrorIs(t, err, types.ErrInvalidOnChainRef)
}

// fakeContentSource answers for one kind of reference in tests.
type fakeContentSource map[uint64]bool

func (s fakeContentSource) IDCount() int { return 1 }

func (s fakeContentSource) ContentVisible(_ context.Context, ids []uint64) bool {
	return len(ids) == 1 && s[ids[0]]
}

func (f *testFixture) addOnChainItem(collID uint64, module, entityType, entityID string) error {
	_, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:       f.owner,
		CollectionId:  collID,
		Title:         "on-chain-ref",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
		OnChain:       &types.OnChainReference{Module: module, EntityType: entityType, EntityId: entityID},
	})
	return err
}

// A kind nobody answers for is not on-chain content the chain can check:
// it is refused, and so is anything outside the shared spelling.
func TestOnChainRef_UnknownKindAndSpelling(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	collID := f.createCollection(t, f.owner)

	for _, ref := range [][3]string{
		{"custom_module", "widget", "123"}, // not a lower-case name
		{"widgets", "widget", "123"},       // well spelled, but no such kind
		{"blog", "post", "042"},            // non-canonical id
		{"blog", "post", "+42"},
		{"Blog", "post", "42"},
		{"blog", "post", ""},
		{"blog", "post", "4/2"}, // blog/post takes one id
	} {
		require.ErrorIs(t, f.addOnChainItem(collID, ref[0], ref[1], ref[2]), types.ErrInvalidOnChainRef, ref)
	}
}

// A wired ContentSource decides for its kind: the content must be there and
// shown, whatever the legacy keepers would say.
func TestOnChainRef_ContentSource(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	f.keeper.SetContentSource("rep/initiative", fakeContentSource{5: true})
	// The source wins over the blog keeper for a kind both know.
	f.keeper.SetBlogKeeper(&mockBlogKeeperForRef{})
	f.keeper.SetContentSource("blog/post", fakeContentSource{7: true})
	f.msgServer = keeper.NewMsgServerImpl(f.keeper)
	collID := f.createCollection(t, f.owner)

	require.NoError(t, f.addOnChainItem(collID, "rep", "initiative", "5"))
	require.ErrorIs(t, f.addOnChainItem(collID, "rep", "initiative", "6"), types.ErrOnChainRefNotFound)
	// The wrong number of ids is a malformed reference, not missing content.
	require.ErrorIs(t, f.addOnChainItem(collID, "rep", "initiative", "5/1"), types.ErrInvalidOnChainRef)
	// Each field holds its own part: an id in entity_type would be indexed
	// under another key than the same content spelled canonically.
	require.ErrorIs(t, f.addOnChainItem(collID, "rep", "initiative/5", "1"), types.ErrInvalidOnChainRef)
	require.ErrorIs(t, f.addOnChainItem(collID, "rep/initiative", "x", "5"), types.ErrInvalidOnChainRef)
	require.NoError(t, f.addOnChainItem(collID, "blog", "post", "7"))
	require.ErrorIs(t, f.addOnChainItem(collID, "blog", "post", "8"), types.ErrOnChainRefNotFound)
	// A kind without a source is still refused.
	require.ErrorIs(t, f.addOnChainItem(collID, "rep", "project", "1"), types.ErrInvalidOnChainRef)
}

// An item keeps the reference it holds through an update, even when the
// content has since been withheld; a reference that changes is checked.
func TestOnChainRef_UpdateKeepsStoredReference(t *testing.T) {
	f := initTestFixture(t)
	f.setBlockHeight(100)
	src := fakeContentSource{5: true}
	f.keeper.SetContentSource("rep/initiative", src)
	f.msgServer = keeper.NewMsgServerImpl(f.keeper)
	collID := f.createCollection(t, f.owner)

	ref := &types.OnChainReference{Module: "rep", EntityType: "initiative", EntityId: "5"}
	resp, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator: f.owner, CollectionId: collID, Title: "on-chain-ref",
		ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN, OnChain: ref,
	})
	require.NoError(t, err)
	update := func(title, entityID string) error {
		_, err := f.msgServer.UpdateItem(f.ctx, &types.MsgUpdateItem{
			Creator: f.owner, Id: resp.Id, Title: title,
			ReferenceType: types.ReferenceType_REFERENCE_TYPE_ON_CHAIN,
			OnChain:       &types.OnChainReference{Module: "rep", EntityType: "initiative", EntityId: entityID},
		})
		return err
	}

	delete(src, 5) // the content is withheld after the item was added
	require.NoError(t, update("new title", "5"))
	item, err := f.keeper.Item.Get(f.ctx, resp.Id)
	require.NoError(t, err)
	require.Equal(t, "new title", item.Title)
	require.Equal(t, ref, item.OnChain)

	require.ErrorIs(t, update("new title", "6"), types.ErrOnChainRefNotFound)
	src[6] = true
	require.NoError(t, update("new title", "6"))
	// Having moved away, the item cannot go back to withheld content.
	require.ErrorIs(t, update("new title", "5"), types.ErrOnChainRefNotFound)
}
