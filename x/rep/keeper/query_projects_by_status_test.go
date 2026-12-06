package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	"github.com/cosmos/cosmos-sdk/types/query"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"sparkdream/x/rep/keeper"
	"sparkdream/x/rep/types"
)

// createIndexedProject stores a project and its status index entry, as
// project creation does.
func createIndexedProject(t *testing.T, f *fixture, id uint64, st types.ProjectStatus) {
	t.Helper()
	project := createProjectForCouncil(f.keeper, f.ctx, id, "commons", st)
	require.NoError(t, f.keeper.AddProjectToStatusIndex(f.ctx, project))
}

func TestProjectsByStatus(t *testing.T) {
	const (
		proposed  = types.ProjectStatus_PROJECT_STATUS_PROPOSED
		active    = types.ProjectStatus_PROJECT_STATUS_ACTIVE
		completed = types.ProjectStatus_PROJECT_STATUS_COMPLETED
	)

	tests := []struct {
		name    string
		setup   func(*testing.T, *fixture)
		request *types.QueryProjectsByStatusRequest
		wantIDs []uint64
		wantErr error
	}{
		{
			name: "ReturnsOnlyTheStatusAsked",
			setup: func(t *testing.T, f *fixture) {
				createIndexedProject(t, f, 1, proposed)
				createIndexedProject(t, f, 2, active)
				createIndexedProject(t, f, 3, proposed)
				createIndexedProject(t, f, 4, active)
			},
			request: &types.QueryProjectsByStatusRequest{Status: active},
			wantIDs: []uint64{2, 4},
		},
		{
			// PROPOSED is the enum's zero value: an unset status lists it.
			name: "ZeroValueIsProposed",
			setup: func(t *testing.T, f *fixture) {
				createIndexedProject(t, f, 1, proposed)
				createIndexedProject(t, f, 2, active)
			},
			request: &types.QueryProjectsByStatusRequest{},
			wantIDs: []uint64{1},
		},
		{
			name: "EmptyWhenNoProjectInStatus",
			setup: func(t *testing.T, f *fixture) {
				createIndexedProject(t, f, 1, proposed)
			},
			request: &types.QueryProjectsByStatusRequest{Status: completed},
		},
		{
			name:    "EmptyWhenNoProjectsExist",
			request: &types.QueryProjectsByStatusRequest{Status: active},
		},
		{
			name: "FollowsStatusChange",
			setup: func(t *testing.T, f *fixture) {
				createIndexedProject(t, f, 1, proposed)
				createIndexedProject(t, f, 2, active)
				project, err := f.keeper.Project.Get(f.ctx, 1)
				require.NoError(t, err)
				project.Status = active
				require.NoError(t, f.keeper.Project.Set(f.ctx, 1, project))
				require.NoError(t, f.keeper.UpdateProjectStatusIndex(f.ctx, proposed, active, 1))
			},
			request: &types.QueryProjectsByStatusRequest{Status: active},
			wantIDs: []uint64{1, 2},
		},
		{
			name: "ReverseOrder",
			setup: func(t *testing.T, f *fixture) {
				createIndexedProject(t, f, 1, active)
				createIndexedProject(t, f, 2, active)
				createIndexedProject(t, f, 3, active)
			},
			request: &types.QueryProjectsByStatusRequest{Status: active, Pagination: &query.PageRequest{Reverse: true}},
			wantIDs: []uint64{3, 2, 1},
		},
		{
			name: "SkipsStaleIndexEntry",
			setup: func(t *testing.T, f *fixture) {
				createIndexedProject(t, f, 1, active)
				require.NoError(t, f.keeper.ProjectsByStatus.Set(f.ctx, collections.Join(int32(active), uint64(99))))
			},
			request: &types.QueryProjectsByStatusRequest{Status: active},
			wantIDs: []uint64{1},
		},
		{
			name:    "UnknownStatusRejected",
			request: &types.QueryProjectsByStatusRequest{Status: types.ProjectStatus(99)},
			wantErr: status.Error(codes.InvalidArgument, "unknown project status 99"),
		},
		{
			name:    "InvalidRequestNil",
			wantErr: status.Error(codes.InvalidArgument, "invalid request"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			qs := keeper.NewQueryServerImpl(f.keeper)
			if tc.setup != nil {
				tc.setup(t, f)
			}

			response, err := qs.ProjectsByStatus(f.ctx, tc.request)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, response.Pagination)
			if len(tc.wantIDs) == 0 {
				require.Empty(t, response.Projects)
				return
			}
			require.Equal(t, tc.wantIDs, projectIDs(response.Projects))
		})
	}
}

// Pages are cut by store key over the index and never leak into the next
// status's entries.
func TestProjectsByStatusPagination(t *testing.T) {
	f := initFixture(t)
	qs := keeper.NewQueryServerImpl(f.keeper)
	active := types.ProjectStatus_PROJECT_STATUS_ACTIVE
	for id := uint64(1); id <= 5; id++ {
		createIndexedProject(t, f, id, active)
	}
	createIndexedProject(t, f, 6, types.ProjectStatus_PROJECT_STATUS_COMPLETED)

	var got []uint64
	var key []byte
	for range 3 {
		res, err := qs.ProjectsByStatus(f.ctx, &types.QueryProjectsByStatusRequest{
			Status:     active,
			Pagination: &query.PageRequest{Key: key, Limit: 2},
		})
		require.NoError(t, err)
		got = append(got, projectIDs(res.Projects)...)
		key = res.Pagination.NextKey
		if len(key) == 0 {
			break
		}
	}
	require.Equal(t, []uint64{1, 2, 3, 4, 5}, got)
	require.Empty(t, key)

	res, err := qs.ProjectsByStatus(f.ctx, &types.QueryProjectsByStatusRequest{
		Status:     active,
		Pagination: &query.PageRequest{Limit: 2, CountTotal: true},
	})
	require.NoError(t, err)
	require.Equal(t, uint64(5), res.Pagination.Total)
}
