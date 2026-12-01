package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"cosmossdk.io/math"
	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/cosmos/cosmos-sdk/baseapp"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	gogoproto "github.com/cosmos/gogoproto/proto"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/reflect/protoreflect"

	commontypes "sparkdream/x/common/types"
	commonstypes "sparkdream/x/commons/types"
	guardiantypes "sparkdream/x/guardian/types"
)

// GovTallyRecordStore is where tally records are kept (x/commons
// Keeper.SetGovTallyRecord and Keeper.ReplaceGovTallyRecord).
type GovTallyRecordStore interface {
	// SetGovTallyRecord keeps the first record of a proposal.
	SetGovTallyRecord(ctx context.Context, record commonstypes.GovTallyRecord) error
	// ReplaceGovTallyRecord stores the record over an earlier one.
	ReplaceGovTallyRecord(ctx context.Context, record commonstypes.GovTallyRecord) error
}

// TotalBondedSource is the slice of x/staking the record reads.
type TotalBondedSource interface {
	TotalBondedTokens(ctx context.Context) (math.Int, error)
}

// paramsUpdateSuffix ends the type URL of every module's parameter update.
const paramsUpdateSuffix = ".MsgUpdateParams"

// NewRecordingTally wraps the chain's x/gov tally so that every proposal
// leaves a GovTallyRecord behind when its voting period ends: the bonded
// stake and thresholds its votes were measured against, and the params each
// of its parameter updates replaced.
//
// x/gov keeps none of this. Once a proposal has concluded, its turnout can
// only be computed against today's bonded stake, and a parameter update only
// compared with today's params, so the page of an old proposal drifts away
// from what happened. The tally is the one place x/gov calls into the app
// after voting ends and before the proposal's messages run, which is the
// only moment the replaced params can still be read.
//
// Recording never decides a vote. It runs after the tally, only when the
// tally succeeded, in its own cached context behind a recover: on any error
// or panic nothing is written, the failure is logged, and the tally's answer
// is returned exactly as it would be without a record. The tally only counts
// votes (and deletes them), so the stake, thresholds and params the record
// reads are those in place before it ran.
func NewRecordingTally(
	tally govkeeper.CalculateVoteResultsAndVotingPowerFn,
	store func() GovTallyRecordStore,
	staking func() TotalBondedSource,
	queries func() *baseapp.GRPCQueryRouter,
) govkeeper.CalculateVoteResultsAndVotingPowerFn {
	return func(
		ctx context.Context,
		k govkeeper.Keeper,
		proposal govv1.Proposal,
		validators map[string]govv1.ValidatorGovInfo,
	) (math.LegacyDec, map[govv1.VoteOption]math.LegacyDec, error) {
		power, results, err := tally(ctx, k, proposal, validators)
		if err == nil {
			recordGovTally(ctx, k, proposal, store(), staking(), queries())
		}
		return power, results, err
	}
}

// recordGovTally writes the proposal's record, or nothing.
func recordGovTally(
	ctx context.Context,
	k govkeeper.Keeper,
	proposal govv1.Proposal,
	store GovTallyRecordStore,
	staking TotalBondedSource,
	queries *baseapp.GRPCQueryRouter,
) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// x/gov also runs the tally to answer the TallyResult query while voting
	// is open. Only the tally that ends the voting period is recorded.
	if proposal.VotingEndTime == nil || sdkCtx.BlockTime().Before(*proposal.VotingEndTime) {
		return
	}

	cacheCtx, write := sdkCtx.CacheContext()
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panic: %v", r)
			}
		}()
		record, err := buildGovTallyRecord(cacheCtx, k, proposal, staking, queries)
		if err != nil {
			return err
		}
		// An expedited proposal that fails this tally is converted to a
		// regular one and tallied again at the regular deadline. That second
		// tally is the one that concludes it, so the tally of a proposal
		// that is not expedited (always its last) replaces what an expedited
		// round left; an expedited tally only ever writes the first record.
		if proposal.Expedited {
			return store.SetGovTallyRecord(cacheCtx, record)
		}
		return store.ReplaceGovTallyRecord(cacheCtx, record)
	}()
	if err != nil {
		sdkCtx.Logger().Error("gov tally record not written", "proposal", proposal.Id, "err", err)
		return
	}
	write()
}

