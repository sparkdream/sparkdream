package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	"sparkdream/x/rep/types"
)

// The v2 -> v3 migration reads the retired category enum from the stored
// bytes, since the generated Project type no longer decodes it.
func TestMigrateProjectCategories(t *testing.T) {
	f := initFixture(t)
	store := f.ctx.KVStore(f.storeKey)

	// As stored before the migration: no category_name, the enum in field 6
	// (left out when it was 0), councils in whatever form was sent.
	put := func(id uint64, council string, legacy *uint64) {
		raw, err := (&types.Project{Id: id, Name: "p", Council: council}).Marshal()
		require.NoError(t, err)
		if legacy != nil {
			raw = protowire.AppendTag(raw, 6, protowire.VarintType)
			raw = protowire.AppendVarint(raw, *legacy)
		}
		key, err := collections.EncodeKeyWithPrefix(types.ProjectKey, collections.Uint64Key, id)
		require.NoError(t, err)
		store.Set(key, raw)
	}
	v := func(n uint64) *uint64 { return &n }
	put(1, "Technical Council", nil)
	put(2, "ecosystem", v(1))
	put(3, "COMMONS", v(2))
	put(4, "zenith", v(3))
	put(5, "technical", v(4))
	put(6, "technical", v(77))

	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.ProjectCategories = nil
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	require.NoError(t, f.keeper.MigrateProjectCategories(f.ctx))

	params, err = f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, types.DefaultProjectCategories(), params.ProjectCategories)
	require.NoError(t, params.Validate())

	for id, want := range map[uint64][2]string{
		1: {"technical", types.ProjectCategoryInfrastructure},
		2: {"ecosystem", types.ProjectCategoryEcosystem},
		3: {"commons", types.ProjectCategoryCreative},
		4: {"zenith", types.ProjectCategoryResearch}, // no council: left for the creator to amend
		5: {"technical", types.ProjectCategoryOperations},
		6: {"technical", types.ProjectCategoryInfrastructure},
	} {
		p, err := f.keeper.GetProject(f.ctx, id)
		require.NoError(t, err)
		require.Equal(t, want[0], p.Council, "project %d council", id)
		require.Equal(t, want[1], p.CategoryName, "project %d category", id)
	}

	// A governance-edited list and migrated projects are left alone on a rerun.
	params.ProjectCategories = []string{"education"}
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	require.NoError(t, f.keeper.MigrateProjectCategories(f.ctx))
	params, err = f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"education"}, params.ProjectCategories)
}
