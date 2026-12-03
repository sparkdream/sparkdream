package keeper

import (
	"context"
	"fmt"

	"cosmossdk.io/collections"
	collcodec "cosmossdk.io/collections/codec"
	"cosmossdk.io/core/address"
	corestore "cosmossdk.io/core/store"
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/rep/types"
)

// lateKeepers holds keepers that are wired after depinject initialization
// (to break cyclic dependencies). All value copies of Keeper share the same
// pointer, so mutations via SetSeasonKeeper are visible everywhere.
type lateKeepers struct {
	seasonKeeper   types.SeasonKeeper
	forumKeeper    types.ForumKeeper
	blogKeeper     types.BlogKeeper
	collectKeeper  types.CollectKeeper
	identityKeeper types.IdentityKeeper
	distrKeeper    types.DistrKeeper
	mintKeeper     types.MintKeeper
	stakingKeeper  types.StakingKeeper
	// beacon is x/shield's randomness beacon, seeding jury draws
	// (SetBeaconSource); nil means block-hash seeds.
	beacon types.BeaconSource
	hooks  types.RepHooks
	// zeroingHooks are the modules that drop a zeroed member's lock records
	// (AddMemberZeroingHook).
	zeroingHooks []types.MemberZeroingHook
	// appealTargets maps module-owned moderation action types to the module
	// that applies appeal verdicts to them (see appealTarget).
	appealTargets map[types.GovActionType]types.ModerationAppealTarget
	// migrationHooks are the cross-module member-migration hooks (veto +
	// bounded re-key), wired from app.go.
	migrationHooks types.MemberMigrationHooks
	// reservedAddresses can never be a migration target (module accounts,
	// module-derived escrows, the x/shield public submitter).
	reservedAddresses map[string]bool
	// isVault reports x/vault addresses (nil until x/vault exists).
	isVault func(ctx context.Context, addr string) bool
	// tombstoneSweepers collect module-held funds of a tombstone for its
	// canonical address (MsgSweepTombstone), e.g. a matured x/service exit
	// bond the old key can no longer claim.
	tombstoneSweepers []func(ctx context.Context, tombstone, canonical sdk.AccAddress) error
}

