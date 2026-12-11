package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/session/types"
)

// MigrateV1ToV2 admits the x/rep work and staking messages
// (types.RepWorkMsgTypes) and the x/storage worker messages
// (types.StorageWorkerMsgTypes) on a chain that started before they were
// delegable.
// The ceiling is set at genesis and no message can raise it, so the upgrade
// is the only way in. They are appended to the active list as well: a network
// that narrowed its active list never decided on these entries, and the
// Commons Operations Committee can remove them like any other.
func (k Keeper) MigrateV1ToV2(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return err
	}
	for _, added := range [][]string{types.RepWorkMsgTypes, types.StorageWorkerMsgTypes} {
		params.MaxAllowedMsgTypes = appendMissing(params.MaxAllowedMsgTypes, added)
		params.AllowedMsgTypes = appendMissing(params.AllowedMsgTypes, added)
	}
	if err := params.Validate(); err != nil {
		return err
	}
	return k.Params.Set(ctx, params)
}

// MigrateV2ToV3 admits the x/forum member poll messages
// (types.ForumPollMsgTypes), the x/forum discussion-subject messages
// (types.ForumDiscussionMsgTypes) and the x/season profile message
// (types.SeasonProfileMsgTypes), new with this release, to the ceiling and
// the active list of a running chain, as MigrateV1ToV2 did for its lists,
// and takes the messages this release removed (types.RetiredMsgTypes) off
// both. It
// also creates the missing account of every live session key's grantee,
// which grant creation now does (ensureGranteeAccount), so a key granted
// before the upgrade to an unfunded address can act too.
func (k Keeper) MigrateV2ToV3(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return err
	}
	for _, added := range [][]string{types.ForumPollMsgTypes, types.ForumDiscussionMsgTypes, types.SeasonProfileMsgTypes} {
		params.MaxAllowedMsgTypes = appendMissing(params.MaxAllowedMsgTypes, added)
		params.AllowedMsgTypes = appendMissing(params.AllowedMsgTypes, added)
	}
	params.MaxAllowedMsgTypes = without(params.MaxAllowedMsgTypes, types.RetiredMsgTypes)
	params.AllowedMsgTypes = without(params.AllowedMsgTypes, types.RetiredMsgTypes)
	if err := params.Validate(); err != nil {
		return err
	}
	if err := k.Params.Set(ctx, params); err != nil {
		return err
	}
	if err := k.removeRetiredOneshots(ctx); err != nil {
		return err
	}
	return k.createSessionGranteeAccounts(ctx)
}

// MigrateV3ToV4 admits x/artifact's MsgInscribe
// (types.ArtifactInscribeMsgTypes) to the ceiling and the active list of a
// running chain, as MigrateV1ToV2 did for its lists.
func (k Keeper) MigrateV3ToV4(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return err
	}
	params.MaxAllowedMsgTypes = appendMissing(params.MaxAllowedMsgTypes, types.ArtifactInscribeMsgTypes)
	params.AllowedMsgTypes = appendMissing(params.AllowedMsgTypes, types.ArtifactInscribeMsgTypes)
	if err := params.Validate(); err != nil {
		return err
	}
	return k.Params.Set(ctx, params)
}

// removeRetiredOneshots deletes every scheduled exec whose inner message
// was removed from the chain (commontypes.RetiredMsgTypeURLs) and returns
// its gas deposit to the granter (a refund the bank refuses is logged and
// reported in the event as refund_failed, never returned: it must not stop
// the upgrade). Such a grant could never fire again, and
// its record no longer marshals to JSON, which would fail the grant list
// queries that return it and a genesis export.
func (k Keeper) removeRetiredOneshots(ctx context.Context) error {
	var retired []types.Grant
	err := k.Grants.Walk(ctx, nil, func(_ uint64, g types.Grant) (bool, error) {
		if exec := g.GetScheduledOneshot().GetExec(); exec != nil && commontypes.CarriesRetiredMsg(exec.Msg, k.cdc.InterfaceRegistry()) {
			retired = append(retired, g)
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	for _, g := range retired {
		refund := sdk.NewCoin(k.BondDenom(ctx), sdkmath.ZeroInt())
		refundFailed := ""
		dep, err := k.OneshotGasDeposit.Get(ctx, g.Id)
		switch {
		case err == nil:
			if !dep.IsZero() {
				// A refund that fails must not stop the upgrade: the grant
				// goes either way, and the event and the log name the
				// deposit left in the module account. The transfer runs
				// in a cache context so a failure writes nothing.
				sdkCtx := sdk.UnwrapSDKContext(ctx)
				cacheCtx, write := sdkCtx.CacheContext()
				if err := k.refundOneshotDeposit(cacheCtx, g.Granter, dep); err != nil {
					sdkCtx.Logger().Error("removeRetiredOneshots: deposit refund failed",
						"grant_id", g.Id, "granter", g.Granter, "deposit", dep.String(), "err", err)
					refundFailed = dep.String()
				} else {
					write()
					refund = dep
				}
			}
			if err := k.OneshotGasDeposit.Remove(ctx, g.Id); err != nil {
				return err
			}
		case !errors.Is(err, collections.ErrNotFound):
			return err
		}
		if err := k.deleteGrant(ctx, g); err != nil {
			return err
		}
		sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent("grant_revoked",
			sdk.NewAttribute("id", fmt.Sprintf("%d", g.Id)),
			sdk.NewAttribute("type", types.GrantTypeEventValue(g.Type)),
			sdk.NewAttribute("granter", g.Granter),
			sdk.NewAttribute("grantee", g.Grantee),
			sdk.NewAttribute("refund_amount", refund.String()),
			sdk.NewAttribute("refund_failed", refundFailed),
			sdk.NewAttribute("source", "message_retired"),
		))
	}
	return nil
}

// createSessionGranteeAccounts runs ensureGranteeAccount over every session
// key that is neither terminal nor expired. The walk only reads the session
// store (the accounts are written to x/auth's), so it writes as it goes.
func (k Keeper) createSessionGranteeAccounts(ctx context.Context) error {
	now := sdk.UnwrapSDKContext(ctx).BlockTime()
	return k.Grants.Walk(ctx, nil, func(_ uint64, g types.Grant) (bool, error) {
		if g.Type != types.GrantType_GRANT_TYPE_SESSION_KEY || terminalStatus(g.Status) || !g.ExpiresAt.After(now) {
			return false, nil
		}
		return false, k.ensureGranteeAccount(ctx, g)
	})
}

// appendMissing appends the entries of add that list does not hold yet,
// keeping the order of both.
func appendMissing(list, add []string) []string {
	have := make(map[string]bool, len(list))
	for _, m := range list {
		have[m] = true
	}
	for _, m := range add {
		if !have[m] {
			list = append(list, m)
			have[m] = true
		}
	}
	return list
}

// without returns list minus the entries of drop, order kept.
func without(list, drop []string) []string {
	gone := make(map[string]bool, len(drop))
	for _, m := range drop {
		gone[m] = true
	}
	out := make([]string, 0, len(list))
	for _, m := range list {
		if !gone[m] {
			out = append(out, m)
		}
	}
	return out
}
