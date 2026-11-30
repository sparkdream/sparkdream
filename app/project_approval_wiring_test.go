package app

import (
	commonskeeper "sparkdream/x/commons/keeper"
	repkeeper "sparkdream/x/rep/keeper"
)

// x/commons reads projects through a type assertion on its late-wired rep
// keeper and refuses every MsgApproveProjectBudget proposal when the
// assertion fails. This keeps a signature change in x/rep from turning into
// that refusal at runtime.
var _ commonskeeper.ProjectReader = repkeeper.Keeper{}
