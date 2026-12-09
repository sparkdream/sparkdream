package commons

import (
	"context"
	"encoding/json"
	"fmt"

	"cosmossdk.io/core/appmodule"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	"github.com/grpc-ecosystem/grpc-gateway/runtime"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"

	"sparkdream/x/commons/client/cli"
	"sparkdream/x/commons/keeper"
	"sparkdream/x/commons/types"
)

var (
	_ module.AppModuleBasic = (*AppModule)(nil)
	_ module.AppModule      = (*AppModule)(nil)
	_ module.HasGenesis     = (*AppModule)(nil)

	_ appmodule.AppModule       = (*AppModule)(nil)
	_ appmodule.HasBeginBlocker = (*AppModule)(nil)
	_ appmodule.HasEndBlocker   = (*AppModule)(nil)
)

// AppModule implements the AppModule interface that defines the inter-dependent methods that modules need to implement
type AppModule struct {
	cdc        codec.Codec
	keeper     keeper.Keeper
	authKeeper types.AuthKeeper
	bankKeeper types.BankKeeper
}

func NewAppModule(
	cdc codec.Codec,
	keeper keeper.Keeper,
	authKeeper types.AuthKeeper,
	bankKeeper types.BankKeeper,
) AppModule {
	return AppModule{
		cdc:        cdc,
		keeper:     keeper,
		authKeeper: authKeeper,
		bankKeeper: bankKeeper,
	}
}

// IsAppModule implements the appmodule.AppModule interface.
func (AppModule) IsAppModule() {}

// Name returns the name of the module as a string.
func (AppModule) Name() string {
	return types.ModuleName
}

// RegisterLegacyAminoCodec registers the amino codec
func (AppModule) RegisterLegacyAminoCodec(*codec.LegacyAmino) {}

// RegisterGRPCGatewayRoutes registers the gRPC Gateway routes for the module.
func (AppModule) RegisterGRPCGatewayRoutes(clientCtx client.Context, mux *runtime.ServeMux) {
	if err := types.RegisterQueryHandlerClient(clientCtx.CmdContext, mux, types.NewQueryClient(clientCtx)); err != nil {
		panic(err)
	}
}

// RegisterInterfaces registers a module's interface types and their concrete implementations as proto.Message.
func (AppModule) RegisterInterfaces(registrar codectypes.InterfaceRegistry) {
	types.RegisterInterfaces(registrar)
}

// RegisterServices registers a gRPC query service to respond to the module-specific gRPC queries
func (am AppModule) RegisterServices(registrar grpc.ServiceRegistrar) error {
	types.RegisterMsgServer(registrar, keeper.NewMsgServerImpl(am.keeper))
	types.RegisterQueryServer(registrar, keeper.NewQueryServerImpl(am.keeper))

	if cfg, ok := registrar.(module.Configurator); ok {
		// v2 -> v3: the x/storage council messages for the Commons Council
		// and its Operations Committee.
		if err := cfg.RegisterMigration(types.ModuleName, 2, func(ctx sdk.Context) error {
			return am.keeper.MigrateV2ToV3(ctx)
		}); err != nil {
			return err
		}
		// v3 -> v4: the treasury staking messages for the councils and
		// their Operations Committees.
		if err := cfg.RegisterMigration(types.ModuleName, 3, func(ctx sdk.Context) error {
			return am.keeper.MigrateV3ToV4(ctx)
		}); err != nil {
			return err
		}
		// v4 -> v5: the controller messages for the Technical and Ecosystem
		// Operations Committees and their councils (x/service reports and
		// jury verdicts; for the Technical committee, x/storage operators
		// and prices too), the x/rep sponsorship messages for every
		// body with a treasury, and the project approval message for the
		// three councils.
		if err := cfg.RegisterMigration(types.ModuleName, 4, func(ctx sdk.Context) error {
			return am.keeper.MigrateV4ToV5(ctx)
		}); err != nil {
			return err
		}
		// v5 -> v6: the three councils get the x/rep project management
		// messages their Operations Committees hold, and all six bodies
		// may name admins for a project whose creator is no longer an
		// active member. It also takes away two entries their holders
		// cannot use (keeper.UnusableGrants), and takes the messages this
		// release removed from the chain out of stored proposals, closing
		// the ones still open.
		if err := cfg.RegisterMigration(types.ModuleName, 5, func(ctx sdk.Context) error {
			return am.keeper.MigrateV5ToV6(ctx)
		}); err != nil {
			return err
		}
		// v6 -> v7: x/artifact has no moderation any more, so the two
		// messages that hid content and lifted a hide leave every stored
		// allowlist (keeper.RetiredArtifactModerationMsgs).
		if err := cfg.RegisterMigration(types.ModuleName, 6, func(ctx sdk.Context) error {
			return am.keeper.MigrateV6ToV7(ctx)
		}); err != nil {
			return err
		}
	}

	return nil
}