type Keeper struct {
	storeService corestore.KVStoreService
	cdc          codec.Codec
	addressCodec address.Codec
	// Address capable of executing a MsgUpdateParams message.
	// Typically, this should be the x/gov module account.
	authority []byte

	Schema collections.Schema
	// Params is rep's params item; its Set also writes the copy of
	// epoch_blocks that GetCurrentEpoch reads (params_item.go).
	Params paramsItem

	authKeeper           types.AuthKeeper
	bankKeeper           types.BankKeeper
	commonsKeeper        types.CommonsKeeper
	late                 *lateKeepers // shared across value copies
	Member               *collections.IndexedMap[string, types.Member, MemberIndexes]
	InvitationSeq        collections.Sequence
	Invitation           collections.Map[uint64, types.Invitation]
	InvitationsByInvitee collections.Map[string, uint64] // invitee address -> invitation ID
	ProjectSeq           collections.Sequence
	Project              collections.Map[uint64, types.Project]
	InitiativeSeq        collections.Sequence
	Initiative           collections.Map[uint64, types.Initiative]
	StakeSeq             collections.Sequence
	Stake                collections.Map[uint64, types.Stake]
	ChallengeSeq         collections.Sequence
	Challenge            collections.Map[uint64, types.Challenge]
	JuryReviewSeq        collections.Sequence
	JuryReview           collections.Map[uint64, types.JuryReview]
	// InitiativeReview holds bonded reviewers' verdicts, keyed
	// (initiative_id, round, reviewer).
	InitiativeReview collections.Map[collections.Triple[uint64, uint32, string], types.InitiativeReview]
	// EscalatedReviews is the set of initiatives whose review round is with the
	// Operations Committee awaiting a decision.
	EscalatedReviews collections.KeySet[uint64]
	// RoleRewardDayFunding tracks the community-pool skim per UTC day.
	RoleRewardDayFunding collections.Map[uint64, string]
	// ReviewBounty is DREAM escrowed against an initiative to attract reviewers.
	ReviewBounty collections.Map[uint64, types.ReviewBounty]
	// InitiativeBounty is DREAM escrowed against an initiative, paid to its
	// assignee on completion and refunded otherwise.
	InitiativeBounty collections.Map[uint64, types.InitiativeBounty]
	// InitiativeSponsorship is SPARK sponsors escrowed against an initiative,
	// paid to its assignee on completion and refunded otherwise.
	InitiativeSponsorship collections.Map[uint64, types.InitiativeSponsorship]
	// ContentRepRecord is the reputation a content item's conviction stakes
	// earned its author this season, per tag: what a standing verdict
	// against the content takes back (content_rep.go).
	ContentRepRecord collections.Map[collections.Pair[int32, uint64], types.ContentRepRecord]
	// ContentRepAuthorCounter is the content reputation credited to an
	// author in one rep epoch (max_content_rep_per_author_per_epoch).
	ContentRepAuthorCounter collections.Map[string, types.ContentRepAuthorCounter]
	// ContentRepPassStart / ContentRepCutoff: when the latest stake pass
	// started, and the stake creation time the pass in flight counts up to.
	ContentRepPassStart collections.Item[int64]
	ContentRepCutoff    collections.Item[int64]
	InterimSeq          collections.Sequence
	Interim             collections.Map[uint64, types.Interim]
	GiftRecord          collections.Map[collections.Pair[string, string], types.GiftRecord]

	// Secondary indexes for efficient lookups (avoid full table scans in EndBlocker)
	// Key: (status, id) - allows iteration by status
	InitiativesByStatus  collections.KeySet[collections.Pair[int32, uint64]]
	InterimsByStatus     collections.KeySet[collections.Pair[int32, uint64]]
	JuryReviewsByVerdict collections.KeySet[collections.Pair[int32, uint64]]
	JuryReviewsByJuror   collections.KeySet[collections.Pair[string, uint64]]
	// PendingJuryDraws: reviews whose seats the EndBlocker still has to draw,
	// with the x/shield beacon epoch each draw is seeded from.
	PendingJuryDraws collections.Map[uint64, types.PendingJuryDraw]
	// Key: (targetType, targetID, stakeID) - allows lookup of stakes by target
	StakesByTarget collections.KeySet[collections.Triple[int32, uint64, uint64]]
	// Key: (status, id) - allows iteration of challenges by status
	ChallengesByStatus collections.KeySet[collections.Pair[int32, uint64]]
	// Key: (initiative_id, challenge_id) - O(k) lookup of challenges per initiative
	ChallengesByInitiative collections.KeySet[collections.Pair[uint64, uint64]]
	// Key: (status, id) - allows iteration of projects by status (currently
	// drives the EndBlocker sweep that expires stale PROPOSED projects).
	ProjectsByStatus collections.KeySet[collections.Pair[int32, uint64]]
	// Key: (staker as stored, stakeID) - one member's stake records.
	StakesByStaker collections.KeySet[collections.Pair[string, uint64]]
	// Key: (created_at, invitationID) - PENDING invitations by creation time.
	PendingInvitations collections.KeySet[collections.Pair[int64, uint64]]
	// Key: (accountability_end_epoch, invitationID) - accepted invitations
	// whose stake is still locked (invitation_stake.go).
	HeldInvitationStakes collections.KeySet[collections.Pair[int64, uint64]]
	// TagCount is the number of registered tags (registry cap, REP-E-09).
	TagCount collections.Item[uint64]
	// TagCreationWindow is canonical member -> (epoch, tags created that
	// epoch): the per-member tag creation rate limit.
	TagCreationWindow collections.Map[string, collections.Pair[int64, uint64]]

	// Extended staking pools (for O(1) reward distribution)
	MemberStakePool  collections.Map[string, types.MemberStakePool]  // member address -> pool
	TagStakePool     collections.Map[string, types.TagStakePool]     // tag name -> pool
	ProjectStakeInfo collections.Map[uint64, types.ProjectStakeInfo] // project ID -> info

	// Content challenges
	ContentChallengeSeq       collections.Sequence
	ContentChallenge          collections.Map[uint64, types.ContentChallenge]
	ContentChallengesByStatus collections.KeySet[collections.Pair[int32, uint64]]
	// (targetType, targetID) -> challengeID — enforces one active challenge per content item
	ContentChallengesByTarget collections.Map[collections.Pair[int32, uint64], uint64]

	// Content-initiative links for conviction propagation
	// Key: (initiativeID, (targetType, targetID)) — enables prefix scan by initiative
	ContentInitiativeLinks collections.KeySet[collections.Pair[uint64, collections.Pair[int32, uint64]]]

	// Bounded conviction refresh. ConvictionQueue is a due-time-ordered work
	// list drained under a per-block stake budget in EndBlocker;
	// ConvictionScheduledAt is the reverse pointer that lets a reschedule remove
	// an initiative's existing entry. InitiativesByContent is the reverse of
	// ContentInitiativeLinks, so a content stake mutation can reschedule exactly
	// the initiatives whose propagated conviction it affected.
	ConvictionQueue       collections.KeySet[collections.Pair[int64, uint64]]
	ConvictionScheduledAt collections.Map[uint64, int64]
	InitiativesByContent  collections.KeySet[collections.Pair[collections.Pair[int32, uint64], uint64]]

	// Seasonal staking reward pool state (MasterChef-style accumulator)
	SeasonalPoolRemaining   collections.Item[string] // remaining DREAM in pool (as Int string)
	SeasonalPoolAccPerShare collections.Item[string] // accumulated reward per share (as Dec string)
	SeasonalPoolTotalStaked collections.Item[string] // total DREAM staked in initiatives + projects (as Int string)
	SeasonalPoolSeason      collections.Item[uint64] // which season this pool was initialized for
	SeasonalPoolStartEpoch  collections.Item[uint64] // epoch at which this pool was initialized (drain-schedule anchor)

	// Treasury and economic tracking
	TreasuryBalance               collections.Item[string] // x/rep module treasury DREAM balance (as Int string)
	SeasonMinted                  collections.Item[string] // total DREAM minted this season (as Int string)
	SeasonBurned                  collections.Item[string] // total DREAM burned this season (as Int string)
	SeasonInitiativeRewardsMinted collections.Item[string] // DREAM minted via initiative completion this season (as Int string)
	SeasonInterimRewardsMinted    collections.Item[string] // DREAM minted to pay interim work this season (as Int string)
	SeasonStakingRewardsMinted    collections.Item[string] // DREAM minted as staking rewards this season (as Int string)
	SeasonTreasuryInflow          collections.Item[string] // DREAM credited to module treasury this season (as Int string)
	SeasonTreasuryOutflow         collections.Item[string] // DREAM spent from module treasury this season (as Int string)
	EpochMintedEpoch              collections.Item[uint64] // tracked epoch for the per-epoch mint counter
	EpochMintedAmount             collections.Item[string] // DREAM minted during tracked epoch (as Int string)
	DecayLastProcessedEpoch       collections.Item[uint64] // last epoch for which bulk DREAM decay has been applied
	DecayPassEpoch                collections.Item[uint64] // epoch of the decay pass in flight (absent: none)
	DecayPassMemberCursor         collections.Item[string] // last member address the pass decayed
	DecayPassStakeCursor          collections.Item[uint64] // next stake id; present once members are done

	// Tag registry (shared across content modules: forum, collect, rep/initiatives)
	Tag         collections.Map[string, types.Tag]
	ReservedTag collections.Map[string, types.ReservedTag]
	TagReport   collections.Map[string, types.TagReport]

	// Tag budgets (group-owned SPARK pools that reward tagged posts)
	TagBudget         collections.Map[uint64, types.TagBudget]
	TagBudgetSeq      collections.Sequence
	TagBudgetAward    collections.Map[uint64, types.TagBudgetAward]
	TagBudgetAwardSeq collections.Sequence
	// TagBudgetAwardByPost tracks the block height of the most recent award for each
	// (budget_id, post_id) pair to enforce a cooldown against single-post drain attacks.
	TagBudgetAwardByPost collections.Map[collections.Pair[uint64, uint64], int64]
	// TagBudgetAwarderEpoch tracks what each awarder has awarded from a budget
	// in the current epoch (budget_id, canonical awarder, epoch) -> amount.
	TagBudgetAwarderEpoch collections.Map[collections.Triple[uint64, string, int64], math.Int]

	// Bonded-role primitive (generalization of sentinel / curator / verifier).
	// Key: (role_type int32, address string). Compound key lets one address
	// hold multiple roles; prefix scan on role_type yields list-by-type.
	BondedRoles       collections.Map[collections.Pair[int32, string], types.BondedRole]
	BondedRoleConfigs collections.Map[int32, types.BondedRoleConfig]
	RoleActivities    collections.Map[collections.Pair[int32, string], types.RoleActivity]
	// BondedRoleUnbondQueue indexes UNBONDING roles by completion time
	// (setBondedRoleUnbonding keeps it in step).
	BondedRoleUnbondQueue collections.KeySet[collections.Triple[int64, int32, string]]
	// RoleBondSweepEpoch is the last epoch the idle-bond sweep processed.
	RoleBondSweepEpoch collections.Item[int64]

	// Accountability
	JuryParticipation  collections.Map[string, types.JuryParticipation]
	MemberReport       collections.Map[string, types.MemberReport]
	MemberWarning      collections.Map[uint64, types.MemberWarning]
	MemberWarningSeq   collections.Sequence
	GovActionAppeal    collections.Map[uint64, types.GovActionAppeal]
	GovActionAppealSeq collections.Sequence
	// Indexes over GovActionAppeal, maintained by SetGovActionAppeal.
	GovActionAppealsByTarget    collections.KeySet[collections.Triple[int32, string, uint64]]
	PendingGovActionAppeals     collections.KeySet[collections.Pair[int64, uint64]]
	GovActionAppealByInitiative collections.Map[uint64, uint64]

	// Member key migration (alias.go, migration.go, recovery.go).
	Tombstones               collections.Map[string, types.Tombstone]
	MigratedFrom             collections.KeySet[collections.Triple[string, int64, string]]
	MemberMigrations         collections.Map[uint64, types.MemberMigration]
	MemberMigrationSeq       collections.Sequence
	PendingMigrationByMember collections.Map[string, uint64]
	PendingMigrationByTarget collections.Map[string, uint64]
	// MigrationRequestsByTarget indexes REQUESTED migrations by target
	// (non-reserving; see the key's comment).
	MigrationRequestsByTarget collections.KeySet[collections.Pair[string, uint64]]
	// ObjectedMigrations holds the ids of OBJECTED migrations.
	ObjectedMigrations    collections.KeySet[uint64]
	MigrationQueue        collections.KeySet[collections.Pair[int64, uint64]]
	MigrationAcceptExpiry collections.KeySet[collections.Pair[int64, uint64]]
	RecoveryCommitments   collections.Map[string, types.RecoveryCommitmentSet]
	RecoveryCommits       collections.Map[[]byte, types.RecoveryCommit]
	RecoveryCommitExpiry  collections.KeySet[collections.Pair[int64, []byte]]
	ZkKeyActivationQueue  collections.KeySet[collections.Pair[int64, string]]

	// Due queues of the per-block EndBlocker sweeps (due_queue.go).
	InitiativeCompletionDue     collections.KeySet[collections.Pair[int64, uint64]]
	ChallengeResponseDue        collections.KeySet[collections.Pair[int64, uint64]]
	ContentChallengeResponseDue collections.KeySet[collections.Pair[int64, uint64]]
	InterimDeadlineDue          collections.KeySet[collections.Pair[int64, uint64]]
	ProjectExpiryDue            collections.KeySet[collections.Pair[int64, uint64]]
	// InterimsByAssignee: (assignee, interim id) for live interims;
	// ProposedProjectsByCreator: (creator, project id) for PROPOSED projects.
	InterimsByAssignee        collections.KeySet[collections.Pair[string, uint64]]
	ProposedProjectsByCreator collections.KeySet[collections.Pair[string, uint64]]
	// UnsettledReviewsByReviewer: (reviewer, initiative id, round) for every
	// unsettled InitiativeReview (setInitiativeReview).
	UnsettledReviewsByReviewer collections.KeySet[collections.Triple[string, uint64, uint32]]
	// SubmittedCheckCursor is the last SUBMITTED initiative id the capped
	// completion-threshold check visited (submitted_check.go).
	SubmittedCheckCursor collections.Item[uint64]
	// ReviewSweepCursors (initiative status -> last id visited) and
	// EscalatedReviewSweepCursor are the round-robin positions of the capped
	// review-deadline sweep (initiative_review.go).
	ReviewSweepCursors         collections.Map[int32, uint64]
	EscalatedReviewSweepCursor collections.Item[uint64]

	// Member-action appeal restorations (member_action_appeal.go).
	MemberActionRestorations      collections.Map[string, types.MemberActionRestoration]
	MemberActionRestorationExpiry collections.KeySet[collections.Pair[int64, string]]
}

