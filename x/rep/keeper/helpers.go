package keeper

import (
	"bytes"
	"context"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"
)

// Helper functions for working with proto pointer types

// DerefInt safely dereferences a *math.Int, returning zero if nil
func DerefInt(i *math.Int) math.Int {
	if i == nil {
		return math.ZeroInt()
	}
	return *i
}

// DerefDec safely dereferences a *math.LegacyDec, returning zero if nil
func DerefDec(d *math.LegacyDec) math.LegacyDec {
	if d == nil {
		return math.LegacyZeroDec()
	}
	return *d
}

// PtrInt returns a pointer to the given math.Int
func PtrInt(i math.Int) *math.Int {
	return &i
}

// PtrDec returns a pointer to the given math.LegacyDec
func PtrDec(d math.LegacyDec) *math.LegacyDec {
	return &d
}

// ZeroInt returns a zero math.Int (convenience helper)
func ZeroInt() math.Int {
	return math.ZeroInt()
}

// IsAffiliated checks if an address is affiliated with an initiative.
// This is a basic check without project creator lookup. Prefer IsAffiliatedWithProject
// when a keeper is available for full affiliation checking.
//
// The author of the initiative counts as affiliated. Under a permissionless
// project anyone may create an initiative, so the author is frequently not the
// project creator — an affiliation test that looks only at assignee and
// project creator therefore treats the person who wrote the initiative as a
// disinterested outsider.
func IsAffiliated(initiative types.Initiative, addr string) bool {
	if addr == "" {
		return false
	}
	if initiative.Assignee == addr {
		return true
	}
	if initiative.Creator == addr {
		return true
	}
	return false
}

// IsSelfAssigned reports whether the assignee is judging their own commission:
// they either authored the initiative or created the project it sits under.
//
// This is the trigger for all three self-assignment safeguards — the DREAM bond
// (AssignInitiativeToMember), the raised external-conviction floor
// (CanCompleteInitiative) and the extended challenge window
// (TransitionToChallengePeriod). Each of those used to test
// `assignee == project.Creator` alone, which the permissionless path walks
// straight past: CreateInitiative does not require the author to own the
// project, and AssignInitiative authorises any self-assignment, so creating an
// initiative under somebody else's project and taking it yourself cleared all
// three at once.
//
// An empty assignee (an unassigned initiative) is never self-assigned.
func IsSelfAssigned(initiative types.Initiative, project types.Project, assignee string) bool {
	if assignee == "" {
		return false
	}
	if assignee == initiative.Creator || assignee == project.Creator {
		return true
	}
	// A project admin runs the project beside its creator.
	for _, admin := range project.Admins {
		if assignee == admin {
			return true
		}
	}
	return false
}

// InitiativeAffiliates returns every address with an insider stake in an
// initiative's outcome: the assignee, the author, and the creator and the
// admins of the parent project. Empty entries are omitted so a record that
// predates a field cannot match an empty address.
func InitiativeAffiliates(initiative types.Initiative, project types.Project) []string {
	addrs := make([]string, 0, 3+len(project.Admins))
	for _, a := range append([]string{initiative.Assignee, initiative.Creator, project.Creator}, project.Admins...) {
		if a != "" {
			addrs = append(addrs, a)
		}
	}
	return addrs
}

// IsAffiliatedWithProject checks if an address is affiliated with an initiative,
// including checking whether the address is the project creator or one of
// the project's admins. Compares
// canonical addresses (SameMember), so a migrated insider stays an insider.
func (k Keeper) IsAffiliatedWithProject(ctx context.Context, initiative types.Initiative, addr string) bool {
	if addr == "" {
		return false
	}
	if k.SameMember(ctx, initiative.Assignee, addr) ||
		k.SameMember(ctx, initiative.Creator, addr) {
		return true
	}
	// Check the project's creator and admins
	project, err := k.GetProject(ctx, initiative.ProjectId)
	return err == nil && k.isProjectInsider(ctx, project, addr)
}

// isSelfAssigned is IsSelfAssigned over canonical addresses: an assignee who
// migrated away from the address that authored the initiative or the project
// is still judging their own commission. Also treats an assignee who belongs
// to the project's SparkFunder body (or a direct parent/child body) as
// self-assigned whenever the initiative carries project SPARK, so committee
// members funded by their own treasury face full self-assigned conviction,
// bond, and challenge-window gates.
func (k Keeper) isSelfAssigned(ctx context.Context, initiative types.Initiative, project types.Project, assignee string) bool {
	if assignee == "" {
		return false
	}
	if k.SameMember(ctx, assignee, initiative.Creator) || k.isProjectInsider(ctx, project, assignee) {
		return true
	}
	if project.SparkFunder != "" && DerefInt(initiative.SparkReward).IsPositive() &&
		k.groupHasMember(ctx, project.SparkFunder, assignee) {
		return true
	}
	return false
}

