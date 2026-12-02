package keeper_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	reptypes "sparkdream/x/rep/types"
	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// unlockRecordingRep records the DREAM the migration unlocks, and can fail
// the unlock of chosen addresses.
type unlockRecordingRep struct {
	*mockRepKeeper
	unlocked map[string]math.Int
	failWith map[string]error
}

func (r *unlockRecordingRep) UnlockDREAM(_ context.Context, addr sdk.AccAddress, amount math.Int) error {
	if err, ok := r.failWith[addr.String()]; ok {
		return err
	}
	cur, ok := r.unlocked[addr.String()]
	if !ok {
		cur = math.ZeroInt()
	}
	r.unlocked[addr.String()] = cur.Add(amount)
	return nil
}

// legacyNominationState builds a season store as a network holds it before
// the v3 migration: nominations with DREAM stakes, the (season, ref) set,
// per-nominator counts, and params without the new fields.
type legacyNominationState struct {
	*supportFixture
	rep *unlockRecordingRep
}

func newLegacyNominationState(t *testing.T) *legacyNominationState {
	t.Helper()
	sf := newSupportFixture(t)
	rep := &unlockRecordingRep{mockRepKeeper: sf.repKeeper, unlocked: map[string]math.Int{}, failWith: map[string]error{}}
	sf.keeper.SetRepKeeper(rep)
	// The handlers hold the keeper by value: rebuild the message server on
	// the keeper that now reads the recording rep.
	sf.ms = keeper.NewMsgServerImpl(sf.keeper)

	params, err := sf.keeper.Params.Get(sf.ctx)
	require.NoError(t, err)
	params.NominationMinTrustLevel = types.LegacyNominationMinTrustLevel
	params.RetroRewardMinSupporters = 0
	params.XpNomination = 0
	require.NoError(t, sf.keeper.Params.Set(sf.ctx, params))
	return &legacyNominationState{supportFixture: sf, rep: rep}
}

// addLegacyNomination writes a nomination the way the old handler indexed it.
func (ls *legacyNominationState) addLegacyNomination(t *testing.T, id, season uint64, nominator, author int, ref string) {
	t.Helper()
	require.NoError(t, ls.keeper.SetNomination(ls.ctx, types.Nomination{
		Id:           id,
		Nominator:    ls.members[nominator],
		ContentRef:   ref,
		Season:       season,
		RewardAmount: math.LegacyZeroDec(),
		Author:       ls.members[author],
	}))
	require.NoError(t, ls.keeper.NominationsByRef.Set(ls.ctx, collections.Join(season, ref)))
	key := collections.Join(season, ls.members[nominator])
	n, err := ls.keeper.NominationCountBy.Get(ls.ctx, key)
	if err != nil {
		require.ErrorIs(t, err, collections.ErrNotFound)
	}
	require.NoError(t, ls.keeper.NominationCountBy.Set(ls.ctx, key, n+1))
	if id > 0 {
		cur, err := ls.keeper.NominationSeq.Peek(ls.ctx)
		require.NoError(t, err)
		if cur < id {
			require.NoError(t, ls.keeper.NominationSeq.Set(ls.ctx, id))
		}
	}
}

func (ls *legacyNominationState) addLegacyStake(t *testing.T, id uint64, staker int, udream int64) {
	t.Helper()
	require.NoError(t, ls.keeper.NominationStake.Set(ls.ctx, fmt.Sprintf("%d/%s", id, ls.members[staker]), types.NominationStake{
		NominationId:  id,
		Staker:        ls.members[staker],
		Amount:        math.LegacyNewDec(udream),
		StakedAtBlock: 10,
	}))
}

func (ls *legacyNominationState) stakesLeft(t *testing.T) int {
	t.Helper()
	n := 0
	require.NoError(t, ls.keeper.NominationStake.Walk(ls.ctx, nil, func(string, types.NominationStake) (bool, error) {
		n++
		return false, nil
	}))
	return n
}

