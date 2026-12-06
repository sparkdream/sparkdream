package keeper_test

import (
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"sparkdream/x/collect/types"
)

// TestProfileLinksCollection: a member's profile may show a collection as
// their links only while it is ACTIVE, public, not encrypted and has no
// collaborators.
func TestProfileLinksCollection(t *testing.T) {
	f := initFixture(t)
	owner := "sprkdrm1afyuna8gqe55t7jztxcg0aleg0k5txep72pfan"
	base := types.Collection{
		Owner:            owner,
		Name:             "links",
		Status:           types.CollectionStatus_COLLECTION_STATUS_ACTIVE,
		Visibility:       types.Visibility_VISIBILITY_PUBLIC,
		DepositAmount:    math.ZeroInt(),
		ItemDepositTotal: math.ZeroInt(),
	}
	cases := []struct {
		name   string
		change func(c *types.Collection)
		ok     bool
	}{
		{name: "public, active, no collaborators", change: func(*types.Collection) {}, ok: true},
		{name: "has a collaborator", change: func(c *types.Collection) { c.CollaboratorCount = 1 }},
		{name: "private", change: func(c *types.Collection) { c.Visibility = types.Visibility_VISIBILITY_PRIVATE }},
		{name: "encrypted", change: func(c *types.Collection) { c.Encrypted = true }},
		{name: "hidden", change: func(c *types.Collection) { c.Status = types.CollectionStatus_COLLECTION_STATUS_HIDDEN }},
		{name: "pending", change: func(c *types.Collection) { c.Status = types.CollectionStatus_COLLECTION_STATUS_PENDING }},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Id 0 is a real collection id, so the first case uses it.
			id := uint64(i)
			c := base
			c.Id = id
			tc.change(&c)
			require.NoError(t, f.keeper.Collection.Set(f.ctx, id, c))
			got, ok := f.keeper.ProfileLinksCollection(f.ctx, id)
			require.Equal(t, tc.ok, ok)
			if tc.ok {
				require.Equal(t, owner, got)
			} else {
				require.Empty(t, got)
			}
		})
	}
	t.Run("no such collection", func(t *testing.T) {
		_, ok := f.keeper.ProfileLinksCollection(f.ctx, 9999)
		require.False(t, ok)
	})
}
