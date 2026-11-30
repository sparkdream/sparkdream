package keeper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"sparkdream/x/commons/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

// GetAuthority returns the module's authority.
func (k Keeper) GetAuthority() []byte {
	return k.authority
}

func (k Keeper) GetAuthorityString() string {
	addr, _ := k.addressCodec.BytesToString(k.authority)
	return addr
}

// normalizeCouncilName converts short council names to their full form.
func normalizeCouncilName(council string) string {
	switch strings.ToLower(council) {
	case "technical":
		return "Technical Council"
	case "ecosystem":
		return "Ecosystem Council"
	case "commons":
		return "Commons Council"
	default:
		return council
	}
}

// resolveCommitteeName returns the full committee group name for a council/committee pair.
func resolveCommitteeName(council string, committee string) string {
	normalizedCouncil := normalizeCouncilName(council)
	switch normalizedCouncil {
	case "Technical Council":
		switch committee {
		case "operations":
			return "Technical Operations Committee"
		case "governance", "hr":
			return "Technical Governance Committee"
		}
	case "Ecosystem Council":
		switch committee {
		case "operations":
			return "Ecosystem Operations Committee"
		case "governance", "hr":
			return "Ecosystem Governance Committee"
		}
	case "Commons Council":
		switch committee {
		case "operations":
			return "Commons Operations Committee"
		case "governance", "hr":
			return "Commons Governance Committee"
		}
	}
	return ""
}

// IsCouncilAuthorized checks if the given address is authorized to act on behalf
// of a council/committee. It accepts ANY individual member of the named
// committee (1-of-N), so it is only for low-stakes actions. Value-moving,
// allowlist and clock-setting operations (operational params with dangerous
// values, dispute resolution, treasury moves) must use
// IsCouncilOrCommitteePolicy instead.
func (k Keeper) IsCouncilAuthorized(ctx context.Context, addr string, council string, committee string) bool {
	// 1. Check governance authority
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return false
	}
	if bytes.Equal(k.authority, addrBytes) {
		return true
	}

	// 2. Check council policy address
	councilGroup, err := k.Groups.Get(ctx, normalizeCouncilName(council))
	if err == nil && councilGroup.PolicyAddress == addr {
		return true
	}

	// 3. Check committee policy address
	if committee != "" {
		committeeName := resolveCommitteeName(council, committee)
		if committeeName != "" {
			committeeGroup, err := k.Groups.Get(ctx, committeeName)
			if err == nil && committeeGroup.PolicyAddress == addr {
				return true
			}
		}
	}

	// 4. Check committee membership
	isMember, err := k.IsCommitteeMember(ctx, sdk.AccAddress(addrBytes), council, committee)
	if err == nil && isMember {
		return true
	}

	return false
}

// IsCouncilOrCommitteePolicy sits between the other two authorization
// helpers: it accepts the gov authority, the council's policy address, or the
// named committee's policy address -- but NOT an individual committee member.
//
// IsCouncilAuthorized accepts individuals, which makes an action 1-of-N over a
// body of 2-5. IsCouncilPolicyOrGov excludes committee policies entirely,
// which forces a full council vote. This is for actions that should be a
// committee decision: executed by the committee policy, so it carries a
// proposal record and whatever majority the committee's decision policy
// requires (percentage 0.5 -> ceil(n/2), see genesis_bootstrap.go).
//
// This is THE helper for value-moving, allowlist and clock-setting
// operations in other modules (operational params, dispute or appeal
// resolution, budget moves): such an action must never be doable by a
// single committee member's signature.
func (k Keeper) IsCouncilOrCommitteePolicy(ctx context.Context, addr string, council string, committee string) bool {
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return false
	}
	if bytes.Equal(k.authority, addrBytes) {
		return true
	}

	// Council policy address (an executed council proposal).
	councilGroup, err := k.Groups.Get(ctx, normalizeCouncilName(council))
	if err == nil && councilGroup.PolicyAddress == addr {
		return true
	}

	// Committee policy address (an executed committee proposal).
	if committee != "" {
		committeeName := resolveCommitteeName(council, committee)
		if committeeName != "" {
			committeeGroup, err := k.Groups.Get(ctx, committeeName)
			if err == nil && committeeGroup.PolicyAddress == addr {
				return true
			}
		}
	}

	return false
}

