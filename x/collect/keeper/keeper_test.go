package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/core/address"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/collect/keeper"
	module "sparkdream/x/collect/module"
	"sparkdream/x/collect/types"
	reptypes "sparkdream/x/rep/types"
)

// ---------------------------------------------------------------------------
// Minimal fixture (used by legacy param/genesis tests)
// ---------------------------------------------------------------------------

type fixture struct {
	ctx          context.Context
	keeper       keeper.Keeper
	addressCodec address.Codec
}

func initFixture(t *testing.T) *fixture {
	t.Helper()

	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	addressCodec := addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)

	storeService := runtime.NewKVStoreService(storeKey)
	ctx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_test")).Ctx

	authority := authtypes.NewModuleAddress(types.GovModuleName)

	k := keeper.NewKeeper(
		storeService,
		encCfg.Codec,
		addressCodec,
		authority,
		nil, // bankKeeper
		nil, // commonsKeeper
		nil, // forumKeeper
	)

	// Initialize params
	if err := k.Params.Set(ctx, types.DefaultParams()); err != nil {
		t.Fatalf("failed to set params: %v", err)
	}

	return &fixture{
		ctx:          ctx,
		keeper:       k,
		addressCodec: addressCodec,
	}
}

// ---------------------------------------------------------------------------
// Mock BankKeeper
// ---------------------------------------------------------------------------

type mockBankKeeper struct {
	spendableCoinsFn               func(ctx context.Context, addr sdk.AccAddress) sdk.Coins
	sendCoinsFn                    func(ctx context.Context, from, to sdk.AccAddress, amt sdk.Coins) error
	sendCoinsFromAccountToModuleFn func(ctx context.Context, sender sdk.AccAddress, recipientModule string, amt sdk.Coins) error
	sendCoinsFromModuleToAccountFn func(ctx context.Context, senderModule string, recipient sdk.AccAddress, amt sdk.Coins) error
	burnCoinsFn                    func(ctx context.Context, moduleName string, amt sdk.Coins) error
}

func (m *mockBankKeeper) SpendableCoins(ctx context.Context, addr sdk.AccAddress) sdk.Coins {
	if m.spendableCoinsFn != nil {
		return m.spendableCoinsFn(ctx, addr)
	}
	return sdk.NewCoins(sdk.NewCoin("uspark", math.NewInt(1_000_000_000)))
}

func (m *mockBankKeeper) SendCoins(ctx context.Context, from, to sdk.AccAddress, amt sdk.Coins) error {
	if m.sendCoinsFn != nil {
		return m.sendCoinsFn(ctx, from, to, amt)
	}
	return nil
}

func (m *mockBankKeeper) SendCoinsFromAccountToModule(ctx context.Context, sender sdk.AccAddress, recipientModule string, amt sdk.Coins) error {
	if m.sendCoinsFromAccountToModuleFn != nil {
		return m.sendCoinsFromAccountToModuleFn(ctx, sender, recipientModule, amt)
	}
	return nil
}

func (m *mockBankKeeper) SendCoinsFromModuleToAccount(ctx context.Context, senderModule string, recipient sdk.AccAddress, amt sdk.Coins) error {
	if m.sendCoinsFromModuleToAccountFn != nil {
		return m.sendCoinsFromModuleToAccountFn(ctx, senderModule, recipient, amt)
	}
	return nil
}

