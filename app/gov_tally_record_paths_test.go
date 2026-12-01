package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/baseapp"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/cosmos/cosmos-sdk/x/gov"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	commonstypes "sparkdream/x/commons/types"
	reptypes "sparkdream/x/rep/types"
)

func govProposer(t *testing.T, app *App, ctx sdk.Context) sdk.AccAddress {
	t.Helper()
	vals, err := app.StakingKeeper.GetBondedValidatorsByPower(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, vals)
	valAddr, err := sdk.ValAddressFromBech32(vals[0].GetOperator())
	require.NoError(t, err)
	return sdk.AccAddress(valAddr)
}

// The params a parameter update would have replaced are recorded whether or
// not the proposal passes: a proposal nobody votes on is rejected, changes
// nothing, and still leaves its record.
func TestGovTallyRecord_RejectedProposal(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)
	proposer := govProposer(t, app, ctx)
	govAddr := authtypes.NewModuleAddress(govtypes.ModuleName).String()

	repBefore, err := app.RepKeeper.Params.Get(ctx)
	require.NoError(t, err)
	repAfter := repBefore
	repAfter.CouncilMigrationDelay = repBefore.CouncilMigrationDelay + 3600

	proposal, err := app.GovKeeper.SubmitProposal(ctx,
		[]sdk.Msg{&reptypes.MsgUpdateParams{Authority: govAddr, Params: repAfter}},
		"", "record", "rejected, still recorded", proposer, false)
	require.NoError(t, err)
	require.NoError(t, app.GovKeeper.ActivateVotingPeriod(ctx, proposal))
	proposal, err = app.GovKeeper.Proposals.Get(ctx, proposal.Id)
	require.NoError(t, err)

	end := ctx.WithBlockTime(proposal.VotingEndTime.Add(time.Second)).WithBlockHeight(ctx.BlockHeight() + 50)
	require.NoError(t, gov.EndBlocker(end, app.GovKeeper))

	proposal, err = app.GovKeeper.Proposals.Get(end, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, govv1.StatusRejected, proposal.Status)
	repNow, err := app.RepKeeper.Params.Get(end)
	require.NoError(t, err)
	require.Equal(t, repBefore.CouncilMigrationDelay, repNow.CouncilMigrationDelay)

	record, err := app.CommonsKeeper.GovTallyRecords.Get(end, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, end.BlockHeight(), record.Height)
	require.Len(t, record.ReplacedParams, 1)
	require.Equal(t, uint32(0), record.ReplacedParams[0].MessageIndex)
	var prev reptypes.MsgUpdateParams
	require.NoError(t, app.AppCodec().Unmarshal(record.ReplacedParams[0].Previous.Value, &prev))
	require.True(t, repBefore.Equal(prev.Params))
}

type failingTallyStore struct {
	err      error
	panic    bool
	calls    int
	replaced int
}

func (s *failingTallyStore) SetGovTallyRecord(ctx context.Context, record commonstypes.GovTallyRecord) error {
	return s.write()
}

func (s *failingTallyStore) ReplaceGovTallyRecord(ctx context.Context, record commonstypes.GovTallyRecord) error {
	s.replaced++
	return s.write()
}

func (s *failingTallyStore) write() error {
	s.calls++
	if s.panic {
		panic("store exploded")
	}
	return s.err
}

type fixedBonded struct{ err error }

func (b fixedBonded) TotalBondedTokens(context.Context) (math.Int, error) {
	return math.NewInt(1_000_000), b.err
}

