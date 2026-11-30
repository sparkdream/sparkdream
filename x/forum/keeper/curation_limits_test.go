package keeper_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/forum/keeper"
	"sparkdream/x/forum/types"
)

// Item 6: Per-(sentinel, thread_author) pair cooldown and seasonal curation cap.
func TestForumCurationPairCooldownAndSeasonCap(t *testing.T) {
	f := initFixture(t)
	now := int64(86400 * 100) // day 100
	f.ctx = f.sdkCtx().WithBlockTime(time.Unix(now, 0))

	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.CurationReciprocalCooldownEpochs = 7
	params.MaxRewardedCurationsPerEpoch = 5
	params.MaxRewardedCurationsPerSeason = 2
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	f.createTestSentinel(t, testSentinel, "1000000000")
	ms := keeper.NewMsgServerImpl(f.keeper)

	// Thread 1 by testCreator: first confirmation is rewarded.
	t1 := f.createTestPost(t, testCreator, 0, 0)
	r1 := f.createTestPost(t, testCreator2, t1.PostId, t1.PostId)
	proposeReply(t, f, testSentinel, t1.PostId, r1.PostId)
	_, err = ms.ConfirmProposedReply(f.ctx, &types.MsgConfirmProposedReply{Creator: testCreator, ThreadId: t1.PostId})
	require.NoError(t, err)
	require.Len(t, f.repKeeper.mintDreamCalls, 1)

	// Thread 2 by the SAME author on day 101 (within 7-epoch cooldown): reply is
	// accepted, but NO DREAM is minted.
	f.ctx = f.sdkCtx().WithBlockTime(time.Unix(now+86400, 0))
	t2 := f.createTestPost(t, testCreator, 0, 0)
	r2 := f.createTestPost(t, testCreator2, t2.PostId, t2.PostId)
	proposeReply(t, f, testSentinel, t2.PostId, r2.PostId)
	_, err = ms.ConfirmProposedReply(f.ctx, &types.MsgConfirmProposedReply{Creator: testCreator, ThreadId: t2.PostId})
	require.NoError(t, err)
	require.Len(t, f.repKeeper.mintDreamCalls, 1,
		"same (sentinel, author) within reciprocal cooldown must not mint DREAM")

	// Reverse direction (testCreator as sentinel curating testSentinel's thread)
	// within cooldown must ALSO collide on the symmetric pair key!
	f.createTestSentinel(t, testCreator, "1000000000")
	tRev := f.createTestPost(t, testSentinel, 0, 0)
	rRev := f.createTestPost(t, testCreator2, tRev.PostId, tRev.PostId)
	proposeReply(t, f, testCreator, tRev.PostId, rRev.PostId)
	_, err = ms.ConfirmProposedReply(f.ctx, &types.MsgConfirmProposedReply{Creator: testSentinel, ThreadId: tRev.PostId})
	require.NoError(t, err)
	require.Len(t, f.repKeeper.mintDreamCalls, 1,
		"reverse (author, sentinel) reciprocal curation within cooldown must not mint DREAM")

	// Thread 3 by the SAME author on day 108 (past 7-day cooldown): rewarded (2nd in season).
	f.ctx = f.sdkCtx().WithBlockTime(time.Unix(now+8*86400, 0))
	t3 := f.createTestPost(t, testCreator, 0, 0)
	r3 := f.createTestPost(t, testCreator2, t3.PostId, t3.PostId)
	proposeReply(t, f, testSentinel, t3.PostId, r3.PostId)
	_, err = ms.ConfirmProposedReply(f.ctx, &types.MsgConfirmProposedReply{Creator: testCreator, ThreadId: t3.PostId})
	require.NoError(t, err)
	require.Len(t, f.repKeeper.mintDreamCalls, 2)

	// Thread 4 on day 120: season cap (2) already reached -> NO DREAM minted.
	f.ctx = f.sdkCtx().WithBlockTime(time.Unix(now+20*86400, 0))
	t4 := f.createTestPost(t, testCreator, 0, 0)
	r4 := f.createTestPost(t, testCreator2, t4.PostId, t4.PostId)
	proposeReply(t, f, testSentinel, t4.PostId, r4.PostId)
	_, err = ms.ConfirmProposedReply(f.ctx, &types.MsgConfirmProposedReply{Creator: testCreator, ThreadId: t4.PostId})
	require.NoError(t, err)
	require.Len(t, f.repKeeper.mintDreamCalls, 2,
		"curations past MaxRewardedCurationsPerSeason must not mint DREAM")
}

// pairKey mirrors the keeper's symmetric pair key.
func pairKey(a, b string) collections.Pair[string, string] {
	if a > b {
		a, b = b, a
	}
	return collections.Join(a, b)
}