func buildGovTallyRecord(
	ctx sdk.Context,
	k govkeeper.Keeper,
	proposal govv1.Proposal,
	staking TotalBondedSource,
	queries *baseapp.GRPCQueryRouter,
) (commonstypes.GovTallyRecord, error) {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return commonstypes.GovTallyRecord{}, fmt.Errorf("reading gov params: %w", err)
	}
	bonded, err := staking.TotalBondedTokens(ctx)
	if err != nil {
		return commonstypes.GovTallyRecord{}, fmt.Errorf("reading bonded stake: %w", err)
	}
	// Same choice as x/gov's own tally.
	threshold := params.Threshold
	if proposal.Expedited {
		threshold = params.GetExpeditedThreshold()
	}

	record := commonstypes.GovTallyRecord{
		ProposalId:    proposal.Id,
		Height:        ctx.BlockHeight(),
		BondedTokens:  bonded,
		Quorum:        params.Quorum,
		Threshold:     threshold,
		VetoThreshold: params.VetoThreshold,
	}

	for i, msg := range proposal.Messages {
		update := paramsUpdateIn(msg)
		if update == nil {
			continue
		}
		// One module that cannot be read costs its own entry, not the record.
		previous, err := previousParamsEntry(ctx, queries, update)
		if err != nil {
			ctx.Logger().Info("replaced params not recorded", "proposal", proposal.Id, "message", i, "type", update.TypeUrl, "reason", err)
			continue
		}
		record.ReplacedParams = append(record.ReplacedParams, commonstypes.ReplacedParams{
			MessageIndex: commontypes.Saturate[uint32](i),
			Previous:     previous,
		})
	}
	return record, nil
}

// paramsUpdateIn returns the parameter update a proposal message is or
// carries: the message itself, or the inner message of an x/guardian MsgExec
// (how x/gov reaches the standard SDK modules). nil for anything else.
func paramsUpdateIn(msg *codectypes.Any) *codectypes.Any {
	if msg == nil {
		return nil
	}
	if msg.TypeUrl == sdk.MsgTypeURL(&guardiantypes.MsgExec{}) {
		var exec guardiantypes.MsgExec
		if err := gogoproto.Unmarshal(msg.Value, &exec); err != nil || exec.Inner == nil {
			return nil
		}
		msg = exec.Inner
	}
	if !strings.HasSuffix(msg.TypeUrl, paramsUpdateSuffix) {
		return nil
	}
	return msg
}

// previousParamsEntry is previousParamsMsg with a panic in one module's
// Params query turned into an error, so that it costs only its own entry.
func previousParamsEntry(ctx sdk.Context, queries *baseapp.GRPCQueryRouter, update *codectypes.Any) (previous *codectypes.Any, err error) {
	defer func() {
		if r := recover(); r != nil {
			previous, err = nil, fmt.Errorf("panic in Params query: %v", r)
		}
	}()
	return previousParamsMsg(ctx, queries, update)
}

