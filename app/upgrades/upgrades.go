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
	// Not yet applied by any network, so later consensus changes of the
	// same release fold in here.
	{
		Name:    "forum-category-index",
		Handler: RunMigrations,
	},
}
