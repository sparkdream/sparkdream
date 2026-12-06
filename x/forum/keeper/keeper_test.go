package keeper_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/address"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	commonstypes "sparkdream/x/commons/types"
	"sparkdream/x/forum/keeper"
	module "sparkdream/x/forum/module"
	"sparkdream/x/forum/types"
	reptypes "sparkdream/x/rep/types"
)

// Test addresses - generated dynamically with valid checksums
var (
	testCreatorAddr   sdk.AccAddress
	testCreator       string
	testCreator2Addr  sdk.AccAddress
	testCreator2      string
	testSentinelAddr  sdk.AccAddress
	testSentinel      string
	testAuthorityAddr sdk.AccAddress
	testAuthority     string
	testAddrCodec     address.Codec
)

func init() {
	// Initialize the address codec for cosmos prefix
	testAddrCodec = addresscodec.NewBech32Codec("cosmos")

	// Create deterministic test addresses with valid checksums
	// Each address uses a different byte pattern to ensure uniqueness
	testCreatorAddr = sdk.AccAddress(bytes.Repeat([]byte{1}, 20))
	testCreator, _ = testAddrCodec.BytesToString(testCreatorAddr)

	testCreator2Addr = sdk.AccAddress(bytes.Repeat([]byte{2}, 20))
	testCreator2, _ = testAddrCodec.BytesToString(testCreator2Addr)

	testSentinelAddr = sdk.AccAddress(bytes.Repeat([]byte{3}, 20))
	testSentinel, _ = testAddrCodec.BytesToString(testSentinelAddr)

	testAuthorityAddr = sdk.AccAddress(bytes.Repeat([]byte{4}, 20))
	testAuthority, _ = testAddrCodec.BytesToString(testAuthorityAddr)
}

type fixture struct {
	ctx           context.Context
	keeper        keeper.Keeper
	addressCodec  address.Codec
	msgServer     types.MsgServer
	bankKeeper    *mockBankKeeper
	repKeeper     *mockRepKeeper
	commonsKeeper *mockCommonsKeeper
}

// mockBankKeeper implements types.BankKeeper for testing
type mockBankKeeper struct {
	SpendableCoinsFn               func(ctx context.Context, addr sdk.AccAddress) sdk.Coins
	SendCoinsFn                    func(ctx context.Context, fromAddr, toAddr sdk.AccAddress, amt sdk.Coins) error
	SendCoinsFromAccountToModuleFn func(ctx context.Context, senderAddr sdk.AccAddress, recipientModule string, amt sdk.Coins) error
	SendCoinsFromModuleToAccountFn func(ctx context.Context, senderModule string, recipientAddr sdk.AccAddress, amt sdk.Coins) error
	SendCoinsFromModuleToModuleFn  func(ctx context.Context, senderModule, recipientModule string, amt sdk.Coins) error
	BurnCoinsFn                    func(ctx context.Context, moduleName string, amt sdk.Coins) error
	MintCoinsFn                    func(ctx context.Context, moduleName string, amt sdk.Coins) error
	// Track calls for assertion
	SendCoinsFromAccountToModuleCalls []forumSendCoinsCall
	SendCoinsFromModuleToModuleCalls  []forumModToModCall
	BurnCoinsCalls                    []forumBurnCoinsCall
}

type forumModToModCall struct {
	SenderModule    string
	RecipientModule string
	Amt             sdk.Coins
}

type forumSendCoinsCall struct {
	SenderAddr      sdk.AccAddress
	RecipientModule string
	Amt             sdk.Coins
}

type forumBurnCoinsCall struct {
	ModuleName string
	Amt        sdk.Coins
}

func (m *mockBankKeeper) SpendableCoins(ctx context.Context, addr sdk.AccAddress) sdk.Coins {
	if m.SpendableCoinsFn != nil {
		return m.SpendableCoinsFn(ctx, addr)
	}
	return sdk.NewCoins(sdk.NewCoin("usprkdrm", math.NewInt(1000000000)))
}

func (m *mockBankKeeper) SendCoins(ctx context.Context, fromAddr, toAddr sdk.AccAddress, amt sdk.Coins) error {
	if m.SendCoinsFn != nil {
		return m.SendCoinsFn(ctx, fromAddr, toAddr, amt)
	}
	return nil
}

func (m *mockBankKeeper) SendCoinsFromAccountToModule(ctx context.Context, senderAddr sdk.AccAddress, recipientModule string, amt sdk.Coins) error {
	m.SendCoinsFromAccountToModuleCalls = append(m.SendCoinsFromAccountToModuleCalls, forumSendCoinsCall{
		SenderAddr:      senderAddr,
		RecipientModule: recipientModule,
		Amt:             amt,
	})
	if m.SendCoinsFromAccountToModuleFn != nil {
		return m.SendCoinsFromAccountToModuleFn(ctx, senderAddr, recipientModule, amt)
	}
	return nil
}

func (m *mockBankKeeper) SendCoinsFromModuleToAccount(ctx context.Context, senderModule string, recipientAddr sdk.AccAddress, amt sdk.Coins) error {
	if m.SendCoinsFromModuleToAccountFn != nil {
		return m.SendCoinsFromModuleToAccountFn(ctx, senderModule, recipientAddr, amt)
	}
	return nil
}

