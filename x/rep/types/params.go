package types

import (
	"fmt"
	"time"

	"cosmossdk.io/math"

	commontypes "sparkdream/x/common/types"
)

// RoleRewardPoolCeiling bounds every bonded-role SPARK reward pool cap and the
// daily community-pool draw.
//
// 1e18 uspark is a trillion SPARK — four orders of magnitude above any supply
// this chain can reach, so it never binds a real configuration. It exists
// because these caps are committee-editable and feed a multiplication in
// FundRoleRewardPools: math.Int panics past 256 bits, and a panic in BeginBlock
// halts the chain. Without a ceiling, a single mistyped operational-params
// proposal (an extra run of zeros) is a chain-halt bug, not a bad setting.
// DefaultBudgetReviewThreshold is the requested DREAM budget (micro-DREAM) at
// or above which a budget-backed project proposal opens a BUDGET_REVIEW interim
// (COMPLEX) instead of a PROJECT_APPROVAL one (STANDARD): 5,000 DREAM.
var DefaultBudgetReviewThreshold = math.NewInt(5_000_000_000)

// DefaultMaxProposedProjectsPerCreator is how many budget-backed project
// proposals one member (across aliases) may hold in PROPOSED at once.
const DefaultMaxProposedProjectsPerCreator uint32 = 3

// MaxInterimDeadlineEpochs bounds interim_deadline_epochs so the default
// interim deadline (interim_deadline_epochs * epoch_blocks from now) can
// never overflow a block height and never outlives a season by orders of
// magnitude. 3650 epochs is ten years of daily epochs.
const MaxInterimDeadlineEpochs int64 = 3650

// maxBlockHeight is the largest int64, the type of a block height.
const maxBlockHeight = int64(^uint64(0) >> 1)

// validateInterimDeadlineEpochs holds interim_deadline_epochs in
// [1, MaxInterimDeadlineEpochs] and its product with epoch_blocks inside an
// int64 (REP-E-205): zero made every default-deadline interim fail and every
// project review expire on the next block, and a huge value wrapped the
// deadline negative with the same effect.
func validateInterimDeadlineEpochs(epochs, epochBlocks int64) error {
	if epochs < 1 || epochs > MaxInterimDeadlineEpochs {
		return fmt.Errorf("interim_deadline_epochs must be in [1, %d]: %d", MaxInterimDeadlineEpochs, epochs)
	}
	if epochBlocks > 0 && epochs > maxBlockHeight/epochBlocks {
		return fmt.Errorf("interim_deadline_epochs * epoch_blocks (%d * %d) overflows a block height", epochs, epochBlocks)
	}
	return nil
}

func RoleRewardPoolCeiling() math.Int {
	return math.NewInt(1_000_000_000_000_000_000)
}