// DefaultGenesis returns a default GenesisState for the module, marshalled to json.RawMessage.
func (am AppModule) DefaultGenesis(codec.JSONCodec) json.RawMessage {
	return am.cdc.MustMarshalJSON(types.DefaultGenesis())
}

// ValidateGenesis used to validate the GenesisState, given in its json.RawMessage form.
func (am AppModule) ValidateGenesis(_ codec.JSONCodec, _ client.TxEncodingConfig, bz json.RawMessage) error {
	var genState types.GenesisState
	if err := am.cdc.UnmarshalJSON(bz, &genState); err != nil {
		return fmt.Errorf("failed to unmarshal %s genesis state: %w", types.ModuleName, err)
	}

	return genState.Validate()
}

// InitGenesis performs the module's genesis initialization.
func (am AppModule) InitGenesis(ctx sdk.Context, _ codec.JSONCodec, gs json.RawMessage) {
	var genState types.GenesisState
	if err := am.cdc.UnmarshalJSON(gs, &genState); err != nil {
		panic(fmt.Errorf("failed to unmarshal %s genesis state: %w", types.ModuleName, err))
	}

	if err := am.keeper.InitGenesis(ctx, genState); err != nil {
		panic(fmt.Errorf("failed to initialize %s genesis state: %w", types.ModuleName, err))
	}
}

// ExportGenesis returns the module's exported genesis state as raw JSON bytes.
func (am AppModule) ExportGenesis(ctx sdk.Context, _ codec.JSONCodec) json.RawMessage {
	genState, err := am.keeper.ExportGenesis(ctx)
	if err != nil {
		panic(fmt.Errorf("failed to export %s genesis state: %w", types.ModuleName, err))
	}

	bz, err := am.cdc.MarshalJSON(genState)
	if err != nil {
		panic(fmt.Errorf("failed to marshal %s genesis state: %w", types.ModuleName, err))
	}

	return bz
}

// RegisterInvariants registers the commons invariants (run by app's
// TestInvariants; x/crisis is not wired on chain).
func (am AppModule) RegisterInvariants(ir sdk.InvariantRegistry) {
	keeper.RegisterInvariants(ir, am.keeper)
}

// ConsensusVersion is a sequence number for state-breaking change of the module.
func (AppModule) ConsensusVersion() uint64 { return 7 }

// BeginBlock contains the logic that is automatically triggered at the beginning of each block.
func (am AppModule) BeginBlock(_ context.Context) error {
	return nil
}

// EndBlock contains the logic that is automatically triggered at the end of each block.
func (am AppModule) EndBlock(ctx context.Context) error {
	if err := am.keeper.EndBlockProposals(ctx); err != nil {
		return err
	}
	if err := am.keeper.EndBlockPolls(ctx); err != nil {
		return err
	}
	if err := am.keeper.EndBlockTreasuryWindDowns(ctx); err != nil {
		return err
	}
	// Confidence-vote recurrence (elastic tenure, x/futarchy).
	return EndBlocker(ctx, am.keeper)
}

// GetTxCmd returns custom transaction commands that can't be handled by autocli
// (e.g., submit-proposal which takes a JSON file with Any-typed messages).
func (AppModule) GetTxCmd() *cobra.Command {
	return cli.GetTxCmd()
}
