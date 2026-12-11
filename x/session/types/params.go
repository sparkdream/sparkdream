package types

import (
	"fmt"
	"time"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	commontypes "sparkdream/x/common/types"
	federationtypes "sparkdream/x/federation/types"
	reptypes "sparkdream/x/rep/types"
	servicetypes "sparkdream/x/service/types"
	storagetypes "sparkdream/x/storage/types"
	vaulttypes "sparkdream/x/vault/types"
)

// Default parameter values
var (
	DefaultMaxSessionsPerGranter uint64 = 10
	DefaultMaxMsgTypesPerSession uint64 = 20
	DefaultMaxExpiration                = 7 * 24 * time.Hour // 7 days
	// DefaultNarrowSessionMaxExpiration caps narrow sessions (see
	// NarrowSessionMaxMsgTypes): 30 days, the rotation interval the
	// federation spec recommends for daemon keys.
	DefaultNarrowSessionMaxExpiration = 30 * 24 * time.Hour
	// DefaultMaxSpendLimitAmount is the default per-session fee budget in
	// bond-denom micro-units (100 SPARK).
	DefaultMaxSpendLimitAmount        = sdkmath.NewInt(100_000_000)
	DefaultMaxExecCount        uint64 = 10_000 // per-session execution ceiling

	// --- RecurringPull defaults (P3) ---
	DefaultMinRecurringPeriodSeconds   int64  = 86_400     // 1 day
	DefaultMaxRecurringDurationSeconds int64  = 31_536_000 // 1 year
	DefaultMaxRecurringPullsPerGranter uint32 = 50

	// --- SpendingAllowance defaults (P4) ---
	DefaultMinAllowancePeriodSeconds int64  = 3_600 // 1 hour
	DefaultMaxAllowancesPerGranter   uint32 = 20
	DefaultMaxAllowanceRecipientList uint32 = 50
	DefaultMinPullAmount                    = "1000" // 1000 bond-denom micro-units (0.001 SPARK)

	// --- ScheduledOneshot defaults (P5) ---
	DefaultMinScheduleDelaySeconds        int64  = 60
	DefaultMaxScheduleHorizonSeconds      int64  = 31_536_000 // 1 year
	DefaultFireToExpiryBufferSeconds      int64  = 3_600      // 1 hour
	DefaultMaxPendingOneshotsPerGranter   uint32 = 100
	DefaultMaxPausedOneshotsPerGranter    uint32 = 20
	DefaultPausedOneshotTtlSeconds        int64  = 604_800 // 7 days
	DefaultMinOneshotExecGas              uint64 = 30_000
	DefaultMaxOneshotExecGas              uint64 = 200_000
	DefaultOneshotGasPrice                       = "0.0025" // 100x typical min_gas_price
	DefaultOneshotCreationFee             uint64 = 1_000
	DefaultMinOneshotDeposit              uint64 = 1_000
	DefaultMaxEndblockerDispatchesPerPass uint32 = 100

	// --- Cross-type defaults (P3) ---
	// DefaultAllowedDenoms is empty: the chain's bond denom is always
	// implicitly allowed; this list adds further permitted denoms (e.g.
	// IBC vouchers) via gov / ops update.
	DefaultAllowedDenoms                 = []string{}
	DefaultMaxGrantLifetimeSeconds int64 = 31_536_000 // 1 year

	// DefaultPendingGrantDeposit is the SPARK (bond-denom micro-units) a
	// granter escrows on an access-class grant to a grantee that has not
	// allowed it (SES-102): 1 SPARK. Refunded on accept / decline / revoke,
	// forfeited on expiry.
	DefaultPendingGrantDeposit uint64 = 1_000_000

	// DefaultAuthorizedGrantCreators is the genesis-default allowlist
	// for the module-bypass entrypoints (CreateGrantOnBehalfOf,
	// RevokeGrantInternal, DeclineGrantInternal,
	// ClaimRecurringPullForGrantee). The x/commons RecurringSpend
	// migration relies on this being seeded at block 0 so council
	// recurring-spend handlers can immediately route through the
	// unified registry. A post-launch gov proposal would race against
	// any in-flight schedules.
	//
	// The x/artifact module address is seeded too: Harberger tokens pay
	// their tax through a RecurringPull granted to the artifact module,
	// which claims each period with ClaimRecurringPullForGrantee (the
	// grantee must equal the grant's, so it can only pull grants made to
	// itself). See docs/x-artifact-spec.md §7.24.
	//
	// `authtypes.NewModuleAddress(...).String()` is deterministic, so
	// this default is reproducible across genesis imports. Returns a
	// fresh slice each call to avoid alias-mutation across
	// DefaultParams() invocations.
	DefaultAuthorizedGrantCreators = func() []string {
		return []string{
			authtypes.NewModuleAddress("commons").String(),
			authtypes.NewModuleAddress("artifact").String(),
		}
	}

	// DefaultAllowedMsgTypes is the genesis ceiling and initial active allowlist.
	// Each message was reviewed as a low-risk, UX-frequent content/identity/social
	// operation safe for ephemeral key delegation. Excluded across all modules:
	// any message that locks/burns/transfers SPARK or DREAM, requires a bonded
	// role / committee / council privilege (except sentinel hide/unhide, see the
	// x/forum entries), or initiates a dispute that escrows fees. The x/rep
	// work and staking entries are the stated exception to the DREAM rule (see
	// their comment), and x/artifact's MsgInscribe to the burned-fee rule
	// (ArtifactInscribeMsgTypes). Only expandable via chain upgrade; RepWorkMsgTypes shows
	// how an upgrade adds entries to a running chain.
	DefaultAllowedMsgTypes = []string{
		// x/blog — content CRUD + reactions (DREAM author_bond fields stripped at dispatch)
		"/sparkdream.blog.v1.MsgCreatePost",
		"/sparkdream.blog.v1.MsgUpdatePost",
		"/sparkdream.blog.v1.MsgCreateReply",
		"/sparkdream.blog.v1.MsgUpdateReply",
		"/sparkdream.blog.v1.MsgReact",
		"/sparkdream.blog.v1.MsgRemoveReaction",
		// Hide/unhide are author-only self-curation (msg server requires
		// creator == post author), no bond or funds — same risk class as the
		// edit messages above.
		"/sparkdream.blog.v1.MsgHidePost",
		"/sparkdream.blog.v1.MsgUnhidePost",
		"/sparkdream.blog.v1.MsgHideReply",
		"/sparkdream.blog.v1.MsgUnhideReply",
		// Pin/unpin are display-only, reversible, and the trust-level gate is
		// re-checked against the granter at dispatch. MsgMakePostPermanent /
		// MsgMakeReplyPermanent are deliberately excluded: the promotion is
		// irreversible (no demote path), commits permanent state, and burns
		// the granter's per-day make-permanent quota — too much damage for a
		// stolen session key, with no UX-frequency case.
		"/sparkdream.blog.v1.MsgPinPost",
		"/sparkdream.blog.v1.MsgUnpinPost",
		"/sparkdream.blog.v1.MsgPinReply",
		"/sparkdream.blog.v1.MsgUnpinReply",
		// x/forum — content CRUD + voting + thread subscription (author_bond stripped)
		"/sparkdream.forum.v1.MsgCreatePost",
		"/sparkdream.forum.v1.MsgEditPost",
		"/sparkdream.forum.v1.MsgUpvotePost",
		"/sparkdream.forum.v1.MsgDownvotePost",
		"/sparkdream.forum.v1.MsgFollowThread",
		"/sparkdream.forum.v1.MsgUnfollowThread",
		// Accepted-reply curation. ConfirmProposedReply / RejectProposedReply are
		// thread-author self-curation (same risk class as MsgEditPost).
		// MarkAcceptedReply is dual: the thread author accepts immediately, and a
		// bonded sentinel may instead propose an accepted reply. The sentinel
		// branch re-checks the granter's sentinel bond status at dispatch (same
		// exception as MsgHidePost below), so a session key grants nothing the
		// granter doesn't already hold, and the curation DREAM reward / counters
		// accrue to the granter, not the session key.
		"/sparkdream.forum.v1.MsgMarkAcceptedReply",
		"/sparkdream.forum.v1.MsgConfirmProposedReply",
		"/sparkdream.forum.v1.MsgRejectProposedReply",
		// Sentinel moderation hide/unhide. Exception to the no-bonded-role-
		// privilege rule: the msg server re-checks the granter's sentinel bond
		// status at dispatch, so a session key grants nothing the granter
		// doesn't already hold, and the per-hide bond reserve is set by forum
		// params rather than by anything the session key controls. Admitted so
		// sentinels can moderate from a UX session without re-signing each
		// action with the full wallet.
		"/sparkdream.forum.v1.MsgHidePost",
		"/sparkdream.forum.v1.MsgUnhidePost",
		// Member polls (ForumPollMsgTypes below): opening one is posting a
		// thread, voting is the same class as an upvote, and cancelling
		// withdraws the granter's own unvoted poll.
		"/sparkdream.forum.v1.MsgOpenPoll",
		"/sparkdream.forum.v1.MsgVotePoll",
		"/sparkdream.forum.v1.MsgCancelPoll",
		// Discussion subjects (ForumDiscussionMsgTypes below): saying what
		// the granter's own thread is about, and ordering the discussion
		// list of content the granter manages.
		"/sparkdream.forum.v1.MsgSetThreadSubjects",
		"/sparkdream.forum.v1.MsgPinDiscussion",
		"/sparkdream.forum.v1.MsgUnpinDiscussion",
		// x/name — identity metadata (no fee, no dispute). MsgRegisterName, transfer,
		// and dispute messages are deliberately excluded.
		"/sparkdream.name.v1.MsgSetPrimary",
		"/sparkdream.name.v1.MsgUpdateName",
		"/sparkdream.name.v1.MsgSetTarget",
		"/sparkdream.name.v1.MsgAcceptTarget",
		// x/collect — UX-frequent collection actions (collect has no
		// reaction msgs of its own; votes are its reactions). Excluded: any item/collection
		// CRUD that escrows a SPARK deposit, MsgDownvoteContent (burns SPARK),
		// MsgFlagContent (non-member spam tax), endorsement/sponsorship (lock DREAM),
		// and MsgRateCollection (requires bonded curator role).
		"/sparkdream.collect.v1.MsgUpvoteContent",
		"/sparkdream.collect.v1.MsgUpdateItem",
		"/sparkdream.collect.v1.MsgReorderItem",
		"/sparkdream.collect.v1.MsgSetSeekingEndorsement",
		// x/season — gamification UX (guild membership, quests, identity cosmetics).
		// MsgSetProfile (SeasonProfileMsgTypes below) is the same class as the
		// display name and title. Excluded: MsgCreateGuild (burns DREAM),
		// report/appeal (lock DREAM), founder-transfer/dissolve (rare, identity-significant), and
		// all admin Msgs (Create/Update/Delete{Achievement,Title,Quest}, season
		// transition controls).
		"/sparkdream.season.v1.MsgJoinGuild",
		"/sparkdream.season.v1.MsgLeaveGuild",
		"/sparkdream.season.v1.MsgAcceptGuildInvite",
		"/sparkdream.season.v1.MsgInviteToGuild",
		"/sparkdream.season.v1.MsgRevokeGuildInvite",
		"/sparkdream.season.v1.MsgKickFromGuild",
		"/sparkdream.season.v1.MsgUpdateGuildDescription",
		"/sparkdream.season.v1.MsgSetGuildInviteOnly",
		"/sparkdream.season.v1.MsgPromoteToOfficer",
		"/sparkdream.season.v1.MsgDemoteOfficer",
		"/sparkdream.season.v1.MsgSetDisplayName",
		"/sparkdream.season.v1.MsgSetDisplayTitle",
		"/sparkdream.season.v1.MsgSetProfile",
		"/sparkdream.season.v1.MsgStartQuest",
		"/sparkdream.season.v1.MsgAbandonQuest",
		"/sparkdream.season.v1.MsgClaimQuestReward",
		// x/service — bridge-operator daemon ergonomics (federation→
		// service migration, Phase 8). Both entries are pure
		// state-machine/metadata changes with no SPARK transfer, so they
		// fit the "ephemeral key UX" criterion cleanly. Deliberately
		// excluded (see ForbiddenAllowlistMsgs):
		//   - MsgUnbondOperator: x/service lists it as non-delegable
		//     (servicetypes.NonDelegableMsgTypeURLs) — unbonding is an
		//     operator-foundational lifecycle decision.
		//   - MsgTopUpBond: moves SPARK out of the granter's account. A
		//     session's SpendLimit only budgets fees, so nothing would
		//     cap what a compromised daemon key could lock into the
		//     bond. Top-ups are human-signed.
		"/sparkdream.service.v1.MsgUpdateMetadata",
		"/sparkdream.service.v1.MsgClaimUnbondedBond",
		// MsgSubmitCheckpoint moves no funds: it records how far an
		// operator's off-chain work has progressed. Content-scanner workers
		// run unattended (possibly on decentralized compute whose host can
		// read memory), so they must sign with a session key, never the
		// wallet holding the SPARK bond (docs/content-scanning.md §4.1).
		"/sparkdream.service.v1.MsgSubmitCheckpoint",
		// x/federation — bridge-daemon and verifier-runner ergonomics
		// (Mastodon live link, P0.2). The bridge daemon polls a home
		// timeline and anchors inbound content unattended; the verifier
		// runner re-fetches and confirms it. Without these entries both
		// daemons would sign with the raw operator key that holds the
		// 1000 SPARK service bond for the whole milestone.
		//
		// MsgSubmitFederatedContent and MsgAttestOutbound move no funds:
		// submission only risks the operator's own reward eligibility
		// (per-epoch rejected counters), and attestation is a payloadless
		// audit log entry.
		"/sparkdream.federation.v1.MsgSubmitFederatedContent",
		"/sparkdream.federation.v1.MsgAttestOutbound",
		// MsgVerifyContent reserves the verifier's DREAM slash budget.
		// Closer to the line than any entry above — admitted anyway so
		// the verifier runner gets the same key hygiene as the bridge.
		// A compromised session key can at worst burn the granter's own
		// slash budget on content it did not submit, and
		// ErrSelfVerification already blocks the profitable version of
		// that attack (verifying one's own submissions).
		"/sparkdream.federation.v1.MsgVerifyContent",
		// x/artifact — game-server ergonomics (the battle royale and any
		// other application that mints records for its players from a
		// host it does not control, such as decentralized compute). The
		// game management account grants its server a session scoped to
		// these two and keeps its own key at home.
		//
		// MsgUpdateToken edits metadata of a token the granter owns: no
		// funds move. MsgMint is closer to the line: each minted token
		// takes the class's deposit (0.1 SPARK) from the granter, which a
		// session's fee-only SpendLimit does not cap. The deposit is not
		// lost: a token minted through MsgExecSession records the granter
		// as deposit_payer, and burning, revoking or expiring it refunds
		// the granter, never the holder (SES-101; without this a leaked
		// key could mint to itself and burn for the granter's SPARK). The
		// key can only mint into classes the granter owns or mints for.
		// What a leaked key can still do is lock deposits in tokens and
		// burn inbox fees until the grant is revoked, bounded by the
		// granter's spendable balance. MsgCreateClass is deliberately
		// excluded: it burns SPARK irreversibly, and a class is created
		// once by the account's own key.
		"/sparkdream.artifact.v1.MsgMint",
		"/sparkdream.artifact.v1.MsgUpdateToken",
		// MsgRedeem marks a ticket as used: the venue's door scanner runs
		// on a session key of the class owner or a listed minter. No funds
		// move and ownership never changes.
		"/sparkdream.artifact.v1.MsgRedeem",
		// MsgIssue (one metadata to many recipients) and MsgMintUnits
		// (edition units) are MsgMint's siblings with the same exposure:
		// per-token / per-balance-record deposits from the granter that
		// refund to the granter (deposit_payer), only into classes the
		// granter owns or mints for.
		// MsgCreateEdition stays out: its fee is burned irreversibly.
		"/sparkdream.artifact.v1.MsgIssue",
		"/sparkdream.artifact.v1.MsgMintUnits",
		// Inbox triage (docs/x-artifact-spec.md §7.13): moves nothing out
		// of the account. The worst a leaked key does is accept unwanted
		// tokens or reject wanted ones (the sender can resend). Accepted
		// HOLDER-burnable tokens can be burned for their deposits; ISSUER
		// and NEITHER tokens are soulbound records that stay attached and
		// cannot be burned by the holder (docs/x-artifact-spec.md §7.13).
		"/sparkdream.artifact.v1.MsgAcceptIncoming",
		"/sparkdream.artifact.v1.MsgRejectIncoming",
		"/sparkdream.artifact.v1.MsgSetReceivePolicy",
		// Presentation: the class owner offers media versions (as with
		// MsgUpdateToken, no funds move) and the holder triages them and
		// picks what is displayed. Stored metadata is never touched.
		"/sparkdream.artifact.v1.MsgProposeMedia",
		"/sparkdream.artifact.v1.MsgAcceptMedia",
		"/sparkdream.artifact.v1.MsgRejectMedia",
		"/sparkdream.artifact.v1.MsgSetDisplayedMedia",
		// Equipment and lending in games: nesting and detaching keep every
		// token with its owner, and MsgEndRental lets the renter hand an
		// item back (the owner can end early only if the offer allowed it).
		"/sparkdream.artifact.v1.MsgNest",
		"/sparkdream.artifact.v1.MsgDetach",
		"/sparkdream.artifact.v1.MsgEndRental",
		// Retro-funding claims pay the granter; nothing leaves the account.
		"/sparkdream.artifact.v1.MsgClaimEditionRewards",
		// Withdrawals: each undoes something the granter put up (a listing,
		// a unit listing, a rental offer, an escrowed offer whose SPARK
		// returns to the granter, an inbox item), so a leaked key can only
		// take the granter's own items off the market. Everything that
		// sells, buys, prices, bids, transfers, burns, freezes, reveals or
		// renews (holder renewals pay) stays out.
		"/sparkdream.artifact.v1.MsgDelist",
		"/sparkdream.artifact.v1.MsgDelistUnits",
		"/sparkdream.artifact.v1.MsgCancelRentalOffer",
		"/sparkdream.artifact.v1.MsgCancelOffer",
		"/sparkdream.artifact.v1.MsgCancelOutgoing",
		// MsgInscribe (ArtifactInscribeMsgTypes below): the one artifact
		// message that burns a fee and is delegable all the same.
		"/sparkdream.artifact.v1.MsgInscribe",
		// x/rep — day-to-day project work and staking (RepWorkMsgTypes below).
		"/sparkdream.rep.v1.MsgCreateInitiative",
		"/sparkdream.rep.v1.MsgAssignInitiative",
		"/sparkdream.rep.v1.MsgSubmitInitiativeWork",
		"/sparkdream.rep.v1.MsgCompleteInitiative",
		"/sparkdream.rep.v1.MsgUnassignInitiative",
		"/sparkdream.rep.v1.MsgCloseInitiative",
		"/sparkdream.rep.v1.MsgStake",
		"/sparkdream.rep.v1.MsgUnstake",
		"/sparkdream.rep.v1.MsgClaimStakingRewards",
		"/sparkdream.rep.v1.MsgCompoundStakingRewards",
		// x/storage — operator and scanner workers (StorageWorkerMsgTypes
		// below). They run unattended beside a funded storage-network key,
		// so they sign with a session key. None moves the signer's funds,
		// and x/storage caps each closing power per window.
		"/sparkdream.storage.v1.MsgClaimRequest",
		"/sparkdream.storage.v1.MsgExtendClaim",
		"/sparkdream.storage.v1.MsgCompleteRequest",
		"/sparkdream.storage.v1.MsgDeclineRequest",
		"/sparkdream.storage.v1.MsgFlagRemoved",
	}
)

