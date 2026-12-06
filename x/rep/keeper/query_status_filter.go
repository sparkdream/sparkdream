package keeper

import (
	"sparkdream/x/rep/types"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The list queries take optional filters. The enum filters (statuses,
// categories, tiers) are lists because each of those enums uses its zero
// value for a real member (PROPOSED, OPEN, APPRENTICE, FEATURE), so a single field could not tell "unset" from that member. An
// empty list keeps everything.

// enumFilter returns a matcher for the listed values. An empty list matches
// everything; a value outside names is rejected.
func enumFilter[T ~int32](values []T, names map[int32]string, what string) (func(T) bool, error) {
	if len(values) == 0 {
		return func(T) bool { return true }, nil
	}
	want := make(map[T]struct{}, len(values))
	for _, v := range values {
		if _, ok := names[int32(v)]; !ok {
			return nil, status.Errorf(codes.InvalidArgument, "unknown %s %d", what, int32(v))
		}
		want[v] = struct{}{}
	}
	return func(v T) bool {
		_, ok := want[v]
		return ok
	}, nil
}

// projectFilter combines the project list filters into one matcher.
// Categories are names from params.project_categories; a name the list no
// longer holds is still a valid filter, since retired categories stay on the
// projects that carry them.
func projectFilter(statuses []types.ProjectStatus, categories []string, origin types.ProjectOriginFilter) (func(types.Project) bool, error) {
	inStatus, err := enumFilter(statuses, types.ProjectStatus_name, "project status")
	if err != nil {
		return nil, err
	}
	wantCategory := make(map[string]struct{}, len(categories))
	for _, c := range categories {
		wantCategory[types.NormalizeProjectCategory(c)] = struct{}{}
	}
	inCategory := func(name string) bool {
		if len(wantCategory) == 0 {
			return true
		}
		_, ok := wantCategory[name]
		return ok
	}
	if _, ok := types.ProjectOriginFilter_name[int32(origin)]; !ok {
		return nil, status.Errorf(codes.InvalidArgument, "unknown project origin filter %d", int32(origin))
	}
	return func(p types.Project) bool {
		switch origin {
		case types.ProjectOriginFilter_PROJECT_ORIGIN_FILTER_PERMISSIONLESS:
			if !p.Permissionless {
				return false
			}
		case types.ProjectOriginFilter_PROJECT_ORIGIN_FILTER_BUDGETED:
			if p.Permissionless {
				return false
			}
		}
		return inStatus(p.Status) && inCategory(p.CategoryName)
	}, nil
}

// initiativeFilter combines the initiative list filters into one matcher.
func initiativeFilter(statuses []types.InitiativeStatus, tiers []types.InitiativeTier, categories []types.InitiativeCategory) (func(types.Initiative) bool, error) {
	inStatus, err := enumFilter(statuses, types.InitiativeStatus_name, "initiative status")
	if err != nil {
		return nil, err
	}
	inTier, err := enumFilter(tiers, types.InitiativeTier_name, "initiative tier")
	if err != nil {
		return nil, err
	}
	inCategory, err := enumFilter(categories, types.InitiativeCategory_name, "initiative category")
	if err != nil {
		return nil, err
	}
	return func(ini types.Initiative) bool {
		return inStatus(ini.Status) && inTier(ini.Tier) && inCategory(ini.Category)
	}, nil
}

// hasTag reports whether tags holds tag exactly.
func hasTag(tags []string, tag string) bool {
	for _, t := range tags {
		if t == tag {
			return true
		}
	}
	return false
}
