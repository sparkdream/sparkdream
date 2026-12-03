package types

import (
	"context"

	"cosmossdk.io/core/address"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commonstypes "sparkdream/x/commons/types"
	reptypes "sparkdream/x/rep/types"
)

// IdentityKeeper is the subset of x/identity that forum reads to resolve
// the chain's bond denom at runtime. Late-bound via SetIdentityKeeper
// from app.go; keeper.BondDenom panics if unwired.
type IdentityKeeper interface {
	IsIdentityKeeper() // marker — disambiguates from rep/session.Keeper for depinject
	BondDenom(ctx context.Context) string
}

// AuthKeeper defines the expected interface for the Auth module.
type AuthKeeper interface {
	AddressCodec() address.Codec
	GetAccount(context.Context, sdk.AccAddress) sdk.AccountI // only used for simulation
	// Methods imported from account should be defined here
}

// CommonsKeeper defines the expected interface for the Commons module.
// Used for group membership and policy verification.
type CommonsKeeper interface {
	// IsGroupPolicyMember checks if an address is a member of a group via its policy address.
	// The policyAddr is the group policy account address.
	IsGroupPolicyMember(ctx context.Context, policyAddr string, memberAddr string) (bool, error)

	// IsGroupPolicyAddress checks if the given address is a valid group policy address.
	IsGroupPolicyAddress(ctx context.Context, addr string) bool

	// IsCouncilAuthorized checks if addr is authorized via governance, council policy,
	// or committee membership. council: "commons"/"technical"/"ecosystem",
	// committee: "operations"/"governance"/"hr".
	IsCouncilAuthorized(ctx context.Context, addr string, council string, committee string) bool

	// IsCouncilOrCommitteePolicy accepts the gov authority or the council /
	// committee policy address (an executed proposal), never an individual
	// committee member. Used for value-moving and clock-setting operations.
	IsCouncilOrCommitteePolicy(ctx context.Context, addr string, council string, committee string) bool

	// GetCategory returns a shared content category by id and whether it exists.
	GetCategory(ctx context.Context, id uint64) (commonstypes.Category, bool)

	// HasCategory reports whether a category exists.
	HasCategory(ctx context.Context, id uint64) bool
}

// BankKeeper defines the expected interface for the Bank module.
type BankKeeper interface {
	SpendableCoins(context.Context, sdk.AccAddress) sdk.Coins
	SendCoins(ctx context.Context, fromAddr sdk.AccAddress, toAddr sdk.AccAddress, amt sdk.Coins) error
	SendCoinsFromAccountToModule(ctx context.Context, senderAddr sdk.AccAddress, recipientModule string, amt sdk.Coins) error
	SendCoinsFromModuleToAccount(ctx context.Context, senderModule string, recipientAddr sdk.AccAddress, amt sdk.Coins) error
	SendCoinsFromModuleToModule(ctx context.Context, senderModule, recipientModule string, amt sdk.Coins) error
	// Burner-only: the forum module account has no Minter permission.
	BurnCoins(ctx context.Context, moduleName string, amt sdk.Coins) error
}

// ParamSubspace defines the expected Subspace interface for parameters.
type ParamSubspace interface {
	Get(context.Context, []byte, interface{})
	Set(context.Context, []byte, interface{})
}

