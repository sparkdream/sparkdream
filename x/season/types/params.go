package types

import (
	"fmt"
	"math/big"

	"cosmossdk.io/errors"
	"cosmossdk.io/math"

	reptypes "sparkdream/x/rep/types"
)

// Default parameter values from spec
var (
	// Must match x/rep's default epoch length: the seasonal pool's per-epoch
	// slices are counted in x/rep epochs while season transitions refill it on
	// x/season's clock, so mismatched epoch lengths desynchronize drain from
	// refill (see the cross-network epoch-alignment invariant test).
	DefaultEpochBlocks                  int64  = 14400 // ~1 day at 6s blocks
	DefaultSeasonDurationEpochs         int64  = 150   // ~5 months
	DefaultSeasonTransitionEpochs       int64  = 7     // ~1 week for transition
	DefaultXpVoteCast                   uint64 = 5
	DefaultXpProposalCreated            uint64 = 10
	DefaultXpForumReplyReceived         uint64 = 2
	DefaultXpForumMarkedHelpful         uint64 = 5
	DefaultXpInviteeFirstInitiative     uint64 = 20
	DefaultXpInviteeEstablished         uint64 = 50
	DefaultMaxVoteXpPerEpoch            uint32 = 10
	DefaultMaxForumXpPerEpoch           uint64 = 50
	DefaultMaxXpPerEpoch                uint64 = 200
	DefaultLevelThresholds                     = []uint64{0, 100, 300, 600, 1000, 1500, 2100, 2800, 3600, 4500}
	DefaultBaselineReputation                  = math.LegacyMustNewDecFromStr("0.5")
	DefaultMinGuildMembers              uint32 = 3
	DefaultMaxGuildMembers              uint32 = 100
	DefaultMaxGuildOfficers             uint32 = 5
	DefaultGuildCreationCost                   = math.NewInt(100_000_000) // 100 DREAM (in udream)
	DefaultGuildHopCooldownEpochs       uint64 = 30                       // ~1 month
	DefaultMaxGuildsPerSeason           uint32 = 3
	DefaultMinGuildAgeEpochs            uint64 = 7 // ~1 week
	DefaultMaxPendingInvites            uint32 = 20
	DefaultDisplayNameMinLength         uint32 = 1
	DefaultDisplayNameMaxLength         uint32 = 50
	DefaultDisplayNameChangeCooldown    uint64 = 1 // 1 epoch
	DefaultUsernameMinLength            uint32 = 3
	DefaultUsernameMaxLength            uint32 = 20
	DefaultUsernameChangeCooldown       uint64 = 30                      // 30 epochs
	DefaultUsernameCostDream                   = math.NewInt(10_000_000) // 10 DREAM (in udream)
	DefaultMaxTransitionEpochs          uint64 = 7
	DefaultTransitionBatchSize          uint32 = 100
	DefaultMaxSeasonExtensions          uint32 = 3
	DefaultMaxExtensionEpochs           uint64 = 14 // ~2 weeks
	DefaultGuildDescriptionMaxLength    uint32 = 500
	DefaultGuildInviteTtlEpochs         uint64 = 30 // ~1 month
	DefaultMaxQuestObjectives           uint32 = 5
	DefaultMaxQuestXpReward             uint64 = 100
	DefaultMaxActiveQuestsPerMember     uint32 = 10
	DefaultMaxObjectiveDescLength       uint32 = 200
	DefaultSnapshotRetentionSeasons     uint32 = 10
	DefaultEpochTrackerRetentionEpochs  uint32 = 30
	DefaultVoteXpRecordRetentionSeasons uint32 = 2
	DefaultForumCooldownRetentionEpochs uint32 = 30
	DefaultForumXpMinAccountAgeEpochs   uint64 = 7
	DefaultForumXpReciprocalCooldown    uint64 = 1
	DefaultForumXpSelfReplyCooldown     uint64 = 3
	DefaultTransitionGracePeriod        uint32 = 50400 // ~1 week in blocks
	DefaultTransitionMaxRetries         uint32 = 3
	DefaultDisplayNameReportStake              = math.NewInt(50_000_000)  // 50 DREAM (in udream)
	DefaultDisplayNameAppealStake              = math.NewInt(100_000_000) // 100 DREAM (in udream)
	DefaultDisplayNameAppealPeriod      uint64 = 100800                   // ~7 days in blocks
	DefaultMaxDisplayableTitles         uint32 = 50
	DefaultMaxArchivedTitles            uint32 = 200
	DefaultInviteCleanupInterval        uint32 = 100
	DefaultInviteCleanupBatchSize       uint32 = 50

	// Nomination / Retroactive Public Goods Funding defaults
	DefaultNominationWindowEpochs             uint64 = 14
	DefaultMaxNominationsPerMember            uint64 = 5
	DefaultRetroRewardMaxRecipients           uint64 = 20
	DefaultRetroRewardBudgetRatio                    = math.LegacyNewDecWithPrec(25, 2)         // 0.25
	DefaultRetroRewardBudgetMin                      = math.NewInt(10_000_000_000)              // 10,000 DREAM in micro-DREAM
	DefaultRetroRewardBudgetMax                      = math.NewInt(75_000_000_000)              // 75,000 DREAM in micro-DREAM
	DefaultRetroRewardMinConviction                  = math.LegacyMustNewDecFromStr("50000000") // 50 DREAM of conviction in micro-DREAM
	DefaultNominationConvictionHalfLifeEpochs uint64 = 3
	DefaultNominationRationaleMaxLength       uint32 = 500
	DefaultNominationMinTrustLevel            uint32 = 2
	DefaultNominationStakeMinTrustLevel       uint32 = 1
	DefaultNominationMinStake                        = math.LegacyMustNewDecFromStr("10000000") // 10 DREAM in micro-DREAM
)

