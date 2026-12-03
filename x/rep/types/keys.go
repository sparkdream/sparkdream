package types

import "cosmossdk.io/collections"

const (
	// ModuleName defines the module name
	ModuleName = "rep"

	// StoreKey defines the primary module store key
	StoreKey = ModuleName

	// GovModuleName duplicates the gov module's name to avoid a dependency with x/gov.
	// It should be synced with the gov module's name if it is ever changed.
	// See: https://github.com/cosmos/cosmos-sdk/blob/v0.52.0-beta.2/x/gov/types/keys.go#L9
	GovModuleName = "gov"
)

// ParamsKey is the prefix to retrieve all Params
var ParamsKey = collections.NewPrefix("p_rep")

// EpochBlocksKey holds a copy of params.epoch_blocks, written with every
// params write, so the current epoch is one small read (keeper/params_item.go).
var EpochBlocksKey = collections.NewPrefix("econ/epoch_blocks")

var (
	InvitationKey           = collections.NewPrefix("invitation/value/")
	InvitationCountKey      = collections.NewPrefix("invitation/count/")
	InvitationsByInviteeKey = collections.NewPrefix("invitation/by_invitee/")
)

var (
	ProjectKey      = collections.NewPrefix("project/value/")
	ProjectCountKey = collections.NewPrefix("project/count/")
)

var (
	InitiativeKey      = collections.NewPrefix("initiative/value/")
	InitiativeCountKey = collections.NewPrefix("initiative/count/")
)

var (
	StakeKey      = collections.NewPrefix("stake/value/")
	StakeCountKey = collections.NewPrefix("stake/count/")
)

var (
	ChallengeKey      = collections.NewPrefix("challenge/value/")
	ChallengeCountKey = collections.NewPrefix("challenge/count/")
)

var (
	JuryReviewKey = collections.NewPrefix("juryreview/value/")
	// InitiativeReview is keyed (initiative_id, round, reviewer) so a rejection
	// can send the work back for another round without colliding with the
	// verdicts already filed on the previous one.
	InitiativeReviewKey = collections.NewPrefix("initiativereview/value/")
	// EscalatedReviews tracks review rounds handed to the committee, so the
	// timeout sweep does not have to rescan every open initiative.
	EscalatedReviewsKey = collections.NewPrefix("escalatedreviews/")
	// BondedRoleUnbondQueueKey: (unbond_completion_time, role_type, address)
	// -> exists. UNBONDING roles by maturity, so MatureUnbonds reads the due
	// prefix instead of walking every bonded role each block.
	BondedRoleUnbondQueueKey = collections.NewPrefix("bondedRole/unbond_queue/")
	// RoleBondSweepEpochKey: the last epoch whose close the idle-bond sweep
	// has processed (role_idle_sweep.go). Not exported at genesis: an
	// imported chain starts counting from its first block.
	RoleBondSweepEpochKey = collections.NewPrefix("bondedRole/sweep_epoch")
	// ObjectedMigrationsKey: migration id -> exists, for OBJECTED migrations
	// only (SweepObjectedMigrations).
	ObjectedMigrationsKey = collections.NewPrefix("migration/objected/")

	// GovActionAppealsByTargetKey: (action_type, action_target, id) -> exists.
	// Every GovActionAppeal by what it appeals: the one-pending-appeal rule
	// and the member-action dedup read it instead of scanning every appeal.
	GovActionAppealsByTargetKey = collections.NewPrefix("govActionAppeal/by_target/")
	// PendingGovActionAppealsKey: (deadline, id) -> exists. PENDING appeals
	// only; the EndBlock timeout reads the due prefix.
	PendingGovActionAppealsKey = collections.NewPrefix("govActionAppeal/pending/")
	// GovActionAppealByInitiativeKey: jury review id -> appeal id, so a jury
	// tally finds its appeal in one read.
	GovActionAppealByInitiativeKey = collections.NewPrefix("govActionAppeal/by_initiative/")

	// RoleRewardDayFundingKey ledgers how much has been skimmed from the
	// community pool on a given UTC day, so the daily cap survives restarts.
	RoleRewardDayFundingKey = collections.NewPrefix("rolerewarddayfunding/")
	// ReviewBountyKey holds escrowed per-initiative review bounties.
	ReviewBountyKey = collections.NewPrefix("reviewbounty/")
	// InitiativeBountyKey holds DREAM escrowed against an initiative, paid to
	// its assignee on completion.
	InitiativeBountyKey = collections.NewPrefix("initiativebounty/")
	// InitiativeSponsorshipKey holds SPARK sponsors escrowed against an
	// initiative, paid to its assignee on completion and refunded otherwise.
	InitiativeSponsorshipKey = collections.NewPrefix("initiativesponsorship/")
	JuryReviewCountKey       = collections.NewPrefix("juryreview/count/")
)