// DefaultParams returns a default set of parameters.
// PRODUCTION values - use config.yml to override for testing/development.
func DefaultParams() Params {
	return Params{
		// Time - PRODUCTION values
		EpochBlocks:          14400, // ~1 day (14400 blocks * 6s = 86400s = 1 day)
		SeasonDurationEpochs: 150,   // ~5 months (150 days)

		// DREAM economics
		UnstakedDecayRate: math.LegacyNewDecWithPrec(2, 3), // 0.2% per epoch (0.998^365 ≈ 0.482 — ~51.9%/yr compounded; the linear 0.002×365 = 73% overstates the loss)
		// 0.025% per epoch (0.99975^365 ≈ 0.913 — ~8.7%/yr compounded). Halved
		// together with StakingRewardYieldPerEpoch: the gradient that actually
		// drives staking is yield - staked_decay + unstaked_decay, and
		// unstaked_decay supplies 80% of it, so halving the staked pair moves
		// the incentive from 0.25%/epoch to 0.225% — a 10% cut — while halving
		// gross emission. A staked position still nets +0.025%/epoch.
		StakedDecayRate:           math.LegacyNewDecWithPrec(25, 5),
		NewMemberDecayGraceEpochs: 30,                              // ~1 month grace period (no decay)
		TransferTaxRate:           math.LegacyNewDecWithPrec(3, 2), // 3%
		// Transfer limits. The genesis DREAM supply is 25,000, so these are
		// sized to it: a tip is a thank-you, a gift a one-time seed for an
		// invitee, and the recipient-side caps below bound how fast any one
		// account can build a position however many senders cooperate.
		MaxTipAmount:        math.NewInt(10000000),  // 10 DREAM
		MaxTipsSentPerEpoch: math.NewInt(50000000),  // 50 DREAM per sender per epoch
		MaxGiftPerInvitee:   math.NewInt(500000000), // 500 DREAM per invitee, lifetime
		GiftOnlyToInvitees:  true,

		// Seasonal staking reward pool (replaces fixed StakingApy)
		MaxStakingRewardsPerSeason: math.NewInt(25000000000),        // 25,000 DREAM per season (25,000 * 1e6 micro-DREAM)
		StakingRewardYieldPerEpoch: math.LegacyNewDecWithPrec(5, 4), // 0.05% per epoch on the staked base
		StakingPoolMintShare:       math.LegacyNewDecWithPrec(5, 2), // 5% of the previous season's non-staking mints
		StakingPoolCapBase:         math.NewInt(25000000000),        // 25,000 DREAM — the genesis DREAM supply
		StakingPoolCapRate:         math.LegacyNewDecWithPrec(5, 2), // 5% of the base per season elapsed

		// Treasury management
		MaxTreasuryBalance:    math.NewInt(100000000000), // 100,000 DREAM — excess burned
		TreasuryFundsInterims: true,                      // interims paid from treasury first
		TreasuryFundsRetroPgf: true,                      // retro PGF paid from treasury first

		// Initiative rewards
		CompleterShare: math.LegacyNewDecWithPrec(90, 2), // 90%
		TreasuryShare:  math.LegacyNewDecWithPrec(10, 2), // 10%

		// Initiative tiers (MaxBudget in micro-DREAM: 1 DREAM = 1,000,000 micro-DREAM)
		//
		// MaxSpark caps the treasury SPARK one initiative may carry (project
		// spark_reward plus group sponsorships), in base units of the bond
		// denom. It is set in SPARK terms and deliberately does not track
		// MaxBudget: small where the tier's gates are weak, growing faster
		// than the DREAM cap as reputation and review requirements come in,
		// so no single DREAM price in SPARK can be read off it. The top cap
		// fits inside the 10,000 SPARK an Operations Committee may spend per
		// epoch (docs/x-rep-spec.md, "Per-tier cap on treasury SPARK").
		ApprenticeTier: TierConfig{
			MaxBudget:        math.NewInt(100000000), // 100 DREAM
			MinReputation:    math.LegacyZeroDec(),
			ReputationCap:    math.LegacyNewDec(25),
			RewardMultiplier: math.LegacyNewDecWithPrec(50, 2), // 0.5x
			MaxSpark:         math.NewInt(20000000),            // 20 SPARK
		},
		StandardTier: TierConfig{
			MaxBudget:        math.NewInt(500000000), // 500 DREAM
			MinReputation:    math.LegacyNewDec(25),
			ReputationCap:    math.LegacyNewDec(100),
			RewardMultiplier: math.LegacyOneDec(),    // 1.0x
			MaxSpark:         math.NewInt(200000000), // 200 SPARK
		},
		ExpertTier: TierConfig{
			MaxBudget:        math.NewInt(2000000000), // 2000 DREAM
			MinReputation:    math.LegacyNewDec(100),
			ReputationCap:    math.LegacyNewDec(500),
			RewardMultiplier: math.LegacyNewDecWithPrec(150, 2), // 1.5x
			MaxSpark:         math.NewInt(1200000000),           // 1,200 SPARK
		},
		EpicTier: TierConfig{
			MaxBudget:        math.NewInt(10000000000), // 10000 DREAM
			MinReputation:    math.LegacyNewDec(250),
			ReputationCap:    math.LegacyNewDec(1000),
			RewardMultiplier: math.LegacyNewDec(2),    // 2.0x
			MaxSpark:         math.NewInt(8000000000), // 8,000 SPARK
		},

		// Conviction - PRODUCTION values
		// ConvictionPerDream with sqrt scaling on both sides:
		//   required_conviction = ConvictionPerDream × sqrt(budget)
		//   supplied_conviction = sum over stakers of sqrt(stake × time × rep)
		//
		// The stake-to-budget ratio is scale-invariant in the budget but NOT in
		// the staker count. sqrt is applied per staker (aggregated across that
		// staker's tranches, then capped at MaxConvictionSharePerMember), so N
		// stakers clear the gate with ConvictionPerDream² × budget / N in
		// total: 4% of budget at one staker, 1.33% at three, 0.4% at ten.
		// Falling capital per participant is the intended quadratic-funding
		// shape — it rewards breadth over capital — but it means the
		// completion bonus cannot be priced off the budget alone. See
		// MaxCompletionBonusStakeMultiple below.
		ConvictionHalfLifeEpochs: 7,                                // 7 epochs = 7 days half-life
		ExternalConvictionRatio:  math.LegacyNewDecWithPrec(50, 2), // 50%
		ConvictionPerDream:       math.LegacyNewDecWithPrec(20, 2), // 0.2 (sqrt scaling)

		// Review periods - PRODUCTION values
		DefaultReviewPeriodEpochs:    7, // 7 epochs = ~1 week
		DefaultChallengePeriodEpochs: 7, // 7 epochs = ~1 week

		// Invitations - PRODUCTION values (in micro-DREAM: 1 DREAM = 1e6 micro-DREAM)
		MinInvitationStake:             math.NewInt(100000000),          // 100 DREAM
		InvitationAccountabilityEpochs: 150,                             // 150 epochs = ~5 months (1 season)
		InvitationAcceptanceEpochs:     30,                              // 30 epochs = ~1 month to accept, then stake unlocks
		ReferralRewardRate:             math.LegacyNewDecWithPrec(5, 2), // 5%
		InvitationCostMultiplier:       getInvitationCostMultiplier(),   // 1.1x prod, 1.0 in testparams (see params_vals_*.go)

		// Trust levels configuration
		// NOTE: TrustLevelConfig values are hardcoded here because Ignite's YAML parser
		// cannot handle nested proto message structures in config.yml. To switch between
		// production and testing values, comment/uncomment the appropriate section.
		// See x/commons/keeper/genesis_vals.go for the same pattern.
		TrustLevelConfig: getTrustLevelConfig(),

		// Member key migration. Delays are build-tag dependent (days in
		// production, seconds in the test build); the caps and amounts are
		// not. See docs/x-rep-spec.md, "Member key migration".
		MigrationEnabled:          true,
		KeyPathEnabled:            true,
		KeyMigrationDelay:         getMigrationTimings().keyDelay,
		RecoveryMigrationDelay:    getMigrationTimings().recoveryDelay,
		CouncilMigrationDelay:     getMigrationTimings().councilDelay,
		MigrationAcceptWindow:     getMigrationTimings().acceptWindow,
		MigrationCooldown:         getMigrationTimings().cooldown,
		MaxKeyMigrationsPerWindow: 2,
		KeyMigrationWindow:        getMigrationTimings().keyWindow,
		RecoveryChangeDelay:       getMigrationTimings().recoveryChangeDelay,
		RecoveryRevealMinBlocks:   getMigrationTimings().revealMinBlocks,
		RecoveryCommitTtl:         getMigrationTimings().commitTTL,
		RecoveryCommitDeposit:     math.NewInt(1_000_000),  // 1 SPARK, like the x/collect base deposit
		MigrationObjectionBond:    math.NewInt(10_000_000), // 10 SPARK, equal to DefaultAppealBondAmount
		ZkKeyActivationDelay:      getMigrationTimings().zkKeyActivationEpochs,

		// Tag budgets: one awarder may give at most 25% of a pool per epoch.
		TagBudgetAwarderEpochCapBps: DefaultTagBudgetAwarderEpochCapBps,

		// A budget-backed project proposal requesting at least this much
		// DREAM opens a BUDGET_REVIEW (COMPLEX) interim for the Commons
		// Operations Committee instead of a PROJECT_APPROVAL (STANDARD) one.
		BudgetReviewThreshold: DefaultBudgetReviewThreshold,
		// One member may hold at most this many budget-backed proposals in
		// PROPOSED at once (each opens a paid committee review interim).
		MaxProposedProjectsPerCreator: DefaultMaxProposedProjectsPerCreator,

		// Challenges (stake in micro-DREAM: 1 DREAM = 1e6 micro-DREAM)
		MinChallengeStake:    math.NewInt(50000000),            // 50 DREAM
		ChallengerRewardRate: math.LegacyNewDecWithPrec(20, 2), // 20%
		JurySize:             5,
		JurySuperMajority:    math.LegacyNewDecWithPrec(67, 2), // 67%
		MinJurorReputation:   math.LegacyNewDec(50),

		// Interim compensation - PRODUCTION values (in micro-DREAM: 1 DREAM = 1e6 micro-DREAM)
		SimpleComplexityBudget:   math.NewInt(50000000),            // 50 DREAM
		StandardComplexityBudget: math.NewInt(150000000),           // 150 DREAM
		ComplexComplexityBudget:  math.NewInt(400000000),           // 400 DREAM
		ExpertComplexityBudget:   math.NewInt(1000000000),          // 1000 DREAM
		SoloExpertBonusRate:      math.LegacyNewDecWithPrec(50, 2), // 50%
		InterimDeadlineEpochs:    7,                                // 7 epochs = ~1 week

		// Rate limits

		// Slashing
		SevereSlashPenalty: math.LegacyNewDecWithPrec(30, 2), // 30%

		// Extended staking (project/member/tag)
		// ProjectStakingApy removed — projects draw from MaxStakingRewardsPerSeason pool
		ProjectCompletionBonusRate: math.LegacyNewDecWithPrec(5, 2), // 5% completion bonus
		MemberStakeRevenueShare:    math.LegacyNewDecWithPrec(5, 2), // 5% revenue share to member stakers
		TagStakeRevenueShare:       math.LegacyNewDecWithPrec(2, 2), // 2% per tag revenue share
		MinStakeDurationSeconds:    86400,                           // 24 hours minimum
		AllowSelfMemberStake:       false,                           // Cannot stake on yourself

		// Challenge response deadline - PRODUCTION values
		ChallengeResponseDeadlineEpochs: 3, // 3 epochs = ~3 days

		// Recipient-side transfer limits (tips + initiative bounty payouts).
		// Accumulating a founder-sized position (5,000 DREAM) by transfer
		// takes at least five seasons.
		MaxTransferReceivedPerEpoch:  math.NewInt(100000000),  // 100 DREAM
		MaxTransferReceivedPerSeason: math.NewInt(1000000000), // 1,000 DREAM

		// Content conviction staking
		ContentConvictionHalfLifeEpochs: 14,                       // 14 epochs = ~2 weeks (slower than initiative conviction)
		MaxContentStakePerMember:        math.NewInt(10000000000), // 10,000 DREAM per member per content item
		// Aggregate bound across every content item a member stakes on.
		// The per-item cap only sets the granularity of parking DREAM in
		// content stakes, not the total, so this is what actually bounds it.
		// (Content stakes earn no DREAM but are charged StakedDecayRate like
		// any other staked position — see decayStakes.) Default 2x the
		// per-item cap; see params.proto field 135.
		MaxTotalContentStakePerMember: math.NewInt(20000000000), // 20,000 DREAM across all content stakes
		MaxAuthorBondPerContent:       math.NewInt(1000000000),  // 1,000 DREAM max author bond per content item
		AuthorBondSlashOnModeration:   true,                     // Slash author bonds when content is moderated

		// Content challenge reward share (fraction of slashed bond minted to challenger)
		ContentChallengeRewardShare: math.LegacyNewDecWithPrec(50, 2), // 50%

		// Conviction propagation (fraction of linked content conviction propagated to initiative)
		ConvictionPropagationRatio: math.LegacyNewDecWithPrec(10, 2), // 10%

		// Tag anti-gaming
		MaxTagsPerInitiative: 3, // Max 3 tags per initiative (prevents tag stuffing for rep/revenue inflation)

		// Anti-gaming parameters
		ReputationDecayRate: math.LegacyNewDecWithPrec(5, 3), // 0.5% per epoch (~47% retained over a 5-month season)
		// 35%. Two members reach 0.70 and cannot carry work alone, three reach
		// 1.05 and can. The band is narrow and both edges bite: below 1/3 the
		// total-conviction gate needs four stakers, and at 0.375 or above two
		// stakers clear the 75% self-assigned floor, collapsing that safeguard
		// to the same two as ordinary work. Validate enforces both edges —
		// this cap is operationally tunable and the ratio it is coupled to is
		// not, so the pairing has to hold at the msg boundary rather than only
		// in TestSelfAssignedGatesImplyThreeIndependentStakers.
		MaxConvictionSharePerMember: math.LegacyNewDecWithPrec(35, 2),
		// 15% of an invitation's stake burns when its accountability window
		// closes with the invitee neither proven nor zeroed (invitation_stake.go).
		// Governance only.
		InvitationStakeBurnRate: math.LegacyNewDecWithPrec(15, 2),
		// Majority of the stake behind an initiative must vote against it
		// before submitted work is abandoned.
		MaxReputationGainPerEpoch: math.LegacyNewDec(50), // Max 50 reputation per tag per epoch (prevents interim grinding)

		// Anti-whale staking cap (prevents reward pool extraction via disproportionate initiative stakes)
		MaxInitiativeStakePerMember: math.NewInt(50000000000), // 50,000 DREAM per member per initiative/project

		// Anti-dust floor on a single stake, pinned to
		// 1/StakingRewardYieldPerEpoch: the smallest stake whose own per-epoch
		// accrual (amount * yield, truncated to an integer) reaches one
		// micro-DREAM. Below it a record can never earn anything while still
		// counting as a participant everywhere conviction is weighed. Move this
		// with the yield — at 0.0005 the floor is 2,000. State hygiene, not an
		// economic gate: what bounds the return on a small position is
		// MaxCompletionBonusStakeMultiple.
		MinStakeAmount: math.NewInt(2000), // 0.002 DREAM

		// Anti-collusion: per-season cap on total DREAM minted via initiative completion
		MaxInitiativeRewardsPerSeason: math.NewInt(100000000000), // 100,000 DREAM per season
		// Same bound for interim work. Interims are self-assigned and
		// self-completed, so max_active_interims_per_member does not bound the
		// total — a member can complete and re-create indefinitely. Without a
		// season cap this was the only DREAM-creating path limited solely by
		// max_dream_mint_per_epoch.
		MaxInterimRewardsPerSeason: getMaxInterimRewardsPerSeason(),

		// Anti-collusion: projects above this budget require council proposal approval (not single committee member)
		LargeProjectBudgetThreshold: math.NewInt(10000000000), // 10,000 DREAM (Epic tier max)

		// Permissionless creation fees (burned on creation — anti-spam + deflationary)
		ProjectCreationFee:              math.NewInt(5000000),  // 5 DREAM
		InitiativeCreationFeeApprentice: math.NewInt(1000000),  // 1 DREAM
		InitiativeCreationFeeStandard:   math.NewInt(3000000),  // 3 DREAM
		TagCreationFee:                  math.NewInt(10000000), // 10 DREAM

		// Permissionless access control (governance-only)
		PermissionlessMinTrustLevel: 2, // ESTABLISHED
		PermissionlessMaxTier:       1, // STANDARD (0=APPRENTICE, 1=STANDARD)

		// Sentinel SPARK reward pool (Stage A infrastructure; funding + distribution added in later stages)
		MaxSentinelRewardPool:               math.NewInt(100000000000),        // 100,000 SPARK in uspark
		SentinelRewardPoolOverflowBurnRatio: math.LegacyNewDecWithPrec(5, 1),  // 0.5 (50%)
		SentinelRewardEpochBlocks:           getSentinelRewardEpochBlocks(),   // build-tag dependent (14400 production, 20 testparams)
		MinSentinelAccuracy:                 math.LegacyNewDecWithPrec(70, 2), // 0.70
		MinAppealsForAccuracy:               10,
		MinEpochActivityForReward:           1,
		MinAppealRate:                       math.LegacyNewDecWithPrec(5, 2), // 0.05
		SentinelAccuracyWindowEpochs:        DefaultSentinelAccuracyWindowEpochs,
		// Reviewer SPARK pool: same shape as the sentinel pool above, tuned
		// separately because the liability differs by orders of magnitude.
		MaxReviewerRewardPool:               math.NewInt(150000000000),        // 150,000 SPARK — 1.5x the sentinel/curator pools
		ReviewerRewardPoolOverflowBurnRatio: math.LegacyNewDecWithPrec(5, 1),  // 0.5 (50%)
		ReviewerRewardEpochBlocks:           getSentinelRewardEpochBlocks(),   // same build-tag cadence
		MinReviewerAccuracy:                 math.LegacyNewDecWithPrec(70, 2), // 0.70
		ReviewerAccuracyWindowEpochs:        DefaultSentinelAccuracyWindowEpochs,
		// Reviewer bonded-role policy, written through to the BondedRoleConfig for
		// ROLE_TYPE_INITIATIVE_REVIEWER on InitGenesis and on every operational
		// param update.
		//
		// 500 DREAM, deliberately a low barrier to entry. The floor is not what a
		// bad verdict costs: SlashReviewersOnOverturn charges the per-verdict
		// reserve (ReviewerBondReserveRate of the initiative's budget), so exposure
		// already scales with what the review could mint whatever the floor is. The
		// floor's job is to keep the role from being free to enter and to give
		// demotion something to bite on.
		//
		// Capacity is a separate decision the reviewer makes by bonding more.
		// Free bond above their open reserves is what gates which work they can
		// pick up and how much at once: at the default 10% rate the floor covers
		// budgets up to ~5,000 DREAM, while an EPIC initiative (10,000 cap)
		// reserves 1,000. Topping up is another MsgBondRole against the same
		// record -- it raises current_bond and is reservable immediately. Starting
		// small and growing into the role is the intended path.
		MinReviewerBond:           math.NewInt(500_000_000), // 500 DREAM
		ReviewerDemotionThreshold: math.NewInt(250_000_000), // 250 DREAM: half the floor
		MinReviewerTrustLevel:     "TRUST_LEVEL_ESTABLISHED",
		MinReviewerRepTier:        0, // trust level is the whole gate; see BondedRoleConfig notes
		MinReviewerAgeBlocks:      0,
		ReviewerDemotionCooldown:  604800,  // 7 days
		ReviewerUnbondCooldown:    1209600, // 14 days: bond stays slashable while open verdicts age out
		// Idle-bond limits (role_bond_limits.go): off in the test build.
		MaxReviewerBond:                DefaultMaxRoleBond(DefaultMaxReviewerBondDream),
		ReviewerInactivityUnbondEpochs: DefaultRoleInactivityUnbondEpochs(),
		// One capped claim on the community pool per UTC day, divided across
		// every bonded-role pool by headroom. Expressed as a share of the
		// pool's inflation income so it scales with supply and takes less when
		// the pool is thin, instead of taking most of a poor pool and half of a
		// rich one.
		RoleRewardInflationShare: math.LegacyNewDecWithPrec(5, 1), // 0.5
		// What one holder may take from a role pool per rep epoch
		// (economic_limits.go); off in the test build.
		MaxRoleRewardPerHolderPerEpoch: getMaxRoleRewardPerHolderPerEpoch(),
		// One member's share of the season's initiative mint cap.
		MaxMemberInitiativeRewardShare: DefaultMaxMemberInitiativeRewardShare,
		// Content reputation (content_rep.go): what a conviction stake on a
		// content item earns the item's author.
		ContentRepPerDreamPerEpoch:     DefaultContentRepPerDreamPerEpoch,
		MaxContentRepPerAuthorPerEpoch: DefaultMaxContentRepPerAuthorPerEpoch,
		ContentRepMinAuthorBond:        DefaultContentRepMinAuthorBond,
		// The categories a project may carry (project_fields.go).
		ProjectCategories: DefaultProjectCategories(),
		// What a NEW or PROVISIONAL staker adds to external conviction; 1
		// (no discount) in the test build.
		NewMemberExternalConvictionWeight:         getNewMemberExternalConvictionWeight(),
		ProvisionalMemberExternalConvictionWeight: getProvisionalMemberExternalConvictionWeight(),
		// Curator SPARK pool: sized equal to the sentinel pool, same cadence
		// and accuracy bar. Separate params so the two can diverge later
		// without one role's tuning silently moving the other's.
		MaxCuratorRewardPool:               math.NewInt(100000000000),        // 100,000 SPARK in uspark
		CuratorRewardPoolOverflowBurnRatio: math.LegacyNewDecWithPrec(5, 1),  // 0.5 (50%)
		CuratorRewardEpochBlocks:           getSentinelRewardEpochBlocks(),   // same build-tag cadence
		MinCuratorAccuracy:                 math.LegacyNewDecWithPrec(70, 2), // 0.70
		CuratorAccuracyWindowEpochs:        DefaultSentinelAccuracyWindowEpochs,
		// Federation-verifier pay. Pool sized equal to the sentinel and curator
		// pools: an idle role draws nothing under headroom-proportional funding,
		// so an equal cap costs the community pool nothing while the roster is
		// small and avoids inventing a per-role sizing story with no evidence
		// behind it yet. Its own cadence (see getVerifierRewardEpochBlocks) and
		// its own accuracy bar, matching federation's pre-migration 0.8.
		MaxVerifierRewardPool:               math.NewInt(100000000000),       // 100,000 SPARK in uspark
		VerifierRewardPoolOverflowBurnRatio: math.LegacyNewDecWithPrec(5, 1), // 0.5 (50%)
		VerifierRewardEpochBlocks:           getVerifierRewardEpochBlocks(),
		MinVerifierAccuracy:                 getMinVerifierAccuracy(),
		VerifierAccuracyWindowEpochs:        DefaultSentinelAccuracyWindowEpochs,
		MinEpochVerifications:               getMinEpochVerifications(),
		VerifierDreamReward:                 math.NewInt(5000000), // 5 DREAM
		MaxVerifierDreamMintPerEpoch:        getMaxVerifierDreamMintPerEpoch(),
		// Chain-wide review gate, keyed on how much the completion mints.
		// 100 DREAM is the APPRENTICE ceiling, so apprentice work stays exempt
		// and every permissionless STANDARD initiative is gated.
		ReviewRequiredAboveBudget: math.NewInt(100000000), // 100 DREAM
		// A bounty must sit a full epoch before it can be pulled, so
		// advertising one and withdrawing it is not free.
		ReviewBountyReclaimDelay: 14400, // ~1 day
		// Permissionless work pays for the review its own minting consumes,
		// in existing DREAM rather than by diluting everyone.
		PermissionlessMinReviewBountyRate: math.LegacyNewDecWithPrec(1, 1), // 0.1
		// Initiative bounties: no more than the budget in total, and a funder's
		// epoch allowance matches the recipient epoch limit.
		InitiativeBountyMaxBudgetRatio:    math.LegacyOneDec(),
		MaxInitiativeBountyPerFunderEpoch: math.NewInt(100000000), // 100 DREAM
		MinInitiativeBountyContribution:   math.NewInt(1000000),   // 1 DREAM
		MaxInitiativeBountyContributions:  20,
		InitiativeBountyReclaimDelay:      14400, // ~1 day
		MinInitiativeSponsorship:          DefaultMinInitiativeSponsorship,
		SparkConvictionWeight:             math.LegacyNewDec(10),    // 10 DREAM equivalent per 1 SPARK
		MaxSessionSparkReward:             math.NewInt(200_000_000), // 200 SPARK (Standard tier cap)
		MaxSessionStakeAmount:             math.NewInt(500_000_000), // 500 DREAM per tx
		EstablishedMinReviewedInitiatives: getEstablishedMinReviewedInitiatives(),
		PostCompletionAuditBps:            getPostCompletionAuditBps(),
		MaxTreasurySponsorshipSlots:       10,
		// Reviewer indirect-stake conflict gates: off at launch so early
		// networks are not starved of reviewers; governance enables them
		// progressively as the reviewer roster matures.
		BlockReviewerAssigneeMemberStake: false,
		BlockReviewerProjectStake:        false,

		// Per-member active work caps (anti-monopolization)
		MaxActiveInitiativesPerMember: 10,
		MaxActiveInterimsPerMember:    10,

		// Global per-epoch DREAM minting ceiling (anti-inflation safety net).
		// 250,000 DREAM per epoch. The ceiling has to clear the largest
		// legitimate single-block mint: x/season pays out a whole season of
		// retro PGF (retro_reward_budget_max, 75,000 DREAM) in the transition
		// block through this same check, and a season's initiative rewards
		// (max_initiative_rewards_per_season, 100,000 DREAM) can land in the
		// same epoch. 250,000 clears both with headroom and still binds at ~10x
		// the genesis DREAM supply. This is deliberately NOT the 10,000 DREAM
		// the old comment claimed the value was — that ceiling would fail every
		// retro PGF distribution. See "Micro-DREAM scaling" in docs/x-rep-spec.md.
		MaxDreamMintPerEpoch: math.NewInt(250000000000),

		// Proposal-time hard caps. ~100× the routing threshold (10K DREAM) and
		// 100K SPARK — never bites a legitimate proposal but rejects nonsense
		// values that would pollute state.
		MaxProjectRequestedBudget: math.NewInt(1000000000000), // 1,000,000 DREAM (micro-DREAM)
		MaxProjectRequestedSpark:  math.NewInt(100000000000),  // 100,000 SPARK (uspark)

		// PROPOSED projects expire ~2 weeks after creation at 6s blocks
		// (200,000 blocks ≈ 13.9 days). Tunable; tests can shorten via the
		// operational params if a faster e2e cycle is needed.
		ProposedProjectExpiryBlocks: 200000,

		// Self-assignment safeguards (self-assigned initiatives)
		SelfAssignedBondRate: math.LegacyNewDecWithPrec(10, 2), // 10% of budget
		// 75% external. This is a distinct-staker floor as much as a magnitude
		// one: max_conviction_share_per_member caps any single member at 35% of
		// required conviction, so the ratio divided by that cap is the minimum
		// number of independent stakers who must show up —
		// ceil(0.75/0.35) = 3, against ceil(0.50/0.35) = 2 for ordinary
		// externally-assigned work. Self-assignment stays strictly harder to
		// complete, which is the point, but 100% put the floor at 4 and made
		// the gate unreachable on a small chain rather than merely demanding.
		//
		// This ratio is not the only gate. CanCompleteInitiative also requires
		// current >= required, and that total gate counts affiliated stake as
		// well — the assignee, the project creator and everyone one invitation
		// hop from them contribute to current_conviction but not to
		// external_conviction, and nothing stops them staking (the self-stake
		// guard in CreateStake covers member targets only).
		//
		// So this ratio sets the floor on *external* stakers, ceil(0.75/cap),
		// while the total gate demands those same stakers reach 1.00 whenever
		// no affiliate stakes alongside them. Three unaided external stakers at
		// a 0.33 cap cleared the 0.75 floor and then stalled at 0.99 of
		// required — dropping this ratio from 1.00 relaxed only the gate that
		// was not binding for them. Raising the cap 0.33 -> 0.35 is what made
		// three unaided stakers sufficient.
		//
		// Both floors are pinned by
		// TestSelfAssignedGatesImplyThreeIndependentStakers and enforced by
		// Params.Validate. Changing either param moves a floor the other one
		// owns.
		SelfAssignedExternalConvictionRatio: math.LegacyNewDecWithPrec(75, 2),
		SelfAssignedChallengeMultiplier:     2,
		// Permissionless self-assignment mints DREAM nobody approved rather
		// than moving DREAM governance already allocated, so it carries a
		// heavier bond. At the STANDARD tier ceiling (500 DREAM) this is 125
		// DREAM locked to self-assign — returned on completion, burned if a
		// challenge is upheld.
		PermissionlessSelfAssignedBondRate: math.LegacyNewDecWithPrec(25, 2), // 25% of the mint

		// Reputation charged per tag for accepting a summons and abandoning it.
		// At MinJurorReputation 50, four abandoned seats cost an otherwise
		// qualified juror their eligibility in that tag.
		AbandonedJurySeatPenalty: math.LegacyNewDec(10),
		// A quarter of the disputed budget pays the jury, split across the
		// seats. Settling a dispute should cost a fraction of what is in
		// dispute, not several times it.
		JurorRewardRate: math.LegacyNewDecWithPrec(25, 2), // 25%
		// Params-only, like the self-assign bond rates: this governs how long a
		// conscripted juror has to answer before losing the seat, so governance
		// moves it and the Operations Committee does not.
		JuryAcceptanceWindowRatio:     math.LegacyNewDecWithPrec(25, 2), // 25% of the review period
		MinJurorReward:                math.NewInt(5_000_000),           // 5 DREAM
		MinJurorSelectionWeight:       math.LegacyNewDecWithPrec(1, 1),  // 0.1
		MinJurySeatingsForWeighting:   3,
		InitiativeCompletionBonusRate: math.LegacyNewDecWithPrec(1, 1), // 10% of budget
		// The bonus is also capped at a multiple of the external DREAM actually
		// staked. Priced off the budget alone it pays 2.5*N times each staker's
		// stake, because the capital that clears the conviction gate falls as
		// 1/N in the staker count while the budget share does not.
		//
		// Raised to 3 as the seasonal yield was halved: emission moves from the
		// flat rate every stake earns regardless of outcome to the one payout
		// conditioned on work actually shipping, so backing something that
		// completes beats parking by a visible margin.
		MaxCompletionBonusStakeMultiple: math.LegacyNewDec(3),
		MaxJuryRedraws:                  1,
		ReviewerBondReserveRate:         math.LegacyNewDecWithPrec(1, 1), // 10% of budget per verdict
		ReviewFeeRate:                   math.LegacyNewDecWithPrec(5, 2), // 5% of budget to reviewers
		MaxReviewRounds:                 3,
	}
}

// independentStakerFloor returns the smallest number of members who, each
// contributing the full per-member conviction cap, together reach
// ratio × required_conviction — i.e. the minimum number of distinct stakers a
// conviction gate at `ratio` can be satisfied by.
//
// Computed by repeated multiplication rather than dividing ratio by the cap:
// LegacyDec division rounds at 18 decimals, which is enough to push an exact
// boundary like 1 / (1/3) over to 4 and misreport the floor.
func independentStakerFloor(shareCap, ratio math.LegacyDec) int64 {
	// A validated cap is at least 1/3 and a validated ratio at most 1, so the
	// answer is always found well inside this bound.
	for n := int64(1); n <= 16; n++ {
		if shareCap.MulInt64(n).GTE(ratio) {
			return n
		}
	}
	return 0
}

