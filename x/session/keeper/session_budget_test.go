package keeper_test

import (
	"errors"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	blogtypes "sparkdream/x/blog/types"
	commontypes "sparkdream/x/common/types"
	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/session/keeper"
	"sparkdream/x/session/types"
)

func TestSessionKeyBudgetValidationAndForbiddenReserveSpark(t *testing.T) {
	f := initFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)
	sdkCtx := sdk.UnwrapSDKContext(f.ctx)

	granter := testAddr("budget_granter", f.addressCodec)
	grantee := testAddr("budget_grantee", f.addressCodec)
	exp := sdkCtx.BlockTime().Add(24 * time.Hour)
	blogType := types.DefaultAllowedMsgTypes[0]

	// MsgReserveInitiativeSpark must be in ForbiddenAllowlistMsgs.
	reserveURL := sdk.MsgTypeURL(&reptypes.MsgReserveInitiativeSpark{})
	require.True(t, types.ForbiddenAllowlistMsgs[reserveURL],
		"MsgReserveInitiativeSpark must never be allowed in session keys")

	// Reject negative max_spark_per_exec.
	_, err := ms.CreateGrant(f.ctx, &types.MsgCreateGrant{
		Granter:   granter,
		Grantee:   grantee,
		ExpiresAt: exp,
		Payload: &types.MsgCreateGrant_SessionKey{
			SessionKey: &types.SessionKeyPayload{
				AllowedMsgTypes: []string{blogType},
				SpendLimit:      sdk.NewInt64Coin("uspark", 10_000_000),
				MaxExecCount:    10,
				MaxSparkPerExec: math.NewInt(-1),
			},
		},
	})
	require.ErrorIs(t, err, types.ErrInvalidPayload)

	// Reject max_spark_per_exec > max_spark_total.
	_, err = ms.CreateGrant(f.ctx, &types.MsgCreateGrant{
		Granter:   granter,
		Grantee:   grantee,
		ExpiresAt: exp,
		Payload: &types.MsgCreateGrant_SessionKey{
			SessionKey: &types.SessionKeyPayload{
				AllowedMsgTypes: []string{blogType},
				SpendLimit:      sdk.NewInt64Coin("uspark", 10_000_000),
				MaxExecCount:    10,
				MaxSparkPerExec: math.NewInt(100),
				MaxSparkTotal:   math.NewInt(50),
			},
		},
	})
	require.ErrorIs(t, err, types.ErrInvalidPayload)

	// Valid Layer 3 per-session SPARK & DREAM budget caps succeed; cumulative
	// spent counters live in stored-only SessionBudgetUsage (not signed payload).
	resp, err := ms.CreateGrant(f.ctx, &types.MsgCreateGrant{
		Granter:   granter,
		Grantee:   grantee,
		ExpiresAt: exp,
		Payload: &types.MsgCreateGrant_SessionKey{
			SessionKey: &types.SessionKeyPayload{
				AllowedMsgTypes: []string{blogType},
				SpendLimit:      sdk.NewInt64Coin("uspark", 10_000_000),
				MaxExecCount:    10,
				MaxSparkPerExec: math.NewInt(50_000_000),
				MaxSparkTotal:   math.NewInt(200_000_000),
				MaxDreamPerExec: math.NewInt(100_000_000),
				MaxDreamTotal:   math.NewInt(500_000_000),
			},
		},
	})
	require.NoError(t, err)
	grant, err := f.keeper.Grants.Get(f.ctx, resp.GrantId)
	require.NoError(t, err)
	sk := grant.GetSessionKey()
	require.NotNil(t, sk)
	require.Equal(t, math.NewInt(50_000_000), sk.MaxSparkPerExec)
	require.Equal(t, math.NewInt(200_000_000), sk.MaxSparkTotal)
	require.Equal(t, math.NewInt(100_000_000), sk.MaxDreamPerExec)
	require.Equal(t, math.NewInt(500_000_000), sk.MaxDreamTotal)
	hasUsage, err := f.keeper.SessionBudgetUsage.Has(f.ctx, resp.GrantId)
	require.NoError(t, err)
	require.False(t, hasUsage, "fresh grant must start with no stored budget usage")
}

// budgetRouter stands in for a value-committing module: every inner message
// debits spark and dream from the session budget the exec attached, as
// x/rep's MsgCreateInitiative and MsgStake do.
type budgetRouter struct{ spark, dream math.Int }

func (r budgetRouter) Handler(sdk.Msg) baseAppMsgServiceHandler { return r.handle }
func (r budgetRouter) HandlerByTypeURL(string) baseAppMsgServiceHandler {
	return r.handle
}
func (r budgetRouter) handle(ctx sdk.Context, _ sdk.Msg) (*sdk.Result, error) {
	consumer := commontypes.SessionBudgetFromContext(ctx)
	if consumer == nil {
		return nil, errors.New("no session budget in the inner context")
	}
	if err := consumer.ConsumeSpark(r.spark); err != nil {
		return nil, err
	}
	if err := consumer.ConsumeDream(r.dream); err != nil {
		return nil, err
	}
	return &sdk.Result{}, nil
}

