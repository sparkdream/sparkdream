package keeper

import (
	"context"
	"fmt"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/address"
	corestore "cosmossdk.io/core/store"
	"github.com/cosmos/cosmos-sdk/codec"

	"sparkdream/x/collect/types"
	commontypes "sparkdream/x/common/types"
)

type Keeper struct {
	storeService corestore.KVStoreService
	cdc          codec.Codec
	addressCodec address.Codec
	// Address capable of executing a MsgUpdateParams message.
	// Typically, this should be the x/gov module account.
	authority []byte

	Schema collections.Schema
	Params collections.Item[types.Params]

	// External keepers
	bankKeeper    types.BankKeeper
	commonsKeeper types.CommonsKeeper

	// Primary storage
	Collection    collections.Map[uint64, types.Collection]
	CollectionSeq collections.Sequence

	Item    collections.Map[uint64, types.Item]
	ItemSeq collections.Sequence

	// Collaborator keyed by composite: "{collectionID}/{address}"
	Collaborator collections.Map[string, types.Collaborator]

	// CuratorActivity holds collect-specific per-curator counters. The
	// generic bond/status record lives in x/rep as BondedRole
	// (ROLE_TYPE_COLLECT_CURATOR); see docs/bonded-role-generalization.md.
	CuratorActivity collections.Map[string, types.CuratorActivity]

	CurationReview    collections.Map[uint64, types.CurationReview]
	CurationReviewSeq collections.Sequence

	CurationSummary collections.Map[uint64, types.CurationSummary]

	SponsorshipRequest collections.Map[uint64, types.SponsorshipRequest]

	// Content moderation storage
	Flag                   collections.Map[string, types.CollectionFlag]
	FlagReviewQueue        collections.KeySet[collections.Pair[int32, uint64]]
	FlagExpiry             collections.KeySet[collections.Pair[int64, string]]
	HideRecord             collections.Map[uint64, types.HideRecord]
	HideRecordSeq          collections.Sequence
	HideRecordByTarget     collections.KeySet[collections.Pair[string, uint64]]
	HideRecordExpiry       collections.KeySet[collections.Pair[int64, uint64]]
	Endorsement            collections.Map[uint64, types.Endorsement]
	EndorsementStakeExpiry collections.KeySet[collections.Pair[int64, uint64]]
	EndorsementPending     collections.KeySet[collections.Pair[int64, uint64]]
	ReactionDedup          collections.Map[string, uint32]
	ReactionLimit          collections.Map[string, uint32]
	// ReactionsByTarget: (targetKey, address) reverse index of ReactionDedup.
	ReactionsByTarget collections.KeySet[collections.Pair[string, string]]
	// CollectionsByStatus: (status, pinned-rank, collectionID). Pinned-rank
	// orders pinned collections first within a status so status-prefixed walks
	// are natively pinned-first; see index_collections_by_status.go.
	CollectionsByStatus collections.KeySet[collections.Triple[int32, int32, uint64]]

	// Secondary indexes for efficient queries
	CollectionsByOwner  collections.KeySet[collections.Pair[string, uint64]]
	CollectionsByExpiry collections.KeySet[collections.Pair[int64, uint64]]
	// CollectionsByTag: (tag, collectionID) — for ListCollectionsByTag.
	// Maintained on create, update (diff), and delete.
	CollectionsByTag collections.KeySet[collections.Pair[string, uint64]]

	ItemsByCollection collections.KeySet[collections.Pair[uint64, uint64]]
	ItemsByOwner      collections.KeySet[collections.Pair[string, uint64]]

	CollaboratorReverse collections.KeySet[collections.Pair[string, uint64]]

	CurationReviewsByCollection collections.KeySet[collections.Pair[uint64, uint64]]
	CurationReviewsByCurator    collections.KeySet[collections.Pair[string, uint64]]

	SponsorshipRequestsByExpiry collections.KeySet[collections.Pair[int64, uint64]]

	// ItemsByOnChainRef: (refKey, itemID) - reverse index for OnChainReference lookups
	ItemsByOnChainRef collections.KeySet[collections.Pair[string, uint64]]

	// PromotionQueue holds addresses awaiting membership-driven promotion
	// (address → blockHeight at enqueue). Populated by
	// CollectRepHooks.AfterMemberAdmitted; drained in EndBlocker (Phase 0).
	PromotionQueue collections.Map[string, int64]

	// CurationChallengeDeadline: (deadline, reviewID) - pending curation
	// challenges by not-adjudicated timeout (see ChallengeResolutionTimeoutBlocks).
	CurationChallengeDeadline collections.KeySet[collections.Pair[int64, uint64]]
	// CurationChallengeBackfill is the cursor of the one-time backfill that
	// indexes challenges opened before CurationChallengeDeadline existed.
	CurationChallengeBackfill collections.Item[uint64]

	// External keepers (optional)
	// late holds the keepers wired after depinject (app.go Set*Keeper).
	// It is a pointer so the AppModule's value copy of the keeper sees
	// them too (docs/development-conventions.md, AppModule value-copy bug).
	late *lateKeepers
}

