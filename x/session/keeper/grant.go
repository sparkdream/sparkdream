package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/session/types"
)

// terminalStatus reports whether the given status is absorbing — once
// entered, the grant is never re-activated. Used by the index-removal
// helpers to know whether to decrement counters and clear secondary
// indexes.
func terminalStatus(s types.GrantStatus) bool {
	switch s {
	case types.GrantStatus_GRANT_STATUS_DECLINED,
		types.GrantStatus_GRANT_STATUS_REVOKED,
		types.GrantStatus_GRANT_STATUS_COMPLETED,
		types.GrantStatus_GRANT_STATUS_FIRED:
		return true
	default:
		return false
	}
}

// activeStatus reports whether the grant currently counts against
// per-(granter, type) caps. ACTIVE and PAUSED_INSUFFICIENT_FUNDS both pin
// a slot — paused grants are recoverable via retry/claim, so they should
// continue to count until the granter explicitly revokes or the EndBlocker
// auto-revokes after TTL.
func activeStatus(s types.GrantStatus) bool {
	return s == types.GrantStatus_GRANT_STATUS_ACTIVE ||
		s == types.GrantStatus_GRANT_STATUS_PAUSED_INSUFFICIENT_FUNDS
}

// nextGrantID allocates the next grant ID from the GrantSeq sequence.
// IDs are 1-indexed (the sequence starts at 0; we add 1 so id 0 is
// reserved for "unset"). This matches x/commons's RecurringSpendSeq
// convention.
func (k Keeper) nextGrantID(ctx context.Context) (uint64, error) {
	id, err := k.GrantSeq.Next(ctx)
	if err != nil {
		return 0, err
	}
	return id + 1, nil
}

// writeGrant persists a freshly created grant to the primary store and
// every secondary index, increments the per-(granter, type) active count,
// and (for SESSION_KEY grants) maintains the (granter, grantee) -> id
// back-compat lookup. Callers are responsible for validating the grant
// before calling.
//
// A PENDING grant (SES-102) is indexed under its granter only: it is never
// written to a grantee-keyed index consumers walk or the expiration index,
// counts toward the granter's pending count instead of its active count,
// and sits on PendingGrantsByDeadline for the EndBlocker pending-expiry
// pass and on the query-only PendingGrantsByGrantee (SES-202). The
// session-key pair lookup is granter-keyed and is written for a pending
// key too: it is how the grantee's first MsgExecSession finds the grant to
// accept, and it keeps one session key per pair whatever its status.
func (k Keeper) writeGrant(ctx context.Context, g types.Grant) error {
	if err := k.writeGrantNoCount(ctx, g); err != nil {
		return err
	}
	if activeStatus(g.Status) {
		return k.incActiveGrantCount(ctx, g.Granter, g.Type)
	}
	if g.Status == types.GrantStatus_GRANT_STATUS_PENDING {
		return k.incPendingGrantCount(ctx, g.Granter)
	}
	return nil
}

