package keeper_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// contentRepStub answers the content lookups of every content module for
// the content reputation tests: the author lookups CreateStake needs and
// ContentRepInfo. Items are keyed by (target type, id).
type contentRepStub struct {
	items map[string]types.ContentRepInfo
}

func contentRepStubKey(t types.StakeTargetType, id uint64) string {
	return fmt.Sprintf("%d/%d", int32(t), id)
}

func (s *contentRepStub) set(t types.StakeTargetType, id uint64, info types.ContentRepInfo) {
	if s.items == nil {
		s.items = map[string]types.ContentRepInfo{}
	}
	s.items[contentRepStubKey(t, id)] = info
}

func (s *contentRepStub) author(t types.StakeTargetType, id uint64) (string, error) {
	info, ok := s.items[contentRepStubKey(t, id)]
	if !ok {
		return "", fmt.Errorf("no content %d", id)
	}
	return info.Author, nil
}

func (s *contentRepStub) ContentRepInfo(_ context.Context, t types.StakeTargetType, id uint64) (types.ContentRepInfo, error) {
	info, ok := s.items[contentRepStubKey(t, id)]
	if !ok {
		return types.ContentRepInfo{}, fmt.Errorf("no content %d", id)
	}
	return info, nil
}

func (s *contentRepStub) GetPostAuthor(_ context.Context, id uint64) (string, error) {
	return s.author(types.StakeTargetType_STAKE_TARGET_BLOG_CONTENT, id)
}
func (s *contentRepStub) GetReplyAuthor(_ context.Context, id uint64) (string, error) {
	return s.author(types.StakeTargetType_STAKE_TARGET_BLOG_REPLY_CONTENT, id)
}
func (s *contentRepStub) GetCollectionOwner(_ context.Context, id uint64) (string, error) {
	return s.author(types.StakeTargetType_STAKE_TARGET_COLLECTION_CONTENT, id)
}

// forumContentRepStub is the forum keeper mock with ContentRepInfo added.
type forumContentRepStub struct {
	*mockForumKeeper
	stub *contentRepStub
}

func (f forumContentRepStub) GetPostAuthor(_ context.Context, id uint64) (string, error) {
	return f.stub.author(types.StakeTargetType_STAKE_TARGET_FORUM_CONTENT, id)
}
func (f forumContentRepStub) ContentRepInfo(ctx context.Context, t types.StakeTargetType, id uint64) (types.ContentRepInfo, error) {
	return f.stub.ContentRepInfo(ctx, t, id)
}

const (
	forumContent = types.StakeTargetType_STAKE_TARGET_FORUM_CONTENT
	blogContent  = types.StakeTargetType_STAKE_TARGET_BLOG_CONTENT
)

// contentRepEnv is a fixture with content stubs wired, an active author and
// a clock the test moves one rep epoch at a time.
type contentRepEnv struct {
	t      *testing.T
	f      *fixture
	k      keeper.Keeper
	stub   *contentRepStub
	author sdk.AccAddress
	epoch  int64
	now    time.Time
}

func newContentRepEnv(t *testing.T) *contentRepEnv {
	t.Helper()
	f := initFixture(t)
	stub := &contentRepStub{}
	f.keeper.SetBlogKeeper(stub)
	f.keeper.SetCollectKeeper(stub)
	f.keeper.SetForumKeeper(forumContentRepStub{mockForumKeeper: &mockForumKeeper{}, stub: stub})

	// Staked decay off, so a stake earns the same every epoch and the
	// figures below stay round (the walk must still run with decay off).
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.StakedDecayRate = math.LegacyZeroDec()
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	e := &contentRepEnv{t: t, f: f, k: f.keeper, stub: stub, epoch: 30, now: time.Unix(1_800_000_000, 0)}
	e.author = e.member("content_rep_author__", types.TrustLevel_TRUST_LEVEL_NEW)
	return e
}

// member stores an active member with 1,000 DREAM at the given trust level.
func (e *contentRepEnv) member(seed string, level types.TrustLevel) sdk.AccAddress {
	e.t.Helper()
	addr := sdk.AccAddress([]byte(seed))
	require.NoError(e.t, e.k.Member.Set(e.f.ctx, addr.String(), types.Member{
		Address:        addr.String(),
		DreamBalance:   PtrInt(math.NewInt(1_000_000_000)),
		StakedDream:    PtrInt(math.ZeroInt()),
		LifetimeEarned: PtrInt(math.ZeroInt()),
		LifetimeBurned: PtrInt(math.ZeroInt()),
		TrustLevel:     level,
	}))
	return addr
}