// IsGroupPolicyOrParent reports whether addr is the gov authority, the group
// policy policyAddr itself, or the policy of that group's parent: an executed
// decision of the group or of the body above it, never one member's
// signature. x/service uses it for what an operator's controller decides
// (the controller is any registered group, so the check cannot name one).
// False when policyAddr is not a registered group policy and addr is not
// governance.
func (k Keeper) IsGroupPolicyOrParent(ctx context.Context, policyAddr string, addr string) bool {
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return false
	}
	if bytes.Equal(k.authority, addrBytes) {
		return true
	}
	_, group, ok := k.GetGroupByPolicy(ctx, policyAddr)
	if !ok {
		return false
	}
	// policyAddr may be the group's veto policy; the group's decisions are
	// its standard policy's.
	return addr == group.PolicyAddress || (group.ParentPolicyAddress != "" && addr == group.ParentPolicyAddress)
}

// IsCouncilBodyPolicy reports whether addr is the gov authority or the
// policy address of one of the three councils or one of their standing
// (operations / governance) committees. Unlike IsGroupPolicyAddress it does
// NOT match arbitrary sub-groups a council has registered, whose membership
// is not bound by the council hierarchy. Used by x/artifact as the
// "council body" trust check (class creation, trusted token sender).
func (k Keeper) IsCouncilBodyPolicy(ctx context.Context, addr string) bool {
	for _, council := range []string{"commons", "technical", "ecosystem"} {
		for _, committee := range []string{"", "operations", "governance"} {
			if k.IsCouncilOrCommitteePolicy(ctx, addr, council, committee) {
				return true
			}
		}
	}
	return false
}

// IsCouncilPolicyOrGov returns true only if addr is the gov authority or the
// council's policy address. Unlike IsCouncilAuthorized, individual committee
// membership does NOT satisfy this check — it is for handlers that require an
// actual council vote (executed via MsgExecuteProposal whose signer is the
// policy address) or governance.
func (k Keeper) IsCouncilPolicyOrGov(ctx context.Context, addr string, council string) bool {
	// gov authority
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return false
	}
	if bytes.Equal(k.authority, addrBytes) {
		return true
	}

	// council policy address (the address that signs executed council proposals)
	councilGroup, err := k.Groups.Get(ctx, normalizeCouncilName(council))
	if err != nil {
		return false
	}
	return councilGroup.PolicyAddress == addr
}

// GetModuleAddress returns the address of the x/commons module account
func (k Keeper) GetModuleAddress() sdk.AccAddress {
	return k.authKeeper.GetModuleAddress(types.ModuleName)
}

// GetModuleAddressByName returns the address of a specific module by name
func (k Keeper) GetModuleAddressByName(name string) sdk.AccAddress {
	return k.authKeeper.GetModuleAddress(name)
}

// --- Extended Group Helpers ---

func (k Keeper) GetGroup(ctx context.Context, name string) (types.Group, error) {
	return k.Groups.Get(ctx, name)
}

// SetGroup stores a group under its name. The collection key is
// authoritative: the stored Index always mirrors it.
func (k Keeper) SetGroup(ctx context.Context, name string, group types.Group) error {
	group.Index = name
	return k.Groups.Set(ctx, name, group)
}

// GetGroupByPolicy resolves a group from its policy address using the O(1)
// PolicyToName index. Returns (name, group, true) on success; (\"\", zero,
// false) if the policy address is not registered or the group lookup fails.
func (k Keeper) GetGroupByPolicy(ctx context.Context, policyAddr string) (string, types.Group, bool) {
	name, err := k.PolicyToName.Get(ctx, policyAddr)
	if err != nil {
		return "", types.Group{}, false
	}
	group, err := k.Groups.Get(ctx, name)
	if err != nil {
		return "", types.Group{}, false
	}
	return name, group, true
}

// --- Policy Permissions Helpers ---