// Recording never decides a vote: when the record cannot be built or stored
// (an error, a panic), the wrapped tally still runs and its answer is
// returned untouched.
func TestRecordingTally_FailureNeverReachesTheTally(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)
	ended := ctx.BlockTime().Add(-time.Second)
	proposal := govv1.Proposal{Id: 77, VotingEndTime: &ended}

	wantPower := math.LegacyNewDec(42)
	wantResults := map[govv1.VoteOption]math.LegacyDec{govv1.OptionYes: math.LegacyNewDec(42)}
	inner := func(context.Context, govkeeper.Keeper, govv1.Proposal, map[string]govv1.ValidatorGovInfo) (math.LegacyDec, map[govv1.VoteOption]math.LegacyDec, error) {
		return wantPower, wantResults, nil
	}

	for name, tc := range map[string]struct {
		store   *failingTallyStore
		staking fixedBonded
		stored  int
	}{
		"store error":    {store: &failingTallyStore{err: errors.New("disk full")}, stored: 1},
		"store panic":    {store: &failingTallyStore{panic: true}, stored: 1},
		"staking error":  {store: &failingTallyStore{}, staking: fixedBonded{err: errors.New("no stake")}, stored: 0},
		"nothing failed": {store: &failingTallyStore{}, stored: 1},
	} {
		t.Run(name, func(t *testing.T) {
			tally := NewRecordingTally(inner,
				func() GovTallyRecordStore { return tc.store },
				func() TotalBondedSource { return tc.staking },
				app.GRPCQueryRouter,
			)
			var power math.LegacyDec
			var results map[govv1.VoteOption]math.LegacyDec
			var err error
			require.NotPanics(t, func() { power, results, err = tally(ctx, *app.GovKeeper, proposal, nil) })
			require.NoError(t, err)
			require.Equal(t, wantPower, power)
			require.Equal(t, wantResults, results)
			require.Equal(t, tc.stored, tc.store.calls)
		})
	}

	// While voting is open (or was never opened) the store is not reached.
	open := ctx.BlockTime().Add(time.Hour)
	for _, p := range []govv1.Proposal{{Id: 78, VotingEndTime: &open}, {Id: 79}} {
		store := &failingTallyStore{}
		tally := NewRecordingTally(inner,
			func() GovTallyRecordStore { return store },
			func() TotalBondedSource { return fixedBonded{} },
			app.GRPCQueryRouter,
		)
		_, _, err := tally(ctx, *app.GovKeeper, p, nil)
		require.NoError(t, err)
		require.Zero(t, store.calls)
	}
}

// lastBytesField reads one length-delimited field out of an encoded message:
// the last occurrence wins, other fields are skipped whatever their type, an
// absent field is nil and a truncated message is an error.
func TestLastBytesField(t *testing.T) {
	var bz []byte
	bz = protowire.AppendTag(bz, 1, protowire.VarintType)
	bz = protowire.AppendVarint(bz, 7)
	bz = protowire.AppendTag(bz, 2, protowire.BytesType)
	bz = protowire.AppendBytes(bz, []byte("first"))
	bz = protowire.AppendTag(bz, 3, protowire.Fixed64Type)
	bz = protowire.AppendFixed64(bz, 9)
	bz = protowire.AppendTag(bz, 2, protowire.BytesType)
	bz = protowire.AppendBytes(bz, []byte("last"))

	got, err := lastBytesField(bz, 2)
	require.NoError(t, err)
	require.Equal(t, []byte("last"), got)

	got, err = lastBytesField(bz, 5)
	require.NoError(t, err)
	require.Nil(t, got)

	// Field 1 exists, but not as a length-delimited field.
	got, err = lastBytesField(bz, 1)
	require.NoError(t, err)
	require.Nil(t, got)

	got, err = lastBytesField(nil, 2)
	require.NoError(t, err)
	require.Nil(t, got)

	_, err = lastBytesField(bz[:len(bz)-2], 2)
	require.Error(t, err)
	_, err = lastBytesField([]byte{0xff}, 2)
	require.Error(t, err)
}

// An expedited proposal that passes is recorded with the expedited threshold
// it was held to.
func TestGovTallyRecord_ExpeditedThreshold(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)
	proposer := govProposer(t, app, ctx)
	govParams, err := app.GovKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.NotEqual(t, govParams.Threshold, govParams.ExpeditedThreshold)

	proposal, err := app.GovKeeper.SubmitProposal(ctx, nil, "meta", "record", "expedited", proposer, true)
	require.NoError(t, err)
	require.NoError(t, app.GovKeeper.ActivateVotingPeriod(ctx, proposal))
	require.NoError(t, app.GovKeeper.AddVote(ctx, proposal.Id, proposer, govv1.NewNonSplitVoteOption(govv1.OptionYes), ""))
	proposal, err = app.GovKeeper.Proposals.Get(ctx, proposal.Id)
	require.NoError(t, err)

	end := ctx.WithBlockTime(proposal.VotingEndTime.Add(time.Second)).WithBlockHeight(ctx.BlockHeight() + 10)
	require.NoError(t, gov.EndBlocker(end, app.GovKeeper))
	proposal, err = app.GovKeeper.Proposals.Get(end, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, govv1.StatusPassed, proposal.Status, proposal.FailedReason)

	record, err := app.CommonsKeeper.GovTallyRecords.Get(end, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, govParams.ExpeditedThreshold, record.Threshold)
	require.Equal(t, govParams.Quorum, record.Quorum)
	require.Empty(t, record.ReplacedParams, "no parameter update, nothing replaced")
}

