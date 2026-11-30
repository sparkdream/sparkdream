package keeper_test

import (
	"fmt"
	"testing"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// Anonymous challenges are free (zero stake) and name no challenger, so the
// self-challenge and affiliation rules cannot be applied to them. These tests
// pin what keeps them from being used against the work they protect; see
// "Anonymous Challenge Flow" in docs/x-rep-spec.md.

// challengeCase is one submitted initiative with an assignee, a funded named
// challenger and, optionally, a pool of eligible jurors.
type challengeCase struct {
	f          *fixture
	initID     uint64
	assignee   sdk.AccAddress
	challenger sdk.AccAddress
}

func newChallengeCase(t *testing.T, jurors int) *challengeCase {
	t.Helper()
	f := initFixture(t)
	k, ctx := f.keeper, f.ctx

	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	params.JurySize = 5
	params.JurySuperMajority = math.LegacyNewDecWithPrec(67, 2)
	params.MinJurorReputation = math.LegacyNewDec(50)
	require.NoError(t, k.Params.Set(ctx, params))

	mkMember := func(addr sdk.AccAddress, rep map[string]string) {
		require.NoError(t, k.Member.Set(ctx, addr.String(), types.Member{
			Address:          addr.String(),
			DreamBalance:     keeper.PtrInt(math.ZeroInt()),
			StakedDream:      keeper.PtrInt(math.ZeroInt()),
			LifetimeEarned:   keeper.PtrInt(math.ZeroInt()),
			LifetimeBurned:   keeper.PtrInt(math.ZeroInt()),
			ReputationScores: rep,
		}))
	}

	// The project creator and the approver are parties, so their reputation
	// stays under the juror floor and the pool is exactly `jurors`.
	creator := sdk.AccAddress([]byte("ach-proj-creator"))
	mkMember(creator, map[string]string{"coding": "10.0"})
	projectID, err := k.CreateProject(ctx, creator, "AchProj", "Desc", []string{"coding"},
		types.ProjectCategory_PROJECT_CATEGORY_INFRASTRUCTURE, "technical",
		math.NewInt(50000), math.NewInt(5000), false)
	require.NoError(t, err)
	require.NoError(t, k.ApproveProject(ctx, projectID, sdk.AccAddress([]byte("ach-approver-addr")),
		math.NewInt(50000), math.NewInt(5000)))

	assignee := sdk.AccAddress([]byte("ach-assignee-aaa"))
	mkMember(assignee, map[string]string{"coding": "1000.0"})
	initID, err := k.CreateInitiative(ctx, assignee, projectID, "AchInit", "D", []string{"coding"},
		types.InitiativeTier_INITIATIVE_TIER_STANDARD,
		types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(150))
	require.NoError(t, err)
	require.NoError(t, k.MintDREAM(ctx, assignee, math.NewInt(1000000)))
	require.NoError(t, k.AssignInitiativeToMember(ctx, initID, assignee))
	require.NoError(t, k.SubmitInitiativeWork(ctx, initID, assignee, "URI"))

	challenger := sdk.AccAddress([]byte("ach-challenger-a"))
	mkMember(challenger, map[string]string{})
	require.NoError(t, k.MintDREAM(ctx, challenger, math.NewInt(1000000000)))

	for i := 0; i < jurors; i++ {
		mkMember(sdk.AccAddress([]byte(fmt.Sprintf("%-16.16s", fmt.Sprintf("ach-juror-%d", i)))),
			map[string]string{"coding": "100.0"})
	}
	return &challengeCase{f: f, initID: initID, assignee: assignee, challenger: challenger}
}

// file opens a challenge: anonymous through the shield context, or named with
// the minimum stake.
func (c *challengeCase) file(t *testing.T, anonymous bool) uint64 {
	t.Helper()
	k, ctx := c.f.keeper, c.f.ctx
	if anonymous {
		shieldCtx := ctx.WithValue(commontypes.ContextKeyShieldExec, true)
		id, err := k.CreateChallenge(shieldCtx, authtypes.NewModuleAddress("shield"), c.initID, "anonymous claim", nil, math.ZeroInt())
		require.NoError(t, err)
		return id
	}
	params, err := k.Params.Get(ctx)
	require.NoError(t, err)
	id, err := k.CreateChallenge(ctx, c.challenger, c.initID, "named claim", nil, params.MinChallengeStake)
	require.NoError(t, err)
	return id
}

func (c *challengeCase) initiative(t *testing.T) types.Initiative {
	t.Helper()
	initiative, err := c.f.keeper.GetInitiative(c.f.ctx, c.initID)
	require.NoError(t, err)
	return initiative
}

func (c *challengeCase) challenge(t *testing.T, id uint64) types.Challenge {
	t.Helper()
	ch, err := c.f.keeper.GetChallenge(c.f.ctx, id)
	require.NoError(t, err)
	return ch
}

func (c *challengeCase) assigneeRep(t *testing.T) string {
	t.Helper()
	m, err := c.f.keeper.Member.Get(c.f.ctx, c.assignee.String())
	require.NoError(t, err)
	return m.ReputationScores["coding"]
}

// A rejected challenge gives back the part of the challenge window it used.
// Without that, a weak challenge filed as the window opens (free when
// anonymous, and open to the assignee) ran the window down while no other
// challenge could be filed.
func TestRejectedChallengeRestoresTheChallengeWindow(t *testing.T) {
	const held = int64(37)
	tests := []struct {
		name       string
		anonymous  bool
		openWindow bool // challenge IN_REVIEW work; otherwise SUBMITTED
	}{
		{"anonymous challenge on work in its window", true, true},
		{"named challenge on work in its window", false, true},
		{"anonymous challenge on submitted work", true, false},
		{"named challenge on submitted work", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := newChallengeCase(t, 0)
			k := c.f.keeper
			if tc.openWindow {
				require.NoError(t, k.TransitionToChallengePeriod(c.f.ctx, c.initID))
			}
			before := c.initiative(t)
			chalID := c.file(t, tc.anonymous)

			c.f.ctx = c.f.ctx.WithBlockHeight(c.f.ctx.BlockHeight() + held)
			require.NoError(t, k.RejectChallenge(c.f.ctx, chalID))

			after := c.initiative(t)
			if !tc.openWindow {
				// The window had not opened; it opens in full later.
				require.Equal(t, types.InitiativeStatus_INITIATIVE_STATUS_SUBMITTED, after.Status)
				require.Zero(t, after.ChallengePeriodEnd)
				return
			}
			require.Equal(t, types.InitiativeStatus_INITIATIVE_STATUS_IN_REVIEW, after.Status)
			require.NotZero(t, before.ChallengePeriodEnd)
			require.Equal(t, before.ChallengePeriodEnd+held, after.ChallengePeriodEnd)

			// The work cannot complete at the old end of the window.
			atOldEnd := c.f.ctx.WithBlockHeight(before.ChallengePeriodEnd)
			require.ErrorIs(t, k.CompleteInitiative(atOldEnd, c.initID), types.ErrChallengePeriodActive)
			// And another challenge is accepted in the time given back.
			c.f.ctx = atOldEnd
			_ = c.file(t, false)
			require.Equal(t, types.InitiativeStatus_INITIATIVE_STATUS_CHALLENGED, c.initiative(t).Status)
		})
	}
}