// GetProjectCreator returns the creator address of a project without exposing
// x/rep/types to callers such as x/commons (used for creator vote recusal on
// MsgApproveProjectBudget proposals).
func (k Keeper) GetProjectCreator(ctx context.Context, projectID uint64) (string, error) {
	project, err := k.GetProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	return project.Creator, nil
}

// canonicalSet returns the canonical form of every non-empty address in addrs.
// Used by the jury selectors, which walk Member (keyed by canonical address)
// and must skip parties recorded under an address they have since migrated
// away from.
func (k Keeper) canonicalSet(ctx context.Context, addrs ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(addrs))
	for _, a := range addrs {
		if a != "" {
			set[k.Canonical(ctx, a)] = struct{}{}
		}
	}
	return set
}

// IsGovAuthority checks if the given address is the governance authority.
func (k Keeper) IsGovAuthority(addr string) bool {
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return false
	}
	return bytes.Equal(k.GetAuthority(), addrBytes)
}

// IsCouncilAuthorized checks if the address is authorized via governance authority,
// council policy address, or committee membership.
// Delegates to x/commons IsCouncilAuthorized when available.
// Falls back to IsGovAuthority when x/commons is not wired.
func (k Keeper) isCouncilAuthorized(ctx context.Context, addr string, council string, committee string) bool {
	if k.commonsKeeper == nil {
		return k.IsGovAuthority(addr)
	}
	return k.commonsKeeper.IsCouncilAuthorized(ctx, addr, council, committee)
}

// isCouncilOrCommitteePolicy reports whether addr is the gov authority or the
// policy address of the given council or committee: an executed proposal,
// never an individual committee member. Value-moving and member-zeroing
// resolutions (member reports, gov action appeals) use this gate.
func (k Keeper) isCouncilOrCommitteePolicy(ctx context.Context, addr string, council string, committee string) bool {
	if k.IsGovAuthority(addr) {
		return true
	}
	if k.commonsKeeper == nil {
		return false
	}
	return k.commonsKeeper.IsCouncilOrCommitteePolicy(ctx, addr, council, committee)
}

// IsOperationsCommittee reports whether address sits on the Operations
// Committee of any of the three councils. It is the check for work that
// belongs to no one council (interim assignment); anything about a project
// or its initiatives uses projectOpsStanding, the project's own committee.
// Returns false if commonsKeeper is not available (optional dependency).
func (k Keeper) IsOperationsCommittee(ctx context.Context, address sdk.AccAddress) bool {
	if k.commonsKeeper == nil {
		return false // Fallback when x/commons not wired
	}
	for _, council := range commontypes.CouncilNames() {
		isMember, err := k.commonsKeeper.IsCommitteeMember(ctx, address, council, "operations")
		if err == nil && isMember {
			return true
		}
	}
	return false
}

// sessionDelegated reports whether the message is being dispatched by
// x/session's MsgExecSession, i.e. signed by a session key of the member
// rather than by the member's own key.
func sessionDelegated(ctx context.Context) bool {
	return commontypes.SessionExecGranter(ctx) != ""
}

// debitSessionDream counts DREAM that a session-executed message locks or
// burns out of owner's balance against the session key's own DREAM budget
// (max_dream_per_exec / max_dream_total, x/session Layer 3). It is a no-op
// outside MsgExecSession, for a key with no DREAM budget, and when owner is
// not the granter: the budget bounds what a delegated key commits of the
// granter's DREAM, not what another member puts up. MsgStake debits its
// amount in its handler; this covers the amounts only the keeper knows (the
// permissionless initiative creation fee and the self-assignment bond).
func (k Keeper) debitSessionDream(ctx context.Context, owner sdk.AccAddress, amount math.Int, what string) error {
	granter := commontypes.SessionExecGranter(ctx)
	if granter == "" || amount.IsNil() || !amount.IsPositive() {
		return nil
	}
	if !k.SameMember(ctx, owner.String(), granter) {
		return nil
	}
	if consumer := commontypes.SessionBudgetFromContext(ctx); consumer != nil {
		if err := consumer.ConsumeDream(amount); err != nil {
			return errorsmod.Wrapf(types.ErrSessionDreamBudgetExceeded, "%s of %s: %s", what, amount, err.Error())
		}
	}
	return nil
}

