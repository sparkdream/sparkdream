package keeper_test

import (
	"context"
	"fmt"
	"testing"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/season/keeper"
	"sparkdream/x/season/types"
)

// supportBlog is a BlogKeeper whose posts are authored as the map says. Every
// post it knows is live and from the current season.
type supportBlog struct {
	authors map[uint64]string
}

func (b supportBlog) HasPost(_ context.Context, id uint64) bool {
	_, ok := b.authors[id]
	return ok
}
func (b supportBlog) HasReply(context.Context, uint64) bool { return false }
func (b supportBlog) GetPostAuthor(_ context.Context, id uint64) (string, error) {
	a, ok := b.authors[id]
	if !ok {
		return "", fmt.Errorf("post %d not found", id)
	}
	return a, nil
}
func (b supportBlog) SetPostProfileBio(context.Context, uint64, bool) error { return nil }

func (b supportBlog) LivePost(_ context.Context, id uint64) (string, int64, bool) {
	a, ok := b.authors[id]
	return a, 1, ok
}

// supportFixture is a season in its nomination window with six members and
// blog posts 1..6, post n written by member n-1 (post 7 is a second post by
// member 0).
type supportFixture struct {
	*beginBlockFixture
	ms      types.MsgServer
	members []string
}

func newSupportFixture(t *testing.T) *supportFixture {
	t.Helper()
	f := initBeginBlockFixture(t)
	require.NoError(t, f.keeper.Season.Set(f.ctx, types.Season{
		Number:   3,
		Name:     "Season 3",
		EndBlock: 100_000,
		Status:   types.SeasonStatus_SEASON_STATUS_NOMINATION,
	}))
	sf := &supportFixture{beginBlockFixture: f, ms: keeper.NewMsgServerImpl(f.keeper)}
	authors := map[uint64]string{}
	for i := 0; i < 6; i++ {
		addr, err := f.addressCodec.BytesToString(sdk.AccAddress(fmt.Sprintf("support_member_%02d", i)))
		require.NoError(t, err)
		f.repKeeper.Members[addr] = true
		sf.members = append(sf.members, addr)
		authors[uint64(i+1)] = addr
	}
	authors[7] = sf.members[0]
	f.keeper.SetBlogKeeper(supportBlog{authors: authors})
	f.repKeeper.InvitedBy = map[string]string{}
	return sf
}

func post(id int) string { return fmt.Sprintf("blog/post/%d", id) }

func (sf *supportFixture) nominate(t *testing.T, member int, ref string) (*types.MsgNominateResponse, error) {
	t.Helper()
	resp, err := sf.ms.Nominate(sf.ctx, &types.MsgNominate{Creator: sf.members[member], ContentRef: ref, Rationale: "useful work"})
	sf.requireInvariant(t)
	return resp, err
}

func (sf *supportFixture) withdraw(t *testing.T, member int, id uint64) error {
	t.Helper()
	_, err := sf.ms.WithdrawNomination(sf.ctx, &types.MsgWithdrawNomination{Creator: sf.members[member], NominationId: id})
	sf.requireInvariant(t)
	return err
}

func (sf *supportFixture) requireInvariant(t *testing.T) {
	t.Helper()
	msg, broken := keeper.NominationSupportInvariant(sf.keeper)(sf.ctx)
	require.False(t, broken, msg)
}

func (sf *supportFixture) counts(t *testing.T, id uint64) (counted, total uint64) {
	t.Helper()
	nom, err := sf.keeper.Nomination.Get(sf.ctx, id)
	require.NoError(t, err)
	return nom.SupporterCount, nom.TotalSupporters
}