// writeGrantNoCount persists a grant and every secondary index its status
// calls for, without touching the per-granter counters. InitGenesis uses it
// directly and recomputes the counters once at the end.
func (k Keeper) writeGrantNoCount(ctx context.Context, g types.Grant) error {
	if g.Id == 0 {
		return fmt.Errorf("grant id must be non-zero")
	}
	if g.Type == types.GrantType_GRANT_TYPE_UNSPECIFIED {
		return fmt.Errorf("grant type must be specified")
	}
	if g.Status == types.GrantStatus_GRANT_STATUS_UNSPECIFIED {
		return fmt.Errorf("grant status must be specified")
	}
	if g.Status == types.GrantStatus_GRANT_STATUS_PENDING && !types.IsAccessGrantType(g.Type) {
		return fmt.Errorf("grant %d: %s grants cannot be pending", g.Id, g.Type)
	}

	if err := k.Grants.Set(ctx, g.Id, g); err != nil {
		return err
	}
	if err := k.GrantsByGranter.Set(ctx, collections.Join(g.Granter, g.Id)); err != nil {
		return err
	}
	if err := k.GrantsByTypeAndGranter.Set(ctx, collections.Join3(int32(g.Type), g.Granter, g.Id)); err != nil {
		return err
	}
	// SESSION_KEY back-compat: enforce one-per-pair.
	if g.Type == types.GrantType_GRANT_TYPE_SESSION_KEY {
		if err := k.SessionKeyByPair.Set(ctx, collections.Join(g.Granter, g.Grantee), g.Id); err != nil {
			return err
		}
	}
	if g.Status == types.GrantStatus_GRANT_STATUS_PENDING {
		if err := k.PendingGrantsByDeadline.Set(ctx, collections.Join(pendingDeadline(g), g.Id)); err != nil {
			return err
		}
		return k.PendingGrantsByGrantee.Set(ctx, collections.Join(g.Grantee, g.Id))
	}
	if err := k.GrantsByGrantee.Set(ctx, collections.Join(g.Grantee, g.Id)); err != nil {
		return err
	}
	if err := k.GrantsByGranteeAndType.Set(ctx, collections.Join3(g.Grantee, int32(g.Type), g.Id)); err != nil {
		return err
	}
	if err := k.GrantsByExpiration.Set(ctx, collections.Join(g.ExpiresAt.Unix(), g.Id)); err != nil {
		return err
	}
	return k.setOneshotTimeIndexes(ctx, g)
}

// setOneshotTimeIndexes writes the oneshot time index matching the
// grant's status: GrantsByFireTime for an ACTIVE oneshot (fire pass) and
// PausedOneshotByPauseTime for a paused one (fire_at then holds the pause
// time). Both are derived from the grant alone, so a re-key or a genesis
// import rebuilds them exactly.
func (k Keeper) setOneshotTimeIndexes(ctx context.Context, g types.Grant) error {
	so := g.GetScheduledOneshot()
	if so == nil {
		return nil
	}
	switch g.Status {
	case types.GrantStatus_GRANT_STATUS_ACTIVE:
		return k.GrantsByFireTime.Set(ctx, collections.Join(so.FireAt, g.Id))
	case types.GrantStatus_GRANT_STATUS_PAUSED_INSUFFICIENT_FUNDS:
		return k.PausedOneshotByPauseTime.Set(ctx, collections.Join(so.FireAt, g.Id))
	}
	return nil
}

// removeGrantIndexes clears every secondary index entry for a grant and
// (for SESSION_KEY grants) the (granter, grantee) lookup. Used on
// terminal-status transitions; the primary Grants store entry itself is
// removed by the caller. For revoke/decline/expire/complete/fired we
// fully delete the primary record so secondary stores stay in lockstep.
func (k Keeper) removeGrantIndexes(ctx context.Context, g types.Grant) error {
	if err := k.GrantsByGranter.Remove(ctx, collections.Join(g.Granter, g.Id)); err != nil {
		return err
	}
	if err := k.GrantsByTypeAndGranter.Remove(ctx, collections.Join3(int32(g.Type), g.Granter, g.Id)); err != nil {
		return err
	}
	if g.Type == types.GrantType_GRANT_TYPE_SESSION_KEY {
		if err := k.SessionKeyByPair.Remove(ctx, collections.Join(g.Granter, g.Grantee)); err != nil {
			return err
		}
	}
	if g.Status == types.GrantStatus_GRANT_STATUS_PENDING {
		// A pending grant was never on a consumer-walked grantee index, the
		// expiration index or a oneshot index, and has no spend buckets.
		if err := k.PendingGrantsByDeadline.Remove(ctx, collections.Join(pendingDeadline(g), g.Id)); err != nil {
			return err
		}
		return k.PendingGrantsByGrantee.Remove(ctx, collections.Join(g.Grantee, g.Id))
	}
	if err := k.GrantsByGrantee.Remove(ctx, collections.Join(g.Grantee, g.Id)); err != nil {
		return err
	}
	if err := k.GrantsByGranteeAndType.Remove(ctx, collections.Join3(g.Grantee, int32(g.Type), g.Id)); err != nil {
		return err
	}
	if err := k.GrantsByExpiration.Remove(ctx, collections.Join(g.ExpiresAt.Unix(), g.Id)); err != nil {
		return err
	}
	// A paused oneshot is indexed under (fire_at, id) — fire_at holds the
	// pause time while paused. Removing a missing key is a no-op, so this
	// is safe for every oneshot status.
	if so := g.GetScheduledOneshot(); so != nil {
		if err := k.PausedOneshotByPauseTime.Remove(ctx, collections.Join(so.FireAt, g.Id)); err != nil {
			return err
		}
		if err := k.GrantsByFireTime.Remove(ctx, collections.Join(so.FireAt, g.Id)); err != nil {
			return err
		}
	}
	// Per-UTC-day spend buckets die with the grant (SES-13).
	return k.clearEpochSpend(ctx, g.Id)
}