func TestMigrateNominationSupport(t *testing.T) {
	ls := newLegacyNominationState(t)
	// Member 5 invited member 3, the author of post 4.
	ls.repKeeper.InvitedBy[ls.members[3]] = ls.members[5]

	// Current season (3): member 1 nominated member 0's post; member 2 and
	// member 4 staked on it. Member 5 nominated the post of their invitee.
	ls.addLegacyNomination(t, 1, 3, 1, 0, post(1))
	ls.addLegacyStake(t, 1, 2, 40_000_000)
	ls.addLegacyStake(t, 1, 4, 10_000_000)
	ls.addLegacyNomination(t, 2, 3, 5, 3, post(4))
	// An earlier season's nomination with a stake that was never returned.
	ls.addLegacyNomination(t, 3, 2, 1, 2, post(3))
	ls.addLegacyStake(t, 3, 4, 5_000_000)

	require.NoError(t, ls.keeper.MigrateNominationSupport(ls.ctx))

	// Every stake is back with its staker and the collection is empty.
	require.Equal(t, 0, ls.stakesLeft(t))
	require.Equal(t, math.NewInt(40_000_000), ls.rep.unlocked[sdk.MustAccAddressFromBech32(ls.members[2]).String()])
	require.Equal(t, math.NewInt(15_000_000), ls.rep.unlocked[sdk.MustAccAddressFromBech32(ls.members[4]).String()])

	// Params: the new ones are set, the trust level moves off the old default.
	params, err := ls.keeper.Params.Get(ls.ctx)
	require.NoError(t, err)
	require.Equal(t, types.DefaultRetroRewardMinSupporters, params.RetroRewardMinSupporters)
	require.Equal(t, types.DefaultXpNomination, params.XpNomination)
	require.Equal(t, types.DefaultNominationMinTrustLevel, params.NominationMinTrustLevel)
	require.NoError(t, params.Validate())

	// The ref set is replaced by the ref -> id map, for every nomination.
	legacyRefs := 0
	require.NoError(t, ls.keeper.NominationsByRef.Walk(ls.ctx, nil, func(collections.Pair[uint64, string]) (bool, error) {
		legacyRefs++
		return false, nil
	}))
	require.Equal(t, 0, legacyRefs)
	for id, key := range map[uint64]collections.Pair[uint64, string]{
		1: collections.Join(uint64(3), post(1)),
		2: collections.Join(uint64(3), post(4)),
		3: collections.Join(uint64(2), post(3)),
	} {
		got, err := ls.keeper.NominationIDByRef.Get(ls.ctx, key)
		require.NoError(t, err)
		require.Equal(t, id, got)
	}

	// The current season's nominator supports their nomination...
	counted, total := ls.counts(t, 1)
	require.Equal(t, uint64(1), counted)
	require.Equal(t, uint64(1), total)
	// ...unless the rules refuse them (one invitation hop from the author).
	counted, total = ls.counts(t, 2)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(0), total)
	// A past season's nomination is left as history.
	counted, total = ls.counts(t, 3)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(0), total)

	// The per-member counts now count support records only.
	held, err := ls.keeper.NominationCountBy.Get(ls.ctx, collections.Join(uint64(3), ls.members[1]))
	require.NoError(t, err)
	require.Equal(t, uint64(1), held)
	_, err = ls.keeper.NominationCountBy.Get(ls.ctx, collections.Join(uint64(3), ls.members[5]))
	require.ErrorIs(t, err, collections.ErrNotFound)
	_, err = ls.keeper.NominationCountBy.Get(ls.ctx, collections.Join(uint64(2), ls.members[1]))
	require.ErrorIs(t, err, collections.ErrNotFound)

	ls.requireInvariant(t)

	// The season carries on under the new rules: a former staker adds their
	// voice with the one message, and the content cannot be opened twice.
	season, err := ls.keeper.Season.Get(ls.ctx)
	require.NoError(t, err)
	require.Equal(t, types.SeasonStatus_SEASON_STATUS_NOMINATION, season.Status)
	resp, err := ls.nominate(t, 2, post(1))
	require.NoError(t, err)
	require.False(t, resp.Created)
	require.Equal(t, uint64(1), resp.NominationId)
	counted, _ = ls.counts(t, 1)
	require.Equal(t, uint64(2), counted)
}

func TestMigrateNominationSupportStakeUnlockFailures(t *testing.T) {
	t.Run("a lock that is already gone is dropped", func(t *testing.T) {
		ls := newLegacyNominationState(t)
		ls.addLegacyNomination(t, 1, 3, 1, 0, post(1))
		ls.addLegacyStake(t, 1, 2, 40_000_000)
		// The staker was zeroed: x/rep burned the DREAM behind the lock.
		ls.rep.failWith[sdk.MustAccAddressFromBech32(ls.members[2]).String()] = reptypes.ErrInsufficientStake

		require.NoError(t, ls.keeper.MigrateNominationSupport(ls.ctx))
		require.Equal(t, 0, ls.stakesLeft(t))
		require.Empty(t, ls.rep.unlocked)
	})

	t.Run("any other failure keeps the record and never stops the upgrade", func(t *testing.T) {
		ls := newLegacyNominationState(t)
		ls.addLegacyNomination(t, 1, 3, 1, 0, post(1))
		ls.addLegacyStake(t, 1, 2, 40_000_000)
		ls.addLegacyStake(t, 1, 4, 10_000_000)
		ls.rep.failWith[sdk.MustAccAddressFromBech32(ls.members[2]).String()] = errors.New("store unavailable")
		ls.ctx = ls.ctx.WithEventManager(sdk.NewEventManager())

		// A migration that returns an error halts every validator at the
		// upgrade height, so one stake that cannot be returned must not.
		require.NoError(t, ls.keeper.MigrateNominationSupport(ls.ctx))

		// The failed stake's record is kept, so the DREAM behind it can
		// still be traced and returned; the other stake is back.
		require.Equal(t, 1, ls.stakesLeft(t))
		kept, err := ls.keeper.NominationStake.Has(ls.ctx, fmt.Sprintf("1/%s", ls.members[2]))
		require.NoError(t, err)
		require.True(t, kept)
		require.Equal(t, math.NewInt(10_000_000), ls.rep.unlocked[sdk.MustAccAddressFromBech32(ls.members[4]).String()])

		var failed, returned int
		for _, ev := range ls.ctx.EventManager().Events() {
			switch ev.Type {
			case "nomination_stake_return_failed":
				failed++
			case "nomination_stake_returned":
				returned++
			}
		}
		require.Equal(t, 1, failed)
		require.Equal(t, 1, returned)

		// The rest of the migration ran.
		params, err := ls.keeper.Params.Get(ls.ctx)
		require.NoError(t, err)
		require.Equal(t, types.DefaultRetroRewardMinSupporters, params.RetroRewardMinSupporters)
		counted, _ := ls.counts(t, 1)
		require.Equal(t, uint64(1), counted)
	})
}

