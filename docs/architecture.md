# Spark Dream Architecture

## System Overview

Spark Dream implements a hierarchical, reputation-based, and market-assisted governance architecture known as **"Three Pillars Governance"**.

This system moves beyond simple token-voting by delegating authority to specialized councils ("Pillars"), ensuring they have guaranteed funding, and holding them accountable via prediction markets ("Futarchy"). The architecture is extended with a reputation-based coordination layer, content platforms for community discourse, identity management, and privacy-preserving anonymous actions via zero-knowledge proofs.

All content on the chain is public domain: submitting it dedicates it under CC0 1.0, and federation admits only content that is already public domain (CC0 or the Public Domain Mark). The license is a compiled constant, not a parameter. See [content-license.md](content-license.md).

```
┌─────────────────────────────────────────────────────────────────────────┐
│                           SPARK DREAM                                   │
│                        Cosmos SDK Appchain                              │
│                                                                         │
│  20 custom modules · Dual tokens (SPARK/DREAM) · Shielded execution     │
└─────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────┐
│                    FOUNDATION LAYER (Genesis-Sealed)                    │
├─────────────────────────────────────────────────────────────────────────┤
│  x/identity                       x/guardian                            │
│    │                                │                                   │
│  Per-Chain Token Identity         Authority Proxy for SDK Modules       │
│  (bond_denom, dream_denom,        (auth, bank, mint, staking,           │
│   symbols, decimals)                distribution, gov, slashing,        │
│  Genesis-only immutable —           consensus)                          │
│  no Msg surface                   Field-filtered MsgUpdateParams        │
│  BankKeeperWithIdentityGuard      Hard-rejects MsgCommunityPoolSpend    │
│    panics on post-seal             (spending must flow x/split)         │
│    metadata mutation              Allowlist (not denylist), single      │
│  Five module invariants             MsgExec entrypoint, immutable       │
│                                     field locks                         │
└─────────────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                         GOVERNANCE LAYER                                │
├─────────────────────────────────────────────────────────────────────────┤
│  x/gov (SPARK)     x/commons (Councils)       x/futarchy (Markets)      │
│       │                   │                          │                  │
│  Parameter         Three Pillars              Elastic Tenure            │
│  Changes →         Governance                 Confidence Markets        │
│  x/guardian        (host of RecurringSpend                              │
│                     wrappers over x/session)                            │
└─────────────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                         ECONOMIC LAYER                                  │
├─────────────────────────────────────────────────────────────────────────┤
│  x/distribution          x/split              x/ecosystem               │
│       │                     │                      │                    │
│  15% Revenue Tax     Council Treasuries      Ecosystem Treasury         │
│  to Community Pool   (50/30/20 split)        (Governance-gated)         │
└─────────────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                       COORDINATION LAYER                                │
├─────────────────────────────────────────────────────────────────────────┤
│  x/rep                     x/season                 x/reveal            │
│    │                         │                        │                 │
│  Members, DREAM            Seasonal Resets          Progressive         │
│  Reputation, Initiatives   Gamification (XP,        Open-Source         │
│  Stakes, Challenges          Guilds, Quests)        Tranched Funding    │
│  Content Challenges        Retro Public Goods                           │
│  Trust Tree, ZK Keys       Nominations                                  │
└─────────────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                     CONTENT & DISCUSSION LAYER                          │
├─────────────────────────────────────────────────────────────────────────┤
│  x/blog                  x/forum                  x/collect             │
│    │                       │                        │                   │
│  Posts, Replies          Threads, Categories      Curated Collections   │
│  Reactions               Sentinel Moderation      Collaborators         │
│  Ephemeral TTL           Bounties, Post Stakes    Curator Bonding       │
│  Pin/Hide System         Appeals, Archival        Endorsements          │
│  Shield-Aware            Shield-Aware             Shield-Aware          │
│                                                                         │
│  x/artifact                                                             │
│    │                                                                    │
│  NFT Classes and Editions, Inbox Receive Policies, Listings, Offers,    │
│  Auctions, Rentals, Crafting, Renderers (x/gnovm)                       │
└─────────────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                       IDENTITY & PRIVACY LAYER                          │
├─────────────────────────────────────────────────────────────────────────┤
│  x/name              x/session              x/shield                    │
│    │                   │                      │                         │
│  Human-Readable      Session Keys           Unified Privacy Layer       │
│  Names               Scoped Delegation      MsgShieldedExec (single     │
│  Dispute Resolution  Integrated Fee           entry for all anon ops)   │
│  Scavenging          Delegation             ZK Proof Verification       │
│                      Replaces authz/        TLE Threshold Encryption    │
│                        feegrant             Module-Paid Gas             │
│                                             Centralized Nullifiers      │
│                                                                         │
│  x/vault                         x/storage                              │
│    │                               │                                    │
│  Shared Keyless Accounts         Paid Permanent Copies on Arweave       │
│  Weighted, Rotatable Signers     Operator and Scanner Approvals         │
│  On-Chain Approvals              Escrowed Copy Fee                      │
└─────────────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                      ACCOUNTABILITY LAYER                               │
├─────────────────────────────────────────────────────────────────────────┤
│  x/service                                                              │
│    │                                                                    │
│  SPARK-Bonded Off-Chain Operators (federation bridges, content          │
│    scanners, storage operators, chain archivers)                        │
│  Per-Service-Type Configs        Two-Tier Slashing (controller / jury)  │
│  Underfunded → UNBONDING grace   Per-Peer Controllers (Decision 2)      │
│  Tier-1 Escrow + Contest         OpenSystemReport (privileged callers)  │
│  ServiceHooks: Dissolved /       ReportTimeoutAction: DISMISS / ESCALATE│
│    Retired / Underfunded /       Recurring-spend cancel on dissolve     │
│    ReFunded                        (via x/commons hook)                 │
└─────────────────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                         FEDERATION LAYER                                │
├─────────────────────────────────────────────────────────────────────────┤
│  x/federation                                                           │
│    │                                                                    │
│  Cross-Chain Content Exchange    Identity Linking (IBC + bridges)        │
│  Content Verification (verifiers)Reputation Bridging (IBC)               │
│  ActivityPub / AT Protocol       BridgeBindings (endpoint + stats);      │
│    Bridges (off-chain relayers)    bond/status/slash owned by x/service  │
│  Community-Pool Pay (SPARK)      Sovereignty-First (bilateral only)      │
│  Anonymous arbiter quorum        No cross-chain tokens (SPARK/DREAM)     │
│    (x/shield)                    Verifiers: DREAM-bond via x/rep         │
└─────────────────────────────────────────────────────────────────────────┘
```

## Module Inventory

| Module | Messages | Queries | EndBlocker | BeginBlocker | Purpose |
|--------|----------|---------|------------|--------------|---------|
| x/commons | 32 | 21 | 4 phases | — | Three Pillars governance, anonymous proposals, RecurringSpend wrappers (host in x/session) |
| x/split | 1 | 3 | — | BeginBlock | Automated revenue distribution |
| x/futarchy | 7 | 4 | Yes | — | LMSR prediction markets, elastic tenure |
| x/ecosystem | 2 | 1 | — | — | Governance-gated ecosystem treasury |
| x/rep | 75 | 97 | Yes (capped phases) | Yes | Reputation, DREAM, projects and initiatives (DREAM minted, SPARK escrowed by treasuries and sponsors), tags, bonded roles, juries, trust tree, ZK keys, member key migration |
| x/season | 42 | 68 | Yes | Yes (phases) | Seasons, XP, guilds, quests, retro funding |
| x/reveal | 10 | 11 | Yes | — | Progressive open-source, tranched funding |
| x/blog | 20 | 15 | 2 phases | — | Blog posts, replies, reactions; strict-separation Pin / MakePermanent; membership-driven promotion queue |
| x/forum | 40 | 50 | Yes (capped phases) | — | Discussion threads, moderation, bounties |
| x/collect | 31 | 26 | 8 phases | — | Curated collections, curation, endorsements |
| x/name | 12 | 8 | — | Yes | Human-readable identity registry |
| x/shield | 5 | 18 | Yes | Yes | Shielded execution, ZK proofs, TLE, DKG |
| x/session | 13 | 10 | 3 passes | — | Unified grant registry (SessionKey / RecurringPull / SpendingAllowance / ScheduledOneshot / SignIn), grantee consent, claim hooks |
| x/service | 15 | 12 | Yes (gas-bounded sweeps) | — | SPARK-bonded off-chain operators (federation bridges, content scanners, storage operators, chain archivers); two-tier slashing, per-operator controllers, system reports, liveness checkpoints |
| x/federation | 28 | 20 | 12 phases | Yes | Cross-chain content, reputation bridging, identity linking, verification (bridge bond/slash delegated to x/service) |
| x/identity | 0 | 3 | — | — | Per-chain identity (bond_denom, dream_denom, symbols, decimals); genesis-only immutable, no Msg surface |
| x/guardian | 1 | 1 | — | — | Authority proxy for SDK modules (auth, bank, mint, staking, distribution, gov, slashing, consensus); single `MsgExec` with per-msg-type field filters |
| x/artifact | 68 | 44 | Yes | — | Clean-room NFT classes and editions, inbox receive policies, listings, offers, auctions, rentals, crafting, renderers |
| x/vault | 10 | 10 | Yes | — | Shared keyless accounts with weighted, rotatable signers and on-chain approvals |
| x/storage | 18 | 14 | Yes | — | Paid permanent copies of off-chain files on Arweave: requests, escrowed copy fee, operator and scanner approvals |
| x/sparkdream | 1 | 2 | — | — | Namespace anchor; hosts the chain-wide `content_license` query |
| x/common | — | — | — | — | Shared types (tags, flags, moderation, media labels, content license); not a module |

Message and query counts are the `rpc` entries of each module's `tx.proto` and `query.proto`.

## Core Module Architecture

### x/commons (The Orchestrator)

**Purpose:** Central engine for the "Three Pillars" governance, native proposal system, and anonymous governance. Full specification at [`docs/x-commons-spec.md`](x-commons-spec.md).

**Mechanism:** Native `Group` structure with built-in proposal lifecycle (submit → vote → execute) — this module owns council identity, voting rules, and proposal state with no external proposal-module dependency.

**Key Logic (MsgRegisterGroup):**
- **Hierarchy:** Enforces parent-child trust chains (Gov → Council → Committee) and prevents cyclic dependencies.
- **Funding:** Automatically registers the group with `x/split` to receive `FundingWeight` share of revenue.
- **Accountability:** Initializes "Elastic Tenure" by triggering the first "Confidence Vote" market via `x/futarchy`.
- **Permissions:** Uses `AllowedMessages` to restrict council powers (e.g., only the Technical Council holds `MsgForceUpgrade`).

**Paying contributors from a treasury:** the three councils and their Operations Committees hold x/rep's `MsgApproveProjectBudget` and `MsgSponsorInitiative` / `MsgReclaimSponsorship`. When one of them approves a project with `approved_spark`, or sponsors an initiative, x/rep calls commons' `CheckSpendPreconditions` before it moves the SPARK, so the amount passes the same gates as `MsgSpendFromCommons` (activation, term, `MaxSpendPerEpoch`: 10,000 SPARK per epoch for an Operations Committee and 500,000 for a council at the bootstrap values) and is debited from the same epoch bucket.

**Native Proposals:** `SubmitProposal` → `VoteProposal` → `ExecuteProposal` with early acceptance when threshold met, configurable `MinExecutionPeriod`.

**Anonymous Governance:** `SubmitAnonymousProposal` and the secret-ballot votes `AnonymousVoteProposal` / `AnonymousVotePoll` are shield-aware messages routed via x/shield's `MsgShieldedExec`. A secret ballot is proven against a snapshot of the group's members (`PROOF_DOMAIN_GROUP_TREE`), and a proposal is voted either openly or by secret ballot, never both. Groups also run non-binding polls (`MsgOpenPoll`).

**Recurring Spends (hosted in x/session as RECURRING_PULL grants):** `MsgScheduleRecurringSpend` / `MsgCancelRecurringSpend` / `MsgClaimRecurringSpend` / `MsgDeclineRecurringSpend` are wire-compatible wrappers over the unified grant registry — `Schedule → CreateGrantOnBehalfOf`, `Cancel → RevokeGrantInternal`, `Decline → DeclineGrantInternal`, `Claim → ClaimRecurringPullForGrantee`. The legacy `RecurringSpends*` collections and the three duplicated params (`MinRecurringPeriodSeconds`, `MaxRecurringDurationSeconds`, `MaxActiveRecurringSpendsPerGroup`) are gone ([params.proto](../proto/sparkdream/commons/v1/params.proto) is down to `proposal_fee = 1`). Council activation, term-expiry, and per-epoch rate-limit gates apply to every council-policy claim via `SessionClaimHook` (PreCheck + PostCommit). Cancelled and declined schedules return `NotFound` post-migration — audit trail is the `grant_revoked` / `grant_declined` events.

**DREAM Treasury Accounting (x/rep keeper):** `MintToTreasury` (enforces per-epoch cap, advances `SeasonMinted` + `SeasonTreasuryInflow`), `PayDREAMFromTreasuryFirst` (drains treasury when the flag is on, mints shortfall, fires referral on the combined total via `referralMintingKey` guard), `CreditDREAM` (mint-cap-free, referral-silent, emits `credit_dream{source=treasury}`), `AddToTreasury` / `SpendFromTreasury` advance inflow/outflow counters. Wired into `CompleteInitiative` (10% treasury share now actually credited) and into both interim payment paths + x/season's retro-PGF distribution via `PayRetroPgfReward`.

**Messages (32):** `update_params`, `spend_from_commons`, `emergency_cancel_gov_proposal`, `create_policy_permissions`, `update_policy_permissions`, `delete_policy_permissions`, `register_group`, `renew_group`, `update_group_members`, `update_group_config`, `force_upgrade`, `delete_group`, `veto_group_proposals`, `submit_proposal`, `vote_proposal`, `execute_proposal`, `submit_anonymous_proposal`, `anonymous_vote_proposal`, `create_category`, `delete_category`, `schedule_recurring_spend`, `cancel_recurring_spend`, `claim_recurring_spend`, `decline_recurring_spend`, `open_poll`, `vote_poll`, `anonymous_vote_poll`, `cancel_poll`, `delegate_treasury`, `undelegate_treasury`, `redelegate_treasury`, `withdraw_treasury_rewards`

**Queries (21):** `params`, `get_policy_permissions`, `list_policy_permissions`, `get_decision_policy`, `list_decision_policies`, `get_group`, `list_groups`, `get_council_members`, `get_proposal`, `list_proposals`, `get_proposal_votes`, `get_category`, `list_category`, `get_recurring_spend`, `list_recurring_spends`, `get_poll`, `list_polls`, `get_poll_votes`, `get_proposal_voter_tree`, `get_poll_voter_tree`, `treasury_stake`

The `get_decision_policy` and `list_decision_policies` queries expose each council policy's voting rules — `policy_type` ("percentage" or "threshold"), `threshold`, `voting_period` (seconds), and `min_execution_period` (seconds between acceptance and earliest execution). These complement `get_policy_permissions` (allowed message types per policy) and round out the public surface for council configuration: every council has a `Group` (identity), `PolicyPermissions` (what it can do), and a `DecisionPolicy` (how it votes).

**EndBlocker (4 phases):**
1. Proposal finalization — tallies votes for proposals past their voting deadline and sets status to ACCEPTED or REJECTED
2. Poll closing — closes non-binding polls past their end time
3. Treasury wind-downs — unbonds the stake of deleted groups and sweeps it to the parent
4. Market trigger queue — schedules and fires futarchy confidence vote markets for groups

### x/split (The Treasury)

**Purpose:** Automated revenue distribution engine.

**Mechanism:**
- **Shares:** Manages a registry of `Share` objects (Address + Weight).
- **Distribution Loop:** Runs in `BeginBlock` (via [x/split/module/module.go](x/split/module/module.go)). It distributes the Community Pool's bond denom (SPARK) by weight; foreign denoms donated to the pool are not distributed and stay there for `x/gov`.
- **Calculation:** Distributes funds to shareholders proportional to their weight: `(Balance × ShareWeight) / TotalWeight`.
- **Optimization:** Includes a "dust protection" check (in [x/split/keeper/split.go](x/split/keeper/split.go)) to skip insignificant transfers and save gas.

**Integration:** `x/commons` registers council policy addresses here, ensuring they automatically receive their allocated funding (e.g., 50% for Commons, 30% for Technical, 20% for Ecosystem).

**Messages (1):** `update_params`

**Queries (3):** `params`, `get_share`, `list_share`

### x/futarchy (The Accountability Engine)

**Purpose:** Implements "Elastic Tenure" via prediction markets.

**Mechanism:**
- **LMSR AMM:** Logarithmic Market Scoring Rule automated market maker with gas-metered exp/ln calculations.
- **Confidence Markets:** The system automatically creates "Confidence Vote" prediction markets for each council.
- **Elastic Tenure Hook:** When a market resolves, a hook in `x/commons` adjusts the council's term:
  - **High Confidence (YES):** Term extended by **20%**.
  - **Low Confidence (NO):** Term slashed by **50%** (potentially triggering immediate re-election).
- **Two-tier authorization:** Governance + ops committee for market management.

**Messages (7):** `create_market`, `trade`, `redeem`, `withdraw_liquidity`, `cancel_market`, `update_params`, `update_operational_params`

**Queries (4):** `params`, `get_market`, `list_market`, `get_market_price`

**EndBlocker:** Resolves expired prediction markets on the time-weighted YES price (YES/NO/INVALID) and calls `AfterMarketResolved` hooks to adjust council tenure via x/commons.

