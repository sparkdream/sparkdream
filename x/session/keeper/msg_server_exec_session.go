package keeper

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/session/types"
)

func (k msgServer) ExecSession(ctx context.Context, msg *types.MsgExecSession) (*types.MsgExecSessionResponse, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// 8. Batch cap
	if len(msg.Msgs) == 0 {
		return nil, types.ErrEmptyMsgs
	}
	if len(msg.Msgs) > 10 {
		return nil, types.ErrTooManyMsgs
	}

	// 1. Look up the SESSION_KEY grant for this (granter, grantee) pair.
	id, err := k.SessionKeyByPair.Get(ctx, collections.Join(msg.Granter, msg.Grantee))
	if err != nil {
		return nil, types.ErrSessionNotFound
	}
	grant, err := k.Grants.Get(ctx, id)
	if err != nil {
		return nil, types.ErrSessionNotFound
	}
	sk := grant.GetSessionKey()
	if sk == nil {
		return nil, types.ErrSessionNotFound
	}

	// Get current params for allowlist validation
	params, err := k.Params.Get(ctx)
	if err != nil {
		return nil, err
	}

	// 1a. Implicit acceptance (SES-102): the grantee's signature on this
	// exec is its consent to a PENDING key, so accept it first and then run
	// every check an active key is held to. A refused acceptance (grantee
	// over its class cap, granter over its session cap, key expired) fails
	// the exec and leaves the grant pending.
	if grant.Status == types.GrantStatus_GRANT_STATUS_PENDING {
		grant, _, err = k.acceptPendingGrant(ctx, params, grant)
		if err != nil {
			return nil, err
		}
		sk = grant.GetSessionKey()
	}
	if grant.Status != types.GrantStatus_GRANT_STATUS_ACTIVE {
		return nil, types.ErrSessionNotFound
	}

	// 2. Not expired
	blockTime := sdkCtx.BlockTime()
	if !grant.ExpiresAt.After(blockTime) {
		return nil, types.ErrSessionExpired
	}

	// 3. Exec count check: the whole batch must fit in the remaining count.
	if sk.MaxExecCount > 0 && sk.ExecCount+uint64(len(msg.Msgs)) > sk.MaxExecCount {
		return nil, types.ErrExecCountExceeded
	}

	granterBz, err := k.addressCodec.StringToBytes(msg.Granter)
	if err != nil {
		return nil, err
	}

	// Build lookup sets
	sessionAllowed := make(map[string]bool, len(sk.AllowedMsgTypes))
	for _, t := range sk.AllowedMsgTypes {
		sessionAllowed[t] = true
	}
	globalAllowed := make(map[string]bool, len(params.AllowedMsgTypes))
	for _, t := range params.AllowedMsgTypes {
		globalAllowed[t] = true
	}

	// Validate and dispatch inner messages
	usage, err := k.SessionBudgetUsage.Get(ctx, id)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	budgetTracker := newSessionBudgetTracker(sk, usage)
	var executedTypeURLs []string

	for _, anyMsg := range msg.Msgs {
		typeURL := anyMsg.TypeUrl

		// 6. Non-recursive
		if types.NonDelegableSessionMsgs[typeURL] {
			return nil, types.ErrNestedExec.Wrapf("type: %s", typeURL)
		}

		// 5. Dual allowlist validation
		if !sessionAllowed[typeURL] {
			return nil, types.ErrMsgTypeNotAllowed.Wrapf("type: %s", typeURL)
		}
		// MsgRevokeGrant is gated by allow_self_revoke, not by the global
		// allowlist, exactly as at grant creation; the signer rewrite below
		// makes it revoke only the granter's own grants.
		if typeURL == types.MsgRevokeGrantTypeURL {
			if !sk.AllowSelfRevoke {
				return nil, types.ErrSelfRevokeNotPermitted
			}
		} else if !globalAllowed[typeURL] {
			return nil, types.ErrMsgTypeNotInAllowlist.Wrapf("type: %s", typeURL)
		}

		// Decode inner message
		var innerMsg sdk.Msg
		cdcAny := &codectypes.Any{
			TypeUrl: anyMsg.TypeUrl,
			Value:   anyMsg.Value,
		}
		if err := k.cdc.UnpackAny(cdcAny, &innerMsg); err != nil {
			return nil, fmt.Errorf("failed to unpack inner message %s: %w", typeURL, err)
		}

		// 7. Single signer check + rewrite signer to granter
		pc, ok := k.cdc.(*codec.ProtoCodec)
		if !ok {
			return nil, fmt.Errorf("codec is not ProtoCodec")
		}
		signerBytes, _, err := pc.GetMsgV1Signers(innerMsg)
		if err != nil {
			return nil, types.ErrMultipleSigners.Wrapf("cannot determine signers: %v", err)
		}
		if len(signerBytes) != 1 {
			return nil, types.ErrMultipleSigners.Wrapf("expected 1 signer, got %d", len(signerBytes))
		}

		// Rewrite the signer field (named by the proto signer option) to
		// the granter, then confirm the derived signer is the granter.
		if err := rewriteAndCheckSigner(k.cdc, innerMsg, msg.Granter, granterBz); err != nil {
			return nil, fmt.Errorf("cannot rewrite signer on %s: %w", typeURL, err)
		}

		// Strip DREAM fields (e.g., author_bond on blog messages)
		stripDreamFields(innerMsg, typeURL)

		// Dispatch via router
		if k.late.router == nil {
			return nil, fmt.Errorf("message router not set")
		}
		handler := k.late.router.Handler(innerMsg)
		if handler == nil {
			return nil, fmt.Errorf("no handler found for %s", typeURL)
		}

		// Tag the inner context as session-dispatched and attach the Layer 3
		// budget consumer so downstream modules can enforce user-chosen
		// per-session SPARK/DREAM caps without x/session importing them.
		innerCtx := sdkCtx.
			WithValue(commontypes.ContextKeySessionExec, msg.Granter).
			WithValue(commontypes.ContextKeySessionBudget, budgetTracker)
		result, err := handler(innerCtx, innerMsg)
		if err != nil {
			return nil, err // atomic: entire MsgExecSession reverts
		}
		// The router hands each handler a fresh EventManager; re-emit
		// the inner events so indexers see what the session did.
		if result != nil {
			sdkCtx.EventManager().EmitEvents(result.GetEvents())
		}

		executedTypeURLs = append(executedTypeURLs, typeURL)
	}

	// Update grant state: increment by number of inner messages executed.
	// SESSION-S2-1 fix: Spend-limit accounting moved to the ante handler, which
	// debits Spent in fee units (uspark) atomically with the actual fee
	// deduction. This avoids the gas-vs-fee unit mismatch and ensures failed
	// inner messages still consume budget (SESSION-S2-2).
	//
	// Reload the grant: an inner message may have changed it, or revoked it
	// outright (a self-revoking key executing MsgRevokeGrant on itself).
	// Writing back the copy loaded before dispatch would resurrect a deleted
	// grant as an orphan ACTIVE record with no indexes.
	current, err := k.Grants.Get(ctx, id)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	if err == nil && current.Status == types.GrantStatus_GRANT_STATUS_ACTIVE {
		if csk := current.GetSessionKey(); csk != nil {
			csk.ExecCount += uint64(len(msg.Msgs))
			csk.LastUsedAt = blockTime
			sk = csk
			if err := k.Grants.Set(ctx, id, current); err != nil {
				return nil, err
			}
			if budgetTracker.sparkDelta.IsPositive() || budgetTracker.dreamDelta.IsPositive() {
				updatedUsage := types.SessionBudgetUsageEntry{
					GrantId:    id,
					SparkSpent: budgetTracker.sparkSpent.Add(budgetTracker.sparkDelta),
					DreamSpent: budgetTracker.dreamSpent.Add(budgetTracker.dreamDelta),
				}
				if err := k.SessionBudgetUsage.Set(ctx, id, updatedUsage); err != nil {
					return nil, err
				}
			}
		}
	}

	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		"session_executed",
		sdk.NewAttribute("granter", msg.Granter),
		sdk.NewAttribute("grantee", msg.Grantee),
		sdk.NewAttribute("msg_type_urls", strings.Join(executedTypeURLs, ",")),
		sdk.NewAttribute("exec_count", fmt.Sprintf("%d", sk.ExecCount)),
		sdk.NewAttribute("grant_id", fmt.Sprintf("%d", id)),
	))

	return &types.MsgExecSessionResponse{}, nil
}

