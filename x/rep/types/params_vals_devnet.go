//go:build devnet

package types

import (
	"time"

	"cosmossdk.io/math"
)

// Devnet values — most permissive of the three networks for fast iteration.
// Trust thresholds sit below testnet/mainnet; invitation credits sit above
// them so dev work never bumps into invite caps.
// Build with: go build -tags devnet
func getTrustLevelConfig() TrustLevelConfig {
	return TrustLevelConfig{
		ProvisionalMinRep:            math.LegacyNewDec(25),  // production: 50
		ProvisionalMinInterims:       2,                      // production: 3
		EstablishedMinRep:            math.LegacyNewDec(100), // production: 200
		EstablishedMinInterims:       5,                      // production: 10
		TrustedMinRep:                math.LegacyNewDec(250), // production: 500
		TrustedMinSeasons:            1,                      // production: 1
		CoreMinRep:                   math.LegacyNewDec(500), // production: 1000
		CoreMinSeasons:               1,                      // production: 2
		NewInvitationCredits:         0,
		ProvisionalInvitationCredits: 5,  // mainnet: 5 (bootstrap), testnet: 4
		EstablishedInvitationCredits: 10, // mainnet: 10 (bootstrap), testnet: 8
		TrustedInvitationCredits:     18, // mainnet: 10, testnet: 14
		CoreInvitationCredits:        40, // mainnet: 20, testnet: 30
	}
}

// getSentinelRewardEpochBlocks returns the cadence at which the sentinel SPARK
// reward pool is drained on devnet (~6h at 6s blocks — fastest of the three
// networks so devs can observe a full epoch in a single working session).
func getSentinelRewardEpochBlocks() uint64 {
	return 3600
}

// getVerifierRewardEpochBlocks returns the federation-verifier reward
// cadence. Deliberately its own dial rather than the sentinel's: a
// verification is challengeable for far longer than a hide is appealable, so
// the epoch has to be long enough that a challenge filed against work in it
// can plausibly resolve before the accuracy window scores that work.
//
// Concretely, that means ONE FULL federation challenge_window, expressed in
// blocks at 6s. An epoch shorter than the challenge window scores a
// verifier's accuracy before the challenges against that epoch's work can
// resolve, so the window is always reading a stale verdict count.
func getVerifierRewardEpochBlocks() uint64 {
	return 1200 // 2h challenge_window
}

// getMinEpochVerifications is the per-epoch verification floor a bonded
// federation verifier must clear to be eligible for pay.
func getMinEpochVerifications() uint32 {
	return 3
}

// getMinVerifierAccuracy is the windowed-accuracy bar for verifier pay,
// matching federation's pre-migration 0.8.
func getMinVerifierAccuracy() math.LegacyDec {
	return math.LegacyNewDecWithPrec(80, 2)
}

// getMaxVerifierDreamMintPerEpoch caps the total DREAM stipend minted across
// all eligible verifiers in one reward epoch.
func getMaxVerifierDreamMintPerEpoch() math.Int {
	return math.NewInt(100000000) // 100 DREAM
}

// getInvitationCostMultiplier returns 1.1x per-invitation escalation
// matching production. Devnet keeps the same anti-sybil mechanic so dev
// builds exercise the same code path as mainnet.
func getInvitationCostMultiplier() math.LegacyDec {
	return math.LegacyNewDecWithPrec(110, 2) // 1.1x
}

// getMaxInterimRewardsPerSeason is the per-season ceiling on DREAM minted to
// pay interim work. Members propose interims for themselves and the Operations
// Committee approves the payment; max_active_interims_per_member bounds only
// how many are open at once, not how many are paid in a season — this counter
// is what bounds the path in total.
func getMaxInterimRewardsPerSeason() math.Int {
	return math.NewInt(50_000_000_000) // 50,000 DREAM
}

// getMigrationTimings returns the member key migration windows: the
// production defaults (productionMigrationTimings) with a 1-day council
// delay instead of 7 and a 1-day recovery delay instead of 2. The devnet's
// Commons HR committee executes a proposal 30 minutes after it passes
// (production: 7 days), so the council delay is the whole wait for a
// recovery there. Params.Validate keeps the council delay at or above the
// recovery delay, so the recovery delay comes down with it.
func getMigrationTimings() migrationTimings {
	t := productionMigrationTimings()
	t.councilDelay = 86400
	t.recoveryDelay = 86400
	return t
}

// getAliasDedupHorizonEpochs is the production dedup horizon of the member
// key migration: 240 epochs, which covers a 150-epoch season with its 7-epoch
// transition and 14-epoch extension cap.
func getAliasDedupHorizonEpochs() int64 { return 240 }

// getMaxAnonymousActionWindow is this network's ceiling on any window in
// which one anonymous member may act once per item against the live member
// tree (today the federation arbiter vote). The ZK key activation delay must
// cover it, see Params.Validate. 6 hours, under the shipped 7-hour delay (14 epochs of 300 blocks).
func getMaxAnonymousActionWindow() time.Duration { return 6 * time.Hour }

// getJuryBeaconWaitEpochs is how many shield epochs a queued jury draw waits
// for its beacon value before falling back to the block-hash seed. The seed
// epoch is the one after the epoch current at queueing, so its key arrives
// up to two epoch intervals plus a block or two later. With batch mode on,
// an epoch holding a batch under min_batch_size is not demanded until
// max_pending_epochs (6) have passed, so seven intervals keep an honest
// beacon from ever forcing a fallback.
func getJuryBeaconWaitEpochs() uint64 { return 7 }

// getDefaultRoleInactivityUnbondEpochs is how many consecutive epochs a
// bonded-role holder may stay idle, while other holders of the role act,
// before the uncommitted bond is queued for unbonding (about a month).
func getDefaultRoleInactivityUnbondEpochs() uint64 {
	return 30
}

// getDefaultMaxRoleBond returns the default bond cap for a role, given in
// whole DREAM, as a micro-DREAM string.
func getDefaultMaxRoleBond(dream int64) string {
	return math.NewInt(dream).MulRaw(1_000_000).String()
}

// getMaxRoleRewardPerHolderPerEpoch is the per-holder role pay cap.
func getMaxRoleRewardPerHolderPerEpoch() math.Int {
	return ProductionMaxRoleRewardPerHolderPerEpoch
}

// getNewMemberExternalConvictionWeight and its PROVISIONAL counterpart are
// the trust-level weights of external conviction.
func getNewMemberExternalConvictionWeight() math.LegacyDec {
	return ProductionNewMemberExternalConvictionWeight
}

func getProvisionalMemberExternalConvictionWeight() math.LegacyDec {
	return ProductionProvisionalMemberExternalConvictionWeight
}

// getSeasonRescale: this network's season length does not change in the
// forum-category-index upgrade (see SeasonRescale).
func getSeasonRescale() (SeasonRescale, bool) { return SeasonRescale{}, false }

func getEstablishedMinReviewedInitiatives() uint32 { return 2 }

func getPostCompletionAuditBps() uint32 { return 1000 }
