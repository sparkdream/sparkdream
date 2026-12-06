package keeper

import (
	"bytes"
	"context"
	"fmt"
	commontypes "sparkdream/x/common/types"
	shieldtypes "sparkdream/x/shield/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"
)

// SyncSentinelBondedRoleConfig pushes forum's sentinel config fields through
// to x/rep's BondedRoleConfig for ROLE_TYPE_CONTENT_SENTINEL. Called from
// MsgUpdateParams, MsgUpdateOperationalParams and InitGenesis so rep's enforcement state
// tracks forum's source-of-truth params. No-op when the rep keeper is not
// wired (tests may construct the forum keeper standalone).
func (k Keeper) SyncSentinelBondedRoleConfig(ctx context.Context, p types.Params) error {
	if k.repKeeper == nil {
		return nil
	}
	minBond, trustLevel, demotionThreshold, repTier, ageBlocks, demotionCooldown, unbondCooldown := p.SentinelBondedRoleConfigFields()
	return k.repKeeper.SetBondedRoleConfig(ctx, reptypes.BondedRoleConfig{
		RoleType:          reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL,
		MinBond:           minBond,
		MinRepTier:        repTier,
		MinTrustLevel:     trustLevel,
		MinAgeBlocks:      ageBlocks,
		DemotionCooldown:  demotionCooldown,
		DemotionThreshold: demotionThreshold,
		UnbondCooldown:    unbondCooldown,

		// Idle-bond limits (x/rep role_idle_sweep.go); governance-only params.
		MaxBond:                p.MaxSentinelBond,
		InactivityUnbondEpochs: p.SentinelInactivityUnbondEpochs,
	})
}

// shieldModuleAddress is the deterministic address for the shield module account.
// When the shield module routes a message via MsgShieldedExec, the ZK proof has
// already verified membership and trust level, so this module bypasses its own checks.
var shieldModuleAddress = authtypes.NewModuleAddress("shield")

// isAnonymous reports whether addr is the shield module account, i.e. the
// message is an anonymous action routed through x/shield. Every anonymous
// member shares that address, so per-address bookkeeping (one vote per voter,
// per-voter rate limits, "own post" checks) must not apply to it: x/shield's
// nullifier already allows one action per member per target, and its
// identity rate limit bounds each member. Nor do per-action SPARK charges
// (storage fee, spam taxes, edit fee, downvote burn): the shield account's
// balance is the communal gas reserve, not the member's money.
func (k Keeper) isAnonymous(addr string) bool {
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	return err == nil && sdk.AccAddress(addrBytes).Equals(shieldModuleAddress)
}

// Alias contract helpers (member key migration). Nil rep keeper (standalone
// unit tests) degrades to plain address equality.

// canActAs reports whether signer may exercise rights recorded against stored.
func (k Keeper) canActAs(ctx context.Context, signer, stored string) bool {
	if k.repKeeper == nil {
		return signer == stored
	}
	return k.repKeeper.CanActAs(ctx, signer, stored)
}

// sameMember reports whether two stored addresses belong to the same member.
func (k Keeper) sameMember(ctx context.Context, a, b string) bool {
	if k.repKeeper == nil {
		return a == b
	}
	return k.repKeeper.SameMember(ctx, a, b)
}

// recentAddressesOf is the in-tx alias set for dedup checks.
func (k Keeper) recentAddressesOf(ctx context.Context, member string) []string {
	if k.repKeeper == nil {
		return []string{member}
	}
	return k.repKeeper.RecentAddressesOf(ctx, member)
}

// allAddressesOf is the full alias set for list queries (never in a tx).
func (k Keeper) allAddressesOf(ctx context.Context, member string) []string {
	if k.repKeeper == nil {
		return []string{member}
	}
	return k.repKeeper.AllAddressesOf(ctx, member)
}

// addressesMatch reports whether target is one of addrs (an alias set).
func addressesMatch(addrs []string, target string) bool {
	for _, a := range addrs {
		if a == target {
			return true
		}
	}
	return false
}

// Cross-module integration with x/rep
// These methods delegate to the RepKeeper for DREAM token operations and member management

