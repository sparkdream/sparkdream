package keeper_test

import (
	"errors"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"sparkdream/x/artifact/keeper"
	reptypes "sparkdream/x/rep/types"

	"sparkdream/x/artifact/types"
)

// The v2 migration removes moderation: an open sentinel hide gives its
// reserved DREAM back, every hide record, index and queue is deleted, and a
// record stored with the old status field reads as any other.
func TestMigrateRemoveModeration(t *testing.T) {
	f := initFixture(t)
	classID := f.createClass(f.alice)
	f.mint(f.alice, classID, f.bob, 2)
	sentinel := f.sentinel.String()
	commit := math.NewInt(100_000_000)

	legacy, err := keeper.NewLegacyModeration(f.keeper)
	require.NoError(t, err)
	// An open sentinel hide, a closed one and an open council hide.
	f.rep.reserved[sentinel] = commit
	f.rep.sentinels[sentinel] = f.rep.sentinels[sentinel].Sub(commit)
	bondBefore := f.rep.sentinels[sentinel]
	for _, hr := range []types.HideRecord{
		{Id: 1, TargetKind: types.HideTargetKind_HIDE_TARGET_KIND_TOKEN, ClassId: classID, TokenId: 1, Sentinel: sentinel,
			CommittedAmount: commit, AppealDeadline: 50, Outcome: types.HideOutcome_HIDE_OUTCOME_PENDING},
		{Id: 2, TargetKind: types.HideTargetKind_HIDE_TARGET_KIND_TOKEN, ClassId: classID, TokenId: 2, Sentinel: sentinel,
			CommittedAmount: commit, Outcome: types.HideOutcome_HIDE_OUTCOME_EXPIRED},
		{Id: 3, TargetKind: types.HideTargetKind_HIDE_TARGET_KIND_CLASS, ClassId: classID,
			CommittedAmount: math.ZeroInt(), AppealDeadline: 60, Outcome: types.HideOutcome_HIDE_OUTCOME_PENDING},
	} {
		require.NoError(t, legacy.Records.Set(f.ctx, hr.Id, hr))
		require.NoError(t, legacy.ByTargetAll.Set(f.ctx, collections.Join3(hr.ClassId, hr.TokenId, hr.Id)))
		if hr.Outcome == types.HideOutcome_HIDE_OUTCOME_PENDING {
			require.NoError(t, legacy.ByTarget.Set(f.ctx, collections.Join(hr.ClassId, hr.TokenId), hr.Id))
			require.NoError(t, legacy.Expiry.Set(f.ctx, collections.Join(hr.AppealDeadline, hr.Id)))
		}
	}
	require.NoError(t, legacy.Seq.Set(f.ctx, 3))
	require.NoError(t, legacy.Daily.Set(f.ctx, collections.Join(sentinel, int64(7)), 2))
	require.NoError(t, legacy.CancelQueue.Set(f.ctx, classID, 0))
	require.NoError(t, legacy.ScrubQueue.Set(f.ctx, classID, 1))

	// The class as the old release stored it while hidden: field 23
	// (status) = 2 (HIDDEN) after the fields this release still has.
	class := f.class(classID)
	bz, err := class.Marshal()
	require.NoError(t, err)
	key, err := collections.EncodeKeyWithPrefix(types.ClassesKey, collections.Uint64Key, classID)
	require.NoError(t, err)
	require.NoError(t, f.keeper.RawSet(f.ctx, key, append(bz, 0xb8, 0x01, 0x02)))

	require.NoError(t, f.keeper.MigrateV1ToV2(f.ctx))

	require.Equal(t, []reptypes.GovActionType{reptypes.GovActionType_GOV_ACTION_TYPE_ARTIFACT_HIDE}, f.rep.overturned,
		"open hide appeals are closed in x/rep")
	require.True(t, f.rep.reserved[sentinel].IsZero(), "only the open sentinel hide had DREAM reserved")
	require.Equal(t, bondBefore.Add(commit), f.rep.sentinels[sentinel])
	empty := func(name string, walk func(func()) error) {
		n := 0
		require.NoError(t, walk(func() { n++ }), name)
		require.Zero(t, n, name)
	}
	empty("records", func(c func()) error {
		return legacy.Records.Walk(f.ctx, nil, func(uint64, types.HideRecord) (bool, error) { c(); return false, nil })
	})
	empty("by target", func(c func()) error {
		return legacy.ByTarget.Walk(f.ctx, nil, func(keeper.U64Pair, uint64) (bool, error) { c(); return false, nil })
	})
	empty("by target, all", func(c func()) error {
		return legacy.ByTargetAll.Walk(f.ctx, nil, func(collections.Triple[uint64, uint64, uint64]) (bool, error) { c(); return false, nil })
	})
	empty("expiry", func(c func()) error {
		return legacy.Expiry.Walk(f.ctx, nil, func(collections.Pair[int64, uint64]) (bool, error) { c(); return false, nil })
	})
	empty("daily", func(c func()) error {
		return legacy.Daily.Walk(f.ctx, nil, func(collections.Pair[string, int64], uint64) (bool, error) { c(); return false, nil })
	})
	empty("cancel queue", func(c func()) error {
		return legacy.CancelQueue.Walk(f.ctx, nil, func(uint64, uint64) (bool, error) { c(); return false, nil })
	})
	empty("scrub queue", func(c func()) error {
		return legacy.ScrubQueue.Walk(f.ctx, nil, func(uint64, uint64) (bool, error) { c(); return false, nil })
	})
	has, err := legacy.Seq.Has(f.ctx)
	require.NoError(t, err)
	require.False(t, has)

	// The class that was hidden is an ordinary class again: it reads, it
	// can be edited, and the write drops the old field.
	require.Equal(t, class, f.class(classID))
	_, err = f.msg.UpdateClass(f.ctx, &types.MsgUpdateClass{Owner: f.alice.String(), ClassId: classID,
		Description: "shown again", UpdateMask: []string{"description"}})
	require.NoError(t, err)
	_, err = f.msg.Mint(f.ctx, &types.MsgMint{Minter: f.alice.String(), ClassId: classID, AcceptedContentLicense: types.ContentLicense,
		Entries: []types.MintEntry{{Recipient: f.bob.String(), Metadata: types.TokenMetadata{Name: "zenith"}}}})
	require.NoError(t, err)
	f.checkInvariants()

	// A bond that cannot be released, or appeals that cannot be closed, do
	// not stop the upgrade.
	require.NoError(t, legacy.Records.Set(f.ctx, 4, types.HideRecord{Id: 4, Sentinel: sentinel, CommittedAmount: commit,
		Outcome: types.HideOutcome_HIDE_OUTCOME_PENDING}))
	f.rep.releaseErr = errors.New("the sentinel left the role")
	f.rep.overturnErr = errors.New("the appeal queue cannot be read")
	require.NoError(t, f.keeper.MigrateRemoveModeration(f.ctx))
	_, err = legacy.Records.Get(f.ctx, 4)
	require.ErrorIs(t, err, collections.ErrNotFound)
}