// Validate validates the set of params.
func (p Params) Validate() error {
	// Time validation
	if p.EpochBlocks <= 0 {
		return fmt.Errorf("epoch blocks must be positive: %d", p.EpochBlocks)
	}
	if p.SeasonDurationEpochs <= 0 {
		return fmt.Errorf("season duration epochs must be positive: %d", p.SeasonDurationEpochs)
	}
	if p.InvitationAcceptanceEpochs < 0 {
		return fmt.Errorf("invitation acceptance epochs cannot be negative: %d", p.InvitationAcceptanceEpochs)
	}
	if err := p.validateMigrationParams(); err != nil {
		return err
	}

	// DREAM economics validation
	if p.UnstakedDecayRate.IsNegative() {
		return fmt.Errorf("unstaked decay rate cannot be negative: %s", p.UnstakedDecayRate)
	}
	if p.UnstakedDecayRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("unstaked decay rate cannot be greater than 1: %s", p.UnstakedDecayRate)
	}
	if p.StakedDecayRate.IsNegative() {
		return fmt.Errorf("staked decay rate cannot be negative: %s", p.StakedDecayRate)
	}
	if p.StakedDecayRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("staked decay rate cannot be greater than 1: %s", p.StakedDecayRate)
	}
	if p.NewMemberDecayGraceEpochs < 0 {
		return fmt.Errorf("new member decay grace epochs cannot be negative: %d", p.NewMemberDecayGraceEpochs)
	}
	if p.MaxStakingRewardsPerSeason.IsNegative() {
		return fmt.Errorf("max staking rewards per season cannot be negative: %s", p.MaxStakingRewardsPerSeason)
	}
	// A zero yield stops staking rewards entirely, which is a legitimate
	// setting; anything above 1 would pay more than the staked base per epoch.
	if p.StakingRewardYieldPerEpoch.IsNil() || p.StakingRewardYieldPerEpoch.IsNegative() ||
		p.StakingRewardYieldPerEpoch.GT(math.LegacyOneDec()) {
		return fmt.Errorf("staking reward yield per epoch must be in [0,1]: %s", p.StakingRewardYieldPerEpoch)
	}
	if p.StakingPoolMintShare.IsNil() || p.StakingPoolMintShare.IsNegative() ||
		p.StakingPoolMintShare.GT(math.LegacyOneDec()) {
		return fmt.Errorf("staking pool mint share must be in [0,1]: %s", p.StakingPoolMintShare)
	}
	if p.StakingPoolCapBase.IsNil() || p.StakingPoolCapBase.IsNegative() {
		return fmt.Errorf("staking pool cap base cannot be negative: %s", p.StakingPoolCapBase)
	}
	if p.StakingPoolCapRate.IsNil() || p.StakingPoolCapRate.IsNegative() {
		return fmt.Errorf("staking pool cap rate cannot be negative: %s", p.StakingPoolCapRate)
	}
	if p.MaxTreasuryBalance.IsNegative() {
		return fmt.Errorf("max treasury balance cannot be negative: %s", p.MaxTreasuryBalance)
	}

	// Shares must sum to 1
	totalShare := p.CompleterShare.Add(p.TreasuryShare)
	if !totalShare.Equal(math.LegacyOneDec()) {
		return fmt.Errorf("completer and treasury shares must sum to 1: %s", totalShare)
	}

	// Tier validation
	if p.ApprenticeTier.MaxBudget.IsNegative() || p.StandardTier.MaxBudget.IsNegative() ||
		p.ExpertTier.MaxBudget.IsNegative() || p.EpicTier.MaxBudget.IsNegative() {
		return fmt.Errorf("tier max budgets must be non-negative")
	}
	for _, tier := range []TierConfig{p.ApprenticeTier, p.StandardTier, p.ExpertTier, p.EpicTier} {
		// Unset (a record from before the field existed) reads as zero: the
		// tier carries no treasury SPARK.
		if !tier.MaxSpark.IsNil() && tier.MaxSpark.IsNegative() {
			return fmt.Errorf("tier max spark must be non-negative: %s", tier.MaxSpark)
		}
	}

	// Jury size must be odd for tiebreaking
	if p.JurySize%2 == 0 {
		return fmt.Errorf("jury size must be odd: %d", p.JurySize)
	}
	// ...and must leave the redraw sweep somewhere to go. `vacatable` is
	// len(jurors) - MinSeatedJurors, so at jury_size == MinSeatedJurors it is
	// always zero and the sweep silently vacates nothing, replaces nothing and
	// returns — the acceptance window, redraws and replacement selection all
	// become dead code. Below the floor a jury can never reach quorum at all
	// (TallyJuryVotes floors it), so every challenge would escalate. Oddness
	// alone let both through: 1 and 3 are both odd.
	if p.JurySize <= MinSeatedJurors {
		return fmt.Errorf("jury size must exceed the seated-jury floor %d, got %d",
			MinSeatedJurors, p.JurySize)
	}
	if p.ReviewerBondReserveRate.IsNil() || !p.ReviewerBondReserveRate.IsPositive() ||
		p.ReviewerBondReserveRate.GT(math.LegacyOneDec()) {
		// Zero would let a reviewer approve a mint with nothing at risk, which
		// is the entire accountability of the role.
		return fmt.Errorf("reviewer bond reserve rate must be in (0,1]: %s", p.ReviewerBondReserveRate)
	}
	if err := p.ReviewerBondPolicy().Validate(); err != nil {
		return err
	}
	if err := ValidateRoleBondLimits("reviewer", p.MaxReviewerBond, p.MinReviewerBond,
		p.ReviewerInactivityUnbondEpochs); err != nil {
		return err
	}
	if p.ReviewFeeRate.IsNil() || p.ReviewFeeRate.IsNegative() ||
		p.ReviewFeeRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("review fee rate must be in [0,1]: %s", p.ReviewFeeRate)
	}
	if p.MaxReviewerRewardPool.IsNil() || p.MaxReviewerRewardPool.IsNegative() {
		return fmt.Errorf("max reviewer reward pool must be non-negative: %s", p.MaxReviewerRewardPool)
	}
	if p.MaxReviewerRewardPool.GT(RoleRewardPoolCeiling()) {
		return fmt.Errorf("max reviewer reward pool exceeds ceiling %s: %s", RoleRewardPoolCeiling(), p.MaxReviewerRewardPool)
	}
	if p.ReviewerRewardPoolOverflowBurnRatio.IsNil() || p.ReviewerRewardPoolOverflowBurnRatio.IsNegative() ||
		p.ReviewerRewardPoolOverflowBurnRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("reviewer reward pool overflow burn ratio must be in [0,1]: %s", p.ReviewerRewardPoolOverflowBurnRatio)
	}
	if p.ReviewerRewardEpochBlocks == 0 {
		// Zero would divide by zero when deriving the epoch number.
		return fmt.Errorf("reviewer reward epoch blocks must be positive")
	}
	// Zero is meaningful here: it disables automatic funding entirely and
	// returns the pools to manual top-ups. The upper bound is 1 — a share
	// above the community pool's whole inflation income would mean x/rep
	// intends to leave the councils nothing, which should not be expressible.
	if p.RoleRewardInflationShare.IsNil() || p.RoleRewardInflationShare.IsNegative() ||
		p.RoleRewardInflationShare.GT(math.LegacyOneDec()) {
		return fmt.Errorf("role reward inflation share must be in [0,1]: %s", p.RoleRewardInflationShare)
	}
	if err := ValidateEconomicLimits(p.MaxRoleRewardPerHolderPerEpoch, p.MaxMemberInitiativeRewardShare,
		p.NewMemberExternalConvictionWeight, p.ProvisionalMemberExternalConvictionWeight); err != nil {
		return err
	}
	if err := ValidateContentRepParams(p.ContentRepPerDreamPerEpoch, p.MaxContentRepPerAuthorPerEpoch,
		p.ContentRepMinAuthorBond); err != nil {
		return err
	}
	if err := ValidateProjectCategories(p.ProjectCategories); err != nil {
		return err
	}
	if p.MaxCuratorRewardPool.IsNil() || p.MaxCuratorRewardPool.IsNegative() {
		return fmt.Errorf("max curator reward pool must be non-negative: %s", p.MaxCuratorRewardPool)
	}
	if p.MaxCuratorRewardPool.GT(RoleRewardPoolCeiling()) {
		return fmt.Errorf("max curator reward pool exceeds ceiling %s: %s", RoleRewardPoolCeiling(), p.MaxCuratorRewardPool)
	}
	if p.CuratorRewardPoolOverflowBurnRatio.IsNil() || p.CuratorRewardPoolOverflowBurnRatio.IsNegative() ||
		p.CuratorRewardPoolOverflowBurnRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("curator reward pool overflow burn ratio must be in [0,1]: %s", p.CuratorRewardPoolOverflowBurnRatio)
	}
	if p.CuratorRewardEpochBlocks == 0 {
		// Zero would divide by zero when deriving the epoch number.
		return fmt.Errorf("curator reward epoch blocks must be positive")
	}
	if p.MinCuratorAccuracy.IsNil() || p.MinCuratorAccuracy.IsNegative() ||
		p.MinCuratorAccuracy.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min curator accuracy must be in [0,1]: %s", p.MinCuratorAccuracy)
	}
	if p.CuratorAccuracyWindowEpochs == 0 {
		return fmt.Errorf("curator accuracy window epochs must be positive")
	}
	if p.MaxVerifierRewardPool.IsNil() || p.MaxVerifierRewardPool.IsNegative() {
		return fmt.Errorf("max verifier reward pool must be non-negative: %s", p.MaxVerifierRewardPool)
	}
	if p.MaxVerifierRewardPool.GT(RoleRewardPoolCeiling()) {
		return fmt.Errorf("max verifier reward pool exceeds ceiling %s: %s", RoleRewardPoolCeiling(), p.MaxVerifierRewardPool)
	}
	if p.VerifierRewardPoolOverflowBurnRatio.IsNil() || p.VerifierRewardPoolOverflowBurnRatio.IsNegative() ||
		p.VerifierRewardPoolOverflowBurnRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("verifier reward pool overflow burn ratio must be in [0,1]: %s", p.VerifierRewardPoolOverflowBurnRatio)
	}
	if p.VerifierRewardEpochBlocks == 0 {
		// Zero would divide by zero when deriving the epoch number.
		return fmt.Errorf("verifier reward epoch blocks must be positive")
	}
	if p.MinVerifierAccuracy.IsNil() || p.MinVerifierAccuracy.IsNegative() ||
		p.MinVerifierAccuracy.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min verifier accuracy must be in [0,1]: %s", p.MinVerifierAccuracy)
	}
	if p.VerifierAccuracyWindowEpochs == 0 {
		return fmt.Errorf("verifier accuracy window epochs must be positive")
	}
	if p.VerifierDreamReward.IsNil() || p.VerifierDreamReward.IsNegative() {
		return fmt.Errorf("verifier dream reward must be non-negative: %s", p.VerifierDreamReward)
	}
	if p.MaxVerifierDreamMintPerEpoch.IsNil() || p.MaxVerifierDreamMintPerEpoch.IsNegative() {
		return fmt.Errorf("max verifier dream mint per epoch must be non-negative: %s", p.MaxVerifierDreamMintPerEpoch)
	}
	// Zero is meaningful: it disables the chain-wide gate and leaves review to
	// per-project policy.
	if p.ReviewRequiredAboveBudget.IsNil() || p.ReviewRequiredAboveBudget.IsNegative() {
		return fmt.Errorf("review required above budget must be non-negative: %s", p.ReviewRequiredAboveBudget)
	}
	if p.PermissionlessMinReviewBountyRate.IsNil() || p.PermissionlessMinReviewBountyRate.IsNegative() ||
		p.PermissionlessMinReviewBountyRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("permissionless min review bounty rate must be in [0,1]: %s", p.PermissionlessMinReviewBountyRate)
	}
	if p.MinReviewerAccuracy.IsNil() || p.MinReviewerAccuracy.IsNegative() ||
		p.MinReviewerAccuracy.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min reviewer accuracy must be in [0,1]: %s", p.MinReviewerAccuracy)
	}
	if p.ReviewerAccuracyWindowEpochs == 0 || p.ReviewerAccuracyWindowEpochs > MaxSentinelAccuracyWindowEpochs {
		return fmt.Errorf("reviewer accuracy window epochs must be in [1,%d]: %d",
			MaxSentinelAccuracyWindowEpochs, p.ReviewerAccuracyWindowEpochs)
	}
	if p.MaxReviewRounds == 0 {
		// Zero rounds means a rejection can never be remedied and the work is
		// stuck; one round is the minimum that still allows a resubmission.
		return fmt.Errorf("max review rounds must be at least 1")
	}
	if p.MinJurorReward.IsNil() || p.MinJurorReward.IsNegative() {
		return fmt.Errorf("min juror reward must be non-negative: %s", p.MinJurorReward)
	}
	if p.MinJurorSelectionWeight.IsNil() || !p.MinJurorSelectionWeight.IsPositive() ||
		p.MinJurorSelectionWeight.GT(math.LegacyOneDec()) {
		// Zero would exclude a non-responder in all but name: an address drawn
		// with zero weight can never be drawn again, so it could never earn its
		// standing back.
		return fmt.Errorf("min juror selection weight must be in (0,1]: %s", p.MinJurorSelectionWeight)
	}
	if p.InitiativeCompletionBonusRate.IsNil() || p.InitiativeCompletionBonusRate.IsNegative() ||
		p.InitiativeCompletionBonusRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("initiative completion bonus rate must be in [0,1]: %s",
			p.InitiativeCompletionBonusRate)
	}
	// Each redraw round costs one acceptance window out of the review period,
	// so the rounds and the window have to fit inside it together.
	if !p.JuryAcceptanceWindowRatio.IsNil() &&
		p.JuryAcceptanceWindowRatio.MulInt64(int64(p.MaxJuryRedraws+1)).GTE(math.LegacyOneDec()) {
		return fmt.Errorf(
			"jury acceptance window ratio %s x %d redraw rounds consumes the whole review period",
			p.JuryAcceptanceWindowRatio, p.MaxJuryRedraws+1)
	}

	// Jury super-majority must be in (0,1]; >1 deadlocks every jury/appeal.
	if p.JurySuperMajority.IsNil() || !p.JurySuperMajority.IsPositive() || p.JurySuperMajority.GT(math.LegacyOneDec()) {
		return fmt.Errorf("jury super majority must be in (0,1]: %s", p.JurySuperMajority)
	}

	// Transfer tax rate must be in [0,1].
	if p.TransferTaxRate.IsNegative() {
		return fmt.Errorf("transfer tax rate cannot be negative: %s", p.TransferTaxRate)
	}
	if p.TransferTaxRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("transfer tax rate cannot be greater than 1: %s", p.TransferTaxRate)
	}

	// Conviction parameters.
	if p.ExternalConvictionRatio.IsNegative() || p.ExternalConvictionRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("external conviction ratio must be in [0,1]: %s", p.ExternalConvictionRatio)
	}

	// Self-assignment safeguards.
	if p.SelfAssignedBondRate.IsNil() || p.SelfAssignedBondRate.IsNegative() || p.SelfAssignedBondRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("self-assigned bond rate must be in [0,1]: %s", p.SelfAssignedBondRate)
	}
	if p.AbandonedJurySeatPenalty.IsNil() || p.AbandonedJurySeatPenalty.IsNegative() {
		return fmt.Errorf("abandoned jury seat penalty cannot be negative: %s", p.AbandonedJurySeatPenalty)
	}
	if p.JuryAcceptanceWindowRatio.IsNil() || !p.JuryAcceptanceWindowRatio.IsPositive() ||
		p.JuryAcceptanceWindowRatio.GTE(math.LegacyOneDec()) {
		// Zero would sweep every seat on the block it was drawn; 1 or more puts
		// the acceptance deadline at or past the vote deadline, which is the
		// state that made the sweep unreachable on short-period networks.
		return fmt.Errorf("jury acceptance window ratio must be in (0,1): %s", p.JuryAcceptanceWindowRatio)
	}
	if p.JurorRewardRate.IsNil() || p.JurorRewardRate.IsNegative() ||
		p.JurorRewardRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("juror reward rate must be in [0,1]: %s", p.JurorRewardRate)
	}
	if p.PermissionlessSelfAssignedBondRate.IsNil() ||
		p.PermissionlessSelfAssignedBondRate.IsNegative() ||
		p.PermissionlessSelfAssignedBondRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("permissionless self-assigned bond rate must be in [0,1]: %s", p.PermissionlessSelfAssignedBondRate)
	}
	if p.SelfAssignedExternalConvictionRatio.IsNil() ||
		p.SelfAssignedExternalConvictionRatio.LT(p.ExternalConvictionRatio) ||
		p.SelfAssignedExternalConvictionRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("self-assigned external conviction ratio must be in [external_conviction_ratio, 1]: %s", p.SelfAssignedExternalConvictionRatio)
	}
	if p.SelfAssignedChallengeMultiplier < 1 {
		return fmt.Errorf("self-assigned challenge multiplier must be >= 1: %d", p.SelfAssignedChallengeMultiplier)
	}
	if p.ConvictionPerDream.IsNil() || !p.ConvictionPerDream.IsPositive() {
		return fmt.Errorf("conviction per dream must be positive: %s", p.ConvictionPerDream)
	}
	if p.ConvictionHalfLifeEpochs <= 0 {
		return fmt.Errorf("conviction half life epochs must be positive: %d", p.ConvictionHalfLifeEpochs)
	}

	// Review/challenge windows must be positive; 0 yields an instant deadline.
	if p.DefaultReviewPeriodEpochs <= 0 {
		return fmt.Errorf("default review period epochs must be positive: %d", p.DefaultReviewPeriodEpochs)
	}
	if p.DefaultChallengePeriodEpochs <= 0 {
		return fmt.Errorf("default challenge period epochs must be positive: %d", p.DefaultChallengePeriodEpochs)
	}

	// The slash penalty must be in [0,1]; >1 over-slashes.
	if p.SevereSlashPenalty.IsNegative() || p.SevereSlashPenalty.GT(math.LegacyOneDec()) {
		return fmt.Errorf("severe slash penalty must be in [0,1]: %s", p.SevereSlashPenalty)
	}

	if err := validateTransferLimits(p.MaxTipAmount, p.MaxTipsSentPerEpoch, p.MaxGiftPerInvitee,
		p.MaxTransferReceivedPerEpoch, p.MaxTransferReceivedPerSeason); err != nil {
		return err
	}
	if err := validateInitiativeBountyParams(p.InitiativeBountyMaxBudgetRatio, p.MaxInitiativeBountyPerFunderEpoch,
		p.MinInitiativeBountyContribution, p.MaxInitiativeBountyContributions); err != nil {
		return err
	}
	if err := validateMinInitiativeSponsorship(p.MinInitiativeSponsorship); err != nil {
		return err
	}

	// Content conviction staking validation
	if p.ContentConvictionHalfLifeEpochs <= 0 {
		return fmt.Errorf("content conviction half life epochs must be positive: %d", p.ContentConvictionHalfLifeEpochs)
	}
	if !p.MaxContentStakePerMember.IsPositive() {
		return fmt.Errorf("max content stake per member must be positive: %s", p.MaxContentStakePerMember)
	}
	// The aggregate content cap has to dominate the per-item cap, or the
	// per-item figure is unreachable and the aggregate is the only binding
	// limit — a configuration that reads as two knobs but behaves as one.
	if p.MaxTotalContentStakePerMember.IsNil() || !p.MaxTotalContentStakePerMember.IsPositive() {
		return fmt.Errorf("max total content stake per member must be positive: %s", p.MaxTotalContentStakePerMember)
	}
	if p.MaxTotalContentStakePerMember.LT(p.MaxContentStakePerMember) {
		return fmt.Errorf("max total content stake per member %s cannot be lower than the per-item cap %s",
			p.MaxTotalContentStakePerMember, p.MaxContentStakePerMember)
	}
	if !p.MaxAuthorBondPerContent.IsPositive() {
		return fmt.Errorf("max author bond per content must be positive: %s", p.MaxAuthorBondPerContent)
	}

	// Content challenge reward share validation
	if p.ContentChallengeRewardShare.IsNegative() {
		return fmt.Errorf("content challenge reward share cannot be negative: %s", p.ContentChallengeRewardShare)
	}
	if p.ContentChallengeRewardShare.GT(math.LegacyOneDec()) {
		return fmt.Errorf("content challenge reward share cannot be greater than 1: %s", p.ContentChallengeRewardShare)
	}

	// Conviction propagation ratio validation
	if p.ConvictionPropagationRatio.IsNegative() {
		return fmt.Errorf("conviction propagation ratio cannot be negative: %s", p.ConvictionPropagationRatio)
	}
	if p.ConvictionPropagationRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("conviction propagation ratio cannot be greater than 1: %s", p.ConvictionPropagationRatio)
	}

	// Anti-gaming parameter validation
	if p.ReputationDecayRate.IsNegative() {
		return fmt.Errorf("reputation decay rate cannot be negative: %s", p.ReputationDecayRate)
	}
	if p.ReputationDecayRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("reputation decay rate cannot be greater than 1: %s", p.ReputationDecayRate)
	}
	if p.MaxConvictionSharePerMember.IsNegative() || p.MaxConvictionSharePerMember.IsZero() {
		return fmt.Errorf("max conviction share per member must be positive: %s", p.MaxConvictionSharePerMember)
	}
	if p.MaxConvictionSharePerMember.GT(math.LegacyOneDec()) {
		return fmt.Errorf("max conviction share per member cannot be greater than 1: %s", p.MaxConvictionSharePerMember)
	}
	// The per-member cap and the conviction ratios jointly decide how many
	// independent stakers an initiative needs: a gate at `ratio` takes
	// ceil(ratio / cap) members. The pairing is checked here rather than left
	// to the defaults because only one half of it is operationally tunable —
	// the Operations Committee owns the cap, governance owns the ratios — so
	// an ops-only edit could otherwise retune a floor governance set.
	//
	// Lower edge: three members at the cap must cover the whole threshold.
	// CanCompleteInitiative gates on current >= required, and on self-assigned
	// work no affiliate need stake at all, so a cap below 1/3 leaves three
	// fully committed external stakers short of completing anything.
	if p.MaxConvictionSharePerMember.MulInt64(3).LT(math.LegacyOneDec()) {
		return fmt.Errorf(
			"max conviction share per member must be at least 1/3 so three independent stakers can meet the full conviction threshold: %s",
			p.MaxConvictionSharePerMember,
		)
	}
	// Upper edge: when governance asks for a stricter self-assigned ratio it is
	// asking for a higher staker floor, so the cap must not be large enough to
	// let the same number of members clear both gates. Only enforced when the
	// stricter ratio was actually requested — setting the two ratios equal is a
	// legitimate way to run without the safeguard.
	if p.SelfAssignedExternalConvictionRatio.GT(p.ExternalConvictionRatio) {
		selfFloor := independentStakerFloor(p.MaxConvictionSharePerMember, p.SelfAssignedExternalConvictionRatio)
		ordinaryFloor := independentStakerFloor(p.MaxConvictionSharePerMember, p.ExternalConvictionRatio)
		if selfFloor <= ordinaryFloor {
			return fmt.Errorf(
				"max conviction share per member (%s) is too large for self-assigned external conviction ratio (%s): both floors land on %d independent stakers, leaving self-assigned work no harder to complete than ordinary work",
				p.MaxConvictionSharePerMember, p.SelfAssignedExternalConvictionRatio, selfFloor,
			)
		}
	}
	if p.InvitationStakeBurnRate.IsNegative() {
		return fmt.Errorf("invitation stake burn rate cannot be negative: %s", p.InvitationStakeBurnRate)
	}
	if p.InvitationStakeBurnRate.GTE(math.LegacyOneDec()) {
		return fmt.Errorf("invitation stake burn rate must be less than 1: %s", p.InvitationStakeBurnRate)
	}
	if p.MaxReputationGainPerEpoch.IsNegative() {
		return fmt.Errorf("max reputation gain per epoch cannot be negative: %s", p.MaxReputationGainPerEpoch)
	}

	// Tag anti-gaming
	if p.MaxTagsPerInitiative == 0 {
		return fmt.Errorf("max tags per initiative must be positive")
	}

	// Anti-whale staking cap
	if p.MaxInterimRewardsPerSeason.IsNil() || p.MaxInterimRewardsPerSeason.IsNegative() {
		return fmt.Errorf("max interim rewards per season cannot be negative: %s", p.MaxInterimRewardsPerSeason)
	}
	if p.MinStakeAmount.IsNil() || !p.MinStakeAmount.IsPositive() {
		return fmt.Errorf("min stake amount must be positive: %s", p.MinStakeAmount)
	}
	if p.MinStakeAmount.GT(p.MaxInitiativeStakePerMember) {
		return fmt.Errorf("min stake amount %s cannot exceed max initiative stake per member %s",
			p.MinStakeAmount, p.MaxInitiativeStakePerMember)
	}
	if p.MaxCompletionBonusStakeMultiple.IsNil() || p.MaxCompletionBonusStakeMultiple.IsNegative() {
		return fmt.Errorf("max completion bonus stake multiple cannot be negative: %s",
			p.MaxCompletionBonusStakeMultiple)
	}
	if !p.MaxInitiativeStakePerMember.IsPositive() {
		return fmt.Errorf("max initiative stake per member must be positive: %s", p.MaxInitiativeStakePerMember)
	}

	// Anti-collusion caps
	if !p.MaxInitiativeRewardsPerSeason.IsPositive() {
		return fmt.Errorf("max initiative rewards per season must be positive: %s", p.MaxInitiativeRewardsPerSeason)
	}
	if !p.LargeProjectBudgetThreshold.IsPositive() {
		return fmt.Errorf("large project budget threshold must be positive: %s", p.LargeProjectBudgetThreshold)
	}

	// Permissionless creation fees
	if p.ProjectCreationFee.IsNegative() {
		return fmt.Errorf("project creation fee cannot be negative: %s", p.ProjectCreationFee)
	}
	if p.InitiativeCreationFeeApprentice.IsNegative() {
		return fmt.Errorf("initiative creation fee (apprentice) cannot be negative: %s", p.InitiativeCreationFeeApprentice)
	}
	if p.InitiativeCreationFeeStandard.IsNegative() {
		return fmt.Errorf("initiative creation fee (standard) cannot be negative: %s", p.InitiativeCreationFeeStandard)
	}
	if p.TagCreationFee.IsNegative() {
		return fmt.Errorf("tag creation fee cannot be negative: %s", p.TagCreationFee)
	}
	if p.PermissionlessMinTrustLevel > 4 {
		return fmt.Errorf("permissionless min trust level must be 0-4: %d", p.PermissionlessMinTrustLevel)
	}
	if p.PermissionlessMaxTier > 3 {
		return fmt.Errorf("permissionless max tier must be 0-3: %d", p.PermissionlessMaxTier)
	}

	// Sentinel reward pool validation
	if p.MaxSentinelRewardPool.IsNegative() {
		return fmt.Errorf("max sentinel reward pool cannot be negative: %s", p.MaxSentinelRewardPool)
	}
	if !p.MaxSentinelRewardPool.IsNil() && p.MaxSentinelRewardPool.GT(RoleRewardPoolCeiling()) {
		return fmt.Errorf("max sentinel reward pool exceeds ceiling %s: %s", RoleRewardPoolCeiling(), p.MaxSentinelRewardPool)
	}
	if p.SentinelRewardPoolOverflowBurnRatio.IsNegative() {
		return fmt.Errorf("sentinel reward pool overflow burn ratio cannot be negative: %s", p.SentinelRewardPoolOverflowBurnRatio)
	}
	if p.SentinelRewardPoolOverflowBurnRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("sentinel reward pool overflow burn ratio cannot be greater than 1: %s", p.SentinelRewardPoolOverflowBurnRatio)
	}
	if p.SentinelRewardEpochBlocks == 0 {
		return fmt.Errorf("sentinel reward epoch blocks must be positive")
	}
	if p.MinSentinelAccuracy.IsNegative() || p.MinSentinelAccuracy.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min sentinel accuracy must be in [0,1]: %s", p.MinSentinelAccuracy)
	}
	if p.MinAppealRate.IsNegative() || p.MinAppealRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min appeal rate must be in [0,1]: %s", p.MinAppealRate)
	}
	if err := validateMinAppealsForAccuracy(p.MinAppealsForAccuracy); err != nil {
		return err
	}
	if p.SentinelAccuracyWindowEpochs == 0 || p.SentinelAccuracyWindowEpochs > MaxSentinelAccuracyWindowEpochs {
		return fmt.Errorf("sentinel accuracy window epochs must be in [1,%d]: %d", MaxSentinelAccuracyWindowEpochs, p.SentinelAccuracyWindowEpochs)
	}

	// DREAM emission cap must be strictly positive; zero/negative/nil disallowed.
	if p.MaxDreamMintPerEpoch.IsNil() || p.MaxDreamMintPerEpoch.IsZero() || p.MaxDreamMintPerEpoch.IsNegative() {
		return fmt.Errorf("max_dream_mint_per_epoch must be positive")
	}

	// Proposal-time caps must be strictly positive — a zero cap would block all
	// proposals (including legitimate council-gated large ones), defeating the
	// design. Use a very high value to disable spam protection, not zero.
	if !p.MaxProjectRequestedBudget.IsPositive() {
		return fmt.Errorf("max project requested budget must be positive: %s", p.MaxProjectRequestedBudget)
	}
	if !p.MaxProjectRequestedSpark.IsPositive() {
		return fmt.Errorf("max project requested spark must be positive: %s", p.MaxProjectRequestedSpark)
	}
	if p.ProposedProjectExpiryBlocks <= 0 {
		return fmt.Errorf("proposed project expiry blocks must be positive: %d", p.ProposedProjectExpiryBlocks)
	}

	return nil
}

