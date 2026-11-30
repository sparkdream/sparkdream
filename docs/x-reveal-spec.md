# x/reveal Module Specification

## Overview

The `x/reveal` module enables progressive open-sourcing of existing closed-source code through:
- Any trusted member can propose code for reveal (not limited to founders)
- Tranched conviction staking with DREAM from the community
- Contributor bond to guarantee follow-through
- Code reveal after stake threshold met
- Stake-weighted verification voting (contributor excluded to prevent self-dealing)
- Dispute resolution via Commons Council vote (prevents single-member collusion)
- Payout holdback until all tranches complete (prevents abandon-after-profit)
- Transition to community-owned x/rep project post-reveal

## Access Control

All participants must be active x/rep members:
- **Proposing**: Requires `TRUST_LEVEL_ESTABLISHED` or higher
- **Staking**: Requires `TRUST_LEVEL_PROVISIONAL` or higher (any active member). **Contributors cannot stake to their own contributions** (prevents self-staking → self-verification loop).
- **Voting on verification**: Only stakers for that tranche may vote. **Contributors cannot vote on their own contributions** (prevents self-dealing).
- **Approving proposals**: Requires a **Commons Council proposal** (via `x/commons` native `SubmitProposal`/`VoteProposal`/`ExecuteProposal`). An Operations Committee member submits `MsgApprove` which creates a council proposal; the council votes to approve or reject. This prevents single-member collusion with contributors.
- **Resolving disputes**: Requires a **Commons Council proposal** (via `x/commons` native `SubmitProposal`/`VoteProposal`/`ExecuteProposal`). Same mechanism as approvals — prevents a single committee member from unilaterally resolving disputes in a contributor's favor.

## State

### Contribution

A contribution represents a body of existing code being progressively revealed to the community.

```protobuf
message Contribution {
  uint64 id = 1;
  string contributor = 2;          // address of the member proposing the code
  string project_name = 3;
  string description = 4;

  repeated RevealTranche tranches = 5;
  uint32 current_tranche = 6;

  string total_valuation = 7 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];

  // Bond posted by contributor at proposal time; slashed on failure to reveal
  string bond_amount = 8 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  // Remaining bond after any partial slashes (starts equal to bond_amount)
  string bond_remaining = 9 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];

  string initial_license = 10;     // license before full reveal, free text (e.g., "Source Available")
  string final_license = 11;       // open license after all tranches verified, SPDX id (e.g., "Apache-2.0"; see MsgPropose)

  bool transitioned_to_project = 12;
  uint64 project_id = 13;          // x/rep Project ID after transition

  ContributionStatus status = 14;
  // There is no council_id: approval always comes from the Commons Council
  // (councils are identified by name), so the project transition files the
  // project under "commons".
  string approved_by = 15;         // Operations Committee member who initiated approval
  int64 approved_at = 16;
  int64 created_at = 17;

  // DREAM held back from tranche payouts until all tranches complete
  string holdback_amount = 18 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];

  // Epoch at which a rejected contributor may re-propose (0 if not rejected)
  int64 proposal_eligible_at = 19;
}

enum ContributionStatus {
  CONTRIBUTION_STATUS_PROPOSED = 0;
  CONTRIBUTION_STATUS_IN_PROGRESS = 1;  // set on approval; tranche 0 starts STAKING
  CONTRIBUTION_STATUS_COMPLETED = 2;
  CONTRIBUTION_STATUS_CANCELLED = 3;    // rejected, cancelled, or any tranche failed
}
```

### RevealTranche

Each tranche represents a discrete chunk of code to be backed by community stakes, revealed, and verified independently. Tranches are stored inline on the `Contribution` since the count is bounded by `max_tranches` (default 10).

```protobuf
message RevealTranche {
  uint32 id = 1;
  string name = 2;
  string description = 3;
  repeated string components = 4;  // logical components included in this tranche

  // DREAM that must be staked to back this tranche; also the mint amount on payout
  // Invariant: sum(stake_threshold) across all tranches == contribution.total_valuation
  string stake_threshold = 5 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string dream_staked = 6 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];

  string preview_uri = 7;          // demo, screenshot, or redacted preview
  string code_uri = 8;             // populated on reveal (e.g., IPFS CID)
  string docs_uri = 9;             // populated on reveal
  string commit_hash = 10;         // git commit hash for integrity verification

  int64 stake_deadline = 11;     // enforced by EndBlocker
  int64 reveal_deadline = 12;      // enforced by EndBlocker
  int64 verification_deadline = 13;// enforced by EndBlocker

  TrancheStatus status = 14;
  int64 backed_at = 15;
  int64 revealed_at = 16;
  int64 verified_at = 17;
}

enum TrancheStatus {
  TRANCHE_STATUS_LOCKED = 0;       // waiting for previous tranche to complete
  TRANCHE_STATUS_STAKING = 1;      // open for conviction stakes
  TRANCHE_STATUS_BACKED = 2;       // dream_staked >= stake_threshold; community has shown conviction; awaiting reveal
  TRANCHE_STATUS_REVEALED = 3;     // code submitted; verification period active
  TRANCHE_STATUS_VERIFIED = 4;     // verification passed; payout complete
  TRANCHE_STATUS_DISPUTED = 5;     // verification failed; routed to council
  TRANCHE_STATUS_CANCELLED = 6;    // stake deadline expired, or contribution cancelled
  TRANCHE_STATUS_FAILED = 7;       // dispute verdict: REJECT (or auto-REJECT on timeout)
}
```

### RevealStake

Stakes are stored in their own indexed collection keyed by `(contribution_id, tranche_id, staker)` to avoid loading all stakes when reading a tranche.

```protobuf
message RevealStake {
  uint64 id = 1;
  string staker = 2;
  uint64 contribution_id = 3;
  uint32 tranche_id = 4;
  string amount = 5 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  int64 staked_at = 6;
}
```

### VerificationVote

Votes are stored in their own indexed collection keyed by `(contribution_id, tranche_id, voter)` to avoid loading all votes when reading a tranche.

```protobuf
message VerificationVote {
  string voter = 1;
  uint64 contribution_id = 2;
  uint32 tranche_id = 3;
  bool value_confirmed = 4;        // does the code deliver what was promised?
  uint32 quality_rating = 5;       // 1-5; used to calculate reputation granted to contributor
  string comments = 6;
  string stake_weight = 7 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  int64 voted_at = 8;
}
```

**`quality_rating` purpose**: The stake-weighted average quality rating determines the reputation bonus granted to the contributor on payout. A rating of 5 grants full reputation; lower ratings scale linearly (e.g., avg 3/5 = 60% of max rep). This incentivizes high-quality code, not just technically passing code.

**Reputation formula**: `rep = min(50, stake_threshold_in_DREAM / 1000 × avg_quality / 5)` on the `reveal` tag. `stake_threshold` is stored in micro-DREAM and converted to DREAM first (1 DREAM = 1,000,000 udream), so a 50,000 DREAM tranche at quality 5 earns 50 and a 2,000 DREAM tranche earns 2. The per-tranche cap of 50 (`RevealReputationCapPerTranche`) matches x/rep's default `max_reputation_gain_per_epoch`, so a single tranche can never carry a contributor past the trust-level thresholds on its own. The deductions (20 for a missed reveal, 10 for a lost or timed-out dispute) are on the same DREAM scale.

