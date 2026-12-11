package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"

	"sparkdream/x/artifact/types"
)

// Inscriptions (docs/x-artifact-spec.md §3.17, §5.14, §7.28): image files
// stored on chain. A record is immutable and has no owner powers: nobody,
// its inscriber and every moderator included, can change, hide or delete
// it, so a token that names one can never have its image swapped.

func (k Keeper) getInscription(ctx context.Context, id uint64) (types.Inscription, error) {
	i, err := k.Inscriptions.Get(ctx, id)
	if errors.Is(err, collections.ErrNotFound) {
		return i, errorsmod.Wrapf(types.ErrInscriptionNotFound, "inscription %d", id)
	}
	return i, err
}

// canInscribe: a council body, or an active member at
// inscription_min_trust_level.
func (k Keeper) canInscribe(ctx context.Context, addr sdk.AccAddress, addrStr string, p types.Params) bool {
	if k.isCouncilBody(ctx, addrStr) {
		return true
	}
	if !k.isActiveMember(ctx, addr) {
		return false
	}
	lvl, err := k.late.rep.GetTrustLevel(ctx, addr)
	if err != nil {
		return false
	}
	return commontypes.Saturate[uint32](lvl) >= p.InscriptionMinTrustLevel
}

// inscriptionDay is the quota day of the current block.
func inscriptionDay(ctx context.Context) int64 {
	return height(ctx) / types.InscriptionDayBlocks
}

// takeInscriptionQuota counts one inscription against the address's day and
// refuses the one past max_inscriptions_per_day. The day's count is summed
// over the member's recent addresses, so a key migration does not start a
// new allowance.
func (k Keeper) takeInscriptionQuota(ctx context.Context, addr string, p types.Params) error {
	day := inscriptionDay(ctx)
	q, err := k.InscriptionQuotas.Get(ctx, addr)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	if q.Day != day {
		q = types.InscriptionQuota{Address: addr, Day: day}
	}
	used := uint64(q.Count)
	for _, a := range k.recentAddressesOf(ctx, addr) {
		if a == addr {
			continue
		}
		other, err := k.InscriptionQuotas.Get(ctx, a)
		if err != nil && !errors.Is(err, collections.ErrNotFound) {
			return err
		}
		if err == nil && other.Day == day {
			used += uint64(other.Count)
		}
	}
	if used >= uint64(p.MaxInscriptionsPerDay) {
		return errorsmod.Wrapf(types.ErrInscriptionQuota, "%d per day", p.MaxInscriptionsPerDay)
	}
	q.Address = addr
	q.Count++
	return k.InscriptionQuotas.Set(ctx, addr, q)
}

// InscriptionFee is the SPARK burned for a file of size bytes.
func InscriptionFee(size int, p types.Params) math.Int {
	return p.InscriptionFeePerByte.MulRaw(int64(size))
}

