package types

import "cosmossdk.io/math"

// Action kinds recorded on RoleActivity counter maps. Owned by x/rep so the
// kind vocabulary (and the policy tables below) live next to the record and
// the reward distribution that consume them. Owning modules report with
// these constants; adding a surface = adding a kind here.
const (
	// Moderation actions (count toward reward-epoch activity).
	ActionKindForumHide     = "forum_hide"
	ActionKindForumLock     = "forum_lock"
	ActionKindForumMove     = "forum_move"
	ActionKindForumPin      = "forum_pin"
	ActionKindForumCuration = "forum_curation"
	ActionKindCollectHide   = "collect_hide"
	// Retired: hides of x/artifact classes and tokens by a content sentinel.
	// x/artifact has no moderation any more, so nothing reports this kind;
	// it stays for the counters sentinels already hold.
	ActionKindArtifactHide = "artifact_hide"
	// Curation ratings by a bonded collect curator. Reported by x/collect on
	// rating and on challenge resolution so curator activity and accuracy live
	// in the shared record rather than only in collect's local CuratorActivity.
	ActionKindCollectCuration = "collect_curation"

	// Initiative review verdicts by a bonded initiative reviewer. Reported by
	// x/rep on MsgReviewInitiative and on challenge resolution.
	ActionKindInitiativeReview = "review"

	// Content verifications by a bonded federation verifier. Reported by
	// x/federation at MsgVerifyContent time, with the verdict reported on
	// challenge resolution. Deliberately has NO ScoreWeights entry: verifier
	// pay is flat-per-epoch plus a contested-accuracy bonus, never per
	// verification -- see verifier_reward_distribution.go.
	ActionKindFederationVerify = "federation_verify"

	// Appeals filed AGAINST a role holder's actions. Not sentinel work —
	// excluded from the activity gate; feeds the Gate 4 appeal-rate check.
	ActionKindForumAppealFiled   = "forum_appeal_filed"
	ActionKindCollectAppealFiled = "collect_appeal_filed"
	// Appeals filed against an x/artifact hide.
	ActionKindArtifactAppealFiled = "artifact_appeal_filed"
)

// RoleAccuracyRingSize is the fixed number of reward-epoch slots in a
// RoleActivity accuracy ring. Must stay >= the reward params'
// SentinelAccuracyWindowEpochs read window so ring overwrites never drop
// in-window data. (Value carried over from forum's SentinelAccuracyRingSize
// when the ring moved to rep.)
const RoleAccuracyRingSize = 24

// ActivityKinds are the kinds that count toward the reward-eligibility
// epoch-activity gate (Gate 3) — work the role holder themselves performed,
// as opposed to appeals filed against them. Spans surfaces AND roles: a
// given role's record only ever carries its own kinds, so the sentinel gate
// summing this list never sees a verification and vice versa.
var ActivityKinds = []string{
	ActionKindForumHide,
	ActionKindForumLock,
	ActionKindForumMove,
	ActionKindForumPin,
	ActionKindForumCuration,
	ActionKindCollectHide,
	ActionKindArtifactHide,
	ActionKindFederationVerify,
}

// HideKinds are the hide-action kinds; together with AppealFiledKinds they
// form the cross-surface Gate 4 appeal-rate check (appeals filed / hides).
var HideKinds = []string{ActionKindForumHide, ActionKindCollectHide, ActionKindArtifactHide}

// AppealFiledKinds are the appeal-filed kinds (see Gate 4).
var AppealFiledKinds = []string{ActionKindForumAppealFiled, ActionKindCollectAppealFiled, ActionKindArtifactAppealFiled}

// ScoreWeights maps action kinds to their reward-score bonus per epoch
// action. Kinds absent from the map contribute activity (Gate 3) but no
// score bonus — forum_pin deliberately so, preserving the pre-migration
// score formula.
var ScoreWeights = map[string]math.LegacyDec{
	ActionKindForumHide:     math.LegacyNewDecWithPrec(1, 2), // 0.01
	ActionKindForumLock:     math.LegacyNewDecWithPrec(5, 2), // 0.05
	ActionKindForumMove:     math.LegacyNewDecWithPrec(3, 2), // 0.03
	ActionKindForumCuration: math.LegacyNewDecWithPrec(2, 2), // 0.02
	ActionKindCollectHide:   math.LegacyNewDecWithPrec(1, 2), // 0.01
	ActionKindArtifactHide:  math.LegacyNewDecWithPrec(1, 2), // 0.01
}

// ActionKindForGovAction maps a jury-adjudicated moderation action type to
// its RoleActivity action kind.
func ActionKindForGovAction(t GovActionType) string {
	switch t {
	case GovActionType_GOV_ACTION_TYPE_THREAD_LOCK:
		return ActionKindForumLock
	case GovActionType_GOV_ACTION_TYPE_THREAD_MOVE:
		return ActionKindForumMove
	case GovActionType_GOV_ACTION_TYPE_REPLY_PIN:
		return ActionKindForumPin
	case GovActionType_GOV_ACTION_TYPE_COLLECT_HIDE:
		return ActionKindCollectHide
	case GovActionType_GOV_ACTION_TYPE_ARTIFACT_HIDE:
		return ActionKindArtifactHide
	default:
		return ActionKindForumHide
	}
}

// CooldownOnOverturn marks the kinds whose overturned verdicts start the
// shared overturn cooldown. Curation-proposal rejections never reach
// RecordRoleOutcome at all: forum reports them through RecordRoleRejection,
// an accuracy miss with no streak, cooldown or demotion (REP-R-207), so the
// kind is absent here on purpose.
var CooldownOnOverturn = map[string]bool{
	ActionKindForumHide:    true,
	ActionKindForumLock:    true,
	ActionKindForumMove:    true,
	ActionKindForumPin:     true,
	ActionKindCollectHide:  true,
	ActionKindArtifactHide: true,
	// A verifier attested to a hash that turned out to be wrong. Cooldown
	// applies, and for this role it ESCALATES per consecutive overturn --
	// see BondedRoleConfig.overturn_cooldown_escalates, which x/federation
	// sets from verifier_overturn_base_cooldown.
	ActionKindFederationVerify: true,
}

// UpheldKeepsStreak marks the kinds whose upheld outcomes are uncontested
// counterparty agreements rather than jury verdicts on a contested action.
// For these kinds, RecordRoleOutcome(upheld=true) records UpheldActions[kind]
// for bookkeeping, but does NOT reset the overturn streak (FRM-101), does NOT
// credit the rolling AccuracyWindow, and does NOT increment
// EpochAppealsResolved — preventing a sentinel + 2-hop thread author from
// farming the sentinel SPARK pool via mutual accepted-reply confirmations with
// zero moderation work and zero jury review. Rejections via RecordRoleRejection
// still record an accuracy miss without affecting streaks or cooldowns
// (REP-R-207).
var UpheldKeepsStreak = map[string]bool{
	ActionKindForumCuration: true,
}
