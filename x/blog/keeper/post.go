package keeper

import (
	"context"
	"encoding/binary"
	"fmt"

	"cosmossdk.io/store/prefix"
	"github.com/cosmos/cosmos-sdk/runtime"

	"sparkdream/x/blog/types"
	reptypes "sparkdream/x/rep/types"
)

func (k Keeper) AppendPost(ctx context.Context, post types.Post) uint64 {
	count := k.GetPostCount(ctx)
	post.Id = count
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, []byte(types.PostKey))
	appendedValue := k.cdc.MustMarshal(&post)
	store.Set(GetPostIDBytes(post.Id), appendedValue)

	// Add to creator post index
	creatorStore := prefix.NewStore(storeAdapter, []byte(types.CreatorPostKey))
	creatorKey := append([]byte(post.Creator+"/"), GetPostIDBytes(post.Id)...)
	creatorStore.Set(creatorKey, []byte{0x01})

	k.SetPostCount(ctx, count+1)
	return count
}

func (k Keeper) SetPost(ctx context.Context, post types.Post) {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, []byte(types.PostKey))
	b := k.cdc.MustMarshal(&post)
	store.Set(GetPostIDBytes(post.Id), b)
}

func (k Keeper) RemovePost(ctx context.Context, id uint64) {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, []byte(types.PostKey))
	store.Delete(GetPostIDBytes(id))
}

// GetPostCount returns the next post ID to assign. Post IDs start at 1:
// ID 0 is reserved so that zero-valued ID fields unambiguously mean "unset".
func (k Keeper) GetPostCount(ctx context.Context) uint64 {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, []byte{})
	byteKey := []byte(types.PostCountKey)
	bz := store.Get(byteKey)
	if bz == nil {
		return 1
	}
	return binary.BigEndian.Uint64(bz)
}

func GetPostIDBytes(id uint64) []byte {
	bz := make([]byte, 8)
	binary.BigEndian.PutUint64(bz, id)
	return bz
}

func (k Keeper) SetPostCount(ctx context.Context, count uint64) {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, []byte{})
	byteKey := []byte(types.PostCountKey)
	bz := make([]byte, 8)
	binary.BigEndian.PutUint64(bz, count)
	store.Set(byteKey, bz)
}

func (k Keeper) GetPost(ctx context.Context, id uint64) (val types.Post, found bool) {
	storeAdapter := runtime.KVStoreAdapter(k.storeService.OpenKVStore(ctx))
	store := prefix.NewStore(storeAdapter, []byte(types.PostKey))
	b := store.Get(GetPostIDBytes(id))
	if b == nil {
		return val, false
	}
	k.cdc.MustUnmarshal(b, &val)
	return val, true
}

// GetPostAuthor returns the creator address of the given blog post. Used by
// x/rep to resolve true authors for content self-stake prevention.
func (k Keeper) GetPostAuthor(ctx context.Context, id uint64) (string, error) {
	post, found := k.GetPost(ctx, id)
	if !found {
		return "", fmt.Errorf("blog post %d not found", id)
	}
	return post.Creator, nil
}

// GetReplyAuthor returns the creator address of the given blog reply. Used by
// x/rep to resolve the author of a STAKE_TARGET_BLOG_REPLY_CONTENT stake.
func (k Keeper) GetReplyAuthor(ctx context.Context, id uint64) (string, error) {
	reply, found := k.GetReply(ctx, id)
	if !found {
		return "", fmt.Errorf("blog reply %d not found", id)
	}
	return reply.Creator, nil
}

// ContentRepInfo describes a post or a reply to x/rep's content reputation
// (reptypes.ContentRepSource): its author, the tags the reputation is
// credited under and whether it is live. A reply carries no tags of its own
// and is credited under its post's; it is live only while its post is.
func (k Keeper) ContentRepInfo(ctx context.Context, targetType reptypes.StakeTargetType, id uint64) (reptypes.ContentRepInfo, error) {
	switch targetType {
	case reptypes.StakeTargetType_STAKE_TARGET_BLOG_CONTENT:
		post, found := k.GetPost(ctx, id)
		if !found {
			return reptypes.ContentRepInfo{}, fmt.Errorf("blog post %d not found", id)
		}
		return reptypes.ContentRepInfo{
			Author: post.Creator,
			Tags:   post.Tags,
			Live:   post.Status == types.PostStatus_POST_STATUS_ACTIVE,
		}, nil
	case reptypes.StakeTargetType_STAKE_TARGET_BLOG_REPLY_CONTENT:
		reply, found := k.GetReply(ctx, id)
		if !found {
			return reptypes.ContentRepInfo{}, fmt.Errorf("blog reply %d not found", id)
		}
		info := reptypes.ContentRepInfo{Author: reply.Creator}
		if post, ok := k.GetPost(ctx, reply.PostId); ok {
			info.Tags = post.Tags
			info.Live = reply.Status == types.ReplyStatus_REPLY_STATUS_ACTIVE &&
				post.Status == types.PostStatus_POST_STATUS_ACTIVE
		}
		return info, nil
	default:
		return reptypes.ContentRepInfo{}, fmt.Errorf("not a blog content target: %s", targetType)
	}
}
