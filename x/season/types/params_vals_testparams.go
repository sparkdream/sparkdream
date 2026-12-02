//go:build !mainnet && !testnet && !devnet

package types

// Relaxed testparams bounds so unit and E2E tests can run short seasons
// and single-supporter retro PGF fixtures without hitting production floors.
const (
	MinEpochBlocks          int64 = 1
	MinSeasonDurationEpochs int64 = 1

	// Disabled by default in testparams; dedicated tests set this explicitly.
	DefaultRetroRewardMinStakersForFullFloor uint32 = 0
	// One supporter is enough in the test build, whose chains have a handful
	// of members; dedicated tests raise it.
	DefaultRetroRewardMinSupporters uint32 = 1
)
