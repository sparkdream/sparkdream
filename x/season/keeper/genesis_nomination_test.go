package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	"github.com/stretchr/testify/require"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// Nominations and their support survive an export and import: the support
// records, the indexes rebuilt from them (nominations held, supporter/author
// pairs, content refs) and the XP grant counters.
func TestGenesisNominationSupportRoundTrip(t *testing.T) {
	src := initBeginBlockFixture(t)
	aurora, zenith, nova := retroAddr("aurora"), retroAddr("zenith"), retroAddr("nova")
	members := []string{aurora, zenith, nova}
	posts := map[uint64]string{1: aurora, 2: zenith, 3: nova}
	seed := func(f *beginBlockFixture) {
		for _, m := range members {
			f.repKeeper.SetMember(m, 0, nil, 0)
		}
		f.keeper.SetBlogKeeper(stubBlog{authors: posts})
	}
	seed(src)
	require.NoError(t, src.keeper.Season.Set(src.ctx, types.Season{
		Number: 1, Name: "Phoenix", EndBlock: 100000, Status: types.SeasonStatus_SEASON_STATUS_NOMINATION,
	}))
	// Counted support, a traded pair and an author's own support.
	onAurora := nominate(t, src, "blog/post/1", zenith, nova, aurora)[0].NominationId
	onZenith := nominate(t, src, "blog/post/2", aurora)[0].NominationId
	requireNominationSupportInvariant(t, src.ctx, src.keeper)

	exported, err := src.keeper.ExportGenesis(src.ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	require.Len(t, exported.NominationList, 2)
	require.Len(t, exported.NominationSupportList, 4)
	require.NotEmpty(t, exported.NominationXpGrantList, "counted nominations earned XP")

	dst := initBeginBlockFixture(t)
	seed(dst)
	require.NoError(t, dst.keeper.InitGenesis(dst.ctx, *exported))
	requireNominationSupportInvariant(t, dst.ctx, dst.keeper)

	again, err := dst.keeper.ExportGenesis(dst.ctx)
	require.NoError(t, err)
	require.Equal(t, exported.NominationList, again.NominationList)
	require.Equal(t, exported.NominationSupportList, again.NominationSupportList)
	require.Equal(t, exported.NominationXpGrantList, again.NominationXpGrantList)
	require.Equal(t, exported.NominationCount, again.NominationCount)

	// The indexes are rebuilt from the support records.
	held, err := dst.keeper.NominationCountBy.Get(dst.ctx, collections.Join(uint64(1), aurora))
	require.NoError(t, err)
	require.Equal(t, uint64(2), held, "aurora holds her own and the one on zenith's post")
	id, err := dst.keeper.NominationSupportPair.Get(dst.ctx, collections.Join3(uint64(1), zenith, aurora))
	require.NoError(t, err)
	require.Equal(t, onAurora, id)
	has, err := dst.keeper.NominationSupportPair.Has(dst.ctx, collections.Join3(uint64(1), aurora, aurora))
	require.NoError(t, err)
	require.False(t, has, "an author's own support has no pair entry")
	id, err = dst.keeper.NominationIDByRef.Get(dst.ctx, collections.Join(uint64(1), "blog/post/2"))
	require.NoError(t, err)
	require.Equal(t, onZenith, id)

	// The imported chain applies the rules against the imported state.
	ms := keeper.NewMsgServerImpl(dst.keeper)
	_, err = ms.Nominate(dst.ctx, &types.MsgNominate{Creator: nova, ContentRef: "blog/post/1"})
	require.ErrorIs(t, err, types.ErrAlreadyNominated)
	_, err = ms.WithdrawNomination(dst.ctx, &types.MsgWithdrawNomination{Creator: aurora, NominationId: onZenith})
	require.NoError(t, err)
	nom, err := dst.keeper.Nomination.Get(dst.ctx, onAurora)
	require.NoError(t, err)
	require.Equal(t, uint64(2), nom.SupporterCount, "zenith's support counts once the trade is withdrawn")
	third := nominate(t, dst, "blog/post/3", aurora)[0]
	require.True(t, third.Created)
	require.Greater(t, third.NominationId, onZenith, "the id sequence continues after the imported nominations")
	requireNominationSupportInvariant(t, dst.ctx, dst.keeper)
}

// Genesis refuses support that does not fit its nomination.
func TestGenesisNominationSupportValidation(t *testing.T) {
	aurora, zenith := retroAddr("aurora"), retroAddr("zenith")
	base := func() *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.NominationList = []types.Nomination{{Id: 1, Season: 1, Author: aurora, ContentRef: "blog/post/1", SupporterCount: 1, TotalSupporters: 1}}
		gs.NominationCount = 1
		gs.NominationSupportList = []types.NominationSupport{{NominationId: 1, Supporter: zenith, Author: aurora, Season: 1}}
		return gs
	}
	tests := []struct {
		name    string
		mutate  func(gs *types.GenesisState)
		wantErr string
	}{
		{name: "consistent", mutate: func(*types.GenesisState) {}},
		{
			name:    "support of a missing nomination",
			mutate:  func(gs *types.GenesisState) { gs.NominationSupportList[0].NominationId = 9 },
			wantErr: "missing nomination",
		},
		{
			name:    "support without a supporter",
			mutate:  func(gs *types.GenesisState) { gs.NominationSupportList[0].Supporter = "" },
			wantErr: "no supporter",
		},
		{
			name:    "support of another season",
			mutate:  func(gs *types.GenesisState) { gs.NominationSupportList[0].Season = 2 },
			wantErr: "season",
		},
		{
			name: "duplicated support",
			mutate: func(gs *types.GenesisState) {
				gs.NominationSupportList = append(gs.NominationSupportList, gs.NominationSupportList[0])
			},
			wantErr: "duplicated nomination support",
		},
		{
			name:    "total_supporters out of step with the records",
			mutate:  func(gs *types.GenesisState) { gs.NominationList[0].TotalSupporters = 3 },
			wantErr: "total_supporters",
		},
		{
			name:    "supporter_count above total_supporters",
			mutate:  func(gs *types.GenesisState) { gs.NominationList[0].SupporterCount = 2 },
			wantErr: "supporter_count",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gs := base()
			tc.mutate(gs)
			err := gs.Validate()
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
