package keeper

import (
	"context"
	"errors"
	"strconv"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"

	"sparkdream/x/artifact/types"
)

// validateMintPolicy checks a mint policy against the class flags.
func (k Keeper) validateMintPolicy(ctx context.Context, mp types.MintPolicy, flags types.ClassFlags) error {
	if mp.Price.Denom == "" {
		// An unset price means free; a bare amount without a denom is an error.
		if !mp.Price.Amount.IsNil() && !mp.Price.Amount.IsZero() {
			return errorsmod.Wrap(types.ErrInvalidDenom, "price denom is required")
		}
	} else if err := k.validatePrice(ctx, mp.Price, true); err != nil {
		return err
	}
	if mp.StartTime < 0 || mp.EndTime < 0 {
		return errorsmod.Wrap(types.ErrMintWindow, "times must be non-negative")
	}
	if mp.StartTime > 0 && mp.EndTime > 0 && mp.EndTime <= mp.StartTime {
		return errorsmod.Wrap(types.ErrMintWindow, "end_time must be after start_time")
	}
	if !flags.Transferable && !mp.Price.Amount.IsNil() && mp.Price.Amount.IsPositive() {
		return errorsmod.Wrap(types.ErrInvalidFlags, "soulbound classes cannot sell public mints")
	}
	if !flags.Transferable && mp.Pricing != types.MintPricing_MINT_PRICING_FIXED {
		return errorsmod.Wrap(types.ErrInvalidFlags, "soulbound classes cannot run a price curve")
	}
	if flags.Mutual && mp.PublicMintEnabled {
		return errorsmod.Wrap(types.ErrInvalidFlags, "mutual classes cannot enable public mint")
	}
	return types.ValidatePricing(k.normalizePolicy(ctx, mp))
}

// normalizePolicy fills an unset price with a zero bond-denom coin and nil
// curve amounts with zero.
func (k Keeper) normalizePolicy(ctx context.Context, mp types.MintPolicy) types.MintPolicy {
	if mp.Price.Denom == "" {
		mp.Price = sdk.NewInt64Coin(k.BondDenom(ctx), 0)
	}
	return types.NormalizePricing(mp)
}

// validateExpiryPolicy checks the policy shape and its price denom.
func (k Keeper) validateExpiryPolicy(ctx context.Context, e types.ExpiryPolicy) (types.ExpiryPolicy, error) {
	if err := e.Validate(); err != nil {
		return e, err
	}
	if e.RenewalPrice.Denom == "" {
		if !e.RenewalPrice.Amount.IsNil() && !e.RenewalPrice.Amount.IsZero() {
			return e, errorsmod.Wrap(types.ErrInvalidDenom, "renewal_price denom is required")
		}
		e.RenewalPrice = sdk.NewInt64Coin(k.BondDenom(ctx), 0)
	} else if err := k.validatePrice(ctx, e.RenewalPrice, true); err != nil {
		return e, err
	}
	return e, nil
}

// validateRenderer checks a renderer against the package x/gnovm stores
// (docs/x-artifact-spec.md §7.16). Without a wired gnovm keeper every
// renderer is refused, so a class can never name a package nobody can run.
func (k Keeper) validateRenderer(ctx context.Context, r types.Renderer) error {
	if !r.HasRenderer() {
		if r.SourceHash != "" || r.StateVersion != 0 {
			return errorsmod.Wrap(types.ErrInvalidRenderer, "source_hash and state_version need a pkg_path")
		}
		return nil
	}
	if len(r.PkgPath) > types.MaxRendererPathLength {
		return errorsmod.Wrapf(types.ErrInvalidRenderer, "pkg_path exceeds %d bytes", types.MaxRendererPathLength)
	}
	if k.late.gnovm == nil {
		return types.ErrRendererUnavailable
	}
	pkg, found, err := k.late.gnovm.Package(ctx, r.PkgPath)
	if err != nil {
		return errorsmod.Wrapf(types.ErrInvalidRenderer, "reading %s: %v", r.PkgPath, err)
	}
	if !found {
		return errorsmod.Wrapf(types.ErrInvalidRenderer, "package %s is not deployed", r.PkgPath)
	}
	return types.ValidateRendererPackage(r, pkg)
}

