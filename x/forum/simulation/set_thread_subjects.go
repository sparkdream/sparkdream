package simulation

import (
	"fmt"

	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	simtypes "github.com/cosmos/cosmos-sdk/types/simulation"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
)

// simSubjectKinds are the subject kinds the simulation points threads at:
// content other modules' operations create with small sequential ids.
var simSubjectKinds = []string{
	types.SubjectBlogPost, types.SubjectCollection, types.SubjectProject,
	types.SubjectInitiative, types.SubjectCommonsProposal, types.SubjectRevealContribution,
}

// randomSubjects draws up to MaxThreadSubjects distinct subjects with low
// ids. Whether they exist is left to the handler dry-run.
func (e *simEnv) randomSubjects() []string {
	n := 1 + e.r.Intn(types.MaxThreadSubjects)
	seen := map[string]bool{}
	var out []string
	for i := 0; i < n; i++ {
		kind, _ := pick(e.r, simSubjectKinds)
		s := fmt.Sprintf("%s/%d", kind, 1+e.r.Intn(4))
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// SimulateMsgSetThreadSubjects has the author of a live thread point it at
// existing content, or clear its subjects one time in four.
func SimulateMsgSetThreadSubjects(
	ak types.AuthKeeper,
	bk types.BankKeeper,
	k keeper.Keeper,
	txGen client.TxConfig,
) simtypes.Operation {
	return operation(ak, bk, k, txGen, &types.MsgSetThreadSubjects{}, func(e *simEnv) (simtypes.OperationMsg, []simtypes.FutureOperation, error) {
		msg := &types.MsgSetThreadSubjects{}
		if e.params.ForumPaused {
			return noOp(msg, "forum is paused")
		}
		roots, err := e.postsWhere(func(p types.Post) bool {
			_, ok := e.account(p.Author)
			return activeRoot(p) && ok
		})
		if err != nil {
			return noOpErr(msg, err)
		}
		root, ok := pick(e.r, roots)
		if !ok {
			return noOp(msg, "no live thread by a sim account")
		}
		author, _ := e.account(root.Author)
		msg.Creator, msg.PostId = root.Author, root.PostId
		if len(root.Subjects) == 0 || e.r.Intn(4) != 0 {
			msg.Subjects = e.randomSubjects()
		}
		return e.submit(author, msg, math.ZeroInt())
	})
}
