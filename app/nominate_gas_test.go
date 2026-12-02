package app

import (
	"fmt"
	"strings"
	"testing"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	blogtypes "sparkdream/x/blog/types"
	reptypes "sparkdream/x/rep/types"
	seasonkeeper "sparkdream/x/season/keeper"
	seasontypes "sparkdream/x/season/types"
)

// MsgNominate must fit the CLI's default 200000 gas with room for the
// transaction's own costs (signature, size, fee), whatever the length of
// the nominated post. Measured against the real rep and blog keepers: the
// season keeper's own gas tests mock x/rep, whose member and alias lookups
// (each reading rep's params) are most of what a nomination costs. Reading
// the two members' addresses once per message and a post once (LivePost)
// keeps the worst case, a post at the default max_body_length, well inside.
func TestNominateGas(t *testing.T) {
	for name, tc := range map[string]struct {
		body  string
		limit uint64
	}{
		"short post":           {body: strings.Repeat("A community post body. ", 20), limit: 120_000},
		"max_body_length post": {body: strings.Repeat("x", int(blogtypes.DefaultMaxBodyLength)), limit: 150_000},
	} {
		t.Run(name, func(t *testing.T) {
			app, ctx := newAppFromDefaultGenesis(t)
			author := sdk.AccAddress([]byte("author______________")).String()
			nominator := sdk.AccAddress([]byte("nominator___________")).String()
			scores := map[string]string{}
			for i := 0; i < 6; i++ {
				scores[fmt.Sprintf("tag-%d", i)] = "125.500000000000000000"
			}
			for _, a := range []string{author, nominator} {
				zero := math.ZeroInt()
				bal := math.NewInt(5_000_000_000)
				require.NoError(t, app.RepKeeper.Member.Set(ctx, a, reptypes.Member{
					Address: a, DreamBalance: &bal, StakedDream: &zero, LifetimeEarned: &bal, LifetimeBurned: &zero,
					ReputationScores: scores, LifetimeReputation: scores,
					TrustLevel: reptypes.TrustLevel_TRUST_LEVEL_ESTABLISHED, Status: reptypes.MemberStatus_MEMBER_STATUS_ACTIVE,
					JoinedSeason: 1, InvitationCredits: 3,
				}))
			}
			postID := app.BlogKeeper.AppendPost(ctx, blogtypes.Post{
				Title: "Phoenix notes", Body: tc.body, Creator: author, CreatedAt: ctx.BlockTime().Unix(),
				Status: blogtypes.PostStatus_POST_STATUS_ACTIVE,
			})
			require.NoError(t, app.SeasonKeeper.Season.Set(ctx, seasontypes.Season{
				Number: 1, Name: "Aurora", StartBlock: 1, EndBlock: ctx.BlockHeight() + 1000,
				StartTime: ctx.BlockTime().Unix() - 10, Status: seasontypes.SeasonStatus_SEASON_STATUS_NOMINATION,
			}))

			gctx := ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
			res, err := seasonkeeper.NewMsgServerImpl(app.SeasonKeeper).Nominate(gctx, &seasontypes.MsgNominate{
				Creator: nominator, ContentRef: fmt.Sprintf("blog/post/%d", postID),
				Rationale: "This contribution improved community engagement and should be retroactively rewarded.",
			})
			require.NoError(t, err)
			require.True(t, res.Created)
			require.True(t, res.Counted)
			used := gctx.GasMeter().GasConsumed()
			t.Logf("MsgNominate gas (%s): %d", name, used)
			require.Less(t, used, tc.limit)
		})
	}
}
