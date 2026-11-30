package keeper

import (
	"context"
	"errors"
	"fmt"
	"math"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// curationAddresses returns the member's canonical address first, followed by
// the addresses it migrated away from inside x/rep's dedup horizon
// (RecentAddressesOf: one tombstone read plus a bounded range scan, at most
// MaxRecentAliases predecessors). The curation limits are written under the
// canonical address and read across this whole set, so a key migration does
// not reset the season count or the pair cooldown. An address that stopped
// being canonical longer ago than the dedup horizon is no longer read.
func (k Keeper) curationAddresses(ctx context.Context, addr string) []string {
	if addrs := k.recentAddressesOf(ctx, addr); len(addrs) > 0 {
		return addrs
	}
	return []string{addr}
}

// curationPairKey builds a symmetric (order-independent) pair key so mutual
// reciprocal curations (A curates B's thread, then B curates A's thread)
// share the same cooldown slot.
func curationPairKey(a, b string) collections.Pair[string, string] {
	if a > b {
		a, b = b, a
	}
	return collections.Join(a, b)
}

// lastPairCurationEpoch returns the latest epoch at which a curation between
// the two members was rewarded, over every pair of their recent addresses.
// found is false when no pair has a record.
func (k Keeper) lastPairCurationEpoch(ctx context.Context, sentinelAddrs, authorAddrs []string) (last int64, found bool, err error) {
	for _, s := range sentinelAddrs {
		for _, a := range authorAddrs {
			epoch, gErr := k.CurationPairCooldown.Get(ctx, curationPairKey(s, a))
			if gErr != nil {
				if errors.Is(gErr, collections.ErrNotFound) {
					continue
				}
				return 0, false, gErr
			}
			if !found || epoch > last {
				last = epoch
			}
			found = true
		}
	}
	return last, found, nil
}

// seasonCurationCount returns the sentinel's rewarded curations in the season
// summed over its recent addresses, and the part stored under the canonical
// address (addrs[0]), which is the record the next write increments.
func (k Keeper) seasonCurationCount(ctx context.Context, season uint64, addrs []string) (total uint64, canonical uint32, err error) {
	for i, a := range addrs {
		c, gErr := k.CurationSeasonCount.Get(ctx, collections.Join(season, a))
		if gErr != nil {
			if errors.Is(gErr, collections.ErrNotFound) {
				continue
			}
			return 0, 0, gErr
		}
		total += uint64(c)
		if i == 0 {
			canonical = c
		}
	}
	return total, canonical, nil
}

// currentCurationEpoch returns the chain's x/rep epoch when wired, falling back
// to UTC day index only in standalone unit tests with a minimal mock.
func (k Keeper) currentCurationEpoch(ctx context.Context, nowUnix int64) (int64, error) {
	type epochProvider interface {
		GetCurrentEpoch(ctx context.Context) (int64, error)
	}
	if k.repKeeper != nil {
		if ep, ok := k.repKeeper.(epochProvider); ok {
			return ep.GetCurrentEpoch(ctx)
		}
	}
	return nowUnix / 86400, nil
}

// getAuthorLastActive returns the thread author's most recent forum activity
// timestamp (last post/reply time), used by the auto-confirm EndBlocker to
// decide whether an unanswered proposal is being ignored (auto-confirm) or the
// author simply appears absent (grant the one-time inactivity extension).
// Forum-local — no x/rep dependency. 0 when the author has no rate-limit record.
func (k Keeper) getAuthorLastActive(ctx context.Context, author string) int64 {
	rl, err := k.UserRateLimit.Get(ctx, author)
	if err != nil {
		return 0
	}
	return rl.LastPostTime
}

// enqueueProposalAutoConfirm records a pending proposal in the time-ordered
// auto-confirm queue and stamps the exact fire_at on the metadata so the entry
// can later be removed precisely. The caller is responsible for Set-ing the
// metadata afterwards.
func (k Keeper) enqueueProposalAutoConfirm(ctx context.Context, metadata *types.ThreadMetadata, fireAt int64) error {
	metadata.ProposalFireAt = fireAt
	return k.ProposalAutoConfirmQueue.Set(ctx, collections.Join(fireAt, metadata.ThreadId))
}

// dequeueProposalAutoConfirm removes the current proposal's queue entry (if any)
// using the stamped fire_at. Safe to call when no proposal is pending.
func (k Keeper) dequeueProposalAutoConfirm(ctx context.Context, metadata *types.ThreadMetadata) {
	if metadata.ProposalFireAt != 0 {
		if err := k.ProposalAutoConfirmQueue.Remove(ctx, collections.Join(metadata.ProposalFireAt, metadata.ThreadId)); err != nil {
			sdk.UnwrapSDKContext(ctx).Logger().Error("dequeueProposalAutoConfirm: ProposalAutoConfirmQueue.Remove failed", "err", err)
		}
		metadata.ProposalFireAt = 0
	}
}

// clearPendingProposal removes any pending sentinel proposal from the thread
// (dequeue + zero the proposal fields) when the author's own action supersedes
// it. Returns the proposing sentinel address (empty if none was pending) so the
// caller can emit a superseded event. The caller must persist the metadata.
func (k Keeper) clearPendingProposal(ctx context.Context, metadata *types.ThreadMetadata) string {
	if metadata.ProposedReplyId == 0 {
		return ""
	}
	proposedBy := metadata.ProposedBy
	k.dequeueProposalAutoConfirm(ctx, metadata)
	metadata.ProposedReplyId = 0
	metadata.ProposedBy = ""
	metadata.ProposedAt = 0
	metadata.ProposalExtended = false
	return proposedBy
}

// emitProposalSuperseded emits the proposed_reply_superseded event when an
// author action displaced a pending sentinel proposal. No-op when nothing was
// pending. The proposal is feedback, not punishment: no slash, no reward, and —
// because the author neither confirmed nor rejected — no accuracy tick.
func (k Keeper) emitProposalSuperseded(ctx context.Context, threadID uint64, proposedBy string, _ *types.ThreadMetadata) {
	if proposedBy == "" {
		return
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(
		sdk.NewEvent(
			"proposed_reply_superseded",
			sdk.NewAttribute("thread_id", fmt.Sprintf("%d", threadID)),
			sdk.NewAttribute("proposed_by", proposedBy),
		),
	)
}

// proposalCount returns how many accepted-reply proposals `sentinel` has made on
// `threadID` (counting confirmed and rejected alike). 0 when none.
func (k Keeper) proposalCount(ctx context.Context, threadID uint64, sentinel string) uint64 {
	c, err := k.ProposalCountByThreadSentinel.Get(ctx, collections.Join(threadID, sentinel))
	if err != nil {
		return 0
	}
	return c
}

// incrProposalCount bumps the per-(thread, sentinel) proposal counter.
func (k Keeper) incrProposalCount(ctx context.Context, threadID uint64, sentinel string) error {
	return k.ProposalCountByThreadSentinel.Set(ctx, collections.Join(threadID, sentinel), k.proposalCount(ctx, threadID, sentinel)+1)
}

// clearProposalCounts removes every per-sentinel proposal-cap counter for a
// thread. Called when the thread is hard-deleted so the counters do not leak.
func (k Keeper) clearProposalCounts(ctx context.Context, threadID uint64) {
	rng := collections.NewPrefixedPairRange[uint64, string](threadID)
	if err := k.ProposalCountByThreadSentinel.Clear(ctx, rng); err != nil {
		sdk.UnwrapSDKContext(ctx).Logger().Error("clearProposalCounts: ProposalCountByThreadSentinel.Clear failed", "err", err)
	}
}

// confirmCurationProposal applies a pending sentinel accepted-reply proposal:
// promotes the proposed reply to accepted (credited to the proposing sentinel),
// increments the sentinel's confirmed_proposals + epoch_curations counters,
// mints the curation DREAM reward, clears the proposal fields, and removes the
// auto-confirm queue entry. Shared by MsgConfirmProposedReply and the EndBlocker
// auto-confirm pass. Caller must persist the returned metadata.
//
// The proposal must be pending (ProposedReplyId != 0) and the thread must not
// already have an accepted reply — callers validate this before calling.
func (k Keeper) confirmCurationProposal(ctx context.Context, metadata *types.ThreadMetadata, now int64, autoConfirmed bool) error {
	sentinel := metadata.ProposedBy
	acceptedReplyID := metadata.ProposedReplyId
	proposedAt := metadata.ProposedAt

	// Promote proposed -> accepted, crediting the proposing sentinel.
	metadata.AcceptedReplyId = acceptedReplyID
	metadata.AcceptedBy = sentinel
	metadata.AcceptedAt = now

	// Clear proposal state and drain the queue.
	k.dequeueProposalAutoConfirm(ctx, metadata)
	metadata.ProposedReplyId = 0
	metadata.ProposedBy = ""
	metadata.ProposedAt = 0
	metadata.ProposalExtended = false

	// confirmed_proposals is forum-local lifetime bookkeeping; the shared
	// accountability lives in x/rep: the curation action (feeds the per-epoch
	// reward score) and an "upheld" accuracy tick on the same rolling window
	// that gates sentinel rewards/demotion as other moderation types.
	// Rep's kind policy keeps curation outcomes cooldown-free.
	local, err := k.SentinelActivity.Get(ctx, sentinel)
	if err != nil {
		local = types.SentinelActivity{Address: sentinel}
	}
	local.ConfirmedProposals++
	if err := k.SentinelActivity.Set(ctx, sentinel, local); err != nil {
		return errorsmod.Wrap(err, "failed to update sentinel activity")
	}

	// The reward and the upheld accuracy tick need a real endorsement and
	// stay bounded per epoch:
	//   - the endorser (the thread author) must be an active member at arm's
	//     length from the sentinel (independentCurationEndorser); a free
	//     non-member account or the sentinel's own invitee would let the
	//     sentinel confirm its own proposals (FRM-101);
	//   - an auto-confirm counts only if the thread author was active after
	//     the proposal (saw it and let it stand); a silent author (an
	//     abandoned or sock thread) endorses nothing;
	//   - at most MaxRewardedCurationsPerEpoch curations per sentinel reward
	//     epoch are rewarded.
	// The reply is accepted either way.
	rewarded := false
	threadAuthor := ""
	if thread, terr := k.Post.Get(ctx, metadata.ThreadId); terr == nil {
		threadAuthor = thread.Author
		rewarded = k.independentCurationEndorser(ctx, thread.Author, sentinel)
		if rewarded && autoConfirmed && k.getAuthorLastActive(ctx, thread.Author) <= proposedAt {
			rewarded = false
		}
	}
	params, err := k.Params.Get(ctx)
	if err != nil {
		return err
	}
	epochCap := uint64(params.MaxRewardedCurationsPerEpoch)
	if epochCap == 0 {
		epochCap = types.MaxRewardedCurationsPerEpoch
	}
	curEpoch, err := k.currentCurationEpoch(ctx, now)
	if err != nil {
		return err
	}
	// Both limits are read across the recent addresses of each party and
	// written under the canonical one (see curationAddresses). The alias sets
	// are loaded only while the curation can still be rewarded: an unrewarded
	// confirmation reads and writes neither counter.
	var sentinelAddrs, authorAddrs []string
	if rewarded {
		sentinelAddrs = k.curationAddresses(ctx, sentinel)
	}
	hasPair := rewarded && threadAuthor != "" && params.CurationReciprocalCooldownEpochs > 0
	if hasPair {
		authorAddrs = k.curationAddresses(ctx, threadAuthor)
		lastEpoch, found, cerr := k.lastPairCurationEpoch(ctx, sentinelAddrs, authorAddrs)
		if cerr != nil {
			return cerr
		}
		if found && curEpoch-lastEpoch < commontypes.Saturate[int64](params.CurationReciprocalCooldownEpochs) {
			rewarded = false
		}
	}
	var currentSeason uint64
	var canonSeasonCount uint32
	if rewarded && params.MaxRewardedCurationsPerSeason > 0 {
		type seasonNumberProvider interface {
			GetCurrentSeasonNumber(ctx context.Context) (uint64, error)
		}
		if k.late != nil && k.late.seasonKeeper != nil {
			if sp, ok := k.late.seasonKeeper.(seasonNumberProvider); ok {
				sn, serr := sp.GetCurrentSeasonNumber(ctx)
				if serr != nil && !errors.Is(serr, collections.ErrNotFound) {
					return serr
				}
				currentSeason = sn
			}
		}
		total, canon, serr := k.seasonCurationCount(ctx, currentSeason, sentinelAddrs)
		if serr != nil {
			return serr
		}
		canonSeasonCount = canon
		if total >= uint64(params.MaxRewardedCurationsPerSeason) {
			rewarded = false
		}
	}
	if k.repKeeper != nil {
		if rewarded && k.repKeeper.RoleEpochActionCount(ctx, reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL, sentinel, reptypes.ActionKindForumCuration) >= epochCap {
			rewarded = false
		}
		if rewarded {
			if err := k.repKeeper.RecordRoleAction(ctx, reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL, sentinel, reptypes.ActionKindForumCuration); err != nil {
				return err
			}
			if err := k.repKeeper.RecordRoleOutcome(ctx, reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL, sentinel, reptypes.ActionKindForumCuration, true); err != nil {
				return err
			}
		}
		if err := k.repKeeper.RecordActivity(ctx, reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL, sentinel); err != nil {
			return err
		}
	}

	// Mint the curation DREAM reward to the proposing sentinel and update pair
	// cooldown + seasonal counter.
	if rewarded {
		if hasPair {
			if err := k.CurationPairCooldown.Set(ctx, curationPairKey(sentinelAddrs[0], authorAddrs[0]), curEpoch); err != nil {
				return err
			}
		}
		if params.MaxRewardedCurationsPerSeason > 0 {
			if err := k.CurationSeasonCount.Set(ctx, collections.Join(currentSeason, sentinelAddrs[0]), canonSeasonCount+1); err != nil {
				return err
			}
		}
		if err := k.payCurationReward(ctx, sentinel); err != nil {
			return err
		}
	}

	eventType := "proposed_reply_confirmed"
	if autoConfirmed {
		eventType = "proposed_reply_auto_confirmed"
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(
		sdk.NewEvent(
			eventType,
			sdk.NewAttribute("thread_id", fmt.Sprintf("%d", metadata.ThreadId)),
			sdk.NewAttribute("reply_id", fmt.Sprintf("%d", acceptedReplyID)),
			sdk.NewAttribute("proposed_by", sentinel),
			sdk.NewAttribute("rewarded", fmt.Sprintf("%t", rewarded)),
		),
	)
	return nil
}

// independentCurationEndorser reports whether a thread author's confirmation
// of a sentinel's accepted-reply proposal is an endorsement by someone else:
// the author is an active x/rep member, is not the sentinel under another
// key, and neither invited the other. This excludes the cheap rings (a free
// non-member account, the sentinel's own invitee or inviter); like
// IsStakerExternalTo in x/rep it does not resist a sock invited through an
// unrelated member.
func (k Keeper) independentCurationEndorser(ctx context.Context, author, sentinel string) bool {
	if k.repKeeper == nil || author == "" || sentinel == "" {
		return false
	}
	if k.sameMember(ctx, author, sentinel) {
		return false
	}
	authorAddr, err := k.addressCodec.StringToBytes(author)
	if err != nil || !k.repKeeper.IsActiveMember(ctx, authorAddr) {
		return false
	}
	if m, err := k.repKeeper.GetMember(ctx, authorAddr); err == nil && m.InvitedBy != "" && k.sameMember(ctx, m.InvitedBy, sentinel) {
		return false
	}
	if sentinelAddr, err := k.addressCodec.StringToBytes(sentinel); err == nil {
		if m, err := k.repKeeper.GetMember(ctx, sentinelAddr); err == nil && m.InvitedBy != "" && k.sameMember(ctx, m.InvitedBy, author) {
			return false
		}
	}
	return true
}

// ProcessProposalAutoConfirm walks the auto-confirm queue for entries whose
// fire_at has elapsed and, for each still-pending proposal, either grants the
// one-time author-inactivity extension or auto-confirms it. Bounded per block by
// maxAutoConfirmPerBlock. Stale entries (no live proposal, or a fire_at that no
// longer matches the metadata) are dropped.
func (k Keeper) ProcessProposalAutoConfirm(ctx context.Context, now int64) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	params, perr := k.Params.Get(ctx)
	if perr != nil {
		params = types.DefaultParams()
	}
	timeout := params.AcceptProposalTimeout

	rng := new(collections.Range[collections.Pair[int64, uint64]]).
		EndInclusive(collections.Join(now, uint64(math.MaxUint64)))

	processed := 0
	return k.ProposalAutoConfirmQueue.Walk(ctx, rng, func(key collections.Pair[int64, uint64]) (bool, error) {
		if processed >= maxAutoConfirmPerBlock {
			return true, nil // stop
		}
		fireAt, threadID := key.K1(), key.K2()

		metadata, err := k.ThreadMetadata.Get(ctx, threadID)
		// Stale: thread gone, no pending proposal, or fire_at superseded.
		if err != nil || metadata.ProposedReplyId == 0 || metadata.ProposalFireAt != fireAt {
			if err := k.ProposalAutoConfirmQueue.Remove(ctx, key); err != nil {
				sdk.UnwrapSDKContext(ctx).Logger().Error("ProcessProposalAutoConfirm: ProposalAutoConfirmQueue.Remove failed", "err", err)
			}
			processed++
			return false, nil
		}

		// An accepted reply already exists — the author (or a prior confirm)
		// superseded this proposal. Drop the queue entry and clear the dangling
		// proposal WITHOUT confirming or rewarding: auto-confirm must never
		// overwrite an existing acceptance. (Phase A guard.)
		if metadata.AcceptedReplyId != 0 {
			k.dequeueProposalAutoConfirm(ctx, &metadata)
			metadata.ProposedReplyId = 0
			metadata.ProposedBy = ""
			metadata.ProposedAt = 0
			metadata.ProposalExtended = false
			if err := k.ThreadMetadata.Set(ctx, threadID, metadata); err != nil {
				sdk.UnwrapSDKContext(ctx).Logger().Error("ProcessProposalAutoConfirm: ThreadMetadata.Set failed", "err", err)
			}
			processed++
			return false, nil
		}

		// Determine the thread author for the activity check.
		thread, terr := k.Post.Get(ctx, threadID)
		if terr != nil {
			// Thread vanished — clear the proposal without reward.
			k.dequeueProposalAutoConfirm(ctx, &metadata)
			metadata.ProposedReplyId = 0
			metadata.ProposedBy = ""
			metadata.ProposedAt = 0
			metadata.ProposalExtended = false
			if err := k.ThreadMetadata.Set(ctx, threadID, metadata); err != nil {
				sdk.UnwrapSDKContext(ctx).Logger().Error("ProcessProposalAutoConfirm: ThreadMetadata.Set failed", "err", err)
			}
			processed++
			return false, nil
		}

		// Author-inactivity extension: if the author has shown no forum activity
		// since the proposal was submitted and has not already been granted the
		// grace window, extend once instead of auto-confirming.
		lastActive := k.getAuthorLastActive(ctx, thread.Author)
		if !metadata.ProposalExtended && lastActive <= metadata.ProposedAt {
			k.dequeueProposalAutoConfirm(ctx, &metadata)
			metadata.ProposalExtended = true
			if err := k.enqueueProposalAutoConfirm(ctx, &metadata, now+timeout); err != nil {
				return false, err
			}
			if err := k.ThreadMetadata.Set(ctx, threadID, metadata); err != nil {
				return false, err
			}
			sdkCtx.EventManager().EmitEvent(
				sdk.NewEvent(
					"accept_proposal_extended",
					sdk.NewAttribute("thread_id", fmt.Sprintf("%d", threadID)),
					sdk.NewAttribute("reason", "author_inactive"),
				),
			)
			processed++
			return false, nil
		}

		// Auto-confirm: same path as the manual confirm. It runs in a cache
		// context that is written only when the whole confirmation succeeds:
		// a transaction that fails is rolled back by the SDK, but here nothing
		// would undo the sentinel counters, the pair cooldown and the season
		// count written before a later step (the reward mint) failed.
		cacheCtx, writeCache := sdkCtx.CacheContext()
		err = k.confirmCurationProposal(cacheCtx, &metadata, now, true)
		if err == nil {
			err = k.ThreadMetadata.Set(cacheCtx, threadID, metadata)
		}
		if err != nil {
			sdkCtx.Logger().Error("auto-confirm failed", "thread_id", threadID, "error", err)
			// confirmCurationProposal mutated `metadata` in memory and wrote to
			// the discarded cache context only. Reload the stored copy and clear just the
			// proposal fields so the thread is freed (not wedged with a dangling
			// pending proposal that blocks future proposals and never resolves),
			// then drop the queue entry. accepted_reply_id is left untouched.
			if fresh, gerr := k.ThreadMetadata.Get(ctx, threadID); gerr == nil {
				fresh.ProposedReplyId = 0
				fresh.ProposedBy = ""
				fresh.ProposedAt = 0
				fresh.ProposalExtended = false
				fresh.ProposalFireAt = 0
				if err := k.ThreadMetadata.Set(ctx, threadID, fresh); err != nil {
					sdk.UnwrapSDKContext(ctx).Logger().Error("ProcessProposalAutoConfirm: ThreadMetadata.Set failed", "err", err)
				}
			}
			if err := k.ProposalAutoConfirmQueue.Remove(ctx, key); err != nil {
				sdk.UnwrapSDKContext(ctx).Logger().Error("ProcessProposalAutoConfirm: ProposalAutoConfirmQueue.Remove failed", "err", err)
			}
			processed++
			return false, nil
		}
		writeCache()
		processed++
		return false, nil
	})
}

// payCurationReward mints the configured curation DREAM reward to the sentinel.
func (k Keeper) payCurationReward(ctx context.Context, sentinel string) error {
	if k.repKeeper == nil {
		return nil
	}
	params, err := k.Params.Get(ctx)
	if err != nil {
		params = types.DefaultParams()
	}
	// Read the param directly: a non-positive reward means curation rewards are
	// disabled (mirrors the IsPositive fee guards in x/rep / x/blog). The value
	// is seeded by DefaultParams at genesis, so there is no unset/default case.
	reward := params.CurationDreamReward
	if reward.IsNil() || !reward.IsPositive() {
		return nil
	}
	addr, err := k.addressCodec.StringToBytes(sentinel)
	if err != nil {
		return errorsmod.Wrap(err, "invalid sentinel address")
	}
	if err := k.repKeeper.MintDREAM(ctx, addr, reward); err != nil {
		return errorsmod.Wrap(err, "failed to mint curation reward")
	}
	return nil
}
