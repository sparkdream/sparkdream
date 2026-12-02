package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/season/types"
)

// migrate makes `to` the canonical address of a member who used to sign as
// members[from], the way x/rep's alias contract reports a key migration.
func (sf *supportFixture) migrate(t *testing.T, from int, name string) string {
	t.Helper()
	to, err := sf.addressCodec.BytesToString(sdk.AccAddress(name))
	require.NoError(t, err)
	old := sf.members[from]
	sf.repKeeper.Members[to] = true
	if sf.repKeeper.CanonicalOf == nil {
		sf.repKeeper.CanonicalOf = map[string]string{}
	}
	// The old address resolves to the new one, which lists it among its
	// recent addresses.
	sf.repKeeper.CanonicalOf[old] = to
	return to
}

// A member who moves to a new key inside the nomination window is still one
// member: the support given under the old address is theirs to withdraw, and
// the rules still see it.
func TestNominationSupportFollowsAMigratedSupporter(t *testing.T) {
	sf := newSupportFixture(t)
	resp, err := sf.nominate(t, 1, post(1)) // member 1 backs member 0's post
	require.NoError(t, err)

	successor := sf.migrate(t, 1, "support_successor_01")
	nominateAs := func(ref string) error {
		_, err := sf.ms.Nominate(sf.ctx, &types.MsgNominate{Creator: successor, ContentRef: ref})
		sf.requireInvariant(t)
		return err
	}

	// The same content again, and a second post by the same author, are
	// refused under the new address as they would be under the old.
	require.ErrorIs(t, nominateAs(post(1)), types.ErrAlreadyNominated)
	require.ErrorIs(t, nominateAs(post(7)), types.ErrAuthorAlreadyNominated)

	// The nomination held under the old address counts against the limit.
	params, err := sf.keeper.Params.Get(sf.ctx)
	require.NoError(t, err)
	params.MaxNominationsPerMember = 1
	require.NoError(t, sf.keeper.Params.Set(sf.ctx, params))
	require.ErrorIs(t, nominateAs(post(3)), types.ErrMaxNominationsReached)

	// The successor withdraws the support recorded under the old address.
	_, err = sf.ms.WithdrawNomination(sf.ctx, &types.MsgWithdrawNomination{Creator: successor, NominationId: resp.NominationId})
	require.NoError(t, err)
	sf.requireInvariant(t)
	counted, total := sf.counts(t, resp.NominationId)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(0), total)
	require.NoError(t, nominateAs(post(3)))
}

// An author who migrated is still the author: nominating their own content
// under the new key is a self-nomination, and support traded with them is
// found through either address.
func TestNominationSupportFollowsAMigratedAuthor(t *testing.T) {
	sf := newSupportFixture(t)
	// Member 1 backs member 0's post, then member 0 moves to a new key.
	first, err := sf.nominate(t, 1, post(1))
	require.NoError(t, err)
	successor := sf.migrate(t, 0, "support_successor_00")

	// The successor nominates the content written under the old address.
	resp, err := sf.ms.Nominate(sf.ctx, &types.MsgNominate{Creator: successor, ContentRef: post(7)})
	require.NoError(t, err)
	sf.requireInvariant(t)
	require.False(t, resp.Counted, "the author's own nomination never counts")
	sup, err := sf.keeper.NominationSupport.Get(sf.ctx, collections.Join(resp.NominationId, successor))
	require.NoError(t, err)
	require.True(t, sup.Self)

	// The successor returns member 1's support: a trade, though the first
	// half was recorded against the old address.
	resp, err = sf.ms.Nominate(sf.ctx, &types.MsgNominate{Creator: successor, ContentRef: post(2)})
	require.NoError(t, err)
	sf.requireInvariant(t)
	require.False(t, resp.Counted)
	counted, _ := sf.counts(t, first.NominationId)
	require.Equal(t, uint64(0), counted, "member 1's support of the migrated author stops counting")
}

// Content written under a key the author left outside the dedup horizon
// (an initiative assigned before a migration and completed seasons later)
// is nominated under the author's canonical address: the old address is no
// longer among their recent addresses, so support recorded against it would
// escape the one-voice-per-author and traded-support rules.
func TestNominationOfContentUnderAnExpiredAuthorKey(t *testing.T) {
	sf := newSupportFixture(t)
	old := sf.members[0]
	successor := sf.migrate(t, 0, "support_successor_00")
	sf.repKeeper.ExpiredAliases = map[string]bool{old: true}

	// Member 1 backs post 1, written under the old address.
	first, err := sf.nominate(t, 1, post(1))
	require.NoError(t, err)
	require.True(t, first.Counted)
	nom, err := sf.keeper.Nomination.Get(sf.ctx, first.NominationId)
	require.NoError(t, err)
	require.Equal(t, successor, nom.Author)

	// A second piece by the same author, also under the old address, is
	// refused: one voice per author per season.
	_, err = sf.nominate(t, 1, post(7))
	require.ErrorIs(t, err, types.ErrAuthorAlreadyNominated)

	// The author returns member 1's support: a trade, neither counts.
	resp, err := sf.ms.Nominate(sf.ctx, &types.MsgNominate{Creator: successor, ContentRef: post(2)})
	require.NoError(t, err)
	sf.requireInvariant(t)
	require.False(t, resp.Counted)
	counted, total := sf.counts(t, first.NominationId)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(1), total)

	// Member 1 withdraws: the author's support counts again, and every
	// count stays within its records.
	require.NoError(t, sf.withdraw(t, 1, first.NominationId))
	counted, total = sf.counts(t, first.NominationId)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(0), total)
	counted, total = sf.counts(t, resp.NominationId)
	require.Equal(t, uint64(1), counted)
	require.Equal(t, uint64(1), total)
}

// A nomination awarded before the x/season v3 migration has no payee: its
// retried payout goes to the nominator, as it was awarded, not to the author.
func TestRetroPayoutWithoutPayeeGoesToTheNominator(t *testing.T) {
	sf := newSupportFixture(t)
	nominator, author := sf.members[1], sf.members[0]
	season, err := sf.keeper.Season.Get(sf.ctx)
	require.NoError(t, err)
	season.Status = types.SeasonStatus_SEASON_STATUS_ACTIVE
	require.NoError(t, sf.keeper.Season.Set(sf.ctx, season))
	require.NoError(t, sf.keeper.SetNomination(sf.ctx, types.Nomination{
		Id:             1,
		Nominator:      nominator,
		ContentRef:     post(1),
		Season:         2,
		RewardAmount:   math.LegacyNewDec(900),
		PayoutAttempts: 1,
		Author:         author,
	}))

	params, err := sf.keeper.Params.Get(sf.ctx)
	require.NoError(t, err)
	sf.ctx = sf.ctx.WithBlockHeight(params.EpochBlocks * 10) // retries run on epoch boundaries
	require.NoError(t, sf.keeper.BeginBlocker(sf.ctx))

	record, err := sf.keeper.RetroRewardRecord.Get(sf.ctx, "2/1")
	require.NoError(t, err)
	require.Equal(t, nominator, record.Recipient)
	nom, err := sf.keeper.Nomination.Get(sf.ctx, 1)
	require.NoError(t, err)
	require.True(t, nom.Rewarded)
}