// lateKeepers are the dependencies wired after construction; shared by
// every copy of the Keeper value.
type lateKeepers struct {
	blogKeeper     types.BlogKeeper
	repKeeper      types.RepKeeper
	forumKeeper    types.ForumKeeper
	identityKeeper types.IdentityKeeper
	// contentSources answer for the content an on-chain item may reference,
	// one per "module/kind" (SetContentSource).
	contentSources map[string]commontypes.ContentSource
}

func NewKeeper(
	storeService corestore.KVStoreService,
	cdc codec.Codec,
	addressCodec address.Codec,
	authority []byte,

	bankKeeper types.BankKeeper,
	commonsKeeper types.CommonsKeeper,
	forumKeeper types.ForumKeeper,
) Keeper {
	if _, err := addressCodec.BytesToString(authority); err != nil {
		panic(fmt.Sprintf("invalid authority address %s: %s", authority, err))
	}

	sb := collections.NewSchemaBuilder(storeService)

	k := Keeper{
		late:          &lateKeepers{forumKeeper: forumKeeper},
		storeService:  storeService,
		cdc:           cdc,
		addressCodec:  addressCodec,
		authority:     authority,
		bankKeeper:    bankKeeper,
		commonsKeeper: commonsKeeper,

		Params: collections.NewItem(sb, types.ParamsKey, "params", codec.CollValue[types.Params](cdc)),

		// Primary storage
		Collection:    collections.NewMap(sb, types.CollectionKey, "collection", collections.Uint64Key, codec.CollValue[types.Collection](cdc)),
		CollectionSeq: collections.NewSequence(sb, types.CollectionSeqKey, "collectionSequence"),

		Item:    collections.NewMap(sb, types.ItemKey, "item", collections.Uint64Key, codec.CollValue[types.Item](cdc)),
		ItemSeq: collections.NewSequence(sb, types.ItemSeqKey, "itemSequence"),

		Collaborator: collections.NewMap(sb, types.CollaboratorKey, "collaborator", collections.StringKey, codec.CollValue[types.Collaborator](cdc)),

		CuratorActivity: collections.NewMap(sb, types.CuratorActivityKey, "curatorActivity", collections.StringKey, codec.CollValue[types.CuratorActivity](cdc)),

		CurationReview:    collections.NewMap(sb, types.CurationReviewKey, "curationReview", collections.Uint64Key, codec.CollValue[types.CurationReview](cdc)),
		CurationReviewSeq: collections.NewSequence(sb, types.CurationReviewSeqKey, "curationReviewSequence"),

		CurationSummary: collections.NewMap(sb, types.CurationSummaryKey, "curationSummary", collections.Uint64Key, codec.CollValue[types.CurationSummary](cdc)),

		SponsorshipRequest: collections.NewMap(sb, types.SponsorshipRequestKey, "sponsorshipRequest", collections.Uint64Key, codec.CollValue[types.SponsorshipRequest](cdc)),

		// Content moderation storage
		Flag: collections.NewMap(sb, types.FlagKey, "flag", collections.StringKey, codec.CollValue[types.CollectionFlag](cdc)),
		FlagReviewQueue: collections.NewKeySet(
			sb, types.FlagReviewQueueKey, "flagReviewQueue",
			collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key),
		),
		FlagExpiry: collections.NewKeySet(
			sb, types.FlagExpiryKey, "flagExpiry",
			collections.PairKeyCodec(collections.Int64Key, collections.StringKey),
		),
		HideRecord:    collections.NewMap(sb, types.HideRecordKey, "hideRecord", collections.Uint64Key, codec.CollValue[types.HideRecord](cdc)),
		HideRecordSeq: collections.NewSequence(sb, types.HideRecordSeqKey, "hideRecordSequence"),
		HideRecordByTarget: collections.NewKeySet(
			sb, types.HideRecordByTargetKey, "hideRecordByTarget",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key),
		),
		HideRecordExpiry: collections.NewKeySet(
			sb, types.HideRecordExpiryKey, "hideRecordExpiry",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key),
		),
		Endorsement: collections.NewMap(sb, types.EndorsementKey, "endorsement", collections.Uint64Key, codec.CollValue[types.Endorsement](cdc)),
		EndorsementStakeExpiry: collections.NewKeySet(
			sb, types.EndorsementStakeExpiryKey, "endorsementStakeExpiry",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key),
		),
		EndorsementPending: collections.NewKeySet(
			sb, types.EndorsementPendingKey, "endorsementPending",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key),
		),
		ReactionDedup: collections.NewMap(sb, types.ReactionDedupKey, "reactionDedup", collections.StringKey, collections.Uint32Value),
		ReactionLimit: collections.NewMap(sb, types.ReactionLimitKey, "reactionLimit", collections.StringKey, collections.Uint32Value),
		ReactionsByTarget: collections.NewKeySet(sb, types.ReactionsByTargetKey, "reactionsByTarget",
			collections.PairKeyCodec(collections.StringKey, collections.StringKey)),
		CollectionsByStatus: collections.NewKeySet(
			sb, types.CollectionsByStatusKey, "collectionsByStatus",
			collections.TripleKeyCodec(collections.Int32Key, collections.Int32Key, collections.Uint64Key),
		),

		// Secondary indexes
		CollectionsByOwner: collections.NewKeySet(
			sb, types.CollectionsByOwnerKey, "collectionsByOwner",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key),
		),
		CollectionsByExpiry: collections.NewKeySet(
			sb, types.CollectionsByExpiryKey, "collectionsByExpiry",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key),
		),
		CollectionsByTag: collections.NewKeySet(
			sb, types.CollectionsByTagKey, "collectionsByTag",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key),
		),
		ItemsByCollection: collections.NewKeySet(
			sb, types.ItemsByCollectionKey, "itemsByCollection",
			collections.PairKeyCodec(collections.Uint64Key, collections.Uint64Key),
		),
		ItemsByOwner: collections.NewKeySet(
			sb, types.ItemsByOwnerKey, "itemsByOwner",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key),
		),
		CollaboratorReverse: collections.NewKeySet(
			sb, types.CollaboratorReverseKey, "collaboratorReverse",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key),
		),
		CurationReviewsByCollection: collections.NewKeySet(
			sb, types.CurationReviewsByCollectionKey, "curationReviewsByCollection",
			collections.PairKeyCodec(collections.Uint64Key, collections.Uint64Key),
		),
		CurationReviewsByCurator: collections.NewKeySet(
			sb, types.CurationReviewsByCuratorKey, "curationReviewsByCurator",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key),
		),
		SponsorshipRequestsByExpiry: collections.NewKeySet(
			sb, types.SponsorshipRequestsByExpiryKey, "sponsorshipRequestsByExpiry",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key),
		),
		ItemsByOnChainRef: collections.NewKeySet(
			sb, types.ItemsByOnChainRefKey, "itemsByOnChainRef",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key),
		),
		PromotionQueue: collections.NewMap(
			sb, types.PromotionQueueKey, "promotionQueue",
			collections.StringKey, collections.Int64Value,
		),
		CurationChallengeDeadline: collections.NewKeySet(
			sb, types.CurationChallengeDeadlineKey, "curationChallengeDeadline",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key),
		),
		CurationChallengeBackfill: collections.NewItem(
			sb, types.CurationChallengeBackfillKey, "curationChallengeBackfill",
			collections.Uint64Value,
		),
	}

	schema, err := sb.Build()
	if err != nil {
		panic(err)
	}
	k.Schema = schema

	return k
}