func (k Keeper) GetPolicyPermissions(ctx context.Context, policyAddress string) (types.PolicyPermissions, error) {
	return k.PolicyPermissions.Get(ctx, policyAddress)
}

func (k Keeper) SetPolicyPermissions(ctx context.Context, policyAddress string, perms types.PolicyPermissions) error {
	return k.PolicyPermissions.Set(ctx, policyAddress, perms)
}

// DetectCycle checks if a parent-child relationship would form a loop.
// GroupParentPolicy returns the policy address of the parent of the group
// behind policyAddr (its standard or its veto policy). ok is false when
// policyAddr is not a registered group policy; the address is empty for a
// group with no parent. x/rep records it with a group's initiative
// sponsorship, so a refund owed to a group deleted in the meantime follows
// its treasury to the parent.
func (k Keeper) GroupParentPolicy(ctx context.Context, policyAddr string) (string, bool) {
	_, group, ok := k.GetGroupByPolicy(ctx, policyAddr)
	if !ok {
		return "", false
	}
	return group.ParentPolicyAddress, true
}

func (k Keeper) DetectCycle(ctx sdk.Context, childPolicy string, parentPolicy string) (bool, error) {
	if childPolicy == parentPolicy {
		return true, nil
	}

	cursor := parentPolicy
	govAddr := k.authKeeper.GetModuleAddress(types.GovModuleName).String()

	for i := 0; i < 1000; i++ {
		if cursor == govAddr || cursor == "" {
			return false, nil
		}
		if cursor == childPolicy {
			return true, nil
		}

		groupName, err := k.PolicyToName.Get(ctx, cursor)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				return false, nil
			}
			return false, err
		}

		group, err := k.Groups.Get(ctx, groupName)
		if err != nil {
			return false, err
		}

		cursor = group.ParentPolicyAddress
	}

	return true, errorsmod.Wrap(sdkerrors.ErrInvalidRequest, "ancestry depth limit exceeded")
}

// --- Member Management Helpers ---

// AddMember adds a member to a council in the native Members collection.
func (k Keeper) AddMember(ctx context.Context, councilName string, member types.Member) error {
	return k.Members.Set(ctx, collections.Join(councilName, member.Address), member)
}

// RemoveMember removes a member from a council.
func (k Keeper) RemoveMember(ctx context.Context, councilName string, address string) error {
	return k.Members.Remove(ctx, collections.Join(councilName, address))
}

// HasMember checks if an address is a member of a council.
func (k Keeper) HasMember(ctx context.Context, councilName string, address string) (bool, error) {
	return k.Members.Has(ctx, collections.Join(councilName, address))
}

// GetMember returns a member of a council.
func (k Keeper) GetMember(ctx context.Context, councilName string, address string) (types.Member, error) {
	return k.Members.Get(ctx, collections.Join(councilName, address))
}

