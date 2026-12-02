package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	"cosmossdk.io/collections/indexes"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/season/types"
)

// Nominations take support, one member one voice. A member's MsgNominate on
// content that is already nominated adds a NominationSupport record to that
// nomination; nothing is staked. Three rules decide what a member may
// support and whether the support counts (spec "Support rules"):
//
//  1. Independence: a member one invitation hop from the content's author
//     (the author's inviter, or someone the author invited) cannot nominate
//     the content. Refused at the message.
//  2. No trading: when two members support each other's content in the same
//     season, neither support counts. Both records are kept; the counts
//     follow the pair index, so withdrawing one side makes the other count
//     again.
//  3. One voice per author: a member supports at most one nomination of a
//     given author per season. Refused at the message.
//
// The author may nominate their own content; that support is recorded with
// self set and never counts.
//
// Nomination.supporter_count is the number of supports that count and is
// kept in step here, so the payout ranks nominations without reading any
// support record.

// NominationSupportIndexes are the secondary indexes of NominationSupport.
type NominationSupportIndexes struct {
	// BySupporter: (supporter, (nominationID, supporter)), so the zeroing
	// hook reads one member's support instead of the whole table.
	BySupporter *indexes.Multi[string, collections.Pair[uint64, string], types.NominationSupport]
}

func (i NominationSupportIndexes) IndexesList() []collections.Index[collections.Pair[uint64, string], types.NominationSupport] {
	return []collections.Index[collections.Pair[uint64, string], types.NominationSupport]{i.BySupporter}
}

func newNominationSupportIndexes(sb *collections.SchemaBuilder) NominationSupportIndexes {
	return NominationSupportIndexes{
		BySupporter: indexes.NewMulti(sb, types.NominationSupportsBySupporterKey, "nomination_support_by_supporter",
			collections.StringKey, collections.PairKeyCodec(collections.Uint64Key, collections.StringKey),
			func(_ collections.Pair[uint64, string], v types.NominationSupport) (string, error) {
				return v.Supporter, nil
			}),
	}
}

// supportPair finds the nomination through which supporter backs author in
// a season. Both sides are read through their recent addresses, so a member
// who migrated keys inside the season is still one member. The recent
// horizon is longer than a season, which is all a message handler needs:
// the rules only ever compare support of the season in progress.
func (k Keeper) supportPair(ctx context.Context, season uint64, supporter, author string) (uint64, bool, error) {
	return k.supportPairAmong(ctx, season, k.recentAddressesOf(ctx, supporter), k.recentAddressesOf(ctx, author))
}

// supportPairAll is supportPair over every address either member ever held.
// Queries and invariants only (never a message handler): a nomination is
// kept for snapshot_retention_seasons, longer than the recent horizon, so
// reading an old season needs the full history.
func (k Keeper) supportPairAll(ctx context.Context, season uint64, supporter, author string) (uint64, bool, error) {
	return k.supportPairAmong(ctx, season, k.allAddressesOf(ctx, supporter), k.allAddressesOf(ctx, author))
}

func (k Keeper) supportPairAmong(ctx context.Context, season uint64, supporters, authors []string) (uint64, bool, error) {
	for _, s := range supporters {
		for _, a := range authors {
			id, err := k.NominationSupportPair.Get(ctx, collections.Join3(season, s, a))
			if err == nil {
				return id, true, nil
			}
			if !errors.Is(err, collections.ErrNotFound) {
				return 0, false, err
			}
		}
	}
	return 0, false, nil
}

// supportCounts reports whether a stored support counts toward its
// nomination: not the author's own, and not returned by the author on the
// supporter's content in the same season. For support of the season in
// progress (the payout's floor count).
func (k Keeper) supportCounts(ctx context.Context, sup types.NominationSupport) (bool, error) {
	if sup.Self {
		return false, nil
	}
	if sup.Author == "" {
		return true, nil
	}
	_, traded, err := k.supportPair(ctx, sup.Season, sup.Author, sup.Supporter)
	return !traded, err
}

// supportCountsAll is supportCounts read through every address the two
// members ever held. Queries and invariants only.
func (k Keeper) supportCountsAll(ctx context.Context, sup types.NominationSupport) (bool, error) {
	if sup.Self {
		return false, nil
	}
	if sup.Author == "" {
		return true, nil
	}
	_, traded, err := k.supportPairAll(ctx, sup.Season, sup.Author, sup.Supporter)
	return !traded, err
}

