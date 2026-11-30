package types

import (
	"fmt"

	"cosmossdk.io/math"
)

// Idle-bond limits shared by every bonded role (docs/x-rep-spec.md, "Idle-bond
// limits"). A role bond does not decay and role pay does not grow with the
// bond, so each role carries a cap on the bond and a limit on how long a
// holder may hold it without doing the role's work. The values live in the
// owning module's params and are projected into BondedRoleConfig.max_bond and
// BondedRoleConfig.inactivity_unbond_epochs.

// Default bond caps, in whole DREAM. The sentinel, curator and verifier caps
// are five times the 500 DREAM floor, which leaves room for the bond those
// roles reserve per open action. The reviewer cap is ten times the floor:
// each open verdict reserves reviewer_bond_reserve_rate of the initiative's
// budget, 1,000 DREAM for an EPIC one.
const (
	DefaultMaxSentinelBondDream = 2_500
	DefaultMaxCuratorBondDream  = 2_500
	DefaultMaxVerifierBondDream = 2_500
	DefaultMaxReviewerBondDream = 5_000
)

// MaxRoleInactivityUnbondEpochs bounds the idle window a module may set: past
// about ten years the rule is the same as off, which zero already says.
const MaxRoleInactivityUnbondEpochs = 3650

// DefaultMaxRoleBond returns the default bond cap for a role, given in whole
// DREAM, as a micro-DREAM math.Int string. It is "0" (no cap) in the test
// build; see params_vals_testparams.go.
func DefaultMaxRoleBond(dream int64) string {
	return getDefaultMaxRoleBond(dream)
}

// DefaultRoleInactivityUnbondEpochs returns the default idle window in rep
// epochs. It is 0 (never) in the test build; see params_vals_testparams.go.
func DefaultRoleInactivityUnbondEpochs() uint64 {
	return getDefaultRoleInactivityUnbondEpochs()
}

// ParseMaxRoleBond reads a max-bond param or config value. Empty means no
// cap and parses as zero, so a param that predates the field (which decodes
// as "") keeps the role uncapped until a migration or governance sets it.
func ParseMaxRoleBond(s string) (math.Int, error) {
	if s == "" {
		return math.ZeroInt(), nil
	}
	v, ok := math.NewIntFromString(s)
	if !ok {
		return math.ZeroInt(), fmt.Errorf("invalid max bond %q", s)
	}
	if v.IsNegative() {
		return math.ZeroInt(), fmt.Errorf("max bond must be non-negative: %s", s)
	}
	return v, nil
}

// ValidateRoleBondLimits checks one role's cap and idle window. A cap below
// the role's minimum bond would make the role impossible to hold.
func ValidateRoleBondLimits(role, maxBond string, minBond math.Int, inactivityEpochs uint64) error {
	max, err := ParseMaxRoleBond(maxBond)
	if err != nil {
		return fmt.Errorf("%s: %w", role, err)
	}
	if max.IsPositive() && !minBond.IsNil() && max.LT(minBond) {
		return fmt.Errorf("%s: max bond %s is below the minimum bond %s", role, max, minBond)
	}
	if inactivityEpochs > MaxRoleInactivityUnbondEpochs {
		return fmt.Errorf("%s: inactivity unbond epochs must be at most %d: %d",
			role, MaxRoleInactivityUnbondEpochs, inactivityEpochs)
	}
	return nil
}

// MigratedMaxRoleBond picks the cap a migration writes for a role: the
// build's default, unless the network has since raised the role's minimum
// bond above it, in which case the cap keeps the default's proportion to the
// floor (five times the minimum) so the role stays holdable.
func MigratedMaxRoleBond(defaultMax string, minBond math.Int) string {
	max, err := ParseMaxRoleBond(defaultMax)
	if err != nil || !max.IsPositive() || minBond.IsNil() || max.GTE(minBond) {
		return defaultMax
	}
	return minBond.MulRaw(5).String()
}