// IsGroupAccount returns true when addr is a known group-policy address.
// Falls back to true when commonsKeeper is not wired so unit tests with a nil
// commons keeper can exercise tag-budget logic without stubbing groups.
func (k Keeper) IsGroupAccount(ctx context.Context, addr string) bool {
	if k.commonsKeeper == nil {
		return true
	}
	return k.commonsKeeper.IsGroupPolicyAddress(ctx, addr)
}

// IsGroupMember returns true when addr is a member of the group identified by
// policyAddr. Falls back to true when commonsKeeper is not wired (see
// IsGroupAccount).
func (k Keeper) IsGroupMember(ctx context.Context, policyAddr, addr string) bool {
	if k.commonsKeeper == nil {
		return true
	}
	isMember, err := k.commonsKeeper.IsGroupPolicyMember(ctx, policyAddr, addr)
	if err != nil {
		return false
	}
	return isMember
}

// IsHRCommittee checks if an address is a member of the HR committee
// Returns false if commonsKeeper is not available (optional dependency).
func (k Keeper) IsHRCommittee(ctx context.Context, address sdk.AccAddress) bool {
	if k.commonsKeeper == nil {
		return false // Fallback when x/commons not wired
	}

	// Check Commons Council -> HR Committee
	isMember, err := k.commonsKeeper.IsCommitteeMember(ctx, address, "commons", "hr")
	if err == nil && isMember {
		return true
	}
	return false
}

// GetReputationForTags calculates the average reputation for a member across specific tags.
// If no tags are provided or the member has no reputation in those tags, returns zero.
// This is used for tag-weighted conviction calculation where only relevant skills matter.
func (k Keeper) GetReputationForTags(ctx context.Context, memberAddr sdk.AccAddress, tags []string) (math.LegacyDec, error) {
	memberAddr = k.resolveMember(ctx, memberAddr)
	if len(tags) == 0 {
		return math.LegacyZeroDec(), nil
	}

	// GetMember applies both reputation decay and DREAM decay lazily
	member, err := k.GetMember(ctx, memberAddr)
	if err != nil {
		return math.LegacyZeroDec(), err
	}

	totalRep := math.LegacyZeroDec()
	matchedTags := 0

	for _, tag := range tags {
		if repStr, exists := member.ReputationScores[tag]; exists {
			rep, err := math.LegacyNewDecFromStr(repStr)
			if err != nil {
				continue // Skip malformed reputation values
			}
			totalRep = totalRep.Add(rep)
			matchedTags++
		}
	}

	if matchedTags == 0 {
		return math.LegacyZeroDec(), nil
	}

	// Return average reputation across matched tags
	return totalRep.QuoInt64(int64(matchedTags)), nil
}

// IncrementMemberCompletedInterims increments the cached completed interims count for a member.
// This is called when an interim is completed to maintain the O(1) lookup for trust level calculations.
func (k Keeper) IncrementMemberCompletedInterims(ctx context.Context, memberAddr sdk.AccAddress) error {
	memberAddr = k.resolveMember(ctx, memberAddr) // value update resolves the alias (REP-E-202)
	member, err := k.Member.Get(ctx, memberAddr.String())
	if err != nil {
		return err
	}

	member.CompletedInterimsCount++

	return k.Member.Set(ctx, memberAddr.String(), member)
}

// IncrementMemberCompletedInitiatives increments the cached completed initiatives count for a member.
// This is called when an initiative is completed to maintain the O(1) lookup.
func (k Keeper) IncrementMemberCompletedInitiatives(ctx context.Context, memberAddr sdk.AccAddress) error {
	memberAddr = k.resolveMember(ctx, memberAddr) // value update resolves the alias (REP-E-202)
	member, err := k.Member.Get(ctx, memberAddr.String())
	if err != nil {
		return err
	}

	member.CompletedInitiativesCount++

	return k.Member.Set(ctx, memberAddr.String(), member)
}

// isCouncilBodyPolicy reports whether addr is the gov authority or the policy
// address of a council or one of its standing committees: an executed
// proposal, never an individual committee member.
func (k Keeper) isCouncilBodyPolicy(ctx context.Context, addr string) bool {
	if addr == k.GetAuthorityString() {
		return true
	}
	// A council or committee policy is a group policy account; checking that
	// first keeps a member's own address out of this path whatever the
	// committee lookup answers.
	if k.commonsKeeper == nil || !k.commonsKeeper.IsGroupPolicyAddress(ctx, addr) {
		return false
	}
	for _, council := range []string{"commons", "technical", "ecosystem"} {
		for _, committee := range []string{"", "operations", "governance"} {
			if k.commonsKeeper.IsCouncilOrCommitteePolicy(ctx, addr, council, committee) {
				return true
			}
		}
	}
	return false
}