// ForumPollMsgTypes are the x/forum member poll messages a session key may
// send (docs/x-forum-spec.md §18.11). They move no funds beyond what
// MsgCreatePost already may (the thread's storage fee), and x/forum caps a
// creator at 3 open polls and 3 openings a day, which bounds a stolen key.
// The x/session v2 -> v3 migration adds these to a running chain.
var ForumPollMsgTypes = []string{
	"/sparkdream.forum.v1.MsgOpenPoll",
	"/sparkdream.forum.v1.MsgVotePoll",
	"/sparkdream.forum.v1.MsgCancelPoll",
}

// ForumDiscussionMsgTypes are the x/forum discussion-subject messages a
// session key may send (docs/x-forum-spec.md §19). They move no funds and
// no ownership: one re-points the granter's own thread, the same class as
// MsgEditPost, and the other two order at most 5 pins on content the
// granter manages. Each is undone by the granter's next message of the
// same kind, and a change of subjects is stamped on the thread.
// The x/session v2 -> v3 migration adds these to a running chain.
var ForumDiscussionMsgTypes = []string{
	"/sparkdream.forum.v1.MsgSetThreadSubjects",
	"/sparkdream.forum.v1.MsgPinDiscussion",
	"/sparkdream.forum.v1.MsgUnpinDiscussion",
}

