package keeper

import (
	"context"
	"errors"
	"sort"

	"sparkdream/x/rep/types"

	"cosmossdk.io/collections"
)

// Index maintenance functions for secondary indexes.
// These must be called whenever the primary records are created, updated, or deleted.

// Initiative Index Management

// AddInitiativeToStatusIndex adds an initiative to the status index
// and, for an IN_REVIEW initiative, a completion due-queue entry at its
// challenge period end (due_queue.go).
func (k Keeper) AddInitiativeToStatusIndex(ctx context.Context, initiative types.Initiative) error {
	if initiative.Status == types.InitiativeStatus_INITIATIVE_STATUS_IN_REVIEW {
		if err := enqueueDue(ctx, k.InitiativeCompletionDue, initiative.ChallengePeriodEnd, initiative.Id); err != nil {
			return err
		}
	}
	return k.InitiativesByStatus.Set(ctx, collections.Join(int32(initiative.Status), initiative.Id))
}

// RemoveInitiativeFromStatusIndex removes an initiative from the status index
func (k Keeper) RemoveInitiativeFromStatusIndex(ctx context.Context, status types.InitiativeStatus, id uint64) error {
	return k.InitiativesByStatus.Remove(ctx, collections.Join(int32(status), id))
}

// UpdateInitiativeStatusIndex updates the status index when initiative status changes
func (k Keeper) UpdateInitiativeStatusIndex(ctx context.Context, oldStatus, newStatus types.InitiativeStatus, id uint64) error {
	if oldStatus == newStatus {
		return nil
	}
	// Remove from old status index
	if err := k.RemoveInitiativeFromStatusIndex(ctx, oldStatus, id); err != nil {
		// Ignore not found errors (index might not exist for old initiatives)
		if !isNotFoundError(err) {
			return err
		}
	}
	// Entering review: queue a completion check. The record may not carry
	// its new challenge period end yet, so the entry is due at once and the
	// sweep re-queues it at the real deadline.
	if newStatus == types.InitiativeStatus_INITIATIVE_STATUS_IN_REVIEW {
		if err := enqueueDue(ctx, k.InitiativeCompletionDue, 0, id); err != nil {
			return err
		}
	}
	// Add to new status index
	return k.InitiativesByStatus.Set(ctx, collections.Join(int32(newStatus), id))
}

// IterateInitiativesByStatus iterates over initiatives with a specific status
func (k Keeper) IterateInitiativesByStatus(ctx context.Context, status types.InitiativeStatus, fn func(id uint64) bool) error {
	rng := collections.NewPrefixedPairRange[int32, uint64](int32(status))
	return k.InitiativesByStatus.Walk(ctx, rng, func(key collections.Pair[int32, uint64]) (stop bool, err error) {
		return fn(key.K2()), nil
	})
}

