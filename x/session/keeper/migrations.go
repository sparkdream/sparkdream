package keeper

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"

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
// (types.ForumPollMsgTypes), new with this release, to the ceiling and the
// active list of a running chain, as MigrateV1ToV2 did for its lists. It
// also creates the missing account of every live session key's grantee,
// which grant creation now does (ensureGranteeAccount), so a key granted
// before the upgrade to an unfunded address can act too.
func (k Keeper) MigrateV2ToV3(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return err
	}
	params.MaxAllowedMsgTypes = appendMissing(params.MaxAllowedMsgTypes, types.ForumPollMsgTypes)
	params.AllowedMsgTypes = appendMissing(params.AllowedMsgTypes, types.ForumPollMsgTypes)
	if err := params.Validate(); err != nil {
		return err
	}
	if err := k.Params.Set(ctx, params); err != nil {
		return err
	}
	return k.createSessionGranteeAccounts(ctx)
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
