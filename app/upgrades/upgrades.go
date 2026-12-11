// Package upgrades lists the chain's named software upgrades. Each entry is
// what an x/upgrade plan of the same name runs when the chain reaches the
// plan's height on the new binary (docs/chain-upgrades.md).
//
// A release adds at most one entry: x/upgrade panics on a binary that already
// holds the handler of a plan still pending, so every consensus change in a
// release folds into that release's one upgrade until a network applies it.
// Entries stay listed after they are applied, so a node replaying history
// through the upgrade height on this binary still finds its handler.
package upgrades

import (
	"context"

	storetypes "cosmossdk.io/store/types"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/types/module"
)

// Upgrade is one named upgrade: the handler x/upgrade runs at the plan
// height, and the stores the upgrade adds, renames or deletes.
type Upgrade struct {
	Name string
	// StoreUpgrades: stores added, renamed or deleted at the upgrade height;
	// empty when no module store changes.
	StoreUpgrades storetypes.StoreUpgrades
	// Handler builds the upgrade handler from the app's module manager.
	Handler func(mm *module.Manager, cfg module.Configurator) upgradetypes.UpgradeHandler
}

// RunMigrations is the handler for an upgrade whose state changes, if any,
// are module migrations registered under a bumped ConsensusVersion.
func RunMigrations(mm *module.Manager, cfg module.Configurator) upgradetypes.UpgradeHandler {
	return func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
		return mm.RunMigrations(ctx, cfg, fromVM)
	}
}