var (
	InterimKey      = collections.NewPrefix("interim/value/")
	InterimCountKey = collections.NewPrefix("interim/count/")
)

var (
	// GiftRecordKey: (sender, recipient) -> GiftRecord
	// Tracks last gift timestamp for cooldown enforcement
	GiftRecordKey = collections.NewPrefix("giftrecord/")
)

// Secondary indexes for efficient lookups
var (
	// InitiativesByStatus: status -> []initiativeID
	// Enables O(1) lookup of initiatives by status instead of full table scan
	InitiativesByStatusKey = collections.NewPrefix("initiative/by_status/")

	// InterimsByStatus: status -> []interimID
	// Enables O(1) lookup of interims by status instead of full table scan
	InterimsByStatusKey = collections.NewPrefix("interim/by_status/")

	// JuryReviewsByVerdict: verdict -> []reviewID
	// Enables O(1) lookup of jury reviews by verdict instead of full table scan
	JuryReviewsByVerdictKey = collections.NewPrefix("juryreview/by_verdict/")
	// JuryReviewsByJurorKey indexes seatings by juror address so a juror (or
	// their monitoring client) can find their outstanding summons without
	// scanning every review ever created.
	JuryReviewsByJurorKey = collections.NewPrefix("juryreview/by_juror/")
	// PendingJuryDrawsKey holds, per review with seats waiting for the
	// EndBlocker draw (JuryReview.pending_seats > 0), the PendingJuryDraw that
	// names the x/shield beacon epoch seeding it. Exported as
	// pending_jury_draw_list; a review with pending seats and no entry is
	// queued with seed_epoch 0 (block-hash seed) at InitGenesis.
	PendingJuryDrawsKey = collections.NewPrefix("juryreview/pending_draw/")

	// StakesByTarget: (targetType, targetID) -> []stakeID
	// Enables O(1) lookup of stakes for a specific initiative/project/member
	StakesByTargetKey = collections.NewPrefix("stake/by_target/")

	// ChallengesByStatus: status -> []challengeID
	// Enables O(1) lookup of challenges by status instead of full table scan
	ChallengesByStatusKey = collections.NewPrefix("challenge/by_status/")

	// ChallengesByInitiative: (initiative_id, challenge_id) -> exists
	// Enables O(k) lookup of challenges per initiative without scanning the full Challenge table
	ChallengesByInitiativeKey = collections.NewPrefix("challenge/by_initiative/")

	// ProjectsByStatus: status -> []projectID
	// Enables O(1) lookup of projects by status — currently consumed by the
	// EndBlocker expiry sweep over PROPOSED projects.
	ProjectsByStatusKey = collections.NewPrefix("project/by_status/")
)

// Extended staking pool keys
var (
	// MemberStakePoolKey: member address -> MemberStakePool
	MemberStakePoolKey = collections.NewPrefix("stake/member_pool/")

	// TagStakePoolKey: tag name -> TagStakePool
	TagStakePoolKey = collections.NewPrefix("stake/tag_pool/")

	// ProjectStakeInfoKey: project ID -> ProjectStakeInfo
	ProjectStakeInfoKey = collections.NewPrefix("stake/project_info/")
)

// Content initiative links: (initiativeID, (targetType, targetID)) -> exists
// Enables prefix scan by initiativeID to find all linked content for conviction propagation
var ContentInitiativeLinksKey = collections.NewPrefix("content_initiative_links/")