func (m *mockBankKeeper) SendCoinsFromModuleToModule(ctx context.Context, senderModule, recipientModule string, amt sdk.Coins) error {
	m.SendCoinsFromModuleToModuleCalls = append(m.SendCoinsFromModuleToModuleCalls, forumModToModCall{
		SenderModule:    senderModule,
		RecipientModule: recipientModule,
		Amt:             amt,
	})
	if m.SendCoinsFromModuleToModuleFn != nil {
		return m.SendCoinsFromModuleToModuleFn(ctx, senderModule, recipientModule, amt)
	}
	return nil
}

func (m *mockBankKeeper) BurnCoins(ctx context.Context, moduleName string, amt sdk.Coins) error {
	m.BurnCoinsCalls = append(m.BurnCoinsCalls, forumBurnCoinsCall{
		ModuleName: moduleName,
		Amt:        amt,
	})
	if m.BurnCoinsFn != nil {
		return m.BurnCoinsFn(ctx, moduleName, amt)
	}
	return nil
}

func (m *mockBankKeeper) MintCoins(ctx context.Context, moduleName string, amt sdk.Coins) error {
	if m.MintCoinsFn != nil {
		return m.MintCoinsFn(ctx, moduleName, amt)
	}
	return nil
}

// mockRepKeeper implements types.RepKeeper for testing
type mockRepKeeper struct {
	// bondedRoleConfig is the last config the keeper wrote through.
	bondedRoleConfig *reptypes.BondedRoleConfig

	CreateAppealInitiativeFn func(ctx context.Context, initiativeType string, payload []byte, deadline int64) (uint64, error)
	CreateGovActionAppealFn  func(ctx context.Context, actionType reptypes.GovActionType, actionTarget string, appellant sdk.AccAddress, reason string) (uint64, uint64, error)
	IsMemberFn               func(ctx context.Context, addr sdk.AccAddress) bool
	IsActiveMemberFn         func(ctx context.Context, addr sdk.AccAddress) bool
	GetMemberFn              func(ctx context.Context, addr sdk.AccAddress) (reptypes.Member, error)
	CanActAsFn               func(ctx context.Context, signer, stored string) bool
	SameMemberFn             func(ctx context.Context, a, b string) bool
	// RecentAddressesOfFn overrides the alias set (canonical first) for
	// tests that model a member key migration.
	RecentAddressesOfFn             func(ctx context.Context, member string) []string
	GetTrustLevelFn                 func(addr sdk.AccAddress) uint64
	ValidateInitiativeReferenceFn   func(ctx context.Context, initiativeID uint64) error
	RegisterContentInitiativeLinkFn func(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error
	RemoveContentInitiativeLinkFn   func(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error
	nextInitiativeID                uint64
	tags                            map[string]reptypes.Tag
	reservedTags                    map[string]reptypes.ReservedTag
	sentinels                       map[string]reptypes.BondedRole
	roleActivities                  map[string]reptypes.RoleActivity
	// authorBonds keyed by "<targetType>:<targetID>" -> stake snapshot. Tests
	// pre-seed entries to exercise the slash/restore lifecycle. Empty / nil
	// map disables tracking (treat as "no bond exists").
	authorBonds map[string]reptypes.Stake
	// restoreCalls / restoreError observe RestoreAuthorBond invocations.
	restoreCalls []reptypes.Stake
	restoreError error
	// deductCalls / warningCalls observe the unappealed-hide finalization
	// hooks (Tier 0 and Tier 1 from the promotion-slash plan).
	deductCalls       []mockDeductCall
	warningCalls      []mockWarningCall
	sentinelPoolCalls []sentinelPoolCall
	// mintDreamCalls observes MintDREAM invocations (curation rewards, etc.).
	mintDreamCalls []mockMintDreamCall
	// currentEpoch is returned by CurrentSentinelRewardEpoch; tests set it to
	// bucket curation-accuracy ticks into a known reward epoch.
	currentEpoch uint64
	// mintDreamErr, when set, makes MintDREAM fail (exercises reward-failure paths).
	mintDreamErr error

	// clawBackCalls observes ClawBackContentRep invocations (a hide that
	// stands takes back the reputation the post's stakes earned).
	clawBackCalls []mockContentRepCall
	// adoptCalls observes AdoptContentRep invocations (the v3 migration
	// carrying over what retired stakes had credited).
	adoptCalls []mockContentRepCall
	// unlockDreamErr, when set, makes UnlockDREAM fail for that address.
	unlockDreamErr map[string]error
	// burnDreamCalls observes BurnDREAM invocations so the slash test can
	// assert the staker's portion was burned.
	burnDreamCalls []mockBurnDreamCall
	// lockDreamCalls / unlockDreamCalls observe Lock/Unlock for assertion.
	lockDreamCalls   []mockLockDreamCall
	unlockDreamCalls []mockLockDreamCall
}

type mockBurnDreamCall struct {
	Addr   string
	Amount math.Int
}

type mockLockDreamCall struct {
	Addr   string
	Amount math.Int
}

type mockMintDreamCall struct {
	Addr   string
	Amount math.Int
}

type mockDeductCall struct {
	Addr   string
	Tag    string
	Amount math.LegacyDec
}

type mockWarningCall struct {
	Member          string
	IssuedBy        string
	Reason          string
	EvidencePostIDs []uint64
}

func authorBondKey(t reptypes.StakeTargetType, id uint64) string {
	return fmt.Sprintf("%d:%d", int32(t), id)
}

func (m *mockRepKeeper) TagExists(_ context.Context, name string) (bool, error) {
	_, ok := m.tags[name]
	return ok, nil
}

func (m *mockRepKeeper) IsReservedTag(_ context.Context, name string) (bool, error) {
	_, ok := m.reservedTags[name]
	return ok, nil
}

func (m *mockRepKeeper) GetReservedTag(_ context.Context, name string) (reptypes.ReservedTag, error) {
	rt, ok := m.reservedTags[name]
	if !ok {
		return reptypes.ReservedTag{}, reptypes.ErrTagNotRegistered
	}
	return rt, nil
}

func (m *mockRepKeeper) GetTag(_ context.Context, name string) (reptypes.Tag, error) {
	t, ok := m.tags[name]
	if !ok {
		return reptypes.Tag{}, reptypes.ErrTagNotRegistered
	}
	return t, nil
}

func (m *mockRepKeeper) IncrementTagUsage(_ context.Context, name string, ts int64) error {
	t, ok := m.tags[name]
	if !ok {
		return reptypes.ErrTagNotRegistered
	}
	t.UsageCount++
	t.LastUsedAt = ts
	if m.tags == nil {
		m.tags = make(map[string]reptypes.Tag)
	}
	m.tags[name] = t
	return nil
}

func (m *mockRepKeeper) DecrementTagUsage(_ context.Context, name string) error {
	t, ok := m.tags[name]
	if !ok {
		return reptypes.ErrTagNotRegistered
	}
	if t.UsageCount > 0 {
		t.UsageCount--
	}
	if m.tags == nil {
		m.tags = make(map[string]reptypes.Tag)
	}
	m.tags[name] = t
	return nil
}

func (m *mockRepKeeper) SetReservedTag(_ context.Context, rt reptypes.ReservedTag) error {
	if m.reservedTags == nil {
		m.reservedTags = make(map[string]reptypes.ReservedTag)
	}
	m.reservedTags[rt.Name] = rt
	return nil
}

func (m *mockRepKeeper) MintDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	if m.mintDreamErr != nil {
		return m.mintDreamErr
	}
	m.mintDreamCalls = append(m.mintDreamCalls, mockMintDreamCall{Addr: addr.String(), Amount: amount})
	return nil
}

func (m *mockRepKeeper) BurnDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	m.burnDreamCalls = append(m.burnDreamCalls, mockBurnDreamCall{Addr: addr.String(), Amount: amount})
	return nil
}

