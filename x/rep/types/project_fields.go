package types

import (
	"fmt"
	"strings"
)

// Limits on what a project proposal carries. Compiled: they bound the size
// of a stored record, not a policy.
const (
	MaxProjectNameLen        = 128
	MaxProjectDescriptionLen = 4000
	MaxProjectTags           = 10
	MaxProjectListEntries    = 20  // deliverables, and milestones
	MaxProjectListEntryLen   = 280 // one deliverable or milestone

	// MaxProjectCouncilChanges is how many times a creator may re-point a
	// PROPOSED project at another council (MsgAmendProject). Each change
	// closes one committee's review unpaid and opens another's.
	MaxProjectCouncilChanges = 3

	// MaxProjectAdmins is how many members, accepted and invited together,
	// a creator may name to help run a project.
	MaxProjectAdmins = 5

	// InitiativeOfferTTL is how long, in seconds, an OPEN initiative stays
	// reserved for the member it was offered to (7 days).
	InitiativeOfferTTL int64 = 7 * 24 * 60 * 60

	// Bounds on params.project_categories.
	MaxProjectCategories      = 32
	MaxProjectCategoryNameLen = 32
)

// The project categories a new chain accepts, and the names the retired
// ProjectCategory enum values 0 to 4 were migrated to, in that order.
const (
	ProjectCategoryInfrastructure = "infrastructure"
	ProjectCategoryEcosystem      = "ecosystem"
	ProjectCategoryCreative       = "creative"
	ProjectCategoryResearch       = "research"
	ProjectCategoryOperations     = "operations"
)

// DefaultProjectCategories returns the default params.project_categories.
func DefaultProjectCategories() []string {
	return []string{
		ProjectCategoryInfrastructure,
		ProjectCategoryEcosystem,
		ProjectCategoryCreative,
		ProjectCategoryResearch,
		ProjectCategoryOperations,
	}
}

// LegacyProjectCategoryName maps a value of the retired ProjectCategory enum
// (Project field 6) to its category name. An unknown value maps to "".
func LegacyProjectCategoryName(v uint64) string {
	names := DefaultProjectCategories()
	if v >= uint64(len(names)) {
		return ""
	}
	return names[v]
}

// NormalizeProjectCategory lowercases and trims a category name, so clients
// may send "Research".
func NormalizeProjectCategory(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// ValidateProjectCategoryName checks the format of one category name: 1 to
// 32 characters of a-z, 0-9 and '-', starting with a letter.
func ValidateProjectCategoryName(name string) error {
	if name == "" || len(name) > MaxProjectCategoryNameLen {
		return fmt.Errorf("project category %q must be 1 to %d characters", name, MaxProjectCategoryNameLen)
	}
	for i, c := range name {
		switch {
		case c >= 'a' && c <= 'z':
		case i > 0 && (c >= '0' && c <= '9' || c == '-'):
		default:
			return fmt.Errorf("project category %q must be a-z, 0-9 or '-' and start with a letter", name)
		}
	}
	return nil
}

// ValidateProjectCategories checks params.project_categories: 1 to 32
// well-formed names, no duplicates.
func ValidateProjectCategories(names []string) error {
	if len(names) == 0 || len(names) > MaxProjectCategories {
		return fmt.Errorf("project_categories must hold 1 to %d names, got %d", MaxProjectCategories, len(names))
	}
	seen := make(map[string]struct{}, len(names))
	for _, n := range names {
		if err := ValidateProjectCategoryName(n); err != nil {
			return err
		}
		if _, dup := seen[n]; dup {
			return fmt.Errorf("project category %q is listed twice", n)
		}
		seen[n] = struct{}{}
	}
	return nil
}

// IsProjectCategory reports whether name is one of the accepted categories.
func (p Params) IsProjectCategory(name string) bool {
	for _, n := range p.ProjectCategories {
		if n == name {
			return true
		}
	}
	return false
}

// ValidateProjectList checks deliverables or milestones: a bounded number of
// non-empty, bounded entries.
func ValidateProjectList(what string, entries []string) error {
	if len(entries) > MaxProjectListEntries {
		return fmt.Errorf("%d %s, max %d", len(entries), what, MaxProjectListEntries)
	}
	for i, e := range entries {
		if strings.TrimSpace(e) == "" {
			return fmt.Errorf("%s entry %d is empty", what, i)
		}
		if len(e) > MaxProjectListEntryLen {
			return fmt.Errorf("%s entry %d is %d bytes, max %d", what, i, len(e), MaxProjectListEntryLen)
		}
	}
	return nil
}
