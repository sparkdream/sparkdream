package app

import (
	"fmt"
	"io"

	clienthelpers "cosmossdk.io/client/v2/helpers"
	"cosmossdk.io/core/appmodule"
	"cosmossdk.io/depinject"
	"cosmossdk.io/log"
	storetypes "cosmossdk.io/store/types"
	upgradekeeper "cosmossdk.io/x/upgrade/keeper"

	abci "github.com/cometbft/cometbft/abci/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/server"
	"github.com/cosmos/cosmos-sdk/server/api"
	"github.com/cosmos/cosmos-sdk/server/config"
	servertypes "github.com/cosmos/cosmos-sdk/server/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	"github.com/cosmos/cosmos-sdk/x/auth"
	cosmos_ante "github.com/cosmos/cosmos-sdk/x/auth/ante"
	authkeeper "github.com/cosmos/cosmos-sdk/x/auth/keeper"
	authsims "github.com/cosmos/cosmos-sdk/x/auth/simulation"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	bankkeeper "github.com/cosmos/cosmos-sdk/x/bank/keeper"
	consensuskeeper "github.com/cosmos/cosmos-sdk/x/consensus/keeper"
	distrkeeper "github.com/cosmos/cosmos-sdk/x/distribution/keeper"
	"github.com/cosmos/cosmos-sdk/x/genutil"
	genutiltypes "github.com/cosmos/cosmos-sdk/x/genutil/types"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	mintkeeper "github.com/cosmos/cosmos-sdk/x/mint/keeper"
	paramskeeper "github.com/cosmos/cosmos-sdk/x/params/keeper"
	paramstypes "github.com/cosmos/cosmos-sdk/x/params/types"
	slashingkeeper "github.com/cosmos/cosmos-sdk/x/slashing/keeper"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	icacontrollerkeeper "github.com/cosmos/ibc-go/v10/modules/apps/27-interchain-accounts/controller/keeper"
	icahostkeeper "github.com/cosmos/ibc-go/v10/modules/apps/27-interchain-accounts/host/keeper"
	ibctransferkeeper "github.com/cosmos/ibc-go/v10/modules/apps/transfer/keeper"
	ibckeeper "github.com/cosmos/ibc-go/v10/modules/core/keeper"
	gnovmante "github.com/sparkdream/gnovm/x/gnovm/ante"
	gnovmmodulekeeper "github.com/sparkdream/gnovm/x/gnovm/keeper"

	"sparkdream/app/relayrefund"
	"sparkdream/docs"
	artifactmodulekeeper "sparkdream/x/artifact/keeper"
	blogmodulekeeper "sparkdream/x/blog/keeper"
	collectmodulekeeper "sparkdream/x/collect/keeper"
	commonsante "sparkdream/x/commons/ante"
	commonsmodulekeeper "sparkdream/x/commons/keeper"
	commonsmoduletypes "sparkdream/x/commons/types"
	ecosystemmodulekeeper "sparkdream/x/ecosystem/keeper"
	federationmodulekeeper "sparkdream/x/federation/keeper"
	forummodulekeeper "sparkdream/x/forum/keeper"
	futarchymodulekeeper "sparkdream/x/futarchy/keeper"
	futarchymoduletypes "sparkdream/x/futarchy/types"
	guardianmodulekeeper "sparkdream/x/guardian/keeper"
	identitygenesisinit "sparkdream/x/identity/genesisinit"
	identitymodulekeeper "sparkdream/x/identity/keeper"
	identitytypes "sparkdream/x/identity/types"
	namemodulekeeper "sparkdream/x/name/keeper"
	repante "sparkdream/x/rep/ante"
	repmodulekeeper "sparkdream/x/rep/keeper"
	repmoduletypes "sparkdream/x/rep/types"
	revealmodulekeeper "sparkdream/x/reveal/keeper"
	seasonmodulekeeper "sparkdream/x/season/keeper"
	servicemodulekeeper "sparkdream/x/service/keeper"
	servicetypes "sparkdream/x/service/types"
	sessionante "sparkdream/x/session/ante"
	sessionmodulekeeper "sparkdream/x/session/keeper"
	shieldabci "sparkdream/x/shield/abci"
	shieldante "sparkdream/x/shield/ante"
	shieldmodulekeeper "sparkdream/x/shield/keeper"
	shieldmoduletypes "sparkdream/x/shield/types"
	storagemodulekeeper "sparkdream/x/storage/keeper"
	vaultmodulekeeper "sparkdream/x/vault/keeper"

	sparkdreammodulekeeper "sparkdream/x/sparkdream/keeper"
	splitmodulekeeper "sparkdream/x/split/keeper"

	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/spf13/cast"
)

const (
	// Name is the name of the application.
	Name = "sparkdream"
	// AccountAddressPrefix is the prefix for accounts addresses.
	AccountAddressPrefix = "sprkdrm"
	// ChainCoinType is the coin type of the chain.
	ChainCoinType = 118
	// FlagInscriptionTakedownFile is the app.toml key of this node's list
	// of inscribed files it does not serve (x/artifact/keeper/takedown.go).
	FlagInscriptionTakedownFile = "artifact.inscription-takedown-file"
)

// DefaultNodeHome default home directories for the application daemon
var DefaultNodeHome string

var (
	_ runtime.AppI            = (*App)(nil)
	_ servertypes.Application = (*App)(nil)
)