func (m *mockRepKeeper) LockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	m.lockDreamCalls = append(m.lockDreamCalls, mockLockDreamCall{Addr: addr.String(), Amount: amount})
	return nil
}

func (m *mockRepKeeper) UnlockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	if err := m.unlockDreamErr[addr.String()]; err != nil {
		return err
	}
	m.unlockDreamCalls = append(m.unlockDreamCalls, mockLockDreamCall{Addr: addr.String(), Amount: amount})
	return nil
}

// BurnLockedDREAM records the unlock and the burn it stands for, so tests
// asserting either call keep working.
func (m *mockRepKeeper) BurnLockedDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	if err := m.UnlockDREAM(ctx, addr, amount); err != nil {
		return err
	}
	return m.BurnDREAM(ctx, addr, amount)
}

func (m *mockRepKeeper) GetBalance(ctx context.Context, addr sdk.AccAddress) (math.Int, error) {
	return math.NewInt(30_000_000_000), nil // 30000 DREAM (covers sentinel locking backing requirement)
}

func (m *mockRepKeeper) TransferDREAM(ctx context.Context, sender, recipient sdk.AccAddress, amount math.Int, purpose reptypes.TransferPurpose) error {
	return nil
}

func (m *mockRepKeeper) IsMember(ctx context.Context, addr sdk.AccAddress) bool {
	if m.IsMemberFn != nil {
		return m.IsMemberFn(ctx, addr)
	}
	return true
}

func (m *mockRepKeeper) IsActiveMember(ctx context.Context, addr sdk.AccAddress) bool {
	if m.IsActiveMemberFn != nil {
		return m.IsActiveMemberFn(ctx, addr)
	}
	// Tests that model a non-member set IsMemberFn; a non-member is never
	// an active member.
	if m.IsMemberFn != nil {
		return m.IsMemberFn(ctx, addr)
	}
	return true
}

func (m *mockRepKeeper) GetMember(ctx context.Context, addr sdk.AccAddress) (reptypes.Member, error) {
	if m.GetMemberFn != nil {
		return m.GetMemberFn(ctx, addr)
	}
	// Return a member with sufficient StakedDream for sentinel operations
	staked := math.NewInt(5000)
	return reptypes.Member{
		StakedDream: &staked,
		TrustLevel:  reptypes.TrustLevel_TRUST_LEVEL_TRUSTED,
	}, nil
}

func (m *mockRepKeeper) GetTrustLevel(ctx context.Context, addr sdk.AccAddress) (reptypes.TrustLevel, error) {
	if m.GetTrustLevelFn != nil {
		return reptypes.TrustLevel(m.GetTrustLevelFn(addr)), nil
	}
	return reptypes.TrustLevel_TRUST_LEVEL_ESTABLISHED, nil
}

func (m *mockRepKeeper) GetReputationTier(ctx context.Context, addr sdk.AccAddress) (uint64, error) {
	return 5, nil // Return high tier to allow sentinel operations
}

