//go:build testnet

package types

import (
	"time"

	"cosmossdk.io/math"
)

// Testnet values — 2x devnet thresholds, approaching production difficulty.
// Build with: go build -tags testnet
func getTrustLevelConfig() TrustLevelConfig {
	return TrustLevelConfig{
		ProvisionalMinRep:            math.LegacyNewDec(50),   // production: 50
		ProvisionalMinInterims:       3,                       // production: 3
		EstablishedMinRep:            math.LegacyNewDec(200),  // production: 200
		EstablishedMinInterims:       10,                      // production: 10
		TrustedMinRep:                math.LegacyNewDec(500),  // production: 500
		TrustedMinSeasons:            1,                       // production: 1 (2 until the season rescale, see getSeasonRescale)
		CoreMinRep:                   math.LegacyNewDec(1000), // production: 1000
		CoreMinSeasons:               2,                       // production: 2
		NewInvitationCredits:         0,
		ProvisionalInvitationCredits: 4,  // production: 5 (bootstrap)
		EstablishedInvitationCredits: 8,  // production: 10 (bootstrap)
		TrustedInvitationCredits:     14, // production: 10
		CoreInvitationCredits:        30, // production: 20
	}
}

// getSentinelRewardEpochBlocks returns the cadence at which the sentinel SPARK
// reward pool is drained on testnet (~1/2 day at 6s blocks).
func getSentinelRewardEpochBlocks() uint64 {
	return 7200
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
	return 43200 // 3d challenge_window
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
// matching production.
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
// production defaults (productionMigrationTimings) with a 2-day council
// delay instead of 7. The testnet's Commons HR committee executes a proposal
// an hour after it passes (production: 7 days), so a week of objection
// window would be the whole wait for a recovery there; 2 days equals the
// recovery delay, the floor Params.Validate allows.
func getMigrationTimings() migrationTimings {
	t := productionMigrationTimings()
	t.councilDelay = 2 * 86400
	return t
}

// getAliasDedupHorizonEpochs is the dedup horizon of the member key
// migration on the testnet: 450 epochs (production: 240). A testnet season
// is 350 epochs (five weeks at 2.4-hour epochs, see getSeasonRescale), and
// the horizon must cover the longest a season can run: 350 + the 7-epoch
// transition + 3 extensions of 14 epochs + 2 abort grace periods of 5 epochs
// = 409. In wall time 450 testnet epochs are 45 days, well under the 240
// days the production horizon covers, and the number of aliases checked
// stays bounded by MaxRecentAliases whatever the horizon.
func getAliasDedupHorizonEpochs() int64 { return 450 }

// getSeasonRescale lengthens the testnet season from 7.5 days to five weeks
// (75 -> 350 epochs of 1,440 blocks), applied by the x/rep and x/season
// v1 -> v2 migrations to a network still holding the old values. A week was
// too short for testers to feel the reputation they build. With it:
//
//   - the invitation accountability window stays one season (75 -> 350);
//   - TRUSTED needs one season since joining instead of two (production's
//     value; two five-week seasons would be ten weeks). CORE stays at two;
//   - reputation decays 0.2% per epoch instead of 0.5%, so about half of
//     what a member held at the start of a season is left at its end
//     (0.998^350 = 0.50; production keeps 0.995^150 = 0.47). At 0.5% a
//     350-epoch season would leave 17%.
//
// The per-season caps (staking pool, initiative and interim mint ceilings,
// per-season transfer limit, retro funding budget) are production values and
// stay: one testnet season stands in for one production season. The season
// already running ends on its own schedule; the next one is the first long
// one.
func getSeasonRescale() (SeasonRescale, bool) {
	return SeasonRescale{
		FromSeasonDurationEpochs:           75,
		ToSeasonDurationEpochs:             350,
		FromInvitationAccountabilityEpochs: 75,
		ToInvitationAccountabilityEpochs:   350,
		FromTrustedMinSeasons:              2,
		ToTrustedMinSeasons:                1,
		FromReputationDecayRate:            math.LegacyNewDecWithPrec(5, 3), // 0.5%
		ToReputationDecayRate:              math.LegacyNewDecWithPrec(2, 3), // 0.2%
	}, true
}

// getMaxAnonymousActionWindow is this network's ceiling on any window in
// which one anonymous member may act once per item against the live member
// tree (today the federation arbiter vote). The ZK key activation delay must
// cover it, see Params.Validate. 1 day, under the shipped 1.4-day delay (14 epochs of 1440 blocks).
func getMaxAnonymousActionWindow() time.Duration { return 24 * time.Hour }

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

func getEstablishedMinReviewedInitiatives() uint32 { return 2 }

func getPostCompletionAuditBps() uint32 { return 1000 }