func (m *mockBankKeeper) BurnCoins(ctx context.Context, moduleName string, amt sdk.Coins) error {
	if m.burnCoinsFn != nil {
		return m.burnCoinsFn(ctx, moduleName, amt)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Mock RepKeeper
// ---------------------------------------------------------------------------

// dreamCall records a single LockDREAM/UnlockDREAM/BurnDREAM invocation so
// tests can assert on the inviter address and amount that flowed through the
// rep keeper, without having to wire a real DREAM ledger.
type dreamCall struct {
	addr   sdk.AccAddress
	amount math.Int
}

// repDeductionCall records a per-tag reputation deduction so tests can assert
// the address, tag, and amount that flowed through the rep keeper on slash
// paths without wiring a real reputation store.
type repDeductionCall struct {
	addr   sdk.AccAddress
	tag    string
	amount math.LegacyDec
}

// clawBackContentRepCall records a ClawBackContentRep invocation.
type clawBackContentRepCall struct {
	targetType reptypes.StakeTargetType
	targetID   uint64
}

// restoreAuthorBondCall records a RestoreAuthorBond invocation so tests can
// assert the sentinel self-correct path restored the snapshotted bond.
type restoreAuthorBondCall struct {
	author     sdk.AccAddress
	targetType reptypes.StakeTargetType
	targetID   uint64
	amount     math.Int
}

type mockRepKeeper struct {
	getContentConvictionFn func(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (math.LegacyDec, error)
	isMemberFn             func(ctx context.Context, addr sdk.AccAddress) bool
	getTrustLevelFn        func(ctx context.Context, addr sdk.AccAddress) (reptypes.TrustLevel, error)
	lockDREAMFn            func(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
	unlockDREAMFn          func(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
	burnDREAMFn            func(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
	deductReputationFn     func(ctx context.Context, addr sdk.AccAddress, tag string, amount math.LegacyDec) error
	sameMemberFn           func(ctx context.Context, a, b string) bool

	// Call recorders, optional. Tests opt in by setting the *Fn fields above
	// to write into these slices.
	lockCalls             []dreamCall
	unlockCalls           []dreamCall
	burnCalls             []dreamCall
	mintCalls             []dreamCall
	deductReputationCalls []repDeductionCall

	// Author-bond restore path (MsgUnhideContent). getAuthorBondFn lets a
	// test simulate an existing bond so HideContent snapshots its amount;
	// the call recorders capture the restore side.
	getAuthorBondFn        func(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (reptypes.Stake, error)
	restoreAuthorBondCalls []restoreAuthorBondCall
	// clawBackContentRepCalls records ClawBackContentRep invocations.
	clawBackContentRepCalls []clawBackContentRepCall
	addReputationCalls      []repDeductionCall

	// Per-tag score map used at hide time to snapshot the ACTUAL rep
	// deduction (min(score, penalty)). Default: empty map — every
	// deduction floors at zero, so nothing is restorable unless a test
	// seeds scores here.
	getReputationScoresFn func(ctx context.Context, addr string) (map[string]string, error)

	// RoleActivity surface recorders (shared content-sentinel accountability,
	// owned by x/rep). Tests read these to assert collect reports actions,
	// appeal filings, and outcomes; overturnCooldownUntil simulates the
	// shared cooldown gate (0 = none).
	roleActionCalls       []roleActionCall
	roleOutcomeCalls      []roleOutcomeCall
	overturnCooldownUntil map[string]int64

	// Tag registry behavior. KnownTags: tag names that exist in the registry
	// (nil map means permissive — any tag accepted, so existing non-tag tests
	// aren't broken). ReservedTags: subset of KnownTags rejected as reserved.
	knownTags              map[string]bool
	reservedTags           map[string]bool
	incrementTagUsageCalls []incrementTagUsageCall
	decrementTagUsageCalls []string // ordered list of tag names passed to DecrementTagUsage

	// Bonded-role state, keyed by (roleType, addr). Tests seed this directly
	// via SeedBondedRole to simulate a curator having bonded via x/rep.
	bondedRoles       map[string]reptypes.BondedRole
	bondedRoleConfigs map[reptypes.RoleType]reptypes.BondedRoleConfig

	// Moderation appeals opened via CreateGovActionAppeal ("<type>:<target>").
	appealCalls []string
	// onCreateGovActionAppeal, when set, runs inside CreateGovActionAppeal,
	// where the real x/rep keeper reads the appeal target to seat the jury.
	onCreateGovActionAppeal func(ctx context.Context, actionType reptypes.GovActionType, target string)
}

func (m *mockRepKeeper) CreateGovActionAppeal(ctx context.Context, actionType reptypes.GovActionType, target string, _ sdk.AccAddress, _ string) (uint64, uint64, error) {
	if m.onCreateGovActionAppeal != nil {
		m.onCreateGovActionAppeal(ctx, actionType, target)
	}
	m.appealCalls = append(m.appealCalls, actionType.String()+":"+target)
	return uint64(len(m.appealCalls)), uint64(1000 + len(m.appealCalls)), nil
}

// SeedBondedRole inserts a BondedRole record into the mock keyed by
// (roleType, addr). Used by tests to stand in for a curator having bonded
// via x/rep before collect runs its handlers.
func (m *mockRepKeeper) SeedBondedRole(roleType reptypes.RoleType, addr string, role reptypes.BondedRole) {
	if m.bondedRoles == nil {
		m.bondedRoles = make(map[string]reptypes.BondedRole)
	}
	m.bondedRoles[mockBondedRoleKey(roleType, addr)] = role
}

func mockBondedRoleKey(roleType reptypes.RoleType, addr string) string {
	return reptypes.RoleType_name[int32(roleType)] + "/" + addr
}

type incrementTagUsageCall struct {
	Name      string
	Timestamp int64
}

// Alias contract defaults: no migrations in unit tests.
func (m *mockRepKeeper) CanActAs(_ context.Context, signer, stored string) bool {
	return signer == stored
}
func (m *mockRepKeeper) SameMember(ctx context.Context, a, b string) bool {
	if m.sameMemberFn != nil {
		return m.sameMemberFn(ctx, a, b)
	}
	return a == b
}
func (m *mockRepKeeper) RecentAddressesOf(_ context.Context, member string) []string {
	return []string{member}
}
func (m *mockRepKeeper) AllAddressesOf(_ context.Context, member string) []string {
	return []string{member}
}

func (m *mockRepKeeper) IsActiveMember(ctx context.Context, addr sdk.AccAddress) bool {
	if m.isMemberFn != nil {
		return m.isMemberFn(ctx, addr)
	}
	return true
}

func (m *mockRepKeeper) GetTrustLevel(ctx context.Context, addr sdk.AccAddress) (reptypes.TrustLevel, error) {
	if m.getTrustLevelFn != nil {
		return m.getTrustLevelFn(ctx, addr)
	}
	return reptypes.TrustLevel_TRUST_LEVEL_ESTABLISHED, nil
}

func (m *mockRepKeeper) LockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	if m.lockDREAMFn != nil {
		return m.lockDREAMFn(ctx, addr, amount)
	}
	return nil
}

func (m *mockRepKeeper) UnlockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	if m.unlockDREAMFn != nil {
		return m.unlockDREAMFn(ctx, addr, amount)
	}
	return nil
}

// BurnLockedDREAM runs the unlock and the burn hooks it stands for, so tests
// observing either keep working.
func (m *mockRepKeeper) BurnLockedDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	if err := m.UnlockDREAM(ctx, addr, amount); err != nil {
		return err
	}
	return m.BurnDREAM(ctx, addr, amount)
}

func (m *mockRepKeeper) MintDREAM(_ context.Context, addr sdk.AccAddress, amount math.Int) error {
	m.mintCalls = append(m.mintCalls, dreamCall{addr: addr, amount: amount})
	return nil
}

func (m *mockRepKeeper) BurnDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	if m.burnDREAMFn != nil {
		return m.burnDREAMFn(ctx, addr, amount)
	}
	return nil
}

func (m *mockRepKeeper) DeductReputation(ctx context.Context, addr sdk.AccAddress, tag string, amount math.LegacyDec) error {
	m.deductReputationCalls = append(m.deductReputationCalls, repDeductionCall{addr: addr, tag: tag, amount: amount})
	if m.deductReputationFn != nil {
		return m.deductReputationFn(ctx, addr, tag, amount)
	}
	return nil
}

func (m *mockRepKeeper) GetContentConviction(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (math.LegacyDec, error) {
	if m.getContentConvictionFn != nil {
		return m.getContentConvictionFn(ctx, targetType, targetID)
	}
	return math.LegacyZeroDec(), nil
}

func (m *mockRepKeeper) GetContentStakes(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) ([]reptypes.Stake, error) {
	return nil, nil
}

func (m *mockRepKeeper) CreateAuthorBond(ctx context.Context, author sdk.AccAddress, targetType reptypes.StakeTargetType, targetID uint64, amount math.Int) (uint64, error) {
	return 1, nil
}

func (m *mockRepKeeper) SlashAuthorBond(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) error {
	return nil
}

func (m *mockRepKeeper) GetAuthorBond(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (reptypes.Stake, error) {
	if m.getAuthorBondFn != nil {
		return m.getAuthorBondFn(ctx, targetType, targetID)
	}
	return reptypes.Stake{}, reptypes.ErrAuthorBondNotFound
}

func (m *mockRepKeeper) ClawBackContentRep(_ context.Context, targetType reptypes.StakeTargetType, targetID uint64) error {
	m.clawBackContentRepCalls = append(m.clawBackContentRepCalls, clawBackContentRepCall{targetType: targetType, targetID: targetID})
	return nil
}

func (m *mockRepKeeper) RestoreAuthorBond(ctx context.Context, author sdk.AccAddress, targetType reptypes.StakeTargetType, targetID uint64, amount math.Int) error {
	m.restoreAuthorBondCalls = append(m.restoreAuthorBondCalls, restoreAuthorBondCall{
		author: author, targetType: targetType, targetID: targetID, amount: amount,
	})
	return nil
}

func (m *mockRepKeeper) AddReputation(ctx context.Context, addr sdk.AccAddress, tag string, amount math.LegacyDec) error {
	m.addReputationCalls = append(m.addReputationCalls, repDeductionCall{addr: addr, tag: tag, amount: amount})
	return nil
}

type roleActionCall struct {
	addr string
	kind string
}

type roleOutcomeCall struct {
	roleType reptypes.RoleType
	addr     string
	kind     string
	upheld   bool
}

func (m *mockRepKeeper) RecordRoleAction(_ context.Context, _ reptypes.RoleType, addr, kind string) error {
	m.roleActionCalls = append(m.roleActionCalls, roleActionCall{addr: addr, kind: kind})
	return nil
}

func (m *mockRepKeeper) RecordRoleOutcome(_ context.Context, roleType reptypes.RoleType, addr, kind string, upheld bool) error {
	m.roleOutcomeCalls = append(m.roleOutcomeCalls,
		roleOutcomeCall{roleType: roleType, addr: addr, kind: kind, upheld: upheld})
	return nil
}

func (m *mockRepKeeper) RoleOverturnCooldownUntil(_ context.Context, _ reptypes.RoleType, addr string) int64 {
	return m.overturnCooldownUntil[addr]
}

func (m *mockRepKeeper) GetReputationScores(ctx context.Context, addr string) (map[string]string, error) {
	if m.getReputationScoresFn != nil {
		return m.getReputationScoresFn(ctx, addr)
	}
	return map[string]string{}, nil
}

func (m *mockRepKeeper) ValidateInitiativeReference(ctx context.Context, initiativeID uint64) error {
	return nil
}

func (m *mockRepKeeper) RegisterContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error {
	return nil
}

func (m *mockRepKeeper) RemoveContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error {
	return nil
}

func (m *mockRepKeeper) TagExists(_ context.Context, name string) (bool, error) {
	if m.knownTags == nil {
		return true, nil
	}
	return m.knownTags[name], nil
}

func (m *mockRepKeeper) IsReservedTag(_ context.Context, name string) (bool, error) {
	return m.reservedTags[name], nil
}

func (m *mockRepKeeper) IncrementTagUsage(_ context.Context, name string, timestamp int64) error {
	m.incrementTagUsageCalls = append(m.incrementTagUsageCalls, incrementTagUsageCall{Name: name, Timestamp: timestamp})
	return nil
}

func (m *mockRepKeeper) DecrementTagUsage(_ context.Context, name string) error {
	m.decrementTagUsageCalls = append(m.decrementTagUsageCalls, name)
	return nil
}

// --- BondedRole stubs (curator is ROLE_TYPE_COLLECT_CURATOR). ---

func (m *mockRepKeeper) GetBondedRole(_ context.Context, roleType reptypes.RoleType, addr string) (reptypes.BondedRole, error) {
	if br, ok := m.bondedRoles[mockBondedRoleKey(roleType, addr)]; ok {
		return br, nil
	}
	return reptypes.BondedRole{}, reptypes.ErrBondedRoleNotFound
}

// EligibleForRole mirrors x/rep's Keeper.EligibleForRole against the mock's
// bondedRoles map. The UNBONDING staying-bond threshold comes from the
// mock's bondedRoleConfigs (missing config = zero minimum, matching the real
// keeper's lenient fallback).
func (m *mockRepKeeper) EligibleForRole(_ context.Context, roleType reptypes.RoleType, addr string) (reptypes.BondedRole, error) {
	br, ok := m.bondedRoles[mockBondedRoleKey(roleType, addr)]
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
		minBond := math.ZeroInt()
		if cfg, cok := m.bondedRoleConfigs[roleType]; cok {
			if mb, mok := math.NewIntFromString(cfg.MinBond); mok {
				minBond = mb
			}
		}
		if current.Sub(pending).LT(minBond) {
			return br, reptypes.ErrRoleUnbondingBelowMin
		}
		return br, nil
	default:
		return br, reptypes.ErrRoleDemoted
	}
}

func (m *mockRepKeeper) GetAvailableBond(_ context.Context, roleType reptypes.RoleType, addr string) (math.Int, error) {
	br, ok := m.bondedRoles[mockBondedRoleKey(roleType, addr)]
	if !ok {
		return math.ZeroInt(), reptypes.ErrBondedRoleNotFound
	}
	current, _ := math.NewIntFromString(br.CurrentBond)
	if current.IsNil() {
		current = math.ZeroInt()
	}
	committed, _ := math.NewIntFromString(br.TotalCommittedBond)
	if committed.IsNil() {
		committed = math.ZeroInt()
	}
	avail := current.Sub(committed)
	if avail.IsNegative() {
		avail = math.ZeroInt()
	}
	return avail, nil
}

func (m *mockRepKeeper) ReserveBond(_ context.Context, roleType reptypes.RoleType, addr string, amount math.Int) error {
	key := mockBondedRoleKey(roleType, addr)
	br, ok := m.bondedRoles[key]
	if !ok {
		return reptypes.ErrBondedRoleNotFound
	}
	current, _ := math.NewIntFromString(br.CurrentBond)
	committed, _ := math.NewIntFromString(br.TotalCommittedBond)
	if committed.IsNil() {
		committed = math.ZeroInt()
	}
	if current.Sub(committed).LT(amount) {
		return reptypes.ErrInsufficientBond
	}
	br.TotalCommittedBond = committed.Add(amount).String()
	m.bondedRoles[key] = br
	return nil
}

func (m *mockRepKeeper) ReleaseBond(_ context.Context, roleType reptypes.RoleType, addr string, amount math.Int) error {
	key := mockBondedRoleKey(roleType, addr)
	br, ok := m.bondedRoles[key]
	if !ok {
		return reptypes.ErrBondedRoleNotFound
	}
	committed, _ := math.NewIntFromString(br.TotalCommittedBond)
	if committed.IsNil() {
		committed = math.ZeroInt()
	}
	released := committed.Sub(amount)
	if released.IsNegative() {
		released = math.ZeroInt()
	}
	br.TotalCommittedBond = released.String()
	m.bondedRoles[key] = br
	return nil
}

func (m *mockRepKeeper) SlashBond(_ context.Context, roleType reptypes.RoleType, addr string, amount math.Int, _ string) error {
	key := mockBondedRoleKey(roleType, addr)
	br, ok := m.bondedRoles[key]
	if !ok {
		return reptypes.ErrBondedRoleNotFound
	}
	current, _ := math.NewIntFromString(br.CurrentBond)
	committed, _ := math.NewIntFromString(br.TotalCommittedBond)
	if committed.IsNil() {
		committed = math.ZeroInt()
	}
	slash := amount
	if slash.GT(current) {
		slash = current
	}
	br.CurrentBond = current.Sub(slash).String()
	released := committed.Sub(slash)
	if released.IsNegative() {
		released = math.ZeroInt()
	}
	br.TotalCommittedBond = released.String()
	m.bondedRoles[key] = br
	return nil
}

func (m *mockRepKeeper) RecordActivity(_ context.Context, _ reptypes.RoleType, _ string) error {
	return nil
}

func (m *mockRepKeeper) SetBondStatus(_ context.Context, roleType reptypes.RoleType, addr string, status reptypes.BondedRoleStatus, cooldownUntil int64) error {
	key := mockBondedRoleKey(roleType, addr)
	br, ok := m.bondedRoles[key]
	if !ok {
		return reptypes.ErrBondedRoleNotFound
	}
	br.BondStatus = status
	br.DemotionCooldownUntil = cooldownUntil
	m.bondedRoles[key] = br
	return nil
}

func (m *mockRepKeeper) SetBondedRoleConfig(_ context.Context, cfg reptypes.BondedRoleConfig) error {
	if m.bondedRoleConfigs == nil {
		m.bondedRoleConfigs = make(map[reptypes.RoleType]reptypes.BondedRoleConfig)
	}
	m.bondedRoleConfigs[cfg.RoleType] = cfg
	return nil
}

// ---------------------------------------------------------------------------
// Mock CommonsKeeper
// ---------------------------------------------------------------------------

type mockCommonsKeeper struct {
	isCouncilAuthorizedFn  func(ctx context.Context, addr string, council string, committee string) bool
	isCouncilOrCommitteeFn func(ctx context.Context, addr string, council string, committee string) bool
	isGroupPolicyAddressFn func(ctx context.Context, addr string) bool
}

func (m *mockCommonsKeeper) IsGroupPolicyAddress(ctx context.Context, addr string) bool {
	if m.isGroupPolicyAddressFn != nil {
		return m.isGroupPolicyAddressFn(ctx, addr)
	}
	return false
}

func (m *mockCommonsKeeper) IsCouncilOrCommitteePolicy(ctx context.Context, addr string, council string, committee string) bool {
	if m.isCouncilOrCommitteeFn != nil {
		return m.isCouncilOrCommitteeFn(ctx, addr, council, committee)
	}
	return true
}

func (m *mockCommonsKeeper) IsCouncilAuthorized(ctx context.Context, addr string, council string, committee string) bool {
	if m.isCouncilAuthorizedFn != nil {
		return m.isCouncilAuthorizedFn(ctx, addr, council, committee)
	}
	return true
}

// ---------------------------------------------------------------------------
// Mock ForumKeeper (HasPost-only after COLLECT-S2-1; sentinel-bond ops live
// on RepKeeper/BondedRole now).
// ---------------------------------------------------------------------------

type mockForumKeeper struct{}

// mockIdentityKeeper returns the legacy denom literals for unit tests.
type mockIdentityKeeper struct{}

func (mockIdentityKeeper) IsIdentityKeeper()                      {}
func (m *mockIdentityKeeper) BondDenom(_ context.Context) string  { return "uspark" }
func (m *mockIdentityKeeper) DreamDenom(_ context.Context) string { return "udream" }

func (m *mockForumKeeper) HasPost(_ context.Context, _ uint64) bool {
	return true
}

func (m *mockForumKeeper) HasCategory(_ context.Context, _ uint64) bool {
	return true
}

// seedActiveSentinel registers a NORMAL-status FORUM_SENTINEL bonded role on
// the rep mock with `currentBond` available, so HideContent's authorization
// check passes. Use in tests that exercise the sentinel-moderation path.
func seedActiveSentinel(t *testing.T, rk *mockRepKeeper, addr string, currentBond math.Int) {
	t.Helper()
	rk.bondedRoles[mockBondedRoleKey(reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL, addr)] = reptypes.BondedRole{
		Address:            addr,
		RoleType:           reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL,
		CurrentBond:        currentBond.String(),
		TotalCommittedBond: "0",
		BondStatus:         reptypes.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL,
	}
}

// ---------------------------------------------------------------------------
// Enhanced test fixture (used by message handler / query / endblock tests)
// ---------------------------------------------------------------------------

type testFixture struct {
	ctx           context.Context
	sdkCtx        sdk.Context
	keeper        keeper.Keeper
	msgServer     types.MsgServer
	queryServer   types.QueryServer
	bankKeeper    *mockBankKeeper
	repKeeper     *mockRepKeeper
	commonsKeeper *mockCommonsKeeper
	forumKeeper   *mockForumKeeper
	addressCodec  address.Codec
	authority     string
	owner         string
	ownerAddr     sdk.AccAddress
	member        string
	memberAddr    sdk.AccAddress
	nonMember     string
	nonMemberAddr sdk.AccAddress
	sentinel      string
	sentinelAddr  sdk.AccAddress
}

func initTestFixture(t *testing.T) *testFixture {
	t.Helper()

	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	addressCodec := addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)
	storeService := runtime.NewKVStoreService(storeKey)
	sdkCtx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_test")).Ctx

	authority := authtypes.NewModuleAddress(types.GovModuleName)

	bk := &mockBankKeeper{}
	rk := &mockRepKeeper{}
	ck := &mockCommonsKeeper{}
	fk := &mockForumKeeper{}

	k := keeper.NewKeeper(
		storeService,
		encCfg.Codec,
		addressCodec,
		authority,
		bk,
		ck,
		fk,
	)
	k.SetRepKeeper(rk)
	k.SetIdentityKeeper(&mockIdentityKeeper{})

	if err := k.Params.Set(sdkCtx, types.DefaultParams()); err != nil {
		t.Fatalf("failed to set params: %v", err)
	}

	authorityStr, _ := addressCodec.BytesToString(authority)

	ownerAddr := sdk.AccAddress([]byte("owner_______________"))
	ownerStr, _ := addressCodec.BytesToString(ownerAddr)

	memberAddr := sdk.AccAddress([]byte("member______________"))
	memberStr, _ := addressCodec.BytesToString(memberAddr)

	nonMemberAddr := sdk.AccAddress([]byte("nonmember___________"))
	nonMemberStr, _ := addressCodec.BytesToString(nonMemberAddr)

	sentinelAddr := sdk.AccAddress([]byte("sentinel____________"))
	sentinelStr, _ := addressCodec.BytesToString(sentinelAddr)

	// Configure repKeeper: owner and member are members; nonMember is not
	rk.isMemberFn = func(_ context.Context, addr sdk.AccAddress) bool {
		return addr.Equals(ownerAddr) || addr.Equals(memberAddr) || addr.Equals(sentinelAddr)
	}
	// The default sentinel holds a NORMAL FORUM_SENTINEL bonded role with
	// ample available bond. Tests that need to disable this (cooldown,
	// insufficient bond, etc.) overwrite the entry directly.
	if rk.bondedRoles == nil {
		rk.bondedRoles = make(map[string]reptypes.BondedRole)
	}
	seedActiveSentinel(t, rk, sentinelStr, math.NewInt(1_000_000_000)) // 1000 DREAM (covers SentinelCommitAmount + headroom)

	return &testFixture{
		ctx:           sdkCtx,
		sdkCtx:        sdkCtx,
		keeper:        k,
		msgServer:     keeper.NewMsgServerImpl(k),
		queryServer:   keeper.NewQueryServerImpl(k),
		bankKeeper:    bk,
		repKeeper:     rk,
		commonsKeeper: ck,
		forumKeeper:   fk,
		addressCodec:  addressCodec,
		authority:     authorityStr,
		owner:         ownerStr,
		ownerAddr:     ownerAddr,
		member:        memberStr,
		memberAddr:    memberAddr,
		nonMember:     nonMemberStr,
		nonMemberAddr: nonMemberAddr,
		sentinel:      sentinelStr,
		sentinelAddr:  sentinelAddr,
	}
}

// ---------------------------------------------------------------------------
// Helper methods on testFixture
// ---------------------------------------------------------------------------

type createCollectionOpt func(msg *types.MsgCreateCollection)

func withTTL(expiresAt int64) createCollectionOpt {
	return func(msg *types.MsgCreateCollection) {
		msg.ExpiresAt = expiresAt
	}
}

func withType(ct types.CollectionType) createCollectionOpt {
	return func(msg *types.MsgCreateCollection) {
		msg.Type = ct
	}
}

// createCollection creates a public ACTIVE collection owned by the given creator.
func (f *testFixture) createCollection(t *testing.T, creator string, opts ...createCollectionOpt) uint64 {
	t.Helper()
	msg := &types.MsgCreateCollection{
		Creator:    creator,
		Type:       types.CollectionType_COLLECTION_TYPE_MIXED,
		Visibility: types.Visibility_VISIBILITY_PUBLIC,
		Name:       "test-collection",
	}
	for _, opt := range opts {
		opt(msg)
	}
	resp, err := f.msgServer.CreateCollection(f.ctx, msg)
	require.NoError(t, err)
	return resp.Id
}

// createTTLCollection creates a TTL collection with expiry, owned by the given creator.
func (f *testFixture) createTTLCollection(t *testing.T, creator string, expiresAt int64) uint64 {
	t.Helper()
	return f.createCollection(t, creator, withTTL(expiresAt))
}

// createPendingCollection creates a PENDING non-member TTL collection.
func (f *testFixture) createPendingCollection(t *testing.T) uint64 {
	t.Helper()
	sdkCtx := sdk.UnwrapSDKContext(f.ctx)
	blockHeight := sdkCtx.BlockHeight()
	expiresAt := blockHeight + 100000 // well within max_non_member_ttl_blocks

	msg := &types.MsgCreateCollection{
		Creator:    f.nonMember,
		Type:       types.CollectionType_COLLECTION_TYPE_MIXED,
		Visibility: types.Visibility_VISIBILITY_PUBLIC,
		Name:       "pending-collection",
		ExpiresAt:  expiresAt,
	}
	resp, err := f.msgServer.CreateCollection(f.ctx, msg)
	require.NoError(t, err)
	return resp.Id
}

// endorse endorses a non-member's PENDING collection (as f.member), moving
// it to ACTIVE so it can be sponsored.
func (f *testFixture) endorse(t *testing.T, collID uint64) {
	t.Helper()
	_, err := f.msgServer.EndorseCollection(f.ctx, &types.MsgEndorseCollection{Creator: f.member, CollectionId: collID})
	require.NoError(t, err)
}

// createEndorsedCollection creates a non-member TTL collection and endorses
// it, so it is ACTIVE and open to sponsorship.
func (f *testFixture) createEndorsedCollection(t *testing.T) uint64 {
	t.Helper()
	collID := f.createPendingCollection(t)
	f.endorse(t, collID)
	return collID
}

// addItem adds an item to a collection.
func (f *testFixture) addItem(t *testing.T, collectionID uint64, creator string) uint64 {
	t.Helper()
	resp, err := f.msgServer.AddItem(f.ctx, &types.MsgAddItem{
		Creator:      creator,
		CollectionId: collectionID,
		Title:        "test-item",
	})
	require.NoError(t, err)
	return resp.Id
}

// registerCurator seeds a BondedRole(ROLE_TYPE_COLLECT_CURATOR, creator) in
// the mock rep keeper with the given bond amount. Stands in for what would
// be done by MsgBondRole in x/rep.
func (f *testFixture) registerCurator(t *testing.T, creator string, bond int64) {
	t.Helper()
	currentBlock := sdk.UnwrapSDKContext(f.ctx).BlockHeight()
	f.repKeeper.SeedBondedRole(
		reptypes.RoleType_ROLE_TYPE_COLLECT_CURATOR,
		creator,
		reptypes.BondedRole{
			Address:            creator,
			RoleType:           reptypes.RoleType_ROLE_TYPE_COLLECT_CURATOR,
			BondStatus:         reptypes.BondedRoleStatus_BONDED_ROLE_STATUS_NORMAL,
			CurrentBond:        math.NewInt(bond).String(),
			TotalCommittedBond: "0",
			RegisteredAt:       currentBlock,
		},
	)
}

// setCuratorUnbonding queues `pending` of the member's curator bond for
// withdrawal and seeds the curator BondedRoleConfig with the default
// min_curator_bond so EligibleForRole's staying-bond rule has a floor.
func (f *testFixture) setCuratorUnbonding(t *testing.T, creator string, pending int64) {
	t.Helper()
	require.NoError(t, f.repKeeper.SetBondedRoleConfig(f.ctx, reptypes.BondedRoleConfig{
		RoleType: reptypes.RoleType_ROLE_TYPE_COLLECT_CURATOR,
		MinBond:  types.DefaultMinCuratorBond.String(),
	}))
	br, err := f.repKeeper.GetBondedRole(f.ctx, reptypes.RoleType_ROLE_TYPE_COLLECT_CURATOR, creator)
	require.NoError(t, err)
	br.BondStatus = reptypes.BondedRoleStatus_BONDED_ROLE_STATUS_UNBONDING
	br.PendingUnbondAmount = math.NewInt(pending).String()
	f.repKeeper.SeedBondedRole(reptypes.RoleType_ROLE_TYPE_COLLECT_CURATOR, creator, br)
}

// addCollaborator adds a collaborator to a collection.
func (f *testFixture) addCollaborator(t *testing.T, collectionID uint64, creator, collab string, role types.CollaboratorRole) {
	t.Helper()
	_, err := f.msgServer.AddCollaborator(f.ctx, &types.MsgAddCollaborator{
		Creator:      creator,
		CollectionId: collectionID,
		Address:      collab,
		Role:         role,
	})
	require.NoError(t, err)
}

// advanceBlockHeight increments the block height on the fixture context.
func (f *testFixture) advanceBlockHeight(delta int64) {
	f.sdkCtx = f.sdkCtx.WithBlockHeight(f.sdkCtx.BlockHeight() + delta)
	f.ctx = f.sdkCtx
}

// setBlockHeight sets the absolute block height.
func (f *testFixture) setBlockHeight(height int64) {
	f.sdkCtx = f.sdkCtx.WithBlockHeight(height)
	f.ctx = f.sdkCtx
}
