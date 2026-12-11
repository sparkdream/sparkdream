package app

import (
	"slices"
	"strings"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/header"
	"cosmossdk.io/math"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	"github.com/stretchr/testify/require"

	"sparkdream/app/upgrades"
	artifacttypes "sparkdream/x/artifact/types"
	blogkeeper "sparkdream/x/blog/keeper"
	blogtypes "sparkdream/x/blog/types"
	collecttypes "sparkdream/x/collect/types"
	commonskeeper "sparkdream/x/commons/keeper"
	commonstypes "sparkdream/x/commons/types"
	federationtypes "sparkdream/x/federation/types"
	forumkeeper "sparkdream/x/forum/keeper"
	forumtypes "sparkdream/x/forum/types"
	futarchytypes "sparkdream/x/futarchy/types"
	nametypes "sparkdream/x/name/types"
	repkeeper "sparkdream/x/rep/keeper"
	reptypes "sparkdream/x/rep/types"
	seasontypes "sparkdream/x/season/types"
	servicetypes "sparkdream/x/service/types"
	sessiontypes "sparkdream/x/session/types"
	shieldtypes "sparkdream/x/shield/types"
	storagekeeper "sparkdream/x/storage/keeper"
	storagetypes "sparkdream/x/storage/types"
	vaulttypes "sparkdream/x/vault/types"
)

// A plan whose name has no handler halts every node at its height with
// "UPGRADE NEEDED" and nothing to run, so each listed upgrade must reach the
// upgrade keeper.
func TestEveryUpgradeHasAHandler(t *testing.T) {
	app := testApp(t)
	for _, u := range upgrades.All {
		require.True(t, app.UpgradeKeeper.HasHandler(u.Name), u.Name)
	}
}

// Applying each plan on a chain whose module versions are current runs its
// handler to completion and records it as done at the plan height.
func TestUpgradesApply(t *testing.T) {
	for _, u := range upgrades.All {
		t.Run(u.Name, func(t *testing.T) {
			app := testApp(t)
			// x/upgrade records the done height from the header info
			ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
				WithHeaderInfo(header.Info{Height: 10})
			require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, app.ModuleManager.GetVersionMap()))

			plan := upgradetypes.Plan{Name: u.Name, Height: 10}
			require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

			done, err := app.UpgradeKeeper.GetDoneHeight(ctx, u.Name)
			require.NoError(t, err)
			require.Equal(t, int64(10), done)
		})
	}
}

// The machinery works before any upgrade is listed: a plan whose handler is
// RunMigrations applies on a chain at current module versions and records
// its done height.
func TestRunMigrationsHandlerApplies(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, app.ModuleManager.GetVersionMap()))
	app.UpgradeKeeper.SetUpgradeHandler("phoenix-test", upgrades.RunMigrations(app.ModuleManager, app.Configurator()))

	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "phoenix-test", Height: 10}))
	done, err := app.UpgradeKeeper.GetDoneHeight(ctx, "phoenix-test")
	require.NoError(t, err)
	require.Equal(t, int64(10), done)
}

// storage-pinned-index-rep-sessions on a chain still at x/blog v1 runs the v1 -> v2
// migration: a post pinned before the index existed becomes listed.
func TestBlogPinnedIndexUpgradeBackfills(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	id := app.BlogKeeper.AppendPost(ctx, blogtypes.Post{
		Creator: "sprkdrm1afyuna8gqe55t7jztxcg0aleg0k5txep72pfan", Title: "Pinned", Body: "body",
		Status:   blogtypes.PostStatus_POST_STATUS_ACTIVE,
		PinnedBy: "sprkdrm1afyuna8gqe55t7jztxcg0aleg0k5txep72pfan", PinnedAt: 100,
	})
	_, broken := blogkeeper.PinnedIndexInvariant(app.BlogKeeper)(ctx)
	require.True(t, broken)

	vm := app.ModuleManager.GetVersionMap()
	vm[blogtypes.ModuleName] = 1
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "storage-pinned-index-rep-sessions", Height: 10}))

	msg, broken := blogkeeper.PinnedIndexInvariant(app.BlogKeeper)(ctx)
	require.False(t, broken, msg)
	resp, err := blogkeeper.NewQueryServerImpl(app.BlogKeeper).ListPinnedPosts(ctx, &blogtypes.QueryListPinnedPostsRequest{})
	require.NoError(t, err)
	require.Len(t, resp.Posts, 1)
	require.Equal(t, id, resp.Posts[0].Id)

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(2), after[blogtypes.ModuleName])
}

// The upgrade on a chain still at x/session v1 runs the v1 -> v2 migration:
// the x/rep work and staking messages join the ceiling and the active list,
// and a list the network narrowed keeps its other removals.
func TestUpgradeAdmitsRepWorkSessionMsgs(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	// The lists as a v1 chain holds them, with one entry narrowed away.
	const narrowed = "/sparkdream.blog.v1.MsgReact"
	isRepWork := map[string]bool{}
	for _, m := range sessiontypes.RepWorkMsgTypes {
		isRepWork[m] = true
	}
	params := sessiontypes.DefaultParams()
	var ceiling, active []string
	for _, m := range params.MaxAllowedMsgTypes {
		if !isRepWork[m] {
			ceiling = append(ceiling, m)
			if m != narrowed {
				active = append(active, m)
			}
		}
	}
	params.MaxAllowedMsgTypes, params.AllowedMsgTypes = ceiling, active
	require.NoError(t, params.Validate())
	require.NoError(t, app.SessionKeeper.Params.Set(ctx, params))

	vm := app.ModuleManager.GetVersionMap()
	vm[sessiontypes.ModuleName] = 1
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "storage-pinned-index-rep-sessions", Height: 10}))

	after, err := app.SessionKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, sessiontypes.DefaultAllowedMsgTypes, after.MaxAllowedMsgTypes)
	require.Subset(t, after.AllowedMsgTypes, sessiontypes.RepWorkMsgTypes)
	require.NotContains(t, after.AllowedMsgTypes, narrowed)
	require.Len(t, after.AllowedMsgTypes, len(sessiontypes.DefaultAllowedMsgTypes)-1)
	// v2 -> v3 runs in the same pass and admits the member poll messages.
	require.Subset(t, after.AllowedMsgTypes, sessiontypes.ForumPollMsgTypes)

	versions, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	// v3 -> v4 runs too and admits MsgInscribe.
	require.Subset(t, after.AllowedMsgTypes, sessiontypes.ArtifactInscribeMsgTypes)
	require.Equal(t, uint64(4), versions[sessiontypes.ModuleName])
}