// sessionBudgetTracker enforces and accumulates Layer 3 user-chosen
// per-session SPARK and DREAM value caps across a single MsgExecSession tx.
//
// One tracker serves every inner message of the exec. sparkDelta/dreamDelta
// are what the exec has debited so far, so the per-exec ceiling bounds the
// sum over all inner messages of one MsgExecSession (up to 10), not each
// message on its own, and the total ceiling bounds stored usage plus that
// sum.
type sessionBudgetTracker struct {
	maxSparkPerExec math.Int
	maxSparkTotal   math.Int
	sparkSpent      math.Int
	sparkDelta      math.Int

	maxDreamPerExec math.Int
	maxDreamTotal   math.Int
	dreamSpent      math.Int
	dreamDelta      math.Int
}

func safeNonNegInt(v math.Int) math.Int {
	if v.IsNil() || v.IsNegative() {
		return math.ZeroInt()
	}
	return v
}

func newSessionBudgetTracker(sk *types.SessionKeyPayload, usage types.SessionBudgetUsageEntry) *sessionBudgetTracker {
	return &sessionBudgetTracker{
		maxSparkPerExec: safeNonNegInt(sk.MaxSparkPerExec),
		maxSparkTotal:   safeNonNegInt(sk.MaxSparkTotal),
		sparkSpent:      safeNonNegInt(usage.SparkSpent),
		sparkDelta:      math.ZeroInt(),
		maxDreamPerExec: safeNonNegInt(sk.MaxDreamPerExec),
		maxDreamTotal:   safeNonNegInt(sk.MaxDreamTotal),
		dreamSpent:      safeNonNegInt(usage.DreamSpent),
		dreamDelta:      math.ZeroInt(),
	}
}

