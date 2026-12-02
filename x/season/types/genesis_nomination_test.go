package types_test

import (
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"sparkdream/x/season/types"
)

// Genesis validation of the nomination records: each derived index holds one
// entry per key, so the lists must not carry two.
func TestGenesisValidateNominationRecords(t *testing.T) {
	nom := func(id uint64, ref string, total, counted uint64) types.Nomination {
		return types.Nomination{
			Id: id, Season: 3, ContentRef: ref, Nominator: "aurora", Author: "phoenix",
			RewardAmount: math.LegacyZeroDec(), TotalSupporters: total, SupporterCount: counted,
		}
	}
	sup := func(id uint64, supporter string) types.NominationSupport {
		return types.NominationSupport{NominationId: id, Supporter: supporter, Author: "phoenix", Season: 3}
	}

	tests := []struct {
		name    string
		mutate  func(gs *types.GenesisState)
		wantErr string
	}{
		{
			name: "valid",
			mutate: func(gs *types.GenesisState) {
				gs.NominationList = []types.Nomination{nom(1, "blog/post/1", 2, 2)}
				gs.NominationSupportList = []types.NominationSupport{sup(1, "aurora"), sup(1, "zenith")}
				gs.NominationXpGrantList = []types.NominationXpGrant{{Season: 3, Member: "aurora", Grants: 1}}
			},
		},
		{
			name: "two nominations of the same content in a season",
			mutate: func(gs *types.GenesisState) {
				gs.NominationList = []types.Nomination{nom(1, "blog/post/1", 0, 0), nom(2, "blog/post/1", 0, 0)}
			},
			wantErr: "both nominate blog/post/1",
		},
		{
			name: "the same content in two seasons is fine",
			mutate: func(gs *types.GenesisState) {
				other := nom(2, "blog/post/1", 0, 0)
				other.Season = 4
				gs.NominationList = []types.Nomination{nom(1, "blog/post/1", 0, 0), other}
			},
		},
		{
			name: "a member supporting one author twice in a season",
			mutate: func(gs *types.GenesisState) {
				gs.NominationList = []types.Nomination{nom(1, "blog/post/1", 1, 1), nom(2, "blog/post/2", 1, 1)}
				gs.NominationSupportList = []types.NominationSupport{sup(1, "zenith"), sup(2, "zenith")}
			},
			wantErr: "supports author phoenix twice",
		},
		{
			name: "the author nominating two of their own posts is fine",
			mutate: func(gs *types.GenesisState) {
				gs.NominationList = []types.Nomination{nom(1, "blog/post/1", 1, 0), nom(2, "blog/post/2", 1, 0)}
				a, b := sup(1, "phoenix"), sup(2, "phoenix")
				a.Self, b.Self = true, true
				gs.NominationSupportList = []types.NominationSupport{a, b}
			},
		},
		{
			name: "the author's own support not marked self",
			mutate: func(gs *types.GenesisState) {
				gs.NominationList = []types.Nomination{nom(1, "blog/post/1", 1, 1)}
				gs.NominationSupportList = []types.NominationSupport{sup(1, "phoenix")}
			},
			wantErr: "not marked self",
		},
		{
			name: "support naming another author than its nomination",
			mutate: func(gs *types.GenesisState) {
				gs.NominationList = []types.Nomination{nom(1, "blog/post/1", 1, 1)}
				s := sup(1, "zenith")
				s.Author = "aurora"
				gs.NominationSupportList = []types.NominationSupport{s}
			},
			wantErr: "names author",
		},
		{
			name: "an XP grant without a member",
			mutate: func(gs *types.GenesisState) {
				gs.NominationXpGrantList = []types.NominationXpGrant{{Season: 3, Grants: 1}}
			},
			wantErr: "has no member",
		},
		{
			name: "a duplicated XP grant",
			mutate: func(gs *types.GenesisState) {
				gs.NominationXpGrantList = []types.NominationXpGrant{{Season: 3, Member: "aurora", Grants: 1}, {Season: 3, Member: "aurora", Grants: 2}}
			},
			wantErr: "duplicated nomination XP grant",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gs := types.DefaultGenesis()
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