// The upgrade on a chain that predates x/storage brings the module up whole:
// its genesis runs (params and the arweave backend), x/service v2 writes the
// storage-arweave service type, x/session v2 admits the worker messages, and
// x/commons v3 gives the Commons Council and its Operations Committee the
// storage council messages. After it, x/storage's own cross-module check
// (the hold windows fit inside the operator unbonding period) holds.
func TestUpgradeBringsUpStorage(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	// The state of a chain that predates the module (the test app starts
	// empty): no storage state, x/service without the storage-arweave type,
	// a session allowlist without the worker messages, and the two commons
	// bodies holding only what they held before.
	_, err := app.StorageKeeper.Params.Get(ctx)
	require.Error(t, err, "storage must have no state before the upgrade")
	require.NoError(t, app.ServiceKeeper.Params.Set(ctx, servicetypes.DefaultParams()))
	_, found := app.ServiceKeeper.GetServiceTypeConfig(ctx, servicetypes.StorageArweaveServiceType)
	require.False(t, found)

	isStorage := func(m string) bool { return strings.HasPrefix(m, "/sparkdream.storage.v1.") }
	sp := sessiontypes.DefaultParams()
	strip := func(in []string) (out []string) {
		for _, m := range in {
			if !isStorage(m) {
				out = append(out, m)
			}
		}
		return out
	}
	sp.MaxAllowedMsgTypes, sp.AllowedMsgTypes = strip(sp.MaxAllowedMsgTypes), strip(sp.AllowedMsgTypes)
	require.NoError(t, sp.Validate())
	require.NoError(t, app.SessionKeeper.Params.Set(ctx, sp))

	bodies := map[string]string{
		"Commons Council":              "sprkdrm1afyuna8gqe55t7jztxcg0aleg0k5txep72pfan",
		"Commons Operations Committee": "sprkdrm1g5ad4qmzqpfkfzgktx6za005qt2t0v56jy529y",
	}
	const held = "/sparkdream.commons.v1.MsgSpendFromCommons"
	for name, policy := range bodies {
		require.NoError(t, app.CommonsKeeper.Groups.Set(ctx, name, commonstypes.Group{PolicyAddress: policy}))
		require.NoError(t, app.CommonsKeeper.PolicyPermissions.Set(ctx, policy,
			commonstypes.PolicyPermissions{PolicyAddress: policy, AllowedMessages: []string{held}}))
	}

	vm := app.ModuleManager.GetVersionMap()
	delete(vm, storagetypes.ModuleName)
	vm[servicetypes.ModuleName] = 1
	vm[sessiontypes.ModuleName] = 1
	vm[commonstypes.ModuleName] = 2
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "storage-pinned-index-rep-sessions", Height: 10}))

	// x/storage: default params and the launch backend, nobody approved.
	params, err := app.StorageKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, storagetypes.DefaultParams(), params)
	backend, err := app.StorageKeeper.Backends.Get(ctx, storagetypes.ArweaveBackend)
	require.NoError(t, err)
	require.Equal(t, servicetypes.StorageArweaveServiceType, backend.ServiceType)
	exported, err := app.StorageKeeper.ExportGenesis(ctx)
	require.NoError(t, err)
	require.Empty(t, exported.ApprovedOperators)
	require.Empty(t, exported.ApprovedScanners)

	// x/service: the operator type, with an unbonding period the storage
	// windows fit inside.
	period, ok := app.ServiceKeeper.UnbondingPeriodBlocks(ctx, servicetypes.StorageArweaveServiceType)
	require.True(t, ok)
	require.Greater(t, period, params.HoldSpan())

	// x/session: the five worker messages, and only those.
	sp, err = app.SessionKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.Subset(t, sp.MaxAllowedMsgTypes, sessiontypes.StorageWorkerMsgTypes)
	require.Subset(t, sp.AllowedMsgTypes, sessiontypes.StorageWorkerMsgTypes)
	require.ElementsMatch(t, sessiontypes.DefaultAllowedMsgTypes, sp.MaxAllowedMsgTypes)

	// x/commons: the council messages for both bodies. The price message
	// went to the committee with v3 and left it with v5, when prices moved
	// to the storage operators' controller; this binary runs both in one
	// pass (TestUpgradeGrantsServiceControllerMessages covers where it went).
	for name, policy := range bodies {
		perms, err := app.CommonsKeeper.PolicyPermissions.Get(ctx, policy)
		require.NoError(t, err)
		require.Subset(t, perms.AllowedMessages, storagetypes.CouncilMsgTypeURLs(), name)
		require.Contains(t, perms.AllowedMessages, held, name)
	}
	ops, err := app.CommonsKeeper.PolicyPermissions.Get(ctx, bodies["Commons Operations Committee"])
	require.NoError(t, err)
	require.NotContains(t, ops.AllowedMessages, "/sparkdream.storage.v1.MsgUpdateOperationalParams")
	council, err := app.CommonsKeeper.PolicyPermissions.Get(ctx, bodies["Commons Council"])
	require.NoError(t, err)
	require.NotContains(t, council.AllowedMessages, "/sparkdream.storage.v1.MsgUpdateOperationalParams")

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(1), after[storagetypes.ModuleName])
	require.Equal(t, uint64(2), after[servicetypes.ModuleName])
	require.Equal(t, uint64(4), after[sessiontypes.ModuleName]) // v2 -> v3: member poll messages; v3 -> v4: MsgInscribe
	// v2 -> v3 and v3 -> v4 (treasury staking) run in the same pass, and so
	// does every later migration this binary registers: RunMigrations takes
	// each module to its current version.
	require.Equal(t, app.ModuleManager.GetVersionMap()[commonstypes.ModuleName], after[commonstypes.ModuleName])

	// The index and flag invariants hold on the upgraded state. (The escrow
	// invariant reads the bond denom from x/identity, which this empty test
	// app has not initialised; TestInvariants covers it on real genesis files.)
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, inv := range []sdk.Invariant{storagekeeper.IndexInvariant(app.StorageKeeper), storagekeeper.FlagInvariant(app.StorageKeeper)} {
		msg, broken := inv(sdkCtx)
		require.False(t, broken, msg)
	}

	// The entry adds the module's store at the upgrade height.
	for _, u := range upgrades.All {
		if u.Name == "storage-pinned-index-rep-sessions" {
			require.Contains(t, u.StoreUpgrades.Added, storagetypes.StoreKey)
		}
	}
}

// The upgrade on a chain at x/commons v3 runs the v3 -> v4
// migration: every genesis body with a treasury gains the treasury staking
// messages, and a body without one does not.
func TestUpgradeGrantsTreasuryStakingMsgs(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	// The bodies as a v3 chain holds them: no treasury staking messages.
	const held = "/sparkdream.commons.v1.MsgSpendFromCommons"
	policyOf := func(name string) string { return authtypes.NewModuleAddress(name).String() }
	const hr = "Commons Governance Committee"
	for _, name := range append([]string{hr}, commonskeeper.TreasuryStakingGroups...) {
		policy := policyOf(name)
		require.NoError(t, app.CommonsKeeper.Groups.Set(ctx, name, commonstypes.Group{PolicyAddress: policy}))
		require.NoError(t, app.CommonsKeeper.PolicyPermissions.Set(ctx, policy,
			commonstypes.PolicyPermissions{PolicyAddress: policy, AllowedMessages: []string{held}}))
	}

	// One body was granted the raw staking message before it was forbidden.
	const raw = "/cosmos.staking.v1beta1.MsgDelegate"
	rawHolder := policyOf(commonskeeper.TreasuryStakingGroups[0])
	require.NoError(t, app.CommonsKeeper.PolicyPermissions.Set(ctx, rawHolder,
		commonstypes.PolicyPermissions{PolicyAddress: rawHolder, AllowedMessages: []string{held, raw}}))

	vm := app.ModuleManager.GetVersionMap()
	vm[commonstypes.ModuleName] = 3
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "storage-pinned-index-rep-sessions", Height: 10}))

	for _, name := range commonskeeper.TreasuryStakingGroups {
		perms, err := app.CommonsKeeper.PolicyPermissions.Get(ctx, policyOf(name))
		require.NoError(t, err, name)
		require.Contains(t, perms.AllowedMessages, held, name)
		require.Subset(t, perms.AllowedMessages, commonskeeper.TreasuryStakingMsgs, name)
		require.NotContains(t, perms.AllowedMessages, raw, name)
	}
	// The HR committee gets no staking message. RunMigrations goes on to
	// v7, which gives every council and committee the artifact issuer ones.
	perms, err := app.CommonsKeeper.PolicyPermissions.Get(ctx, policyOf(hr))
	require.NoError(t, err)
	require.Equal(t, append([]string{held}, commonskeeper.ArtifactIssuerMsgs...), perms.AllowedMessages)

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	// v4 at least; later migrations of this binary run in the same pass
	require.Equal(t, app.ModuleManager.GetVersionMap()[commonstypes.ModuleName], after[commonstypes.ModuleName])
}

// forum-category-index on a chain still at x/forum v1 runs the v1 -> v2
// migration: a deleted root that a reversed move left in the per-category
// index is removed, and a live root stays.
func TestForumCategoryIndexUpgradePrunes(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	const author = "sprkdrm1afyuna8gqe55t7jztxcg0aleg0k5txep72pfan"
	const cat, live, deleted = uint64(1), uint64(1), uint64(2)
	require.NoError(t, app.ForumKeeper.Post.Set(ctx, live, forumtypes.Post{
		PostId: live, CategoryId: cat, Author: author, Status: forumtypes.PostStatus_POST_STATUS_ACTIVE,
	}))
	require.NoError(t, app.ForumKeeper.Post.Set(ctx, deleted, forumtypes.Post{
		PostId: deleted, CategoryId: cat, Author: author, Status: forumtypes.PostStatus_POST_STATUS_DELETED,
	}))
	for _, id := range []uint64{live, deleted} {
		require.NoError(t, app.ForumKeeper.RootsByCategory.Set(ctx, collections.Join(cat, id)))
	}
	_, broken := forumkeeper.CategoryRootIndexInvariant(app.ForumKeeper)(ctx)
	require.True(t, broken)

	vm := app.ModuleManager.GetVersionMap()
	vm[forumtypes.ModuleName] = 1
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "forum-category-index", Height: 10}))

	msg, broken := forumkeeper.CategoryRootIndexInvariant(app.ForumKeeper)(ctx)
	require.False(t, broken, msg)
	has, err := app.ForumKeeper.RootsByCategory.Has(ctx, collections.Join(cat, live))
	require.NoError(t, err)
	require.True(t, has)
	has, err = app.ForumKeeper.RootsByCategory.Has(ctx, collections.Join(cat, deleted))
	require.NoError(t, err)
	require.False(t, has)

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	// RunMigrations goes on to v3: the post conviction stakes are retired.
	require.Equal(t, uint64(3), after[forumtypes.ModuleName])
}