// The rejection paths that do not go through a jury verdict restore the
// window too: the adjudication interim timing out.
func TestAdjudicationTimeoutRestoresTheChallengeWindow(t *testing.T) {
	c := newChallengeCase(t, 0)
	k := c.f.keeper
	require.NoError(t, k.TransitionToChallengePeriod(c.f.ctx, c.initID))
	before := c.initiative(t)
	chalID := c.file(t, true)

	// No juror is eligible, so the response escalates to the committee.
	require.NoError(t, k.RespondToChallenge(c.f.ctx, chalID, c.assignee, "the work is fine", nil))
	require.Equal(t, types.ChallengeStatus_CHALLENGE_STATUS_IN_JURY_REVIEW, c.challenge(t, chalID).Status)
	interimID := adjudicationInterimFor(t, c)

	c.f.ctx = c.f.ctx.WithBlockHeight(c.f.ctx.BlockHeight() + 50)
	require.NoError(t, k.ExpireInterim(c.f.ctx, interimID))

	require.Equal(t, types.ChallengeStatus_CHALLENGE_STATUS_REJECTED, c.challenge(t, chalID).Status)
	after := c.initiative(t)
	require.Equal(t, types.InitiativeStatus_INITIATIVE_STATUS_IN_REVIEW, after.Status)
	require.Equal(t, before.ChallengePeriodEnd+50, after.ChallengePeriodEnd)
}

func adjudicationInterimFor(t *testing.T, c *challengeCase) uint64 {
	t.Helper()
	var id uint64
	require.NoError(t, c.f.keeper.Interim.Walk(c.f.ctx, nil, func(key uint64, im types.Interim) (bool, error) {
		if im.Type == types.InterimType_INTERIM_TYPE_ADJUDICATION && im.ReferenceId == c.initID {
			id = key
			return true, nil
		}
		return false, nil
	}))
	require.NotZero(t, id, "an adjudication interim was raised")
	return id
}

