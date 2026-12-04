package simulation_test

import (
	"testing"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/simulation"
)

func TestSimulateMsgCancelPoll_ReturnsOperation(t *testing.T) {
	op := simulation.SimulateMsgCancelPoll(nil, nil, keeper.Keeper{}, nil)
	if op == nil {
		t.Fatal("SimulateMsgCancelPoll returned nil operation")
	}
}