// ctx is the context at the env's current epoch and time.
func (e *contentRepEnv) ctx() sdk.Context {
	params, err := e.k.Params.Get(e.f.ctx)
	require.NoError(e.t, err)
	return sdk.UnwrapSDKContext(e.f.ctx).WithBlockHeight(params.EpochBlocks * e.epoch).WithBlockTime(e.now)
}

// pass moves one epoch on and runs that epoch's stake pass to its end.
func (e *contentRepEnv) pass() {
	e.t.Helper()
	e.epoch++
	e.now = e.now.Add(24 * time.Hour)
	for i := 0; i < 5; i++ {
		require.NoError(e.t, e.k.MaybeApplyBulkDecay(e.ctx()))
	}
}

func (e *contentRepEnv) stake(staker sdk.AccAddress, t types.StakeTargetType, id uint64, dream int64) uint64 {
	e.t.Helper()
	stakeID, err := e.k.CreateStake(e.ctx(), staker, t, id, "", math.NewInt(dream*1_000_000))
	require.NoError(e.t, err)
	return stakeID
}

func (e *contentRepEnv) rep(addr sdk.AccAddress, tag string) math.LegacyDec {
	return e.k.GetForumRep(e.f.ctx, addr, tag)
}

func (e *contentRepEnv) post(t types.StakeTargetType, id uint64, tags ...string) {
	e.stub.set(t, id, types.ContentRepInfo{Author: e.author.String(), Tags: tags, Live: true})
}

func requireDec(t *testing.T, want string, got math.LegacyDec, msg string) {
	t.Helper()
	require.True(t, math.LegacyMustNewDecFromStr(want).Equal(got), "%s: want %s, got %s", msg, want, got)
}

// An ESTABLISHED member's stake earns the author reputation each epoch,
// split evenly across the content's tags and recorded per content item.
func TestContentRep_AccruesPerTagAndRecords(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 7, "golang", "testing")
	e.stake(staker, forumContent, 7, 20) // 20 DREAM * 0.05 = 1 rep per epoch

	e.pass()
	requireDec(t, "0.5", e.rep(e.author, "golang"), "first tag")
	requireDec(t, "0.5", e.rep(e.author, "testing"), "second tag")

	e.pass()
	requireDec(t, "1", e.rep(e.author, "golang"), "second epoch adds the same again")

	record, found, err := e.k.GetContentRepRecord(e.ctx(), forumContent, 7)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, e.author.String(), record.Author)
	require.Len(t, record.Amounts, 2)
	requireDec(t, "2", record.Total(), "the record holds what the content earned")

	// The query reads the same record.
	resp, err := keeper.NewQueryServerImpl(e.k).ContentRep(e.ctx(), &types.QueryContentRepRequest{
		TargetType: uint64(forumContent), TargetId: 7,
	})
	require.NoError(t, err)
	requireDec(t, "2", resp.Total, "query total")
	_, err = keeper.NewQueryServerImpl(e.k).ContentRep(e.ctx(), &types.QueryContentRepRequest{
		TargetType: uint64(types.StakeTargetType_STAKE_TARGET_INITIATIVE), TargetId: 7,
	})
	require.Error(t, err, "only content targets have a record")
}

// A stake from a member below ESTABLISHED counts as conviction but earns the
// author nothing.
func TestContentRep_NeedsEstablishedStaker(t *testing.T) {
	for _, level := range []types.TrustLevel{types.TrustLevel_TRUST_LEVEL_NEW, types.TrustLevel_TRUST_LEVEL_PROVISIONAL} {
		e := newContentRepEnv(t)
		staker := e.member("content_rep_newbie__", level)
		e.post(forumContent, 1, "golang")
		e.stake(staker, forumContent, 1, 100)
		e.pass()
		e.pass()
		require.True(t, e.rep(e.author, "golang").IsZero(), "%s staker must not earn the author reputation", level)
		conviction, err := e.k.GetContentConviction(e.ctx(), forumContent, 1)
		require.NoError(t, err)
		require.True(t, conviction.IsPositive(), "the stake still counts as conviction")
	}
}