## Params

```protobuf
message Params {
  int64 stake_deadline_epochs = 1;     // max epochs a tranche stays in STAKING
  int64 reveal_deadline_epochs = 2;      // max epochs after BACKED to submit code
  int64 verification_period_epochs = 3;  // duration of verification voting window
  int64 dispute_resolution_epochs = 4;   // max epochs for council to resolve a dispute

  string verification_threshold = 5 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
  uint32 min_verification_votes = 6;     // base minimum; scales with tranche valuation

  uint32 max_tranches = 7;
  string max_tranche_valuation = 8 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];

  // Bond = bond_rate * total_valuation; slashed if contributor fails to reveal
  string bond_rate = 9 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];

  // Minimum trust level required to propose a contribution
  uint32 min_proposer_trust_level = 10;  // maps to TrustLevel enum; default ESTABLISHED (2)

  // Maximum total valuation across all tranches for a single contribution
  string max_total_valuation = 11 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];

  // Minimum DREAM stake amount (prevents dust stakes used for vote griefing)
  string min_stake_amount = 12 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];

  // Percentage of each tranche payout held back until all tranches complete
  // Prevents abandon-after-profit: contributor must finish all tranches to collect full payout
  string payout_holdback_rate = 13 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];

  // Epochs a rejected contributor must wait before re-proposing (prevents spam)
  int64 proposal_cooldown_epochs = 14;
}
```

### Verification Vote Scaling

The `min_verification_votes` param is a **base minimum** (default 3). The effective minimum scales with tranche valuation to ensure larger payouts receive proportionally more scrutiny:

```
effective_min_votes = max(min_verification_votes, tranche_stake_threshold / 5000 DREAM)
```

`stake_threshold` is stored in udream, so the divisor is `5_000_000_000` udream (integer division, remainder truncated).

For example: a 15,000 DREAM tranche requires at least 3 votes (15000/5000 = 3), while a 50,000 DREAM tranche requires at least 10.

## Messages

```protobuf
service Msg {
  rpc Propose(MsgPropose) returns (MsgProposeResponse);
  rpc Approve(MsgApprove) returns (MsgApproveResponse);
  rpc Reject(MsgReject) returns (MsgRejectResponse);
  rpc Stake(MsgStake) returns (MsgStakeResponse);
  rpc Withdraw(MsgWithdraw) returns (MsgWithdrawResponse);
  rpc Reveal(MsgReveal) returns (MsgRevealResponse);
  rpc Verify(MsgVerify) returns (MsgVerifyResponse);
  rpc Cancel(MsgCancel) returns (MsgCancelResponse);
  rpc ResolveDispute(MsgResolveDispute) returns (MsgResolveDisputeResponse);
}

// Any member with sufficient trust level can propose.
// Validation:
// - total_valuation <= max_total_valuation
// - len(tranches) <= max_tranches
// - Each tranche: stake_threshold <= max_tranche_valuation
// - Each tranche: stake_threshold >= min_stake_amount (ErrTrancheBelowMinStake,
//   1175); a smaller threshold could never be filled
// - Free-text fields are capped (ErrFieldTooLong, 1178; compiled constants in
//   x/reveal/types/limits.go): project_name 128, description 4096 characters.
//   The same guard caps MsgVerify.comments (2048), MsgReject / MsgCancel /
//   MsgResolveDispute.reason (2048) and MsgReveal.code_uri (512).
// - sum(stake_threshold) across all tranches == total_valuation
// - Contributor has no active proposal_cooldown
// - final_license is an open license, by SPDX id: CC0-1.0, Unlicense, 0BSD,
//   MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause or ISC (ErrFinalLicenseNotOpen,
//   1158). Compiled constant (x/common IsOpenCodeLicense), not a param:
//   revealed code ends up public domain or permissively licensed, in line
//   with the chain's open-content commitment (docs/content-license.md).
//   Copyleft is excluded. initial_license stays free text.
// - Bond (bond_rate * total_valuation) deducted and locked
message MsgPropose {
  string contributor = 1;
  string project_name = 2;
  string description = 3;
  string total_valuation = 4 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  repeated TrancheDef tranches = 5;
  string initial_license = 6;
  string final_license = 7;
}

message TrancheDef {
  string name = 1;
  string description = 2;
  repeated string components = 3;
  // DREAM that must be staked to back this tranche; also the mint amount on payout
  string stake_threshold = 4 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string preview_uri = 5;
}

// Operations Committee member initiates approval; routed as Commons Council proposal.
// The council votes to approve — prevents single-member collusion with contributors.
// Accept-or-reject only (no term modification by committee or council).
message MsgApprove {
  string authority = 1;            // Commons Council policy_address (executed via x/commons proposal)
  string proposer = 2;            // Operations Committee member who initiated the proposal
  uint64 contribution_id = 3;
}

// Operations Committee member initiates rejection; routed as Commons Council proposal.
// Contributor may re-propose after proposal_cooldown_epochs.
message MsgReject {
  string authority = 1;            // Commons Council policy_address (executed via x/commons proposal)
  string proposer = 2;            // Operations Committee member who initiated the proposal
  uint64 contribution_id = 3;
  string reason = 4;
}

// Any active member stakes DREAM toward a tranche to show conviction.
// Staked DREAM is temporarily locked and returned after verification — it is NOT payment.
// The contributor is paid via freshly minted DREAM on tranche verification.
// Validation:
// - Staker must be an active member at TRUST_LEVEL_PROVISIONAL or above
//   (ErrInsufficientTrustLevel)
// - Staker must NOT be the contribution's contributor (prevents self-staking loop)
// - Amount must be >= min_stake_amount (prevents dust stake griefing), except a
//   stake that exactly fills the tranche (only reachable when min_stake_amount
//   was raised after earlier stakes)
// - The stake must not leave a remainder below min_stake_amount
//   (ErrStakeLeavesUnfillableRest, 1176): every tranche stays fillable, so a
//   staker cannot strand a contribution until its stake deadline cancels it
// - Total staked must not exceed stake_threshold (excess stakes rejected)
message MsgStake {
  string staker = 1;
  uint64 contribution_id = 2;
  uint32 tranche_id = 3;
  string amount = 4 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
}

// Withdraw a stake (only allowed while the tranche is STAKING; see Withdrawal Rules)
message MsgWithdraw {
  string staker = 1;
  uint64 stake_id = 2;
}

// Contributor reveals the code for a backed tranche. code_uri and commit_hash
// are required (ErrEmptyReveal, 1174); docs_uri is optional.
message MsgReveal {
  string contributor = 1;
  uint64 contribution_id = 2;
  uint32 tranche_id = 3;
  string code_uri = 4;
  string docs_uri = 5;
  string commit_hash = 6;
}

// Staker votes on whether revealed code matches promises.
// Voter must NOT be the contribution's contributor (prevents self-verification).
message MsgVerify {
  string voter = 1;
  uint64 contribution_id = 2;
  uint32 tranche_id = 3;
  bool value_confirmed = 4;
  uint32 quality_rating = 5;       // 1-5
  string comments = 6;
}

// Contributor cancels their own contribution (only if no tranche is BACKED or beyond).
// Governance, the Commons Council policy or the Commons Operations Committee
// policy (an executed committee proposal) can cancel any contribution at any
// time. An individual committee member cannot: a committee cancel releases
// the accumulated holdback, so one member could otherwise pay it out without
// the final tranche being delivered.
message MsgCancel {
  string authority = 1;            // contributor, gov, council policy or Ops Committee policy
  uint64 contribution_id = 2;
  string reason = 3;
}

// Dispute resolution routed as Commons Council proposal (same as approvals).
// Prevents a single committee member from unilaterally siding with a contributor.
message MsgResolveDispute {
  string authority = 1;            // Commons Council policy_address (executed via x/commons proposal)
  string proposer = 2;            // Operations Committee member who initiated the proposal
  uint64 contribution_id = 3;
  uint32 tranche_id = 4;
  DisputeVerdict verdict = 5;
  string reason = 6;              // required for IMPROVE/REJECT (ErrReasonRequired, 1173); feedback for contributor
}

enum DisputeVerdict {
  DISPUTE_VERDICT_UNSPECIFIED = 0; // proto default; rejected by message handler
  DISPUTE_VERDICT_ACCEPT = 1;     // code is acceptable; proceed to payout
  DISPUTE_VERDICT_IMPROVE = 2;    // code has merit but needs work; contributor may re-reveal
  DISPUTE_VERDICT_REJECT = 3;     // unacceptable or bad faith; hard fail
}
```