// GetAuthority returns the module's authority.
func (k Keeper) GetAuthority() []byte {
	return k.authority
}

// GetAuthorityString returns the module's authority as a string.
func (k Keeper) GetAuthorityString() string {
	addr, _ := k.addressCodec.BytesToString(k.authority)
	return addr
}

// SetRepKeeper sets the RepKeeper after depinject to break cyclic dependency
// (rep → season → collect → rep).
func (k *Keeper) SetRepKeeper(rk types.RepKeeper) {
	k.late.repKeeper = rk
}

// SetBlogKeeper sets the optional blog keeper for OnChainReference validation.
func (k *Keeper) SetBlogKeeper(bk types.BlogKeeper) {
	k.late.blogKeeper = bk
}

// SetForumKeeper sets the optional forum keeper for OnChainReference validation
// of forum post/reply references. Wired manually in app.go (depinject can't
// auto-resolve the interface from the concrete forummodulekeeper.Keeper type).
func (k *Keeper) SetForumKeeper(fk types.ForumKeeper) {
	k.late.forumKeeper = fk
}

// SetContentSource wires the module that answers for one kind of on-chain
// reference ("module/kind", e.g. "rep/initiative"). Called from app.go after
// depinject; see validateOnChainReference.
func (k *Keeper) SetContentSource(kind string, src commontypes.ContentSource) {
	if k.late.contentSources == nil {
		k.late.contentSources = map[string]commontypes.ContentSource{}
	}
	k.late.contentSources[kind] = src
}