// SeasonProfileMsgTypes is the x/season profile-pointer message a session key
// may send (docs/x-season-spec.md "Profile pointers"). It moves no funds and
// no ownership: it names content the granter already owns as their bio,
// links and avatar, each checked again on every read, and the granter's next
// MsgSetProfile replaces whatever a stolen key set.
// The x/session v2 -> v3 migration adds it to a running chain.
var SeasonProfileMsgTypes = []string{
	"/sparkdream.season.v1.MsgSetProfile",
}

// RetiredMsgTypes are messages that no longer exist
// (commontypes.RetiredMsgTypeURLs). The x/session v2 -> v3 migration takes
// them off the ceiling and the active list of a running chain, where they
// would delegate nothing and only take room under the list caps, and removes
// the scheduled execs that still carry one.
var RetiredMsgTypes = commontypes.RetiredMsgTypeURLs

// ArtifactInscribeMsgTypes is x/artifact's MsgInscribe, delegable so that a
// member whose own key cannot sign it can still inscribe: a hardware wallet
// signs amino JSON within a buffer of a few kilobytes, and the message
// carries the whole image (up to max_inscription_bytes, base64 in the sign
// document).
//
// It is an exception to the rule that keeps a burned fee out of the
// allowlist (MsgCreateClass, MsgCreateEdition), and a session's SpendLimit
// budgets tx fees only. What bounds a leaked key:
//
//   - The per-byte fee burned from the granter counts against the key's
//     max_spark_per_exec and max_spark_total when the granter set them
//     (x/artifact debits the session budget before it burns).
//   - Without those, the granter's daily quota (max_inscriptions_per_day)
//     times the fee of a file of max_inscription_bytes.
//   - The trust gate is the granter's, and the record names the granter as
//     inscriber.
//
// What nothing bounds is permanence: an inscription is never edited, hidden
// or deleted, so a file a leaked key inscribes stays on chain under the
// granter's name. A member grants this type only to a key they would trust
// with that, and only for as long as it takes to inscribe.
//
// Added after the first networks started, so the x/session v3 -> v4
// migration appends it to both stored lists.
var ArtifactInscribeMsgTypes = []string{
	"/sparkdream.artifact.v1.MsgInscribe",
}