// DefaultRepOperationalParams returns default operational parameters.
func DefaultRepOperationalParams() RepOperationalParams {
	return RepOperationalParams{
		// Time
		EpochBlocks:          14400,
		SeasonDurationEpochs: 150,
		// DREAM economics
		UnstakedDecayRate:         math.LegacyNewDecWithPrec(2, 3),  // 0.2%
		StakedDecayRate:           math.LegacyNewDecWithPrec(25, 5), // 0.025%
		NewMemberDecayGraceEpochs: 30,
		TransferTaxRate:           math.LegacyNewDecWithPrec(3, 2), // 3%
		MaxTipAmount:              math.NewInt(10000000),           // 10 DREAM
		MaxTipsSentPerEpoch:       math.NewInt(50000000),           // 50 DREAM
		MaxGiftPerInvitee:         math.NewInt(500000000),          // 500 DREAM lifetime
		GiftOnlyToInvitees:        true,
		// Seasonal staking reward pool
		MaxStakingRewardsPerSeason: math.NewInt(25000000000), // 25,000 DREAM
		StakingRewardYieldPerEpoch: math.LegacyNewDecWithPrec(5, 4),
		StakingPoolMintShare:       math.LegacyNewDecWithPrec(5, 2),
		StakingPoolCapBase:         math.NewInt(25000000000),
		StakingPoolCapRate:         math.LegacyNewDecWithPrec(5, 2),
		// Treasury management
		MaxTreasuryBalance:    math.NewInt(100000000000), // 100,000 DREAM
		TreasuryFundsInterims: true,
		TreasuryFundsRetroPgf: true,
		// Reputation
		// Review periods
		DefaultReviewPeriodEpochs:    7,
		DefaultChallengePeriodEpochs: 7,
		// Invitations (stake in micro-DREAM)
		MinInvitationStake:             math.NewInt(100000000), // 100 DREAM
		InvitationAccountabilityEpochs: 150,
		ReferralRewardRate:             math.LegacyNewDecWithPrec(5, 2), // 5%
		InvitationCostMultiplier:       getInvitationCostMultiplier(),   // 1.1x prod, 1.0 in testparams
		// Challenges (stake in micro-DREAM)
		MinChallengeStake:    math.NewInt(50000000),            // 50 DREAM
		ChallengerRewardRate: math.LegacyNewDecWithPrec(20, 2), // 20%
		JurySize:             5,
		JurySuperMajority:    math.LegacyNewDecWithPrec(67, 2), // 67%
		MinJurorReputation:   math.LegacyNewDec(50),
		// Interim compensation
		SimpleComplexityBudget:   math.NewInt(50000000),            // 50 DREAM
		StandardComplexityBudget: math.NewInt(150000000),           // 150 DREAM
		ComplexComplexityBudget:  math.NewInt(400000000),           // 400 DREAM
		ExpertComplexityBudget:   math.NewInt(1000000000),          // 1000 DREAM
		SoloExpertBonusRate:      math.LegacyNewDecWithPrec(50, 2), // 50%
		InterimDeadlineEpochs:    7,
		// Rate limits
		// Extended staking
		ProjectCompletionBonusRate: math.LegacyNewDecWithPrec(5, 2), // 5%
		MemberStakeRevenueShare:    math.LegacyNewDecWithPrec(5, 2), // 5%
		TagStakeRevenueShare:       math.LegacyNewDecWithPrec(2, 2), // 2%
		MinStakeDurationSeconds:    86400,                           // 24 hours
		AllowSelfMemberStake:       false,
		// Challenge response deadline
		ChallengeResponseDeadlineEpochs: 3,
		// Recipient-side transfer limits
		MaxTransferReceivedPerEpoch:  math.NewInt(100000000),  // 100 DREAM
		MaxTransferReceivedPerSeason: math.NewInt(1000000000), // 1,000 DREAM
		// Content conviction staking
		ContentConvictionHalfLifeEpochs: 14,
		MaxContentStakePerMember:        math.NewInt(10000000000), // 10,000 DREAM
		MaxTotalContentStakePerMember:   math.NewInt(20000000000), // 20,000 DREAM across all content stakes
		MaxAuthorBondPerContent:         math.NewInt(1000000000),  // 1,000 DREAM
		AuthorBondSlashOnModeration:     true,
		// Content challenge reward share
		ContentChallengeRewardShare: math.LegacyNewDecWithPrec(50, 2), // 50%
		// Conviction propagation
		ConvictionPropagationRatio: math.LegacyNewDecWithPrec(10, 2), // 10%
		// Tag anti-gaming
		MaxTagsPerInitiative: 3,
		// Anti-gaming
		ReputationDecayRate:         math.LegacyNewDecWithPrec(5, 3),  // 0.5% per epoch
		MaxConvictionSharePerMember: math.LegacyNewDecWithPrec(35, 2), // 35%
		// Majority of staked DREAM required to abandon submitted work.
		AbandonedJurySeatPenalty:        math.LegacyNewDec(10),            // reputation, per tag
		JurorRewardRate:                 math.LegacyNewDecWithPrec(25, 2), // 25% of the disputed budget
		MinJurorReward:                  math.NewInt(5_000_000),           // 5 DREAM
		MinJurorSelectionWeight:         math.LegacyNewDecWithPrec(1, 1),  // 0.1
		MinJurySeatingsForWeighting:     3,
		InitiativeCompletionBonusRate:   math.LegacyNewDecWithPrec(1, 1),  // 10% of budget
		MaxCompletionBonusStakeMultiple: math.LegacyNewDec(3),             // bonus <= 3x the external stake behind it
		JuryAcceptanceWindowRatio:       math.LegacyNewDecWithPrec(25, 2), // 25% of the review period
		MaxJuryRedraws:                  1,
		ReviewerBondReserveRate:         math.LegacyNewDecWithPrec(1, 1),
		ReviewFeeRate:                   math.LegacyNewDecWithPrec(5, 2),
		MaxReviewRounds:                 3,
		MaxReputationGainPerEpoch:       math.LegacyNewDec(50), // Max 50 per tag per epoch
		// Anti-whale staking cap
		MaxInitiativeStakePerMember: math.NewInt(50000000000), // 50,000 DREAM
		MinStakeAmount:              math.NewInt(2000),        // 0.002 DREAM anti-dust floor (= 1/staking_reward_yield_per_epoch)
		// Anti-collusion caps
		MaxInitiativeRewardsPerSeason: math.NewInt(100000000000), // 100,000 DREAM
		MaxInterimRewardsPerSeason:    getMaxInterimRewardsPerSeason(),
		LargeProjectBudgetThreshold:   math.NewInt(10000000000), // 10,000 DREAM
		// Permissionless creation fees
		ProjectCreationFee:              math.NewInt(5000000),  // 5 DREAM
		InitiativeCreationFeeApprentice: math.NewInt(1000000),  // 1 DREAM
		InitiativeCreationFeeStandard:   math.NewInt(3000000),  // 3 DREAM
		TagCreationFee:                  math.NewInt(10000000), // 10 DREAM

		// Sentinel SPARK reward pool
		MaxSentinelRewardPool:               math.NewInt(100000000000),        // 100,000 SPARK in uspark
		SentinelRewardPoolOverflowBurnRatio: math.LegacyNewDecWithPrec(5, 1),  // 0.5 (50%)
		SentinelRewardEpochBlocks:           getSentinelRewardEpochBlocks(),   // build-tag dependent (14400 production, 20 testparams)
		MinSentinelAccuracy:                 math.LegacyNewDecWithPrec(70, 2), // 0.70
		MinAppealsForAccuracy:               10,
		MinEpochActivityForReward:           1,
		MinAppealRate:                       math.LegacyNewDecWithPrec(5, 2), // 0.05
		SentinelAccuracyWindowEpochs:        DefaultSentinelAccuracyWindowEpochs,
		// Reviewer SPARK pool: same shape as the sentinel pool above, tuned
		// separately because the liability differs by orders of magnitude.
		MaxReviewerRewardPool:               math.NewInt(150000000000),        // 150,000 SPARK — 1.5x the sentinel/curator pools
		ReviewerRewardPoolOverflowBurnRatio: math.LegacyNewDecWithPrec(5, 1),  // 0.5 (50%)
		ReviewerRewardEpochBlocks:           getSentinelRewardEpochBlocks(),   // same build-tag cadence
		MinReviewerAccuracy:                 math.LegacyNewDecWithPrec(70, 2), // 0.70
		ReviewerAccuracyWindowEpochs:        DefaultSentinelAccuracyWindowEpochs,
		// Reviewer bonded-role policy, written through to the BondedRoleConfig for
		// ROLE_TYPE_INITIATIVE_REVIEWER on InitGenesis and on every operational
		// param update.
		//
		// 500 DREAM, deliberately a low barrier to entry. The floor is not what a
		// bad verdict costs: SlashReviewersOnOverturn charges the per-verdict
		// reserve (ReviewerBondReserveRate of the initiative's budget), so exposure
		// already scales with what the review could mint whatever the floor is. The
		// floor's job is to keep the role from being free to enter and to give
		// demotion something to bite on.
		//
		// Capacity is a separate decision the reviewer makes by bonding more.
		// Free bond above their open reserves is what gates which work they can
		// pick up and how much at once: at the default 10% rate the floor covers
		// budgets up to ~5,000 DREAM, while an EPIC initiative (10,000 cap)
		// reserves 1,000. Topping up is another MsgBondRole against the same
		// record -- it raises current_bond and is reservable immediately. Starting
		// small and growing into the role is the intended path.
		MinReviewerBond:           math.NewInt(500_000_000), // 500 DREAM
		ReviewerDemotionThreshold: math.NewInt(250_000_000), // 250 DREAM: half the floor
		MinReviewerTrustLevel:     "TRUST_LEVEL_ESTABLISHED",
		MinReviewerRepTier:        0, // trust level is the whole gate; see BondedRoleConfig notes
		MinReviewerAgeBlocks:      0,
		ReviewerDemotionCooldown:  604800,  // 7 days
		ReviewerUnbondCooldown:    1209600, // 14 days: bond stays slashable while open verdicts age out
		// One capped claim on the community pool per UTC day, divided across
		// every bonded-role pool by headroom. Expressed as a share of the
		// pool's inflation income so it scales with supply and takes less when
		// the pool is thin, instead of taking most of a poor pool and half of a
		// rich one.
		RoleRewardInflationShare: math.LegacyNewDecWithPrec(5, 1), // 0.5
		// Curator SPARK pool: sized equal to the sentinel pool, same cadence
		// and accuracy bar. Separate params so the two can diverge later
		// without one role's tuning silently moving the other's.
		MaxCuratorRewardPool:               math.NewInt(100000000000),        // 100,000 SPARK in uspark
		CuratorRewardPoolOverflowBurnRatio: math.LegacyNewDecWithPrec(5, 1),  // 0.5 (50%)
		CuratorRewardEpochBlocks:           getSentinelRewardEpochBlocks(),   // same build-tag cadence
		MinCuratorAccuracy:                 math.LegacyNewDecWithPrec(70, 2), // 0.70
		CuratorAccuracyWindowEpochs:        DefaultSentinelAccuracyWindowEpochs,
		// Federation-verifier pay. Pool sized equal to the sentinel and curator
		// pools: an idle role draws nothing under headroom-proportional funding,
		// so an equal cap costs the community pool nothing while the roster is
		// small and avoids inventing a per-role sizing story with no evidence
		// behind it yet. Its own cadence (see getVerifierRewardEpochBlocks) and
		// its own accuracy bar, matching federation's pre-migration 0.8.
		MaxVerifierRewardPool:               math.NewInt(100000000000),       // 100,000 SPARK in uspark
		VerifierRewardPoolOverflowBurnRatio: math.LegacyNewDecWithPrec(5, 1), // 0.5 (50%)
		VerifierRewardEpochBlocks:           getVerifierRewardEpochBlocks(),
		MinVerifierAccuracy:                 getMinVerifierAccuracy(),
		VerifierAccuracyWindowEpochs:        DefaultSentinelAccuracyWindowEpochs,
		MinEpochVerifications:               getMinEpochVerifications(),
		VerifierDreamReward:                 math.NewInt(5000000), // 5 DREAM
		MaxVerifierDreamMintPerEpoch:        getMaxVerifierDreamMintPerEpoch(),
		// Chain-wide review gate, keyed on how much the completion mints.
		// 100 DREAM is the APPRENTICE ceiling, so apprentice work stays exempt
		// and every permissionless STANDARD initiative is gated.
		ReviewRequiredAboveBudget: math.NewInt(100000000), // 100 DREAM
		// A bounty must sit a full epoch before it can be pulled, so
		// advertising one and withdrawing it is not free.
		ReviewBountyReclaimDelay: 14400, // ~1 day
		// Permissionless work pays for the review its own minting consumes,
		// in existing DREAM rather than by diluting everyone.
		PermissionlessMinReviewBountyRate: math.LegacyNewDecWithPrec(1, 1), // 0.1
		// Initiative bounties: no more than the budget in total, and a funder's
		// epoch allowance matches the recipient epoch limit.
		InitiativeBountyMaxBudgetRatio:    math.LegacyOneDec(),
		MaxInitiativeBountyPerFunderEpoch: math.NewInt(100000000), // 100 DREAM
		MinInitiativeBountyContribution:   math.NewInt(1000000),   // 1 DREAM
		MaxInitiativeBountyContributions:  20,
		InitiativeBountyReclaimDelay:      14400, // ~1 day
		MinInitiativeSponsorship:          DefaultMinInitiativeSponsorship,

		// Per-member active work caps
		MaxActiveInitiativesPerMember: 10,
		MaxActiveInterimsPerMember:    10,

		// Global per-epoch DREAM minting ceiling (250,000 DREAM/epoch)
		MaxDreamMintPerEpoch: math.NewInt(250000000000),

		// Proposal-time hard caps (mirror Params.max_project_requested_*).
		MaxProjectRequestedBudget: math.NewInt(1000000000000), // 1,000,000 DREAM
		MaxProjectRequestedSpark:  math.NewInt(100000000000),  // 100,000 SPARK

		// PROPOSED-project expiry (mirror Params.proposed_project_expiry_blocks).
		ProposedProjectExpiryBlocks: 200000,
	}
}

