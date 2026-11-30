package types

import (
	"fmt"

	"cosmossdk.io/math"

	reptypes "sparkdream/x/rep/types"
)

var (
	DefaultMaxCollectionsBase            uint32 = 5
	DefaultMaxCollectionsPerTrustLevel   uint32 = 15
	DefaultMaxItemsPerCollection         uint32 = 500
	DefaultMaxTitleLength                uint32 = 128
	DefaultMaxNameLength                 uint32 = 128
	DefaultMaxDescriptionLength          uint32 = 1024
	DefaultMaxTagLength                  uint32 = 32
	DefaultMaxTagsPerCollection          uint32 = 10
	DefaultMaxAttributesPerItem          uint32 = 20
	DefaultMaxAttributeKeyLength         uint32 = 64
	DefaultMaxAttributeValueLength       uint32 = 256
	DefaultMaxReferenceFieldLength       uint32 = 256
	DefaultMaxEncryptedDataSize          uint32 = 4096
	DefaultMaxCollaboratorsPerCollection uint32 = 20
	DefaultMaxBatchSize                  uint32 = 50
	DefaultMaxTTLBlocks                  int64  = 0      // 0 = unlimited
	DefaultMaxNonMemberTTLBlocks         int64  = 432000 // ~30 days
	DefaultMaxPrunePerBlock              uint32 = 100

	DefaultBaseCollectionDeposit = math.NewInt(1000000) // 1 SPARK
	DefaultPerItemDeposit        = math.NewInt(100000)  // 0.1 SPARK
	DefaultPerItemSpamTax        = math.NewInt(500000)  // 0.5 SPARK

	DefaultSponsorFee                        = math.NewInt(1000000) // 1 SPARK
	DefaultMinSponsorTrustLevel              = "TRUST_LEVEL_ESTABLISHED"
	DefaultSponsorshipRequestTTLBlocks int64 = 100800 // ~7 days

	DefaultMinCuratorBond                  = math.NewInt(500_000_000) // 500 DREAM (in udream)
	DefaultMinCuratorTrustLevel            = "TRUST_LEVEL_PROVISIONAL"
	DefaultMinCuratorAgeBlocks      int64  = 0 // No registration-age cooldown; bond + per-call slashing are the deterrents
	DefaultMaxTagsPerReview         uint32 = 5
	DefaultMaxReviewCommentLength   uint32 = 512
	DefaultMaxReviewsPerCollection  uint32 = 20
	DefaultCuratorSlashFraction            = math.LegacyNewDecWithPrec(10, 2) // 10%
	DefaultChallengeRewardFraction         = math.LegacyNewDecWithPrec(80, 2) // 80%
	DefaultChallengeWindowBlocks    int64  = 100800                           // ~7 days
	DefaultChallengeDeposit                = math.NewInt(250_000_000)         // 250 DREAM (in udream)
	DefaultMaxChallengeReasonLength uint32 = 1024

	// Bonded-role demotion thresholds for ROLE_TYPE_COLLECT_CURATOR.
	DefaultCuratorDemotionCooldown       int64  = 604800                   // 7 days
	DefaultCuratorDemotionThreshold             = math.NewInt(250_000_000) // 250 DREAM (in udream)
	DefaultCuratorOverturnDemotionStreak uint64 = 3
	// DefaultCuratorUnbondCooldown is the period during which a curator's bond
	// stays locked and slashable after MsgUnbondRole. Mirrors the demotion
	// cooldown at 7 days — gives ratings a slashing window before the bond
	// becomes available again.
	DefaultCuratorUnbondCooldown int64 = 604800 // 7 days

	// Reaction defaults
	DefaultDownvoteCost              = math.NewInt(25000000) // 25 SPARK
	DefaultMaxUpvotesPerDay   uint32 = 100
	DefaultMaxDownvotesPerDay uint32 = 20

	// Flagging defaults
	DefaultFlagReviewThreshold  uint32 = 5
	DefaultMaxFlagsPerDay       uint32 = 20
	DefaultMaxFlaggersPerTarget uint32 = 50
	DefaultFlagExpirationBlocks int64  = 100800 // ~7 days
	DefaultMaxFlagReasonLength  uint32 = 512

	// Sentinel moderation defaults
	DefaultSentinelCommitAmount       = math.NewInt(100_000_000) // 100 DREAM (in udream)
	DefaultHideExpiryBlocks     int64 = 100800                   // ~7 days
	DefaultAppealCooldownBlocks int64 = 600                      // ~1 hour

	DefaultSentinelUnhideWindowBlocks int64 = 14400 // ~24 hours

	// Forum parity: forum's max_hides_per_epoch defaults to 50/UTC-day.
	DefaultMaxHidesPerSentinelPerDay uint32 = 50

	// Endorsement defaults
	DefaultEndorsementCreationFee                = math.NewInt(10000000)            // 10 SPARK
	DefaultEndorsementDreamStake                 = math.NewInt(100_000_000)         // 100 DREAM (in udream)
	DefaultEndorsementStakeDuration        int64 = 432000                           // ~30 days
	DefaultEndorsementExpiryBlocks         int64 = 432000                           // ~30 days
	DefaultEndorsementFeeEndorserShare           = math.LegacyNewDecWithPrec(80, 2) // 80%
	DefaultEndorsementDeletionBurnFraction       = math.LegacyNewDecWithPrec(10, 2) // 10%

	// Conviction renewal defaults
	DefaultConvictionRenewalThreshold       = math.LegacyZeroDec() // 0 = disabled by default
	DefaultConvictionRenewalPeriod    int64 = 432000               // ~30 days (same as MaxNonMemberTTLBlocks)

	// Pinning defaults
	DefaultPinMinTrustLevel uint32 = 2 // ESTABLISHED
	DefaultMaxPinsPerDay    uint32 = 10

	// MakeCollectionPermanent defaults. Lower than DefaultPinMinTrustLevel
	// because preservation (committing the deposit so the collection never
	// expires) is a smaller curator action than featuring it on the pinned
	// list.
	DefaultMakePermanentMinTrustLevel uint32 = 1 // PROVISIONAL
	// DefaultMaxMakePermanentPerDay caps MsgMakeCollectionPermanent per address
	// per day, independent of MaxPinsPerDay.
	DefaultMaxMakePermanentPerDay uint32 = 5

	// Non-member collaboration defaults. Stake amount matches the endorsement
	// stake (same trust signal). Burn fraction is heavier than
	// DefaultEndorsementDeletionBurnFraction because HIDDEN at exit is an
	// explicit misconduct signal, not just abandonment. Cap is a sub-cap of
	// DefaultMaxCollaboratorsPerCollection (20).
	DefaultNonMemberCollabDreamStake                     = math.NewInt(100_000_000)         // 100 DREAM (in udream)
	DefaultNonMemberCollabBurnFraction                   = math.LegacyNewDecWithPrec(50, 2) // 50%
	DefaultMaxNonMemberCollaboratorsPerCollection uint32 = 2

	// DefaultMaxPromotionsPerBlock matches the blog/forum cap. Each unit of
	// work in the EndBlocker promotion drain (a collaborator-stake release or
	// an owned-collection promotion) counts against the per-block budget.
	DefaultMaxPromotionsPerBlock uint32 = 50

	// Slash rep-penalty defaults. Magnitudes follow x/reveal's pattern of
	// small absolute deductions (10–20). Endorser is the strongest claim
	// (content quality) so it carries the strongest content-aligned penalty;
	// author is highest because they authored the bad content; inviter is
	// lowest because vouching for a person's future contributions is the
	// weakest claim.
	DefaultEndorserRepPenalty      = math.LegacyNewDec(10)
	DefaultCollabInviterRepPenalty = math.LegacyNewDec(5)
	DefaultAuthorRepPenalty        = math.LegacyNewDec(15)
)

