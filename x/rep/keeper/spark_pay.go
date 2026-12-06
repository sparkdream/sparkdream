package keeper

import (
	"context"
	"errors"
	"fmt"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// SPARK pay for completed initiatives (docs/x-rep-spec.md, "SPARK pay").
//
// DREAM is what a completed initiative mints; SPARK is never minted here.
// Every SPARK an assignee is paid was escrowed first, by one of two payers:
//
//   - a council treasury, when it approves a budget-backed project with
//     approved_spark > 0. The SPARK sits in ProjectSparkEscrowAddress, the
//     project's initiatives reserve from it (spark_reward) and the remainder
//     goes back to the treasury when the project ends.
//   - a sponsor, an active member or a group policy, who escrows their own
//     SPARK against one initiative (InitiativeSponsorship, held in
//     SponsorshipEscrowAddress). This is the only route to SPARK for work
//     under a permissionless project.
//
// Both are paid in full to the assignee at the point the DREAM reward and the
// initiative bounty are paid, so SPARK passes the same conviction, review and
// challenge-period conditions, and both go back where they came from on every
// other terminal path.

// sparkCoins is amount in the chain's bond denom.
func (k Keeper) sparkCoins(ctx context.Context, amount math.Int) sdk.Coins {
	return sdk.NewCoins(sdk.NewCoin(k.BondDenom(ctx), amount))
}

// projectSparkAvailable is the escrowed SPARK no initiative has reserved or
// been paid: approved - spent - allocated, never negative.
func projectSparkAvailable(project types.Project) math.Int {
	available := DerefInt(project.ApprovedSpark).Sub(DerefInt(project.SpentSpark)).Sub(DerefInt(project.AllocatedSpark))
	if available.IsNegative() {
		return math.ZeroInt()
	}
	return available
}

// escrowProjectSpark moves the approved SPARK from the approving treasury to
// the project SPARK escrow. Called by ApproveProject, before the project is
// stored, when approvedSpark is positive.
//
// Only the policy of the project's council or of its Operations Committee
// pays: the gov authority and a single committee member do not sign for a
// treasury. The amount passes the treasury's spend gates and counts against
// its per-epoch limit like any other spend. SPARK always rides on
// DREAM-valued work (the conviction threshold, the tier bounds and the review
// requirement are scaled from the DREAM budget), so a project approved with
// SPARK needs a positive DREAM budget.
func (k Keeper) escrowProjectSpark(
	ctx context.Context,
	project *types.Project,
	approver sdk.AccAddress,
	approverStr string,
	approvedBudget, approvedSpark math.Int,
) error {
	if !approvedSpark.IsPositive() {
		return nil
	}
	if k.commonsKeeper == nil || k.IsGovAuthority(approverStr) ||
		!k.commonsKeeper.IsCouncilOrCommitteePolicy(ctx, approverStr, project.Council, "operations") {
		return errorsmod.Wrapf(types.ErrSparkNeedsTreasury,
			"%s is not the policy of council %q or of its Operations Committee; approve with approved_spark = 0 or through a proposal of that body",
			approverStr, project.Council)
	}
	if !approvedBudget.IsPositive() {
		return errorsmod.Wrap(types.ErrSparkNeedsTreasury, "approved_spark needs a positive approved_budget")
	}
	coins := k.sparkCoins(ctx, approvedSpark)
	if err := k.commonsKeeper.CheckSpendPreconditions(ctx, approverStr, coins); err != nil {
		return errorsmod.Wrap(err, "treasury cannot escrow the approved SPARK")
	}
	if err := k.bankKeeper.SendCoins(ctx, approver, ProjectSparkEscrowAddress(), coins); err != nil {
		return errorsmod.Wrap(err, "failed to escrow the approved SPARK")
	}
	project.SparkFunder = approverStr

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"project_spark_escrowed",
		sdk.NewAttribute("project_id", fmt.Sprintf("%d", project.Id)),
		sdk.NewAttribute("funder", approverStr),
		sdk.NewAttribute("amount", approvedSpark.String()),
	))
	return nil
}

// sparkReturnAddress is where escrowed SPARK goes back to: the payer while it
// is still a registered group policy; otherwise heir, the payer's parent as
// recorded when it paid, while that is one (a deleted group's treasury is
// swept to its parent, so a refund that arrives later follows it); otherwise
// the policy of the project's council. ok is false when none exists, and the
// caller sends the SPARK to the community pool.
func (k Keeper) sparkReturnAddress(ctx context.Context, payer, heir, council string) (sdk.AccAddress, bool) {
	if k.commonsKeeper != nil {
		for _, candidate := range []string{payer, heir} {
			if candidate != "" && k.commonsKeeper.IsGroupPolicyAddress(ctx, candidate) {
				if addr, err := sdk.AccAddressFromBech32(candidate); err == nil {
					return addr, true
				}
			}
		}
		if policy, found := k.commonsKeeper.GetCouncilPolicyAddress(ctx, council, ""); found && policy != "" {
			if addr, err := sdk.AccAddressFromBech32(policy); err == nil {
				return addr, true
			}
		}
	}
	return nil, false
}

