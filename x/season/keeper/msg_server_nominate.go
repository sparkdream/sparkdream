package keeper

import (
	"context"
	"errors"
	"fmt"

	commontypes "sparkdream/x/common/types"
	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/season/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Nominate nominates content for retroactive public goods funding. It is the
// one message a member sends: the first nomination of a content ref opens
// the nomination, every later one adds the signer's support to it (see
// nomination_support.go for the support rules).
func (k msgServer) Nominate(ctx context.Context, msg *types.MsgNominate) (*types.MsgNominateResponse, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// Check maintenance mode
	if k.IsInMaintenanceMode(ctx) {
		return nil, types.ErrMaintenanceMode
	}

	// 1. Get current season, validate status is SEASON_STATUS_NOMINATION
	season, err := k.Season.Get(ctx)
	if err != nil {
		return nil, errorsmod.Wrap(types.ErrSeasonNotActive, "no active season found")
	}
	if season.Status != types.SeasonStatus_SEASON_STATUS_NOMINATION {
		return nil, types.ErrSeasonNotInNominationPhase
	}

	// 2. Check creator is a member with sufficient trust level
	if k.late.repKeeper == nil {
		return nil, errorsmod.Wrap(types.ErrNotMember, "reputation module not available")
	}
	creatorAddr, _ := sdk.AccAddressFromBech32(msg.Creator)
	if !k.late.repKeeper.IsActiveMember(ctx, creatorAddr) {
		return nil, types.ErrNotMember
	}

	params, err := k.Params.Get(ctx)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to get params")
	}

	trustLevel, err := k.late.repKeeper.GetTrustLevel(ctx, creatorAddr)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to get trust level")
	}
	if trustLevel < commontypes.Saturate[reptypes.TrustLevel](params.NominationMinTrustLevel) {
		return nil, errorsmod.Wrapf(types.ErrInsufficientTrustLevel,
			"trust level %d < required %d", trustLevel, params.NominationMinTrustLevel)
	}

	// 3. Validate content_ref (canonical ids, content exists, is visible and
	// from this season). Checked on every nomination, so content hidden
	// after it was first nominated takes no further support.
	author, err := k.resolveContentRef(ctx, msg.ContentRef)
	if err != nil {
		return nil, err
	}
	// The content's creator must be an active member (spec "Content
	// eligibility"; SEA-08).
	if author != "" {
		// Content keeps the address it was written under, which may be a
		// key the author left seasons ago (an initiative assigned before a
		// migration and completed after it). Outside the dedup horizon
		// RecentAddressesOf no longer lists that address, so a nomination
		// stored under it would escape every support rule. The canonical
		// address stays recent for the rest of the season (the horizon
		// covers the longest season).
		author = k.canonical(ctx, author)
		authorAddr, aErr := k.addressCodec.StringToBytes(author)
		if aErr != nil {
			return nil, errorsmod.Wrapf(types.ErrInvalidContentRef, "content author %s is not a valid address", author)
		}
		member, mErr := k.late.repKeeper.GetMember(ctx, authorAddr)
		if mErr != nil || member.Address == "" || member.Status != reptypes.MemberStatus_MEMBER_STATUS_ACTIVE {
			return nil, errorsmod.Wrapf(types.ErrNotMember, "content author %s is not an active member", author)
		}
	}

	// 4. Find the content's nomination, or open it.
	refKey := collections.Join(season.Number, msg.ContentRef)
	var nomination types.Nomination
	created := false
	nominationID, err := k.NominationIDByRef.Get(ctx, refKey)
	switch {
	case err == nil:
		nomination, err = k.Nomination.Get(ctx, nominationID)
		if err != nil {
			return nil, errorsmod.Wrapf(types.ErrNominationNotFound, "nomination %d not found", nominationID)
		}
	case errors.Is(err, collections.ErrNotFound):
		if commontypes.Saturate[uint32](len(msg.Rationale)) > params.NominationRationaleMaxLength {
			return nil, errorsmod.Wrapf(types.ErrRationaleTooLong,
				"rationale length %d exceeds max %d", len(msg.Rationale), params.NominationRationaleMaxLength)
		}
		seqVal, sErr := k.NominationSeq.Next(ctx)
		if sErr != nil {
			return nil, errorsmod.Wrap(sErr, "failed to get next nomination ID")
		}
		nomination = types.Nomination{
			Id:             seqVal + 1,
			Nominator:      msg.Creator,
			ContentRef:     msg.ContentRef,
			Rationale:      msg.Rationale,
			CreatedAtBlock: sdkCtx.BlockHeight(),
			Season:         season.Number,
			RewardAmount:   math.LegacyZeroDec(),
			Author:         author,
		}
		created = true
	default:
		return nil, err
	}

	// 5. Add the signer's support (per-member limit and the support rules).
	parties := k.supportPartiesOf(ctx, msg.Creator, nomination.Author)
	counted, err := k.addSupportAs(ctx, &nomination, parties, params.MaxNominationsPerMember)
	if err != nil {
		return nil, err
	}

	// 6. Save.
	if err := k.SetNomination(ctx, nomination); err != nil {
		return nil, errorsmod.Wrap(err, "failed to save nomination")
	}
	if created {
		if err := k.indexNewNomination(ctx, nomination); err != nil {
			return nil, errorsmod.Wrap(err, "failed to index nomination")
		}
		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(
				"nomination_created",
				sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", nomination.Id)),
				sdk.NewAttribute("nominator", msg.Creator),
				sdk.NewAttribute("content_ref", msg.ContentRef),
				sdk.NewAttribute("author", nomination.Author),
				sdk.NewAttribute("season", fmt.Sprintf("%d", season.Number)),
			),
		)
	}
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"nomination_supported",
			sdk.NewAttribute("nomination_id", fmt.Sprintf("%d", nomination.Id)),
			sdk.NewAttribute("supporter", msg.Creator),
			sdk.NewAttribute("content_ref", nomination.ContentRef),
			sdk.NewAttribute("counted", fmt.Sprintf("%t", counted)),
			sdk.NewAttribute("supporter_count", fmt.Sprintf("%d", nomination.SupporterCount)),
		),
	)

	// 7. XP for a nomination that counts (best-effort bookkeeping; a store
	// error still fails the message).
	if counted {
		if err := k.grantNominationXP(ctx, params, season.Number, msg.Creator, parties.supporterAliases, nomination.Id); err != nil {
			return nil, errorsmod.Wrap(err, "failed to grant nomination XP")
		}
	}

	return &types.MsgNominateResponse{NominationId: nomination.Id, Created: created, Counted: counted}, nil
}
