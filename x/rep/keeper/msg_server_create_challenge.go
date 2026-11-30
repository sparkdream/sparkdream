package keeper

import (
	"context"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
)

func (k msgServer) CreateChallenge(ctx context.Context, msg *types.MsgCreateChallenge) (*types.MsgCreateChallengeResponse, error) {
	if err := k.assertNotInMaintenance(ctx); err != nil {
		return nil, err
	}
	challengerAddr, err := k.addressCodec.StringToBytes(msg.Challenger)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid challenger address")
	}

	// Validate staked DREAM amount (anonymous shielded challenges carry 0 stake)
	staked := math.ZeroInt()
	if msg.StakedDream != nil && !msg.StakedDream.IsNil() {
		staked = *msg.StakedDream
	} else if !commontypes.IsShieldExec(ctx) {
		return nil, errorsmod.Wrap(types.ErrInvalidAmount, "staked DREAM is required")
	}

	// Create the challenge
	_, err = k.Keeper.CreateChallenge(
		ctx,
		challengerAddr,
		msg.InitiativeId,
		msg.Reason,
		msg.Evidence,
		staked,
		msg.CriteriaId,
	)
	if err != nil {
		return nil, err
	}

	return &types.MsgCreateChallengeResponse{}, nil
}
