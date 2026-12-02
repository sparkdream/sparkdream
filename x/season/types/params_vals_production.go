//go:build mainnet || testnet || devnet

package types

// Production compiled floors for governance-only season timing parameters.
// Prevent shrinking seasons below safe bounds even under MsgUpdateParams.
const (
	MinEpochBlocks          int64 = 300 // ~30 min at 6s blocks (devnet floor)
	MinSeasonDurationEpochs int64 = 10

	// DefaultRetroRewardMinStakersForFullFloor requires 10 distinct outside
	// supporters to unlock 100% of retro_reward_budget_min. Outside: their
	// support counts and they are not the author of any qualifying
	// nomination.
	DefaultRetroRewardMinStakersForFullFloor uint32 = 10
	// DefaultRetroRewardMinSupporters is the number of counted supporters a
	// nomination needs to be rewarded.
	DefaultRetroRewardMinSupporters uint32 = 3
)
