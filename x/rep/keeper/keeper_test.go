package keeper_test

import (
	"context"
	"testing"

	"cosmossdk.io/core/address"
	storetypes "cosmossdk.io/store/types"
	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"sparkdream/x/rep/keeper"
	module "sparkdream/x/rep/module"
	"sparkdream/x/rep/types"
)

type mockCommonsKeeper struct {
	IsCommitteeMemberFn     func(ctx context.Context, address sdk.AccAddress, council string, committee string) (bool, error)
	GetCommitteeGroupInfoFn func(ctx context.Context, council string, committee string) (interface{}, error)
	// ListCommitteeMembersFn overrides the default (no committee has any
	// member), so a budget-backed project proposal opens no review interim
	// unless a test seeds the Operations Committee.
	ListCommitteeMembersFn func(ctx context.Context, council string, committee string) ([]string, error)
	// HasVotedFn overrides the default (nobody has voted on any proposal).
	HasVotedFn            func(ctx context.Context, proposalID uint64, voter string) bool
	IsCouncilAuthorizedFn func(ctx context.Context, addr string, council string, committee string) bool
	// IsGroupPolicyAddressFn overrides the default (no address is a group
	// policy). The default used to be permissive; since IsPersonalAddress
	// gates every invitation, a stub that calls every invitee a policy would
	// refuse all of them.
	IsGroupPolicyAddressFn func(ctx context.Context, addr string) bool
	// IsCouncilOrCommitteePolicyFn, when set, separates "is the committee
	// policy address" from "is authorized" (a single committee member), so
	// tests can tell the two apart.
	IsCouncilOrCommitteePolicyFn func(ctx context.Context, addr string, council string, committee string) bool
	// IsGroupPolicyMemberFn overrides the default (everyone is a member of
	// every group).
	IsGroupPolicyMemberFn func(ctx context.Context, policyAddr string, memberAddr string) (bool, error)
	// CheckSpendPreconditionsFn overrides the default (every treasury spend
	// passes its gates).
	CheckSpendPreconditionsFn func(ctx context.Context, authority string, amount sdk.Coins) error
	// GetCouncilPolicyAddressFn overrides the default (every council
	// resolves to mockCouncilPolicyAddress).
	GetCouncilPolicyAddressFn func(ctx context.Context, council string, committee string) (string, bool)
	// GroupParentPolicyFn overrides the default (no group has a parent).
	GroupParentPolicyFn func(ctx context.Context, policyAddr string) (string, bool)
}

func (m mockCommonsKeeper) IsCommitteeMember(ctx context.Context, address sdk.AccAddress, council string, committee string) (bool, error) {
	if m.IsCommitteeMemberFn != nil {
		return m.IsCommitteeMemberFn(ctx, address, council, committee)
	}
	return false, nil
}

func (m mockCommonsKeeper) GetCommitteeGroupInfo(ctx context.Context, council string, committee string) (interface{}, error) {
	if m.GetCommitteeGroupInfoFn != nil {
		return m.GetCommitteeGroupInfoFn(ctx, council, committee)
	}
	return nil, nil
}

func (m mockCommonsKeeper) ListCommitteeMembers(ctx context.Context, council string, committee string) ([]string, error) {
	if m.ListCommitteeMembersFn != nil {
		return m.ListCommitteeMembersFn(ctx, council, committee)
	}
	return nil, nil
}

// CheckSpendPreconditions passes unless a test installs a gate.
func (m mockCommonsKeeper) CheckSpendPreconditions(ctx context.Context, authority string, amount sdk.Coins) error {
	if m.CheckSpendPreconditionsFn != nil {
		return m.CheckSpendPreconditionsFn(ctx, authority, amount)
	}
	return nil
}

func (m mockCommonsKeeper) GetCouncilPolicyAddress(ctx context.Context, council string, committee string) (string, bool) {
	if m.GetCouncilPolicyAddressFn != nil {
		return m.GetCouncilPolicyAddressFn(ctx, council, committee)
	}
	// Every council resolves to one stand-in policy address by default, so a
	// project approved with SPARK by a fixture approver (authorized as a
	// policy, but not a registered group) has somewhere to return it.
	return mockCouncilPolicyAddress().String(), true
}

// mockCouncilPolicyAddress is the address every council resolves to in the
// default mockCommonsKeeper.
func mockCouncilPolicyAddress() sdk.AccAddress {
	return sdk.AccAddress([]byte("mock_council_policy_"))
}

func (m mockCommonsKeeper) HasVoted(ctx context.Context, proposalID uint64, voter string) bool {
	if m.HasVotedFn != nil {
		return m.HasVotedFn(ctx, proposalID, voter)
	}
	return false
}