// An anonymous challenge is never upheld without a verdict. A named one the
// assignee does not answer keeps the default uphold.
func TestUnansweredChallengeAtTheResponseDeadline(t *testing.T) {
	tests := []struct {
		name          string
		anonymous     bool
		jurors        int
		respondEmpty  bool // the assignee answers with an empty response instead of staying silent
		wantChallenge types.ChallengeStatus
		wantInit      types.InitiativeStatus
		wantJury      bool
		wantInterim   bool
		wantSlashed   bool
	}{
		{
			name: "anonymous, jurors available: sent to the jury", anonymous: true, jurors: 5,
			wantChallenge: types.ChallengeStatus_CHALLENGE_STATUS_IN_JURY_REVIEW,
			wantInit:      types.InitiativeStatus_INITIATIVE_STATUS_CHALLENGED, wantJury: true,
		},
		{
			name: "anonymous, no juror eligible: sent to the committee", anonymous: true, jurors: 0,
			wantChallenge: types.ChallengeStatus_CHALLENGE_STATUS_IN_JURY_REVIEW,
			wantInit:      types.InitiativeStatus_INITIATIVE_STATUS_CHALLENGED, wantInterim: true,
		},
		{
			name: "anonymous, empty response: sent to the jury, not conceded", anonymous: true, jurors: 5, respondEmpty: true,
			wantChallenge: types.ChallengeStatus_CHALLENGE_STATUS_IN_JURY_REVIEW,
			wantInit:      types.InitiativeStatus_INITIATIVE_STATUS_CHALLENGED, wantJury: true,
		},
		{
			name: "named: upheld by default", anonymous: false, jurors: 5,
			wantChallenge: types.ChallengeStatus_CHALLENGE_STATUS_UPHELD,
			wantInit:      types.InitiativeStatus_INITIATIVE_STATUS_REJECTED, wantSlashed: true,
		},
		{
			name: "named, empty response: conceded", anonymous: false, jurors: 5, respondEmpty: true,
			wantChallenge: types.ChallengeStatus_CHALLENGE_STATUS_UPHELD,
			wantInit:      types.InitiativeStatus_INITIATIVE_STATUS_REJECTED, wantSlashed: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := newChallengeCase(t, tc.jurors)
			k := c.f.keeper
			repBefore := c.assigneeRep(t)
			chalID := c.file(t, tc.anonymous)

			if tc.respondEmpty {
				require.NoError(t, k.RespondToChallenge(c.f.ctx, chalID, c.assignee, "", nil))
			} else {
				deadline := c.challenge(t, chalID).ResponseDeadline
				require.Greater(t, deadline, c.f.ctx.BlockHeight())
				c.f.ctx = c.f.ctx.WithBlockHeight(deadline)
				k.SweepDueChallengeResponses(c.f.ctx)
			}

			require.Equal(t, tc.wantChallenge, c.challenge(t, chalID).Status)
			require.Equal(t, tc.wantInit, c.initiative(t).Status)
			if tc.wantSlashed {
				require.NotEqual(t, repBefore, c.assigneeRep(t))
			} else {
				require.Equal(t, repBefore, c.assigneeRep(t), "no verdict, no slash")
			}

			var review *types.JuryReview
			k.IterateActiveJuryReviews(c.f.ctx, func(_ int64, r types.JuryReview) bool {
				if r.ChallengeId == chalID {
					cp := r
					review = &cp
					return true
				}
				return false
			})
			if tc.wantJury {
				require.NotNil(t, review, "a pending jury review was opened")
				require.Equal(t, uint32(5), review.PendingSeats)
				require.Empty(t, review.AssigneeResponse)
			} else {
				require.Nil(t, review)
			}
			if tc.wantInterim {
				_ = adjudicationInterimFor(t, c)
			}

			// The sweep is done with it: a second pass changes nothing.
			c.f.ctx = c.f.ctx.WithBlockHeight(c.f.ctx.BlockHeight() + 1)
			k.SweepDueChallengeResponses(c.f.ctx)
			require.Equal(t, tc.wantChallenge, c.challenge(t, chalID).Status)
		})
	}
}