// MaxRetroRewardMinStakersForFullFloor is the compiled ceiling of
// retro_reward_min_stakers_for_full_floor. The retro payout counts distinct
// external stakers up to the param in one BeginBlock, reading up to
// max_recipients * param stake records, so the param bounds that work; a
// value past any plausible membership would also leave the budget floor
// permanently scaled down.
const MaxRetroRewardMinStakersForFullFloor uint32 = 1000

// DefaultRetroRewardMaxRecipientShare is one member's share of a season's
// retro PGF budget across all of their nominations: a fifth, so the budget
// floor takes at least five members to collect. Governance only.
var DefaultRetroRewardMaxRecipientShare = math.LegacyNewDecWithPrec(2, 1)

// NewParams creates a new Params instance.
func NewParams() Params {
	return Params{
		EpochBlocks:                        DefaultEpochBlocks,
		SeasonDurationEpochs:               DefaultSeasonDurationEpochs,
		SeasonTransitionEpochs:             DefaultSeasonTransitionEpochs,
		XpVoteCast:                         DefaultXpVoteCast,
		XpProposalCreated:                  DefaultXpProposalCreated,
		XpForumReplyReceived:               DefaultXpForumReplyReceived,
		XpForumMarkedHelpful:               DefaultXpForumMarkedHelpful,
		XpInviteeFirstInitiative:           DefaultXpInviteeFirstInitiative,
		XpInviteeEstablished:               DefaultXpInviteeEstablished,
		MaxVoteXpPerEpoch:                  DefaultMaxVoteXpPerEpoch,
		MaxForumXpPerEpoch:                 DefaultMaxForumXpPerEpoch,
		MaxXpPerEpoch:                      DefaultMaxXpPerEpoch,
		LevelThresholds:                    DefaultLevelThresholds,
		BaselineReputation:                 DefaultBaselineReputation,
		MinGuildMembers:                    DefaultMinGuildMembers,
		MaxGuildMembers:                    DefaultMaxGuildMembers,
		MaxGuildOfficers:                   DefaultMaxGuildOfficers,
		GuildCreationCost:                  DefaultGuildCreationCost,
		GuildHopCooldownEpochs:             DefaultGuildHopCooldownEpochs,
		MaxGuildsPerSeason:                 DefaultMaxGuildsPerSeason,
		MinGuildAgeEpochs:                  DefaultMinGuildAgeEpochs,
		MaxPendingInvites:                  DefaultMaxPendingInvites,
		DisplayNameMinLength:               DefaultDisplayNameMinLength,
		DisplayNameMaxLength:               DefaultDisplayNameMaxLength,
		DisplayNameChangeCooldownEpochs:    DefaultDisplayNameChangeCooldown,
		UsernameMinLength:                  DefaultUsernameMinLength,
		UsernameMaxLength:                  DefaultUsernameMaxLength,
		UsernameChangeCooldownEpochs:       DefaultUsernameChangeCooldown,
		UsernameCostDream:                  DefaultUsernameCostDream,
		MaxTransitionEpochs:                DefaultMaxTransitionEpochs,
		TransitionBatchSize:                DefaultTransitionBatchSize,
		MaxSeasonExtensions:                DefaultMaxSeasonExtensions,
		MaxExtensionEpochs:                 DefaultMaxExtensionEpochs,
		GuildDescriptionMaxLength:          DefaultGuildDescriptionMaxLength,
		GuildInviteTtlEpochs:               DefaultGuildInviteTtlEpochs,
		MaxQuestObjectives:                 DefaultMaxQuestObjectives,
		MaxQuestXpReward:                   DefaultMaxQuestXpReward,
		MaxActiveQuestsPerMember:           DefaultMaxActiveQuestsPerMember,
		MaxObjectiveDescriptionLength:      DefaultMaxObjectiveDescLength,
		SnapshotRetentionSeasons:           DefaultSnapshotRetentionSeasons,
		EpochTrackerRetentionEpochs:        DefaultEpochTrackerRetentionEpochs,
		VoteXpRecordRetentionSeasons:       DefaultVoteXpRecordRetentionSeasons,
		ForumCooldownRetentionEpochs:       DefaultForumCooldownRetentionEpochs,
		ForumXpMinAccountAgeEpochs:         DefaultForumXpMinAccountAgeEpochs,
		ForumXpReciprocalCooldownEpochs:    DefaultForumXpReciprocalCooldown,
		ForumXpSelfReplyCooldownEpochs:     DefaultForumXpSelfReplyCooldown,
		TransitionGracePeriod:              DefaultTransitionGracePeriod,
		TransitionMaxRetries:               DefaultTransitionMaxRetries,
		DisplayNameReportStakeDream:        DefaultDisplayNameReportStake,
		DisplayNameAppealStakeDream:        DefaultDisplayNameAppealStake,
		DisplayNameAppealPeriodBlocks:      DefaultDisplayNameAppealPeriod,
		MaxDisplayableTitles:               DefaultMaxDisplayableTitles,
		MaxArchivedTitles:                  DefaultMaxArchivedTitles,
		InviteCleanupIntervalBlocks:        DefaultInviteCleanupInterval,
		InviteCleanupBatchSize:             DefaultInviteCleanupBatchSize,
		NominationWindowEpochs:             DefaultNominationWindowEpochs,
		MaxNominationsPerMember:            DefaultMaxNominationsPerMember,
		RetroRewardMaxRecipients:           DefaultRetroRewardMaxRecipients,
		RetroRewardBudgetRatio:             DefaultRetroRewardBudgetRatio,
		RetroRewardBudgetMin:               DefaultRetroRewardBudgetMin,
		RetroRewardBudgetMax:               DefaultRetroRewardBudgetMax,
		RetroRewardMaxRecipientShare:       DefaultRetroRewardMaxRecipientShare,
		RetroRewardMinStakersForFullFloor:  DefaultRetroRewardMinStakersForFullFloor,
		RetroRewardMinConviction:           DefaultRetroRewardMinConviction,
		NominationConvictionHalfLifeEpochs: DefaultNominationConvictionHalfLifeEpochs,
		NominationRationaleMaxLength:       DefaultNominationRationaleMaxLength,
		NominationMinTrustLevel:            DefaultNominationMinTrustLevel,
		NominationStakeMinTrustLevel:       DefaultNominationStakeMinTrustLevel,
		NominationMinStake:                 DefaultNominationMinStake,
	}
}

