package types

import (
	"strconv"

	"cosmossdk.io/collections"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

const (
	// ModuleName defines the module name
	ModuleName = "artifact"

	// StoreKey defines the primary module store key
	StoreKey = ModuleName

	// GovModuleName duplicates the gov module's name to avoid a dependency with x/gov.
	// It should be synced with the gov module's name if it is ever changed.
	// See: https://github.com/cosmos/cosmos-sdk/blob/v0.52.0-beta.2/x/gov/types/keys.go#L9
	GovModuleName = "gov"

	// ContentLicense is the only license value MsgCreateClass and MsgMint
	// accept in accepted_content_license (docs/content-license.md).
	ContentLicense = "CC0-1.0"

	// TokenStandard identifies local tokens in x/collect NftReference.
	TokenStandard = "sparkdream-artifact-v1"
)

// ParamsKey is the prefix to retrieve all Params
var ParamsKey = collections.NewPrefix("p_artifact")

// Collection prefixes. One byte each, never reused.
var (
	ClassSeqKey            = collections.NewPrefix(1)
	ClassesKey             = collections.NewPrefix(2)
	ClassesByOwnerKey      = collections.NewPrefix(3)
	ClassCountByCreatorKey = collections.NewPrefix(4)
	TokensKey              = collections.NewPrefix(5)
	TokensByOwnerKey       = collections.NewPrefix(6)
	PublicMintCountKey     = collections.NewPrefix(7)
	ReceivePoliciesKey     = collections.NewPrefix(8)
	PendingTransfersKey    = collections.NewPrefix(9)
	PendingMintsKey        = collections.NewPrefix(10)
	InboxByRecipientKey    = collections.NewPrefix(11)
	OutboxBySenderKey      = collections.NewPrefix(12)
	PendingPairCountKey    = collections.NewPrefix(13)
	InboxCountKey          = collections.NewPrefix(14)
	PendingExpiryKey       = collections.NewPrefix(15)
	ListingsKey            = collections.NewPrefix(16)
	ListingsBySellerKey    = collections.NewPrefix(17)
	ListingExpiryKey       = collections.NewPrefix(18)
	PendingClassOwnersKey  = collections.NewPrefix(21)
	PendingOwnerExpiryKey  = collections.NewPrefix(22)
	FailedExpiryKey        = collections.NewPrefix(29)
	TokenExpiryKey         = collections.NewPrefix(30)
	MediaProposalsKey      = collections.NewPrefix(31)
	ClassReleaseQueueKey   = collections.NewPrefix(32)

	// Waves 3 and 4 (docs/x-artifact-spec.md §4).
	EditionsKey                 = collections.NewPrefix(33)
	BalancesKey                 = collections.NewPrefix(34)
	BalancesByOwnerKey          = collections.NewPrefix(35)
	PendingUnitSeqKey           = collections.NewPrefix(36)
	PendingUnitsKey             = collections.NewPrefix(37)
	UnitListingSeqKey           = collections.NewPrefix(38)
	UnitListingsKey             = collections.NewPrefix(39)
	UnitListingsByEditionKey    = collections.NewPrefix(40)
	UnitListingsBySellerKey     = collections.NewPrefix(41)
	UnitListingExpiryKey        = collections.NewPrefix(42)
	CertificatesByInitiativeKey = collections.NewPrefix(43)
	CraftRecipesKey             = collections.NewPrefix(44)
	RentalsKey                  = collections.NewPrefix(45)
	RentalsByUserKey            = collections.NewPrefix(46)
	RentalExpiryKey             = collections.NewPrefix(47)
	RentalOffersKey             = collections.NewPrefix(48)
	RentalOfferExpiryKey        = collections.NewPrefix(49)
	ChildrenKey                 = collections.NewPrefix(50)
	HarbergerDueKey             = collections.NewPrefix(51)

	// Escrowed offers and auctions (docs/x-artifact-spec.md §4).
	OfferSeqKey         = collections.NewPrefix(52)
	OffersKey           = collections.NewPrefix(53)
	OffersByTokenKey    = collections.NewPrefix(54)
	OffersByBidderKey   = collections.NewPrefix(55)
	OfferExpiryKey      = collections.NewPrefix(56)
	AuctionSeqKey       = collections.NewPrefix(57)
	AuctionsKey         = collections.NewPrefix(58)
	AuctionByTokenKey   = collections.NewPrefix(59)
	AuctionEndsKey      = collections.NewPrefix(60)
	AuctionsBySellerKey = collections.NewPrefix(61)

	// Inscriptions (docs/x-artifact-spec.md §4).
	InscriptionSeqKey          = collections.NewPrefix(62)
	InscriptionsKey            = collections.NewPrefix(63)
	InscriptionDataKey         = collections.NewPrefix(64)
	InscriptionByHashKey       = collections.NewPrefix(65)
	InscriptionsByInscriberKey = collections.NewPrefix(66)
	InscriptionQuotasKey       = collections.NewPrefix(67)
)

// MintOrigin is the inbox-cap origin for pending mints of a class
// (docs/x-artifact-spec.md §3.7): keyed by class, not by minter, so a class
// owner cannot rotate minters to get around the per-pair cap.
func MintOrigin(classID uint64) string {
	return "class/" + strconv.FormatUint(classID, 10)
}

// ModuleAddressString returns the module account address (deposit escrow).
func ModuleAddressString() string {
	return authtypes.NewModuleAddress(ModuleName).String()
}

// Prefixes of the retired moderation state (hide records, their indexes and
// the two class queues a hide filled). The x/artifact v2 migration reads and
// empties them; nothing else touches them and they are never reused.
var (
	LegacyClassCancelQueueKey   = collections.NewPrefix(19)
	LegacyClassScrubQueueKey    = collections.NewPrefix(20)
	LegacyHideSeqKey            = collections.NewPrefix(23)
	LegacyHideRecordsKey        = collections.NewPrefix(24)
	LegacyHideByTargetKey       = collections.NewPrefix(25)
	LegacyHideExpiryKey         = collections.NewPrefix(26)
	LegacySentinelDailyHidesKey = collections.NewPrefix(27)
	LegacyHidesByTargetAllKey   = collections.NewPrefix(28)
)
