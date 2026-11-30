package keeper

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"
)

// maybeTriggerPostCompletionAudit randomly flags unchallenged SPARK-paying
// completed initiatives for an independent INTERIM_TYPE_AUDIT interim.
//
// What it is: a deterrent against a ring that passes low-quality SPARK-paying
// work without any member challenging it. What it is not:
//   - It is advisory. The interim is assigned to the module authority and
//     records a request to look at the work; nothing is held back, and no
//     finding claws back DREAM or SPARK already paid. Acting on a finding is
//     for governance.
//   - The roll is not unpredictable to a block proposer. The seed mixes the
//     beacon value of the last closed shield epoch, which is public by then,
//     with the header hash, the initiative id and the height, so a proposer
//     can tell whether a completion landing in its own block would be picked.
//   - Any named challenge exempts the work, including one a jury rejected
//     (hadSubstantiveChallenge). A ring member willing to burn
//     min_challenge_stake on a weak challenge buys the exemption.
//
// Errors are logged and never block initiative completion.
func (k Keeper) maybeTriggerPostCompletionAudit(
	ctx context.Context,
	params types.Params,
	initiative types.Initiative,
	totalSparkPaid math.Int,
) {
	if params.PostCompletionAuditBps == 0 || !totalSparkPaid.IsPositive() {
		return
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	contested, err := k.hadSubstantiveChallenge(ctx, initiative.Id)
	if err != nil {
		sdkCtx.Logger().Error("failed to inspect initiative challenges before audit roll",
			"initiative_id", initiative.Id, "error", err)
	} else if contested {
		return
	}

	h := sha256.New()
	h.Write([]byte("sparkdream:post_completion_audit:v1:"))
	if k.late.beacon != nil {
		if epoch := k.late.beacon.CurrentEpoch(ctx); epoch > 0 {
			if seed, ok := k.late.beacon.BeaconKey(ctx, epoch-1); ok && len(seed) > 0 {
				h.Write(seed)
			}
		}
	}
	h.Write(sdkCtx.HeaderHash())
	var buf [16]byte
	binary.BigEndian.PutUint64(buf[:8], initiative.Id)
	binary.BigEndian.PutUint64(buf[8:], commontypes.Saturate[uint64](sdkCtx.BlockHeight()))
	h.Write(buf[:])
	sum := h.Sum(nil)

	roll := binary.BigEndian.Uint64(sum[:8]) % 10000
	if roll >= uint64(params.PostCompletionAuditBps) {
		return
	}

	deadlineEpochs := params.InterimDeadlineEpochs
	if deadlineEpochs <= 0 {
		deadlineEpochs = 7
	}
	deadline := sdkCtx.BlockHeight() + (deadlineEpochs * params.EpochBlocks)
	// All or nothing: a failure here is logged and the completion goes on, so
	// without the cache context a half-written interim (stored, not indexed)
	// would be committed with it.
	cacheCtx, writeCache := sdkCtx.CacheContext()
	interimID, err := k.CreateSystemInterimWork(
		cacheCtx,
		types.InterimType_INTERIM_TYPE_AUDIT,
		[]string{k.GetAuthorityString()},
		"commons",
		initiative.Id,
		"initiative_audit",
		types.InterimComplexity_INTERIM_COMPLEXITY_STANDARD,
		deadline,
	)
	if err != nil {
		sdkCtx.Logger().Error("failed to create random post-completion audit interim",
			"initiative_id", initiative.Id, "error", err)
		return
	}
	writeCache()

	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		"initiative_post_completion_audit_triggered",
		sdk.NewAttribute("initiative_id", fmt.Sprintf("%d", initiative.Id)),
		sdk.NewAttribute("interim_id", fmt.Sprintf("%d", interimID)),
		sdk.NewAttribute("spark_paid", totalSparkPaid.String()),
	))
}

// hadSubstantiveChallenge reports whether initiativeID faced at least one
// staked (non-anonymous) or upheld challenge. Weak rejected zero-stake
// anonymous self-challenges do not exempt SPARK-paying work from random audits.
func (k Keeper) hadSubstantiveChallenge(ctx context.Context, initiativeID uint64) (bool, error) {
	found := false
	rng := collections.NewPrefixedPairRange[uint64, uint64](initiativeID)
	err := k.ChallengesByInitiative.Walk(ctx, rng, func(key collections.Pair[uint64, uint64]) (bool, error) {
		c, gErr := k.Challenge.Get(ctx, key.K2())
		if errors.Is(gErr, collections.ErrNotFound) {
			return false, nil
		}
		if gErr != nil {
			return true, gErr
		}
		if !c.Anonymous || c.Status == types.ChallengeStatus_CHALLENGE_STATUS_UPHELD {
			found = true
			return true, nil
		}
		return false, nil
	})
	return found, err
}

// hasAnonymousChallengeForRound reports whether an anonymous challenge was
// already filed against initiativeID in the given reviewRound (caps anonymous
// challenges per review round via the ChallengesByInitiative index).
func (k Keeper) hasAnonymousChallengeForRound(ctx context.Context, initiativeID uint64, reviewRound uint32) (bool, error) {
	found := false
	rng := collections.NewPrefixedPairRange[uint64, uint64](initiativeID)
	err := k.ChallengesByInitiative.Walk(ctx, rng, func(key collections.Pair[uint64, uint64]) (bool, error) {
		c, gErr := k.Challenge.Get(ctx, key.K2())
		if errors.Is(gErr, collections.ErrNotFound) {
			return false, nil
		}
		if gErr != nil {
			return true, gErr
		}
		if c.Anonymous && c.ReviewRound == reviewRound {
			found = true
			return true, nil
		}
		return false, nil
	})
	return found, err
}