// Conviction refresh scheduling. The EndBlocker recomputes initiative
// conviction from a bounded work queue rather than sweeping every stake of
// every active initiative on every block.
var (
	// ConvictionQueueKey orders pending conviction recomputes by due time:
	// (due_at_unix, initiative_id) -> exists. The drainer in EndBlocker scans
	// only the due prefix and removes what it processes, so the queue is its own
	// cursor across blocks. Drained by Keeper.DrainConvictionQueue.
	ConvictionQueueKey = collections.NewPrefix("conviction/queue/")
	// ConvictionScheduledAtKey maps initiative_id -> its current due time in the
	// queue. It exists purely so a reschedule can find and delete the initiative's
	// existing queue entry; without it, rescheduling would leave duplicates behind.
	ConvictionScheduledAtKey = collections.NewPrefix("conviction/scheduled_at/")
	// InitiativesByContentKey is the reverse of ContentInitiativeLinks:
	// ((target_type, target_id), initiative_id) -> exists. A content stake
	// mutation prefix-scans this to reschedule exactly the initiatives whose
	// propagated conviction it changed, instead of relying on a full sweep to
	// eventually notice.
	InitiativesByContentKey = collections.NewPrefix("conviction/initiatives_by_content/")
)

// Seasonal staking reward pool state
var (
	// SeasonalPoolRemainingKey tracks remaining DREAM in this season's reward pool
	SeasonalPoolRemainingKey = collections.NewPrefix("seasonal_pool/remaining")
	// SeasonalPoolAccPerShareKey tracks the MasterChef accumulator for initiative/project stakers
	SeasonalPoolAccPerShareKey = collections.NewPrefix("seasonal_pool/acc_per_share")
	// SeasonalPoolTotalStakedKey tracks total DREAM staked in initiatives + projects
	SeasonalPoolTotalStakedKey = collections.NewPrefix("seasonal_pool/total_staked")
	// SeasonalPoolSeasonKey tracks which season the pool was initialized for
	SeasonalPoolSeasonKey = collections.NewPrefix("seasonal_pool/season")
	// SeasonalPoolStartEpochKey tracks the epoch at which the current pool was
	// initialized. The per-epoch drain slice is sized against this anchor —
	// not against a height modulo — so the budget schedule follows the actual
	// season boundary that x/season drove, which need not be aligned with any
	// multiple of SeasonDurationEpochs computed from genesis height.
	SeasonalPoolStartEpochKey = collections.NewPrefix("seasonal_pool/start_epoch")
)

// Treasury and economic tracking
var (
	// TreasuryBalanceKey tracks the x/rep module treasury DREAM balance
	TreasuryBalanceKey = collections.NewPrefix("treasury/balance")
	// SeasonMintedKey tracks total DREAM minted this season (for MintBurnRatio query)
	SeasonMintedKey = collections.NewPrefix("econ/season_minted")
	// SeasonBurnedKey tracks total DREAM burned this season (for MintBurnRatio query)
	SeasonBurnedKey = collections.NewPrefix("econ/season_burned")
	// SeasonInitiativeRewardsMintedKey tracks DREAM minted via initiative completion this season
	SeasonInitiativeRewardsMintedKey = collections.NewPrefix("econ/season_initiative_rewards")
	// SeasonInterimRewardsMintedKey tracks DREAM minted to pay interim work this
	// season, bounded by max_interim_rewards_per_season. Interims are
	// self-assigned and self-completed, so this counter is the only thing
	// bounding that path's total emission within a season.
	SeasonInterimRewardsMintedKey = collections.NewPrefix("econ/season_interim_rewards")
	// SeasonStakingRewardsMintedKey tracks DREAM minted as staking rewards this
	// season. Subtracted from SeasonMinted to size the next season's pool, so
	// that a season's staking rewards cannot fund the next season's.
	SeasonStakingRewardsMintedKey = collections.NewPrefix("econ/season_staking_rewards")
	// SeasonTreasuryInflowKey tracks DREAM credited to the module treasury this season.
	// Drives the TreasuryStatus query's season_inflow field (true inflow, distinct from
	// global SeasonMinted which mixes treasury and non-treasury mints).
	SeasonTreasuryInflowKey = collections.NewPrefix("econ/season_treasury_inflow")
	// SeasonTreasuryOutflowKey tracks DREAM spent from the module treasury this season.
	// Drives the TreasuryStatus query's season_outflow field.
	SeasonTreasuryOutflowKey = collections.NewPrefix("econ/season_treasury_outflow")
	// EpochMintedEpochKey / EpochMintedAmountKey track the global DREAM mint total
	// for the current epoch — the pair enforces max_dream_mint_per_epoch.
	EpochMintedEpochKey  = collections.NewPrefix("econ/epoch_minted_epoch")
	EpochMintedAmountKey = collections.NewPrefix("econ/epoch_minted_amount")
	// DecayLastProcessedEpochKey tracks the most recent epoch for which bulk
	// DREAM decay has been applied to every member (eager pass in EndBlocker).
	// Any lazy ApplyPendingDecay call is a no-op once this pass has run for
	// the current epoch, so same-epoch reads remain consistent.
	DecayLastProcessedEpochKey = collections.NewPrefix("econ/decay_last_processed_epoch")
)