// DefaultParams returns a default set of parameters.
func DefaultParams() Params {
	return Params{
		MaxCollectionsBase:              DefaultMaxCollectionsBase,
		MaxCollectionsPerTrustLevel:     DefaultMaxCollectionsPerTrustLevel,
		MaxItemsPerCollection:           DefaultMaxItemsPerCollection,
		MaxTitleLength:                  DefaultMaxTitleLength,
		MaxNameLength:                   DefaultMaxNameLength,
		MaxDescriptionLength:            DefaultMaxDescriptionLength,
		MaxTagLength:                    DefaultMaxTagLength,
		MaxTagsPerCollection:            DefaultMaxTagsPerCollection,
		MaxAttributesPerItem:            DefaultMaxAttributesPerItem,
		MaxAttributeKeyLength:           DefaultMaxAttributeKeyLength,
		MaxAttributeValueLength:         DefaultMaxAttributeValueLength,
		MaxReferenceFieldLength:         DefaultMaxReferenceFieldLength,
		MaxEncryptedDataSize:            DefaultMaxEncryptedDataSize,
		MaxCollaboratorsPerCollection:   DefaultMaxCollaboratorsPerCollection,
		MaxBatchSize:                    DefaultMaxBatchSize,
		MaxTtlBlocks:                    DefaultMaxTTLBlocks,
		MaxNonMemberTtlBlocks:           DefaultMaxNonMemberTTLBlocks,
		MaxPrunePerBlock:                DefaultMaxPrunePerBlock,
		BaseCollectionDeposit:           DefaultBaseCollectionDeposit,
		PerItemDeposit:                  DefaultPerItemDeposit,
		PerItemSpamTax:                  DefaultPerItemSpamTax,
		SponsorFee:                      DefaultSponsorFee,
		MinSponsorTrustLevel:            DefaultMinSponsorTrustLevel,
		SponsorshipRequestTtlBlocks:     DefaultSponsorshipRequestTTLBlocks,
		MinCuratorBond:                  DefaultMinCuratorBond,
		MinCuratorTrustLevel:            DefaultMinCuratorTrustLevel,
		MinCuratorAgeBlocks:             DefaultMinCuratorAgeBlocks,
		MaxTagsPerReview:                DefaultMaxTagsPerReview,
		MaxReviewCommentLength:          DefaultMaxReviewCommentLength,
		MaxReviewsPerCollection:         DefaultMaxReviewsPerCollection,
		CuratorSlashFraction:            DefaultCuratorSlashFraction,
		ChallengeRewardFraction:         DefaultChallengeRewardFraction,
		ChallengeWindowBlocks:           DefaultChallengeWindowBlocks,
		ChallengeDeposit:                DefaultChallengeDeposit,
		MaxChallengeReasonLength:        DefaultMaxChallengeReasonLength,
		DownvoteCost:                    DefaultDownvoteCost,
		MaxUpvotesPerDay:                DefaultMaxUpvotesPerDay,
		MaxDownvotesPerDay:              DefaultMaxDownvotesPerDay,
		FlagReviewThreshold:             DefaultFlagReviewThreshold,
		MaxFlagsPerDay:                  DefaultMaxFlagsPerDay,
		MaxFlaggersPerTarget:            DefaultMaxFlaggersPerTarget,
		FlagExpirationBlocks:            DefaultFlagExpirationBlocks,
		MaxFlagReasonLength:             DefaultMaxFlagReasonLength,
		SentinelCommitAmount:            DefaultSentinelCommitAmount,
		HideExpiryBlocks:                DefaultHideExpiryBlocks,
		AppealCooldownBlocks:            DefaultAppealCooldownBlocks,
		SentinelUnhideWindowBlocks:      DefaultSentinelUnhideWindowBlocks,
		MaxHidesPerSentinelPerDay:       DefaultMaxHidesPerSentinelPerDay,
		EndorsementCreationFee:          DefaultEndorsementCreationFee,
		EndorsementDreamStake:           DefaultEndorsementDreamStake,
		EndorsementStakeDuration:        DefaultEndorsementStakeDuration,
		EndorsementExpiryBlocks:         DefaultEndorsementExpiryBlocks,
		EndorsementFeeEndorserShare:     DefaultEndorsementFeeEndorserShare,
		EndorsementDeletionBurnFraction: DefaultEndorsementDeletionBurnFraction,
		ConvictionRenewalThreshold:      DefaultConvictionRenewalThreshold,
		ConvictionRenewalPeriod:         DefaultConvictionRenewalPeriod,
		PinMinTrustLevel:                DefaultPinMinTrustLevel,
		MaxPinsPerDay:                   DefaultMaxPinsPerDay,
		MakePermanentMinTrustLevel:      DefaultMakePermanentMinTrustLevel,
		MaxMakePermanentPerDay:          DefaultMaxMakePermanentPerDay,
		CuratorDemotionCooldown:         DefaultCuratorDemotionCooldown,
		CuratorDemotionThreshold:        DefaultCuratorDemotionThreshold,
		CuratorOverturnDemotionStreak:   DefaultCuratorOverturnDemotionStreak,
		CuratorUnbondCooldown:           DefaultCuratorUnbondCooldown,
		MaxCuratorBond:                  reptypes.DefaultMaxRoleBond(reptypes.DefaultMaxCuratorBondDream),
		CuratorInactivityUnbondEpochs:   reptypes.DefaultRoleInactivityUnbondEpochs(),

		NonMemberCollabDreamStake:              DefaultNonMemberCollabDreamStake,
		NonMemberCollabBurnFraction:            DefaultNonMemberCollabBurnFraction,
		MaxNonMemberCollaboratorsPerCollection: DefaultMaxNonMemberCollaboratorsPerCollection,

		MaxPromotionsPerBlock: DefaultMaxPromotionsPerBlock,

		EndorserRepPenalty:      DefaultEndorserRepPenalty,
		CollabInviterRepPenalty: DefaultCollabInviterRepPenalty,
		AuthorRepPenalty:        DefaultAuthorRepPenalty,
	}
}