// DefaultParams returns a default set of parameters.
func DefaultParams() Params {
	return NewParams()
}

// Validate validates the set of params.
// HardMaxQuestXpReward is the compiled ceiling on a quest's xp_reward
// (user decision, SEA-23 authority follow-up). It equals the default
// max_xp_per_epoch: one quest can never be worth more than a full epoch of
// capped XP, so a single committee proposal cannot mint levels, titles or
// leaderboard rank through one quest. max_quest_xp_reward (an operational
// param) may only be set at or below it, and quests in genesis are checked
// against it.
const HardMaxQuestXpReward uint64 = 200

func (p Params) Validate() error {
	if p.MaxQuestXpReward > HardMaxQuestXpReward {
		return errors.Wrapf(ErrInvalidParams, "max_quest_xp_reward (%d) exceeds the hard ceiling %d", p.MaxQuestXpReward, HardMaxQuestXpReward)
	}
	if p.EpochBlocks < MinEpochBlocks {
		return errors.Wrapf(ErrInvalidParams, "epoch_blocks (%d) must be >= %d", p.EpochBlocks, MinEpochBlocks)
	}
	if p.SeasonDurationEpochs < MinSeasonDurationEpochs {
		return errors.Wrapf(ErrInvalidParams, "season_duration_epochs (%d) must be >= %d", p.SeasonDurationEpochs, MinSeasonDurationEpochs)
	}
	if p.MinGuildMembers < 1 {
		return errors.Wrapf(ErrInvalidParams, "min_guild_members must be >= 1: %d", p.MinGuildMembers)
	}
	if p.MaxGuildMembers < p.MinGuildMembers {
		return errors.Wrapf(ErrInvalidParams, "max_guild_members (%d) must be >= min_guild_members (%d)", p.MaxGuildMembers, p.MinGuildMembers)
	}
	if p.DisplayNameMinLength > p.DisplayNameMaxLength {
		return errors.Wrapf(ErrInvalidParams, "display_name_min_length (%d) must be <= display_name_max_length (%d)", p.DisplayNameMinLength, p.DisplayNameMaxLength)
	}
	if p.UsernameMinLength > p.UsernameMaxLength {
		return errors.Wrapf(ErrInvalidParams, "username_min_length (%d) must be <= username_max_length (%d)", p.UsernameMinLength, p.UsernameMaxLength)
	}

	// Member key migration: every season-scoped dedup record must stay inside
	// x/rep's alias dedup horizon, or a member could act twice on one
	// season-scoped item with two addresses (member-key-migration plan §3).
	// SEA-14: a season can be extended max_season_extensions times and its
	// transition aborted MaxTransitionAbortsPerSeason times, each abort
	// adding transition_grace_period blocks, so the worst case counts all of
	// them.
	if total := p.MaxSeasonLengthEpochs(); total > reptypes.AliasDedupHorizonEpochs {
		return errors.Wrapf(ErrInvalidParams,
			"season_duration_epochs + season_transition_epochs + max_season_extensions*max_extension_epochs + %d aborts*transition_grace_period (%d epochs) exceeds the x/rep alias dedup horizon (%d epochs)",
			MaxTransitionAbortsPerSeason, total, reptypes.AliasDedupHorizonEpochs)
	}

	// Transition driver params: 0 stalls or silently substitutes magic defaults.
	if p.TransitionBatchSize == 0 {
		return errors.Wrap(ErrInvalidParams, "transition_batch_size must be positive (0 would process no rows and stall season transition)")
	}
	if p.TransitionMaxRetries == 0 {
		return errors.Wrap(ErrInvalidParams, "transition_max_retries must be positive")
	}
	if p.TransitionGracePeriod == 0 {
		return errors.Wrap(ErrInvalidParams, "transition_grace_period must be positive")
	}

	// Retention windows: 0 would immediately GC live data.
	if p.SnapshotRetentionSeasons == 0 {
		return errors.Wrap(ErrInvalidParams, "snapshot_retention_seasons must be positive")
	}
	if p.EpochTrackerRetentionEpochs == 0 {
		return errors.Wrap(ErrInvalidParams, "epoch_tracker_retention_epochs must be positive")
	}
	if p.VoteXpRecordRetentionSeasons == 0 {
		return errors.Wrap(ErrInvalidParams, "vote_xp_record_retention_seasons must be positive")
	}
	if p.ForumCooldownRetentionEpochs == 0 {
		return errors.Wrap(ErrInvalidParams, "forum_cooldown_retention_epochs must be positive")
	}

	// Count limits: 0 disables the relevant feature in a nonsensical way.
	if p.MaxGuildOfficers == 0 {
		return errors.Wrap(ErrInvalidParams, "max_guild_officers must be positive")
	}
	if p.MaxPendingInvites == 0 {
		return errors.Wrap(ErrInvalidParams, "max_pending_invites must be positive")
	}
	if p.MaxQuestObjectives == 0 {
		return errors.Wrap(ErrInvalidParams, "max_quest_objectives must be positive")
	}
	if p.MaxActiveQuestsPerMember == 0 {
		return errors.Wrap(ErrInvalidParams, "max_active_quests_per_member must be positive")
	}

	// baseline_reputation is the value every tag a member held restarts the
	// season at (zero clears the tags); it can never be negative.
	if p.BaselineReputation.IsNil() || p.BaselineReputation.IsNegative() {
		return errors.Wrap(ErrInvalidParams, "baseline_reputation must be non-negative")
	}

	// level_thresholds must be non-empty and strictly increasing.
	if len(p.LevelThresholds) == 0 {
		return errors.Wrap(ErrInvalidParams, "level_thresholds must not be empty")
	}
	for i := 1; i < len(p.LevelThresholds); i++ {
		if p.LevelThresholds[i] <= p.LevelThresholds[i-1] {
			return errors.Wrapf(ErrInvalidParams, "level_thresholds must be strictly increasing: index %d (%d) <= index %d (%d)", i, p.LevelThresholds[i], i-1, p.LevelThresholds[i-1])
		}
	}

	if p.NominationWindowEpochs == 0 {
		return fmt.Errorf("nomination_window_epochs must be positive")
	}
	if p.MaxNominationsPerMember == 0 {
		return fmt.Errorf("max_nominations_per_member must be positive")
	}
	if p.RetroRewardMaxRecipients == 0 {
		return fmt.Errorf("retro_reward_max_recipients must be positive")
	}
	if p.RetroRewardBudgetRatio.IsNegative() || p.RetroRewardBudgetRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("retro_reward_budget_ratio must be between 0 and 1")
	}
	if p.RetroRewardBudgetMin.IsNegative() {
		return fmt.Errorf("retro_reward_budget_min must be non-negative")
	}
	if p.RetroRewardBudgetMax.LT(p.RetroRewardBudgetMin) {
		return fmt.Errorf("retro_reward_budget_max must be >= retro_reward_budget_min")
	}
	// Unset (params stored before the field existed) is valid and means no
	// cap, as the payout reads it.
	if !p.RetroRewardMaxRecipientShare.IsNil() &&
		(p.RetroRewardMaxRecipientShare.IsNegative() || p.RetroRewardMaxRecipientShare.GT(math.LegacyOneDec())) {
		return fmt.Errorf("retro_reward_max_recipient_share must be between 0 and 1")
	}
	if p.RetroRewardMinStakersForFullFloor > MaxRetroRewardMinStakersForFullFloor {
		return fmt.Errorf("retro_reward_min_stakers_for_full_floor (%d) cannot exceed %d",
			p.RetroRewardMinStakersForFullFloor, MaxRetroRewardMinStakersForFullFloor)
	}
	if p.RetroRewardMinConviction.IsNegative() {
		return fmt.Errorf("retro_reward_min_conviction must be non-negative")
	}
	if p.NominationConvictionHalfLifeEpochs == 0 {
		return fmt.Errorf("nomination_conviction_half_life_epochs must be positive")
	}
	if p.NominationMinStake.IsNegative() {
		return fmt.Errorf("nomination_min_stake must be non-negative")
	}
	return nil
}

