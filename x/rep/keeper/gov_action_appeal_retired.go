package keeper

import (
	"context"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/rep/types"
)

// OverturnOpenAppeals closes every appeal of actionType that is still
// PENDING as OVERTURNED and returns how many it closed. It is for a module
// that retires the action the appeals were filed against (x/artifact's v2
// migration: nothing is hidden any more, so every open hide appeal has what
// it asked for): the appellant gets the whole appeal bond back.
//
// The caller must have no target registered for actionType. The verdict then
// touches nobody else: no sentinel is slashed and no role outcome is
// recorded. A jury still seated on such an appeal finds it closed when it
// tallies, and its jurors are paid as usual.
//
// One appeal that cannot be closed is logged and skipped, in a cache context
// so that it leaves nothing half done; the error returned is a failed read
// of the pending queue.
func (k Keeper) OverturnOpenAppeals(ctx context.Context, actionType types.GovActionType, resolver, reason string) (int, error) {
	var ids []uint64
	if err := k.PendingGovActionAppeals.Walk(ctx, nil, func(key collections.Pair[int64, uint64]) (bool, error) {
		appeal, err := k.GovActionAppeal.Get(ctx, key.K2())
		if err != nil {
			return false, nil //nolint:nilerr // a queue entry without its record is not this pass's to repair
		}
		if appeal.ActionType == actionType && appeal.Status == types.GovAppealStatus_GOV_APPEAL_STATUS_PENDING {
			ids = append(ids, appeal.Id)
		}
		return false, nil
	}); err != nil {
		return 0, err
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	closed := 0
	for _, id := range ids {
		cacheCtx, write := sdkCtx.CacheContext()
		if err := k.applyGovActionAppealVerdict(cacheCtx, id, types.GovAppealStatus_GOV_APPEAL_STATUS_OVERTURNED, resolver, reason); err != nil {
			sdkCtx.Logger().Error("open appeal of a retired action not closed", "appeal_id", id, "action_type", actionType.String(), "err", err)
			continue
		}
		write()
		closed++
	}
	return closed, nil
}