// SetIdentityKeeper late-binds the identity keeper for federated-denom
// resolution. Called from app.go post-depinject.
func (k *Keeper) SetIdentityKeeper(idk types.IdentityKeeper) {
	k.late.identityKeeper = idk
}

// BondDenom returns the chain's bond denom from the wired identity keeper.
// Panics if identity isn't wired: no silent fallback to a hardcoded literal.
func (k Keeper) BondDenom(ctx context.Context) string {
	if k.late.identityKeeper == nil {
		panic("collect keeper: identityKeeper not wired (call SetIdentityKeeper after depinject)")
	}
	return k.late.identityKeeper.BondDenom(ctx)
}

// HasCollection returns true if a collection with the given ID exists.
func (k Keeper) HasCollection(ctx context.Context, id uint64) bool {
	has, getErr := k.Collection.Has(ctx, id)
	if getErr != nil {
		sdk.UnwrapSDKContext(ctx).Logger().Error("Has failed", "err", getErr)
	}
	return has
}

// LiveCollection returns the owner and creation block height of an ACTIVE
// collection, and false for a missing or non-ACTIVE (pending, hidden) one.
// Used by x/season's retro-PGF nomination checks.
func (k Keeper) LiveCollection(ctx context.Context, id uint64) (string, int64, bool) {
	c, err := k.Collection.Get(ctx, id)
	if err != nil || c.Status != types.CollectionStatus_COLLECTION_STATUS_ACTIVE {
		return "", 0, false
	}
	return c.Owner, c.CreatedAt, true
}

// DefaultEpochDuration is the fallback epoch duration (~5 months in seconds).
const DefaultEpochDuration int64 = 13_140_000

// ProfileLinksCollection returns the owner of a collection a member's
// profile may show as their links (x/season, "Profile pointers"): ACTIVE,
// public, not encrypted and without collaborators, so that every item in it
// was put there by its owner.
func (k Keeper) ProfileLinksCollection(ctx context.Context, id uint64) (string, bool) {
	c, err := k.Collection.Get(ctx, id)
	if err != nil ||
		c.Status != types.CollectionStatus_COLLECTION_STATUS_ACTIVE ||
		c.Visibility != types.Visibility_VISIBILITY_PUBLIC ||
		c.Encrypted || c.CollaboratorCount != 0 {
		return "", false
	}
	return c.Owner, true
}