// sendSparkBack returns amount from an escrow to a group payer, falling back
// to its recorded parent (heir, may be empty), the project's council and then
// the community pool when that group is gone. It returns the address
// credited ("community_pool" for the pool).
func (k Keeper) sendSparkBack(ctx context.Context, escrow sdk.AccAddress, payer, heir, council string, amount math.Int) (string, error) {
	coins := k.sparkCoins(ctx, amount)
	if to, ok := k.sparkReturnAddress(ctx, payer, heir, council); ok {
		if err := k.bankKeeper.SendCoins(ctx, escrow, to, coins); err != nil {
			return "", err
		}
		return to.String(), nil
	}
	if k.late.distrKeeper == nil {
		return "", fmt.Errorf("no live payer for %s and the distribution keeper is not wired", payer)
	}
	if err := k.late.distrKeeper.FundCommunityPool(ctx, coins, escrow); err != nil {
		return "", err
	}
	return "community_pool", nil
}

// ReserveInitiativeSpark reserves amount of the project's escrowed SPARK for
// the assignee of a newly created initiative. A nil or zero amount is a
// no-op. Three bounds, all checked here:
//
//   - the project's unreserved SPARK;
//   - the initiative's DREAM share of the project: the committee approved one
//     DREAM total and one SPARK total, so no initiative may be richer in
//     SPARK than that ratio (spark_reward * approved_budget <= budget *
//     approved_spark). This is what stops a project creator concentrating the
//     project's SPARK in one small initiative;
//   - the tier's max_spark, an absolute ceiling that holds even against a
//     committee that approved little DREAM and a lot of SPARK.
func (k Keeper) ReserveInitiativeSpark(ctx context.Context, initiativeID uint64, amount math.Int) error {
	if amount.IsNil() || amount.IsZero() {
		return nil
	}
	if amount.IsNegative() {
		return errorsmod.Wrapf(types.ErrInvalidAmount, "spark_reward cannot be negative: %s", amount)
	}
	initiative, err := k.GetInitiative(ctx, initiativeID)
	if err != nil {
		return err
	}
	project, err := k.GetProject(ctx, initiative.ProjectId)
	if err != nil {
		return err
	}
	if project.Permissionless {
		return errorsmod.Wrapf(types.ErrInsufficientProjectSpark,
			"project %d is permissionless and holds no SPARK; sponsor the initiative instead", project.Id)
	}
	if available := projectSparkAvailable(project); amount.GT(available) {
		return errorsmod.Wrapf(types.ErrInsufficientProjectSpark,
			"spark_reward %s exceeds the %s project %d has unreserved", amount, available, project.Id)
	}
	newReward := DerefInt(initiative.SparkReward).Add(amount)
	// Cross-multiplied so the comparison is exact: no division, no rounding.
	if newReward.Mul(DerefInt(project.ApprovedBudget)).GT(DerefInt(initiative.Budget).Mul(DerefInt(project.ApprovedSpark))) {
		return errorsmod.Wrapf(types.ErrSparkRewardAboveShare,
			"spark_reward %s of %s project SPARK exceeds the initiative's share of the DREAM budget (%s of %s)",
			newReward, DerefInt(project.ApprovedSpark), DerefInt(initiative.Budget), DerefInt(project.ApprovedBudget))
	}
	params, err := k.Params.Get(ctx)
	if err != nil {
		return err
	}
	sponsorship, _, err := k.initiativeSponsorship(ctx, initiativeID)
	if err != nil {
		return err
	}
	if tierCap := params.TierMaxSpark(initiative.Tier); newReward.Add(sponsorship.TreasuryAmount).GT(tierCap) {
		return errorsmod.Wrapf(types.ErrSparkAboveTierCap,
			"treasury SPARK %s exceeds the %s tier cap %s", newReward.Add(sponsorship.TreasuryAmount), initiative.Tier, tierCap)
	}

	// An assignee who sits on the body that funded the project's SPARK is
	// self-assigned only while the initiative carries project SPARK
	// (isSelfAssigned), and the self-assign bond is locked once, at
	// assignment. A reservation that arrives after the assignment and makes
	// it self-assigned therefore locks the bond here; otherwise the order
	// "assign first, reserve second" would take the SPARK without the bond.
	// The assignee must be able to cover it, or the reservation is refused.
	wasSelfAssigned := k.isSelfAssigned(ctx, initiative, project, initiative.Assignee)
	initiative.SparkReward = PtrInt(newReward)
	if initiative.Status == types.InitiativeStatus_INITIATIVE_STATUS_ASSIGNED &&
		!wasSelfAssigned && !DerefInt(initiative.SelfAssignBond).IsPositive() &&
		k.isSelfAssigned(ctx, initiative, project, initiative.Assignee) {
		assigneeAddr, aErr := sdk.AccAddressFromBech32(initiative.Assignee)
		if aErr != nil {
			return errorsmod.Wrap(aErr, "invalid assignee address")
		}
		if err := k.lockSelfAssignBond(ctx, params, &initiative, project, assigneeAddr); err != nil {
			return errorsmod.Wrap(err, "the assignee sits on the body that funded this project's SPARK; reserving it makes the assignment self-assigned")
		}
	}

	project.AllocatedSpark = PtrInt(DerefInt(project.AllocatedSpark).Add(amount))
	if err := k.UpdateProject(ctx, project); err != nil {
		return err
	}
	if err := k.recalculateRequiredConviction(ctx, params, &initiative); err != nil {
		return err
	}
	if err := k.UpdateInitiative(ctx, initiative); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"initiative_spark_reserved",
		sdk.NewAttribute("initiative_id", fmt.Sprintf("%d", initiativeID)),
		sdk.NewAttribute("project_id", fmt.Sprintf("%d", project.Id)),
		sdk.NewAttribute("amount", amount.String()),
		sdk.NewAttribute("total", newReward.String()),
	))
	return nil
}