// An expedited proposal that fails is converted to a regular one and tallied
// again at the regular deadline. Its record is that of the tally that
// concluded it: the regular threshold, and the stake, height and replaced
// params of the second tally, not those of the expedited round.
func TestGovTallyRecord_ConvertedExpeditedKeepsFinalTally(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)
	proposer := govProposer(t, app, ctx)
	govAddr := authtypes.NewModuleAddress(govtypes.ModuleName).String()
	govParams, err := app.GovKeeper.Params.Get(ctx)
	require.NoError(t, err)

	repAtSubmit, err := app.RepKeeper.Params.Get(ctx)
	require.NoError(t, err)
	proposed := repAtSubmit
	proposed.CouncilMigrationDelay = repAtSubmit.CouncilMigrationDelay + 3600

	// Nobody votes: the expedited round fails, and so does the regular one.
	proposal, err := app.GovKeeper.SubmitProposal(ctx,
		[]sdk.Msg{&reptypes.MsgUpdateParams{Authority: govAddr, Params: proposed}},
		"", "record", "expedited, then regular", proposer, true)
	require.NoError(t, err)
	require.NoError(t, app.GovKeeper.ActivateVotingPeriod(ctx, proposal))
	proposal, err = app.GovKeeper.Proposals.Get(ctx, proposal.Id)
	require.NoError(t, err)

	first := ctx.WithBlockTime(proposal.VotingEndTime.Add(time.Second)).WithBlockHeight(ctx.BlockHeight() + 10)
	require.NoError(t, gov.EndBlocker(first, app.GovKeeper))
	proposal, err = app.GovKeeper.Proposals.Get(first, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, govv1.StatusVotingPeriod, proposal.Status)
	require.False(t, proposal.Expedited, "converted to a regular proposal")

	// Until the regular deadline the record is the expedited round's.
	record, err := app.CommonsKeeper.GovTallyRecords.Get(first, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, govParams.ExpeditedThreshold, record.Threshold)
	require.Equal(t, first.BlockHeight(), record.Height)

	// The params move between the two tallies.
	repBetween := repAtSubmit
	repBetween.CouncilMigrationDelay = repAtSubmit.CouncilMigrationDelay + 7200
	require.NoError(t, app.RepKeeper.Params.Set(first, repBetween))

	second := first.WithBlockTime(proposal.VotingEndTime.Add(time.Second)).WithBlockHeight(first.BlockHeight() + 500)
	require.NoError(t, gov.EndBlocker(second, app.GovKeeper))
	proposal, err = app.GovKeeper.Proposals.Get(second, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, govv1.StatusRejected, proposal.Status)

	record, err = app.CommonsKeeper.GovTallyRecords.Get(second, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, govParams.Threshold, record.Threshold, "the regular threshold decided it")
	require.Equal(t, second.BlockHeight(), record.Height)
	require.Len(t, record.ReplacedParams, 1)
	var prev reptypes.MsgUpdateParams
	require.NoError(t, app.AppCodec().Unmarshal(record.ReplacedParams[0].Previous.Value, &prev))
	require.Equal(t, repBetween.CouncilMigrationDelay, prev.Params.CouncilMigrationDelay,
		"the params the proposal would have replaced at its final tally")
}

