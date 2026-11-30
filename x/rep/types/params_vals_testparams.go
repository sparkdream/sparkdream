//go:build !mainnet && !testnet && !devnet

package types

import (
	"time"

	"cosmossdk.io/math"
)

// Testing values — reduced for faster trust level progression during integration tests.
// This is the default when no build tag is specified, or with: go build -tags testparams
func getTrustLevelConfig() TrustLevelConfig {
	return TrustLevelConfig{
		ProvisionalMinRep:            math.LegacyNewDec(10),  // production: 50
		ProvisionalMinInterims:       1,                      // production: 3
		EstablishedMinRep:            math.LegacyNewDec(50),  // production: 200
		EstablishedMinInterims:       3,                      // production: 10
		TrustedMinRep:                math.LegacyNewDec(100), // production: 500
		TrustedMinSeasons:            0,                      // production: 1
		CoreMinRep:                   math.LegacyNewDec(200), // production: 1000
		CoreMinSeasons:               0,                      // production: 2
		NewInvitationCredits:         0,
		ProvisionalInvitationCredits: 2,  // production: 5 (bootstrap)
		EstablishedInvitationCredits: 5,  // production: 10 (bootstrap)
		TrustedInvitationCredits:     10, // production: 10
		CoreInvitationCredits:        20, // production: 20
	}
}

// getSentinelRewardEpochBlocks returns the cadence at which the sentinel SPARK
// reward pool is drained. Testparams uses a very short epoch (20 blocks) so E2E
// tests can exercise it quickly.
func getSentinelRewardEpochBlocks() uint64 {
	return 20
}

// getVerifierRewardEpochBlocks returns the federation-verifier reward
// cadence. Deliberately its own dial rather than the sentinel's: a
// verification is challengeable for far longer than a hide is appealable, so
// the epoch has to be long enough that a challenge filed against work in it
// can plausibly resolve before the accuracy window scores that work.
//
// Testparams is the ONE network that breaks that rule on purpose. The other
// three set this to a full challenge_window in blocks; here that would be 50
// (5m at 6s), and the RECOVERY auto-bond test has to wait through two whole
// epochs -- slash in epoch N, auto-bond in epoch N+1 -- which at 50 would be
// ~10 minutes of wall time in a suite that already runs long. 10 blocks (~60s)
// keeps that under ~2 minutes. The cost is that accuracy can be scored before
// a challenge resolves, which is exactly why min_verifier_accuracy is relaxed
// to 0 here (see getMinVerifierAccuracy) rather than left to fire on a stale
// verdict count.
func getVerifierRewardEpochBlocks() uint64 {
	return 10
}

// Verifier-pay eligibility, relaxed for E2E. These moved here from
// x/federation's genesis_vals_testparams.go when verifier pay migrated to
// x/rep; test/federation/verifier_rewards_test.sh depends on all three.
//
// getMinEpochVerifications is the per-epoch verification floor. 1 (prod: 3)
// so a verifier clears it with a single submission inside a 10-block epoch.
func getMinEpochVerifications() uint32 {
	return 1
}

// getMinVerifierAccuracy is the windowed-accuracy bar. 0% (prod: 0.80) so a
// deliberately-overturned verifier can still earn on fresh activity, which is
// what the RECOVERY auto-bond test needs to observe.
func getMinVerifierAccuracy() math.LegacyDec {
	return math.LegacyZeroDec()
}

// getMaxVerifierDreamMintPerEpoch caps the DREAM stipend across all eligible
// verifiers. 7 DREAM (prod: 100) against a 5 DREAM per-verifier reward, so two
// eligible verifiers force the pro-rata scaling path the cap-scaling test
// asserts on.
func getMaxVerifierDreamMintPerEpoch() math.Int {
	return math.NewInt(7000000)
}

// getInvitationCostMultiplier disables per-invitation cost escalation in
// testparams so a single founder (alice) can fan out 13+ invitations during
// E2E setup without exhausting their genesis DREAM balance. Production keeps
// the 1.1x escalation as an anti-sybil deterrent.
func getInvitationCostMultiplier() math.LegacyDec {
	return math.LegacyOneDec()
}

// getMaxInterimRewardsPerSeason is the per-season interim emission ceiling.
// Testparams raises it far above the production 50,000 DREAM because the E2E
// setup alone bootstraps reputation with 24 EPIC interims (2,500 DREAM each,
// ~60,000 DREAM, approved by the committee) before a single test runs,
// and several suites create more. The cap's behaviour is covered directly by
// TestInterim_SeasonCapBoundsTotalEmission rather than by starving the suites.
func getMaxInterimRewardsPerSeason() math.Int {
	return math.NewInt(100_000_000_000_000) // 100,000,000 DREAM — effectively unbounded for tests
}

