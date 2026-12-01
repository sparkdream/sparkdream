package app

import (
	"strings"
	"testing"
	"time"

	"cosmossdk.io/collections"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/cosmos/cosmos-sdk/x/gov"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/require"

	commonstypes "sparkdream/x/commons/types"
	guardiantypes "sparkdream/x/guardian/types"
	reptypes "sparkdream/x/rep/types"
)

// A proposal that ends its voting period leaves a record of the bonded
// stake and thresholds it was measured against and of the params each of its
// parameter updates replaced, read before the proposal executes
// (gov_tally_record.go). Runs the real x/gov end blocker.
func TestGovTallyRecord(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)

	vals, err := app.StakingKeeper.GetBondedValidatorsByPower(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, vals)
	valAddr, err := sdk.ValAddressFromBech32(vals[0].GetOperator())
	require.NoError(t, err)
	operator := sdk.AccAddress(valAddr)
	govAddr := authtypes.NewModuleAddress(govtypes.ModuleName).String()

	// A direct update of a sparkdream module, and an update of an SDK module
	// routed through x/guardian.
	repBefore, err := app.RepKeeper.Params.Get(ctx)
	require.NoError(t, err)
	repAfter := repBefore
	repAfter.CouncilMigrationDelay = repBefore.CouncilMigrationDelay + 3600

	stakingBefore, err := app.StakingKeeper.GetParams(ctx)
	require.NoError(t, err)
	stakingAfter := stakingBefore
	stakingAfter.MaxEntries = stakingBefore.MaxEntries + 1
	inner, err := codectypes.NewAnyWithValue(&stakingtypes.MsgUpdateParams{Params: stakingAfter})
	require.NoError(t, err)

	msgs := []sdk.Msg{
		govv1.NewMsgVote(operator, 1, govv1.OptionYes, ""), // not a parameter update
		&reptypes.MsgUpdateParams{Authority: govAddr, Params: repAfter},
		&guardiantypes.MsgExec{Authority: govAddr, Inner: inner},
	}
	// The vote message is only there to occupy index 0; drop it if x/gov
	// refuses a non-authority signer.
	proposal, err := app.GovKeeper.SubmitProposal(ctx, msgs, "", "record", "leaves a tally record", operator, false)
	if err != nil {
		msgs = msgs[1:]
		proposal, err = app.GovKeeper.SubmitProposal(ctx, msgs, "", "record", "leaves a tally record", operator, false)
	}
	require.NoError(t, err)
	repIndex := uint32(len(msgs) - 2)
	require.NoError(t, app.GovKeeper.ActivateVotingPeriod(ctx, proposal))
	require.NoError(t, app.GovKeeper.AddVote(ctx, proposal.Id, operator, govv1.NewNonSplitVoteOption(govv1.OptionYes), ""))
	proposal, err = app.GovKeeper.Proposals.Get(ctx, proposal.Id)
	require.NoError(t, err)

	// The tally x/gov runs for its TallyResult query while voting is open
	// records nothing.
	queryCtx, _ := ctx.CacheContext()
	_, _, _, err = app.GovKeeper.Tally(queryCtx, proposal)
	require.NoError(t, err)
	_, err = app.CommonsKeeper.GovTallyRecords.Get(queryCtx, proposal.Id)
	require.ErrorIs(t, err, collections.ErrNotFound)

	govParams, err := app.GovKeeper.Params.Get(ctx)
	require.NoError(t, err)
	bonded, err := app.StakingKeeper.TotalBondedTokens(ctx)
	require.NoError(t, err)

	end := ctx.WithBlockTime(proposal.VotingEndTime.Add(time.Second)).WithBlockHeight(ctx.BlockHeight() + 100)
	require.NoError(t, gov.EndBlocker(end, app.GovKeeper))

	proposal, err = app.GovKeeper.Proposals.Get(end, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, govv1.StatusPassed, proposal.Status, proposal.FailedReason)
	// The proposal executed: the chain no longer holds the old values.
	repNow, err := app.RepKeeper.Params.Get(end)
	require.NoError(t, err)
	require.Equal(t, repAfter.CouncilMigrationDelay, repNow.CouncilMigrationDelay)
	stakingNow, err := app.StakingKeeper.GetParams(end)
	require.NoError(t, err)
	require.Equal(t, stakingAfter.MaxEntries, stakingNow.MaxEntries)

	record, err := app.CommonsKeeper.GovTallyRecords.Get(end, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, proposal.Id, record.ProposalId)
	require.Equal(t, end.BlockHeight(), record.Height)
	require.Equal(t, bonded, record.BondedTokens)
	require.Equal(t, govParams.Quorum, record.Quorum)
	require.Equal(t, govParams.Threshold, record.Threshold)
	require.Equal(t, govParams.VetoThreshold, record.VetoThreshold)

	require.Len(t, record.ReplacedParams, 2)
	rep, guardian := record.ReplacedParams[0], record.ReplacedParams[1]

	require.Equal(t, repIndex, rep.MessageIndex)
	require.Equal(t, sdk.MsgTypeURL(&reptypes.MsgUpdateParams{}), rep.Previous.TypeUrl)
	var repPrev reptypes.MsgUpdateParams
	require.NoError(t, app.AppCodec().Unmarshal(rep.Previous.Value, &repPrev))
	require.Equal(t, govAddr, repPrev.Authority)
	require.True(t, repBefore.Equal(repPrev.Params), "the record holds the params the proposal replaced")

	// The guardian-routed update is recorded as the inner message's type.
	require.Equal(t, repIndex+1, guardian.MessageIndex)
	require.Equal(t, sdk.MsgTypeURL(&stakingtypes.MsgUpdateParams{}), guardian.Previous.TypeUrl)
	var stakingPrev stakingtypes.MsgUpdateParams
	require.NoError(t, app.AppCodec().Unmarshal(guardian.Previous.Value, &stakingPrev))
	require.True(t, stakingBefore.Equal(stakingPrev.Params))

	// The record renders as JSON (what the REST gateway serves) with the
	// replaced params spelled out, and survives a genesis round trip.
	bz, err := app.AppCodec().MarshalJSON(&commonstypes.QueryGovTallyRecordResponse{Record: record})
	require.NoError(t, err)
	require.True(t, strings.Contains(string(bz), `"council_migration_delay"`), string(bz))
	// The shape clients read: the previous params sit under the same keys
	// as the proposal's own message.
	require.Contains(t, string(bz), `"previous":{"@type":"/sparkdream.rep.v1.MsgUpdateParams","authority":"`+govAddr+`","params":{`)
	require.Contains(t, string(bz), `"bonded_tokens":"`+bonded.String()+`"`)

	exported, err := app.CommonsKeeper.ExportGenesis(end)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	require.Len(t, exported.GovTallyRecords, 1)
	genBz, err := app.AppCodec().MarshalJSON(exported)
	require.NoError(t, err)
	var imported commonstypes.GenesisState
	require.NoError(t, app.AppCodec().UnmarshalJSON(genBz, &imported))
	require.Equal(t, record, imported.GovTallyRecords[0])

	// A record is written once: nothing replaces it afterwards.
	changed := record
	changed.Quorum = "0.9"
	require.NoError(t, app.CommonsKeeper.SetGovTallyRecord(end, changed))
	kept, err := app.CommonsKeeper.GovTallyRecords.Get(end, proposal.Id)
	require.NoError(t, err)
	require.Equal(t, record.Quorum, kept.Quorum)
}