// Alias contract: no migrations in unit tests, every address is its own canonical.
func (m *mockRepKeeper) CanActAs(ctx context.Context, signer, stored string) bool {
	if m.CanActAsFn != nil {
		return m.CanActAsFn(ctx, signer, stored)
	}
	return signer == stored
}
func (m *mockRepKeeper) SameMember(ctx context.Context, a, b string) bool {
	if m.SameMemberFn != nil {
		return m.SameMemberFn(ctx, a, b)
	}
	return a == b
}
func (m *mockRepKeeper) RecentAddressesOf(ctx context.Context, a string) []string {
	if m.RecentAddressesOfFn != nil {
		return m.RecentAddressesOfFn(ctx, a)
	}
	return []string{a}
}
func (m *mockRepKeeper) AllAddressesOf(_ context.Context, a string) []string { return []string{a} }

func (m *mockRepKeeper) ZeroMember(ctx context.Context, memberAddr sdk.AccAddress, reason string) error {
	return nil
}

func (m *mockRepKeeper) DemoteMember(ctx context.Context, memberAddr sdk.AccAddress, reason string) error {
	return nil
}

func (m *mockRepKeeper) CreateAppealInitiative(ctx context.Context, initiativeType string, payload []byte, deadline int64) (uint64, error) {
	if m.CreateAppealInitiativeFn != nil {
		return m.CreateAppealInitiativeFn(ctx, initiativeType, payload, deadline)
	}
	m.nextInitiativeID++
	return m.nextInitiativeID, nil
}

func (m *mockRepKeeper) CreateGovActionAppeal(ctx context.Context, actionType reptypes.GovActionType, actionTarget string, appellant sdk.AccAddress, reason string) (uint64, uint64, error) {
	if m.CreateGovActionAppealFn != nil {
		return m.CreateGovActionAppealFn(ctx, actionType, actionTarget, appellant, reason)
	}
	m.nextInitiativeID++
	return m.nextInitiativeID, m.nextInitiativeID, nil
}

