package keeper_test

import (
	"testing"

	"github.com/cosmos/cosmos-sdk/types/query"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

func TestQueryListNominationSupporters(t *testing.T) {
	f := initBeginBlockFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)

	aurora, zenith, nova, ember := retroAddr("aurora"), retroAddr("zenith"), retroAddr("nova"), retroAddr("ember")
	for _, m := range []string{aurora, zenith, nova, ember} {
		f.repKeeper.SetMember(m, 0, nil, 0)
	}
	f.keeper.SetBlogKeeper(stubBlog{authors: map[uint64]string{1: aurora, 2: zenith, 3: ember}})
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100000, Status: types.SeasonStatus_SEASON_STATUS_NOMINATION,
	}))
	f.ctx = f.ctx.WithBlockHeight(42)

	// Post 1 (by aurora) is supported by zenith, nova and aurora herself.
	// aurora also supports zenith's post 2, so zenith's support of post 1 is
	// traded and does not count. Post 3 has no nomination.
	onAurora := nominate(t, f, "blog/post/1", zenith, nova, aurora)[0].NominationId
	onZenith := nominate(t, f, "blog/post/2", aurora)[0].NominationId
	requireNominationSupportInvariant(t, f.ctx, f.keeper)

	type row struct {
		counted bool
		self    bool
	}
	list := func(t *testing.T, id uint64) map[string]row {
		t.Helper()
		resp, err := qs.ListNominationSupporters(f.ctx, &types.QueryListNominationSupportersRequest{NominationId: id})
		require.NoError(t, err)
		got := map[string]row{}
		for _, s := range resp.Supporters {
			require.Equal(t, id, s.Support.NominationId)
			require.Equal(t, uint64(1), s.Support.Season)
			require.Equal(t, int64(42), s.Support.CreatedAtBlock)
			got[s.Support.Supporter] = row{counted: s.Counted, self: s.Support.Self}
		}
		require.Len(t, got, len(resp.Supporters), "one row per supporter")
		return got
	}

	t.Run("nil request", func(t *testing.T) {
		_, err := qs.ListNominationSupporters(f.ctx, nil)
		st, ok := status.FromError(err)
		require.True(t, ok)
		require.Equal(t, codes.InvalidArgument, st.Code())
	})

	t.Run("unknown nomination", func(t *testing.T) {
		_, err := qs.ListNominationSupporters(f.ctx, &types.QueryListNominationSupportersRequest{NominationId: 999})
		st, ok := status.FromError(err)
		require.True(t, ok)
		require.Equal(t, codes.NotFound, st.Code())
	})

	t.Run("counted flag per supporter", func(t *testing.T) {
		tests := []struct {
			name string
			id   uint64
			want map[string]row
		}{
			{
				name: "support that counts, traded support and the author's own",
				id:   onAurora,
				want: map[string]row{
					nova:   {counted: true},
					zenith: {counted: false},
					aurora: {counted: false, self: true},
				},
			},
			{
				name: "the other side of the trade does not count either",
				id:   onZenith,
				want: map[string]row{aurora: {counted: false}},
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				require.Equal(t, tc.want, list(t, tc.id))
			})
		}
	})

	t.Run("counted flags agree with the nomination's supporter count", func(t *testing.T) {
		for _, id := range []uint64{onAurora, onZenith} {
			nom, err := f.keeper.Nomination.Get(f.ctx, id)
			require.NoError(t, err)
			var counted uint64
			rows := list(t, id)
			for _, r := range rows {
				if r.counted {
					counted++
				}
			}
			require.Equal(t, nom.SupporterCount, counted, "nomination %d", id)
			require.Equal(t, nom.TotalSupporters, uint64(len(rows)), "nomination %d", id)
		}
	})

	t.Run("withdrawing one side of a trade makes the other count", func(t *testing.T) {
		_, err := keeper.NewMsgServerImpl(f.keeper).WithdrawNomination(f.ctx, &types.MsgWithdrawNomination{Creator: aurora, NominationId: onZenith})
		require.NoError(t, err)
		require.Empty(t, list(t, onZenith))
		require.Equal(t, map[string]row{
			nova:   {counted: true},
			zenith: {counted: true},
			aurora: {counted: false, self: true},
		}, list(t, onAurora))
	})

	t.Run("a nomination without support lists nothing", func(t *testing.T) {
		resp, err := qs.ListNominationSupporters(f.ctx, &types.QueryListNominationSupportersRequest{NominationId: onZenith})
		require.NoError(t, err)
		require.Empty(t, resp.Supporters)
	})

	t.Run("pagination stays inside the nomination", func(t *testing.T) {
		// A higher-numbered nomination's support must not leak into the
		// last page of onAurora.
		nominate(t, f, "blog/post/3", nova)
		var seen []string
		var key []byte
		for {
			resp, err := qs.ListNominationSupporters(f.ctx, &types.QueryListNominationSupportersRequest{
				NominationId: onAurora, Pagination: &query.PageRequest{Key: key, Limit: 2},
			})
			require.NoError(t, err)
			require.LessOrEqual(t, len(resp.Supporters), 2)
			for _, s := range resp.Supporters {
				require.Equal(t, onAurora, s.Support.NominationId)
				seen = append(seen, s.Support.Supporter)
			}
			key = resp.Pagination.NextKey
			if len(key) == 0 {
				break
			}
		}
		require.ElementsMatch(t, []string{aurora, zenith, nova}, seen)
	})
}