// With staked decay on, the same pass decays the stake and credits the
// author for the amount the stake had before the decay.
func TestContentRep_RunsBesideStakeDecay(t *testing.T) {
	e := newContentRepEnv(t)
	params, err := e.k.Params.Get(e.f.ctx)
	require.NoError(t, err)
	params.StakedDecayRate = types.DefaultParams().StakedDecayRate
	require.NoError(t, e.k.Params.Set(e.f.ctx, params))

	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	stakeID := e.stake(staker, forumContent, 1, 20)
	e.pass()
	requireDec(t, "1", e.rep(e.author, "golang"), "credited on the pre-decay amount")
	require.True(t, mustStake(t, e.f, stakeID).Amount.LT(math.NewInt(20_000_000)), "and the stake decayed")
}

// Nothing is credited while a season transition runs.
func TestContentRep_PausedDuringSeasonTransition(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.stake(staker, forumContent, 1, 20)

	e.f.seasonKeeper.MaintenanceMode = true
	e.pass()
	require.True(t, e.rep(e.author, "golang").IsZero(), "no credit in maintenance mode")

	e.f.seasonKeeper.MaintenanceMode = false
	e.pass()
	requireDec(t, "1", e.rep(e.author, "golang"), "credited again once the transition is over")
}

// A per-tag split that does not divide evenly is truncated, so the tags
// never add up to more than the author's cap.
func TestContentRep_TagSplitNeverExceedsCap(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang", "rust", "testing")
	e.stake(staker, forumContent, 1, 200) // 10 rep earned, capped at 5, split in three
	e.pass()
	total := e.rep(e.author, "golang").Add(e.rep(e.author, "rust")).Add(e.rep(e.author, "testing"))
	require.True(t, total.LTE(math.LegacyNewDec(5)), "credited %s", total)
	require.True(t, total.GT(math.LegacyMustNewDecFromStr("4.999999")), "credited %s", total)
	counter, err := e.k.ContentRepAuthorCounter.Get(e.ctx(), e.author.String())
	require.NoError(t, err)
	require.True(t, counter.Credited.Equal(total), "the counter holds what was credited")
}

// Content that carries no tag is credited under the reserved bucket.
func TestContentRep_UntaggedBucket(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 3)
	e.stake(staker, forumContent, 3, 20)
	e.pass()
	requireDec(t, "1", e.rep(e.author, types.ReservedTagUntagged), "untagged content")
}