## Queries

```protobuf
service Query {
  // Single contribution by ID
  rpc Contribution(QueryContributionRequest) returns (QueryContributionResponse);

  // All contributions with pagination
  rpc Contributions(QueryContributionsRequest) returns (QueryContributionsResponse);

  // Contributions by contributor address
  rpc ContributionsByContributor(QueryContributionsByContributorRequest) returns (QueryContributionsByContributorResponse);

  // Contributions filtered by status
  rpc ContributionsByStatus(QueryContributionsByStatusRequest) returns (QueryContributionsByStatusResponse);

  // Single tranche detail (includes current vote tally)
  rpc Tranche(QueryTrancheRequest) returns (QueryTrancheResponse);

  // Verification tally for a tranche (aggregated totals without full vote list)
  rpc TrancheTally(QueryTrancheTallyRequest) returns (QueryTrancheTallyResponse);

  // All stakes for a tranche
  rpc TrancheStakes(QueryTrancheStakesRequest) returns (QueryTrancheStakesResponse);

  // Single stake by ID
  rpc StakeDetail(QueryStakeDetailRequest) returns (QueryStakeDetailResponse);

  // All stakes by a specific staker
  rpc StakesByStaker(QueryStakesByStakerRequest) returns (QueryStakesByStakerResponse);

  // All verification votes by a specific voter
  rpc VotesByVoter(QueryVotesByVoterRequest) returns (QueryVotesByVoterResponse);

  // Module params
  rpc Params(QueryParamsRequest) returns (QueryParamsResponse);
}
```

## Keeper Interface

```go
type Keeper interface {
    // Contribution management
    ProposeContribution(ctx context.Context, contributor sdk.AccAddress, msg *MsgPropose) (uint64, error)
    // Approve sets status → IN_PROGRESS, tranche 0 → STAKING, records approved_by
    ApproveContribution(ctx context.Context, councilID uint64, proposer sdk.AccAddress, contributionID uint64) error
    RejectContribution(ctx context.Context, councilID uint64, proposer sdk.AccAddress, contributionID uint64, reason string) error
    CancelContribution(ctx context.Context, authority sdk.AccAddress, contributionID uint64, reason string) error
    GetContribution(ctx context.Context, contributionID uint64) (Contribution, error)

    // Staking (enforces: staker != contributor, amount >= min_stake, no over-staking)
    StakeTranche(ctx context.Context, staker sdk.AccAddress, contributionID uint64, trancheID uint32, amount math.Int) (uint64, error)
    WithdrawStake(ctx context.Context, staker sdk.AccAddress, stakeID uint64) error

    // Reveal
    RevealTranche(ctx context.Context, contributor sdk.AccAddress, contributionID uint64, trancheID uint32, codeURI, docsURI, commitHash string) error

    // Verification (enforces: voter != contributor)
    SubmitVerificationVote(ctx context.Context, voter sdk.AccAddress, contributionID uint64, trancheID uint32, vote VerificationVote) error
    TallyVerificationVotes(ctx context.Context, contributionID uint64, trancheID uint32) (bool, error)
    ConfirmTrancheValue(ctx context.Context, contributionID uint64, trancheID uint32) error

    // Dispute resolution (executed via council proposal)
    // Verdict: ACCEPT (payout), IMPROVE (re-reveal + clear votes), REJECT (hard fail)
    // IMPROVE: deletes all verification votes for the tranche, resets to BACKED with new reveal_deadline
    ResolveDispute(ctx context.Context, councilID uint64, proposer sdk.AccAddress, contributionID uint64, trancheID uint32, verdict DisputeVerdict, reason string) error

    // Transition
    TransitionToProject(ctx context.Context, contributionID uint64) (uint64, error)

    // Holdback release is not a separate entry point: completeContribution
    // (reached from the EndBlocker's confirmTranche when the last tranche is
    // verified) mints the holdback, returns the bond and creates the project.

    // EndBlocker
    ProcessDeadlines(ctx context.Context) error
}
```

## Lifecycle Flow

### Complete Flow Diagram