// An expedited tally only ever writes the first record of a proposal; the
// tally of a proposal that is not expedited replaces.
func TestRecordingTally_ExpeditedSetsRegularReplaces(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)
	ended := ctx.BlockTime().Add(-time.Second)
	inner := func(context.Context, govkeeper.Keeper, govv1.Proposal, map[string]govv1.ValidatorGovInfo) (math.LegacyDec, map[govv1.VoteOption]math.LegacyDec, error) {
		return math.LegacyZeroDec(), nil, nil
	}
	for _, expedited := range []bool{true, false} {
		store := &failingTallyStore{}
		tally := NewRecordingTally(inner,
			func() GovTallyRecordStore { return store },
			func() TotalBondedSource { return fixedBonded{} },
			app.GRPCQueryRouter,
		)
		_, _, err := tally(ctx, *app.GovKeeper, govv1.Proposal{Id: 80, VotingEndTime: &ended, Expedited: expedited}, nil)
		require.NoError(t, err)
		require.Equal(t, 1, store.calls)
		if expedited {
			require.Zero(t, store.replaced)
		} else {
			require.Equal(t, 1, store.replaced)
		}
	}
}

// A tally that fails leaves no record: x/gov aborts the block on that error,
// and a direct caller gets the error back with nothing written.
func TestRecordingTally_FailedTallyWritesNothing(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)
	ended := ctx.BlockTime().Add(-time.Second)
	tallyErr := errors.New("tally failed")
	inner := func(context.Context, govkeeper.Keeper, govv1.Proposal, map[string]govv1.ValidatorGovInfo) (math.LegacyDec, map[govv1.VoteOption]math.LegacyDec, error) {
		return math.LegacyDec{}, nil, tallyErr
	}
	store := &failingTallyStore{}
	tally := NewRecordingTally(inner,
		func() GovTallyRecordStore { return store },
		func() TotalBondedSource { return fixedBonded{} },
		app.GRPCQueryRouter,
	)
	_, _, err := tally(ctx, *app.GovKeeper, govv1.Proposal{Id: 81, VotingEndTime: &ended}, nil)
	require.ErrorIs(t, err, tallyErr)
	require.Zero(t, store.calls)
}

// panickingGovQuery answers x/gov's Params query with a panic.
type panickingGovQuery struct{ govv1.UnimplementedQueryServer }

func (*panickingGovQuery) Params(context.Context, *govv1.QueryParamsRequest) (*govv1.QueryParamsResponse, error) {
	panic("params query exploded")
}

// A module whose Params query cannot be reached, or panics, costs its own
// replaced_params entry; the record keeps the stake and the thresholds.
func TestGovTallyRecord_UnreadableParamsCostOnlyTheirEntry(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)
	govAddr := authtypes.NewModuleAddress(govtypes.ModuleName).String()
	govParams, err := app.GovKeeper.Params.Get(ctx)
	require.NoError(t, err)
	update, err := codectypes.NewAnyWithValue(&govv1.MsgUpdateParams{Authority: govAddr, Params: govParams})
	require.NoError(t, err)
	proposal := govv1.Proposal{Id: 82, Messages: []*codectypes.Any{update}}

	panicking := baseapp.NewGRPCQueryRouter()
	panicking.SetInterfaceRegistry(app.InterfaceRegistry())
	govv1.RegisterQueryServer(panicking, &panickingGovQuery{})

	for name, router := range map[string]*baseapp.GRPCQueryRouter{
		"no router":        nil,
		"panicking module": panicking,
	} {
		t.Run(name, func(t *testing.T) {
			record, err := buildGovTallyRecord(ctx, *app.GovKeeper, proposal, fixedBonded{}, router)
			require.NoError(t, err)
			require.Empty(t, record.ReplacedParams)
			require.Equal(t, math.NewInt(1_000_000), record.BondedTokens)
			require.Equal(t, govParams.Quorum, record.Quorum)
		})
	}

	_, err = previousParamsEntry(ctx, panicking, update)
	require.ErrorContains(t, err, "panic in Params query")

	// The same update is recorded when the module can be read.
	record, err := buildGovTallyRecord(ctx, *app.GovKeeper, proposal, fixedBonded{}, app.GRPCQueryRouter())
	require.NoError(t, err)
	require.Len(t, record.ReplacedParams, 1)
}
