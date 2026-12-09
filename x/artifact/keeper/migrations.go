package keeper

import (
	"context"
	"errors"
	"slices"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"

	reptypes "sparkdream/x/rep/types"

	"sparkdream/x/artifact/types"
)

// MigrateV1ToV2 is the v1 -> v2 migration: it sets the inscription params
// and removes the moderation state.
func (k Keeper) MigrateV1ToV2(ctx context.Context) error {
	if err := k.MigrateInscriptionParams(ctx); err != nil {
		return err
	}
	return k.MigrateRemoveModeration(ctx)
}

// MigrateInscriptionParams sets the five inscription params
// (docs/x-artifact-spec.md §7.28). They are new, so they decode as unset on
// a running network, where the zero fee and size cap would fail validation;
// it sets them to this build's defaults. The inscription stores are new
// prefixes and start empty. The four sentinel hide params are gone from
// Params; writing the params back drops their stored values.
func (k Keeper) MigrateInscriptionParams(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// No stored params: nothing to migrate.
		return nil
	}
	if err != nil {
		return err
	}
	defaults := types.DefaultParams()
	params.InscriptionMinTrustLevel = defaults.InscriptionMinTrustLevel
	params.MaxInscriptionBytes = defaults.MaxInscriptionBytes
	params.MaxInscriptionsPerDay = defaults.MaxInscriptionsPerDay
	params.InscriptionFeePerByte = defaults.InscriptionFeePerByte
	params.InscriptionsEnabled = defaults.InscriptionsEnabled
	// "inscription" is a compiled scheme now and refused in the list; a
	// network whose governance had listed it must not fail the upgrade.
	params.AllowedUriSchemes = slices.DeleteFunc(params.AllowedUriSchemes, func(s string) bool {
		return s == types.InscriptionURIScheme
	})
	if err := params.Validate(); err != nil {
		return err
	}
	return k.Params.Set(ctx, params)
}

// MigrateRemoveModeration takes x/artifact's moderation out of state
// (docs/x-artifact-spec.md §7.11): nothing hides, withholds or deletes a
// class, a token or an edition any more.
//
//   - A sentinel's DREAM reserved on a hide that is still open goes back to
//     their bond. The hide is neither upheld nor overturned, so it counts
//     for nothing in the sentinel's record.
//   - Every hide record, its indexes, the daily hide counters and the two
//     class queues a hide filled are deleted.
//
// A record that was hidden shows again without a rewrite: the status field
// is gone from Class, Token and Edition, so the stored value is not read
// (it leaves the store the next time the record is written). Metadata a
// standing hide already erased stays erased; the chain no longer has it. A
// listing or an auction a hide cancelled stays cancelled; the holder lists
// again.
//
//   - An appeal of a hide still open in x/rep is closed OVERTURNED, with the
//     appellant's bond refunded in full (OverturnOpenAppeals).
func (k Keeper) MigrateRemoveModeration(ctx context.Context) error {
	legacy, err := newLegacyModeration(k)
	if err != nil {
		return err
	}
	records, seq, byTarget, byTargetAll := legacy.Records, legacy.Seq, legacy.ByTarget, legacy.ByTargetAll
	expiry, daily, cancelQueue, scrubQueue := legacy.Expiry, legacy.Daily, legacy.CancelQueue, legacy.ScrubQueue

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	var open []types.HideRecord
	if err := records.Walk(ctx, nil, func(_ uint64, hr types.HideRecord) (bool, error) {
		if hr.Outcome == types.HideOutcome_HIDE_OUTCOME_PENDING && hr.Sentinel != "" &&
			!hr.CommittedAmount.IsNil() && hr.CommittedAmount.IsPositive() {
			open = append(open, hr)
		}
		return false, nil
	}); err != nil {
		return err
	}
	for _, hr := range open {
		if k.late.rep == nil {
			break
		}
		// Best effort, like every other release of this bond was: a
		// sentinel who has left the role has nothing reserved to give back.
		if err := k.late.rep.ReleaseBond(ctx, reptypes.RoleType_ROLE_TYPE_CONTENT_SENTINEL, hr.Sentinel, hr.CommittedAmount); err != nil {
			sdkCtx.Logger().Error("artifact v2 migration: sentinel bond not released", "hide_id", hr.Id, "sentinel", hr.Sentinel, "err", err)
		}
	}

	// An appeal of a hide that is still open in x/rep has what it asked
	// for: the hide is gone. It closes OVERTURNED and the appellant gets the
	// whole appeal bond back; left open it could still be upheld or time
	// out, and burn half of a bond staked against a hide that no longer
	// exists. x/artifact registers no appeal target, so the verdict slashes
	// nobody and records no outcome. Best effort, like the bond release.
	if k.late.rep != nil {
		n, err := k.late.rep.OverturnOpenAppeals(ctx, reptypes.GovActionType_GOV_ACTION_TYPE_ARTIFACT_HIDE,
			"upgrade:artifact-v2", "x/artifact has no moderation any more; the hide was lifted")
		if err != nil {
			sdkCtx.Logger().Error("artifact v2 migration: open hide appeals not closed", "err", err)
		} else if n > 0 {
			sdkCtx.Logger().Info("artifact v2 migration: open hide appeals closed with the bond refunded", "count", n)
		}
	}

	if err := records.Clear(ctx, nil); err != nil {
		return err
	}
	if err := seq.Remove(ctx); err != nil {
		return err
	}
	if err := byTarget.Clear(ctx, nil); err != nil {
		return err
	}
	if err := byTargetAll.Clear(ctx, nil); err != nil {
		return err
	}
	if err := expiry.Clear(ctx, nil); err != nil {
		return err
	}
	if err := daily.Clear(ctx, nil); err != nil {
		return err
	}
	if err := cancelQueue.Clear(ctx, nil); err != nil {
		return err
	}
	return scrubQueue.Clear(ctx, nil)
}

