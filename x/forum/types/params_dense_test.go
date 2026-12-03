package types_test

import (
	"testing"

	gogoproto "github.com/cosmos/gogoproto/proto"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"

	_ "sparkdream/x/forum/types"
)

// TestForumParamsRemovedFieldsReserved pins what the forum params messages
// no longer carry. Proto messages are append-only: a removed field leaves
// its tag and its name reserved, so neither is ever reused.
//
//   - The appeal-fee params were dropped while tags were still renumbered
//     (appeals are bonded through x/rep, never charged a forum fee): the
//     names must stay gone.
//   - The post conviction-stake params were removed with forum's own stake
//     (backing a post is the x/rep content conviction stake): their tags and
//     names must be reserved.
func TestForumParamsRemovedFieldsReserved(t *testing.T) {
	stakeParams := []string{
		"min_post_conviction_stake", "post_conviction_lock_seconds", "post_conviction_stream_rate_per_block",
		"max_forum_rep_per_tag_per_epoch", "post_conviction_staker_slash_bps",
	}
	reservedTags := map[string][]protoreflect.FieldNumber{
		"sparkdream.forum.v1.Params":                 {49, 50, 51, 52, 53},
		"sparkdream.forum.v1.ForumOperationalParams": {43, 44, 45, 46, 47},
	}
	for name, tags := range reservedTags {
		d, err := gogoproto.HybridResolver.FindDescriptorByName(protoreflect.FullName(name))
		require.NoError(t, err, name)
		md := d.(protoreflect.MessageDescriptor)
		fields := md.Fields()
		seen := map[protoreflect.FieldNumber]bool{}
		for i := 0; i < fields.Len(); i++ {
			f := fields.Get(i)
			require.False(t, seen[f.Number()], "%s: duplicate tag %d", name, f.Number())
			seen[f.Number()] = true
			for _, dead := range []string{"appeal_fee_amount", "lock_appeal_fee_amount", "move_appeal_fee_amount"} {
				require.NotEqual(t, dead, string(f.Name()), "%s still has %s", name, dead)
			}
		}
		for _, tag := range tags {
			require.False(t, seen[tag], "%s: tag %d is in use again", name, tag)
			require.True(t, md.ReservedRanges().Has(tag), "%s: tag %d must be reserved", name, tag)
		}
		for _, removed := range stakeParams {
			require.Nil(t, fields.ByName(protoreflect.Name(removed)), "%s still has %s", name, removed)
			require.True(t, md.ReservedNames().Has(protoreflect.Name(removed)), "%s: name %s must be reserved", name, removed)
		}
	}

	// The genesis fields of the same mechanism.
	d, err := gogoproto.HybridResolver.FindDescriptorByName("sparkdream.forum.v1.GenesisState")
	require.NoError(t, err)
	md := d.(protoreflect.MessageDescriptor)
	for _, tag := range []protoreflect.FieldNumber{18, 19, 21, 22} {
		require.Nil(t, md.Fields().ByNumber(tag), "GenesisState: tag %d is in use again", tag)
		require.True(t, md.ReservedRanges().Has(tag), "GenesisState: tag %d must be reserved", tag)
	}
}