// DefaultSeasonOperationalParams returns default operational parameters.
func DefaultSeasonOperationalParams() SeasonOperationalParams {
	return SeasonOperationalParams{
		SeasonTransitionEpochs:             DefaultSeasonTransitionEpochs,
		XpVoteCast:                         DefaultXpVoteCast,
		XpProposalCreated:                  DefaultXpProposalCreated,
		XpForumReplyReceived:               DefaultXpForumReplyReceived,
		XpForumMarkedHelpful:               DefaultXpForumMarkedHelpful,
		XpInviteeFirstInitiative:           DefaultXpInviteeFirstInitiative,
		XpInviteeEstablished:               DefaultXpInviteeEstablished,
		MaxVoteXpPerEpoch:                  DefaultMaxVoteXpPerEpoch,
		MaxForumXpPerEpoch:                 DefaultMaxForumXpPerEpoch,
		MaxXpPerEpoch:                      DefaultMaxXpPerEpoch,
		MinGuildMembers:                    DefaultMinGuildMembers,
		MaxGuildOfficers:                   DefaultMaxGuildOfficers,
		GuildCreationCost:                  DefaultGuildCreationCost,
		GuildHopCooldownEpochs:             DefaultGuildHopCooldownEpochs,
		MaxGuildsPerSeason:                 DefaultMaxGuildsPerSeason,
		MinGuildAgeEpochs:                  DefaultMinGuildAgeEpochs,
		MaxPendingInvites:                  DefaultMaxPendingInvites,
		DisplayNameMinLength:               DefaultDisplayNameMinLength,
		DisplayNameMaxLength:               DefaultDisplayNameMaxLength,
		DisplayNameChangeCooldownEpochs:    DefaultDisplayNameChangeCooldown,
		TransitionBatchSize:                DefaultTransitionBatchSize,
		MaxSeasonExtensions:                DefaultMaxSeasonExtensions,
		MaxExtensionEpochs:                 DefaultMaxExtensionEpochs,
		GuildDescriptionMaxLength:          DefaultGuildDescriptionMaxLength,
		GuildInviteTtlEpochs:               DefaultGuildInviteTtlEpochs,
		MaxQuestObjectives:                 DefaultMaxQuestObjectives,
		ForumXpMinAccountAgeEpochs:         DefaultForumXpMinAccountAgeEpochs,
		ForumXpReciprocalCooldownEpochs:    DefaultForumXpReciprocalCooldown,
		ForumXpSelfReplyCooldownEpochs:     DefaultForumXpSelfReplyCooldown,
		TransitionGracePeriod:              DefaultTransitionGracePeriod,
		MaxQuestXpReward:                   DefaultMaxQuestXpReward,
		UsernameMinLength:                  DefaultUsernameMinLength,
		UsernameMaxLength:                  DefaultUsernameMaxLength,
		UsernameChangeCooldownEpochs:       DefaultUsernameChangeCooldown,
		UsernameCostDream:                  DefaultUsernameCostDream,
		MaxActiveQuestsPerMember:           DefaultMaxActiveQuestsPerMember,
		DisplayNameReportStakeDream:        DefaultDisplayNameReportStake,
		MaxDisplayableTitles:               DefaultMaxDisplayableTitles,
		InviteCleanupIntervalBlocks:        DefaultInviteCleanupInterval,
		InviteCleanupBatchSize:             DefaultInviteCleanupBatchSize,
		MaxObjectiveDescriptionLength:      DefaultMaxObjectiveDescLength,
		DisplayNameAppealStakeDream:        DefaultDisplayNameAppealStake,
		DisplayNameAppealPeriodBlocks:      DefaultDisplayNameAppealPeriod,
		MaxArchivedTitles:                  DefaultMaxArchivedTitles,
		NominationWindowEpochs:             DefaultNominationWindowEpochs,
		MaxNominationsPerMember:            DefaultMaxNominationsPerMember,
		RetroRewardMaxRecipients:           DefaultRetroRewardMaxRecipients,
		RetroRewardBudgetRatio:             DefaultRetroRewardBudgetRatio,
		RetroRewardBudgetMin:               DefaultRetroRewardBudgetMin,
		RetroRewardBudgetMax:               DefaultRetroRewardBudgetMax,
		RetroRewardMinConviction:           DefaultRetroRewardMinConviction,
		NominationConvictionHalfLifeEpochs: DefaultNominationConvictionHalfLifeEpochs,
		NominationRationaleMaxLength:       DefaultNominationRationaleMaxLength,
		NominationMinTrustLevel:            DefaultNominationMinTrustLevel,
		NominationStakeMinTrustLevel:       DefaultNominationStakeMinTrustLevel,
		NominationMinStake:                 DefaultNominationMinStake,
	}
}