// StorageWorkerMsgTypes are the x/storage messages a session key may send:
// what a storage operator worker and a content-scanner worker sign
// (storagetypes.DelegableMsgTypeURLs, docs/x-session-spec.md section 12.8).
// Every other x/storage message is in ForbiddenAllowlistMsgs. The session
// v1 -> v2 migration adds these to a running chain.
var StorageWorkerMsgTypes = storagetypes.DelegableMsgTypeURLs()

// RepWorkMsgTypes are the x/rep messages a session key may send: running the
// initiatives of the granter's own projects, doing the granter's own assigned
// work, and managing the granter's stakes. They let a member hand routine
// coordination (commissioning and assigning tasks, backing work and content)
// to a hot key or an assistant without the main wallet signing every step.
//
// They are an exception to the "nothing that locks or burns DREAM" rule, and a
// session's SpendLimit budgets fees only, so nothing but the granter's own
// balance and the rep caps bounds what a leaked key commits:
//
//   - MsgCreateInitiative draws on the approved budget of the granter's own
//     project and, in a permissionless project, burns the creation fee.
//   - MsgAssignInitiative locks the self-assignment bond when the granter is
//     the assignee, and can hand the granter's initiatives to any member.
//   - MsgStake locks liquid DREAM in a stake (never burned by this path;
//     MsgUnstake returns it), within max_initiative_stake_per_member, the
//     content-stake caps and MaxStakeRecordsPerMember. Stakes carry
//     conviction, so a leaked key can also back somebody else's initiative
//     or content with the granter's weight until the stakes are withdrawn.
//   - MsgSubmitInitiativeWork, MsgCompleteInitiative, MsgUnassignInitiative,
//     MsgCloseInitiative, MsgUnstake, MsgClaimStakingRewards and
//     MsgCompoundStakingRewards release or pay to the granter; none moves
//     DREAM to anybody else.
//
// The key carries the granter's personal standing only. Each handler's
// Operations Committee path is refused under MsgExecSession (x/rep's
// opsStanding), so a committee member's hot key cannot commission work against
// other members' budgets, complete, close or unassign their initiatives.
//
// Everything else in x/rep stays out: proposing, cancelling and completing
// projects, budget approval, initiative approval and review, bounties, DREAM
// transfers, invitations, challenges, jury duty, role bonds, tags, reports and
// appeals (and the identity messages, which are forbidden outright). Guard:
// rep_allowlist_test.go fails on a new x/rep message until it is classified.
//
// The list was added after the first networks started, so the x/session
// v1 -> v2 migration appends it to both stored lists.
var RepWorkMsgTypes = []string{
	"/sparkdream.rep.v1.MsgCreateInitiative",
	"/sparkdream.rep.v1.MsgAssignInitiative",
	"/sparkdream.rep.v1.MsgSubmitInitiativeWork",
	"/sparkdream.rep.v1.MsgCompleteInitiative",
	"/sparkdream.rep.v1.MsgUnassignInitiative",
	"/sparkdream.rep.v1.MsgCloseInitiative",
	"/sparkdream.rep.v1.MsgStake",
	"/sparkdream.rep.v1.MsgUnstake",
	"/sparkdream.rep.v1.MsgClaimStakingRewards",
	"/sparkdream.rep.v1.MsgCompoundStakingRewards",
}

// ForbiddenAllowlistMsgs are other modules' msg types that may never appear
// in max_allowed_msg_types or allowed_msg_types. Unlike
// NonDelegableSessionMsgs (x/session's own anti-recursion denylist) these
// are foreign msgs whose owning module forbids delegation, or which move
// SPARK in a way a session's fee-only SpendLimit cannot cap. Built from
// the owning module's exported list so a proto rename surfaces as a
// compile error.
var ForbiddenAllowlistMsgs = func() map[string]bool {
	m := make(map[string]bool, len(servicetypes.NonDelegableMsgTypeURLs)+len(reptypes.IdentityMsgTypeURLs())+1)
	for _, url := range servicetypes.NonDelegableMsgTypeURLs {
		m[url] = true
	}
	// Bonds SPARK from the granter's account.
	m[sdk.MsgTypeURL(&servicetypes.MsgTopUpBond{})] = true
	// Member identity: a session key must never be able to move an identity,
	// register a recovery commitment, reveal one, object to or sweep a
	// migration (member-key-migration plan §4), nor register or clear the
	// member's ZK key — a hot key that could would bypass a multisig account's
	// threshold on the anonymous identity (multisig-accounts plan §3.2).
	for _, url := range reptypes.IdentityMsgTypeURLs() {
		m[url] = true
	}
	// x/rep: non-delegable value-moving messages (MsgReserveInitiativeSpark)
	// intentionally require the main key to attach large project SPARK rewards.
	for _, url := range reptypes.NonDelegableRepMsgTypeURLs() {
		m[url] = true
	}
	// x/vault: a session hot key must never cast a co-signer's approval, open
	// or execute a vault proposal, or create a vault (multisig-accounts plan
	// §4.4). Built from x/vault's exported list.
	for _, url := range vaulttypes.NonDelegableMsgTypeURLs() {
		m[url] = true
	}
	// x/federation: a bridge operator's identity attestation vouches with
	// its SPARK bond for a remote identity and takes effect unchecked, so
	// it is signed by the operator key, never a daemon session key.
	for _, url := range federationtypes.NonDelegableMsgTypeURLs() {
		m[url] = true
	}
	// x/storage: requests, sources and disputes move the member's funds, and
	// the rest are council or governance decisions. Only the worker
	// messages (StorageWorkerMsgTypes) are delegable.
	for _, url := range storagetypes.NonDelegableMsgTypeURLs() {
		m[url] = true
	}
	// Messages guarded by an ante rule (commons proposal-fee floor, gnovm
	// no-mix): session exec and oneshot Exec dispatch through the router
	// and would skip the rule. Commons now charges a nested submission in
	// the handler, but a session key submitting proposals stays forbidden
	// by policy (no commons message is session-delegable).
	for _, url := range commontypes.AnteOnlyRuleMsgTypeURLs() {
		m[url] = true
	}
	return m
}()