// Validate validates the set of params.
func (p Params) Validate() error {
	if p.MaxCollectionsBase == 0 {
		return fmt.Errorf("max_collections_base must be positive")
	}
	if p.MaxItemsPerCollection == 0 {
		return fmt.Errorf("max_items_per_collection must be positive")
	}
	if p.MaxTitleLength == 0 {
		return fmt.Errorf("max_title_length must be positive")
	}
	if p.MaxNameLength == 0 {
		return fmt.Errorf("max_name_length must be positive")
	}
	if p.MaxDescriptionLength == 0 {
		return fmt.Errorf("max_description_length must be positive")
	}
	if p.MaxTagLength == 0 {
		return fmt.Errorf("max_tag_length must be positive")
	}
	if p.MaxTagsPerCollection == 0 {
		return fmt.Errorf("max_tags_per_collection must be positive")
	}
	if p.MaxAttributesPerItem == 0 {
		return fmt.Errorf("max_attributes_per_item must be positive")
	}
	if p.MaxAttributeKeyLength == 0 {
		return fmt.Errorf("max_attribute_key_length must be positive")
	}
	if p.MaxAttributeValueLength == 0 {
		return fmt.Errorf("max_attribute_value_length must be positive")
	}
	if p.MaxReferenceFieldLength == 0 {
		return fmt.Errorf("max_reference_field_length must be positive")
	}
	if p.MaxEncryptedDataSize == 0 {
		return fmt.Errorf("max_encrypted_data_size must be positive")
	}
	if p.MaxCollaboratorsPerCollection == 0 {
		return fmt.Errorf("max_collaborators_per_collection must be positive")
	}
	if p.MaxBatchSize == 0 {
		return fmt.Errorf("max_batch_size must be positive")
	}
	if p.MaxTtlBlocks < 0 {
		return fmt.Errorf("max_ttl_blocks must be non-negative: %d", p.MaxTtlBlocks)
	}
	if p.MaxNonMemberTtlBlocks <= 0 {
		return fmt.Errorf("max_non_member_ttl_blocks must be positive: %d", p.MaxNonMemberTtlBlocks)
	}
	if p.MaxPrunePerBlock == 0 {
		return fmt.Errorf("max_prune_per_block must be positive")
	}
	if p.BaseCollectionDeposit.IsNil() || !p.BaseCollectionDeposit.IsPositive() {
		return fmt.Errorf("base_collection_deposit must be positive: %s", p.BaseCollectionDeposit)
	}
	if p.PerItemDeposit.IsNil() || !p.PerItemDeposit.IsPositive() {
		return fmt.Errorf("per_item_deposit must be positive: %s", p.PerItemDeposit)
	}
	if p.PerItemSpamTax.IsNil() || p.PerItemSpamTax.IsNegative() {
		return fmt.Errorf("per_item_spam_tax must be non-negative: %s", p.PerItemSpamTax)
	}
	if p.SponsorFee.IsNil() || !p.SponsorFee.IsPositive() {
		return fmt.Errorf("sponsor_fee must be positive: %s", p.SponsorFee)
	}
	if p.MinSponsorTrustLevel == "" {
		return fmt.Errorf("min_sponsor_trust_level must not be empty")
	}
	if p.SponsorshipRequestTtlBlocks <= 0 {
		return fmt.Errorf("sponsorship_request_ttl_blocks must be positive: %d", p.SponsorshipRequestTtlBlocks)
	}
	if p.MinCuratorBond.IsNil() || !p.MinCuratorBond.IsPositive() {
		return fmt.Errorf("min_curator_bond must be positive: %s", p.MinCuratorBond)
	}
	if err := reptypes.ValidateRoleBondLimits("curator", p.MaxCuratorBond, p.MinCuratorBond,
		p.CuratorInactivityUnbondEpochs); err != nil {
		return err
	}
	if p.MinCuratorTrustLevel == "" {
		return fmt.Errorf("min_curator_trust_level must not be empty")
	}
	if _, ok := reptypes.TrustLevel_value[p.MinCuratorTrustLevel]; !ok {
		return fmt.Errorf("invalid min_curator_trust_level: %s", p.MinCuratorTrustLevel)
	}
	if p.MinCuratorAgeBlocks < 0 {
		return fmt.Errorf("min_curator_age_blocks must be non-negative: %d", p.MinCuratorAgeBlocks)
	}
	if p.MaxTagsPerReview == 0 {
		return fmt.Errorf("max_tags_per_review must be positive")
	}
	if p.MaxReviewCommentLength == 0 {
		return fmt.Errorf("max_review_comment_length must be positive")
	}
	if p.MaxReviewsPerCollection == 0 {
		return fmt.Errorf("max_reviews_per_collection must be positive")
	}
	if p.CuratorSlashFraction.IsNil() || !p.CuratorSlashFraction.IsPositive() {
		return fmt.Errorf("curator_slash_fraction must be positive: %s", p.CuratorSlashFraction)
	}
	if p.CuratorSlashFraction.GT(math.LegacyOneDec()) {
		return fmt.Errorf("curator_slash_fraction must be <= 1: %s", p.CuratorSlashFraction)
	}
	if p.ChallengeRewardFraction.IsNil() || !p.ChallengeRewardFraction.IsPositive() {
		return fmt.Errorf("challenge_reward_fraction must be positive: %s", p.ChallengeRewardFraction)
	}
	if p.ChallengeRewardFraction.GT(math.LegacyOneDec()) {
		return fmt.Errorf("challenge_reward_fraction must be <= 1: %s", p.ChallengeRewardFraction)
	}
	if p.ChallengeWindowBlocks <= 0 {
		return fmt.Errorf("challenge_window_blocks must be positive: %d", p.ChallengeWindowBlocks)
	}
	if p.ChallengeDeposit.IsNil() || !p.ChallengeDeposit.IsPositive() {
		return fmt.Errorf("challenge_deposit must be positive: %s", p.ChallengeDeposit)
	}
	if p.MaxChallengeReasonLength == 0 {
		return fmt.Errorf("max_challenge_reason_length must be positive")
	}
	if p.DownvoteCost.IsNil() || !p.DownvoteCost.IsPositive() {
		return fmt.Errorf("downvote_cost must be positive: %s", p.DownvoteCost)
	}
	if p.FlagReviewThreshold == 0 {
		return fmt.Errorf("flag_review_threshold must be positive")
	}
	// Daily limits gate their action with current >= max, so zero would
	// silently disable upvotes, downvotes, pin/unpin or make-permanent.
	if p.MaxUpvotesPerDay == 0 {
		return fmt.Errorf("max_upvotes_per_day must be positive")
	}
	if p.MaxDownvotesPerDay == 0 {
		return fmt.Errorf("max_downvotes_per_day must be positive")
	}
	if p.MaxPinsPerDay == 0 {
		return fmt.Errorf("max_pins_per_day must be positive")
	}
	if p.MaxMakePermanentPerDay == 0 {
		return fmt.Errorf("max_make_permanent_per_day must be positive")
	}
	if p.MaxFlagsPerDay == 0 {
		return fmt.Errorf("max_flags_per_day must be positive")
	}
	if p.MaxFlaggersPerTarget == 0 {
		return fmt.Errorf("max_flaggers_per_target must be positive")
	}
	if p.FlagExpirationBlocks <= 0 {
		return fmt.Errorf("flag_expiration_blocks must be positive: %d", p.FlagExpirationBlocks)
	}
	if p.MaxFlagReasonLength == 0 {
		return fmt.Errorf("max_flag_reason_length must be positive")
	}
	if p.SentinelCommitAmount.IsNil() || !p.SentinelCommitAmount.IsPositive() {
		return fmt.Errorf("sentinel_commit_amount must be positive: %s", p.SentinelCommitAmount)
	}
	if p.HideExpiryBlocks <= 0 {
		return fmt.Errorf("hide_expiry_blocks must be positive: %d", p.HideExpiryBlocks)
	}
	if p.AppealCooldownBlocks <= 0 {
		return fmt.Errorf("appeal_cooldown_blocks must be positive: %d", p.AppealCooldownBlocks)
	}
	if p.SentinelUnhideWindowBlocks <= 0 {
		return fmt.Errorf("sentinel_unhide_window_blocks must be positive: %d", p.SentinelUnhideWindowBlocks)
	}
	if p.SentinelUnhideWindowBlocks >= p.HideExpiryBlocks {
		return fmt.Errorf("sentinel_unhide_window_blocks (%d) must be less than hide_expiry_blocks (%d)",
			p.SentinelUnhideWindowBlocks, p.HideExpiryBlocks)
	}
	if p.MaxHidesPerSentinelPerDay == 0 {
		return fmt.Errorf("max_hides_per_sentinel_per_day must be positive")
	}
	if p.EndorsementCreationFee.IsNil() || !p.EndorsementCreationFee.IsPositive() {
		return fmt.Errorf("endorsement_creation_fee must be positive: %s", p.EndorsementCreationFee)
	}
	if p.EndorsementDreamStake.IsNil() || !p.EndorsementDreamStake.IsPositive() {
		return fmt.Errorf("endorsement_dream_stake must be positive: %s", p.EndorsementDreamStake)
	}
	if p.EndorsementStakeDuration <= 0 {
		return fmt.Errorf("endorsement_stake_duration must be positive: %d", p.EndorsementStakeDuration)
	}
	if p.EndorsementExpiryBlocks <= 0 {
		return fmt.Errorf("endorsement_expiry_blocks must be positive: %d", p.EndorsementExpiryBlocks)
	}
	if p.EndorsementFeeEndorserShare.IsNil() || !p.EndorsementFeeEndorserShare.IsPositive() {
		return fmt.Errorf("endorsement_fee_endorser_share must be positive: %s", p.EndorsementFeeEndorserShare)
	}
	if p.EndorsementFeeEndorserShare.GT(math.LegacyOneDec()) {
		return fmt.Errorf("endorsement_fee_endorser_share must be <= 1: %s", p.EndorsementFeeEndorserShare)
	}
	if p.EndorsementDeletionBurnFraction.IsNil() || p.EndorsementDeletionBurnFraction.IsNegative() {
		return fmt.Errorf("endorsement_deletion_burn_fraction must be non-negative: %s", p.EndorsementDeletionBurnFraction)
	}
	if p.EndorsementDeletionBurnFraction.GT(math.LegacyOneDec()) {
		return fmt.Errorf("endorsement_deletion_burn_fraction must be <= 1: %s", p.EndorsementDeletionBurnFraction)
	}
	if p.ConvictionRenewalThreshold.IsNil() || p.ConvictionRenewalThreshold.IsNegative() {
		return fmt.Errorf("conviction_renewal_threshold must be non-negative: %s", p.ConvictionRenewalThreshold)
	}
	if p.ConvictionRenewalPeriod < 0 {
		return fmt.Errorf("conviction_renewal_period must be non-negative: %d", p.ConvictionRenewalPeriod)
	}
	if p.NonMemberCollabDreamStake.IsNil() || !p.NonMemberCollabDreamStake.IsPositive() {
		return fmt.Errorf("non_member_collab_dream_stake must be positive: %s", p.NonMemberCollabDreamStake)
	}
	if p.NonMemberCollabBurnFraction.IsNil() || p.NonMemberCollabBurnFraction.IsNegative() {
		return fmt.Errorf("non_member_collab_burn_fraction must be non-negative: %s", p.NonMemberCollabBurnFraction)
	}
	if p.NonMemberCollabBurnFraction.GT(math.LegacyOneDec()) {
		return fmt.Errorf("non_member_collab_burn_fraction must be <= 1: %s", p.NonMemberCollabBurnFraction)
	}
	if p.MaxNonMemberCollaboratorsPerCollection > p.MaxCollaboratorsPerCollection {
		return fmt.Errorf("max_non_member_collaborators_per_collection (%d) must be <= max_collaborators_per_collection (%d)",
			p.MaxNonMemberCollaboratorsPerCollection, p.MaxCollaboratorsPerCollection)
	}
	if p.EndorserRepPenalty.IsNil() || p.EndorserRepPenalty.IsNegative() {
		return fmt.Errorf("endorser_rep_penalty must be non-negative: %s", p.EndorserRepPenalty)
	}
	if p.CollabInviterRepPenalty.IsNil() || p.CollabInviterRepPenalty.IsNegative() {
		return fmt.Errorf("collab_inviter_rep_penalty must be non-negative: %s", p.CollabInviterRepPenalty)
	}
	if p.AuthorRepPenalty.IsNil() || p.AuthorRepPenalty.IsNegative() {
		return fmt.Errorf("author_rep_penalty must be non-negative: %s", p.AuthorRepPenalty)
	}
	return nil
}