// consumeSessionBudget checks amount against the per-exec ceiling (with what this exec
// already debited) and the total ceiling (with stored usage too), and returns
// the new per-exec delta. A zero ceiling is no ceiling.
func consumeSessionBudget(denom string, amount, delta, spent, maxPerExec, maxTotal math.Int) (math.Int, error) {
	execTotal := delta.Add(amount)
	if maxPerExec.IsPositive() && execTotal.GT(maxPerExec) {
		return delta, types.ErrSessionBudgetExceeded.Wrapf(
			"%s amount %s brings this exec to %s, above the session max_%s_per_exec %s",
			strings.ToUpper(denom), amount, execTotal, denom, maxPerExec)
	}
	projected := spent.Add(execTotal)
	if maxTotal.IsPositive() && projected.GT(maxTotal) {
		return delta, types.ErrSessionBudgetExceeded.Wrapf(
			"cumulative %s %s exceeds session max_%s_total %s",
			strings.ToUpper(denom), projected, denom, maxTotal)
	}
	return execTotal, nil
}

func (t *sessionBudgetTracker) ConsumeSpark(amount math.Int) error {
	if amount.IsNil() || !amount.IsPositive() {
		return nil
	}
	delta, err := consumeSessionBudget("spark", amount, t.sparkDelta, t.sparkSpent, t.maxSparkPerExec, t.maxSparkTotal)
	if err != nil {
		return err
	}
	t.sparkDelta = delta
	return nil
}

func (t *sessionBudgetTracker) ConsumeDream(amount math.Int) error {
	if amount.IsNil() || !amount.IsPositive() {
		return nil
	}
	delta, err := consumeSessionBudget("dream", amount, t.dreamDelta, t.dreamSpent, t.maxDreamPerExec, t.maxDreamTotal)
	if err != nil {
		return err
	}
	t.dreamDelta = delta
	return nil
}

// snakeToPascal converts a snake_case string to PascalCase.
func snakeToPascal(s string) string {
	parts := strings.Split(s, "_")
	for i, part := range parts {
		if len(part) > 0 {
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, "")
}

// stripDreamFields zeros out DREAM-commitment fields on allowlisted messages.
// Uses Go reflection to set fields to their zero value.
func stripDreamFields(msg sdk.Msg, typeURL string) {
	fields, ok := types.DreamFieldsToStrip[typeURL]
	if !ok {
		return
	}

	v := reflect.ValueOf(msg)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}

	for _, fieldName := range fields {
		goName := snakeToPascal(fieldName)
		field := v.FieldByName(goName)
		if field.IsValid() && field.CanSet() {
			field.Set(reflect.Zero(field.Type()))
		}
	}
}
