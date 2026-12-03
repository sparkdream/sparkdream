package types

import (
	"context"
	"fmt"

	"cosmossdk.io/math"

	commontypes "sparkdream/x/common/types"
)

// Content reputation (docs/x-rep-spec.md, "Content reputation"): a conviction
// stake on a content item also earns the item's author reputation, per tag.
// The three values below are governance-only params.

// ReservedTagUntagged is the tag content reputation is credited under when
// the content, and for a reply the thread or post it answers, carries no
// tag. Reserved, so no post can be tagged with it by hand.
const ReservedTagUntagged = "untagged"

var (
	// DefaultContentRepPerDreamPerEpoch is the reputation one staked DREAM
	// earns the author per rep epoch (a day on networks): 0.05, so 10 DREAM
	// backing a post for 14 days earn its author 7 reputation.
	DefaultContentRepPerDreamPerEpoch = math.LegacyNewDecWithPrec(5, 2)

	// DefaultMaxContentRepPerAuthorPerEpoch is the content reputation one
	// author may be credited per rep epoch across all content and tags: 5,
	// so content alone takes 10 days to supply the 50 reputation of
	// PROVISIONAL and 40 days the 200 of ESTABLISHED.
	DefaultMaxContentRepPerAuthorPerEpoch = math.LegacyNewDec(5)

	// DefaultContentRepMinAuthorBond is the author bond a dream or a dream
	// reply needs to earn content reputation: 100 DREAM, the bond blog asks
	// for media, enough to be worth a challenger's stake.
	DefaultContentRepMinAuthorBond = commontypes.DefaultMediaAuthorBondMin
)

// ContentRepMinStakerTrustLevel is the trust level a staker needs for the
// stake to earn the author reputation. Stakes below it still count as
// conviction. Compiled: content reputation counts toward PROVISIONAL and
// ESTABLISHED, so members who are not yet ESTABLISHED themselves must not be
// able to lift each other there.
const ContentRepMinStakerTrustLevel = TrustLevel_TRUST_LEVEL_ESTABLISHED

// ValidateContentRepParams checks the content reputation params. An unset
// value is valid and reads as off: params stored before the fields existed
// must keep validating when another param is changed.
func ValidateContentRepParams(rate, authorCap math.LegacyDec, minBond math.Int) error {
	if !rate.IsNil() && rate.IsNegative() {
		return fmt.Errorf("content rep per dream per epoch must be non-negative: %s", rate)
	}
	if !authorCap.IsNil() && authorCap.IsNegative() {
		return fmt.Errorf("max content rep per author per epoch must be non-negative: %s", authorCap)
	}
	if !minBond.IsNil() && minBond.IsNegative() {
		return fmt.Errorf("content rep min author bond must be non-negative: %s", minBond)
	}
	return nil
}

// ContentRepEnabled reports whether conviction stakes earn authors
// reputation at all: both the rate and the per-author cap must be positive.
func (p Params) ContentRepEnabled() bool {
	return !p.ContentRepPerDreamPerEpoch.IsNil() && p.ContentRepPerDreamPerEpoch.IsPositive() &&
		!p.MaxContentRepPerAuthorPerEpoch.IsNil() && p.MaxContentRepPerAuthorPerEpoch.IsPositive()
}

// ContentRepRequiresBond reports whether content of this conviction target
// type earns reputation only while its author bond is at least
// content_rep_min_author_bond. That is the content no moderator can hide:
// dreams and dream replies, where an upheld content challenge, which needs a
// bond, is the only verdict that can take the reputation back. Forum posts
// and collections can be hidden by a sentinel whether bonded or not.
func ContentRepRequiresBond(t StakeTargetType) bool {
	switch t {
	case StakeTargetType_STAKE_TARGET_BLOG_CONTENT,
		StakeTargetType_STAKE_TARGET_BLOG_REPLY_CONTENT:
		return true
	default:
		return false
	}
}

// ContentRepInfo is what x/rep needs to know about a content item to credit
// its author reputation.
type ContentRepInfo struct {
	// Author is the content's author or owner as stored on the content.
	Author string
	// Tags are the tags the reputation is credited under: the content's own
	// or, for a reply that has none, those of the thread or post it answers.
	// Empty when there are none (x/rep then uses ReservedTagUntagged).
	Tags []string
	// Live is false while the content is hidden, deleted or archived: it
	// earns nothing then.
	Live bool
}

// ContentRepSource is implemented by the modules that own stakeable content
// (x/forum, x/blog, x/collect). x/rep reaches it through the keepers it
// already holds for the self-stake check, by type assertion, so a stub
// keeper that does not implement it simply earns nothing.
type ContentRepSource interface {
	// ContentRepInfo describes the content item of the given conviction
	// target type. An error means the item does not exist.
	ContentRepInfo(ctx context.Context, targetType StakeTargetType, targetID uint64) (ContentRepInfo, error)
}

// Total is the sum of the record's per-tag amounts.
func (r ContentRepRecord) Total() math.LegacyDec {
	total := math.LegacyZeroDec()
	for _, a := range r.Amounts {
		if !a.Amount.IsNil() {
			total = total.Add(a.Amount)
		}
	}
	return total
}

// AddAmount adds amount to the record's tag entry, keeping the entries in
// the order their tags were first credited.
func (r *ContentRepRecord) AddAmount(tag string, amount math.LegacyDec) {
	for i := range r.Amounts {
		if r.Amounts[i].Tag == tag {
			r.Amounts[i].Amount = r.Amounts[i].Amount.Add(amount)
			return
		}
	}
	r.Amounts = append(r.Amounts, ContentRepTagAmount{Tag: tag, Amount: amount})
}