// Validate validates the CollectOperationalParams subset.
func (op CollectOperationalParams) Validate() error {
	if !op.BaseCollectionDeposit.IsNil() && !op.BaseCollectionDeposit.IsPositive() {
		return fmt.Errorf("base_collection_deposit must be positive: %s", op.BaseCollectionDeposit)
	}
	if !op.PerItemDeposit.IsNil() && !op.PerItemDeposit.IsPositive() {
		return fmt.Errorf("per_item_deposit must be positive: %s", op.PerItemDeposit)
	}
	if !op.PerItemSpamTax.IsNil() && op.PerItemSpamTax.IsNegative() {
		return fmt.Errorf("per_item_spam_tax must be non-negative: %s", op.PerItemSpamTax)
	}
	if !op.SponsorFee.IsNil() && !op.SponsorFee.IsPositive() {
		return fmt.Errorf("sponsor_fee must be positive: %s", op.SponsorFee)
	}
	if !op.MinCuratorBond.IsNil() && !op.MinCuratorBond.IsPositive() {
		return fmt.Errorf("min_curator_bond must be positive: %s", op.MinCuratorBond)
	}
	if !op.ChallengeDeposit.IsNil() && !op.ChallengeDeposit.IsPositive() {
		return fmt.Errorf("challenge_deposit must be positive: %s", op.ChallengeDeposit)
	}
	if !op.CuratorSlashFraction.IsNil() && (op.CuratorSlashFraction.IsNegative() || op.CuratorSlashFraction.GT(math.LegacyOneDec())) {
		return fmt.Errorf("curator_slash_fraction must be in [0, 1]: %s", op.CuratorSlashFraction)
	}
	if !op.ChallengeRewardFraction.IsNil() && (op.ChallengeRewardFraction.IsNegative() || op.ChallengeRewardFraction.GT(math.LegacyOneDec())) {
		return fmt.Errorf("challenge_reward_fraction must be in [0, 1]: %s", op.ChallengeRewardFraction)
	}
	if !op.DownvoteCost.IsNil() && !op.DownvoteCost.IsPositive() {
		return fmt.Errorf("downvote_cost must be positive: %s", op.DownvoteCost)
	}
	if !op.SentinelCommitAmount.IsNil() && !op.SentinelCommitAmount.IsPositive() {
		return fmt.Errorf("sentinel_commit_amount must be positive: %s", op.SentinelCommitAmount)
	}
	if !op.EndorsementCreationFee.IsNil() && !op.EndorsementCreationFee.IsPositive() {
		return fmt.Errorf("endorsement_creation_fee must be positive: %s", op.EndorsementCreationFee)
	}
	if !op.EndorsementDreamStake.IsNil() && !op.EndorsementDreamStake.IsPositive() {
		return fmt.Errorf("endorsement_dream_stake must be positive: %s", op.EndorsementDreamStake)
	}
	if !op.EndorsementFeeEndorserShare.IsNil() && (op.EndorsementFeeEndorserShare.IsNegative() || op.EndorsementFeeEndorserShare.GT(math.LegacyOneDec())) {
		return fmt.Errorf("endorsement_fee_endorser_share must be in [0, 1]: %s", op.EndorsementFeeEndorserShare)
	}
	if !op.EndorsementDeletionBurnFraction.IsNil() && (op.EndorsementDeletionBurnFraction.IsNegative() || op.EndorsementDeletionBurnFraction.GT(math.LegacyOneDec())) {
		return fmt.Errorf("endorsement_deletion_burn_fraction must be in [0, 1]: %s", op.EndorsementDeletionBurnFraction)
	}
	if !op.NonMemberCollabDreamStake.IsNil() && !op.NonMemberCollabDreamStake.IsPositive() {
		return fmt.Errorf("non_member_collab_dream_stake must be positive: %s", op.NonMemberCollabDreamStake)
	}
	if !op.NonMemberCollabBurnFraction.IsNil() && (op.NonMemberCollabBurnFraction.IsNegative() || op.NonMemberCollabBurnFraction.GT(math.LegacyOneDec())) {
		return fmt.Errorf("non_member_collab_burn_fraction must be in [0, 1]: %s", op.NonMemberCollabBurnFraction)
	}
	if !op.ConvictionRenewalThreshold.IsNil() && op.ConvictionRenewalThreshold.IsNegative() {
		return fmt.Errorf("conviction_renewal_threshold must be non-negative: %s", op.ConvictionRenewalThreshold)
	}
	if op.MinCuratorTrustLevel != "" {
		if _, ok := reptypes.TrustLevel_value[op.MinCuratorTrustLevel]; !ok {
			return fmt.Errorf("invalid min_curator_trust_level: %s", op.MinCuratorTrustLevel)
		}
	}
	if !op.EndorserRepPenalty.IsNil() && op.EndorserRepPenalty.IsNegative() {
		return fmt.Errorf("endorser_rep_penalty must be non-negative: %s", op.EndorserRepPenalty)
	}
	if !op.CollabInviterRepPenalty.IsNil() && op.CollabInviterRepPenalty.IsNegative() {
		return fmt.Errorf("collab_inviter_rep_penalty must be non-negative: %s", op.CollabInviterRepPenalty)
	}
	if !op.AuthorRepPenalty.IsNil() && op.AuthorRepPenalty.IsNegative() {
		return fmt.Errorf("author_rep_penalty must be non-negative: %s", op.AuthorRepPenalty)
	}
	return nil
}