// One author is credited at most the cap per epoch across all content.
func TestContentRep_AuthorCapAcrossContent(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	other := e.member("content_rep_staker2_", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.post(forumContent, 2, "rust")
	e.post(types.StakeTargetType_STAKE_TARGET_COLLECTION_CONTENT, 1, "art")
	e.stake(staker, forumContent, 1, 80)                                          // 4 rep
	e.stake(other, forumContent, 2, 80)                                           // 4 rep, 1 left under the cap
	e.stake(other, types.StakeTargetType_STAKE_TARGET_COLLECTION_CONTENT, 1, 200) // nothing left

	e.pass()
	total := e.rep(e.author, "golang").Add(e.rep(e.author, "rust")).Add(e.rep(e.author, "art"))
	requireDec(t, "5", total, "the author's credit stops at the cap")

	e.pass()
	total = e.rep(e.author, "golang").Add(e.rep(e.author, "rust")).Add(e.rep(e.author, "art"))
	requireDec(t, "10", total, "the cap renews with the epoch")
}

// A stake earns only once it has been held for a whole epoch: staking just
// before a pass earns nothing in it.
func TestContentRep_StakeMustBeHeldAnEpoch(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.pass() // a pass has run: later stakes are measured against its start

	e.now = e.now.Add(time.Hour)
	e.stake(staker, forumContent, 1, 20)
	e.pass()
	require.True(t, e.rep(e.author, "golang").IsZero(), "the stake was not there when the previous pass started")
	e.pass()
	requireDec(t, "1", e.rep(e.author, "golang"), "held a whole epoch")
}

// Content that is hidden, or whose author is not an active member, earns
// nothing.
func TestContentRep_SkipsHiddenContentAndNonMembers(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.stub.set(forumContent, 1, types.ContentRepInfo{Author: e.author.String(), Tags: []string{"golang"}, Live: false})
	outsider := sdk.AccAddress([]byte("content_rep_shield__"))
	e.stub.set(forumContent, 2, types.ContentRepInfo{Author: outsider.String(), Tags: []string{"golang"}, Live: true})
	e.stake(staker, forumContent, 1, 20)
	e.stake(staker, forumContent, 2, 20)
	e.pass()
	require.True(t, e.rep(e.author, "golang").IsZero(), "hidden content")
	require.True(t, e.rep(outsider, "golang").IsZero(), "an author who is not a member")
	_, found, err := e.k.GetContentRepRecord(e.ctx(), forumContent, 2)
	require.NoError(t, err)
	require.False(t, found)
}

// A dream earns only while its author bond is at least the minimum, checked
// at every accrual.
func TestContentRep_DreamNeedsAuthorBond(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(blogContent, 1, "golang")
	e.post(blogContent, 2, "golang")
	e.post(blogContent, 3, "golang")
	bondType := types.StakeTargetType_STAKE_TARGET_BLOG_AUTHOR_BOND
	minBond := types.DefaultContentRepMinAuthorBond
	_, err := e.k.CreateAuthorBond(e.ctx(), e.author, bondType, 2, minBond.SubRaw(1))
	require.NoError(t, err)
	bondID, err := e.k.CreateAuthorBond(e.ctx(), e.author, bondType, 3, minBond)
	require.NoError(t, err)

	e.stake(staker, blogContent, 1, 20) // no bond
	e.stake(staker, blogContent, 2, 20) // bond below the minimum
	e.stake(staker, blogContent, 3, 20) // bonded
	e.pass()
	requireDec(t, "1", e.rep(e.author, "golang"), "only the bonded dream earns")
	_, found, err := e.k.GetContentRepRecord(e.ctx(), blogContent, 1)
	require.NoError(t, err)
	require.False(t, found, "an unbonded dream has no record")

	// The author takes the bond below the minimum: the dream forfeits what it
	// earned and earns nothing more.
	require.NoError(t, e.k.RemoveStake(e.ctx(), bondID, e.author, math.NewInt(1)))
	require.True(t, e.rep(e.author, "golang").IsZero(), "withdrawing the bond forfeits what the dream earned")
	_, found, err = e.k.GetContentRepRecord(e.ctx(), blogContent, 3)
	require.NoError(t, err)
	require.False(t, found)
	e.pass()
	require.True(t, e.rep(e.author, "golang").IsZero(), "below the minimum the dream earns nothing")
}

// A bond that stays at or above the minimum after a partial withdrawal
// forfeits nothing.
func TestContentRep_BondAboveMinimumKeepsRep(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(blogContent, 1, "golang")
	bondType := types.StakeTargetType_STAKE_TARGET_BLOG_AUTHOR_BOND
	minBond := types.DefaultContentRepMinAuthorBond
	bondID, err := e.k.CreateAuthorBond(e.ctx(), e.author, bondType, 1, minBond.AddRaw(5))
	require.NoError(t, err)
	e.stake(staker, blogContent, 1, 20)
	e.pass()
	requireDec(t, "1", e.rep(e.author, "golang"), "earned while bonded")

	require.NoError(t, e.k.RemoveStake(e.ctx(), bondID, e.author, math.NewInt(5)))
	requireDec(t, "1", e.rep(e.author, "golang"), "still at the minimum: nothing forfeited")
	e.pass()
	requireDec(t, "2", e.rep(e.author, "golang"), "and it keeps earning")
}

// A pass that catches up several epochs credits one epoch's worth: the rate
// and the per-author cap follow the same rule.
func TestContentRep_CatchUpPassCreditsOneEpoch(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.stake(staker, forumContent, 1, 20)
	e.pass()
	requireDec(t, "1", e.rep(e.author, "golang"), "one epoch")

	e.epoch += 3 // the chain was down for three epochs
	e.pass()
	requireDec(t, "2", e.rep(e.author, "golang"), "the catch-up pass credits one epoch, not four")
}

// Crediting content reputation re-evaluates the author's trust level: an
// author whose completed work already qualifies moves up as soon as content
// supplies the reputation, without waiting for another interim.
func TestContentRep_UpdatesAuthorTrustLevel(t *testing.T) {
	e := newContentRepEnv(t)
	params, err := e.k.Params.Get(e.f.ctx)
	require.NoError(t, err)
	// One credit of 1 reputation crosses the threshold.
	params.TrustLevelConfig.ProvisionalMinRep = math.LegacyNewDecWithPrec(5, 1)
	require.NoError(t, e.k.Params.Set(e.f.ctx, params))
	author, err := e.k.Member.Get(e.f.ctx, e.author.String())
	require.NoError(t, err)
	author.CompletedInterimsCount = params.TrustLevelConfig.ProvisionalMinInterims
	require.NoError(t, e.k.Member.Set(e.f.ctx, e.author.String(), author))

	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.stake(staker, forumContent, 1, 20)
	e.pass()

	author, err = e.k.Member.Get(e.f.ctx, e.author.String())
	require.NoError(t, err)
	require.Equal(t, types.TrustLevel_TRUST_LEVEL_PROVISIONAL, author.TrustLevel,
		"content reputation that crosses the threshold moves the author up")
}

// Genesis refuses a barred record that still carries amounts, and a bar
// needs an author.
func TestContentRep_BarredRecordValidation(t *testing.T) {
	e := newContentRepEnv(t)
	require.Error(t, e.k.BarContentRep(e.ctx(), forumContent, 1, ""))

	gs := types.DefaultGenesis()
	gs.ContentRepRecordList = []types.ContentRepRecord{{
		TargetType: forumContent, TargetId: 1, Author: e.author.String(), Barred: true,
		Amounts: []types.ContentRepTagAmount{{Tag: "golang", Amount: math.LegacyOneDec()}},
	}}
	require.ErrorContains(t, gs.Validate(), "barred record carries no amounts")
	gs.ContentRepRecordList[0].Amounts = nil
	require.NoError(t, gs.Validate())
}

// A standing verdict takes back exactly what the content earned, under the
// content type or its author-bond type, and only once.
func TestContentRep_ClawBack(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.post(forumContent, 2, "golang")
	e.stake(staker, forumContent, 1, 20)
	e.stake(staker, forumContent, 2, 40)
	e.pass()
	requireDec(t, "3", e.rep(e.author, "golang"), "both posts earned")

	require.NoError(t, e.k.ClawBackContentRep(e.ctx(), types.StakeTargetType_STAKE_TARGET_FORUM_AUTHOR_BOND, 2))
	requireDec(t, "1", e.rep(e.author, "golang"), "only the second post's reputation is taken back")
	_, found, err := e.k.GetContentRepRecord(e.ctx(), forumContent, 2)
	require.NoError(t, err)
	require.False(t, found)

	require.NoError(t, e.k.ClawBackContentRep(e.ctx(), forumContent, 2))
	requireDec(t, "1", e.rep(e.author, "golang"), "a second call takes nothing")
	require.ErrorIs(t, e.k.ClawBackContentRep(e.ctx(), types.StakeTargetType_STAKE_TARGET_PROJECT, 1), types.ErrNotContentTargetType)
}

// A record of an earlier season is never clawed back: the season reset
// already cleared that reputation.
func TestContentRep_ClawBackIgnoresEarlierSeason(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.stake(staker, forumContent, 1, 20)
	e.pass()

	// The season moves on; the author earns in the new season elsewhere.
	season := uint64(0)
	if s, err := e.k.GetCurrentSeason(e.ctx()); err == nil {
		season = uint64(s)
	}
	e.f.seasonKeeper.GetCurrentSeasonFn = func(context.Context) (types.SeasonState, error) {
		return types.SeasonState{Number: season + 1}, nil
	}
	_, found, err := e.k.GetContentRepRecord(e.ctx(), forumContent, 1)
	require.NoError(t, err)
	require.False(t, found, "the record belongs to the season before")

	require.NoError(t, e.k.ClawBackContentRep(e.ctx(), forumContent, 1))
	requireDec(t, "1", e.rep(e.author, "golang"), "nothing is deducted for an earlier season")
	has, err := e.k.ContentRepRecord.Has(e.ctx(), collections.Join(int32(forumContent), uint64(1)))
	require.NoError(t, err)
	require.False(t, has, "the stale record is dropped")
}

// AdoptContentRep adds already-credited reputation to a record without
// crediting it, and a later verdict takes it back.
func TestContentRep_AdoptThenClawBack(t *testing.T) {
	e := newContentRepEnv(t)
	require.NoError(t, e.k.AddForumRep(e.ctx(), e.author, "golang", math.LegacyNewDec(4)))

	require.NoError(t, e.k.AdoptContentRep(e.ctx(), forumContent, 9, e.author.String(), map[string]math.LegacyDec{
		"golang": math.LegacyNewDec(3),
	}))
	requireDec(t, "4", e.rep(e.author, "golang"), "adopting credits nothing")
	require.NoError(t, e.k.AdoptContentRep(e.ctx(), forumContent, 9, e.author.String(), map[string]math.LegacyDec{
		"golang": math.LegacyNewDec(1),
	}))
	record, found, err := e.k.GetContentRepRecord(e.ctx(), forumContent, 9)
	require.NoError(t, err)
	require.True(t, found)
	requireDec(t, "4", record.Total(), "two stakes on one post add up")

	require.NoError(t, e.k.ClawBackContentRep(e.ctx(), forumContent, 9))
	require.True(t, e.rep(e.author, "golang").IsZero())
}

// A content item barred by an upheld challenge earns nothing more, in this
// season or the next, though it stays live and backed; a later clawback or
// adoption leaves the bar in place.
func TestContentRep_BarredContentStopsEarning(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.post(forumContent, 2, "rust")
	e.stake(staker, forumContent, 1, 20)
	e.stake(staker, forumContent, 2, 20)
	e.pass()
	requireDec(t, "1", e.rep(e.author, "golang"), "earning before the verdict")

	// The verdict: what the post earned is taken back and the post barred.
	require.NoError(t, e.k.ClawBackContentRep(e.ctx(), forumContent, 1))
	require.NoError(t, e.k.BarContentRep(e.ctx(), types.StakeTargetType_STAKE_TARGET_FORUM_AUTHOR_BOND, 1, e.author.String()))
	require.True(t, e.rep(e.author, "golang").IsZero())

	e.pass()
	require.True(t, e.rep(e.author, "golang").IsZero(), "a barred post earns nothing")
	requireDec(t, "2", e.rep(e.author, "rust"), "other content of the author keeps earning")

	// Still barred in the next season.
	e.f.seasonKeeper.GetCurrentSeasonFn = func(context.Context) (types.SeasonState, error) {
		return types.SeasonState{Number: 9}, nil
	}
	e.pass()
	require.True(t, e.rep(e.author, "golang").IsZero(), "the bar outlives the season")

	// Neither a second verdict nor an adoption lifts it.
	require.NoError(t, e.k.ClawBackContentRep(e.ctx(), forumContent, 1))
	require.NoError(t, e.k.AdoptContentRep(e.ctx(), forumContent, 1, e.author.String(), map[string]math.LegacyDec{"rust": math.LegacyOneDec()}))
	record, found, err := e.k.GetContentRepRecord(e.ctx(), forumContent, 1)
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, record.Barred)
	require.Empty(t, record.Amounts)
}

