package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"
)

// MigrateSparkPay is part of the v1 -> v2 migration (spark_pay.go). SPARK pay
// adds two governance values that decode as unset on a running network, so
// it sets them to this build's defaults: the per-tier max_spark caps (unset,
// no initiative could carry treasury SPARK) and min_initiative_sponsorship
// (unset, sponsorship is disabled).
//
// It also sets approved_spark to zero on every stored project. Before this
// version the figure was only recorded: no SPARK was ever escrowed for it,
// so keeping it would claim an escrow that does not exist and let
// initiatives reserve SPARK nobody paid in. requested_spark is kept.
//
// It backfills UnsettledReviewsByReviewer from the stored reviews
// (backfillUnsettledReviewIndex), the index the reviewer stake-conflict gates
// read.
//
// It ends by backfilling completed_verified_initiatives_count from the
// initiatives completed before the field existed
// (backfillVerifiedInitiativeCounts).
func (k Keeper) MigrateSparkPay(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	if err == nil {
		defaults := types.DefaultParams()
		params.ApprenticeTier.MaxSpark = defaults.ApprenticeTier.MaxSpark
		params.StandardTier.MaxSpark = defaults.StandardTier.MaxSpark
		params.ExpertTier.MaxSpark = defaults.ExpertTier.MaxSpark
		params.EpicTier.MaxSpark = defaults.EpicTier.MaxSpark
		params.MinInitiativeSponsorship = defaults.MinInitiativeSponsorship
		params.SparkConvictionWeight = defaults.SparkConvictionWeight
		params.MaxSessionSparkReward = defaults.MaxSessionSparkReward
		params.MaxSessionStakeAmount = defaults.MaxSessionStakeAmount
		params.EstablishedMinReviewedInitiatives = defaults.EstablishedMinReviewedInitiatives
		params.PostCompletionAuditBps = defaults.PostCompletionAuditBps
		params.MaxTreasurySponsorshipSlots = defaults.MaxTreasurySponsorshipSlots
		// min_appeals_for_accuracy is an old param that Validate now requires
		// to be at least 1 (the reward distributions divide by the decided
		// count). A network that stored 0 gets the default, so its params
		// stay valid for the next update.
		if params.MinAppealsForAccuracy == 0 {
			params.MinAppealsForAccuracy = defaults.MinAppealsForAccuracy
		}
		if err := k.Params.Set(ctx, params); err != nil {
			return err
		}
	}

	var unbacked []types.Project
	if err := k.Project.Walk(ctx, nil, func(_ uint64, p types.Project) (bool, error) {
		if DerefInt(p.ApprovedSpark).IsPositive() {
			unbacked = append(unbacked, p)
		}
		return false, nil
	}); err != nil {
		return err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, p := range unbacked {
		recorded := DerefInt(p.ApprovedSpark)
		p.ApprovedSpark = PtrInt(math.ZeroInt())
		if err := k.Project.Set(ctx, p.Id, p); err != nil {
			return err
		}
		sdkCtx.Logger().Info("spark pay migration: cleared an approved_spark no treasury escrowed",
			"project_id", p.Id, "recorded", recorded.String())
	}

	// Backfill ChallengesByInitiative so upgraded chains can look up challenges
	// per initiative in O(k) instead of scanning the full Challenge table.
	var challengePairs []collections.Pair[uint64, uint64]
	if err := k.Challenge.Walk(ctx, nil, func(_ uint64, c types.Challenge) (bool, error) {
		challengePairs = append(challengePairs, collections.Join(c.InitiativeId, c.Id))
		return false, nil
	}); err != nil {
		return err
	}
	for _, pair := range challengePairs {
		if err := k.ChallengesByInitiative.Set(ctx, pair); err != nil {
			return err
		}
	}
	if err := k.backfillUnsettledReviewIndex(ctx); err != nil {
		return err
	}
	return k.backfillVerifiedInitiativeCounts(ctx)
}

// backfillVerifiedInitiativeCounts sets completed_verified_initiatives_count
// for work completed before the field existed. The migration above turns on
// established_min_reviewed_initiatives on network builds, and the counter
// starts at zero, so without this a PROVISIONAL member would have to redo
// reviewed work they already delivered.
//
// The stored data is enough to apply the live rule (CompleteInitiative) to
// the past: a COMPLETED initiative keeps its assignee, creator, project and
// final review round, and review records are never deleted. One counts when
// its assignee was not self-assigned or its final round has an approving
// review. It is credited to the member that carries the assignee's address
// now. Only members with something to count are written.
func (k Keeper) backfillVerifiedInitiativeCounts(ctx context.Context) error {
	counts := map[string]uint64{}
	var order []string
	projects := map[uint64]types.Project{}
	rng := collections.NewPrefixedPairRange[int32, uint64](int32(types.InitiativeStatus_INITIATIVE_STATUS_COMPLETED))
	if err := k.InitiativesByStatus.Walk(ctx, rng, func(key collections.Pair[int32, uint64]) (bool, error) {
		initiative, err := k.Initiative.Get(ctx, key.K2())
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				return false, nil
			}
			return true, err
		}
		if initiative.Assignee == "" {
			return false, nil
		}
		project, ok := projects[initiative.ProjectId]
		if !ok {
			p, pErr := k.Project.Get(ctx, initiative.ProjectId)
			if pErr != nil {
				if errors.Is(pErr, collections.ErrNotFound) {
					// The live rule does not count an initiative whose
					// project cannot be read.
					return false, nil
				}
				return true, pErr
			}
			project = p
			projects[initiative.ProjectId] = p
		}
		if k.isSelfAssigned(ctx, initiative, project, initiative.Assignee) {
			approved, aErr := k.hasApprovingReview(ctx, initiative.Id, initiative.ReviewRound)
			if aErr != nil {
				return true, aErr
			}
			if !approved {
				return false, nil
			}
		}
		member := k.Canonical(ctx, initiative.Assignee)
		if _, seen := counts[member]; !seen {
			order = append(order, member)
		}
		counts[member]++
		return false, nil
	}); err != nil {
		return err
	}

	// In first-seen order (the walk is ordered by initiative id), so the
	// writes are the same on every node.
	for _, addr := range order {
		member, err := k.Member.Get(ctx, addr)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue // the assignee is no longer a member
			}
			return err
		}
		// Never above the member's own completed-initiative counter: verified
		// completions are a subset of it, and a member zeroed since had that
		// counter reset with the rest of their standing.
		verified := commontypes.Saturate[uint32](counts[addr])
		if verified > member.CompletedInitiativesCount {
			verified = member.CompletedInitiativesCount
		}
		if verified == member.CompletedVerifiedInitiativesCount {
			continue
		}
		member.CompletedVerifiedInitiativesCount = verified
		if err := k.Member.Set(ctx, addr, member); err != nil {
			return err
		}
	}
	return nil
}