// recalculateRequiredConviction recomputes initiative.RequiredConviction from
// the effective budget (sparkEffectiveBudget). Called whenever SPARK is
// reserved, sponsored, or reclaimed so sponsoring and reclaiming cannot
// permanently ratchet required conviction upward for free.
func (k Keeper) recalculateRequiredConviction(ctx context.Context, params types.Params, initiative *types.Initiative) error {
	sponsorship, _, err := k.initiativeSponsorship(ctx, initiative.Id)
	if err != nil {
		return err
	}
	effectiveBudget := sparkEffectiveBudget(params, DerefInt(initiative.Budget),
		DerefInt(initiative.SparkReward).Add(sponsorship.TreasuryAmount),
		sponsorship.Amount.Sub(sponsorship.TreasuryAmount))
	sqrtBudget, err := math.LegacyNewDecFromInt(effectiveBudget).ApproxSqrt()
	if err != nil {
		return fmt.Errorf("failed to compute spark-weighted required conviction: %w", err)
	}
	initiative.RequiredConviction = PtrDec(params.ConvictionPerDream.Mul(sqrtBudget))
	return nil
}

// sparkEffectiveBudget is the DREAM figure required conviction is taken
// from: the DREAM budget, raised by the SPARK the initiative carries at
// spark_conviction_weight DREAM per SPARK, so work that pays more is
// scrutinised more.
//
// Treasury SPARK (the reserved spark_reward plus what group policies
// sponsored) counts in full: it is capped by the tier's max_spark and was
// voted by a body. A member's own sponsorship has no cap, and anyone
// unaffiliated can add it to someone else's work, so what it adds is
// bounded: it cannot take the effective budget above
// MaxSponsorConvictionBudgetMultiple times the DREAM budget (or above what
// the treasury SPARK alone already requires). Required conviction grows with
// the square root of the effective budget, so at a multiple of 4 members'
// sponsorship can at most double it. Without the bound one large sponsorship
// on an assigned initiative put completion out of the stakers' reach, and
// the sponsor was refunded in full when the work was closed.
func sparkEffectiveBudget(params types.Params, budget, treasurySpark, memberSpark math.Int) math.Int {
	effective := budget
	weight := params.SparkConvictionWeight
	if weight.IsNil() || !weight.IsPositive() {
		return effective
	}
	if treasurySpark.IsNegative() {
		treasurySpark = math.ZeroInt()
	}
	if memberSpark.IsNegative() {
		memberSpark = math.ZeroInt()
	}
	treasuryEquiv := weight.MulInt(treasurySpark).TruncateInt()
	totalEquiv := weight.MulInt(treasurySpark.Add(memberSpark)).TruncateInt()
	ceiling := math.MaxInt(budget.MulRaw(types.MaxSponsorConvictionBudgetMultiple), treasuryEquiv)
	return math.MaxInt(effective, math.MinInt(totalEquiv, ceiling))
}

// releaseInitiativeSpark gives an initiative's reserved SPARK back to its
// project: allocated_spark falls and the SPARK is reservable again. The
// initiative keeps spark_reward as the record of what had been reserved; the
// caller is about to store it with a terminal status, and only live
// initiatives count toward allocated_spark.
func (k Keeper) releaseInitiativeSpark(ctx context.Context, initiative types.Initiative) error {
	reward := DerefInt(initiative.SparkReward)
	if !reward.IsPositive() {
		return nil
	}
	project, err := k.GetProject(ctx, initiative.ProjectId)
	if err != nil {
		return err
	}
	// Clamped like the DREAM cascade: never drive the ledger negative.
	allocated := DerefInt(project.AllocatedSpark)
	if reward.GT(allocated) {
		reward = allocated
	}
	project.AllocatedSpark = PtrInt(allocated.Sub(reward))
	return k.UpdateProject(ctx, project)
}