// Validate validates the operational parameters.
func (op SeasonOperationalParams) Validate() error {
	if op.MaxQuestXpReward > HardMaxQuestXpReward {
		return fmt.Errorf("max_quest_xp_reward (%d) exceeds the hard ceiling %d", op.MaxQuestXpReward, HardMaxQuestXpReward)
	}
	if op.SeasonTransitionEpochs <= 0 {
		return fmt.Errorf("season_transition_epochs must be positive: %d", op.SeasonTransitionEpochs)
	}
	if op.DisplayNameMinLength > op.DisplayNameMaxLength {
		return fmt.Errorf("display_name_min_length (%d) must be <= display_name_max_length (%d)", op.DisplayNameMinLength, op.DisplayNameMaxLength)
	}
	if op.UsernameMinLength > op.UsernameMaxLength {
		return fmt.Errorf("username_min_length (%d) must be <= username_max_length (%d)", op.UsernameMinLength, op.UsernameMaxLength)
	}
	if op.MinGuildMembers < 1 {
		return fmt.Errorf("min_guild_members must be >= 1: %d", op.MinGuildMembers)
	}
	if op.TransitionBatchSize == 0 {
		return fmt.Errorf("transition_batch_size must be positive (0 would process no rows and stall season transition)")
	}
	if op.TransitionGracePeriod == 0 {
		return fmt.Errorf("transition_grace_period must be positive")
	}
	if op.MaxGuildOfficers == 0 {
		return fmt.Errorf("max_guild_officers must be positive")
	}
	if op.MaxPendingInvites == 0 {
		return fmt.Errorf("max_pending_invites must be positive")
	}
	if op.MaxQuestObjectives == 0 {
		return fmt.Errorf("max_quest_objectives must be positive")
	}
	if op.MaxActiveQuestsPerMember == 0 {
		return fmt.Errorf("max_active_quests_per_member must be positive")
	}
	if op.NominationWindowEpochs == 0 {
		return fmt.Errorf("nomination_window_epochs must be positive")
	}
	if op.MaxNominationsPerMember == 0 {
		return fmt.Errorf("max_nominations_per_member must be positive")
	}
	if op.RetroRewardMaxRecipients == 0 {
		return fmt.Errorf("retro_reward_max_recipients must be positive")
	}
	if op.RetroRewardBudgetRatio.IsNegative() || op.RetroRewardBudgetRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("retro_reward_budget_ratio must be between 0 and 1")
	}
	if op.RetroRewardBudgetMin.IsNegative() {
		return fmt.Errorf("retro_reward_budget_min must be non-negative")
	}
	if op.RetroRewardBudgetMax.LT(op.RetroRewardBudgetMin) {
		return fmt.Errorf("retro_reward_budget_max must be >= retro_reward_budget_min")
	}
	if op.RetroRewardMinConviction.IsNegative() {
		return fmt.Errorf("retro_reward_min_conviction must be non-negative")
	}
	if op.NominationConvictionHalfLifeEpochs == 0 {
		return fmt.Errorf("nomination_conviction_half_life_epochs must be positive")
	}
	if op.NominationMinStake.IsNegative() {
		return fmt.Errorf("nomination_min_stake must be non-negative")
	}
	return nil
}