```
┌─────────────────────────────────────────────────────────────────────────┐
│                    PROGRESSIVE REVEAL LIFECYCLE                         │
└─────────────────────────────────────────────────────────────────────────┘

PHASE 1: PROPOSAL
┌─────────────────────────────────┐
│ Member proposes contribution     │
│ - Must be ESTABLISHED or higher │
│ - Project name/description      │
│ - Total valuation               │
│   (≤ max_total_valuation)       │
│ - Tranche breakdown             │
│ - License terms                 │
│ - Bond auto-locked (10% of val) │
└──────────────┬──────────────────┘
               │
               ▼
┌─────────────────────────────────┐
│ Commons Council votes           │
│ (initiated by Ops Committee)    │
│ - Evaluate valuation            │
│ - Review tranche structure      │
│ - Council votes to accept/reject│
│ - If rejected, contributor may  │
│   re-propose after cooldown     │
│   (proposal_cooldown_epochs) │
│ - Bond returned on rejection    │
└──────────────┬──────────────────┘
               │
          ┌────┴────┐
          │         │
       Approved  Rejected
          │         │
          │         ▼
          │    ┌─────────────┐
          │    │ Bond returned│
          │    │ Status set   │
          │    │ CANCELLED    │
          │    │ Cooldown set │
          │    └─────────────┘
          │
          ▼
┌─────────────────────────────────┐
│ Contribution → IN_PROGRESS      │
│ Tranche 0 → STAKING             │
│ (subsequent tranches stay LOCKED)│
└──────────────┬──────────────────┘
               │
               ▼
PHASE 2: STAKING (per tranche, sequential)
┌─────────────────────────────────┐
│ Tranche N opens for staking     │
│                                 │
│ Community stakes DREAM to show  │
│ conviction (returned after      │
│ verification — not payment):    │
│ - Contributor CANNOT stake to  │
│   own contribution              │
│ - Min stake: min_stake_amount │
│ - Lock DREAM in module account  │
│ - Stake weight = amount         │
│ - Rejects excess (no overstake)│
│ - Can withdraw while STAKING    │
│   (not once BACKED)             │
│                                 │
│ Deadline: 60 epochs (~2 months) │
└──────────────┬──────────────────┘
               │
          ┌────┴────┐
          │         │
          ▼         ▼
      Backed    Not Backed (EndBlocker)
          │         │
          │         ▼
          │    ┌─────────────┐
          │    │ Stakes      │
          │    │ returned     │
          │    │ Tranche →    │
          │    │ CANCELLED    │
          │    │ Remaining    │
          │    │ tranches     │
          │    │ also cancel  │
          │    └─────────────┘
          │
          ▼
PHASE 3: REVEAL
┌─────────────────────────────────┐
│ Contributor reveals code        │
│ - Upload to IPFS or hosted repo │
│ - Submit code URI               │
│ - Submit docs URI               │
│ - Include commit hash           │
│                                 │
│ Deadline: 14 epochs (~2 weeks)  │
└──────────────┬──────────────────┘
               │
          ┌────┴────┐
          │         │
          ▼         ▼
     Revealed   Not Revealed (EndBlocker)
          │         │
          │         ▼
          │    ┌──────────────────┐
          │    │ Stakes returned  │
          │    │ Bond slashed      │
          │    │ (burned)          │
          │    │ Contributor loses │
          │    │ reputation        │
          │    │ Tranche → FAILED  │
          │    └──────────────────┘
          │
          ▼
PHASE 4: VERIFICATION
┌─────────────────────────────────┐
│ Stakers verify value           │
│                                 │
│ Only stakers for this tranche  │
│ may vote (skin in the game):    │
│ - Contributor CANNOT vote on    │
│   own contribution              │
│ - Review revealed code          │
│ - Vote: value confirmed? (Y/N) │
│ - Rate quality (1-5)            │
│ - Provide comments              │
│                                 │
│ Vote weight = stake amount     │
│ Withdrawals blocked during this │
│ period to preserve vote weights │
│                                 │
│ Period: 14 epochs (~2 weeks)    │
└──────────────┬──────────────────┘
               │
               ▼
┌─────────────────────────────────┐
│ Tally (EndBlocker at deadline)  │
│                                 │
│ Pass if:                        │
│ - ≥ 60% stake-weighted YES     │
│ - ≥ effective_min_votes (scaled │
│   by tranche valuation)         │
│                                 │
│ If min_votes not met:           │
│ - Extend by verification_period │
│ - Max 3 extensions              │
└──────────────┬──────────────────┘
               │
          ┌────┴────┐
          │         │
          ▼         ▼
     Confirmed   Disputed
          │         │
          │         ▼
          │    ┌──────────────────────┐
          │    │ Tranche → DISPUTED    │
          │    │ Routed to Commons     │
          │    │ Council for vote      │
          │    │ (initiated by Ops     │
          │    │  Committee member)    │
          │    │                       │
          │    │ Council has           │
          │    │ dispute_resolution    │
          │    │ _epochs to decide     │
          │    │                       │
          │    │ Verdict:              │
          │    │ ├─ ACCEPT: proceed    │
          │    │ │  to payout          │
          │    │ ├─ IMPROVE: back to   │
          │    │ │  BACKED for re-     │
          │    │ │  reveal (no slash)  │
          │    │ └─ REJECT: FAILED,    │
          │    │    50% bond slashed,  │
          │    │    holdback burned,   │
          │    │    remaining tranches │
          │    │    cancelled          │
          │    │                       │
          │    │ Timeout → auto-REJECT │
          │    └──────────────────────┘
          │
          ▼
PHASE 5: PAYOUT (with holdback)
┌─────────────────────────────────┐
│ Tranche confirmed (VERIFIED)    │
│                                 │
│ - Mint DREAM to contributor     │
│   (amount = stake_threshold     │
│    minus holdback portion)      │
│ - Holdback (payout_holdback_rate│
│   e.g., 20%) retained in module │
│   account until ALL tranches    │
│   complete                      │
│ - Return stakes to stakers    │
│ - Grant reputation to           │
│   contributor (scaled by avg    │
│   quality rating)               │
│ - Unlock next tranche for       │
│   staking                       │
│ - Emit EventTrancheVerified     │
└──────────────┬──────────────────┘
               │
               ▼
        [Repeat for each tranche]
               │
               ▼
PHASE 6: TRANSITION
┌─────────────────────────────────┐
│ All tranches verified           │
│                                 │
│ - Code fully under final_license│
│ - Release all holdback DREAM    │
│   to contributor                │
│ - Return contributor bond       │
│ - Create community x/rep Project│
│   - council = "commons" (the    │
│     Commons Council approves    │
│     every contribution)         │
│   - creator = contributor       │
│   - category = from contribution│
│   - budget = 0 (starts fresh)   │
│   - owned by the community, NOT │
│     the contributor             │
│ - Future work via standard      │
│   initiative system; anyone can │
│   propose initiatives           │
│ - Contributor has no special    │
│   privileges on the project     │
│ - Status → COMPLETED            │
└─────────────────────────────────┘
```

## EndBlocker

The EndBlocker runs every block and enforces all deadline-based transitions. It does not scan every `IN_PROGRESS` contribution: a deadline index keyed `(next_deadline, contribution_id)` holds each IN_PROGRESS contribution under its earliest pending deadline (STAKING → `stake_deadline`, BACKED → `reveal_deadline`, REVEALED → `verification_deadline`, DISPUTED → `verification_deadline + dispute_resolution_epochs`). Every keeper write of a contribution re-indexes it, `InitGenesis` rebuilds the index (it is not exported), and the EndBlocker walks only entries with `next_deadline <= height`, at most 100 contributions per block (the rest carry over). A DISPUTED entry uses the `dispute_resolution_epochs` value from its last save; a lowered value takes effect for that tranche at its next save.

