package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/name/types"
)

// The v1 -> v2 migration deletes an owner record that is left saying nothing
// once the retired display name is gone, and keeps every record that says
// something else.
func TestMigrateV1ToV2DropsDisplayNameOnlyRecords(t *testing.T) {
	f := initFixture(t)
	named := sdk.AccAddress([]byte("named_owner_________"))
	holder := sdk.AccAddress([]byte("holder_no_primary___"))
	released := sdk.AccAddress([]byte("released_owner______"))
	seeded := sdk.AccAddress([]byte("display_name_seeded_"))
	viaMsg := sdk.AccAddress([]byte("display_name_by_msg_"))

	// holder owns a name without having made it their primary one: its
	// last_active_time is what scavenging reads, so the record stays.
	require.NoError(t, f.keeper.OwnerNames.Set(f.ctx, collections.Join(holder.String(), "aurora")))
	want := map[string]types.OwnerInfo{
		named.String():    {Address: named.String(), PrimaryName: "phoenix", LastActiveTime: 40},
		holder.String():   {Address: holder.String(), LastActiveTime: 12},
		released.String(): {Address: released.String(), Scavengeable: true},
	}
	for addr, info := range want {
		require.NoError(t, f.keeper.Owners.Set(f.ctx, addr, info))
	}
	// What display-name-only records decode to on this binary: one seeded at
	// genesis, and one written by the removed message, which also stamped
	// last_active_time.
	require.NoError(t, f.keeper.Owners.Set(f.ctx, seeded.String(), types.OwnerInfo{Address: seeded.String()}))
	require.NoError(t, f.keeper.Owners.Set(f.ctx, viaMsg.String(), types.OwnerInfo{Address: viaMsg.String(), LastActiveTime: 77}))

	require.NoError(t, f.keeper.MigrateV1ToV2(f.ctx))

	got := map[string]types.OwnerInfo{}
	require.NoError(t, f.keeper.Owners.Walk(f.ctx, nil, func(addr string, info types.OwnerInfo) (bool, error) {
		got[addr] = info
		return false, nil
	}))
	require.Equal(t, want, got)

	require.NoError(t, f.keeper.MigrateV1ToV2(f.ctx), "running it again changes nothing")
}

// A record written before the upgrade still carries field 4. Decoding it
// keeps no unknown fields, so the migration's write-back drops the value.
func TestOwnerInfoRewriteDropsLegacyDisplayName(t *testing.T) {
	addr := sdk.AccAddress([]byte("named_owner_________")).String()
	clean, err := (&types.OwnerInfo{Address: addr, PrimaryName: "phoenix"}).Marshal()
	require.NoError(t, err)
	legacy := append(append([]byte(nil), clean...), 0x22, 0x04, 'N', 'o', 'v', 'a') // field 4, "Nova"

	var info types.OwnerInfo
	require.NoError(t, info.Unmarshal(legacy))
	rewritten, err := info.Marshal()
	require.NoError(t, err)
	require.Equal(t, clean, rewritten)
}