func TestNominateOpensThenAddsSupport(t *testing.T) {
	sf := newSupportFixture(t)

	// Member 1 opens the nomination of member 0's post.
	resp, err := sf.nominate(t, 1, post(1))
	require.NoError(t, err)
	require.True(t, resp.Created)
	require.True(t, resp.Counted)
	id := resp.NominationId

	nom, err := sf.keeper.Nomination.Get(sf.ctx, id)
	require.NoError(t, err)
	require.Equal(t, sf.members[1], nom.Nominator)
	require.Equal(t, sf.members[0], nom.Author)
	require.Equal(t, "useful work", nom.Rationale)

	// Member 2 nominates the same content: same nomination, one more voice.
	resp, err = sf.nominate(t, 2, post(1))
	require.NoError(t, err)
	require.False(t, resp.Created)
	require.True(t, resp.Counted)
	require.Equal(t, id, resp.NominationId)

	counted, total := sf.counts(t, id)
	require.Equal(t, uint64(2), counted)
	require.Equal(t, uint64(2), total)

	// The nominator stays the member who opened it.
	nom, err = sf.keeper.Nomination.Get(sf.ctx, id)
	require.NoError(t, err)
	require.Equal(t, sf.members[1], nom.Nominator)

	// One nomination of a given content per member.
	_, err = sf.nominate(t, 2, post(1))
	require.ErrorIs(t, err, types.ErrAlreadyNominated)
}

func TestAuthorMayNominateOwnContentButNeverCounts(t *testing.T) {
	sf := newSupportFixture(t)

	resp, err := sf.nominate(t, 0, post(1))
	require.NoError(t, err)
	require.True(t, resp.Created)
	require.False(t, resp.Counted)

	counted, total := sf.counts(t, resp.NominationId)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(1), total)

	sup, err := sf.keeper.NominationSupport.Get(sf.ctx, collections.Join(resp.NominationId, sf.members[0]))
	require.NoError(t, err)
	require.True(t, sup.Self)

	// It uses one of the author's nominations all the same.
	held, err := sf.keeper.NominationCountBy.Get(sf.ctx, collections.Join(uint64(3), sf.members[0]))
	require.NoError(t, err)
	require.Equal(t, uint64(1), held)

	// The author may nominate a second post of their own: the one voice per
	// author rule is about other members' support.
	_, err = sf.nominate(t, 0, post(7))
	require.NoError(t, err)
}

func TestNominationIndependenceFromAuthor(t *testing.T) {
	sf := newSupportFixture(t)
	// Member 1 invited member 0 (the author of post 1); member 0 invited
	// member 2; member 3 was invited by member 1 too (a sibling of the
	// author, two hops away).
	sf.repKeeper.InvitedBy[sf.members[0]] = sf.members[1]
	sf.repKeeper.InvitedBy[sf.members[2]] = sf.members[0]
	sf.repKeeper.InvitedBy[sf.members[3]] = sf.members[1]

	tests := []struct {
		name    string
		member  int
		wantErr error
	}{
		{"the author's inviter", 1, types.ErrNominationNotIndependent},
		{"a member the author invited", 2, types.ErrNominationNotIndependent},
		{"a member who shares the author's inviter", 3, nil},
		{"an unrelated member", 4, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := sf.nominate(t, tc.member, post(1))
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}

	// A refused nomination leaves nothing behind: the content is nominated
	// by the two members who were allowed.
	id, err := sf.keeper.NominationIDByRef.Get(sf.ctx, collections.Join(uint64(3), post(1)))
	require.NoError(t, err)
	counted, total := sf.counts(t, id)
	require.Equal(t, uint64(2), counted)
	require.Equal(t, uint64(2), total)
}

func TestOneVoicePerAuthor(t *testing.T) {
	sf := newSupportFixture(t)

	// Posts 1 and 7 are both by member 0.
	resp, err := sf.nominate(t, 1, post(1))
	require.NoError(t, err)

	_, err = sf.nominate(t, 1, post(7))
	require.ErrorIs(t, err, types.ErrAuthorAlreadyNominated)

	// Another member is free to back the second post.
	_, err = sf.nominate(t, 2, post(7))
	require.NoError(t, err)

	// Withdrawing frees the voice for the other post.
	require.NoError(t, sf.withdraw(t, 1, resp.NominationId))
	_, err = sf.nominate(t, 1, post(7))
	require.NoError(t, err)
}

func TestTradedSupportDoesNotCount(t *testing.T) {
	sf := newSupportFixture(t)

	// Post 1 is by member 0, post 2 by member 1. Member 2 backs post 1
	// first, so the trade shows against an unrelated voice.
	first, err := sf.nominate(t, 2, post(1))
	require.NoError(t, err)
	onPost1 := first.NominationId

	// Member 1 backs member 0's post: counts.
	resp, err := sf.nominate(t, 1, post(1))
	require.NoError(t, err)
	require.True(t, resp.Counted)
	counted, total := sf.counts(t, onPost1)
	require.Equal(t, uint64(2), counted)
	require.Equal(t, uint64(2), total)

	// Member 0 returns it on member 1's post: neither counts.
	resp, err = sf.nominate(t, 0, post(2))
	require.NoError(t, err)
	require.False(t, resp.Counted)
	onPost2 := resp.NominationId

	counted, total = sf.counts(t, onPost1)
	require.Equal(t, uint64(1), counted, "member 1's support of post 1 stops counting")
	require.Equal(t, uint64(2), total)
	counted, total = sf.counts(t, onPost2)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(1), total)

	// The supporters query shows which voices count.
	qs := keeper.NewQueryServerImpl(sf.keeper)
	list, err := qs.ListNominationSupporters(sf.ctx, &types.QueryListNominationSupportersRequest{NominationId: onPost1})
	require.NoError(t, err)
	byMember := map[string]bool{}
	for _, s := range list.Supporters {
		byMember[s.Support.Supporter] = s.Counted
	}
	require.Equal(t, map[string]bool{sf.members[2]: true, sf.members[1]: false}, byMember)

	// Member 0 withdraws: member 1's support of post 1 counts again.
	require.NoError(t, sf.withdraw(t, 0, onPost2))
	counted, _ = sf.counts(t, onPost1)
	require.Equal(t, uint64(2), counted)
	counted, total = sf.counts(t, onPost2)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(0), total)
}

