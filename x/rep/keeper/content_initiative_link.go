package keeper

import (
	"context"
	"fmt"
	"sort"

	"sparkdream/x/rep/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
)

// ValidateInitiativeReference checks if an initiative exists and is in a valid status
// for content linking (not COMPLETED, REJECTED, ABANDONED, or CANCELLED).
func (k Keeper) ValidateInitiativeReference(ctx context.Context, initiativeID uint64) error {
	initiative, err := k.GetInitiative(ctx, initiativeID)
	if err != nil {
		return fmt.Errorf("initiative %d not found", initiativeID)
	}

	if types.IsInitiativeTerminal(initiative.Status) {
		return fmt.Errorf("initiative %d is in terminal status %s", initiativeID, initiative.Status)
	}

	return nil
}

// RegisterContentInitiativeLink registers a content item as linked to an initiative.
// Called by x/blog (and later x/forum) when creating content with an initiative reference.
//
// Maintains InitiativesByContent alongside the forward link: linking content
// changes the initiative's propagated conviction, and the reverse index is what
// lets a later stake on that content find this initiative again.
func (k Keeper) RegisterContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error {
	key := collections.Join(initiativeID, collections.Join(targetType, targetID))
	if err := k.ContentInitiativeLinks.Set(ctx, key); err != nil {
		return err
	}
	if err := k.InitiativesByContent.Set(ctx, collections.Join(collections.Join(targetType, targetID), initiativeID)); err != nil {
		return err
	}
	return k.MarkConvictionDirty(ctx, initiativeID)
}

// RemoveContentInitiativeLink removes a content-initiative link.
// Called when content is deleted or hidden.
func (k Keeper) RemoveContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error {
	key := collections.Join(initiativeID, collections.Join(targetType, targetID))
	if err := k.ContentInitiativeLinks.Remove(ctx, key); err != nil {
		return err
	}
	if err := k.InitiativesByContent.Remove(ctx, collections.Join(collections.Join(targetType, targetID), initiativeID)); err != nil {
		return err
	}
	return k.MarkConvictionDirty(ctx, initiativeID)
}

// GetPropagatedConviction calculates the total conviction propagated from linked content
// to an initiative. Prefix-scans all content linked to the initiative, sums their
// content conviction from external stakers only, and multiplies by the propagation ratio.
//
// Anti-gaming: Content stakes from the initiative's affiliates — and from one
// invitation hop around them — are excluded, preventing sybil networks from
// bypassing the external conviction requirement by routing conviction through
// the content layer.
func (k Keeper) GetPropagatedConviction(ctx context.Context, initiativeID uint64, affiliated ...string) (math.LegacyDec, error) {
	return k.GetPropagatedConvictionIn(ctx, initiativeID, k.InvitationNeighborhoodOf(ctx, affiliated...))
}

