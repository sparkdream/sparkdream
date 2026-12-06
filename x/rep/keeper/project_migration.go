package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	"google.golang.org/protobuf/encoding/protowire"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"
)

// legacyProjectCategoryField is the tag of the retired Project.category enum.
const legacyProjectCategoryField = 6

// MigrateProjectCategories moves projects from the compiled ProjectCategory
// enum to category names governance controls (x/rep v2 -> v3):
//
//   - params.project_categories, which decodes as empty, gets its default;
//   - every stored project gets category_name from the enum value it was
//     written with. The generated type no longer has that field, so the
//     value is read from the stored bytes;
//   - a stored council name that names a council is rewritten to its short
//     form ("Technical Council" -> "technical"). A name that is no council
//     is left as it is: the creator of a PROPOSED project can re-point it
//     with MsgAmendProject.
func (k Keeper) MigrateProjectCategories(ctx context.Context) error {
	params, err := k.Params.Get(ctx)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	if err == nil && len(params.ProjectCategories) == 0 {
		params.ProjectCategories = types.DefaultProjectCategories()
		if err := k.Params.Set(ctx, params); err != nil {
			return err
		}
	}

	store := k.storeService.OpenKVStore(ctx)
	var changed []types.Project
	err = k.Project.Walk(ctx, nil, func(id uint64, project types.Project) (bool, error) {
		dirty := false
		if project.CategoryName == "" {
			key, err := collections.EncodeKeyWithPrefix(types.ProjectKey, collections.Uint64Key, id)
			if err != nil {
				return true, err
			}
			raw, err := store.Get(key)
			if err != nil {
				return true, err
			}
			legacy, err := legacyProjectCategory(raw)
			if err != nil {
				return true, fmt.Errorf("project %d: %w", id, err)
			}
			name := types.LegacyProjectCategoryName(legacy)
			if name == "" {
				// A value the enum never had: file it under the enum's zero.
				name = types.ProjectCategoryInfrastructure
			}
			project.CategoryName = name
			dirty = true
		}
		if canonical, ok := commontypes.CanonicalCouncil(project.Council); ok && canonical != project.Council {
			project.Council = canonical
			dirty = true
		}
		if dirty {
			changed = append(changed, project)
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	for _, project := range changed {
		if err := k.Project.Set(ctx, project.Id, project); err != nil {
			return err
		}
	}
	return nil
}

// legacyProjectCategory reads the retired category enum (field 6, varint)
// from a stored Project. Proto3 leaves a zero value out, so a record without
// the field carried value 0.
func legacyProjectCategory(raw []byte) (uint64, error) {
	var value uint64
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return 0, protowire.ParseError(n)
		}
		raw = raw[n:]
		if num == legacyProjectCategoryField && typ == protowire.VarintType {
			v, n := protowire.ConsumeVarint(raw)
			if n < 0 {
				return 0, protowire.ParseError(n)
			}
			value = v
			raw = raw[n:]
			continue
		}
		n = protowire.ConsumeFieldValue(num, typ, raw)
		if n < 0 {
			return 0, protowire.ParseError(n)
		}
		raw = raw[n:]
	}
	return value, nil
}
