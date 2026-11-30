package keeper

import (
	"context"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

func (k msgServer) Stake(ctx context.Context, msg *types.MsgStake) (*types.MsgStakeResponse, error) {
	if err := k.assertNotInMaintenance(ctx); err != nil {
		return nil, err
	}
	stakerAddr, err := k.addressCodec.StringToBytes(msg.Staker)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid staker address")
	}

	// Validate amount is provided
	if msg.Amount == nil || msg.Amount.IsNil() {
		return nil, errorsmod.Wrap(types.ErrInvalidAmount, "amount is required")
	}

	// Dereference the pointer for the keeper call
	amount := *msg.Amount

	// Enforce Layer 1 (protocol ceiling) and Layer 3 (per-session DREAM budget)
	// when MsgStake is executed via a delegated session key.
	if sessionDelegated(ctx) && amount.IsPositive() {
		params, err := k.Keeper.Params.Get(ctx)
		if err != nil {
			return nil, err
		}
		// Zero or unset disables staking under a session key, the same
		// reading as max_session_spark_reward: an unset ceiling must not be
		// taken for "no ceiling" on what a delegated key can lock.
		if params.MaxSessionStakeAmount.IsNil() || !params.MaxSessionStakeAmount.IsPositive() {
			return nil, errorsmod.Wrap(types.ErrSessionStakeCapExceeded,
				"staking under a session key is disabled (max_session_stake_amount is zero); stake from your main key")
		}
		if amount.GT(params.MaxSessionStakeAmount) {
			return nil, errorsmod.Wrapf(types.ErrSessionStakeCapExceeded,
				"session-key stake %s exceeds protocol limit %s",
				amount.String(), params.MaxSessionStakeAmount.String())
		}
		if budgetConsumer := commontypes.SessionBudgetFromContext(ctx); budgetConsumer != nil {
			if err := budgetConsumer.ConsumeDream(amount); err != nil {
				return nil, errorsmod.Wrap(types.ErrSessionStakeCapExceeded, err.Error())
			}
		}
	}

	// Create the stake with target_identifier for member/tag staking
	stakeID, err := k.Keeper.CreateStake(ctx, sdk.AccAddress(stakerAddr), msg.TargetType, msg.TargetId, msg.TargetIdentifier, amount)
	if err != nil {
		return nil, err
	}

	return &types.MsgStakeResponse{StakeId: stakeID}, nil
}