func NewKeeper(
	storeService corestore.KVStoreService,
	cdc codec.Codec,
	addressCodec address.Codec,
	authority []byte,

	authKeeper types.AuthKeeper,
	bankKeeper types.BankKeeper,
	commonsKeeper types.CommonsKeeper,
) Keeper {
	if _, err := addressCodec.BytesToString(authority); err != nil {
		panic(fmt.Sprintf("invalid authority address %s: %s", authority, err))
	}

	sb := collections.NewSchemaBuilder(storeService)

	k := Keeper{
		storeService: storeService,
		cdc:          cdc,
		addressCodec: addressCodec,
		authority:    authority,

		authKeeper:           authKeeper,
		bankKeeper:           bankKeeper,
		commonsKeeper:        commonsKeeper,
		late:                 &lateKeepers{},
		Params:               newParamsItem(sb, cdc),
		Member:               collections.NewIndexedMap(sb, types.MemberKey, "member", collections.StringKey, codec.CollValue[types.Member](cdc), newMemberIndexes(sb)),
		Invitation:           collections.NewMap(sb, types.InvitationKey, "invitation", collections.Uint64Key, codec.CollValue[types.Invitation](cdc)),
		InvitationsByInvitee: collections.NewMap(sb, types.InvitationsByInviteeKey, "invitationsByInvitee", collections.StringKey, collections.Uint64Value),
		InvitationSeq:        collections.NewSequence(sb, types.InvitationCountKey, "invitationSequence"),
		Project:              collections.NewMap(sb, types.ProjectKey, "project", collections.Uint64Key, codec.CollValue[types.Project](cdc)),
		ProjectSeq:           collections.NewSequence(sb, types.ProjectCountKey, "projectSequence"),
		Initiative:           collections.NewMap(sb, types.InitiativeKey, "initiative", collections.Uint64Key, codec.CollValue[types.Initiative](cdc)),
		InitiativeSeq:        collections.NewSequence(sb, types.InitiativeCountKey, "initiativeSequence"),
		Stake:                collections.NewMap(sb, types.StakeKey, "stake", collections.Uint64Key, codec.CollValue[types.Stake](cdc)),
		StakeSeq:             collections.NewSequence(sb, types.StakeCountKey, "stakeSequence"),
		Challenge:            collections.NewMap(sb, types.ChallengeKey, "challenge", collections.Uint64Key, codec.CollValue[types.Challenge](cdc)),
		ChallengeSeq:         collections.NewSequence(sb, types.ChallengeCountKey, "challengeSequence"),
		JuryReview:           collections.NewMap(sb, types.JuryReviewKey, "juryReview", collections.Uint64Key, codec.CollValue[types.JuryReview](cdc)),
		EscalatedReviews:     collections.NewKeySet(sb, types.EscalatedReviewsKey, "escalatedReviews", collections.Uint64Key),
		RoleRewardDayFunding: collections.NewMap(sb, types.RoleRewardDayFundingKey, "roleRewardDayFunding",
			collections.Uint64Key, collections.StringValue),
		ReviewBounty: collections.NewMap(sb, types.ReviewBountyKey, "reviewBounty",
			collections.Uint64Key, codec.CollValue[types.ReviewBounty](cdc)),
		InitiativeBounty: collections.NewMap(sb, types.InitiativeBountyKey, "initiativeBounty",
			collections.Uint64Key, codec.CollValue[types.InitiativeBounty](cdc)),
		InitiativeSponsorship: collections.NewMap(sb, types.InitiativeSponsorshipKey, "initiativeSponsorship",
			collections.Uint64Key, codec.CollValue[types.InitiativeSponsorship](cdc)),
		ContentRepRecord: collections.NewMap(sb, types.ContentRepRecordKey, "contentRepRecord",
			collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key),
			codec.CollValue[types.ContentRepRecord](cdc)),
		ContentRepAuthorCounter: collections.NewMap(sb, types.ContentRepAuthorCounterKey, "contentRepAuthorCounter",
			collections.StringKey, codec.CollValue[types.ContentRepAuthorCounter](cdc)),
		ContentRepPassStart: collections.NewItem(sb, types.ContentRepPassStartKey, "contentRepPassStart", collections.Int64Value),
		ContentRepCutoff:    collections.NewItem(sb, types.ContentRepCutoffKey, "contentRepCutoff", collections.Int64Value),
		InitiativeReview: collections.NewMap(sb, types.InitiativeReviewKey, "initiativeReview",
			collections.TripleKeyCodec(collections.Uint64Key, collections.Uint32Key, collections.StringKey),
			codec.CollValue[types.InitiativeReview](cdc)),
		JuryReviewSeq: collections.NewSequence(sb, types.JuryReviewCountKey, "juryReviewSequence"),
		Interim:       collections.NewMap(sb, types.InterimKey, "interim", collections.Uint64Key, codec.CollValue[types.Interim](cdc)),
		InterimSeq:    collections.NewSequence(sb, types.InterimCountKey, "interimSequence"),
		GiftRecord: collections.NewMap(sb, types.GiftRecordKey, "giftRecord",
			collections.PairKeyCodec(collections.StringKey, collections.StringKey),
			codec.CollValue[types.GiftRecord](cdc)),

		// Secondary indexes for efficient EndBlocker operations
		InitiativesByStatus: collections.NewKeySet(
			sb, types.InitiativesByStatusKey, "initiativesByStatus",
			collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key),
		),
		InterimsByStatus: collections.NewKeySet(
			sb, types.InterimsByStatusKey, "interimsByStatus",
			collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key),
		),
		JuryReviewsByVerdict: collections.NewKeySet(
			sb, types.JuryReviewsByVerdictKey, "juryReviewsByVerdict",
			collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key),
		),
		JuryReviewsByJuror: collections.NewKeySet(
			sb, types.JuryReviewsByJurorKey, "juryReviewsByJuror",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key),
		),
		PendingJuryDraws: collections.NewMap(
			sb, types.PendingJuryDrawsKey, "pendingJuryDraws", collections.Uint64Key,
			codec.CollValue[types.PendingJuryDraw](cdc),
		),
		StakesByTarget: collections.NewKeySet(
			sb, types.StakesByTargetKey, "stakesByTarget",
			collections.TripleKeyCodec(collections.Int32Key, collections.Uint64Key, collections.Uint64Key),
		),
		ChallengesByStatus: collections.NewKeySet(
			sb, types.ChallengesByStatusKey, "challengesByStatus",
			collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key),
		),
		ChallengesByInitiative: collections.NewKeySet(
			sb, types.ChallengesByInitiativeKey, "challengesByInitiative",
			collections.PairKeyCodec(collections.Uint64Key, collections.Uint64Key),
		),
		ProjectsByStatus: collections.NewKeySet(
			sb, types.ProjectsByStatusKey, "projectsByStatus",
			collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key),
		),
		StakesByStaker: collections.NewKeySet(
			sb, types.StakesByStakerKey, "stakesByStaker",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key),
		),
		PendingInvitations: collections.NewKeySet(
			sb, types.PendingInvitationsKey, "pendingInvitations",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key),
		),
		HeldInvitationStakes: collections.NewKeySet(
			sb, types.HeldInvitationStakesKey, "heldInvitationStakes",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key),
		),
		TagCount: collections.NewItem(sb, types.TagCountKey, "tagCount", collections.Uint64Value),
		TagCreationWindow: collections.NewMap(
			sb, types.TagCreationWindowKey, "tagCreationWindow", collections.StringKey,
			collcodec.KeyToValueCodec(collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		),

		// Extended staking pools
		MemberStakePool:  collections.NewMap(sb, types.MemberStakePoolKey, "memberStakePool", collections.StringKey, codec.CollValue[types.MemberStakePool](cdc)),
		TagStakePool:     collections.NewMap(sb, types.TagStakePoolKey, "tagStakePool", collections.StringKey, codec.CollValue[types.TagStakePool](cdc)),
		ProjectStakeInfo: collections.NewMap(sb, types.ProjectStakeInfoKey, "projectStakeInfo", collections.Uint64Key, codec.CollValue[types.ProjectStakeInfo](cdc)),

		// Content challenges
		ContentChallenge:    collections.NewMap(sb, types.ContentChallengeKey, "contentChallenge", collections.Uint64Key, codec.CollValue[types.ContentChallenge](cdc)),
		ContentChallengeSeq: collections.NewSequence(sb, types.ContentChallengeCountKey, "contentChallengeSequence"),
		ContentChallengesByStatus: collections.NewKeySet(
			sb, types.ContentChallengesByStatusKey, "contentChallengesByStatus",
			collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key),
		),
		ContentChallengesByTarget: collections.NewMap(
			sb, types.ContentChallengesByTargetKey, "contentChallengesByTarget",
			collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key),
			collections.Uint64Value,
		),

		// Content-initiative links for conviction propagation
		ContentInitiativeLinks: collections.NewKeySet(
			sb, types.ContentInitiativeLinksKey, "contentInitiativeLinks",
			collections.PairKeyCodec(collections.Uint64Key, collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key)),
		),
		ConvictionQueue: collections.NewKeySet(
			sb, types.ConvictionQueueKey, "convictionQueue",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key),
		),
		ConvictionScheduledAt: collections.NewMap(
			sb, types.ConvictionScheduledAtKey, "convictionScheduledAt",
			collections.Uint64Key, collections.Int64Value,
		),
		InitiativesByContent: collections.NewKeySet(
			sb, types.InitiativesByContentKey, "initiativesByContent",
			collections.PairKeyCodec(collections.PairKeyCodec(collections.Int32Key, collections.Uint64Key), collections.Uint64Key),
		),

		// Seasonal staking reward pool state
		SeasonalPoolRemaining:   collections.NewItem(sb, types.SeasonalPoolRemainingKey, "seasonalPoolRemaining", collections.StringValue),
		SeasonalPoolAccPerShare: collections.NewItem(sb, types.SeasonalPoolAccPerShareKey, "seasonalPoolAccPerShare", collections.StringValue),
		SeasonalPoolTotalStaked: collections.NewItem(sb, types.SeasonalPoolTotalStakedKey, "seasonalPoolTotalStaked", collections.StringValue),
		SeasonalPoolSeason:      collections.NewItem(sb, types.SeasonalPoolSeasonKey, "seasonalPoolSeason", collections.Uint64Value),
		SeasonalPoolStartEpoch:  collections.NewItem(sb, types.SeasonalPoolStartEpochKey, "seasonalPoolStartEpoch", collections.Uint64Value),

		// Treasury and economic tracking
		TreasuryBalance:               collections.NewItem(sb, types.TreasuryBalanceKey, "treasuryBalance", collections.StringValue),
		SeasonMinted:                  collections.NewItem(sb, types.SeasonMintedKey, "seasonMinted", collections.StringValue),
		SeasonBurned:                  collections.NewItem(sb, types.SeasonBurnedKey, "seasonBurned", collections.StringValue),
		SeasonInitiativeRewardsMinted: collections.NewItem(sb, types.SeasonInitiativeRewardsMintedKey, "seasonInitiativeRewards", collections.StringValue),
		SeasonInterimRewardsMinted:    collections.NewItem(sb, types.SeasonInterimRewardsMintedKey, "seasonInterimRewards", collections.StringValue),
		SeasonStakingRewardsMinted:    collections.NewItem(sb, types.SeasonStakingRewardsMintedKey, "seasonStakingRewards", collections.StringValue),
		SeasonTreasuryInflow:          collections.NewItem(sb, types.SeasonTreasuryInflowKey, "seasonTreasuryInflow", collections.StringValue),
		SeasonTreasuryOutflow:         collections.NewItem(sb, types.SeasonTreasuryOutflowKey, "seasonTreasuryOutflow", collections.StringValue),
		EpochMintedEpoch:              collections.NewItem(sb, types.EpochMintedEpochKey, "epochMintedEpoch", collections.Uint64Value),
		EpochMintedAmount:             collections.NewItem(sb, types.EpochMintedAmountKey, "epochMintedAmount", collections.StringValue),
		DecayLastProcessedEpoch:       collections.NewItem(sb, types.DecayLastProcessedEpochKey, "decayLastProcessedEpoch", collections.Uint64Value),
		DecayPassEpoch:                collections.NewItem(sb, types.DecayPassEpochKey, "decayPassEpoch", collections.Uint64Value),
		DecayPassMemberCursor:         collections.NewItem(sb, types.DecayPassMemberCursorKey, "decayPassMemberCursor", collections.StringValue),
		DecayPassStakeCursor:          collections.NewItem(sb, types.DecayPassStakeCursorKey, "decayPassStakeCursor", collections.Uint64Value),

		// Tag registry
		Tag:         collections.NewMap(sb, types.TagKey, "tag", collections.StringKey, codec.CollValue[types.Tag](cdc)),
		ReservedTag: collections.NewMap(sb, types.ReservedTagKey, "reservedTag", collections.StringKey, codec.CollValue[types.ReservedTag](cdc)),
		TagReport:   collections.NewMap(sb, types.TagReportKey, "tagReport", collections.StringKey, codec.CollValue[types.TagReport](cdc)),

		// Tag budgets
		TagBudget:         collections.NewMap(sb, types.TagBudgetKey, "tagBudget", collections.Uint64Key, codec.CollValue[types.TagBudget](cdc)),
		TagBudgetSeq:      collections.NewSequence(sb, types.TagBudgetCountKey, "tagBudgetSequence"),
		TagBudgetAward:    collections.NewMap(sb, types.TagBudgetAwardKey, "tagBudgetAward", collections.Uint64Key, codec.CollValue[types.TagBudgetAward](cdc)),
		TagBudgetAwardSeq: collections.NewSequence(sb, types.TagBudgetAwardCountKey, "tagBudgetAwardSequence"),
		TagBudgetAwardByPost: collections.NewMap(
			sb, types.TagBudgetAwardByPostKey, "tagBudgetAwardByPost",
			collections.PairKeyCodec(collections.Uint64Key, collections.Uint64Key),
			collections.Int64Value,
		),
		TagBudgetAwarderEpoch: collections.NewMap(
			sb, types.TagBudgetAwarderEpochKey, "tagBudgetAwarderEpoch",
			collections.TripleKeyCodec(collections.Uint64Key, collections.StringKey, collections.Int64Key),
			sdk.IntValue,
		),

		// Bonded-role primitive
		BondedRoles: collections.NewMap(
			sb, types.BondedRoleKey, "bondedRoles",
			collections.PairKeyCodec(collections.Int32Key, collections.StringKey),
			codec.CollValue[types.BondedRole](cdc),
		),
		BondedRoleConfigs: collections.NewMap(
			sb, types.BondedRoleConfigKey, "bondedRoleConfigs",
			collections.Int32Key,
			codec.CollValue[types.BondedRoleConfig](cdc),
		),
		RoleActivities: collections.NewMap(
			sb, types.RoleActivityKey, "roleActivities",
			collections.PairKeyCodec(collections.Int32Key, collections.StringKey),
			codec.CollValue[types.RoleActivity](cdc),
		),

		// Accountability
		JuryParticipation:  collections.NewMap(sb, types.JuryParticipationKey, "juryParticipation", collections.StringKey, codec.CollValue[types.JuryParticipation](cdc)),
		MemberReport:       collections.NewMap(sb, types.MemberReportKey, "memberReport", collections.StringKey, codec.CollValue[types.MemberReport](cdc)),
		MemberWarning:      collections.NewMap(sb, types.MemberWarningKey, "memberWarning", collections.Uint64Key, codec.CollValue[types.MemberWarning](cdc)),
		MemberWarningSeq:   collections.NewSequence(sb, types.MemberWarningCountKey, "memberWarningSequence"),
		GovActionAppeal:    collections.NewMap(sb, types.GovActionAppealKey, "govActionAppeal", collections.Uint64Key, codec.CollValue[types.GovActionAppeal](cdc)),
		GovActionAppealSeq: collections.NewSequence(sb, types.GovActionAppealCountKey, "govActionAppealSequence"),
		GovActionAppealsByTarget: collections.NewKeySet(sb, types.GovActionAppealsByTargetKey, "govActionAppealsByTarget",
			collections.TripleKeyCodec(collections.Int32Key, collections.StringKey, collections.Uint64Key)),
		PendingGovActionAppeals: collections.NewKeySet(sb, types.PendingGovActionAppealsKey, "pendingGovActionAppeals",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		GovActionAppealByInitiative: collections.NewMap(sb, types.GovActionAppealByInitiativeKey, "govActionAppealByInitiative",
			collections.Uint64Key, collections.Uint64Value),

		// Member key migration
		Tombstones: collections.NewMap(sb, types.TombstoneKey, "tombstones", collections.StringKey, codec.CollValue[types.Tombstone](cdc)),
		MigratedFrom: collections.NewKeySet(sb, types.MigratedFromKey, "migratedFrom",
			collections.TripleKeyCodec(collections.StringKey, collections.Int64Key, collections.StringKey)),
		MemberMigrations:         collections.NewMap(sb, types.MemberMigrationKey, "memberMigrations", collections.Uint64Key, codec.CollValue[types.MemberMigration](cdc)),
		MemberMigrationSeq:       collections.NewSequence(sb, types.MemberMigrationCountKey, "memberMigrationSequence"),
		PendingMigrationByMember: collections.NewMap(sb, types.PendingMigrationByMemberKey, "pendingMigrationByMember", collections.StringKey, collections.Uint64Value),
		PendingMigrationByTarget: collections.NewMap(sb, types.PendingMigrationByTargetKey, "pendingMigrationByTarget", collections.StringKey, collections.Uint64Value),
		MigrationRequestsByTarget: collections.NewKeySet(sb, types.MigrationRequestsByTargetKey, "migrationRequestsByTarget",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key)),
		ObjectedMigrations: collections.NewKeySet(sb, types.ObjectedMigrationsKey, "objectedMigrations", collections.Uint64Key),
		BondedRoleUnbondQueue: collections.NewKeySet(sb, types.BondedRoleUnbondQueueKey, "bondedRoleUnbondQueue",
			collections.TripleKeyCodec(collections.Int64Key, collections.Int32Key, collections.StringKey)),
		RoleBondSweepEpoch: collections.NewItem(sb, types.RoleBondSweepEpochKey, "roleBondSweepEpoch", collections.Int64Value),
		MigrationQueue: collections.NewKeySet(sb, types.MigrationQueueKey, "migrationQueue",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		MigrationAcceptExpiry: collections.NewKeySet(sb, types.MigrationAcceptExpiryKey, "migrationAcceptExpiry",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		RecoveryCommitments: collections.NewMap(sb, types.RecoveryCommitmentKey, "recoveryCommitments", collections.StringKey, codec.CollValue[types.RecoveryCommitmentSet](cdc)),
		RecoveryCommits:     collections.NewMap(sb, types.RecoveryCommitKey, "recoveryCommits", collections.BytesKey, codec.CollValue[types.RecoveryCommit](cdc)),
		RecoveryCommitExpiry: collections.NewKeySet(sb, types.RecoveryCommitExpiryKey, "recoveryCommitExpiry",
			collections.PairKeyCodec(collections.Int64Key, collections.BytesKey)),
		ZkKeyActivationQueue: collections.NewKeySet(sb, types.ZkKeyActivationQueueKey, "zkKeyActivationQueue",
			collections.PairKeyCodec(collections.Int64Key, collections.StringKey)),

		SubmittedCheckCursor: collections.NewItem(sb, types.SubmittedCheckCursorKey, "submittedCheckCursor", collections.Uint64Value),
		ReviewSweepCursors: collections.NewMap(sb, types.ReviewSweepCursorKey, "reviewSweepCursors",
			collections.Int32Key, collections.Uint64Value),
		EscalatedReviewSweepCursor: collections.NewItem(sb, types.EscalatedReviewSweepCursorKey, "escalatedReviewSweepCursor", collections.Uint64Value),
		InitiativeCompletionDue: collections.NewKeySet(sb, types.InitiativeCompletionDueKey, "initiativeCompletionDue",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		ChallengeResponseDue: collections.NewKeySet(sb, types.ChallengeResponseDueKey, "challengeResponseDue",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		ContentChallengeResponseDue: collections.NewKeySet(sb, types.ContentChallengeResponseDueKey, "contentChallengeResponseDue",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		InterimDeadlineDue: collections.NewKeySet(sb, types.InterimDeadlineDueKey, "interimDeadlineDue",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		ProjectExpiryDue: collections.NewKeySet(sb, types.ProjectExpiryDueKey, "projectExpiryDue",
			collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		InterimsByAssignee: collections.NewKeySet(sb, types.InterimsByAssigneeKey, "interimsByAssignee",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key)),
		ProposedProjectsByCreator: collections.NewKeySet(sb, types.ProposedProjectsByCreatorKey, "proposedProjectsByCreator",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key)),
		UnsettledReviewsByReviewer: collections.NewKeySet(sb, types.UnsettledReviewsByReviewerKey, "unsettledReviewsByReviewer",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint64Key, collections.Uint32Key)),

		MemberActionRestorations: collections.NewMap(sb, types.MemberActionRestorationKey, "memberActionRestorations",
			collections.StringKey, codec.CollValue[types.MemberActionRestoration](cdc)),
		MemberActionRestorationExpiry: collections.NewKeySet(sb, types.MemberActionRestorationExpiryKey, "memberActionRestorationExpiry",
			collections.PairKeyCodec(collections.Int64Key, collections.StringKey)),
	}
	schema, err := sb.Build()
	if err != nil {
		panic(err)
	}
	k.Schema = schema

	return k
}

// SetSeasonKeeper sets the season keeper after depinject initialization.
// This breaks the cyclic dependency: rep → season → collect/blog/forum → rep.
// Uses the shared lateKeepers so all value copies see the update.
func (k Keeper) SetSeasonKeeper(sk types.SeasonKeeper) {
	k.late.seasonKeeper = sk
}

// SetDistrKeeper sets the distribution keeper after depinject initialization.
// Lets the bonded-role reward pools top themselves up from the community pool
// instead of waiting on a council to remember to fund them.
func (k Keeper) SetDistrKeeper(dk types.DistrKeeper) {
	k.late.distrKeeper = dk
}

// SetStakingKeeper sets the staking keeper after depinject initialization.
// RECOVERY and COUNCIL migration finalization (and MsgSweepTombstone) use it
// to unbond the delegations left at the tombstone.
func (k Keeper) SetStakingKeeper(sk types.StakingKeeper) {
	k.late.stakingKeeper = sk
}

// SetMintKeeper sets the mint keeper after depinject initialization. Supplies
// annual provisions, which size the bonded-role funding draw.
func (k Keeper) SetMintKeeper(mk types.MintKeeper) {
	k.late.mintKeeper = mk
}

// SetBeaconSource late-binds x/shield's randomness beacon, which seeds jury
// draws (REP-R-102). x/shield depends on x/rep (SetRepKeeper), so this is
// wired from app.go after injection rather than through depinject. Unwired,
// every draw is seeded from the block hash.
func (k Keeper) SetBeaconSource(b types.BeaconSource) {
	k.late.beacon = b
}

// SetForumKeeper sets the forum keeper after depinject initialization.
// Late-wired so rep can ask forum to prune stale tag references when a tag is
// removed by moderation. Will be retired when forum's sentinel state moves
// into x/rep.
func (k Keeper) SetForumKeeper(fk types.ForumKeeper) {
	k.late.forumKeeper = fk
}

// RegisterModerationAppealTarget routes appeals of actionType to target.
// Called from app.go after depinject (x/collect, x/artifact). Action types
// without a registration fall back to the forum keeper.
func (k Keeper) RegisterModerationAppealTarget(actionType types.GovActionType, target types.ModerationAppealTarget) {
	if k.late.appealTargets == nil {
		k.late.appealTargets = map[types.GovActionType]types.ModerationAppealTarget{}
	}
	k.late.appealTargets[actionType] = target
}

// appealTarget returns the module that owns actionType, or nil when none is
// wired. Returns an untyped nil (never a typed-nil interface) so callers can
// test it directly.
//
// Only forum's own types fall back to the forum keeper. Rep's member-action
// types have no content to reverse, and an unregistered module-owned type
// must never be reversed as a forum record.
func (k Keeper) appealTarget(actionType types.GovActionType) types.ModerationAppealTarget {
	if t, ok := k.late.appealTargets[actionType]; ok && t != nil {
		return t
	}
	if types.ForumAppealTypes[actionType] && k.late.forumKeeper != nil {
		return k.late.forumKeeper
	}
	return nil
}

// notifyAppealOutcome calls the owning module's optional outcome hook.
// Best-effort: a module failure is logged and never undoes x/rep's verdict.
func (k Keeper) notifyAppealOutcome(ctx context.Context, appeal types.GovActionAppeal, outcome types.GovAppealStatus) {
	// Rep's own member actions: reverse on OVERTURNED, drop the restoration
	// record on every outcome (member_action_appeal.go).
	if types.MemberActionAppealTypes[appeal.ActionType] {
		k.settleMemberActionAppeal(ctx, appeal, outcome)
		return
	}
	h, ok := k.appealTarget(appeal.ActionType).(types.ModerationAppealOutcomeHandler)
	if !ok {
		return
	}
	if err := h.OnAppealOutcome(ctx, appeal.ActionType, appeal.ActionTarget, outcome); err != nil {
		sdk.UnwrapSDKContext(ctx).Logger().Error("moderation appeal outcome hook failed",
			"appeal_id", appeal.Id, "action_type", appeal.ActionType.String(), "outcome", outcome.String(), "error", err)
	}
}

// SetBlogKeeper sets the blog keeper after depinject initialization.
// Used by stake validation to resolve true content authors for self-stake
// prevention.
func (k Keeper) SetBlogKeeper(bk types.BlogKeeper) {
	k.late.blogKeeper = bk
}

// SetCollectKeeper sets the collect keeper after depinject initialization.
// Used by stake validation to resolve true collection owners for self-stake
// prevention.
func (k Keeper) SetCollectKeeper(ck types.CollectKeeper) {
	k.late.collectKeeper = ck
}

// SetIdentityKeeper late-binds the identity keeper used by BondDenom /
// DreamDenom helpers to resolve the chain's federated denoms.
func (k Keeper) SetIdentityKeeper(idk types.IdentityKeeper) {
	k.late.identityKeeper = idk
}

// SetHooks late-binds the RepHooks dispatcher. Idempotent overwrite; wrap
// multiple subscribers in types.NewMultiRepHooks(...) before calling. Hook
// invocations are non-tx-halting so a buggy downstream module cannot brick
// member admission.
func (k Keeper) SetHooks(h types.RepHooks) {
	k.late.hooks = h
}

// Hooks returns the wired RepHooks dispatcher, or a no-op fallback if none
// has been wired yet. Callers can invoke hook methods without nil-checking.
func (k Keeper) Hooks() types.RepHooks {
	if k.late.hooks == nil {
		return types.MultiRepHooks{}
	}
	return k.late.hooks
}

// BondDenom returns the chain's bond denom from the wired identity keeper.
// Panics if identity isn't wired: no silent fallback to a hardcoded literal.
func (k Keeper) BondDenom(ctx context.Context) string {
	if k.late.identityKeeper == nil {
		panic("rep keeper: identityKeeper not wired (call SetIdentityKeeper after depinject)")
	}
	return k.late.identityKeeper.BondDenom(ctx)
}

// DreamDenom returns the chain's DREAM denom from the wired identity keeper.
// Panics if identity isn't wired: no silent fallback to a hardcoded literal.
func (k Keeper) DreamDenom(ctx context.Context) string {
	if k.late.identityKeeper == nil {
		panic("rep keeper: identityKeeper not wired (call SetIdentityKeeper after depinject)")
	}
	return k.late.identityKeeper.DreamDenom(ctx)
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
