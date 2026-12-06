package types

import "strings"

// The three councils, by the short name modules store and pass to x/commons.
const (
	CouncilCommons   = "commons"
	CouncilTechnical = "technical"
	CouncilEcosystem = "ecosystem"
)

// CanonicalCouncil returns the short name of the council that name refers
// to. It accepts the short name or the full group name ("Technical
// Council") in any case, with surrounding spaces. ok is false for anything
// else, including a committee name.
func CanonicalCouncil(name string) (canonical string, ok bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	n = strings.TrimSpace(strings.TrimSuffix(n, " council"))
	switch n {
	case CouncilCommons, CouncilTechnical, CouncilEcosystem:
		return n, true
	}
	return "", false
}

// CouncilNames lists the short council names, for error messages.
func CouncilNames() []string {
	return []string{CouncilCommons, CouncilTechnical, CouncilEcosystem}
}