// nominationsOpen reports whether the nominations of the given season can
// still change: it is the season in progress and its retro rewards have not
// been paid. From the payout on, and for every earlier season, a
// nomination's supporters and counts are history: nothing adds, withdraws
// or recounts them (they are only pruned, whole, at their retention).
func (k Keeper) nominationsOpen(ctx context.Context, season uint64) (bool, error) {
	cur, err := k.Season.Get(ctx)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if cur.Number != season {
		return false, nil
	}
	st, err := k.SeasonTransitionState.Get(ctx)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return true, nil
		}
		return false, err
	}
	switch st.Phase {
	case types.TransitionPhase_TRANSITION_PHASE_UNSPECIFIED, types.TransitionPhase_TRANSITION_PHASE_RETRO_REWARDS:
		// No transition, or the payout block has not run yet.
		return true, nil
	default:
		return false, nil
	}
}

// nominationsHeldAmong is the number of nominations a member holds in a
// season, summed over the member's recent addresses (aliases).
func (k Keeper) nominationsHeldAmong(ctx context.Context, season uint64, aliases []string) (uint64, error) {
	var total uint64
	for _, alias := range aliases {
		n, err := k.NominationCountBy.Get(ctx, collections.Join(season, alias))
		if err != nil && !errors.Is(err, collections.ErrNotFound) {
			return 0, err
		}
		total += n
	}
	return total, nil
}

func (k Keeper) bumpNominationsHeld(ctx context.Context, season uint64, member string, delta int) error {
	key := collections.Join(season, member)
	n, err := k.NominationCountBy.Get(ctx, key)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	if delta > 0 {
		return k.NominationCountBy.Set(ctx, key, n+1)
	}
	if n <= 1 {
		if n == 0 {
			return nil
		}
		return k.NominationCountBy.Remove(ctx, key)
	}
	return k.NominationCountBy.Set(ctx, key, n-1)
}

// supportParties are the two members of a support, each with its recent
// addresses (canonical first), read once per message. Every rule compares
// the same two members, and each rep alias lookup reads the tombstone and
// migration indexes (and, for a member who migrated, the epoch), so
// reading them per rule would repeat those reads for the same answer.
type supportParties struct {
	supporter        string
	supporterAliases []string
	// authorAliases is empty when the content has no author.
	authorAliases []string
}

func (k Keeper) supportPartiesOf(ctx context.Context, supporter, author string) supportParties {
	p := supportParties{supporter: supporter, supporterAliases: k.recentAddressesOf(ctx, supporter)}
	if author != "" {
		p.authorAliases = k.recentAddressesOf(ctx, author)
	}
	return p
}

// self reports whether the supporter is the author (same canonical address).
func (p supportParties) self() bool {
	return len(p.authorAliases) > 0 && p.supporterAliases[0] == p.authorAliases[0]
}

// addSupport records supporter's support of nom and updates the counts on
// nom, which the caller saves. It applies the support rules; maxHeld is
// max_nominations_per_member. Returns whether the support counts.
func (k Keeper) addSupport(ctx context.Context, nom *types.Nomination, supporter string, maxHeld uint64) (bool, error) {
	return k.addSupportAs(ctx, nom, k.supportPartiesOf(ctx, supporter, nom.Author), maxHeld)
}

// addSupportAs is addSupport with the parties already read (supportPartiesOf
// with nom.Author).
func (k Keeper) addSupportAs(ctx context.Context, nom *types.Nomination, parties supportParties, maxHeld uint64) (bool, error) {
	supporter := parties.supporter
	self := parties.self()

	// One nomination of a given content per member.
	for _, alias := range parties.supporterAliases {
		has, err := k.NominationSupport.Has(ctx, collections.Join(nom.Id, alias))
		if err != nil {
			return false, err
		}
		if has {
			return false, types.ErrAlreadyNominated
		}
	}

	held, err := k.nominationsHeldAmong(ctx, nom.Season, parties.supporterAliases)
	if err != nil {
		return false, err
	}
	if held >= maxHeld {
		return false, errorsmod.Wrapf(types.ErrMaxNominationsReached,
			"already have %d nominations (max %d)", held, maxHeld)
	}

	paired := !self && nom.Author != ""
	if paired {
		// Rule 1: independence from the author.
		if k.late.repKeeper != nil && !k.late.repKeeper.IsStakerExternal(ctx, supporter, nom.Author) {
			return false, types.ErrNominationNotIndependent
		}
		// Rule 3: one voice per author.
		other, found, err := k.supportPairAmong(ctx, nom.Season, parties.supporterAliases, parties.authorAliases)
		if err != nil {
			return false, err
		}
		if found {
			return false, errorsmod.Wrapf(types.ErrAuthorAlreadyNominated, "nomination %d", other)
		}
	}

	sup := types.NominationSupport{
		NominationId:   nom.Id,
		Supporter:      supporter,
		Author:         nom.Author,
		Season:         nom.Season,
		CreatedAtBlock: sdk.UnwrapSDKContext(ctx).BlockHeight(),
		Self:           self,
	}
	if err := k.NominationSupport.Set(ctx, collections.Join(nom.Id, supporter), sup); err != nil {
		return false, err
	}
	if err := k.bumpNominationsHeld(ctx, nom.Season, supporter, 1); err != nil {
		return false, err
	}
	nom.TotalSupporters++

	counted := !self
	if paired {
		// Rule 2: the author already supports this member's content, so the
		// two cancel. The author's support counted until now (rule 3 means
		// this member had no support of the author before).
		tradedID, traded, err := k.supportPairAmong(ctx, nom.Season, parties.authorAliases, parties.supporterAliases)
		if err != nil {
			return false, err
		}
		if traded {
			counted = false
			if err := k.adjustSupporterCount(ctx, tradedID, -1); err != nil {
				return false, err
			}
		}
		if err := k.NominationSupportPair.Set(ctx, collections.Join3(nom.Season, supporter, nom.Author), nom.Id); err != nil {
			return false, err
		}
	}
	if counted {
		nom.SupporterCount++
	}
	return counted, nil
}

