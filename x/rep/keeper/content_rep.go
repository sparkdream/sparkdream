package keeper

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"
)

// Content reputation (docs/x-rep-spec.md, "Content reputation").
//
// A conviction stake on a content item (MsgStake on a blog post, a blog
// reply, a forum post or a collection) is a signal that the content matters.
// It also earns the content's author reputation, per tag, once per rep epoch:
//
//	rep = staked DREAM * content_rep_per_dream_per_epoch
//
// summed over the item's stakes whose staker is ESTABLISHED or higher, when
// the author is an active member, the content is live and, for dreams and
// dream replies, the author bond is at least content_rep_min_author_bond. An
// author is credited at most max_content_rep_per_author_per_epoch per epoch
// across everything they wrote. The reputation is the per-tag forum
// reputation of the member record, which counts toward PROVISIONAL and
// ESTABLISHED only (member.go).
//
// What each item earned is kept per item (ContentRepRecord) so that a
// standing verdict against the content takes back exactly that:
// ClawBackContentRep, called by x/forum and x/collect when a sentinel hide
// stands and by UpholdContentChallenge, and by the owning module when the
// author deletes the content (deletion forfeits what it earned, or deleting
// ahead of a verdict would keep it). Content no verdict can reach, an
// unbonded dream, earns nothing.

// contentRepSource returns the module that owns content of targetType, or
// nil when it is not wired or cannot describe its content.
func (k Keeper) contentRepSource(targetType types.StakeTargetType) types.ContentRepSource {
	var owner any
	switch targetType {
	case types.StakeTargetType_STAKE_TARGET_FORUM_CONTENT:
		owner = k.late.forumKeeper
	case types.StakeTargetType_STAKE_TARGET_BLOG_CONTENT,
		types.StakeTargetType_STAKE_TARGET_BLOG_REPLY_CONTENT:
		owner = k.late.blogKeeper
	case types.StakeTargetType_STAKE_TARGET_COLLECTION_CONTENT:
		owner = k.late.collectKeeper
	}
	src, _ := owner.(types.ContentRepSource)
	return src
}

// startContentRepPass is called when a per-epoch stake pass starts. The pass
// counts the stakes that existed when the previous pass started, so a stake
// earns only after being held for a whole epoch and staking just before a
// pass earns nothing. The first pass ever counts every stake.
func (k Keeper) startContentRepPass(ctx context.Context) error {
	now := sdk.UnwrapSDKContext(ctx).BlockTime().Unix()
	cutoff, err := k.ContentRepPassStart.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		cutoff = now
	} else if err != nil {
		return err
	}
	if err := k.ContentRepCutoff.Set(ctx, cutoff); err != nil {
		return err
	}
	return k.ContentRepPassStart.Set(ctx, now)
}

// accrueContentRepBestEffort credits content reputation for one batch of
// content conviction stakes in a cache context, and logs a failure instead
// of returning it: the stake pass it rides must not stop for it.
func (k Keeper) accrueContentRepBestEffort(ctx context.Context, params types.Params, stakes []types.Stake) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	cacheCtx, write := sdkCtx.CacheContext()
	if err := k.accrueContentRep(cacheCtx, params, stakes); err != nil {
		sdkCtx.Logger().Error("content reputation accrual failed", "error", err)
		return
	}
	write()
}

// contentKey identifies a content item among the conviction target types.
type contentKey struct {
	targetType types.StakeTargetType
	targetID   uint64
}