func (m *mockRepKeeper) GetContentConviction(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (math.LegacyDec, error) {
	return math.LegacyZeroDec(), nil
}

func (m *mockRepKeeper) CreateAuthorBond(ctx context.Context, author sdk.AccAddress, targetType reptypes.StakeTargetType, targetID uint64, amount math.Int) (uint64, error) {
	if m.authorBonds == nil {
		m.authorBonds = make(map[string]reptypes.Stake)
	}
	m.authorBonds[authorBondKey(targetType, targetID)] = reptypes.Stake{
		Staker:     author.String(),
		TargetType: targetType,
		TargetId:   targetID,
		Amount:     amount,
	}
	return 1, nil
}

func (m *mockRepKeeper) SlashAuthorBond(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) error {
	if m.authorBonds != nil {
		delete(m.authorBonds, authorBondKey(targetType, targetID))
	}
	return nil
}

func (m *mockRepKeeper) GetAuthorBond(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (reptypes.Stake, error) {
	if m.authorBonds == nil {
		return reptypes.Stake{}, reptypes.ErrAuthorBondNotFound
	}
	s, ok := m.authorBonds[authorBondKey(targetType, targetID)]
	if !ok {
		return reptypes.Stake{}, reptypes.ErrAuthorBondNotFound
	}
	return s, nil
}

func (m *mockRepKeeper) RestoreAuthorBond(ctx context.Context, author sdk.AccAddress, targetType reptypes.StakeTargetType, targetID uint64, amount math.Int) error {
	if m.restoreError != nil {
		return m.restoreError
	}
	if m.authorBonds == nil {
		m.authorBonds = make(map[string]reptypes.Stake)
	}
	// Idempotency: skip if a bond already exists for this target.
	if _, exists := m.authorBonds[authorBondKey(targetType, targetID)]; exists {
		return nil
	}
	stake := reptypes.Stake{
		Staker:     author.String(),
		TargetType: targetType,
		TargetId:   targetID,
		Amount:     amount,
	}
	m.authorBonds[authorBondKey(targetType, targetID)] = stake
	m.restoreCalls = append(m.restoreCalls, stake)
	return nil
}

func (m *mockRepKeeper) ValidateInitiativeReference(ctx context.Context, initiativeID uint64) error {
	if m.ValidateInitiativeReferenceFn != nil {
		return m.ValidateInitiativeReferenceFn(ctx, initiativeID)
	}
	return nil
}

func (m *mockRepKeeper) RegisterContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error {
	if m.RegisterContentInitiativeLinkFn != nil {
		return m.RegisterContentInitiativeLinkFn(ctx, initiativeID, targetType, targetID)
	}
	return nil
}

func (m *mockRepKeeper) RemoveContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error {
	if m.RemoveContentInitiativeLinkFn != nil {
		return m.RemoveContentInitiativeLinkFn(ctx, initiativeID, targetType, targetID)
	}
	return nil
}

func (m *mockRepKeeper) GetBondedRole(_ context.Context, _ reptypes.RoleType, addr string) (reptypes.BondedRole, error) {
	br, ok := m.sentinels[addr]
	if !ok {
		return reptypes.BondedRole{}, reptypes.ErrBondedRoleNotFound
	}
	return br, nil
}

// EligibleForRole mirrors x/rep's Keeper.EligibleForRole against the mock's
// sentinels map. The UNBONDING staying-bond threshold uses the forum default
// min sentinel bond (the real keeper reads rep's BondedRoleConfig, which
// forum writes through from params.MinSentinelBond).
func (m *mockRepKeeper) EligibleForRole(_ context.Context, _ reptypes.RoleType, addr string) (reptypes.BondedRole, error) {
	br, ok := m.sentinels[addr]
	if !ok {
		return reptypes.BondedRole{}, reptypes.ErrBondedRoleNotFound
	}
	switch br.BondStatus {
	case reptypes.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL,
		reptypes.BondedRoleStatus_BONDED_ROLE_STATUS_RECOVERY:
		return br, nil
	case reptypes.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING:
		current, _ := math.NewIntFromString(br.CurrentBond)
		if current.IsNil() {
			current = math.ZeroInt()
		}
		pending := math.ZeroInt()
		if br.PendingUnbondAmount != "" {
			if p, pok := math.NewIntFromString(br.PendingUnbondAmount); pok {
				pending = p
			}
		}
		if current.Sub(pending).LT(types.DefaultMinSentinelBond) {
			return br, reptypes.ErrRoleUnbondingBelowMin
		}
		return br, nil
	default:
		return br, reptypes.ErrRoleDemoted
	}
}

// --- RoleActivity surface (shared accountability, owned by x/rep). The
// mock keeps a functional in-memory record so forum's cap/cooldown/counter
// behavior tests exercise the real read-back paths.

func (m *mockRepKeeper) roleActivity(addr string) reptypes.RoleActivity {
	if m.roleActivities == nil {
		m.roleActivities = map[string]reptypes.RoleActivity{}
	}
	ra, ok := m.roleActivities[addr]
	if !ok {
		ra = reptypes.RoleActivity{RoleType: reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL, Address: addr}
	}
	if ra.EpochActions == nil {
		ra.EpochActions = map[string]uint64{}
	}
	if ra.TotalActions == nil {
		ra.TotalActions = map[string]uint64{}
	}
	if ra.UpheldActions == nil {
		ra.UpheldActions = map[string]uint64{}
	}
	if ra.OverturnedActions == nil {
		ra.OverturnedActions = map[string]uint64{}
	}
	return ra
}

func (m *mockRepKeeper) RecordRoleAction(_ context.Context, _ reptypes.RoleType, addr, kind string) error {
	ra := m.roleActivity(addr)
	ra.EpochActions[kind]++
	ra.TotalActions[kind]++
	m.roleActivities[addr] = ra
	return nil
}

func (m *mockRepKeeper) RecordRoleOutcome(ctx context.Context, _ reptypes.RoleType, addr, kind string, upheld bool) error {
	ra := m.roleActivity(addr)
	ra.EpochAppealsResolved++
	if upheld && reptypes.UpheldKeepsStreak[kind] {
		ra.UpheldActions[kind]++
	} else if upheld {
		ra.UpheldActions[kind]++
		ra.ConsecutiveUpheld++
		ra.ConsecutiveOverturns = 0
	} else {
		ra.OverturnedActions[kind]++
		ra.ConsecutiveOverturns++
		ra.ConsecutiveUpheld = 0
		if reptypes.CooldownOnOverturn[kind] {
			ra.OverturnCooldownUntil = sdk.UnwrapSDKContext(ctx).BlockTime().Unix() + reptypes.DefaultRoleOverturnCooldown
		}
	}
	m.roleActivities[addr] = ra
	if !upheld && ra.ConsecutiveOverturns >= reptypes.DefaultMaxConsecutiveOverturnsBeforeDemotion {
		_ = m.SetBondStatus(ctx, reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL, addr,
			reptypes.BondedRoleStatus_BONDED_ROLE_STATUS_DEMOTED,
			sdk.UnwrapSDKContext(ctx).BlockTime().Unix()+reptypes.DefaultSentinelDemotionCooldown)
	}
	return nil
}

// RecordRoleRejection mirrors x/rep's: an accuracy miss and the per-kind
// overturned counter, no streak, cooldown or demotion (REP-R-207).
func (m *mockRepKeeper) RecordRoleRejection(_ context.Context, _ reptypes.RoleType, addr, kind string) error {
	ra := m.roleActivity(addr)
	ra.EpochAppealsResolved++
	ra.OverturnedActions[kind]++
	m.roleActivities[addr] = ra
	return nil
}

func (m *mockRepKeeper) RoleOverturnCooldownUntil(_ context.Context, _ reptypes.RoleType, addr string) int64 {
	if m.roleActivities == nil {
		return 0
	}
	return m.roleActivities[addr].OverturnCooldownUntil
}

func (m *mockRepKeeper) RoleEpochActionCount(_ context.Context, _ reptypes.RoleType, addr, kind string) uint64 {
	if m.roleActivities == nil {
		return 0
	}
	return m.roleActivities[addr].EpochActions[kind]
}

func (m *mockRepKeeper) GetRoleActivity(_ context.Context, _ reptypes.RoleType, addr string) (reptypes.RoleActivity, error) {
	return m.roleActivity(addr), nil
}

func (m *mockRepKeeper) BumpRoleEpochAppealsResolved(_ context.Context, _ reptypes.RoleType, addr string) error {
	ra := m.roleActivity(addr)
	ra.EpochAppealsResolved++
	m.roleActivities[addr] = ra
	return nil
}

func (m *mockRepKeeper) ReserveBond(_ context.Context, _ reptypes.RoleType, addr string, amount math.Int) error {
	br, ok := m.sentinels[addr]
	if !ok {
		return reptypes.ErrBondedRoleNotFound
	}
	current, _ := math.NewIntFromString(br.CurrentBond)
	committed, _ := math.NewIntFromString(br.TotalCommittedBond)
	avail := current.Sub(committed)
	if avail.LT(amount) {
		return reptypes.ErrInsufficientBond
	}
	br.TotalCommittedBond = committed.Add(amount).String()
	m.sentinels[addr] = br
	return nil
}

func (m *mockRepKeeper) ReleaseBond(_ context.Context, _ reptypes.RoleType, addr string, amount math.Int) error {
	br, ok := m.sentinels[addr]
	if !ok {
		return reptypes.ErrBondedRoleNotFound
	}
	committed, _ := math.NewIntFromString(br.TotalCommittedBond)
	released := committed.Sub(amount)
	if released.IsNegative() {
		released = math.ZeroInt()
	}
	br.TotalCommittedBond = released.String()
	m.sentinels[addr] = br
	return nil
}

func (m *mockRepKeeper) RecordActivity(_ context.Context, _ reptypes.RoleType, addr string) error {
	br, ok := m.sentinels[addr]
	if !ok {
		return nil
	}
	br.ConsecutiveInactiveEpochs = 0
	m.sentinels[addr] = br
	return nil
}

func (m *mockRepKeeper) CurrentSentinelRewardEpoch(_ context.Context) uint64 {
	return m.currentEpoch
}

func (m *mockRepKeeper) SetBondStatus(_ context.Context, _ reptypes.RoleType, addr string, status reptypes.BondedRoleStatus, cooldownUntil int64) error {
	br, ok := m.sentinels[addr]
	if !ok {
		return fmt.Errorf("sentinel %s not found", addr)
	}
	br.BondStatus = status
	br.DemotionCooldownUntil = cooldownUntil
	m.sentinels[addr] = br
	return nil
}

func (m *mockRepKeeper) SetBondedRoleConfig(_ context.Context, cfg reptypes.BondedRoleConfig) error {
	m.bondedRoleConfig = &cfg
	return nil
}

func (m *mockRepKeeper) GetSalvationCounters(_ context.Context, _ string) (uint32, int64, error) {
	return 0, 0, nil
}

func (m *mockRepKeeper) UpdateSalvationCounters(_ context.Context, _ string, _ uint32, _ int64) error {
	return nil
}

func (m *mockRepKeeper) DeductReputation(_ context.Context, addr sdk.AccAddress, tag string, amount math.LegacyDec) error {
	m.deductCalls = append(m.deductCalls, mockDeductCall{Addr: addr.String(), Tag: tag, Amount: amount})
	return nil
}

// mockContentRepCall records one ClawBackContentRep or AdoptContentRep call.
type mockContentRepCall struct {
	TargetType reptypes.StakeTargetType
	TargetID   uint64
	Author     string
	Amounts    map[string]math.LegacyDec
}

func (m *mockRepKeeper) ClawBackContentRep(_ context.Context, targetType reptypes.StakeTargetType, targetID uint64) error {
	m.clawBackCalls = append(m.clawBackCalls, mockContentRepCall{TargetType: targetType, TargetID: targetID})
	return nil
}

func (m *mockRepKeeper) AdoptContentRep(_ context.Context, targetType reptypes.StakeTargetType, targetID uint64, author string, amounts map[string]math.LegacyDec) error {
	m.adoptCalls = append(m.adoptCalls, mockContentRepCall{TargetType: targetType, TargetID: targetID, Author: author, Amounts: amounts})
	return nil
}

// sentinelPoolCall records a spam-tax contribution so tests can assert the
// money reached x/rep's pool API rather than some other account.
type sentinelPoolCall struct {
	Sender sdk.AccAddress
	Amount math.Int
}

func (m *mockRepKeeper) AddToSentinelRewardPool(_ context.Context, sender sdk.AccAddress, amount math.Int) error {
	m.sentinelPoolCalls = append(m.sentinelPoolCalls, sentinelPoolCall{Sender: sender, Amount: amount})
	return nil
}

func (m *mockRepKeeper) IssueWarning(_ context.Context, member, issuedBy, reason string, evidencePostIDs []uint64) error {
	m.warningCalls = append(m.warningCalls, mockWarningCall{
		Member:          member,
		IssuedBy:        issuedBy,
		Reason:          reason,
		EvidencePostIDs: append([]uint64(nil), evidencePostIDs...),
	})
	return nil
}

// mockCommonsKeeper implements types.CommonsKeeper for testing.
// mockIdentityKeeperForum returns legacy denoms for unit tests.
type mockIdentityKeeperForum struct{}

func (mockIdentityKeeperForum) IsIdentityKeeper()                      {}
func (m *mockIdentityKeeperForum) BondDenom(_ context.Context) string  { return "uspark" }
func (m *mockIdentityKeeperForum) DreamDenom(_ context.Context) string { return "udream" }

type mockCommonsKeeper struct {
	IsGroupPolicyMemberFn        func(ctx context.Context, policyAddr string, memberAddr string) (bool, error)
	IsGroupPolicyAddressFn       func(ctx context.Context, addr string) bool
	IsCouncilAuthorizedFn        func(ctx context.Context, addr string, council string, committee string) bool
	IsCouncilOrCommitteePolicyFn func(ctx context.Context, addr string, council string, committee string) bool
	categories                   map[uint64]commonstypes.Category
	categorySeq                  uint64
}

func (m *mockCommonsKeeper) setCategory(cat commonstypes.Category) {
	if m.categories == nil {
		m.categories = make(map[uint64]commonstypes.Category)
	}
	m.categories[cat.CategoryId] = cat
}

func (m *mockCommonsKeeper) GetCategory(_ context.Context, id uint64) (commonstypes.Category, bool) {
	cat, ok := m.categories[id]
	return cat, ok
}

func (m *mockCommonsKeeper) HasCategory(_ context.Context, id uint64) bool {
	_, ok := m.categories[id]
	return ok
}

func (m *mockCommonsKeeper) IsGroupPolicyMember(ctx context.Context, policyAddr string, memberAddr string) (bool, error) {
	if m.IsGroupPolicyMemberFn != nil {
		return m.IsGroupPolicyMemberFn(ctx, policyAddr, memberAddr)
	}
	return false, nil
}

func (m *mockCommonsKeeper) IsGroupPolicyAddress(ctx context.Context, addr string) bool {
	if m.IsGroupPolicyAddressFn != nil {
		return m.IsGroupPolicyAddressFn(ctx, addr)
	}
	return false
}

func (m *mockCommonsKeeper) IsCouncilOrCommitteePolicy(ctx context.Context, addr string, council string, committee string) bool {
	if m.IsCouncilOrCommitteePolicyFn != nil {
		return m.IsCouncilOrCommitteePolicyFn(ctx, addr, council, committee)
	}
	// Default: same answer as IsCouncilAuthorized (tests model the gov
	// authority, which both accept).
	return m.IsCouncilAuthorized(ctx, addr, council, committee)
}

func (m *mockCommonsKeeper) IsCouncilAuthorized(ctx context.Context, addr string, council string, committee string) bool {
	if m.IsCouncilAuthorizedFn != nil {
		return m.IsCouncilAuthorizedFn(ctx, addr, council, committee)
	}
	return false
}

func initFixtureWithCommons(t *testing.T, commonsKeeper types.CommonsKeeper) *fixture {
	t.Helper()

	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	addressCodec := addresscodec.NewBech32Codec("cosmos")
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)

	storeService := runtime.NewKVStoreService(storeKey)
	ctx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_test")).Ctx

	authority := authtypes.NewModuleAddress(types.GovModuleName)

	bankKeeper := &mockBankKeeper{}
	repKeeper := &mockRepKeeper{}

	k := keeper.NewKeeper(
		storeService,
		encCfg.Codec,
		addressCodec,
		authority.Bytes(),
		bankKeeper,
		repKeeper,
		commonsKeeper,
	)

	k.SetIdentityKeeper(&mockIdentityKeeperForum{})

	if err := k.Params.Set(ctx, types.DefaultParams()); err != nil {
		t.Fatalf("failed to set params: %v", err)
	}

	_, _ = k.PostSeq.Next(ctx)
	_, _ = k.BountySeq.Next(ctx)

	ck, _ := commonsKeeper.(*mockCommonsKeeper)

	return &fixture{
		ctx:           ctx,
		keeper:        k,
		addressCodec:  addressCodec,
		msgServer:     keeper.NewMsgServerImpl(k),
		bankKeeper:    bankKeeper,
		repKeeper:     repKeeper,
		commonsKeeper: ck,
	}
}

func initFixture(t *testing.T) *fixture {
	t.Helper()

	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	addressCodec := addresscodec.NewBech32Codec("cosmos")
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)

	storeService := runtime.NewKVStoreService(storeKey)
	ctx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_test")).Ctx

	authority := authtypes.NewModuleAddress(types.GovModuleName)

	bankKeeper := &mockBankKeeper{}
	repKeeper := &mockRepKeeper{}
	// Only the gov authority is council-authorized; group membership and
	// policy checks are permissive by default.
	commonsKeeper := &mockCommonsKeeper{}
	commonsKeeper.IsCouncilAuthorizedFn = func(_ context.Context, addr string, _ string, _ string) bool {
		addrBytes, err := addressCodec.StringToBytes(addr)
		if err != nil {
			return false
		}
		return bytes.Equal(authority.Bytes(), addrBytes)
	}
	commonsKeeper.IsGroupPolicyMemberFn = func(_ context.Context, _ string, _ string) (bool, error) {
		return true, nil
	}
	commonsKeeper.IsGroupPolicyAddressFn = func(_ context.Context, _ string) bool {
		return true
	}

	k := keeper.NewKeeper(
		storeService,
		encCfg.Codec,
		addressCodec,
		authority.Bytes(),
		bankKeeper,
		repKeeper,
		commonsKeeper,
	)
	k.SetIdentityKeeper(&mockIdentityKeeperForum{})

	// Initialize params
	if err := k.Params.Set(ctx, types.DefaultParams()); err != nil {
		t.Fatalf("failed to set params: %v", err)
	}

	// Prime sequences to start at 1 (skip 0 to avoid confusion with zero-value)
	// PostId=0 would conflict with ParentId=0 meaning "no parent"
	_, _ = k.PostSeq.Next(ctx)
	_, _ = k.BountySeq.Next(ctx)

	return &fixture{
		ctx:           ctx,
		keeper:        k,
		addressCodec:  addressCodec,
		msgServer:     keeper.NewMsgServerImpl(k),
		bankKeeper:    bankKeeper,
		repKeeper:     repKeeper,
		commonsKeeper: commonsKeeper,
	}
}

