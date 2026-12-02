package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/codec"

	"sparkdream/x/rep/types"
)

// paramsItem is rep's params item with epoch_blocks kept beside it.
//
// Rep's params are several KB and are read whole, so a lookup that needs
// only the epoch (GetCurrentEpoch: decay checks in GetMember, alias dating,
// per-epoch counters, from inside other modules' transactions) paid for all
// of them. epoch_blocks is copied into its own item on every write of the
// params, so the epoch costs one small read.
//
// Every write goes through Set and Remove here, shadowing the embedded
// item's: genesis, MsgUpdateParams, MsgUpdateOperationalParams, migrations
// and tests alike keep the copy in step without knowing it exists. The params remain
// the source of truth: the copy is derived state, never exported, rebuilt by
// InitGenesis, and checked by the epoch-blocks invariant.
type paramsItem struct {
	collections.Item[types.Params]
	epochBlocks collections.Item[int64]
}

func newParamsItem(sb *collections.SchemaBuilder, cdc codec.BinaryCodec) paramsItem {
	return paramsItem{
		Item:        collections.NewItem(sb, types.ParamsKey, "params", codec.CollValue[types.Params](cdc)),
		epochBlocks: collections.NewItem(sb, types.EpochBlocksKey, "epoch_blocks", collections.Int64Value),
	}
}

// Set writes the params and the copy of epoch_blocks.
func (p paramsItem) Set(ctx context.Context, params types.Params) error {
	if err := p.Item.Set(ctx, params); err != nil {
		return err
	}
	return p.epochBlocks.Set(ctx, params.EpochBlocks)
}

// Remove deletes the params and the copy of epoch_blocks.
func (p paramsItem) Remove(ctx context.Context) error {
	if err := p.Item.Remove(ctx); err != nil {
		return err
	}
	return p.epochBlocks.Remove(ctx)
}

// EpochBlocks returns params.epoch_blocks from its copy, or from the params
// on a store written before the copy existed (until the x/rep v3 migration).
func (p paramsItem) EpochBlocks(ctx context.Context) (int64, error) {
	eb, err := p.epochBlocks.Get(ctx)
	if err == nil {
		return eb, nil
	}
	if !errors.Is(err, collections.ErrNotFound) {
		return 0, err
	}
	params, err := p.Item.Get(ctx)
	if err != nil {
		return 0, err
	}
	return params.EpochBlocks, nil
}

// storedEpochBlocks returns the copy itself (false when absent), for the
// invariant and the migration.
func (p paramsItem) storedEpochBlocks(ctx context.Context) (int64, bool, error) {
	eb, err := p.epochBlocks.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return 0, false, nil
	}
	return eb, err == nil, err
}