// PayInitiativeSpark pays a completing initiative's SPARK to its assignee:
// the reward reserved from the project and everything sponsors escrowed.
// Liquid, in full, untaxed and outside the DREAM transfer limits, which
// exist to keep DREAM from becoming a currency. With no payable assignee the
// reservation is released and the sponsors refunded; the initiative still
// completes.
func (k Keeper) PayInitiativeSpark(ctx context.Context, initiative types.Initiative) error {
	reward := DerefInt(initiative.SparkReward)
	sponsorship, hasSponsorship, err := k.initiativeSponsorship(ctx, initiative.Id)
	if err != nil {
		return err
	}
	sponsored := sponsorship.Amount
	if !reward.IsPositive() && !sponsored.IsPositive() {
		return nil
	}

	assignee, err := sdk.AccAddressFromBech32(initiative.Assignee)
	if err != nil {
		return k.RefundInitiativeSpark(ctx, initiative, "no assignee to pay")
	}
	// The stored assignee is never re-keyed by migration: pay the member
	// that now carries it, as the DREAM mint and the bounty do.
	assignee = k.resolveMember(ctx, assignee)
	if _, mErr := k.Member.Get(ctx, assignee.String()); mErr != nil {
		return k.RefundInitiativeSpark(ctx, initiative, "assignee is not a member")
	}

	if reward.IsPositive() {
		project, pErr := k.GetProject(ctx, initiative.ProjectId)
		if pErr != nil {
			return pErr
		}
		allocated := DerefInt(project.AllocatedSpark)
		if reward.GT(allocated) {
			// The reservation is gone (ledger drift): pay nothing rather
			// than another initiative's SPARK.
			reward = math.ZeroInt()
		} else {
			if err := k.bankKeeper.SendCoins(ctx, ProjectSparkEscrowAddress(), assignee, k.sparkCoins(ctx, reward)); err != nil {
				return fmt.Errorf("failed to pay project SPARK: %w", err)
			}
			project.AllocatedSpark = PtrInt(allocated.Sub(reward))
			project.SpentSpark = PtrInt(DerefInt(project.SpentSpark).Add(reward))
			if err := k.UpdateProject(ctx, project); err != nil {
				return err
			}
		}
	}
	if sponsored.IsPositive() {
		if err := k.bankKeeper.SendCoins(ctx, SponsorshipEscrowAddress(), assignee, k.sparkCoins(ctx, sponsored)); err != nil {
			return fmt.Errorf("failed to pay sponsored SPARK: %w", err)
		}
	}
	if hasSponsorship {
		if err := k.InitiativeSponsorship.Remove(ctx, initiative.Id); err != nil {
			return err
		}
	}

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"initiative_spark_paid",
		sdk.NewAttribute("initiative_id", fmt.Sprintf("%d", initiative.Id)),
		sdk.NewAttribute("assignee", assignee.String()),
		sdk.NewAttribute("project_spark", reward.String()),
		sdk.NewAttribute("sponsored_spark", sponsored.String()),
	))
	return nil
}

// RefundInitiativeSpark settles an initiative's SPARK on every terminal path
// other than a paid completion: the project reservation is released and each
// sponsor gets their own contribution back in full.
func (k Keeper) RefundInitiativeSpark(ctx context.Context, initiative types.Initiative, reason string) error {
	if err := k.releaseInitiativeSpark(ctx, initiative); err != nil {
		return fmt.Errorf("failed to release reserved SPARK: %w", err)
	}
	sponsorship, found, err := k.initiativeSponsorship(ctx, initiative.Id)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	council := ""
	if project, pErr := k.GetProject(ctx, initiative.ProjectId); pErr == nil {
		council = project.Council
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, c := range sponsorship.Contributions {
		if c.Amount.IsNil() || !c.Amount.IsPositive() {
			continue
		}
		to, rErr := k.refundSponsor(ctx, c, council)
		if rErr != nil {
			return fmt.Errorf("failed to refund sponsorship to %s: %w", c.Sponsor, rErr)
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
			"sponsorship_refunded",
			sdk.NewAttribute("initiative_id", fmt.Sprintf("%d", initiative.Id)),
			sdk.NewAttribute("sponsor", c.Sponsor),
			sdk.NewAttribute("recipient", to),
			sdk.NewAttribute("amount", c.Amount.String()),
			sdk.NewAttribute("reason", reason),
		))
	}
	return k.InitiativeSponsorship.Remove(ctx, initiative.Id)
}

