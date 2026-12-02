package keeper_test

import (
	"context"
	"fmt"
	"sort"

	reptypes "sparkdream/x/rep/types"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// mockRepKeeper mocks the x/rep keeper for testing season transitions
type mockRepKeeper struct {
	// CanonicalOf maps a migrated-away address to its canonical address
	CanonicalOf map[string]string
	// ExpiredAliases are predecessors that stopped being canonical outside
	// the dedup horizon: RecentAddressesOf leaves them out, AllAddressesOf
	// keeps them, as x/rep does.
	ExpiredAliases map[string]bool
	// Balances maps address to DREAM balance
	Balances map[string]math.Int
	// ReputationScores maps address to tag -> score
	ReputationScores map[string]map[string]string
	// LifetimeReputation maps address to tag -> score (archived)
	LifetimeReputation map[string]map[string]string
	// CompletedInitiatives maps address to count
	CompletedInitiatives map[string]uint64
	// Members tracks membership status
	Members map[string]bool
	// InvitedBy maps a member address to its inviter (optional; nil-safe).
	InvitedBy map[string]string
	// ArchiveCallCount tracks how many times ArchiveSeasonalReputation was called
	ArchiveCallCount int
	// LastArchivedAddresses tracks addresses that had reputation archived
	LastArchivedAddresses []string
	// SeasonalPoolInitialisedFor records the season passed to InitSeasonalPool
	SeasonalPoolInitialisedFor uint64
	// InitiativeRewardsMinted overrides GetSeasonInitiativeRewardsMinted.
	InitiativeRewardsMinted *math.Int
	// Initiatives backs GetInitiative.
	Initiatives map[uint64]reptypes.Initiative
	// UnlockErr, when set, is returned by UnlockDREAM.
	UnlockErr error
}

// newMockRepKeeper creates a new mock rep keeper with empty state
func newMockRepKeeper() *mockRepKeeper {
	return &mockRepKeeper{
		Balances:              make(map[string]math.Int),
		ReputationScores:      make(map[string]map[string]string),
		LifetimeReputation:    make(map[string]map[string]string),
		CompletedInitiatives:  make(map[string]uint64),
		Members:               make(map[string]bool),
		LastArchivedAddresses: []string{},
	}
}

// SetMember sets up a member with the given data
func (m *mockRepKeeper) SetMember(addr string, balance int64, reputation map[string]string, initiatives uint64) {
	m.Members[addr] = true
	m.Balances[addr] = math.NewInt(balance)
	if reputation != nil {
		m.ReputationScores[addr] = reputation
	} else {
		m.ReputationScores[addr] = make(map[string]string)
	}
	m.CompletedInitiatives[addr] = initiatives
	// Initialize lifetime reputation as empty
	if _, exists := m.LifetimeReputation[addr]; !exists {
		m.LifetimeReputation[addr] = make(map[string]string)
	}
}

// GetBalance returns the DREAM balance for an address
func (m *mockRepKeeper) GetBalance(ctx context.Context, addr sdk.AccAddress) (math.Int, error) {
	// Try bech32 string first
	if balance, ok := m.Balances[addr.String()]; ok {
		return balance, nil
	}
	// Also try raw string (for tests that use simple string addresses)
	if balance, ok := m.Balances[string(addr)]; ok {
		return balance, nil
	}
	return math.ZeroInt(), nil
}

// BurnLockedDREAM releases a lock and burns the same amount.
func (m *mockRepKeeper) BurnLockedDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	if err := m.UnlockDREAM(ctx, addr, amount); err != nil {
		return err
	}
	return m.BurnDREAM(ctx, addr, amount)
}

// BurnDREAM burns DREAM tokens from an address
func (m *mockRepKeeper) BurnDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	if balance, ok := m.Balances[addr.String()]; ok {
		m.Balances[addr.String()] = balance.Sub(amount)
	}
	return nil
}

// LockDREAM locks DREAM tokens for an address
func (m *mockRepKeeper) LockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	return nil
}

// UnlockDREAM unlocks DREAM tokens for an address
func (m *mockRepKeeper) UnlockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	return m.UnlockErr
}