// Helper to get SDK context from fixture
func (f *fixture) sdkCtx() sdk.Context {
	return sdk.UnwrapSDKContext(f.ctx)
}

// Helper to create a test post
func (f *fixture) createTestPost(t *testing.T, author string, parentId, categoryId uint64) types.Post {
	t.Helper()
	postID, err := f.keeper.PostSeq.Next(f.ctx)
	if err != nil {
		t.Fatalf("failed to get next post ID: %v", err)
	}

	rootId := postID
	if parentId != 0 {
		parent, err := f.keeper.Post.Get(f.ctx, parentId)
		if err == nil {
			rootId = parent.RootId
		}
	}

	post := types.Post{
		PostId:     postID,
		Author:     author,
		CategoryId: categoryId,
		ParentId:   parentId,
		RootId:     rootId,
		Content:    "Test content",
		Status:     types.PostStatus_POST_STATUS_ACTIVE,
		CreatedAt:  f.sdkCtx().BlockTime().Unix(),
	}

	if err := f.keeper.Post.Set(f.ctx, postID, post); err != nil {
		t.Fatalf("failed to create test post: %v", err)
	}
	// FORUM-S2-8: seed PostsByUpvotes for root posts so query helpers find it.
	if parentId == 0 {
		if err := f.keeper.PostsByUpvotes.Set(f.ctx, collections.Join(post.UpvoteCount, postID)); err != nil {
			t.Fatalf("failed to seed PostsByUpvotes: %v", err)
		}
		// Roots are indexed under their category, as MsgCreatePost does.
		if err := f.keeper.RootsByCategory.Set(f.ctx, collections.Join(categoryId, postID)); err != nil {
			t.Fatalf("failed to seed RootsByCategory: %v", err)
		}
	} else if err := f.keeper.PostsByRoot.Set(f.ctx, collections.Join(rootId, postID)); err != nil {
		// Replies are indexed under their thread, as MsgCreatePost does.
		t.Fatalf("failed to seed PostsByRoot: %v", err)
	}

	return post
}