// Adoption never records more than the author holds in the tag: reputation
// credited before a season reset is gone, and a record claiming it would
// make a later verdict deduct what other content earned since.
func TestContentRep_AdoptBoundedByAuthorRep(t *testing.T) {
	e := newContentRepEnv(t)
	require.NoError(t, e.k.AddForumRep(e.ctx(), e.author, "golang", math.LegacyNewDec(2)))

	// A stake that credited 5 over its life, 3 of it before the reset.
	require.NoError(t, e.k.AdoptContentRep(e.ctx(), forumContent, 1, e.author.String(), map[string]math.LegacyDec{
		"golang": math.LegacyNewDec(5),
		"rust":   math.LegacyNewDec(1), // nothing held in this tag at all
	}))
	record, found, err := e.k.GetContentRepRecord(e.ctx(), forumContent, 1)
	require.NoError(t, err)
	require.True(t, found)
	require.Len(t, record.Amounts, 1)
	requireDec(t, "2", record.Total(), "bounded by what the author holds")

	// A second stake on the same post cannot push the record past it either.
	require.NoError(t, e.k.AdoptContentRep(e.ctx(), forumContent, 1, e.author.String(), map[string]math.LegacyDec{
		"golang": math.LegacyNewDec(4),
	}))
	record, _, err = e.k.GetContentRepRecord(e.ctx(), forumContent, 1)
	require.NoError(t, err)
	requireDec(t, "2", record.Total(), "still bounded")
}