// GetCouncilMembers returns all members of a council.
func (k Keeper) GetCouncilMembers(ctx context.Context, councilName string) ([]types.Member, error) {
	var members []types.Member
	rng := collections.NewPrefixedPairRange[string, string](councilName)
	err := k.Members.Walk(ctx, rng, func(key collections.Pair[string, string], member types.Member) (bool, error) {
		members = append(members, member)
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	return members, nil
}

// CountCouncilMembers returns the number of members in a council.
func (k Keeper) CountCouncilMembers(ctx context.Context, councilName string) (uint64, error) {
	var count uint64
	rng := collections.NewPrefixedPairRange[string, string](councilName)
	err := k.Members.Walk(ctx, rng, func(_ collections.Pair[string, string], _ types.Member) (bool, error) {
		count++
		return false, nil
	})
	return count, err
}

// GroupPolicyMemberCount returns the number of members in the group
// whose policy address is `policyAddr`. Returns 0 (no error) if the
// policy address is unknown.
//
// Consumed by x/service's apply-time controller-eligibility re-check
// (see x-service-spec.md §5.4 — a Group dissolved or emptied during
// the jury case must not become a valid controller). Thin wrapper
// over GetGroupByPolicy → CountCouncilMembers.
func (k Keeper) GroupPolicyMemberCount(ctx context.Context, policyAddr string) (uint64, error) {
	councilName, _, ok := k.GetGroupByPolicy(ctx, policyAddr)
	if !ok {
		return 0, nil
	}
	return k.CountCouncilMembers(ctx, councilName)
}

// ClearCouncilMembers removes all members from a council.
func (k Keeper) ClearCouncilMembers(ctx context.Context, councilName string) error {
	rng := collections.NewPrefixedPairRange[string, string](councilName)
	return k.Members.Walk(ctx, rng, func(key collections.Pair[string, string], _ types.Member) (bool, error) {
		if err := k.Members.Remove(ctx, key); err != nil {
			return true, err
		}
		return false, nil
	})
}

// --- Committee Helpers ---

// IsCommitteeMember checks if an address is a member of a specific committee in a council.
// Reads from the native Members collection.
func (k Keeper) IsCommitteeMember(ctx context.Context, address sdk.AccAddress, council string, committee string) (bool, error) {
	groupName := ""
	normalizedCouncil := normalizeCouncilName(council)

	switch normalizedCouncil {
	case "Technical Council":
		switch committee {
		case "operations":
			groupName = "Technical Operations Committee"
		case "governance", "hr":
			groupName = "Technical Governance Committee"
		default:
			return false, fmt.Errorf("unknown committee '%s' for council '%s'", committee, council)
		}
	case "Ecosystem Council":
		switch committee {
		case "operations":
			groupName = "Ecosystem Operations Committee"
		case "governance", "hr":
			groupName = "Ecosystem Governance Committee"
		default:
			return false, fmt.Errorf("unknown committee '%s' for council '%s'", committee, council)
		}
	case "Commons Council":
		switch committee {
		case "operations":
			groupName = "Commons Operations Committee"
		case "governance", "hr":
			groupName = "Commons Governance Committee"
		default:
			return false, fmt.Errorf("unknown committee '%s' for council '%s'", committee, council)
		}
	default:
		groupName = fmt.Sprintf("%s_%s", council, committee)
	}

	// Check membership via native Members collection — O(1) lookup
	has, err := k.Members.Has(ctx, collections.Join(groupName, address.String()))
	if err != nil {
		return false, err
	}
	return has, nil
}

// ListCommitteeMembers returns the addresses of every member of the named
// committee of a council, in store (address) order. Unknown council or
// committee names are an error; a seeded but empty committee returns an empty
// list. x/rep assigns the Operations Committee's project-review interims to
// this list.
func (k Keeper) ListCommitteeMembers(ctx context.Context, council string, committee string) ([]string, error) {
	groupName := resolveCommitteeName(council, committee)
	if groupName == "" {
		return nil, fmt.Errorf("unknown committee '%s' for council '%s'", committee, council)
	}
	var members []string
	rng := collections.NewPrefixedPairRange[string, string](groupName)
	err := k.Members.Walk(ctx, rng, func(key collections.Pair[string, string], _ types.Member) (bool, error) {
		members = append(members, key.K2())
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	return members, nil
}

// HasVoted reports whether voter cast a vote (any option) on the proposal.
// On a secret ballot the voters cannot be attributed, so every address is
// reported as having voted: the caller treats the whole body as the
// deciders. An unknown proposal has no voters. x/rep pays a project's review
// interim only to the committee members who voted on the proposal that
// approved it; the caller passes each of the member's recent addresses, since
// a vote is stored under the address that signed it.
func (k Keeper) HasVoted(ctx context.Context, proposalID uint64, voter string) bool {
	proposal, err := k.Proposals.Get(ctx, proposalID)
	if err != nil {
		return false
	}
	if proposal.SecretBallot {
		return true
	}
	has, err := k.Votes.Has(ctx, collections.Join(proposalID, voter))
	return err == nil && has
}

// GetCommitteeGroupInfo returns the group info for a committee
func (k Keeper) GetCommitteeGroupInfo(ctx context.Context, council string, committee string) (interface{}, error) {
	groupName := ""

	switch normalizeCouncilName(council) {
	case "Technical Council":
		switch committee {
		case "operations":
			groupName = "Technical Operations Committee"
		case "governance", "hr":
			groupName = "Technical Governance Committee"
		default:
			return nil, fmt.Errorf("unknown committee '%s' for council '%s'", committee, council)
		}
	case "Ecosystem Council":
		switch committee {
		case "operations":
			groupName = "Ecosystem Operations Committee"
		case "governance", "hr":
			groupName = "Ecosystem Governance Committee"
		default:
			return nil, fmt.Errorf("unknown committee '%s' for council '%s'", committee, council)
		}
	case "Commons Council":
		switch committee {
		case "operations":
			groupName = "Commons Operations Committee"
		case "governance", "hr":
			groupName = "Commons Governance Committee"
		default:
			return nil, fmt.Errorf("unknown committee '%s' for council '%s'", committee, council)
		}
	default:
		groupName = fmt.Sprintf("%s_%s", council, committee)
	}

	group, err := k.Groups.Get(ctx, groupName)
	if err != nil {
		return nil, err
	}

	return group, nil
}

// GetCouncilPolicyAddress resolves a (council, committee) tuple to the
// x/commons Group's policy address. Cross-module helper used by
// federation (Phase 3 of the federation→service migration) to look up
// the Operations Committee default controller for peers registered
// without an explicit controller_group. Returns ok=false if the council
// or committee is unknown, or if the group hasn't been seeded yet.
func (k Keeper) GetCouncilPolicyAddress(ctx context.Context, council string, committee string) (string, bool) {
	info, err := k.GetCommitteeGroupInfo(ctx, council, committee)
	if err != nil {
		return "", false
	}
	group, ok := info.(types.Group)
	if !ok {
		return "", false
	}
	if group.PolicyAddress == "" {
		return "", false
	}
	return group.PolicyAddress, true
}

// --- Group Policy Helpers (for cross-module integration) ---

// IsGroupPolicyMember checks if a member address is part of the group associated with
// a given policy address. Now uses native Members collection.
func (k Keeper) IsGroupPolicyMember(ctx context.Context, policyAddr string, memberAddr string) (bool, error) {
	groupName, err := k.PolicyToName.Get(ctx, policyAddr)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return false, nil
		}
		return false, err
	}

	has, err := k.Members.Has(ctx, collections.Join(groupName, memberAddr))
	if err != nil {
		return false, err
	}
	return has, nil
}

// IsGroupOrRelatedMember checks whether memberAddr belongs to the group behind
// policyAddr OR to its direct parent body OR to any of its direct child bodies
// (e.g. Council <-> Operations Committee). Propagates store errors (never fails
// open) and resolves direct children via the GroupsByParent index.
func (k Keeper) IsGroupOrRelatedMember(ctx context.Context, policyAddr string, memberAddr string) (bool, error) {
	if isDirect, err := k.IsGroupPolicyMember(ctx, policyAddr, memberAddr); err != nil {
		return false, err
	} else if isDirect {
		return true, nil
	}
	groupName, err := k.PolicyToName.Get(ctx, policyAddr)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	group, err := k.Groups.Get(ctx, groupName)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	// Check direct parent group (e.g. Ops Committee -> parent Council).
	if group.ParentPolicyAddress != "" {
		isParent, pErr := k.IsGroupPolicyMember(ctx, group.ParentPolicyAddress, memberAddr)
		if pErr != nil {
			return false, pErr
		}
		if isParent {
			return true, nil
		}
	}
	// Check direct child groups via GroupsByParent (e.g. Council -> Operations Committee).
	parentKeys := []string{group.PolicyAddress}
	if policyAddr != "" && policyAddr != group.PolicyAddress {
		parentKeys = append(parentKeys, policyAddr)
	}
	for _, parentKey := range parentKeys {
		if parentKey == "" {
			continue
		}
		foundChild := false
		rng := collections.NewPrefixedPairRange[string, string](parentKey)
		if err := k.GroupsByParent.Walk(ctx, rng, func(key collections.Pair[string, string]) (bool, error) {
			has, hErr := k.Members.Has(ctx, collections.Join(key.K2(), memberAddr))
			if hErr != nil {
				return true, hErr
			}
			if has {
				foundChild = true
				return true, nil
			}
			return false, nil
		}); err != nil {
			return false, err
		}
		if foundChild {
			return true, nil
		}
	}
	return false, nil
}

// IsGroupPolicyAddress checks if a given address is a valid group policy address.
func (k Keeper) IsGroupPolicyAddress(ctx context.Context, addr string) bool {
	_, err := k.PolicyToName.Get(ctx, addr)
	return err == nil
}

// ManagesGranter implements x/session's GranterOwner for the commons module
// account (bypass creator binding): commons creates session grants only for
// live group policies, and revokes grants of live or deleted ones.
func (k Keeper) ManagesGranter(ctx context.Context, granter string, revoke bool) bool {
	if k.IsGroupPolicyAddress(ctx, granter) {
		return true
	}
	if !revoke {
		return false
	}
	has, err := k.DeletedPolicies.Has(ctx, granter)
	return err == nil && has
}

// IsSiblingPolicy checks if two policy addresses belong to the same council
// (its standard and veto policies, or two policies mapping to the same
// council name in PolicyToName).
func (k Keeper) IsSiblingPolicy(ctx context.Context, policyA string, policyB string) bool {
	nameA, errA := k.PolicyToName.Get(ctx, policyA)
	nameB, errB := k.PolicyToName.Get(ctx, policyB)
	if errA != nil || errB != nil {
		return false
	}
	// Two policies are siblings if they map to the same council name
	// OR if one is the veto policy of the other's council
	if nameA == nameB {
		return true
	}

	// Check if policyA is the veto policy of nameB's council or vice versa
	groupB, err := k.Groups.Get(ctx, nameB)
	if err == nil {
		vetoAddr, err := k.VetoPolicies.Get(ctx, nameB)
		if err == nil && vetoAddr == policyA {
			return true
		}
		_ = groupB
	}

	groupA, err := k.Groups.Get(ctx, nameA)
	if err == nil {
		vetoAddr, err := k.VetoPolicies.Get(ctx, nameA)
		if err == nil && vetoAddr == policyB {
			return true
		}
		_ = groupA
	}

	return false
}

// GetPolicyVersion returns the current policy version for a policy address.
func (k Keeper) GetPolicyVersion(ctx context.Context, policyAddr string) (uint64, error) {
	version, err := k.PolicyVersion.Get(ctx, policyAddr)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return 0, nil
		}
		return 0, err
	}
	return version, nil
}