// IsActiveMember mirrors IsMember (the mock has no zeroed state).
func (m *mockRepKeeper) IsActiveMember(ctx context.Context, addr sdk.AccAddress) bool {
	return m.IsMember(ctx, addr)
}

// IsMember returns whether an address is a member
func (m *mockRepKeeper) IsMember(ctx context.Context, addr sdk.AccAddress) bool {
	// Try bech32 string first
	if m.Members[addr.String()] {
		return true
	}
	// Also try raw string (for tests that use simple string addresses)
	return m.Members[string(addr)]
}

// GetMember returns member data
func (m *mockRepKeeper) GetMember(ctx context.Context, addr sdk.AccAddress) (reptypes.Member, error) {
	addrStr := addr.String()
	if !m.Members[addrStr] {
		return reptypes.Member{}, nil
	}
	return reptypes.Member{Address: addrStr, InvitedBy: m.InvitedBy[addrStr], JoinedSeason: 1}, nil
}

// GetReputationScores returns all reputation scores for a member
func (m *mockRepKeeper) GetReputationScores(ctx context.Context, addr string) (map[string]string, error) {
	if scores, ok := m.ReputationScores[addr]; ok {
		// Return a copy to prevent modification
		result := make(map[string]string)
		for k, v := range scores {
			result[k] = v
		}
		return result, nil
	}
	return make(map[string]string), nil
}

// ArchiveSeasonalReputation archives seasonal reputation to lifetime and resets
func (m *mockRepKeeper) ArchiveSeasonalReputation(ctx context.Context, addr string, _ math.LegacyDec) (map[string]string, error) {
	m.ArchiveCallCount++
	m.LastArchivedAddresses = append(m.LastArchivedAddresses, addr)

	scores, ok := m.ReputationScores[addr]
	if !ok {
		return make(map[string]string), nil
	}

	// Copy to result before clearing
	result := make(map[string]string)
	for k, v := range scores {
		result[k] = v
	}

	// Archive to lifetime
	if m.LifetimeReputation[addr] == nil {
		m.LifetimeReputation[addr] = make(map[string]string)
	}
	for tag, score := range scores {
		// For simplicity, just overwrite (real impl would add)
		m.LifetimeReputation[addr][tag] = score
	}

	// Clear seasonal scores
	m.ReputationScores[addr] = make(map[string]string)

	return result, nil
}

// GetCompletedInitiativesCount returns the count of completed initiatives
func (m *mockRepKeeper) GetCompletedInitiativesCount(ctx context.Context, addr string) (uint64, error) {
	if count, ok := m.CompletedInitiatives[addr]; ok {
		return count, nil
	}
	return 0, nil
}

// MintDREAM mints DREAM tokens to the given address.
func (m *mockRepKeeper) MintDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error {
	addrStr := addr.String()
	if balance, ok := m.Balances[addrStr]; ok {
		m.Balances[addrStr] = balance.Add(amount)
	} else {
		m.Balances[addrStr] = amount
	}
	return nil
}

// PayRetroPgfReward is a stub that mints the full amount (treasury_paid=0)
// so existing season tests continue to pass without modeling treasury state.
// Tests that exercise the TreasuryFundsRetroPgf flag should override this.
func (m *mockRepKeeper) PayRetroPgfReward(ctx context.Context, recipient sdk.AccAddress, amount math.Int) (math.Int, math.Int, error) {
	if err := m.MintDREAM(ctx, recipient, amount); err != nil {
		return math.ZeroInt(), math.ZeroInt(), err
	}
	return math.ZeroInt(), amount, nil
}

// GetTrustLevel returns the trust level for a member address.
func (m *mockRepKeeper) GetTrustLevel(ctx context.Context, addr sdk.AccAddress) (reptypes.TrustLevel, error) {
	addrStr := addr.String()
	if m.Members[addrStr] {
		return reptypes.TrustLevel(2), nil // Default to trust level 2 for test members
	}
	return reptypes.TrustLevel(0), nil
}