// IterateInitiativesByStatuses iterates over initiatives with any of the given statuses
func (k Keeper) IterateInitiativesByStatuses(ctx context.Context, statuses []types.InitiativeStatus, fn func(id uint64, initiative types.Initiative) bool) error {
	for _, status := range statuses {
		err := k.IterateInitiativesByStatus(ctx, status, func(id uint64) bool {
			initiative, err := k.Initiative.Get(ctx, id)
			if err != nil {
				return false // Skip if not found
			}
			return fn(id, initiative)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Interim Index Management

// isLiveInterimStatus reports whether an interim is still open: PENDING or
// IN_PROGRESS, the two statuses the pending sweeps and the per-member caps
// look at.
func isLiveInterimStatus(s types.InterimStatus) bool {
	return s == types.InterimStatus_INTERIM_STATUS_PENDING ||
		s == types.InterimStatus_INTERIM_STATUS_IN_PROGRESS
}

// AddInterimToStatusIndex adds an interim to the status index and, when it
// is live, to the per-assignee index and the deadline due queue
// (due_queue.go). Called at creation and for every imported interim at
// InitGenesis, so both derived indexes are rebuilt from the primary record.
func (k Keeper) AddInterimToStatusIndex(ctx context.Context, interim types.Interim) error {
	if isLiveInterimStatus(interim.Status) {
		if err := enqueueDue(ctx, k.InterimDeadlineDue, interim.Deadline, interim.Id); err != nil {
			return err
		}
		if err := k.syncInterimAssigneeIndex(ctx, types.Interim{}, interim); err != nil {
			return err
		}
	}
	return k.InterimsByStatus.Set(ctx, collections.Join(int32(interim.Status), interim.Id))
}

// syncInterimAssigneeIndex brings InterimsByAssignee in line with a write of
// the interim: every assignee of a live interim has an entry, nobody else
// does. Removals are idempotent, so a half-indexed record is repaired by the
// next write.
func (k Keeper) syncInterimAssigneeIndex(ctx context.Context, before, after types.Interim) error {
	if !isLiveInterimStatus(after.Status) {
		for _, a := range append(append([]string{}, before.Assignees...), after.Assignees...) {
			if err := k.InterimsByAssignee.Remove(ctx, collections.Join(a, after.Id)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, a := range before.Assignees {
		if !AddressesMatch(after.Assignees, a) {
			if err := k.InterimsByAssignee.Remove(ctx, collections.Join(a, after.Id)); err != nil {
				return err
			}
		}
	}
	for _, a := range after.Assignees {
		if err := k.InterimsByAssignee.Set(ctx, collections.Join(a, after.Id)); err != nil {
			return err
		}
	}
	return nil
}

// LiveInterimIDsForAddresses returns, in ascending id order without
// duplicates, every live interim on which any of the addresses is an
// assignee. One prefix walk per address: the cost is the member's own
// interims, not the chain's.
func (k Keeper) LiveInterimIDsForAddresses(ctx context.Context, addrs []string) ([]uint64, error) {
	seen := map[uint64]struct{}{}
	var ids []uint64
	for _, a := range addrs {
		rng := collections.NewPrefixedPairRange[string, uint64](a)
		if err := k.InterimsByAssignee.Walk(ctx, rng, func(key collections.Pair[string, uint64]) (bool, error) {
			if _, dup := seen[key.K2()]; !dup {
				seen[key.K2()] = struct{}{}
				ids = append(ids, key.K2())
			}
			return false, nil
		}); err != nil {
			return nil, err
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

// RemoveInterimFromStatusIndex removes an interim from the status index
func (k Keeper) RemoveInterimFromStatusIndex(ctx context.Context, status types.InterimStatus, id uint64) error {
	return k.InterimsByStatus.Remove(ctx, collections.Join(int32(status), id))
}

// UpdateInterimStatusIndex updates the status index when interim status changes
func (k Keeper) UpdateInterimStatusIndex(ctx context.Context, oldStatus, newStatus types.InterimStatus, id uint64) error {
	if oldStatus == newStatus {
		return nil
	}
	if err := k.RemoveInterimFromStatusIndex(ctx, oldStatus, id); err != nil {
		if !isNotFoundError(err) {
			return err
		}
	}
	// Re-entering a live status (not a path the module takes today): queue a
	// deadline check at once; the sweep re-queues it at the real deadline.
	if isLiveInterimStatus(newStatus) && !isLiveInterimStatus(oldStatus) {
		if err := enqueueDue(ctx, k.InterimDeadlineDue, 0, id); err != nil {
			return err
		}
	}
	return k.InterimsByStatus.Set(ctx, collections.Join(int32(newStatus), id))
}

// IterateInterimsByStatus iterates over interims with a specific status
func (k Keeper) IterateInterimsByStatus(ctx context.Context, status types.InterimStatus, fn func(id uint64) bool) error {
	rng := collections.NewPrefixedPairRange[int32, uint64](int32(status))
	return k.InterimsByStatus.Walk(ctx, rng, func(key collections.Pair[int32, uint64]) (stop bool, err error) {
		return fn(key.K2()), nil
	})
}

// IterateInterimsByStatuses iterates over interims with any of the given statuses
func (k Keeper) IterateInterimsByStatuses(ctx context.Context, statuses []types.InterimStatus, fn func(id uint64, interim types.Interim) bool) error {
	for _, status := range statuses {
		err := k.IterateInterimsByStatus(ctx, status, func(id uint64) bool {
			interim, err := k.Interim.Get(ctx, id)
			if err != nil {
				return false
			}
			return fn(id, interim)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// JuryReview Index Management

// AddJuryReviewToVerdictIndex adds a jury review to the verdict index
func (k Keeper) AddJuryReviewToVerdictIndex(ctx context.Context, review types.JuryReview) error {
	return k.JuryReviewsByVerdict.Set(ctx, collections.Join(int32(review.Verdict), review.Id))
}

// RemoveJuryReviewFromVerdictIndex removes a jury review from the verdict index
func (k Keeper) RemoveJuryReviewFromVerdictIndex(ctx context.Context, verdict types.Verdict, id uint64) error {
	return k.JuryReviewsByVerdict.Remove(ctx, collections.Join(int32(verdict), id))
}

// UpdateJuryReviewVerdictIndex updates the verdict index when verdict changes
func (k Keeper) UpdateJuryReviewVerdictIndex(ctx context.Context, oldVerdict, newVerdict types.Verdict, id uint64) error {
	if oldVerdict == newVerdict {
		return nil
	}
	if err := k.RemoveJuryReviewFromVerdictIndex(ctx, oldVerdict, id); err != nil {
		if !isNotFoundError(err) {
			return err
		}
	}
	return k.JuryReviewsByVerdict.Set(ctx, collections.Join(int32(newVerdict), id))
}

// AddJuryReviewToJurorIndex indexes a review under every juror seated on it,
// so a juror can find their summons without scanning all reviews. Seatings are
// the only writer; entries are left in place after resolution so a juror can
// also see their service history, and callers filter on verdict.
func (k Keeper) AddJuryReviewToJurorIndex(ctx context.Context, review types.JuryReview) error {
	for _, juror := range review.Jurors {
		if juror == "" {
			continue
		}
		if err := k.JuryReviewsByJuror.Set(ctx, collections.Join(juror, review.Id)); err != nil {
			return err
		}
	}
	return nil
}

// RemoveJuryReviewFromJurorIndex drops one juror's entry — used when a seat is
// vacated rather than when a review resolves.
func (k Keeper) RemoveJuryReviewFromJurorIndex(ctx context.Context, juror string, id uint64) error {
	return k.JuryReviewsByJuror.Remove(ctx, collections.Join(juror, id))
}

// IterateJuryReviewsByJuror iterates the reviews a juror has been seated on.
func (k Keeper) IterateJuryReviewsByJuror(ctx context.Context, juror string, fn func(id uint64, review types.JuryReview) bool) error {
	rng := collections.NewPrefixedPairRange[string, uint64](juror)
	return k.JuryReviewsByJuror.Walk(ctx, rng, func(key collections.Pair[string, uint64]) (stop bool, err error) {
		review, err := k.JuryReview.Get(ctx, key.K2())
		if err != nil {
			return false, nil // Skip if not found
		}
		return fn(key.K2(), review), nil
	})
}

// IterateJuryReviewsByVerdict iterates over jury reviews with a specific verdict
func (k Keeper) IterateJuryReviewsByVerdict(ctx context.Context, verdict types.Verdict, fn func(id uint64, review types.JuryReview) bool) error {
	rng := collections.NewPrefixedPairRange[int32, uint64](int32(verdict))
	return k.JuryReviewsByVerdict.Walk(ctx, rng, func(key collections.Pair[int32, uint64]) (stop bool, err error) {
		review, err := k.JuryReview.Get(ctx, key.K2())
		if err != nil {
			return false, nil // Skip if not found
		}
		return fn(key.K2(), review), nil
	})
}

// Stake Index Management

// AddStakeToTargetIndex adds a stake to the target index and to the
// by-staker index. Every stake record is written alongside this call and
// removed alongside RemoveStakeFromTargetIndex, so both indexes stay in step.
func (k Keeper) AddStakeToTargetIndex(ctx context.Context, stake types.Stake) error {
	if err := k.StakesByTarget.Set(ctx, collections.Join3(int32(stake.TargetType), stake.TargetId, stake.Id)); err != nil {
		return err
	}
	return k.StakesByStaker.Set(ctx, collections.Join(stake.Staker, stake.Id))
}

// RemoveStakeFromTargetIndex removes a stake from the target and by-staker
// indexes.
func (k Keeper) RemoveStakeFromTargetIndex(ctx context.Context, stake types.Stake) error {
	if err := k.StakesByTarget.Remove(ctx, collections.Join3(int32(stake.TargetType), stake.TargetId, stake.Id)); err != nil {
		return err
	}
	return k.StakesByStaker.Remove(ctx, collections.Join(stake.Staker, stake.Id))
}

// stakesOfMember returns every stake record held by the member under any
// address it ever had (stake records keep the address they were opened
// under). Reads the by-staker index, so the cost is the member's own stake
// count, not the chain's.
func (k Keeper) stakesOfMember(ctx context.Context, member string) ([]types.Stake, error) {
	var out []types.Stake
	for _, addr := range k.AllAddressesOf(ctx, member) {
		rng := collections.NewPrefixedPairRange[string, uint64](addr)
		if err := k.StakesByStaker.Walk(ctx, rng, func(key collections.Pair[string, uint64]) (bool, error) {
			stake, err := k.Stake.Get(ctx, key.K2())
			if err != nil {
				if errors.Is(err, collections.ErrNotFound) {
					return false, nil // stale index entry
				}
				// The reviewer conflict gate decides on this list: a
				// stake that cannot be read must not look like no stake.
				return true, err
			}
			out = append(out, stake)
			return false, nil
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// addPendingInvitation / removePendingInvitation keep the PENDING invitation
// index (expiry sweep) in step with the invitation's status. Keyed by
// (created_epoch, id): the acceptance window is counted in epochs.
func (k Keeper) addPendingInvitation(ctx context.Context, inv types.Invitation) error {
	return k.PendingInvitations.Set(ctx, collections.Join(inv.CreatedEpoch, inv.Id))
}

func (k Keeper) removePendingInvitation(ctx context.Context, inv types.Invitation) error {
	return k.PendingInvitations.Remove(ctx, collections.Join(inv.CreatedEpoch, inv.Id))
}

// GetStakesByTarget returns all stakes for a specific target using the index
func (k Keeper) GetStakesByTarget(ctx context.Context, targetType types.StakeTargetType, targetID uint64) ([]types.Stake, error) {
	var stakes []types.Stake

	// Use prefix range to get all stakes for this target
	rng := collections.NewSuperPrefixedTripleRange[int32, uint64, uint64](int32(targetType), targetID)
	err := k.StakesByTarget.Walk(ctx, rng, func(key collections.Triple[int32, uint64, uint64]) (stop bool, err error) {
		stakeID := key.K3()
		stake, err := k.Stake.Get(ctx, stakeID)
		if err != nil {
			return false, nil // Skip if not found (stale index entry)
		}
		stakes = append(stakes, stake)
		return false, nil
	})
	if err != nil {
		return nil, err
	}

	return stakes, nil
}

// Challenge Index Management

// AddChallengeToStatusIndex adds a challenge to the status index
// and, for an ACTIVE challenge, a response due-queue entry at its response
// deadline (due_queue.go).
func (k Keeper) AddChallengeToStatusIndex(ctx context.Context, challenge types.Challenge) error {
	if challenge.Status == types.ChallengeStatus_CHALLENGE_STATUS_ACTIVE {
		if err := enqueueDue(ctx, k.ChallengeResponseDue, challenge.ResponseDeadline, challenge.Id); err != nil {
			return err
		}
	}
	return k.ChallengesByStatus.Set(ctx, collections.Join(int32(challenge.Status), challenge.Id))
}

// RemoveChallengeFromStatusIndex removes a challenge from the status index
func (k Keeper) RemoveChallengeFromStatusIndex(ctx context.Context, status types.ChallengeStatus, id uint64) error {
	return k.ChallengesByStatus.Remove(ctx, collections.Join(int32(status), id))
}

// UpdateChallengeStatusIndex updates the status index when challenge status changes
func (k Keeper) UpdateChallengeStatusIndex(ctx context.Context, oldStatus, newStatus types.ChallengeStatus, id uint64) error {
	if oldStatus == newStatus {
		return nil
	}
	if err := k.RemoveChallengeFromStatusIndex(ctx, oldStatus, id); err != nil {
		if !isNotFoundError(err) {
			return err
		}
	}
	if newStatus == types.ChallengeStatus_CHALLENGE_STATUS_ACTIVE {
		if err := enqueueDue(ctx, k.ChallengeResponseDue, 0, id); err != nil {
			return err
		}
	}
	return k.ChallengesByStatus.Set(ctx, collections.Join(int32(newStatus), id))
}

// IterateChallengesByStatus iterates over challenges with a specific status
func (k Keeper) IterateChallengesByStatus(ctx context.Context, status types.ChallengeStatus, fn func(id uint64, challenge types.Challenge) bool) error {
	rng := collections.NewPrefixedPairRange[int32, uint64](int32(status))
	return k.ChallengesByStatus.Walk(ctx, rng, func(key collections.Pair[int32, uint64]) (stop bool, err error) {
		challenge, err := k.Challenge.Get(ctx, key.K2())
		if err != nil {
			return false, nil // Skip if not found
		}
		return fn(key.K2(), challenge), nil
	})
}

// Project Index Management

// AddProjectToStatusIndex adds a project to the status index and, for a
// PROPOSED project, to the per-creator index and the expiry due queue
// (due_queue.go). Called at creation and at InitGenesis.
func (k Keeper) AddProjectToStatusIndex(ctx context.Context, project types.Project) error {
	if project.Status == types.ProjectStatus_PROJECT_STATUS_PROPOSED {
		if err := enqueueDue(ctx, k.ProjectExpiryDue, project.ExpiryBlockHeight, project.Id); err != nil {
			return err
		}
		if err := k.ProposedProjectsByCreator.Set(ctx, collections.Join(project.Creator, project.Id)); err != nil {
			return err
		}
	}
	return k.ProjectsByStatus.Set(ctx, collections.Join(int32(project.Status), project.Id))
}

// CountProposedProjectsForCreator returns how many PROPOSED projects the
// member behind creator holds, under the address they sign with today and
// any recent alias (a project keeps the creator address it was proposed
// under).
func (k Keeper) CountProposedProjectsForCreator(ctx context.Context, creator string) (uint32, error) {
	var count uint32
	for _, a := range k.RecentAddressesOf(ctx, creator) {
		rng := collections.NewPrefixedPairRange[string, uint64](a)
		if err := k.ProposedProjectsByCreator.Walk(ctx, rng, func(collections.Pair[string, uint64]) (bool, error) {
			count++
			return false, nil
		}); err != nil {
			return 0, err
		}
	}
	return count, nil
}

// RemoveProjectFromStatusIndex removes a project from the status index.
func (k Keeper) RemoveProjectFromStatusIndex(ctx context.Context, status types.ProjectStatus, id uint64) error {
	return k.ProjectsByStatus.Remove(ctx, collections.Join(int32(status), id))
}

// UpdateProjectStatusIndex updates the status index when a project's status changes.
// Idempotent for the not-found case so existing genesis state (without an index
// entry yet) and re-runs don't error.
func (k Keeper) UpdateProjectStatusIndex(ctx context.Context, oldStatus, newStatus types.ProjectStatus, id uint64) error {
	if oldStatus == newStatus {
		return nil
	}
	if err := k.RemoveProjectFromStatusIndex(ctx, oldStatus, id); err != nil {
		if !isNotFoundError(err) {
			return err
		}
	}
	// The per-creator index holds PROPOSED projects only. Callers persist
	// the project before updating its index, so the record is readable here.
	if oldStatus == types.ProjectStatus_PROJECT_STATUS_PROPOSED || newStatus == types.ProjectStatus_PROJECT_STATUS_PROPOSED {
		project, err := k.Project.Get(ctx, id)
		if err != nil {
			return err
		}
		key := collections.Join(project.Creator, id)
		if newStatus == types.ProjectStatus_PROJECT_STATUS_PROPOSED {
			if err := enqueueDue(ctx, k.ProjectExpiryDue, 0, id); err != nil {
				return err
			}
			if err := k.ProposedProjectsByCreator.Set(ctx, key); err != nil {
				return err
			}
		} else if err := k.ProposedProjectsByCreator.Remove(ctx, key); err != nil {
			return err
		}
	}
	return k.ProjectsByStatus.Set(ctx, collections.Join(int32(newStatus), id))
}

// IterateProjectsByStatus iterates over projects with a specific status. The
// callback receives both the id and the hydrated project. Returning true from
// the callback stops iteration.
func (k Keeper) IterateProjectsByStatus(ctx context.Context, status types.ProjectStatus, fn func(id uint64, project types.Project) bool) error {
	rng := collections.NewPrefixedPairRange[int32, uint64](int32(status))
	return k.ProjectsByStatus.Walk(ctx, rng, func(key collections.Pair[int32, uint64]) (stop bool, err error) {
		project, err := k.Project.Get(ctx, key.K2())
		if err != nil {
			return false, nil // Skip if not found (stale index entry)
		}
		return fn(key.K2(), project), nil
	})
}

// Helper to check if error is "not found"
func isNotFoundError(err error) bool {
	return err != nil && err.Error() == "not found"
}