// previousParamsMsg refuses what does not follow the params convention
// instead of guessing, and a refused entry never costs the record.
func TestPreviousParamsMsgRefusals(t *testing.T) {
	app, ctx := newAppFromDefaultGenesis(t)
	for _, typeURL := range []string{
		"/sparkdream.nosuchmodule.v1.MsgUpdateParams",
		// A real message type whose package has no params convention.
		"/cosmos.bank.v1beta1.MsgSend" + paramsUpdateSuffix,
	} {
		_, err := previousParamsMsg(ctx, app.GRPCQueryRouter(), &codectypes.Any{TypeUrl: typeURL})
		require.Error(t, err, typeURL)
	}
	// x/gov's own params follow the convention too.
	prev, err := previousParamsMsg(ctx, app.GRPCQueryRouter(), &codectypes.Any{TypeUrl: sdk.MsgTypeURL(&govv1.MsgUpdateParams{})})
	require.NoError(t, err)
	var govPrev govv1.MsgUpdateParams
	require.NoError(t, app.AppCodec().Unmarshal(prev.Value, &govPrev))
	govParams, err := app.GovKeeper.Params.Get(ctx)
	require.NoError(t, err)
	require.Equal(t, govParams.Quorum, govPrev.Params.Quorum)
	require.Nil(t, paramsUpdateIn(&codectypes.Any{TypeUrl: "/cosmos.bank.v1beta1.MsgSend"}))
	require.Nil(t, paramsUpdateIn(nil))
}