// ApplyOperationalParams copies all operational fields from SeasonOperationalParams
// onto the full Params, preserving governance-only fields (level_thresholds,
// baseline_reputation, max_guild_members, retention settings, max_transition_epochs,
// transition_max_retries).
func (p Params) ApplyOperationalParams(op SeasonOperationalParams) Params {
	p.SeasonTransitionEpochs = op.SeasonTransitionEpochs
	p.XpVoteCast = op.XpVoteCast
	p.XpProposalCreated = op.XpProposalCreated
	p.XpForumReplyReceived = op.XpForumReplyReceived
	p.XpForumMarkedHelpful = op.XpForumMarkedHelpful
	p.XpInviteeFirstInitiative = op.XpInviteeFirstInitiative
	p.XpInviteeEstablished = op.XpInviteeEstablished
	p.MaxVoteXpPerEpoch = op.MaxVoteXpPerEpoch
	p.MaxForumXpPerEpoch = op.MaxForumXpPerEpoch
	p.MaxXpPerEpoch = op.MaxXpPerEpoch
	p.MinGuildMembers = op.MinGuildMembers
	p.MaxGuildOfficers = op.MaxGuildOfficers
	p.GuildCreationCost = op.GuildCreationCost
	p.GuildHopCooldownEpochs = op.GuildHopCooldownEpochs
	p.MaxGuildsPerSeason = op.MaxGuildsPerSeason
	p.MinGuildAgeEpochs = op.MinGuildAgeEpochs
	p.MaxPendingInvites = op.MaxPendingInvites
	p.DisplayNameMinLength = op.DisplayNameMinLength
	p.DisplayNameMaxLength = op.DisplayNameMaxLength
	p.DisplayNameChangeCooldownEpochs = op.DisplayNameChangeCooldownEpochs
	p.TransitionBatchSize = op.TransitionBatchSize
	p.MaxSeasonExtensions = op.MaxSeasonExtensions
	p.MaxExtensionEpochs = op.MaxExtensionEpochs
	p.GuildDescriptionMaxLength = op.GuildDescriptionMaxLength
	p.GuildInviteTtlEpochs = op.GuildInviteTtlEpochs
	p.MaxQuestObjectives = op.MaxQuestObjectives
	p.ForumXpMinAccountAgeEpochs = op.ForumXpMinAccountAgeEpochs
	p.ForumXpReciprocalCooldownEpochs = op.ForumXpReciprocalCooldownEpochs
	p.ForumXpSelfReplyCooldownEpochs = op.ForumXpSelfReplyCooldownEpochs
	p.TransitionGracePeriod = op.TransitionGracePeriod
	p.MaxQuestXpReward = op.MaxQuestXpReward
	p.UsernameMinLength = op.UsernameMinLength
	p.UsernameMaxLength = op.UsernameMaxLength
	p.UsernameChangeCooldownEpochs = op.UsernameChangeCooldownEpochs
	p.UsernameCostDream = op.UsernameCostDream
	p.MaxActiveQuestsPerMember = op.MaxActiveQuestsPerMember
	p.DisplayNameReportStakeDream = op.DisplayNameReportStakeDream
	p.MaxDisplayableTitles = op.MaxDisplayableTitles
	p.InviteCleanupIntervalBlocks = op.InviteCleanupIntervalBlocks
	p.InviteCleanupBatchSize = op.InviteCleanupBatchSize
	p.MaxObjectiveDescriptionLength = op.MaxObjectiveDescriptionLength
	p.DisplayNameAppealStakeDream = op.DisplayNameAppealStakeDream
	p.DisplayNameAppealPeriodBlocks = op.DisplayNameAppealPeriodBlocks
	p.MaxArchivedTitles = op.MaxArchivedTitles
	p.NominationWindowEpochs = op.NominationWindowEpochs
	p.MaxNominationsPerMember = op.MaxNominationsPerMember
	p.RetroRewardMaxRecipients = op.RetroRewardMaxRecipients
	p.RetroRewardBudgetRatio = op.RetroRewardBudgetRatio
	p.RetroRewardBudgetMin = op.RetroRewardBudgetMin
	p.RetroRewardBudgetMax = op.RetroRewardBudgetMax
	p.RetroRewardMinConviction = op.RetroRewardMinConviction
	p.NominationConvictionHalfLifeEpochs = op.NominationConvictionHalfLifeEpochs
	p.NominationRationaleMaxLength = op.NominationRationaleMaxLength
	p.NominationMinTrustLevel = op.NominationMinTrustLevel
	p.NominationStakeMinTrustLevel = op.NominationStakeMinTrustLevel
	p.NominationMinStake = op.NominationMinStake
	return p
}

