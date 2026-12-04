package simulation_test

import (
	"testing"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/simulation"
)

func TestSimulateMsgVotePoll_ReturnsOperation(t *testing.T) {
	op := simulation.SimulateMsgVotePoll(nil, nil, keeper.Keeper{}, nil)
	if op == nil {
		t.Fatal("SimulateMsgVotePoll returned nil operation")
	}
}