// forum-category-index on a chain at x/commons v4 runs the v4 -> v5
// migration: the Technical and Ecosystem Operations Committees and their
// councils gain the x/service controller messages and the x/rep sponsorship
// messages, and keep what they held.
func TestUpgradeGrantsServiceControllerMessages(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	const held = "/sparkdream.commons.v1.MsgSpendFromCommons"
	policyOf := func(name string) string { return authtypes.NewModuleAddress(name).String() }
	for _, grant := range commonskeeper.ControllerGrants {
		policy := policyOf(grant.Group)
		require.NoError(t, app.CommonsKeeper.Groups.Set(ctx, grant.Group, commonstypes.Group{PolicyAddress: policy}))
		require.NoError(t, app.CommonsKeeper.PolicyPermissions.Set(ctx, policy,
			commonstypes.PolicyPermissions{PolicyAddress: policy, AllowedMessages: []string{held}}))
	}

	vm := app.ModuleManager.GetVersionMap()
	vm[commonstypes.ModuleName] = 4
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "forum-category-index", Height: 10}))

	for _, grant := range commonskeeper.ControllerGrants {
		perms, err := app.CommonsKeeper.PolicyPermissions.Get(ctx, policyOf(grant.Group))
		require.NoError(t, err)
		// Every controller body has a treasury, so the same migration also
		// gives it the x/rep sponsorship messages, after its grant.
		require.Contains(t, commonskeeper.TreasuryStakingGroups, grant.Group)
		want := append(append([]string{held}, grant.Msgs...), commonskeeper.SponsorshipMsgs...)
		// ...and a council the project approval message.
		if slices.Contains(commonskeeper.ProjectApprovalCouncils, grant.Group) {
			want = append(want, commonskeeper.ProjectApprovalMsg)
		}
		// RunMigrations goes on to v6, which gives a council and an
		// Operations Committee the project management messages.
		if slices.Contains(commonskeeper.ProjectManagementBodies, grant.Group) {
			want = append(want, commonskeeper.ProjectManagementMsgs...)
		}
		// ...and to v7, which gives every council and committee the
		// artifact issuer messages.
		if slices.Contains(commonskeeper.ArtifactIssuerBodies, grant.Group) {
			want = append(want, commonskeeper.ArtifactIssuerMsgs...)
		}
		require.Equal(t, want, perms.AllowedMessages, grant.Group)
	}

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	// The handler runs every migration up to the binary's version, the
	// later v5 -> v6 and v6 -> v7 ones included.
	require.Equal(t, uint64(7), after[commonstypes.ModuleName])
}

// forum-category-index on a chain whose role-owning modules are still at v1
// sets every role's idle-bond limits (bond cap and idle window), which are
// new params that decode as unset on a running network, and writes them
// through to the role configs in x/rep.
func TestUpgradeSetsRoleBondLimits(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	// Stored params as a network that predates the fields holds them. The
	// idle windows get a value no default uses, so a migration that left
	// them alone would show.
	const stale = uint64(77)
	forumParams := forumtypes.DefaultParams()
	forumParams.MaxSentinelBond, forumParams.SentinelInactivityUnbondEpochs = "", stale
	require.NoError(t, app.ForumKeeper.Params.Set(ctx, forumParams))
	collectParams := collecttypes.DefaultParams()
	collectParams.MaxCuratorBond, collectParams.CuratorInactivityUnbondEpochs = "", stale
	require.NoError(t, app.CollectKeeper.Params.Set(ctx, collectParams))
	federationParams := federationtypes.DefaultParams()
	federationParams.MaxVerifierBond, federationParams.VerifierInactivityUnbondEpochs = "", stale
	require.NoError(t, app.FederationKeeper.Params.Set(ctx, federationParams))
	repParams := reptypes.DefaultParams()
	repParams.MaxReviewerBond, repParams.ReviewerInactivityUnbondEpochs = "", stale
	require.NoError(t, app.RepKeeper.Params.Set(ctx, repParams))

	vm := app.ModuleManager.GetVersionMap()
	modules := []string{forumtypes.ModuleName, collecttypes.ModuleName, federationtypes.ModuleName, reptypes.ModuleName}
	for _, name := range modules {
		vm[name] = 1
	}
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "forum-category-index", Height: 10}))

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	for _, name := range modules {
		want := uint64(2)
		switch name {
		case reptypes.ModuleName:
			want = 4 // RunMigrations goes on to v3 (the epoch_blocks copy) and v4 (invitee accounts)
		case forumtypes.ModuleName:
			want = 3 // and to forum v3: the post conviction stakes are retired
		}
		require.Equal(t, want, after[name], name)
	}

	gotForum, err := app.ForumKeeper.Params.Get(ctx)
	require.NoError(t, err)
	gotCollect, err := app.CollectKeeper.Params.Get(ctx)
	require.NoError(t, err)
	gotFederation, err := app.FederationKeeper.Params.Get(ctx)
	require.NoError(t, err)
	gotRep, err := app.RepKeeper.Params.Get(ctx)
	require.NoError(t, err)

	want := []struct {
		role      reptypes.RoleType
		maxBond   string
		idle      uint64
		gotMax    string
		gotEpochs uint64
	}{
		{reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL, forumtypes.DefaultParams().MaxSentinelBond,
			forumtypes.DefaultParams().SentinelInactivityUnbondEpochs, gotForum.MaxSentinelBond, gotForum.SentinelInactivityUnbondEpochs},
		{reptypes.RoleType_ROLE_TYPE_COLLECT_CURATOR, collecttypes.DefaultParams().MaxCuratorBond,
			collecttypes.DefaultParams().CuratorInactivityUnbondEpochs, gotCollect.MaxCuratorBond, gotCollect.CuratorInactivityUnbondEpochs},
		{reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, federationtypes.DefaultParams().MaxVerifierBond,
			federationtypes.DefaultParams().VerifierInactivityUnbondEpochs, gotFederation.MaxVerifierBond, gotFederation.VerifierInactivityUnbondEpochs},
		{reptypes.RoleType_ROLE_TYPE_INITIATIVE_REVIEWER, reptypes.DefaultParams().MaxReviewerBond,
			reptypes.DefaultParams().ReviewerInactivityUnbondEpochs, gotRep.MaxReviewerBond, gotRep.ReviewerInactivityUnbondEpochs},
	}
	for _, w := range want {
		require.NotEmpty(t, w.maxBond, w.role)
		require.Equal(t, w.maxBond, w.gotMax, w.role)
		require.Equal(t, w.idle, w.gotEpochs, w.role)

		cfg, err := app.RepKeeper.GetBondedRoleConfig(ctx, w.role)
		require.NoError(t, err, w.role)
		require.Equal(t, w.maxBond, cfg.MaxBond, w.role)
		require.Equal(t, w.idle, cfg.InactivityUnbondEpochs, w.role)
	}
}