// Validate validates the operational parameters.
func (op RepOperationalParams) Validate() error {
	if op.EpochBlocks <= 0 {
		return fmt.Errorf("epoch blocks must be positive: %d", op.EpochBlocks)
	}
	if err := validateInterimDeadlineEpochs(op.InterimDeadlineEpochs, op.EpochBlocks); err != nil {
		return err
	}
	if op.SeasonDurationEpochs <= 0 {
		return fmt.Errorf("season duration epochs must be positive: %d", op.SeasonDurationEpochs)
	}
	if op.UnstakedDecayRate.IsNegative() {
		return fmt.Errorf("unstaked decay rate cannot be negative: %s", op.UnstakedDecayRate)
	}
	if op.UnstakedDecayRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("unstaked decay rate cannot be greater than 1: %s", op.UnstakedDecayRate)
	}
	if op.StakedDecayRate.IsNegative() {
		return fmt.Errorf("staked decay rate cannot be negative: %s", op.StakedDecayRate)
	}
	if op.StakedDecayRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("staked decay rate cannot be greater than 1: %s", op.StakedDecayRate)
	}
	if op.NewMemberDecayGraceEpochs < 0 {
		return fmt.Errorf("new member decay grace epochs cannot be negative: %d", op.NewMemberDecayGraceEpochs)
	}
	if op.MaxStakingRewardsPerSeason.IsNegative() {
		return fmt.Errorf("max staking rewards per season cannot be negative: %s", op.MaxStakingRewardsPerSeason)
	}
	if op.StakingRewardYieldPerEpoch.IsNil() || op.StakingRewardYieldPerEpoch.IsNegative() ||
		op.StakingRewardYieldPerEpoch.GT(math.LegacyOneDec()) {
		return fmt.Errorf("staking reward yield per epoch must be in [0,1]: %s", op.StakingRewardYieldPerEpoch)
	}
	if op.StakingPoolMintShare.IsNil() || op.StakingPoolMintShare.IsNegative() ||
		op.StakingPoolMintShare.GT(math.LegacyOneDec()) {
		return fmt.Errorf("staking pool mint share must be in [0,1]: %s", op.StakingPoolMintShare)
	}
	if op.StakingPoolCapBase.IsNil() || op.StakingPoolCapBase.IsNegative() {
		return fmt.Errorf("staking pool cap base cannot be negative: %s", op.StakingPoolCapBase)
	}
	if op.StakingPoolCapRate.IsNil() || op.StakingPoolCapRate.IsNegative() {
		return fmt.Errorf("staking pool cap rate cannot be negative: %s", op.StakingPoolCapRate)
	}
	if op.MaxTreasuryBalance.IsNegative() {
		return fmt.Errorf("max treasury balance cannot be negative: %s", op.MaxTreasuryBalance)
	}
	if op.TransferTaxRate.IsNegative() {
		return fmt.Errorf("transfer tax rate cannot be negative: %s", op.TransferTaxRate)
	}
	if op.TransferTaxRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("transfer tax rate cannot be greater than 1: %s", op.TransferTaxRate)
	}
	if op.JurySize%2 == 0 {
		return fmt.Errorf("jury size must be odd: %d", op.JurySize)
	}
	// jury_size is committee-editable, so the seated-jury floor has to be
	// enforced here as well — otherwise an operational-params update could
	// disable the redraw sweep entirely without a governance vote.
	if op.JurySize <= MinSeatedJurors {
		return fmt.Errorf("jury size must exceed the seated-jury floor %d, got %d",
			MinSeatedJurors, op.JurySize)
	}
	// Jury super-majority must be in (0,1]; >1 deadlocks every jury/appeal.
	if op.JurySuperMajority.IsNil() || !op.JurySuperMajority.IsPositive() || op.JurySuperMajority.GT(math.LegacyOneDec()) {
		return fmt.Errorf("jury super majority must be in (0,1]: %s", op.JurySuperMajority)
	}
	// Review/challenge windows must be positive; 0 yields an instant deadline.
	if op.DefaultReviewPeriodEpochs <= 0 {
		return fmt.Errorf("default review period epochs must be positive: %d", op.DefaultReviewPeriodEpochs)
	}
	if op.DefaultChallengePeriodEpochs <= 0 {
		return fmt.Errorf("default challenge period epochs must be positive: %d", op.DefaultChallengePeriodEpochs)
	}
	if err := validateTransferLimits(op.MaxTipAmount, op.MaxTipsSentPerEpoch, op.MaxGiftPerInvitee,
		op.MaxTransferReceivedPerEpoch, op.MaxTransferReceivedPerSeason); err != nil {
		return err
	}
	if err := validateInitiativeBountyParams(op.InitiativeBountyMaxBudgetRatio, op.MaxInitiativeBountyPerFunderEpoch,
		op.MinInitiativeBountyContribution, op.MaxInitiativeBountyContributions); err != nil {
		return err
	}
	// An operational update replaces every operational field. Unset here
	// means the message was built without the field (an older script, or a
	// proposal drafted before the field existed), and storing it would turn
	// sponsorship off without anyone having asked for that. Disabling it
	// takes an explicit 0.
	if op.MinInitiativeSponsorship.IsNil() {
		return fmt.Errorf("min_initiative_sponsorship must be set (0 disables sponsorship)")
	}
	if err := validateMinInitiativeSponsorship(op.MinInitiativeSponsorship); err != nil {
		return err
	}
	// Content conviction staking validation
	if op.ContentConvictionHalfLifeEpochs <= 0 {
		return fmt.Errorf("content conviction half life epochs must be positive: %d", op.ContentConvictionHalfLifeEpochs)
	}
	if !op.MaxContentStakePerMember.IsPositive() {
		return fmt.Errorf("max content stake per member must be positive: %s", op.MaxContentStakePerMember)
	}
	// Mirrors Params.Validate: the aggregate must stay at or above the per-item
	// cap so both knobs remain meaningful.
	if op.MaxTotalContentStakePerMember.IsNil() || !op.MaxTotalContentStakePerMember.IsPositive() {
		return fmt.Errorf("max total content stake per member must be positive: %s", op.MaxTotalContentStakePerMember)
	}
	if op.MaxTotalContentStakePerMember.LT(op.MaxContentStakePerMember) {
		return fmt.Errorf("max total content stake per member %s cannot be lower than the per-item cap %s",
			op.MaxTotalContentStakePerMember, op.MaxContentStakePerMember)
	}
	if !op.MaxAuthorBondPerContent.IsPositive() {
		return fmt.Errorf("max author bond per content must be positive: %s", op.MaxAuthorBondPerContent)
	}
	// Content challenge reward share validation
	if op.ContentChallengeRewardShare.IsNegative() {
		return fmt.Errorf("content challenge reward share cannot be negative: %s", op.ContentChallengeRewardShare)
	}
	if op.ContentChallengeRewardShare.GT(math.LegacyOneDec()) {
		return fmt.Errorf("content challenge reward share cannot be greater than 1: %s", op.ContentChallengeRewardShare)
	}
	// Conviction propagation ratio validation
	if op.ConvictionPropagationRatio.IsNegative() {
		return fmt.Errorf("conviction propagation ratio cannot be negative: %s", op.ConvictionPropagationRatio)
	}
	if op.ConvictionPropagationRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("conviction propagation ratio cannot be greater than 1: %s", op.ConvictionPropagationRatio)
	}
	// Anti-gaming parameter validation
	if op.ReputationDecayRate.IsNegative() {
		return fmt.Errorf("reputation decay rate cannot be negative: %s", op.ReputationDecayRate)
	}
	if op.ReputationDecayRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("reputation decay rate cannot be greater than 1: %s", op.ReputationDecayRate)
	}
	if op.MaxConvictionSharePerMember.IsNegative() || op.MaxConvictionSharePerMember.IsZero() {
		return fmt.Errorf("max conviction share per member must be positive: %s", op.MaxConvictionSharePerMember)
	}
	if op.MaxConvictionSharePerMember.GT(math.LegacyOneDec()) {
		return fmt.Errorf("max conviction share per member cannot be greater than 1: %s", op.MaxConvictionSharePerMember)
	}
	// Lower edge of the staker-floor band, repeated from Params.Validate so an
	// ops edit fails on its own field rather than on the merged params. The
	// upper edge is coupled to a governance-only ratio and can only be checked
	// after the merge.
	if op.MaxConvictionSharePerMember.MulInt64(3).LT(math.LegacyOneDec()) {
		return fmt.Errorf(
			"max conviction share per member must be at least 1/3 so three independent stakers can meet the full conviction threshold: %s",
			op.MaxConvictionSharePerMember,
		)
	}
	if op.JurorRewardRate.IsNil() || op.JurorRewardRate.IsNegative() ||
		op.JurorRewardRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("juror reward rate must be in [0,1]: %s", op.JurorRewardRate)
	}
	if op.ReviewerBondReserveRate.IsNil() || !op.ReviewerBondReserveRate.IsPositive() ||
		op.ReviewerBondReserveRate.GT(math.LegacyOneDec()) {
		// Zero would let a reviewer approve a mint with nothing at risk, which
		// is the entire accountability of the role.
		return fmt.Errorf("reviewer bond reserve rate must be in (0,1]: %s", op.ReviewerBondReserveRate)
	}
	if err := op.ReviewerBondPolicy().Validate(); err != nil {
		return err
	}
	if op.ReviewFeeRate.IsNil() || op.ReviewFeeRate.IsNegative() ||
		op.ReviewFeeRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("review fee rate must be in [0,1]: %s", op.ReviewFeeRate)
	}
	if op.MaxReviewerRewardPool.IsNil() || op.MaxReviewerRewardPool.IsNegative() {
		return fmt.Errorf("max reviewer reward pool must be non-negative: %s", op.MaxReviewerRewardPool)
	}
	if op.MaxReviewerRewardPool.GT(RoleRewardPoolCeiling()) {
		return fmt.Errorf("max reviewer reward pool exceeds ceiling %s: %s", RoleRewardPoolCeiling(), op.MaxReviewerRewardPool)
	}
	if op.ReviewerRewardPoolOverflowBurnRatio.IsNil() || op.ReviewerRewardPoolOverflowBurnRatio.IsNegative() ||
		op.ReviewerRewardPoolOverflowBurnRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("reviewer reward pool overflow burn ratio must be in [0,1]: %s", op.ReviewerRewardPoolOverflowBurnRatio)
	}
	if op.ReviewerRewardEpochBlocks == 0 {
		// Zero would divide by zero when deriving the epoch number.
		return fmt.Errorf("reviewer reward epoch blocks must be positive")
	}
	// Zero is meaningful here: it disables automatic funding entirely and
	// returns the pools to manual top-ups. The upper bound is 1 — a share
	// above the community pool's whole inflation income would mean x/rep
	// intends to leave the councils nothing, which should not be expressible.
	if op.RoleRewardInflationShare.IsNil() || op.RoleRewardInflationShare.IsNegative() ||
		op.RoleRewardInflationShare.GT(math.LegacyOneDec()) {
		return fmt.Errorf("role reward inflation share must be in [0,1]: %s", op.RoleRewardInflationShare)
	}
	if op.MaxCuratorRewardPool.IsNil() || op.MaxCuratorRewardPool.IsNegative() {
		return fmt.Errorf("max curator reward pool must be non-negative: %s", op.MaxCuratorRewardPool)
	}
	if op.MaxCuratorRewardPool.GT(RoleRewardPoolCeiling()) {
		return fmt.Errorf("max curator reward pool exceeds ceiling %s: %s", RoleRewardPoolCeiling(), op.MaxCuratorRewardPool)
	}
	if op.CuratorRewardPoolOverflowBurnRatio.IsNil() || op.CuratorRewardPoolOverflowBurnRatio.IsNegative() ||
		op.CuratorRewardPoolOverflowBurnRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("curator reward pool overflow burn ratio must be in [0,1]: %s", op.CuratorRewardPoolOverflowBurnRatio)
	}
	if op.CuratorRewardEpochBlocks == 0 {
		// Zero would divide by zero when deriving the epoch number.
		return fmt.Errorf("curator reward epoch blocks must be positive")
	}
	if op.MinCuratorAccuracy.IsNil() || op.MinCuratorAccuracy.IsNegative() ||
		op.MinCuratorAccuracy.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min curator accuracy must be in [0,1]: %s", op.MinCuratorAccuracy)
	}
	if op.CuratorAccuracyWindowEpochs == 0 {
		return fmt.Errorf("curator accuracy window epochs must be positive")
	}
	if op.MaxVerifierRewardPool.IsNil() || op.MaxVerifierRewardPool.IsNegative() {
		return fmt.Errorf("max verifier reward pool must be non-negative: %s", op.MaxVerifierRewardPool)
	}
	if op.MaxVerifierRewardPool.GT(RoleRewardPoolCeiling()) {
		return fmt.Errorf("max verifier reward pool exceeds ceiling %s: %s", RoleRewardPoolCeiling(), op.MaxVerifierRewardPool)
	}
	if op.VerifierRewardPoolOverflowBurnRatio.IsNil() || op.VerifierRewardPoolOverflowBurnRatio.IsNegative() ||
		op.VerifierRewardPoolOverflowBurnRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("verifier reward pool overflow burn ratio must be in [0,1]: %s", op.VerifierRewardPoolOverflowBurnRatio)
	}
	if op.VerifierRewardEpochBlocks == 0 {
		return fmt.Errorf("verifier reward epoch blocks must be positive")
	}
	if op.MinVerifierAccuracy.IsNil() || op.MinVerifierAccuracy.IsNegative() ||
		op.MinVerifierAccuracy.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min verifier accuracy must be in [0,1]: %s", op.MinVerifierAccuracy)
	}
	if op.VerifierAccuracyWindowEpochs == 0 {
		return fmt.Errorf("verifier accuracy window epochs must be positive")
	}
	if op.VerifierDreamReward.IsNil() || op.VerifierDreamReward.IsNegative() {
		return fmt.Errorf("verifier dream reward must be non-negative: %s", op.VerifierDreamReward)
	}
	if op.MaxVerifierDreamMintPerEpoch.IsNil() || op.MaxVerifierDreamMintPerEpoch.IsNegative() {
		return fmt.Errorf("max verifier dream mint per epoch must be non-negative: %s", op.MaxVerifierDreamMintPerEpoch)
	}
	// Zero is meaningful: it disables the chain-wide gate and leaves review to
	// per-project policy.
	if op.ReviewRequiredAboveBudget.IsNil() || op.ReviewRequiredAboveBudget.IsNegative() {
		return fmt.Errorf("review required above budget must be non-negative: %s", op.ReviewRequiredAboveBudget)
	}
	if op.PermissionlessMinReviewBountyRate.IsNil() || op.PermissionlessMinReviewBountyRate.IsNegative() ||
		op.PermissionlessMinReviewBountyRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("permissionless min review bounty rate must be in [0,1]: %s", op.PermissionlessMinReviewBountyRate)
	}
	if op.MinReviewerAccuracy.IsNil() || op.MinReviewerAccuracy.IsNegative() ||
		op.MinReviewerAccuracy.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min reviewer accuracy must be in [0,1]: %s", op.MinReviewerAccuracy)
	}
	if op.ReviewerAccuracyWindowEpochs == 0 || op.ReviewerAccuracyWindowEpochs > MaxSentinelAccuracyWindowEpochs {
		return fmt.Errorf("reviewer accuracy window epochs must be in [1,%d]: %d",
			MaxSentinelAccuracyWindowEpochs, op.ReviewerAccuracyWindowEpochs)
	}
	if op.MaxReviewRounds == 0 {
		// Zero rounds means a rejection can never be remedied and the work is
		// stuck; one round is the minimum that still allows a resubmission.
		return fmt.Errorf("max review rounds must be at least 1")
	}
	if op.MinJurorReward.IsNil() || op.MinJurorReward.IsNegative() {
		return fmt.Errorf("min juror reward must be non-negative: %s", op.MinJurorReward)
	}
	if op.MinJurorSelectionWeight.IsNil() || !op.MinJurorSelectionWeight.IsPositive() ||
		op.MinJurorSelectionWeight.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min juror selection weight must be in (0,1]: %s", op.MinJurorSelectionWeight)
	}
	if op.InitiativeCompletionBonusRate.IsNil() || op.InitiativeCompletionBonusRate.IsNegative() ||
		op.InitiativeCompletionBonusRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("initiative completion bonus rate must be in [0,1]: %s",
			op.InitiativeCompletionBonusRate)
	}
	if op.JuryAcceptanceWindowRatio.IsNil() || !op.JuryAcceptanceWindowRatio.IsPositive() ||
		op.JuryAcceptanceWindowRatio.GTE(math.LegacyOneDec()) {
		return fmt.Errorf("jury acceptance window ratio must be in (0,1): %s", op.JuryAcceptanceWindowRatio)
	}
	// The window and the redraw rounds are tuned together and must fit inside
	// the review period together, so the coupling is enforced on this surface
	// too — otherwise a committee update could satisfy each field in isolation
	// and still leave replacement jurors no time to read the work.
	if op.JuryAcceptanceWindowRatio.MulInt64(int64(op.MaxJuryRedraws + 1)).GTE(math.LegacyOneDec()) {
		return fmt.Errorf(
			"jury acceptance window ratio %s x %d redraw rounds consumes the whole review period",
			op.JuryAcceptanceWindowRatio, op.MaxJuryRedraws+1)
	}
	if op.AbandonedJurySeatPenalty.IsNil() || op.AbandonedJurySeatPenalty.IsNegative() {
		return fmt.Errorf("abandoned jury seat penalty cannot be negative: %s", op.AbandonedJurySeatPenalty)
	}
	if op.MaxReputationGainPerEpoch.IsNegative() {
		return fmt.Errorf("max reputation gain per epoch cannot be negative: %s", op.MaxReputationGainPerEpoch)
	}
	// Tag anti-gaming
	if op.MaxTagsPerInitiative == 0 {
		return fmt.Errorf("max tags per initiative must be positive")
	}
	// Anti-whale staking cap
	if op.MaxInterimRewardsPerSeason.IsNil() || op.MaxInterimRewardsPerSeason.IsNegative() {
		return fmt.Errorf("max interim rewards per season cannot be negative: %s", op.MaxInterimRewardsPerSeason)
	}
	if op.MinStakeAmount.IsNil() || !op.MinStakeAmount.IsPositive() {
		return fmt.Errorf("min stake amount must be positive: %s", op.MinStakeAmount)
	}
	if op.MinStakeAmount.GT(op.MaxInitiativeStakePerMember) {
		return fmt.Errorf("min stake amount %s cannot exceed max initiative stake per member %s",
			op.MinStakeAmount, op.MaxInitiativeStakePerMember)
	}
	if op.MaxCompletionBonusStakeMultiple.IsNil() || op.MaxCompletionBonusStakeMultiple.IsNegative() {
		return fmt.Errorf("max completion bonus stake multiple cannot be negative: %s",
			op.MaxCompletionBonusStakeMultiple)
	}
	if !op.MaxInitiativeStakePerMember.IsPositive() {
		return fmt.Errorf("max initiative stake per member must be positive: %s", op.MaxInitiativeStakePerMember)
	}
	// Anti-collusion caps
	if !op.MaxInitiativeRewardsPerSeason.IsPositive() {
		return fmt.Errorf("max initiative rewards per season must be positive: %s", op.MaxInitiativeRewardsPerSeason)
	}
	if !op.LargeProjectBudgetThreshold.IsPositive() {
		return fmt.Errorf("large project budget threshold must be positive: %s", op.LargeProjectBudgetThreshold)
	}
	// Permissionless creation fees
	if op.ProjectCreationFee.IsNegative() {
		return fmt.Errorf("project creation fee cannot be negative: %s", op.ProjectCreationFee)
	}
	if op.InitiativeCreationFeeApprentice.IsNegative() {
		return fmt.Errorf("initiative creation fee (apprentice) cannot be negative: %s", op.InitiativeCreationFeeApprentice)
	}
	if op.InitiativeCreationFeeStandard.IsNegative() {
		return fmt.Errorf("initiative creation fee (standard) cannot be negative: %s", op.InitiativeCreationFeeStandard)
	}
	if op.TagCreationFee.IsNegative() {
		return fmt.Errorf("tag creation fee cannot be negative: %s", op.TagCreationFee)
	}
	// Sentinel reward pool validation
	if op.MaxSentinelRewardPool.IsNegative() {
		return fmt.Errorf("max sentinel reward pool cannot be negative: %s", op.MaxSentinelRewardPool)
	}
	if !op.MaxSentinelRewardPool.IsNil() && op.MaxSentinelRewardPool.GT(RoleRewardPoolCeiling()) {
		return fmt.Errorf("max sentinel reward pool exceeds ceiling %s: %s", RoleRewardPoolCeiling(), op.MaxSentinelRewardPool)
	}
	if op.SentinelRewardPoolOverflowBurnRatio.IsNegative() {
		return fmt.Errorf("sentinel reward pool overflow burn ratio cannot be negative: %s", op.SentinelRewardPoolOverflowBurnRatio)
	}
	if op.SentinelRewardPoolOverflowBurnRatio.GT(math.LegacyOneDec()) {
		return fmt.Errorf("sentinel reward pool overflow burn ratio cannot be greater than 1: %s", op.SentinelRewardPoolOverflowBurnRatio)
	}
	if op.SentinelRewardEpochBlocks == 0 {
		return fmt.Errorf("sentinel reward epoch blocks must be positive")
	}
	if op.MinSentinelAccuracy.IsNegative() || op.MinSentinelAccuracy.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min sentinel accuracy must be in [0,1]: %s", op.MinSentinelAccuracy)
	}
	if op.MinAppealRate.IsNegative() || op.MinAppealRate.GT(math.LegacyOneDec()) {
		return fmt.Errorf("min appeal rate must be in [0,1]: %s", op.MinAppealRate)
	}
	if err := validateMinAppealsForAccuracy(op.MinAppealsForAccuracy); err != nil {
		return err
	}
	if op.SentinelAccuracyWindowEpochs == 0 || op.SentinelAccuracyWindowEpochs > MaxSentinelAccuracyWindowEpochs {
		return fmt.Errorf("sentinel accuracy window epochs must be in [1,%d]: %d", MaxSentinelAccuracyWindowEpochs, op.SentinelAccuracyWindowEpochs)
	}
	if op.MaxDreamMintPerEpoch.IsNil() || op.MaxDreamMintPerEpoch.IsZero() || op.MaxDreamMintPerEpoch.IsNegative() {
		return fmt.Errorf("max_dream_mint_per_epoch must be positive")
	}
	// Proposal-time caps: see Params.Validate() for rationale.
	if !op.MaxProjectRequestedBudget.IsPositive() {
		return fmt.Errorf("max project requested budget must be positive: %s", op.MaxProjectRequestedBudget)
	}
	if !op.MaxProjectRequestedSpark.IsPositive() {
		return fmt.Errorf("max project requested spark must be positive: %s", op.MaxProjectRequestedSpark)
	}
	if op.ProposedProjectExpiryBlocks <= 0 {
		return fmt.Errorf("proposed project expiry blocks must be positive: %d", op.ProposedProjectExpiryBlocks)
	}
	return nil
}