// IsGovAuthority checks if the given address is the governance authority.
func (k Keeper) IsGovAuthority(ctx context.Context, addr string) bool {
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return false
	}
	return bytes.Equal(k.authority, addrBytes)
}

// IsMember reports whether the address gets member treatment in the forum:
// an ACTIVE x/rep member. A zeroed or inactive member keeps its Member record
// but not its standing, so it is treated as a non-member (ephemeral posts,
// spam tax, non-member flag weight, no members-only writes). The shield module
// address is always a member because the ZK proof verified membership before
// routing the message.
func (k Keeper) IsMember(ctx context.Context, addr string) bool {
	if k.repKeeper == nil {
		return true // Fallback: permissive mode when x/rep not wired
	}
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return false
	}
	if sdk.AccAddress(addrBytes).Equals(shieldModuleAddress) {
		return true
	}
	return k.repKeeper.IsActiveMember(ctx, sdk.AccAddress(addrBytes))
}

// IsActiveMember checks if the given address is an active member (not zeroed).
// The shield module address is always considered an active member.
func (k Keeper) IsActiveMember(ctx context.Context, addr string) bool {
	if k.repKeeper == nil {
		return true // Fallback: permissive mode when x/rep not wired
	}
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return false
	}
	if sdk.AccAddress(addrBytes).Equals(shieldModuleAddress) {
		return true
	}
	return k.repKeeper.IsActiveMember(ctx, sdk.AccAddress(addrBytes))
}

// GetRepTier returns the reputation tier (0-5) for a user via x/rep.
func (k Keeper) GetRepTier(ctx context.Context, addr string) uint64 {
	if k.repKeeper == nil {
		return 5 // Fallback: high tier when x/rep not wired
	}
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return 0
	}
	tier, err := k.repKeeper.GetReputationTier(ctx, sdk.AccAddress(addrBytes))
	if err != nil {
		return 0
	}
	return tier
}

// GetMemberSince returns the timestamp when a user became a member via x/rep.
func (k Keeper) GetMemberSince(ctx context.Context, addr string) int64 {
	if k.repKeeper == nil {
		return 0 // Fallback: member since genesis
	}
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return 0
	}
	member, err := k.repKeeper.GetMember(ctx, sdk.AccAddress(addrBytes))
	if err != nil {
		return 0
	}
	return member.JoinedAt
}

// GetSentinelBond returns the DREAM bond amount for a sentinel from their staked balance.
func (k Keeper) GetSentinelBond(ctx context.Context, addr string) math.Int {
	if k.repKeeper == nil {
		return math.NewInt(2000) // Fallback: high value when x/rep not wired
	}
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return math.NewInt(0)
	}
	member, err := k.repKeeper.GetMember(ctx, sdk.AccAddress(addrBytes))
	if err != nil {
		return math.NewInt(0)
	}
	if member.StakedDream == nil {
		return math.NewInt(0)
	}
	return *member.StakedDream
}

// GetSentinelBacking returns the DREAM backing amount (total balance) for a sentinel.
func (k Keeper) GetSentinelBacking(ctx context.Context, addr string) math.Int {
	if k.repKeeper == nil {
		return math.NewInt(20_000_000_000) // Fallback: 20000 DREAM (high value when x/rep not wired)
	}
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return math.NewInt(0)
	}
	balance, err := k.repKeeper.GetBalance(ctx, sdk.AccAddress(addrBytes))
	if err != nil {
		return math.NewInt(0)
	}
	return balance
}

// IsGroupMember checks if addr is a member of the group identified by groupAddr (policy address).
// Integrates with x/commons to verify group membership via policy address.
func (k Keeper) IsGroupMember(ctx context.Context, groupAddr, addr string) bool {
	if k.commonsKeeper == nil {
		return true // Fallback: permissive mode when x/commons not wired
	}
	isMember, err := k.commonsKeeper.IsGroupPolicyMember(ctx, groupAddr, addr)
	if err != nil {
		return false
	}
	return isMember
}