// forum-category-index on a chain whose x/rep is still at v1 sets the SPARK
// pay values, which are new and decode as unset on a running network (unset,
// no initiative could carry treasury SPARK and nobody could sponsor one), and
// clears an approved_spark recorded before SPARK was escrowed for it.
func TestUpgradeSetsSparkPay(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	params := reptypes.DefaultParams()
	params.ApprenticeTier.MaxSpark = math.Int{}
	params.StandardTier.MaxSpark = math.Int{}
	params.ExpertTier.MaxSpark = math.Int{}
	params.EpicTier.MaxSpark = math.Int{}
	params.MinInitiativeSponsorship = math.Int{}
	require.NoError(t, app.RepKeeper.Params.Set(ctx, params))

	const projectID = uint64(900)
	recorded, requested := math.NewInt(700), math.NewInt(800)
	zero := math.ZeroInt()
	require.NoError(t, app.RepKeeper.Project.Set(ctx, projectID, reptypes.Project{
		Id: projectID, Name: "aurora", Council: "technical",
		Status:        reptypes.ProjectStatus_PROJECT_STATUS_ACTIVE,
		ApprovedSpark: &recorded, RequestedSpark: &requested, SpentSpark: &zero,
	}))

	vm := app.ModuleManager.GetVersionMap()
	vm[reptypes.ModuleName] = 1
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "forum-category-index", Height: 10}))

	got, err := app.RepKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, got.Validate())
	want := reptypes.DefaultParams()
	require.True(t, want.EpicTier.MaxSpark.IsPositive())
	require.True(t, got.ApprenticeTier.MaxSpark.Equal(want.ApprenticeTier.MaxSpark))
	require.True(t, got.StandardTier.MaxSpark.Equal(want.StandardTier.MaxSpark))
	require.True(t, got.ExpertTier.MaxSpark.Equal(want.ExpertTier.MaxSpark))
	require.True(t, got.EpicTier.MaxSpark.Equal(want.EpicTier.MaxSpark))
	require.True(t, got.MinInitiativeSponsorship.Equal(want.MinInitiativeSponsorship))

	project, err := app.RepKeeper.Project.Get(ctx, projectID)
	require.NoError(t, err)
	require.True(t, project.ApprovedSpark.IsZero(), "no SPARK was ever escrowed for the recorded figure")
	require.True(t, project.RequestedSpark.Equal(requested), "what the proposal asked for is kept")
}

// forum-category-index on a chain whose x/rep and x/season are still at v1
// sets the per-member limit params, which are new and decode as unset on a
// running network: unset, they would read as no role pay cap, no per-member
// share of the initiative cap, full external weight at every trust level and
// no per-member share of the retro funding budget.
func TestUpgradeSetsPerMemberLimits(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	repParams := reptypes.DefaultParams()
	repParams.MaxRoleRewardPerHolderPerEpoch = math.Int{}
	repParams.MaxMemberInitiativeRewardShare = math.LegacyDec{}
	repParams.NewMemberExternalConvictionWeight = math.LegacyDec{}
	repParams.ProvisionalMemberExternalConvictionWeight = math.LegacyDec{}
	require.NoError(t, app.RepKeeper.Params.Set(ctx, repParams))
	seasonParams := seasontypes.DefaultParams()
	seasonParams.RetroRewardMaxRecipientShare = math.LegacyDec{}
	require.NoError(t, app.SeasonKeeper.Params.Set(ctx, seasonParams))
	federationParams := federationtypes.DefaultParams()
	federationParams.MaxOperatorRewardPerEpoch = math.Int{}
	require.NoError(t, app.FederationKeeper.Params.Set(ctx, federationParams))

	vm := app.ModuleManager.GetVersionMap()
	vm[reptypes.ModuleName] = 1
	vm[seasontypes.ModuleName] = 1
	vm[federationtypes.ModuleName] = 1
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "forum-category-index", Height: 10}))

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(4), after[reptypes.ModuleName]) // v2 -> v3: the epoch_blocks copy; v3 -> v4: invitee accounts
	// RunMigrations takes a module to the binary's version: x/season is at
	// v3 since nominations became one member, one voice.
	require.Equal(t, uint64(3), after[seasontypes.ModuleName])
	require.Equal(t, uint64(2), after[federationtypes.ModuleName])

	gotRep, err := app.RepKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, gotRep.Validate())
	wantRep := reptypes.DefaultParams()
	require.True(t, gotRep.MaxRoleRewardPerHolderPerEpoch.Equal(wantRep.MaxRoleRewardPerHolderPerEpoch))
	require.True(t, gotRep.MaxMemberInitiativeRewardShare.Equal(wantRep.MaxMemberInitiativeRewardShare))
	require.True(t, gotRep.NewMemberExternalConvictionWeight.Equal(wantRep.NewMemberExternalConvictionWeight))
	require.True(t, gotRep.ProvisionalMemberExternalConvictionWeight.Equal(wantRep.ProvisionalMemberExternalConvictionWeight))

	gotSeason, err := app.SeasonKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, gotSeason.Validate())
	require.True(t, gotSeason.RetroRewardMaxRecipientShare.Equal(seasontypes.DefaultRetroRewardMaxRecipientShare))

	gotFed, err := app.FederationKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, gotFed.Validate())
	require.True(t, gotFed.MaxOperatorRewardPerEpoch.Equal(federationtypes.DefaultParams().MaxOperatorRewardPerEpoch))
}

// forum-category-index populates all Priority 1–3 pre-upgrade hardening params
// across x/rep, x/season, x/forum, x/federation, x/futarchy (v1->v2), and
// activates anonymous whistleblower challenges in x/shield (v1->v2).
func TestUpgradeSetsPreUpgradeHardening(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	// Seed pre-upgrade v1 params with the new fields unset.
	repParams := reptypes.DefaultParams()
	repParams.SparkConvictionWeight = math.LegacyDec{}
	repParams.MaxSessionSparkReward = math.Int{}
	repParams.MaxSessionStakeAmount = math.Int{}
	repParams.EstablishedMinReviewedInitiatives = 0
	repParams.PostCompletionAuditBps = 0
	repParams.MaxTreasurySponsorshipSlots = 0
	require.NoError(t, app.RepKeeper.Params.Set(ctx, repParams))

	seasonParams := seasontypes.DefaultParams()
	seasonParams.RetroRewardMinStakersForFullFloor = 0
	require.NoError(t, app.SeasonKeeper.Params.Set(ctx, seasonParams))

	forumParams := forumtypes.DefaultParams()
	forumParams.CurationReciprocalCooldownEpochs = 0
	forumParams.MaxRewardedCurationsPerEpoch = 0
	forumParams.MaxRewardedCurationsPerSeason = 0
	require.NoError(t, app.ForumKeeper.Params.Set(ctx, forumParams))

	fedParams := federationtypes.DefaultParams()
	fedParams.MaxVerificationsPerSourcePerEpoch = 0
	require.NoError(t, app.FederationKeeper.Params.Set(ctx, fedParams))

	futParams := futarchytypes.DefaultParams()
	futParams.MinResolutionVolume = math.Int{}
	futParams.TwapWarmupBps = 0
	require.NoError(t, app.FutarchyKeeper.Params.Set(ctx, futParams))

	// Pre-upgrade x/shield had MsgCreateChallenge inactive with GLOBAL scope.
	const challengeURL = "/sparkdream.rep.v1.MsgCreateChallenge"
	require.NoError(t, app.ShieldKeeper.ShieldedOps.Set(ctx, challengeURL, shieldtypes.ShieldedOpRegistration{
		MessageTypeUrl:     challengeURL,
		ProofDomain:        shieldtypes.ProofDomain_PROOF_DOMAIN_TRUST_TREE,
		MinTrustLevel:      0,
		NullifierDomain:    41,
		NullifierScopeType: shieldtypes.NullifierScopeType_NULLIFIER_SCOPE_GLOBAL,
		Active:             false,
		BatchMode:          shieldtypes.ShieldBatchMode_SHIELD_BATCH_MODE_ENCRYPTED_ONLY,
	}))

	vm := app.ModuleManager.GetVersionMap()
	for _, mod := range []string{
		reptypes.ModuleName,
		seasontypes.ModuleName,
		forumtypes.ModuleName,
		federationtypes.ModuleName,
		futarchytypes.ModuleName,
		shieldtypes.ModuleName,
	} {
		vm[mod] = 1
	}
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "forum-category-index", Height: 10}))

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	for _, mod := range []string{
		reptypes.ModuleName,
		seasontypes.ModuleName,
		forumtypes.ModuleName,
		federationtypes.ModuleName,
		futarchytypes.ModuleName,
		shieldtypes.ModuleName,
	} {
		want := uint64(2)
		switch mod {
		case seasontypes.ModuleName:
			want = 3 // v2 -> v3: nominations as one member, one voice
		case reptypes.ModuleName:
			want = 4 // v2 -> v3: the epoch_blocks copy beside the params; v3 -> v4: invitee accounts
		case forumtypes.ModuleName:
			want = 3 // v2 -> v3: the post conviction stakes are retired
		case shieldtypes.ModuleName:
			want = 3 // v2 -> v3: the secret member poll vote is registered
		}
		require.Equal(t, want, after[mod], mod)
	}

	gotRep, err := app.RepKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, gotRep.Validate())
	wantRep := reptypes.DefaultParams()
	require.True(t, gotRep.SparkConvictionWeight.Equal(wantRep.SparkConvictionWeight))
	require.True(t, gotRep.MaxSessionSparkReward.Equal(wantRep.MaxSessionSparkReward))
	require.True(t, gotRep.MaxSessionStakeAmount.Equal(wantRep.MaxSessionStakeAmount))
	require.Equal(t, wantRep.EstablishedMinReviewedInitiatives, gotRep.EstablishedMinReviewedInitiatives)
	require.Equal(t, wantRep.PostCompletionAuditBps, gotRep.PostCompletionAuditBps)
	require.Equal(t, wantRep.MaxTreasurySponsorshipSlots, gotRep.MaxTreasurySponsorshipSlots)

	gotSeason, err := app.SeasonKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, seasontypes.DefaultRetroRewardMinStakersForFullFloor, gotSeason.RetroRewardMinStakersForFullFloor)

	gotForum, err := app.ForumKeeper.Params.Get(ctx)
	require.NoError(t, err)
	wantForum := forumtypes.DefaultParams()
	require.Equal(t, wantForum.CurationReciprocalCooldownEpochs, gotForum.CurationReciprocalCooldownEpochs)
	require.Equal(t, wantForum.MaxRewardedCurationsPerEpoch, gotForum.MaxRewardedCurationsPerEpoch)
	require.Equal(t, wantForum.MaxRewardedCurationsPerSeason, gotForum.MaxRewardedCurationsPerSeason)

	gotFed, err := app.FederationKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, federationtypes.DefaultParams().MaxVerificationsPerSourcePerEpoch, gotFed.MaxVerificationsPerSourcePerEpoch)

	gotFut, err := app.FutarchyKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, gotFut.Validate())
	require.True(t, gotFut.MinResolutionVolume.Equal(futarchytypes.DefaultMinResolutionVolume))
	require.Equal(t, futarchytypes.DefaultTwapWarmupBps, gotFut.TwapWarmupBps)

	reg, err := app.ShieldKeeper.ShieldedOps.Get(ctx, challengeURL)
	require.NoError(t, err)
	require.True(t, reg.Active)
	require.Equal(t, uint32(2), reg.MinTrustLevel)
	require.Equal(t, shieldtypes.NullifierScopeType_NULLIFIER_SCOPE_EPOCH, reg.NullifierScopeType)
	require.Equal(t, shieldtypes.ShieldBatchMode_SHIELD_BATCH_MODE_EITHER, reg.BatchMode)
}