// refundSponsor sends one contribution back. A member is refunded at their
// canonical address whatever became of their membership since (it is their
// own SPARK, and zeroing burns DREAM, never SPARK); a group at its policy
// address while it exists, else at the parent recorded with the contribution
// (where the deleted group's treasury went), else as sendSparkBack decides.
func (k Keeper) refundSponsor(ctx context.Context, c types.SponsorshipContribution, council string) (string, error) {
	if c.Group {
		return k.sendSparkBack(ctx, SponsorshipEscrowAddress(), c.Sponsor, c.RefundParent, council, c.Amount)
	}
	addr, err := sdk.AccAddressFromBech32(c.Sponsor)
	if err != nil {
		return "", err
	}
	addr = k.resolveMember(ctx, addr)
	if err := k.bankKeeper.SendCoins(ctx, SponsorshipEscrowAddress(), addr, k.sparkCoins(ctx, c.Amount)); err != nil {
		return "", err
	}
	return addr.String(), nil
}

// returnProjectSpark sends a project's unspent SPARK back to the treasury
// that escrowed it. Called when the project reaches COMPLETED or CANCELLED,
// after its initiatives are terminal, so nothing is reserved any more.
// approved_spark and spent_spark are left as the record of what was escrowed
// and paid; only ACTIVE projects hold SPARK in the escrow.
func (k Keeper) returnProjectSpark(ctx context.Context, project types.Project) error {
	remainder := DerefInt(project.ApprovedSpark).Sub(DerefInt(project.SpentSpark))
	if !remainder.IsPositive() {
		return nil
	}
	// The funder is the project's council or its Operations Committee, so
	// the council fallback is already the funder's own parent.
	to, err := k.sendSparkBack(ctx, ProjectSparkEscrowAddress(), project.SparkFunder, "", project.Council, remainder)
	if err != nil {
		return fmt.Errorf("failed to return project SPARK: %w", err)
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"project_spark_returned",
		sdk.NewAttribute("project_id", fmt.Sprintf("%d", project.Id)),
		sdk.NewAttribute("recipient", to),
		sdk.NewAttribute("amount", remainder.String()),
	))
	return nil
}

// --- Sponsorship ---

// initiativeSponsorship reads the sponsorship escrowed against an initiative.
// A missing record is (zero record, false, nil); any other read failure is
// returned. Every path that moves SPARK or sets a gate uses this one: taking
// a record that cannot be read for "no sponsorship" would strand its escrow
// or skip a cap.
func (k Keeper) initiativeSponsorship(ctx context.Context, initiativeID uint64) (types.InitiativeSponsorship, bool, error) {
	s, err := k.InitiativeSponsorship.Get(ctx, initiativeID)
	if err != nil {
		zero := types.InitiativeSponsorship{InitiativeId: initiativeID, Amount: math.ZeroInt(), TreasuryAmount: math.ZeroInt()}
		if errors.Is(err, collections.ErrNotFound) {
			return zero, false, nil
		}
		return zero, false, fmt.Errorf("failed to read the sponsorship of initiative %d: %w", initiativeID, err)
	}
	if s.Amount.IsNil() {
		s.Amount = math.ZeroInt()
	}
	if s.TreasuryAmount.IsNil() {
		s.TreasuryAmount = math.ZeroInt()
	}
	return s, true, nil
}

// GetInitiativeSponsorship returns the sponsorship escrowed against an
// initiative, or a zero record when none exists. For queries and reporting
// only: a record that cannot be read is logged and shown as empty. Paths
// that move SPARK use initiativeSponsorship and return the error.
func (k Keeper) GetInitiativeSponsorship(ctx context.Context, initiativeID uint64) types.InitiativeSponsorship {
	s, _, err := k.initiativeSponsorship(ctx, initiativeID)
	if err != nil {
		sdk.UnwrapSDKContext(ctx).Logger().Error("GetInitiativeSponsorship: read failed", "initiative_id", initiativeID, "error", err)
	}
	return s
}

// groupParentResolver is an optional extension of types.CommonsKeeper
// implemented by x/commons: the policy address of a group's parent.
type groupParentResolver interface {
	GroupParentPolicy(ctx context.Context, policyAddr string) (string, bool)
}

// groupParentPolicy returns the parent policy of the group behind policy, or
// "" when it has none or the wired commons keeper cannot tell.
func (k Keeper) groupParentPolicy(ctx context.Context, policy string) string {
	if pr, ok := k.commonsKeeper.(groupParentResolver); ok {
		if parent, found := pr.GroupParentPolicy(ctx, policy); found {
			return parent
		}
	}
	return ""
}