// clearEpochSpend removes every EpochSpendByGrant bucket of a grant. The
// grant id is the first key component, so this is one prefix walk.
func (k Keeper) clearEpochSpend(ctx context.Context, id uint64) error {
	var keys []collections.Pair[uint64, int64]
	rng := collections.NewPrefixedPairRange[uint64, int64](id)
	if err := k.EpochSpendByGrant.Walk(ctx, rng, func(key collections.Pair[uint64, int64], _ string) (bool, error) {
		keys = append(keys, key)
		return false, nil
	}); err != nil {
		return err
	}
	for _, key := range keys {
		if err := k.EpochSpendByGrant.Remove(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// deleteGrant removes a grant from the primary store and every secondary
// index, decrementing the per-(granter, type) active count if the grant
// was previously in an active-counting status.
func (k Keeper) deleteGrant(ctx context.Context, g types.Grant) error {
	if activeStatus(g.Status) {
		if err := k.decActiveGrantCount(ctx, g.Granter, g.Type); err != nil {
			return err
		}
	}
	if g.Status == types.GrantStatus_GRANT_STATUS_PENDING {
		if err := k.decPendingGrantCount(ctx, g.Granter); err != nil {
			return err
		}
	}
	if err := k.removeGrantIndexes(ctx, g); err != nil {
		return err
	}
	if err := k.GrantCreatorModule.Remove(ctx, g.Id); err != nil {
		return err
	}
	if err := k.SessionBudgetUsage.Remove(ctx, g.Id); err != nil {
		return err
	}
	return k.Grants.Remove(ctx, g.Id)
}

// GetGrant returns the grant with the given id. Wraps
// `collections.ErrNotFound` as `types.ErrGrantNotFound` so external
// callers (other modules consuming the SessionKeeper interface) get
// a session-typed error without importing the collections package.
func (k Keeper) GetGrant(ctx context.Context, id uint64) (types.Grant, error) {
	g, err := k.Grants.Get(ctx, id)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return types.Grant{}, types.ErrGrantNotFound.Wrapf("id=%d", id)
		}
		return types.Grant{}, err
	}
	return g, nil
}

// ListGrantsByGranter walks every grant owned by `granter`, optionally
// filtered to a single grant type. Pass `GRANT_TYPE_UNSPECIFIED` to
// disable type filtering. Returns grants in insertion order (the
// secondary index is `(granter, id)`).
func (k Keeper) ListGrantsByGranter(
	ctx context.Context,
	granter string,
	filterType types.GrantType,
) ([]types.Grant, error) {
	var out []types.Grant
	rng := collections.NewPrefixedPairRange[string, uint64](granter)
	err := k.GrantsByGranter.Walk(ctx, rng, func(key collections.Pair[string, uint64]) (bool, error) {
		g, err := k.Grants.Get(ctx, key.K2())
		if err != nil {
			return true, err
		}
		if filterType != types.GrantType_GRANT_TYPE_UNSPECIFIED && g.Type != filterType {
			return false, nil
		}
		out = append(out, g)
		return false, nil
	})
	return out, err
}

// ListGrantsByGrantee walks every grant payable to `grantee`,
// optionally filtered to a single grant type. Used by the x/commons
// service-hook recovery path (M-svc) to find recurring-pull grants
// targeting a dissolved operator address.
func (k Keeper) ListGrantsByGrantee(
	ctx context.Context,
	grantee string,
	filterType types.GrantType,
) ([]types.Grant, error) {
	var out []types.Grant
	collect := func(id uint64) (bool, error) {
		g, err := k.Grants.Get(ctx, id)
		if err != nil {
			return true, err
		}
		out = append(out, g)
		return false, nil
	}
	if filterType != types.GrantType_GRANT_TYPE_UNSPECIFIED {
		// One type: walk only its slice of the typed index, so a filtered
		// sweep (x/commons) is bounded by that type's grantee cap.
		rng := collections.NewSuperPrefixedTripleRange[string, int32, uint64](grantee, int32(filterType))
		err := k.GrantsByGranteeAndType.Walk(ctx, rng, func(key collections.Triple[string, int32, uint64]) (bool, error) {
			return collect(key.K3())
		})
		return out, err
	}
	rng := collections.NewPrefixedPairRange[string, uint64](grantee)
	err := k.GrantsByGrantee.Walk(ctx, rng, func(key collections.Pair[string, uint64]) (bool, error) {
		return collect(key.K2())
	})
	return out, err
}

// CountActiveGrants returns the number of currently-active grants for
// (granter, type). O(1) via the ActiveGrantCountByType counter.
func (k Keeper) CountActiveGrants(ctx context.Context, granter string, t types.GrantType) (uint32, error) {
	key := collections.Join(granter, int32(t))
	count, err := k.ActiveGrantCountByType.Get(ctx, key)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return 0, nil
		}
		return 0, err
	}
	return count, nil
}