// ApplyOperationalParams copies all operational fields from RepOperationalParams
// onto the full Params, preserving governance-only fields.
func (p Params) ApplyOperationalParams(op RepOperationalParams) Params {
	// Time
	p.EpochBlocks = op.EpochBlocks
	p.SeasonDurationEpochs = op.SeasonDurationEpochs
	// DREAM economics
	p.UnstakedDecayRate = op.UnstakedDecayRate
	p.StakedDecayRate = op.StakedDecayRate
	p.NewMemberDecayGraceEpochs = op.NewMemberDecayGraceEpochs
	p.TransferTaxRate = op.TransferTaxRate
	p.MaxTipAmount = op.MaxTipAmount
	p.MaxTipsSentPerEpoch = op.MaxTipsSentPerEpoch
	p.MaxGiftPerInvitee = op.MaxGiftPerInvitee
	p.GiftOnlyToInvitees = op.GiftOnlyToInvitees
	// Seasonal staking reward pool
	p.MaxStakingRewardsPerSeason = op.MaxStakingRewardsPerSeason
	p.StakingRewardYieldPerEpoch = op.StakingRewardYieldPerEpoch
	p.StakingPoolMintShare = op.StakingPoolMintShare
	p.StakingPoolCapBase = op.StakingPoolCapBase
	p.StakingPoolCapRate = op.StakingPoolCapRate
	// Treasury management
	p.MaxTreasuryBalance = op.MaxTreasuryBalance
	p.TreasuryFundsInterims = op.TreasuryFundsInterims
	p.TreasuryFundsRetroPgf = op.TreasuryFundsRetroPgf
	// Reputation
	// Review periods
	p.DefaultReviewPeriodEpochs = op.DefaultReviewPeriodEpochs
	p.DefaultChallengePeriodEpochs = op.DefaultChallengePeriodEpochs
	// Invitations
	p.MinInvitationStake = op.MinInvitationStake
	p.InvitationAccountabilityEpochs = op.InvitationAccountabilityEpochs
	p.ReferralRewardRate = op.ReferralRewardRate
	p.InvitationCostMultiplier = op.InvitationCostMultiplier
	// Challenges
	p.MinChallengeStake = op.MinChallengeStake
	p.ChallengerRewardRate = op.ChallengerRewardRate
	p.JurySize = op.JurySize
	p.JurySuperMajority = op.JurySuperMajority
	p.MinJurorReputation = op.MinJurorReputation
	// Interim compensation
	p.SimpleComplexityBudget = op.SimpleComplexityBudget
	p.StandardComplexityBudget = op.StandardComplexityBudget
	p.ComplexComplexityBudget = op.ComplexComplexityBudget
	p.ExpertComplexityBudget = op.ExpertComplexityBudget
	p.SoloExpertBonusRate = op.SoloExpertBonusRate
	p.InterimDeadlineEpochs = op.InterimDeadlineEpochs
	// Rate limits
	// Extended staking
	p.ProjectCompletionBonusRate = op.ProjectCompletionBonusRate
	p.MemberStakeRevenueShare = op.MemberStakeRevenueShare
	p.TagStakeRevenueShare = op.TagStakeRevenueShare
	p.MinStakeDurationSeconds = op.MinStakeDurationSeconds
	p.AllowSelfMemberStake = op.AllowSelfMemberStake
	// Challenge response deadline
	p.ChallengeResponseDeadlineEpochs = op.ChallengeResponseDeadlineEpochs
	// Recipient-side transfer limits
	p.MaxTransferReceivedPerEpoch = op.MaxTransferReceivedPerEpoch
	p.MaxTransferReceivedPerSeason = op.MaxTransferReceivedPerSeason
	// Content conviction staking
	p.ContentConvictionHalfLifeEpochs = op.ContentConvictionHalfLifeEpochs
	p.MaxContentStakePerMember = op.MaxContentStakePerMember
	p.MaxTotalContentStakePerMember = op.MaxTotalContentStakePerMember
	p.MaxAuthorBondPerContent = op.MaxAuthorBondPerContent
	p.AuthorBondSlashOnModeration = op.AuthorBondSlashOnModeration
	// Content challenge reward share
	p.ContentChallengeRewardShare = op.ContentChallengeRewardShare
	// Conviction propagation
	p.ConvictionPropagationRatio = op.ConvictionPropagationRatio
	// Tag anti-gaming
	p.MaxTagsPerInitiative = op.MaxTagsPerInitiative
	// Anti-gaming
	p.ReputationDecayRate = op.ReputationDecayRate
	p.MaxConvictionSharePerMember = op.MaxConvictionSharePerMember
	p.MaxReputationGainPerEpoch = op.MaxReputationGainPerEpoch
	p.AbandonedJurySeatPenalty = op.AbandonedJurySeatPenalty
	p.JurorRewardRate = op.JurorRewardRate
	p.MinJurorReward = op.MinJurorReward
	p.MinJurorSelectionWeight = op.MinJurorSelectionWeight
	p.MinJurySeatingsForWeighting = op.MinJurySeatingsForWeighting
	p.InitiativeCompletionBonusRate = op.InitiativeCompletionBonusRate
	p.MaxCompletionBonusStakeMultiple = op.MaxCompletionBonusStakeMultiple
	p.JuryAcceptanceWindowRatio = op.JuryAcceptanceWindowRatio
	p.MaxJuryRedraws = op.MaxJuryRedraws
	p.ReviewerBondReserveRate = op.ReviewerBondReserveRate
	p.ReviewFeeRate = op.ReviewFeeRate
	p.MaxReviewRounds = op.MaxReviewRounds
	// Reviewer bonded-role policy. The caller writes these through to the
	// BondedRoleConfig after the merge (SyncReviewerBondedRoleConfig); merging
	// here alone would change the params without changing what BondRole enforces.
	p.MinReviewerBond = op.MinReviewerBond
	p.ReviewerDemotionThreshold = op.ReviewerDemotionThreshold
	p.MinReviewerTrustLevel = op.MinReviewerTrustLevel
	p.MinReviewerRepTier = op.MinReviewerRepTier
	p.MinReviewerAgeBlocks = op.MinReviewerAgeBlocks
	p.ReviewerDemotionCooldown = op.ReviewerDemotionCooldown
	p.ReviewerUnbondCooldown = op.ReviewerUnbondCooldown
	// Anti-whale staking cap
	p.MaxInitiativeStakePerMember = op.MaxInitiativeStakePerMember
	p.MinStakeAmount = op.MinStakeAmount
	p.MaxInterimRewardsPerSeason = op.MaxInterimRewardsPerSeason
	// Anti-collusion caps
	p.MaxInitiativeRewardsPerSeason = op.MaxInitiativeRewardsPerSeason
	p.LargeProjectBudgetThreshold = op.LargeProjectBudgetThreshold
	// Permissionless creation fees
	p.ProjectCreationFee = op.ProjectCreationFee
	p.InitiativeCreationFeeApprentice = op.InitiativeCreationFeeApprentice
	p.InitiativeCreationFeeStandard = op.InitiativeCreationFeeStandard
	p.TagCreationFee = op.TagCreationFee
	// Sentinel SPARK reward pool
	p.MaxSentinelRewardPool = op.MaxSentinelRewardPool
	p.MaxReviewerRewardPool = op.MaxReviewerRewardPool
	p.ReviewerRewardPoolOverflowBurnRatio = op.ReviewerRewardPoolOverflowBurnRatio
	p.ReviewerRewardEpochBlocks = op.ReviewerRewardEpochBlocks
	p.MinReviewerAccuracy = op.MinReviewerAccuracy
	p.ReviewerAccuracyWindowEpochs = op.ReviewerAccuracyWindowEpochs
	p.RoleRewardInflationShare = op.RoleRewardInflationShare
	p.MaxCuratorRewardPool = op.MaxCuratorRewardPool
	p.CuratorRewardPoolOverflowBurnRatio = op.CuratorRewardPoolOverflowBurnRatio
	p.CuratorRewardEpochBlocks = op.CuratorRewardEpochBlocks
	p.MinCuratorAccuracy = op.MinCuratorAccuracy
	p.CuratorAccuracyWindowEpochs = op.CuratorAccuracyWindowEpochs
	p.MaxVerifierRewardPool = op.MaxVerifierRewardPool
	p.VerifierRewardPoolOverflowBurnRatio = op.VerifierRewardPoolOverflowBurnRatio
	p.VerifierRewardEpochBlocks = op.VerifierRewardEpochBlocks
	p.MinVerifierAccuracy = op.MinVerifierAccuracy
	p.VerifierAccuracyWindowEpochs = op.VerifierAccuracyWindowEpochs
	p.MinEpochVerifications = op.MinEpochVerifications
	p.VerifierDreamReward = op.VerifierDreamReward
	p.MaxVerifierDreamMintPerEpoch = op.MaxVerifierDreamMintPerEpoch
	p.ReviewRequiredAboveBudget = op.ReviewRequiredAboveBudget
	p.ReviewBountyReclaimDelay = op.ReviewBountyReclaimDelay
	p.PermissionlessMinReviewBountyRate = op.PermissionlessMinReviewBountyRate
	p.InitiativeBountyMaxBudgetRatio = op.InitiativeBountyMaxBudgetRatio
	p.MaxInitiativeBountyPerFunderEpoch = op.MaxInitiativeBountyPerFunderEpoch
	p.MinInitiativeBountyContribution = op.MinInitiativeBountyContribution
	p.MaxInitiativeBountyContributions = op.MaxInitiativeBountyContributions
	p.InitiativeBountyReclaimDelay = op.InitiativeBountyReclaimDelay
	p.MinInitiativeSponsorship = op.MinInitiativeSponsorship
	p.SentinelRewardPoolOverflowBurnRatio = op.SentinelRewardPoolOverflowBurnRatio
	p.SentinelRewardEpochBlocks = op.SentinelRewardEpochBlocks
	p.MinSentinelAccuracy = op.MinSentinelAccuracy
	p.MinAppealsForAccuracy = op.MinAppealsForAccuracy
	p.MinEpochActivityForReward = op.MinEpochActivityForReward
	p.MinAppealRate = op.MinAppealRate
	p.SentinelAccuracyWindowEpochs = op.SentinelAccuracyWindowEpochs
	// Per-member active work caps
	p.MaxActiveInitiativesPerMember = op.MaxActiveInitiativesPerMember
	p.MaxActiveInterimsPerMember = op.MaxActiveInterimsPerMember
	// DREAM emission cap
	p.MaxDreamMintPerEpoch = op.MaxDreamMintPerEpoch
	// Proposal-time hard caps and PROPOSED-project expiry
	p.MaxProjectRequestedBudget = op.MaxProjectRequestedBudget
	p.MaxProjectRequestedSpark = op.MaxProjectRequestedSpark
	p.ProposedProjectExpiryBlocks = op.ProposedProjectExpiryBlocks
	return p
}