### x/ecosystem (Ecosystem Treasury)

**Purpose:** Independent governance-gated spending from the ecosystem module account.

Separate from the `x/split` distribution pipeline, this module holds funds for ecosystem grants and partnerships, spending only via `x/gov` authority. It is dormant by design: nothing funds it except direct bank sends to the module address (no genesis allocation, no x/split share), and its scaffold-injected staking keeper is unused (see [x/ecosystem/README.md](../x/ecosystem/README.md)).

**Messages (2):** `spend`, `update_params`

## Foundation Layer

### x/identity (Per-Chain Identity)

**Purpose:** Single source of truth for a federated Spark Dream chain's identity — bond_denom (e.g. `uspark.sparkdream`), dream_denom (e.g. `udream.sparkdream`), display symbols, decimals, founded_at. Chosen at genesis, immutable forever. Full specification at [`docs/x-identity-spec.md`](x-identity-spec.md).

**Key Features:**
- **Genesis-only immutable.** Zero `Msg*` mutation surface. Renaming a chain's native token post-launch is architecturally impossible.
- **Two-record seal.** `identity` (mutable read path) and `sealed_identity` (immutable reference written exactly once at `InitGenesis`). `ExportGenesis` errors if the live record has drifted from the sealed one.
- **Pre-init sentinel substitution.** Standalone `genesisinit` package rewrites `%BOND_DENOM%` / `%DREAM_DENOM%` placeholders in the raw genesis JSON before any module loads, and purges legacy `uspark` / `udream` / `dream` / `stake` entries from `bank.denom_metadata`.
- **SDK params writethrough.** At genesis, writes `staking.bond_denom` and `mint.mint_denom` so off-the-shelf wallets and REST tooling work unchanged.
- **DenomMetadata bootstrap.** Seeds `x/bank` `DenomMetadata` for both native tokens so wallets render `SPARK` / `DREAM` (uppercase Symbol) instead of raw denom strings.
- **`BankKeeperWithIdentityGuard`** wrapper at the app layer (`app/bank_guard.go`) intercepts `SetDenomMetaData` and panics with `ErrIdentityImmutable` if any post-seal write mutates the native bond/dream `Symbol`/`Display`. Closes §14.6 attack where a gov upgrade-handler could rewrite the user-visible token name post-launch.
- **Five module invariants** (run by `app/invariants_test.go`; x/crisis is not wired): `identity-initialized`, `canonical-fields` (mutable vs sealed), `bank-metadata-present`, `bank-metadata-canonical` (Symbol/Display drift), `sdk-params-aligned` (warning-grade).
- **Init ordering:** placed between `auth` and `bank` so the sealed record exists before bank's first `SetDenomMetaData`.
- **Panic-on-pre-genesis-read.** Keeper accessors `BondDenom(ctx)` / `DreamDenom(ctx)` panic if called pre-genesis — deliberate, prevents silent fallback to hardcoded literals.

**Messages (0):** No Msg service. `RegisterInterfaces` is an intentional no-op.

**Queries (3):** `chain_identity` (full record), `bond_denom`, `dream_denom`

**No BeginBlocker / EndBlocker.** Pure genesis-only writes + read-served queries.

### x/guardian (Authority Proxy)

**Purpose:** Owns the `Authority` address for sensitive SDK modules (auth, bank, mint, staking, distribution, gov, slashing, consensus) and routes gov-submitted `MsgUpdateParams` (and friends) through per-msg-type field filters before dispatch.

**Key Features:**
- **Single `MsgExec` entrypoint** accepting `google.protobuf.Any` inner msg. On accept, the filter overwrites the inner msg's `Authority` with guardian's module address and routes via `baseapp.MessageRouter`.
- **Hard-coded allowlist** of routable msg types — chain upgrade required to change. Unknown inner msg types are rejected with `ErrInnerMsgNotAllowed` (allowlist, not denylist).
- **Per-msg-type field filters** lock immutable fields and enforce bounds on tunable ones:
  - `mint.MsgUpdateParams`: `inflation_min`, `inflation_max`, `inflation_rate_change`, `goal_bonded`, `mint_denom` rejected; `blocks_per_year` bounded to `[3,153,600, 63,072,000]`, ±50% per change and at most one change per 7 days.
  - `staking.MsgUpdateParams`: `bond_denom` rejected; `unbonding_time` in `[7d, 60d]` and at least the evidence age, `max_validators ≥ 20`, `max_entries ≥ 7`, `historical_entries ≤ 100k`, `min_commission_rate ≤ 0.2`.
  - `bank.MsgUpdateParams`: `default_send_enabled` must stay true.
  - `bank.MsgSetSendEnabled`: rejects toggles that would disable send on native bond/dream denoms.
  - `distribution.MsgUpdateParams`: `community_tax` clamped to `[0.05, 0.25]`.
  - **`distribution.MsgCommunityPoolSpend`: hard reject** — community pool spending must flow through x/split.
  - `gov.MsgUpdateParams`: voting periods within `[6h, 28d]` / `[1h, 28d]`, `max_deposit_period ≤ 28d`, `quorum` `[0.2, 0.5]`, `threshold` `[0.5, 0.67]`, `veto_threshold` `[0.2, 0.5]`, `expedited_threshold ≥ 0.667`, `min_deposit_ratio` `[0.001, 1]`, native `min_deposit ≥ 5 SPARK` and expedited at least that.
  - `slashing.MsgUpdateParams`: `slash_fraction_double_sign` `[0.01, 0.33]`, `slash_fraction_downtime` `[1e-5, 0.05]`, `min_signed_per_window` `[0.05, 0.95]`, jail `[10m, 30d]`, `signed_blocks_window` `[100, 1M]`.
  - `auth.MsgUpdateParams`: gas costs and `tx_sig_limit` within compiled floors and ceilings (`tx_sig_limit ≥ 7` for native multisig).
  - `consensus.MsgUpdateParams`: `block.max_bytes ≥ 200k`, `block.max_gas` in `[1M, 1B]` (`-1` refused), `evidence.max_age_num_blocks ≥ 1k`, `evidence.max_age_duration` in `[1h, unbonding_time]`, `validator.pub_key_types` must include `ed25519`.
- **Fail-closed** on missing late-bound keepers: filters that need an identity/mint/staking keeper return `ErrIdentityNotSealed` / `ErrImmutableField` until wired.
- **Almost no state.** One item (the last `blocks_per_year` change time, for its cooldown), empty genesis, no invariants, no ante handler — enforcement is purely through the Msg server.
- **Authority module name resolution.** Authority passed as the bare module name `"guardian"` (not a pre-computed bech32 string) so depinject resolves it *after* `sdk.SetBech32PrefixForAccount` seals the prefix.

**Messages (1):** `exec`

**Queries (1):** `allowed_msgs` — sorted list of routable inner msg type URLs

**No BeginBlocker / EndBlocker.**

## Coordination Layer

### x/rep (Reputation & Coordination)

**Purpose:** Primary module for the reputation-based task system, member lifecycle, and DREAM token economics.

**Key Features:**
- **Member lifecycle:** Invitation-based membership with 5 trust levels and "zeroing" instead of banning
- **DREAM token:** Minting via initiative completion, burning via slashing/decay/transfer tax, limited transfers (tips, gifts to invitees, initiative bounties)
- **Reputation:** Per-tag scores with seasonal resets, anti-gaming caps (0.5%/epoch decay, 35% max conviction share, 50 rep/tag/epoch cap)
- **Forum-earned reputation:** A second per-tag pool (`Member.forum_rep_per_tag`) credited by x/rep content reputation (a conviction stake on a post, reply, dream or collection earns its author per-tag reputation each rep epoch: ESTABLISHED+ stakers only, bonded dreams only, capped per author per epoch; x-rep-spec.md "Content reputation"), stored separately from verified-work `reputation_scores`. Asymmetric trust ladder — forum rep counts toward the `NEW → PROVISIONAL` and `PROVISIONAL → ESTABLISHED` thresholds only; it is excluded from `ESTABLISHED → TRUSTED` and `TRUSTED → CORE`, which gate on verified-work rep alone (forum participation is legitimate early contribution but cheaper to game than initiative output). Taken back when a verdict against the content that produced it stands (`ClawBackContentRep`, from x/rep's per-content record); archived to `lifetime_forum_rep_per_tag` (display-only) and cleared on season transition. Keeper surface: `AddForumRep` / `DeductForumRep` / `GetForumRep` / `SumForumRep`
- **Projects & initiatives:** Council-approved budgets, tiered initiatives (Apprentice/Standard/Expert/Epic), conviction-based completion. Budget-backed projects are approved by the project council's Operations Committee or by the council itself; permissionless projects need no approval and mint their initiatives' DREAM on completion
- **SPARK pay** (`x/rep/keeper/spark_pay.go`, spec "SPARK Pay"): SPARK reaches contributors without being minted. A project approved with `approved_spark` has that SPARK moved from the approving treasury into a rep escrow sub-address, through x/commons' spend gates (it counts against the body's `MaxSpendPerEpoch`); each initiative reserves a `spark_reward` from it, bounded by the initiative's DREAM share of the project and by its tier's `max_spark` (20 / 200 / 1,200 / 8,000 SPARK), and the assignee is paid on completion. The unspent remainder returns to the treasury when the project is completed or cancelled. Any active member or group may also sponsor one initiative with its own SPARK (`MsgSponsorInitiative`, reclaimable while the initiative is unassigned), which is the only SPARK route for permissionless work. Paid liquid and in full on `COMPLETED`, refunded on `CLOSED` or `REJECTED`; invariants `project-spark-escrow` and `sponsorship-escrow`
- **Conviction staking:** Time-weighted engagement (half-life: 7 epochs), 50% external conviction requirement
- **Challenges:** Challenger stakes DREAM (min 50); an empty or missing response concedes, otherwise a jury decides (5 members drawn in the next BeginBlocker from the x/shield randomness beacon, 67% supermajority). The anonymous path through x/shield is registered but inactive
- **Content challenges:** Cross-module author bonds, slashable on moderation (50% to challenger)
- **Interim compensation:** Fixed-rate delegated duties (Simple 50 → Expert 1,000 DREAM), paid only when the Commons Operations Committee approves by proposal (`MsgApproveInterim` from the committee policy, never a single member)
- **MasterChef staking rewards:** Epoch-based distribution from a seasonal pool (at most 25,000 DREAM per season, yield capped at 0.05% of stake per epoch); stake records decay 0.025% per epoch
- **Trust tree:** Persistent KV-based sparse Merkle tree (depth 20) of member ZK public keys + trust levels, rebuilt incrementally via EndBlocker dirty-member tracking
- **ZK key registration:** Members register ZK public keys (`MsgRegisterZkPublicKey`) stored on Member proto (field 28: `bytes zk_public_key`), used as trust tree leaves via `MiMC(zk_public_key, trust_level)`
- **Tag registry:** `Tag`, `ReservedTag`, `MsgCreateTag` (permissionless, ESTABLISHED+ trust, fee-burn), `TagReport`, `MsgReportTag`, `MsgResolveTagReport`; tag expiry GC in EndBlocker
- **Tag budgets:** Five `*TagBudget*` messages for per-tag SPARK reward pools; awards delegate to x/forum via the narrow `ForumKeeper.GetPostAuthor`/`GetPostTags` interface
- **Bonded-role accountability** (generic primitive for content sentinels, collect curators, federation verifiers, initiative reviewers): `BondedRole(role_type, address)` record plus per-role `BondedRoleConfig`; `MsgBondRole`/`MsgUnbondRole` (role-typed); keeper surface `IsBondedRole`, `GetBondedRole`, `GetAvailableBond`, `ReserveBond`, `ReleaseBond`, `SlashBond`, `RecordActivity`, `SetBondStatus`, `SetBondedRoleConfig`, `GetBondedRoleConfig`. Role types: `ROLE_TYPE_CONTENT_SENTINEL`, `ROLE_TYPE_COLLECT_CURATOR`, `ROLE_TYPE_FEDERATION_VERIFIER`, `ROLE_TYPE_INITIATIVE_REVIEWER`. DREAM-bond only — SPARK-staked roles like federation bridge operators keep their own primitives. See [bonded-role-generalization.md](untracked/bonded-role-generalization.md).
- **Member accountability:** `MemberReport`, `MemberWarning`, `GovActionAppeal`, `JuryParticipation`, and the 5 member-report messages + `MsgAppealGovAction`; salvation counters live on the `Member` proto (`epoch_salvations`, `last_salvation_epoch`). A keeper-internal `IssueWarning` path lets downstream modules file a `MemberWarning` without a user-signed message — x/forum's `ExpireHiddenPosts` warns the promoter of an unappealed-hidden post, and x/collect uses it on confirmed hides
- **Bonded-role reward pools:** one capped daily community-pool claim in BeginBlock (a share of inflation, `role_reward_inflation_share`) is divided by headroom across the content-sentinel, initiative-reviewer, collect-curator and federation-verifier SPARK pools; each pool is distributed and its overflow burned in the EndBlocker
- **Sentinel reward pool:** SPARK pool fed by that claim, half of forum spam taxes/edit fees and `UPHELD` appeal bonds, capped (`max_sentinel_reward_pool`) with overflow burn; epoch distribution is accuracy-weighted via `accuracy_rate * sqrt(appeals_resolved) + action bonuses`, pro-rata in `uspark`
- **Gov-action appeal resolution:** three paths — the seated jury's verdict, `MsgResolveGovActionAppeal` (Commons Operations Committee policy via a proposal, Commons Council policy or x/gov; never a single member) and rep EndBlocker timeout; verdicts (`UPHELD`/`OVERTURNED`/`TIMEOUT`) drive appellant-bond burn/refund, sentinel `SlashBond(ROLE_TYPE_CONTENT_SENTINEL, ...)` on OVERTURNED, and the shared `RoleActivity` record via `RecordRoleOutcome`

**Messages (81):** `update_params`, `update_operational_params`, `invite_member`, `accept_invitation`, `transfer_dream`, `create_interim`, `assign_interim`, `submit_interim_work`, `approve_interim`, `abandon_interim`, `complete_interim`, `propose_project`, `approve_project_budget`, `cancel_project`, `complete_project`, `create_initiative`, `assign_initiative`, `submit_initiative_work`, `approve_initiative`, `unassign_initiative`, `complete_initiative`, `stake`, `unstake`, `claim_staking_rewards`, `compound_staking_rewards`, `create_challenge`, `respond_to_challenge`, `submit_juror_vote`, `accept_jury_duty`, `submit_initiative_review`, `set_verification_policy`, `resolve_review_escalation`, `decline_jury_duty`, `fund_review_bounty`, `reclaim_review_bounty`, `submit_expert_testimony`, `invite_expert_witness`, `challenge_content`, `respond_to_content_challenge`, `register_zk_public_key`, `create_tag`, `report_tag`, `resolve_tag_report`, `create_tag_budget`, `award_from_tag_budget`, `top_up_tag_budget`, `toggle_tag_budget`, `withdraw_tag_budget`, `bond_role`, `unbond_role`, `cancel_unbond_role`, `report_member`, `cosign_member_report`, `resolve_member_report`, `defend_member_report`, `appeal_gov_action`, `resolve_gov_action_appeal`, `close_initiative`, `fund_initiative_bounty`, `reclaim_initiative_bounty`, `revoke_invitation`, `request_migration`, `accept_migration`, `cancel_migration`, `set_recovery_commitment`, `remove_recovery_commitment`, `commit_recovery`, `reveal_recovery`, `object_migration`, `sweep_tombstone`, `force_migration`, `clear_zk_public_key`, `endorse_expert_witness`, `sponsor_initiative`, `reclaim_sponsorship`, `amend_project`, `update_project`, `set_project_admins`, `accept_project_admin`, `resign_project_admin`, `reserve_initiative_spark`

**Queries (107):** `params`, `get_member`, `list_member`, `get_invitation`, `list_invitation`, `get_project`, `list_project`, `get_initiative`, `list_initiative`, `get_stake`, `list_stake`, `get_challenge`, `list_challenge`, `get_jury_review`, `list_jury_review`, `jury_reviews_by_juror`, `role_activity`, `get_interim`, `list_interim`, `members_by_trust_level`, `invitations_by_inviter`, `interims_by_assignee`, `interims_by_type`, `interims_by_reference`, `projects_by_council`, `initiatives_by_project`, `initiatives_by_assignee`, `initiatives_by_creator`, `projects_by_creator`, `projects_by_status`, `projects_by_tag`, `initiatives_by_status`, `initiatives_by_tag`, `initiatives_offered_to`, `projects_by_admin`, `initiative_bounties_by_funder`, `initiative_sponsorships_by_sponsor`, `review_bounties_by_funder`, `available_initiatives`, `stakes_by_staker`, `stakes_by_target`, `initiative_conviction`, `challenges_by_initiative`, `reputation`, `pending_stake_rewards`, `get_member_stake_pool`, `get_tag_stake_pool`, `list_tag_stake_pools`, `get_project_stake_info`, `content_conviction`, `author_bond`, `get_content_challenge`, `list_content_challenge`, `content_challenges_by_target`, `content_by_initiative`, `dream_supply_stats`, `mint_burn_ratio`, `effective_apy`, `treasury_status`, `get_tag`, `list_tag`, `get_reserved_tag`, `list_reserved_tag`, `tag_exists`, `get_tag_report`, `list_tag_report`, `tag_reports`, `get_tag_budget`, `list_tag_budget`, `get_tag_budget_award`, `list_tag_budget_award`, `tag_budget_by_tag`, `tag_budgets`, `tag_budget_awards`, `bonded_role`, `bonded_roles_by_type`, `bonded_role_config`, `get_member_report`, `list_member_report`, `get_member_warning`, `list_member_warning`, `get_gov_action_appeal`, `list_gov_action_appeal`, `get_jury_participation`, `list_jury_participation`, `member_reports`, `member_warnings`, `member_standing`, `required_invitation_stake`, `author_bonds_by_type`, `initiative_reviews`, `review_bounty`, `escalated_reviews`, `role_reward_pools`, `initiative_bounty`, `trust_tree`, `canonical`, `aliases`, `member_migration`, `member_migrations`, `pending_migration`, `recovery_commitments`, `pending_migration_by_target`, `recovery_commit`, `recovery_commits_by_submitter`, `initiative_sponsorship`, `content_rep`