**Atomicity.** Each due contribution is processed in its own `CacheContext` and committed only if every step succeeds. A failed step leaves the contribution exactly as it was, logs, emits `contribution_deadline_failed` (`error`, `transient`, `failures`, `retry_at`) and parks its deadline-index entry at a later height, behind every deadline due before then, so failing entries can never fill the 100-per-block window and starve later deadlines (REV-104); the entry is never dropped, so an IN_PROGRESS contribution always has a scheduled retry. Which height depends on the error. A **transient** x/rep refusal, one that clears with time (`transientDeadlineErrors`: today `ErrDreamMintCapExceeded`, the chain-wide `max_dream_mint_per_epoch` that a busy epoch of season retro payouts or initiative completions exhausts), is not counted and the entry is retried at the first block of the next x/rep epoch (`RepKeeper.NextEpochStartHeight`; `height + 10,000` when x/rep has no epochs), where the budget renews: a verified tranche's payout or a completion's holdback is only deferred, never lost (REV-201). This matters because after a tranche's deadline no tx can touch it (`MsgVerify`, `MsgStake`, `MsgReveal` refuse at their deadline, REV-103; the contributor cannot cancel past BACKED), so the EndBlocker is the only path left. A **real** failure (a store or decode error) is retried 100 blocks later (`deadlineRetryBlocks`) and counted (`DeadlineFailures`, transient state, not exported): at the third consecutive one (`maxDeadlineFailures`) the contribution is **poisoned**: `contribution_deadline_poisoned` is emitted once, the count saturates and the entry is retried once per x/rep epoch, so a deterministically failing contribution costs one discarded cache-context step per epoch instead of one per block, yet recovers by itself once the fault is gone (a chain upgrade fixing a bug needs no re-index; a reset's `InitGenesis` rebuilds the index anyway). Any save of the contribution (a tx on it, the zeroing hook, a successful step, a write that leaves IN_PROGRESS) clears the count (REV-202), so "three consecutive" never mixes old and new failures and the counter cannot leak for finished contributions. The remaining recovery path for a poisoned contribution that a human wants closed is the council or committee `MsgCancel`, which returns stakes and bond. The EndBlocker never returns an error. Within a step the stake returns run before the payout mint. A lock that x/rep reports as already gone (`ErrInsufficientStake` / `ErrMemberNotFound`: the staker or contributor was zeroed, and `ZeroMember` already burned the staked DREAM) is treated as settled: the stake record is deleted, the bond counts as released, nothing is burned for it, and a `reveal_lock_gone` event is emitted. So a zeroed staker can never make the payout repeat, and a zeroed contributor can never strand the stakers' DREAM on a disputed tranche. This tolerance is only the fallback: it is safe while the zeroing stands, but once an overturned zeroing re-mints the member's burn as liquid DREAM and the member locks DREAM elsewhere, the same unlock would succeed and release that unrelated lock. The zeroing hook therefore leaves nothing for it to find (see "Zeroed members" below).

**Zeroed members (`ZeroingHook.AfterMemberZeroed`, registered with x/rep).** x/rep burns a zeroed member's whole balance, locked DREAM included, so reveal drops every lock record it holds for the member's addresses (REV-101, REV-102):

- Every stake of the member goes, without an unlock. On a STAKING tranche it also leaves `dream_staked`, so DREAM that no longer exists cannot back the tranche; on a BACKED, REVEALED or DISPUTED tranche `dream_staked` keeps its weight (pulling it out would change a tally in flight), and a vote already cast keeps its recorded `stake_weight`. The member can no longer vote on that tranche (no stake).
- The member's own PROPOSED and IN_PROGRESS contributions are cancelled, each in its own cache context: stakes on open tranches are returned to the other stakers, the bond is treated as burned (not unlocked), the unpaid holdback is forfeited (it was never minted), non-verified tranches are cancelled with their votes, and `contribution_cancelled` is emitted with `reason = contributor zeroed`. An approved contribution therefore stops minting tranche payouts to the zeroed account. A contribution that cannot be unwound (another staker's unlock fails) is logged and left for the council's `MsgCancel`.
- `MsgReject` settles the bond through the same "lock already gone" tolerance, so the council can still reject a zeroed contributor's PROPOSED contribution the hook missed. The holdback mint at completion is part of the same step, so a refused holdback mint is retried rather than dropped.

Per tranche:

```go
func (k Keeper) ProcessDeadlines(ctx context.Context) error {
    // For each IN_PROGRESS contribution:
    //   For each tranche:
    //     1. STAKING + past stake_deadline → cancel tranche + all subsequent tranches,
    //        return all stakes, cancel contribution (partial completion not supported).
    //        Holdback: burn any accumulated holdback (contribution did not complete).
    //     2. BACKED + past reveal_deadline → fail tranche, return stakes,
    //        slash remaining bond (full), burn accumulated holdback, deduct reputation.
    //     3. REVEALED + past verification_deadline → auto-tally votes
    //        (using scaled min_verification_votes);
    //        if pass → confirm + payout (with holdback); if fail → mark DISPUTED
    //     4. DISPUTED + past dispute_resolution deadline → auto-REJECT
    //        (council missed window): return stakes first, then burn 50% of the
    //        remaining bond and release the rest, burn accumulated holdback,
    //        cancel remaining tranches.
    //   Verification votes are deleted when their tranche becomes terminal
    //   (VERIFIED after the quality average is taken, FAILED, CANCELLED);
    //   only the aggregate survives, on the tranche_verified event.
}
```

### Deadline summary