// App extends an ABCI application, but with most of its parameters exported.
// They are exported for convenience in creating helper functions, as object
// capabilities aren't needed for testing.
type App struct {
	*runtime.App
	legacyAmino       *codec.LegacyAmino
	appCodec          codec.Codec
	txConfig          client.TxConfig
	interfaceRegistry codectypes.InterfaceRegistry

	// keepers
	// only keepers required by the app are exposed
	// the list of all modules is available in the app_config
	AuthKeeper            authkeeper.AccountKeeper
	BankKeeper            bankkeeper.Keeper
	StakingKeeper         *stakingkeeper.Keeper
	SlashingKeeper        slashingkeeper.Keeper
	MintKeeper            mintkeeper.Keeper
	DistrKeeper           distrkeeper.Keeper
	GovKeeper             *govkeeper.Keeper
	UpgradeKeeper         *upgradekeeper.Keeper
	ConsensusParamsKeeper consensuskeeper.Keeper
	ParamsKeeper          paramskeeper.Keeper

	// ibc keepers
	IBCKeeper           *ibckeeper.Keeper
	ICAControllerKeeper icacontrollerkeeper.Keeper
	ICAHostKeeper       icahostkeeper.Keeper
	TransferKeeper      ibctransferkeeper.Keeper

	SparkdreamKeeper sparkdreammodulekeeper.Keeper
	BlogKeeper       blogmodulekeeper.Keeper
	SplitKeeper      splitmodulekeeper.Keeper
	EcosystemKeeper  ecosystemmodulekeeper.Keeper
	NameKeeper       namemodulekeeper.Keeper
	CommonsKeeper    commonsmodulekeeper.Keeper
	FutarchyKeeper   futarchymodulekeeper.Keeper
	RepKeeper        repmodulekeeper.Keeper
	SeasonKeeper     seasonmodulekeeper.Keeper
	ShieldKeeper     shieldmodulekeeper.Keeper
	// this line is used by starport scaffolding # stargate/app/keeperDeclaration

	// simulation manager
	sm               *module.SimulationManager
	ForumKeeper      forummodulekeeper.Keeper
	RevealKeeper     revealmodulekeeper.Keeper
	CollectKeeper    collectmodulekeeper.Keeper
	GnoVMKeeper      gnovmmodulekeeper.Keeper
	SessionKeeper    sessionmodulekeeper.Keeper
	FederationKeeper federationmodulekeeper.Keeper
	ServiceKeeper    servicemodulekeeper.Keeper
	IdentityKeeper   *identitymodulekeeper.Keeper
	GuardianKeeper   *guardianmodulekeeper.Keeper
	ArtifactKeeper   artifactmodulekeeper.Keeper
	VaultKeeper      vaultmodulekeeper.Keeper
	StorageKeeper    storagemodulekeeper.Keeper
}

func init() {

	// Wire the cosmos-sdk default bond denom to the build-tag-selected
	// identity so the SDK's default-denom fallbacks (used by gentx tooling,
	// staking InitGenesis hints, etc.) line up with what the chain actually
	// mints. Without this the SDK default ("stake") would diverge from
	// identity, producing the mixed-state bug we're removing.
	sdk.DefaultBondDenom = identitytypes.DefaultChainIdentity().BondDenom

	var err error
	clienthelpers.EnvPrefix = Name
	DefaultNodeHome, err = clienthelpers.GetNodeHomeDirectory("." + Name)
	if err != nil {
		panic(err)
	}
}

// AppConfig returns the default app config.
func AppConfig() depinject.Config {
	return depinject.Configs(
		appConfig,
		depinject.Supply(
			// supply custom module basics
			map[string]module.AppModuleBasic{
				genutiltypes.ModuleName: genutil.NewAppModuleBasic(genutiltypes.DefaultMessageValidator),
			},
		),
	)
}

