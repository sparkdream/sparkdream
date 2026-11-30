# x/federation

Cross-chain content exchange, reputation bridging, and identity linking for federated Spark Dream chains (via IBC) and external social protocols (ActivityPub, AT Protocol) via off-chain bridges.

Full spec: [docs/x-federation-spec.md](../../docs/x-federation-spec.md). Service-migration plan: [docs/x-federation-service-migration-plan.md](../../docs/x-federation-service-migration-plan.md). Peer-authorization model and the rationale behind it: [docs/x-federation-peer-authorization-plan.md](../../docs/x-federation-peer-authorization-plan.md).

## Sovereignty Principles

- **Bilateral relationships only.** No supergovernment; each peer pair is negotiated independently.
- **No cross-chain tokens.** SPARK and DREAM never cross a federation boundary.
- **No binding reputation.** Bridged reputation is attested, heavily discounted (50%, capped at PROVISIONAL equivalent, 30-day TTL).
- **Unilateral suspend/remove.** Either side can pause or terminate the relationship at any time.
- **Public domain only.** Every inbound record carries a `license`, and only `CC0-1.0` (`#cc0` on Mastodon) and `PDM-1.0` (`#publicdomain`) are accepted, on bridge submissions and IBC packets alike (`ErrLicenseNotAccepted`, 2389). Outbound packets carry `CC0-1.0`, the license of everything on this chain. A compiled constant, not a policy setting: [docs/content-license.md](../../docs/content-license.md).

## Three Layers