// ApplyOperationalParams merges operational fields from op onto the receiver,
// preserving non-operational fields (max lengths, limits, etc.).
func (p Params) ApplyOperationalParams(op CollectOperationalParams) Params {
	if !op.BaseCollectionDeposit.IsNil() {
		p.BaseCollectionDeposit = op.BaseCollectionDeposit
	}
	if !op.PerItemDeposit.IsNil() {
		p.PerItemDeposit = op.PerItemDeposit
	}
	if !op.PerItemSpamTax.IsNil() {
		p.PerItemSpamTax = op.PerItemSpamTax
	}
	if !op.SponsorFee.IsNil() {
		p.SponsorFee = op.SponsorFee
	}
	if op.MinSponsorTrustLevel != "" {
		p.MinSponsorTrustLevel = op.MinSponsorTrustLevel
	}
	if op.SponsorshipRequestTtlBlocks > 0 {
		p.SponsorshipRequestTtlBlocks = op.SponsorshipRequestTtlBlocks
	}
	if !op.MinCuratorBond.IsNil() {
		p.MinCuratorBond = op.MinCuratorBond
	}
	if op.MinCuratorTrustLevel != "" {
		p.MinCuratorTrustLevel = op.MinCuratorTrustLevel
	}
	if op.MinCuratorAgeBlocks > 0 {
		p.MinCuratorAgeBlocks = op.MinCuratorAgeBlocks
	}
	if op.MaxTagsPerReview > 0 {
		p.MaxTagsPerReview = op.MaxTagsPerReview
	}
	if op.MaxReviewCommentLength > 0 {
		p.MaxReviewCommentLength = op.MaxReviewCommentLength
	}
	if op.MaxReviewsPerCollection > 0 {
		p.MaxReviewsPerCollection = op.MaxReviewsPerCollection
	}
	if !op.CuratorSlashFraction.IsNil() {
		p.CuratorSlashFraction = op.CuratorSlashFraction
	}
	if op.ChallengeWindowBlocks > 0 {
		p.ChallengeWindowBlocks = op.ChallengeWindowBlocks
	}
	if !op.ChallengeDeposit.IsNil() {
		p.ChallengeDeposit = op.ChallengeDeposit
	}
	if op.MaxChallengeReasonLength > 0 {
		p.MaxChallengeReasonLength = op.MaxChallengeReasonLength
	}
	if !op.ChallengeRewardFraction.IsNil() {
		p.ChallengeRewardFraction = op.ChallengeRewardFraction
	}
	if !op.DownvoteCost.IsNil() {
		p.DownvoteCost = op.DownvoteCost
	}
	if op.MaxUpvotesPerDay > 0 {
		p.MaxUpvotesPerDay = op.MaxUpvotesPerDay
	}
	if op.MaxDownvotesPerDay > 0 {
		p.MaxDownvotesPerDay = op.MaxDownvotesPerDay
	}
	if op.FlagReviewThreshold > 0 {
		p.FlagReviewThreshold = op.FlagReviewThreshold
	}
	if op.MaxFlagsPerDay > 0 {
		p.MaxFlagsPerDay = op.MaxFlagsPerDay
	}
	if op.MaxFlaggersPerTarget > 0 {
		p.MaxFlaggersPerTarget = op.MaxFlaggersPerTarget
	}
	if op.FlagExpirationBlocks > 0 {
		p.FlagExpirationBlocks = op.FlagExpirationBlocks
	}
	if op.MaxFlagReasonLength > 0 {
		p.MaxFlagReasonLength = op.MaxFlagReasonLength
	}
	if !op.SentinelCommitAmount.IsNil() {
		p.SentinelCommitAmount = op.SentinelCommitAmount
	}
	if op.HideExpiryBlocks > 0 {
		p.HideExpiryBlocks = op.HideExpiryBlocks
	}
	if op.AppealCooldownBlocks > 0 {
		p.AppealCooldownBlocks = op.AppealCooldownBlocks
	}
	if op.SentinelUnhideWindowBlocks > 0 {
		p.SentinelUnhideWindowBlocks = op.SentinelUnhideWindowBlocks
	}
	if op.MaxHidesPerSentinelPerDay > 0 {
		p.MaxHidesPerSentinelPerDay = op.MaxHidesPerSentinelPerDay
	}
	if !op.EndorsementCreationFee.IsNil() {
		p.EndorsementCreationFee = op.EndorsementCreationFee
	}
	if !op.EndorsementDreamStake.IsNil() {
		p.EndorsementDreamStake = op.EndorsementDreamStake
	}
	if op.EndorsementStakeDuration > 0 {
		p.EndorsementStakeDuration = op.EndorsementStakeDuration
	}
	if op.EndorsementExpiryBlocks > 0 {
		p.EndorsementExpiryBlocks = op.EndorsementExpiryBlocks
	}
	if !op.EndorsementFeeEndorserShare.IsNil() {
		p.EndorsementFeeEndorserShare = op.EndorsementFeeEndorserShare
	}
	if !op.EndorsementDeletionBurnFraction.IsNil() {
		p.EndorsementDeletionBurnFraction = op.EndorsementDeletionBurnFraction
	}
	if !op.ConvictionRenewalThreshold.IsNil() {
		p.ConvictionRenewalThreshold = op.ConvictionRenewalThreshold
	}
	if op.ConvictionRenewalPeriod > 0 {
		p.ConvictionRenewalPeriod = op.ConvictionRenewalPeriod
	}
	// Pinning params
	if op.PinMinTrustLevel > 0 {
		p.PinMinTrustLevel = op.PinMinTrustLevel
	}
	if op.MaxPinsPerDay > 0 {
		p.MaxPinsPerDay = op.MaxPinsPerDay
	}
	if op.MakePermanentMinTrustLevel > 0 {
		p.MakePermanentMinTrustLevel = op.MakePermanentMinTrustLevel
	}
	if op.MaxMakePermanentPerDay > 0 {
		p.MaxMakePermanentPerDay = op.MaxMakePermanentPerDay
	}
	// Curator bonded-role demotion config.
	if op.CuratorDemotionCooldown > 0 {
		p.CuratorDemotionCooldown = op.CuratorDemotionCooldown
	}
	if !op.CuratorDemotionThreshold.IsNil() {
		p.CuratorDemotionThreshold = op.CuratorDemotionThreshold
	}
	if op.CuratorOverturnDemotionStreak > 0 {
		p.CuratorOverturnDemotionStreak = op.CuratorOverturnDemotionStreak
	}
	// Zero is a meaningful value for curator_unbond_cooldown (immediate
	// withdrawal), so we always copy the field — the operational-params flow
	// is the source of truth for it, including the ability to flip it back
	// to zero.
	p.CuratorUnbondCooldown = op.CuratorUnbondCooldown
	// Non-member collaboration. Stake amount and burn fraction copy on
	// presence; max sub-cap is governance-only and not in op.
	if !op.NonMemberCollabDreamStake.IsNil() {
		p.NonMemberCollabDreamStake = op.NonMemberCollabDreamStake
	}
	if !op.NonMemberCollabBurnFraction.IsNil() {
		p.NonMemberCollabBurnFraction = op.NonMemberCollabBurnFraction
	}
	// Slash rep-penalty parameters.
	if !op.EndorserRepPenalty.IsNil() {
		p.EndorserRepPenalty = op.EndorserRepPenalty
	}
	if !op.CollabInviterRepPenalty.IsNil() {
		p.CollabInviterRepPenalty = op.CollabInviterRepPenalty
	}
	if !op.AuthorRepPenalty.IsNil() {
		p.AuthorRepPenalty = op.AuthorRepPenalty
	}
	return p
}

