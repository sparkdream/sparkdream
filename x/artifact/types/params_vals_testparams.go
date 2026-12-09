//go:build !mainnet && !testnet && !devnet

package types

// Testparams values: short windows so e2e scripts can exercise inbox
// expiry and listing expiry inside one run. The hard
// bounds scale down with them.

const (
	// Seconds.
	MinPendingTTL         int64 = 5
	MaxPendingTTL         int64 = 30 * 24 * 3600
	MinMaxListingDuration int64 = 5
	MaxMaxListingDuration int64 = 365 * 24 * 3600

	// Expiring tokens: class term bounds (seconds).
	MinTokenTerm int64 = 5
	MaxTokenTerm int64 = 100 * 365 * 24 * 3600
	// Commit-reveal: a reveal deadline must be at least this far after
	// class creation (seconds).
	MinRevealWindow int64 = 5
	// Harberger tax period and foreclosure bounds (seconds).
	MinHarbergerPeriod int64 = 5
	MaxHarbergerPeriod int64 = 365 * 24 * 3600
	// Rental duration bounds for max_rental_duration (seconds).
	MinRentalDuration    int64 = 5
	MaxRentalDurationCap int64 = 365 * 24 * 3600
	// Anti-sniping extension bounds (seconds).
	MinAuctionExtension int64 = 1
	MaxAuctionExtension int64 = 24 * 3600
)

func defaultPendingTTL() int64         { return 30 }
func defaultMaxListingDuration() int64 { return 90 * 24 * 3600 }
func defaultAuctionExtension() int64   { return 5 }
