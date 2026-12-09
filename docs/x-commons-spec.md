# Technical Specification: `x/commons`

## 1. Abstract

The `x/commons` module is the orchestrator of Spark Dream's **"Three Pillars"
governance**. It owns the council registry, the native proposal lifecycle
(submit → vote → execute), the per-policy permission system that scopes what
each council can do, the spending governor that meters council treasuries,
and the bootstrap pipeline that materialises the entire governance graph at
genesis. It also acts as the integration hub between governance and three
sibling modules: `x/futarchy` (elastic tenure via prediction markets),
`x/split` (automated revenue distribution to council policy addresses), and
`x/shield` (anonymous proposals and votes routed through ZK proofs).

Key principles:

- **Native proposal system**: purpose-built `Group` + `DecisionPolicy` +
  `Proposal` model owned end-to-end by this module. `x/commons` is the
  single source of truth for council identity, voting rules, and proposal
  state — no external proposal module is involved.
- **Three Pillars hierarchy**: at genesis, three top-level councils (Commons,
  Technical, Ecosystem) plus a Supervisory Board are wired together with a
  parent-child trust chain (`Gov → Council → Committee`). Cycles are
  detected and rejected. Each council/committee owns a deterministic
  policy address derived from its council ID.
- **Two policies per council**: a *standard* policy (normal voting) and an
  optional *veto* policy (cross-council kill switch). Each carries its own
  `DecisionPolicy` (threshold, voting period, min execution period) and its
  own `PolicyPermissions` (allowed message types).
- **Allowlist permissions**: a council can only execute message types
  explicitly listed in its `PolicyPermissions.allowed_messages`. Any
  message in a proposal whose type URL isn't on the list rejects with
  `ErrUnauthorized` at **submit time** (`MsgSubmitProposal` /
  `MsgSubmitAnonymousProposal`), so the proposal never enters the voting
  store. A duplicate check runs at execute time as defence-in-depth in
  case the policy's allowlist was narrowed via `MsgUpdatePolicyPermissions`
  while the proposal was in flight.
- **Authority validation per inner message**: when a proposal executes, every
  inner message has its declared `signer` field cross-checked against the
  policy address — closing the privilege-escalation gap where a malicious
  proposer might forge `authority: "x/gov"` on a message bound for a council.
- **Elastic tenure via futarchy hook**: when a confidence-vote market
  resolves, `Keeper.AfterMarketResolved` extends the council's term by 20%
  on YES, slashes it by 50% on NO, or no-ops on INVALID. Cap: a council
  cannot live more than two full terms past `now`.
- **Cumulative spending limit**: each policy's `MaxSpendPerEpoch` is enforced
  cumulatively per UTC day, not per transaction — multiple `MsgSpendFromCommons`
  in the same epoch sum together. Recurring-spend claims share the same
  `EpochSpending` bucket via the `SessionClaimHook` (PreCheck reads the
  same gates as `CheckSpendPreconditions`; PostCommit performs the bucket
  debit atomically with the bank send), so they cannot side-step the
  per-epoch ceiling.
- **Recurring spends (pull model, hosted in [x/session](x-session-spec.md))**:
  councils pre-approve a schedule via `MsgScheduleRecurringSpend` (wrapped
  in a proposal). Each elapsed period the **recipient** submits
  `MsgClaimRecurringSpend` to pull one disbursement. The four commons
  msg types (`Schedule` / `Claim` / `Cancel` / `Decline`) are thin
  wrappers over the unified [x/session](x-session-spec.md) grant
  registry — the schedule lives as a `RECURRING_PULL` grant whose
  granter is the council policy and whose grantee is the recipient.
  Term-expired councils auto-pause (claims reject with
  `ErrGroupExpired` via the `SessionClaimHook.PreCheck`); term
  renewal auto-resumes. Schedules can be cancelled via a follow-up
  council proposal (`MsgCancelRecurringSpend`) or declined
  unilaterally by the recipient (`MsgDeclineRecurringSpend`).
  Cancelled / declined schedules return `NotFound` from
  `QueryGetRecurringSpend` post-migration (the grant is deleted from
  session; audit trail is in the `grant_revoked` / `grant_declined`
  events).
- **Anonymous governance**: `MsgSubmitAnonymousProposal` is accepted only
  from the `x/shield` module account. The shield module's ZK proof attests to
  trust-tree membership; the commons handler skips the membership check but
  still enforces every other gate (term, allowed-messages).
- **Secret ballots**: a group's `ballot_mode` (OPEN by default, SECRET or
  PROPOSER_CHOICE) decides whether its proposals are voted openly or by
  secret ballot. A secret ballot snapshots the group's members' ZK keys into
  a voter tree when it opens; members vote with `MsgAnonymousVoteProposal`
  through x/shield, proven against that tree, once each; open votes are
  refused on it (§11.2).
- **Polls**: non-binding single-choice questions any member can put to their
  group for a chosen duration, voted openly or by secret ballot (§11.4).
- **Veto by policy version bump**: `MsgVetoGroupProposals` does not iterate
  proposals — it bumps the policy's `version`. Every proposal records the
  version at submit time; a mismatch closes it `VETOED` wherever it is next
  seen: votes are refused, the EndBlocker ends it `VETOED` at its voting
  deadline or execution deadline, and an execute attempt closes it `VETOED`
  instead of running (§6).

---

## 2. Dependencies

| Module | Purpose |
|---|---|
| `x/auth` | Address codec, module account resolution, account iteration during genesis to seed founding-member lookups |
| `x/bank` | Council treasury sends (`SpendFromCommons`, `ClaimRecurringSpend`), proposal-fee transfers from the proposer. The commons module account has no `Minter` or `Burner` permission: commons never creates SPARK, and its market subsidies come from SPARK already sent to the account |
| `x/gov` | Source of the immutable `authority` (gov module account) used as the chain's `--authority` for `MsgUpdateParams`, `MsgEmergencyCancelGovProposal`, etc.; concrete keeper accessed via the narrow `GovKeeper` interface for the emergency-cancel path |
| `x/upgrade` | `MsgForceUpgrade` calls `UpgradeKeeper.ScheduleUpgrade` |
| `x/staking`, `x/distribution` | Treasury staking (§7.2). Commons reads validators, delegations, unbonding entries and total bonded stake through the narrow `StakingKeeper` interface (wired post-depinject via `SetStakingKeeper`), and runs `MsgDelegate`, `MsgUndelegate`, `MsgBeginRedelegate` and `MsgWithdrawDelegatorReward` through the message router as the policy address. Unwired, every treasury staking message is refused |
| `x/futarchy` | `CreateMarketInternal` (initiated by commons for confidence-vote markets); commons registers as a `FutarchyHooks` consumer for elastic tenure on resolution. Injected directly via depinject |
| `x/split` | `SetShareByAddress` registers the policy address with the revenue split when a `Group` is created. Injected directly via depinject |
| `x/shield` | Anonymous proposal and vote routing — the `IsShieldCompatible` adapter advertises `MsgSubmit/AnonymousVoteProposal` to the shield router. No direct keeper dependency |
| `x/name` | *(optional)* Genesis bootstrap calls `ClaimName` and `SetPrimaryName` to reserve the founding members' canonical handles. Wired post-depinject via `SetNameKeeper`; missing keeper is logged and skipped |
| `x/rep` | *(reverse direction)* `x/rep` reads `IsCommitteeMember`, `IsCouncilAuthorized`, `IsGroupPolicyAddress`, `IsGroupPolicyMember`. `x/commons` does **not** import `x/rep` |

A small set of keepers (`gov`, the message router, `name`) are wired
post-depinject because they are constructed AFTER `depinject.Inject` runs
(or because optional-depinject would re-introduce a cycle). Those three
live in a shared `lateKeepers` pointer struct so that value-copies of
`Keeper` (in the msg server and EndBlocker) all see the late assignment.
`futarchy` and `split` are NOT in `lateKeepers` — they're direct depinject
fields on the `Keeper` struct, available from construction.

---

## 3. State Objects

### 3.1. Group

The single record describing a council or committee — identity, lineage,
funding share, lifecycle, and futarchy enablement.

```protobuf
message Group {
  string index = 1;                       // council/committee name (primary key)
  uint64 group_id = 2;                    // monotonically-increasing integer ID
  string policy_address = 3;              // standard policy (deterministic from group_id)
  string parent_policy_address = 4;       // governance parent (Gov for top-level councils)
  string electoral_policy_address = 5;    // optional: who can renew/replace members
  uint64 funding_weight = 6;              // share of x/split revenue (basis points or weight)
  string max_spend_per_epoch = 7;         // cosmossdk.io/math.Int — 0 = no cap
  int64 update_cooldown = 8;              // min seconds between MsgUpdateGroupConfig calls
  uint64 min_members = 9;
  uint64 max_members = 10;
  int64 term_duration = 11;               // seconds; future term length on renewal
  int64 current_term_expiration = 12;     // unix seconds; 0 = no expiry
  int64 activation_time = 13;             // unix seconds; 0 = active immediately
  int64 last_parent_update = 14;          // unix seconds; throttles parent meddling
  bool futarchy_enabled = 15;             // confidence-vote markets allowed?
  string veto_policy_address = 16;        // optional second policy for cross-council vetoes
  int64 last_config_update = 17;          // unix seconds of the parent's last MsgUpdateGroupConfig
  BallotMode ballot_mode = 18;            // OPEN (0 = UNSPECIFIED reads as OPEN) | SECRET | PROPOSER_CHOICE
}
```

`ballot_mode` decides how the group's proposals are voted (§11.2): `OPEN`
(the default) with `MsgVoteProposal`; `SECRET`, every proposal a secret
ballot; `PROPOSER_CHOICE`, the proposer sets `secret_ballot` per proposal.
It is set by `MsgRegisterGroup` and changed by `MsgUpdateGroupConfig`
(parent or gov). Polls ignore it: their creator chooses (§11.4).

`current_term_expiration == 0` means "no expiry" everywhere: submit,
execute, anonymous submit, renewal and the spend gates share one helper
(`isTermExpired`). `max_spend_per_epoch` of 0 (or unset) means "no cap"; only
x/gov may create or configure an uncapped group (§7). The cap is denominated
in the bond denom, so a capped group cannot move any other denom (an IBC asset
in its treasury) through `MsgSpendFromCommons` or a session claim.

Lifecycle states (computed, not stored):

| State | Condition |
|---|---|
| Shell (pre-launch) | `activation_time > 0 && now < activation_time` |
| Active | `now >= activation_time && now <= current_term_expiration` (or `current_term_expiration == 0`) |
| Expired (zombie) | `current_term_expiration > 0 && now > current_term_expiration` — loses spending power until parent calls `MsgRenewGroup` |

### 3.2. Member

A council/committee member, keyed by `(council_name, address)`.

```protobuf
message Member {
  string address = 1;
  string weight = 2;                     // string-encoded LegacyDec
  string metadata = 3;                   // optional; e.g. "Founder Tier 1"
  int64 added_at = 4;                    // unix seconds
}
```

Weights are positive `LegacyDec` strings; threshold tallies sum them as
decimals. A group created by `MsgRegisterGroup` may give its members any
positive weight, fractional included. The ten genesis governance bodies (§4)
are one member, one vote:

- **Weight 1.** Unless the signer is x/gov, a member added to (or renewed
  in) a genesis body gets weight `1`, or keeps the weight they already hold.
  That keeps the founder's genesis weight-3 seat on the Technical and
  Ecosystem Councils; only x/gov may give anyone else a weight above 1.
- **Golden share.** On the Technical and Ecosystem Councils the Commons
  Council policy holds a seat whose weight always equals the summed weight
  of every other member, recomputed after each membership change. The
  Commons Council therefore holds half of either council's votes however
  many members join, and nothing passes the 66% threshold without its yes.
  Its veto policy (49%) passes on the Commons seat alone. Only x/gov may
  remove the seat (`ErrGoldenShareSeat`); a weight given for it is ignored.
  The seat is recused from one kind of decision: how the council uses its
  Commons Supervisory Board seat (§6.2a).

The genesis bodies are a compiled list (`equalWeightGroups` in
`x/commons/keeper/member_weights.go`), changed only by a chain upgrade.

### 3.3. DecisionPolicy

Voting rules attached to a policy address. Stored separately from `Group`
because a single council has both a *standard* and a *veto* policy address,
each with its own voting rules.

```protobuf
message DecisionPolicy {
  string policy_type = 1;                // "percentage" or "threshold"
  string threshold = 2;                  // "0.51" for percentage; "3" for threshold
  int64 voting_period = 3;               // seconds the proposal stays open
  int64 min_execution_period = 4;        // seconds after acceptance before executable
}
```

`policy_type` is plain string, not an enum. Two values:

- `"percentage"` — `yes_weight / total_member_weight >= threshold` (with
  `threshold` parsed as `LegacyDec` in `[0,1]`).
- `"threshold"` — `yes_weight >= threshold` (with `threshold` parsed as a
  positive integer; the absolute weight required).

`min_execution_period` is what the test-params verifier reads to
distinguish testparams (1 s) from production builds (259200 s = 72 h).

Both periods are bounded by compiled constants
(`x/commons/keeper/decision_policy_bounds.go`): `voting_period` in
`(0, MaxVotingPeriodSeconds]` and `min_execution_period` in
`[0, MaxMinExecutionPeriodSeconds]`, both 90 days. The bounds apply on
`MsgRegisterGroup` and on both `MsgUpdateGroupConfig` paths (full policy
replacement and the in-place period update). They are the only ceiling since
the ZK-delay cap was removed (§10); they exist to stop a typo from parking a
body's proposals for years (COM-203), not as a security boundary. Changing
them is a chain upgrade.

### 3.4. PolicyPermissions

The allowlist of message type URLs a policy may execute.

```protobuf
message PolicyPermissions {
  string policy_address = 1;
  repeated string allowed_messages = 2;  // type URLs e.g. "/cosmos.bank.v1beta1.MsgSend"
}
```

Permissions are *additive on create*, *replaceable on update*, and
*deletable*. Every change increments the policy version (see §3.7).

The Commons Council and the Commons Operations Committee also hold the x/storage council messages (`MsgApproveOperator`, `MsgRemoveOperator`, `MsgApproveScanner`, `MsgRemoveScanner`, `MsgVoidCompletion`, `MsgUnflagRemoved`; `storagetypes.CouncilMsgTypeURLs`), added on a running chain by the x/commons v2 → v3 migration, which also gives the Operations Committee `MsgUpdateOperationalParams` for storage prices. Other bodies do not hold them: holding `MsgApproveOperator` or `MsgApproveScanner` is what lets a body hire storage operators and scanners ([x-storage-spec.md](x-storage-spec.md) §5).

### 3.5. Proposal, Vote, AnonVoteTally

```protobuf
message Proposal {
  uint64 id = 1;
  string council_name = 2;
  string policy_address = 3;             // standard or veto policy this proposal targets
  string proposer = 4;
  repeated google.protobuf.Any messages = 5;
  ProposalStatus status = 6;
  int64 submit_time = 7;
  int64 voting_deadline = 8;             // submit_time + DecisionPolicy.voting_period
  uint64 policy_version = 9;             // snapshot at submit; mismatch = VETOED (§6)
  string metadata = 10;
  int64 execution_time = 11;             // earliest execute; set when ACCEPTED
  string failed_reason = 12;             // populated on FAILED/VETOED/REJECTED
  bool secret_ballot = 13;               // voted only with MsgAnonymousVoteProposal (§11.2)
  bytes voter_root = 14;                 // root of the voter snapshot (secret ballots)
  uint64 ballot_member_count = 15;       // group member count at submit (secret ballots)
  string ballot_member_weight = 16;      // the members' equal weight at submit (secret ballots)
  ProposalResult result = 17;            // the vote as counted when voting closed (see below)
}

message ProposalResult {
  TallyResult tally = 1;                 // weight per option; recused votes left out
  string body_weight = 2;                // weight of the members entitled to vote
  string policy_type = 3;                // decision policy that applied
  string threshold = 4;
  bool strict_majority = 5;              // membership change: also needed > half of body_weight
  int64 decided_at = 6;                  // block time voting closed
}

message Vote {
  string voter = 1;
  VoteOption option = 2;                 // YES | NO | ABSTAIN | NO_WITH_VETO
  string metadata = 3;
  int64 submit_time = 4;
}

message AnonVoteTally {
  uint64 yes_count = 1;
  uint64 no_count = 2;
  uint64 abstain_count = 3;
  uint64 no_with_veto_count = 4;
}
```