// A nominator who is no longer an active member does not become a supporter.
func TestMigrateNominationSupportSkipsInactiveNominator(t *testing.T) {
	ls := newLegacyNominationState(t)
	ls.addLegacyNomination(t, 1, 3, 1, 0, post(1))
	delete(ls.repKeeper.Members, ls.members[1]) // zeroed since nominating

	require.NoError(t, ls.keeper.MigrateNominationSupport(ls.ctx))

	counted, total := ls.counts(t, 1)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(0), total)
	ls.requireInvariant(t)
}

// A pre-v3 nomination whose author or nominator left a key outside the
// dedup horizon is migrated under canonical addresses, the author saved even
// when the nominator's support is not added: every later support copies it.
func TestMigrateNominationSupportCanonicalizesExpiredKeys(t *testing.T) {
	ls := newLegacyNominationState(t)
	ls.addLegacyNomination(t, 1, 3, 1, 0, post(1))
	ls.addLegacyNomination(t, 2, 3, 3, 0, post(7))
	oldAuthor, oldNominator := ls.members[0], ls.members[1]
	author := ls.migrate(t, 0, "support_successor_00")
	nominator := ls.migrate(t, 1, "support_successor_01")
	ls.repKeeper.ExpiredAliases = map[string]bool{oldAuthor: true, oldNominator: true}
	delete(ls.repKeeper.Members, ls.members[3]) // nomination 2's nominator was zeroed

	require.NoError(t, ls.keeper.MigrateNominationSupport(ls.ctx))
	ls.requireInvariant(t)

	for _, id := range []uint64{1, 2} {
		nom, err := ls.keeper.Nomination.Get(ls.ctx, id)
		require.NoError(t, err)
		require.Equal(t, author, nom.Author)
	}
	_, err := ls.keeper.NominationSupport.Get(ls.ctx, collections.Join(uint64(1), nominator))
	require.NoError(t, err)
	counted, total := ls.counts(t, 1)
	require.Equal(t, uint64(1), counted)
	require.Equal(t, uint64(1), total)

	// The nominator's support of this author is found under the new key.
	_, err = ls.ms.Nominate(ls.ctx, &types.MsgNominate{Creator: nominator, ContentRef: post(7)})
	require.ErrorIs(t, err, types.ErrAuthorAlreadyNominated)
}

func TestMigrateNominationSupportKeepsAnOwedLegacyPayout(t *testing.T) {
	ls := newLegacyNominationState(t)
	// Awarded before the upgrade, payout failed and is queued for retry: no
	// payee is recorded, so it stays owed to the nominator.
	require.NoError(t, ls.keeper.SetNomination(ls.ctx, types.Nomination{
		Id:             1,
		Nominator:      ls.members[1],
		ContentRef:     post(1),
		Season:         3,
		RewardAmount:   math.LegacyNewDec(900),
		PayoutAttempts: 1,
		Author:         ls.members[0],
	}))
	require.NoError(t, ls.keeper.NominationsByRef.Set(ls.ctx, collections.Join(uint64(3), post(1))))

	require.NoError(t, ls.keeper.MigrateNominationSupport(ls.ctx))

	nom, err := ls.keeper.Nomination.Get(ls.ctx, 1)
	require.NoError(t, err)
	require.Empty(t, nom.Payee)
	require.Equal(t, uint64(0), nom.TotalSupporters, "an awarded nomination takes no support")
	owed, err := ls.keeper.RetroPayoutRetry.Has(ls.ctx, collections.Join(uint64(3), uint64(1)))
	require.NoError(t, err)
	require.True(t, owed)
}