// ExtractOperationalParams extracts the operational fields from Params into SeasonOperationalParams.
func (p Params) ExtractOperationalParams() SeasonOperationalParams {
	return SeasonOperationalParams{
		SeasonTransitionEpochs:             p.SeasonTransitionEpochs,
		XpVoteCast:                         p.XpVoteCast,
		XpProposalCreated:                  p.XpProposalCreated,
		XpForumReplyReceived:               p.XpForumReplyReceived,
		XpForumMarkedHelpful:               p.XpForumMarkedHelpful,
		XpInviteeFirstInitiative:           p.XpInviteeFirstInitiative,
		XpInviteeEstablished:               p.XpInviteeEstablished,
		MaxVoteXpPerEpoch:                  p.MaxVoteXpPerEpoch,
		MaxForumXpPerEpoch:                 p.MaxForumXpPerEpoch,
		MaxXpPerEpoch:                      p.MaxXpPerEpoch,
		MinGuildMembers:                    p.MinGuildMembers,
		MaxGuildOfficers:                   p.MaxGuildOfficers,
		GuildCreationCost:                  p.GuildCreationCost,
		GuildHopCooldownEpochs:             p.GuildHopCooldownEpochs,
		MaxGuildsPerSeason:                 p.MaxGuildsPerSeason,
		MinGuildAgeEpochs:                  p.MinGuildAgeEpochs,
		MaxPendingInvites:                  p.MaxPendingInvites,
		DisplayNameMinLength:               p.DisplayNameMinLength,
		DisplayNameMaxLength:               p.DisplayNameMaxLength,
		DisplayNameChangeCooldownEpochs:    p.DisplayNameChangeCooldownEpochs,
		TransitionBatchSize:                p.TransitionBatchSize,
		MaxSeasonExtensions:                p.MaxSeasonExtensions,
		MaxExtensionEpochs:                 p.MaxExtensionEpochs,
		GuildDescriptionMaxLength:          p.GuildDescriptionMaxLength,
		GuildInviteTtlEpochs:               p.GuildInviteTtlEpochs,
		MaxQuestObjectives:                 p.MaxQuestObjectives,
		ForumXpMinAccountAgeEpochs:         p.ForumXpMinAccountAgeEpochs,
		ForumXpReciprocalCooldownEpochs:    p.ForumXpReciprocalCooldownEpochs,
		ForumXpSelfReplyCooldownEpochs:     p.ForumXpSelfReplyCooldownEpochs,
		TransitionGracePeriod:              p.TransitionGracePeriod,
		MaxQuestXpReward:                   p.MaxQuestXpReward,
		UsernameMinLength:                  p.UsernameMinLength,
		UsernameMaxLength:                  p.UsernameMaxLength,
		UsernameChangeCooldownEpochs:       p.UsernameChangeCooldownEpochs,
		UsernameCostDream:                  p.UsernameCostDream,
		MaxActiveQuestsPerMember:           p.MaxActiveQuestsPerMember,
		DisplayNameReportStakeDream:        p.DisplayNameReportStakeDream,
		MaxDisplayableTitles:               p.MaxDisplayableTitles,
		InviteCleanupIntervalBlocks:        p.InviteCleanupIntervalBlocks,
		InviteCleanupBatchSize:             p.InviteCleanupBatchSize,
		MaxObjectiveDescriptionLength:      p.MaxObjectiveDescriptionLength,
		DisplayNameAppealStakeDream:        p.DisplayNameAppealStakeDream,
		DisplayNameAppealPeriodBlocks:      p.DisplayNameAppealPeriodBlocks,
		MaxArchivedTitles:                  p.MaxArchivedTitles,
		NominationWindowEpochs:             p.NominationWindowEpochs,
		MaxNominationsPerMember:            p.MaxNominationsPerMember,
		RetroRewardMaxRecipients:           p.RetroRewardMaxRecipients,
		RetroRewardBudgetRatio:             p.RetroRewardBudgetRatio,
		RetroRewardBudgetMin:               p.RetroRewardBudgetMin,
		RetroRewardBudgetMax:               p.RetroRewardBudgetMax,
		RetroRewardMinConviction:           p.RetroRewardMinConviction,
		NominationConvictionHalfLifeEpochs: p.NominationConvictionHalfLifeEpochs,
		NominationRationaleMaxLength:       p.NominationRationaleMaxLength,
		NominationMinTrustLevel:            p.NominationMinTrustLevel,
		NominationStakeMinTrustLevel:       p.NominationStakeMinTrustLevel,
		NominationMinStake:                 p.NominationMinStake,
	}
}