// scanner-session-profile on a chain whose x/season is still at v2 turns
// DREAM-staked nominations into nominations with supporters: every stake is
// unlocked back to its staker, the nominator of a current-season nomination
// becomes its first supporter, and the new params are set.
func TestUpgradeMovesNominationsToSupport(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	require.NoError(t, app.RepKeeper.Params.Set(ctx, reptypes.DefaultParams()))

	member := func(name string) sdk.AccAddress {
		addr := sdk.AccAddress(name)
		bal, staked, lifetime := math.NewInt(100_000_000), math.ZeroInt(), math.ZeroInt()
		require.NoError(t, app.RepKeeper.Member.Set(ctx, addr.String(), reptypes.Member{
			Address:        addr.String(),
			Status:         reptypes.MemberStatus_MEMBER_STATUS_ACTIVE,
			DreamBalance:   &bal,
			StakedDream:    &staked,
			LifetimeEarned: &lifetime,
			TrustLevel:     reptypes.TrustLevel_TRUST_LEVEL_ESTABLISHED,
		}))
		return addr
	}
	nominator := member("upgrade_nominator___")
	author := member("upgrade_author______")
	staker := member("upgrade_staker______")

	// The season is in its nomination window, with one nomination the old
	// way: opened by the nominator, 40 DREAM staked on it by a third member.
	season := seasontypes.Season{
		Number:   3,
		Name:     "Season 3",
		EndBlock: 100_000,
		Status:   seasontypes.SeasonStatus_SEASON_STATUS_NOMINATION,
	}
	require.NoError(t, app.SeasonKeeper.Season.Set(ctx, season))
	require.NoError(t, app.SeasonKeeper.SetNomination(ctx, seasontypes.Nomination{
		Id:           1,
		Nominator:    nominator.String(),
		ContentRef:   "blog/post/1",
		Season:       season.Number,
		RewardAmount: math.LegacyZeroDec(),
		Author:       author.String(),
	}))
	require.NoError(t, app.SeasonKeeper.NominationSeq.Set(ctx, 1))
	stake := math.NewInt(40_000_000)
	require.NoError(t, app.RepKeeper.LockDREAM(ctx, staker, stake))
	require.NoError(t, app.SeasonKeeper.NominationStake.Set(ctx, "1/"+staker.String(), seasontypes.NominationStake{
		NominationId: 1,
		Staker:       staker.String(),
		Amount:       math.LegacyNewDecFromInt(stake),
	}))
	locked, err := app.RepKeeper.GetMember(ctx, staker)
	require.NoError(t, err)
	require.True(t, locked.StakedDream.Equal(stake))

	// Params as a network at v2 holds them: the new ones decode as zero.
	seasonParams := seasontypes.DefaultParams()
	seasonParams.NominationMinTrustLevel = seasontypes.LegacyNominationMinTrustLevel
	seasonParams.RetroRewardMinSupporters = 0
	seasonParams.XpNomination = 0
	require.NoError(t, app.SeasonKeeper.Params.Set(ctx, seasonParams))

	vm := app.ModuleManager.GetVersionMap()
	vm[seasontypes.ModuleName] = 2
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "scanner-session-profile", Height: 10}))

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(3), after[seasontypes.ModuleName])

	// The stake is back with its staker and its record is gone.
	unlocked, err := app.RepKeeper.GetMember(ctx, staker)
	require.NoError(t, err)
	require.True(t, unlocked.StakedDream.IsZero(), "staked DREAM after the upgrade: %s", unlocked.StakedDream)
	has, err := app.SeasonKeeper.NominationStake.Has(ctx, "1/"+staker.String())
	require.NoError(t, err)
	require.False(t, has)

	// The nominator is the nomination's first supporter.
	nom, err := app.SeasonKeeper.Nomination.Get(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, uint64(1), nom.SupporterCount)
	require.Equal(t, uint64(1), nom.TotalSupporters)
	id, err := app.SeasonKeeper.NominationIDByRef.Get(ctx, collections.Join(season.Number, "blog/post/1"))
	require.NoError(t, err)
	require.Equal(t, uint64(1), id)

	gotSeason, err := app.SeasonKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, gotSeason.Validate())
	require.Equal(t, seasontypes.DefaultRetroRewardMinSupporters, gotSeason.RetroRewardMinSupporters)
	require.Equal(t, seasontypes.DefaultXpNomination, gotSeason.XpNomination)
	require.Equal(t, seasontypes.DefaultNominationMinTrustLevel, gotSeason.NominationMinTrustLevel)
}

// scanner-session-profile on a chain whose x/rep is still at v2 writes the
// copy of epoch_blocks that GetCurrentEpoch reads (x/rep v3). Before it the
// epoch comes from the params, so the answer does not change, only the gas.
func TestUpgradeWritesRepEpochBlocksCopy(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 1000}).
		WithHeaderInfo(header.Info{Height: 1000})

	params := reptypes.DefaultParams()
	params.EpochBlocks = 40
	require.NoError(t, app.RepKeeper.Params.Set(ctx, params))
	// A store written by a v2 binary has no copy.
	ctx.KVStore(app.GetKey(reptypes.StoreKey)).Delete(reptypes.EpochBlocksKey)
	invariant := repkeeper.EpochBlocksCopyInvariant(app.RepKeeper)
	_, broken := invariant(ctx)
	require.True(t, broken, "no copy before the upgrade")
	epoch, err := app.RepKeeper.GetCurrentEpoch(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(25), epoch, "read from the params until the copy exists")

	vm := app.ModuleManager.GetVersionMap()
	vm[reptypes.ModuleName] = 2
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "scanner-session-profile", Height: 1000}))

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(4), after[reptypes.ModuleName])
	_, broken = invariant(ctx)
	require.False(t, broken, "the upgrade writes the copy")
	epoch, err = app.RepKeeper.GetCurrentEpoch(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(25), epoch)
}