// ExtractOperationalParams extracts the operational fields from Params into RepOperationalParams.
func (p Params) ExtractOperationalParams() RepOperationalParams {
	return RepOperationalParams{
		// Time
		EpochBlocks:          p.EpochBlocks,
		SeasonDurationEpochs: p.SeasonDurationEpochs,
		// DREAM economics
		UnstakedDecayRate:         p.UnstakedDecayRate,
		StakedDecayRate:           p.StakedDecayRate,
		NewMemberDecayGraceEpochs: p.NewMemberDecayGraceEpochs,
		TransferTaxRate:           p.TransferTaxRate,
		MaxTipAmount:              p.MaxTipAmount,
		MaxTipsSentPerEpoch:       p.MaxTipsSentPerEpoch,
		MaxGiftPerInvitee:         p.MaxGiftPerInvitee,
		GiftOnlyToInvitees:        p.GiftOnlyToInvitees,
		// Seasonal staking reward pool
		MaxStakingRewardsPerSeason: p.MaxStakingRewardsPerSeason,
		StakingRewardYieldPerEpoch: p.StakingRewardYieldPerEpoch,
		StakingPoolMintShare:       p.StakingPoolMintShare,
		StakingPoolCapBase:         p.StakingPoolCapBase,
		StakingPoolCapRate:         p.StakingPoolCapRate,
		// Treasury management
		MaxTreasuryBalance:    p.MaxTreasuryBalance,
		TreasuryFundsInterims: p.TreasuryFundsInterims,
		TreasuryFundsRetroPgf: p.TreasuryFundsRetroPgf,
		// Reputation
		// Review periods
		DefaultReviewPeriodEpochs:    p.DefaultReviewPeriodEpochs,
		DefaultChallengePeriodEpochs: p.DefaultChallengePeriodEpochs,
		// Invitations
		MinInvitationStake:             p.MinInvitationStake,
		InvitationAccountabilityEpochs: p.InvitationAccountabilityEpochs,
		ReferralRewardRate:             p.ReferralRewardRate,
		InvitationCostMultiplier:       p.InvitationCostMultiplier,
		// Challenges
		MinChallengeStake:    p.MinChallengeStake,
		ChallengerRewardRate: p.ChallengerRewardRate,
		JurySize:             p.JurySize,
		JurySuperMajority:    p.JurySuperMajority,
		MinJurorReputation:   p.MinJurorReputation,
		// Interim compensation
		SimpleComplexityBudget:   p.SimpleComplexityBudget,
		StandardComplexityBudget: p.StandardComplexityBudget,
		ComplexComplexityBudget:  p.ComplexComplexityBudget,
		ExpertComplexityBudget:   p.ExpertComplexityBudget,
		SoloExpertBonusRate:      p.SoloExpertBonusRate,
		InterimDeadlineEpochs:    p.InterimDeadlineEpochs,
		// Rate limits
		// Extended staking
		ProjectCompletionBonusRate: p.ProjectCompletionBonusRate,
		MemberStakeRevenueShare:    p.MemberStakeRevenueShare,
		TagStakeRevenueShare:       p.TagStakeRevenueShare,
		MinStakeDurationSeconds:    p.MinStakeDurationSeconds,
		AllowSelfMemberStake:       p.AllowSelfMemberStake,
		// Challenge response deadline
		ChallengeResponseDeadlineEpochs: p.ChallengeResponseDeadlineEpochs,
		// Recipient-side transfer limits
		MaxTransferReceivedPerEpoch:  p.MaxTransferReceivedPerEpoch,
		MaxTransferReceivedPerSeason: p.MaxTransferReceivedPerSeason,
		// Content conviction staking
		ContentConvictionHalfLifeEpochs: p.ContentConvictionHalfLifeEpochs,
		MaxContentStakePerMember:        p.MaxContentStakePerMember,
		MaxTotalContentStakePerMember:   p.MaxTotalContentStakePerMember,
		MaxAuthorBondPerContent:         p.MaxAuthorBondPerContent,
		AuthorBondSlashOnModeration:     p.AuthorBondSlashOnModeration,
		// Content challenge reward share
		ContentChallengeRewardShare: p.ContentChallengeRewardShare,
		// Conviction propagation
		ConvictionPropagationRatio: p.ConvictionPropagationRatio,
		// Tag anti-gaming
		MaxTagsPerInitiative: p.MaxTagsPerInitiative,
		// Anti-gaming
		ReputationDecayRate:             p.ReputationDecayRate,
		MaxConvictionSharePerMember:     p.MaxConvictionSharePerMember,
		MaxReputationGainPerEpoch:       p.MaxReputationGainPerEpoch,
		AbandonedJurySeatPenalty:        p.AbandonedJurySeatPenalty,
		JurorRewardRate:                 p.JurorRewardRate,
		MinJurorReward:                  p.MinJurorReward,
		MinJurorSelectionWeight:         p.MinJurorSelectionWeight,
		MinJurySeatingsForWeighting:     p.MinJurySeatingsForWeighting,
		InitiativeCompletionBonusRate:   p.InitiativeCompletionBonusRate,
		MaxCompletionBonusStakeMultiple: p.MaxCompletionBonusStakeMultiple,
		JuryAcceptanceWindowRatio:       p.JuryAcceptanceWindowRatio,
		MaxJuryRedraws:                  p.MaxJuryRedraws,
		ReviewerBondReserveRate:         p.ReviewerBondReserveRate,
		ReviewFeeRate:                   p.ReviewFeeRate,
		MaxReviewRounds:                 p.MaxReviewRounds,
		MinReviewerBond:                 p.MinReviewerBond,
		ReviewerDemotionThreshold:       p.ReviewerDemotionThreshold,
		MinReviewerTrustLevel:           p.MinReviewerTrustLevel,
		MinReviewerRepTier:              p.MinReviewerRepTier,
		MinReviewerAgeBlocks:            p.MinReviewerAgeBlocks,
		ReviewerDemotionCooldown:        p.ReviewerDemotionCooldown,
		ReviewerUnbondCooldown:          p.ReviewerUnbondCooldown,
		// Anti-whale staking cap
		MaxInitiativeStakePerMember: p.MaxInitiativeStakePerMember,
		MinStakeAmount:              p.MinStakeAmount,
		MaxInterimRewardsPerSeason:  p.MaxInterimRewardsPerSeason,
		// Anti-collusion caps
		MaxInitiativeRewardsPerSeason: p.MaxInitiativeRewardsPerSeason,
		LargeProjectBudgetThreshold:   p.LargeProjectBudgetThreshold,
		// Permissionless creation fees
		ProjectCreationFee:              p.ProjectCreationFee,
		InitiativeCreationFeeApprentice: p.InitiativeCreationFeeApprentice,
		InitiativeCreationFeeStandard:   p.InitiativeCreationFeeStandard,
		TagCreationFee:                  p.TagCreationFee,
		// Sentinel SPARK reward pool
		MaxSentinelRewardPool:               p.MaxSentinelRewardPool,
		SentinelRewardPoolOverflowBurnRatio: p.SentinelRewardPoolOverflowBurnRatio,
		MaxReviewerRewardPool:               p.MaxReviewerRewardPool,
		ReviewerRewardPoolOverflowBurnRatio: p.ReviewerRewardPoolOverflowBurnRatio,
		ReviewerRewardEpochBlocks:           p.ReviewerRewardEpochBlocks,
		MinReviewerAccuracy:                 p.MinReviewerAccuracy,
		ReviewerAccuracyWindowEpochs:        p.ReviewerAccuracyWindowEpochs,
		RoleRewardInflationShare:            p.RoleRewardInflationShare,
		MaxCuratorRewardPool:                p.MaxCuratorRewardPool,
		CuratorRewardPoolOverflowBurnRatio:  p.CuratorRewardPoolOverflowBurnRatio,
		CuratorRewardEpochBlocks:            p.CuratorRewardEpochBlocks,
		MinCuratorAccuracy:                  p.MinCuratorAccuracy,
		CuratorAccuracyWindowEpochs:         p.CuratorAccuracyWindowEpochs,
		MaxVerifierRewardPool:               p.MaxVerifierRewardPool,
		VerifierRewardPoolOverflowBurnRatio: p.VerifierRewardPoolOverflowBurnRatio,
		VerifierRewardEpochBlocks:           p.VerifierRewardEpochBlocks,
		MinVerifierAccuracy:                 p.MinVerifierAccuracy,
		VerifierAccuracyWindowEpochs:        p.VerifierAccuracyWindowEpochs,
		MinEpochVerifications:               p.MinEpochVerifications,
		VerifierDreamReward:                 p.VerifierDreamReward,
		MaxVerifierDreamMintPerEpoch:        p.MaxVerifierDreamMintPerEpoch,
		ReviewRequiredAboveBudget:           p.ReviewRequiredAboveBudget,
		ReviewBountyReclaimDelay:            p.ReviewBountyReclaimDelay,
		PermissionlessMinReviewBountyRate:   p.PermissionlessMinReviewBountyRate,
		InitiativeBountyMaxBudgetRatio:      p.InitiativeBountyMaxBudgetRatio,
		MaxInitiativeBountyPerFunderEpoch:   p.MaxInitiativeBountyPerFunderEpoch,
		MinInitiativeBountyContribution:     p.MinInitiativeBountyContribution,
		MaxInitiativeBountyContributions:    p.MaxInitiativeBountyContributions,
		InitiativeBountyReclaimDelay:        p.InitiativeBountyReclaimDelay,
		MinInitiativeSponsorship:            p.MinInitiativeSponsorship,
		SentinelRewardEpochBlocks:           p.SentinelRewardEpochBlocks,
		MinSentinelAccuracy:                 p.MinSentinelAccuracy,
		MinAppealsForAccuracy:               p.MinAppealsForAccuracy,
		MinEpochActivityForReward:           p.MinEpochActivityForReward,
		MinAppealRate:                       p.MinAppealRate,
		SentinelAccuracyWindowEpochs:        p.SentinelAccuracyWindowEpochs,
		// Per-member active work caps
		MaxActiveInitiativesPerMember: p.MaxActiveInitiativesPerMember,
		MaxActiveInterimsPerMember:    p.MaxActiveInterimsPerMember,
		// DREAM emission cap
		MaxDreamMintPerEpoch: p.MaxDreamMintPerEpoch,
		// Proposal-time hard caps and PROPOSED-project expiry
		MaxProjectRequestedBudget:   p.MaxProjectRequestedBudget,
		MaxProjectRequestedSpark:    p.MaxProjectRequestedSpark,
		ProposedProjectExpiryBlocks: p.ProposedProjectExpiryBlocks,
	}
}

// ReviewerBondPolicy is the reviewer bonded-role config as it lives in params:
// the seven fields Params and RepOperationalParams both carry and that
// SyncReviewerBondedRoleConfig projects onto the BondedRoleConfig for
// ROLE_TYPE_INITIATIVE_REVIEWER. Grouping them keeps the validator and the
// write-through reading from one shape instead of seven positional arguments,
// three of which are adjacent int64s.
type ReviewerBondPolicy struct {
	MinBond           math.Int
	DemotionThreshold math.Int
	MinTrustLevel     string
	MinRepTier        uint64
	MinAgeBlocks      int64
	DemotionCooldown  int64
	UnbondCooldown    int64
}

