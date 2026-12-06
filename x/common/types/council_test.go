package types

import "testing"

func TestCanonicalCouncil(t *testing.T) {
	for in, want := range map[string]string{
		"technical":           CouncilTechnical,
		"Technical":           CouncilTechnical,
		"Technical Council":   CouncilTechnical,
		" ecosystem council ": CouncilEcosystem,
		"COMMONS":             CouncilCommons,
	} {
		got, ok := CanonicalCouncil(in)
		if !ok || got != want {
			t.Errorf("CanonicalCouncil(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "council", "tech", "technical_operations", "Technical Operations Committee", "aurora"} {
		if got, ok := CanonicalCouncil(in); ok {
			t.Errorf("CanonicalCouncil(%q) = %q, want refusal", in, got)
		}
	}
}