1. **On-chain primitives** — peer registry, peer policies, identity links, federated content records.
2. **IBC protocol** — chain-to-chain, trustless. Port `federation`, version `federation-1`, UNORDERED. An inbound packet is attributed to the peer whose `ibc_channel_id` (this chain's end) equals the packet's **destination** channel — never the sender-chosen source channel — and only an ACTIVE peer's packets are accepted. IBC content passes the same blocked-identity, rate-limit and truncation rules as bridged content and must carry a 32-byte SHA-256 hash.
3. **Off-chain bridges** — ActivityPub / AT Protocol relayers. SPARK-staked operators owned by x/service.

## Peers

A `Peer` is a remote network (another Spark Dream chain, an ActivityPub server cluster, etc.). Each peer carries:

- `peer_id` — opaque identifier (typically `chain://<chain-id>` or `protocol://<host>`)
- `protocol` — `IBC` / `ACTIVITYPUB` / `ATPROTO`
- `controller_group` — optional x/commons Group address that resolves tier-1 reports against this peer's bridge operators. Empty → defaults to Operations Committee at `MsgRegisterBridge` time and the resolved address is captured on the resulting `service.Operator`.
- `policy` — content type allowlists, inbound/outbound rate limits, moderation rules
- `status` — PENDING / ACTIVE / SUSPENDED / REMOVED

A peer starts **PENDING** and is inert there: `MsgFederateContent`,
`MsgSubmitFederatedContent` and `MsgRequestReputationAttestation` all require
ACTIVE. Registration is therefore closer to tabling a proposal than to
granting anything; **activation is the trust decision**, and the
authorization model is shaped around that asymmetry:

- **Starting** a trust relationship (`MsgResumePeer`) takes an Operations
  Committee *vote* — the committee policy address, the Commons Council policy
  address, or governance. An individual committee member's signature is not
  enough.
- **Everything else** in the lifecycle — registering, editing policy,
  suspending, removing — is a single Operations Committee member's signature.

Activation needs two grants that live in different modules: the federation
keeper must accept the caller, **and** x/commons must list `MsgResumePeer` in
that policy's `AllowedMessages`. Both the Operations Committee and the Commons
Council carry it, so either can activate.

Suspension stays 1-of-N deliberately: a single member must be able to pull the
emergency brake without assembling a quorum. See
[docs/x-federation-peer-authorization-plan.md](../../docs/x-federation-peer-authorization-plan.md)
for the full rationale.

## Bridge Operators (Federation-Owned Binding, x/service-Owned Economics)

Bridge operators are **x/service Operators** keyed by `(address, service_type)` where `service_type` is `federation-bridge-activitypub` or `federation-bridge-atproto`. The bond, status, unbonding queue, and slashing history live on the `service.Operator`. Per Decision 1a of the federation→service migration, one operator address holds one bond per protocol and shares it across multiple peer bindings under that protocol.

Federation owns the per-peer **`BridgeBinding`** record: endpoint URL, content statistics, `suspended` flag. The `suspended` flag is toggled by `AfterOperatorUnderfunded` / `AfterOperatorReFunded` hooks — federation refuses content submissions from suspended bindings.

Bridge operators must be **active x/rep members** (`ErrOperatorNotMember`, 2404): checked by `MsgRegisterBridge` and again on every submission, outbound or identity attestation, identified arbiter vote and pay epoch. The alias-aware `SameMember` self-verification ban then sees the person behind a bridge, so one person cannot run a bridge from a fresh address and verify its content from their member address. A zeroed (or migrated-away) operator's bridge stops working without a hook. Run the daemon on an x/session key: `MsgSubmitFederatedContent` and `MsgAttestOutbound` are delegable.

Bridge operators top up via `service.MsgTopUpBond`, unbond via `service.MsgUnbondOperator`; slashing flows through `service.MsgReportOperator`. **Bridge operator unbond/top-up/slash are NOT federation messages.**

## Content Verification

Bridge content enters as `PENDING_VERIFICATION`. Resolution paths:

1. **Anonymous community quorum (fast).** Verifiers fetch source content and submit hashes via x/shield (ZK-proven membership, scoped nullifiers). Quorum-based auto-resolution. A quorum need not include an identified (non-shield) arbiter (decided; spec §3.9.7).
2. **Human jury (fallback).** Via x/rep when quorum fails.
3. **IBC content.** Verified by light client — no verifier needed.

Verifiers are DREAM-bonded via `BondedRole(ROLE_TYPE_FEDERATION_VERIFIER)` in x/rep (ESTABLISHED+ trust required). On `CHALLENGE_UPHELD`, federation files a system report against the bridge operator via `serviceKeeper.OpenSystemReport`; the controller resolves via the standard `service.MsgResolveReport` pipeline.

## Inbound Provenance and Edits

- **Provenance (ActivityPub peers).** A non-empty `content_uri` must be an
  http(s) URL on the peer id's host or one of the policy's `content_hosts`
  (`ErrContentHostMismatch`, 2382), and a non-empty `creator_identity`
  (`@user@host`) must be on one of those hosts too (`ErrCreatorHostMismatch`,
  2384). Otherwise a bridge bonded for one peer could anchor another
  instance's posts, or attribute this peer's posts to someone elsewhere.
  The rule is `types.ContentURIHostAllowed` / `types.CreatorIdentityHostAllowed`,
  shared with the bridge and verifier daemons.
- **Author curation (bridged peers).** The members who chose a peer also
  choose which of its authors get anchored. The policy's `allowed_identities`
  (`"*"` for anyone; empty, the default, admits nobody) and optional
  `curation` collection are both required to pass (`ErrIdentityNotAllowed`
  2385, `ErrIdentityNotCurated` 2386). The collection is an x/collect
  collection, typically owned by the Operations Committee with members as
  editor collaborators, whose active link items (`@user@host` or a profile
  URL) are the admitted authors, so the list is curated without a proposal
  per author. The bridge applies the same gate and follows the admitted
  authors from its account. See x-federation-spec Section 4.2.
- **Edits (`supersedes`).** An edit at the source is a new record naming
  the one it replaces. Only the same operator, peer and `content_uri`, and
  only once (`ErrInvalidSupersede`, 2383). A still-pending predecessor moves
  to `SUPERSEDED`: it can never be verified (its bytes are gone at the
  source), and the expiry sweep, which only touches pending records, no
  longer counts it against the operator as unverified. The pair is linked
  both ways: `supersedes` on the new record, `superseded_by` on the old;
  `content_superseded` is emitted.
- **`SUPERSEDED` and `UNRESOLVED` are terminal** (`ErrContentTerminal`,
  2354): moderation cannot turn them into a VERIFIED status nobody earned.

## Reputation Bridging

IBC attestation model. A member asks their own chain to fetch an attestation of
their reputation on a peer; the peer replies, and the requesting chain stores
the result capped and TTL'd.

**Requesting requires a VERIFIED identity link to that peer.**
`MsgRequestReputationAttestation` rejects the request otherwise
(`ErrIdentityLinkNotFound`). Without it any address could ask about any remote
address, and the attestation would say nothing about who is asking — the link
is what binds the imported reputation to a local identity that proved key
ownership over the remote one.

What lands on the requesting chain:

- **Capped at `global_max_trust_credit`** (default `1`, i.e. PROVISIONAL
  equivalent) — applied on *write*, so the stored `local_trust_credit` is
  already safe for any reader that forgot to cap. `remote_trust_level` keeps
  the peer's unmodified claim for audit.
- **Expires after `attestation_ttl`** (default 30 days); the EndBlocker prunes
  expired attestations, and re-attesting means requesting again.
- **Advisory only.** Nothing in this chain reads `local_trust_credit` to grant
  a permission — it is a signal for humans deciding whether to invite someone,
  not an import of trust. An invited member still starts at NEW.

There is deliberately no separate discount rate. A percentage discount and a
hard cap are redundant when the cap is 1 of 4 levels, so
`global_max_trust_credit` is the single knob.

## Identity Linking

Two-phase IBC challenge-response proving key ownership, for Spark Dream peers. Links to bridge peers (ActivityPub, AT Protocol, NOSTR, Lens) are verified by **bridge attestation** (spec §3.4.1). The member publishes `sparkdream-identity-link:<chain_id>:<local_address>:<hex(challenge)>` from the remote identity; the string is in the `identity_linked` event's `link_proof` attribute and is rebuilt by `types.IdentityLinkProofString`. A bridge operator with an active, non-suspended binding for the peer checks the post off-chain and signs `MsgAttestIdentityLink`. The link records `attested_by` and `attestation_evidence`. A false attestation is reported with x/service `MsgReportOperator` against that operator's SPARK bond. If the operator ends SLASHED, EndBlocker Phase 3b returns its attested links to UNVERIFIED with a fresh TTL. Only a VERIFIED link reserves a remote identity and resolves through `ResolveRemoteIdentity`; several members may hold unverified claims to the same identity, so a claim cannot squat it.

## Creator-Signed Outbound

`MsgFederateContent` requires the content creator's signature (or x/session delegation). Relayers cannot fabricate content.

## Compensation

Both federation roles are paid **SPARK**, by different modules, on different
scoring rules. Neither routes through x/split — that design was specced, never
built, and dropped.

**Bridge operators — paid here.** Federation takes its own capped daily claim
on the community pool in `BeginBlock` (`FundOperatorRewardPool`) and pays out
in `EndBlock` (`DistributeOperatorRewards`), with the residual overflow burned
after. Pay **is** volume-weighted on independently-verified submissions,
because an operator's throughput is attested by somebody else: the
`BridgeBinding` counters federation owns are incremented by verifiers, not by
the operator. `epoch_rejected` is an eligibility gate, so a submission
falsified by quorum costs the operator the epoch's pay. Operators are x/service
Operators — x/service owns the SPARK bond, status and slashing.

**Content verifiers — paid by x/rep.** A SPARK pool share plus a flat DREAM
stipend, distributed by x/rep's EndBlocker because the accuracy it is scored
from lives in the shared `RoleActivity` record x/rep owns, and paying resets
that record's per-epoch counters. Verifier pay is deliberately **not**
volume-weighted: a verifier self-certifies their own count, so paying per
verification would fund rubber-stamping. Volume is a floor
(`min_epoch_verifications`), never a weight. Federation keeps the verification
*mechanics* — bond sizing, slash amount, challenge windows, cooldown base,
`upheld_to_reset_overturns`; the reward params live in x/rep. See
[x/rep/README.md](../rep/README.md#federation-verifier-pay).

Verifiers bond **DREAM** via x/rep's `BondedRole` while being paid SPARK: the
bond denom and the reward denom are separate decisions. Bridge operators stake
SPARK on x/service.

The bond is capped and an idle one is released: `max_verifier_bond` (2,500
DREAM) and `verifier_inactivity_unbond_epochs` (30) are governance-only
federation params projected into the role's `BondedRoleConfig`, and x/rep's
per-epoch sweep queues an over-cap or idle bond for the ordinary unbond. Both
are off in the test build. See "Idle-bond limits" in
[docs/x-rep-spec.md](../../docs/x-rep-spec.md).

## Messages (24)

### Peer Management

| Msg | Access | Purpose |
|---|---|---|
| `MsgRegisterPeer` | Ops Committee member | Register a peer (with optional `controller_group`, and for Spark Dream peers the required `expected_chain_id` (the chain behind the federation channel, verified at activation), plus optional `peer_identity` (validated with `ChainIdentity.Validate()` when supplied) + `ibc_transfer_channel_id`, which pre-register the peer's SPARK voucher metadata under the transfer channel's trace); lands PENDING. `display_name` ≤ 128 bytes, `metadata` ≤ 4096 bytes, `expected_chain_id` empty for non-IBC peers |
| `MsgRemovePeer` | Gov or Council / Ops Committee policy | Tombstone a peer (cursor-based pruning in EndBlocker). An ACTIVE peer with bindings is refused; a SUSPENDED one is removed and its bindings pruned |
| `MsgSuspendPeer` | Ops Committee member | ACTIVE → SUSPENDED; the emergency brake, deliberately 1-of-N |
| `MsgResumePeer` | Ops Committee **policy** (a passed vote), Council policy, or gov | PENDING/SUSPENDED → ACTIVE. Activation is the trust decision, so it takes a vote. A Spark Dream peer's federation channel must exist, be OPEN and its Tendermint light client must name the peer's `expected_chain_id` (`ErrPeerChainIdMismatch`, 2405; an unresolvable client is refused too) |
| `MsgUpdatePeerPolicy` | Ops Committee member, Council policy, or gov | Content type allowlists, rate limits, moderation, `content_hosts` (ActivityPub peers: extra hosts allowed in a `content_uri` / `creator_identity`, max 8), author curation (`allowed_identities` max 256 / `"*"`, `curation` collection: must be ACTIVE, not on Spark Dream peers) |
| `MsgUpdatePeerInfo` | Ops Committee member, Council policy, or gov | Correct a peer's `display_name` and `metadata` (both replaced; id, type and channels are fixed) and, on a Spark Dream peer that is not ACTIVE, its `expected_chain_id` (empty keeps it). Not on REMOVED peers |
| `MsgUpdatePeerController` | gov | Change controller_group for a peer |
| `MsgRevokeIdentityLink` | Gov or Council / Ops Committee policy | Remove one identity link (e.g. a false attestation of a retired operator) |

### Bridge Bindings

| Msg | Signer | Purpose |
|---|---|---|
| `MsgRegisterBridge` | bridge operator | Create binding + register operator in x/service in one shot. **Requires the peer to be ACTIVE already** — binding no longer activates a PENDING peer |
| `MsgUpdateBridge` | bridge operator | Edit endpoint / metadata |
| `MsgResyncBridgeCount` | Ops Committee OR gov | Recovery — re-count `BridgesByPeer` |
| `MsgPruneOrphanBindings` | Ops Committee OR gov | Recovery — prune BridgeBindings whose service.Operator is missing or terminal |

### Content Flow

| Msg | Purpose |
|---|---|
| `MsgFederateContent` | Outbound — creator-signed |
| `MsgSubmitFederatedContent` | Inbound from bridge. `license` must be `CC0-1.0` or `PDM-1.0`: only public-domain content enters the chain (2389). On ActivityPub peers, `content_uri` and `creator_identity` must be on the peer's host (errors 2382 / 2384); the author must pass the policy's `allowed_identities` and curation collection (2385 / 2386 / 2387); optional `supersedes` retires the same operator's pending record of the same `content_uri` (2383) |
| `MsgAttestOutbound` | Attestation of relayed content |
| `MsgModerateContent` | Hide (any Ops Committee member), reject or restore (committee policy) federated content. Never sets VERIFIED; refuses terminal statuses `UNRESOLVED` / `SUPERSEDED` (2354) and open disputes (2394) |
| `MsgVerifyContent` | Verifier submits source-hash match (excludes 1-hop invitation neighbors of the submitting operator from independent-verification credit, and caps credited verifications per `(verifier, peer, creator_identity)` per x/rep verifier reward epoch via `max_verifications_per_source_per_epoch`; a verification by the operator's inviter or invitee also adds nothing to the operator's `epoch_verified`, the weight of operator pay. `creator_identity` is the operator's claim, so the cap does not hold a colluding operator and verifier; at the production cap of 1 an honest verifier is credited once per remote author per epoch; the counters are per epoch and not in genesis export. See spec 6.22) |
| `MsgChallengeVerification` | Challenge a verification |
| `MsgSubmitArbiterHash` | Arbiter quorum (bridge operators, or anonymous via x/shield); refused after the round's resolution deadline, once a quorum is reached (the first quorum is final) or once escalated |
| `MsgEscalateChallenge` | Escalate to the Operations Committee (refused after a stashed auto-verdict's escalation deadline) |
| `MsgResolveEscalatedChallenge` | Apply jury verdict (committee policy only; parties refused) |

### Identity & Reputation

| Msg | Purpose |
|---|---|
| `MsgLinkIdentity` | Begin two-phase challenge-response link |
| `MsgConfirmIdentityLink` | Complete the link |
| `MsgAttestIdentityLink` | Bridge operator (bound to the peer, ACTIVE in x/service, not the member) verifies an unexpired UNVERIFIED link to a bridge peer; the challenge must match the link's, ActivityPub evidence and identity must be on the peer's hosts, the remote identity must not be verified to someone else (errors 2399-2403). Never session-delegable |
| `MsgUnlinkIdentity` | Sever an existing link |
| `MsgRequestReputationAttestation` | IBC request to the peer chain. Requires a VERIFIED identity link to that peer |

### Governance

`MsgUpdateParams`, `MsgUpdateOperationalParams`.

## Queries (20)

`Params`, `GetPeer`, `ListPeers`, `GetPeerPolicy`, `GetBridgeBinding`, `ListBridgeBindings`, `GetFederatedContent`, `ListFederatedContent`, `GetIdentityLink`, `ListIdentityLinks`, `ResolveRemoteIdentity`, `GetPendingIdentityChallenge`, `ListPendingIdentityChallenges`, `GetReputationAttestation`, `ListOutboundAttestations`, `VerifierActivity` (federation-local counters; bond/status queried via `query rep bonded-role ROLE_TYPE_FEDERATION_VERIFIER <addr>`), `GetVerificationRecord`, `GetEscalatedChallenge`, `OperatorRewardPool`, `FederatedContentBody`.

**Media labels.** Inbound content gets chain-computed `media_flags` (`INLINE_DATA` for a data URI in the body, `EXTERNAL_URI` when `content_uri` is set) on submission, IBC receive and genesis import. `GetFederatedContent` / `ListFederatedContent` return `body = ""` for labelled records (in practice every bridged post); `FederatedContentBody` returns the stored body. `sdapverify` reads bodies through it. See [docs/content-scanning.md](../../docs/content-scanning.md).

`OperatorRewardPool` reports the bridge-operator SPARK pool's balance, cap,
headroom, today's draw, the daily funding cap and the inflation share. Without
it, "eligible but the pool was empty" and "not eligible" are indistinguishable
from outside. The verifier pool has an equivalent on the rep side
(`query rep role-reward-pools`).

Live bridge operator economic state is queried via `query service operator <addr> federation-bridge-<protocol>`.

## ServiceHooks (Federation as a Consumer)

Federation implements `servicetypes.ServiceHooks` in [keeper/hooks.go](keeper/hooks.go):

| Hook | Behavior |
|---|---|
| `AfterOperatorDissolved` | Prune all bindings for the operator under the given service_type |
| `AfterOperatorRetired` | Same as Dissolved |
| `AfterOperatorUnderfunded` | Set `Suspended=true` on all bindings |
| `AfterOperatorReFunded` | Clear `Suspended` on all bindings |

All four wrap their bodies in `defer recoverHookPanic` so a federation bug never rolls back an x/service slash. Composite ordering: **federation hooks fire before commons hooks**. Configured in [app/service_adapters.go](../../app/service_adapters.go).

## BeginBlocker

Draws one capped claim on the community pool into the bridge-operator reward
pool (`FundOperatorRewardPool`), bounded per UTC day by a share of inflation
and ledgered in state so the allowance survives restarts. Federation is ordered
**before x/split** in `BeginBlockers` for the same reason x/rep is: x/split
distributes whatever remains in the community pool to the councils in full, so
a module that skims must skim first or find an empty pool.

## EndBlocker (12 phases)

1. Prune expired federated content
2. Prune expired reputation attestations
3. Prune expired unverified identity links
   - 3b. Return links attested by a slashed (dissolved) bridge operator to UNVERIFIED (`AttesterRevocations`, budgeted, resumes next block)
4. Prune expired identity challenges
5. *(removed — x/service owns operator unbonding; federation reacts via `AfterOperatorRetired` hook)*
6. Expire unverified content (`PENDING_VERIFICATION → HIDDEN` after verification_window)
7. Release verifier bond commitments (challenge_window expired without challenge)
8. Expire arbiter resolution windows (no quorum → settle content, release the verifier commitment, half-refund / half-burn the challenge fee); only the entry of the record's current round acts, and arbiter-data cleanup is charged to the prune budget and resumes next block
9. Finalize auto-resolutions (escalation window expired → verdict final, unless the dispute was escalated: then only the Operations Committee verdict or its TIMEOUT settles it). Every settlement is single-shot: it zeroes the escrow and moves the content out of dispute. Then retry operator reports x/service refused under its rate limit
10. Process peer removal queue (cursor-based)
11. Bridge-operator reward distribution, then residual overflow burn
    — distribution runs first so the pool drains to the operators who earned
    it and the burn only ever targets what is left
12. Bridge binding monitoring (inactivity warnings only — bond/underfunded signals come from x/service hooks)
13. Clean stale rate limit counters (inbound + outbound)

Verifier epoch rewards used to be a phase here. They are now distributed by
x/rep's EndBlocker; federation reports verifications and verdicts and pays
verifiers nothing.

## IBC Application

- Port: `federation`
- Channel ordering: UNORDERED
- Version: `federation-1`
- Packet types: `ReputationQueryPacket`, `ContentPacket`, `IdentityVerificationPacket`, `IdentityVerificationConfirmPacket`

## Invariants

`OrphanBindingsInvariant` (every BridgeBinding references a live `service.Operator`) and `BindingsByOperatorIndexInvariant` (reverse index agrees with primary) — both registered via `RegisterInvariants` and run by `app/invariants_test.go` (x/crisis is not wired). Drift from fail-soft hook panics is caught here. `MsgPruneOrphanBindings` and `MsgResyncBridgeCount` are the dual-authority (Ops Committee OR gov) recovery messages — pure cleanup, no value mutation.

## Dependencies

| Module | Usage |
|---|---|
| `x/commons` | Auth, `IsGroupPolicyAddress` for controller validation, Ops Committee policy address |
| `x/service` | Bridge operator economics — `RegisterOperator`, `TopUpBond`, `OpenSystemReport`; subscribes to all 4 hooks |
| `x/rep` | Reputation, verifier DREAM bonds via `BondedRole(ROLE_TYPE_FEDERATION_VERIFIER)`, jury |
| `x/name` | Identity link resolution |
| `x/bank` | Challenge/escalation fees |
| `x/shield` | Anonymous arbiter resolution via ZK proofs |
| `x/distribution` + `x/mint` | Bridge-operator pool funding — the daily community-pool claim is sized as a share of inflation, so it reads `AnnualProvisions` and `GetCommunityTax`. Late-wired |
| `ibc-go` | IBC application |

### Late Wiring (app.go)

```
x/federation ← SetCommonsKeeper(commons), SetRepKeeper(rep)
             ← SetNameKeeper(name), SetShieldKeeper(shield)
             ← SetIdentityKeeper(identity)
             ← SetServiceKeeper(NewFederationServiceAdapter(service))
             ← SetDistrKeeper(NewDistrKeeperAdapter(distr))
             ← SetMintKeeper(NewMintProvisionsAdapter(mint))
             ← SetIBCKeeperFn(func() *ibckeeper.Keeper { ... })
```

### EndBlocker Ordering

x/service runs **before** x/federation in `app/app.go` so hook-fired binding state mutations settle before federation's own per-block work.

In `BeginBlockers`, x/federation runs **before x/split**, because its operator-pool
funding skims the community pool and x/split distributes the remainder to the
councils in full. Same constraint x/rep is under.

## Leaf-ness

Nothing depends on x/federation. It exports no hooks and no keeper interface to
another module; it only consumes (x/service's hooks, and the commons / rep /
name / shield / service / distribution / mint keepers late-wired in `app.go`).
The only cross-module mention is a module-account *name* string constant in
[x/service/types/keys.go](../service/types/keys.go), not a code dependency.

x/split does **not** query federation. An earlier design had operator and
verifier pay flowing through x/split, weighted by federation-owned counters;
it was specced, never built, and dropped in favour of the two direct
community-pool claims described under [Compensation](#compensation).