// accrueContentRep credits the authors of the content the given stakes are
// on, one epoch's worth, and re-evaluates the trust level of every author it
// credited. stakes are content conviction stakes with a positive amount.
func (k Keeper) accrueContentRep(ctx context.Context, params types.Params, stakes []types.Stake) error {
	if !params.ContentRepEnabled() || len(stakes) == 0 {
		return nil
	}
	// Nothing is credited while a season transition runs: the transition
	// archives and resets this reputation member by member and moves the
	// season number, and a credit landing between the two would be recorded
	// under one season and reset with the other.
	if k.InMaintenanceMode(ctx) {
		return nil
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	cutoff, err := k.ContentRepCutoff.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		cutoff = sdkCtx.BlockTime().Unix()
	} else if err != nil {
		return err
	}
	passEpoch, err := k.DecayPassEpoch.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		passEpoch = commontypes.Saturate[uint64](epochAt(ctx, params))
	} else if err != nil {
		return err
	}
	seasonInt, err := k.GetCurrentSeason(ctx)
	if err != nil {
		return err
	}
	season := commontypes.Saturate[uint64](seasonInt)

	// Staked DREAM per content item from stakers who may earn the author
	// reputation: active, ESTABLISHED or higher, stake held a whole epoch.
	stakerEligible := make(map[string]bool)
	backing := make(map[contentKey]math.Int)
	for _, stake := range stakes {
		if !types.IsContentConvictionType(stake.TargetType) ||
			stake.Amount.IsNil() || !stake.Amount.IsPositive() || stake.CreatedAt > cutoff {
			continue
		}
		staker := k.Canonical(ctx, stake.Staker)
		eligible, seen := stakerEligible[staker]
		if !seen {
			member, mErr := k.Member.Get(ctx, staker)
			eligible = mErr == nil &&
				member.Status == types.MemberStatus_MEMBER_STATUS_ACTIVE &&
				member.TrustLevel >= types.ContentRepMinStakerTrustLevel
			stakerEligible[staker] = eligible
		}
		if !eligible {
			continue
		}
		key := contentKey{stake.TargetType, stake.TargetId}
		if cur, ok := backing[key]; ok {
			backing[key] = cur.Add(stake.Amount)
		} else {
			backing[key] = stake.Amount
		}
	}

	// Sorted: map order is random and the writes below must be the same on
	// every node (the per-author cap is consumed first come, first served).
	keys := make([]contentKey, 0, len(backing))
	for key := range backing {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].targetType != keys[j].targetType {
			return keys[i].targetType < keys[j].targetType
		}
		return keys[i].targetID < keys[j].targetID
	})

	// One epoch's worth per pass, whatever the pass stands for. A pass that
	// catches up several epochs (after a halt, or a pass that outlived its
	// epoch) still credits one: the per-author cap is one epoch's, and
	// scaling the rate without it would pay small authors for the missed
	// epochs while capped ones lost them.
	rate := params.ContentRepPerDreamPerEpoch
	credited := make(map[string]struct{})
	for _, key := range keys {
		amountDream := math.LegacyNewDecFromInt(backing[key]).QuoInt64(1_000_000)
		author, err := k.creditContentRep(ctx, params, key, amountDream.Mul(rate), passEpoch, season)
		if err != nil {
			return err
		}
		if author != "" {
			credited[author] = struct{}{}
		}
	}

	// This reputation counts toward PROVISIONAL and ESTABLISHED, and nothing
	// else re-evaluates a member's trust level until their next completed
	// interim or initiative. Without this an author who crossed a threshold
	// through content would stay where they were, and so would what hangs on
	// the level: the inviter's held invitation stake, the trust tree leaf,
	// the season's established hook. Sorted for a deterministic order; best
	// effort, since a failed re-evaluation must not undo the credit.
	authors := make([]string, 0, len(credited))
	for author := range credited {
		authors = append(authors, author)
	}
	sort.Strings(authors)
	for _, author := range authors {
		addr, err := k.addressCodec.StringToBytes(author)
		if err != nil {
			continue
		}
		if err := k.UpdateTrustLevel(ctx, addr); err != nil {
			sdkCtx.Logger().Error("trust level update after content reputation failed", "member", author, "error", err)
		}
	}
	return nil
}