**The result is frozen when voting closes.** A proposal's tally is counted
from its votes at the members' weights, and both move afterwards: members
leave or are replaced at a renewal, a golden-share seat is re-derived, the
decision policy is rewritten. A tally recounted later no longer says what
decided the proposal (a council renewed since reads as if nobody had voted).
So the transition out of `SUBMITTED` (the vote that meets the threshold, or
the EndBlocker at the voting deadline, whatever the outcome) writes
`result` from the same evaluation that decided the proposal
(`checkThreshold`), and nothing changes it afterwards. `GetProposal` and
`GetProposalVotes` report `result.tally` as the `tally` of a closed proposal.
The frozen tally counts what the decision counted, so the vote of a recused
member (§6.2a, §6.3) is not in it, although the vote itself stays listed.
`body_weight` is recorded under either policy type; for a secret ballot it
is the weight of the voter snapshot. A proposal that closed before results
were kept has no `result` and is still counted live.

**Messages a release removes (v5 → v6 migration).** A proposal stores its messages as they were submitted. When a release removes a message from the chain (`commontypes.RetiredMsgTypeURLs`), a proposal that carries it could not execute and its record would no longer marshal to JSON, which would fail the proposal queries and a genesis export. Proposals are a permanent record, so the upgrade keeps the proposal and takes only that message out of it (with a message that wraps it, `commontypes.CarriesRetiredMsg`); the `proposal_retired_messages_removed` event names what was removed. A proposal that was still open (SUBMITTED, or ACCEPTED and not executed) is closed FAILED, because the rest of it must not run alone; one that was voting keeps its count as it stood in `result`, like every other path out of SUBMITTED. A closed proposal keeps its status.

**Retired x/artifact moderation permissions (v6 → v7 migration).** x/artifact has no moderation any more ([x-artifact-spec.md](x-artifact-spec.md) §7.11). Its `MsgHideContent` and `MsgUnhideContent` are still defined, so that old transactions and stored proposals decode, but they have no handler. `MigrateV6ToV7` removes the two type URLs from every stored group allowlist, and the genesis bootstrap no longer grants them to the Commons Operations Committee. Stored proposals are left as they are: these messages are not in `RetiredMsgTypeURLs`, a proposal that carries one still marshals, and one that was still open fails at execution for lack of a handler.