func (f *fixture) createTestCategory(t *testing.T, title string) commonstypes.Category {
	t.Helper()
	if f.commonsKeeper == nil {
		t.Fatalf("fixture has no mockCommonsKeeper")
	}
	f.commonsKeeper.categorySeq++
	cat := commonstypes.Category{
		CategoryId:  f.commonsKeeper.categorySeq,
		Title:       title,
		Description: "Test category",
	}
	f.commonsKeeper.setCategory(cat)
	return cat
}

// Helper to create a test bounty
func (f *fixture) createTestBounty(t *testing.T, creator string, threadId uint64, amount string) types.Bounty {
	t.Helper()
	bountyID, err := f.keeper.BountySeq.Next(f.ctx)
	if err != nil {
		t.Fatalf("failed to get next bounty ID: %v", err)
	}

	bounty := types.Bounty{
		Id:        bountyID,
		Creator:   creator,
		ThreadId:  threadId,
		Amount:    amount,
		Status:    types.BountyStatus_BOUNTY_STATUS_ACTIVE,
		ExpiresAt: f.sdkCtx().BlockTime().Unix() + 86400*7, // 7 days
		CreatedAt: f.sdkCtx().BlockTime().Unix(),
	}

	if err := f.keeper.Bounty.Set(f.ctx, bountyID, bounty); err != nil {
		t.Fatalf("failed to create test bounty: %v", err)
	}
	if err := f.keeper.ActiveBountyByThread.Set(f.ctx, threadId, bountyID); err != nil {
		t.Fatalf("failed to set active bounty index: %v", err)
	}
	// FORUM-S2-8: seed creator/expiry indexes used by query helpers.
	if err := f.keeper.BountiesByCreator.Set(f.ctx, collections.Join(creator, bountyID)); err != nil {
		t.Fatalf("failed to seed BountiesByCreator: %v", err)
	}
	if err := f.keeper.BountiesByExpiry.Set(f.ctx, collections.Join(bounty.ExpiresAt, bountyID)); err != nil {
		t.Fatalf("failed to seed BountiesByExpiry: %v", err)
	}

	return bounty
}