// NewParams creates a new Params instance.
func NewParams(
	maxAllowedMsgTypes []string,
	allowedMsgTypes []string,
	maxSessionsPerGranter uint64,
	maxMsgTypesPerSession uint64,
	maxExpiration time.Duration,
	maxSpendLimitAmount sdkmath.Int,
	maxExecCount uint64,
) Params {
	return Params{
		MaxAllowedMsgTypes:             maxAllowedMsgTypes,
		AllowedMsgTypes:                allowedMsgTypes,
		MaxSessionsPerGranter:          maxSessionsPerGranter,
		MaxMsgTypesPerSession:          maxMsgTypesPerSession,
		MaxExpiration:                  maxExpiration,
		NarrowSessionMaxExpiration:     DefaultNarrowSessionMaxExpiration,
		MaxSpendLimitAmount:            maxSpendLimitAmount,
		MaxExecCount:                   maxExecCount,
		MinRecurringPeriodSeconds:      DefaultMinRecurringPeriodSeconds,
		MaxRecurringDurationSeconds:    DefaultMaxRecurringDurationSeconds,
		MaxRecurringPullsPerGranter:    DefaultMaxRecurringPullsPerGranter,
		MinAllowancePeriodSeconds:      DefaultMinAllowancePeriodSeconds,
		MaxAllowancesPerGranter:        DefaultMaxAllowancesPerGranter,
		MaxAllowanceRecipientList:      DefaultMaxAllowanceRecipientList,
		MinPullAmount:                  DefaultMinPullAmount,
		MinScheduleDelaySeconds:        DefaultMinScheduleDelaySeconds,
		MaxScheduleHorizonSeconds:      DefaultMaxScheduleHorizonSeconds,
		FireToExpiryBufferSeconds:      DefaultFireToExpiryBufferSeconds,
		MaxPendingOneshotsPerGranter:   DefaultMaxPendingOneshotsPerGranter,
		MaxPausedOneshotsPerGranter:    DefaultMaxPausedOneshotsPerGranter,
		PausedOneshotTtlSeconds:        DefaultPausedOneshotTtlSeconds,
		MinOneshotExecGas:              DefaultMinOneshotExecGas,
		MaxOneshotExecGas:              DefaultMaxOneshotExecGas,
		OneshotGasPrice:                DefaultOneshotGasPrice,
		OneshotCreationFee:             DefaultOneshotCreationFee,
		MinOneshotDeposit:              DefaultMinOneshotDeposit,
		MaxEndblockerDispatchesPerPass: DefaultMaxEndblockerDispatchesPerPass,
		AllowedDenoms:                  append([]string(nil), DefaultAllowedDenoms...),
		MaxGrantLifetimeSeconds:        DefaultMaxGrantLifetimeSeconds,
		PendingGrantDeposit:            DefaultPendingGrantDeposit,
	}
}

// DefaultParams returns a default set of parameters.
func DefaultParams() Params {
	// At genesis, ceiling and active list are identical.
	ceiling := make([]string, len(DefaultAllowedMsgTypes))
	copy(ceiling, DefaultAllowedMsgTypes)
	active := make([]string, len(DefaultAllowedMsgTypes))
	copy(active, DefaultAllowedMsgTypes)

	p := NewParams(
		ceiling,
		active,
		DefaultMaxSessionsPerGranter,
		DefaultMaxMsgTypesPerSession,
		DefaultMaxExpiration,
		DefaultMaxSpendLimitAmount,
		DefaultMaxExecCount,
	)
	// Seed the bypass allowlist with the commons module address so the
	// x/commons RecurringSpend wrapper routes through the unified
	// registry from block 0. See DefaultAuthorizedGrantCreators
	// docstring for rationale.
	p.AuthorizedGrantCreators = DefaultAuthorizedGrantCreators()
	return p
}

// Compiled ceilings on the Operations-Committee-tunable params (SES-07).
// They bound the per-block EndBlocker cost and session hygiene levers no
// matter who edits Params; raising one needs a chain upgrade.
const (
	MaxParamSessionsPerGranter          uint64 = 1_000
	MaxParamMsgTypesPerSession          uint64 = 200
	MaxParamExpiration                         = 365 * 24 * time.Hour
	MaxParamExecCount                   uint64 = 1_000_000
	MaxParamOneshotExecGas              uint64 = 5_000_000
	MaxParamEndblockerDispatchesPerPass uint32 = 1_000
	// MaxParamPendingGrantDeposit caps pending_grant_deposit at 1000 SPARK.
	MaxParamPendingGrantDeposit       uint64 = 1_000_000_000
	MaxParamPendingOneshotsPerGranter uint32 = 1_000
	MaxParamPausedOneshotsPerGranter  uint32 = 200
	MaxParamGrantLifetimeSeconds      int64  = 5 * 31_536_000 // 5 years
)

// NarrowSessionMaxMsgTypes is the most message types a session key may name
// and still count as narrow. A narrow session that also leaves
// allow_self_revoke unset may live up to narrow_session_max_expiration
// instead of max_expiration: a leaked key scoped to one or two messages
// does far less than a broad browser key, and the unattended daemons that
// use one renew it with a key kept off their host (x-session-spec §8.3).
const NarrowSessionMaxMsgTypes = 2

// NarrowSessionMsgTypes are the only message types a narrow session may
// name (SES-103). Narrowness is judged by what the types do, not just how
// many there are: these are the unattended-daemon messages that move no
// SPARK and exercise no bonded-role power over other people's content
// (checkpoints, bridge submissions and attestations, content
// verification). A key naming anything else, such as the artifact mint
// types (each mint takes a deposit from the granter) or a sentinel action,
// keeps the max_expiration lifetime however few types it names. Adding a
// type here is a chain upgrade.
var NarrowSessionMsgTypes = map[string]bool{
	"/sparkdream.service.v1.MsgSubmitCheckpoint":          true,
	"/sparkdream.federation.v1.MsgSubmitFederatedContent": true,
	"/sparkdream.federation.v1.MsgAttestOutbound":         true,
	"/sparkdream.federation.v1.MsgVerifyContent":          true,
}

// NarrowSessionProfiles are the message sets of unattended workers that
// need more than NarrowSessionMaxMsgTypes types, or types that must not be
// mixed freely with the daemon types of NarrowSessionMsgTypes (adding them
// there would let one key pair them with a bridge's or a verifier's
// messages). A session key naming only
// types of one profile is narrow however many of them it names; types of
// two profiles, or a profile type beside any other, are not. A profile
// follows the rule of NarrowSessionMsgTypes: its messages move none of the
// granter's SPARK and each power over other people's requests is capped
// per window by the owning module. Adding a profile is a chain upgrade.
//
// The profiles are the storage operator worker (cmd/storageworker,
// x-storage-spec §10): the four operator messages of x/storage and the
// checkpoint that says the worker runs; and the content scanner worker of
// an approved storage scanner (cmd/contentscan with CS_STORAGE,
// content-scanning.md): MsgFlagRemoved and the same checkpoint.
var NarrowSessionProfiles = []map[string]bool{
	narrowProfile(storagetypes.OperatorWorkerMsgTypeURLs(), "/sparkdream.service.v1.MsgSubmitCheckpoint"),
	narrowProfile(storagetypes.ScannerWorkerMsgTypeURLs(), "/sparkdream.service.v1.MsgSubmitCheckpoint"),
}

func narrowProfile(msgTypes []string, more ...string) map[string]bool {
	profile := make(map[string]bool, len(msgTypes)+len(more))
	for _, t := range append(msgTypes, more...) {
		profile[t] = true
	}
	return profile
}