// previousParamsMsg builds, for a parameter update, the message of the same
// type that carries the module's current params: the update that would put
// them back.
//
// It works for any module that follows the SDK convention, without a list of
// modules to keep up to date: `<pkg>.MsgUpdateParams` has an `authority` and
// a `params` field, and `<pkg>.Query/Params` answers an empty request with a
// response whose `params` field has the same message type. The convention is
// checked against the proto descriptors, and a module that departs from it
// is refused, never guessed at. The params are copied as the bytes the query
// returned, so the result is exact whatever the params contain.
func previousParamsMsg(ctx sdk.Context, queries *baseapp.GRPCQueryRouter, update *codectypes.Any) (*codectypes.Any, error) {
	msgName := strings.TrimPrefix(update.TypeUrl, "/")
	pkg := strings.TrimSuffix(msgName, paramsUpdateSuffix)

	msgDesc, err := findMessage(msgName)
	if err != nil {
		return nil, err
	}
	msgParams := msgDesc.Fields().ByName("params")
	if msgParams == nil || msgParams.Message() == nil || msgParams.IsList() || msgParams.IsMap() {
		return nil, errors.New("update has no params message field")
	}

	svcDesc, err := gogoproto.HybridResolver.FindDescriptorByName(protoreflect.FullName(pkg + ".Query"))
	if err != nil {
		return nil, fmt.Errorf("no query service: %w", err)
	}
	svc, ok := svcDesc.(protoreflect.ServiceDescriptor)
	if !ok {
		return nil, errors.New("no query service")
	}
	method := svc.Methods().ByName("Params")
	if method == nil {
		return nil, errors.New("no Params query")
	}
	resParams := method.Output().Fields().ByName("params")
	if resParams == nil || resParams.Message() == nil || resParams.IsList() || resParams.IsMap() ||
		resParams.Message().FullName() != msgParams.Message().FullName() {
		return nil, errors.New("Params query does not return the params type the update carries")
	}

	if queries == nil {
		return nil, errors.New("no query router")
	}
	path := "/" + pkg + ".Query/Params"
	handler := queries.Route(path)
	if handler == nil {
		return nil, errors.New("Params query is not served")
	}
	res, err := handler(ctx, &abci.RequestQuery{Path: path})
	if err != nil {
		return nil, fmt.Errorf("Params query: %w", err)
	}
	current, err := lastBytesField(res.GetValue(), resParams.Number())
	if err != nil {
		return nil, fmt.Errorf("reading Params response: %w", err)
	}

	// Rebuild the update around the current params, fields in tag order.
	var authority []byte
	if f := msgDesc.Fields().ByName("authority"); f != nil && f.Kind() == protoreflect.StringKind && !f.IsList() {
		if authority, err = lastBytesField(update.Value, f.Number()); err != nil {
			return nil, fmt.Errorf("reading update: %w", err)
		}
		if f.Number() > msgParams.Number() {
			return nil, errors.New("unexpected field order in update")
		}
		if len(authority) > 0 {
			var bz []byte
			bz = protowire.AppendTag(bz, f.Number(), protowire.BytesType)
			bz = protowire.AppendBytes(bz, authority)
			authority = bz
		}
	}
	value := append([]byte(nil), authority...)
	value = protowire.AppendTag(value, msgParams.Number(), protowire.BytesType)
	value = protowire.AppendBytes(value, current)

	return &codectypes.Any{TypeUrl: update.TypeUrl, Value: value}, nil
}

func findMessage(name string) (protoreflect.MessageDescriptor, error) {
	desc, err := gogoproto.HybridResolver.FindDescriptorByName(protoreflect.FullName(name))
	if err != nil {
		return nil, fmt.Errorf("unknown message %s: %w", name, err)
	}
	msg, ok := desc.(protoreflect.MessageDescriptor)
	if !ok {
		return nil, fmt.Errorf("%s is not a message", name)
	}
	return msg, nil
}

// lastBytesField returns the content of the last length-delimited field
// numbered num in an encoded message (protobuf's "last one wins" for a
// repeated occurrence of a singular field), or nil when it is absent.
func lastBytesField(bz []byte, num protoreflect.FieldNumber) ([]byte, error) {
	var out []byte
	for len(bz) > 0 {
		n, typ, tagLen := protowire.ConsumeTag(bz)
		if tagLen < 0 {
			return nil, protowire.ParseError(tagLen)
		}
		bz = bz[tagLen:]
		if n == num && typ == protowire.BytesType {
			v, vLen := protowire.ConsumeBytes(bz)
			if vLen < 0 {
				return nil, protowire.ParseError(vLen)
			}
			out = v
			bz = bz[vLen:]
			continue
		}
		vLen := protowire.ConsumeFieldValue(n, typ, bz)
		if vLen < 0 {
			return nil, protowire.ParseError(vLen)
		}
		bz = bz[vLen:]
	}
	return out, nil
}