> **Unit note:** For historical reasons the deadline params retain the `*_epochs` suffix, but all four deadline fields and `proposal_cooldown_epochs` are stored and enforced as **block counts** (at ~5s/block, 1 day ≈ 17,280 blocks). See [Default Parameters](#default-parameters).

| Phase | Deadline param | Default (blocks) | Triggered by | On expiry |
|-------|---------------|-----------------|-------------|-----------|
| Staking | `stake_deadline_epochs` | `1_036_800` (~60 days / ~2 mo) | Tranche enters STAKING | Cancel tranche, return stakes, burn holdback |
| Reveal | `reveal_deadline_epochs` | `241_920` (~14 days / ~2 wk) | Tranche enters BACKED | Fail tranche, return stakes, slash all remaining bond, burn holdback |
| Verification | `verification_period_epochs` | `241_920` (~14 days / ~2 wk) | Tranche enters REVEALED | Auto-tally; pass or dispute |
| Dispute | `dispute_resolution_epochs` | `518_400` (~30 days / ~1 mo) | Tranche enters DISPUTED | Auto-REJECT: slash 50% of remaining bond, burn holdback, cancel remaining tranches |

A deadline is exclusive for the action it bounds: from the deadline height on, `MsgStake` (stake deadline), `MsgReveal` (reveal deadline) and `MsgVerify` (verification deadline) are refused with `ErrDeadlinePassed` (1177), even if the EndBlocker has not yet processed the tranche (transactions run before the EndBlocker in the deadline block, and a backlog can delay it further). A late reveal therefore cannot escape the reveal-timeout slash (REV-103).

## Withdrawal Rules

Stake withdrawal is allowed only while the tranche is STAKING:

| Tranche status | Withdrawal allowed? | Notes |
|---------------|-------------------|-------|
| STAKING | Yes | Freely withdraw at any time |
| BACKED | **No** | Stakes stay committed until the reveal or the reveal deadline. `MsgStake` never overfills a tranche, so any withdrawal would drop it below threshold and re-arm a stake deadline that has usually already passed: the next EndBlock would then cancel the contribution as a stake timeout, returning the bond instead of slashing it (a contributor's friend could launder a missed delivery) and burning every earlier tranche's holdback (a single staker could grief the contributor). |
| REVEALED | **No** | Verification in progress; vote weights must be stable |
| VERIFIED | N/A | Stakes auto-returned on payout |
| DISPUTED | **No** | Awaiting council resolution; an IMPROVE verdict returns the tranche to BACKED (still no withdrawal) |
| CANCELLED | N/A | Stakes auto-returned by EndBlocker |
| FAILED | N/A | Stakes auto-returned by EndBlocker |

## Contributor Bond

The contributor must lock a bond of `bond_rate * total_valuation` DREAM at proposal time. The `bond_remaining` field tracks the current unslashed balance. This bond:
- Is locked in the module account when `MsgPropose` is submitted (`bond_remaining = bond_amount`)
- Is returned in full when all tranches are verified (COMPLETED)
- Is returned if the council rejects the proposal
- Is **fully slashed** (all of `bond_remaining` burned) if the contributor fails to reveal after a tranche is backed
- Is **50% of `bond_remaining` slashed** (burned) if a dispute verdict is REJECT or the dispute times out. The contribution is cancelled in both cases, so the other 50% is returned to the contributor. ACCEPT and IMPROVE verdicts do not slash the bond.
- Is **returned** (`bond_remaining`) if the Operations Committee (its policy address, i.e. an executed committee proposal), the Commons Council or governance cancels the contribution (not contributor's fault)
- Is **returned** if a STAKING tranche's stake deadline passes (the community did not back it; the contributor is not at fault)
- Is returned (`bond_remaining`) if the contributor cancels before any tranche reaches BACKED

Slashes burn straight out of the contributor's lock through x/rep `BurnLockedDREAM` (release and burn in one step, so a failed burn never leaves the lock released); on a 50% slash the other half is then unlocked. A lock x/rep reports as gone (the contributor was zeroed, which already burned it) is treated as settled.

### Holdback fate

The `holdback_amount` accumulates as tranches are verified (`payout_holdback_rate` × `stake_threshold` per tranche). Its fate depends on how the contribution ends:

| Outcome | Holdback | Rationale |
|---------|----------|-----------|
| All tranches verified (COMPLETED) | **Returned** to contributor | Contributor delivered everything |
| Contributor fails to reveal | **Burned** | Contributor at fault |
| Dispute verdict: ACCEPT | **Preserved** (tranche proceeds to payout, adds to holdback) | Council accepted the code |
| Dispute verdict: IMPROVE | **Preserved** (no change; tranche returns to BACKED) | Code has merit; contributor may fix |
| Dispute verdict: REJECT | **Burned** | Contributor at fault |
| Dispute auto-timeout (council missed window) | **Burned** | Default protects stakers (auto-REJECT) |
| Contributor cancels (no tranche BACKED+) | N/A | No holdback exists yet |
| Committee cancels | **Returned** to contributor | Not contributor's fault |
| Stake deadline expires (tranche not backed) | **Burned** | Contributor couldn't attract conviction |

**Bond + holdback tracking example**: Contributor posts 5,000 DREAM bond. Tranche 0 (15,000) verified → paid 12,000 immediate, 3,000 holdback retained. Dispute on tranche 1 with REJECT verdict → 2,500 bond burned, the other 2,500 returned (`bond_remaining` = 0), 3,000 holdback burned (`holdback_amount` = 0). Remaining tranches cancelled. (Had the verdict been IMPROVE, no slash — tranche returns to BACKED for re-reveal.)

## Dispute Resolution

When verification fails (< 60% stake-weighted YES or < effective min votes after extension), the tranche enters `DISPUTED`:

1. **Automatic notification**: Event emitted alerting the Operations Committee and Commons Council
2. **Council votes**: An Operations Committee member initiates a `MsgResolveDispute` which is routed as a Commons Council proposal. The full council votes on the resolution, preventing any single member from colluding with the contributor.
3. **Resolution verdicts** (three-way):
   - **ACCEPT**: Code is acceptable. Tranche proceeds to payout (with holdback) as if verified. Council overrules the staker vote.
   - **IMPROVE**: Code has merit but needs work. Tranche returns to BACKED with a new `reveal_deadline`. Contributor may re-reveal improved code. No bond slash. No holdback burn. Stakes remain locked.
   - **REJECT**: Unacceptable or bad faith. Tranche marked FAILED. Stakes returned. **50% of `bond_remaining`** slashed (burned), the rest returned. Accumulated `holdback_amount` burned. Contributor loses reputation. All subsequent LOCKED tranches cancelled. Contribution → CANCELLED.
4. **Timeout**: If the council does not resolve within `dispute_resolution_epochs`, the dispute auto-resolves as **REJECT** (staker protection). 50% of `bond_remaining` is slashed. Accumulated `holdback_amount` burned. Remaining tranches cancelled.
5. **IMPROVE cycle**: After an IMPROVE verdict, the tranche transitions DISPUTED → BACKED → REVEALED → verification as normal. **All previous verification votes for the tranche are deleted** so the next round starts clean (prevents stale votes from non-participating voters corrupting the tally). There is no limit on IMPROVE cycles, but each cycle costs the contributor time and the council review bandwidth. The council may issue REJECT on subsequent disputes if progress is insufficient.

## Events

```protobuf
// Emitted when a new contribution is proposed
message EventContributionProposed {
  uint64 contribution_id = 1;
  string contributor = 2;
  string project_name = 3;
  string total_valuation = 4;
  string bond_amount = 5;
}

// Emitted when council approves a contribution
message EventContributionApproved {
  uint64 contribution_id = 1;
  string proposed_by = 2;          // Ops Committee member who initiated
}

// Emitted when council rejects a contribution
message EventContributionRejected {
  uint64 contribution_id = 1;
  string proposed_by = 2;          // Ops Committee member who initiated
  string reason = 3;
  int64 proposal_eligible_at = 4;
}

// Emitted when a contribution is cancelled
message EventContributionCancelled {
  uint64 contribution_id = 1;
  string cancelled_by = 2;
  string reason = 3;
}

// Emitted when all tranches are verified and project is created
message EventContributionCompleted {
  uint64 contribution_id = 1;
  uint64 project_id = 2;
}

// Emitted when a tranche reaches its stake threshold (community has shown conviction)
message EventTrancheBacked {
  uint64 contribution_id = 1;
  uint32 tranche_id = 2;
  string dream_staked = 3;
}

// Emitted when contributor submits code for a tranche
message EventTrancheRevealed {
  uint64 contribution_id = 1;
  uint32 tranche_id = 2;
  string code_uri = 3;
  string commit_hash = 4;
}

// Emitted when verification passes and payout is distributed
message EventTrancheVerified {
  uint64 contribution_id = 1;
  uint32 tranche_id = 2;
  string avg_quality_rating = 3;
  string dream_paid = 4;           // immediate payout (stake_threshold minus holdback)
  string holdback = 5;
  string reputation_granted = 6;
}

// Emitted when verification fails and tranche enters dispute
message EventTrancheDisputed {
  uint64 contribution_id = 1;
  uint32 tranche_id = 2;
  string yes_weight = 3;
  string no_weight = 4;
  uint32 vote_count = 5;
}

// Emitted when a tranche is cancelled (deadline expired)
message EventTrancheCancelled {
  uint64 contribution_id = 1;
  uint32 tranche_id = 2;
  string reason = 3;
}

// Emitted when a tranche fails (reveal missed or dispute lost)
message EventTrancheFailed {
  uint64 contribution_id = 1;
  uint32 tranche_id = 2;
  string bond_slashed = 3;
  string reason = 4;
}

// Emitted when a dispute is resolved by council vote
message EventDisputeResolved {
  uint64 contribution_id = 1;
  uint32 tranche_id = 2;
  DisputeVerdict verdict = 3;      // ACCEPT, IMPROVE, or REJECT
  string proposed_by = 4;          // Ops Committee member who initiated
  string reason = 5;
  string bond_slashed = 6;         // amount slashed (0 for ACCEPT/IMPROVE)
}

// Emitted when a member stakes DREAM toward a tranche
message EventStaked {
  uint64 stake_id = 1;
  string staker = 2;
  uint64 contribution_id = 3;
  uint32 tranche_id = 4;
  string amount = 5;
}

// Emitted when a member withdraws their stake
message EventWithdrawn {
  uint64 stake_id = 1;
  string staker = 2;
  string amount = 3;
}
```

## Default Parameters

Time-denominated deadlines are stored as block counts. Conversion assumes ~5s
block times (matching `x/season`'s `DefaultEpochBlocks`), so 1 day ≈ 17,280 blocks.

DREAM-denominated amounts are stored in micro-DREAM (udream); 1 DREAM = 1e6 udream.

```go
var DefaultParams = Params{
    StakeDeadlineEpochs:      1_036_800, // ~2 months (60 days at 5s blocks)
    RevealDeadlineEpochs:     241_920,   // ~2 weeks after backed
    VerificationPeriodEpochs: 241_920,   // ~2 weeks
    DisputeResolutionEpochs:  518_400,   // ~1 month for council

    VerificationThreshold: math.LegacyNewDecWithPrec(60, 2), // 60%
    MinVerificationVotes:  3,        // base minimum; effective = max(3, stake_threshold/5000 DREAM)

    MaxTranches:         10,
    MaxTrancheValuation: math.NewInt(50_000_000_000), // 50,000 DREAM
    MaxTotalValuation:   math.NewInt(50_000_000_000), // 50,000 DREAM cap per contribution

    BondRate: math.LegacyNewDecWithPrec(10, 2), // 10% of total valuation

    MinProposerTrustLevel: 2, // TRUST_LEVEL_ESTABLISHED

    MinStakeAmount:          math.NewInt(100_000_000),         // 100 DREAM minimum per stake
    PayoutHoldbackRate:       math.LegacyNewDecWithPrec(20, 2), // 20% held back per tranche
    ProposalCooldownEpochs: 241_920,                            // ~2 weeks after rejection
}
```

## Example: NFT Gallery Contribution

```go
// NOTE: With max_total_valuation = 50000, the tranche breakdown must sum to ≤ 50000.
var NFTGalleryContribution = Contribution{
    Contributor:    "sprkdrm1contributor...",
    ProjectName:    "NFT Gallery",
    Description:    "Comprehensive NFT gallery and collection management system",
    TotalValuation: math.NewInt(50000),
    BondAmount:     math.NewInt(5000),  // 10% of 50000
    BondRemaining:  math.NewInt(5000),  // no slashes yet
    InitialLicense: "Source Available",
    FinalLicense:   "Apache-2.0",
    CouncilID:      1,                  // Commons Council that approved
    HoldbackAmount: math.ZeroInt(),     // accumulates as tranches are verified
    Tranches: []RevealTranche{
        {
            ID:            0,
            Name:          "Foundation",
            Description:   "Core architecture, rendering engine, basic UI",
            Components:    []string{"viewer", "renderer", "metadata-parser", "basic-ui"},
            StakeThreshold: math.NewInt(15000),
            PreviewURI:    "ipfs://Qm.../foundation-demo",
            // Payout: 12000 immediate (80%), 3000 held back (20%)
        },
        {
            ID:            1,
            Name:          "Features",
            Description:   "Collection management, search, multi-chain support",
            Components:    []string{"collections", "search", "filters", "chain-adapters"},
            StakeThreshold: math.NewInt(20000),
            PreviewURI:    "ipfs://Qm.../features-demo",
            // Payout: 16000 immediate, 4000 held back
        },
        {
            ID:            2,
            Name:          "Polish",
            Description:   "Advanced UI, performance optimization, documentation",
            Components:    []string{"advanced-ui", "optimizations", "docs", "deployment"},
            StakeThreshold: math.NewInt(15000),
            PreviewURI:    "ipfs://Qm.../polish-demo",
            // Payout: 12000 immediate, 3000 held back
            // On completion: all 10000 holdback released + 5000 bond returned
        },
    },
    Status: ContributionStatus_InProgress,
}
```

## Genesis State

```protobuf
message GenesisState {
  Params params = 1;
  repeated Contribution contributions = 2;
  repeated RevealStake stakes = 3;
  repeated VerificationVote votes = 4;
  uint64 next_contribution_id = 5;
  uint64 next_stake_id = 6;
}
```

## Cross-Module Integration

### x/reveal → x/rep
```go
// Check membership and trust level
k.repKeeper.GetMember(ctx, address)              // verify active member
k.repKeeper.GetTrustLevel(ctx, address)           // verify sufficient trust

// Mint DREAM on tranche payout
k.repKeeper.MintDream(ctx, contributor, amount)

// Grant reputation on verified tranche (DREAM-scaled, quality-weighted, capped at 50)
k.repKeeper.AddReputation(ctx, contributor, tag, score)

// Deduct reputation on failed reveal / lost dispute
k.repKeeper.DeductReputation(ctx, contributor, tag, penalty)

// Create project on transition (council "commons"), in a cache context. A
// failure leaves transitioned_to_project = false and queues the contribution
// in ProjectTransitionQueue: the EndBlocker retries at most 5 per block, the
// n-th retry 100 x (n+1) blocks after the previous one, up to 10 attempts
// (then event contribution_project_transition_abandoned). Success sets
// project_id and emits contribution_project_transitioned. The queue is
// derived state: InitGenesis re-queues every COMPLETED contribution without
// a project.
k.repKeeper.CreateProject(ctx, project)
```

### x/reveal → x/commons
```go
// Verify Operations Committee membership (initiator must be on committee)
k.commonsKeeper.IsCommitteeMember(ctx, address, council, "operations")

// Route approvals, rejections, and dispute resolutions as Commons Council proposals
// The council votes to approve — prevents single-member collusion
k.commonsKeeper.CreateProposal(ctx, councilID, proposal)

// Verify council proposal passed before executing approval/rejection/dispute resolution
k.commonsKeeper.GetProposalResult(ctx, proposalID)
```

### x/reveal → x/bank
```go
// Lock/return DREAM stakes and bonds via module account
k.bankKeeper.SendCoinsFromAccountToModule(ctx, staker, "reveal", stakeCoins)
k.bankKeeper.SendCoinsFromModuleToAccount(ctx, "reveal", staker, stakeCoins)

// Burn slashed bond
k.bankKeeper.BurnCoins(ctx, "reveal", slashedCoins)
```

## Security Hardening

This section documents the attack vectors addressed by the spec and the mitigations applied.

### Self-Staking / Self-Verification Prevention

**Attack**: A contributor stakes to their own tranches via sybil accounts, then votes to verify their own code — effectively minting DREAM for free.

**Mitigation**: Contributors are explicitly barred from staking on or voting on their own contributions. Enforced at the message handler level (`MsgStake` and `MsgVerify` reject if `sender == contribution.contributor`). This is a hard rule — no governance override.

### Payout Holdback (Abandon-After-Profit Prevention)

**Attack**: With a 10% bond on 50,000 total valuation (5,000 bond), a contributor could complete tranche 0 (15,000 payout), pocket 10,000 net profit, then abandon remaining tranches and forfeit the bond.

**Mitigation**: `payout_holdback_rate` (default 20%) of each tranche payout is retained in the module account until **all** tranches are verified. On completion, the full holdback is released alongside the bond. On abandonment, the holdback is burned along with the bond — making early abandonment unprofitable.

**Example**: 50,000 total, 3 tranches. Tranche 0 pays 15,000 × 80% = 12,000 immediate + 3,000 held. After all 3 tranches: 10,000 holdback released + 5,000 bond returned. If contributor abandons after tranche 0: they received 12,000 but lose 5,000 bond + 3,000 holdback = net 4,000 (vs 15,000 with old spec).

### Council-Gated Approvals (Single-Member Collusion Prevention)

**Attack**: A single Operations Committee member colludes with a contributor — approving inflated valuations or resolving disputes in their favor.

**Mitigation**: All approvals, rejections, and dispute resolutions (ACCEPT/IMPROVE/REJECT) are routed as Commons Council proposals via the native `x/commons` `SubmitProposal`/`VoteProposal`/`ExecuteProposal` flow. The Operations Committee member *initiates* the proposal, but the full council votes on it. The `proposer` recorded on `MsgApprove` (as `approved_by`), `MsgReject` and `MsgResolveDispute` is checked: it must be a Commons Operations Committee member (`ErrInvalidProposer`, 1172). Under governance the proposer may be left empty, and the gov authority is recorded instead. This requires majority consensus for any action that moves DREAM or changes tranche state.

### Dust Stake Griefing Prevention

**Attack**: An attacker makes trivial (1 udream) stakes to gain voting rights, then votes NO to force disputes — griefing legitimate contributors with council review overhead.

**Mitigation**: `min_stake_amount` (default 100 DREAM) prevents trivially cheap voting rights. Combined with scaled `min_verification_votes`, larger tranches require proportionally more genuine engagement.

### Overstaking Protection

**Attack**: Stakes exceeding `stake_threshold` lock excess user DREAM until payout, creating unnecessary capital lockup.

**Mitigation**: `MsgStake` rejects any stake that would cause `dream_staked` to exceed `stake_threshold`. If the remaining capacity is less than the stake amount, the stake is rejected (not partially filled — to avoid surprise amounts).

### Valuation Cap

**Attack**: Contributor proposes an absurdly high valuation (e.g., 10 tranches × 50,000 = 500,000 DREAM) that could destabilize the DREAM economy if backed.

**Mitigation**: `max_total_valuation` (default 50,000 DREAM) caps the total valuation per contribution. This is independent of `max_tranche_valuation` — both must be satisfied.

### Committee Cancel Requires the Committee Policy

**Attack**: A committee cancel returns the bond and mints the accumulated holdback to the contributor. If any single Operations Committee member could cancel, a contributor plus one colluding member could collect 100% of the verified tranches, including the 20% holdback that exists to secure final delivery, without ever revealing the last tranche.

**Mitigation**: The non-contributor `MsgCancel` path accepts only governance, the Commons Council policy address, or the Commons Operations Committee policy address (`IsCouncilOrCommitteePolicy`): an executed proposal carrying the committee's decision-policy majority, never an individual member.

### Withdraw-from-BACKED Deadline Escape

**Attack**: Withdrawing from a BACKED tranche used to flip it back to STAKING while keeping its original, already-passed `stake_deadline`. The next EndBlock then cancelled the whole contribution as a stake timeout: the bond came back instead of the full slash and -20 reputation of a missed reveal, and every earlier tranche's holdback was burned.

**Mitigation**: Stakes on a BACKED tranche cannot be withdrawn (see Withdrawal Rules), so a BACKED tranche only ever leaves that state through a reveal or the reveal deadline.

### Non-Atomic Deadline Processing

**Attack**: A deadline step that failed half way (for example a zeroed staker's unlock failing after the payout mint) used to persist the partial writes and retry every block, re-minting the tranche payout each time and re-unlocking the other stakers' DREAM against their unrelated locks.

**Mitigation**: Per-contribution `CacheContext`, stake returns before the mint, and "lock already gone" treated as settled (see EndBlocker).

### Threat Model: Staker Verification

Stakes are returned on every outcome (verified, failed, cancelled), so stakers lose nothing by confirming bad code, and a contributor's sybil members can stake a tranche and vote 5/5 for it. Self-staking and self-voting are barred only for the contributor's own address (and its migration aliases). The check against a sybil verification is the council dispute, which needs a "no" vote, or a low turnout, to trigger. This is a known design limit: x/reveal relies on the invitation and trust-level gates of x/rep (staking needs an active member, proposing needs ESTABLISHED), the bond and the holdback, and on council review of the proposal itself (approval is a council vote that sets the valuation the payout is bounded by).

### Re-Proposal Spam Prevention

**Attack**: A rejected contributor immediately re-proposes the same content, wasting council review time.

**Mitigation**: `proposal_cooldown_epochs` (default `241_920` blocks, ~2 weeks at 5s/block) enforced per-contributor. After rejection, `proposal_eligible_at` (block height) is set on the contribution, and `MsgPropose` checks that the contributor has no active cooldown.

## Invariants

Run by `go test ./app -run TestInvariants` (x/crisis is not wired): `reveal/contribution-indexes`
(`ContributionsByStatus` and `ContributionsByContributor` agree with the `Contribution` map in both
directions) and `reveal/deadline-index` (`ContributionDeadlines` and `ContributionNextDeadline` are
the same set and every entry points at an `IN_PROGRESS` contribution). Registered in
`keeper/invariants.go`; `TestInvariantsRegistered` pins the module.