// GetSeasonMinted returns total DREAM minted this season (for activity-based retro PGF budget).
func (m *mockRepKeeper) GetSeasonMinted(ctx context.Context) (math.Int, error) {
	// Return a reasonable default for test purposes
	return math.NewInt(60000000000), nil // 60,000 DREAM (typical Season 1 initiative minting)
}

// GetSeasonInitiativeRewardsMinted returns DREAM minted for completed
// initiatives this season (the retro PGF budget base).
func (m *mockRepKeeper) GetSeasonInitiativeRewardsMinted(ctx context.Context) (math.Int, error) {
	if m.InitiativeRewardsMinted != nil {
		return *m.InitiativeRewardsMinted, nil
	}
	return math.NewInt(60000000000), nil // 60,000 DREAM (typical Season 1 initiative minting)
}

// GetInitiative returns a configured initiative or not-found.
func (m *mockRepKeeper) GetInitiative(ctx context.Context, id uint64) (reptypes.Initiative, error) {
	if ini, ok := m.Initiatives[id]; ok {
		return ini, nil
	}
	return reptypes.Initiative{}, fmt.Errorf("initiative %d not found", id)
}

// InitSeasonalPool records the season the staking reward pool was refilled for.
func (m *mockRepKeeper) InitSeasonalPool(ctx context.Context, season uint64) error {
	m.SeasonalPoolInitialisedFor = season
	return nil
}

// Alias contract: no migrations in unit tests, every address is its own
// canonical address.
func (m *mockRepKeeper) CanActAs(ctx context.Context, signer, stored string) bool {
	return signer == stored
}

func (m *mockRepKeeper) SameMember(ctx context.Context, a, b string) bool {
	canon := func(addr string) string {
		if c, ok := m.CanonicalOf[addr]; ok {
			return c
		}
		return addr
	}
	return canon(a) == canon(b)
}

// RecentAddressesOf returns the member's canonical address first, then its
// predecessors (the addresses CanonicalOf maps to it) not in ExpiredAliases,
// in address order.
func (m *mockRepKeeper) RecentAddressesOf(ctx context.Context, member string) []string {
	return m.addressesOf(member, false)
}

// AllAddressesOf is the full history, expired predecessors included.
func (m *mockRepKeeper) AllAddressesOf(ctx context.Context, member string) []string {
	return m.addressesOf(member, true)
}

func (m *mockRepKeeper) addressesOf(member string, withExpired bool) []string {
	canonical := member
	if c, ok := m.CanonicalOf[member]; ok {
		canonical = c
	}
	var predecessors []string
	for old, c := range m.CanonicalOf {
		if c == canonical && old != canonical && (withExpired || !m.ExpiredAliases[old]) {
			predecessors = append(predecessors, old)
		}
	}
	sort.Strings(predecessors)
	return append([]string{canonical}, predecessors...)
}

// MembersAfter pages the mock's members in address order.
func (m *mockRepKeeper) MembersAfter(_ context.Context, after string, limit int) ([]string, bool, error) {
	addrs := make([]string, 0, len(m.Members))
	for a := range m.Members {
		if a > after {
			addrs = append(addrs, a)
		}
	}
	sort.Strings(addrs)
	if len(addrs) <= limit {
		return addrs, true, nil
	}
	return addrs[:limit], false, nil
}

// IsStakerExternal mirrors x/rep's one-invitation-hop rule against the
// mock's InvitedBy map: a member is not external to an affiliate it is,
// invited, or was invited by.
func (m *mockRepKeeper) IsStakerExternal(ctx context.Context, stakerAddr string, affiliated ...string) bool {
	canon := func(addr string) string {
		if c, ok := m.CanonicalOf[addr]; ok {
			return c
		}
		return addr
	}
	staker := canon(stakerAddr)
	for _, a := range affiliated {
		aff := canon(a)
		if aff == staker {
			return false
		}
		if inviter, ok := m.InvitedBy[aff]; ok && canon(inviter) == staker {
			return false
		}
		if inviter, ok := m.InvitedBy[staker]; ok && canon(inviter) == aff {
			return false
		}
	}
	return true
}