// Bonded-role primitive (generalization of sentinel / curator / verifier).
var (
	// BondedRoleKey: (role_type, address) -> BondedRole. Compound key lets a
	// single address hold multiple roles; prefix iteration on role_type gives
	// the list-all-of-role-type query for free.
	BondedRoleKey = collections.NewPrefix("bondedrole/value/")

	// RoleActivityKey: (role_type, address) -> RoleActivity. Shared
	// accountability record (streaks, cooldown, accuracy ring, per-kind
	// action counters) reported into by the role's surfaces.
	RoleActivityKey = collections.NewPrefix("bondedrole/activity/")

	// BondedRoleConfigKey: role_type -> BondedRoleConfig. Policy snapshot
	// written through by the owning module on operational-params update.
	BondedRoleConfigKey = collections.NewPrefix("bondedrole/config/")
)

// Content challenge keys
var (
	ContentChallengeKey      = collections.NewPrefix("contentchallenge/value/")
	ContentChallengeCountKey = collections.NewPrefix("contentchallenge/count/")

	// ContentChallengesByStatusKey: (status, id) - allows iteration by status
	ContentChallengesByStatusKey = collections.NewPrefix("contentchallenge/by_status/")

	// ContentChallengesByTargetKey: (targetType, targetID) -> challengeID
	// Enforces one active challenge per content item
	ContentChallengesByTargetKey = collections.NewPrefix("contentchallenge/by_target/")
)

// Member key migration (docs/x-rep-spec.md, "Member key migration").
var (
	// TombstoneKey: old address -> Tombstone (forward alias to the canonical
	// address). Written once at finalization, path-compressed afterwards.
	TombstoneKey = collections.NewPrefix("migration/tombstone/")
	// MigratedFromKey: (canonical, finalized_epoch, old) -> exists. Reverse of
	// the tombstone map, ordered by the epoch the old address stopped being
	// canonical so RecentAddressesOf is a bounded range scan.
	MigratedFromKey = collections.NewPrefix("migration/from/")
	// MemberMigrationKey / MemberMigrationCountKey: id -> MemberMigration and
	// its sequence.
	MemberMigrationKey      = collections.NewPrefix("migration/value/")
	MemberMigrationCountKey = collections.NewPrefix("migration/count/")
	// PendingMigrationByMemberKey: from address -> migration id. At most one
	// pending migration per member.
	PendingMigrationByMemberKey = collections.NewPrefix("migration/pending_by_member/")
	// PendingMigrationByTargetKey: to address -> migration id of the ACCEPTED
	// (or OBJECTED) migration into it. Freshness of a target also means nobody
	// else has accepted a migration into it.
	PendingMigrationByTargetKey = collections.NewPrefix("migration/pending_by_target/")
	// MigrationRequestsByTargetKey: (to address, id) -> exists. REQUESTED
	// migrations by target, for queries and the invitation gate. Requests do
	// not reserve the target: anyone can name any address in a request, so a
	// reservation would let a third party squat a victim's recovery target.
	// The target is reserved (PendingMigrationByTarget) only once it accepts.
	MigrationRequestsByTargetKey = collections.NewPrefix("migration/requests_by_target/")
	// MigrationQueueKey: (executes_at, id) -> exists. The EndBlocker
	// finalization queue; ACCEPTED migrations only.
	MigrationQueueKey = collections.NewPrefix("migration/queue/")
	// MigrationAcceptExpiryKey: (expires_at, id) -> exists. REQUESTED
	// migrations the new address has not accepted yet.
	MigrationAcceptExpiryKey = collections.NewPrefix("migration/accept_expiry/")
	// RecoveryCommitmentKey: member -> RecoveryCommitmentSet.
	RecoveryCommitmentKey = collections.NewPrefix("recovery/commitment/")
	// RecoveryCommitKey: sealed hash -> RecoveryCommit (front-running guard).
	RecoveryCommitKey = collections.NewPrefix("recovery/commit/")
	// RecoveryCommitExpiryKey: (expires_at, sealed) -> exists.
	RecoveryCommitExpiryKey = collections.NewPrefix("recovery/commit_expiry/")
	// ZkKeyActivationQueueKey: (activates_at_epoch, member) -> exists. Pending
	// ZK public keys waiting out zk_key_activation_delay.
	ZkKeyActivationQueueKey = collections.NewPrefix("zk/activation_queue/")
)