// creditContentRep credits up to `earned` reputation to the author of one
// content item, within the author's cap for passEpoch, and adds what was
// credited to the item's record. Content that may not earn (not found, not
// live, author not an active member, a dream below the bond minimum) is
// skipped without error. It returns the author it credited, "" when nothing
// was credited.
func (k Keeper) creditContentRep(ctx context.Context, params types.Params, key contentKey, earned math.LegacyDec, passEpoch, season uint64) (string, error) {
	if !earned.IsPositive() {
		return "", nil
	}
	src := k.contentRepSource(key.targetType)
	if src == nil {
		return "", nil
	}
	info, err := src.ContentRepInfo(ctx, key.targetType, key.targetID)
	if err != nil || !info.Live || info.Author == "" {
		return "", nil
	}
	// The author as the member that now carries the address. An anonymous
	// post's author is the x/shield account, which is no member.
	author := k.Canonical(ctx, info.Author)
	member, err := k.Member.Get(ctx, author)
	if err != nil || member.Status != types.MemberStatus_MEMBER_STATUS_ACTIVE {
		return "", nil
	}
	authorAddr, err := k.addressCodec.StringToBytes(author)
	if err != nil {
		return "", nil
	}
	if types.ContentRepRequiresBond(key.targetType) && !k.contentBondCoversRep(ctx, params, key) {
		return "", nil
	}

	// The author's cap for this epoch.
	credited := math.LegacyZeroDec()
	counter, err := k.ContentRepAuthorCounter.Get(ctx, author)
	if err == nil {
		if counter.Epoch == passEpoch && !counter.Credited.IsNil() {
			credited = counter.Credited
		}
	} else if !errors.Is(err, collections.ErrNotFound) {
		return "", err
	}
	headroom := params.MaxContentRepPerAuthorPerEpoch.Sub(credited)
	if !headroom.IsPositive() {
		return "", nil
	}
	grant := math.LegacyMinDec(earned, headroom)

	tags := info.Tags
	if len(tags) == 0 {
		tags = []string{types.ReservedTagUntagged}
	}
	// Truncated, so the tags never add up to more than the grant (and the
	// author's cap).
	perTag := grant.QuoTruncate(math.LegacyNewDec(int64(len(tags))))
	if !perTag.IsPositive() {
		return "", nil
	}

	record, err := k.contentRepRecordFor(ctx, key.targetType, key.targetID, author, season)
	if err != nil {
		return "", err
	}
	if record.Barred {
		// An upheld content challenge ended this item's earning.
		return "", nil
	}

	total := math.LegacyZeroDec()
	for _, tag := range tags {
		if err := k.AddForumRep(ctx, authorAddr, tag, perTag); err != nil {
			sdk.UnwrapSDKContext(ctx).Logger().Error("content reputation credit failed",
				"target_type", key.targetType.String(), "target_id", key.targetID, "author", author, "tag", tag, "error", err)
			continue
		}
		record.AddAmount(tag, perTag)
		total = total.Add(perTag)
	}
	if !total.IsPositive() {
		return "", nil
	}
	if err := k.ContentRepRecord.Set(ctx, collections.Join(int32(key.targetType), key.targetID), record); err != nil {
		return "", err
	}
	if err := k.ContentRepAuthorCounter.Set(ctx, author, types.ContentRepAuthorCounter{
		Author: author, Epoch: passEpoch, Credited: credited.Add(total),
	}); err != nil {
		return "", err
	}

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"content_rep_accrued",
		sdk.NewAttribute("target_type", key.targetType.String()),
		sdk.NewAttribute("target_id", fmt.Sprintf("%d", key.targetID)),
		sdk.NewAttribute("author", author),
		sdk.NewAttribute("amount", total.String()),
		sdk.NewAttribute("epoch", fmt.Sprintf("%d", passEpoch)),
	))
	return author, nil
}

// contentRepRecordFor returns the content item's record to add to: the
// stored one when it belongs to this season and this author, else a new one.
// A record of an earlier season describes reputation the season reset
// cleared, and one of another member (content that changed hands) describes
// reputation this author never received. The same member under a migrated
// key keeps the record, which then follows the canonical address. A barred
// record is returned as it is: the caller must not add to it.
func (k Keeper) contentRepRecordFor(ctx context.Context, targetType types.StakeTargetType, targetID uint64, author string, season uint64) (types.ContentRepRecord, error) {
	record, err := k.ContentRepRecord.Get(ctx, collections.Join(int32(targetType), targetID))
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return types.ContentRepRecord{}, err
	}
	if err == nil && record.Barred {
		// A barred item stays barred whatever the season or the author.
		return record, nil
	}
	if err != nil || record.Season != season || !k.SameMember(ctx, record.Author, author) {
		return types.ContentRepRecord{TargetType: targetType, TargetId: targetID, Author: author, Season: season}, nil
	}
	record.Author = author
	return record, nil
}