// validateMinterSet deduplicates and validates a minter list.
func (k Keeper) validateMinterSet(ctx context.Context, minters []string, owner string, p types.Params) ([]string, error) {
	if commontypes.Saturate[uint32](len(minters)) > p.MaxMintersPerClass {
		return nil, errorsmod.Wrapf(types.ErrInvalidBatch, "at most %d minters", p.MaxMintersPerClass)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(minters))
	for _, m := range minters {
		if _, err := k.decodeAddr("minter", m); err != nil {
			return nil, err
		}
		if k.sameMember(ctx, m, owner) {
			return nil, errorsmod.Wrap(types.ErrInvalidBatch, "the owner is implicitly a minter")
		}
		if seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out, nil
}

// validateClassContent validates the content fields of a class.
func validateClassContent(name, symbol, description, uri, uriHash, tokenURIBase string, p types.Params) error {
	if name == "" {
		return errorsmod.Wrap(types.ErrInvalidMetadata, "name is required")
	}
	if err := types.ValidateText("name", name, p.MaxNameLength, false); err != nil {
		return err
	}
	if err := types.ValidateSymbol(symbol, p.MaxSymbolLength); err != nil {
		return err
	}
	if err := types.ValidateText("description", description, p.MaxDescriptionLength, true); err != nil {
		return err
	}
	if err := types.ValidateURI("uri", uri, p); err != nil {
		return err
	}
	if err := types.ValidateURIHash("uri_hash", uriHash); err != nil {
		return err
	}
	// A base is completed with a token id, which an inscription uri is not.
	if types.IsInscriptionURI(tokenURIBase) {
		return errorsmod.Wrap(types.ErrInvalidMetadata, "token_uri_base cannot name an inscription")
	}
	return types.ValidateURI("token_uri_base", tokenURIBase, p)
}

// validateClassShape checks the wave 3 and 4 combinations
// (docs/x-artifact-spec.md §3.15): what an EDITIONS class, a Harberger
// class and a NEITHER class may not be combined with.
func validateClassShape(msg *types.MsgCreateClass) error {
	if _, ok := types.TokenModel_name[int32(msg.TokenModel)]; !ok {
		return errorsmod.Wrapf(types.ErrInvalidFlags, "unknown token_model %d", msg.TokenModel)
	}
	if err := msg.Harberger.Validate(); err != nil {
		return err
	}
	f := msg.Flags
	if msg.TokenModel == types.TokenModel_TOKEN_MODEL_EDITIONS {
		switch {
		case f.Mutual || f.Redeemable:
			return errorsmod.Wrap(types.ErrInvalidFlags, "editions classes cannot be mutual or redeemable")
		case msg.Expiry.Expires() || msg.Reveal.Reveals() || msg.Renderer.HasRenderer():
			return errorsmod.Wrap(types.ErrInvalidFlags, "editions classes take no expiry, commit-reveal or renderer")
		case msg.Harberger.Enabled():
			return errorsmod.Wrap(types.ErrInvalidFlags, "editions classes cannot be harberger classes")
		case msg.MintPolicy.PublicMintEnabled:
			return errorsmod.Wrap(types.ErrInvalidFlags, "editions classes have no public mint")
		}
	}
	if msg.Harberger.Enabled() {
		switch {
		case !f.Transferable || f.BurnAuthorization != types.BurnAuthorization_BURN_AUTHORIZATION_HOLDER:
			return errorsmod.Wrap(types.ErrInvalidFlags, "harberger classes must be transferable and holder-burnable")
		case f.Mutual || f.Redeemable || msg.Expiry.Expires() || msg.Reveal.Reveals():
			return errorsmod.Wrap(types.ErrInvalidFlags, "harberger classes cannot be mutual, redeemable, expiring or commit-reveal")
		}
	}
	if f.NobodyMayBurn() {
		// Both need a burn: the expiry burn and the overdue-reveal refund.
		if msg.Expiry.Mode == types.ExpiryMode_EXPIRY_MODE_BURN || msg.Reveal.Reveals() {
			return errorsmod.Wrap(types.ErrInvalidFlags, "permanent (NEITHER) classes cannot burn on expiry or use commit-reveal")
		}
	}
	return nil
}

func (k msgServer) CreateClass(ctx context.Context, msg *types.MsgCreateClass) (*types.MsgCreateClassResponse, error) {
	creator, err := k.decodeAddr("creator", msg.Creator)
	if err != nil {
		return nil, err
	}
	p := k.GetParams(ctx)

	if !k.canCreateClass(ctx, creator, msg.Creator, p) {
		return nil, types.ErrInsufficientTrust
	}
	count, getErr := k.ClassCountByCreator.Get(ctx, msg.Creator)
	if getErr != nil && !errors.Is(getErr, collections.ErrNotFound) {
		return nil, getErr
	}
	if count >= uint64(p.MaxClassesPerCreator) {
		return nil, types.ErrTooManyClasses
	}
	if msg.AcceptedContentLicense != types.ContentLicense {
		return nil, errorsmod.Wrapf(types.ErrContentLicenseNotAccepted, "accepted_content_license must be %q", types.ContentLicense)
	}
	if err := msg.Flags.Validate(); err != nil {
		return nil, err
	}
	if msg.RoyaltyBps > p.MaxRoyaltyBps {
		return nil, errorsmod.Wrapf(types.ErrRoyaltyTooHigh, "max %d bps", p.MaxRoyaltyBps)
	}
	if !msg.Flags.Transferable && msg.RoyaltyBps > 0 {
		return nil, errorsmod.Wrap(types.ErrInvalidFlags, "soulbound classes cannot carry a royalty")
	}
	if err := validateClassContent(msg.Name, msg.Symbol, msg.Description, msg.Uri, msg.UriHash, msg.TokenUriBase, p); err != nil {
		return nil, err
	}
	if err := k.checkInscriptionRef(ctx, msg.Uri, msg.UriHash); err != nil {
		return nil, err
	}
	if err := k.validateMintPolicy(ctx, msg.MintPolicy, msg.Flags); err != nil {
		return nil, err
	}
	expiry, err := k.validateExpiryPolicy(ctx, msg.Expiry)
	if err != nil {
		return nil, err
	}
	if err := types.ValidateRevealInput(msg.Reveal, now(ctx)); err != nil {
		return nil, err
	}
	if msg.Reveal.Reveals() && msg.Flags.Mutual {
		return nil, errorsmod.Wrap(types.ErrInvalidFlags, "mutual classes cannot use commit-reveal")
	}
	if err := k.validateRenderer(ctx, msg.Renderer); err != nil {
		return nil, err
	}
	if err := validateClassShape(msg); err != nil {
		return nil, err
	}
	minters, err := k.validateMinterSet(ctx, msg.Minters, msg.Creator, p)
	if err != nil {
		return nil, err
	}
	payout := msg.PayoutAddress
	if payout == "" {
		payout = msg.Creator
	}
	if _, err := k.validateRecipient("payout_address", payout); err != nil {
		return nil, err
	}
	royaltyRecipients := msg.RoyaltyRecipients
	if len(royaltyRecipients) == 0 {
		royaltyRecipients = types.SoleRoyaltyRecipient(msg.Creator)
	}
	if err := k.validateRoyaltyShares(royaltyRecipients); err != nil {
		return nil, err
	}

	// A blind-mint commitment binds the class id into its leaves; refuse,
	// before any state change, rather than create a class whose tokens could
	// never reveal.
	if msg.ExpectedClassId != 0 {
		next, err := k.ClassSeq.Peek(ctx)
		if err != nil {
			return nil, err
		}
		if msg.ExpectedClassId != next+1 {
			return nil, errorsmod.Wrapf(types.ErrClassIdMismatch, "expected class id %d, would be %d", msg.ExpectedClassId, next+1)
		}
	}

	if err := k.burnFrom(ctx, creator, p.ClassCreationFee); err != nil {
		return nil, err
	}

	seq, err := k.ClassSeq.Next(ctx)
	if err != nil {
		return nil, err
	}
	t := now(ctx)
	c := types.Class{
		Id:                seq + 1, // class ids start at 1
		Owner:             msg.Creator,
		Creator:           msg.Creator,
		Name:              msg.Name,
		Symbol:            msg.Symbol,
		Description:       msg.Description,
		Uri:               msg.Uri,
		UriHash:           msg.UriHash,
		TokenUriBase:      msg.TokenUriBase,
		Flags:             msg.Flags,
		MaxSupply:         msg.MaxSupply,
		NextTokenId:       1,
		Minters:           minters,
		MintPolicy:        k.normalizePolicy(ctx, msg.MintPolicy),
		PayoutAddress:     payout,
		RoyaltyBps:        msg.RoyaltyBps,
		RoyaltyRecipients: royaltyRecipients,
		MediaRulesVersion: commontypes.MediaRulesVersion,
		CreatedAt:         t,
		UpdatedAt:         t,
		Expiry:            expiry,
		Reveal:            msg.Reveal,
		Renderer:          msg.Renderer,
		TokenModel:        msg.TokenModel,
		Harberger:         msg.Harberger,
	}
	c.MediaFlags = types.LabelClass(c)
	if err := k.Classes.Set(ctx, c.Id, c); err != nil {
		return nil, err
	}
	if err := k.ClassesByOwner.Set(ctx, collections.Join(c.Owner, c.Id)); err != nil {
		return nil, err
	}
	if err := k.adjustCreatorCount(ctx, msg.Creator, 1); err != nil {
		return nil, err
	}

	emit(ctx, types.EventClassCreated, classAttr(c.Id),
		sdk.NewAttribute("creator", c.Creator),
		sdk.NewAttribute("transferable", strconv.FormatBool(c.Flags.Transferable)),
		sdk.NewAttribute("burn_authorization", c.Flags.BurnAuthorization.String()),
		sdk.NewAttribute("token_metadata_mutable", strconv.FormatBool(c.Flags.TokenMetadataMutable)),
		sdk.NewAttribute("max_supply", u64(c.MaxSupply)),
		sdk.NewAttribute("mutual", strconv.FormatBool(c.Flags.Mutual)),
		sdk.NewAttribute("redeemable", strconv.FormatBool(c.Flags.Redeemable)),
		sdk.NewAttribute("expiry_mode", c.Expiry.Mode.String()),
		sdk.NewAttribute("reveal_kind", c.Reveal.Kind.String()),
		sdk.NewAttribute("renderer", c.Renderer.PkgPath),
		sdk.NewAttribute("token_model", c.TokenModel.String()),
		sdk.NewAttribute("harberger", strconv.FormatBool(c.IsHarberger())))
	return &types.MsgCreateClassResponse{ClassId: c.Id}, nil
}