func allIn(msgTypes []string, set map[string]bool) bool {
	for _, t := range msgTypes {
		if !set[t] {
			return false
		}
	}
	return true
}

// IsNarrowSession reports whether a session key naming msgTypes counts as
// narrow: no allow_self_revoke, and either 1..NarrowSessionMaxMsgTypes
// types, all in NarrowSessionMsgTypes, or any number of types of one of
// the NarrowSessionProfiles.
func IsNarrowSession(msgTypes []string, allowSelfRevoke bool) bool {
	if allowSelfRevoke || len(msgTypes) == 0 {
		return false
	}
	if len(msgTypes) <= NarrowSessionMaxMsgTypes && allIn(msgTypes, NarrowSessionMsgTypes) {
		return true
	}
	for _, profile := range NarrowSessionProfiles {
		if allIn(msgTypes, profile) {
			return true
		}
	}
	return false
}

// SessionMaxExpiration returns how long a session key naming msgTypes may
// live.
func (p Params) SessionMaxExpiration(msgTypes []string, allowSelfRevoke bool) time.Duration {
	if IsNarrowSession(msgTypes, allowSelfRevoke) {
		return p.NarrowSessionMaxExpiration
	}
	return p.MaxExpiration
}

// MaxParamSpendLimitAmount caps max_spend_limit_amount (10,000 SPARK in
// micro-units): a session's fee budget, not a treasury.
var MaxParamSpendLimitAmount = sdkmath.NewInt(10_000_000_000)

// MinParamOneshotGasPrice floors oneshot_gas_price so a oneshot's deposit
// always prices its gas (a zero price leaves only the creation fee).
var MinParamOneshotGasPrice = sdkmath.LegacyMustNewDecFromStr("0.0001")

// Validate validates the set of params.
func (p Params) Validate() error {
	if err := p.validateCeilings(); err != nil {
		return err
	}
	if p.MaxSessionsPerGranter == 0 {
		return fmt.Errorf("max_sessions_per_granter must be > 0")
	}
	if p.MaxMsgTypesPerSession == 0 {
		return fmt.Errorf("max_msg_types_per_session must be > 0")
	}
	if p.MaxExpiration <= 0 {
		return fmt.Errorf("max_expiration must be > 0")
	}
	if p.NarrowSessionMaxExpiration < p.MaxExpiration {
		return fmt.Errorf("narrow_session_max_expiration (%s) must be >= max_expiration (%s)",
			p.NarrowSessionMaxExpiration, p.MaxExpiration)
	}
	if p.MaxSpendLimitAmount.IsNil() || !p.MaxSpendLimitAmount.IsPositive() {
		return fmt.Errorf("max_spend_limit_amount must be positive, got %s", p.MaxSpendLimitAmount)
	}
	if p.MaxExecCount == 0 {
		return fmt.Errorf("max_exec_count must be > 0")
	}
	if len(p.MaxAllowedMsgTypes) == 0 {
		return fmt.Errorf("max_allowed_msg_types must not be empty")
	}
	if len(p.AllowedMsgTypes) == 0 {
		return fmt.Errorf("allowed_msg_types must not be empty")
	}

	// --- RecurringPull / cross-type ---
	if p.MinRecurringPeriodSeconds <= 0 {
		return fmt.Errorf("min_recurring_period_seconds must be > 0")
	}
	if p.MaxRecurringDurationSeconds <= 0 {
		return fmt.Errorf("max_recurring_duration_seconds must be > 0")
	}
	if p.MaxRecurringPullsPerGranter == 0 {
		return fmt.Errorf("max_recurring_pulls_per_granter must be > 0")
	}
	if p.MinAllowancePeriodSeconds <= 0 {
		return fmt.Errorf("min_allowance_period_seconds must be > 0")
	}
	if p.MaxAllowancesPerGranter == 0 {
		return fmt.Errorf("max_allowances_per_granter must be > 0")
	}
	if p.MaxAllowanceRecipientList == 0 {
		return fmt.Errorf("max_allowance_recipient_list must be > 0")
	}
	if p.MinPullAmount == "" {
		return fmt.Errorf("min_pull_amount must be set")
	}
	if minPull, ok := sdkmath.NewIntFromString(p.MinPullAmount); !ok || minPull.IsNegative() {
		return fmt.Errorf("min_pull_amount must parse as a non-negative sdk.Int: %q", p.MinPullAmount)
	}

	// --- ScheduledOneshot ---
	if p.MinScheduleDelaySeconds <= 0 {
		return fmt.Errorf("min_schedule_delay_seconds must be > 0")
	}
	if p.MaxScheduleHorizonSeconds <= 0 {
		return fmt.Errorf("max_schedule_horizon_seconds must be > 0")
	}
	if p.FireToExpiryBufferSeconds <= 0 {
		return fmt.Errorf("fire_to_expiry_buffer_seconds must be > 0")
	}
	if p.MinScheduleDelaySeconds >= p.FireToExpiryBufferSeconds {
		return fmt.Errorf("min_schedule_delay_seconds (%d) must be < fire_to_expiry_buffer_seconds (%d)",
			p.MinScheduleDelaySeconds, p.FireToExpiryBufferSeconds)
	}
	if p.FireToExpiryBufferSeconds >= p.MaxScheduleHorizonSeconds {
		return fmt.Errorf("fire_to_expiry_buffer_seconds (%d) must be < max_schedule_horizon_seconds (%d)",
			p.FireToExpiryBufferSeconds, p.MaxScheduleHorizonSeconds)
	}
	if p.MaxPendingOneshotsPerGranter == 0 {
		return fmt.Errorf("max_pending_oneshots_per_granter must be > 0")
	}
	if p.MaxPausedOneshotsPerGranter == 0 {
		return fmt.Errorf("max_paused_oneshots_per_granter must be > 0")
	}
	if p.PausedOneshotTtlSeconds < 3_600 {
		return fmt.Errorf("paused_oneshot_ttl_seconds must be >= 3600 (1h floor); got %d", p.PausedOneshotTtlSeconds)
	}
	if p.MinOneshotExecGas == 0 {
		return fmt.Errorf("min_oneshot_exec_gas must be > 0")
	}
	if p.MaxOneshotExecGas < p.MinOneshotExecGas {
		return fmt.Errorf("max_oneshot_exec_gas (%d) must be >= min_oneshot_exec_gas (%d)",
			p.MaxOneshotExecGas, p.MinOneshotExecGas)
	}
	if p.OneshotGasPrice == "" {
		return fmt.Errorf("oneshot_gas_price must be set")
	}
	if dec, err := sdkmath.LegacyNewDecFromStr(p.OneshotGasPrice); err != nil || dec.IsNegative() {
		return fmt.Errorf("oneshot_gas_price must parse as a non-negative sdk.Dec: %q", p.OneshotGasPrice)
	}
	if p.MinOneshotDeposit < p.OneshotCreationFee {
		return fmt.Errorf("min_oneshot_deposit (%d) must be >= oneshot_creation_fee (%d)",
			p.MinOneshotDeposit, p.OneshotCreationFee)
	}
	if p.MaxEndblockerDispatchesPerPass == 0 {
		return fmt.Errorf("max_endblocker_dispatches_per_pass must be > 0")
	}

	if p.MaxGrantLifetimeSeconds <= 0 {
		return fmt.Errorf("max_grant_lifetime_seconds must be > 0")
	}
	// pending_grant_deposit is a uint64, so non-negative by construction;
	// it is bounded so a governance typo cannot make every unsolicited
	// session key cost more than a member's balance.
	if p.PendingGrantDeposit > MaxParamPendingGrantDeposit {
		return fmt.Errorf("pending_grant_deposit %d exceeds ceiling %d", p.PendingGrantDeposit, MaxParamPendingGrantDeposit)
	}

	// --- Module-bypass allowlist ---
	// Each entry must be a syntactically valid bech32 address; the
	// security guarantee is that whoever can edit Params has reviewed
	// these. Duplicates are rejected to keep the list canonical.
	seenAuth := make(map[string]bool, len(p.AuthorizedGrantCreators))
	for _, addr := range p.AuthorizedGrantCreators {
		if _, err := sdk.AccAddressFromBech32(addr); err != nil {
			return fmt.Errorf("authorized_grant_creators contains invalid address %q: %w", addr, err)
		}
		if seenAuth[addr] {
			return fmt.Errorf("duplicate authorized_grant_creators entry: %s", addr)
		}
		seenAuth[addr] = true
	}
	if p.MaxGrantLifetimeSeconds < p.MaxRecurringDurationSeconds {
		return fmt.Errorf("max_grant_lifetime_seconds (%d) must be >= max_recurring_duration_seconds (%d)",
			p.MaxGrantLifetimeSeconds, p.MaxRecurringDurationSeconds)
	}
	// allowed_denoms is the "additional permitted denoms" list — the chain's
	// bond denom is implicitly allowed regardless. Empty (the default) means
	// only the bond denom is allowed. The forbidden-DREAM check moves to
	// per-grant validation in the keeper, where the chain's dream denom is
	// resolved at runtime via x/identity.
	seenDenom := make(map[string]bool, len(p.AllowedDenoms))
	for _, d := range p.AllowedDenoms {
		if err := sdk.ValidateDenom(d); err != nil {
			return fmt.Errorf("allowed_denoms contains invalid denom %q: %w", d, err)
		}
		if seenDenom[d] {
			return fmt.Errorf("duplicate denom in allowed_denoms: %s", d)
		}
		seenDenom[d] = true
	}

	// Check for NonDelegableSessionMsgs in ceiling
	for _, msgType := range p.MaxAllowedMsgTypes {
		if NonDelegableSessionMsgs[msgType] {
			return fmt.Errorf("max_allowed_msg_types contains non-delegable message: %s", msgType)
		}
	}

	// Check for NonDelegableSessionMsgs in active list
	for _, msgType := range p.AllowedMsgTypes {
		if NonDelegableSessionMsgs[msgType] {
			return fmt.Errorf("allowed_msg_types contains non-delegable message: %s", msgType)
		}
	}

	// Check for foreign msgs that must never be delegable.
	for _, msgType := range p.MaxAllowedMsgTypes {
		if ForbiddenAllowlistMsgs[msgType] {
			return fmt.Errorf("max_allowed_msg_types contains forbidden message: %s", msgType)
		}
	}
	for _, msgType := range p.AllowedMsgTypes {
		if ForbiddenAllowlistMsgs[msgType] {
			return fmt.Errorf("allowed_msg_types contains forbidden message: %s", msgType)
		}
	}

	// Check allowed_msg_types is subset of max_allowed_msg_types
	ceilingSet := make(map[string]bool, len(p.MaxAllowedMsgTypes))
	for _, msgType := range p.MaxAllowedMsgTypes {
		ceilingSet[msgType] = true
	}
	for _, msgType := range p.AllowedMsgTypes {
		if !ceilingSet[msgType] {
			return fmt.Errorf("allowed_msg_types contains type not in ceiling: %s", msgType)
		}
	}

	// Check for duplicates in ceiling
	seen := make(map[string]bool, len(p.MaxAllowedMsgTypes))
	for _, msgType := range p.MaxAllowedMsgTypes {
		if seen[msgType] {
			return fmt.Errorf("duplicate in max_allowed_msg_types: %s", msgType)
		}
		seen[msgType] = true
	}

	// Check for duplicates in active list
	seen = make(map[string]bool, len(p.AllowedMsgTypes))
	for _, msgType := range p.AllowedMsgTypes {
		if seen[msgType] {
			return fmt.Errorf("duplicate in allowed_msg_types: %s", msgType)
		}
		seen[msgType] = true
	}

	return nil
}