// Economic-integrity indexes (REP-E-09, REP-E-10). All derived state: rebuilt
// at InitGenesis, never exported.
var (
	// StakesByStakerKey: (staker as stored, stake id) -> exists. Lets zeroing,
	// the circular-stake check and the per-member record cap read one
	// member's stakes instead of every stake on the chain.
	StakesByStakerKey = collections.NewPrefix("stake/by_staker/")
	// PendingInvitationsKey: (created_at, invitation id) -> exists. PENDING
	// invitations only, ordered by creation, so the expiry sweep reads the
	// due prefix instead of every invitation ever made.
	PendingInvitationsKey = collections.NewPrefix("invitation/pending/")
	// HeldInvitationStakesKey: (accountability_end_epoch, invitation id) ->
	// exists. ACCEPTED invitations whose stake is still locked, ordered by the
	// epoch their accountability window closes, so the settlement sweep reads
	// the due prefix.
	HeldInvitationStakesKey = collections.NewPrefix("invitation/held_stake/")
	// TagCountKey: number of registered tags, so the registry cap is checked
	// without walking the registry.
	TagCountKey = collections.NewPrefix("tag/count")
	// TagCreationWindowKey: canonical member -> (epoch, tags created in it).
	// The per-member per-epoch tag creation limit.
	TagCreationWindowKey = collections.NewPrefix("tag/creation_window/")
	// DecayPass*: the in-flight per-epoch decay pass (REP-E-10). The pass
	// covers members, then stake records, a capped batch per block, resuming
	// at the persisted cursor. DecayPassEpoch is present only while a pass
	// runs; DecayPassStakeCursor is present once the member phase is done.
	// Not exported: an export taken mid-pass restarts the pass, which is
	// idempotent for members (LastDecayEpoch) and can at worst decay part of
	// the stake records for one extra epoch.
	DecayPassEpochKey        = collections.NewPrefix("econ/decay_pass/epoch")
	DecayPassMemberCursorKey = collections.NewPrefix("econ/decay_pass/member_cursor")
	DecayPassStakeCursorKey  = collections.NewPrefix("econ/decay_pass/stake_cursor")
	// MemberByMaxRepKey: (max tag reputation, integer part; address) for
	// every member. Maintained by the Member IndexedMap on every write, so
	// jury selection reads reputable members in descending order instead of
	// walking every member (REP-E-10).
	MemberByMaxRepKey = collections.NewPrefix("member/by_max_rep/")
	// Due queues of the per-block EndBlocker sweeps (REP-E-10): (block height
	// the item is next due, id). An entry is a hint written whenever the item
	// enters its live status (IN_REVIEW initiative, ACTIVE challenge, ACTIVE
	// content challenge); the sweep reads only entries at or below the
	// current height, a capped batch per block, re-queues an item that is not
	// due yet at its real deadline and drops entries whose item left the live
	// status. Rebuilt at InitGenesis through the status-index helpers.
	InitiativeCompletionDueKey     = collections.NewPrefix("due/initiative_completion/")
	ChallengeResponseDueKey        = collections.NewPrefix("due/challenge_response/")
	ContentChallengeResponseDueKey = collections.NewPrefix("due/content_challenge_response/")
	// InterimDeadlineDueKey / ProjectExpiryDueKey: the same hint queues for
	// live (PENDING / IN_PROGRESS) interims at their deadline and PROPOSED
	// projects at their expiry_block_height (REP-E-201).
	InterimDeadlineDueKey = collections.NewPrefix("due/interim_deadline/")
	ProjectExpiryDueKey   = collections.NewPrefix("due/project_expiry/")
	// InterimsByAssigneeKey: (assignee address, interim id) for every live
	// interim, so the per-member active cap and a zeroing read one member's
	// interims instead of the whole pending set (REP-E-201). Maintained by
	// UpdateInterim and the status-index helpers; rebuilt at InitGenesis.
	InterimsByAssigneeKey = collections.NewPrefix("interim/by_assignee/")
	// ProposedProjectsByCreatorKey: (creator address as stored on the
	// project, project id) for every PROPOSED project, so the per-creator
	// proposal cap reads one creator's proposals.
	ProposedProjectsByCreatorKey = collections.NewPrefix("project/proposed_by_creator/")
	// UnsettledReviewsByReviewerKey: (reviewer address as stored on the
	// review, initiative id, round) for every InitiativeReview not yet
	// settled, so the reviewer stake-conflict gates read one reviewer's open
	// verdicts instead of every live initiative. Derived: written with the
	// review (setInitiativeReview), rebuilt on genesis import.
	UnsettledReviewsByReviewerKey = collections.NewPrefix("initiativereview/unsettled_by_reviewer/")
	// SubmittedCheckCursorKey: last SUBMITTED initiative id visited by the
	// capped completion-threshold check. Not exported: it restarts at 0.
	SubmittedCheckCursorKey = collections.NewPrefix("due/submitted_check_cursor")
	// ReviewSweepCursorKey: initiative status -> last initiative id of that
	// status the capped review-deadline sweep visited.
	// EscalatedReviewSweepCursorKey: last escalated review the capped
	// escalation-timeout sweep visited. Neither is exported: they restart
	// at 0.
	ReviewSweepCursorKey          = collections.NewPrefix("due/review_sweep_cursor/")
	EscalatedReviewSweepCursorKey = collections.NewPrefix("due/escalated_review_cursor")
	// MemberActionRestorationKey: canonical member -> what an OVERTURNED
	// appeal of the member action needs to undo it (REP-R-14).
	MemberActionRestorationKey = collections.NewPrefix("memberActionRestoration/value/")
	// MemberActionRestorationExpiryKey: (filing window close, member) for
	// restorations with no appeal filed; the EndBlocker drops the record when
	// the window closes unappealed. Removed when an appeal is filed (the
	// record then lives until the appeal's terminal outcome).
	MemberActionRestorationExpiryKey = collections.NewPrefix("memberActionRestoration/expiry/")
	// ContentRepRecordKey: (content conviction target type, content id) ->
	// the reputation that content earned its author this season, per tag
	// (keeper/content_rep.go).
	ContentRepRecordKey = collections.NewPrefix("contentRep/record/")
	// ContentRepAuthorCounterKey: canonical author -> content reputation
	// credited in one rep epoch, the per-author cap counter.
	ContentRepAuthorCounterKey = collections.NewPrefix("contentRep/authorCounter/")
	// ContentRepPassStartKey: block time (unix seconds) the latest per-epoch
	// stake pass started. ContentRepCutoffKey: the creation time up to which
	// the pass in flight counts a stake, which is the start of the pass
	// before it, so a stake earns reputation only once it has been held for
	// a whole epoch.
	ContentRepPassStartKey = collections.NewPrefix("contentRep/passStart")
	ContentRepCutoffKey    = collections.NewPrefix("contentRep/cutoff")
)