// The per-exec ceiling bounds what all inner messages of one MsgExecSession
// debit together, and the total ceiling bounds stored usage plus that sum.
func TestSessionBudgetPerExecBoundsWholeExec(t *testing.T) {
	type caps struct{ sparkPerExec, sparkTotal, dreamPerExec, dreamTotal int64 }
	tests := []struct {
		name string
		caps caps
		// prior is usage stored by earlier execs.
		priorSpark, priorDream int64
		// each inner message debits perMsgSpark and perMsgDream.
		msgs                     int
		perMsgSpark, perMsgDream int64
		wantErr                  bool
		wantSpark, wantDream     int64 // stored usage afterwards
	}{
		{
			name: "ten inner messages cannot exceed one SPARK per-exec ceiling",
			caps: caps{sparkPerExec: 50, sparkTotal: 1000},
			msgs: 10, perMsgSpark: 50,
			wantErr: true,
		},
		{
			name: "ten inner messages cannot exceed one DREAM per-exec ceiling",
			caps: caps{dreamPerExec: 100, dreamTotal: 5000},
			msgs: 10, perMsgDream: 100,
			wantErr: true,
		},
		{
			name: "two messages each under the ceiling but over it together are refused",
			caps: caps{sparkPerExec: 50},
			msgs: 2, perMsgSpark: 30,
			wantErr: true,
		},
		{
			name: "ten messages summing to exactly the ceiling pass",
			caps: caps{sparkPerExec: 50, sparkTotal: 1000, dreamPerExec: 100, dreamTotal: 5000},
			msgs: 10, perMsgSpark: 5, perMsgDream: 10,
			wantSpark: 50, wantDream: 100,
		},
		{
			name: "one message over the ceiling is refused",
			caps: caps{dreamPerExec: 100},
			msgs: 1, perMsgDream: 101,
			wantErr: true,
		},
		{
			name:       "the per-exec ceiling is per exec: earlier usage does not count against it",
			caps:       caps{sparkPerExec: 50, sparkTotal: 1000},
			priorSpark: 400,
			msgs:       5, perMsgSpark: 10,
			wantSpark: 450,
		},
		{
			name:       "the total ceiling counts earlier usage",
			caps:       caps{sparkPerExec: 50, sparkTotal: 80},
			priorSpark: 50,
			msgs:       4, perMsgSpark: 10,
			wantErr:   true,
			wantSpark: 50,
		},
		{
			name: "no per-exec ceiling: only the total applies",
			caps: caps{dreamTotal: 500},
			msgs: 10, perMsgDream: 50,
			wantDream: 500,
		},
		{
			name: "no ceilings: nothing is refused and usage is still recorded",
			msgs: 10, perMsgSpark: 1000, perMsgDream: 1000,
			wantSpark: 10_000, wantDream: 10_000,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			ms := keeper.NewMsgServerImpl(f.keeper)
			f.keeper.SetRouter(budgetRouter{spark: math.NewInt(tc.perMsgSpark), dream: math.NewInt(tc.perMsgDream)})
			granter, grantee := testAddr("granter", f.addressCodec), testAddr("grantee", f.addressCodec)
			blogType := "/sparkdream.blog.v1.MsgCreatePost"
			createTestSessionWithExec(t, f, granter, grantee, []string{blogType},
				sdk.UnwrapSDKContext(f.ctx).BlockTime().Add(time.Hour), 0)
			id, err := f.keeper.SessionKeyByPair.Get(f.ctx, collections.Join(granter, grantee))
			require.NoError(t, err)
			g, err := f.keeper.Grants.Get(f.ctx, id)
			require.NoError(t, err)
			sk := g.GetSessionKey()
			sk.MaxSparkPerExec = math.NewInt(tc.caps.sparkPerExec)
			sk.MaxSparkTotal = math.NewInt(tc.caps.sparkTotal)
			sk.MaxDreamPerExec = math.NewInt(tc.caps.dreamPerExec)
			sk.MaxDreamTotal = math.NewInt(tc.caps.dreamTotal)
			require.NoError(t, f.keeper.Grants.Set(f.ctx, id, g))
			hadPrior := tc.priorSpark > 0 || tc.priorDream > 0
			if hadPrior {
				require.NoError(t, f.keeper.SessionBudgetUsage.Set(f.ctx, id, types.SessionBudgetUsageEntry{
					GrantId: id, SparkSpent: math.NewInt(tc.priorSpark), DreamSpent: math.NewInt(tc.priorDream),
				}))
			}

			post, err := codectypes.NewAnyWithValue(&blogtypes.MsgCreatePost{Creator: grantee})
			require.NoError(t, err)
			inner := make([]*codectypes.Any, tc.msgs)
			for i := range inner {
				inner[i] = post
			}
			_, err = ms.ExecSession(f.ctx, &types.MsgExecSession{Granter: granter, Grantee: grantee, Msgs: inner})
			if tc.wantErr {
				require.ErrorIs(t, err, types.ErrSessionBudgetExceeded)
			} else {
				require.NoError(t, err)
			}

			usage, err := f.keeper.SessionBudgetUsage.Get(f.ctx, id)
			if tc.wantErr && !hadPrior {
				// A refused exec stores nothing (the handler returned before
				// the usage write; on chain the whole tx is rolled back too).
				require.ErrorIs(t, err, collections.ErrNotFound)
				return
			}
			require.NoError(t, err)
			require.Equal(t, math.NewInt(tc.wantSpark).String(), usage.SparkSpent.String())
			require.Equal(t, math.NewInt(tc.wantDream).String(), usage.DreamSpent.String())
		})
	}
}

