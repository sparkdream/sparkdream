package keeper

import (
	"context"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

func (k msgServer) CreateInitiative(ctx context.Context, msg *types.MsgCreateInitiative) (*types.MsgCreateInitiativeResponse, error) {
	if err := k.assertNotInMaintenance(ctx); err != nil {
		return nil, err
	}
	creatorAddr, err := k.addressCodec.StringToBytes(msg.Creator)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid creator address")
	}

	// Validate creator is a member
	_, err = k.GetMember(ctx, creatorAddr)
	if err != nil {
		return nil, errorsmod.Wrap(types.ErrNotMember, "creator must be a member")
	}

	// Commissioning work against a budget-backed project is restricted to the
	// people who run it (its creator and its admins), or the Operations
	// Committee of the council it answers to as an administrative escape
	// hatch (the same standing that lets it assign and cancel).
	//
	// Nothing used to check this. A project's approved_budget is a ceiling a
	// council voted for, and CreateInitiative draws against it via
	// AllocateBudget, which validates only that the project is ACTIVE and has
	// room left. Any member could therefore commission work against somebody
	// else's council-approved budget and exhaust it.
	//
	// Permissionless projects are deliberately exempt: open contribution is the
	// entire point of that mode, and it has its own gates (trust level, tier
	// cap, creation-fee burn, and — for self-assignment — the bond).
	project, err := k.Keeper.GetProject(ctx, msg.ProjectId)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to get parent project")
	}
	if !project.Permissionless && !k.Keeper.canManageProject(ctx, msg.Creator, project) &&
		!k.Keeper.projectOpsStanding(ctx, sdk.AccAddress(creatorAddr), project) {
		return nil, errorsmod.Wrapf(types.ErrUnauthorized,
			"only the creator or an admin of project %d, or its council's operations committee, may create initiatives under it",
			msg.ProjectId)
	}
	var offerTo sdk.AccAddress
	if msg.OfferTo != "" {
		if offerTo, err = k.addressCodec.StringToBytes(msg.OfferTo); err != nil {
			return nil, errorsmod.Wrap(err, "invalid offer_to address")
		}
	}

	budget, err := requireAmount(msg.Budget, "budget")
	if err != nil {
		return nil, err
	}
	if msg.SparkReward != nil && !msg.SparkReward.IsNil() && msg.SparkReward.IsNegative() {
		return nil, errorsmod.Wrapf(types.ErrInvalidAmount, "spark_reward cannot be negative: %s", msg.SparkReward)
	}

	// Create initiative using keeper method
	initiativeID, err := k.Keeper.CreateInitiative(
		ctx,
		creatorAddr,
		msg.ProjectId,
		msg.Title,
		msg.Description,
		msg.Tags,
		commontypes.Saturate[types.InitiativeTier](msg.Tier),
		commontypes.Saturate[types.InitiativeCategory](msg.Category),
		budget,
		msg.AcceptanceCriteria...,
	)
	if err != nil {
		return nil, errorsmod.Wrap(err, "failed to create initiative")
	}

	// Optional SPARK for the assignee, reserved from what the council
	// escrowed for the project (budget-backed projects only).
	if msg.SparkReward != nil && !msg.SparkReward.IsNil() && msg.SparkReward.IsPositive() {
		if sessionDelegated(ctx) {
			params, err := k.Keeper.Params.Get(ctx)
			if err != nil {
				return nil, err
			}
			// Layer 1: protocol safety ceiling on session-key SPARK reservation.
			if params.MaxSessionSparkReward.IsNil() || params.MaxSessionSparkReward.IsZero() || msg.SparkReward.GT(params.MaxSessionSparkReward) {
				return nil, errorsmod.Wrapf(types.ErrSessionSparkCapExceeded,
					"session-key spark_reward %s exceeds protocol limit %s (use non-delegable MsgReserveInitiativeSpark from your main key)",
					msg.SparkReward.String(), params.MaxSessionSparkReward.String())
			}
			// Layer 3: user-chosen per-session SPARK budget cap.
			if budgetConsumer := commontypes.SessionBudgetFromContext(ctx); budgetConsumer != nil {
				if err := budgetConsumer.ConsumeSpark(*msg.SparkReward); err != nil {
					return nil, errorsmod.Wrap(types.ErrSessionSparkCapExceeded, err.Error())
				}
			}
		}
		if err := k.Keeper.ReserveInitiativeSpark(ctx, initiativeID, *msg.SparkReward); err != nil {
			return nil, err
		}
	}

	// Reserved for one member from birth, so nobody else can take it between
	// this transaction and theirs. An offer that cannot stand (the member is
	// not assignable) fails the whole message: nothing is created.
	if offerTo != nil {
		if err := k.Keeper.OfferInitiative(ctx, initiativeID, offerTo); err != nil {
			return nil, errorsmod.Wrap(err, "failed to offer initiative")
		}
	}

	return &types.MsgCreateInitiativeResponse{
		InitiativeId: initiativeID,
	}, nil
}