// requireAmount dereferences an optional math.Int message field, refusing a
// missing or negative value instead of panicking on it (REP-E-16).
func requireAmount(v *math.Int, field string) (math.Int, error) {
	if v == nil || v.IsNil() {
		return math.Int{}, errorsmod.Wrapf(types.ErrInvalidAmount, "%s is required", field)
	}
	if v.IsNegative() {
		return math.Int{}, errorsmod.Wrapf(types.ErrInvalidAmount, "%s cannot be negative: %s", field, v)
	}
	return *v, nil
}

// validateEvidence bounds a challenge or response evidence list, which is
// stored on the record for good (REP-E-16).
func validateEvidence(evidence []string) error {
	if len(evidence) > types.MaxChallengeEvidence {
		return errorsmod.Wrapf(types.ErrTooMuchEvidence, "%d entries, at most %d", len(evidence), types.MaxChallengeEvidence)
	}
	for _, e := range evidence {
		if len(e) > types.MaxChallengeEvidenceLength {
			return errorsmod.Wrapf(types.ErrTooMuchEvidence, "an entry is %d bytes, at most %d", len(e), types.MaxChallengeEvidenceLength)
		}
	}
	return nil
}

// Project admins.
//
// A project is run by its creator and by the admins the creator named and
// who accepted (Project.admins). The two helpers below are the only readers
// of that list for standing and for conflict of interest, so the powers an
// admin gains and the judgements an admin loses stay in step: whoever can
// commission and hand out a project's work may not approve, review, stake
// as an outsider on, or sit on a jury over it.

// isProjectAdmin reports whether signer may act as one of the project's
// admins (alias contract: a migrated admin keeps the seat, a tombstoned
// address never passes).
func (k Keeper) isProjectAdmin(ctx context.Context, project types.Project, signer string) bool {
	for _, admin := range project.Admins {
		if k.CanActAs(ctx, signer, admin) {
			return true
		}
	}
	return false
}

// canManageProject reports whether signer runs the project: its creator or
// one of its admins, and an ACTIVE member. This is personal standing, so a
// session key carries it.
//
// A creator or admin who was zeroed or went inactive keeps the name on the
// record and none of the power: they could otherwise commission work
// against the approved budget, or undo the admins a council named for the
// project they left (MsgSetProjectAdmins recovery path).
func (k Keeper) canManageProject(ctx context.Context, signer string, project types.Project) bool {
	if !k.CanActAs(ctx, signer, project.Creator) && !k.isProjectAdmin(ctx, project, signer) {
		return false
	}
	return k.signerIsActiveMember(ctx, signer)
}

// signerIsActiveMember reports whether the address that signed is an ACTIVE
// member. A signer is always a current address (CanActAs refuses a
// tombstone), so the record is read as given.
func (k Keeper) signerIsActiveMember(ctx context.Context, signer string) bool {
	addr, err := k.addressCodec.StringToBytes(signer)
	if err != nil {
		return false
	}
	return k.IsActiveMember(ctx, sdk.AccAddress(addr))
}

// isProjectInsider reports whether addr belongs to the project's creator or
// to one of its admins. Used wherever the creator is barred from judging
// the project's work.
func (k Keeper) isProjectInsider(ctx context.Context, project types.Project, addr string) bool {
	if addr == "" {
		return false
	}
	if k.SameMember(ctx, project.Creator, addr) {
		return true
	}
	for _, admin := range project.Admins {
		if k.SameMember(ctx, admin, addr) {
			return true
		}
	}
	return false
}

// projectOpsStanding reports whether address may use the Operations
// Committee escape hatch on this project: a seat on the Operations Committee
// of the council the project answers to. A project whose stored council
// names no council (written before the name was checked) falls back to a
// seat on any council's Operations Committee.
//
// A session key never has it: it carries the member's personal standing
// (project creator, admin, assignee) and nothing a committee seat adds, so
// a leaked hot key of a committee member cannot commission work against
// other people's budgets, or close, reassign, complete or judge their
// initiatives (docs/x-session-spec.md §12.7).
func (k Keeper) projectOpsStanding(ctx context.Context, address sdk.AccAddress, project types.Project) bool {
	if sessionDelegated(ctx) || k.commonsKeeper == nil {
		return false
	}
	council, ok := commontypes.CanonicalCouncil(project.Council)
	if !ok {
		return k.IsOperationsCommittee(ctx, address)
	}
	isMember, err := k.commonsKeeper.IsCommitteeMember(ctx, address, council, "operations")
	return err == nil && isMember
}