// scanner-session-profile on a chain at x/forum v2 and x/rep v2 makes
// backing content one stake: forum's own post conviction stakes are returned
// to their stakers and removed (x/forum v3), the reputation they had
// credited is carried into x/rep's per-content record, and x/rep v3 sets the
// content reputation params and reserves the tag untagged content is
// credited under.
func TestUpgradeUnifiesContentBacking(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 1000}).
		WithHeaderInfo(header.Info{Height: 1000})

	// Params as a v2 binary stored them: the content reputation values unset.
	params := reptypes.DefaultParams()
	params.ContentRepPerDreamPerEpoch = math.LegacyDec{}
	params.MaxContentRepPerAuthorPerEpoch = math.LegacyDec{}
	params.ContentRepMinAuthorBond = math.Int{}
	require.NoError(t, app.RepKeeper.Params.Set(ctx, params))
	require.NoError(t, app.RepKeeper.RemoveReservedTag(ctx, reptypes.ReservedTagUntagged))
	require.NoError(t, app.ForumKeeper.Params.Set(ctx, forumtypes.DefaultParams()))

	member := func(name string) sdk.AccAddress {
		addr := sdk.AccAddress(name)
		bal, staked, lifetime := math.NewInt(100_000_000), math.ZeroInt(), math.ZeroInt()
		require.NoError(t, app.RepKeeper.Member.Set(ctx, addr.String(), reptypes.Member{
			Address:        addr.String(),
			Status:         reptypes.MemberStatus_MEMBER_STATUS_ACTIVE,
			DreamBalance:   &bal,
			StakedDream:    &staked,
			LifetimeEarned: &lifetime,
			LifetimeBurned: &lifetime,
			TrustLevel:     reptypes.TrustLevel_TRUST_LEVEL_ESTABLISHED,
		}))
		return addr
	}
	author := member("upgrade_post_author_")
	staker := member("upgrade_post_backer_")
	// Content reputation is kept per season.
	require.NoError(t, app.SeasonKeeper.Season.Set(ctx, seasontypes.Season{
		Number: 3, Name: "Season 3", EndBlock: 100_000, Status: seasontypes.SeasonStatus_SEASON_STATUS_ACTIVE,
	}))

	const postID = uint64(1)
	require.NoError(t, app.ForumKeeper.Post.Set(ctx, postID, forumtypes.Post{
		PostId: postID, CategoryId: 1, Author: author.String(), Status: forumtypes.PostStatus_POST_STATUS_ACTIVE,
		Tags: []string{"golang"},
	}))

	// One stake the old way: 40 DREAM locked on the post, 3 reputation
	// credited to its author so far, the lock still running.
	amount := math.NewInt(40_000_000)
	require.NoError(t, app.RepKeeper.LockDREAM(ctx, staker, amount))
	require.NoError(t, app.RepKeeper.AddForumRep(ctx, author, "golang", math.LegacyNewDec(3)))
	stake := forumtypes.PostConvictionStake{
		Id: 1, Staker: staker.String(), PostId: postID, Amount: amount,
		StakedAt: 1, UnlocksAt: 1 << 40,
		AccruedRepPerTag: map[string]string{"golang": "3.000000000000000000"},
	}
	forumStore := ctx.KVStore(app.GetKey(forumtypes.StoreKey))
	stakeKey := append(forumtypes.LegacyPostConvictionStakeKey.Bytes(), sdk.Uint64ToBigEndian(stake.Id)...)
	forumStore.Set(stakeKey, app.AppCodec().MustMarshal(&stake))
	indexKey := append(forumtypes.LegacyPostConvictionStakesByPostKey.Bytes(),
		append(sdk.Uint64ToBigEndian(postID), sdk.Uint64ToBigEndian(stake.Id)...)...)
	forumStore.Set(indexKey, []byte{})

	vm := app.ModuleManager.GetVersionMap()
	vm[forumtypes.ModuleName] = 2
	vm[reptypes.ModuleName] = 2
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "scanner-session-profile", Height: 1000}))

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(3), after[forumtypes.ModuleName])
	require.Equal(t, uint64(4), after[reptypes.ModuleName])

	// The stake is back with its staker and gone from the forum store.
	unlocked, err := app.RepKeeper.Member.Get(ctx, staker.String())
	require.NoError(t, err)
	require.True(t, unlocked.StakedDream.IsZero(), "staked DREAM after the upgrade: %s", unlocked.StakedDream)
	require.False(t, forumStore.Has(stakeKey))
	require.False(t, forumStore.Has(indexKey))

	// What it credited sits in the post's record, so a hide that stands
	// later still takes it back.
	record, found, err := app.RepKeeper.GetContentRepRecord(ctx, reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT, postID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, author.String(), record.Author)
	require.True(t, math.LegacyNewDec(3).Equal(record.Total()), "carried over: %s", record.Total())
	require.True(t, math.LegacyNewDec(3).Equal(app.RepKeeper.GetForumRep(ctx, author, "golang")), "nothing is credited twice")
	require.NoError(t, app.RepKeeper.ClawBackContentRep(ctx, reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT, postID))
	require.True(t, app.RepKeeper.GetForumRep(ctx, author, "golang").IsZero())

	// x/rep v3: the params are set and the bucket tag reserved.
	got, err := app.RepKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, got.Validate())
	require.True(t, got.ContentRepEnabled())
	require.True(t, reptypes.DefaultContentRepPerDreamPerEpoch.Equal(got.ContentRepPerDreamPerEpoch))
	require.True(t, reptypes.DefaultMaxContentRepPerAuthorPerEpoch.Equal(got.MaxContentRepPerAuthorPerEpoch))
	require.True(t, reptypes.DefaultContentRepMinAuthorBond.Equal(got.ContentRepMinAuthorBond))
	reserved, err := app.RepKeeper.IsReservedTag(ctx, reptypes.ReservedTagUntagged)
	require.NoError(t, err)
	require.True(t, reserved)

	// The forum params no longer carry the removed values and still validate.
	forumParams, err := app.ForumKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, forumParams.Validate())
}

// The upgrade brings member polls to a running chain: x/forum v3 sets
// poll_min_trust_level (unset it would read as NEW, letting any member open
// one), x/shield v3 registers the secret vote, and x/session v3 admits the
// three poll messages to the ceiling and the active list.
func TestUpgradeBringsMemberPolls(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 1000}).
		WithHeaderInfo(header.Info{Height: 1000})

	// State as the previous binary held it.
	forumParams := forumtypes.DefaultParams()
	forumParams.PollMinTrustLevel = 0
	require.NoError(t, app.ForumKeeper.Params.Set(ctx, forumParams))

	const voteURL = "/sparkdream.forum.v1.MsgVotePoll"
	require.NoError(t, app.ShieldKeeper.ShieldedOps.Remove(ctx, voteURL))

	isPoll := map[string]bool{}
	newForum := append(append([]string(nil), sessiontypes.ForumPollMsgTypes...), sessiontypes.ForumDiscussionMsgTypes...)
	for _, m := range newForum {
		isPoll[m] = true
	}
	sessionParams := sessiontypes.DefaultParams()
	var without []string
	for _, m := range sessionParams.MaxAllowedMsgTypes {
		if !isPoll[m] {
			without = append(without, m)
		}
	}
	require.Len(t, without, len(sessionParams.MaxAllowedMsgTypes)-len(newForum))
	sessionParams.MaxAllowedMsgTypes, sessionParams.AllowedMsgTypes = without, without
	require.NoError(t, sessionParams.Validate())
	require.NoError(t, app.SessionKeeper.Params.Set(ctx, sessionParams))

	vm := app.ModuleManager.GetVersionMap()
	vm[forumtypes.ModuleName] = 2
	vm[shieldtypes.ModuleName] = 2
	vm[sessiontypes.ModuleName] = 2
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "scanner-session-profile", Height: 1000}))

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(3), after[forumtypes.ModuleName])
	require.Equal(t, uint64(3), after[shieldtypes.ModuleName])
	require.Equal(t, uint64(4), after[sessiontypes.ModuleName]) // the binary's version: v3 -> v4 (MsgInscribe) runs in the same pass

	gotForum, err := app.ForumKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, gotForum.Validate())
	require.Equal(t, forumtypes.DefaultPollMinTrustLevel, gotForum.PollMinTrustLevel)

	op, found := app.ShieldKeeper.GetShieldedOp(ctx, voteURL)
	require.True(t, found)
	require.Equal(t, shieldtypes.ForumPollVoteShieldedOp(), op)

	gotSession, err := app.SessionKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, sessiontypes.DefaultAllowedMsgTypes, gotSession.MaxAllowedMsgTypes)
	require.Subset(t, gotSession.AllowedMsgTypes, newForum)
}