func (m mockCommonsKeeper) IsCouncilAuthorized(ctx context.Context, addr string, council string, committee string) bool {
	if m.IsCouncilAuthorizedFn != nil {
		return m.IsCouncilAuthorizedFn(ctx, addr, council, committee)
	}
	return false
}

func (m mockCommonsKeeper) IsGroupPolicyMember(ctx context.Context, policyAddr string, memberAddr string) (bool, error) {
	if m.IsGroupPolicyMemberFn != nil {
		return m.IsGroupPolicyMemberFn(ctx, policyAddr, memberAddr)
	}
	// Permissive default for unit tests; tag-budget tests override via a custom
	// mock or rely on this default.
	return true, nil
}

// GroupParentPolicy is the optional parent lookup x/commons implements.
func (m mockCommonsKeeper) GroupParentPolicy(ctx context.Context, policyAddr string) (string, bool) {
	if m.GroupParentPolicyFn != nil {
		return m.GroupParentPolicyFn(ctx, policyAddr)
	}
	return "", false
}

func (m mockCommonsKeeper) IsGroupPolicyAddress(ctx context.Context, addr string) bool {
	if m.IsGroupPolicyAddressFn != nil {
		return m.IsGroupPolicyAddressFn(ctx, addr)
	}
	return false
}

// IsCouncilOrCommitteePolicy delegates to the authorization policy, so a
// fixture that authorizes an address treats it as the HR committee policy.
func (m mockCommonsKeeper) IsCouncilOrCommitteePolicy(ctx context.Context, addr string, council string, committee string) bool {
	if m.IsCouncilOrCommitteePolicyFn != nil {
		return m.IsCouncilOrCommitteePolicyFn(ctx, addr, council, committee)
	}
	if m.IsCouncilAuthorizedFn != nil {
		return m.IsCouncilAuthorizedFn(ctx, addr, council, committee)
	}
	if m.IsCommitteeMemberFn != nil {
		if bz, err := sdk.AccAddressFromBech32(addr); err == nil {
			ok, _ := m.IsCommitteeMemberFn(ctx, bz, council, committee)
			return ok
		}
	}
	return false
}

// mockIdentityKeeper implements types.IdentityKeeper for unit tests.
// Unit-test fixtures use the legacy denoms; e2e suites exercise the real
// identity keeper.
type mockIdentityKeeper struct{}

func (mockIdentityKeeper) IsIdentityKeeper()                   {}
func (mockIdentityKeeper) BondDenom(_ context.Context) string  { return "uspark" }
func (mockIdentityKeeper) DreamDenom(_ context.Context) string { return "udream" }

type mockSeasonKeeper struct {
	GetCurrentSeasonFn func(ctx context.Context) (types.SeasonState, error)
	MaintenanceMode    bool
}

func (m mockSeasonKeeper) IsInMaintenanceMode(_ context.Context) bool                { return m.MaintenanceMode }
func (m mockSeasonKeeper) OnMemberCreated(context.Context, sdk.AccAddress) error     { return nil }
func (m mockSeasonKeeper) OnMemberEstablished(context.Context, sdk.AccAddress) error { return nil }
func (m mockSeasonKeeper) OnInitiativeCompleted(context.Context, sdk.AccAddress, uint64) error {
	return nil
}
func (m mockSeasonKeeper) OnChallengeResolved(context.Context, sdk.AccAddress, sdk.AccAddress, bool) error {
	return nil
}
func (m mockSeasonKeeper) OnJuryDutyCompleted(context.Context, sdk.AccAddress, uint64) error {
	return nil
}
func (m mockSeasonKeeper) OnMemberZeroed(context.Context, sdk.AccAddress) error { return nil }

func (m mockSeasonKeeper) GetCurrentSeason(ctx context.Context) (types.SeasonState, error) {
	if m.GetCurrentSeasonFn != nil {
		return m.GetCurrentSeasonFn(ctx)
	}
	// Default: return season 1
	return types.SeasonState{Number: 1}, nil
}

func (m mockSeasonKeeper) ResolveDisplayNameAppealInternal(ctx context.Context, member string, appealSucceeded bool) error {
	return nil
}

type fixture struct {
	ctx           sdk.Context
	keeper        keeper.Keeper
	addressCodec  address.Codec
	bankKeeper    *mockBankKeeper
	commonsKeeper *mockCommonsKeeper
	seasonKeeper  *mockSeasonKeeper
	storeKey      *storetypes.KVStoreKey
}

// fixtureOptions allows customization of test fixture
type fixtureOptions struct {
	customParams        *types.Params
	authorizationPolicy func(address sdk.AccAddress, council string, committee string) bool
	seasonNumber        uint64
}

// FixtureOption is a function that configures fixture options
type FixtureOption func(*fixtureOptions)

// WithCustomParams sets custom params for the fixture
func WithCustomParams(params types.Params) FixtureOption {
	return func(opts *fixtureOptions) {
		opts.customParams = &params
	}
}