// contentBondCoversRep reports whether the content's author bond is in place
// and at least content_rep_min_author_bond. Read at every accrual, so a bond
// withdrawn below the minimum stops the content earning.
func (k Keeper) contentBondCoversRep(ctx context.Context, params types.Params, key contentKey) bool {
	bond, err := k.GetAuthorBond(ctx, types.ContentTypeToAuthorBondType(key.targetType), key.targetID)
	if err != nil || bond.Amount.IsNil() || !bond.Amount.IsPositive() {
		return false
	}
	minBond := params.ContentRepMinAuthorBond
	return minBond.IsNil() || bond.Amount.GTE(minBond)
}

// ClawBackContentRep takes back from the author the reputation the content
// item earned this season and drops the item's record. Called when a verdict
// against the content stands: a sentinel hide on a forum post or a
// collection that was not overturned, or an upheld content challenge.
// targetType may be the content conviction type or its author-bond type.
//
// The deduction is floored at zero per tag and best effort: an author who is
// no longer an active member has no reputation left to take.
func (k Keeper) ClawBackContentRep(ctx context.Context, targetType types.StakeTargetType, targetID uint64) error {
	targetType = types.AuthorBondTypeToContentType(targetType)
	if !types.IsContentConvictionType(targetType) {
		return types.ErrNotContentTargetType
	}
	recordKey := collections.Join(int32(targetType), targetID)
	record, err := k.ContentRepRecord.Get(ctx, recordKey)
	if errors.Is(err, collections.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if record.Barred {
		// Nothing left to take: it was taken when the item was barred.
		return nil
	}
	if err := k.ContentRepRecord.Remove(ctx, recordKey); err != nil {
		return err
	}

	// A record of an earlier season describes reputation the season reset
	// already cleared; deducting it would take this season's.
	seasonInt, err := k.GetCurrentSeason(ctx)
	if err != nil {
		return err
	}
	if record.Season != commontypes.Saturate[uint64](seasonInt) {
		return nil
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	author := k.Canonical(ctx, record.Author)
	authorAddr, err := k.addressCodec.StringToBytes(author)
	if err != nil {
		return nil
	}
	total := math.LegacyZeroDec()
	for _, a := range record.Amounts {
		if a.Amount.IsNil() || !a.Amount.IsPositive() {
			continue
		}
		if err := k.DeductForumRep(ctx, authorAddr, a.Tag, a.Amount); err != nil {
			sdkCtx.Logger().Warn("content reputation clawback failed",
				"target_type", targetType.String(), "target_id", targetID, "author", author, "tag", a.Tag, "error", err)
			continue
		}
		total = total.Add(a.Amount)
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		"content_rep_clawed_back",
		sdk.NewAttribute("target_type", targetType.String()),
		sdk.NewAttribute("target_id", fmt.Sprintf("%d", targetID)),
		sdk.NewAttribute("author", author),
		sdk.NewAttribute("amount", total.String()),
	))
	return nil
}

// AdoptContentRep adds reputation that was already credited to author for a
// content item, per tag, to the item's record, so a later verdict takes it
// back too. It credits nothing itself. Used by the x/forum v3 migration to
// carry over what forum's retired post conviction stakes had credited; it
// reads no x/rep params, so it is safe before x/rep's own migration has run.
func (k Keeper) AdoptContentRep(ctx context.Context, targetType types.StakeTargetType, targetID uint64, author string, amounts map[string]math.LegacyDec) error {
	if !types.IsContentConvictionType(targetType) {
		return types.ErrNotContentTargetType
	}
	if author == "" || len(amounts) == 0 {
		return nil
	}
	author = k.Canonical(ctx, author)
	seasonInt, err := k.GetCurrentSeason(ctx)
	if err != nil {
		return err
	}
	season := commontypes.Saturate[uint64](seasonInt)

	recordKey := collections.Join(int32(targetType), targetID)
	record, err := k.contentRepRecordFor(ctx, targetType, targetID, author, season)
	if err != nil {
		return err
	}
	if record.Barred {
		return nil
	}
	authorAddr, err := k.addressCodec.StringToBytes(author)
	if err != nil {
		return nil
	}

	tags := make([]string, 0, len(amounts))
	for tag := range amounts {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	added := false
	for _, tag := range tags {
		amount := amounts[tag]
		if amount.IsNil() || !amount.IsPositive() {
			continue
		}
		// A record never claims more than the author holds in the tag this
		// season. What is adopted may have been credited before the last
		// season reset, which cleared it; without the bound a later verdict
		// would deduct reputation other content earned since.
		recorded := math.LegacyZeroDec()
		for _, a := range record.Amounts {
			if a.Tag == tag {
				recorded = a.Amount
			}
		}
		if room := k.GetForumRep(ctx, authorAddr, tag).Sub(recorded); amount.GT(room) {
			amount = room
		}
		if !amount.IsPositive() {
			continue
		}
		record.AddAmount(tag, amount)
		added = true
	}
	if !added {
		return nil
	}
	return k.ContentRepRecord.Set(ctx, recordKey, record)
}

// BarContentRep ends a content item's earning for good: called when a
// content challenge against it is upheld, after ClawBackContentRep. The
// verdict says the content should not have earned, and for a forum post or
// a collection it changes nothing else (the item stays live and needs no
// bond), so without the bar the same stakes would credit the author again
// from the next pass. targetType may be the content conviction type or its
// author-bond type.
func (k Keeper) BarContentRep(ctx context.Context, targetType types.StakeTargetType, targetID uint64, author string) error {
	targetType = types.AuthorBondTypeToContentType(targetType)
	if !types.IsContentConvictionType(targetType) {
		return types.ErrNotContentTargetType
	}
	if author == "" {
		// A record must name its author (genesis validation).
		return fmt.Errorf("content rep bar for %s/%d: author must be set", targetType, targetID)
	}
	seasonInt, err := k.GetCurrentSeason(ctx)
	if err != nil {
		return err
	}
	return k.ContentRepRecord.Set(ctx, collections.Join(int32(targetType), targetID), types.ContentRepRecord{
		TargetType: targetType,
		TargetId:   targetID,
		Author:     k.Canonical(ctx, author),
		Season:     commontypes.Saturate[uint64](seasonInt),
		Barred:     true,
	})
}

// GetContentRepRecord returns the reputation a content item earned its
// author this season; found is false when it earned none (a record of an
// earlier season counts as none). A barred record is returned whatever its
// season.
func (k Keeper) GetContentRepRecord(ctx context.Context, targetType types.StakeTargetType, targetID uint64) (types.ContentRepRecord, bool, error) {
	record, err := k.ContentRepRecord.Get(ctx, collections.Join(int32(targetType), targetID))
	if errors.Is(err, collections.ErrNotFound) {
		return types.ContentRepRecord{}, false, nil
	}
	if err != nil {
		return types.ContentRepRecord{}, false, err
	}
	seasonInt, err := k.GetCurrentSeason(ctx)
	if err != nil {
		return types.ContentRepRecord{}, false, err
	}
	if !record.Barred && record.Season != commontypes.Saturate[uint64](seasonInt) {
		return types.ContentRepRecord{}, false, nil
	}
	return record, true, nil
}

// MigrateContentRep is part of the v2 -> v3 migration. Content reputation
// adds three governance values that decode as unset on a running network
// (unset, no conviction stake earns anything), so it sets them to this
// build's defaults, and it reserves the tag untagged content is credited
// under. A member-created tag of that name stays registered and on the posts
// that carry it; reserving it only keeps it off new posts.
func (k Keeper) MigrateContentRep(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	if err == nil {
		defaults := types.DefaultParams()
		params.ContentRepPerDreamPerEpoch = defaults.ContentRepPerDreamPerEpoch
		params.MaxContentRepPerAuthorPerEpoch = defaults.MaxContentRepPerAuthorPerEpoch
		params.ContentRepMinAuthorBond = defaults.ContentRepMinAuthorBond
		if err := k.Params.Set(ctx, params); err != nil {
			return err
		}
	}
	return k.SetReservedTag(ctx, types.ReservedTag{
		Name: types.ReservedTagUntagged, Authority: types.ModuleName, MembersCanUse: false,
	})
}