// A chain that used the x/name display name upgrades cleanly: owner records
// written by the previous binary still carry OwnerInfo field 4, which this
// binary no longer has. They must decode, lose the value, and leave a module
// state that exports to JSON; a record that only held a display name goes.
// The message itself comes off the session allowlist.
func TestUpgradeRetiresNameDisplayName(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 1000}).
		WithHeaderInfo(header.Info{Height: 1000})

	// Owner records exactly as the previous binary stored them: the
	// current encoding plus field 4 (display_name).
	legacy := func(info nametypes.OwnerInfo, displayName string) []byte {
		bz, err := info.Marshal()
		require.NoError(t, err)
		require.Less(t, len(displayName), 128)
		return append(append(bz, 0x22, byte(len(displayName))), displayName...)
	}
	named := sdk.AccAddress([]byte("named_owner_________")).String()
	holder := sdk.AccAddress([]byte("holder_no_primary___")).String()
	seeded := sdk.AccAddress([]byte("display_name_seeded_")).String()
	viaMsg := sdk.AccAddress([]byte("display_name_by_msg_")).String()
	before := map[string][]byte{
		named:  legacy(nametypes.OwnerInfo{Address: named, PrimaryName: "phoenix", LastActiveTime: 40}, "Phoenix Rising"),
		holder: legacy(nametypes.OwnerInfo{Address: holder, LastActiveTime: 12}, "Aurora"),
		seeded: legacy(nametypes.OwnerInfo{Address: seeded}, "Zenith"),
		viaMsg: legacy(nametypes.OwnerInfo{Address: viaMsg, LastActiveTime: 77}, "Nova ✨"),
	}
	require.NoError(t, app.NameKeeper.Params.Set(ctx, nametypes.DefaultParams()))
	store := ctx.KVStore(app.GetKey(nametypes.StoreKey))
	for addr, bz := range before {
		key, err := collections.EncodeKeyWithPrefix(nametypes.KeyOwners.Bytes(), collections.StringKey, addr)
		require.NoError(t, err)
		store.Set(key, bz)
	}
	require.NoError(t, app.NameKeeper.OwnerNames.Set(ctx, collections.Join(named, "phoenix")))
	require.NoError(t, app.NameKeeper.OwnerNames.Set(ctx, collections.Join(holder, "aurora")))

	// Before the migration runs the records already read without error.
	info, err := app.NameKeeper.Owners.Get(ctx, named)
	require.NoError(t, err)
	require.Equal(t, "phoenix", info.PrimaryName)

	const retired = "/sparkdream.name.v1.MsgSetDisplayName"
	sessionParams := sessiontypes.DefaultParams()
	sessionParams.MaxAllowedMsgTypes = append([]string{retired}, sessionParams.MaxAllowedMsgTypes...)
	sessionParams.AllowedMsgTypes = append([]string{retired}, sessionParams.AllowedMsgTypes...)
	require.NoError(t, app.SessionKeeper.Params.Set(ctx, sessionParams))

	vm := app.ModuleManager.GetVersionMap()
	vm[nametypes.ModuleName] = 1
	vm[vaulttypes.ModuleName] = 1
	vm[commonstypes.ModuleName] = 5
	vm[sessiontypes.ModuleName] = 2
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "scanner-session-profile", Height: 1000}))

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(2), after[nametypes.ModuleName])
	require.Equal(t, uint64(2), after[vaulttypes.ModuleName])
	require.Equal(t, uint64(7), after[commonstypes.ModuleName])
	require.Equal(t, uint64(4), after[sessiontypes.ModuleName]) // the binary's version: v3 -> v4 (MsgInscribe) runs in the same pass

	// Records that say something stay, re-encoded without field 4.
	for addr, want := range map[string]nametypes.OwnerInfo{
		named:  {Address: named, PrimaryName: "phoenix", LastActiveTime: 40},
		holder: {Address: holder, LastActiveTime: 12},
	} {
		key, err := collections.EncodeKeyWithPrefix(nametypes.KeyOwners.Bytes(), collections.StringKey, addr)
		require.NoError(t, err)
		clean, err := want.Marshal()
		require.NoError(t, err)
		require.Equal(t, clean, store.Get(key), "the stored bytes no longer carry the display name")
	}
	// Records that only held a display name are gone, however they were made.
	for _, addr := range []string{seeded, viaMsg} {
		has, err := app.NameKeeper.Owners.Has(ctx, addr)
		require.NoError(t, err)
		require.False(t, has)
	}

	// The module state exports, marshals to JSON and validates.
	gs, err := app.NameKeeper.ExportGenesis(ctx)
	require.NoError(t, err)
	bz, err := app.AppCodec().MarshalJSON(gs)
	require.NoError(t, err)
	require.NotContains(t, string(bz), "display_name")
	require.NoError(t, gs.Validate())

	gotSession, err := app.SessionKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NotContains(t, gotSession.MaxAllowedMsgTypes, retired)
	require.NotContains(t, gotSession.AllowedMsgTypes, retired)
	require.NoError(t, gotSession.Validate())

	// The retired message is unknown to this binary.
	_, err = app.InterfaceRegistry().Resolve(retired)
	require.Error(t, err)
}

// artifact-inscriptions on a chain whose x/artifact is still at v1 sets the
// five inscription params, which are new and decode as unset on a running
// network: unset, the size cap and the per-byte fee are zero and the params
// no longer validate, so no later params update could pass.
func TestUpgradeSetsInscriptionParams(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	params := artifacttypes.DefaultParams()
	params.InscriptionMinTrustLevel = 0
	params.MaxInscriptionBytes = 0
	params.MaxInscriptionsPerDay = 0
	params.InscriptionFeePerByte = math.Int{}
	params.InscriptionsEnabled = false
	// A value a network changed must survive the migration.
	params.MaxBatchSize = artifacttypes.DefaultParams().MaxBatchSize - 1
	require.NoError(t, app.ArtifactKeeper.Params.Set(ctx, params))

	vm := app.ModuleManager.GetVersionMap()
	vm[artifacttypes.ModuleName] = 1
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "artifact-inscriptions", Height: 10}))

	got, err := app.ArtifactKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NoError(t, got.Validate())
	want := artifacttypes.DefaultParams()
	require.Equal(t, want.InscriptionMinTrustLevel, got.InscriptionMinTrustLevel)
	require.Equal(t, want.MaxInscriptionBytes, got.MaxInscriptionBytes)
	require.Equal(t, want.MaxInscriptionsPerDay, got.MaxInscriptionsPerDay)
	require.True(t, got.InscriptionFeePerByte.Equal(want.InscriptionFeePerByte))
	require.True(t, got.InscriptionsEnabled)
	require.Equal(t, want.MaxBatchSize-1, got.MaxBatchSize)

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(2), after[artifacttypes.ModuleName])
}

// session-inscribe on a chain whose x/session is still at v3 admits
// MsgInscribe to the session ceiling and the active list, which only an
// upgrade can do; a list the network narrowed keeps its removals.
func TestUpgradeAdmitsInscribeSessionMsg(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	const narrowed = "/sparkdream.blog.v1.MsgReact"
	inscribe := sessiontypes.ArtifactInscribeMsgTypes[0]
	params := sessiontypes.DefaultParams()
	var ceiling, active []string
	for _, m := range params.MaxAllowedMsgTypes {
		if m == inscribe {
			continue
		}
		ceiling = append(ceiling, m)
		if m != narrowed {
			active = append(active, m)
		}
	}
	params.MaxAllowedMsgTypes, params.AllowedMsgTypes = ceiling, active
	require.NoError(t, params.Validate())
	require.NoError(t, app.SessionKeeper.Params.Set(ctx, params))

	vm := app.ModuleManager.GetVersionMap()
	vm[sessiontypes.ModuleName] = 3
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "session-inscribe", Height: 10}))

	after, err := app.SessionKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, sessiontypes.DefaultAllowedMsgTypes, after.MaxAllowedMsgTypes)
	require.Contains(t, after.AllowedMsgTypes, inscribe)
	require.NotContains(t, after.AllowedMsgTypes, narrowed)

	versions, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(4), versions[sessiontypes.ModuleName])
}