// A key migration must not reset the season count or the pair cooldown: the
// records written under the old address are read through the member's recent
// addresses, and new records are written under the canonical one.
func TestForumCurationLimitsSurviveKeyMigration(t *testing.T) {
	oldSentinel, err := testAddrCodec.BytesToString(sdk.AccAddress(bytes.Repeat([]byte{0x51}, 20)))
	require.NoError(t, err)
	oldAuthor, err := testAddrCodec.BytesToString(sdk.AccAddress(bytes.Repeat([]byte{0x52}, 20)))
	require.NoError(t, err)

	const (
		day       = int64(86400)
		curEpoch  = int64(100)
		cooldown  = uint64(7)
		seasonCap = uint32(2)
	)

	type pairSeed struct {
		a, b  string
		epoch int64
	}
	tests := []struct {
		name string
		// aliases maps a current address to the addresses it migrated from.
		aliases map[string][]string
		// seasonSeed is the season count stored under each address.
		seasonSeed map[string]uint32
		pairSeeds  []pairSeed
		wantMint   bool
		// wantCanonicalSeason is the count under the sentinel's current
		// address afterwards; wantPairEpoch the canonical pair record (0 = none).
		wantCanonicalSeason uint32
		wantPairEpoch       int64
	}{
		{
			name:                "no migration, no history: rewarded",
			wantMint:            true,
			wantCanonicalSeason: 1,
			wantPairEpoch:       curEpoch,
		},
		{
			name:       "migrated sentinel keeps a full season count",
			aliases:    map[string][]string{testSentinel: {oldSentinel}},
			seasonSeed: map[string]uint32{oldSentinel: seasonCap},
		},
		{
			name:                "migrated sentinel: counts are summed over old and new address",
			aliases:             map[string][]string{testSentinel: {oldSentinel}},
			seasonSeed:          map[string]uint32{oldSentinel: 1, testSentinel: 1},
			wantCanonicalSeason: 1,
		},
		{
			name:                "migrated sentinel below the cap is rewarded and counted under the new address",
			aliases:             map[string][]string{testSentinel: {oldSentinel}},
			seasonSeed:          map[string]uint32{oldSentinel: 1},
			wantMint:            true,
			wantCanonicalSeason: 1,
			wantPairEpoch:       curEpoch,
		},
		{
			name:      "migrated sentinel keeps the pair cooldown",
			aliases:   map[string][]string{testSentinel: {oldSentinel}},
			pairSeeds: []pairSeed{{oldSentinel, testCreator, curEpoch - 1}},
		},
		{
			name:      "migrated thread author keeps the pair cooldown",
			aliases:   map[string][]string{testCreator: {oldAuthor}},
			pairSeeds: []pairSeed{{testSentinel, oldAuthor, curEpoch - 1}},
		},
		{
			name:      "both migrated: the old pair record still counts",
			aliases:   map[string][]string{testSentinel: {oldSentinel}, testCreator: {oldAuthor}},
			pairSeeds: []pairSeed{{oldSentinel, oldAuthor, curEpoch - 1}},
		},
		{
			name:    "the latest epoch over all address pairs decides",
			aliases: map[string][]string{testSentinel: {oldSentinel}, testCreator: {oldAuthor}},
			pairSeeds: []pairSeed{
				{oldSentinel, oldAuthor, curEpoch - 50},
				{testSentinel, oldAuthor, curEpoch - 2},
			},
		},
		{
			name:                "an expired cooldown under the old address does not block",
			aliases:             map[string][]string{testSentinel: {oldSentinel}, testCreator: {oldAuthor}},
			pairSeeds:           []pairSeed{{oldSentinel, oldAuthor, curEpoch - 7}},
			wantMint:            true,
			wantCanonicalSeason: 1,
			wantPairEpoch:       curEpoch,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			f.ctx = f.sdkCtx().WithBlockTime(time.Unix(curEpoch*day, 0))

			params, err := f.keeper.Params.Get(f.ctx)
			require.NoError(t, err)
			params.CurationReciprocalCooldownEpochs = cooldown
			params.MaxRewardedCurationsPerEpoch = 5
			params.MaxRewardedCurationsPerSeason = seasonCap
			require.NoError(t, f.keeper.Params.Set(f.ctx, params))

			f.repKeeper.RecentAddressesOfFn = func(_ context.Context, member string) []string {
				return append([]string{member}, tc.aliases[member]...)
			}
			for addr, n := range tc.seasonSeed {
				require.NoError(t, f.keeper.CurationSeasonCount.Set(f.ctx, collections.Join(uint64(0), addr), n))
			}
			for _, p := range tc.pairSeeds {
				require.NoError(t, f.keeper.CurationPairCooldown.Set(f.ctx, pairKey(p.a, p.b), p.epoch))
			}

			f.createTestSentinel(t, testSentinel, "1000000000")
			thread := f.createTestPost(t, testCreator, 0, 0)
			reply := f.createTestPost(t, testCreator2, thread.PostId, thread.PostId)
			proposeReply(t, f, testSentinel, thread.PostId, reply.PostId)
			_, err = keeper.NewMsgServerImpl(f.keeper).ConfirmProposedReply(f.ctx,
				&types.MsgConfirmProposedReply{Creator: testCreator, ThreadId: thread.PostId})
			require.NoError(t, err)

			if tc.wantMint {
				require.Len(t, f.repKeeper.mintDreamCalls, 1)
			} else {
				require.Empty(t, f.repKeeper.mintDreamCalls)
			}

			got, err := f.keeper.CurationSeasonCount.Get(f.ctx, collections.Join(uint64(0), testSentinel))
			if tc.wantCanonicalSeason == 0 {
				require.ErrorIs(t, err, collections.ErrNotFound)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.wantCanonicalSeason, got)
			}
			// Records under the old addresses are never rewritten.
			for addr, n := range tc.seasonSeed {
				if addr == testSentinel {
					continue
				}
				kept, err := f.keeper.CurationSeasonCount.Get(f.ctx, collections.Join(uint64(0), addr))
				require.NoError(t, err)
				require.Equal(t, n, kept)
			}

			epoch, err := f.keeper.CurationPairCooldown.Get(f.ctx, pairKey(testSentinel, testCreator))
			if tc.wantPairEpoch == 0 {
				require.ErrorIs(t, err, collections.ErrNotFound)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.wantPairEpoch, epoch)
			}
		})
	}
}