// Content reputation is off when either param is unset, as on a network
// between the binary swap and the migration; the migration turns it on and
// reserves the bucket tag.
func TestContentRep_MigrationSetsParamsAndReservedTag(t *testing.T) {
	e := newContentRepEnv(t)
	params, err := e.k.Params.Get(e.f.ctx)
	require.NoError(t, err)
	params.ContentRepPerDreamPerEpoch = math.LegacyDec{}
	params.MaxContentRepPerAuthorPerEpoch = math.LegacyDec{}
	params.ContentRepMinAuthorBond = math.Int{}
	require.NoError(t, params.Validate(), "unset values must keep validating")
	require.NoError(t, e.k.Params.Set(e.f.ctx, params))
	require.NoError(t, e.k.RemoveReservedTag(e.f.ctx, types.ReservedTagUntagged))

	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.stake(staker, forumContent, 1, 20)
	e.pass()
	require.True(t, e.rep(e.author, "golang").IsZero(), "off until migrated")

	require.NoError(t, e.k.MigrateContentRep(e.f.ctx))
	params, err = e.k.Params.Get(e.f.ctx)
	require.NoError(t, err)
	require.True(t, params.ContentRepEnabled())
	require.True(t, params.ContentRepMinAuthorBond.Equal(types.DefaultContentRepMinAuthorBond))
	reserved, err := e.k.IsReservedTag(e.f.ctx, types.ReservedTagUntagged)
	require.NoError(t, err)
	require.True(t, reserved)

	e.pass()
	requireDec(t, "1", e.rep(e.author, "golang"), "on after the migration")
}