// IsGroupAccount checks if the given address is a valid group policy account.
// Integrates with x/commons to verify the address is a known group policy.
func (k Keeper) IsGroupAccount(ctx context.Context, addr string) bool {
	if k.commonsKeeper == nil {
		return true // Fallback: permissive mode when x/commons not wired
	}
	return k.commonsKeeper.IsGroupPolicyAddress(ctx, addr)
}

// IsCouncilAuthorized checks if the address is authorized via governance authority,
// council policy address, or committee membership.
// Delegates to x/commons IsCouncilAuthorized when available.
// Falls back to IsGovAuthority when x/commons is not wired.
func (k Keeper) isCouncilAuthorized(ctx context.Context, addr string, council string, committee string) bool {
	if k.commonsKeeper == nil {
		return k.IsGovAuthority(ctx, addr)
	}
	return k.commonsKeeper.IsCouncilAuthorized(ctx, addr, council, committee)
}

// isCouncilOrCommitteePolicy accepts only an executed council / committee
// decision (policy address) or governance, never a single committee member.
// Falls back to IsGovAuthority when x/commons is not wired.
func (k Keeper) isCouncilOrCommitteePolicy(ctx context.Context, addr string, council string, committee string) bool {
	if k.commonsKeeper == nil {
		return k.IsGovAuthority(ctx, addr)
	}
	return k.commonsKeeper.IsCouncilOrCommitteePolicy(ctx, addr, council, committee)
}

// CreateAppealInitiative creates an x/rep initiative for jury-based appeal resolution.
// initiativeType: type of appeal ("moderation_appeal", "sentinel_appeal", etc.)
// payload: JSON-encoded appeal data containing case details
// deadline: block height by which the appeal must be resolved
// Returns the initiative ID or error.
func (k Keeper) CreateAppealInitiative(ctx context.Context, initiativeType string, payload []byte, deadline int64) (uint64, error) {
	if k.repKeeper == nil {
		return 0, fmt.Errorf("x/rep keeper not available for appeal creation")
	}
	return k.repKeeper.CreateAppealInitiative(ctx, initiativeType, payload, deadline)
}

// SlashSentinelBond slashes DREAM from a sentinel's staked balance via x/rep.
func (k Keeper) SlashSentinelBond(ctx context.Context, addr string, amount math.Int) error {
	if k.repKeeper == nil {
		return nil // No-op when x/rep not wired
	}
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return err
	}
	// Burn the staked DREAM straight out of the lock.
	return k.repKeeper.BurnLockedDREAM(ctx, sdk.AccAddress(addrBytes), amount)
}

// MintDREAM mints DREAM tokens to a member via x/rep.
func (k Keeper) MintDREAM(ctx context.Context, addr string, amount math.Int) error {
	if k.repKeeper == nil {
		return nil // No-op when x/rep not wired
	}
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return err
	}
	return k.repKeeper.MintDREAM(ctx, sdk.AccAddress(addrBytes), amount)
}

// TransferDREAM transfers DREAM tokens between addresses via x/rep.
// For forum operations (bonds, escrow), we use LockDREAM/UnlockDREAM pattern.
func (k Keeper) TransferDREAM(ctx context.Context, from, to string, amount math.Int) error {
	if k.repKeeper == nil {
		return nil // No-op when x/rep not wired
	}
	fromBytes, err := k.addressCodec.StringToBytes(from)
	if err != nil {
		return err
	}

	// For forum bonds: lock DREAM on the sender (moves to staked balance)
	// The "to" address is typically the module address for escrow purposes
	// We lock on sender rather than transferring to module account
	moduleAddr := k.GetModuleAddress()
	if to == moduleAddr {
		// Locking for escrow (bond/stake)
		return k.repKeeper.LockDREAM(ctx, sdk.AccAddress(fromBytes), amount)
	}

	// Unlocking from escrow (refund)
	if from == moduleAddr {
		toBytes, err := k.addressCodec.StringToBytes(to)
		if err != nil {
			return err
		}
		return k.repKeeper.UnlockDREAM(ctx, sdk.AccAddress(toBytes), amount)
	}

	// Direct transfer between members (for rewards/tips)
	toBytes, err := k.addressCodec.StringToBytes(to)
	if err != nil {
		return err
	}
	return k.repKeeper.TransferDREAM(ctx, sdk.AccAddress(fromBytes), sdk.AccAddress(toBytes), amount, reptypes.TransferPurpose_TRANSFER_PURPOSE_TIP)
}