// DefaultSessionOperationalParams returns default operational params.
func DefaultSessionOperationalParams() SessionOperationalParams {
	active := make([]string, len(DefaultAllowedMsgTypes))
	copy(active, DefaultAllowedMsgTypes)

	return SessionOperationalParams{
		AllowedMsgTypes:                active,
		MaxSessionsPerGranter:          DefaultMaxSessionsPerGranter,
		MaxMsgTypesPerSession:          DefaultMaxMsgTypesPerSession,
		MaxExpiration:                  DefaultMaxExpiration,
		NarrowSessionMaxExpiration:     DefaultNarrowSessionMaxExpiration,
		MaxSpendLimitAmount:            DefaultMaxSpendLimitAmount,
		MaxExecCount:                   DefaultMaxExecCount,
		MinRecurringPeriodSeconds:      DefaultMinRecurringPeriodSeconds,
		MaxRecurringDurationSeconds:    DefaultMaxRecurringDurationSeconds,
		MaxRecurringPullsPerGranter:    DefaultMaxRecurringPullsPerGranter,
		MinAllowancePeriodSeconds:      DefaultMinAllowancePeriodSeconds,
		MaxAllowancesPerGranter:        DefaultMaxAllowancesPerGranter,
		MaxAllowanceRecipientList:      DefaultMaxAllowanceRecipientList,
		MinPullAmount:                  DefaultMinPullAmount,
		MinScheduleDelaySeconds:        DefaultMinScheduleDelaySeconds,
		MaxScheduleHorizonSeconds:      DefaultMaxScheduleHorizonSeconds,
		FireToExpiryBufferSeconds:      DefaultFireToExpiryBufferSeconds,
		MaxPendingOneshotsPerGranter:   DefaultMaxPendingOneshotsPerGranter,
		MaxPausedOneshotsPerGranter:    DefaultMaxPausedOneshotsPerGranter,
		PausedOneshotTtlSeconds:        DefaultPausedOneshotTtlSeconds,
		MinOneshotExecGas:              DefaultMinOneshotExecGas,
		MaxOneshotExecGas:              DefaultMaxOneshotExecGas,
		OneshotGasPrice:                DefaultOneshotGasPrice,
		OneshotCreationFee:             DefaultOneshotCreationFee,
		MinOneshotDeposit:              DefaultMinOneshotDeposit,
		MaxEndblockerDispatchesPerPass: DefaultMaxEndblockerDispatchesPerPass,
		AllowedDenoms:                  append([]string(nil), DefaultAllowedDenoms...),
		MaxGrantLifetimeSeconds:        DefaultMaxGrantLifetimeSeconds,
	}
}