// Helper to create a test sentinel. Registers both the forum-local counter
// record and (via the mock rep keeper) the accountability/bond record owned
// by x/rep.
func (f *fixture) createTestSentinel(t *testing.T, addr string, bond string) types.SentinelActivity {
	t.Helper()
	sentinel := types.SentinelActivity{
		Address:    addr,
		TotalHides: 0,
		EpochHides: 0,
		TotalLocks: 0,
		EpochLocks: 0,
		TotalMoves: 0,
		EpochMoves: 0,
	}

	if err := f.keeper.SentinelActivity.Set(f.ctx, addr, sentinel); err != nil {
		t.Fatalf("failed to create test sentinel: %v", err)
	}

	if f.repKeeper.sentinels == nil {
		f.repKeeper.sentinels = make(map[string]reptypes.BondedRole)
	}
	f.repKeeper.sentinels[addr] = reptypes.BondedRole{
		Address:            addr,
		CurrentBond:        bond,
		TotalCommittedBond: "0",
		BondStatus:         reptypes.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL,
	}

	return sentinel
}

// Helper to create a test tag in the mock rep keeper's tag registry.
func (f *fixture) createTestTag(t *testing.T, name string) reptypes.Tag {
	t.Helper()
	tag := reptypes.Tag{
		Name:      name,
		CreatedAt: f.sdkCtx().BlockTime().Unix(),
	}
	if f.repKeeper.tags == nil {
		f.repKeeper.tags = make(map[string]reptypes.Tag)
	}
	f.repKeeper.tags[name] = tag
	return tag
}