// isGroupPolicy reports whether addr is a registered group policy. Unlike
// IsGroupAccount it is false when x/commons is not wired: an unknown signer
// must never be taken for a treasury.
func (k Keeper) isGroupPolicy(ctx context.Context, addr string) bool {
	return k.commonsKeeper != nil && k.commonsKeeper.IsGroupPolicyAddress(ctx, addr)
}

// groupHierarchyChecker is an optional extension of types.CommonsKeeper
// implemented by x/commons to check membership across a group and its direct
// parent/child bodies (e.g. Council <-> Operations Committee).
type groupHierarchyChecker interface {
	IsGroupOrRelatedMember(ctx context.Context, policyAddr string, memberAddr string) (bool, error)
}

// groupHasMember reports whether member, under its stored or its canonical
// address, sits in the group behind policy (or a direct parent/child body when
// the wired commons keeper supports hierarchy checks). Fails closed on store
// errors so an error never bypasses self-dealing or sponsorship conflict gates.
func (k Keeper) groupHasMember(ctx context.Context, policy, member string) bool {
	if member == "" || k.commonsKeeper == nil {
		return false
	}
	hc, hasHierarchy := k.commonsKeeper.(groupHierarchyChecker)
	for _, addr := range []string{member, k.Canonical(ctx, member)} {
		if hasHierarchy {
			is, err := hc.IsGroupOrRelatedMember(ctx, policy, addr)
			if err != nil || is {
				return true
			}
			continue
		}
		is, err := k.commonsKeeper.IsGroupPolicyMember(ctx, policy, addr)
		if err != nil || is {
			return true
		}
	}
	return false
}

// SponsorsInitiative reports whether addr sponsors the initiative, directly
// or as a member of a sponsoring group. A sponsor may not then take the work:
// funding it and completing it would be a payment to oneself, and for a
// group a payment from the treasury to one of its own members.
//
// Fails closed: a sponsorship record that cannot be read counts as a
// conflict, as groupHasMember does for a membership it cannot read.
func (k Keeper) SponsorsInitiative(ctx context.Context, initiativeID uint64, addr string) bool {
	s, found, err := k.initiativeSponsorship(ctx, initiativeID)
	if err != nil {
		sdk.UnwrapSDKContext(ctx).Logger().Error("SponsorsInitiative: read failed", "initiative_id", initiativeID, "error", err)
		return true
	}
	if !found {
		return false
	}
	for _, c := range s.Contributions {
		if c.Group {
			if k.groupHasMember(ctx, c.Sponsor, addr) {
				return true
			}
			continue
		}
		if k.SameMember(ctx, c.Sponsor, addr) {
			return true
		}
	}
	return false
}