func TestTradedSupportWithdrawnByTheFirstSide(t *testing.T) {
	sf := newSupportFixture(t)

	a, err := sf.nominate(t, 1, post(1)) // member 1 -> member 0's post
	require.NoError(t, err)
	b, err := sf.nominate(t, 0, post(2)) // member 0 -> member 1's post
	require.NoError(t, err)

	// The side that came first withdraws: the returned support now counts.
	require.NoError(t, sf.withdraw(t, 1, a.NominationId))
	counted, total := sf.counts(t, b.NominationId)
	require.Equal(t, uint64(1), counted)
	require.Equal(t, uint64(1), total)
	counted, total = sf.counts(t, a.NominationId)
	require.Equal(t, uint64(0), counted)
	require.Equal(t, uint64(0), total)
}

func TestNominationsPerMemberLimit(t *testing.T) {
	sf := newSupportFixture(t)
	params, err := sf.keeper.Params.Get(sf.ctx)
	require.NoError(t, err)
	params.MaxNominationsPerMember = 2
	require.NoError(t, sf.keeper.Params.Set(sf.ctx, params))

	first, err := sf.nominate(t, 5, post(1))
	require.NoError(t, err)
	_, err = sf.nominate(t, 5, post(2))
	require.NoError(t, err)

	// Supporting an existing nomination or opening one: both use a slot.
	_, err = sf.nominate(t, 4, post(3))
	require.NoError(t, err)
	_, err = sf.nominate(t, 5, post(3))
	require.ErrorIs(t, err, types.ErrMaxNominationsReached)
	_, err = sf.nominate(t, 5, post(4))
	require.ErrorIs(t, err, types.ErrMaxNominationsReached)

	// Withdrawing frees one.
	require.NoError(t, sf.withdraw(t, 5, first.NominationId))
	_, err = sf.nominate(t, 5, post(3))
	require.NoError(t, err)
}