**BeginBlocker:**
1. Fund the bonded-role reward pools from the community pool (capped daily claim)
2. Seat queued jury draws (`PendingJuryDraws`), seeded by the x/shield randomness beacon

**EndBlocker (capped phases per block):**
1. DREAM decay: once per epoch, a bulk pass split across blocks (unstaked decay per member, staked decay per stake record); member reads apply pending decay lazily
2. Recompute conviction for initiatives whose refresh is due
3. Check completion thresholds of submitted initiatives
4. Finalize initiatives whose challenge period ended unchallenged
5. Process expired challenge and content challenge responses (conceded)
6. Resolve jury reviews past their deadline; vacate and redraw unanswered jury seats
7. Escalate review rounds nobody finished
8. Expire interims past their deadline and stale `PROPOSED` projects
9. Distribute staking rewards from the seasonal pool
10. Burn treasury overflow
11. Process invitation accountability and settle held invitation stakes
12. Rebuild member trust tree (incremental for dirty members)
13. Expire unused tags
14. Distribute the sentinel, reviewer, curator and verifier reward pools and burn their overflow
15. Time out expired gov-action appeals
16. Mature bonded-role unbonds; apply the idle-bond limits once per epoch
17. Member key migration: finalize due migrations, expire stale ones, activate pending ZK keys

Trust levels are updated lazily on reputation and interim events, not in the EndBlocker.

### x/season (Seasonal System)

**Purpose:** Seasonal cycles with gamification, retroactive public goods funding, and community engagement features.

**Key Features:**
- **Seasonal cycles:** ~150 epochs (~5 months) with multi-phase transitions
- **Reputation management:** Archival to lifetime records and seasonal reset to baseline
- **XP & leveling:** Seasonal + lifetime XP from voting (5 XP), proposals (10 XP), forum engagement (2-5 XP), invitation success (20-50 XP)
- **Guilds:** Member-created groups (3-100 members), roles (founder/officer/member), seasonal membership, hop cooldown (30 epochs)
- **Quests:** Governance-defined objectives with XP rewards (max 100 XP), quest chains
- **Achievements & titles:** Governance-created, rarity tiers, seasonal display
- **Display names:** With moderation, DREAM-staked appeals (50/100 DREAM); the unique handle is the x/name primary name
- **Profile pointers:** bio, links and avatar point at an x/blog post, an x/collect collection and an x/artifact token (`MsgSetProfile`, `Query/Profile`)
- **Retroactive public goods funding:** Nomination window (14 epochs before season end). One member, one voice: a member nominates content with `nominate`, which opens the nomination or adds the member's support to an existing one; no DREAM is staked. PROVISIONAL+ members nominate, at most 5 nominations held per season. Support does not count from the content's author or between two members who support each other's content, and a member one invitation hop from the author cannot nominate it. Nominations with at least 3 counted supporters (1 in the test build) are ranked by supporter count; the top 20 share the budget in proportion to their supporters, paid to the content's author (at most 20% of the budget per author). Budget = 25% of initiative minting (10K-75K range, treasury-funded first)

**Messages (42):** Profile management (3), guild operations (14), quest operations (3), governance-created content (9), nominations (2: `nominate`, `withdraw_nomination`), display name moderation (4), season management (5), `update_params`, `update_operational_params`

**Queries (68):** `params`, `get_season`, `get_season_transition_state`, `get_transition_recovery_state`, `get_next_season_info`, `get_season_snapshot`, `list_season_snapshot`, `get_member_season_snapshot`, `list_member_season_snapshot`, `get_member_profile`, `list_member_profile`, `get_member_registration`, `list_member_registration`, `get_achievement`, `list_achievement`, `get_title`, `list_title`, `get_season_title_eligibility`, `list_season_title_eligibility`, `get_guild`, `list_guild`, `get_guild_membership`, `list_guild_membership`, `get_guild_invite`, `list_guild_invite`, `get_quest`, `list_quest`, `get_member_quest_progress`, `list_member_quest_progress`, `get_epoch_xp_tracker`, `list_epoch_xp_tracker`, `get_vote_xp_record`, `list_vote_xp_record`, `get_forum_xp_cooldown`, `list_forum_xp_cooldown`, `get_display_name_moderation`, `list_display_name_moderation`, `get_display_name_report_stake`, `list_display_name_report_stake`, `get_display_name_appeal_stake`, `list_display_name_appeal_stake`, `current_season`, `season_by_number`, `season_stats`, `member_by_display_name`, `member_season_history`, `member_xp_history`, `achievements`, `member_achievements`, `titles`, `member_titles`, `guild_by_id`, `guilds_list`, `guilds_by_founder`, `guild_members`, `member_guild`, `guild_invites`, `member_guild_invites`, `quests_list`, `quest_by_id`, `quest_chain`, `member_quest_status`, `available_quests`, `get_nomination`, `list_nominations`, `list_nominations_by_creator`, `list_retro_reward_history`, `list_nomination_supporters`

**BeginBlocker (phases per block):**
1. Auto-resolve expired display name moderations and time out unresolved appeals
2. Prune history collections and expired guild invites (bounded)
3. Retry failed retro-funding payouts and a failed seasonal pool initialisation
4. Check nomination phase (transition ACTIVE → NOMINATION 14 epochs before end)
5. Season transition management (start/continue/finalize transitions, 100/block batch)

**EndBlocker:** applies the block's vote counts to quest objectives.

### x/reveal (Progressive Open-Source)

**Purpose:** Tranched progressive disclosure of closed-source code contributions into open-source community ownership.

**Key Features:**
- **Tranched disclosure:** Up to 10 tranches per contribution, max 50,000 DREAM total valuation
- **Conviction staking:** Community locks DREAM to show interest (returned after verification, not payment)
- **Contributor bonds:** 10% of total valuation locked at proposal, slashable on timeout
- **Stake-weighted verification:** 60% threshold, minimum 3 votes (scales with stake)
- **Council approval and three-way dispute resolution:** the Commons Council (or x/gov) approves or rejects a proposed contribution and resolves disputes ACCEPT/IMPROVE/REJECT
- **Payout holdback:** 20% per tranche retained until all tranches complete
- **Self-dealing prevention:** Contributors cannot stake on or vote on own contributions
- **Community ownership:** Transitions to x/rep Project post-completion

**Messages (10):** `propose`, `approve`, `reject`, `cancel`, `stake`, `withdraw`, `reveal`, `verify`, `resolve_dispute`, `update_params`

**Queries (11):** `params`, `contribution`, `contributions`, `contributions_by_contributor`, `contributions_by_status`, `tranche`, `tranche_tally`, `tranche_stakes`, `stake_detail`, `stakes_by_staker`, `votes_by_voter`

**EndBlocker:** Processes deadlines for staking (cancels contribution), reveal (slashes bond), verification (auto-tallies), and dispute phases (auto-REJECT on council timeout).

## Content & Discussion Layer

### x/blog (Content Management)

**Purpose:** On-chain blog posts with threaded replies, reactions, and shield-aware anonymous posting via x/shield.

**Key Features:**
- **Posts & replies:** CRUD with configurable length constraints (title 200, body 10,000, reply 2,000 chars), max reply depth of 5
- **Reactions:** Like, Insightful, Disagree, Funny with per-reaction fees (50 uspark)
- **Rate limiting:** Max 10 posts/day, 50 replies/day, 100 reactions/day per address
- **Ephemeral content:** Non-member posts expire after TTL (7 days default); conviction renewal extends TTL if conviction ≥ threshold
- **Storage fees:** 100 uspark/byte, charged to submitter
- **Strict-separation Pin & MakePermanent:** Pin (`pin_min_trust_level`, ESTABLISHED) is a display-only marker that requires the target to already be permanent — ephemeral content is rejected with `ErrCannotPinEphemeral`. MakePermanent (`make_permanent_min_trust_level`, PROVISIONAL) is the lifecycle promotion that clears `expires_at` without touching pin markers. Each action class has its own daily counter: pin/unpin draw from `max_pins_per_day`, while `MsgMakePostPermanent` + `MsgMakeReplyPermanent` share a separate `max_make_permanent_per_day` quota (default 10) — promoting an ephemeral to permanent is a distinct curator action and no longer competes with pinning for throughput.
- **Membership-driven promotion queue:** An `AfterMemberAdmitted` hook from x/rep enqueues newly-admitted members; an EndBlocker pass drains up to `max_promotions_per_block` (default 50) of their pre-admission ephemeral posts/replies to permanent each block, with the lazy TTL-time member-now check still catching any laggards.
- **Self-moderation:** Post authors can hide/unhide their own posts (owner-only).
- **Shield-aware:** Implements `ShieldAware` interface; anonymous posts/replies/reactions routed via x/shield's `MsgShieldedExec`

**Messages (20):** `update_params`, `update_operational_params`, `create_post`, `update_post`, `delete_post`, `hide_post`, `unhide_post`, `create_reply`, `update_reply`, `delete_reply`, `hide_reply`, `unhide_reply`, `react`, `remove_reaction`, `make_post_permanent`, `make_reply_permanent`, `pin_post`, `unpin_post`, `pin_reply`, `unpin_reply`

**Queries (15):** `params`, `show_post`, `list_post`, `show_reply`, `list_replies`, `list_posts_by_creator`, `reaction_counts`, `user_reaction`, `list_reactions`, `list_reactions_by_creator`, `list_expiring_content`, `list_posts_by_tag`, `list_pinned_posts`, `post_body`, `reply_body`

**EndBlocker (2 phases):**
1. **Promotion queue drain** — eagerly promote up to `max_promotions_per_block` ephemeral posts/replies belonging to recently-admitted members (resolves the frontend-visibility gap that lazy TTL-time promotion otherwise creates).
2. **TTL expiry** — for each expired entry: upgrade to permanent if creator is now a member, renew if conviction-sustained ≥ threshold, otherwise tombstone.

**RepHooks integration:** x/rep exposes a `RepHooks` interface (x/blog, x/forum and x/collect subscribe). `BlogRepHooks.AfterMemberAdmitted` enqueues the new member into x/blog's `PromotionQueue`. Hook invocation is non-tx-halting so a buggy implementation can't brick `MsgAcceptInvitation`.

### x/forum (Decentralized Discussion)

**Purpose:** Discussion platform with hierarchical content, content-action sentinel moderation, bounties, and economic incentives. Cross-cutting primitives (tag registry, tag budgets, bonded-role bond/unbond, member accountability) live in x/rep.