func (k Keeper) incActiveGrantCount(ctx context.Context, granter string, t types.GrantType) error {
	key := collections.Join(granter, int32(t))
	count, err := k.ActiveGrantCountByType.Get(ctx, key)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	count++
	return k.ActiveGrantCountByType.Set(ctx, key, count)
}

func (k Keeper) decActiveGrantCount(ctx context.Context, granter string, t types.GrantType) error {
	key := collections.Join(granter, int32(t))
	count, err := k.ActiveGrantCountByType.Get(ctx, key)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			// Defensive: treat missing counter as zero.
			return nil
		}
		return err
	}
	if count == 0 {
		return nil
	}
	count--
	if count == 0 {
		return k.ActiveGrantCountByType.Remove(ctx, key)
	}
	return k.ActiveGrantCountByType.Set(ctx, key, count)
}

// checkRecipientNotBlocked refuses a payout to a blocked module account.
// bank's SendCoins does not consult the blocked list (only MsgSend does),
// so without this a grant could push SPARK into e.g. the bonded pool and
// desynchronise its accounting (SES-08).
func (k Keeper) checkRecipientNotBlocked(recipient string) error {
	addr, err := k.addressCodec.StringToBytes(recipient)
	if err != nil {
		return err
	}
	if k.bankKeeper.BlockedAddr(addr) {
		return errorsmod.Wrapf(types.ErrRecipientBlocked, "recipient %s", recipient)
	}
	return nil
}

// ensureGranteeAccount creates the on-chain account of a session key's
// grantee when it has none, so a fresh key can act without being funded
// first. Every signature commits to the signer's account number, which an
// account only gets when it is created: an account made by the grantee's
// first exec (in the ante handler) would have a number the key could not
// know when it signed. Made here, in the granter's tx, the account exists
// with a number the client reads like any other, and the granter's
// spend_limit then pays the key's fees from its first exec. Only session
// keys: a sign-in never signs on chain except to accept, and payout
// grantees receive coins, which creates their accounts. A blocked module
// address is left alone (a registered module account is refused earlier,
// ErrModuleAccountGrantee). This creates no account a MsgSend of one
// micro-unit could not.
func (k Keeper) ensureGranteeAccount(ctx context.Context, g types.Grant) error {
	if g.Type != types.GrantType_GRANT_TYPE_SESSION_KEY {
		return nil
	}
	addr, err := k.addressCodec.StringToBytes(g.Grantee)
	if err != nil {
		return err
	}
	if k.authKeeper.GetAccount(ctx, addr) != nil || k.bankKeeper.BlockedAddr(addr) {
		return nil
	}
	k.authKeeper.SetAccount(ctx, k.authKeeper.NewAccountWithAddress(ctx, addr))
	return nil
}