func TestWithdrawNominationErrors(t *testing.T) {
	sf := newSupportFixture(t)
	resp, err := sf.nominate(t, 1, post(1))
	require.NoError(t, err)

	require.ErrorIs(t, sf.withdraw(t, 2, resp.NominationId), types.ErrNominationSupportNotFound)
	require.ErrorIs(t, sf.withdraw(t, 1, 999), types.ErrNominationNotFound)

	// A nomination of an earlier season is settled.
	require.NoError(t, sf.keeper.SetNomination(sf.ctx, types.Nomination{Id: 50, Season: 2, ContentRef: post(1), Nominator: sf.members[1]}))
	require.ErrorIs(t, sf.withdraw(t, 1, 50), types.ErrNominationNotFound)
	require.NoError(t, sf.keeper.Nomination.Remove(sf.ctx, 50))
	require.NoError(t, sf.keeper.NominationsBySeason.Remove(sf.ctx, collections.Join(uint64(2), uint64(50))))

	// Outside the nomination window nothing moves.
	season, err := sf.keeper.Season.Get(sf.ctx)
	require.NoError(t, err)
	season.Status = types.SeasonStatus_SEASON_STATUS_ACTIVE
	require.NoError(t, sf.keeper.Season.Set(sf.ctx, season))
	require.ErrorIs(t, sf.withdraw(t, 1, resp.NominationId), types.ErrSeasonNotInNominationPhase)
}

func TestNominationXPIsPaidForCountedSupportAndNotFarmed(t *testing.T) {
	sf := newSupportFixture(t)
	params, err := sf.keeper.Params.Get(sf.ctx)
	require.NoError(t, err)
	params.MaxNominationsPerMember = 1
	params.XpNomination = 7
	require.NoError(t, sf.keeper.Params.Set(sf.ctx, params))

	xp := func(member int) uint64 {
		profile, err := sf.keeper.MemberProfile.Get(sf.ctx, sf.members[member])
		if err != nil {
			return 0
		}
		return profile.SeasonXp
	}

	// The author's own nomination does not count and earns nothing.
	_, err = sf.nominate(t, 0, post(1))
	require.NoError(t, err)
	require.Equal(t, uint64(0), xp(0))

	// A counted nomination earns xp_nomination.
	resp, err := sf.nominate(t, 1, post(1))
	require.NoError(t, err)
	require.Equal(t, uint64(7), xp(1))

	// Withdrawing and nominating again earns nothing more: the grants are
	// limited to max_nominations_per_member per season.
	require.NoError(t, sf.withdraw(t, 1, resp.NominationId))
	_, err = sf.nominate(t, 1, post(3))
	require.NoError(t, err)
	require.Equal(t, uint64(7), xp(1))
}

func TestNominationSupportGenesisRoundTrip(t *testing.T) {
	sf := newSupportFixture(t)
	_, err := sf.nominate(t, 1, post(1)) // counted, then traded
	require.NoError(t, err)
	_, err = sf.nominate(t, 0, post(2)) // the trade
	require.NoError(t, err)
	_, err = sf.nominate(t, 2, post(1)) // counted
	require.NoError(t, err)
	_, err = sf.nominate(t, 3, post(4)) // self
	require.NoError(t, err)

	exported, err := sf.keeper.ExportGenesis(sf.ctx)
	require.NoError(t, err)
	require.Len(t, exported.NominationSupportList, 4)
	require.NoError(t, exported.Validate())

	// Import into a fresh keeper: the derived indexes are rebuilt, so the
	// counts check out and the rules still see the imported support.
	fresh := newSupportFixture(t)
	require.NoError(t, fresh.keeper.InitGenesis(fresh.ctx, *exported))
	fresh.requireInvariant(t)

	id, err := fresh.keeper.NominationIDByRef.Get(fresh.ctx, collections.Join(uint64(3), post(1)))
	require.NoError(t, err)
	counted, total := fresh.counts(t, id)
	require.Equal(t, uint64(1), counted)
	require.Equal(t, uint64(2), total)

	_, err = fresh.nominate(t, 1, post(7)) // member 1 already backs member 0
	require.ErrorIs(t, err, types.ErrAuthorAlreadyNominated)
	_, err = fresh.nominate(t, 2, post(1))
	require.ErrorIs(t, err, types.ErrAlreadyNominated)

	again, err := fresh.keeper.ExportGenesis(fresh.ctx)
	require.NoError(t, err)
	require.ElementsMatch(t, exported.NominationSupportList, again.NominationSupportList)
	require.ElementsMatch(t, exported.NominationList, again.NominationList)
	require.ElementsMatch(t, exported.NominationXpGrantList, again.NominationXpGrantList)
}