// GetPropagatedRawConvictionByStakerIn walks all content linked to initiativeID
// and aggregates raw (pre-sqrt) propagated conviction per canonical external
// staker: sum(contentConviction * ConvictionPropagationRatio) per canonical
// address. Affiliated stakers (and one invitation hop around them) are
// excluded.
//
// Returning raw micro-DREAM per canonical staker lets both
// updateInitiativeConvictionWithStakes and GetPropagatedConvictionIn apply the
// same quadratic dampening (sqrt), per-member cap (MaxConvictionSharePerMember),
// and trust-level weight that govern direct initiative stakes. Adding raw linear
// micro-DREAM directly into sqrt-scaled initiative conviction would otherwise
// bypass sqrt dampening and the 35% cap by orders of magnitude.
func (k Keeper) GetPropagatedRawConvictionByStakerIn(
	ctx context.Context,
	initiativeID uint64,
	neighborhood InvitationNeighborhood,
) (map[string]math.LegacyDec, error) {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return nil, err
	}

	if params.ConvictionPropagationRatio.IsZero() {
		return nil, nil
	}

	byStaker := make(map[string]math.LegacyDec)

	// Prefix scan: all content linked to this initiative
	rng := collections.NewPrefixedPairRange[uint64, collections.Pair[int32, uint64]](initiativeID)
	err = k.ContentInitiativeLinks.Walk(ctx, rng, func(key collections.Pair[uint64, collections.Pair[int32, uint64]]) (stop bool, err error) {
		targetType := types.StakeTargetType(key.K2().K1())
		targetID := key.K2().K2()
		if !types.IsContentConvictionType(targetType) {
			return false, nil
		}

		stakes, sErr := k.GetStakesByTarget(ctx, targetType, targetID)
		if sErr != nil {
			return false, nil // skip items that error
		}

		for _, stake := range stakes {
			canonical := k.Canonical(ctx, stake.Staker)
			if !k.IsStakerExternalTo(ctx, canonical, neighborhood) {
				continue
			}
			conviction, cErr := k.CalculateContentConviction(ctx, stake)
			if cErr != nil || !conviction.IsPositive() {
				continue
			}
			raw := conviction.Mul(params.ConvictionPropagationRatio)
			if prev, ok := byStaker[canonical]; ok {
				byStaker[canonical] = prev.Add(raw)
			} else {
				byStaker[canonical] = raw
			}
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}

	return byStaker, nil
}

// GetPropagatedConvictionIn is GetPropagatedConviction against an already-resolved
// neighborhood, for callers that have one in hand and would otherwise rebuild it
// for every linked content item.
//
// Applies the same sqrt dampening, per-member conviction cap (when the
// initiative has a positive RequiredConviction), and trust-level external weight
// as updateInitiativeConvictionWithStakes, so propagated conviction is always in
// the same units as initiative conviction.
func (k Keeper) GetPropagatedConvictionIn(ctx context.Context, initiativeID uint64, neighborhood InvitationNeighborhood) (math.LegacyDec, error) {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return math.LegacyZeroDec(), err
	}

	rawByStaker, err := k.GetPropagatedRawConvictionByStakerIn(ctx, initiativeID, neighborhood)
	if err != nil || len(rawByStaker) == 0 {
		return math.LegacyZeroDec(), err
	}

	maxPerMember := math.LegacyZeroDec()
	if initiative, iErr := k.GetInitiative(ctx, initiativeID); iErr == nil {
		maxPerMember = DerefDec(initiative.RequiredConviction).Mul(params.MaxConvictionSharePerMember)
	}

	stakers := make([]string, 0, len(rawByStaker))
	for staker := range rawByStaker {
		stakers = append(stakers, staker)
	}
	sort.Strings(stakers)

	total := math.LegacyZeroDec()
	for _, staker := range stakers {
		weight := k.ExternalConvictionWeightTo(ctx, params, staker, neighborhood)
		if !weight.IsPositive() {
			continue
		}
		dampened, sErr := rawByStaker[staker].ApproxSqrt()
		if sErr != nil {
			continue
		}
		if maxPerMember.IsPositive() && dampened.GT(maxPerMember) {
			dampened = maxPerMember
		}
		total = total.Add(dampened.Mul(weight))
	}
	return total, nil
}

// GetContentInitiativeLinks returns all content items linked to an initiative.
func (k Keeper) GetContentInitiativeLinks(ctx context.Context, initiativeID uint64) ([]ContentInitiativeLinkInfo, error) {
	var links []ContentInitiativeLinkInfo

	rng := collections.NewPrefixedPairRange[uint64, collections.Pair[int32, uint64]](initiativeID)
	err := k.ContentInitiativeLinks.Walk(ctx, rng, func(key collections.Pair[uint64, collections.Pair[int32, uint64]]) (stop bool, err error) {
		links = append(links, ContentInitiativeLinkInfo{
			TargetType: key.K2().K1(),
			TargetID:   key.K2().K2(),
		})
		return false, nil
	})

	return links, err
}

// ContentInitiativeLinkInfo holds info about a content-initiative link.
type ContentInitiativeLinkInfo struct {
	TargetType int32
	TargetID   uint64
}