// GetBackerMembershipDuration returns how long a backer has been a member.
func (k Keeper) GetBackerMembershipDuration(ctx context.Context, backerAddr string) int64 {
	if k.repKeeper == nil {
		return 31536000 // Fallback: 1 year when x/rep not wired
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	joinedAt := k.GetMemberSince(ctx, backerAddr)
	if joinedAt == 0 {
		return 31536000 // Default if not found
	}
	return sdkCtx.BlockTime().Unix() - joinedAt
}

// DemoteMember demotes a member's reputation via x/rep.
// Note: Per spec, trust levels never decrease. "Demotion" is a reputation slash.
func (k Keeper) DemoteMember(ctx context.Context, member string, reason string) error {
	if k.repKeeper == nil {
		return nil // No-op when x/rep not wired
	}
	memberBytes, err := k.addressCodec.StringToBytes(member)
	if err != nil {
		return err
	}
	return k.repKeeper.DemoteMember(ctx, sdk.AccAddress(memberBytes), reason)
}

// ZeroMember zeros out a member's reputation and DREAM via x/rep.
// This is the harshest penalty - burns all DREAM and zeros all reputation.
func (k Keeper) ZeroMember(ctx context.Context, member string, reason string) error {
	if k.repKeeper == nil {
		return nil // No-op when x/rep not wired
	}
	memberBytes, err := k.addressCodec.StringToBytes(member)
	if err != nil {
		return err
	}
	return k.repKeeper.ZeroMember(ctx, sdk.AccAddress(memberBytes), reason)
}

// RefundBonds refunds DREAM bonds to a list of addresses by unlocking their staked DREAM.
func (k Keeper) RefundBonds(ctx context.Context, recipients []string, totalAmount math.Int) error {
	if k.repKeeper == nil {
		return nil // No-op when x/rep not wired
	}
	if len(recipients) == 0 || totalAmount.IsZero() {
		return nil
	}

	// Distribute evenly among recipients
	amountPerRecipient := totalAmount.Quo(math.NewInt(int64(len(recipients))))
	if amountPerRecipient.IsZero() {
		return nil
	}

	for _, recipient := range recipients {
		recipientBytes, err := k.addressCodec.StringToBytes(recipient)
		if err != nil {
			continue // Skip invalid addresses
		}
		// Unlock staked DREAM back to available balance
		if err := k.repKeeper.UnlockDREAM(ctx, sdk.AccAddress(recipientBytes), amountPerRecipient); err != nil {
			// Log but don't fail - some recipients may not have enough staked
			continue
		}
	}

	return nil
}

// GetModuleAddress returns the forum module account address (authority).
func (k Keeper) GetModuleAddress() string {
	addr, _ := k.addressCodec.BytesToString(k.authority)
	return addr
}

// Helper functions for time-related operations

// GetBlockTime returns the current block time as Unix timestamp.
func (k Keeper) GetBlockTime(ctx context.Context) int64 {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	return sdkCtx.BlockTime().Unix()
}

// GetBlockHeight returns the current block height.
func (k Keeper) GetBlockHeight(ctx context.Context) int64 {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	return sdkCtx.BlockHeight()
}

// Helper functions for address validation

// ValidateAddress validates an address string and returns the bytes.
func (k Keeper) ValidateAddress(addr string) ([]byte, error) {
	return k.addressCodec.StringToBytes(addr)
}

// AddressToString converts address bytes to string.
func (k Keeper) AddressToString(addr []byte) (string, error) {
	return k.addressCodec.BytesToString(addr)
}

// GetAuthorityString returns the module authority as a string.
func (k Keeper) GetAuthorityString() string {
	addr, err := k.addressCodec.BytesToString(k.authority)
	if err != nil {
		return ""
	}
	return addr
}

// GetSalvationCounters delegates to x/rep.
func (k Keeper) GetSalvationCounters(ctx context.Context, addr string) (uint32, int64, error) {
	if k.repKeeper == nil {
		return 0, 0, nil
	}
	return k.repKeeper.GetSalvationCounters(ctx, addr)
}

// UpdateSalvationCounters delegates to x/rep.
func (k Keeper) UpdateSalvationCounters(ctx context.Context, addr string, epochSalvations uint32, lastEpoch int64) error {
	if k.repKeeper == nil {
		return nil
	}
	return k.repKeeper.UpdateSalvationCounters(ctx, addr, epochSalvations, lastEpoch)
}

// GetTrustLevel returns the trust level for a member via x/rep.
// The shield module address returns the level its ZK proof established
// (shieldtypes.ProvenTrustLevel), or TRUST_LEVEL_NEW when there is none.
func (k Keeper) GetTrustLevel(ctx context.Context, addr string) uint64 {
	if k.repKeeper == nil {
		return uint64(reptypes.TrustLevel_TRUST_LEVEL_TRUSTED) // Fallback when x/rep not wired
	}
	addrBytes, err := k.addressCodec.StringToBytes(addr)
	if err != nil {
		return 0
	}
	if sdk.AccAddress(addrBytes).Equals(shieldModuleAddress) {
		// Anonymous: the level the ZK proof established. No proven level means
		// the message didn't come through a shield exec, so nothing about the
		// actual signer is known: report the lowest level.
		if proven, ok := shieldtypes.ProvenTrustLevel(ctx); ok {
			return uint64(proven)
		}
		return uint64(reptypes.TrustLevel_TRUST_LEVEL_NEW)
	}
	trustLevel, err := k.repKeeper.GetTrustLevel(ctx, sdk.AccAddress(addrBytes))
	if err != nil {
		return 0
	}
	return commontypes.Saturate[uint64](trustLevel)
}

// requireForumNotPaused refuses user-content writes and moderation actions
// (hide, lock, move, freeze, pin/unpin, unlock) while params.forum_paused is
// set (the emergency stop). Appeals and fund exits (bounty cancel / award,
// stake release) stay open so a pause never strands value: hide and lock
// expiry keep running, and a blocked appeal window would let a hide
// finalize unappealed. appeals_paused stops appeals on its own.
func (k Keeper) requireForumNotPaused(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if err == nil && params.ForumPaused {
		return types.ErrForumPaused
	}
	return nil
}

// setRootCategory moves a thread root to another category, re-keying its
// PostsByPinned entry when it is pinned: the index is keyed (category,
// post), so a move that only changed CategoryId left the pin listed under
// the old category and leaked the entry on unpin (FRM-31). RootsByCategory
// is re-keyed the same way, except for a DELETED root: it left that index
// when it was deleted, and a reversed move (which can land after the
// deletion) must not put it back, or the deleted thread would count toward
// its category again and the index would differ from a genesis import. The
// same holds for PostsByPinned: a deleted root keeps its pinned flag but
// left the pinned index when it was deleted. The caller stores the post.
func (k Keeper) setRootCategory(ctx context.Context, post *types.Post, categoryID uint64) error {
	if post.CategoryId != categoryID && post.Status != types.PostStatus_POST_STATUS_DELETED {
		if err := k.RootsByCategory.Remove(ctx, collections.Join(post.CategoryId, post.PostId)); err != nil {
			return err
		}
		if err := k.RootsByCategory.Set(ctx, collections.Join(categoryID, post.PostId)); err != nil {
			return err
		}
	}
	if post.Pinned && post.CategoryId != categoryID && post.Status != types.PostStatus_POST_STATUS_DELETED {
		if err := k.PostsByPinned.Remove(ctx, collections.Join(post.CategoryId, post.PostId)); err != nil {
			return err
		}
		if err := k.PostsByPinned.Set(ctx, collections.Join(categoryID, post.PostId)); err != nil {
			return err
		}
	}
	post.CategoryId = categoryID
	return nil
}