// New returns a reference to an initialized App.
func New(
	logger log.Logger,
	db dbm.DB,
	traceStore io.Writer,
	loadLatest bool,
	appOpts servertypes.AppOptions,
	baseAppOptions ...func(*baseapp.BaseApp),
) *App {
	var (
		app        = &App{}
		appBuilder *runtime.AppBuilder

		// merge the AppConfig and other configuration in one config
		appConfig = depinject.Configs(
			AppConfig(),
			depinject.Supply(
				appOpts, // supply app options
				logger,  // supply logger
				// x/gov tally that gives group treasury stake no voting
				// power (gov_tally.go), wrapped so that each concluded
				// proposal leaves a record of what it was measured against
				// (gov_tally_record.go). The keepers are read at tally time.
				NewRecordingTally(
					NewTreasuryExcludingTally(
						func() TreasuryAddressSource { return app.CommonsKeeper },
						func() TallyStakingKeeper { return app.StakingKeeper },
						addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix()),
					),
					func() GovTallyRecordStore { return app.CommonsKeeper },
					func() TotalBondedSource { return app.StakingKeeper },
					func() *baseapp.GRPCQueryRouter { return app.GRPCQueryRouter() },
				),
				// here alternative options can be supplied to the DI container.
				// those options can be used f.e to override the default behavior of some modules.
				// for instance supplying a custom address codec for not using bech32 addresses.
				// read the depinject documentation and depinject module wiring for more information
				// on available options and how to use them.
			),
		)
	)

	var appModules map[string]appmodule.AppModule
	if err := depinject.Inject(appConfig,
		&appBuilder,
		&appModules,
		&app.appCodec,
		&app.legacyAmino,
		&app.txConfig,
		&app.interfaceRegistry,
		&app.AuthKeeper,
		&app.BankKeeper,
		&app.StakingKeeper,
		&app.SlashingKeeper,
		&app.MintKeeper,
		&app.DistrKeeper,
		&app.GovKeeper,
		&app.UpgradeKeeper,
		&app.ConsensusParamsKeeper,
		&app.ParamsKeeper,
		&app.SparkdreamKeeper,
		&app.BlogKeeper,
		&app.SplitKeeper,
		&app.EcosystemKeeper,
		&app.NameKeeper,
		&app.CommonsKeeper,
		&app.FutarchyKeeper,
		&app.RepKeeper,
		&app.ForumKeeper,
		&app.SeasonKeeper,
		&app.RevealKeeper,
		&app.CollectKeeper,
		&app.ShieldKeeper, &app.GnoVMKeeper,
		&app.SessionKeeper,
		&app.FederationKeeper,
		&app.ServiceKeeper,
		&app.IdentityKeeper,
		&app.GuardianKeeper,
		&app.ArtifactKeeper,
		&app.VaultKeeper,
		&app.StorageKeeper,
	); err != nil {
		panic(err)
	}

	// Wrap the bank keeper with the identity guard so that gov-routed and
	// upgrade-handler-routed SetDenomMetaData calls against native denoms are
	// rejected if they would alter the canonical Symbol/Display fields.
	// See docs/x-identity-spec.md §14.6.
	app.BankKeeper = WrapBankKeeperWithIdentityGuard(app.BankKeeper, app.IdentityKeeper)
	// Wire the (now-wrapped) bank keeper into the identity keeper so
	// identity.InitGenesis's registerNativeDenomMetadata writes through the
	// guard. The guard treats the pre-seal window as the legitimate seed
	// path (identity hasn't sealed yet at this point; the seal happens
	// inside the same InitGenesis call).
	app.IdentityKeeper.SetBankKeeper(app.BankKeeper)
	// Wire staking + mint keepers for invariant 5 (SDKParamsAlignedInvariant).
	// Warning-grade: detects governance-update drift of staking.bond_denom /
	// mint.mint_denom away from the sealed identity. See spec §16 invariant 5.
	// Mint goes through an adapter because upstream stores params via a
	// collection Item rather than a GetParams method (see MintKeeperAdapter).
	app.IdentityKeeper.SetStakingKeeper(app.StakingKeeper)
	app.IdentityKeeper.SetMintKeeper(NewMintKeeperAdapter(app.MintKeeper))

	// Wire downstream keepers into guardian for its per-msg-type field
	// filters. Guardian's MsgExec is the only path through which gov can
	// invoke authority-required msgs on the gated modules (bank, mint,
	// staking, distribution, gov, slashing, auth). Consensus has no
	// "current params" comparison (cometbft owns them), so it doesn't
	// need a keeper wire-in. See x/guardian/keeper/msg_server.go and
	// docs/x-identity-spec.md §14.6.
	app.GuardianKeeper.SetIdentityKeeper(app.IdentityKeeper)
	app.GuardianKeeper.SetMintKeeper(NewMintKeeperAdapter(app.MintKeeper))
	// Staking and slashing keepers already expose GetParams(ctx) matching
	// the guardian interfaces; no adapter needed.
	app.GuardianKeeper.SetStakingKeeper(app.StakingKeeper)
	app.GuardianKeeper.SetSlashingKeeper(app.SlashingKeeper)
	// Distribution, gov, and auth need adapters because their params
	// accessors don't match the (Params, error) shape directly.
	app.GuardianKeeper.SetDistrKeeper(NewDistrKeeperAdapterForGuardian(app.DistrKeeper))
	app.GuardianKeeper.SetGovKeeper(NewGovKeeperAdapterForGuardian(app.GovKeeper))
	app.GuardianKeeper.SetAuthKeeper(NewAuthKeeperAdapterForGuardian(app.AuthKeeper))

	// Wire GovKeeper into Commons via adapter (concrete keeper → interface adapter).
	app.CommonsKeeper.SetGovKeeper(NewGovKeeperAdapter(app.GovKeeper))

	// Wire NameKeeper into Commons so genesis bootstrap can claim the
	// founding members' handles. Late-wired because
	// x/name already depends on x/commons (would cycle otherwise).
	app.CommonsKeeper.SetNameKeeper(app.NameKeeper)

	// Wire ForumKeeper into Commons so MsgDeleteCategory can refuse to
	// remove a category that still has posts attached. Late-wired because
	// x/forum already depends on x/commons (commonsKeeper.GetCategory).
	app.CommonsKeeper.SetForumKeeper(app.ForumKeeper)

	// Wire CommonsKeeper and RepKeeper into Futarchy after depinject to break cyclic dependency.
	app.FutarchyKeeper.SetCommonsKeeper(app.CommonsKeeper)
	app.FutarchyKeeper.SetRepKeeper(app.RepKeeper)

	// Wire cross-module keepers into Season after depinject.
	// Season has no optional depinject inputs to avoid cyclic deps.
	app.SeasonKeeper.SetRepKeeper(app.RepKeeper)
	app.SeasonKeeper.SetNameKeeper(app.NameKeeper)
	app.SeasonKeeper.SetCommonsKeeper(app.CommonsKeeper)
	app.SeasonKeeper.SetBlogKeeper(app.BlogKeeper)
	app.SeasonKeeper.SetForumKeeper(app.ForumKeeper)
	app.SeasonKeeper.SetCollectKeeper(app.CollectKeeper)
	app.SeasonKeeper.SetArtifactKeeper(app.ArtifactKeeper)

	// Wire cross-module keepers into Blog after depinject.
	app.BlogKeeper.SetRepKeeper(app.RepKeeper)
	app.BlogKeeper.SetIdentityKeeper(app.IdentityKeeper)
	// Blog operational params: gov or the Commons Operations Committee
	// policy (IsCouncilOrCommitteePolicy, never one member's signature).
	app.BlogKeeper.SetCommonsKeeper(app.CommonsKeeper)

	// Wire RepKeeper into Collect after depinject.
	app.CollectKeeper.SetRepKeeper(app.RepKeeper)
	app.CollectKeeper.SetForumKeeper(app.ForumKeeper)

	// Wire SeasonKeeper into Rep after depinject.
	app.RepKeeper.SetSeasonKeeper(app.SeasonKeeper)
	// Governance and forum engagement grant XP through x/season.
	app.CommonsKeeper.SetSeasonKeeper(app.SeasonKeeper)
	app.ForumKeeper.SetSeasonKeeper(app.SeasonKeeper)

	// Wire ForumKeeper into Rep so tag-moderation can prune stale references.
	// Retired when forum's sentinel state moves into x/rep (future commit).
	app.RepKeeper.SetForumKeeper(app.ForumKeeper)
	app.RepKeeper.SetIdentityKeeper(app.IdentityKeeper)
	app.ForumKeeper.SetIdentityKeeper(app.IdentityKeeper)
	// Discussion subjects: the forum asks each content module, through
	// adapters in discussion_subjects.go, whether a subject is shown and who
	// manages it.
	app.wireDiscussionSubjects()
	app.CommonsKeeper.SetIdentityKeeper(app.IdentityKeeper)

	// Treasury staking: commons reads delegations and validators from
	// x/staking for the treasury stake cap and the member-validator rule
	// (x/commons/keeper/treasury_staking.go). The writes go through the
	// message router.
	app.CommonsKeeper.SetStakingKeeper(app.StakingKeeper)
	app.FutarchyKeeper.SetIdentityKeeper(app.IdentityKeeper)
	app.CollectKeeper.SetIdentityKeeper(app.IdentityKeeper)
	app.ShieldKeeper.SetIdentityKeeper(app.IdentityKeeper)
	app.SessionKeeper.SetIdentityKeeper(app.IdentityKeeper)
	// Forfeited pending-grant deposits go to the community pool (SES-102).
	app.SessionKeeper.SetDistrKeeper(NewServiceDistributionAdapter(app.DistrKeeper))
	app.NameKeeper.SetIdentityKeeper(app.IdentityKeeper)
	app.ServiceKeeper.SetIdentityKeeper(app.IdentityKeeper)

	// Wire BlogKeeper and CollectKeeper into Rep so stake validation resolves
	// the true author/owner for self-stake prevention rather than trusting the
	// user-supplied target_identifier.
	app.RepKeeper.SetBlogKeeper(app.BlogKeeper)
	app.RepKeeper.SetCollectKeeper(app.CollectKeeper)

	// x/rep draws one capped daily claim on the community pool in BeginBlock
	// and divides it across the bonded-role reward pools (sentinel, reviewer).
	app.RepKeeper.SetDistrKeeper(NewDistrKeeperAdapter(app.DistrKeeper))
	// Jury draws are seeded from x/shield's TLE randomness beacon (block-hash
	// fallback while no DKG has run). Late-wired: shield already holds rep.
	app.RepKeeper.SetBeaconSource(app.ShieldKeeper)
	// Annual provisions size that draw: it is a share of the community pool's
	// inflation income, not a fixed daily amount and not a share of the pool
	// balance (which holds the genesis allocation earmarked for the councils).
	app.RepKeeper.SetMintKeeper(NewMintProvisionsAdapter(app.MintKeeper))

	// Wire x/rep lifecycle hooks. On member admission each subscriber
	// enqueues the new member's address into its own EndBlocker promotion
	// queue so pre-admission ephemeral content is eagerly flipped to
	// permanent. Wrap in MultiRepHooks so additional subscribers can be
	// added without changing this call shape.
	app.RepKeeper.SetHooks(repmoduletypes.NewMultiRepHooks(
		blogmodulekeeper.NewBlogRepHooks(&app.BlogKeeper),
		forummodulekeeper.NewForumRepHooks(&app.ForumKeeper),
		collectmodulekeeper.NewCollectRepHooks(&app.CollectKeeper),
	))

	// Modules holding DREAM lock records drop a zeroed member's (x/rep burns
	// the whole balance, locks included, when it zeroes a member).
	app.RepKeeper.AddMemberZeroingHook(revealmodulekeeper.NewZeroingHook(&app.RevealKeeper))
	app.RepKeeper.AddMemberZeroingHook(seasonmodulekeeper.NewZeroingHook(&app.SeasonKeeper))
	app.RepKeeper.AddMemberZeroingHook(namemodulekeeper.NewZeroingHook(&app.NameKeeper))

	// Wire DistrKeeper into Split after depinject (adapter adds GetCommunityPool).
	app.SplitKeeper.SetDistrKeeper(NewDistrKeeperAdapter(app.DistrKeeper))
	app.SplitKeeper.SetIdentityKeeper(app.IdentityKeeper)

	// Wire cross-module keepers into Shield after depinject.
	app.ShieldKeeper.SetRepKeeper(app.RepKeeper)
	app.ShieldKeeper.SetDistrKeeper(NewDistrKeeperAdapter(app.DistrKeeper))
	app.ShieldKeeper.SetSlashingKeeper(app.SlashingKeeper)
	app.ShieldKeeper.SetStakingKeeper(app.StakingKeeper)

	// Wire cross-module keepers into Federation after depinject (leaf module).
	// Federation writes ibc/... DenomMetadata for peer identities; route it
	// through the identity guard like every first-party metadata write.
	app.FederationKeeper.SetBankKeeper(app.BankKeeper)
	app.FederationKeeper.SetCommonsKeeper(app.CommonsKeeper)
	app.FederationKeeper.SetRepKeeper(app.RepKeeper)
	app.FederationKeeper.SetNameKeeper(app.NameKeeper)
	app.FederationKeeper.SetIdentityKeeper(app.IdentityKeeper)
	// a peer policy's author gate reads its curation collection (x/collect)
	app.FederationKeeper.SetCollectKeeper(app.CollectKeeper)
	// Phase 2 of the federation→service migration: wire ServiceKeeper
	// through the FederationServiceAdapter (translates federation's
	// int-source RegisterOperator signature to the concrete servicekeeper.
	// SlashSource enum). Order matters: this must run AFTER ServiceKeeper
	// is constructed (it is — depinject built ServiceKeeper above).
	app.FederationKeeper.SetServiceKeeper(NewFederationServiceAdapter(app.ServiceKeeper))

	// Bridge-operator compensation: federation draws one capped daily claim on
	// the community pool in BeginBlock and pays operators from it in
	// EndBlock. Same adapters x/rep uses — the interfaces are identical, and
	// the draw is sized off annual provisions rather than the pool balance for
	// the same reason (the balance holds the councils' genesis allocation).
	//
	// Federation is ordered BEFORE x/split in BeginBlockers (app_config.go)
	// so this skim happens ahead of the councils' full-remainder distribution.
	app.FederationKeeper.SetDistrKeeper(NewDistrKeeperAdapter(app.DistrKeeper))
	app.FederationKeeper.SetMintKeeper(NewMintProvisionsAdapter(app.MintKeeper))

	// Wire cross-module keepers into Artifact (NFTs) after depinject. The
	// keeper holds them behind a shared pointer, so the AppModule's value
	// copy sees this wiring too. Sale fees go to the community pool through
	// the same FundCommunityPool adapter x/service uses.
	app.ArtifactKeeper.SetIdentityKeeper(app.IdentityKeeper)
	app.ArtifactKeeper.SetRepKeeper(app.RepKeeper)
	app.ArtifactKeeper.SetCommonsKeeper(app.CommonsKeeper)
	app.ArtifactKeeper.SetDistrKeeper(NewServiceDistributionAdapter(app.DistrKeeper))
	// Renderer classes evaluate a pure Gno package at query time through
	// x/gnovm (docs/x-artifact-spec.md §7.16); the adapter holds the keeper
	// by pointer because its VM is built lazily, and evaluates through the
	// module's query service so it runs on the VM that executed the deploys.
	app.ArtifactKeeper.SetGnoVMKeeper(NewArtifactGnoVMAdapter(&app.GnoVMKeeper, func() *baseapp.GRPCQueryRouter {
		return app.GRPCQueryRouter()
	}))
	// Harberger tokens pay their tax through x/session RecurringPulls granted
	// to the artifact module (docs/x-artifact-spec.md §7.24).
	app.ArtifactKeeper.SetSessionKeeper(NewArtifactSessionAdapter(app.SessionKeeper, app.BankKeeper))
	// Renderer state v2 reads the current season and its holder's standing.
	app.ArtifactKeeper.SetSeasonKeeper(NewArtifactSeasonAdapter(&app.SeasonKeeper))
	// This node's own list of inscriptions it does not serve (app.toml
	// [artifact] inscription-takedown-file). Node-local, never consensus.
	if err := app.ArtifactKeeper.SetInscriptionTakedownFile(cast.ToString(appOpts.Get(FlagInscriptionTakedownFile))); err != nil {
		panic(err)
	}
	// Collect hide appeals run through x/rep's moderation-appeal machinery
	// (bond, jury, verdict, timeout); x/rep calls back into collect for
	// GOV_ACTION_TYPE_COLLECT_HIDE. x/artifact has no moderation, so
	// GOV_ACTION_TYPE_ARTIFACT_HIDE has no target: an appeal of that type
	// left open by an older release was closed, bond refunded, by the
	// x/artifact v2 migration.
	app.RepKeeper.RegisterModerationAppealTarget(repmoduletypes.GovActionType_GOV_ACTION_TYPE_COLLECT_HIDE,
		collectmodulekeeper.NewRepAppealTarget(app.CollectKeeper))

	// Wire cross-module keepers into Service after depinject (leaf module).
	// Adapters in app/service_adapters.go bridge concrete keepers to the
	// trimmed interfaces x/service expects. The only remaining stubs are
	// OpenJuryCase/CancelCase (pending x/rep's jury subsystem).
	app.ServiceKeeper.SetCrossModuleKeepers(
		NewServiceCommonsAdapter(app.CommonsKeeper),
		NewServiceRepAdapter(app.RepKeeper),
		NewServiceDistributionAdapter(app.DistrKeeper),
	)
	// Register hook implementations on the service keeper. ORDER MATTERS:
	// per Phase 5 of the federation→service migration plan, federation
	// hooks fire BEFORE commons hooks so federation cleans/marks its
	// bindings first (using the BindingsByOperator reverse index) and
	// commons handles its own concerns (RecurringSpend cancellation)
	// independently. Both implementations use the fail-soft defer-recover
	// pattern internally so a panic in one doesn't roll back the slash.
	app.ServiceKeeper.SetHooks(servicetypes.NewMultiServiceHooks(
		federationmodulekeeper.NewFederationServiceHooks(app.FederationKeeper),
		NewCommonsServiceHooks(app.CommonsKeeper),
	))

	// We explicitly tell Futarchy to call Commons when markets resolve.
	app.FutarchyKeeper.SetHooks(
		futarchymoduletypes.NewMultiFutarchyHooks(
			app.CommonsKeeper,
		),
	)

	// add to default baseapp options
	// enable optimistic execution
	baseAppOptions = append(baseAppOptions, baseapp.SetOptimisticExecution())

	// build app
	app.App = appBuilder.Build(db, traceStore, baseAppOptions...)

	// A binary built for one network (or an untagged test build) must never
	// run on another canonical network.
	if err := checkNetworkBuild(app.ChainID()); err != nil {
		panic(err)
	}
	if w := testBuildWarning(app.ChainID()); w != "" {
		logger.Error(w)
	}

	// Wire MsgServiceRouter into Commons for proposal message execution.
	app.CommonsKeeper.SetRouter(app.MsgServiceRouter())

	// Wire MsgServiceRouter into Shield for inner message dispatch.
	app.ShieldKeeper.SetRouter(app.MsgServiceRouter())

	// Wire MsgServiceRouter into Session for ExecSession inner message dispatch.
	app.SessionKeeper.SetRouter(app.MsgServiceRouter())

	// x/vault: proposal execution goes through the router; signer checks go
	// through x/rep's alias contract and personal-address gate; the creation
	// fee is in the identity's bond denom. x/rep in turn asks x/vault whether
	// an address is a vault, so no vault can ever be invited or become a
	// migration target (never depinject: rep <-> vault would be a cycle).
	app.VaultKeeper.SetRouter(app.MsgServiceRouter())
	app.VaultKeeper.SetRepKeeper(app.RepKeeper)
	app.VaultKeeper.SetIdentityKeeper(app.IdentityKeeper)
	app.RepKeeper.SetVaultChecker(app.VaultKeeper.IsVault)

	// x/storage: a leaf module. It reads membership and the alias contract
	// from x/rep, operator status and controllers from x/service, council
	// checks from x/commons, and sends an undeliverable payout or refund to
	// the community pool. All late-wired, so it can never be part of a
	// depinject cycle. x/service lets it file claim-lapse system reports
	// (allowedSystemCallers).
	app.StorageKeeper.SetIdentityKeeper(app.IdentityKeeper)
	app.StorageKeeper.SetRepKeeper(app.RepKeeper)
	app.StorageKeeper.SetServiceKeeper(app.ServiceKeeper)
	app.StorageKeeper.SetCommonsKeeper(app.CommonsKeeper)
	app.StorageKeeper.SetDistrKeeper(NewServiceDistributionAdapter(app.DistrKeeper))

	// Wire CommonsKeeper into Session so Commons Operations Committee can update
	// operational params alongside governance authority.
	app.SessionKeeper.SetCommonsKeeper(app.CommonsKeeper)
	// Bypass creator binding (SES-09): the commons module account creates
	// session grants only for council policies and revokes only grants of
	// live or deleted council policies (or grants it created).
	app.SessionKeeper.SetGranterOwner(authtypes.NewModuleAddress(commonsmoduletypes.ModuleName).String(), app.CommonsKeeper)

	// Wire SessionKeeper into Commons (M4 of the RecurringSpend migration).
	// Reverse direction of SetCommonsKeeper above: commons consumes session
	// to host council recurring spends in the unified grant registry. Wired
	// post-depinject because the dependency is one-way (commons → session)
	// and live-binding sidesteps the cycle that depinject would otherwise
	// flag.
	app.CommonsKeeper.SetSessionKeeper(app.SessionKeeper)

	// Member key migration (x/rep, docs/x-rep-spec.md "Member key migration").
	// Cross-module hooks: each module vetoes a migration that would strand
	// its state or re-keys its bounded core state at finalization. Late-wired
	// here because every one of these modules already depends on x/rep.
	// MsgSweepTombstone also collects a migrated operator's matured exit
	// bond (forced into UNBONDING by the service migration hook on the
	// RECOVERY and COUNCIL paths).
	app.RepKeeper.AddTombstoneSweeper(app.ServiceKeeper.ClaimForTombstone)
	// RECOVERY and COUNCIL finalization unbonds the delegations left at the
	// tombstone; MsgSweepTombstone collects the matured SPARK.
	app.RepKeeper.SetStakingKeeper(app.StakingKeeper)
	app.RepKeeper.SetMigrationHooks(repmoduletypes.NewMultiMemberMigrationHooks(
		servicemodulekeeper.NewMigrationHooks(&app.ServiceKeeper),
		artifactmodulekeeper.NewMigrationHooks(&app.ArtifactKeeper),
		namemodulekeeper.NewMigrationHooks(&app.NameKeeper),
		commonsmodulekeeper.NewMigrationHooks(&app.CommonsKeeper),
		seasonmodulekeeper.NewMigrationHooks(&app.SeasonKeeper),
		sessionmodulekeeper.NewMigrationHooks(&app.SessionKeeper),
		federationmodulekeeper.NewMigrationHooks(&app.FederationKeeper),
		// x/vault refuses a migration whose target already co-signs a
		// vault with the source (one key would carry both weights).
		vaultmodulekeeper.NewMigrationHooks(&app.VaultKeeper),
	))
	// Addresses that can never be a migration target: every module account
	// and the x/shield public submitter, whose private key is public.
	for name := range GetMaccPerms() {
		app.RepKeeper.AddReservedAddress(authtypes.NewModuleAddress(name).String())
	}
	app.RepKeeper.AddReservedAddress(shieldmoduletypes.PublicSubmitterAddress().String())
	// SPARK follows the identity: every bank transfer to a tombstone lands on
	// the canonical address (escrow refunds, role pay, plain sends).
	app.BankKeeper.AppendSendRestriction(app.RepKeeper.SendRestriction)
	// Council voting periods are capped by the ZK key activation delay.
	app.CommonsKeeper.SetRepKeeper(app.RepKeeper)

	// Register x/commons's SessionClaimHook into x/session. The hook runs
	// activation + term + per-epoch rate-limit gates against any grant
	// whose granter is a registered council policy address — applying the
	// same `CheckSpendPreconditions` logic that `MsgSpendFromCommons` uses,
	// split into PreCheck (gates) + PostCommit (per-epoch debit) so a
	// bank-send failure cannot leave a desynced budget.
	app.SessionKeeper.SetClaimHooks(commonsmodulekeeper.NewSessionClaimHook(app.CommonsKeeper))

	// Register ShieldAware modules for the double-gate security model.
	// Each module that accepts shielded operations must explicitly opt in.
	app.ShieldKeeper.RegisterShieldAwareModule("/sparkdream.blog.v1.", app.BlogKeeper)
	app.ShieldKeeper.RegisterShieldAwareModule("/sparkdream.forum.v1.", app.ForumKeeper)
	app.ShieldKeeper.RegisterShieldAwareModule("/sparkdream.collect.v1.", app.CollectKeeper)
	app.ShieldKeeper.RegisterShieldAwareModule("/sparkdream.rep.v1.", app.RepKeeper)
	// Commons secret ballots prove against the ballot's voter snapshot
	// (PROOF_DOMAIN_GROUP_TREE), whose root commons names to shield.
	var _ shieldmoduletypes.ShieldRootResolver = app.CommonsKeeper
	app.ShieldKeeper.RegisterShieldAwareModule("/sparkdream.commons.v1.", app.CommonsKeeper)
	app.ShieldKeeper.RegisterShieldAwareModule("/sparkdream.federation.v1.", app.FederationKeeper)

	anteOptions := cosmos_ante.HandlerOptions{
		SignModeHandler: app.txConfig.SignModeHandler(),
		SigGasConsumer:  cosmos_ante.DefaultSigVerificationGasConsumer,
	}

	// relay refunds: the ante marks a tx, the post handler pays it
	relayMarks := relayrefund.NewMarks()
	// shield fees: the ante charges the module the declared fee and marks
	// the tx, the post handler returns what gas used did not cost
	shieldGas := shieldante.NewShieldGasDecorator(app.ShieldKeeper, app.BankKeeper)

	// Manually define the standard decorators (since NewModuleAnteDecorators doesn't exist)
	decorators := []sdk.AnteDecorator{
		cosmos_ante.NewSetUpContextDecorator(), // outermost
		cosmos_ante.NewExtensionOptionsDecorator(anteOptions.ExtensionOptionChecker),
		cosmos_ante.NewValidateBasicDecorator(),
		// A tombstoned signer (an address that migrated away) may only
		// undelegate, redelegate, withdraw rewards and, on the key path,
		// MsgSend. The backstop for any authorization site the alias
		// conversion missed.
		repante.NewTombstonedSignerDecorator(app.RepKeeper),
		cosmos_ante.NewTxTimeoutHeightDecorator(),
		cosmos_ante.NewValidateMemoDecorator(app.AuthKeeper),
		cosmos_ante.NewConsumeGasForTxSizeDecorator(app.AuthKeeper),
		// Shield gas decorator: deducts fees from shield module for MsgShieldedExec txs.
		shieldGas,
		// Session fee decorator: deducts fees from granter for MsgExecSession txs.
		sessionante.NewSessionFeeDecorator(app.SessionKeeper, app.BankKeeper),
		// Invitation fee waiver: a new invitee's acceptance pays no fee.
		repante.NewInvitationFeeDecorator(app.RepKeeper, app.AuthKeeper),
		// Wrap DeductFeeDecorator to skip fee deduction when shield/session already paid or x/rep waived it.
		shieldante.NewSkipIfFeePaidDecorator(
			cosmos_ante.NewDeductFeeDecorator(app.AuthKeeper, app.BankKeeper, nil, anteOptions.TxFeeChecker),
		),
		cosmos_ante.NewSetPubKeyDecorator(app.AuthKeeper), // Set pub key
		cosmos_ante.NewValidateSigCountDecorator(app.AuthKeeper),
		cosmos_ante.NewSigGasConsumeDecorator(app.AuthKeeper, anteOptions.SigGasConsumer),
		cosmos_ante.NewSigVerificationDecorator(app.AuthKeeper, anteOptions.SignModeHandler),
		cosmos_ante.NewIncrementSequenceDecorator(app.AuthKeeper),
		// IBC relays: ibc-go's mempool check turns away a tx whose packets
		// are all delivered already; FreshRelayDecorator marks a relay on a
		// sister Spark Dream chain's channel for a fee refund (post handler
		// below). The IBC keeper is built after this handler, hence the getter.
		relayrefund.NewRedundantRelayDecorator(func() *ibckeeper.Keeper { return app.IBCKeeper }),
		relayrefund.NewFreshRelayDecorator(
			relayrefund.KeeperState(func() *ibckeeper.Keeper { return app.IBCKeeper }),
			app.FederationKeeper,
			relayMarks,
		),
	}

	// 3. Insert the proposal fee decorator at the end
	// This ensures the transaction is valid and signed before checking fees
	decorators = append(decorators, commonsante.NewProposalFeeDecorator(app.CommonsKeeper))
	decorators = append(decorators, gnovmante.NewAnteHandler())

	// 4. Chain them together and set
	app.SetAnteHandler(sdk.ChainAnteDecorators(decorators...))

	// Successful relays between sister Spark Dream chains get their fee back,
	// so a relayer's hot key only needs a float (app/relayrefund).
	// A shielded exec's unused gas goes back to the shield reserve, so the
	// epoch fee budget measures gas used, not gas limits declared.
	app.SetPostHandler(sdk.ChainPostDecorators(
		relayrefund.NewRefundDecorator(app.BankKeeper, relayMarks),
		shieldante.NewFeeRefundDecorator(app.ShieldKeeper, app.BankKeeper, shieldGas.FeeMarks()),
	))

	// -------------------------------------------------------------------------
	// Wire ABCI++ Vote Extension handlers for DKG automation.
	// Validators automatically participate in DKG ceremonies via vote extensions
	// without needing to submit manual transactions.
	// -------------------------------------------------------------------------

	homeDir := cast.ToString(appOpts.Get(flags.FlagHome))
	if homeDir == "" {
		homeDir = DefaultNodeHome
	}

	dkgHandler := shieldabci.NewDKGVoteExtensionHandler(app.ShieldKeeper, homeDir)
	app.SetExtendVoteHandler(dkgHandler.ExtendVoteHandler())
	app.SetVerifyVoteExtensionHandler(dkgHandler.VerifyVoteExtensionHandler())
	// The shield handlers inject/validate the DKG pseudo-tx at position 0 and
	// delegate the rest of the block (byte and block-gas limits) to the SDK's
	// default proposal handler.
	defaultProposals := baseapp.NewDefaultProposalHandler(app.Mempool(), app.BaseApp)
	app.SetPrepareProposal(shieldabci.PrepareProposalHandler(app.ShieldKeeper, defaultProposals.PrepareProposalHandler()))
	app.SetProcessProposal(shieldabci.ProcessProposalHandler(app.ShieldKeeper, defaultProposals.ProcessProposalHandler()))

	// Custom PreBlocker: process DKG vote extension injections (tx[0] with magic
	// prefix), then run module-level PreBlockers. The injection stays in
	// req.Txs (CometBFT needs one result per tx) and fails decoding in normal
	// delivery as a no-op failed tx.
	app.SetPreBlocker(func(ctx sdk.Context, req *abci.RequestFinalizeBlock) (*sdk.ResponsePreBlock, error) {
		shieldabci.ProcessDKGInjection(ctx, app.ShieldKeeper, req)
		return app.ModuleManager.PreBlock(ctx)
	})

	// -------------------------------------------------------------------------

	// register legacy modules
	if err := app.registerIBCModules(appOpts); err != nil {
		panic(err)
	}

	// Wire the IBC keeper into Federation now that registerIBCModules has
	// constructed app.IBCKeeper. Federation's SendFederationPacket relies on
	// this to actually emit IBC send_packet events; without this call the
	// keeper silently no-ops every packet send and Hermes has nothing to
	// relay (see test/federation/multichain/test_crosschain_content.sh
	// "Silent SendPacket regression"). Closure form is required because
	// IBCKeeper is constructed AFTER depinject runs (the federation keeper
	// stores the closure during construction and dereferences it lazily).
	app.FederationKeeper.SetIBCKeeperFn(func() *ibckeeper.Keeper { return app.IBCKeeper })

	/****  Module Options ****/

	// create the simulation manager and define the order of the modules for deterministic simulations
	overrideModules := map[string]module.AppModuleSimulation{
		authtypes.ModuleName: auth.NewAppModule(app.appCodec, app.AuthKeeper, authsims.RandomGenesisAccounts, nil),
		"gnovm":              gnovmSimOverride{}, // upstream SimulateMsgRun returns fatal error; disable until fixed
	}
	app.sm = module.NewSimulationManagerFromAppModules(app.ModuleManager.Modules, overrideModules)

	app.sm.RegisterStoreDecoders()

	// A custom InitChainer sets if extra pre-init-genesis logic is required.
	// This is necessary for manually registered modules that do not support app wiring.
	// Manually set the module version map as shown below.
	// The upgrade module will automatically handle de-duplication of the module version map.
	app.SetInitChainer(func(ctx sdk.Context, req *abci.RequestInitChain) (*abci.ResponseInitChain, error) {
		// Identity sentinel-rewrite. Substitutes %BOND_DENOM% / %DREAM_DENOM%
		// throughout app_state with the chain's chosen denoms BEFORE any
		// module's InitGenesis runs. See docs/x-identity-spec.md §7.3.
		rewritten, resolved, err := identitygenesisinit.RewriteSentinels(app.AppCodec(), req.AppStateBytes)
		if err != nil {
			panic(fmt.Sprintf("identity sentinel rewrite failed: %v", err))
		}
		req.AppStateBytes = rewritten
		app.Logger().Info("identity sentinel rewrite complete",
			"bond_denom", resolved.BondDenom,
			"dream_denom", resolved.DreamDenom)

		if err := app.UpgradeKeeper.SetModuleVersionMap(ctx, app.ModuleManager.GetVersionMap()); err != nil {
			return nil, err
		}
		return app.App.InitChainer(ctx, req)
	})

	app.registerUpgrades()

	if err := app.Load(loadLatest); err != nil {
		panic(err)
	}

	return app
}