// A rejected anonymous challenge credits no reviewer with an upheld verdict;
// a rejected named one still does. It also still uses the round's one
// anonymous slot.
func TestRejectedAnonymousChallengeGivesNoReviewerCredit(t *testing.T) {
	const reviewerRole = types.RoleType_ROLE_TYPE_INITIATIVE_REVIEWER
	tests := []struct {
		name       string
		anonymous  bool
		wantUpheld uint64
	}{
		{"anonymous", true, 0},
		{"named", false, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rf := setupReview(t, 1)
			k, ctx := rf.f.keeper, rf.f.ctx
			require.NoError(t, k.SubmitInitiativeReview(ctx, rf.initiative, rf.reviewer.String(), true, nil, "looks done"))

			var chalID uint64
			var err error
			shieldCtx := ctx.WithValue(commontypes.ContextKeyShieldExec, true)
			shieldAddr := authtypes.NewModuleAddress("shield")
			if tc.anonymous {
				chalID, err = k.CreateChallenge(shieldCtx, shieldAddr, rf.initiative, "anonymous claim", nil, math.ZeroInt())
			} else {
				params, pErr := k.Params.Get(ctx)
				require.NoError(t, pErr)
				challenger := sdk.AccAddress([]byte("rv-challenger----"))
				mkReviewMember(t, k, ctx, challenger, "0.0")
				require.NoError(t, k.MintDREAM(ctx, challenger, params.MinChallengeStake))
				chalID, err = k.CreateChallenge(ctx, challenger, rf.initiative, "named claim", nil, params.MinChallengeStake)
			}
			require.NoError(t, err)
			require.NoError(t, k.RejectChallenge(ctx, chalID))

			params, err := k.Params.Get(ctx)
			require.NoError(t, err)
			upheld, overturned := k.GetRoleWindowedAccuracy(ctx, reviewerRole, rf.reviewer.String(),
				k.CurrentReviewerRewardEpoch(ctx), params.ReviewerAccuracyWindowEpochs)
			require.Equal(t, tc.wantUpheld, upheld)
			require.Zero(t, overturned)

			if tc.anonymous {
				_, err = k.CreateChallenge(shieldCtx, shieldAddr, rf.initiative, "again", nil, math.ZeroInt())
				require.ErrorIs(t, err, types.ErrAnonymousChallengeAlreadyFiled,
					"a rejected anonymous challenge still uses the round's slot")
			}
		})
	}
}

// The jury of an anonymous challenge is paid the floor per seat, never the
// budget-scaled fee: no stake is burned against the mint.
func TestAnonymousChallengeJuryIsPaidTheFloor(t *testing.T) {
	tests := []struct {
		name      string
		anonymous bool
	}{
		{"anonymous", true},
		{"named", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sf := newSparkFixture(t)
			k, ctx := sf.f.keeper, sf.f.ctx
			params, err := k.Params.Get(ctx)
			require.NoError(t, err)

			projID := sf.project(t, 5000*dreamUnit, 0)
			initID, err := k.CreateInitiative(ctx, sf.creator, projID, "T", "D", []string{"tag"},
				types.InitiativeTier_INITIATIVE_TIER_STANDARD,
				types.InitiativeCategory_INITIATIVE_CATEGORY_FEATURE, math.NewInt(400*dreamUnit))
			require.NoError(t, err)
			require.NoError(t, k.AssignInitiativeToMember(ctx, initID, sf.assignee))
			require.NoError(t, k.SubmitInitiativeWork(ctx, initID, sf.assignee, "deliverable"))

			var chalID uint64
			if tc.anonymous {
				chalID, err = k.CreateChallenge(ctx.WithValue(commontypes.ContextKeyShieldExec, true),
					authtypes.NewModuleAddress("shield"), initID, "anonymous claim", nil, math.ZeroInt())
			} else {
				require.NoError(t, k.MintDREAM(ctx, sf.phoenix, params.MinChallengeStake))
				chalID, err = k.CreateChallenge(ctx, sf.phoenix, initID, "named claim", nil, params.MinChallengeStake)
			}
			require.NoError(t, err)

			juror := sf.aurora
			before, err := k.GetMember(ctx, juror)
			require.NoError(t, err)
			review := types.JuryReview{
				Id: 1, ChallengeId: chalID, InitiativeId: initID,
				Jurors: []string{juror.String()},
				Votes:  []*types.JurorVote{{Juror: juror.String(), Verdict: types.Verdict_VERDICT_REJECT_CHALLENGE}},
			}
			require.NoError(t, k.RewardJurors(ctx, review))
			after, err := k.GetMember(ctx, juror)
			require.NoError(t, err)
			paid := keeper.DerefInt(after.DreamBalance).Sub(keeper.DerefInt(before.DreamBalance))

			if tc.anonymous {
				require.Equal(t, params.MinJurorReward, paid)
			} else {
				require.True(t, paid.GT(params.MinJurorReward), "a staked challenge pays the budget-scaled fee, got %s", paid)
			}
		})
	}
}