// MaxTransitionAbortsPerSeason caps MsgAbortSeasonTransition per season.
// Every abort pushes the season end out by transition_grace_period, so an
// unbounded number would let a season outlive x/rep's alias dedup horizon
// (SEA-14).
const MaxTransitionAbortsPerSeason = 2

// MaxSeasonLengthEpochs is the longest a season can run, in epochs: its
// duration and transition, every allowed extension, and every allowed
// abort's grace period (rounded up to whole epochs). Saturates instead of
// overflowing on absurd values.
func (p Params) MaxSeasonLengthEpochs() int64 {
	const ceiling = int64(1) << 62
	total := p.SeasonDurationEpochs + p.SeasonTransitionEpochs
	ext := new(big.Int).Mul(new(big.Int).SetUint64(uint64(p.MaxSeasonExtensions)), new(big.Int).SetUint64(p.MaxExtensionEpochs))
	if !ext.IsInt64() || ext.Int64() > ceiling {
		return ceiling
	}
	total += ext.Int64()
	if p.EpochBlocks > 0 {
		graceEpochs := (int64(p.TransitionGracePeriod) + p.EpochBlocks - 1) / p.EpochBlocks
		total += MaxTransitionAbortsPerSeason * graceEpochs
	}
	if total < 0 || total > ceiling {
		return ceiling
	}
	return total
}