**Key Features:**
- **Hierarchical content:** Governance-controlled categories; posts reference tags by name against the x/rep tag registry
- **Content-action sentinel moderation:** Sentinels (bonded in x/rep as `BondedRole(ROLE_TYPE_CONTENT_SENTINEL)`) hide, lock, move, and dismiss flags on forum content; forum tracks per-sentinel action counters (`sparkdream.forum.v1.SentinelActivity`) and enforces local cooldowns. Bond/status/slash mechanics delegated to x/rep's role-typed BondedRole API.
- **Content lifecycle:** Ephemeral TTL (24h) for non-members, permanent for members, conviction renewal for initiative-linked content
- **Bounties:** Thread-attached SPARK bounties with assignment, cancellation (10% fee), and expiry
- **Shield-aware:** Implements `ShieldAware` interface; anonymous threads/replies/reactions routed via x/shield's `MsgShieldedExec`
- **Appeals:** Forum-specific appeals for hide, lock, move via x/rep jury cases (the x/rep appeal bond, 10 SPARK; 14-day deadline); `MsgAppealGovAction` for broader governance actions lives in x/rep
- **Thread operations:** Lock, freeze, move, archive, pin/unpin, follow/unfollow
- **Backing a post:** forum has no stake of its own. A post or reply is backed with x/rep's `MsgStake` on `STAKE_TARGET_FORUM_CONTENT`, which counts as conviction and earns the author per-tag reputation under x/rep's content reputation rules. Forum supplies the post's author, effective tags (a reply with none uses its thread root's; none at all falls to x/rep's `untagged` bucket) and status through `ContentRepInfo`, and calls `ClawBackContentRep` when a hide stands. The earlier forum-owned `PostConvictionStake` was retired by the x/forum v3 migration, which returned every stake.
- **Promoter & author accountability:** `Post.promoted_by` / `promoted_at` record who called `MsgMakePostPermanent`. When `ExpireHiddenPosts` finalizes an unappealed sentinel hide, the promoter receives a `MemberWarning` (via x/rep `IssueWarning`) and the author takes an `author_rep_slash` per-tag rep deduction. `MsgMakePostPermanent` has its own daily quota (`max_make_permanent_per_day`, sliding-window counters on `UserRateLimit`), independent of `daily_post_limit`.
- **Rate limiting:** 50 posts/day, 100 reactions/day, 20 downvotes/day, 20 flags/day
- **`ForumKeeper` surface exposed to x/rep (3 methods):** `PruneTagReferences`, `GetPostAuthor`, `GetPostTags`; plus `ContentRepInfo` (x/rep's `ContentRepSource`)

**Messages (38):** `update_params`, `update_operational_params`, `create_post`, `edit_post`, `delete_post`, `freeze_thread`, `unarchive_thread`, `pin_post`, `unpin_post`, `make_post_permanent`, `lock_thread`, `unlock_thread`, `move_thread`, `follow_thread`, `unfollow_thread`, `upvote_post`, `downvote_post`, `flag_post`, `dismiss_flags`, `hide_post`, `unhide_post`, `appeal_post`, `appeal_thread_lock`, `appeal_thread_move`, `create_bounty`, `award_bounty`, `increase_bounty`, `cancel_bounty`, `assign_bounty_to_reply`, `pin_reply`, `unpin_reply`, `dispute_pin`, `mark_accepted_reply`, `confirm_proposed_reply`, `reject_proposed_reply`, `set_forum_paused`, `set_moderation_paused`, `set_thread_proposals_lock`

**Queries (47):** `params`, `get_post`, `list_post`, `get_user_rate_limit`, `list_user_rate_limit`, `get_user_reaction_limit`, `list_user_reaction_limit`, `get_sentinel_activity`, `list_sentinel_activity`, `get_hide_record`, `list_hide_record`, `get_thread_lock_record`, `list_thread_lock_record`, `get_thread_move_record`, `list_thread_move_record`, `get_post_flag`, `list_post_flag`, `get_bounty`, `list_bounty`, `get_thread_metadata`, `list_thread_metadata`, `get_thread_follow`, `list_thread_follow`, `get_thread_follow_count`, `list_thread_follow_count`, `get_archive_metadata`, `list_archive_metadata`, `posts`, `thread`, `user_posts`, `archive_cooldown`, `forum_status`, `appeal_cooldown`, `pinned_posts`, `locked_threads`, `thread_lock_status`, `top_posts`, `thread_followers`, `user_followed_threads`, `is_following_thread`, `bounty_by_thread`, `active_bounties`, `user_bounties`, `bounty_expiring_soon`, `post_flags`, `flag_review_queue`, `post_content`

**EndBlocker (phases):**
0. Drain the membership-driven promotion queue (eager ephemeral → permanent for posts of recently-admitted members, capped by `max_promotions_per_block`)
1. Prune expired ephemeral posts (max 100/block, upgrade-if-now-member then conviction renewal, else hard-delete)
2. Expire hidden posts (max 50/block, soft-delete after configured hidden expiration; on unappealed hide also slashes author rep, takes back the content reputation the post earned, and warns the promoter); release lock and move reservations whose appeal window closed unappealed
3. Expire bounties (max 50/block, refund escrowed funds); auto-confirm sentinel accepted-reply proposals past their timeout
4. Strip removed tags from posts (capped batch)

### x/collect (Curated Collections)

**Purpose:** Decentralized curated collections with collaborators, quality curation, and community engagement.

**Key Features:**
- **Collection types:** NFTs, links, on-chain references, custom data with max 500 items per collection
- **Collaboration:** Role-based permissions (EDITOR, ADMIN) with up to 20 collaborators
- **Non-member collaborators:** Non-members can be invited as EDITOR collaborators (never ADMIN). The inviter — owner or ADMIN meeting `min_sponsor_trust_level` — locks `non_member_collab_dream_stake` DREAM per slot (bounded by `max_non_member_collaborators_per_collection`). Stake is refunded on removal/TTL-expiry/delete while the collection is ACTIVE; when HIDDEN, `non_member_collab_burn_fraction` (default 0.5) is burned and the rest refunded. Tracked via `Collaborator.inviter` / `dream_stake` and `Collection.non_member_collaborator_count`.
- **Privacy:** Client-side encryption for private collections
- **Two-tier content:** Members get permanent storage, non-members get TTL + PENDING status
- **Curator bonding:** DREAM-staked via x/rep's `MsgBondRole ROLE_TYPE_COLLECT_CURATOR` (min 500 DREAM, PROVISIONAL+ trust). Per-module counters live in collect's `CuratorActivity`. Quality ratings and challenge mechanism (250 DREAM deposit) remain collect-owned; committed-bond slashing via rep's `ReserveBond`/`SlashBond`/`ReleaseBond`.
- **Community reactions:** Upvotes free (max 100/day), downvotes cost 25 SPARK (max 20/day)
- **Endorsements:** 10 SPARK creation fee + 100 DREAM stake for 30 days, 80% fee share to endorser
- **Sponsorship:** Non-members can request sponsorship (1 SPARK fee) for ESTABLISHED+ members to sponsor
- **Sentinel moderation:** Shared with x/forum sentinel system (x/rep `ROLE_TYPE_CONTENT_SENTINEL` bond), 100 DREAM committed per hide, appeals
- **Shield-aware:** Implements `ShieldAware` interface; anonymous collections/reactions routed via x/shield's `MsgShieldedExec`
- **Strict-separation Pin & MakePermanent:** `MsgPinCollection` is a display-only marker requiring an already-permanent target (ephemeral rejected with `ErrCannotPinEphemeral`); `MsgUnpinCollection` clears it. `MsgMakeCollectionPermanent` is the lifecycle promotion that burns the escrowed collection + item deposits, gated on `make_permanent_min_trust_level` (default PROVISIONAL) with its own daily quota `max_make_permanent_per_day`, separate from `max_pins_per_day`. Mirrors the x/blog / x/forum pin separation.
- **Membership-driven promotion queue:** When a member is admitted, an x/rep hook enqueues work; EndBlocker Phase 0 drains up to `max_promotions_per_block` units/block — releasing inviters' collaborator stakes and flipping the member's owned ephemeral collections to permanent.
- **Slash rep-penalties:** Per-tag reputation deductions (looped over the collection's tags, floored at zero) fired alongside DREAM-burn slash paths — `author_rep_penalty` on a sentinel hide of the creator's collection (highest), `endorser_rep_penalty` when an endorsed collection's hide stands, `collab_inviter_rep_penalty` when a collaborator exits a HIDDEN collection (lowest).
- **On-chain references:** Validate content existence in x/blog and x/forum

**Messages (31):** `update_params`, `create_collection`, `update_collection`, `delete_collection`, `add_item`, `add_items`, `update_item`, `remove_item`, `remove_items`, `reorder_item`, `add_collaborator`, `remove_collaborator`, `update_collaborator_role`, `rate_collection`, `challenge_review`, `request_sponsorship`, `cancel_sponsorship_request`, `sponsor_collection`, `update_operational_params`, `upvote_content`, `downvote_content`, `flag_content`, `hide_content`, `appeal_hide`, `endorse_collection`, `set_seeking_endorsement`, `pin_collection`, `unpin_collection`, `make_collection_permanent`, `unhide_content`, `resolve_curation_challenge`

**Queries (26):** `params`, `collection`, `collections_by_owner`, `public_collections`, `public_collections_by_type`, `collections_by_collaborator`, `item`, `items`, `items_by_owner`, `collaborators`, `curator_activity`, `curation_summary`, `curation_reviews`, `curation_reviews_by_curator`, `sponsorship_request`, `sponsorship_requests`, `content_flag`, `flagged_content`, `hide_record`, `hide_records_by_target`, `hide_records_by_sentinel`, `pending_collections`, `endorsement`, `collections_by_content`, `collection_conviction`, `list_collections_by_tag`

**EndBlocker (8 phases; Phase 0 has its own `max_promotions_per_block` cap, Phases 1-7 share a `max_prune_per_block` counter):**
0. Drain the membership-driven promotion queue (release collaborator stakes, flip owned ephemeral collections to permanent)
1. Prune expired collections (conviction renewal for anonymous collections)
2. Prune sponsorship requests (refund escrowed deposits)
3. Prune hide records (delete unappealed, restore appealed)
4. Prune expired flags
5. Prune unendorsed collections (refund minus burn)
6. Release endorsement stakes
7. Time out curation challenges past their deadline

### x/artifact (NFTs)

**Purpose:** Clean-room NFT module (named `artifact` because Ignite reserves `nft*`; the SDK `x/nft` is never wired). Full specification at [`docs/x-artifact-spec.md`](x-artifact-spec.md).

**Key Features:**
- **Classes and tokens:** classes with sequential `<class_id>/<token_id>` tokens; mint, public mint, transfer, burn; soulbound and revocable badge classes; `TOKEN_MODEL_EDITIONS` classes whose editions are held as balances
- **Holder protection:** issuer powers are fixed at creation or one-way (freeze, lower the cap, close minting, lower the royalty); `burn_authorization` decides who may burn; no approval primitive (delegation only through x/session, decided per message)
- **Anti-spam:** a per-token SPARK deposit refunded to the burner; receive policies (`OPEN` / `MEMBERS` / `INBOX`) with a capped, fee-burning, expiring inbox
- **Market:** fixed-price SPARK listings without escrow (`MsgBuy` pins price and a per-token nonce); escrowed offers and English auctions that hold bids in the module account; sale fee to the community pool, royalties split across up to 10 recipients
- **No moderation:** nothing on chain hides, withholds or deletes a class, token, edition or inscription. In its place: entry gates (receive policies, deposits, fees, a trust level for inscriptions), scanner verdicts that clients follow, a node's own takedown list for inscription bytes, and x/rep member reports (spec §7.11)
- **Extensions:** batch badge issuance, mutual classes, expiry and renewal, redeemable classes, price curves, blind and generative mints with escrowed price, metadata schedules, renderers evaluated through x/gnovm, impact certificates with SPARK retroactive funding, crafting, rentals, nested tokens, Harberger classes taxed through an x/session recurring pull

**Messages (68):** `update_params`, `create_class`, `update_class`, `freeze_class_metadata`, `set_mint_policy`, `set_minters`, `set_max_supply`, `close_minting`, `propose_class_owner`, `accept_class_owner`, `cancel_class_owner`, `delete_class`, `mint`, `public_mint`, `transfer`, `accept_incoming`, `reject_incoming`, `cancel_outgoing`, `set_receive_policy`, `burn`, `revoke`, `update_token`, `freeze_token_metadata`, `list`, `update_listing`, `delist`, `buy`, `update_operational_params`, `issue`, `renew`, `redeem`, `lock_royalty`, `reveal`, `reveal_seed`, `propose_media`, `accept_media`, `reject_media`, `set_displayed_media`, `create_edition`, `mint_units`, `transfer_units`, `burn_units`, `revoke_units`, `list_units`, `delist_units`, `buy_units`, `fund_edition`, `claim_edition_rewards`, `add_craft_recipe`, `remove_craft_recipe`, `craft`, `offer_rental`, `cancel_rental_offer`, `accept_rental`, `end_rental`, `nest`, `detach`, `set_harberger_price`, `force_buy`, `update_unit_listing`, `make_offer`, `cancel_offer`, `accept_offer`, `start_auction`, `bid`, `settle_auction`, `cancel_auction`, `inscribe`

**Queries (44):** `params`, `class`, `classes`, `classes_by_owner`, `token`, `tokens`, `tokens_by_owner`, `owner`, `supply`, `listing`, `listings`, `listings_by_seller`, `inbox`, `outbox`, `receive_policy`, `pending_class_owner`, `media_proposals`, `public_mint_quote`, `edition`, `editions`, `balance`, `balances_by_owner`, `edition_holders`, `unit_listing`, `unit_listings`, `craft_recipes`, `rental`, `rental_offer`, `rentals_by_user`, `children`, `harberger_quote`, `offer`, `offers`, `offers_by_bidder`, `auction`, `auctions`, `auctions_by_seller`, `rental_offers`, `next_class_id`, `inscription`, `inscription_body`, `inscription_by_hash`, `inscriptions_by_inscriber`, `inscriptions`

**EndBlocker (capped passes):** expires inbox items, listings, unit listings, offers, rentals and rental offers, owner proposals and expiring tokens; drains the release cursor queue; collects Harberger tax; settles ended auctions.

## Identity & Privacy Layer

### x/name (Identity Registry)

**Purpose:** Human-readable name registration with membership-gated access and dispute resolution.

**Key Features:**
- **Name registration:** Any active x/rep member (registration fee), 3-30 chars
- **Resolution:** Forward (name → address) and reverse (address → primary name)
- **Scavenging:** Names can be claimed after 1 year of owner inactivity, or at once when x/rep zeroes the owner
- **Disputes:** DREAM-staked filing and contesting, council arbitration (x/gov, the Commons Council or its Operations Committee by proposal; no jury)
- **Blocked names:** 60+ reserved names (system terms, crypto projects, real people)
- **Per-address limits:** Max names per address (configurable)

**Messages (11):** `update_params`, `update_operational_params`, `register_name`, `set_primary`, `file_dispute`, `contest_dispute`, `resolve_dispute`, `update_name`, `set_target`, `accept_target`, `transfer_name`

**Queries (8):** `params`, `resolve`, `reverse_resolve`, `names`, `get_dispute`, `list_dispute`, `get_owner_info`, `targets`

**BeginBlocker:** Auto-resolve expired disputes; dismiss disputes the council left undecided past the review window.

### x/shield (Unified Privacy Layer)

**Purpose:** Single entry point for all anonymous operations across all modules. Owns ZK proof verification, TLE threshold encryption, centralized nullifier management, and module-paid gas.

**Key Features:**
- **Single entry point:** `MsgShieldedExec` wraps any registered inner message for anonymous execution
- **Module-paid gas:** Shield module account pays tx fees; submitters need zero balance (auto-funded from community pool via BeginBlocker)
- **ZK proof verification:** Groth16 over BN254, verification keys stored on-chain, proof of trust tree membership
- **Two execution modes:** Immediate (low latency, content visible) and Encrypted Batch (TLE + batching, maximum privacy)
- **Centralized nullifiers:** Per-domain, per-scope nullifier tracking replaces per-module stores
- **TLE infrastructure:** Distributed Key Generation (DKG) ceremony, master public key, Shamir secret sharing, epoch-based decryption
- **Rate limiting:** Per-identity rate limiting (based on rate-limit nullifier) prevents gas abuse
- **ShieldAware interface:** Modules opt-in via `IsShieldCompatible()` for double-gate security (governance whitelist + module acceptance)
- **DKG state machine:** Auto-triggers when sufficient validators bonded, INACTIVE → REGISTERING → CONTRIBUTING → COMPLAINING → JUSTIFYING → ACTIVE lifecycle (an unanswered complaint disqualifies the dealer)
- **Randomness beacon:** once a DKG has completed, every closing epoch's TLE key is demanded and published as a public random value (`beacon` query); x/rep seeds jury draws from it
- **Validator liveness:** TLE miss tracking per epoch, jailing for non-participation
- **Operation registration:** Governance-gated `MsgRegisterShieldedOp` / `MsgDeregisterShieldedOp` to whitelist anonymous message types

**Messages (5):** `shielded_exec`, `register_shielded_op`, `deregister_shielded_op`, `trigger_dkg`, `update_params`

**Queries (18):** `params`, `shielded_op`, `shielded_ops`, `module_balance`, `nullifier_used`, `day_funding`, `shield_epoch`, `pending_ops`, `pending_op_count`, `t_l_e_master_public_key`, `t_l_e_key_set`, `verification_key`, `t_l_e_miss_count`, `decryption_shares`, `identity_rate_limit`, `beacon`, `d_k_g_state`, `d_k_g_contributions`

**BeginBlocker:**
- Auto-fund from community pool (up to daily cap `max_funding_per_day`)
- Advance DKG state machine (INACTIVE → REGISTERING → CONTRIBUTING → COMPLAINING → JUSTIFYING → ACTIVE)
- Detect validator set drift and re-trigger DKG if needed

**EndBlocker:**
- Shield epoch advancement (when `shield_epoch_interval` blocks pass)
- Beacon demand for the epoch that just closed
- Encrypted batch processing (decrypt, shuffle, verify, execute)
- Carry-over stale batches past `max_pending_epochs`
- TLE liveness checks (track validator miss counts, jail violators)
- Prune old nullifiers, decryption keys/shares, rate limits, day fundings

**ABCI Extensions:**
- `ExtendVote`: Validators include DKG contributions and decryption shares in vote extensions
- `PrepareProposal`: Aggregates DKG/decryption data into `InjectedDKGData` pseudo-transaction at block position 0
- `PreBlocker`: Processes injected DKG data before normal block execution

**Ante Handlers:**
- `ShieldGasDecorator`: Intercepts `MsgShieldedExec`, deducts gas from shield module account
- `SkipFeeDecorator`: Skips normal fee processing for shielded messages

### x/session (Delegated Authorization Registry)

**Purpose:** Unified registry for any "I authorize you to do X on my behalf, under these constraints" primitive. Clean-room replacement for `x/authz` + `x/feegrant`. Inspired by EIP-7702 + ERC-7710/7715 on the EVM side. Full specification at [`docs/x-session-spec.md`](x-session-spec.md).

**Key Features:**
- **Five typed payload variants** under a single `Grant` record:
  - **`SessionKey`** — ephemeral session keys with scoped message-type delegation; integrated fee delegation via `spend_limit` (granter pays gas via `SessionFeeDecorator` ante handler).
  - **`RecurringPull`** — granter-authorized periodic SendCoins to a grantee; logical-clock advances with catch-up via multiple txs. Per-grant `max_per_epoch_uspark` self-throttle backed by UTC-day buckets (no dependency on any other module's epoch). Insufficient-funds → `PAUSED_INSUFFICIENT_FUNDS`; flips back to ACTIVE on first successful retry.
  - **`SpendingAllowance`** — refilling per-period cap; grantee picks recipient + amount per pull within rolling window + optional whitelist. Period-clock only advances on successful pull.
  - **`ScheduledOneshot`** (Transfer + Exec) — fires once at `fire_at`, EndBlocker-driven. **Gas-deposit escrow**: granter pre-funds `max(ceil(gas_limit * gas_price) + creation_fee, min_deposit)` SPARK at creation. Refunded on Revoke/Decline/auto-revoke; sent to fee collector on FIRED. Fire path runs in a child `CacheContext` with a fresh gas meter capped at `gas_limit` and unconditional `defer recover()` — a buggy/malicious handler can at most consume `gas_limit` gas and one EndBlocker slot.
  - **`SignIn`** — off-chain permission only: the grantee may sign in to a named service (a lowercase hostname) as the granter; nothing executes on chain.
- **Grantee consent:** a session key or sign-in from a granter the grantee has not allowed stays `PENDING` until `MsgAcceptGrant` (or, for a session key, the grantee's first `MsgExecSession`); `MsgDisallowGranter` removes an allowed granter.
- **Universal lifecycle messages:** `MsgCreateGrant` (payload-dispatching umbrella), `MsgRevokeGrant`, `MsgDeclineGrant`. Type-specific actions: `MsgExecSession`, `MsgClaimRecurringPull`, `MsgPullAllowance`, `MsgRetryScheduledOneshot`. Legacy `MsgCreateSession` / `MsgRevokeSession` remain as wire-compatible facades.
- **Anti-recursion:** hardcoded `NonDelegableSessionMsgs` denylist absolute — no payload-level allowlist can re-enable. `MsgRevokeGrant` is intentionally NOT denylisted; gated by `SessionKeyPayload.allow_self_revoke` (Rev 2) instead.
- **Bounded allowlist:** ceiling (`max_allowed_msg_types`) set at genesis, only expandable via chain upgrade; active list can be narrowed by governance and restored by Operations Committee.
- **Module-bypass entrypoints:** `CreateGrantOnBehalfOf`, `RevokeGrantInternal`, `DeclineGrantInternal`, `ClaimRecurringPullForGrantee` — all gated by the `params.authorized_grant_creators` allowlist (gov-only, not ops-editable). Genesis default seeds the commons module address so x/commons `RecurringSpend` wrappers work from block 0, and the artifact module address for Harberger tax claims.
- **`GrantClaimHook` interface** (two-method: `PreCheck` + `PostCommit`): late-wired via `SetClaimHooks`; invoked at every on-the-wire transfer. PreCheck vetoes before bank send; PostCommit runs after bank send and is **tx-halting on error** (closes a double-debit window the single-method design would have left open on bank-send retry). Shipped consumer is x/commons's `SessionClaimHook`, which re-applies council `CheckSpendGates` (PreCheck) + `recordEpochSpend` (PostCommit) to council-policy grants.
- **Leaf module:** depends only on x/bank, x/auth, msg router. No cycle risk.

**Messages (13):** `update_params`, `update_operational_params`, `create_session`, `revoke_session`, `exec_session`, `create_grant`, `claim_recurring_pull`, `pull_allowance`, `retry_scheduled_oneshot`, `revoke_grant`, `decline_grant`, `accept_grant`, `disallow_granter`

**Queries (10):** `params`, `session`, `sessions_by_granter`, `sessions_by_grantee`, `grant`, `grants_by_granter`, `grants_by_grantee`, `allowed_msg_types`, `allowed_granters`, `pending_grants_for_grantee`

**EndBlocker (3 ordered, independently-capped passes):**
1. Fire scheduled oneshots in `(fire_at ASC, grant_id ASC)` order
2. Auto-revoke paused oneshots past TTL (default 7d) and refund deposits
3. Expire grants past `expires_at` and refund any held oneshot deposit

### x/vault (Shared Accounts)

**Purpose:** A keyless, module-derived account controlled by weighted, rotatable signers. Full specification at [`docs/x-vault-spec.md`](x-vault-spec.md).

**Key Features:**
- **On-chain approvals:** signers approve a proposal with ordinary single-signer transactions; the inner messages run through the message router in a cache context, all or nothing
- **Configuration is itself a proposal:** `MsgUpdateVault` is signed by the vault address, so it only runs as an inner message; it bumps `config_version` and invalidates every other pending proposal
- **Invitee consent and liveness:** a signer listed by someone else has no weight until `MsgAcceptVaultSigner`; unaccepted entries expire, and a threshold that became unreachable is clamped so a vault never freezes
- **No personhood:** a vault can never be a member, an invitee or a migration target in x/rep; identity messages, shielded execution and session execution are denied as inner messages

**Messages (10):** `update_params`, `create_vault`, `propose`, `approve`, `revoke_approval`, `execute`, `cancel_proposal`, `update_vault`, `accept_vault_signer`, `leave_vault`

**Queries (10):** `params`, `vault_by_address`, `vaults_by_signer`, `proposals_by_vault`, `tally`, `get_vault`, `list_vault`, `get_vault_proposal`, `list_vault_proposal`, `proposals_by_proposer`

**EndBlocker (three capped passes):** expires proposals past their TTL, prunes proposal records past the retention window, and removes signer entries nobody accepted within the invite TTL.

## Accountability Layer

### x/service (SPARK-Bonded Off-Chain Operators)

**Purpose:** Generic SPARK-staked accountability primitive for off-chain agents performing work the chain cannot natively verify — federation bridges, content scanners, storage operators and chain archivers today. Full specification at [`docs/x-service-spec.md`](x-service-spec.md).

**Key Features:**
- **Operator = `(address, service_type, controller)` + SPARK bond.** `service_type` is a free-form `[a-z0-9-]{1,64}` string gated by a gov-managed `ServiceTypeConfig` allowlist (per-type `min_bond`, slash caps, windows, cooldowns), so any future module can propose a new type without a proto bump.
- **Status state machine:** `ACTIVE → UNDERFUNDED → UNBONDING → RETIRED` (voluntary) or `SLASHED` (terminal). UNDERFUNDED operators get a grace window to top up; failure auto-force-unbonds via the EndBlocker.
- **Two-tier slashing:** controller (typically a council or per-peer Group) can resolve `MsgReportOperator` with a unilateral slash up to `unilateral_slash_cap_bps` (default 5%) of *current* bond, subject to `tier1_aggregate_cap_bps` (default 15% over ~90 days, snapshotted at window open to prevent gaming) and `tier1_cooldown_blocks` (default ~7 days). Larger slashes or operator-contested T1 escalate to an x/rep jury.
- **Reversibility:** tier-1 slashes are *escrowed* in a tagged sub-pool for `report_contest_window_blocks`, then released to the community pool by the EndBlocker (or eagerly inline at `MsgClaimUnbondedBond`). Tier-2 verdicts skip escrow and go straight to `FundCommunityPool`.
- **Reporter anti-griefing:** `report_deposit` SPARK refunded on T1_SLASH / ACCEPT / REDUCE, forfeited on REJECT. Per-(reporter, operator) sliding-ring-buffer rate limit. Reporters who are members of the operator's controller Group are blocked (closes the self-route drainage attack). No bounty by design.
- **System reports** (privileged caller API, §3.7 of the spec): allowlisted modules (`federation` today) file `OpenSystemReport` with a `dedupeKey` for idempotency and a per-caller sliding-window rate limit. Forward-derive auth via `authKeeper.GetModuleAddress`. Used for federation challenge-quorum-upheld slashes; the federation module account is the recorded reporter.
- **ReportTimeoutAction:** per-`ServiceTypeConfig` choice between `DISMISS` (default, silent controller drops the report) and `ESCALATE` (used by both `federation-bridge-*` types so a captured controller can stall a slash by exactly one timeout window before it goes to jury automatically).
- **Operator-lifecycle hooks** (`ServiceHooks` interface, 4 callbacks): `AfterOperatorDissolved`, `AfterOperatorRetired`, `AfterOperatorUnderfunded`, `AfterOperatorReFunded`. x/commons subscribes to Dissolved to auto-cancel matching `RecurringSpend` schedules (slashed operators stop being paid). x/federation subscribes to all four (prune bindings on dissolve/retire, suspend on underfunded, resume on refunded).
- **Hook ordering:** federation hooks fire **before** commons hooks (federation cleans bindings first; commons then cancels recurring spends). Both wrap their bodies in `defer recover` (fail-soft) — a bug in either consumer must never roll back an x/service slash.
- **Controller transfer:** stranded operators (controller Group dissolved or empty) recover via `MsgOpenControllerTransferCase` → x/rep jury → `MsgFinalizeControllerTransfer`. Opener escrows `report_deposit`, refunded on ACCEPT, forfeited on REJECT.
- **Reputation accrual:** lazy O(1) bond-block tracking on the `service-operator` tag (x/rep), with an anti-gaming cap (max bond-blocks per address, not summed across operators).
- **Genesis-seeded service types:** `federation-bridge-activitypub`, `federation-bridge-atproto`, `content-scanner`, `storage-arweave` and `chain-archiver` are populated by x/service's own `DefaultGenesis` (the bridge types NOT by federation's) so federation's `BridgeBinding` records can reference live `service.Operator`s at boot. Init order: x/commons → x/service → x/federation.

**Messages (15):** `update_params`, `update_service_type_config`, `register_operator`, `update_metadata`, `unbond_operator`, `claim_unbonded_bond`, `top_up_bond`, `withdraw_bond`, `report_operator`, `resolve_report`, `contest_slash`, `resolve_report_by_jury`, `open_controller_transfer_case`, `finalize_controller_transfer`, `submit_checkpoint`

**Queries (12):** `params`, `operator`, `service_type`, `service_types`, `operators`, `operators_by_controller`, `operators_by_service_type`, `report`, `reports_by_operator`, `operator_reputation_snapshot`, `checkpoint`, `checkpoints_by_service_type`

**EndBlocker (sweeps, each gas-bounded by `endblocker_sweep_limit`):**
1. Underfunded sweep — force-unbond operators whose grace expired
2. Pending report auto-action — DISMISS or ESCALATE based on per-type `report_timeout_action`
3. Escalated report auto-timeout — REJECT-equivalent if no jury verdict within `max_escalated_blocks`; release contested-T1 escrow back to bond; controller-transfer cases open past the same limit time out
4. Tier-1 escrow release — move uncontested escrowed slashes to community pool after `report_contest_window_blocks`
5. Checkpoint liveness — file a system report (reporter = x/service) against an operator whose checkpoint trails the chain by more than its type's `checkpoint_max_lag_blocks` (0 = not tracked), at most once per lag window
6. Housekeeping — prune system-report dedup keys and expired sweep parks

### x/storage (Permanent Copies)

**Purpose:** A member pays to have a permanent copy of an off-chain file made on Arweave. The chain records the request (sha256, size, an https source), escrows the copy fee and burns the request fee; it never holds the file. Full specification at [`docs/x-storage-spec.md`](x-storage-spec.md).

**Key Features:**
- **Two off-chain roles, both x/service operators approved per module:** storage operators (under the Technical Operations Committee, which approves them, voids completions, sets prices and is paid the copy fee) and scanners (under the Commons Operations Committee, which approves them and lifts flags)
- **Lifecycle:** `PENDING → CLAIMED → COMPLETED → SETTLED`, or `REJECTED` / `EXPIRED` / `CANCELLED`; one request per `(backend, sha256)`; any member may hold a settlement once with a dispute
- **Flags:** an approved scanner can flag removed content; a pending request is refunded, a claimed or completed one has its fee held and then burned unless the flag is lifted
- **Bounded powers:** every closing power is capped per window; rare cases go to governance instead of mechanism

**Messages (18):** `update_params`, `request_permanent_copy`, `add_source`, `cancel_request`, `dispute_completion`, `claim_request`, `extend_claim`, `complete_request`, `decline_request`, `flag_removed`, `unflag_removed`, `void_completion`, `approve_operator`, `remove_operator`, `approve_scanner`, `remove_scanner`, `update_backend`, `update_operational_params`

**Queries (14):** `params`, `backend`, `backends`, `approved_operators`, `approved_scanners`, `operator_standing`, `request`, `request_by_hash`, `requests_by_status`, `requests_by_requester`, `requests_by_operator`, `removed_hash`, `quote_fee`, `request_location`

**EndBlocker:** runs the due entries of the single `Deadlines` timer queue (every status with a time limit has one), retrying an entry that fails. No BeginBlocker.

## Federation Layer

### x/federation (Cross-Chain Exchange)

**Purpose:** Enables Spark Dream chains to exchange content, verify reputation, and link identities with other Spark Dream chains (via IBC) and external social protocols (ActivityPub, AT Protocol) via off-chain bridges.

**Key Features:**
- **Three layers:** On-chain primitives (peer registry, policies) → IBC protocol (chain-to-chain, trustless) → off-chain bridges (ActivityPub/AT Protocol, staked operators)
- **Sovereignty first:** Bilateral relationships only, no supergovernment, no cross-chain tokens, no binding reputation, unilateral suspend/remove
- **Peer management:** Commons Council registers/removes peers; Operations Committee manages policies. Each peer carries an optional `controller_group` (Decision 2 of the federation→service migration) — the x/commons Group that resolves tier-1 reports against that peer's bridge operators. Empty → defaults to Operations Committee at `MsgRegisterBridge` time and the resolved address is captured on the resulting `service.Operator`.
- **Content federation:** Inbound content stored in x/federation (leaf module — content modules unaware); per-peer content type allowlists, inbound + outbound rate limits, moderation
- **Content verification:** Bridge content enters as PENDING_VERIFICATION; independent community verifiers (DREAM-bonded via `BondedRole(ROLE_TYPE_FEDERATION_VERIFIER)` in x/rep, ESTABLISHED+ trust) fetch source content and confirm hash match. Challenges use two-phase resolution: anonymous community members submit hashes via x/shield (ZK-proven membership, scoped nullifiers) for fast quorum-based auto-resolution; human jury via x/rep as fallback. IBC content verified by light client (no verifier needed). On CHALLENGE_UPHELD, federation files a system report against the bridge operator via `serviceKeeper.OpenSystemReport`; the controller resolves via the standard `service.MsgResolveReport` pipeline.
- **Reputation bridging:** IBC attestation model with no discount rate: the local trust credit is the lower of the remote level and `global_max_trust_credit` (default 1 = PROVISIONAL), with a 30-day TTL on mainnet
- **Identity linking:** Two-phase IBC challenge-response proving key ownership; bridge-verified links for external protocols
- **Bridge bindings (federation-owned) vs operator economics (x/service-owned):** Federation's `BridgeBinding` record holds the per-peer endpoint, content statistics, and `suspended` flag. The SPARK bond, status, unbonding queue, and slashing history live on the `service.Operator` keyed by `(address, service_type)` where `service_type` is `federation-bridge-activitypub` or `federation-bridge-atproto`. Per Decision 1a of the federation→service migration, one operator address holds one bond per protocol and shares it across multiple peer bindings under that protocol. Operators top up via `service.MsgTopUpBond`, unbond via `service.MsgUnbondOperator`; slashing flows through `service.MsgReportOperator`. The `suspended` flag is toggled by `AfterOperatorUnderfunded`/`AfterOperatorReFunded` hooks (federation refuses content submissions from suspended bindings).
- **Creator-signed outbound:** `MsgFederateContent` requires the content creator's signature (or x/session delegation), preventing relayers from fabricating content
- **Compensation:** Both roles are paid SPARK from the community pool, by different modules, each skimming before x/split in BeginBlock. Federation pays bridge operators from its own capped daily claim (`operator_reward_inflation_share`), volume-weighted on independently verified submissions; x/rep pays verifiers from the federation-verifier reward pool (plus a DREAM stipend), scored on accuracy from the shared `RoleActivity`
- **Token separation:** Bridge operators stake SPARK only (via x/service); verifiers bond DREAM only (via x/rep `BondedRole`). DREAM is never transferred cross-chain.
- **Invariants + recovery:** `orphan-bindings` (every BridgeBinding references a live `service.Operator`) and `bindings-by-operator-index` (reverse index agrees with primary) module invariants catch state drift from fail-soft hook panics. `MsgPruneOrphanBindings` and `MsgResyncBridgeCount` are dual-authority (Operations Committee OR gov) recovery messages — pure cleanup, no value mutation.

**Messages (28):** `update_params`, `register_peer`, `remove_peer`, `suspend_peer`, `resume_peer`, `update_peer_policy`, `update_peer_info`, `register_bridge`, `update_bridge`, `submit_federated_content`, `federate_content`, `attest_outbound`, `moderate_content`, `link_identity`, `unlink_identity`, `confirm_identity_link`, `attest_identity_link`, `request_reputation_attestation`, `verify_content`, `challenge_verification`, `submit_arbiter_hash`, `escalate_challenge`, `resolve_escalated_challenge`, `update_operational_params`, `update_peer_controller`, `resync_bridge_count`, `prune_orphan_bindings`, `revoke_identity_link`

**Queries (20):** `params`, `get_peer`, `list_peers`, `get_peer_policy`, `get_bridge_binding`, `list_bridge_bindings`, `get_federated_content`, `list_federated_content`, `get_identity_link`, `list_identity_links`, `resolve_remote_identity`, `get_pending_identity_challenge`, `list_pending_identity_challenges`, `get_reputation_attestation`, `list_outbound_attestations`, `verifier_activity`, `operator_reward_pool`, `get_verification_record`, `get_escalated_challenge`, `federated_content_body`

**BeginBlocker:** funds the bridge-operator reward pool from the community pool (capped daily claim, before x/split).

**EndBlocker (12 phases):**
1. Prune expired federated content
2. Prune expired reputation attestations
3. Prune expired unverified identity links; withdraw identity attestations of slashed bridge operators
4. Prune expired identity challenges
5. Expire unverified content (PENDING_VERIFICATION → HIDDEN after verification_window)
6. Release verifier bond commitments (challenge_window expired without challenge)
7. Expire arbiter resolution windows (no quorum → escalate to jury)
8. Finalize auto-resolutions (escalation window expired → verdict final); retry failed settlements and operator reports x/service refused under its rate limit
9. Process peer removal queue (cursor-based)
10. Bridge-operator rewards: distribute the operator reward pool and burn its overflow once per reward epoch (verifier pay is distributed by x/rep)
11. Bridge binding monitoring (inactivity warnings only — bond/underfunded signals come from x/service hooks)
12. Clean stale rate limit counters (inbound + outbound)

**IBC Application:**
- Port: `federation`, Channel: UNORDERED, Version: `federation-1`
- Packet types: `ReputationQueryPacket`, `ContentPacket`, `IdentityVerificationPacket`, `IdentityVerificationConfirmPacket`

## Shielded Execution System

x/shield provides a unified shielded execution layer that replaces per-module anonymous messaging. Any module can register operations for shielded execution, and x/shield handles all ZK proof verification, nullifier management, and gas payment.

### How It Works

```
CLIENT-SIDE                                    ON-CHAIN

1. Register ZK public key (one-time)
   MsgRegisterZkPublicKey(zk_pub_key)    ──▶ x/rep stores on Member proto
                                              Trust tree rebuilt in EndBlocker

2. Fetch trust tree root                  ◀── x/rep provides current root
   + Merkle proof for leaf                    (persistent KV sparse Merkle tree)

3. Compute nullifier
   null = MiMC(domain, secretKey, scope)

4. Generate ZK proof (~2-5s)              ── Proves:
   Public:  merkleRoot, nullifier,            - "I know a secretKey whose publicKey
            minTrustLevel, scope                 is in the tree at this trust level"
   Private: secretKey, trustLevel,            - "This nullifier is correctly derived"
            merklePath, pathIndices            - "My trust level ≥ minimum required"

5. Choose execution mode:

   IMMEDIATE MODE:
   ──────────────
   Submit MsgShieldedExec with:          ──▶ x/shield verifies proof (~2-5ms)
     inner_message (cleartext)                Checks nullifier not used
     proof, nullifier, merkle_root            Checks rate limit
     exec_mode = IMMEDIATE                    Dispatches inner msg via router
                                              Target module executes (shield = sender)

   ENCRYPTED BATCH MODE:
   ─────────────────────
   Encrypt (inner_msg + proof) with      ──▶ x/shield stores in pending queue
     TLE master public key                    Validates payload size
   Submit MsgShieldedExec with:               Checks pending nullifier dedup
     encrypted_payload (ciphertext)           At epoch boundary:
     nullifier (cleartext, for dedup)           Validators submit decryption shares
     target_epoch = current epoch               Keys reconstructed (2/3 threshold)
     exec_mode = ENCRYPTED_BATCH                Batch decrypted and shuffled
                                                Proofs verified, ops executed
```

### Nullifier Domains

Each shielded operation type registers a unique domain. x/shield manages all nullifiers centrally:

| Domain | Module | Action | Scope | Rate Limit |
|--------|--------|--------|-------|------------|
| 1 | x/blog | Anonymous post | Epoch window (12 shield epochs, ~1 hour) | 1 per window |
| 2 | x/blog | Anonymous reply | post_id | 1 per post |
| 8 | x/blog | Anonymous reaction | reply_id, else post_id | 1 per post or reply |
| 11 | x/forum | Anonymous post or reply | Epoch window (3 shield epochs, ~15 min) | 1 per window |
| 12 | x/forum | Anonymous upvote or downvote | post_id | 1 per post |
| 21 | x/collect | Anonymous collection | Epoch window (288 shield epochs, ~1 day) | 1 per window |
| 22 | x/collect | Anonymous upvote or downvote | target_type + target_id | 1 per target |
| 23 | x/collect | Manage an anonymous collection (ownership mode) | — | Owner proof per operation; no nullifier recorded |
| 31 | x/commons | Anonymous proposal | Current epoch | 1 per epoch |
| 32 | x/commons | Secret-ballot proposal vote | proposal_id | 1 per proposal |
| 33 | x/commons | Secret-ballot poll vote | poll_id | 1 per poll |
| 41 | x/rep | Anonymous challenge (registered, inactive) | Global | — |
| 51 | x/federation | Anonymous arbiter hash | content_id | 1 per content item |

### Module-Paid Gas System

x/shield eliminates the need for relay addresses and per-module subsidy budgets. Instead:

- **BeginBlocker** auto-funds the shield module account from the community pool (up to `max_funding_per_day`)
- **ShieldGasDecorator** intercepts `MsgShieldedExec` at the ante handler stage and pays gas from the shield module account
- **Submitters need zero balance** — no fee payment patterns to correlate with identity
- **Per-identity rate limiting** prevents gas abuse (configurable `max_execs_per_identity_per_epoch`)

## Module Dependency Graph

```
                    ┌──────────────┐
                    │   x/gov      │
                    │   (SPARK)    │
                    └──────┬───────┘
                           │
              ┌────────────┴────────────┐
              │                         │
              ▼                         ▼
      ┌──────────────┐          ┌──────────────┐
      │ x/distribution│         │  x/futarchy  │
      │  (15% tax)   │          │  (markets)   │
      └──────┬───────┘          └──────┬───────┘
             │                         │
             ▼                         │
      ┌──────────────┐                 │
      │   x/split    │                 │
      │ (50/30/20)   │                 │
      └──────┬───────┘                 │
             │                         │
             ▼                         ▼
      ┌─────────────────────────────────────┐
      │            x/commons                │
      │     (Three Pillars Governance)      │
      │                                     │
      │  ┌─────────┐ ┌─────────┐ ┌─────────┐│
      │  │ Commons │ │Technical│ │Ecosystem││
      │  │ Council │ │ Council │ │ Council ││
      │  │  (50%)  │ │  (30%)  │ │  (20%)  ││
      │  └────┬────┘ └────┬────┘ └────┬────┘│
      │       │           │           │     │
      │    ┌──┴──┐     ┌──┴──┐     ┌──┴──┐  │
      │    │HR   │     │HR   │     │HR   │  │
      │    │Ops  │     │Ops  │     │Ops  │  │
      │    └─────┘     └─────┘     └─────┘  │
      └──────────────────┬──────────────────┘
                         │
          ┌──────────────┼──────────────┐
          ▼              ▼              ▼
   ┌──────────────┐ ┌──────────┐ ┌──────────────┐
   │   x/rep      │ │ x/name   │ │  x/reveal    │
   │              │ │          │ │              │
   │ Members      │ │ Identity │ │ Tranched     │
   │ DREAM Token  │ │ Registry │ │ Funding      │
   │ Reputation   │ │ Disputes │ │ Verification │
   │ Initiatives  │ │          │ │              │
   │ Challenges   │ └──────────┘ └──────────────┘
   │ Trust Tree   │
   └──────┬───────┘
          │
    ┌─────┼─────────────────┐
    ▼     ▼                 ▼
┌────────┐┌──────────────┐
│x/season││  x/common    │
│        ││  (types)     │
│Seasons │└──────────────┘
│XP/Guild│       │
│Quests  │       │
│Retro $ │       ▼
└────────┘┌──────────────┐
          │  x/forum     │
          │  (narrow     │
          │   ForumKeeper│
          │   surface:   │
          │   3 methods) │
          └──────────────┘

    ┌──────────────────────┐
    ▼          ▼           ▼
┌────────┐┌────────┐┌──────────┐
│x/blog  ││x/forum ││x/collect │
│        ││        ││          │
│Posts   ││Threads ││Collections│
│Replies ││Bounties││Curation  │
│Shield- ││Shield- ││Shield-   │
│Aware   ││Aware   ││Aware     │
└────────┘└────────┘└──────────┘

          ┌──────────────────────┐
          │      x/shield        │
          │   (Privacy Layer)    │
          │                      │
          │ Shielded Execution   │
          │ ZK Proof Verification│
          │ TLE / DKG / Beacon   │
          │ Centralized Nullifiers│
          │ Module-Paid Gas      │
          └──────────────────────┘
          Depends on: x/rep (trust tree),
          x/distribution (funding),
          x/staking, x/slashing (validators)
          Depended on by: x/rep (jury
          draws read the randomness
          beacon, late-wired)

          ┌──────────────────────┐
          │     x/session        │
          │   (Grant Registry)   │
          │                      │
          │ Session Keys         │
          │ Scoped Delegation    │
          │ Fee Delegation       │
          │ Non-Recursive Exec   │
          └──────────────────────┘
          Depends on: x/bank, x/auth,
          msgServiceRouter
          Depended on by: x/commons
          (RecurringSpend wrappers),
          x/artifact (Harberger tax)

          ┌──────────────────────┐
          │     x/service        │
          │                      │
          │ SPARK-Bonded Off-    │
          │ Chain Operators      │
          │ Per-Service-Type     │
          │ Configs              │
          │ Two-Tier Slashing    │
          │ Tier-1 Escrow        │
          │ System Reports (priv)│
          │ ServiceHooks (4)     │
          └──────────────────────┘
          Depends on: x/auth (forward-derive
          for OpenSystemReport), x/bank
          (bond escrow), x/commons
          (IsGroupAddress, controller),
          x/rep (jury via
          CreateSeatedAppeal,
          service-operator reputation
          tag), x/distribution
          (community pool deposit),
          x/session (operator key
          delegation)
          Depended on by: x/federation
          (bridge operator economics),
          x/storage (operator and
          scanner approvals),
          x/commons (subscribes to
          AfterOperatorDissolved hook
          to cancel RecurringSpend)

          ┌──────────────────────┐
          │    x/federation      │
          │  (Leaf Dependency)   │
          │                      │
          │ Cross-Chain Content  │
          │ Content Verification │
          │ Reputation Bridging  │
          │ Identity Linking     │
          │ BridgeBindings       │
          │   (endpoint + stats; │
          │    bond owned by     │
          │    x/service)        │
          │ IBC Application      │
          └──────────────────────┘
          Depends on: x/commons (auth,
          IsGroupPolicyAddress for
          controller validation,
          OpsComm policy address),
          x/service (bridge operator
          economics — RegisterOperator,
          TopUpBond, OpenSystemReport;
          subscribes to all 4 hooks),
          x/rep (reputation, verifier
          DREAM bonds via BondedRole,
          jury), x/name, x/bank
          (challenge/escalation fees),
          x/shield (anonymous arbiter
          resolution via ZK proofs),
          x/distribution, x/mint
          (operator reward claim),
          ibc-go
          Depended on by: nothing
          (leaf module)

          ┌──────────────────────┐
          │     x/artifact       │
          │                      │
          │ NFT Classes, Editions│
          │ Inbox, Market        │
          │ Renderers            │
          └──────────────────────┘
          Depends on: x/rep, x/commons,
          x/identity, x/distribution,
          x/session (Harberger tax),
          x/season (nominations),
          x/gnovm (renderers)

          ┌──────────────────────┐
          │      x/vault         │
          │    (Leaf Module)     │
          │                      │
          │ Shared Accounts      │
          │ Weighted Signers     │
          └──────────────────────┘
          Depends on: msgServiceRouter,
          x/rep, x/identity

          ┌──────────────────────┐
          │     x/storage        │
          │    (Leaf Module)     │
          │                      │
          │ Permanent Copies     │
          │ Operators, Scanners  │
          └──────────────────────┘
          Depends on: x/rep, x/service,
          x/commons, x/distribution,
          x/identity
```

### Cross-Module Keeper Wiring (app.go)

Many keepers are wired manually after `depinject.Inject()` to break cyclic dependencies:

```
x/commons    ← SetGovKeeper(gov), SetRouter(msgServiceRouter)
             ← SetNameKeeper(name), SetForumKeeper(forum), SetSeasonKeeper(season)
             ← SetIdentityKeeper(identity), SetStakingKeeper(staking)
             ← SetSessionKeeper(session), SetRepKeeper(rep)

x/futarchy   ← SetCommonsKeeper(commons), SetRepKeeper(rep)
             ← SetIdentityKeeper(identity), SetHooks(commons)

x/season     ← SetRepKeeper(rep), SetNameKeeper(name), SetCommonsKeeper(commons)
             ← SetBlogKeeper(blog), SetForumKeeper(forum), SetCollectKeeper(collect)
             ← SetArtifactKeeper(artifact)

x/blog       ← SetRepKeeper(rep), SetIdentityKeeper(identity)
             ← SetCommonsKeeper(commons)

x/forum      ← SetSeasonKeeper(season), SetIdentityKeeper(identity)

x/collect    ← SetRepKeeper(rep), SetForumKeeper(forum)
             ← SetIdentityKeeper(identity)

x/rep        ← SetSeasonKeeper(season)  [via shared lateKeepers pointer]
             ← SetForumKeeper(forum)    [via lateKeepers — 3-method ForumKeeper
                                         interface: PruneTagReferences,
                                         GetPostAuthor, GetPostTags.
                                         Tag storage + bond mechanics live
                                         in x/rep itself]
             ← SetBlogKeeper(blog), SetCollectKeeper(collect)
             ← SetIdentityKeeper(identity), SetStakingKeeper(staking)
             ← SetDistrKeeper(distr), SetMintKeeper(mint)
                                         [adapters; bonded-role reward
                                          funding]
             ← SetBeaconSource(shield)   [jury draws]
             ← SetVaultChecker(vault.IsVault)
             ← AddMemberZeroingHook(reveal, season, forum, name)
             ← SetMigrationHooks(service, artifact, name, commons, season,
                                 session, federation, vault)
             ← RegisterModerationAppealTarget(COLLECT_HIDE)
             ← SetHooks(NewMultiRepHooks(BlogRepHooks, ForumRepHooks,
                                         CollectRepHooks))
                                         [AfterMemberAdmitted fires from
                                          MsgAcceptInvitation — each uses
                                          it to enqueue the new member for
                                          pre-admission-ephemeral promotion;
                                          non-tx-halting]

x/split      ← SetDistrKeeper(distr)    [via adapter]
             ← SetIdentityKeeper(identity)

x/shield     ← SetRepKeeper(rep), SetDistrKeeper(distr)
             ← SetSlashingKeeper(slashing), SetStakingKeeper(staking)
             ← SetIdentityKeeper(identity), SetRouter(msgServiceRouter)
             ← RegisterShieldAwareModule(blog, forum, collect, rep, commons, federation)

x/name       ← SetIdentityKeeper(identity)

x/artifact   ← SetIdentityKeeper(identity), SetRepKeeper(rep)
             ← SetCommonsKeeper(commons), SetDistrKeeper(distr)
             ← SetGnoVMKeeper(adapter over x/gnovm's Query/Eval route)
             ← SetSessionKeeper(adapter), SetSeasonKeeper(adapter)

x/vault      ← SetRouter(msgServiceRouter), SetRepKeeper(rep)
             ← SetIdentityKeeper(identity)

x/storage    ← SetIdentityKeeper(identity), SetRepKeeper(rep)
             ← SetServiceKeeper(service), SetCommonsKeeper(commons)
             ← SetDistrKeeper(distr)

x/session    ← SetIdentityKeeper(identity), SetDistrKeeper(distr)
             ← SetRouter(msgServiceRouter), SetCommonsKeeper(commons)
             ← SetGranterOwner(commons module address, commons)
             ← SetClaimHooks(commons.SessionClaimHook) [late-wired so x/commons
                                                        gates council-policy grants
                                                        via PreCheck + PostCommit]

x/identity   ← SetBankKeeper(bank) [required, seeds DenomMetadata + invariants]
             ← SetStakingKeeper(staking) [optional, invariant 5 only]
             ← SetMintKeeper(mint)       [optional, invariant 5 only]

x/guardian   ← SetIdentityKeeper(identity)
             ← SetMintKeeper(mint), SetStakingKeeper(staking)
             ← SetDistrKeeper(distr), SetGovKeeper(gov)
             ← SetSlashingKeeper(slashing), SetAuthKeeper(auth)
             [late-wired, mostly through app-layer adapters; filters that
              need the identity, mint or staking keeper fail closed until
              it is wired]

x/service    ← SetIdentityKeeper(identity)
             ← SetCrossModuleKeepers(commons, rep, distr) [trimmed adapter
                                                            interfaces]
             ← SetHooks(NewMultiServiceHooks(
                   federation hooks,  // federation FIRST — cleans bindings
                   commons hooks))    // commons SECOND — cancels RecurringSpend

x/federation ← SetBankKeeper(bank), SetCommonsKeeper(commons), SetRepKeeper(rep)
             ← SetNameKeeper(name), SetIdentityKeeper(identity)
             ← SetCollectKeeper(collect)
             ← SetDistrKeeper(distr), SetMintKeeper(mint)
                                       [adapters; operator reward funding]
             ← SetServiceKeeper(NewFederationServiceAdapter(service))
                                       [trimmed adapter so federation
                                        doesn't import servicetypes
                                        internals]
```

The `lateKeepers` pattern in x/rep and x/commons uses a shared pointer struct so that `Set*Keeper()` mutations are visible to all keeper value copies (including the one inside AppModule's msgServer). x/federation, x/vault and x/storage are **leaf modules** — no other module's keeper depends on them, so they have no cycle risk; x/session depends only on x/bank, x/auth and the message router, and the modules that use it (x/commons, x/artifact) are wired to it after depinject.

**ServiceHooks ordering note.** The `MultiServiceHooks` slice order in [`app/app.go`](../app/app.go) is load-bearing: federation hooks run **before** commons hooks on `AfterOperatorDissolved` / `AfterOperatorRetired` so federation cleans bindings first; commons then cancels matching `RecurringSpend` schedules independently. Each hook handler is wrapped in `defer recover` (fail-soft) — a bug in either consumer must never roll back an x/service slash, which would brick all bridge accountability chain-wide. The federation-side `federation_hook_failure` event surfaces swallowed panics for off-chain monitors; the `MsgPruneOrphanBindings` and `MsgResyncBridgeCount` dual-authority messages are the recovery path.

**EndBlocker ordering** (set in `app/app_config.go`): x/service runs **before** x/federation so hook-fired binding state mutations (suspend/resume, prune) settle before federation's own per-block work runs. Otherwise federation's peer-pruning iteration could miss bindings that were about to be suspended in the same block.

## Fund Flows

### SPARK Flow (External Value)

```
┌─────────────────────────────────────────────────────────────────────────┐
│                          SPARK FLOW                                     │
└─────────────────────────────────────────────────────────────────────────┘

Transaction Fees + Inflation (2% - 5% annual, IMMUTABLE)
                    │
                    ▼
            x/distribution
                    │
            ┌───────┴───────┐
            │               │
            ▼               ▼
    85%: Staking      15%: Community Pool
    Rewards                 │
    (validators/            │
    delegators)             ▼
                        x/split
                            │
            ┌───────────────┼───────────────┐
            │               │               │
            ▼               ▼               ▼
    50%: Commons      30%: Technical   20%: Ecosystem
    Treasury          Treasury         Treasury
    (SPARK)           (SPARK)          (SPARK)
            │               │               │
            └───────────────┴───────────────┘
                            │
                            ▼
        Councils and Operations Committees
        spend by proposal, inside MaxSpendPerEpoch
                            │
            ┌───────────────┼───────────────┐
            │               │               │
            ▼               ▼               ▼
    External expenses   Contributors    Treasury staking
    ├── Security audits (x/rep SPARK    (delegated through
    ├── Infrastructure   pay)            x/commons, capped
    ├── External grants ├── Project      at 20% of bonded
    └── Third-party     │   SPARK:       stake, no x/gov
        services        │   escrowed at  voting power)
                        │   approval,
                        │   paid to the
                        │   assignee on
                        │   completion,
                        │   remainder
                        │   returned
                        └── Sponsorship
                            of a single
                            initiative
```

### DREAM Flow (Internal Value)

```
┌─────────────────────────────────────────────────────────────────────────┐
│                          DREAM FLOW                                     │
└─────────────────────────────────────────────────────────────────────────┘

Council Operations Committee
approves project DREAM budget
            │
            ▼
    Project created with
    DREAM minting authorization
            │
            ▼
    Initiative created from
    project budget allocation
            │
            ▼
    Assignee completes work
    + Stakers build conviction
            │
            ▼
    Conviction threshold met
    + Challenge period passed
            │
            ▼
    ┌───────────────────────────────────────┐
    │           DREAM MINTED                │
    ├───────────────────────────────────────┤
    │ Completer: Budget × 90%               │
    │ Treasury:  Budget × 10%               │
    │ Stakers:   completion bonus, up to    │
    │            10% of budget (≤ 3× the    │
    │            external stake)            │
    │ Reviewers: 5% of budget × tier mult   │
    └───────────────────────────────────────┘
            │
            ▼
    DREAM in circulation
            │
    ┌───────┴───────┐
    │               │
    ▼               ▼
    Staked          Unstaked
    (working,       (decaying)
    0.025%/epoch    │
    decay on        │
    stake records)  │
    │               ▼
    │           0.2%/epoch decay
    │           (burned)
    │
    ▼
    Various sinks:
    ├── Slashing penalties (burned)
    ├── Failed challenges (burned)
    ├── Failed invitations (burned)
    ├── Transfer tax 3% (burned)
    ├── Content author bonds (slashable)
    ├── Curator challenge bonds (slashable)
    ├── Content conviction stakes (locked; staked decay only, never slashed)
    ├── Non-member collaborator stakes (locked; fraction burned on HIDDEN exit)
    └── Display name appeal stakes (burned on loss)

Additional DREAM minting sources:
    ├── Seasonal staking pool (budget sized from last season's mints, at most 25,000 DREAM/season; yield capped at 0.05%/epoch)
    ├── Interim compensation (50-2,500 DREAM, treasury-funded first)
    ├── Retroactive public goods funding (25% of initiative minting, 10K-75K, treasury-funded first)
    ├── Juror pay, challenger rewards, referral rewards (5% of an invitee's earnings)
    ├── Federation verifier stipend and forum curation rewards (5 DREAM each)
    └── x/reveal tranche payouts (minus 20% holdback)
```

### Initiative Reward Distribution

```
Initiative Budget: 500 DREAM (Standard tier)
Reputation gates who may take the initiative, not the size of the reward

┌─────────────────────────────────────────┐
│         REWARD DISTRIBUTION             │
├─────────────────────────────────────────┤
│                                         │
│  Completer: 500 × 90% = 450 DREAM       │
│                                         │
│  Treasury: 500 × 10% = 50 DREAM         │
│                                         │
│  Staker completion bonus:               │
│    min(10% × 500, 3 × external stake)   │
│    = up to 50 DREAM, shared by stakers  │
│                                         │
│  Review fee (when reviewed):            │
│    5% × 1.0 (tier) × 500 = 25 DREAM     │
│                                         │
└─────────────────────────────────────────┘

Total Minted: 450 + 50 = 500 DREAM, plus up to 50 + 25 DREAM

Stakers also earn from the seasonal staking pool while staked:
at most 0.05% of stake per epoch (1,000 DREAM for 14 epochs = up to 7 DREAM),
against 0.025% per epoch of staked decay.
```

## Governance Structure

### The Three Pillars

The governance power is distributed across three specialized councils, each with a specific mandate and funding allocation:

- **Commons Council (50% Funding):** Focuses on Culture, Arts, and Events.
- **Technical Council (30% Funding):** Responsible for Infrastructure, Upgrades, and Security.
- **Ecosystem Council (20% Funding):** Manages the Treasury and Grants for growth.

This architecture is designed to solve the "voter apathy" and "uninformed voting" problems of DAOs. Instead of every token holder voting on every upgrade or grant:

1. **Token holders** elect and fund expert **Councils** and **Committees**.
2. **Councils** and **Committees** make day-to-day decisions.
3. **Markets** (Futarchy) continuously evaluate the councils' performance, automatically rewarding success with longer terms or punishing failure with shorter terms.

### Council Hierarchy

```
┌─────────────────────────────────────────────────────────────────────────┐
│                     GOVERNANCE HIERARCHY                                │
└─────────────────────────────────────────────────────────────────────────┘

x/gov (SPARK holders)
    │
    ├── Parameter changes (chain-wide)
    ├── Emergency actions
    └── Constitutional amendments
            │
            ▼
┌───────────────────────────────────────────────────────────────┐
│                    THREE PILLARS                              │
├───────────────────┬───────────────────┬───────────────────────┤
│   Commons (50%)   │  Technical (30%)  │   Ecosystem (20%)     │
│                   │                   │                       │
│ Culture, Arts,    │ Infrastructure,   │ Treasury, Grants,     │
│ Events, Community │ Upgrades, Security│ Partnerships, Growth  │
├───────────────────┼───────────────────┼───────────────────────┤
│ ┌───────────────┐ │ ┌───────────────┐ │ ┌───────────────────┐ │
│ │ Governance(HR)│ │ │ Governance(HR)│ │ │ Governance (HR)   │ │
│ │ (2-5 members) │ │ │ (2-5 members) │ │ │ (2-5 members)     │ │
│ │               │ │ │               │ │ │                   │ │
│ │ - Council     │ │ │ - Council     │ │ │ - Council         │ │
│ │   membership  │ │ │   membership  │ │ │   membership      │ │
│ │ - Key recovery│ │ │               │ │ │                   │ │
│ └───────────────┘ │ └───────────────┘ │ └───────────────────┘ │
│ ┌───────────────┐ │ ┌───────────────┐ │ ┌───────────────────┐ │
│ │ Ops Committee │ │ │ Ops Committee │ │ │ Ops Committee     │ │
│ │ (2-5 members) │ │ │ (2-5 members) │ │ │ (2-5 members)     │ │
│ │               │ │ │               │ │ │                   │ │
│ │ - Budgets     │ │ │ - Budgets     │ │ │ - Budgets         │ │
│ │ - Projects    │ │ │ - Projects    │ │ │ - Projects        │ │
│ │ - Operations  │ │ │ - Operations  │ │ │ - Operations      │ │
│ └───────────────┘ │ └───────────────┘ │ └───────────────────┘ │
└───────────────────┴───────────────────┴───────────────────────┘

Cross-Council Mechanisms:
├── Veto power (a group's parent, the parent's veto policy or x/gov cancels
│   the group's pending proposals with MsgVetoGroupProposals)
├── Golden share (the Commons Council holds a seat on the Technical and
│   Ecosystem Councils equal to the weight of all their other members)
├── Commons Supervisory Board (the Technical and Ecosystem Council policies,
│   threshold 2; parent of the Commons Governance Committee, which waits
│   7 days on mainnet before executing, so a board veto can land first)
└── Appeals of moderation and member actions go to an x/rep jury
```

### Decision Routing

```
Decision Type              │ Handler                │ Approval Required
───────────────────────────┼────────────────────────┼──────────────────────
Member warning             │ Commons Ops Committee  │ Proposal (or Commons
Member demotion (30% rep)  │ (member report)        │ Council, x/gov)
Zeroing                    │                        │
Appeal of any of the above │ Random jury (5)        │ 2/3 supermajority
                           │                        │
Project (≤10K DREAM)       │ One Ops Committee      │ Direct approval, no SPARK,
                           │ member                 │ not the project's creator
Project (>10K DREAM)       │ Ops Committee or       │ Proposal
                           │ council (or x/gov)     │
Permissionless project     │ ESTABLISHED+ creator   │ None (fee burned, tier cap)
Project SPARK budget       │ Ops Committee proposal │ Within its epoch spend limit
Larger project SPARK budget│ Council proposal       │ Within the council's limit
Initiative sponsorship     │ Any member, or a body  │ Own SPARK; a body by proposal
                           │ with a treasury        │
                           │                        │
Operational params         │ Commons Ops Committee  │ Proposal (50% of members,
                           │                        │ 5-day vote); some modules
                           │                        │ (x/rep, x/blog) accept one
                           │                        │ member's signature
Council decision           │ Council proposal       │ 51% (Commons) or 66%, 5 days
Full module params         │ x/gov (SDK modules     │ SPARK-holder vote, 5 days
                           │ through x/guardian)    │
```

## Member Lifecycle

```
┌─────────────────────────────────────────────────────────────────────────┐
│                       MEMBER LIFECYCLE                                  │
└─────────────────────────────────────────────────────────────────────────┘

                    ┌──────────────┐
                    │   Outsider   │
                    │  (no access) │
                    └──────┬───────┘
                           │
                    Receives invitation
                    (inviter stakes DREAM)
                           │
                           ▼
                    ┌──────────────┐
                    │     New      │ ─────────────────────────────────┐
                    │  Trust Lvl 0 │                                  │
                    └──────┬───────┘                             Accountability
                           │                                     Period
              Complete 3+ initiatives or interims,               (150 epochs,
              earn 50+ rep                                       ~1 season)
                           ▼                                          │
                    ┌──────────────┐                                  │
                    │ Provisional  │ ◀────────────────────────────────┘
                    │  Trust Lvl 1 │   Invitation stake released (burned if
                    └──────┬───────┘   the invitee is zeroed first; 15% burned
                           │           if the window closes with neither)
              Complete 10+ initiatives or interims, earn 200+ rep
                           │
                           ▼
                    ┌──────────────┐
                    │ Established  │
                    │  Trust Lvl 2 │
                    └──────┬───────┘
                           │
              500+ rep, 1+ full season active
                           │
                           ▼
                    ┌──────────────┐
                    │   Trusted    │
                    │  Trust Lvl 3 │
                    └──────┬───────┘
                           │
              1000+ rep, 2+ seasons
                           │
                           ▼
                    ┌──────────────┐
                    │     Core     │
                    │  Trust Lvl 4 │
                    └──────────────┘


Trust Level Permissions:
──────────────────────────────────────────────────────────────────────────
Level       │ Invitations │ Unlocks at this level
──────────────────────────────────────────────────────────────────────────
New         │ 0           │ Membership; Apprentice-tier work
Provisional │ 5           │ Make content permanent, bond as collect curator,
            │             │ nominate content for retro funding
Established │ 10          │ Permissionless projects, tag creation, pins,
            │             │ reveal proposals, bond as initiative reviewer
            │             │ or federation verifier
Trusted     │ 10          │ ─
Core        │ 20          │ ─
──────────────────────────────────────────────────────────────────────────

Initiative tiers and jury seats are gated by per-tag reputation, not trust
level: a tier needs its min_reputation (0 / 25 / 100 / 250) and a juror
needs 50+ reputation.

Note: Committees hold 2-5 members. Genesis seeds each committee with the
founder alone; from its second member on, a committee never shrinks below 2.
```

## Initiative Lifecycle

```
┌─────────────────────────────────────────────────────────────────────────┐
│                         INITIATIVE LIFECYCLE                            │
└─────────────────────────────────────────────────────────────────────────┘

┌──────────────────┐
│ Project Created  │  Operations Committee approves budget
│ (Budget approved)│
└────────┬─────────┘
         │
         ▼
┌─────────────────────┐
│  Initiative Created │  Creator allocates from project budget
│                     │  Sets: tier, tags, description, template
└────────┬────────────┘
         │
         ▼
┌──────────────────┐
│      Open        │  Visible to eligible members
│                  │  Stakers can begin staking
└────────┬─────────┘
         │
         │ Member claims initiative
         │ (meets reputation requirements)
         ▼
┌──────────────────┐
│    Assigned      │  Assignee working
│                  │  Stakers continue staking
│                  │  Conviction accumulating
└────────┬─────────┘
         │
         │ Assignee submits deliverable
         │
         ▼
┌──────────────────┐
│    Submitted     │  Work under review
│                  │  Review period: 7 epochs
│                  │  Stakers can adjust stakes
└────────┬─────────┘
         │
         │ Review period ends
         │ Conviction check
         │
         ├─────────────────────────────────┐
         │                                 │
         ▼                                 ▼
┌──────────────────┐              ┌──────────────────┐
│ Conviction Met   │              │ Conviction Not   │
│                  │              │ Met              │
└────────┬─────────┘              └────────┬─────────┘
         │                                 │
         ▼                                 ▼
┌──────────────────┐              Extended deadline
│ Challenge Period │              or initiative fails
│ (7 epochs)       │
└────────┬─────────┘
         │
    ┌────┴────┐
    │         │
    ▼         ▼
Challenged  No Challenge
    │              │
    ▼              ▼
┌──────────┐  ┌──────────────┐
│  Jury    │  │  Completed   │
│  Review  │  │              │
└────┬─────┘  │ DREAM minted │
     │        │ Rep granted  │
┌────┴─────┐  │ Stakes return│
│          │  └──────────────┘
▼          ▼
Upheld     Rejected
│          │
▼          ▼
Initiative Initiative
Rejected   Completed
```

**SPARK on an initiative.** The DREAM budget is what the diagram mints. An initiative may also carry SPARK, which is never minted: a `spark_reward` reserved at creation from the SPARK the council escrowed for its project, and whatever sponsors (members or bodies with a treasury) escrowed against it while it was Open or Assigned. Both are paid to the assignee at the same point as "DREAM minted", in full and liquid. On every other ending (closed, rejected after an upheld challenge, project cancelled) the reservation goes back to the project and each sponsor is refunded. See "SPARK Pay" in [x-rep-spec.md](x-rep-spec.md).

## Challenge & Jury System

```
┌─────────────────────────────────────────────────────────────────────────┐
│                      CHALLENGE SYSTEM                                   │
└─────────────────────────────────────────────────────────────────────────┘

Challenge Created
(challenger stakes DREAM, min 50)
(the anonymous path via x/shield is registered but inactive)
        │
        ▼
┌───────────────────┐
│ Assignee Response │
├───────────────────┤
│ - Empty response, │
│   or none within  │
│   3 epochs?       │
│   → Upheld        │
│     (conceded)    │
│                   │
│ - Otherwise:      │
│   → Route to jury │
└────────┬──────────┘
         │
         ▼
┌────────────────────┐
│   Jury Selection   │
├────────────────────┤
│ Criteria:          │
│ - Reputation in    │
│   initiative domain│
│ - Not affiliated   │
│   with parties     │
│ - Not recent juror │
│                    │
│ Selection:         │
│ - Weighted random, │
│   next BeginBlock, │
│   x/shield beacon  │
│ - 5 jurors         │
│ - Optional expert  │
│   witnesses        │
└────────┬───────────┘
         │
         ▼
┌─────────────────────────┐
│     Jury Review         │
├─────────────────────────┤
│ Evidence:               │
│ - Initiative deliverable│
│ - Challenger claim      │
│ - Assignee response     │
│ - Expert testimony      │
│                         │
│ Voting:                 │
│ - Per-criteria          │
│ - Overall verdict       │
│ - Confidence level      │
│ - Reasoning             │
└────────┬────────────────┘
         │
         ▼
┌───────────────────┐
│   Vote Tally      │
├───────────────────┤
│ Uphold challenge: │
│   >2/3 majority   │
│                   │
│ Reject challenge: │
│   >1/2 majority   │
│                   │
│ Inconclusive:     │
│   Ops Committee   │
│   adjudicates     │
└────────┬──────────┘
         │
    ┌────┴────┐
    │         │
    ▼         ▼
┌───────────┐ ┌───────────┐
│ Upheld    │ │Rejected   │
├───────────┤ ├───────────┤
│Work bad   │ │Work good  │
│           │ │           │
│Assignee:  │ │Challenger:│
│- No pay   │ │- Stake    │
│- Rep hit  │ │  burned   │
│           │ │- Rep hit  │
│Challenger:│ │           │
│- Stake    │ │Assignee:  │
│  back     │ │- Normal   │
│- Reward   │ │  reward   │
│           │ │           │
│Stakers:   │ │Stakers:   │
│- Stakes   │ │- Normal   │
│  return   │ │  rewards  │
└───────────┘ └───────────┘
```

### Content Challenges

Content challenges (cross-module) target author bonds on blog posts, forum threads, and collection items:

```
Content Challenge Created
(challenger stakes DREAM)
        │
        ▼
Author has 3 epochs to respond
        │
        ├── No response → Auto-uphold
        │
        ├── Response submitted → Jury review
        │
        ▼
Upheld: Author bond slashed (50% to challenger, 50% burned)
Rejected: Challenger stake burned, author bond returned
```

## Seasonal System

```
┌─────────────────────────────────────────────────────────────────────────┐
│                       SEASON LIFECYCLE                                  │
└─────────────────────────────────────────────────────────────────────────┘

Season Duration: ~150 epochs (~5 months)

┌─────────────────────────────────────────────────────────────────────────┐
│ SEASON START                                                            │
├─────────────────────────────────────────────────────────────────────────┤
│ - New DREAM minting authorization set                                   │
│ - All members start with baseline reputation                            │
│ - DREAM balances unchanged (no reset)                                   │
│ - Previous season archived                                              │
│ - New season theme announced                                            │
│ - Season XP reset to 0                                                  │
└─────────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ SEASON ACTIVE                                                           │
├─────────────────────────────────────────────────────────────────────────┤
│ Normal operations:                                                      │
│ - Initiatives created and completed                                     │
│ - DREAM minted and burned                                               │
│ - Reputation earned (decays 0.5%/epoch, ~47% retained over season)      │
│ - XP accumulated (capped at 200/epoch)                                  │
│ - Achievements unlocked                                                 │
│ - Titles earned                                                         │
│ - Guild activities                                                      │
│ - Quests progressed                                                     │
│ - Leaderboards computed off-chain by indexers                           │
└─────────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ NOMINATION PHASE (14 epochs before season end)                          │
├─────────────────────────────────────────────────────────────────────────┤
│ Retroactive Public Goods Funding:                                       │
│ - PROVISIONAL+ members nominate content (blog/forum/collect), x/rep     │
│   initiatives and jury service, x/artifact impact certificates          │
│ - One member, one voice: nominating content that is already nominated   │
│   adds the member's support to it; no DREAM is staked                   │
│ - Max 5 nominations held per member; support can be withdrawn           │
│ - Support does not count from the author, or between two members who    │
│   support each other's content; a member one invitation hop from the    │
│   author cannot nominate; one nomination per author per member          │
│ - Budget: 25% of initiative minting (10K-75K, treasury-funded first)    │
│ - Max 20 recipients, min 3 counted supporters (1 in the test build)     │
└─────────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ SEASON TRANSITION (~7 epochs)                                           │
├─────────────────────────────────────────────────────────────────────────┤
│ Multi-phase processing (100 members/block batch):                       │
│ 1. Pay retroactive rewards to the authors of the most supported         │
│    nominations (by counted supporters, one block)                       │
│ 2. Snapshot all member stats (seasonal title eligibility decided)       │
│ 3. Archive reputation to lifetime records                               │
│ 4. Reset reputation to baseline (0.5)                                   │
│ 5. Reset season XP                                                      │
│ 6. Grant seasonal titles (Champion, etc.)                               │
│ 7. Cleanup, then start new season (DREAM balances are never reset)      │
│                                                                         │
│ Seasonal titles (genesis definitions):                                  │
│ - Champion (top 10 season XP)                                           │
│ - Rising Star (reached level 5 this season)                             │
│ - Exemplar (reached level 10 this season)                               │
│ - Legend (reached level 20 this season)                                 │
└─────────────────────────────────────────────────────────────────────────┘

Reputation Flow:
───────────────────────────────────────────────────────────────────────
           │ Season 1  │ Season 2  │ Season 3  │ Lifetime
───────────────────────────────────────────────────────────────────────
Start      │    0      │    0      │    0      │   N/A
Earned     │  +150     │  +200     │  +180     │   N/A
End        │   150     │   200     │   180     │   530
Archived   │   150     │   200     │   180     │   530
Reset to   │   0.5     │   0.5     │   0.5     │   N/A
───────────────────────────────────────────────────────────────────────
```

### Gamification Features

```
XP SOURCES                              │ Amount   │ Cap/Epoch
────────────────────────────────────────┼──────────┼──────────
Vote cast                               │    5 XP  │  10 XP
Proposal created                        │   10 XP  │   —
Forum reply received                    │    2 XP  │  50 XP
Forum marked helpful                    │    5 XP  │  50 XP
Invitee completes first initiative      │   20 XP  │   —
Invitee reaches ESTABLISHED             │   50 XP  │   —
Total cap per epoch                     │    —     │ 200 XP

LEVELS (10 tiers):
XP thresholds: [0, 100, 300, 600, 1000, 1500, 2100, 2800, 3600, 4500]

GUILDS:
├── Creation cost: 100 DREAM
├── Size: 3-100 members, max 5 officers
├── Max per season: 3 guilds
├── Hop cooldown: 30 epochs
└── Invite TTL: 30 epochs

QUESTS:
├── Max 5 objectives per quest
├── Max 100 XP reward per quest
├── Max 10 active quests per member
└── Quest chains supported
```

## Progressive Reveal (x/reveal)

```
┌─────────────────────────────────────────────────────────────────────────┐
│                    PROGRESSIVE REVEAL FLOW                              │
└─────────────────────────────────────────────────────────────────────────┘

ESTABLISHED+ member proposes contribution
(existing closed-source project)
Contributor bond: 10% of total valuation
              │
              ▼
┌─────────────────────────────────────────┐
│ Commons Council Review (or x/gov)       │
├─────────────────────────────────────────┤
│ - Evaluate proposed valuation           │
│ - Review tranche structure (max 10)     │
│ - Approve or negotiate terms            │
│ - Max total valuation: 50,000 DREAM     │
└─────────────┬───────────────────────────┘
              │
              ▼
┌─────────────────────────────────────────┐
│ Tranche 1: Foundation                   │
│ Min stake: 100 DREAM                    │
├─────────────────────────────────────────┤
│                                         │
│  Community members stake DREAM          │
│  (returned after verification)          │
│              │                          │
│              ▼                          │
│  Staking deadline: ~2 months            │
│              │                          │
│              ▼                          │
│  Contributor reveals code to IPFS       │
│  Reveal deadline: ~2 weeks              │
│              │                          │
│              ▼                          │
│  Verification period (~2 weeks)         │
│  - Stakers review code                  │
│  - Vote: 60% threshold, min 3 votes    │
│              │                          │
│         ┌────┴────┐                     │
│         │         │                     │
│         ▼         ▼                     │
│     Verified   Disputed                 │
│         │         │                     │
│         ▼         ▼                     │
│   Payout minus  Council review          │
│   20% holdback  (ACCEPT/IMPROVE/REJECT) │
│         │       ~1 month deadline       │
│         ▼                               │
│   Tranche 2 unlocks                     │
│                                         │
└─────────────────────────────────────────┘
              │
              ▼
      [Repeat for each tranche]
              │
              ▼
┌─────────────────────────────────────────┐
│ All Tranches Complete                   │
├─────────────────────────────────────────┤
│ - Holdback (20%) released to contributor│
│ - Code under its open final_license     │
│ - Transitions to normal x/rep Project   │
│ - Future work via standard initiatives  │
│ - Contributor has no special privileges │
└─────────────────────────────────────────┘
```

## Shielded Execution (x/shield)

x/shield is the unified privacy layer that replaces the former x/vote module and per-module anonymous messaging. It provides a single `MsgShieldedExec` entry point for all anonymous operations, with centralized ZK proof verification, nullifier management, TLE threshold encryption, and module-paid gas.

### Why Shielded Execution?

| Problem | Solution |
|---------|----------|
| Vote buying/coercion | Votes can't be proven to third parties |
| Social pressure | No one knows how you voted or posted |
| Arbiter intimidation | Federation arbiters submit their hashes anonymously |
| Fee-based deanonymization | Module-paid gas eliminates fee payment patterns |
| Per-module complexity | Single entry point replaces per-module anonymous messages |
| Timing correlation | Encrypted batch mode hides submission timing |

### Architecture

```
┌─────────────────────────────────────────────────────────────────────────┐
│                    SHIELDED EXECUTION ARCHITECTURE                      │
└─────────────────────────────────────────────────────────────────────────┘

SETUP PHASE (One-time, before mainnet)
──────────────────────────────────────────────────────────────────────────
                    ┌─────────────────────┐
                    │   Trusted Setup     │
                    │   (MPC Ceremony)    │
                    └──────────┬──────────┘
                               │
               ┌───────────────┴───────────────┐
               ▼                               ▼
     ┌─────────────────────┐         ┌─────────────────────┐
     │   Proving Key       │         │   Verifying Key     │
     │   (~50-100 MB)      │         │   (~1-2 KB)         │
     │                     │         │                     │
     │   Distributed to    │         │   Stored on-chain   │
     │   member clients    │         │   by circuit_id     │
     └─────────────────────┘         └─────────────────────┘

REGISTRATION PHASE (Per-member, one-time)
──────────────────────────────────────────────────────────────────────────
     Client                              Chain
        │                                   │
        │  Generate secretKey (random)      │
        │  Compute publicKey = MiMC(sk)     │
        │  Store secretKey securely         │
        │                                   │
        │  ─MsgRegisterZkPublicKey──────▶   │
        │     (zk_public_key bytes)         │
        │                                   │
        │                          x/rep stores on Member proto
        │                          Trust tree rebuilt in EndBlocker
        │                          Leaf = MiMC(zk_public_key, trust_level)
        │                                   │

DKG CEREMONY (Validator setup for encrypted batch mode)
──────────────────────────────────────────────────────────────────────────
     Validators                          Chain
        │                                   │
        │                          DKG auto-triggers when
        │                          min_tle_validators bonded
        │                                   │
        │  INACTIVE → REGISTERING           │
        │  Submit pub key via VoteExtension ▶│
        │                                   │
        │  REGISTERING → CONTRIBUTING       │
        │  Submit DKG shares via VoteExt  ──▶│
        │                                   │
        │  CONTRIBUTING → COMPLAINING       │
        │  → JUSTIFYING → ACTIVE            │
        │  (unanswered complaint            │
        │   disqualifies the dealer)        │
        │                          Master public key derived
        │                          Shamir shares distributed
        │                          TLE ready for use
        │                                   │

SHIELDED EXECUTION
──────────────────────────────────────────────────────────────────────────
     Member                              Chain (x/shield)
        │                                   │
        │  ◀── Query trust tree root ────   │ (from x/rep)
        │  ◀── Query Merkle proof ──────    │
        │                                   │
        │  Compute nullifier:               │
        │  null = MiMC(domain, sk, scope)   │
        │                                   │
        │  Generate ZK proof proving:       │
        │  ┌─────────────────────────────┐  │
        │  │ PUBLIC (on-chain):         │  │
        │  │ - merkleRoot               │  │
        │  │ - nullifier                │  │
        │  │ - minTrustLevel            │  │
        │  │ - scope                    │  │
        │  ├─────────────────────────────┤  │
        │  │ PRIVATE (never revealed):  │  │
        │  │ - secretKey                │  │
        │  │ - trustLevel               │  │
        │  │ - merklePath + indices     │  │
        │  └─────────────────────────────┘  │
        │                                   │
        │  ── MsgShieldedExec ──────────▶   │
        │     (inner_message or             │
        │      encrypted_payload)           │
        │                                   │
        │                          ShieldGasDecorator pays gas
        │                          Verify ZK proof (~2-5 ms)
        │                          Check nullifier not used
        │                          Check rate limit
        │                          ShieldAware module check
        │                          Dispatch inner message
        │                                   │

EXECUTION MODES:
├── IMMEDIATE:        Low latency, content visible, identity hidden
└── ENCRYPTED_BATCH:  TLE-encrypted, batched, shuffled — maximum privacy
```

### Threshold Timelock Encryption (TLE)

For encrypted batch mode, x/shield uses validator-based threshold encryption:

- **DKG ceremony:** Automated state machine (INACTIVE → REGISTERING → CONTRIBUTING → COMPLAINING → JUSTIFYING → ACTIVE) via ABCI vote extensions
- **Master public key:** Derived from validator DKG contributions, used by clients to encrypt payloads
- **Threshold:** 2/3 of validators must submit decryption shares per epoch
- **Batch execution:** EndBlocker decrypts, shuffles, verifies, and executes queued operations
- **Liveness tracking:** Per-epoch validator participation monitoring, violators jailed via x/slashing
- **Validator drift detection:** Auto-triggers new DKG round when validator set changes significantly

### Privacy Guarantees

```
IMMEDIATE MODE (visible on-chain):
├── Merkle root (current or previous epoch)
├── Nullifier (domain-scoped hash)
├── Inner message content (cleartext)
├── ZK proof bytes
└── Shield module as sender (not user address)

ENCRYPTED BATCH MODE (visible on-chain):
├── Merkle root
├── Nullifier (for dedup only)
├── Encrypted payload (ciphertext until epoch boundary)
├── Target epoch
└── After decryption: execution order shuffled

PRIVATE (never revealed in either mode):
├── User's address and secret key
├── User's position in trust tree
├── Merkle proof path
├── Link between user and their action
└── In batch mode: submission timing within epoch
```

### Registered Operation Types

Governance controls which message types can be executed via x/shield:

```
┌────────────────────────────┬────────────────────────────────────────────┐
│ Module                     │ Shielded Operations                        │
├────────────────────────────┼────────────────────────────────────────────┤
│ x/blog                     │ CreatePost, CreateReply, React             │
│ x/forum                    │ CreatePost, UpvotePost, DownvotePost       │
│ x/collect                  │ CreateCollection, UpvoteContent,           │
│                            │ DownvoteContent; collection and item       │
│                            │ management of an anonymous collection      │
│ x/commons                  │ SubmitAnonymousProposal,                   │
│                            │ AnonymousVoteProposal, AnonymousVotePoll   │
│ x/rep                      │ CreateChallenge (registered, inactive)     │
│ x/federation               │ SubmitArbiterHash                          │
└────────────────────────────┴────────────────────────────────────────────┘

Each operation registers: proof_domain, min_trust_level, nullifier_domain,
nullifier_scope_type, scope_field_path, epoch_window, nullifier_mode,
batch_mode, active
```

## Key Parameters Reference

```
┌─────────────────────────────────────────────────────────────────────────┐
│                      KEY PARAMETERS                                     │
└─────────────────────────────────────────────────────────────────────────┘

TIME
├── Epoch duration:              14,400 blocks (~1 day at 6s blocks)
├── Season duration:             150 epochs (~5 months)
├── Season transition:           7 epochs (~1 week)
├── Review period:               7 epochs
├── Challenge period:            7 epochs
├── Challenge response deadline: 3 epochs
├── Invitation accountability:   150 epochs (1 season)
├── Conviction half-life:        7 epochs (initiatives)
├── Content conv. half-life:     14 epochs (author bonds)
├── Ephemeral blog TTL:          7 days
├── Ephemeral forum TTL:         24 hours
└── Archive threshold (forum):   30 days

DREAM ECONOMICS
├── Staking yield:               at most 0.05% per epoch, from the seasonal pool (≤ 25,000 DREAM/season)
├── Unstaked decay:              0.2% per epoch
├── Staked decay:                0.025% per epoch (stake records only)
├── Transfer tax:                3% (burned)
├── Completer share:             90% of initiative budget
├── Treasury share:              10% of initiative budget
├── External conviction ratio:   50% minimum (75% for self-assigned work)
├── Max conviction share/member: 35%
├── Rep decay:                   0.5% per epoch
├── Max rep gain/tag/epoch:      50
└── Max tags/initiative:         3

INITIATIVE TIERS
├── Apprentice: 0 rep min,   100 DREAM max,  0.5x mult, rep cap 25
├── Standard:   25 rep min,  500 DREAM max,  1.0x mult, rep cap 100
├── Expert:     100 rep min, 2000 DREAM max, 1.5x mult, rep cap 500
└── Epic:       250 rep min, 10000 DREAM max, 2.0x mult, rep cap 1000

SPARK PAY (treasury SPARK one initiative may carry, set in SPARK terms)
├── Apprentice: 20 SPARK      Standard: 200 SPARK
├── Expert:     1,200 SPARK   Epic:     8,000 SPARK
├── Initiative share:            at most its DREAM share of the project's SPARK
├── Min sponsorship:             1 SPARK
├── Sponsors per initiative:     20 (shared with the DREAM bounty param)
└── Sponsorship reclaim delay:   14,400 blocks, only while unassigned

INVITATIONS
├── Minimum stake:               100 DREAM
├── Acceptance window:           30 epochs (then the stake unlocks)
├── Referral rate:               5% of invitee earnings
├── Referral duration:           1 season
├── Cost multiplier:             1.1x per invitation
└── Stake held until outcome:    released if invitee reaches Provisional, burned if zeroed, 15% burned if neither

CHALLENGES
├── Minimum stake:               50 DREAM
├── Anonymous challenges:        Registered in x/shield but inactive
├── Challenger reward:           20% of the initiative budget (season-capped)
├── Jury size:                   5 members (odd)
├── Uphold threshold:            67% (supermajority)
└── Minimum juror reputation:    50

CONTENT CHALLENGES (Author Bonds)
├── Max author bond:             1,000 DREAM per content
├── Max stake per member:        10,000 DREAM per content item
├── Slash reward share:          50% to challenger
└── Challenge half-life:         14 epochs

INTERIM COMPENSATION (DREAM)
├── Simple complexity:           50
├── Standard complexity:         150
├── Complex complexity:          400
├── Expert complexity:           1,000
├── Epic complexity:             2,500 (2.5 x expert, derived)
├── Solo expert bonus:           +50%
└── Deadline:                    7 epochs

TRUST LEVELS
├── Provisional: 50 rep + 3 completed initiatives or interims
├── Established: 200 rep + 10 completed initiatives or interims
├── Trusted: 500 rep + 1 season
└── Core: 1000 rep + 2 seasons

SHIELDED EXECUTION (x/shield)
├── Trust tree depth:            20 (supports ~1M members)
├── Proof generation:            2-5 seconds (client-side)
├── Proof verification:          2-5 ms (on-chain)
├── Max gas per exec:            configurable per operation
├── Max execs/identity/epoch:    configurable (rate limit)
├── Max funding per day:         governance-controlled daily cap
├── Shield epoch interval:       configurable (blocks per epoch)
├── TLE threshold:               2/3 of validators
├── TLE miss window:             100 blocks
├── TLE miss tolerance:          10 misses before jail
├── DKG window:                  configurable (blocks per phase)
├── Min TLE validators:          configurable minimum
├── Max pending queue size:      configurable
├── Max encrypted payload:       configurable
└── Max ops per batch:           configurable

BLOG CONTENT
├── Max title:                   200 chars
├── Max body:                    10,000 chars
├── Max reply:                   2,000 chars
├── Max reply depth:             5 levels
├── Storage cost:                100 uspark/byte
└── Rate limits:                 10 posts, 50 replies, 100 reactions/day

FORUM CONTENT
├── Max content:                 10 KB
├── Max reply depth:             10 levels
├── Spam tax:                    1 SPARK
├── Sentinel bond:               500 DREAM minimum (x/rep bonded role)
├── Bounty cancel fee:           10%
├── Appeal bond:                 10 SPARK (the x/rep appeal bond)
├── Rate limits:                 50 posts, 100 reactions, 20 flags/day
└── Edit grace period:           5 minutes

COLLECT CURATION
├── Max items/collection:        500
├── Max collaborators:           20
├── Collection deposit:          1 SPARK + 0.1 SPARK/item
├── Curator min bond:            500 DREAM (PROVISIONAL+ trust)
├── Challenge deposit:           250 DREAM
├── Downvote cost:               25 SPARK
├── Endorsement stake:           100 DREAM for 30 days
└── Anonymous collections:       1 per member per x/shield window (~1 day)

SEASONAL GAMIFICATION
├── Guild creation:              100 DREAM
├── Guild size:                  3-100 members
├── Display name appeal:         100 DREAM
├── Max XP/epoch:                200
├── Retro reward budget:         25% of initiative minting (10K-75K)
├── Max retro recipients:        20
├── Min supporters for a reward: 3 (1 in the test build)
├── Max retro share per author:  20% of the budget
└── Max nominations/member:      5

REVEAL (Progressive Open-Source)
├── Max tranches:                10
├── Max total valuation:         50,000 DREAM
├── Bond rate:                   10% of valuation
├── Payout holdback:             20% per tranche
├── Min stake:                   100 DREAM
├── Verification threshold:      60%
├── Min verification votes:      3 (scales with stake)
├── Min proposer trust:          ESTABLISHED
├── Staking deadline:            1,036,800 blocks (~2 months)
├── Reveal deadline:             241,920 blocks (~2 weeks)
├── Verification period:         241,920 blocks (~2 weeks)
├── Dispute resolution:          518,400 blocks (~1 month)
└── Proposal cooldown:           241,920 blocks (~2 weeks, after rejection)
```