// MaxGrantsPerGrantee caps how many grants of one class may name one
// grantee (SES-03). Without a cap anyone could attach unlimited grants to
// an address and make every consumer that iterates a grantee's grants
// (member migration, the x/commons operator-dissolution sweep) do unbounded
// work. The cap is per class (granteeCapClass), so payout grants anyone can
// create for free (a RecurringPull escrows nothing) cannot crowd out the
// session keys and sign-ins a grantee's owner needs; a grantee's total
// fan-in is at most twice the cap. The access class is further protected by
// grantee consent (SES-102, types/pending.go): a session key or sign-in
// from a granter the grantee has not allowed waits as PENDING outside the
// grantee indexes and is counted against the cap only when the grantee
// accepts it, so strangers cannot fill the class at all. Module accounts
// (e.g. x/artifact, the grantee of every Harberger tax pull) and grants
// created by an authorized module are exempt.
const MaxGrantsPerGrantee = 256

// granteeCapClass returns the grant types that share t's grantee cap:
// access grants (SESSION_KEY, SIGN_IN) or payout grants (RECURRING_PULL,
// SPENDING_ALLOWANCE, SCHEDULED_ONESHOT).
func granteeCapClass(t types.GrantType) []types.GrantType {
	switch t {
	case types.GrantType_GRANT_TYPE_SESSION_KEY, types.GrantType_GRANT_TYPE_SIGN_IN:
		return []types.GrantType{types.GrantType_GRANT_TYPE_SESSION_KEY, types.GrantType_GRANT_TYPE_SIGN_IN}
	default:
		return []types.GrantType{
			types.GrantType_GRANT_TYPE_RECURRING_PULL,
			types.GrantType_GRANT_TYPE_SPENDING_ALLOWANCE,
			types.GrantType_GRANT_TYPE_SCHEDULED_ONESHOT,
		}
	}
}

// checkGranteeCapacity enforces MaxGrantsPerGrantee for a new grant of
// type t. The walks stop at the cap, so it costs O(cap) at most.
func (k Keeper) checkGranteeCapacity(ctx context.Context, grantee string, t types.GrantType) error {
	addr, err := k.addressCodec.StringToBytes(grantee)
	if err != nil {
		return err
	}
	if acc := k.authKeeper.GetAccount(ctx, addr); acc != nil {
		if _, isModule := acc.(sdk.ModuleAccountI); isModule {
			return nil
		}
	}
	n := 0
	for _, ct := range granteeCapClass(t) {
		rng := collections.NewSuperPrefixedTripleRange[string, int32, uint64](grantee, int32(ct))
		err = k.GrantsByGranteeAndType.Walk(ctx, rng, func(collections.Triple[string, int32, uint64]) (bool, error) {
			n++
			return n >= MaxGrantsPerGrantee, nil
		})
		if err != nil {
			return err
		}
		if n >= MaxGrantsPerGrantee {
			return errorsmod.Wrapf(types.ErrTooManyGrantsForGrantee, "grantee %s holds %d %s-class grants", grantee, n, types.GrantTypeEventValue(t))
		}
	}
	return nil
}

// checkPayoutRecipients refuses a grant whose payout target is a blocked
// module account: the RecurringPull grantee and the oneshot Transfer
// recipient. SpendingAllowance recipients are checked per pull.
func (k Keeper) checkPayoutRecipients(g types.Grant) error {
	switch g.Type {
	case types.GrantType_GRANT_TYPE_RECURRING_PULL:
		return k.checkRecipientNotBlocked(g.Grantee)
	case types.GrantType_GRANT_TYPE_SCHEDULED_ONESHOT:
		if t := g.GetScheduledOneshot().GetTransfer(); t != nil {
			return k.checkRecipientNotBlocked(t.Recipient)
		}
	}
	return nil
}