// BumpPolicyVersion increments the policy version, invalidating all pending proposals.
func (k Keeper) BumpPolicyVersion(ctx context.Context, policyAddr string) (uint64, error) {
	current, err := k.GetPolicyVersion(ctx, policyAddr)
	if err != nil {
		return 0, err
	}
	newVersion := current + 1
	return newVersion, k.PolicyVersion.Set(ctx, policyAddr, newVersion)
}

// parseMembers converts parallel string arrays into Member structs. A
// repeated address is refused: the store keeps one seat per address, so a
// duplicate would pass the min_members count and the threshold check (on a
// double-counted weight) and then collapse into a single seat (CMN-103).
func (k Keeper) parseMembers(addresses []string, weights []string) ([]types.Member, error) {
	if len(addresses) != len(weights) {
		return nil, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest, "member count (%d) does not match weight count (%d)", len(addresses), len(weights))
	}

	var members []types.Member
	seen := make(map[string]bool, len(addresses))
	for i, addr := range addresses {
		accAddr, err := sdk.AccAddressFromBech32(addr)
		if err != nil {
			return nil, errorsmod.Wrapf(sdkerrors.ErrInvalidAddress, "invalid member address %s: %s", addr, err)
		}
		if seen[string(accAddr)] {
			return nil, errorsmod.Wrapf(sdkerrors.ErrInvalidRequest, "duplicate member address %s", addr)
		}
		seen[string(accAddr)] = true
		members = append(members, types.Member{
			Address:  addr,
			Weight:   weights[i],
			Metadata: "",
		})
	}
	return members, nil
}
