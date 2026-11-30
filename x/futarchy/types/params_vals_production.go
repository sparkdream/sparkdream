//go:build mainnet || testnet || devnet

package types

import "cosmossdk.io/math"

// Production defaults for futarchy market resolution integrity.
var (
	// DefaultMinResolutionVolume requires at least 100 SPARK of gross trading
	// volume for a market to resolve YES or NO (below this, RESOLVED_INVALID).
	DefaultMinResolutionVolume = math.NewInt(100_000_000)
	// DefaultTwapWarmupBps excludes the first 10% of a market's duration from
	// TWAP accumulation to prevent Block-1 TWAP squatting.
	DefaultTwapWarmupBps uint64 = 1000
)