// GetSubspace returns a param subspace for a given module name.
func (app *App) GetSubspace(moduleName string) paramstypes.Subspace {
	subspace, _ := app.ParamsKeeper.GetSubspace(moduleName)
	return subspace
}

// LegacyAmino returns App's amino codec.
func (app *App) LegacyAmino() *codec.LegacyAmino {
	return app.legacyAmino
}

// AppCodec returns App's app codec.
func (app *App) AppCodec() codec.Codec {
	return app.appCodec
}

// InterfaceRegistry returns App's InterfaceRegistry.
func (app *App) InterfaceRegistry() codectypes.InterfaceRegistry {
	return app.interfaceRegistry
}

// TxConfig returns App's TxConfig
func (app *App) TxConfig() client.TxConfig {
	return app.txConfig
}

// GetKey returns the KVStoreKey for the provided store key.
func (app *App) GetKey(storeKey string) *storetypes.KVStoreKey {
	kvStoreKey, ok := app.UnsafeFindStoreKey(storeKey).(*storetypes.KVStoreKey)
	if !ok {
		return nil
	}
	return kvStoreKey
}

// SimulationManager implements the SimulationApp interface
func (app *App) SimulationManager() *module.SimulationManager {
	return app.sm
}

// RegisterAPIRoutes registers all application module routes with the provided
// API server.
func (app *App) RegisterAPIRoutes(apiSvr *api.Server, apiConfig config.APIConfig) {
	// Kept deliberately even though installGatewayFix discards the mux this
	// populates: it is the SDK's own hook, and cheap insurance if a future
	// version does more here than register gateway routes.
	app.App.RegisterAPIRoutes(apiSvr, apiConfig)

	// Rebuild the gateway mux on one we control, so the block-endpoint
	// pre-intercept middleware and our own marshaler options can be installed
	// — grpc-gateway v1 is first-registered-wins, so the SDK's mux cannot be
	// amended in place. Codec safety comes from clientCtx itself; see
	// gateway_fix.go.
	installGatewayFix(apiSvr, app.ModuleManager, app.Logger())

	// register swagger API in app.go so that other applications can override easily.
	// A swagger failure only loses the docs page; it must not take the node
	// down, so it is logged instead of panicking.
	if err := server.RegisterSwaggerAPI(apiSvr.ClientCtx, apiSvr.Router, apiConfig.Swagger); err != nil {
		app.Logger().Error("failed to register swagger API", "err", err)
	}

	// register app's OpenAPI routes.
	docs.RegisterOpenAPIService(Name, apiSvr.Router)
}

// GetMaccPerms returns a copy of the module account permissions
//
// NOTE: This is solely to be used for testing purposes.
func GetMaccPerms() map[string][]string {
	dup := make(map[string][]string)
	for _, perms := range moduleAccPerms {
		dup[perms.GetAccount()] = perms.GetPermissions()
	}

	return dup
}

// BlockedAddresses returns all the app's blocked account addresses.
func BlockedAddresses() map[string]bool {
	result := make(map[string]bool)

	if len(blockAccAddrs) > 0 {
		for _, addr := range blockAccAddrs {
			result[addr] = true
		}
	} else {
		for addr := range GetMaccPerms() {
			result[addr] = true
		}
	}

	return result
}