// A granter's key migration keeps the session key's cumulative value-budget
// usage: the grant is re-keyed under the same id, and the usage with it.
func TestSessionBudgetUsageSurvivesGranterMigration(t *testing.T) {
	tests := []struct {
		name string
		path reptypes.MigrationPath
		// wantKept: the grant survives (re-keyed) with its usage.
		wantKept bool
	}{
		{name: "KEY path re-keys the grant and carries the usage", path: reptypes.MigrationPath_MIGRATION_PATH_KEY, wantKept: true},
		{name: "RECOVERY path revokes the grant and its usage", path: reptypes.MigrationPath_MIGRATION_PATH_RECOVERY},
		{name: "COUNCIL path revokes the grant and its usage", path: reptypes.MigrationPath_MIGRATION_PATH_COUNCIL},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			ms := keeper.NewMsgServerImpl(f.keeper)
			oldAddr, newAddr := testAddr("old_member", f.addressCodec), testAddr("new_member", f.addressCodec)
			hot := testAddr("hot_key", f.addressCodec)
			oldAcc, err := f.addressCodec.StringToBytes(oldAddr)
			require.NoError(t, err)
			newAcc, err := f.addressCodec.StringToBytes(newAddr)
			require.NoError(t, err)

			blogType := "/sparkdream.blog.v1.MsgCreatePost"
			createTestSessionWithExec(t, f, oldAddr, hot, []string{blogType},
				sdk.UnwrapSDKContext(f.ctx).BlockTime().Add(time.Hour), 0)
			id, err := f.keeper.SessionKeyByPair.Get(f.ctx, collections.Join(oldAddr, hot))
			require.NoError(t, err)
			g, err := f.keeper.Grants.Get(f.ctx, id)
			require.NoError(t, err)
			sk := g.GetSessionKey()
			sk.MaxSparkPerExec = math.NewInt(50)
			sk.MaxSparkTotal = math.NewInt(100)
			sk.MaxDreamPerExec = math.NewInt(50)
			sk.MaxDreamTotal = math.NewInt(100)
			require.NoError(t, f.keeper.Grants.Set(f.ctx, id, g))
			used := types.SessionBudgetUsageEntry{GrantId: id, SparkSpent: math.NewInt(90), DreamSpent: math.NewInt(70)}
			require.NoError(t, f.keeper.SessionBudgetUsage.Set(f.ctx, id, used))

			hooks := keeper.NewMigrationHooks(&f.keeper)
			require.NoError(t, hooks.AfterMemberMigration(f.ctx, oldAcc, newAcc, tc.path))

			usage, err := f.keeper.SessionBudgetUsage.Get(f.ctx, id)
			if !tc.wantKept {
				require.ErrorIs(t, err, collections.ErrNotFound)
				_, err = f.keeper.Grants.Get(f.ctx, id)
				require.ErrorIs(t, err, collections.ErrNotFound)
				return
			}
			require.NoError(t, err)
			require.Equal(t, used, usage)
			moved, err := f.keeper.Grants.Get(f.ctx, id)
			require.NoError(t, err)
			require.Equal(t, newAddr, moved.Granter)

			// The carried usage still binds: 90 of 100 SPARK is spent, so an
			// exec that debits 20 is refused and one that debits 10 passes.
			post, err := codectypes.NewAnyWithValue(&blogtypes.MsgCreatePost{Creator: hot})
			require.NoError(t, err)
			exec := &types.MsgExecSession{Granter: newAddr, Grantee: hot, Msgs: []*codectypes.Any{post}}
			f.keeper.SetRouter(budgetRouter{spark: math.NewInt(20), dream: math.ZeroInt()})
			_, err = ms.ExecSession(f.ctx, exec)
			require.ErrorIs(t, err, types.ErrSessionBudgetExceeded)
			f.keeper.SetRouter(budgetRouter{spark: math.NewInt(10), dream: math.ZeroInt()})
			_, err = ms.ExecSession(f.ctx, exec)
			require.NoError(t, err)
			usage, err = f.keeper.SessionBudgetUsage.Get(f.ctx, id)
			require.NoError(t, err)
			require.Equal(t, "100", usage.SparkSpent.String())
			require.Equal(t, "70", usage.DreamSpent.String())
		})
	}
}
