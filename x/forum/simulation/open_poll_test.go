package simulation_test

import (
	"testing"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/simulation"
)

func TestSimulateMsgOpenPoll_ReturnsOperation(t *testing.T) {
	op := simulation.SimulateMsgOpenPoll(nil, nil, keeper.Keeper{}, nil)
	if op == nil {
		t.Fatal("SimulateMsgOpenPoll returned nil operation")
	}
}