// artifact-inscriptions also takes moderation out of x/artifact: the hide
// records and queues a network still holds are deleted, and the two messages
// that hid content leave every council allowlist (x/commons v7). The three
// retired message types stay in the interface registry, so a transaction in
// block history that carries one still decodes, but no handler runs them.
func TestUpgradeRemovesArtifactModeration(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 10}).
		WithHeaderInfo(header.Info{Height: 10})

	// Moderation state as an older release left it: a hide record and a
	// class queued for scrubbing.
	store := ctx.KVStore(app.GetKey(artifacttypes.StoreKey))
	hr := artifacttypes.HideRecord{Id: 1, TargetKind: artifacttypes.HideTargetKind_HIDE_TARGET_KIND_CLASS, ClassId: 1,
		CommittedAmount: math.ZeroInt(), Outcome: artifacttypes.HideOutcome_HIDE_OUTCOME_EXPIRED}
	hrBytes, err := hr.Marshal()
	require.NoError(t, err)
	one := []byte{0, 0, 0, 0, 0, 0, 0, 1}
	store.Set(append(artifacttypes.LegacyHideRecordsKey.Bytes(), one...), hrBytes)
	store.Set(append(artifacttypes.LegacyClassScrubQueueKey.Bytes(), one...), one)
	store.Set(append(artifacttypes.LegacyClassCancelQueueKey.Bytes(), one...), one)
	store.Set(artifacttypes.LegacyHideSeqKey.Bytes(), one)

	const policy, held = "sprkdrm1g5ad4qmzqpfkfzgktx6za005qt2t0v56jy529y", "/sparkdream.artifact.v1.MsgUpdateOperationalParams"
	require.NoError(t, app.CommonsKeeper.PolicyPermissions.Set(ctx, policy, commonstypes.PolicyPermissions{PolicyAddress: policy,
		AllowedMessages: append([]string{held}, commonskeeper.RetiredArtifactModerationMsgs...)}))

	vm := app.ModuleManager.GetVersionMap()
	vm[artifacttypes.ModuleName] = 1
	vm[commonstypes.ModuleName] = 6
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "artifact-inscriptions", Height: 10}))

	for _, prefix := range [][]byte{
		artifacttypes.LegacyHideRecordsKey.Bytes(), artifacttypes.LegacyClassScrubQueueKey.Bytes(),
		artifacttypes.LegacyClassCancelQueueKey.Bytes(),
	} {
		require.False(t, store.Has(append(append([]byte{}, prefix...), one...)), "prefix %v", prefix)
	}
	require.False(t, store.Has(artifacttypes.LegacyHideSeqKey.Bytes()))

	perms, err := app.CommonsKeeper.PolicyPermissions.Get(ctx, policy)
	require.NoError(t, err)
	require.Equal(t, []string{held}, perms.AllowedMessages)

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(2), after[artifacttypes.ModuleName])
	require.Equal(t, uint64(7), after[commonstypes.ModuleName])

	// The retired messages decode and have no handler.
	for _, url := range []string{"/sparkdream.artifact.v1.MsgHideContent", "/sparkdream.artifact.v1.MsgUnhideContent", "/sparkdream.artifact.v1.MsgAppealHide"} {
		msg, err := app.InterfaceRegistry().Resolve(url)
		require.NoError(t, err, url)
		require.Nil(t, app.MsgServiceRouter().Handler(msg), url)
	}
}

// The same upgrade closes an appeal of an artifact hide that is still open
// in x/rep: the hide it contested is gone, so the appellant gets the whole
// bond back instead of risking half of it on a verdict or a timeout.
func TestUpgradeRefundsOpenArtifactHideAppeals(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)

	// An appeal of an artifact hide still open in x/rep, its bond in escrow.
	appellant := sdk.AccAddress([]byte("appellant_phoenix___"))
	bond := sdk.NewCoins(sdk.NewInt64Coin(app.RepKeeper.BondDenom(ctx), 5_000_000))
	require.NoError(t, app.BankKeeper.MintCoins(ctx, minttypes.ModuleName, bond))
	require.NoError(t, app.BankKeeper.SendCoinsFromModuleToAccount(ctx, minttypes.ModuleName, repkeeper.AppealBondEscrowAddress(), bond))
	require.NoError(t, app.RepKeeper.SetGovActionAppeal(ctx, reptypes.GovActionAppeal{Id: 900, Appellant: appellant.String(),
		ActionType: reptypes.GovActionType_GOV_ACTION_TYPE_ARTIFACT_HIDE, ActionTarget: "1", AppealBond: bond[0].Amount.String(),
		Deadline: 1_000_000, Status: reptypes.GovAppealStatus_GOV_APPEAL_STATUS_PENDING}))

	vm := app.ModuleManager.GetVersionMap()
	vm[artifacttypes.ModuleName] = 1
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "artifact-inscriptions", Height: ctx.BlockHeight()}))

	// The open appeal is closed with the whole bond back to the appellant.
	appeal, err := app.RepKeeper.GovActionAppeal.Get(ctx, 900)
	require.NoError(t, err)
	require.Equal(t, reptypes.GovAppealStatus_GOV_APPEAL_STATUS_OVERTURNED, appeal.Status)
	require.Equal(t, bond, app.BankKeeper.GetAllBalances(ctx, appellant))
	pending, err := app.RepKeeper.PendingGovActionAppeals.Has(ctx, collections.Join(int64(1_000_000), uint64(900)))
	require.NoError(t, err)
	require.False(t, pending)
}

// session-inscribe on a chain whose x/rep is at v3 creates the
// accounts of the invitees of invitations still pending (x/rep v4), so an
// address invited before the upgrade can sign its fee-waived acceptance. An
// account that exists keeps its number and sequence, and an invitation that
// is no longer pending creates nothing.
func TestUpgradeCreatesInviteeAccounts(t *testing.T) {
	app := testApp(t)
	ctx := app.NewUncachedContext(false, cmtproto.Header{Height: 1000}).
		WithHeaderInfo(header.Info{Height: 1000})
	require.NoError(t, app.RepKeeper.Params.Set(ctx, reptypes.DefaultParams()))

	fresh := sdk.AccAddress([]byte("fresh-invitee_______"))
	known := sdk.AccAddress([]byte("known-invitee_______"))
	revoked := sdk.AccAddress([]byte("revoked-invitee_____"))
	knownAcc := app.AuthKeeper.NewAccountWithAddress(ctx, known)
	require.NoError(t, knownAcc.SetSequence(7))
	app.AuthKeeper.SetAccount(ctx, knownAcc)
	knownNumber := knownAcc.GetAccountNumber()

	pending := reptypes.InvitationStatus_INVITATION_STATUS_PENDING
	for _, inv := range []reptypes.Invitation{
		{Id: 1, InviteeAddress: fresh.String(), Status: pending, CreatedEpoch: 3},
		{Id: 2, InviteeAddress: known.String(), Status: pending, CreatedEpoch: 4},
		{Id: 3, InviteeAddress: revoked.String(), Status: reptypes.InvitationStatus_INVITATION_STATUS_REVOKED, CreatedEpoch: 4},
	} {
		require.NoError(t, app.RepKeeper.Invitation.Set(ctx, inv.Id, inv))
		if inv.Status == pending {
			require.NoError(t, app.RepKeeper.PendingInvitations.Set(ctx, collections.Join(inv.CreatedEpoch, inv.Id)))
		}
	}
	require.Nil(t, app.AuthKeeper.GetAccount(ctx, fresh))

	vm := app.ModuleManager.GetVersionMap()
	vm[reptypes.ModuleName] = 3
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "session-inscribe", Height: 1000}))

	after, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(4), after[reptypes.ModuleName])

	acc := app.AuthKeeper.GetAccount(ctx, fresh)
	require.NotNil(t, acc, "the pending invitee has an account")
	require.Equal(t, uint64(0), acc.GetSequence())
	require.NotEqual(t, knownNumber, acc.GetAccountNumber())

	got := app.AuthKeeper.GetAccount(ctx, known)
	require.Equal(t, knownNumber, got.GetAccountNumber())
	require.Equal(t, uint64(7), got.GetSequence())

	require.Nil(t, app.AuthKeeper.GetAccount(ctx, revoked), "a closed invitation creates nothing")
}