// ApplyOperationalParams applies operational params to the full params,
// preserving governance-only fields (max_allowed_msg_types).
func (p Params) ApplyOperationalParams(op SessionOperationalParams) Params {
	p.AllowedMsgTypes = op.AllowedMsgTypes
	p.MaxSessionsPerGranter = op.MaxSessionsPerGranter
	p.MaxMsgTypesPerSession = op.MaxMsgTypesPerSession
	p.MaxExpiration = op.MaxExpiration
	p.NarrowSessionMaxExpiration = op.NarrowSessionMaxExpiration
	p.MaxSpendLimitAmount = op.MaxSpendLimitAmount
	p.MaxExecCount = op.MaxExecCount
	p.MinRecurringPeriodSeconds = op.MinRecurringPeriodSeconds
	p.MaxRecurringDurationSeconds = op.MaxRecurringDurationSeconds
	p.MaxRecurringPullsPerGranter = op.MaxRecurringPullsPerGranter
	p.MinAllowancePeriodSeconds = op.MinAllowancePeriodSeconds
	p.MaxAllowancesPerGranter = op.MaxAllowancesPerGranter
	p.MaxAllowanceRecipientList = op.MaxAllowanceRecipientList
	p.MinPullAmount = op.MinPullAmount
	p.MinScheduleDelaySeconds = op.MinScheduleDelaySeconds
	p.MaxScheduleHorizonSeconds = op.MaxScheduleHorizonSeconds
	p.FireToExpiryBufferSeconds = op.FireToExpiryBufferSeconds
	p.MaxPendingOneshotsPerGranter = op.MaxPendingOneshotsPerGranter
	p.MaxPausedOneshotsPerGranter = op.MaxPausedOneshotsPerGranter
	p.PausedOneshotTtlSeconds = op.PausedOneshotTtlSeconds
	p.MinOneshotExecGas = op.MinOneshotExecGas
	p.MaxOneshotExecGas = op.MaxOneshotExecGas
	p.OneshotGasPrice = op.OneshotGasPrice
	p.OneshotCreationFee = op.OneshotCreationFee
	p.MinOneshotDeposit = op.MinOneshotDeposit
	p.MaxEndblockerDispatchesPerPass = op.MaxEndblockerDispatchesPerPass
	p.AllowedDenoms = op.AllowedDenoms
	p.MaxGrantLifetimeSeconds = op.MaxGrantLifetimeSeconds
	return p
}

// ExtractOperationalParams extracts the operational params subset from full params.
func (p Params) ExtractOperationalParams() SessionOperationalParams {
	return SessionOperationalParams{
		AllowedMsgTypes:                p.AllowedMsgTypes,
		MaxSessionsPerGranter:          p.MaxSessionsPerGranter,
		MaxMsgTypesPerSession:          p.MaxMsgTypesPerSession,
		MaxExpiration:                  p.MaxExpiration,
		NarrowSessionMaxExpiration:     p.NarrowSessionMaxExpiration,
		MaxSpendLimitAmount:            p.MaxSpendLimitAmount,
		MaxExecCount:                   p.MaxExecCount,
		MinRecurringPeriodSeconds:      p.MinRecurringPeriodSeconds,
		MaxRecurringDurationSeconds:    p.MaxRecurringDurationSeconds,
		MaxRecurringPullsPerGranter:    p.MaxRecurringPullsPerGranter,
		MinAllowancePeriodSeconds:      p.MinAllowancePeriodSeconds,
		MaxAllowancesPerGranter:        p.MaxAllowancesPerGranter,
		MaxAllowanceRecipientList:      p.MaxAllowanceRecipientList,
		MinPullAmount:                  p.MinPullAmount,
		MinScheduleDelaySeconds:        p.MinScheduleDelaySeconds,
		MaxScheduleHorizonSeconds:      p.MaxScheduleHorizonSeconds,
		FireToExpiryBufferSeconds:      p.FireToExpiryBufferSeconds,
		MaxPendingOneshotsPerGranter:   p.MaxPendingOneshotsPerGranter,
		MaxPausedOneshotsPerGranter:    p.MaxPausedOneshotsPerGranter,
		PausedOneshotTtlSeconds:        p.PausedOneshotTtlSeconds,
		MinOneshotExecGas:              p.MinOneshotExecGas,
		MaxOneshotExecGas:              p.MaxOneshotExecGas,
		OneshotGasPrice:                p.OneshotGasPrice,
		OneshotCreationFee:             p.OneshotCreationFee,
		MinOneshotDeposit:              p.MinOneshotDeposit,
		MaxEndblockerDispatchesPerPass: p.MaxEndblockerDispatchesPerPass,
		AllowedDenoms:                  p.AllowedDenoms,
		MaxGrantLifetimeSeconds:        p.MaxGrantLifetimeSeconds,
	}
}

// validateCeilings enforces the compiled ceilings above.
func (p Params) validateCeilings() error {
	switch {
	case p.MaxSessionsPerGranter > MaxParamSessionsPerGranter:
		return fmt.Errorf("max_sessions_per_granter %d exceeds ceiling %d", p.MaxSessionsPerGranter, MaxParamSessionsPerGranter)
	case p.MaxMsgTypesPerSession > MaxParamMsgTypesPerSession:
		return fmt.Errorf("max_msg_types_per_session %d exceeds ceiling %d", p.MaxMsgTypesPerSession, MaxParamMsgTypesPerSession)
	case p.MaxExpiration > MaxParamExpiration:
		return fmt.Errorf("max_expiration %s exceeds ceiling %s", p.MaxExpiration, MaxParamExpiration)
	case p.NarrowSessionMaxExpiration > MaxParamExpiration:
		return fmt.Errorf("narrow_session_max_expiration %s exceeds ceiling %s", p.NarrowSessionMaxExpiration, MaxParamExpiration)
	case p.MaxExecCount > MaxParamExecCount:
		return fmt.Errorf("max_exec_count %d exceeds ceiling %d", p.MaxExecCount, MaxParamExecCount)
	case p.MaxOneshotExecGas > MaxParamOneshotExecGas:
		return fmt.Errorf("max_oneshot_exec_gas %d exceeds ceiling %d", p.MaxOneshotExecGas, MaxParamOneshotExecGas)
	case p.MaxEndblockerDispatchesPerPass > MaxParamEndblockerDispatchesPerPass:
		return fmt.Errorf("max_endblocker_dispatches_per_pass %d exceeds ceiling %d", p.MaxEndblockerDispatchesPerPass, MaxParamEndblockerDispatchesPerPass)
	case p.MaxPendingOneshotsPerGranter > MaxParamPendingOneshotsPerGranter:
		return fmt.Errorf("max_pending_oneshots_per_granter %d exceeds ceiling %d", p.MaxPendingOneshotsPerGranter, MaxParamPendingOneshotsPerGranter)
	case p.MaxPausedOneshotsPerGranter > MaxParamPausedOneshotsPerGranter:
		return fmt.Errorf("max_paused_oneshots_per_granter %d exceeds ceiling %d", p.MaxPausedOneshotsPerGranter, MaxParamPausedOneshotsPerGranter)
	case p.MaxGrantLifetimeSeconds > MaxParamGrantLifetimeSeconds:
		return fmt.Errorf("max_grant_lifetime_seconds %d exceeds ceiling %d", p.MaxGrantLifetimeSeconds, MaxParamGrantLifetimeSeconds)
	}
	if !p.MaxSpendLimitAmount.IsNil() && p.MaxSpendLimitAmount.GT(MaxParamSpendLimitAmount) {
		return fmt.Errorf("max_spend_limit_amount %s exceeds ceiling %s", p.MaxSpendLimitAmount, MaxParamSpendLimitAmount)
	}
	if p.OneshotGasPrice != "" {
		if dec, err := sdkmath.LegacyNewDecFromStr(p.OneshotGasPrice); err == nil && dec.LT(MinParamOneshotGasPrice) {
			return fmt.Errorf("oneshot_gas_price %s is below the floor %s", dec, MinParamOneshotGasPrice)
		}
	}
	return nil
}