// WithAuthorizationPolicy sets a custom authorization policy
// The policy function receives (address, council, committee) and returns whether the address is authorized
func WithAuthorizationPolicy(policy func(sdk.AccAddress, string, string) bool) FixtureOption {
	return func(opts *fixtureOptions) {
		opts.authorizationPolicy = policy
	}
}

// WithSeasonNumber sets the current season number for the mock
func WithSeasonNumber(season uint64) FixtureOption {
	return func(opts *fixtureOptions) {
		opts.seasonNumber = season
	}
}

// AlwaysAuthorized is a convenience policy that always authorizes
func AlwaysAuthorized(_ sdk.AccAddress, _ string, _ string) bool {
	return true
}

// NeverAuthorized is a convenience policy that never authorizes
func NeverAuthorized(_ sdk.AccAddress, _ string, _ string) bool {
	return false
}

// AuthorizeAddresses is a convenience policy that authorizes only specific addresses
func AuthorizeAddresses(authorizedAddrs ...sdk.AccAddress) func(sdk.AccAddress, string, string) bool {
	authSet := make(map[string]bool, len(authorizedAddrs))
	for _, addr := range authorizedAddrs {
		authSet[addr.String()] = true
	}
	return func(addr sdk.AccAddress, _ string, _ string) bool {
		return authSet[addr.String()]
	}
}

func initFixture(t *testing.T, opts ...FixtureOption) *fixture {
	t.Helper()

	// Apply options
	options := &fixtureOptions{
		authorizationPolicy: AlwaysAuthorized, // Default: authorize everyone
		seasonNumber:        0,                // Default: season 0 (matches default LastCreditResetSeason)
	}
	for _, opt := range opts {
		opt(options)
	}

	encCfg := moduletestutil.MakeTestEncodingConfig(module.AppModule{})
	addressCodec := addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)

	storeService := runtime.NewKVStoreService(storeKey)
	ctx := testutil.DefaultContextWithDB(t, storeKey, storetypes.NewTransientStoreKey("transient_test")).Ctx
	// Realistic base height: block 0 is genesis, where none of the lifecycle
	// these tests exercise can exist. Height 0 also made "period ended at the
	// current height" indistinguishable from "period never set" — the sentinel
	// CompleteInitiative uses for an unopened challenge window.
	ctx = ctx.WithBlockHeight(1)

	authority := authtypes.NewModuleAddress(types.GovModuleName)

	// Mock CommonsKeeper with configurable authorization
	commonsKeeper := &mockCommonsKeeper{
		IsCommitteeMemberFn: func(ctx context.Context, address sdk.AccAddress, council string, committee string) (bool, error) {
			return options.authorizationPolicy(address, council, committee), nil
		},
		GetCommitteeGroupInfoFn: func(ctx context.Context, council string, committee string) (interface{}, error) {
			return nil, nil
		},
	}

	// Mock SeasonKeeper with configurable season number
	seasonKeeper := &mockSeasonKeeper{
		GetCurrentSeasonFn: func(ctx context.Context) (types.SeasonState, error) {
			return types.SeasonState{Number: options.seasonNumber}, nil
		},
	}

	// Mock BankKeeper (all operations succeed by default)
	bankKeeper := &mockBankKeeper{}

	k := keeper.NewKeeper(
		storeService,
		encCfg.Codec,
		addressCodec,
		authority,
		nil,
		bankKeeper,
		commonsKeeper,
	)
	k.SetSeasonKeeper(seasonKeeper)
	k.SetIdentityKeeper(mockIdentityKeeper{})

	// Initialize genesis with default values (including sequence counters starting at 1)
	genState := types.DefaultGenesis()
	if options.customParams != nil {
		genState.Params = *options.customParams
	}
	if err := k.InitGenesis(ctx, *genState); err != nil {
		t.Fatalf("failed to init genesis: %v", err)
	}

	// Seed common tags used across keeper tests so initiative/project tag
	// validation passes. Tests that need to exercise validation explicitly
	// call SetTag directly.
	for _, name := range []string{
		"backend", "frontend", "design", "testing", "art", "code", "coding", "golang",
		"tag", "tag1", "tag2", "tag3", "tag4", "tag5", "foo", "bar", "baz",
		"alpha", "beta", "gamma", "delta", "evidence", "proof", "dev", "go", "python",
		"infra", "reviewerX",
	} {
		_ = k.SetTag(ctx, types.Tag{Name: name})
	}

	return &fixture{
		ctx:           ctx,
		keeper:        k,
		addressCodec:  addressCodec,
		bankKeeper:    bankKeeper,
		commonsKeeper: commonsKeeper,
		seasonKeeper:  seasonKeeper,
		storeKey:      storeKey,
	}
}