// RepKeeper defines the expected interface for the Rep module.
// This interface provides access to DREAM token operations and member management.
type RepKeeper interface {
	// DREAM token operations
	MintDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
	BurnDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
	LockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
	UnlockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
	// BurnLockedDREAM slashes locked DREAM: releases the lock and burns the
	// same amount in one step (a failed burn never leaves the lock released).
	BurnLockedDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
	GetBalance(ctx context.Context, addr sdk.AccAddress) (math.Int, error)
	TransferDREAM(ctx context.Context, sender, recipient sdk.AccAddress, amount math.Int, purpose reptypes.TransferPurpose) error

	// Member queries
	// Member treatment is gated on IsActiveMember (a zeroed member keeps its
	// record); IsMember is deliberately not part of this interface.
	IsActiveMember(ctx context.Context, addr sdk.AccAddress) bool
	GetMember(ctx context.Context, addr sdk.AccAddress) (reptypes.Member, error)
	GetTrustLevel(ctx context.Context, addr sdk.AccAddress) (reptypes.TrustLevel, error)
	GetReputationTier(ctx context.Context, addr sdk.AccAddress) (uint64, error)

	// Alias contract (member key migration, docs/x-rep-spec.md). Stored
	// addresses (authors, bounty creators, voters) are interpreted through
	// these; a tombstoned signer never passes CanActAs.
	CanActAs(ctx context.Context, signer, stored string) bool
	SameMember(ctx context.Context, a, b string) bool
	RecentAddressesOf(ctx context.Context, member string) []string
	AllAddressesOf(ctx context.Context, member string) []string

	// Member moderation
	ZeroMember(ctx context.Context, memberAddr sdk.AccAddress, reason string) error
	DemoteMember(ctx context.Context, memberAddr sdk.AccAddress, reason string) error

	// Appeal initiatives
	// CreateAppealInitiative creates a special initiative for jury-based appeal resolution.
	// initiativeType: type of appeal ("moderation_appeal", "sentinel_appeal", etc.)
	// payload: JSON-encoded appeal data
	// deadline: block height by which the appeal must be resolved
	// Returns the initiative ID or error.
	CreateAppealInitiative(ctx context.Context, initiativeType string, payload []byte, deadline int64) (uint64, error)

	// CreateGovActionAppeal charges the appellant the standard appeal bond,
	// opens a jury initiative, and records a pending GovActionAppeal that
	// resolves through x/rep's ResolveGovActionAppeal. Used by DisputePin to
	// route reply-pin disputes (ActionType REPLY_PIN) through the same audited
	// resolution path as lock/move/hide. Returns (appealID, initiativeID).
	CreateGovActionAppeal(ctx context.Context, actionType reptypes.GovActionType, actionTarget string, appellant sdk.AccAddress, reason string) (uint64, uint64, error)

	// Content conviction staking & author bonds
	GetContentConviction(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (math.LegacyDec, error)
	CreateAuthorBond(ctx context.Context, author sdk.AccAddress, targetType reptypes.StakeTargetType, targetID uint64, amount math.Int) (uint64, error)
	SlashAuthorBond(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) error

	// GetAuthorBond returns the author bond stake for a content item. Used by
	// MsgHidePost to snapshot the bond amount before slashing, so it can be
	// restored on reversal. Returns ErrAuthorBondNotFound (or similar) when
	// no bond is attached — callers should treat that as "nothing to record".
	GetAuthorBond(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (reptypes.Stake, error)

	// RestoreAuthorBond is the inverse of SlashAuthorBond used by reversal
	// paths (MsgUnhidePost / appeal-OVERTURNED). Mints `amount` DREAM to
	// `author` and re-locks it as a fresh author bond on `targetID`. The
	// round-trip (slash → restore) is net-zero on DREAM supply. No-op if a
	// bond already exists for the target (idempotent against accidental
	// double-restore).
	RestoreAuthorBond(ctx context.Context, author sdk.AccAddress, targetType reptypes.StakeTargetType, targetID uint64, amount math.Int) error

	// Initiative reference validation and linking for conviction propagation
	ValidateInitiativeReference(ctx context.Context, initiativeID uint64) error
	RegisterContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error
	RemoveContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error

	// Tag registry (owned by x/rep)
	TagExists(ctx context.Context, name string) (bool, error)
	IsReservedTag(ctx context.Context, name string) (bool, error)
	GetReservedTag(ctx context.Context, name string) (reptypes.ReservedTag, error)
	GetTag(ctx context.Context, name string) (reptypes.Tag, error)
	IncrementTagUsage(ctx context.Context, name string, timestamp int64) error
	DecrementTagUsage(ctx context.Context, name string) error
	SetReservedTag(ctx context.Context, rt reptypes.ReservedTag) error

	// Salvation counters (stored on rep's Member record)
	GetSalvationCounters(ctx context.Context, addr string) (epochSalvations uint32, lastEpoch int64, err error)
	UpdateSalvationCounters(ctx context.Context, addr string, epochSalvations uint32, lastEpoch int64) error

	// Bonded-role accountability (owned by x/rep).
	// Sentinel is the forum role keyed as ROLE_TYPE_CONTENT_SENTINEL.
	GetBondedRole(ctx context.Context, roleType reptypes.RoleType, addr string) (reptypes.BondedRole, error)
	// RecordRoleAction / RecordRoleOutcome / RoleOverturnCooldownUntil /
	// RoleEpochActionCount / GetRoleActivity are the shared RoleActivity
	// surface (owned by x/rep): forum reports actions and verdicts, and
	// reads back the shared cooldown + its own per-epoch caps (single
	// source of truth — no forum-local copies). See docs/x-rep-spec.md (RoleActivity).
	RecordRoleAction(ctx context.Context, roleType reptypes.RoleType, addr, kind string) error
	RecordRoleOutcome(ctx context.Context, roleType reptypes.RoleType, addr, kind string, upheld bool) error
	// RecordRoleRejection is an accuracy miss without a verdict: no streak,
	// no overturn cooldown, no demotion (REP-R-207). Used for an author's
	// rejection of a curation proposal.
	RecordRoleRejection(ctx context.Context, roleType reptypes.RoleType, addr, kind string) error
	RoleOverturnCooldownUntil(ctx context.Context, roleType reptypes.RoleType, addr string) int64
	RoleEpochActionCount(ctx context.Context, roleType reptypes.RoleType, addr, kind string) uint64
	GetRoleActivity(ctx context.Context, roleType reptypes.RoleType, addr string) (reptypes.RoleActivity, error)
	BumpRoleEpochAppealsResolved(ctx context.Context, roleType reptypes.RoleType, addr string) error

	// EligibleForRole is the shared action-time eligibility gate
	// (NORMAL/RECOVERY; UNBONDING while the staying bond covers the role's
	// configured min_bond; DEMOTED never). Typed errors:
	// ErrBondedRoleNotFound, ErrRoleDemoted, ErrRoleUnbondingBelowMin.
	EligibleForRole(ctx context.Context, roleType reptypes.RoleType, addr string) (reptypes.BondedRole, error)
	ReserveBond(ctx context.Context, roleType reptypes.RoleType, addr string, amount math.Int) error
	ReleaseBond(ctx context.Context, roleType reptypes.RoleType, addr string, amount math.Int) error
	RecordActivity(ctx context.Context, roleType reptypes.RoleType, addr string) error
	SetBondStatus(ctx context.Context, roleType reptypes.RoleType, addr string, status reptypes.BondedRoleStatus, cooldownUntil int64) error
	SetBondedRoleConfig(ctx context.Context, cfg reptypes.BondedRoleConfig) error

	// CurrentSentinelRewardEpoch returns the current sentinel reward-epoch index.
	// Used to bucket curation-proposal outcomes (confirm = upheld, reject =
	// overturned) into the forum-side accuracy ring at the right epoch, so they
	// feed the rolling-window accuracy that gates sentinel rewards/demotion.
	CurrentSentinelRewardEpoch(ctx context.Context) uint64

	// Reputation slash (per-tag). Called from ExpireHiddenPosts to deduct
	// reputation from a post's author for each tag when an unappealed
	// sentinel hide finalizes. Floors at zero; no-op if the member has no
	// rep in the tag.
	DeductReputation(ctx context.Context, memberAddr sdk.AccAddress, tag string, amount math.LegacyDec) error

	// Content reputation (x/rep keeper/content_rep.go). The conviction
	// stakes on a post earn its author per-tag reputation, recorded per
	// post. ClawBackContentRep takes back what a post earned when a hide on
	// it stands. AdoptContentRep adds reputation that was already credited
	// to a post's record without crediting anything; the v3 migration uses
	// it to carry over what the retired post conviction stakes had credited.
	ClawBackContentRep(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) error
	AdoptContentRep(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64, author string, amounts map[string]math.LegacyDec) error

	// Member-accountability warnings. Called from ExpireHiddenPosts to
	// record a MemberWarning against a post's promoter (who called
	// MsgMakePostPermanent) when the promoted content is hidden unappealed.
	// `issuedBy` should be the forum module address so the warning's origin
	// is auditable. `reason` is a stable short identifier; `evidencePostIDs`
	// lists the offending post(s).
	IssueWarning(ctx context.Context, member string, issuedBy string, reason string, evidencePostIDs []uint64) error

	// AddToSentinelRewardPool moves the pool half of a spam tax from the forum
	// module account into x/rep's sentinel reward pool.
	//
	// Deliberately a method rather than an exported pool address: the pool
	// lives at a derived sub-address that x/rep owns and has already moved
	// once. When it did, forum was still sending to the rep MODULE account and
	// the transfers silently stopped reaching the pool -- nothing reads that
	// account's SPARK balance, so the money simply accumulated there. Keeping
	// the address inside x/rep means a future move cannot desynchronise a
	// caller again.
	AddToSentinelRewardPool(ctx context.Context, sender sdk.AccAddress, amount math.Int) error
}

// SeasonKeeper is the slice of x/season forum notifies about engagement so
// the post author can earn XP (x-season-spec "x/forum Integration"). The
// anti-gaming rules (account age, reciprocal cooldown, per-epoch cap) live
// in x/season. Late-bound via SetSeasonKeeper; calls are best-effort.
type SeasonKeeper interface {
	OnForumReplyReceived(ctx context.Context, postAuthor, replier string, postID uint64) error
	OnForumPostMarkedHelpful(ctx context.Context, postAuthor, marker string, postID uint64, isReply bool) error
}