// getMigrationTimings returns the member key migration windows for the test
// build: seconds instead of days, so an e2e suite can request, accept,
// finalize, object and reveal within one run. The relative order the
// validator enforces (recovery_change_delay > key_migration_delay,
// key_migration_window >= 2 * migration_cooldown) is preserved.
func getMigrationTimings() migrationTimings {
	return migrationTimings{
		keyDelay:              20,  // production: 7 days
		recoveryDelay:         10,  // production: 2 days
		councilDelay:          40,  // production: 7 days
		acceptWindow:          120, // production: 7 days
		cooldown:              30,  // production: 30 days
		keyWindow:             60,  // production: 365 days
		recoveryChangeDelay:   30,  // production: 30 days
		revealMinBlocks:       2,   // production: 20 blocks
		commitTTL:             60,  // production: 7 days
		zkKeyActivationEpochs: 2,   // production: 14 epochs

		objectionEscalationWindow: 90, // production: 30 days
	}
}

// getAliasDedupHorizonEpochs is widened in the test build so the e2e season
// pin (season.max_extension_epochs = 100000 in config.yml, which lets the
// non-season suites extend season 1 past their whole run) passes the
// x/season horizon validator. Production is 240.
func getAliasDedupHorizonEpochs() int64 { return 1 << 40 }

// getMaxAnonymousActionWindow is this network's ceiling on any window in
// which one anonymous member may act once per item against the live member
// tree (today the federation arbiter vote). The ZK key activation delay must
// cover it, see Params.Validate. no bound: e2e suites run second-scale windows against a 2-epoch delay.
func getMaxAnonymousActionWindow() time.Duration { return 0 }

// getJuryBeaconWaitEpochs is how many shield epochs a queued jury draw waits
// for its beacon value before falling back to the block-hash seed. The seed
// epoch is the one after the epoch current at queueing, so its key arrives
// up to two epoch intervals plus a block or two later. With batch mode on,
// an epoch holding a batch under min_batch_size is not demanded until
// max_pending_epochs (6) have passed, so seven intervals keep an honest
// beacon from ever forcing a fallback. The e2e shield epoch is 10 blocks, so this is ~70 blocks; the e2e snapshots carry no TLE key set, so their draws never wait at all.
func getJuryBeaconWaitEpochs() uint64 { return 7 }

// getDefaultRoleInactivityUnbondEpochs: the idle release is off in the test
// build. An epoch is 10 blocks in the e2e genesis, so the network value (30)
// would unbond a suite's idle role-holders a few minutes in. Tests that cover
// the rule set the param themselves.
func getDefaultRoleInactivityUnbondEpochs() uint64 {
	return 0
}

// getDefaultMaxRoleBond: no bond cap in the test build ("0"). The e2e suites
// bond well above the network caps to exercise top-ups and partial unbonds.
// Tests that cover the cap set the param themselves.
func getDefaultMaxRoleBond(_ int64) string {
	return "0"
}

// getMaxRoleRewardPerHolderPerEpoch: no per-holder role pay cap in the test
// build. The e2e suites pay a seeded pool to one or two role-holders and
// check the amounts. Tests that cover the cap set the param themselves.
func getMaxRoleRewardPerHolderPerEpoch() math.Int {
	return math.ZeroInt()
}

// getNewMemberExternalConvictionWeight and its PROVISIONAL counterpart: no
// trust-level discount in the test build (1). The e2e suites complete
// initiatives on the conviction of freshly invited accounts within a few
// blocks. Tests that cover the weights set the params themselves.
func getNewMemberExternalConvictionWeight() math.LegacyDec {
	return math.LegacyOneDec()
}

func getProvisionalMemberExternalConvictionWeight() math.LegacyDec {
	return math.LegacyOneDec()
}

// getSeasonRescale: this network's season length does not change in the
// forum-category-index upgrade (see SeasonRescale).
func getSeasonRescale() (SeasonRescale, bool) { return SeasonRescale{}, false }

// getEstablishedMinReviewedInitiatives: disabled by default in testparams so
// existing E2E and unit tests that self-assign Apprentice work keep passing;
// dedicated tests set EstablishedMinReviewedInitiatives explicitly.
func getEstablishedMinReviewedInitiatives() uint32 { return 0 }

// getPostCompletionAuditBps: disabled by default in testparams so existing
// completion tests do not get unexpected extra audit interims; dedicated tests
// set PostCompletionAuditBps explicitly.
func getPostCompletionAuditBps() uint32 { return 0 }
