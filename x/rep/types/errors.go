package types

// DONTCOVER

import (
	"cosmossdk.io/errors"
)

// x/rep module sentinel errors
var (
	ErrInvalidSigner = errors.Register(ModuleName, 1100, "expected gov account as only signer for proposal message")

	// DREAM token errors
	ErrInvalidAmount          = errors.Register(ModuleName, 1101, "invalid amount")
	ErrMemberNotFound         = errors.Register(ModuleName, 1102, "member not found")
	ErrInsufficientBalance    = errors.Register(ModuleName, 1103, "insufficient balance")
	ErrInsufficientStake      = errors.Register(ModuleName, 1104, "insufficient staked DREAM")
	ErrCannotTransferToSelf   = errors.Register(ModuleName, 1105, "cannot transfer to self")
	ErrInvalidTransferPurpose = errors.Register(ModuleName, 1106, "invalid transfer purpose")
	ErrExceedsMaxTipAmount    = errors.Register(ModuleName, 1107, "exceeds maximum tip amount")
	ErrExceedsMaxTipsPerEpoch = errors.Register(ModuleName, 1108, "exceeds maximum DREAM tipped per epoch")
	ErrRecipientNotActive     = errors.Register(ModuleName, 1109, "recipient is not active")
	ErrExceedsGiftAllowance   = errors.Register(ModuleName, 1110, "exceeds lifetime gift allowance for this invitee")
	ErrGiftOnlyToInvitees     = errors.Register(ModuleName, 1111, "gifts only allowed to invitees")
	// The recipient-side cap: what one account may take in through tips and
	// initiative bounty payouts per epoch and per season.
	ErrExceedsTransferReceiveLimit  = errors.Register(ModuleName, 1112, "recipient has reached their transfer receive limit")
	ErrExceedsInitiativeBountyLimit = errors.Register(ModuleName, 1113, "exceeds initiative bounty limit")

	// Invitation errors
	ErrNoInvitationCredits       = errors.Register(ModuleName, 1201, "no invitation credits available")
	ErrMemberAlreadyExists       = errors.Register(ModuleName, 1202, "member already exists")
	ErrInvitationAlreadyExists   = errors.Register(ModuleName, 1203, "invitation already exists for this address")
	ErrInvitationNotFound        = errors.Register(ModuleName, 1204, "invitation not found")
	ErrInvitationNotPending      = errors.Register(ModuleName, 1205, "invitation is not pending")
	ErrInviteeAddressMismatch    = errors.Register(ModuleName, 1206, "invitee address does not match invitation")
	ErrNotMember                 = errors.Register(ModuleName, 1207, "address is not a member")
	ErrContentLicenseNotAccepted = errors.Register(ModuleName, 1208, "membership requires accepting the chain's content license: accepted_content_license must be CC0-1.0")

	// Project errors
	ErrProjectNotFound          = errors.Register(ModuleName, 1301, "project not found")
	ErrInvalidProjectStatus     = errors.Register(ModuleName, 1302, "invalid project status")
	ErrInsufficientBudget       = errors.Register(ModuleName, 1303, "insufficient budget")
	ErrUnauthorized             = errors.Register(ModuleName, 1304, "unauthorized: insufficient permissions")
	ErrLargeProjectNeedsCouncil = errors.Register(ModuleName, 1305, "project budget exceeds threshold; requires council proposal approval")
	ErrProjectTerminal          = errors.Register(ModuleName, 1306, "project is in a terminal state")

	// Initiative errors
	ErrInitiativeNotFound      = errors.Register(ModuleName, 1401, "initiative not found")
	ErrInvalidInitiativeStatus = errors.Register(ModuleName, 1402, "invalid initiative status")
	ErrInsufficientReputation  = errors.Register(ModuleName, 1403, "insufficient reputation for tier")
	ErrConflictOfInterest      = errors.Register(ModuleName, 1404, "assignee and project creator cannot judge their own initiative")
	ErrNotAssignee             = errors.Register(ModuleName, 1405, "not the assignee of this initiative")
	ErrTagNotRegistered        = errors.Register(ModuleName, 1406, "tag not registered in forum tag registry")
	ErrTooManyTags             = errors.Register(ModuleName, 1407, "too many tags on initiative")
	ErrSelfChallenge           = errors.Register(ModuleName, 1408, "assignee cannot challenge their own initiative")

	// Stake errors
	ErrStakeNotFound     = errors.Register(ModuleName, 1501, "stake not found")
	ErrNotStakeOwner     = errors.Register(ModuleName, 1502, "not the owner of this stake")
	ErrMinStakeDuration  = errors.Register(ModuleName, 1503, "minimum stake duration not met")
	ErrSelfMemberStake   = errors.Register(ModuleName, 1504, "cannot stake on yourself")
	ErrInvalidTargetType = errors.Register(ModuleName, 1505, "invalid stake target type")
	ErrStakePoolNotFound = errors.Register(ModuleName, 1506, "stake pool not found")

	// Content conviction / author bond staking errors
	ErrSelfContentStake           = errors.Register(ModuleName, 1507, "cannot stake conviction on own content")
	ErrContentStakeCap            = errors.Register(ModuleName, 1508, "exceeds max content stake per member for this content")
	ErrAuthorBondCap              = errors.Register(ModuleName, 1509, "exceeds max author bond per content item")
	ErrAuthorBondExists           = errors.Register(ModuleName, 1510, "author bond already exists for this content item")
	ErrAuthorBondNotFound         = errors.Register(ModuleName, 1511, "no author bond found for this content item")
	ErrNotContentTargetType       = errors.Register(ModuleName, 1512, "target type is not a content conviction type")
	ErrNotAuthorBondType          = errors.Register(ModuleName, 1513, "target type is not an author bond type")
	ErrAuthorBondViaMsg           = errors.Register(ModuleName, 1514, "author bonds must be created via content module, not MsgStake")
	ErrInitiativeStakeCap         = errors.Register(ModuleName, 1515, "exceeds max initiative stake per member for this target")
	ErrInitiativeRewardCapReached = errors.Register(ModuleName, 1516, "season initiative reward minting cap reached")
	ErrMemberInitiativeRewardCap  = errors.Register(ModuleName, 1517, "member has reached their share of the season initiative reward cap")

	// General errors
	ErrInvalidRequest = errors.Register(ModuleName, 1600, "invalid request")

	// Challenge errors
	ErrChallengeNotFound   = errors.Register(ModuleName, 1701, "challenge not found")
	ErrChallengeNotPending = errors.Register(ModuleName, 1702, "challenge is not pending")
	ErrNotChallengeParty   = errors.Register(ModuleName, 1703, "not a party to this challenge")
	// Returned when a payout is attempted before the window in which the work
	// can be contested has elapsed. Not a permanent failure: the same call
	// succeeds once the initiative's challenge_period_end height passes.
	ErrChallengePeriodActive = errors.Register(ModuleName, 1704, "challenge period has not ended")
	// Acceptance criteria are fixed at initiative creation and are the standard
	// a challenger cites and a juror answers against.
	ErrInvalidAcceptanceCriteria  = errors.Register(ModuleName, 1705, "invalid acceptance criteria")
	ErrUnknownAcceptanceCriterion = errors.Register(ModuleName, 1706, "unknown acceptance criterion")
	// Jury seat lifecycle.
	ErrJuryReviewResolved = errors.Register(ModuleName, 1707, "jury review already resolved")
	ErrNotSeatedJuror     = errors.Register(ModuleName, 1708, "address is not seated on this jury")
	ErrJurorAlreadyVoted  = errors.Register(ModuleName, 1709, "juror has already voted")
	// A submission with no deliverable gives reviewers, challengers and jurors
	// nothing to read. Completion turns on conviction and never inspects the
	// URI, so an empty one would otherwise ride all the way to a payout.
	ErrEmptyDeliverable = errors.Register(ModuleName, 1710, "deliverable URI is empty")

	// Member status errors
	ErrMemberAlreadyZeroed = errors.Register(ModuleName, 1801, "member is already zeroed")
	ErrMemberNotActive     = errors.Register(ModuleName, 1802, "member is not active")
	ErrCannotZeroCore      = errors.Register(ModuleName, 1803, "cannot zero a core member without governance vote")

	// Circular staking
	ErrCircularMemberStake = errors.Register(ModuleName, 1805, "circular member staking: target already has an active stake on you")

	// Trust tree errors
	ErrTrustTreeNotBuilt = errors.Register(ModuleName, 1901, "member trust tree has not been built yet")

	// Permissionless creation errors
	ErrInsufficientTrustLevel     = errors.Register(ModuleName, 1902, "trust level too low for permissionless creation")
	ErrPermissionlessTierExceeded = errors.Register(ModuleName, 1903, "tier exceeds maximum allowed for permissionless projects")
	ErrInsufficientCreationFee    = errors.Register(ModuleName, 1904, "insufficient DREAM balance for creation fee")

	// Tag registry errors
	ErrTagAlreadyExists = errors.Register(ModuleName, 1910, "tag already exists")
	ErrReservedTagName  = errors.Register(ModuleName, 1911, "tag name is reserved")
	ErrInvalidTagName   = errors.Register(ModuleName, 1912, "invalid tag name")
	ErrTagLimitExceeded = errors.Register(ModuleName, 1913, "tag registry limit exceeded")

	// Tag moderation errors
	ErrTagNotFound            = errors.Register(ModuleName, 1914, "tag not found")
	ErrTagReportNotFound      = errors.Register(ModuleName, 1915, "tag report not found")
	ErrTagReportAlreadyExists = errors.Register(ModuleName, 1916, "report already exists")
	ErrMaxTagReporters        = errors.Register(ModuleName, 1917, "maximum tag reporters reached")
	ErrTagReportNotAuthorized = errors.Register(ModuleName, 1918, "not governance authority")
	ErrInvalidTagReportAction = errors.Register(ModuleName, 1927, "invalid tag report action")

	// Tag budget errors
	ErrTagBudgetNotFound      = errors.Register(ModuleName, 1919, "tag budget not found")
	ErrTagBudgetNotActive     = errors.Register(ModuleName, 1920, "tag budget is not active")
	ErrTagBudgetInsufficient  = errors.Register(ModuleName, 1921, "insufficient funds in tag budget")
	ErrNotGroupMember         = errors.Register(ModuleName, 1922, "not a member of the budget group")
	ErrNotGroupAccount        = errors.Register(ModuleName, 1923, "not a valid group account")
	ErrTagBudgetAlreadyExists = errors.Register(ModuleName, 1924, "tag budget already exists for this tag")
	ErrPostNotFound           = errors.Register(ModuleName, 1925, "post not found")
	ErrInvalidTag             = errors.Register(ModuleName, 1926, "invalid tag")

	// Sentinel errors
	ErrSentinelNotFound           = errors.Register(ModuleName, 1930, "sentinel not found")
	ErrSentinelDemoted            = errors.Register(ModuleName, 1931, "sentinel is demoted")
	ErrInsufficientSentinelBond   = errors.Register(ModuleName, 1932, "insufficient sentinel bond")
	ErrSentinelCooldownActive     = errors.Register(ModuleName, 1933, "sentinel cooldown active")
	ErrBondAmountTooSmall         = errors.Register(ModuleName, 1934, "bond amount below minimum")
	ErrCannotUnbondPendingActions = errors.Register(ModuleName, 1935, "cannot unbond while sentinel actions are pending")
	ErrDemotionCooldown           = errors.Register(ModuleName, 1936, "sentinel demotion cooldown active")

	// Bonded-role errors (generic; sentinel/curator/verifier share these).
	ErrInvalidRoleType         = errors.Register(ModuleName, 1937, "invalid role type")
	ErrBondedRoleNotFound      = errors.Register(ModuleName, 1938, "bonded role not found")
	ErrBondedRoleConfigMissing = errors.Register(ModuleName, 1953, "bonded role config missing")
	ErrInsufficientBond        = errors.Register(ModuleName, 1954, "insufficient bond")
	ErrRoleDemoted             = errors.Register(ModuleName, 1955, "bonded role is demoted")
	ErrRoleUnbondingBelowMin   = errors.Register(ModuleName, 1956, "bonded role is unbonding and the staying bond is below the role minimum")

	// Accountability errors
	ErrReportNotFound          = errors.Register(ModuleName, 1939, "report not found")
	ErrReportAlreadyExists     = errors.Register(ModuleName, 1940, "report already exists")
	ErrCannotReportSelf        = errors.Register(ModuleName, 1941, "cannot report yourself")
	ErrMaxReportersReached     = errors.Register(ModuleName, 1942, "maximum reporters reached")
	ErrAlreadyCosigned         = errors.Register(ModuleName, 1943, "already co-signed this report")
	ErrDefenseAlreadySubmitted = errors.Register(ModuleName, 1944, "defense already submitted")
	ErrDefenseWaitPeriod       = errors.Register(ModuleName, 1945, "must wait after defense before resolution")
	ErrReportNotPending        = errors.Register(ModuleName, 1946, "report is not pending")
	ErrNotGovAuthority         = errors.Register(ModuleName, 1947, "not governance authority")
	ErrAppealAlreadyFiled      = errors.Register(ModuleName, 1948, "appeal already filed for this action")
	ErrInvalidReasonCode       = errors.Register(ModuleName, 1949, "invalid reason code")
	ErrAppealNotFound          = errors.Register(ModuleName, 1950, "gov action appeal not found")
	ErrAppealNotPending        = errors.Register(ModuleName, 1951, "gov action appeal is not pending")
	ErrInvalidAppealVerdict    = errors.Register(ModuleName, 1952, "invalid appeal verdict")
	// ErrAppealNotAllowed: MsgAppealGovAction only takes an appeal of a member
	// action (warning, demotion, zeroing) by the affected member, within
	// DefaultAppealDeadline of the report resolution that applied it.
	ErrAppealNotAllowed = errors.Register(ModuleName, 1957, "appeal not allowed")

	// Content challenge errors
	ErrContentChallengeNotFound  = errors.Register(ModuleName, 2001, "content challenge not found")
	ErrContentChallengeExists    = errors.Register(ModuleName, 2002, "active content challenge already exists for this content")
	ErrNoAuthorBond              = errors.Register(ModuleName, 2003, "no author bond found on target content")
	ErrCannotChallengeOwnContent = errors.Register(ModuleName, 2004, "cannot challenge your own content")
	ErrContentChallengeNotActive = errors.Register(ModuleName, 2005, "content challenge is not active")
	ErrNotContentAuthor          = errors.Register(ModuleName, 2006, "not the author of the challenged content")
	ErrBondLockedByChallenge     = errors.Register(ModuleName, 2007, "author bond is locked by an active content challenge")

	// Per-member active-work caps
	ErrTooManyActiveInitiatives = errors.Register(ModuleName, 2101, "member has reached the max active initiatives cap")
	ErrTooManyActiveInterims    = errors.Register(ModuleName, 2102, "member has reached the max active interims cap")

	// Global DREAM emission cap
	ErrDreamMintCapExceeded = errors.Register(ModuleName, 2103, "DREAM minting would exceed the per-epoch cap")

	// Proposal-time hard caps (rejected before the project is created so state
	// doesn't accumulate junk proposals with absurd requested amounts).
	ErrRequestedBudgetExceedsCap = errors.Register(ModuleName, 2104, "requested project budget exceeds the proposal-time cap")
	ErrRequestedSparkExceedsCap  = errors.Register(ModuleName, 2105, "requested project SPARK exceeds the proposal-time cap")

	// Staking reward accounting. Early claim/compound/unstake reuses the
	// long-registered ErrMinStakeDuration (1503) rather than adding a second
	// code for the same condition.
	ErrCompoundNotSupported    = errors.Register(ModuleName, 2106, "compounding is not supported for this stake target type; claim and re-stake instead")
	ErrTooManyStakeTranches    = errors.Register(ModuleName, 2107, "member has reached the max number of separate stakes on this target")
	ErrStakeBelowMinimum       = errors.Register(ModuleName, 2108, "stake is below min_stake_amount")
	ErrInitiativeTerminal      = errors.Register(ModuleName, 2109, "initiative is in a terminal status and can no longer accept stakes")
	ErrInvalidInterimStatus    = errors.Register(ModuleName, 2110, "interim is not in a state that allows this action")
	ErrInterimRewardCapReached = errors.Register(ModuleName, 2111, "interim rewards would exceed the per-season cap")
	ErrMaintenanceMode         = errors.Register(ModuleName, 2112, "season transition in progress: reputation-moving actions are blocked")

	// Keeper-internal validation
	ErrEmptyWarningReason = errors.Register(ModuleName, 2201, "warning reason is required")

	// Member key migration (2300-2399)
	ErrMigrationDisabled          = errors.Register(ModuleName, 2300, "member migration is disabled")
	ErrKeyPathDisabled            = errors.Register(ModuleName, 2301, "the key migration path is disabled; use a recovery commitment or the council path")
	ErrMemberTombstoned           = errors.Register(ModuleName, 2302, "address has migrated away and is a tombstone")
	ErrMigrationZeroedMember      = errors.Register(ModuleName, 2303, "a zeroed member cannot migrate; restart with a new address and invitation")
	ErrMigrationOpenReport        = errors.Register(ModuleName, 2304, "the key path is refused while a member report against the member is open")
	ErrMigrationCooldown          = errors.Register(ModuleName, 2305, "migration cooldown has not elapsed")
	ErrMigrationWindowCap         = errors.Register(ModuleName, 2306, "too many key-path migrations within the rolling window")
	ErrMigrationAliasCap          = errors.Register(ModuleName, 2307, "alias ceiling reached for this member")
	ErrMigrationPending           = errors.Register(ModuleName, 2308, "a migration of equal or higher precedence is already pending for this member")
	ErrMigrationTargetNotFresh    = errors.Register(ModuleName, 2309, "the new address is not fresh")
	ErrMigrationNotFound          = errors.Register(ModuleName, 2310, "member migration not found")
	ErrMigrationWrongStatus       = errors.Register(ModuleName, 2311, "member migration is not in a status that allows this action")
	ErrMigrationNotAuthorized     = errors.Register(ModuleName, 2312, "signer may not perform this action on the migration")
	ErrMigrationVetoed            = errors.Register(ModuleName, 2313, "a module vetoed the migration")
	ErrRecoveryCommitmentInvalid  = errors.Register(ModuleName, 2320, "recovery commitment is invalid")
	ErrRecoveryCommitmentExists   = errors.Register(ModuleName, 2321, "recovery commitment already registered")
	ErrRecoveryCommitmentNotFound = errors.Register(ModuleName, 2322, "recovery commitment not found")
	ErrRecoveryCommitmentCap      = errors.Register(ModuleName, 2323, "member holds the maximum number of recovery commitments")
	ErrRecoveryCommitmentInactive = errors.Register(ModuleName, 2324, "no active recovery commitment matches the preimage")
	ErrRecoverySealInvalid        = errors.Register(ModuleName, 2325, "sealed recovery commit is invalid")
	ErrRecoverySealExists         = errors.Register(ModuleName, 2326, "sealed recovery commit already exists")
	ErrRecoverySealNotFound       = errors.Register(ModuleName, 2327, "no sealed commit binds this preimage and address pair")
	ErrRecoverySealTooYoung       = errors.Register(ModuleName, 2328, "sealed recovery commit has not aged recovery_reveal_min_blocks")
	ErrRecoverySealExpired        = errors.Register(ModuleName, 2329, "sealed recovery commit has expired")
	ErrMigrationObjectionBond     = errors.Register(ModuleName, 2330, "failed to post the migration objection bond")
	ErrNotTombstoneOwner          = errors.Register(ModuleName, 2331, "signer is not the canonical address of this tombstone")
	ErrTombstoneMsgForbidden      = errors.Register(ModuleName, 2332, "message type not allowed from a tombstoned address")
	ErrZkKeyCooldown              = errors.Register(ModuleName, 2340, "zk public key may be changed once per season")
	ErrZkKeyPending               = errors.Register(ModuleName, 2341, "a zk public key change is already waiting for activation")

	// Economic integrity errors (interims, escrow, tags, params).
	ErrInterimTypeSystemOnly          = errors.Register(ModuleName, 2401, "interim type is created by the module only")
	ErrInterimDeadlineInvalid         = errors.Register(ModuleName, 2402, "interim deadline must be in the future")
	ErrInterimNeedsApproval           = errors.Register(ModuleName, 2403, "member-created interims are paid only through Operations Committee approval")
	ErrSelfApproval                   = errors.Register(ModuleName, 2404, "an assignee cannot approve their own interim")
	ErrParamGovernanceOnly            = errors.Register(ModuleName, 2405, "parameter can only be changed by governance")
	ErrSelfAward                      = errors.Register(ModuleName, 2406, "a budget group member cannot award to their own post")
	ErrTagCreationRateLimited         = errors.Register(ModuleName, 2407, "tag creation limit for this epoch reached")
	ErrContentNotFound                = errors.Register(ModuleName, 2408, "content not found")
	ErrTooManyStakes                  = errors.Register(ModuleName, 2409, "member holds the maximum number of stake records")
	ErrTooManyVouchedTags             = errors.Register(ModuleName, 2410, "too many vouched tags")
	ErrTooMuchEvidence                = errors.Register(ModuleName, 2411, "too many or too long evidence entries")
	ErrParamImmutable                 = errors.Register(ModuleName, 2412, "parameter is fixed at genesis and changes only with a chain upgrade")
	ErrTagBudgetAwarderCap            = errors.Register(ModuleName, 2413, "awarder reached their per-epoch award cap for this tag budget")
	ErrInvalidJurorVote               = errors.Register(ModuleName, 2414, "juror vote must be UPHOLD or REJECT with confidence in [0, 1]")
	ErrProjectHasOpenWork             = errors.Register(ModuleName, 2415, "project still has open initiatives or active challenges")
	ErrNotInitiativeReview            = errors.Register(ModuleName, 2416, "expert witnesses can be called only on a pending initiative jury review")
	ErrTooManyExpertWitnesses         = errors.Register(ModuleName, 2417, "jury review already has the maximum number of expert witnesses")
	ErrExpertIneligible               = errors.Register(ModuleName, 2418, "expert witness must be an active ESTABLISHED+ member with reputation in the initiative's tags and no stake in the dispute")
	ErrInvalidTestimony               = errors.Register(ModuleName, 2419, "expert testimony opinion or reasoning is outside its length bounds")
	ErrExpertNotEndorsed              = errors.Register(ModuleName, 2420, "expert invitation has not been endorsed by a second juror")
	ErrInvalidEndorsement             = errors.Register(ModuleName, 2421, "expert invitation can be endorsed only once, by a juror who answered the summons and is not the inviter")
	ErrRoleTooNew                     = errors.Register(ModuleName, 2422, "bonded role has not been held for the role's min_age_blocks yet")
	ErrTooManyProposedProjects        = errors.Register(ModuleName, 2423, "creator already holds the maximum number of PROPOSED budget-backed projects")
	ErrApprovedBudgetExceedsRequested = errors.Register(ModuleName, 2424, "approved budget exceeds what the proposal requested")
	ErrBondAboveMax                   = errors.Register(ModuleName, 2425, "bond would exceed the role's max_bond")
	ErrSparkNeedsTreasury             = errors.Register(ModuleName, 2426, "approving SPARK needs the policy of the project's council or its Operations Committee and a positive DREAM budget")
	ErrInsufficientProjectSpark       = errors.Register(ModuleName, 2427, "project has no unreserved SPARK for this reward")
	ErrSparkRewardAboveShare          = errors.Register(ModuleName, 2428, "SPARK reward exceeds the initiative's DREAM share of the project's SPARK")
	ErrInvalidSponsorship             = errors.Register(ModuleName, 2429, "invalid initiative sponsorship")
	ErrSparkAboveTierCap              = errors.Register(ModuleName, 2430, "treasury SPARK on the initiative would exceed its tier's max_spark")
	ErrSessionSparkCapExceeded        = errors.Register(ModuleName, 2431, "SPARK reservation exceeds the session key limit")
	ErrSessionStakeCapExceeded        = errors.Register(ModuleName, 2432, "DREAM stake exceeds the session key limit")
	ErrAnonymousChallengeAlreadyFiled = errors.Register(ModuleName, 2433, "an anonymous challenge was already filed for this initiative round")
	ErrAnonymousChallengeZeroStake    = errors.Register(ModuleName, 2434, "anonymous challenges must carry zero staked_dream")
	ErrRoleIdleReleased               = errors.Register(ModuleName, 2435, "role bond is released for inactivity; only role work or the end of the release reopens it")
	ErrRoleReleaseInFlight            = errors.Register(ModuleName, 2436, "an unbond is in flight on a bond the role's limits are releasing; a further unbond would restart its clock")
	ErrStakeTargetTombstoned          = errors.Register(ModuleName, 2437, "stake target is an address its member has migrated away from")
	ErrSessionDreamBudgetExceeded     = errors.Register(ModuleName, 2438, "DREAM locked or burned from the granter exceeds the session key's DREAM budget")
	ErrStakeTargetNotMember           = errors.Register(ModuleName, 2439, "stake target is not an active member")
	ErrUnknownCouncil                 = errors.Register(ModuleName, 2440, "council must be commons, technical or ecosystem")
	ErrUnknownProjectCategory         = errors.Register(ModuleName, 2441, "project category is not one of params.project_categories")
	ErrInvalidProjectField            = errors.Register(ModuleName, 2442, "project name, description, tags, deliverables or milestones are outside their bounds")
	ErrNothingToAmend                 = errors.Register(ModuleName, 2443, "amendment changes nothing")
	ErrProjectCouncilChangeLimit      = errors.Register(ModuleName, 2444, "project was already re-pointed at another council the maximum number of times")
	ErrInitiativeReserved             = errors.Register(ModuleName, 2445, "initiative is offered to another member until the offer lapses")
	ErrInvalidProjectAdmins           = errors.Register(ModuleName, 2446, "project admins must be at most 5 distinct active members other than the creator")
	ErrNotProjectAdmin                = errors.Register(ModuleName, 2447, "signer is neither an admin of the project nor invited to be one")
	ErrAdminHoldsProjectWork          = errors.Register(ModuleName, 2448, "member is assigned to an open initiative of the project; an admin seat is neither taken nor left while that work is open")
	ErrProjectCreatorActive           = errors.Register(ModuleName, 2449, "the project creator is an active member; a council names admins only for a project whose creator is not")
)