// EscrowSponsorship escrows the sponsor's SPARK against an initiative and
// returns the new total.
func (k Keeper) EscrowSponsorship(ctx context.Context, sponsor sdk.AccAddress, initiativeID uint64, amount math.Int) (math.Int, error) {
	if amount.IsNil() || !amount.IsPositive() {
		return math.ZeroInt(), errorsmod.Wrap(types.ErrInvalidAmount, "sponsorship amount must be positive")
	}
	params, err := k.Params.Get(ctx)
	if err != nil {
		return math.ZeroInt(), err
	}
	minAmount := params.MinInitiativeSponsorship
	if minAmount.IsNil() || !minAmount.IsPositive() {
		return math.ZeroInt(), errorsmod.Wrap(types.ErrInvalidSponsorship, "sponsorship is disabled (min_initiative_sponsorship is zero)")
	}
	if amount.LT(minAmount) {
		return math.ZeroInt(), errorsmod.Wrapf(types.ErrInvalidSponsorship,
			"sponsorship %s is below the minimum %s", amount, minAmount)
	}

	initiative, err := k.GetInitiative(ctx, initiativeID)
	if err != nil {
		return math.ZeroInt(), err
	}
	// A sponsorship is a bid for work. Paying for work already delivered
	// needs no escrow: SPARK can simply be sent.
	switch initiative.Status {
	case types.InitiativeStatus_INITIATIVE_STATUS_OPEN,
		types.InitiativeStatus_INITIATIVE_STATUS_ASSIGNED:
	default:
		return math.ZeroInt(), errorsmod.Wrapf(types.ErrInvalidInitiativeStatus,
			"an initiative can only be sponsored while OPEN or ASSIGNED; %d is %s", initiativeID, initiative.Status)
	}

	sponsorStr := sponsor.String()
	group := k.isGroupPolicy(ctx, sponsorStr)
	sponsorship, _, err := k.initiativeSponsorship(ctx, initiativeID)
	if err != nil {
		return math.ZeroInt(), err
	}
	coins := k.sparkCoins(ctx, amount)

	if group {
		// A treasury does not pay its own members.
		if k.groupHasMember(ctx, sponsorStr, initiative.Assignee) {
			return math.ZeroInt(), errorsmod.Wrap(types.ErrUnauthorized,
				"a group cannot sponsor an initiative assigned to one of its own members")
		}
		// Nor does it fund work one of its members commissioned: a creator
		// seated on the body (or on its parent or child body) would be voting
		// treasury SPARK into their own project. Refused here rather than by
		// a vote recusal, so the rule holds on every path to this handler.
		project, err := k.GetProject(ctx, initiative.ProjectId)
		if err != nil {
			return math.ZeroInt(), errorsmod.Wrapf(err, "reading project %d of initiative %d", initiative.ProjectId, initiativeID)
		}
		insiders := append([]string{initiative.Creator, project.Creator}, project.Admins...)
		for _, insider := range insiders {
			if k.groupHasMember(ctx, sponsorStr, insider) {
				return math.ZeroInt(), errorsmod.Wrap(types.ErrUnauthorized,
					"a group cannot sponsor an initiative that one of its own members created, or whose project one of them created or administers")
			}
		}
		// Treasury SPARK on one initiative is capped by its tier, however it
		// arrives: reserved from the project or sponsored by groups.
		tierCap := params.TierMaxSpark(initiative.Tier)
		if DerefInt(initiative.SparkReward).Add(sponsorship.TreasuryAmount).Add(amount).GT(tierCap) {
			return math.ZeroInt(), errorsmod.Wrapf(types.ErrSparkAboveTierCap,
				"treasury SPARK on initiative %d would exceed the %s tier cap %s (%s reserved, %s sponsored by groups)",
				initiativeID, initiative.Tier, tierCap, DerefInt(initiative.SparkReward), sponsorship.TreasuryAmount)
		}
		if err := k.commonsKeeper.CheckSpendPreconditions(ctx, sponsorStr, coins); err != nil {
			return math.ZeroInt(), errorsmod.Wrap(err, "treasury cannot sponsor")
		}
	} else {
		if !k.IsActiveMember(ctx, sponsor) {
			return math.ZeroInt(), errorsmod.Wrap(types.ErrInvalidSponsorship,
				"sponsor must be an active member or a registered group policy")
		}
		if k.IsAffiliatedWithProject(ctx, initiative, sponsorStr) {
			return math.ZeroInt(), errorsmod.Wrap(types.ErrUnauthorized,
				"the assignee, the initiative creator and the project's creator and admins cannot sponsor it")
		}
	}

	// One entry per sponsor: a second contribution is added to the first, so
	// nobody can fill the slots with minimum amounts. Group/treasury sponsors
	// get their own dedicated slot budget (max_treasury_sponsorship_slots) so
	// individual 1-SPARK sponsors cannot squat slots and block a council.
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	idx := -1
	var groupSlots, individualSlots uint32
	for i, c := range sponsorship.Contributions {
		if c.Group {
			groupSlots++
		} else {
			individualSlots++
		}
		if c.Group != group {
			continue
		}
		if (group && c.Sponsor == sponsorStr) || (!group && k.SameMember(ctx, c.Sponsor, sponsorStr)) {
			idx = i
		}
	}
	if idx < 0 {
		if group {
			capSlots := params.MaxTreasurySponsorshipSlots
			if capSlots == 0 {
				capSlots = params.MaxInitiativeBountyContributions
			}
			if groupSlots >= capSlots {
				return math.ZeroInt(), errorsmod.Wrapf(types.ErrInvalidSponsorship,
					"initiative %d already has %d group sponsors", initiativeID, groupSlots)
			}
		} else if individualSlots >= params.MaxInitiativeBountyContributions {
			return math.ZeroInt(), errorsmod.Wrapf(types.ErrInvalidSponsorship,
				"initiative %d already has %d individual sponsors", initiativeID, individualSlots)
		}
	}

	if err := k.bankKeeper.SendCoins(ctx, sponsor, SponsorshipEscrowAddress(), coins); err != nil {
		return math.ZeroInt(), errorsmod.Wrap(err, "failed to escrow sponsorship")
	}

	if idx >= 0 {
		sponsorship.Contributions[idx].Amount = sponsorship.Contributions[idx].Amount.Add(amount)
		// The reclaim delay restarts: the whole entry is one contribution.
		sponsorship.Contributions[idx].FundedAt = sdkCtx.BlockHeight()
	} else {
		sponsorship.Contributions = append(sponsorship.Contributions, types.SponsorshipContribution{
			Sponsor:  sponsorStr,
			Amount:   amount,
			FundedAt: sdkCtx.BlockHeight(),
			Group:    group,
		})
		idx = len(sponsorship.Contributions) - 1
	}
	if group {
		// Where a refund goes if the group is deleted before it is due
		// (refundSponsor): the parent the group has now.
		sponsorship.Contributions[idx].RefundParent = k.groupParentPolicy(ctx, sponsorStr)
	}
	sponsorship.InitiativeId = initiativeID
	sponsorship.Amount = sponsorship.Amount.Add(amount)
	if group {
		sponsorship.TreasuryAmount = sponsorship.TreasuryAmount.Add(amount)
	}
	if err := k.InitiativeSponsorship.Set(ctx, initiativeID, sponsorship); err != nil {
		return math.ZeroInt(), err
	}
	if err := k.recalculateRequiredConviction(ctx, params, &initiative); err != nil {
		return math.ZeroInt(), err
	}
	if err := k.UpdateInitiative(ctx, initiative); err != nil {
		return math.ZeroInt(), err
	}

	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		"initiative_sponsored",
		sdk.NewAttribute("initiative_id", fmt.Sprintf("%d", initiativeID)),
		sdk.NewAttribute("sponsor", sponsorStr),
		sdk.NewAttribute("group", fmt.Sprintf("%t", group)),
		sdk.NewAttribute("amount", amount.String()),
		sdk.NewAttribute("total", sponsorship.Amount.String()),
	))
	return sponsorship.Amount, nil
}