**Artifact classes for every council and committee (v6 → v7 migration).** `ArtifactIssuerBodies` (the three councils and each one's Operations and Governance Committee) hold `ArtifactIssuerMsgs`: the x/artifact messages to create and run a class, issue and revoke its tokens and editions, and inscribe an image (`MsgInscribe`). The bootstrap seeds them on a new chain. On a running chain only the Commons Council and the Commons Operations Committee held them, without `MsgInscribe`; `MigrateV6ToV7` grants the missing ones to each body that exists, keeps an entry already there and touches no other body. The fees and deposits these messages cost are taken from the body's policy address by x/artifact and are not counted against `MaxSpendPerEpoch` ([x-artifact-spec.md](x-artifact-spec.md) §7.14).

A proposal invalidated by a policy change (it closes `VETOED` at its
deadline) also keeps the count at its deadline. Votes are refused from the
policy change on, so after a veto that is the vote as it stood. After a
renewal or config change it is counted against the members and policy that
change installed (a member rotated out counts for nothing, and
`policy_type`/`threshold` are the new ones): the policy change, not the
tally, decided such a proposal.

Status enum:

| Status | Meaning |
|---|---|
| `SUBMITTED` | Open for voting |
| `ACCEPTED` | Threshold met; awaiting execution after `execution_time` |
| `REJECTED` | Voting deadline passed without meeting threshold |
| `EXECUTED` | All inner messages ran successfully |
| `FAILED` | Execute found the proposal can never run (allowlist narrowed, unpack, signer or handler check failed); persisted, see §6.4 |
| `VETOED` | Policy version was bumped after submit (veto, config change, narrowed permissions, renewal); set by the EndBlocker at the voting or execution deadline, or by an earlier execute attempt |
| `EXPIRED` | Execution window closed without a successful execute (set by the EndBlocker) |

### 3.6. Category

Governance-curated content categories shared across modules (blog, forum,
collect):

```protobuf
message Category {
  uint64 category_id = 1;
  string title = 2;
  string description = 3;
  bool members_only_write = 4;
  bool admin_only_write = 5;
}
```

Created via `MsgCreateCategory` by gov, the Commons Council, or any single member
of the Commons Operations Committee (1-of-N, deliberately: a category is bounded by its
title and description lengths, carries no funds, and `MsgDeleteCategory` only removes an
empty one, so one member acting alone can do no lasting harm). Per-module restrictions (e.g. "blog category 1 is
read-only") layer on top.

### 3.7. RecurringSpend (migrated to x/session)

A council-approved disbursement schedule. The record is created when a
proposal carrying `MsgScheduleRecurringSpend` executes; each elapsed
period the recipient submits `MsgClaimRecurringSpend` to pull one
`amount_per_period` from the council's policy account.

**Storage migration (M5–M10):** schedules no longer live in a
commons-local `RecurringSpends` collection. They live in
[x/session](x-session-spec.md) as `RECURRING_PULL` grants, with the
council policy as the grant's `granter` and the recipient as the
`grantee`. The four `Msg*RecurringSpend` types stay as thin wrappers
so existing council `StandardPermissions` configs, the recipient CLI
(`tx commons claim-recurring-spend [id]`), and the
`MsgScheduleRecurringSpendResponse` shape are unchanged.

The migration deliberately introduces one semantic break: cancelled
and declined schedules return `NotFound` on
`QueryGetRecurringSpend(id)` because x/session deletes a grant on
Revoke / Decline rather than tombstoning it. The audit trail for
those terminal transitions lives in the `grant_revoked` /
`grant_declined` events (see §3.9 below). COMPLETED schedules ARE
retained and remain queryable.

The wire shape of the `RecurringSpend` proto is unchanged for
`MsgScheduleRecurringSpendResponse` and `QueryGetRecurringSpendResponse`;
field `created_via_proposal_id` is permanently zero post-migration
(the proto field is dead — see migration plan §6).

```protobuf
message RecurringSpend {
  uint64 id = 1;                           // session grant_id
  string authority = 2;                    // session grant.granter (council policy address)
  string recipient = 3;                    // session grant.grantee
  repeated cosmos.base.v1beta1.Coin amount_per_period = 4;  // exactly 1 coin post-M11 (D1.a)
  int64 period_seconds = 5;                // >= session.params.min_recurring_period_seconds
  int64 start_time = 6;                    // unix seconds
  int64 end_time = 7;                      // <= start_time + session.params.max_recurring_duration_seconds
  int64 last_claim_advance = 8;            // schedule's logical clock
  uint64 claims_made = 9;
  RecurringSpendStatus status = 10;        // ACTIVE | COMPLETED (CANCELED/DECLINED return NotFound)
  uint64 created_via_proposal_id = 11;     // dead field — always 0 post-migration
  string note = 12;                        // capped at 256 chars
}
```

Lifecycle:

| Transition | Trigger | Visibility |
|---|---|---|
| `→ ACTIVE` | `MsgScheduleRecurringSpend` executes (council proposal) | Session emits `grant_created` with `source=module_bypass`, `caller_module=<commons module address>` |
| `ACTIVE → (deleted)` | `MsgCancelRecurringSpend` executes (same authority, another council proposal) | Session emits `grant_revoked`; subsequent `Query` returns NotFound |
| `ACTIVE → (deleted)` | `MsgDeclineRecurringSpend` (signer = recipient, direct tx) | Session emits `grant_declined`; subsequent `Query` returns NotFound |
| `ACTIVE → COMPLETED` | `MsgClaimRecurringSpend` advances `last_claim_advance` past `end_time - period_seconds` (final claim was disbursed) | Row retained; status flips to COMPLETED |

Notable design choices (post-migration):

- **Council policy gates apply via `SessionClaimHook`** (registered by
  `app.go` post-depinject). When session fires a claim/pull/oneshot
  whose granter is a registered council policy, `SessionClaimHook.PreCheck`
  runs `CheckSpendPreconditions` (activation + term + per-epoch CHECK)
  and `SessionClaimHook.PostCommit` runs the per-epoch DEBIT. The
  PreCheck/PostCommit split closes a double-debit window the legacy
  single-method check + debit would have left open on bank-send retry
  after `PAUSED_INSUFFICIENT_FUNDS`. See migration plan §3.2.
- **Term-pause** is still derived at claim time. The `SessionClaimHook`
  reuses the existing `CheckSpendPreconditions` semantics; a claim
  against a term-expired council rejects with `ErrGroupExpired`. On
  renewal the same code path passes again. No new persistent paused
  flag.
- **Logical clock**: `last_claim_advance` advances by exactly
  `period_seconds` per claim, anchored to the schedule, not block time.
  A recipient who skips can catch up by submitting multiple claim txs,
  each rate-limited independently against the council's
  `MaxSpendPerEpoch`.
- **First claim opens at `start_time + period_seconds`** — the council
  vote authorises payment after one period of work, not immediately.
- **Single-coin amounts** (D1.a). The wrapper rejects multi-coin
  `amount_per_period`; council pay channels needing multiple denoms
  must use multiple schedules.
- **Self-payment rejected**: `authority == recipient` is now refused
  with `ErrSelfDelegation` — a behavioral tightening from the
  pre-migration handler (§4 / §8 of migration plan).

### 3.8. Indexes and counters

| Collection | Key → Value | Purpose |
|---|---|---|
| `PolicyToName` | `policy_address → council_name` | Reverse lookup; used by every msg-server that authenticates a council action |
| `MarketToGroup` | `market_id → council_name` | Confidence-vote market linkage; consumed by `AfterMarketResolved` |
| `MarketTriggerQueue` | `(trigger_block, council_name)` | Future market triggers (currently unused beyond bootstrap scaffolding) |
| `ProposalsByCouncil` | `(council_name, proposal_id)` | Pagination index for `ListProposals` |
| `VetoPolicies` | `council_name → veto_policy_address` | Cross-council veto resolution |
| `PolicyVersion` | `policy_address → uint64` | Veto-by-bump invalidation token |
| `EpochSpending` | `(policy_address, epoch_day) → string(uspark)` | Cumulative `MsgSpendFromCommons` **and** council-policy RECURRING_PULL claims per UTC day, debited by `SessionClaimHook.PostCommit` |
| `ProposalVoterTrees` | `proposal_id → VoterTree` | A secret ballot's voter snapshot, deleted when voting closes (§11.2) |
| `Polls` | `poll_id → Poll` | Polls (§11.4) |
| `PollVotes` | `(poll_id, voter) → PollVote` | Open votes on polls |
| `PollsByCouncil` | `(council_name, poll_id)` | Pagination index for `ListPolls` |
| `OpenPollsByCouncil` | `(council_name, poll_id)` | Open polls only; the per-group and per-creator caps |
| `PollQueue` | `(due_time, poll_id)` | Deadline of an open poll, end of retention of a closed or cancelled one |
| `PollVoterTrees` | `poll_id → VoterTree` | A secret poll's voter snapshot, deleted when the poll closes |
| `PollOpenCounts` | `creator → PollOpenCount{creator, utc_day, count}` | Polls the creator opened on its current UTC day: the per-creator opening rate limit (§11.4); one record per creator, reset on a new day, never decremented |
| `TreasuryWindDowns` | `(due_time, policy_address) → heir` | Deleted groups whose staked treasury is still being unbonded and swept (§7.2) |
| `TreasuryStakers` | `policy_address` | Live groups that have delegated from their treasury: the addresses the stake cap and the x/gov tally read (§7.2) |
| `GovTallyRecords` | `gov_proposal_id → GovTallyRecord` | What each concluded x/gov proposal was measured against (§3.8b) |
| `ProposalSeq`, `CouncilSeq`, `CategorySeq`, `PollSeq` | sequences | Auto-increment ID generators (poll IDs start at 1) |

The pre-migration `RecurringSpends*` collections (`RecurringSpends`,
`RecurringSpendsByAuthority`, `RecurringSpendsByRecipient`,
`ActiveRecurringSpendCount`, `RecurringSpendSeq`) were deleted by
M10. Their equivalents live in
[x/session](x-session-spec.md): `Grants`, `GrantsByGranter`,
`GrantsByGrantee`, `ActiveGrantCountByType`, `GrantSeq`.

### 3.8a. Poll, PollVote, VoterTree

```protobuf
enum PollStatus {
  POLL_STATUS_UNSPECIFIED = 0;
  POLL_STATUS_OPEN = 1;                  // voting until the deadline
  POLL_STATUS_CLOSED = 2;                // deadline passed; tallies final
  POLL_STATUS_CANCELLED = 3;             // withdrawn by the creator before any vote
}

message Poll {
  uint64 id = 1;
  string council_name = 2;               // the group whose members vote
  string creator = 3;
  string question = 4;
  repeated string options = 5;
  bool secret_ballot = 6;                // voted with MsgAnonymousVotePoll against the snapshot
  int64 opened_at = 7;
  int64 deadline = 8;                    // unix time voting closes
  PollStatus status = 9;
  repeated uint64 tallies = 10;          // tallies[i] counts votes for options[i]
  bytes voter_root = 11;                 // root of the voter snapshot (secret polls)
  uint64 eligible_voters = 12;           // group size (open) or snapshot leaf count (secret)
  int64 closed_at = 13;                  // when it closed or was cancelled (0 while open)
}

message PollVote {
  uint64 poll_id = 1;
  string voter = 2;
  uint64 option = 3;                     // index into the poll's options
  int64 voted_at = 4;
}

// Voter snapshot of a secret ballot; the shape of x/rep's trust_tree query.
message VoterTree {
  bytes root = 1;
  uint32 depth = 2;                      // the shield circuit's tree depth (20)
  repeated VoterTreeLeaf leaves = 3;     // MiMC(zk_public_key, 0), member-address order
  uint64 member_count = 4;               // group member count, keyless members included
  string member_weight = 5;              // the members' equal weight
}

message VoterTreeLeaf {
  uint64 index = 1;
  bytes hash = 2;
}
```

### 3.8b. x/gov tally records

x/gov keeps a concluded proposal's messages and its final vote counts. It
does not keep what they were measured against: the stake bonded when voting
ended, the thresholds in force, or the params a parameter update replaced.
All three move afterwards, so without a record a client can only compare an
old proposal with today's chain: a unanimous vote reads as a falling turnout
as stake is bonded later, and a passed parameter update shows no change at
all, because the chain already holds its values.

The chain's x/gov tally ([app/gov_tally_record.go](../app/gov_tally_record.go),
wrapped around the treasury-excluding tally of §7.2) writes one
`GovTallyRecord` per proposal in the block that ends its voting period,
before any of the proposal's messages run:

| Field | Meaning |
|---|---|
| `proposal_id` | The x/gov proposal |
| `height` | The block the proposal was tallied in |
| `bonded_tokens` | Total bonded stake at the tally, the stake quorum is a share of. Includes group treasury stake, which has no voting power (§7.2) |
| `quorum`, `threshold`, `veto_threshold` | The x/gov tallying params in force; `threshold` is the expedited one for a proposal that concluded as expedited, the regular one for an expedited proposal that failed and was converted |
| `replaced_params` | One `ReplacedParams{message_index, previous}` per parameter update in the proposal |

`previous` is a message of the same type as the parameter update (the
module's `MsgUpdateParams`), carrying the same authority and the params the
module held just before the proposal could execute. A client compares it
with the proposal's own message field by field; executing it would put the
earlier params back. An update routed through x/guardian's `MsgExec` is
recorded under the index of the `MsgExec`, as the inner message's type, with
the inner message's authority (often empty: guardian sets it on execution);
to execute it, wrap it in a `MsgExec` again. The previous params are
recorded whether or not the proposal passes.

The previous params are read through the module's own `Query/Params`, found
by convention from the message's package (`<pkg>.MsgUpdateParams` →
`<pkg>.Query/Params`) and checked against the proto descriptors: the query's
`params` field must have the type the message carries. There is no list of
modules to maintain, and a new module is covered as it is added. A module
that departs from the convention is left out of `replaced_params`: today
`cosmos.consensus.v1.MsgUpdateParams`, whose block/evidence/validator/abci
params are top-level fields with no `params` message. A module whose Params
query fails or panics costs only its own entry; the rest of the record is
kept.

Rules:

- **Recording never decides a vote.** It runs after the tally, only when the
  tally succeeded, in its own cached context behind a recover. On any error
  or panic nothing is written, the failure is logged, and the tally's answer
  is returned as it would be without a record. The tally only counts (and
  deletes) votes, so the record still reads the stake, thresholds and params
  in place before it.
- **Fixed once the proposal concludes.** No message writes, changes or
  removes a record, and a concluded proposal's record never changes.
- **A converted expedited proposal keeps its second tally.** x/gov turns an
  expedited proposal that fails into a regular one and tallies it again at
  the regular deadline, against the regular threshold and the stake and
  params of that later block. The first tally decided nothing, so the
  regular tally replaces its record: an expedited tally writes through
  `SetGovTallyRecord`, which keeps the first record of a proposal, and a
  tally of a proposal that is not expedited (always its last) through
  `ReplaceGovTallyRecord`. Between the two deadlines the record is that of
  the expedited round.
- **Only the closing tally records.** x/gov also runs the tally to answer
  its `TallyResult` query while voting is open; a tally before the voting
  end time writes nothing.
- **No backfill.** A proposal tallied before the chain kept records has
  none (`Query/GovTallyRecord` answers `NotFound`); a client falls back to
  the state of the tally height where a node still holds it.

Records are never pruned: one small record per x/gov proposal, a few
kilobytes when it carries a parameter update.

### 3.9. Params

```protobuf
message Params {
  string proposal_fee = 1;  // e.g. "5000000uspark": min tx fee per MsgSubmitProposal
}
```

`proposal_fee` is owed once per fee-requiring `MsgSubmitProposal`, by
whichever of two paths the message takes (§6.1). A top-level one is floored
by the `ProposalFeeDecorator` ante decorator: the tx's `--fees` must cover
`proposal_fee` once per such message (N proposals in one tx need N times the
fee), and the fee goes to validators like any tx fee. A nested one (inside
an x/vault proposal, or a commons proposal executing as a policy) skips the
ante, so the handler transfers `proposal_fee` from the proposer to the fee
collector itself. `MsgRegisterGroup` signed by a council additionally
transfers `proposal_fee` from the signing policy to the commons module (a
registration fee). The recurring-spend params live on x/session.

---

## 4. Genesis Bootstrap

`Keeper.BootstrapGovernance` runs during `InitGenesis` and materialises the
Three Pillars graph from the build-tag-selected `genesis_vals_*.go` constants
(`mainnet`, `testnet`, `devnet`, `testparams`). It runs **only when the
genesis `group_map` is empty** (a fresh launch). An imported genesis that
carries groups is a restore: re-running the bootstrap would re-seat founders
removed since genesis and re-create permissions x/gov deleted, because the
import only adds rows.

Only the Commons Council holds `MsgRegisterGroup` among the bootstrap
allowlists (spec §7: gov or Commons Council). The Technical Council does not
hold `/cosmos.gov.v1.MsgUpdateParams`: its signer must be the gov authority,
which a council policy never is.

The chain ships **ten** governance bodies (`Group` records) post-bootstrap:

1. **Commons Council** (parent: gov) — top-level coordination, anonymous
   proposal target. Holds the golden-share seat on the Technical and
   Ecosystem Councils (§3.2).
2. **Technical Council** (parent: gov) — implementation/upgrades.
3. **Ecosystem Council** (parent: gov) — ecosystem programs.
4. **Commons Supervisory Board** (parent: gov) — meta-governance over
   commons committees. Its two members are the Technical and Ecosystem
   Council policies (absolute threshold 2); how they act is §6.2a.
5. **Technical Operations Committee** (parent: Technical Council). Its bootstrap permissions include x/service's `MsgResolveReport` and `MsgResolveReportByJury`: it is the controller of the chain's own infrastructure operators (the chain archivers). A controller answers a report through a proposal carrying the first and decides a reduced slash or a dissolution after a jury's verdict through one carrying the second; x/service takes both from the operator's own controller. It is also the controller of the x/storage operators and holds the operator side of that module's council messages (`MsgApproveOperator`, `MsgRemoveOperator`, `MsgVoidCompletion`) and its price message (`MsgUpdateOperationalParams`), which the same migration takes off the Commons Operations Committee's list; the scanner side stays with the Commons bodies. The Ecosystem Operations Committee holds the two x/service messages, and the Technical and Ecosystem Councils the second, as a controller's parent. The v4 → v5 migration (part of upgrade `forum-category-index`) adds them on a chain that started without them.
6. **Technical Governance Committee** (parent: Technical Council).
7. **Ecosystem Operations Committee** (parent: Ecosystem Council). Until x/commons v6 it held `MsgUpdateGroupConfig` and the Technical Operations Committee held `MsgVoteProposal`, two entries from the first bootstrap that neither could use: a committee's policy is a member of no group, so it has no vote to cast, and it is the parent of no group, so it has no config to change. The bootstrap no longer seeds them and the v6 migration takes them away (`UnusableGrants`). The two sibling committees now differ only in what they control: the Technical one holds the x/storage operator messages.
8. **Ecosystem Governance Committee** (parent: Ecosystem Council).
9. **Commons Operations Committee** (parent: Commons Council). It has no electoral delegation: the Commons Council elects it (`MsgUpdateGroupMembers` / `MsgRenewGroup` from the council policy), so a committee proposal can never add, remove or swap the committee's own members.
10. **Commons Governance Committee** (parent: Commons Supervisory Board; it is the Commons Council's electoral delegate). Besides `MsgUpdateGroupMembers`, its bootstrap permissions include x/rep's `MsgForceMigration` and `MsgCancelMigration`: it is the HR authority of the member key migration (council path), see docs/x-rep-spec.md "Member key migration". A `MsgForceMigration` proposal needs the strict majority of a membership change (§6.3).

Every body in this list except the Commons Supervisory Board also holds the x/artifact issuer messages (`ArtifactIssuerMsgs`, §3.5 "Artifact classes for every council and committee"): it can own an artifact class and inscribe an image, paying from its own policy address. For the Governance Committees, whose other permissions are membership only, this is the one thing they can do outside it.

Voting periods are not capped by x/rep's `zk_key_activation_delay`. An earlier cap refused a `voting_period` longer than the delay so a council window could not outlive the anonymous double-vote protection; it was removed (CMN-101) because secret ballots vote against a voter snapshot taken when the ballot opens (§11.2), so a key change during the window adds no voter, and the cap only refused the bootstrap's own windows on every network build (and blocked x/rep `MsgUpdateParams`).

The three councils (Commons, Technical, Ecosystem) and their Operations
Committees each carry x/rep's project management messages in their bootstrap
permissions: `MsgApproveProjectBudget`, `MsgCancelProject`,
`MsgCompleteProject` and `MsgSetProjectAdmins` (accepted from a policy only
for an ACTIVE project whose creator is no longer an active member;
docs/x-rep-spec.md "Project Admins"). The committees have always held the
first three; a council got the approval message with x/commons v5, and the
v6 migration (`ProjectManagementMsgs`, `ProjectManagementBodies`) gives every
one of the six bodies what it lacks. x/rep
resolves authority against the project's `council`, accepting that council's
or its Operations Committee's policy address (an executed proposal) or gov;
a single committee member may only approve a budget up to
`large_project_budget_threshold` directly, and may not cancel or complete a
project. See docs/x-rep-spec.md "Approving a Project Budget", "Cancelling a
Project" and "Completing a Project".

The keeper gate of another module is only half of a grant: a policy
address signs only through an executed proposal, and `MsgSubmitProposal`
refuses a message that is not in the policy's `AllowedMessages`. So every
message a keeper accepts from the Commons Council or Commons Operations
Committee policy (`IsCouncilOrCommitteePolicy`, `IsCouncilBodyPolicy`,
federation's `isCouncilPolicy`, service's `assertCommitteePolicy`) is on
that body's bootstrap allowlist: among others x/service
`MsgResolveReportByJury` (REDUCE / dissolve, SVC-201), x/federation
`MsgResumePeer`, `MsgRemovePeer` and `MsgSuspendPeer` (the §6.2
stranded-peer bundle, FED-203), `MsgModerateContent`,
`MsgRevokeIdentityLink`, and every module's `MsgUpdateOperationalParams`
(x/session included). `app/committee_allowlist_guard_test.go`
(`TestPolicyGatedMessagesAreAllowlisted`) boots the chain from its default
genesis and checks each gated message against the live
`PolicyPermissions` of the body its gate names; add a row there whenever a
keeper starts accepting a policy address.

Each top-level council additionally has a **veto policy address** — a
second policy on the same `Group` record, with its own `DecisionPolicy`
and `PolicyPermissions`. The veto policies are NOT separate `Group`
records, so they don't count toward the body total above; they're the
golden-share emergency channel attached to Commons / Technical /
Ecosystem councils.

For each `Group`, bootstrap runs a 10-step sequence in `createGroup`:

1. Allocate a `council_id` from `CouncilSeq`.
2. Derive a deterministic `policy_address` from `council_id` (so the address
   is reproducible across re-init for the same chain config).
3. Insert each member into `Members[(council_name, address)]`.
4. Insert the `DecisionPolicy` for the standard policy.
5. Initialise `PolicyVersion[policy_address] = 0`. (`MsgUpdatePolicyPermissions` and `MsgVetoGroupProposals` increment from there; submit-time snapshots and execute-time re-checks compare versions, so the initial value just has to be a reproducible starting point.)
6. Register `PolicyPermissions[policy_address]` from the bootstrap's
   `AllowedMessages`.
7. If `VetoMinExecution > 0`, derive a second `veto_policy_address` and
   register a separate `DecisionPolicy` + `PolicyPermissions` for it,
   stored in `VetoPolicies[council_name]`.
8. Call `splitKeeper.SetShareByAddress(policy_address, funding_weight)` if
   the split keeper is wired.
9. Store the `Group` keyed by name.
10. Insert the reverse index `PolicyToName[policy_address] = council_name`.

Per-environment value selection (testparams snippet):

| Constant | testparams | mainnet |
|---|---|---|
| `CommonsCouncilStandardMinExecution` | `1 * time.Second` | `72 * time.Hour` |
| `TechCouncilStandardMinExecution` | `1 * time.Second` | `72 * time.Hour` |
| `CommonsMembershipMinExecution` (Commons Governance Committee) | `1 * time.Second` | `168 * time.Hour` |
| `SupervisoryMinExecution` | `1 * time.Second` | `24 * time.Hour` |
| `WindowCouncil` (voting period) | `120 * time.Hour` | `120 * time.Hour` |
| `TermDuration5Months` | `12_960_000` (constant) | `12_960_000` |
| `TermDuration1Year` | `31_536_000` | `31_536_000` |

The voting windows and term durations are fixed across all builds; only the
*minimum execution period* differs, so the `verify_test_params` helper uses
that single field as the canary signal.

After the council graph, bootstrap optionally reserves canonical handles
(e.g. `alice` → alice's address) via `nameKeeper.ClaimName` so squatters
cannot snipe a founder's identity in the open registration window. A founding
member's `display_name` is membership metadata only; the name they show is
the one on their x/season profile (seeded in x/season genesis).

The `name`-keeper hook is best-effort: a missing `nameKeeper` (e.g. in
unit tests that don't wire it) is logged and skipped.

---

## 5. Authority Model

`x/commons` answers "who can do this?" via two helper functions.

### 5.1. `IsCouncilAuthorized(addr, council, committee)`

Returns true if `addr` is any of:

- The gov module account (`k.authority`).
- The named council's standard policy address.
- If `committee` is non-empty: the policy address of `<council>'s
  <committee>` (resolved via `resolveCommitteeName`).
- A direct member of the named committee (`IsCommitteeMember`).

This is the broad "authorized" check: passes for both committee members
*and* council policy addresses. Use when either is acceptable (e.g.
"Operations Committee or higher can update operational params").

Cross-council veto authorization is handled separately by `IsSiblingPolicy`
(used by `MsgVetoGroupProposals`); it is not part of `IsCouncilAuthorized`.

### 5.1a. `IsCouncilOrCommitteePolicy(addr, council, committee)`

Returns true for gov, the council's policy address, or the named
committee's policy address — never an individual member. This is **the
helper for value-moving, allowlist and clock-setting operations** in other
modules (operational params with dangerous values, dispute or appeal
resolution, budget moves): such an action must be an executed proposal of
the committee (or council), never one member's signature. x/name's
`MsgUpdateOperationalParams` and `MsgResolveDispute` use it.
`IsCouncilAuthorized` (§5.1) accepts a single member and is only for
low-stakes actions.

### 5.2. `IsCouncilPolicyOrGov(addr, council)`

Tighter: returns true *only* for gov or the council's standard/veto policy
address — never an individual member. Used where a passed council vote is
required, such as approving / rejecting an x/reveal contribution.

The auth-tightening migration in `9e0a679` switched several handlers from
`IsCouncilAuthorized` to `IsCouncilPolicyOrGov` so a single Operations
Committee member can no longer unilaterally approve actions that should
require a full council vote.

### 5.3. Cycle detection

`MsgRegisterGroup` and `MsgUpdateGroupConfig` both call
`Keeper.DetectCycle(child, parent)` before mutating state. The check walks
up the parent chain from the proposed parent, refusing the operation if it
encounters the child. This prevents the user from constructing a parent →
child → parent loop that would make the trust hierarchy unenforceable.

### 5.4. Signer cross-check on inner messages

`Keeper.validateMsgAuthority(sdkMsg, policyAddress)` runs on every inner
message during `ExecuteProposal`:

```
signers, _, err := k.cdc.GetMsgV1Signers(sdkMsg)
for each signer s:
    if s != policyAddress: REJECT
```

This closes the privilege-escalation gap where a malicious proposer might
embed a message claiming `authority: gov` inside a council proposal.
Whatever the signer field is named on the inner message
(`authority`, `voter`, `proposer`, `creator`, `staker`, `juror`, ...), the
check works uniformly because it pulls signers from the proto's
`cosmos.msg.v1.signer` option.

---

## 6. Native Proposal Lifecycle

```
SubmitProposal ───▶ SUBMITTED
       │
       ├── (early acceptance: threshold met during voting)
       │       │
       │       └──▶ ACCEPTED  (sets execution_time = block_time + min_execution_period)
       │
       ├── (voting deadline reached, EndBlocker)
       │       │
       │       ├── policy_version mismatch ──▶ VETOED
       │       ├── threshold met ──▶ ACCEPTED
       │       └── threshold not met ──▶ REJECTED
       │
       └── ExecuteProposal (anyone, after execution_time)
               │
               ├── policy_version mismatch     ──▶ VETOED (tx ok; see 6.4)
               ├── never runnable (allowlist,
               │   unpack, signer, handler)    ──▶ FAILED (tx ok; see 6.4)
               ├── inner-msg handler ok        ──▶ EXECUTED
               └── inner-msg handler error     ──▶ refused (tx error, stays ACCEPTED)

ACCEPTED ──(execution window of 14 days past execution_time closes, EndBlocker)──▶ EXPIRED
                                                    (VETOED on a policy_version mismatch)
```

### 6.1. Submit

`MsgSubmitProposal{proposer, policy_address, messages, metadata, secret_ballot}`:

1. Authenticate proposer is a member of the council that owns
   `policy_address` (lookup via `PolicyToName`), or a council veto policy
   proposing a pure veto for its council's seat (§6.2a).
2. Verify the council has not expired (`now <= current_term_expiration`).
3. The proposal fee (`Params.proposal_fee`, `x/commons/keeper/proposal_fee.go`) is owed once per fee-requiring proposal and collected by one of two paths that cannot both charge the same message:
   - **Top-level `MsgSubmitProposal`**: the `ProposalFeeDecorator` ante decorator (`x/commons/ante/group_policy.go`) requires the tx's `--fees` to cover the fee once per fee-requiring proposal in the tx (N proposals need N fees; `ErrInsufficientFee` otherwise, so the mempool turns unfunded spam away before any state is read). The fee is paid via the standard Cosmos SDK fee path (to validators), not transferred to `policy_address`, and like any tx fee it is kept when the submission fails. The decorator records what it floored as per-proposer *credits* on the tx context.
   - **Nested `MsgSubmitProposal`** (an inner message of an x/vault proposal, or of a commons proposal executing as a policy): the message never passes the ante. The handler finds no credit for its proposer and transfers the fee itself, from the proposer (the vault or policy address) to the fee collector (`ErrInsufficientProposalFee`, 1617, when it cannot pay; event `proposal_fee_charged`). Because baseapp discards a failed handler's writes, a refused submission costs this proposer nothing but gas. When the proposer is a **group policy** the fee is treasury spend, so it first passes `CheckSpendPreconditions` (activation, term, per-epoch cap) and debits the policy's `EpochSpending` bucket like a `MsgSpendFromCommons` (COM-202); a gate failure surfaces as `ErrInsufficientProposalFee`.
   - The handler consumes one credit per floored message, and the ante grants exactly one per floored message, so a top-level proposal is never charged twice. The x/vault inner-message denylist no longer refuses `MsgSubmitProposal`; x/session still forbids it in every allowlist (`ForbiddenAllowlistMsgs`, guard `x/session/types/nondelegable_guard_test.go`), so no commons message is session-delegable.
   `MsgVoteProposal` is **not** fee-gated (a vote costs only gas). Proposals whose every inner message is an emergency action (`MsgEmergencyCancelGovProposal`, `MsgVetoGroupProposals`) are exempt on both paths; a signaling proposal (no inner messages) pays. `MsgSubmitAnonymousProposal` pays no fee (the shield module pays gas); instead each council accepts at most `MaxAnonymousProposalsPerCouncilPerDay` (20) anonymous proposals per UTC day (`AnonProposalCount[(council, day)]`; the first proposal of a day drops every older day's counter for that council, whatever the gap, so the map holds one entry per council).
3a. A proposal carries at most 20 messages and 10,000 bytes of metadata.
4. For each inner message, check its type URL is in
   `PolicyPermissions[policy_address].allowed_messages`. A signaling proposal
   (no inner messages) is allowed but must carry non-empty `metadata`
   (`ErrInvalidRequest`, "signaling proposal requires non-empty metadata");
   `MsgSubmitAnonymousProposal` applies the same rule.
5. Snapshot `policy_version` at submit time — used later to detect a veto
   that bumped the version mid-flight.
6. Set `voting_deadline = now + DecisionPolicy.voting_period`.
6a. Decide the ballot from the group's `ballot_mode` (§11.2): a secret
    ballot snapshots the voters (`ErrSecretBallotUnavailable` when the
    members' weights differ or too few have a ZK key; `ErrBallotMode` when
    an OPEN group is asked for one). `MsgSubmitAnonymousProposal` applies
    the same rule.
7. Store `Proposal` (status `SUBMITTED`); index in `ProposalsByCouncil`.

### 6.2. Vote

`MsgVoteProposal{voter, proposal_id, option, metadata}`:

1. Proposal must be in `SUBMITTED` status and not a secret ballot
   (`ErrBallotMode`; a secret ballot takes only anonymous votes, §11.2).
2. Voter must be a current member of the council (re-checked on every vote
   so a removed member's pending vote stops counting), or a council veto
   policy casting its council's seat on a pure veto (§6.2a); the vote is
   then stored under the seat's address.
2a. The council's `policy_version` must still match the proposal's
    snapshot; a vote on an invalidated proposal is refused
    (`ErrInvalidRequest`), so it can never be accepted early. The
    EndBlocker closes it `VETOED` at its voting deadline.
    `MsgAnonymousVoteProposal` applies the same rule.
3. Store `Vote[(proposal_id, voter)]`.
4. Run `checkThreshold` — if it now passes, flip status to `ACCEPTED` and
   set `execution_time = block_time + min_execution_period`. This is the
   "early acceptance" path: a quorum is enough; you don't have to wait out
   the full voting window.

### 6.2a. Veto seats and board-seat recusal

A body whose members are councils decides through its members' own
proposals: a member that is a policy address has no key, so it proposes and
votes by executing `MsgSubmitProposal` / `MsgVoteProposal` from a proposal of
its own. The Commons Supervisory Board is such a body. Its members are the
Technical and Ecosystem Council standard policies, and genesis gives both
councils those two messages (`BoardSeatMsgs`) on their standard and veto
policies. (They were missing before; the board could not reach its threshold
of 2. The v2 -> v3 migration adds them on a running chain.)

**Veto seats** (`x/commons/keeper/veto_seat.go`). A council's standard
policy is slow by design: on mainnet a 3-day execution wait after the vote.
That suits the board's lasting powers (`MsgUpdateGroupMembers`,
`MsgDeleteGroup` on the Commons Governance Committee), but not its brake:
the committee executes 7 days after a proposal passes, and a veto that lands
later vetoes nothing. So on a board proposal whose every message is
`MsgVetoGroupProposals`, a member council's **veto policy** (0.49, no
execution wait) may propose it and cast the vote of its council's seat:

- the vote is stored under the council's standard policy address, the seat,
  and counted with the seat's weight (`vote_proposal` carries `voter` = the
  seat and `cast_by` = the veto policy);
- the veto policy casts a seat once; only the council's standard policy can
  change the vote afterwards;
- any other board proposal (and a signaling one) still needs the standard
  policy, to propose and to vote;
- the rule applies only in a body with no veto policy of its own (a council
  has one, and its members vote there directly).

A board veto therefore needs both councils' veto policies and then the
board's own `SupervisoryMinExecution` (1 day on mainnet): about a day, inside
the committee's 7.

**Board-seat recusal.** The Commons Council's golden-share seat is half the
votes of both member councils, and the board oversees the committee that
elects the Commons Council. If the seat counted here, the Commons Council
could block every board action through the standard policies and cast both
veto seats by itself, a veto over the committee that can replace it. So on a
council proposal (standard or veto policy) whose every message is one of
`BoardSeatMsgs`, the golden-share seat is recused: `checkThreshold` skips
its vote and leaves its weight out of the body. The council's own members
decide: 66% of them through the standard policy, 49% through the veto
policy. On every other proposal the golden share counts as before.

e2e: `test/commons/board_veto_test.sh`.

### 6.3. Threshold check (`checkThreshold`)

Two policy types, counting member votes only:

```
yesWeight    = sum(member_weight for each YES vote)
totalWeight  = sum(member_weight for each vote)

if policy_type == "percentage":
    groupWeight = sum(member_weight for every council member)
    accepted    = yesWeight / groupWeight >= threshold

if policy_type == "threshold":
    accepted = yesWeight >= threshold   // threshold parsed as integer
```

**Membership changes need a strict majority.** A proposal carrying
`MsgUpdateGroupMembers`, `MsgRenewGroup` or x/rep `MsgForceMigration` (a
COUNCIL-path migration moves the member's every seat with their identity) is
accepted only when
`2 * yesWeight > groupWeight` (of the proposing body's whole weight), on top
of its policy threshold. Under the committees' percentage 0.5 policy a single
member of a two-member committee passes ordinary proposals alone (by design,
see `genesis_bootstrap.go`), but cannot replace their peer with a second key
of their own, or pack a council the committee elects: that would capture the
body (or the council above it) in one vote.

**Project approvals: one per proposal, creator and admins recused.** Two rules apply to
`/sparkdream.rep.v1.MsgApproveProjectBudget`.

*At submission* (`MsgSubmitProposal` and `MsgSubmitAnonymousProposal`, the
only two paths that store a proposal; `checkProjectApprovalProposal`):

- The approval is the proposal's only message
  (`ErrProjectApprovalNotAlone`, 1900). An approval next to any other
  message, a second approval included, is refused. The recusal below covers
  the whole proposal, so a bundled approval would let the proposer remove
  other members from the vote on the other message.
- The named project exists and is `PROPOSED` (`ErrProjectNotApprovable`,
  1901). The recusal is read from the project's creator, so the project has
  to exist before the first vote. If x/rep is wired but the project cannot be
  read, the proposal is refused.

*At the tally* (`checkThreshold`) and when a secret ballot opens
(`startSecretBallot`): the project's creator and its accepted admins
(`Project.admins`, the same insiders x/rep bars from judging the project's
work) are recused. Their votes are not
counted and they are left out of the body the threshold is measured against
(`yesWeight` and `groupWeight`; for a secret ballot, the voter tree and
`ballot_member_count`). The recused addresses are those recorded on the
project and the address each of those members acts under today (x/rep
`Canonical`); seats are re-keyed to that address when a member migrates.
An invited member who has not accepted is not recused. The admins are read
at every tally, so a member who accepts a seat after voting has that vote
dropped; a secret ballot fixes its voter tree when it opens.

The only exemption is a body with one member or fewer, such as an unstarted
genesis committee that seats its founder alone. Every body with two or more
members is subject to the recusal; if all of its members are recused the
approval cannot pass. If the project cannot be read at the tally, the tally
fails rather than run with nobody recused: a vote is refused and the
EndBlocker rejects the proposal at its deadline.

Neither rule is repeated at execution. Project ids are never reused and a
project's creator never changes, so the creator read at submission is the one
every later tally reads (the admins are read as they stand), and x/rep checks again that the project is
`PROPOSED` when the approval executes.

Cost inside `MsgVoteProposal`: a proposal without an approval message does no
recusal work (the check reads the message type URLs only). With one, the vote
makes one project read and one tombstone read per insider (the creator and at
most 5 admins) in x/rep, about 2,600 gas for a
small project record plus 3 gas per further byte of it, whatever the size of
the body (`TestVoteRecusalCost`).

**Parent/child conflict queries.** `IsGroupOrRelatedMember(ctx, policyAddr, addr)`
checks whether `addr` is a member of the named group, its parent group, or any
direct child body (e.g. a Council and its Operations Committee), used by
`x/rep` when enforcing group sponsorship conflict rules.

`NO_WITH_VETO` has no tally effect beyond withholding a YES; `TallyProposal`
reports it as `no_with_veto_weight`.

A secret ballot (§11.2) is checked the same way on its anonymous tally:
each anonymous vote counts the snapshot's equal member weight, and
`groupWeight` is the snapshot's member count times that weight (members
without a ZK key count as members who did not vote). An open proposal never
has an anonymous tally.

### 6.4. Execute

`MsgExecuteProposal{executor, proposal_id}`:

1. Status must be `ACCEPTED`.
2. `now >= execution_time` (else `ErrInvalidRequest "min execution period not elapsed"`),
   and `now <= execution_time + ProposalExecutionWindow` (14 days). Past the
   window the EndBlocker marks the proposal `EXPIRED`, so an accepted
   proposal cannot be run months later on the authority of a body whose
   members have since changed.
3. Re-check `policy_version`: if mismatched (i.e. someone vetoed by bumping
   the version, or the body was renewed), the proposal ends `VETOED`.
4. For councils whose term has now expired, allow only `MsgRenewGroup`
   inside the proposal — every other inner message is rejected with
   `"TERM EXPIRED"`. This is the unique escape hatch that lets an expired
   council reactivate itself by replacing its members.
5. Re-check the policy's allowlist (`checkProposalPermissions`); a message
   no longer allowed ends the proposal `FAILED`.
6. Pre-flight every inner message before running any: unpack the `Any`,
   `validateMsgAuthority(msg, policy_address)`, look up the handler. A
   failure ends the proposal `FAILED`.
7. Invoke each handler in order. A handler error reverts the whole tx and
   the proposal stays `ACCEPTED`: it may be transient (an unfunded
   treasury, a cooldown), so the proposal can be executed again until its
   execution window closes.
8. On success, set status `EXECUTED` and emit a finalisation event.

`executor` need not be a council member — anyone can pay gas to execute an
already-accepted proposal.

The tx result reports whether the execute request was processed; the
proposal status reports the outcome. `MsgExecuteProposalResponse.status`
carries it (`EXECUTED`, `VETOED` or `FAILED`), as does the
`execute_proposal` event (`status`, plus `reason` on `VETOED`/`FAILED`,
also stored as `failed_reason`).

`VETOED` and `FAILED` from steps 3, 5 and 6 are terminal and persist: the
execute tx succeeds and the proposal leaves the queue. These outcomes can
never change (the policy version only grows, and a malformed message stays
malformed), so it is safe for any executor to record them. Returning an
error would discard the status write with the rest of the tx, and the
proposal would read `ACCEPTED` until the EndBlocker reached it. Clients
must therefore read `status`, not only the tx code. All these checks run
before any inner message, so nothing executes first.

Outcomes that may change on a retry stay tx errors and leave the proposal
`ACCEPTED`: a term-expiry refusal (step 4, cleared by a renewal) and a
handler error (step 7). The 14-day execution window
(`ProposalExecutionWindow`) retires a proposal that keeps failing there.

Most vetoed proposals never reach this step: votes on them are refused
(§6.2) and the deadline tally closes them `VETOED` (§6.5). Step 3 matters
for a proposal accepted before the veto and still inside its execution
window.

### 6.5. EndBlocker finalisation

`EndBlockProposals` walks only the due entries of the `ProposalQueue` index
`(due_time, proposal_id)`: a `SUBMITTED` proposal is queued at its
`voting_deadline`, an `ACCEPTED` one at the end of its execution window. For
each due `SUBMITTED` proposal:

- If the council's `policy_version` no longer matches the snapshot →
  `VETOED` ("policy version changed (vetoed)"), whatever the votes.
- Tally votes.
- If threshold met → `ACCEPTED` (status flip only; `execution_time` was
  set at submit time as `now + voting_period + min_execution_period` and
  is **not** recomputed here). The early-acceptance path inside
  `MsgVoteProposal` overrides `execution_time` to `block_time +
  min_execution_period` because in that path we'd otherwise wait
  out the rest of the voting window for no reason.
- Else → `REJECTED` with reason `"threshold not met at voting deadline"`.

A due `ACCEPTED` proposal becomes `EXPIRED` ("execution window closed"),
or `VETOED` if its `policy_version` no longer matches (accepted before a
veto and never executed).
Terminal proposals are never in the queue, so the per-block cost follows
open proposals, not proposal history. `ListProposals` is paginated.

At most `MaxProposalTransitionsPerBlock` (20) due queue entries are
processed per block, tallies and expiries together (stale entries count
too). A tally walks every vote outside transaction gas metering, so a burst
of proposals sharing a deadline (a backlog, or anonymous proposals across
councils) is spread over several blocks: the remaining entries stay queued
and drain oldest first, in `(due_time, proposal_id)` order. The delay is
harmless: voting is closed at the deadline whether or not the tally has
run, and execution checks the status.

---

## 7. Messages

| Msg | Authority | Purpose |
|---|---|---|
| `MsgUpdateParams` | gov | Replace `Params.proposal_fee` |
| `MsgSpendFromCommons` | a registered group policy | Send funds from the council policy to a recipient, subject to `MaxSpendPerEpoch` cumulative cap |
| `MsgEmergencyCancelGovProposal` | A signer whose `PolicyPermissions` contain `MsgEmergencyCancelGovProposal` (genesis grants this only on the **veto policies** of Commons/Technical/Ecosystem councils — i.e. the founder's golden-share channel) | Cancel a pending `x/gov` proposal — the council emergency-stop on rogue gov votes. Refused for a gov proposal that disciplines the canceller's own council or a body under it (`MsgDeleteGroup`, `MsgUpdateGroupMembers`, `MsgUpdateGroupConfig`, `MsgRenewGroup`, `MsgVetoGroupProposals`, permission messages): gov is the remedy against a captured council. A deposit-period proposal is also removed from the gov inactive queue |
| `MsgCreatePolicyPermissions` | gov OR the policy address itself (self-registration, only for a registered group policy) | Create the allowlist for a new policy address. `ForbiddenMessages` are refused for every signer, `RestrictedMessages` for every signer but gov. The policy itself may only create an empty allowlist (ratchet down, as on update): every group policy gets its allowlist at registration, so a self-created row follows a self-delete, and a delete plus create in one proposal could otherwise swap in any allowlist (CMN-106) |
| `MsgUpdatePolicyPermissions` | gov OR the policy address itself | Replace the allowlist. Bumps `PolicyVersion` only when a message is removed, so every in-flight proposal of the policy ends `VETOED` (§6) while a pure expansion (gov adding powers) leaves them alone; ratchet rules in `ValidatePermissions` block adding `Forbidden` messages |
| `MsgDeletePolicyPermissions` | gov OR the policy address itself | Narrow the allowlist to nothing; bumps `PolicyVersion` (the strongest narrowing). For a registered group policy the row is **kept empty** rather than removed (COM-201): without a row `MsgSubmitProposal` refuses even a signaling proposal and only x/gov can create a row with messages again (CMN-106), so a body that deleted its own row had silenced itself for good. Rows of addresses that are not group policies are removed outright |
| `MsgRegisterGroup` | gov OR the Commons Council policy (any other signer, including other councils, is refused) | Create a new sub-committee under a parent policy; fails on cycle, missing parent, invalid member counts, a repeated member address (CMN-103: the store keeps one seat per address, so a duplicate would pass the size and threshold checks and collapse into one seat; the same holds for `MsgRenewGroup` and `MsgUpdateGroupMembers`), or a non-positive weight. For every signer: the allowlist passes `ValidatePermissions` (forbidden / restricted), the vote threshold is present and valid (percentage in (0, 1], absolute in [1, total initial weight]), and a standing committee name keeps the compiled [2,5] size bounds. A council signer is further bounded by its own powers: the child's allowlist must be a subset of the council's own, `funding_weight` must be 0 (x/split shares are gov-only), `max_spend_per_epoch` must be positive and at most the council's own cap, `min_members >= 2`, a percentage threshold at least 0.5, an `electoral_policy_address` empty or a registered group policy other than the child itself, and the name must not be a reserved canonical name (the ten genesis bodies, "Operations Committee", "Governance Committee", "Supervisory Board", case-insensitive) |
| `MsgRenewGroup` | parent policy OR a registered electoral policy (throttled by its `update_cooldown`) | Replace members and reset `current_term_expiration` to `now + term_duration`. Permitted on expired councils (this is the escape hatch the executor honours). The member count must fit `[min_members, max_members]` for every signer, gov included. Bumps `PolicyVersion`: in-flight proposals of the old members end `VETOED` and cannot execute. Weight rules of §3.2 apply; leaving out the golden-share seat is refused unless the signer is gov |
| `MsgUpdateGroupMembers` | parent policy OR the group's electoral policy | Add and/or remove members without resetting the term. The `update_cooldown` is enforced ONLY when the signer is the electoral policy; direct parent or gov calls bypass the cooldown. Weight rules of §3.2 apply; removing the golden-share seat is refused unless the signer is gov |
| `MsgUpdateGroupConfig` | parent policy OR gov | Mutate group-config knobs (`max_spend_per_epoch`, `vote_threshold`, `voting_period`, `min_execution_period`, `futarchy_enabled`, `min_members`, `max_members`, `term_duration`, `policy_type`, `electoral_policy_address`, `funding_weight`, `ballot_mode`; `BALLOT_MODE_UNSPECIFIED` leaves the mode unchanged). A `voting_period` / `min_execution_period` sent without a new `vote_threshold` + `policy_type` updates the stored decision policy in place; both paths enforce the compiled 90-day period bounds (§3.3). Every change bumps `PolicyVersion`. The parent is throttled by `update_cooldown` from `last_config_update`; gov is not. Gov only: `min_members`/`max_members` (the standing committees' compiled [2,5] holds even for gov; `min_members` cannot be raised above the current roster of an operational group — two seats or more — so `MemberBoundsInvariant` keeps holding, `ErrInvalidGroupSize`: add members first) and `funding_weight` (replaces the x/split share). A parent may set `max_spend_per_epoch` only to a positive value within its own cap. A new `electoral_policy_address` must be a registered group policy (parent signer) and is cycle-checked. Turning `futarchy_enabled` on queues the first confidence market; turning it off removes the group's queued trigger, and turning it on replaces any trigger still queued, so an off/on toggle never leaves a group with two confidence-market loops (FUT-101); a trigger that fires while the group's market is still open skips the new market and only reschedules (FUT-201, docs/x-futarchy-spec.md §7.6) |
| `MsgDeleteGroup` | parent policy OR a sibling veto policy OR gov | Remove a group from the registry. Refused while another group names it as its parent or electoral authority (`ErrGroupHasDependents`, 1615; delete or re-parent the dependents first, gov included). Members, decision policy, permissions, the x/split share are cleared and the policy version is bumped. Every x/session grant the group's standard or veto policy issued is revoked through `RevokeGrantInternal` (nobody can sign for a deleted policy to cancel them), the policies are tombstoned in `DeletedPolicies` (the session claim hook refuses any grant from a former group policy), and the residual treasury is swept to the parent policy when the parent is a group (with a gov parent the funds stay put). Treasury stake is queued in `TreasuryWindDowns`: the EndBlocker unbonds it and sweeps it to the same parent once it matures (§7.2), so deletion never waits for a group's stake. The group's open polls are cancelled (polls are keyed by group name, so a group later registered under the same name inherits none) |
| `MsgVetoGroupProposals` | parent policy OR a sibling veto policy OR gov | Bump `PolicyVersion` for the target group's policy — every in-flight proposal (voting or accepted) of that policy ends `VETOED` (§6) |
| `MsgForceUpgrade` | Technical Council policy (via proposal) | Schedule a chain upgrade through `x/upgrade` |
| `MsgSubmitProposal` | a council member | Open a new proposal (subject to allowlist + fee + term expiration); `secret_ballot` asks for a secret ballot in a PROPOSER_CHOICE group (§11.2) |
| `MsgVoteProposal` | a current council member | Cast `YES`/`NO`/`ABSTAIN`/`NO_WITH_VETO`; triggers early acceptance if threshold met. Refused on a secret ballot |
| `MsgExecuteProposal` | anyone | Run an accepted proposal's inner messages after `execution_time` |
| `MsgSubmitAnonymousProposal` | x/shield module account only | Same as `MsgSubmitProposal` but skips the membership check (ZK proof attests registration); identical allowlist and term gates, no fee, at most 20 per council per UTC day |
| `MsgAnonymousVoteProposal` | x/shield module account only | One secret-ballot vote (§11.2): proven against the proposal's voter snapshot, once per member; refused on an open proposal (`ErrBallotMode`). Triggers early acceptance like an open vote |
| `MsgDelegateTreasury` | a registered group's standard policy | Stake treasury SPARK with a bonded validator (§7.2). Refused before activation or after the term, above `MaxSpendPerEpoch` (it counts as a spend), for a validator operated by a member of the group or of a group above it, above the validator limit or above the treasury stake cap |
| `MsgUndelegateTreasury` | a registered group's standard policy | Start unbonding treasury stake; the SPARK returns to the treasury after the staking unbonding period. No activation or term gate |
| `MsgRedelegateTreasury` | a registered group's standard policy | Move treasury stake to another validator; the destination is checked like a new delegation. No activation or term gate |
| `MsgWithdrawTreasuryRewards` | anyone | Pay the pending staking rewards of a treasury into that treasury |
| `MsgOpenPoll` | a member of the group | Open a single-choice poll (§11.4): 2-10 options, a duration within the bounds, open or `secret_ballot` |
| `MsgVotePoll` | a current member of the poll's group | One final open vote on an open poll; refused on a secret poll |
| `MsgAnonymousVotePoll` | x/shield module account only | One secret-ballot poll vote, proven against the poll's voter snapshot |
| `MsgCancelPoll` | the poll's creator | Withdraw an open poll nobody has voted on |
| `MsgCreateCategory` | gov OR Commons Council OR Commons Operations Committee | Register a new shared content category |
| `MsgScheduleRecurringSpend` | a registered group policy | Create a recurring-disbursement schedule from the council's treasury. Wrapped in a `MsgSubmitProposal`. **Wrapper over [x/session](x-session-spec.md)** — constructs a session `MsgCreateGrant` carrying a `RecurringPullPayload` and calls `sessionKeeper.CreateGrantOnBehalfOf`. Per-granter active-grant cap is `session.params.max_recurring_pulls_per_granter` |
| `MsgCancelRecurringSpend` | the schedule's authority (same group policy) | Terminate an active schedule. Wrapped in a `MsgSubmitProposal`; rejects with `ErrRecurringSpendUnauthorized` if the caller is a different council. **Wrapper over [x/session](x-session-spec.md)** — calls `sessionKeeper.RevokeGrantInternal` which DELETES the underlying grant (no tombstone). `ErrGrantNotFound`/`ErrGrantTerminal` are translated to `ErrRecurringSpendInactive` |
| `MsgClaimRecurringSpend` | the schedule's recipient | Pull one period of an active schedule. **Wrapper over [x/session](x-session-spec.md)** — calls `sessionKeeper.ClaimRecurringPullForGrantee`. The `SessionClaimHook` (registered by `app.go`) re-applies `CheckSpendPreconditions` as `PreCheck` (activation + term + per-epoch CHECK) and `PostCommit` (per-epoch DEBIT) for council-policy grants, so per-epoch rate-limit, term expiration, and activation gate apply identically to one-off `MsgSpendFromCommons` |
| `MsgDeclineRecurringSpend` | the schedule's recipient | Permanently opt out of future claims (graceful exit when leaving a role). **Wrapper over [x/session](x-session-spec.md)** — calls `sessionKeeper.DeclineGrantInternal` which DELETES the underlying grant. No proposal required. `ErrGrantNotFound`/`ErrGrantTerminal` are translated to `ErrRecurringSpendInactive` |

The amino type names follow the pattern `sparkdream/x/commons/Msg<Name>`,
declared on every signer message via `option (amino.name)` so Keplr+Ledger
amino-JSON signing works (see the amino-names section of `docs/development-conventions.md`).

#### 7.1. Recurring-spend flow (post-migration)

The wrappers dispatch into x/session; only the council-side state
(group, EpochSpending) lives in x/commons. Schedule rows live in
session.Grants.

```
Council                   Recipient                  Chain (x/commons → x/session)
   │                          │                          │
   │ MsgSubmitProposal(       │                          │
   │   MsgScheduleRecurringSpend)                        │
   │─────────────────────────────────────────────────────▶│
   │                          │   commons: validate authority/single-coin/window
   │ … votes, executes …      │   commons: → CreateGrantOnBehalfOf(commonsModule, msg)
   │                          │   session: validateRecurringPullPayload (period, denom, cap)
   │                          │   session: writeGrant; status=ACTIVE
   │                          │   session emits grant_created
   │                          │              (source=module_bypass, caller_module=<commons>)
   │                          │                          │
   │                          │ MsgClaimRecurringSpend(id)│
   │                          │─────────────────────────▶│
   │                          │   commons: → ClaimRecurringPullForGrantee
   │                          │   session: SessionClaimHook.PreCheck
   │                          │            (commons checkSpendGates: activation/term/rate)
   │                          │   session: bankKeeper.SendCoins
   │                          │   session: SessionClaimHook.PostCommit
   │                          │            (commons recordEpochSpend: bucket DEBIT)
   │                          │   session: last_claim_advance += period
   │                          │   session emits recurring_pull_claimed
   │                          │                          │
   │ MsgSubmitProposal(       │                          │
   │   MsgCancelRecurringSpend)                          │
   │─────────────────────────────────────────────────────▶│
   │ … votes, executes …      │   commons: → RevokeGrantInternal
   │                          │   session: DELETE the grant (no tombstone)
   │                          │   session emits grant_revoked
```

`MsgDeclineRecurringSpend` is the recipient-signed twin of cancel
(`DeclineGrantInternal` → `grant_declined`); same lifecycle, no
proposal flow.

Failure modes worth calling out (errors flow back through the wrapper
mostly unchanged; commons-specific translations are noted):

- **Period not elapsed** (`session.ErrRecurringPullNotDue`) — the
  recipient is claiming faster than `period_seconds`. Each claim
  advances by exactly one period from `last_claim_advance`, anchored
  to the schedule. Bubbles up from session unchanged.
- **Council term expired** (`commons.ErrGroupExpired`, vetoed by
  `SessionClaimHook.PreCheck`) — the auto-pause semantic. The grant
  remains `GRANT_STATUS_ACTIVE` in session (the hook veto does not
  auto-pause); the next claim after the parent calls `MsgRenewGroup`
  succeeds.
- **Per-epoch rate limit** (`commons.ErrRateLimitExceeded`, vetoed by
  `SessionClaimHook.PreCheck`) — claims hit the same
  `MaxSpendPerEpoch` ceiling as one-off `SpendFromCommons` because
  both paths read/write the same `EpochSpending` bucket (PostCommit
  debits the bucket atomically with the bank send).
- **Window closed without a final claim** (`session.ErrRecurringPullWindowClosed`)
  — when the recipient never claims and the schedule's logical clock
  can no longer advance another period before `expires_at`, the next
  claim attempt flips the grant to `COMPLETED` and rejects.
- **Double-cancel / double-decline** (`commons.ErrRecurringSpendInactive`)
  — the wrapper translates session's `ErrGrantNotFound` and
  `ErrGrantTerminal` to `ErrRecurringSpendInactive` so the public
  error contract is preserved.
- **Self-payment** (`session.ErrSelfDelegation`) — `authority == recipient`
  is rejected at schedule time. New behavior post-migration (§4 / §8
  of the migration plan).
- **Multi-coin amount** (`sdkerrors.ErrInvalidRequest`) — schedules
  must specify exactly one coin (D1.a restriction). The wrapper
  rejects multi-coin `amount_per_period` before calling session.

#### 7.2. Treasury staking

A council or committee can stake SPARK from its treasury (its standard
policy address) with validators. The four messages are wrappers: after the
group's own checks they run the SDK `MsgDelegate`, `MsgUndelegate`,
`MsgBeginRedelegate` and `MsgWithdrawDelegatorReward` through the message
router as the policy address. The stake is an ordinary delegation, so every
x/staking rule applies (unbonding period, entry limits, slashing) and
`q staking delegations <policy>` shows it. Code:
`x/commons/keeper/treasury_staking.go`.

The group treasuries receive the genesis community pool, most of the
supply, and x/gov is their parent. Four rules bound what their stake can do:

1. **Treasury stake cap.** All treasuries together may not delegate above
   `TreasuryStakeCapBps` (2000, 20%) of total bonded stake. A delegation of
   `x` is accepted only while
   `(treasury_staked + x) / (total_bonded + x) <= 0.20`. The cap is a
   compiled constant; only a chain upgrade changes it. It is checked when a
   delegation is made. If other delegators unbond, treasury stake can end up
   above the cap: nothing is unbonded by force, and no treasury can delegate
   more until the share is back under it. Redelegation does not change the
   total and is not re-checked. A treasury may delegate or redelegate only
   to a **bonded** validator (`ErrInvalidTreasuryStake` otherwise), so a new
   delegation always adds to both sides of the ratio. `treasury_staked`
   counts treasury stake with any validator, including one that has left
   the active set since: that stake returns to the bonded total when the
   validator does.
2. **No x/gov voting power.** The chain's x/gov tally
   (`app/gov_tally.go`) leaves treasury stake out: it is taken out of the
   voting power its validator inherits, and a vote cast by a treasury
   address counts for nothing. The quorum denominator is still total bonded
   stake, so treasury stake counts as stake that did not vote; the cap
   bounds that effect (with treasuries at the 20% cap, a quorum of `q`
   needs `q / 0.8` of the remaining stake).
3. **No delegation to a member's validator.** A group may not delegate or
   redelegate to a validator whose operator account is one of its members,
   or a member of a group above it (its parent, the parent's parent, and so
   on): `ErrValidatorOperatedByMember`. The members of a parent council
   seat, veto and delete its committees, so their validators are no more
   neutral than a committee member's own. The operator is also resolved
   through the x/rep alias contract (`Canonical`), so a migrated key is
   still the same member. The rule cannot see a member who runs a validator
   under an unrelated key; the proposal vote and the cap bound that case.

   The rule follows the membership. When `MsgUpdateGroupMembers` adds a
   member or `MsgRenewGroup` seats a new term, every treasury of that group
   and of the groups below it has the stake it holds with a validator one
   of the members now operates undelegated in full (event
   `treasury_member_validator_unbonded`). The membership change never waits
   for the stake. If x/staking refuses the undelegation (too many unbonding
   entries), the change still goes through and the event carries `refused`;
   that treasury can then make no new delegation until the group has moved
   the stake with `MsgUndelegateTreasury` or `MsgRedelegateTreasury`
   (`MsgDelegateTreasury` re-reads the rule over everything the treasury
   holds). At genesis the founder sits on every council and committee and
   runs the first validator, so no treasury can stake with it.
4. **Wrappers only.** The SDK `MsgDelegate`, `MsgBeginRedelegate`,
   `MsgCancelUnbondingDelegation` and `MsgCreateValidator` are in
   `ForbiddenMessages`, so no policy can stake around the cap or run a
   validator on treasury funds. `MsgSetWithdrawAddress` was already
   forbidden, so rewards can only be paid to the treasury itself.
   `ForbiddenMessages` is checked when a permission is granted and again
   when a proposal is submitted and when it is executed, so an entry on a
   stored allowlist (from a genesis file, or granted before the message was
   forbidden) never runs. The v3 → v4 migration also removes every
   forbidden message from every stored allowlist.

Other rules:

- Only the **standard policy** address is a treasury; a veto policy address
  is refused (`ErrNotTreasury`).
- `MsgDelegateTreasury` applies the gates of `MsgSpendFromCommons`
  (`CheckSpendPreconditions`): activation, term expiry and
  `MaxSpendPerEpoch`. A delegation **counts against the group's epoch
  budget like a spend** (`ErrRateLimitExceeded`): the SPARK stays the
  treasury's, but it is locked for the unbonding period and exposed to
  slashing, so the parent's rate limit bounds how fast a group can put its
  treasury at risk. The budget is shared with ordinary spends.
- `MsgUndelegateTreasury` and `MsgRedelegateTreasury` have no activation or
  term gate and use no budget: neither puts more at stake, a group may
  always bring its stake home, and a redelegation is how it leaves a
  failing validator (or one a member has come to operate) without an
  unbonding wait. The redelegation destination is still checked like a new
  delegation (bonded, member rule).
- One treasury stakes with at most `MaxTreasuryValidatorsPerGroup` (10)
  validators, which bounds the cap check and the tally
  (`ErrTooManyTreasuryValidators`). The count is taken after the delegation
  or redelegation, so a treasury at the limit can move a whole delegation
  to a new validator. A delegation worth less than one base unit (x/staking
  can leave one after a slash) is not counted: it cannot be undelegated by
  amount and would use up a slot for good.
- `MsgDelegateTreasury` checks in this order: treasury, amount, stake cap,
  validator (bonded, member rule), spend gates; then, after the delegation,
  the validator limit and the member rule over all the treasury's stake.
- The amount must be positive and in the bond denom
  (`ErrInvalidTreasuryStake`).
- `MsgWithdrawTreasuryRewards` may be sent by any account, for a group's
  treasury or a deleted group's treasury still winding down. (x/staking also
  pays pending rewards into the treasury whenever a delegation changes.)

No stake ledger is kept. The staked amounts are read from x/staking for the
treasury addresses (`Keeper.TreasuryAddresses`): the `TreasuryStakers`
index, plus the deleted groups in `TreasuryWindDowns`. `TreasuryStakers`
holds the standard policy address of every live group that has delegated;
the first `MsgDelegateTreasury` writes the entry and `MsgDeleteGroup`
removes it (the wind-down queue takes over). It holds no amounts. It keeps
the cap check, the x/gov tally and the membership hook from walking every
group; it is complete because a policy can only delegate through the
wrapper, and `TreasuryStakersInvariant` checks it against x/staking. The
v3 → v4 migration indexes any group that already holds a delegation.

**Permissions.** The genesis bootstrap gives `MsgDelegateTreasury`,
`MsgUndelegateTreasury` and `MsgRedelegateTreasury` to the bodies that hold
a treasury: the three councils and their Operations Committees. The
x/commons v3 → v4 migration (part of upgrade `storage-pinned-index-rep-sessions`) gives them to the
same bodies on a running chain. A group registered later gets them from its
parent or x/gov.

**Paying contributors in SPARK.** The same six bodies hold x/rep's
`MsgSponsorInitiative` and `MsgReclaimSponsorship` (bootstrap; the v4 → v5
migration, part of upgrade `forum-category-index`, on a running chain), so a
treasury can sponsor an initiative: SPARK escrowed in x/rep, paid to the
assignee on completion and refunded otherwise. A sponsorship, and the SPARK
an Operations Committee or council escrows when it approves a project with
`approved_spark` (`MsgApproveProjectBudget`), pass the gates of
`MsgSpendFromCommons` and count against `MaxSpendPerEpoch`: x/rep calls
`CheckSpendPreconditions` before it moves the coins. x/rep refuses a group
sponsoring an initiative assigned to one of its own members, or created by
one of them, or in a project one of them created, and caps the
treasury SPARK one initiative may carry by its tier. See
docs/x-rep-spec.md, "SPARK Pay".

The three councils also hold `MsgApproveProjectBudget` (bootstrap; the same
v4 → v5 migration on a running chain), which their Operations Committees
always held. x/rep takes a project approval from the project council's own
policy as well as from its committee's, so a council can approve a project
whose SPARK exceeds the committee's `MaxSpendPerEpoch`. It gives a council no
new spending power: it already holds `MsgSpendFromCommons` under the same
limit.

**Deleted groups.** Nobody can sign for a deleted policy, and deletion must
never wait for a group's stake (a group could shield itself from deletion
by delegating). `MsgDeleteGroup` therefore queues a staked treasury in
`TreasuryWindDowns` with its heir, the parent policy (empty when the parent
is x/gov). The EndBlocker then, per entry: undelegates what is still staked
(each undelegation in its own cache context; a refusal is retried after an
hour), waits until the last unbonding entry has matured, and sweeps the
balance to the heir if it is still a group. With no heir the SPARK stays at
the deleted policy address, like the rest of such a group's treasury. Until
the entry is done its stake still counts against the cap and stays out of
the x/gov tally.

An entry never finishes with a delegation still in place. A delegation
worth less than one base unit cannot be named by `MsgUndelegate` (an
amount), so it is unbonded by its shares through the staking keeper; a
delegation whose validator cannot be read keeps the entry, which is retried
after an hour. Otherwise the address would leave `TreasuryAddresses` with
stake nobody can undelegate, which would vote in x/gov and escape the cap.

If the heir is itself deleted before the stake matures, `MsgDeleteGroup`
re-points every wind-down that named it to its own heir (its parent policy,
or none when that is x/gov), so the SPARK follows the same path the heir's
own treasury took instead of maturing at a dead address (event
`treasury_wind_down_heir_changed`). Events: `treasury_wind_down_started`,
`treasury_wind_down_finished`.

A proposal message, for the Commons Operations Committee:

```json
{
  "@type": "/sparkdream.commons.v1.MsgDelegateTreasury",
  "authority": "<committee policy address>",
  "validator_address": "<valoper address>",
  "amount": { "denom": "uspark", "amount": "1000000000" }
}
```

---

## 8. Queries

| RPC | CLI | Purpose |
|---|---|---|
| `Params` | `q commons params` | Returns `Params{proposal_fee}` |
| `GetPolicyPermissions` | `q commons get-policy-permissions [policy-address]` | Allowed-messages list for a single policy |
| `ListPolicyPermissions` | `q commons list-policy-permissions` | Paginated allowlist for every policy |
| `GetDecisionPolicy` | `q commons get-decision-policy [policy-address]` | `policy_type`, `threshold`, `voting_period`, `min_execution_period` for a single policy |
| `ListDecisionPolicies` | `q commons list-decision-policies` | Paginated `DecisionPolicyEntry{policy_address, decision_policy}` for every policy. Useful for end-to-end audits and UIs that render every council's voting rules |
| `GetGroup` | `q commons get-group [name]` | The full `Group` record |
| `ListGroups` | `q commons list-group` | Paginated `Group` list |
| `GetCouncilMembers` | `q commons get-council-members [name]` | Members for a council |
| `GetProposal` | `q commons get-proposal [id]` | `Proposal` + its `votes` + `tally` (live while voting is open, the frozen `result.tally` afterwards, §3.5) + `anon_tally` (`AnonVoteTally` of anonymous votes; zeros when none) |
| `ListProposals` | `q commons list-proposals` | Paginated proposals, filterable by council |
| `GetProposalVotes` | `q commons get-proposal-votes [id]` | All member votes cast on a proposal, plus `tally` and `anon_tally` |
| `GetProposalVoterTree` | `q commons get-proposal-voter-tree [id]` | A secret-ballot proposal's voter snapshot (`VoterTree{root, depth, leaves, member_count, member_weight}`) while voting is open; `NotFound` afterwards |
| `GetPoll` | `q commons get-poll [id]` | A poll with its tallies |
| `ListPolls` | `q commons list-polls [--council-name] [--status]` | Paginated polls in ID order (`--reverse` for newest first), filterable by group and status |
| `GetPollVotes` | `q commons get-poll-votes [id]` | The open votes on a poll (a secret poll has none, only tallies) |
| `GetPollVoterTree` | `q commons get-poll-voter-tree [id]` | A secret poll's voter snapshot while it is open |
| `TreasuryStake` | `q commons treasury-stake` | SPARK all group treasuries have staked (`treasury_staked`), `total_bonded`, the cap (`cap_bps`) and the `headroom` a treasury could still delegate (§7.2) |
| `GovTallyRecord` | `q commons gov-tally-record [proposal-id]` | What an x/gov proposal was measured against when it was tallied and the params it replaced (§3.8b); `NotFound` for a proposal tallied before records were kept |
| `GetCategory` | `q commons get-category [id]` | Single shared content category |
| `ListCategory` | `q commons list-category` | Paginated categories |
| `GetRecurringSpend` | `q commons get-recurring-spend [id]` | Single recurring spend schedule, projected from `session.Grants`. Returns `NotFound` for cancelled/declined schedules (the grant is deleted on terminal transitions — audit trail in events). COMPLETED schedules are retained and queryable |
| `ListRecurringSpends` | `q commons list-recurring-spends --authority [addr] \| --recipient [addr]` | Paginated schedules, projected from `session.ListGrantsBy{Granter,Grantee}(*, RECURRING_PULL)`. **At least one filter is required** (M9 deliberate semantic break: cross-granter pagination is not supported because session has no efficient iterator across all RECURRING_PULL grants). Both filters at once is also rejected. Pagination is in-memory offset+limit over the filtered slice |

The `Get`/`List` distinction is mechanical: `Get` returns one record by key,
`List` paginates the whole map. `NotFound` is a clean gRPC code, so HTTP and
gRPC clients can distinguish "no record" from "empty record".

`GetDecisionPolicy` and `ListDecisionPolicies` complete the council
configuration trifecta: every council has a `Group` (identity),
`PolicyPermissions` (capabilities), and a `DecisionPolicy` (voting rules) —
all three are now public read-only queries.

---

## 9. EndBlocker

Four phases per block:

1. **Proposal finalisation** (`EndBlockProposals`) — walk the due entries
   of `ProposalQueue`: finalise `SUBMITTED` proposals past their
   `voting_deadline` (`ACCEPTED` or `REJECTED`) and expire `ACCEPTED`
   proposals past their execution window, at most 20 entries per block
   (`MaxProposalTransitionsPerBlock`, §6.5). Emits `proposal_finalized`.
   A secret ballot's voter snapshot is deleted once its proposal leaves
   `SUBMITTED` (the root stays on the proposal).
2. **Polls** (`EndBlockPolls`) — walk the due entries of `PollQueue`, at
   most 20 per block: close open polls past their deadline (emits
   `poll_closed` with the final tallies, drops a secret poll's snapshot)
   and prune closed or cancelled polls, with their votes, once
   `PollRetention` has passed.
3. **Confidence-vote markets** (`EndBlockMarketTriggers`) — fire every due
   `MarketTriggerQueue` entry (at most 10 per block) for a group that still
   exists and has `futarchy_enabled`. Each trigger runs in a cache context;
   a failure (for example an unfunded 1,000 SPARK subsidy in the commons
   module account) commits nothing and is retried after one day, so one
   failure no longer ends the group's loop. A successful trigger links the
   market (`MarketToGroup`) and queues the next one at half a term.
4. **Treasury wind-downs** (`EndBlockTreasuryWindDowns`) — advance the due
   entries of `TreasuryWindDowns`, at most 5 per block: undelegate a deleted
   group's remaining stake, wait for its unbonding entries, sweep the
   matured SPARK to the heir (§7.2). A failing entry is logged and retried;
   it never halts the chain.

**Dependency on x/futarchy.** Wiring the loop makes the elastic-tenure hook
(§10) reachable. Its safety depends on the x/futarchy fixes for FUT-01 (the
last trader decides a market resolved on its final pool), FUT-02 (the
subsidy stranded per market) and FUT-08 (a failed trigger ending the loop,
handled here by the retry). No genesis body enables futarchy and the
top-level councils run 1000-year terms, so the loop only runs for groups a
council or gov opts in.

The module's BeginBlock is a no-op.

---

## 10. Hooks

`x/commons` implements `futarchytypes.FutarchyHooks`. The single hook is
`AfterMarketResolved(ctx, market_id, winner)`:

1. Look up the council linked to `market_id` via `MarketToGroup`. If
   unlinked, return silently — it's a vanilla market, not a confidence vote.
2. Apply elastic tenure to the linked `Group`:
   - **`yes` (confidence)**: `current_term_expiration += term_duration / 5`
     (+20%). Cap: max 2 full terms past `now`.
   - **`no` (no confidence)**: `current_term_expiration -= term_duration / 2`
     (-50%). Floor: never expire in the past — clamp to `now` so a
     re-election window opens immediately rather than retroactively
     invalidating prior actions.
   - **`invalid` (no quorum)**: emit a marker event, no term change.
3. Remove the `MarketToGroup` link (one-shot per market).
4. Persist the updated `Group`.

This is the only hook x/commons publishes. Reverse direction (x/futarchy
calling commons): `Keeper.CreateMarketInternal` is invoked by commons to
schedule a confidence vote on demand, but that's a normal call, not a hook.

---

## 11. Anonymous Governance via x/shield

### 11.1. Anonymous proposals

x/shield routes shielded transactions through `MsgShieldedExec`. Modules
register a `ShieldAware` interface to advertise which message types they
accept anonymously. `x/commons` registers three:

```go
func (k Keeper) IsShieldCompatible(_ context.Context, msg sdk.Msg) bool {
    switch msg.(type) {
    case *types.MsgSubmitAnonymousProposal,
        *types.MsgAnonymousVoteProposal,
        *types.MsgAnonymousVotePoll:
        return true
    default:
        return false
    }
}
```

`MsgSubmitAnonymousProposal` is proven against the x/rep trust tree (any
member may propose anonymously); the two votes against a ballot's voter
snapshot (§11.2).

When a shielded execution unwraps either of these, the `proposer` (or
`voter`) field is set to the **x/shield module account address** before
dispatch. The commons handler enforces this:

```
shieldModuleAddr := k.authKeeper.GetModuleAddress("shield")
if msg.Proposer != shieldModuleAddr.String():
    return ErrUnauthorized
```

Anyone calling these messages directly (without going through shield's
`MsgShieldedExec`) gets rejected because they cannot impersonate the shield
module account.

What the shield ZK proof guarantees:

- The submitter is a registered, eligible voter (from the shield-managed
  voter set). Identity is *not* leaked.
- Per-domain nullifiers prevent double-voting on the same proposal.

What the commons handler still enforces:

- The target policy address exists.
- The council has not expired.
- Every inner message is on the policy's `allowed_messages` allowlist; a
  signaling proposal (no messages) needs non-empty `metadata`, as for
  `MsgSubmitProposal`.
- At most 20 anonymous proposals per council per UTC day (no proposal fee;
  the shield module pays gas).

### 11.2. Secret ballots

A group's `ballot_mode` decides how its proposals are voted: `OPEN` (the
default) with `MsgVoteProposal`, `SECRET` (every proposal a secret ballot) or
`PROPOSER_CHOICE` (`MsgSubmitProposal.secret_ballot` per proposal; asking an
OPEN group for one is `ErrBallotMode`). A proposal is one or the other, never
both: `MsgVoteProposal` is refused on a secret ballot and
`MsgAnonymousVoteProposal` on an open one. That closes the old double-vote
hole, where an anonymous vote proven only against the x/rep trust tree could
be cast by any rep member, and by a council member on top of their open vote.

**Voter snapshot.** When a secret-ballot proposal is submitted, commons
builds a `VoterTree` of the group's members: one leaf `MiMC(zk_public_key, 0)`
per member with an active x/rep ZK key, in member-address order, in a
depth-20 sparse Merkle tree with the shield circuit's hash. It is refused
(`ErrSecretBallotUnavailable`) when the members' weights differ (an anonymous
vote carries no weight; one member, one vote) or fewer than
`MinSecretBallotVoters` members have a key (5 on networks, 2 in the test
build: below that the tally all but names each vote). The tree's hashing
runs outside the store, so the build charges `VoterTreeGasPerLeaf` (2,000)
gas per keyed member on top of the metered store reads (CMN-107). The proposal records
the root, the member count and the equal weight; the tree is stored until
voting closes and served by `GetProposalVoterTree`. Later membership or key
changes do not affect a ballot already open.

**Voting.** A member proves with the existing shield circuit (no new circuit
or ceremony): membership of the snapshot (leaf metadata 0, `min_trust_level`
0) and a nullifier scoped to the proposal (domain 32), bound to the inner
message. The x/shield registration uses `PROOF_DOMAIN_GROUP_TREE`: shield asks
commons (`ShieldMerkleRoot`, the `ShieldRootResolver` interface) for the
proposal's root and refuses any other, so a trust-tree proof or a proof
against a stale or made-up tree fails, and the nullifier lets each member
vote once. The registration is immediate-mode only: a batch submission is
checked before its payload is decrypted, so its root could not be. The
commons handler checks the signer is the shield module account, the proposal
is an open secret ballot, and adds the vote to `AnonVoteTally`; the threshold
check (§6.3) then runs as for an open vote. The tally shows counts, never who
voted.

**Client flow.** Fetch `GetProposalVoterTree` whole and build the Merkle path
locally (asking a node for one member's path would tell it who is about to
vote); the tree has the shape of x/rep's `trust_tree` query, so the shield
wasm `prove()` takes it unchanged with `min_trust_level` 0 and
`"group_tree": true` (the rate-limit nullifier is then bound to the ballot,
see Limits; a proof without it fails). Submit
`MsgShieldedExec` with `proof_domain = 2`, the inner
`MsgAnonymousVoteProposal{voter: shield module account, proposal_id, option}`
and the scope `proposal_id`.

**Limits.** A small group gives little anonymity even above the minimum
(a unanimous tally names everyone's vote). Every shield exec carries a
cleartext rate-limit nullifier; for trust-tree actions it is the same for all
of one member's actions in a shield epoch. Group-tree execs (votes here and
on polls, §11.4) bind it to the ballot instead (x/shield verifies
`RateLimitEpoch = MiMC(scope element, epoch)`; x-shield-spec.md
"Rate-limit linkability"), so a member's votes on two ballots, or a vote and
the member's anonymous posts in the same epoch, carry unrelated values. No
circuit change or new ceremony was needed. What remains is metadata a client
must manage: the submitting account (use the public submitter), the fee and
gas, and timing (a vote sent in the same block as the member's other
anonymous actions invites correlation). Votes cannot be starved by other
anonymous traffic: x/shield reserves a fifth of its per-epoch fee budget for
group-tree execs and caps any one identity's share (x-shield-spec.md, fee
budget). A member whose ZK key leaks
before a ballot opens can be impersonated on that ballot; clearing the key
(`MsgClearZkPublicKey`) only protects ballots opened afterwards. A SECRET
group whose members stop meeting the requirements (unequal weights, too few
keys) cannot pass proposals until its parent or gov changes its
`ballot_mode` or membership.

What members should know (all by design):
- A member removed after a secret ballot opens keeps their leaf and can still
  vote on every ballot open at that time; a member who joins later cannot.
- Members without an active ZK key count in the body (`member_count`) but can
  never vote on a secret ballot, and in a SECRET group cannot vote at all.
  Nothing warns them: register a key (`MsgRegisterZkPublicKey`) before joining
  a SECRET body.
- A RECOVERY or COUNCIL migration clears the member's ZK key, so the
  recovered member cannot vote on a secret ballot opened during the next
  `zk_key_activation_delay`; the holder of a leaked key can still vote on
  ballots that opened before the migration (see Limits above).
- On an open poll, members who join after it opens may vote, so a tally can
  exceed `eligible_voters`.

### 11.3. Queries of anonymous tallies

`GetProposal` and `GetProposalVotes` return `anon_tally`; `tally` reports a
secret ballot's counts at the member weight.

### 11.4. Polls

A poll is a non-binding question put to a group's members; nothing executes.

- `MsgOpenPoll{creator, council_name, question, options, duration_seconds,
  secret_ballot}`: the creator must be a member and the group's term not
  expired. The question is 1-500 bytes; 2-10 options, each 1-100 bytes and
  distinct; the duration between `MinPollDuration` (1 hour on networks, 10 s
  in the test build) and 30 days. At most 20 open polls per group and 3 per
  creator (alias-aware), and at most `MaxPollOpensPerCreatorPerDay` (3)
  openings per creator per UTC day (`ErrPollRateLimit`): the opening is
  counted in `PollOpenCounts` when the poll is created and never given
  back, so cancelling a poll frees its open-poll slot but not its opening.
  The bucket is keyed by the signing address and starts afresh on a new UTC
  day. A secret poll snapshots the voters exactly like a
  secret-ballot proposal (same requirements); its `eligible_voters` is the
  snapshot's leaf count, an open poll's the group's member count. Polls do
  not follow the group's `ballot_mode`: the creator chooses.
- `MsgVotePoll{voter, poll_id, option}`: a current member of the group, one
  vote per member (a migrated key cannot vote again), final; refused on a
  secret poll. Voting is open through the deadline second.
- `MsgAnonymousVotePoll{voter, poll_id, option}`: through x/shield, proven
  against the poll's snapshot (`PROOF_DOMAIN_GROUP_TREE`, nullifier domain
  33, scope `poll_id`); refused on an open poll.
- `MsgCancelPoll{creator, poll_id}`: the creator withdraws an open poll that
  has no votes (`ErrPollHasVotes` otherwise). A cancelled poll is kept for
  `PollRetention` like a closed one. Open/cancel churn is bounded twice:
  opening a secret poll pays the voter-tree gas (§11.2), and every opening
  counts against the creator's daily `MaxPollOpensPerCreatorPerDay`.
- `MsgDeleteGroup` cancels the group's open polls.

The EndBlocker closes a poll after its deadline (status `CLOSED`, tallies
final) and prunes a closed or cancelled poll with its votes after
`PollRetention` (30 days on networks, 2 minutes in the test build). Polls
are fee-free and grant no XP. Votes are one member, one vote: member weights
do not apply.

---

## 12. Errors

| Code | Name | Meaning |
|---|---|---|
| 1100 | `ErrInvalidSigner` | Expected gov account as the sole signer for a proposal-bound message |
| 1600 | `ErrGroupNotFound` | Council/committee name not in the registry |
| 1601 | `ErrInvalidGroupSize` | Member count outside `[min_members, max_members]` |
| 1602 | `ErrRateLimitExceeded` | Vetoed by `SessionClaimHook.PreCheck` (council-policy claim) OR raised inline by `MsgSpendFromCommons` — both paths share the same `MaxSpendPerEpoch` ceiling via the EpochSpending bucket. Also raised by `MsgUpdateGroupConfig` on `update_cooldown` violations |
| 1603 | `ErrGroupNotActive` | Group is in pre-launch (shell) phase; `activation_time > now`. Vetoed by `SessionClaimHook.PreCheck` for recurring claims |
| 1604 | `ErrGroupExpired` | `current_term_expiration < now`. Vetoed by `SessionClaimHook.PreCheck` for recurring claims (the auto-pause path — schedule stays ACTIVE in session; on renewal the next claim passes) |
| 1605 | `ErrInvalidMemberWeight` | A member weight is not a positive number, or a genesis governance body was given a weight other than 1 by a signer other than gov (§3.2) |
| 1606 | `ErrGoldenShareSeat` | A membership change by a signer other than gov would remove the Commons Council's golden-share seat from the Technical or Ecosystem Council |
| 1607 | `ErrBallotMode` | An open vote on a secret ballot, an anonymous vote on an open one, or a secret ballot asked of an OPEN group |
| 1608 | `ErrSecretBallotUnavailable` | A secret ballot needs equal member weights and at least `MinSecretBallotVoters` members with a registered ZK key |
| 1609 | `ErrPollNotFound` | No such poll |
| 1610 | `ErrPollNotOpen` | The poll is closed, cancelled or past its deadline |
| 1611 | `ErrInvalidPoll` | Question, options, duration or vote option out of bounds |
| 1612 | `ErrPollLimit` | 20 open polls in the group, or 3 by this creator |
| 1613 | `ErrAlreadyVoted` | The member already voted on this poll |
| 1614 | `ErrPollHasVotes` | A poll with votes cannot be cancelled |
| 1615 | `ErrGroupHasDependents` | The group is the parent or electoral authority of another group (`MsgDeleteGroup`) |
| 1616 | `ErrPollRateLimit` | The creator already opened `MaxPollOpensPerCreatorPerDay` (3) polls this UTC day; cancelling one gives nothing back |
| 1617 | `ErrInsufficientProposalFee` | A nested `MsgSubmitProposal` (not floored by the ante) whose proposer cannot pay `proposal_fee` to the fee collector |
| 1800 | `ErrTreasuryStakeCap` | `MsgDelegateTreasury` would take all treasuries together above `TreasuryStakeCapBps` of total bonded stake |
| 1801 | `ErrValidatorOperatedByMember` | The validator's operator is a member of the delegating group or of a group above it (delegate, or redelegation destination); or the treasury already holds stake with such a validator and must move it before delegating more |
| 1802 | `ErrTooManyTreasuryValidators` | The delegation or redelegation would leave the treasury staked with more than `MaxTreasuryValidatorsPerGroup` validators |
| 1803 | `ErrNotTreasury` | The address is not the standard policy address of a registered group (nor, for reward withdrawal, a deleted group still winding down) |
| 1804 | `ErrInvalidTreasuryStake` | The amount is not positive or not in the bond denom, or the validator is not bonded |
| 1900 | `ErrProjectApprovalNotAlone` | A proposal carries `MsgApproveProjectBudget` together with another message |
| 1901 | `ErrProjectNotApprovable` | The project named by a `MsgApproveProjectBudget` proposal does not exist, is not `PROPOSED`, or cannot be read |
| 1700 | `ErrRecurringSpendNotFound` | Used internally; the wrapper layer now surfaces `codes.NotFound` for cancelled/declined schedules via projection (M9). Reserved for legacy use sites |
| 1701 | `ErrRecurringSpendInactive` | Schedule is in a terminal state. Post-migration this is the translated error for session's `ErrGrantNotFound` and `ErrGrantTerminal` returned from cancel/decline on a grant that's been deleted or already COMPLETED |
| 1705 | `ErrRecurringSpendInvalidWindow` | `start_time`/`end_time` malformed (past, out-of-order, shorter than one period). Other window errors (period below min, duration over max) bubble up as session errors — the wrapper does NOT translate them |
| 1707 | `ErrRecurringSpendUnauthorized` | Caller is not the schedule's authority (cancel) or recipient (decline). For claim mismatches the session-side `ErrRecurringPullUnauthorized` bubbles up unchanged |

Errors **removed by M10** (proto-reserved field numbers retained for
wire-compat, but no longer raised by any handler):

- `ErrRecurringSpendNotDue` (1702) — superseded by `session.ErrRecurringPullNotDue`
- `ErrRecurringSpendWindowClosed` (1703) — superseded by `session.ErrRecurringPullWindowClosed`
- `ErrRecurringSpendInvalidPeriod` (1704) — superseded by `session.ErrPeriodTooShort` / `ErrDurationTooLong`
- `ErrRecurringSpendCapReached` (1706) — superseded by `session.ErrMaxRecurringPullsExceeded`

Other errors raised inline with `cosmossdk.io/errors`'s sentinel set:

- `ErrUnauthorized` — authority/signer mismatch, anonymous-message non-shield
  caller, allowlist violation, term-expired with non-`MsgRenewGroup` content,
  policy-version mismatch (veto), `validateMsgAuthority` failure.
- `ErrNotFound` — proposal/group/category lookup miss.
- `ErrInvalidRequest` — `min_execution_period` not yet elapsed, malformed
  amount, missing required field, signaling proposal (direct or anonymous)
  with empty `metadata`.
- `ErrInvalidAddress` — `addressCodec.StringToBytes` rejection.
- `ErrLogic` — internal invariants (msg router not wired, codec failures).

---

## 13. Events

`x/commons` emits the following events (non-exhaustive sample — every
msg-server also emits a generic `message` event, and not every event
attribute is enumerated here; consult the keeper for the source of truth):

| Event | Attributes | Emitter |
|---|---|---|
| `submit_proposal` | `proposal_id`, `policy_address`, `proposer` | `MsgSubmitProposal` |
| `vote_proposal` | `proposal_id`, `voter`, `option` | `MsgVoteProposal` |
| `execute_proposal` | `proposal_id`, `executor`, `status` | `MsgExecuteProposal` |
| `submit_anonymous_proposal` | `proposal_id`, `policy_address` | `MsgSubmitAnonymousProposal` |
| `anonymous_vote_proposal` | `proposal_id`, `option` | `MsgAnonymousVoteProposal` |
| `poll_opened` | `poll_id`, `council_name`, `creator`, `deadline`, `secret_ballot` | `MsgOpenPoll` |
| `poll_vote` | `poll_id`, `voter`, `option` | `MsgVotePoll` |
| `anonymous_poll_vote` | `poll_id`, `option` | `MsgAnonymousVotePoll` |
| `poll_cancelled` | `poll_id` | `MsgCancelPoll` |
| `poll_closed` | `poll_id`, `council_name`, `tallies` (comma-separated, in option order) | EndBlocker |
| `proposal_finalized` | `proposal_id`, `status` | EndBlocker |
| `group_proposals_vetoed` | `group_name`, `executor`, `child_policy` | `MsgVetoGroupProposals` |
| `gov_proposal_emergency_cancelled` | `proposal_id`, `authority` | `MsgEmergencyCancelGovProposal` |
| `category_created` | `category_id`, `name` | `MsgCreateCategory` |
| `elastic_tenure` | `group`, `action` (`extended` \| `shortened`), `seconds` | `AfterMarketResolved` |
| `market_invalid_no_quorum` | `group`, `action` (`no quorum`) | `AfterMarketResolved` |
| `recurring_spend_scheduled` | `id`, `authority`, `recipient`, `period_seconds`, `start_time`, `end_time` | `MsgScheduleRecurringSpend` |
| `recurring_spend_claimed` | `id`, `authority`, `recipient`, `amount`, `claim_number`, `last_claim_advance` | `MsgClaimRecurringSpend` |
| `recurring_spend_canceled` | `id`, `authority`, `recipient` | `MsgCancelRecurringSpend` |
| `recurring_spend_declined` | `id`, `authority`, `recipient` | `MsgDeclineRecurringSpend` |
| `treasury_delegated` | `group`, `policy_address`, `validator`, `amount` | `MsgDelegateTreasury` |
| `treasury_undelegated` | `group`, `policy_address`, `validator`, `amount` | `MsgUndelegateTreasury` |
| `treasury_redelegated` | `group`, `policy_address`, `src_validator`, `dst_validator`, `amount` | `MsgRedelegateTreasury` |
| `treasury_rewards_withdrawn` | `policy_address`, `validator`, `amount` | `MsgWithdrawTreasuryRewards` |
| `treasury_wind_down_started` | `policy_address`, `heir` | `MsgDeleteGroup` |
| `treasury_wind_down_finished` | `policy_address`, `heir` | EndBlocker |
| `treasury_wind_down_heir_changed` | `policy_address`, `heir` | `MsgDeleteGroup` of the previous heir |
| `treasury_member_validator_unbonded` | `group`, `policy_address`, `validator`, `member`, `member_of`, `refused` (only when x/staking refused) | `MsgUpdateGroupMembers`, `MsgRenewGroup` |

---

## 14. Genesis State

Exported by `ExportGenesis`, consumed by `InitGenesis`:

```protobuf
message GenesisState {
  Params params = 1;
  repeated PolicyPermissions policy_permissions_map = 2;
  repeated Group group_map = 3;
  repeated CouncilMembers council_members = 4;          // grouped by council_name
  repeated PolicyWithAddress decision_policies = 5;     // (policy_address, DecisionPolicy)
  repeated Proposal proposals = 6;
  uint64 next_proposal_id = 7;
  uint64 next_council_id = 8;
  repeated PolicyVersionEntry policy_versions = 9;      // (policy_address, version)
  repeated ProposalVotes proposal_votes = 10;           // grouped by proposal_id
  repeated Category category_map = 11;
  uint64 next_category_id = 12;
  repeated FoundingMember founding_members = 13;        // launch-only override, not exported
  repeated EpochSpendingEntry epoch_spending = 14;      // (policy_address, epoch_day, amount)
  repeated MarketToGroupEntry market_to_group = 15;     // (market_id, group_name)
  repeated MarketTriggerEntry market_trigger_queue = 16;// (trigger_time, group_name)
  repeated string deleted_policies = 17;                // tombstoned former group policies
  repeated AnonVoteTallyEntry anon_vote_tallies = 18;   // (proposal_id, AnonVoteTally)
  repeated AnonProposalCountEntry anon_proposal_counts = 19; // (council_name, utc_day, count)
  repeated Poll polls = 20;                             // open, and closed/cancelled within retention
  repeated PollVote poll_votes = 21;                    // open votes on stored polls
  uint64 next_poll_id = 22;                             // 0 primes to 1 at import
  repeated ProposalVoterTreeEntry proposal_voter_trees = 23; // snapshots of open secret ballots
  repeated PollVoterTreeEntry poll_voter_trees = 24;    // snapshots of open secret polls
  repeated PollOpenCount poll_open_counts = 25;         // (creator, utc_day, count), one per creator
  repeated TreasuryWindDown treasury_wind_downs = 26;   // deleted groups whose stake is still unwinding (§7.2)
  repeated string treasury_stakers = 27;                // live groups that have delegated from their treasury (§7.2)
  repeated GovTallyRecord gov_tally_records = 28;       // tally records of concluded x/gov proposals (§3.8b)
}

message TreasuryWindDown {
  string policy_address = 1;  // the deleted group's standard policy address
  string heir = 2;            // parent policy that receives the unbonded SPARK; empty when the parent was x/gov
  int64 due = 3;              // when the EndBlocker next looks at the entry (unix seconds)
}
```

The poll indexes (`PollsByCouncil`, `OpenPollsByCouncil`) and `PollQueue`
are rebuilt from `polls` at import; `poll_open_counts` is imported as is (a
round trip must not grant a second daily allowance). Validation refuses
duplicate polls or votes, a poll ID outside `[1, next_poll_id)`, a tally
count that differs from the option count, an open vote on a secret poll, a
second opening bucket for the same creator (or one with an empty creator or
a negative day), and a voter snapshot for a
poll or proposal that is not an open secret ballot.

Recurring spends live in x/session and round-trip through its genesis;
commons genesis carries no recurring-spend state.

`InitGenesis`:

1. **Bootstrap** — `BootstrapGovernance` (with the optional x/name
   handles) runs only when `group_map` is empty, i.e. a fresh
   launch.
2. **Restore** — every state object above is written back into its
   collection. Sequences are reset to `next_*_id`. Groups are keyed by
   `Group.index`, their name; an empty index is refused. `PolicyToName`
   (standard and veto policies) and `VetoPolicies` are rebuilt from
   `group_map`, and the `ProposalQueue` from the open proposals, so a
   restored group is fully usable (proposals, spend gates, session claim
   hook). The anonymous vote tallies and the per-(council, UTC day)
   anonymous-proposal counters are restored with their full key, so a
   round trip neither hides tallies from proposal queries nor grants a
   second daily allowance.

`ExportGenesis` emits members and votes in store order (deterministic). The
`Groups` collection key is authoritative: each exported group's `index` is
set from its key (both group constructors also store it).

`GenesisState.Validate` checks, when `group_map` is non-empty: no empty
group index, no policy or veto address claimed by two groups (it would
collide in `PolicyToName`), and every `council_members` entry names an
imported group. It also rejects duplicate anonymous tallies and counters,
a `treasury_wind_downs` entry with a malformed address or a policy
listed twice (the queue round-trips through genesis), and a
`treasury_stakers` entry that is malformed, listed twice or also winding
down, and a `gov_tally_records` entry (§3.8b; exported because it is history
no other state can rebuild) that names proposal 0 or repeats a proposal,
has no valid `bonded_tokens` or a negative `height`, or holds an empty
`replaced_params` entry or two for the same message.
A launch genesis (empty `group_map`) has nothing to cross-check: the
bootstrap builds the groups.

---

## 15. Security Considerations

- **Single proposal pipeline**: all proposal/voting/policy state lives in
  `x/commons`, with no parallel proposal module routing transactions.
  Submit/Vote/Execute always go through this module's keeper and ante
  decorator, so authority and permission checks can't be sidestepped via a
  separate path.
- **Per-message signer cross-check**: `validateMsgAuthority` runs on every
  inner message in `ExecuteProposal`. A malicious proposer cannot embed a
  `MsgUpdateParams{authority: gov}` inside a Commons Council proposal to
  impersonate gov.
- **Cumulative spending limit**: `EpochSpending[(policy_address, epoch_day)]`
  accumulates within a UTC day. A council that spent up to its limit
  yesterday cannot resume spending today via dust-sized proposals — every
  `MsgSpendFromCommons` re-reads the cumulative total.
- **Policy-version-bump veto**: avoids a quadratic scan of
  `ProposalsByCouncil` to invalidate all pending proposals. Each proposal
  is closed `VETOED` lazily where its stale `policy_version` is next seen:
  a vote is refused, the EndBlocker closes it at its voting or execution
  deadline, and an execute attempt closes it at once (§6.2, §6.4, §6.5).
  Marking every proposal at veto time would need a per-council index of
  open proposals and charge the vetoer for a walk the vetoed council could
  inflate by flooding proposals.
- **Invariants** (`x/commons/keeper/invariants.go`, run by app's
  `TestInvariants`): every group policy (and veto policy) indexes back to its
  group and every index entry names a live group; every group has between 1
  and `max_members` members, and an operational group (`OperationalMembers`
  = 2 seats or more, the one-way ratchet of docs/security-hardening.md) has
  at least `min_members` (a committee seeded with the founder alone is
  below its minimum by design until its first add); a golden-share seat
  weighs exactly the sum of the other members.
- **Term-expired escape hatch**: an expired council can still execute a
  proposal whose only inner message is `MsgRenewGroup`. Any other content
  in the same proposal makes the entire execute reject. This prevents an
  expired-but-still-accepted proposal from sneaking a payload through
  while the parent's renewal is pending.
- **Cycle detection at register-group / update-group-config**: parent
  pointers are validated against the existing graph before persisting.
  The chain cannot end up in a state where governance authority loops
  back on itself.
- **Anonymous-proposal funnel**: `MsgSubmitAnonymousProposal` is
  *only* accepted when the on-tx signer is the x/shield module account.
  This is the gateway condition — no individual user can directly call
  these messages, even if they own the shield-bound DREAM stake.
- **Proposal fee disincentive**: every top-level `MsgSubmitProposal` needs
  `Params.proposal_fee` in tx fees, once per proposal in the tx, and a
  nested one (x/vault inner message, policy execution) is charged the same
  fee by the handler from its proposer (§6.1), so no executor submits for
  free. Anonymous proposals are fee-free but capped at 20 per council per
  day; polls are fee-free but capped per group, per creator and per
  creator per UTC day (§11.4).
- **Forbidden messages**: `ForbiddenMessages` (refused in every allowlist,
  even by gov) covers the delegation escapes: x/session `MsgCreateGrant`,
  `MsgCreateSession`, `MsgExecSession`, every x/vault message,
  x/shield `MsgShieldedExec`, x/guardian `MsgExec`, plus the authz/group
  and consensus entries. A policy holding one could hand its powers or
  treasury to a single key and act without a proposal per action. The raw
  staking messages (`MsgDelegate`, `MsgBeginRedelegate`,
  `MsgCancelUnbondingDelegation`, `MsgCreateValidator`) are forbidden too:
  a treasury stakes only through the wrappers of §7.2.
- **Treasury stake is bounded**: the treasuries hold most of the supply, so
  their stake is capped at 20% of total bonded stake, has no x/gov voting
  power, counts against the group's epoch spend limit, and cannot go to a
  validator operated by a member of the group or of a group above it
  (§7.2). Treasury stake is exposed to slashing like any delegation.
- **Group registration is bounded**: only gov or the Commons Council
  registers groups, and a council can delegate only what it holds (§7).
- **Deleted groups stop paying**: `MsgDeleteGroup` revokes the group's
  session grants, tombstones its policies (the claim hook fails closed) and
  sweeps its treasury to the parent.
- **Two-policy split limits blast radius**: a compromised standard policy
  cannot itself bump or reuse its veto policy. The veto policy is
  separately governed — its `DecisionPolicy` can require the founder's
  golden share and a different threshold.
- **Recurring spends cannot bypass per-epoch rate limit**:
  `MsgClaimRecurringSpend` shares the `CheckSpendPreconditions` helper
  with `MsgSpendFromCommons`, so every claim increments the same
  `EpochSpending[(policy_address, epoch_day)]` total. A 100-year
  schedule cannot drain treasury faster than `MaxSpendPerEpoch` per
  UTC day, and catch-up claims (multi-period in one block) self-throttle
  against the same ceiling.
- **Recurring spends auto-pause on term expiration**: a council whose
  term has expired can no longer fund claims (`ErrGroupExpired`). The
  schedule remains `ACTIVE` in storage; renewal via `MsgRenewGroup`
  re-opens the gate. This matches the spend-power semantics of the
  expired-zombie state — recurring authority is not a way to spend past
  a confidence-vote slashing.
- **Recurring spend duration cap**: `Params.max_recurring_duration_seconds`
  defaults to 1 year, aligning with the typical council term. A captured
  council cannot plant 99-year commitments; the next council either
  inherits the schedule (and can cancel it via proposal) or, more
  commonly, has to re-approve a fresh schedule.
- **Per-authority schedule cap**: `Params.max_active_recurring_spends_per_group`
  bounds state-bloat from a fan-out of dust schedules. Cap is enforced
  by an O(1) counter (`ActiveRecurringSpendCount`) that decrements on
  Cancel / Decline / Completed.
- **Recipient escape hatch**: `MsgDeclineRecurringSpend` lets a
  recipient permanently opt out without involving the council — useful
  when someone leaves a role. The council can re-schedule (under a new
  id) to designate a successor.
- **Cancel requires same-council proposal**: `MsgCancelRecurringSpend`
  rejects with `ErrRecurringSpendUnauthorized` if the signer is not the
  schedule's authority. This means a captured *peer* council cannot
  unilaterally kill another council's commitments — only the same body
  that voted for the schedule (or its parent via group-config) can.

---

## 16. Testing

E2E coverage lives in `test/commons/`:

- `setup_test_accounts.sh` — provisions Alice/Bob/Carol/Dave keys and
  funds the Commons Council policy with proposal-fee headroom.
- `interim_council_test.sh` — installs a "dictator" via gov, then
  restores the original council, exercising emergency replacement.
- `group_lifecycle_test.sh` — creates a 60-second-term sub-committee,
  updates its config, waits past expiration, renews. Confirms the
  expired-council escape hatch (only `MsgRenewGroup` permitted).
- `group_member_update_test.sh` — adds/removes members; verifies
  `update_cooldown` throttling.
- `group_security_test.sh` — drives `MsgVetoGroupProposals` and the
  veto-policy version-bump path.
- `policy_lifecycle_security_test.sh`, `policy_permissions_test.sh` —
  permission allowlist invariants and the unauthorised-message rejection
  path.
- `unauthorized_handover.sh`, `unauthorized_spend_msg.sh` — drive
  privilege-escalation attacks against `validateMsgAuthority`.
- `executive_veto_test.sh`, `social_veto_vote_test.sh`,
  `parent_veto_test.sh`, `veto_vote_test.sh` — every veto pathway.
- `tech_upgrade_golden_share.sh` — Tech Council `MsgForceUpgrade` requires
  the Commons Council's golden-share vote; verifies the upgrade plan is
  staged via `x/upgrade`.
- `fire_council_test.sh` — gov-driven full council replacement.
- `anon_test.sh` — anonymous proposal via shield; anonymous votes refused.
- `treasury_spend.sh` — `MsgSpendFromCommons` with cumulative cap
  enforcement.
- `treasury_staking_test.sh` — treasury staking through committee
  proposals: a member's validator refused, a delegation to an outside
  validator, the stake cap, the raw `MsgDelegate` refused, reward
  withdrawal by a non-member, undelegation. `go test ./app -run
  TestTreasuryStakingEndToEnd` covers the x/gov tally and the wind-down of
  a deleted group's stake against the real staking module, from the default
  genesis (no snapshot). The simulation delivers all four messages
  (`x/commons/simulation/treasury_staking.go`): the three policy-signed ones
  through group proposals, with the member-validator rule, the cap and the
  staked balance prechecked.
- `recurring_spend_test.sh` — full lifecycle: gov-lowers the period min,
  schedules via Commons Operations Committee proposal, waits one period,
  recipient claims, verifies cadence enforcement (claim-too-soon), exercises
  the `--authority`/`--recipient` query filters, cancels via follow-up
  proposal, and confirms post-cancel claim is rejected.
- `recurring_spend_validation_test.sh` — schedule-time validation
  matrix: period below `min_recurring_period_seconds`, end_time before
  start_time, duration over `max_recurring_duration_seconds`, window
  shorter than one period, note over the 256-char cap. Each failure is
  verified by submitting the malformed proposal and inspecting the
  execution failure.
- `recurring_spend_security_test.sh` — authority/recipient invariants:
  wrong-recipient `MsgClaimRecurringSpend` rejects with
  `ErrRecurringSpendUnauthorized`, a peer council's
  `MsgCancelRecurringSpend` against another council's schedule rejects,
  and `MsgDeclineRecurringSpend` from a non-recipient rejects. Also
  exercises the recipient-decline graceful-exit path.
- `category_test.sh` — `MsgCreateCategory` permission matrix.
- `fee_update_test.sh` — `MsgUpdateParams` round-trip.
- `project_admin_recusal_test.sh`: a project admin seated on the Commons
  Council votes yes on `MsgApproveProjectBudget` with one other member and
  the proposal stays `SUBMITTED` (1 of 2 instead of 2 of 3); the last seat
  passes it.

The verifier `test/run_all_tests.sh::verify_test_params` reads the Commons
Council's `min_execution_period` via `q commons get-decision-policy` to
detect test-vs-production builds before any suite runs (see
`docs/testing-params-setup.md`).

Unit tests cover keeper logic at `x/commons/keeper/*_test.go`, including
`end_block_proposals_test.go` for both percentage and threshold policy
types and `msg_server_proposals_test.go` for the early-acceptance path.
Recurring-spend coverage lives in
`msg_server_recurring_spend_test.go` (validation matrix, happy path,
catch-up + rate-limit interaction, term-expiry auto-pause/auto-resume,
cancel/decline, cap enforcement, completion flip),
`spend_preconditions_test.go` (the shared gating helper in isolation),
`query_recurring_spend_test.go` (filter mutually-exclusive enforcement
and index-backed pagination), and `genesis_test.go` (round-trip of
schedules + recomputation of `ActiveRecurringSpendCount`).

Simulation operations are registered in
`x/commons/simulation/recurring_spend.go` for fuzz-style coverage in
sim test runs (`make test-sim-nondeterminism`).