// All is every upgrade this binary can apply, oldest first.
var All = []Upgrade{
	// x/blog v2: builds the pinned post index behind Query/ListPinnedPosts.
	// x/session v2: admits the x/rep work and staking messages to the session
	// allowlist (sessiontypes.RepWorkMsgTypes), whose ceiling only an upgrade
	// can raise. Applied by the testnet at block 169,850 (v1.1.1), so the
	// entry is closed: later consensus changes go in the next one.
	//
	// x/storage: a new module (its store is added here and its InitGenesis
	// runs with the default genesis: params and the arweave backend).
	// x/service v2 writes the storage-arweave service type, x/session v2
	// also admits the storage worker messages, and x/commons v3 gives the
	// Commons Council and its Operations Committee the storage council
	// messages (docs/x-storage-spec.md, "Genesis, module account and upgrade").
	//
	// x/commons v3 also gives the Technical and Ecosystem Councils (standard
	// and veto policies) the messages to hold their Commons Supervisory
	// Board seats, and the release carries the veto-seat and golden-share
	// recusal rules (x/commons/keeper/veto_seat.go; no stored state).
	//
	// x/rep: Params.Validate now requires council_migration_delay to be
	// positive and at least recovery_migration_delay. Validation only, no
	// migration: stored params are untouched, so a network keeps its
	// council delay until governance changes it (the new 7-day default, 2
	// days on testnet and 1 on devnet, reaches only a fresh genesis).
	//
	// Treasury staking (x/commons/keeper/treasury_staking.go,
	// docs/x-commons-spec.md "Treasury staking"): x/commons v4 gives the
	// three councils and their Operations Committees the messages to
	// delegate treasury SPARK to validators. With no stored state to
	// migrate, the release also carries the x/gov tally that gives treasury
	// stake no voting power (app/gov_tally.go), the raw staking messages
	// added to the commons forbidden list, and the wind-down queue for the
	// stake of a deleted group (a new prefix in the commons store, empty
	// until a staked group is deleted).
	{
		Name:          "storage-pinned-index-rep-sessions",
		Handler:       RunMigrations,
		StoreUpgrades: storetypes.StoreUpgrades{Added: []string{"storage"}},
	},
	// x/forum v2: a reversed thread move no longer re-indexes a root that
	// was deleted while the move appeal was open (setRootCategory), and the
	// migration removes the entries that left in the per-category root index
	// (RootsByCategory), where a deleted thread kept counting toward its
	// category.
	//
	// x/commons v5 and the x/service controller rule: the Technical and
	// Ecosystem Operations Committees get MsgResolveReport and
	// MsgResolveReportByJury, and their councils the second, so that each
	// can be the controller of service operators as the Commons Operations
	// Committee is (the Technical one is the chain archivers'). The release
	// also makes x/service ask an operator's own controller about a jury's
	// verdict instead of the Commons Operations Committee
	// (x/service/keeper/msg_server_resolve_report_by_jury.go; no stored
	// state). A network that granted the messages by an x/gov proposal
	// ahead of the upgrade keeps its entries.
	//
	// The same migration makes the Technical Operations Committee the body
	// that can control x/storage operators (approve, remove, void a
	// completion) and moves the storage price message to it from the
	// Commons Operations Committee; x/storage takes MsgUpdateOperationalParams
	// from the Technical committee with this release (no stored state).
	//
	// Idle-bond limits (x/rep/keeper/role_idle_sweep.go, docs/x-rep-spec.md
	// "Idle-bond limits"): every bonded role gets a bond cap and an idle
	// window, as two governance-only params in the role's owning module
	// (x/forum sentinel, x/collect curator, x/federation verifier, x/rep
	// reviewer) projected into BondedRoleConfig. x/forum v2 (the same
	// migration as above), x/collect v2, x/federation v2 and x/rep v2 set
	// the params to the build's defaults, since new params decode as unset
	// on a running network, and write the role configs through again. The
	// release also carries the per-epoch sweep that queues an idle or
	// over-cap bond for unbonding (a new item in the rep store, written on
	// the first block), the cap check in MsgBondRole, and the x/forum and
	// x/collect MsgUpdateParams handlers now writing their role config
	// through.
	//
	// Invitations and trust levels (docs/x-rep-spec.md "Invitation stake"),
	// logic only, no migration: an accepted invitation's stake now stays
	// locked until the invitee reaches PROVISIONAL, is zeroed or the
	// accountability window closes (a new field on the invitation record
	// and a new index in the rep store, both empty for invitations accepted
	// before the upgrade, which keep the old rule); a proven invitee returns
	// an invitation credit; and completed initiatives count with interims
	// toward PROVISIONAL and ESTABLISHED. invitation_stake_burn_rate leaves
	// RepOperationalParams (governance only) and its default moves from 10%
	// to 15%: the x/rep v2 migration moves a network still on 10%.
	//
	// Per-member limits on shared budgets (docs/x-rep-spec.md, same title):
	// a per-holder cap on what a bonded role's SPARK pool pays per epoch,
	// one member's share of the season's initiative mint cap (counted on
	// two new member fields, read as zero on existing records), and
	// trust-level weights on external conviction, which lower what an
	// initiative already open holds toward its external floor wherever its
	// backers are NEW or PROVISIONAL. All are new governance-only x/rep
	// params, set to the build's defaults by the x/rep v2 migration. x/season
	// v2 sets retro_reward_max_recipient_share, the share of a season's
	// retro funding budget one member may receive.
	//
	// SPARK pay for completed initiatives (x/rep/keeper/spark_pay.go,
	// docs/x-rep-spec.md "SPARK pay"): a council that approves a
	// budget-backed project with approved_spark now escrows that SPARK from
	// its treasury, initiatives reserve from it (new fields on the project
	// and initiative records, read as zero on existing ones) and the
	// assignee is paid on completion; any member or group may also sponsor
	// an initiative with its own SPARK (a new collection in the rep store).
	// The x/rep v2 migration sets the per-tier max_spark caps and
	// min_initiative_sponsorship, which decode as unset, and clears every
	// approved_spark recorded before this release, for which no SPARK was
	// ever escrowed. x/commons v5 gives the six bodies with a treasury the
	// two sponsorship messages, and the three councils
	// MsgApproveProjectBudget, which their Operations Committees always
	// held and x/rep already accepts from a council's policy.
	//
	// Testnet season length (reptypes.SeasonRescale, docs/x-season-spec.md
	// "Testnet season length"): on the testnet build only, the x/season and
	// x/rep v2 migrations move the season from 75 to 350 epochs (7.5 days to
	// five weeks) together with the invitation accountability window, the
	// seasons required for TRUSTED and the reputation decay rate, each only
	// where the network still holds the old value. The testnet binary
	// compiles a wider alias dedup horizon (450 epochs) to admit it. A no-op
	// on every other build.
	//
	// Pre-upgrade economic & anti-collusion hardening (folded into this
	// unapplied release): x/rep v2 adds spark_conviction_weight, Layer 1
	// session-key SPARK/stake ceilings, established_min_reviewed_initiatives,
	// post_completion_audit_bps, and max_treasury_sponsorship_slots; x/season
	// v2 locks epoch_blocks/season_duration_epochs to gov-only and sets
	// retro_reward_min_stakers_for_full_floor; x/forum v2 sets curation pair
	// cooldown and epoch/season caps; x/federation v2 sets
	// max_verifications_per_source_per_epoch; x/futarchy v1->v2 sets
	// min_resolution_volume and twap_warmup_bps; x/shield v1->v2 activates
	// ESTABLISHED+ anonymous whistleblower challenges on MsgCreateChallenge.
	//
	// Storage worker session keys (sessiontypes.NarrowSessionProfiles,
	// docs/x-session-spec.md §8.3), logic only, no migration: a session key
	// naming only the storage operator worker's five messages may live up
	// to narrow_session_max_expiration (30 days) instead of max_expiration.
	//
	// Applied by the testnet at block 313,760 (v1.1.2), so the entry is
	// closed: later consensus changes go in the next one.
	{
		Name:    "forum-category-index",
		Handler: RunMigrations,
	},
	// Content scanner session keys (sessiontypes.NarrowSessionProfiles,
	// docs/x-session-spec.md §8.3), logic only, no migration: a session key
	// naming only an approved storage scanner's MsgFlagRemoved and
	// MsgSubmitCheckpoint, the two messages its worker signs, may live up to
	// narrow_session_max_expiration (30 days) instead of max_expiration
	// (7 days). A node on the old binary would refuse such a grant.
	//
	// x/gov tally records (app/gov_tally_record.go, docs/x-commons-spec.md
	// "x/gov tally records"), logic only, no migration: the tally that ends
	// a proposal's voting period now writes what the proposal was measured
	// against (bonded stake, thresholds, the params each parameter update
	// replaced) to a new prefix in the commons store, read through
	// Query/GovTallyRecord. Proposals tallied before the upgrade have no
	// record.
	//
	// Group proposal results (docs/x-commons-spec.md §3.5), logic only, no
	// migration: a commons proposal that leaves SUBMITTED now carries the
	// vote as it was counted (a new field on the proposal record, unset on
	// proposals that closed before the upgrade), and the proposal queries
	// report that instead of recounting the votes against the group's
	// current members.
	//
	// Nominations as one member, one voice (docs/x-season-spec.md
	// "Retroactive Public Goods Funding"): MsgNominate now opens a
	// nomination or adds the signer's support to the one the content
	// already has, MsgStakeNomination and MsgUnstakeNomination are gone
	// (MsgWithdrawNomination takes support back), the nominations with the
	// most counted supporters share the budget, and the reward is paid to
	// the content's author instead of the nominator. Support is refused one
	// invitation hop from the author and for a second nomination of the
	// same author, and support two members trade does not count. x/season
	// v3 unlocks every DREAM stake on a nomination back to its staker,
	// rebuilds the nomination indexes around support records (new prefixes
	// in the season store), sets retro_reward_min_supporters and
	// xp_nomination, which decode as zero, and moves
	// nomination_min_trust_level from ESTABLISHED to PROVISIONAL where a
	// network still holds the old default. The stake params are removed
	// (their tags reserved) and the RETURN_NOMINATION_STAKES transition
	// phase is retired: a transition found in it continues at SNAPSHOT.
	//
	// Cheap rep epoch (x/rep/keeper/params_item.go, docs/x-rep-spec.md
	// "Reading the epoch"): rep keeps a copy of params.epoch_blocks beside
	// its params, written with every params write (a new item in the rep
	// store), and GetCurrentEpoch reads it instead of the whole params. x/rep
	// v3 writes the copy by rewriting the params; until then the epoch is
	// read from the params, so only the gas differs. Logic only otherwise:
	// several rep paths stop reading the params twice, and RecentAddressesOf
	// reads the epoch only for a member who migrated keys.
	//
	// Content reputation (x/rep/keeper/content_rep.go, docs/x-rep-spec.md
	// "Content reputation"): backing content is one stake everywhere. A
	// conviction stake (MsgStake on a blog post, a blog reply, a forum post
	// or a collection) now also earns the content's author per-tag
	// reputation each rep epoch when the staker is ESTABLISHED or higher,
	// the author is an active member, the content is live and, for dreams
	// and dream replies, the author bond is at least
	// content_rep_min_author_bond; one author is credited at most
	// max_content_rep_per_author_per_epoch per epoch. What each item earned
	// is kept per item (new prefixes in the rep store: the per-item
	// record, the per-author cap counter and the two pass times) and taken back
	// when a verdict against the content stands: a sentinel hide on a forum
	// post or a collection, or an upheld content challenge, which also bars
	// the item from earning again. An author who deletes their own post,
	// reply or collection, or takes a dream's bond below the minimum,
	// forfeits what it earned. A post with no
	// tags is credited under its thread root's tags, else under the
	// reserved tag "untagged". The x/rep v3 migration sets the three new
	// governance params, which decode as unset (unset, nothing is
	// credited), and reserves that tag.
	//
	// x/forum v3 retires forum's own post conviction stake, which this
	// replaces: MsgStakePostConviction, MsgReleasePostConviction and the
	// three stake queries are gone, as are the five stake params and the
	// stake genesis fields (tags reserved). The migration unlocks every
	// stake back to its staker in full, whatever lock time was left and
	// without the staker slash, adds the reputation each stake had credited
	// to x/rep's per-content record (bounded by what the author holds, and
	// skipping stakes a standing hide had already slashed) so a later
	// standing hide still takes it back, takes it back at once for posts
	// whose hide had already stood,
	// and clears the mechanism's collections. A node on this binary cannot
	// decode a historical transaction that carries one of the two removed
	// messages.
	//
	// Member polls (docs/x-forum-spec.md §18): a member at
	// poll_min_trust_level opens a non-binding poll attached to a thread
	// (MsgOpenPoll), other members at the poll's own trust level vote once
	// (MsgVotePoll, open or through x/shield) and the EndBlocker closes it
	// at its deadline (new prefixes in the forum store). The x/forum v3
	// migration also sets poll_min_trust_level, whose zero value would let
	// any member open one. x/shield v3 registers MsgVotePoll as a shielded
	// operation (nullifier domain 13, scoped to the poll) and x/session v3
	// admits the three poll messages to the session allowlist, whose
	// ceiling only an upgrade can raise (and, with them, MsgSetProfile
	// below).
	//
	// Discussion subjects (docs/x-forum-spec.md §19): a thread says what it
	// is about with content references (Post.subjects, at creation or by
	// MsgSetThreadSubjects), the forum indexes them for the Discussions
	// query, and the subject's managers pin threads (MsgPinDiscussion,
	// MsgUnpinDiscussion). No forum migration: the new Post fields decode
	// as empty and the two collections use new prefixes in the forum
	// store. x/session v3 admits the three messages to the session
	// allowlist with the poll messages. x/collect checks an on-chain
	// item's reference the same way from this release (canonical
	// spelling, the content must exist and be shown, unknown kinds
	// refused; docs/x-collect-spec.md §3.8). Items already stored keep
	// their reference: the check runs only when one is written.
	//
	// Session key grantee accounts (docs/x-session-spec.md §9.5): creating
	// a session key now creates the grantee's account when it has none, so
	// a fresh key can sign its first exec with a known account number
	// without being funded (the SDK's SetPubKeyDecorator refuses an
	// unknown signer). The x/session v3 migration does the same for the
	// grantees of live session keys granted before the upgrade.
	//
	// Projects: the compiled ProjectCategory enum gives way to category
	// names governance lists in the x/rep param project_categories, a
	// proposal's council, category, text and tags are checked when it is
	// written, and the creator of a PROPOSED project may re-point it at
	// another council or change its category (MsgAmendProject). The x/rep
	// v3 migration sets the param, gives every stored project its
	// category_name from the enum value it was written with and rewrites
	// stored council names to their short form.
	//
	// Project admins and initiative offers: a project's creator names up
	// to 5 admins who accept the seat (MsgSetProjectAdmins,
	// MsgAcceptProjectAdmin, MsgResignProjectAdmin, MsgUpdateProject), a
	// third-party MsgAssignInitiative is an offer the member takes up
	// themself, and the Operations Committee the initiative handlers accept
	// is the project's own council's (completing for the assignee,
	// disapproving work and resolving a review escalation included; the
	// Ecosystem committee now counts where any committee seat does).
	// Initiative.apprentice, which no message ever set, is reserved. New
	// fields start empty on stored records: no migration. A stored
	// VerificationPolicy.requires_creator_approval, which no review could
	// meet, is no longer read and is refused on a new policy.
	// x/commons v6 gives the three councils the project management
	// messages their Operations Committees hold (MsgCancelProject,
	// MsgCompleteProject) and all six bodies MsgSetProjectAdmins, which
	// x/rep accepts from a body's policy only for an ACTIVE project whose
	// creator is no longer an active member. It also takes away two
	// entries their holders could never use: the Technical Operations
	// Committee's MsgVoteProposal and the Ecosystem Operations Committee's
	// MsgUpdateGroupConfig.
	//
	// Profile pointers and the retired season username (docs/x-season-spec.md
	// "Profile pointers", "Display Name"): a member's profile names a blog
	// post as their bio, a collection without collaborators as their links
	// and a single artifact token as their avatar (MsgSetProfile; new
	// fields on the profile record, unset on existing ones), read through
	// Query/Profile, which checks each pointer again on every read. x/blog
	// marks the post a profile names (a new field on the post record,
	// written only by x/season) and its list queries can leave marked posts
	// out. MsgSetUsername is gone, with the username fields of the profile
	// and the four username params (tags reserved): a member's handle is
	// their x/name primary name. The x/season v3 migration clears the
	// username index; names claimed as usernames stay in x/name as names
	// their members own. A node on this binary cannot decode a historical
	// transaction that carries MsgSetUsername.
	//
	// One display name (docs/x-name-spec.md §3.2, docs/x-season-spec.md
	// "Display Name"): x/name's unmoderated display name is gone
	// (MsgSetDisplayName there and OwnerInfo.display_name, tag reserved).
	// The x/name v2 migration rewrites every owner record without the
	// value (a record written with tag 4 decodes on this binary, which
	// skips the field) and deletes a record left with no primary name, no
	// scavengeable mark and no name owned; the x/session v3 migration takes
	// the message off the session allowlist. x/season's MsgSetDisplayName
	// now requires an active member (logic only; names already set stay).
	// A node on this binary cannot decode a historical transaction that
	// carries x/name's MsgSetDisplayName.
	//
	// Stored inner messages of removed types
	// (commontypes.RetiredMsgTypeURLs: the two messages above): a record
	// that carries one decodes from the store but no longer marshals to
	// JSON, which would fail list queries and a genesis export. The
	// x/session v3 migration deletes such scheduled execs and refunds
	// their deposits; the x/vault v2 migration deletes such proposals. The
	// x/commons v6 migration keeps the proposal, a permanent record, and
	// takes the message out of it; one still voting or awaiting execution
	// is closed FAILED, so the rest of it never runs alone.
	//
	// Applied by the devnet at block 508,000 and by the testnet at block
	// 407,100 (v1.1.3), so the entry is closed: later consensus changes go
	// in the next one.
	{
		Name:    "scanner-session-profile",
		Handler: RunMigrations,
	},
	// Inscriptions (docs/x-artifact-spec.md §3.17, §5.14, §7.28): x/artifact
	// stores PNG and JPEG files on chain (MsgInscribe) as immutable records
	// that classes, tokens and editions name with the uri
	// "inscription:<id>", which every uri field now accepts. New prefixes in
	// the artifact store, empty until the first inscription; the x/artifact
	// v2 migration sets the five inscription params, which would otherwise
	// decode as zero and fail validation. No message hides or deletes
	// an inscription.
	//
	// x/artifact has no moderation any more (docs/x-artifact-spec.md
	// §7.11): nothing hides, withholds or deletes a class, a token or an
	// edition. MsgHideContent, MsgUnhideContent and MsgAppealHide are out of
	// the Msg service (no handler; the types stay registered, so a
	// transaction in block history that carries one still decodes), with
	// the hide record queries, the moderation status of Class, Token and
	// Edition, the withheld flags of the views and the four sentinel hide
	// params (tags reserved). The same x/artifact v2 migration gives a
	// sentinel back the DREAM reserved on a hide still open and deletes
	// every hide record, index and queue; a record that was hidden shows
	// again (the status is no longer read), metadata a standing hide erased
	// stays erased. x/commons v7 takes the two hide messages out of every
	// stored allowlist and gives every council and standing
	// committee the messages to own an artifact class and inscribe an
	// image (ArtifactIssuerMsgs). x/rep no longer has a target for
	// GOV_ACTION_TYPE_ARTIFACT_HIDE: the same artifact migration closes
	// every appeal of that type still open as OVERTURNED, with the
	// appellant's bond refunded in full (rep's OverturnOpenAppeals).
	//
	// Applied by the devnet at block 585,900 and by the testnet at block
	// 451,300 (v1.1.4), so the entry is closed: later consensus changes go
	// in the next one.
	{
		Name:    "artifact-inscriptions",
		Handler: RunMigrations,
	},
	// x/session v4 admits MsgInscribe to the session allowlist
	// (sessiontypes.ArtifactInscribeMsgTypes), whose ceiling only an upgrade
	// can raise: the message carries the whole image, which a hardware
	// wallet cannot sign, so such a member inscribes through a session key.
	// The release also makes x/artifact debit the burned inscription fee
	// from the key's SPARK budget (no stored state).
	//
	// Free invitation acceptance (docs/x-rep-spec.md "Accepting without
	// funds"): MsgInviteMember now creates the invitee's account when it has
	// none, and the ante handler waives the fee of a tx that carries only
	// the MsgAcceptInvitation of a pending invitation, signed by its invitee
	// from an account that has never signed (rep/ante.InvitationFeeDecorator),
	// so a new address can join without being funded first. The x/rep v4
	// migration creates the missing accounts of the invitees of invitations
	// still pending.
	//
	// Not yet applied by any network, so later consensus changes of the
	// same release fold in here.
	{
		Name:    "session-inscribe",
		Handler: RunMigrations,
	},
}