// WithdrawSponsorship returns the signer's own matured contribution. Only
// while the initiative is OPEN: once someone is assigned they are working on
// the strength of the advertised amount.
func (k Keeper) WithdrawSponsorship(ctx context.Context, sponsor sdk.AccAddress, initiativeID uint64) (math.Int, error) {
	sponsorship, found, err := k.initiativeSponsorship(ctx, initiativeID)
	if err != nil {
		return math.ZeroInt(), err
	}
	if !found {
		return math.ZeroInt(), errorsmod.Wrapf(types.ErrInvalidRequest, "no sponsorship on initiative %d", initiativeID)
	}
	initiative, err := k.GetInitiative(ctx, initiativeID)
	if err != nil {
		return math.ZeroInt(), err
	}
	if initiative.Status != types.InitiativeStatus_INITIATIVE_STATUS_OPEN {
		return math.ZeroInt(), errorsmod.Wrapf(types.ErrInvalidInitiativeStatus,
			"initiative %d is %s; a sponsorship can only be reclaimed while it is OPEN", initiativeID, initiative.Status)
	}
	params, err := k.Params.Get(ctx)
	if err != nil {
		return math.ZeroInt(), err
	}
	height := sdk.UnwrapSDKContext(ctx).BlockHeight()
	sponsorStr := sponsor.String()

	refund := math.ZeroInt()
	treasuryRefund := math.ZeroInt()
	remaining := make([]types.SponsorshipContribution, 0, len(sponsorship.Contributions))
	for _, c := range sponsorship.Contributions {
		matured := height >= c.FundedAt+commontypes.Saturate[int64](params.InitiativeBountyReclaimDelay)
		// A group is matched by its policy address; a member through the
		// alias contract, so the claim follows a key migration.
		own := (c.Group && c.Sponsor == sponsorStr) || (!c.Group && k.CanActAs(ctx, sponsorStr, c.Sponsor))
		if own && matured {
			refund = refund.Add(c.Amount)
			if c.Group {
				treasuryRefund = treasuryRefund.Add(c.Amount)
			}
			continue
		}
		remaining = append(remaining, c)
	}
	if !refund.IsPositive() {
		return math.ZeroInt(), errorsmod.Wrapf(types.ErrInvalidRequest,
			"nothing reclaimable for %s on initiative %d (delay is %d blocks)",
			sponsorStr, initiativeID, params.InitiativeBountyReclaimDelay)
	}
	if err := k.bankKeeper.SendCoins(ctx, SponsorshipEscrowAddress(), sponsor, k.sparkCoins(ctx, refund)); err != nil {
		return math.ZeroInt(), fmt.Errorf("failed to release sponsorship: %w", err)
	}

	sponsorship.Amount = sponsorship.Amount.Sub(refund)
	if !sponsorship.TreasuryAmount.IsNil() {
		sponsorship.TreasuryAmount = sponsorship.TreasuryAmount.Sub(treasuryRefund)
	}
	sponsorship.Contributions = remaining
	if !sponsorship.Amount.IsPositive() || len(remaining) == 0 {
		err = k.InitiativeSponsorship.Remove(ctx, initiativeID)
	} else {
		err = k.InitiativeSponsorship.Set(ctx, initiativeID, sponsorship)
	}
	if err != nil {
		return math.ZeroInt(), err
	}
	if err := k.recalculateRequiredConviction(ctx, params, &initiative); err != nil {
		return math.ZeroInt(), err
	}
	if err := k.UpdateInitiative(ctx, initiative); err != nil {
		return math.ZeroInt(), err
	}

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"sponsorship_reclaimed",
		sdk.NewAttribute("initiative_id", fmt.Sprintf("%d", initiativeID)),
		sdk.NewAttribute("sponsor", sponsorStr),
		sdk.NewAttribute("amount", refund.String()),
	))
	return refund, nil
}