// The records, the author counters and the pass times survive a genesis
// round trip.
func TestContentRep_GenesisRoundTrip(t *testing.T) {
	e := newContentRepEnv(t)
	staker := e.member("content_rep_staker__", types.TrustLevel_TRUST_LEVEL_ESTABLISHED)
	e.post(forumContent, 1, "golang")
	e.stake(staker, forumContent, 1, 20)
	e.pass()

	exported, err := e.k.ExportGenesis(e.ctx())
	require.NoError(t, err)
	require.Len(t, exported.ContentRepRecordList, 1)
	require.Len(t, exported.ContentRepAuthorCounterList, 1)
	require.NotZero(t, exported.EconomicState.ContentRepPassStart)

	g := initFixture(t)
	require.NoError(t, g.keeper.InitGenesis(g.ctx, *exported))
	record, err := g.keeper.ContentRepRecord.Get(g.ctx, collections.Join(int32(forumContent), uint64(1)))
	require.NoError(t, err)
	requireDec(t, "1", record.Total(), "record imported")
	counter, err := g.keeper.ContentRepAuthorCounter.Get(g.ctx, e.author.String())
	require.NoError(t, err)
	requireDec(t, "1", counter.Credited, "counter imported")
	start, err := g.keeper.ContentRepPassStart.Get(g.ctx)
	require.NoError(t, err)
	require.Equal(t, exported.EconomicState.ContentRepPassStart, start)
}

// A key migration moves the author's cap counter with the member, so the new
// address does not start the same epoch with a fresh cap.
func TestContentRep_CapCounterFollowsKeyMigration(t *testing.T) {
	f := migrationFixture(t)
	from := sdk.AccAddress([]byte("content_rep_migr_a__"))
	to := sdk.AccAddress([]byte("content_rep_migr_b__"))
	seedMigrant(t, f, from, 1_000_000_000)
	require.NoError(t, f.keeper.ContentRepAuthorCounter.Set(f.ctx, from.String(), types.ContentRepAuthorCounter{
		Author: from.String(), Epoch: 7, Credited: math.LegacyNewDec(4),
	}))

	finalizeKeyMigration(t, f, from, to)

	has, err := f.keeper.ContentRepAuthorCounter.Has(f.ctx, from.String())
	require.NoError(t, err)
	require.False(t, has)
	counter, err := f.keeper.ContentRepAuthorCounter.Get(f.ctx, to.String())
	require.NoError(t, err)
	require.Equal(t, to.String(), counter.Author)
	require.Equal(t, uint64(7), counter.Epoch)
	requireDec(t, "4", counter.Credited, "what was credited this epoch still counts")
}