// inscribe checks and stores one file (MsgInscribe body).
func (k Keeper) inscribe(ctx context.Context, msg *types.MsgInscribe) (types.Inscription, error) {
	creator, err := k.decodeAddr("creator", msg.Creator)
	if err != nil {
		return types.Inscription{}, err
	}
	p := k.GetParams(ctx)
	if !p.InscriptionsEnabled {
		return types.Inscription{}, types.ErrInscriptionsDisabled
	}
	if msg.AcceptedContentLicense != types.ContentLicense {
		return types.Inscription{}, errorsmod.Wrapf(types.ErrContentLicenseNotAccepted, "accepted_content_license must be %q", types.ContentLicense)
	}
	if !k.canInscribe(ctx, creator, msg.Creator, p) {
		return types.Inscription{}, types.ErrInsufficientTrust
	}
	// The size is refused first: it costs nothing to check.
	if err := types.CheckInscriptionSize(msg.Data, p.MaxInscriptionBytes); err != nil {
		return types.Inscription{}, err
	}
	// The profile check reads every byte, so it is paid for in gas before
	// it runs. For a PNG it also inflates the pixels (at most
	// MaxInscriptionDimension a side), which is charged by the pixel; a
	// JPEG's segments are only walked, so its dimensions add nothing.
	checkGas := storetypes.Gas(len(msg.Data))
	if msg.ContentType == types.ContentTypePNG {
		if w, h, dimErr := types.InscriptionDimensions(msg.ContentType, msg.Data); dimErr == nil &&
			w <= types.MaxInscriptionDimension && h <= types.MaxInscriptionDimension {
			checkGas += storetypes.Gas(w) * storetypes.Gas(h) / 16
		}
	}
	sdk.UnwrapSDKContext(ctx).GasMeter().ConsumeGas(checkGas, "inscription profile check")
	width, heightPx, err := types.CheckInscription(msg.ContentType, msg.Data, p.MaxInscriptionBytes)
	if err != nil {
		return types.Inscription{}, err
	}
	hash := types.InscriptionHash(msg.Data)
	if existing, err := k.InscriptionByHash.Get(ctx, hash); err == nil {
		return types.Inscription{}, errorsmod.Wrapf(types.ErrInscriptionExists, "inscription %d", existing)
	} else if !errors.Is(err, collections.ErrNotFound) {
		return types.Inscription{}, err
	}
	fee := InscriptionFee(len(msg.Data), p)
	// Under MsgExecSession the fee is the granter's SPARK, burned for good,
	// so it counts against the session key's SPARK budget (a no-op for a
	// key without one, and outside a session). Checked before the quota,
	// the first write: a refusal here leaves nothing behind.
	if consumer := commontypes.SessionBudgetFromContext(ctx); consumer != nil {
		if err := consumer.ConsumeSpark(fee); err != nil {
			return types.Inscription{}, err
		}
	}
	if err := k.takeInscriptionQuota(ctx, msg.Creator, p); err != nil {
		return types.Inscription{}, err
	}
	if err := k.burnFrom(ctx, creator, fee); err != nil {
		return types.Inscription{}, err
	}
	seq, err := k.InscriptionSeq.Next(ctx)
	if err != nil {
		return types.Inscription{}, err
	}
	ins := types.Inscription{
		Id:          seq + 1, // inscription ids start at 1
		Inscriber:   msg.Creator,
		ContentType: msg.ContentType,
		Hash:        hash,
		ByteSize:    uint64(len(msg.Data)),
		Fee:         fee,
		CreatedAt:   now(ctx),
		Width:       width,
		Height:      heightPx,
	}
	if err := k.Inscriptions.Set(ctx, ins.Id, ins); err != nil {
		return ins, err
	}
	if err := k.InscriptionData.Set(ctx, ins.Id, msg.Data); err != nil {
		return ins, err
	}
	if err := k.InscriptionByHash.Set(ctx, hash, ins.Id); err != nil {
		return ins, err
	}
	if err := k.InscriptionsByInscriber.Set(ctx, collections.Join(ins.Inscriber, ins.Id)); err != nil {
		return ins, err
	}
	emit(ctx, types.EventInscribed, sdk.NewAttribute("inscription_id", u64(ins.Id)),
		sdk.NewAttribute("inscriber", ins.Inscriber), sdk.NewAttribute("content_type", ins.ContentType),
		sdk.NewAttribute("hash", hash), sdk.NewAttribute("byte_size", u64(ins.ByteSize)),
		sdk.NewAttribute("fee", fee.String()))
	return ins, nil
}

// checkInscriptionRef is the stateful half of the uri rule (§7.28): an
// "inscription:<id>" uri must name an inscription that exists, and a
// uri_hash given with it must be that inscription's hash. Any other uri
// passes. An inscription is never hidden or deleted, so a uri that passed
// once names the same file for good.
func (k Keeper) checkInscriptionRef(ctx context.Context, uri, uriHash string) error {
	id, ok := types.ParseInscriptionURI(uri)
	if !ok {
		return nil
	}
	ins, err := k.getInscription(ctx, id)
	if err != nil {
		return err
	}
	if uriHash != "" && uriHash != ins.Hash {
		return errorsmod.Wrapf(types.ErrInvalidMetadata, "uri_hash is not the hash of inscription %d", id)
	}
	return nil
}
