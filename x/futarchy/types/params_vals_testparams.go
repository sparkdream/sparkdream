//go:build !mainnet && !testnet && !devnet

package types

import "cosmossdk.io/math"

// Testparams defaults disable min resolution volume and TWAP warmup unless a
// test sets them explicitly, keeping existing unit/e2e market fixtures intact.
var (
	DefaultMinResolutionVolume        = math.ZeroInt()
	DefaultTwapWarmupBps       uint64 = 0
)