// removeSupport deletes a support record and brings the counts back in
// step: the nomination loses the supporter, and support the author had
// traded with this member counts again.
func (k Keeper) removeSupport(ctx context.Context, sup types.NominationSupport) error {
	if err := commontypes.RemoveIndexed(ctx, k.NominationSupport, collections.Join(sup.NominationId, sup.Supporter)); err != nil {
		return err
	}
	if err := k.bumpNominationsHeld(ctx, sup.Season, sup.Supporter, -1); err != nil {
		return err
	}

	counted := !sup.Self
	if !sup.Self && sup.Author != "" {
		if err := k.NominationSupportPair.Remove(ctx, collections.Join3(sup.Season, sup.Supporter, sup.Author)); err != nil {
			return err
		}
		tradedID, traded, err := k.supportPair(ctx, sup.Season, sup.Author, sup.Supporter)
		if err != nil {
			return err
		}
		if traded {
			// This support did not count; the author's now does.
			counted = false
			if err := k.adjustSupporterCount(ctx, tradedID, 1); err != nil {
				return err
			}
		}
	}

	nom, err := k.Nomination.Get(ctx, sup.NominationId)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return nil
		}
		return err
	}
	if nom.TotalSupporters > 0 {
		nom.TotalSupporters--
	}
	if counted && nom.SupporterCount > 0 {
		nom.SupporterCount--
	}
	return k.SetNomination(ctx, nom)
}

// adjustSupporterCount moves another nomination's counted supporters by one.
func (k Keeper) adjustSupporterCount(ctx context.Context, nominationID uint64, delta int) error {
	nom, err := k.Nomination.Get(ctx, nominationID)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return nil
		}
		return err
	}
	switch {
	case delta > 0:
		nom.SupporterCount++
	case nom.SupporterCount > 0:
		nom.SupporterCount--
	}
	return k.SetNomination(ctx, nom)
}

// walkNominationSupport walks the support records of one nomination.
func (k Keeper) walkNominationSupport(ctx context.Context, nominationID uint64, fn func(types.NominationSupport) (bool, error)) error {
	return k.NominationSupport.Walk(ctx, collections.NewPrefixedPairRange[uint64, string](nominationID),
		func(_ collections.Pair[uint64, string], sup types.NominationSupport) (bool, error) {
			return fn(sup)
		})
}

// grantNominationXP pays xp_nomination for a nomination that counts, at most
// max_nominations_per_member times per member per season, so withdrawing
// and nominating again earns nothing more. Best-effort: the XP cap is not
// an error.
// aliases are the member's recent addresses, canonical first.
func (k Keeper) grantNominationXP(ctx context.Context, params types.Params, season uint64, member string, aliases []string, nominationID uint64) error {
	if params.XpNomination == 0 {
		return nil
	}
	var granted, own uint64
	for _, alias := range aliases {
		n, err := k.NominationXpGrants.Get(ctx, collections.Join(season, alias))
		if err != nil && !errors.Is(err, collections.ErrNotFound) {
			return err
		}
		granted += n
		if alias == member {
			own = n
		}
	}
	if granted >= params.MaxNominationsPerMember {
		return nil
	}
	addr, err := k.addressCodec.StringToBytes(member)
	if err != nil {
		return err
	}
	// The params are in hand: grantXP, not GrantXP, which reads them again.
	env := xpEnv{params: params, epoch: epochAt(ctx, params)}
	if err := k.grantXP(ctx, env, addr, params.XpNomination, types.XPSourceNomination, fmt.Sprintf("nomination/%d", nominationID)); err != nil {
		return swallowCap(err)
	}
	return k.NominationXpGrants.Set(ctx, collections.Join(season, member), own+1)
}