// Compiled hard bounds for the operational path (MsgUpdateOperationalParams).
// The Operations Committee can tune these knobs but cannot push the
// moderation and endorsement clocks or the accountability amounts outside
// these ranges; only governance (MsgUpdateParams, or genesis — e2e configs
// use short test windows) may. A too-short clock lets content be deleted
// before its owner can respond; a near-zero commit or deposit makes hides and
// challenges free.
const (
	OpMinClockBlocks int64 = 14400   // ~1 day
	OpMaxClockBlocks int64 = 1296000 // ~90 days
	// OpMaxAppealCooldownBlocks keeps the appeal window open well before a
	// hide can expire.
	OpMaxAppealCooldownBlocks int64 = 14400 // ~1 day
)

var (
	OpMinSentinelCommitAmount = math.NewInt(1_000_000)         // 1 DREAM
	OpMaxSentinelCommitAmount = math.NewInt(10_000_000_000)    // 10,000 DREAM
	OpMinChallengeDeposit     = math.NewInt(1_000_000)         // 1 DREAM
	OpMaxChallengeDeposit     = math.NewInt(10_000_000_000)    // 10,000 DREAM
	OpMaxEndorsementFee       = math.NewInt(1_000_000_000_000) // 1,000,000 SPARK
)

// ValidateOperationalBounds checks merged params against the compiled hard
// bounds that apply to Operations Committee updates.
func (p Params) ValidateOperationalBounds() error {
	clocks := []struct {
		name string
		v    int64
	}{
		{"hide_expiry_blocks", p.HideExpiryBlocks},
		{"endorsement_expiry_blocks", p.EndorsementExpiryBlocks},
		{"endorsement_stake_duration", p.EndorsementStakeDuration},
		{"flag_expiration_blocks", p.FlagExpirationBlocks},
		{"challenge_window_blocks", p.ChallengeWindowBlocks},
	}
	for _, c := range clocks {
		if c.v < OpMinClockBlocks || c.v > OpMaxClockBlocks {
			return fmt.Errorf("%s must be within [%d, %d] blocks for an operational update: %d",
				c.name, OpMinClockBlocks, OpMaxClockBlocks, c.v)
		}
	}
	if p.AppealCooldownBlocks > OpMaxAppealCooldownBlocks {
		return fmt.Errorf("appeal_cooldown_blocks must be <= %d for an operational update: %d",
			OpMaxAppealCooldownBlocks, p.AppealCooldownBlocks)
	}
	if p.SentinelCommitAmount.LT(OpMinSentinelCommitAmount) || p.SentinelCommitAmount.GT(OpMaxSentinelCommitAmount) {
		return fmt.Errorf("sentinel_commit_amount must be within [%s, %s] for an operational update: %s",
			OpMinSentinelCommitAmount, OpMaxSentinelCommitAmount, p.SentinelCommitAmount)
	}
	if p.ChallengeDeposit.LT(OpMinChallengeDeposit) || p.ChallengeDeposit.GT(OpMaxChallengeDeposit) {
		return fmt.Errorf("challenge_deposit must be within [%s, %s] for an operational update: %s",
			OpMinChallengeDeposit, OpMaxChallengeDeposit, p.ChallengeDeposit)
	}
	if p.EndorsementCreationFee.GT(OpMaxEndorsementFee) {
		return fmt.Errorf("endorsement_creation_fee must be <= %s for an operational update: %s",
			OpMaxEndorsementFee, p.EndorsementCreationFee)
	}
	return nil
}