// ReviewerBondPolicy returns the reviewer bonded-role fields.
func (p Params) ReviewerBondPolicy() ReviewerBondPolicy {
	return ReviewerBondPolicy{
		MinBond:           p.MinReviewerBond,
		DemotionThreshold: p.ReviewerDemotionThreshold,
		MinTrustLevel:     p.MinReviewerTrustLevel,
		MinRepTier:        p.MinReviewerRepTier,
		MinAgeBlocks:      p.MinReviewerAgeBlocks,
		DemotionCooldown:  p.ReviewerDemotionCooldown,
		UnbondCooldown:    p.ReviewerUnbondCooldown,
	}
}

// ReviewerBondPolicy returns the reviewer bonded-role fields.
func (op RepOperationalParams) ReviewerBondPolicy() ReviewerBondPolicy {
	return ReviewerBondPolicy{
		MinBond:           op.MinReviewerBond,
		DemotionThreshold: op.ReviewerDemotionThreshold,
		MinTrustLevel:     op.MinReviewerTrustLevel,
		MinRepTier:        op.MinReviewerRepTier,
		MinAgeBlocks:      op.MinReviewerAgeBlocks,
		DemotionCooldown:  op.ReviewerDemotionCooldown,
		UnbondCooldown:    op.ReviewerUnbondCooldown,
	}
}

// Validate checks the reviewer bonded-role fields shared by Params and
// RepOperationalParams.
//
// Every field is required and fully constrained here, because the write-through
// to the BondedRoleConfig is a straight projection: whatever survives this is
// what BondRole enforces, with no defaulting in between. A field left to its
// zero value would otherwise be indistinguishable from a deliberate zero and
// would quietly loosen the role.
func (rp ReviewerBondPolicy) Validate() error {
	if rp.MinBond.IsNil() || rp.MinBond.IsNegative() {
		return fmt.Errorf("min reviewer bond must be non-negative: %s", rp.MinBond)
	}
	if rp.DemotionThreshold.IsNil() || rp.DemotionThreshold.IsNegative() {
		return fmt.Errorf("reviewer demotion threshold must be non-negative: %s", rp.DemotionThreshold)
	}
	// A threshold above the floor would demote every reviewer the moment they
	// bonded the minimum, emptying the roster on the next sweep.
	if rp.DemotionThreshold.GT(rp.MinBond) {
		return fmt.Errorf("reviewer demotion threshold %s must not exceed min reviewer bond %s", rp.DemotionThreshold, rp.MinBond)
	}
	// Unlike the sentinel and curator, an empty trust level is rejected rather
	// than read as "no gate". BondRole skips the check entirely on an empty
	// string, so omission would open the one role whose approvals mint DREAM.
	// An ungated reviewer roster is still expressible -- as TRUST_LEVEL_NEW --
	// it just has to be said out loud.
	if rp.MinTrustLevel == "" {
		return fmt.Errorf("min reviewer trust level must be set (use TRUST_LEVEL_NEW for no gate)")
	}
	if _, ok := TrustLevel_value[rp.MinTrustLevel]; !ok {
		return fmt.Errorf("invalid min reviewer trust level: %s", rp.MinTrustLevel)
	}
	if rp.MinRepTier > 5 {
		return fmt.Errorf("min reviewer rep tier must be 0-5: %d", rp.MinRepTier)
	}
	if rp.MinAgeBlocks < 0 {
		return fmt.Errorf("min reviewer age blocks must be non-negative: %d", rp.MinAgeBlocks)
	}
	if rp.DemotionCooldown < 0 {
		return fmt.Errorf("reviewer demotion cooldown must be non-negative: %d", rp.DemotionCooldown)
	}
	if rp.UnbondCooldown < 0 {
		return fmt.Errorf("reviewer unbond cooldown must be non-negative: %d", rp.UnbondCooldown)
	}
	return nil
}

// validateTransferLimits checks the member-to-member DREAM transfer caps. Each
// must be positive: a zero cap would silently disable its channel rather than
// throttle it, and a nil one reads as zero.
func validateTransferLimits(maxTip, maxTipsSent, maxGiftPerInvitee, receivedEpoch, receivedSeason math.Int) error {
	for _, c := range []struct {
		name string
		v    math.Int
	}{
		{"max tip amount", maxTip},
		{"max tips sent per epoch", maxTipsSent},
		{"max gift per invitee", maxGiftPerInvitee},
		{"max transfer received per epoch", receivedEpoch},
		{"max transfer received per season", receivedSeason},
	} {
		if c.v.IsNil() || !c.v.IsPositive() {
			return fmt.Errorf("%s must be positive: %s", c.name, c.v)
		}
	}
	if maxTip.GT(maxTipsSent) {
		return fmt.Errorf("max tip amount %s exceeds max tips sent per epoch %s", maxTip, maxTipsSent)
	}
	if receivedEpoch.GT(receivedSeason) {
		return fmt.Errorf("max transfer received per epoch %s exceeds the per-season limit %s", receivedEpoch, receivedSeason)
	}
	return nil
}

// validateInitiativeBountyParams checks the initiative bounty caps. A zero
// budget ratio is allowed and disables funding.
func validateInitiativeBountyParams(ratio math.LegacyDec, perFunderEpoch, minContribution math.Int, maxContributions uint32) error {
	if ratio.IsNil() || ratio.IsNegative() {
		return fmt.Errorf("initiative bounty max budget ratio must be non-negative: %s", ratio)
	}
	if perFunderEpoch.IsNil() || perFunderEpoch.IsNegative() {
		return fmt.Errorf("max initiative bounty per funder epoch must be non-negative: %s", perFunderEpoch)
	}
	if minContribution.IsNil() || !minContribution.IsPositive() {
		return fmt.Errorf("min initiative bounty contribution must be positive: %s", minContribution)
	}
	if maxContributions == 0 {
		return fmt.Errorf("max initiative bounty contributions must be positive")
	}
	return nil
}

// validateMinAppealsForAccuracy requires at least one decided verdict before
// an accuracy rate counts. The sentinel, reviewer and curator reward
// distributions divide upheld verdicts by decided ones; at zero a holder with
// nothing decided would pass the sample gate and divide by zero.
func validateMinAppealsForAccuracy(minAppeals uint64) error {
	if minAppeals == 0 {
		return fmt.Errorf("min appeals for accuracy must be at least 1")
	}
	return nil
}

// DefaultMinInitiativeSponsorship is the smallest SPARK amount one
// MsgSponsorInitiative may escrow: 1 SPARK, in base units of the bond denom.
var DefaultMinInitiativeSponsorship = math.NewInt(1000000)

// validateMinInitiativeSponsorship checks the sponsorship floor. Zero, or
// unset on a record from before the param existed, disables sponsorship.
func validateMinInitiativeSponsorship(minSponsorship math.Int) error {
	if !minSponsorship.IsNil() && minSponsorship.IsNegative() {
		return fmt.Errorf("min initiative sponsorship must be non-negative: %s", minSponsorship)
	}
	return nil
}

// TierMaxSpark returns the treasury SPARK cap of an initiative tier, zero
// for an unknown tier or an unset cap.
func (p Params) TierMaxSpark(tier InitiativeTier) math.Int {
	var cfg TierConfig
	switch tier {
	case InitiativeTier_INITIATIVE_TIER_APPRENTICE:
		cfg = p.ApprenticeTier
	case InitiativeTier_INITIATIVE_TIER_STANDARD:
		cfg = p.StandardTier
	case InitiativeTier_INITIATIVE_TIER_EXPERT:
		cfg = p.ExpertTier
	case InitiativeTier_INITIATIVE_TIER_EPIC:
		cfg = p.EpicTier
	}
	if cfg.MaxSpark.IsNil() || cfg.MaxSpark.IsNegative() {
		return math.ZeroInt()
	}
	return cfg.MaxSpark
}

// migrationTimings groups the build-tag dependent windows of the member key
// migration. Seconds except zkKeyActivationEpochs (rep epochs) and
// revealMinBlocks (blocks).
type migrationTimings struct {
	keyDelay              int64
	recoveryDelay         int64
	councilDelay          int64
	acceptWindow          int64
	cooldown              int64
	keyWindow             int64
	recoveryChangeDelay   int64
	revealMinBlocks       int64
	commitTTL             int64
	zkKeyActivationEpochs int64
	// objectionEscalationWindow: seconds x/gov has to decide an escalated
	// migration objection (MigrationObjectionEscalationWindow).
	objectionEscalationWindow int64
}

// productionMigrationTimings are the plan's defaults: 7d key delay, 2d
// recovery delay, 7d council delay, 7d accept window, 30d cooldown, 365d
// rolling window, 30d commitment change delay, 20-block seal age, 7d seal
// TTL, 14-epoch ZK key activation delay.
//
// The council delay is the objection window only, not the whole notice
// period: a MsgForceMigration reaches the chain through a Commons HR
// committee proposal that first waits out that committee's min execution
// period (7 days on mainnet), in public and open to a Supervisory Board
// veto. It stays at least as long as the recovery delay (Params.Validate):
// off-chain evidence judged by a committee is weaker proof than a
// pre-committed recovery code.
func productionMigrationTimings() migrationTimings { //nolint:unused // used by the mainnet, testnet and devnet builds (params_vals_*.go)
	const day = int64(86400)
	return migrationTimings{
		keyDelay:              7 * day,
		recoveryDelay:         2 * day,
		councilDelay:          7 * day,
		acceptWindow:          7 * day,
		cooldown:              30 * day,
		keyWindow:             365 * day,
		recoveryChangeDelay:   30 * day,
		revealMinBlocks:       20,
		commitTTL:             7 * day,
		zkKeyActivationEpochs: 14,

		objectionEscalationWindow: 30 * day,
	}
}

// validateMigrationParams checks the member key migration parameters.
func (p Params) validateMigrationParams() error {
	for name, v := range map[string]int64{
		"key_migration_delay":        p.KeyMigrationDelay,
		"recovery_migration_delay":   p.RecoveryMigrationDelay,
		"council_migration_delay":    p.CouncilMigrationDelay,
		"migration_accept_window":    p.MigrationAcceptWindow,
		"migration_cooldown":         p.MigrationCooldown,
		"key_migration_window":       p.KeyMigrationWindow,
		"recovery_change_delay":      p.RecoveryChangeDelay,
		"recovery_reveal_min_blocks": p.RecoveryRevealMinBlocks,
		"recovery_commit_ttl":        p.RecoveryCommitTtl,
	} {
		if v < 0 {
			return fmt.Errorf("%s cannot be negative: %d", name, v)
		}
	}
	if p.MigrationAcceptWindow == 0 {
		return fmt.Errorf("migration_accept_window must be positive")
	}
	if p.RecoveryCommitTtl == 0 {
		return fmt.Errorf("recovery_commit_ttl must be positive")
	}
	if p.MaxKeyMigrationsPerWindow == 0 {
		return fmt.Errorf("max_key_migrations_per_window must be positive")
	}
	// The window cap has to mean something on top of the cooldown.
	if p.KeyMigrationWindow < 2*p.MigrationCooldown {
		return fmt.Errorf("key_migration_window (%d) must be at least 2 * migration_cooldown (%d)", p.KeyMigrationWindow, p.MigrationCooldown)
	}
	// The council delay is the only window in which the old address can
	// object to a committee move (MsgObjectMigration needs an ACCEPTED
	// migration), so it can never be zero, and a move decided on off-chain
	// evidence must not finalize faster than one backed by a recovery code.
	if p.CouncilMigrationDelay == 0 {
		return fmt.Errorf("council_migration_delay must be positive")
	}
	if p.CouncilMigrationDelay < p.RecoveryMigrationDelay {
		return fmt.Errorf("council_migration_delay (%d) must be at least recovery_migration_delay (%d)", p.CouncilMigrationDelay, p.RecoveryMigrationDelay)
	}
	// The recovery path must never be a faster key path for whoever holds
	// the key: a commitment set today must take longer to become active than
	// a key migration takes to finalize.
	if p.RecoveryChangeDelay <= p.KeyMigrationDelay {
		return fmt.Errorf("recovery_change_delay (%d) must exceed key_migration_delay (%d)", p.RecoveryChangeDelay, p.KeyMigrationDelay)
	}
	if p.RecoveryCommitDeposit.IsNil() || p.RecoveryCommitDeposit.IsNegative() {
		return fmt.Errorf("recovery_commit_deposit cannot be negative")
	}
	if p.MigrationObjectionBond.IsNil() || p.MigrationObjectionBond.IsNegative() {
		return fmt.Errorf("migration_objection_bond cannot be negative")
	}
	if p.ZkKeyActivationDelay <= 0 {
		return fmt.Errorf("zk_key_activation_delay must be positive: %d", p.ZkKeyActivationDelay)
	}
	if err := p.validateZkKeyDelayCoversAnonymousActionWindow(); err != nil {
		return err
	}
	if p.TagBudgetAwarderEpochCapBps > 10000 {
		return fmt.Errorf("tag_budget_awarder_epoch_cap_bps must be at most 10000 (0 = default %d): %d",
			DefaultTagBudgetAwarderEpochCapBps, p.TagBudgetAwarderEpochCapBps)
	}
	if p.BudgetReviewThreshold.IsNil() || p.BudgetReviewThreshold.IsNegative() {
		return fmt.Errorf("budget_review_threshold cannot be negative: %s", p.BudgetReviewThreshold)
	}
	if p.MaxProposedProjectsPerCreator == 0 {
		return fmt.Errorf("max_proposed_projects_per_creator must be positive")
	}
	if err := validateInterimDeadlineEpochs(p.InterimDeadlineEpochs, p.EpochBlocks); err != nil {
		return err
	}
	if !p.SparkConvictionWeight.IsNil() && p.SparkConvictionWeight.IsNegative() {
		return fmt.Errorf("spark_conviction_weight cannot be negative: %s", p.SparkConvictionWeight)
	}
	if !p.MaxSessionSparkReward.IsNil() && p.MaxSessionSparkReward.IsNegative() {
		return fmt.Errorf("max_session_spark_reward cannot be negative: %s", p.MaxSessionSparkReward)
	}
	if !p.MaxSessionStakeAmount.IsNil() && p.MaxSessionStakeAmount.IsNegative() {
		return fmt.Errorf("max_session_stake_amount cannot be negative: %s", p.MaxSessionStakeAmount)
	}
	if p.PostCompletionAuditBps > 10000 {
		return fmt.Errorf("post_completion_audit_bps must be at most 10000: %d", p.PostCompletionAuditBps)
	}
	return nil
}

// TagBudgetAwarderEpochCapBpsOrDefault returns the per-awarder epoch cap,
// with 0 meaning the default (25%).
func (p Params) TagBudgetAwarderEpochCapBpsOrDefault() uint64 {
	if p.TagBudgetAwarderEpochCapBps == 0 {
		return DefaultTagBudgetAwarderEpochCapBps
	}
	return p.TagBudgetAwarderEpochCapBps
}

// MaxAnonymousActionWindow is the longest window any module may give an
// anonymous "once per item" action proven against the live member tree
// (today only x/federation's arbiter vote, arbiter_resolution_window). Zero
// means no bound (the test build).
//
// Why: a member who replaces their ZK key gets a fresh nullifier when the
// new key activates, zk_key_activation_delay epochs later. If an item's
// window is still open then, the member acts on it twice. The delay covers
// every such window, so the second action is impossible; key changes are
// also once per season. Council secret ballots do not need this: they vote
// against a snapshot taken when the ballot opens. x/federation refuses an
// arbiter window above this value; Validate below refuses a delay under it.
var MaxAnonymousActionWindow = getMaxAnonymousActionWindow()

// assumedBlockSeconds converts the epoch-denominated delay to wall time.
// Blocks are targeted at 6 s; a slower chain only lengthens the delay.
const assumedBlockSeconds = 6

// ZkKeyActivationDelayDuration is the delay as wall time at the targeted
// block time.
func (p Params) ZkKeyActivationDelayDuration() time.Duration {
	if p.ZkKeyActivationDelay <= 0 || p.EpochBlocks <= 0 ||
		p.ZkKeyActivationDelay > 1<<31 || p.EpochBlocks > 1<<31 {
		return 0
	}
	return time.Duration(p.ZkKeyActivationDelay*p.EpochBlocks*assumedBlockSeconds) * time.Second
}

func (p Params) validateZkKeyDelayCoversAnonymousActionWindow() error {
	if MaxAnonymousActionWindow == 0 {
		return nil
	}
	if d := p.ZkKeyActivationDelayDuration(); d < MaxAnonymousActionWindow {
		return fmt.Errorf("zk_key_activation_delay * epoch_blocks (%d * %d blocks = %s at %ds blocks) must cover the anonymous action window %s",
			p.ZkKeyActivationDelay, p.EpochBlocks, d, assumedBlockSeconds, MaxAnonymousActionWindow)
	}
	return nil
}

// JuryBeaconWaitEpochs is the number of shield epochs a queued jury draw
// waits for its beacon value before DrawPendingJuries falls back to the
// block-hash seed (JuryBeaconWaitBlocks = JuryBeaconWaitEpochs x the shield
// epoch interval). Compiled per build, see params_vals_*.go.
var JuryBeaconWaitEpochs = getJuryBeaconWaitEpochs()

// JuryBeaconWaitBlocks converts JuryBeaconWaitEpochs to blocks for the given
// shield epoch interval; never below one epoch's worth of blocks.
func JuryBeaconWaitBlocks(epochInterval uint64) int64 {
	if epochInterval == 0 {
		epochInterval = 1
	}
	return commontypes.Saturate[int64](JuryBeaconWaitEpochs * epochInterval)
}