// legacyModeration is the moderation state as the keeper held it before v2,
// under its old prefixes. Only the migration (and its test) opens it.
type legacyModeration struct {
	Records     collections.Map[uint64, types.HideRecord]
	Seq         collections.Item[uint64]
	ByTarget    collections.Map[U64Pair, uint64]
	ByTargetAll collections.KeySet[collections.Triple[uint64, uint64, uint64]]
	Expiry      collections.KeySet[collections.Pair[int64, uint64]]
	Daily       collections.Map[collections.Pair[string, int64], uint64]
	CancelQueue collections.Map[uint64, uint64]
	ScrubQueue  collections.Map[uint64, uint64]
}

func newLegacyModeration(k Keeper) (legacyModeration, error) {
	sb := collections.NewSchemaBuilder(k.storeService)
	u64pair := collections.PairKeyCodec(collections.Uint64Key, collections.Uint64Key)
	l := legacyModeration{
		Records:     collections.NewMap(sb, types.LegacyHideRecordsKey, "legacy_hide_records", collections.Uint64Key, codec.CollValue[types.HideRecord](k.cdc)),
		Seq:         collections.NewItem(sb, types.LegacyHideSeqKey, "legacy_hide_seq", collections.Uint64Value),
		ByTarget:    collections.NewMap(sb, types.LegacyHideByTargetKey, "legacy_hide_by_target", u64pair, collections.Uint64Value),
		ByTargetAll: collections.NewKeySet(sb, types.LegacyHidesByTargetAllKey, "legacy_hides_by_target_all", collections.TripleKeyCodec(collections.Uint64Key, collections.Uint64Key, collections.Uint64Key)),
		Expiry:      collections.NewKeySet(sb, types.LegacyHideExpiryKey, "legacy_hide_expiry", collections.PairKeyCodec(collections.Int64Key, collections.Uint64Key)),
		Daily:       collections.NewMap(sb, types.LegacySentinelDailyHidesKey, "legacy_sentinel_daily_hides", collections.PairKeyCodec(collections.StringKey, collections.Int64Key), collections.Uint64Value),
		CancelQueue: collections.NewMap(sb, types.LegacyClassCancelQueueKey, "legacy_class_cancel_queue", collections.Uint64Key, collections.Uint64Value),
		ScrubQueue:  collections.NewMap(sb, types.LegacyClassScrubQueueKey, "legacy_class_scrub_queue", collections.Uint64Key, collections.Uint64Value),
	}
	_, err := sb.Build()
	return l, err
}
