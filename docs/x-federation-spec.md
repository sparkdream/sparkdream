# Technical Specification: `x/federation`

## 1. Abstract

The `x/federation` module enables Spark Dream chains to exchange content, verify reputation, and link identities with other Spark Dream chains (via IBC) and with external social protocols (ActivityPub, AT Protocol, NOSTR, Lens) via off-chain bridges.

Key principles:
- **Sovereignty first**: Every chain governs itself. Federation is a set of bilateral relationships, never a supergovernment. No external chain can dictate local policy, override local moderation, or force governance decisions. Each chain independently chooses who to federate with, what to share, and what to accept.
- **Bilateral, not multilateral**: Federation between Chain A and Chain B is two independent, unilateral decisions. Chain A sets its own policies toward Chain B, and vice versa. Policies can be asymmetric. Either chain can suspend or remove the other at any time without coordination.
- **Protocol-agnostic core**: The module defines generic primitives (peers, policies, identity links, content attestations). Protocol-specific logic (IBC packets, ActivityPub JSON-LD, AT Protocol records, NOSTR events, Lens publications) lives in dedicated layers that plug into the core.
- **No cross-chain tokens**: SPARK and DREAM are strictly per-chain. No IBC transfers, no shared pools, no cross-chain minting. Each chain's token economy is fully independent. Bridge operators stake SPARK only. DREAM is used locally for verifier accountability bonds (not for cross-chain operations, bridge staking, or attestations).
- **Reputation is advisory**: Cross-chain reputation attestations are heavily discounted, time-limited, and at the full discretion of the receiving chain. They provide a signal, not a right.

---

## 2. Dependencies

| Module | Purpose |
|--------|---------|
| `x/commons` | Council/committee authorization for peer registration; resolves Operations Committee policy address as the default per-peer controller; validates `Peer.controller_group` against `IsGroupPolicyAddress` |
| `x/service` | Bridge-operator economics: SPARK bond escrow, ACTIVE/UNDERFUNDED/UNBONDING/SLASHED/RETIRED state machine, tier-1 controller verdicts, tier-2 jury escalation, unbonding queue. Federation owns the per-binding endpoint/content-stats record only; bond, status, slashing history, and unbonding period live on the `service.Operator` keyed by `(address, service_type)` per protocol. See [docs/x-service-spec.md](x-service-spec.md) for the surface |
| `x/bank` | SPARK movement for challenge fees, escalation fees, and bridge-operator reward payouts (verifier reward payouts are made by x/rep; operator-bond movement is owned by x/service) |
| `x/rep` | Reputation data, trust level checks, DREAM bonding for verifiers via the generic `BondedRole(ROLE_TYPE_FEDERATION_VERIFIER)` primitive, the shared `RoleActivity` accountability record federation reports verifications and verdicts into, the verifier reward distribution, and the jury system for verification disputes |
| `x/distribution` | Community-pool source for the bridge-operator reward pool (`DistributeFromFeePool`, `GetCommunityPool`, `GetCommunityTax`). Late-wired in `app.go`, as an optional depinject dependency would still participate in cycle detection |
| `x/mint` | `AnnualProvisions` sizes the operator funding draw. The draw is a share of the pool's inflation INCOME, never of its balance — the balance holds the genesis allocation earmarked for the councils |
| `x/name` | Name resolution for identity linking |
| `x/shield` | Anonymous challenge resolution via `MsgShieldedExec` (ZK proofs, scoped nullifiers, module-paid gas) |
| `ibc-go` | IBC core for Spark Dream ↔ Spark Dream federation channels |

**Depended on by nothing.** x/split was once going to query federation for compensation weights; that design was dropped (§15.6) and no module imports x/federation today. Otherwise a leaf module — content modules (blog, forum, collect) emit standard events; the federation layer consumes them without requiring those modules to know about federation.

**Ordering.** Federation must run **before x/split** in `BeginBlockers`: it skims the community pool for the operator reward pool, and x/split distributes whatever remains to the councils in full. Placed after split it would find an empty pool. It joins x/shield (gas reserve) and x/rep (bonded-role pools) as the third such skimmer.

---

## 3. Core Concepts

### 3.1. Federation Layers

The module operates across three layers:

```
┌──────────────────────────────────────────────────────────┐
│  Layer 1: On-Chain Primitives (x/federation module)      │
│  Peer registry, policies, identity links, attestations   │
├──────────────────────────────────────────────────────────┤
│  Layer 2: IBC Protocol (Spark Dream ↔ Spark Dream)       │
│  Custom IBC port, reputation queries, content sync       │
│  Trustless — verified by light client proofs             │
├──────────────────────────────────────────────────────────┤
│  Layer 3: Off-Chain Bridges (AP, AT Proto, NOSTR, Lens)  │
│  Relay daemons that translate chain events ↔ protocols   │
│  Trust-minimized — operators stake and are accountable   │
└──────────────────────────────────────────────────────────┘
```

Layer 1 is the module itself. Layer 2 is the IBC application within the module. Layer 3 is external software that interacts with the module via standard transactions.

### 3.2. Peer Types

Five categories of federation peer:

| Type | Transport | Trust Model | Capabilities |
|------|-----------|-------------|-------------|
| Spark Dream chain | IBC | Trustless (light client) | Full: reputation, content, identity |
| ActivityPub instance | HTTP (bridge) | Trust-minimized (staked bridge) | Content exchange, identity linking |
| AT Protocol PDS | HTTP (bridge) | Trust-minimized (staked bridge) | Content exchange, identity linking |
| NOSTR relay | WebSocket (bridge) | Trust-minimized (staked bridge) | Content exchange, identity linking |
| Lens Chain | EVM RPC (bridge) | Trust-minimized (staked bridge); on-chain identity check expected of bridge daemon | Content exchange, identity linking |

IBC peers can verify reputation cryptographically. Bridge peers rely on operator honesty, incentivized by staking. NOSTR peers are modeled per-relay: a single NOSTR pubkey (the user's identity) can be linked across multiple NOSTR-relay peers, since NOSTR identity is global to the network rather than scoped to any one server. Lens identity is on-chain (wallet address + tokenized handle NFT on Lens Chain) so the bridge daemon is expected to verify NFT ownership via Lens Chain RPC before attesting, which raises the bar versus pure HTTP-signature attestation; a future `MsgLinkIdentityViaStateProof` (deferred R&D track) could replace this off-chain check with on-chain EVM state-proof verification.

### 3.3. Content Federation Model

**Outbound flow** (publishing local content to peers):
1. Content module (blog, forum, collect) emits a standard creation event
2. An off-chain relayer watches chain events and determines what to federate based on peer policies
3. For IBC peers: the **content creator** (or a relayer acting via x/session delegation) submits `MsgFederateContent` to x/federation, which sends a `ContentPacket` via IBC and records an `OutboundAttestation`. The creator's signature proves authenticity — the receiving chain knows the content was authorized by its author.
4. For bridge peers: the bridge daemon translates the content to the target protocol (ActivityPub/AT Protocol/NOSTR/Lens) and submits `MsgAttestOutbound` on-chain as an audit trail

**Why creator-signed?** Since x/federation is a leaf module (it cannot import content module keepers to verify content exists), authenticity comes from the creator's signature on `MsgFederateContent`. This prevents relayers from fabricating content. The relayer's role is to notify creators and facilitate transaction broadcast, not to vouch for content. For automation, creators can delegate `MsgFederateContent` to a relayer via x/session.

**Inbound flow** (receiving content from peers):
1. For IBC peers: `OnRecvPacket` validates and stores as `FederatedContent`
2. For bridge peers: bridge daemon receives content, submits `MsgSubmitFederatedContent`
3. Module validates against peer policy (content type allowed, rate limits, peer active)
4. Content stored with full origin metadata, subject to local moderation

Federated content is stored in x/federation, not in content modules. Content modules remain unaware of federation. Frontends query both native content and federated content and merge for display.

**Open content: public domain only.** Everything published on Spark Dream is dedicated to the public domain under CC0 1.0 (see [content-license.md](content-license.md)), and federation holds inbound content to the same standard. Every inbound record carries a `license`, and the chain accepts exactly two, a compiled constant rather than a parameter (`x/common/types.IsUnencumberedLicense`):

| `license` | Meaning | Mastodon signal |
|-----------|---------|-----------------|
| `CC0-1.0` | The author waived all rights (CC0 1.0 Universal) | `#cc0` in the post |
| `PDM-1.0` | The work is already free of known copyright (Public Domain Mark) | `#publicdomain` in the post |

Anything else, including no license at all, is refused with `ErrLicenseNotAccepted` (2389), on `MsgSubmitFederatedContent` and on IBC receive alike. Outbound `ContentPacket`s carry `CC0-1.0`, the chain's own license. For bridged content the license is the operator's claim; the verifier checks it against the fetched post before vouching for the record (Section 6.15).

**Content from x/reveal**: Reveal contributions (code proposals, tranches) are NOT eligible for federation. Reveal content involves IP licensing, contributor bonds, and holdback mechanics that are inherently local to the chain. The `outbound_content_types` allowlist in PeerPolicy should never include reveal-related types.

### 3.4. Identity Linking

Users can voluntarily link their local identity to remote identities:
- `alice` on Chain A links to `alice` on Chain B (verified via IBC)
- `alice` links to `@alice@mastodon.example` (verified by a bridge operator's attestation)
- `alice` links to `alice.bsky.social` (verified by a bridge operator's attestation)

Identity links start as self-asserted UNVERIFIED claims by the local user. A claim is verified one of two ways, depending on the peer type:
- **IBC verification (Spark Dream peers)**: Two-phase protocol where the remote user must sign a transaction on the remote chain to prove key ownership (see Section 8.3 for details).
- **Bridge attestation (ActivityPub, AT Protocol, NOSTR, Lens)**: the member publishes a proof string from the remote identity, and a bridge operator bound to the peer checks it off-chain and signs `MsgAttestIdentityLink`. The operator's x/service SPARK bond backs the attestation (Section 3.4.1).
- **Unverified**: a claim nobody has verified. It never resolves through `ResolveRemoteIdentity`, cannot back a reputation attestation, and is pruned after `unverified_link_ttl`.

**Constraints:**
- Each `(peer_id, remote_identity)` pair can be **verified** to at most ONE local address. Once it is, another local address that attempts to claim it is rejected with `ErrRemoteIdentityAlreadyClaimed`, and a confirmation for a second claimant is refused the same way. An **unverified** claim reserves nothing: several local addresses may hold unverified claims to the same remote identity at once, and verification picks the owner. Claims are cheap, so letting the first claim reserve the identity would let anyone squat other people's handles for `unverified_link_ttl` and re-claim them a block after they expire. Two indexes back this: `IdentityClaimsByRemote` `(peer_id, remote_identity, local_address)` holds every link (peer-removal cleanup walks it), and `IdentityLinksByRemote` `(peer_id, remote_identity) → local_address` holds only the verified one (the uniqueness gate and the `ResolveRemoteIdentity` answer).
- Each local address can have at most `max_identity_links_per_user` links across all peers (default: 10). This prevents link explosion attacks.
- Unverified links expire after `unverified_link_ttl` (default: 30 days). EndBlocker prunes expired unverified links automatically. Verified links do not expire (but can be manually unlinked or revoked on peer removal). A bridge-attested link returns to UNVERIFIED if its attesting operator is slashed out of x/service (Section 3.4.1).

#### 3.4.1. Bridge-attested verification

Bridge peers have no federation channel, so nobody can sign a transaction on the remote side. Instead the remote identity publishes a challenge, and a bonded bridge operator attests that it did.

**Protocol:**
1. The member signs `MsgLinkIdentity(peer_id, remote_identity)`. The link stores a 32-byte `challenge` derived from block data (height, time, app hash, last block id) and the `(local_address, peer_id, remote_identity)` triple, so nobody can precompute it before the claim exists. For a bridge peer the `identity_linked` event carries the proof string in its `link_proof` attribute; it can also be rebuilt from the link (`query federation get-identity-link`):
   ```
   sparkdream-identity-link:<chain_id>:<local_address>:<hex(challenge)>
   ```
   (`types.IdentityLinkProofString`.)
2. From the remote identity, the member publishes the proof string where the bridge can fetch it and attribute it: an ActivityPub post or profile field, an AT Protocol record, a NOSTR event signed by the pubkey, a Lens publication.
3. A bridge operator with an ACTIVE, non-suspended `BridgeBinding` for the peer fetches the evidence off-chain. It checks that `remote_identity` authored it and that it carries the proof string for this chain and member. It then signs `MsgAttestIdentityLink(peer_id, local_address, remote_identity, challenge = hex(challenge), evidence_uri)`.
4. The chain checks the operator and the claim (Section 6.14a). The link becomes VERIFIED, `attested_by` and `attestation_evidence` are recorded on it, and it enters `IdentityLinksByRemote` (so `ResolveRemoteIdentity` answers it) and `IdentityLinksByAttester`.

The attestation is bound to the claim's challenge. An attestation prepared for an earlier claim of the same pair, unlinked and claimed again, carries the old challenge and is refused. The member may delete the published proof once the link is verified; the evidence URI on the link is the operator's record of what it saw.

**Accountability.** The operator's x/service SPARK bond backs every attestation. A false attestation (the remote identity never published the proof, or someone else did) is reported with x/service `MsgReportOperator` against `attested_by` under the peer's bridge service type. The reason names the link and its `attestation_evidence`, both readable from the link and from the `identity_link_attested` event. The report is resolved through the ordinary x/service path: controller verdict, contest, jury. Federation adds no slashing of its own. If the operator ends up SLASHED (`AfterOperatorDissolved`), its attestations lose their bond. The hook queues every `(operator, peer)` it attested on in `AttesterRevocations`, and EndBlocker Phase 3b returns those links to UNVERIFIED in batches bounded by `max_prune_per_block`. Each link leaves the verified index, has `attested_by`/`attestation_evidence` cleared, gets a fresh `unverified_link_ttl`, and keeps its challenge. The real owner, or the member again, can then have another operator attest the same published proof. An operator that only RETIRES (an honest exit) keeps its attestations. A partial slash punishes the operator but does not unwind its links. This is batched in the EndBlocker rather than done in the hook because one operator may have attested any number of links, and running out of gas in the hook would fail the slash itself.

**Revocation (FED-105).** A RETIRED operator can no longer be reported, so a false attestation it made before exiting would otherwise stand forever, and the real owner of the remote identity could never link it (`IdentityLinksByRemote` names the other member). `MsgRevokeIdentityLink(authority, local_address, peer_id, reason)` removes one link, verified or not, with its indexes and its share of the owner's `IdentityLinkCount`, exactly as peer-removal cleanup does, and emits `identity_link_revoked` with the reason. Signer: governance or the Commons Council / Operations Committee **policy** (`IsCouncilOrCommitteePolicy`; `ErrNotAuthorized` for a single member); the message is on both bodies' genesis `AllowedMessages`. `reason` is at most 512 bytes.

**Rules:**
- No self-attestation: the operator may not be (`SameMember`) the member whose link it attests.
- On an ActivityPub peer, both `evidence_uri` and `remote_identity` must be on the peer's host or one of its policy `content_hosts`, the same provenance rule as inbound content (Section 6.15). A bridge bound to one instance cannot vouch for another instance's accounts.
- `MsgAttestIdentityLink` is never session-delegable (x/session `ForbiddenAllowlistMsgs`, via `federationtypes.NonDelegableMsgTypeURLs()`). Nothing re-checks an attestation before it takes effect, so a leaked daemon key must not be able to hand out remote identities.

### 3.5. Reputation Bridging (Spark Dream ↔ Spark Dream Only)

Cross-chain reputation uses the **attestation model**: Chain B queries Chain A via IBC for a member's trust level and reputation scores. The result is cached locally with heavy discounting.

**Discounting rules** (receiving chain applies):
- Remote TRUSTED → local credit capped at PROVISIONAL
- Remote CORE → local credit capped at ESTABLISHED
- Credit is time-limited (default: 30 days, must be refreshed)
- Each chain sets its own `global_max_trust_credit` cap, applied to every peer
- Attestations are advisory — they may influence onboarding but never bypass local invitation requirements

**No reputation bridging for ActivityPub/AT Protocol/NOSTR/Lens peers** — those protocols have no comparable reputation system. The on-chain guard (`PeerType != PEER_TYPE_SPARK_DREAM`) rejects `allow_reputation_queries` and `accept_reputation_attestations` on every non-IBC peer type.

### 3.6. Bridge Operators

Bridge operators are off-chain service providers that translate between the chain and external protocols. Economic primitives (bond escrow, status state machine, slashing, unbonding) live on x/service; federation owns only the per-binding endpoint, content statistics, and the per-protocol routing into x/service.

**Economic state lives on `service.Operator`** keyed by `(address, service_type)` where `service_type` is one of four genesis-seeded types — `federation-bridge-activitypub`, `federation-bridge-atproto`, `federation-bridge-nostr`, or `federation-bridge-lens`. Per Decision 1a of the federation→service migration, one operator address holds **one** `service.Operator` per protocol and **shares its bond across multiple peer bindings** under that protocol. A slash for one peer's misbehavior affects all of that operator's bindings for the same protocol. For NOSTR specifically this means a single bridge-operator running a daemon that subscribes to several NOSTR relays will hold one bond covering every relay-Peer it serves; the same shared-bond model applies to a Lens operator serving multiple Lens Chain deployments.

**Federation state per binding** is the `BridgeBinding` record (Section 4.3): peer_id, protocol, endpoint URL, submission counters, suspended flag. No bond, no status, no unbonding fields.

Operators:
- Must be active x/rep members (`ErrOperatorNotMember`), checked at registration and again on every submission, attestation and arbiter vote and at each pay epoch, so the alias-aware self-dealing checks see the person behind each bridge (Section 14, "Operator-verifier role overlap"). A member runs the daemon through an x/session key: `MsgSubmitFederatedContent` and `MsgAttestOutbound` are delegable; `MsgAttestIdentityLink` is not, so attesting a link needs the member's own key.
- Register a binding via `MsgRegisterBridge` (operator-signed). Bond is escrowed atomically into x/service. First registration under a `(address, service_type)` creates the `service.Operator`; subsequent registrations for additional peers under the same protocol reuse the existing operator and bond (top-up optional).
- Submit inbound federated content via `MsgSubmitFederatedContent`
- Submit outbound attestations via `MsgAttestOutbound`
- Are accountable: tracked submissions, rejection rate; misbehavior is reported via `service.MsgReportOperator` and resolved by the peer's controller (per-peer Group if set, Operations Committee by default)
- Voluntarily exit via `service.MsgUnbondOperator` (operator-signed, sets the operator to UNBONDING; bond stays slashable through the configured unbonding period)
- Restore bond via `service.MsgTopUpBond` after partial slashing; this fires `AfterOperatorReFunded` and federation clears the `suspended` flag on all affected bindings
- Are NOT slashable by direct federation message — `MsgSlashBridge` and `MsgRevokeBridge` were deleted in Phase 4 of the migration. The only path is `service.MsgReportOperator` → controller `MsgResolveReport(T1_SLASH)` (with `dissolve=true` for hard revoke) → federation's `AfterOperatorDissolved` hook prunes bindings and decrements peer state

**Per-peer controller** (Decision 2): each `Peer` carries an optional `controller_group` (x/commons Group policy address) that resolves tier-1 reports against that peer's bridge operators. If unset, federation resolves it to the Operations Committee at `MsgRegisterBridge` time and captures the resolved address on the resulting `service.Operator`. Updating the controller (`MsgUpdatePeerController`, gov-authority) affects only **new** registrations; existing bridges keep their original controller. Transferring an existing bridge requires `service.MsgOpenControllerTransferCase`.

**Visibility note**: when `controller_group` is a partner-org Group, the Group's membership is publicly queryable. Reporters know exactly which humans decide the dispute. This is a social-dynamics shift, not a privacy bug.

**Suspended bindings**: when an operator drops below `service.ServiceTypeConfig.min_bond` (after a slash), x/service fires `AfterOperatorUnderfunded`. Federation marks all of that operator's bindings under that `service_type` as `suspended=true`. Suspended bindings refuse new content submissions; they are not deleted. When the operator tops up, `AfterOperatorReFunded` clears the flag.

**`max_bridges_per_peer`** is a federation-level kill switch (Decision 6, default 1000). It exists so governance can dial back runaway registration without a chain upgrade. The real participation gate is `service.ServiceTypeConfig.min_bond`; runaway registration is also bounded by content-hash deduplication and per-peer rate limits.

Bridge operators can use x/session to create a scoped session key for their daemon, avoiding exposure of the operator's main private key.

### 3.7. Bridge Operator Session Keys

Bridge operators SHOULD create scoped session keys for their daemon processes using x/session. Recommended session configuration:

```
MsgCreateSession {
  granter: "<bridge_operator_main_wallet>",
  grantee: "<daemon_ephemeral_key>",
  allowed_msg_types: [
    "/sparkdream.federation.v1.MsgSubmitFederatedContent",
    "/sparkdream.federation.v1.MsgAttestOutbound",
  ],
  spend_limit: "10000000uspark",   // gas budget for daemon operations
  expiration: "now + 30 days",     // narrow_session_max_expiration (2 types)
  max_exec_count: 10000,           // required, 1..params.max_exec_count
}
```

**Rationale:** The session key limits the daemon to only submitting content and attesting outbound — it cannot register bridges, update policies, top up bond, initiate unbonding, or attest identity links (`MsgAttestIdentityLink` is in x/session's `ForbiddenAllowlistMsgs` and must be signed by the operator key, Section 3.4.1). If the daemon key is compromised, the attacker can only submit content (rate-limited and auditable) and cannot touch the operator's `service.Operator` bond. Operators should rotate session keys every 30 days. Two message types is the most a session may name and still run past the 7-day `max_expiration`, up to x/session's `narrow_session_max_expiration` (30 days by default, x-session-spec §8.3).

**Service-side actions stay on the main wallet.** `service.MsgTopUpBond`, `service.MsgUnbondOperator`, `service.MsgUpdateMetadata`, and `service.MsgClaimUnbondedBond` are NOT included in the recommended daemon allowlist — these are operator economic decisions that should require the main key. If automation is needed (e.g., autonomous top-up after slash), the operator can grant a separate session key for those specific message types with a tight `spend_limit`.

### 3.8. Federated Content Moderation

Federated content stored in x/federation can be moderated through two paths:

1. **Direct moderation** via `MsgModerateContent` (Operations Committee): Hide, reject, or restore any federated content item. This is the primary moderation path.

2. **Future sentinel integration** (see Section 17): When implemented, x/forum sentinels will be able to flag federated content via a keeper interface exposed by x/federation. The sentinel workflow would be: sentinel flags content → x/federation marks it HIDDEN → appeals go through the standard x/rep jury system (not x/forum's internal appeal flow, since the content lives in x/federation).

Content lifecycle (TTL, pruning) is always managed by x/federation's EndBlocker, regardless of moderation path.

### 3.9. Federation Verifiers

Federation verifiers are community members who independently verify that bridged content matches its source. The role is one of the DREAM-bonded roles managed by x/rep's generic `BondedRole` primitive (`role_type = ROLE_TYPE_FEDERATION_VERIFIER`). Verifiers bond DREAM, must meet a minimum trust level, are rewarded for accurate verification, and are slashed by jury verdict if proven wrong. See [bonded-role-generalization.md](untracked/bonded-role-generalization.md).

**Why a separate role from bridge operators?** Bridge operators have infrastructure at stake (SPARK bond) but also have incentive to inflate their submission volume. Verifiers are independent community members with reputation and DREAM at stake — they have no incentive to rubber-stamp operator submissions, and collusion between operator and verifier is punishable by both SPARK slashing (operator) and DREAM slashing (verifier).

**Why separate primitives?** Bridge operators stake SPARK on `x/service` with a ~14-day unbonding period and a controller-resolved slashing path (Operations Committee by default, per-peer Group if `peer.controller_group` is set); verifiers stake DREAM via `x/rep`'s reputation-gated `BondedRole` primitive. The two use cases have incompatible mechanics — different token, different unbonding model, different slashing authority — so x/rep's `BondedRole` stays DREAM-only and federation delegates SPARK-staked operator economics to `x/service`.

#### 3.9.1. Verifier Registration

A member bonds DREAM to become a federation verifier via x/rep's generic `MsgBondRole` with `role_type = ROLE_TYPE_FEDERATION_VERIFIER`. CLI: `tx rep bond-role ROLE_TYPE_FEDERATION_VERIFIER <amount>`.

**Requirements (enforced in rep against the federation-seeded `BondedRoleConfig`):**
- Minimum trust level: `min_verifier_trust_level` (default: ESTABLISHED / 2) — must have demonstrated community standing. Federation writes this through to the role's `BondedRoleConfig.MinTrustLevel` field.
- Minimum bond: `min_verifier_bond` (default: 500 DREAM). Federation writes this through to `BondedRoleConfig.MinBond`.
- `verifier_demotion_cooldown` (default 7d) + `verifier_recovery_threshold` (default: 250 DREAM) are written through to `BondedRoleConfig.DemotionCooldown` / `.DemotionThreshold`.

**Bond status model** (shared `BondedRoleStatus` enum; the federation-specific `VerifierBondStatus` enum from the pre-Phase-4 proto is gone):

| Status | Bond Range | Behavior |
|--------|-----------|----------|
| `BONDED_ROLE_STATUS_NORMAL` | ≥ `min_verifier_bond` | Full privileges; rewards paid directly |
| `BONDED_ROLE_STATUS_RECOVERY` | ≥ `verifier_recovery_threshold` and < `min_verifier_bond` | Can still verify, but DREAM rewards auto-bond until restored |
| `BONDED_ROLE_STATUS_DEMOTED` | < `verifier_recovery_threshold` | Loses all privileges; must wait `verifier_demotion_cooldown` before re-bonding |

#### 3.9.2. Verification Flow

```
Bridge operator submits content
         │
         ▼
   PENDING_VERIFICATION ──── verification_window expires ──→ auto-HIDDEN
         │                   (unverified, not shown by default)
         │
    Verifier independently
    fetches from source,
    computes content_hash
         │
         ├─ hash matches ──→ VERIFIED (content visible)
         │
         └─ hash mismatch ──→ DISPUTED
                               │
                       arbiter quorum, or an
                       escalation to the Operations
                       Committee policy
                               │
                      ┌────────┼────────┐
                      ▼        ▼        ▼
                   OPERATOR  VERIFIER  NO FINDING
                   WRONG     WRONG
                   (content  (content  (no quorum:
                   REJECTED, VERIFIED, UNRESOLVED;
                   operator  verifier  jury timeout:
                   reported) slashed)  HIDDEN)
```

1. Bridge operator submits `MsgSubmitFederatedContent` — content enters `PENDING_VERIFICATION`
2. Within `verification_window` (default: 24 hours), a verifier calls `MsgVerifyContent` with the `content_hash` they independently computed by fetching the source content
3. **Hash match**: Content status → `VERIFIED`, visible to frontends (or `HIDDEN` awaiting Operations Committee review when the peer policy has `require_review`; see Section 6.22). A `VerificationRecord` is created linking the verifier to this content (their bond is committed against potential challenge).
4. **Hash mismatch**: Content status → `DISPUTED`. The module initiates the two-phase arbiter/jury resolution (Section 3.9.7) with the **verifier acting as the implicit challenger**. Key differences from explicit challenges (Section 3.9.3):
   - **No challenge fee**: The verifier did their job by checking the content — they shouldn't be penalized for discovering a mismatch. The dispute is initiated automatically, not via `MsgChallengeVerification`.
   - **Verifier's bond is committed** (same as for a match — `verifier_slash_amount` DREAM), so they have skin in the game.
   - **Verdict outcomes**: If the arbiter quorum or jury determines the **operator's hash was wrong** (content doesn't match what the operator claimed): content → REJECTED, operator's `content_rejected` incremented, verifier's committed bond released, verifier's `upheld_verifications` incremented. If the **verifier's hash was wrong** (verifier fetched incorrect content or made an error): verifier slashed `verifier_slash_amount` DREAM (50% to community pool, 50% burned), verifier's `overturned_verifications` incremented, content → VERIFIED with operator's original hash. If the arbiter window closes with **no quorum** (and nobody escalated): content → UNRESOLVED (terminal), the verifier's commitment is released. If an escalated dispute reaches its **jury deadline without a verdict**: content → HIDDEN. In both no-finding cases nobody is slashed.
   - **Escalation**: Either the verifier or the bridge operator can escalate within `arbiter_escalation_window` (same as challenge escalation, paying `escalation_fee`).
5. **No verification within window**: Content status → `HIDDEN` (unverified). Stays queryable but excluded from default frontend listings. The bridge operator's `unverified_count` is incremented.

#### 3.9.3. Challenges

Any member meeting `min_verifier_trust_level` can challenge a VERIFIED piece of content via `MsgChallengeVerification` by providing a re-computed `content_hash` and paying a `challenge_fee` (SPARK). This is the accountability backstop — if a verifier rubber-stamped without actually checking, anyone can catch them.

**Challenge flow (two-phase resolution):**
1. Challenger pays `challenge_fee` (default: 250 SPARK), escrowed in federation module
2. Content status → `CHALLENGED`
3. **Phase 1 — Arbiter resolution** (see Section 3.9.7): bridge operators of the peer and anonymous ESTABLISHED+ members (via x/shield) independently fetch and hash the content. If `arbiter_quorum` matching hashes are reached within `arbiter_resolution_window` (default: 24h), the first quorum is final and the challenge auto-resolves when `arbiter_escalation_window` (default: 48h) closes. Either party can escalate before then. A window that closes with **no quorum** settles directly as CHALLENGE_TIMEOUT (no escalation happens automatically).
4. **Phase 2 — Operations Committee** (only on escalation): either party pays `escalation_fee` to send the dispute to an Operations Committee policy vote (`MsgResolveEscalatedChallenge`), with `challenge_jury_deadline` (default: 14 days) before it times out. Phase 2 is a committee policy vote, not an x/rep jury initiative. Escalation closes arbitration: no further arbiter vote is accepted, and the automatic verdict never applies to an escalated dispute.
5. Verdict outcomes (same for both phases):
   - **CHALLENGE_UPHELD** (verifier was wrong): Verifier slashed `verifier_slash_amount` DREAM — 50% to challenger as bounty, 50% burned. Challenger refunded 100% of fee. Content → REJECTED. Operator's `content_rejected` incremented.
   - **CHALLENGE_REJECTED** (verifier was right): Challenger loses fee (50% to verifier as reward, 50% burned). Content stays VERIFIED.
   - **CHALLENGE_TIMEOUT** (no arbiter quorum, or an escalated dispute with no committee verdict by its deadline): Challenger refunded 50%. Content stays VERIFIED. No slash. 50% of fee burned.

   Every settlement is single-shot: it zeroes the escrowed challenge fee as it disburses it and moves the content off CHALLENGED / DISPUTED, and every other settlement path checks both before acting. One dispute can never be paid, refunded or slashed twice.

#### 3.9.4. Verifier Compensation

Verifiers receive **dual-token compensation** — SPARK for infrastructure costs and a small DREAM reward that enables organic bond recovery. **Both are distributed by x/rep**, on one cadence, from `DistributeVerifierRewards` in its EndBlocker.

**Why x/rep and not x/split or x/federation.** The payout is scored from the shared `RoleActivity` record x/rep owns, and a distribution resets that record's per-epoch counters — two modules distributing for one role on two independently-editable cadences would both reset those counters and neither would read a coherent window. Routing it through x/split instead would make x/split import x/federation and would put a second per-role skim on the community pool, which is exactly what x/rep's single capped intake exists to avoid. So the verifier is simply the fourth entry in `fundedRolePools`, funded headroom-proportionally like the sentinel, reviewer and curator pools, and its reward params live in x/rep params beside theirs.

**Why SPARK at all.** The verifier is the one bonded role whose work has an off-chain cost: fetch the peer's content, hash it, pay SPARK gas per submission. Paying only in DREAM — which cannot be sold and cannot buy gas — made verifying structurally SPARK-negative for the holder, while the bridge operator on the other side of the same exchange is paid in SPARK, and the moderation roles (which act on free-to-read on-chain state) are paid in SPARK too.

**SPARK rewards** (pro-rata from the verifier reward pool):

```
score = 1 + accuracy * sqrt(epoch_appeals_resolved)
```
Where:
- the flat `1` is an equal share for every eligible verifier — it covers gas and buys availability
- `accuracy` = windowed `upheld / (upheld + overturned)` over the last `verifier_accuracy_window_epochs` reward epochs. Must be ≥ `min_verifier_accuracy` (default: 0.8) to receive anything.
- `epoch_appeals_resolved` = challenges against this verifier's work that were DECIDED this epoch

**Volume is a floor, never a weight.** Pay does **not** scale with `verified_count`. Verification is mechanical hash-matching, a verifier with no decided challenge scores as fully accurate, and challenges are rare — so a per-verification rate would pay most for high-volume rubber-stamping, which is precisely the failure the role exists to prevent. It is the same curve x/rep already rejected for collect curators. Volume enters only as the `min_epoch_verifications` eligibility floor (default: 3).

The consequence is deliberate and worth stating plainly: a verifier doing ten times the minimum earns the same base as one doing the minimum. Pay tracks availability and tested judgment, not throughput. It mirrors the DREAM stipend, which has always been flat per eligible verifier. If challenges never materialise, every eligible verifier scores 1 and the pool splits evenly; if the roster is empty the pool draws nothing at all, because funding is headroom-proportional.

**DREAM rewards** (minted per epoch by x/rep):

Each eligible verifier receives `verifier_dream_reward` (default: 5 DREAM) per epoch. If total eligible rewards exceed `max_verifier_dream_mint_per_epoch`, all verifiers are scaled down pro-rata (same model as forum sentinels). This DREAM reward serves two purposes:
1. **Bond recovery**: Verifiers slashed into RECOVERY can rebuild their bond through continued good work rather than needing to front DREAM from their own balance. At 50 DREAM per slash and 5 DREAM per epoch, recovery takes ~10 epochs — meaningful but not punishing.
2. **Community alignment**: Earning DREAM ties verifiers deeper into the community's internal economy, not just infrastructure compensation.

**Eligibility requirements** (same for both SPARK and DREAM, evaluated in order):
- Verifier bond status NORMAL or RECOVERY (UNBONDING and DEMOTED earn nothing — the bond is not standing behind new work)
- At least `min_epoch_verifications` (default: 3) verified items this epoch
- Windowed accuracy ≥ `min_verifier_accuracy`. A verifier with no *decided* challenge in the window has not been demonstrated wrong and is treated as fully accurate — most verifications are never challenged.
- No slashing events within the current epoch, read from `RoleActivity.last_slash_epoch`, which `SlashBond` stamps for every bonded role

**Reward params live in x/rep**, not x/federation: `max_verifier_reward_pool`, `verifier_reward_pool_overflow_burn_ratio`, `verifier_reward_epoch_blocks`, `min_verifier_accuracy`, `verifier_accuracy_window_epochs`, `min_epoch_verifications`, `verifier_dream_reward`, `max_verifier_dream_mint_per_epoch`. x/federation keeps the verification *mechanics* — bond sizing, slash amount, challenge windows, cooldown base, `upheld_to_reset_overturns`.

`verifier_reward_epoch_blocks` is set to **one full `challenge_window`** in blocks — 100800 on mainnet (7d), 43200 on testnet (3d), 1200 on devnet (2h) — rather than reusing any other role's cadence: a verification stays challengeable far longer than a hide stays appealable, so the epoch has to be long enough that a challenge filed against work in it can plausibly resolve before the accuracy window scores that work. On production networks that makes it the longest of the four role cadences (mainnet ~7 days vs the sentinel's ~1 day), though that is a consequence of the rule and not the rule itself: devnet compresses its challenge window (2h) harder than its sentinel epoch (6h), so there the verifier cadence is the shorter of the two. Testparams breaks the rule outright (10 blocks against a 50-block challenge window) to keep the RECOVERY auto-bond test inside ~2 minutes of wall time, and relaxes `min_verifier_accuracy` to 0 so the bar cannot fire on the stale verdict count that shortcut produces.

**DREAM auto-bonding in RECOVERY:** If verifier is in RECOVERY status, DREAM rewards auto-bond until the minimum bond is restored. SPARK rewards are always paid out directly (even in RECOVERY). Once bond is restored to `≥ min_verifier_bond`, status returns to NORMAL and DREAM rewards are paid out normally.

#### 3.9.5. Challenge Ecosystem

Verification challenges are expected to come from three natural sources:

- **Competing bridge operators**: Operators serving the same peer already run infrastructure that fetches from the same external platform. They have direct economic incentive — every piece of a competitor's content that gets rejected increases their relative share of x/split compensation. They have the capability (monitoring the same feeds) and the motivation (competition for rewards).
- **Established community members**: Any member at `min_verifier_trust_level` (ESTABLISHED+) can challenge content they encounter in the frontend. The `challenge_fee` (default: 250 SPARK) deters frivolous challenges while remaining accessible for members with genuine evidence.
- **Operations Committee**: The committee can conduct periodic spot-checks of verified content as part of their bridge oversight mandate. This provides a baseline of challenges even for single-operator peers where competitive dynamics are absent.

This mirrors the forum sentinel model where post authors are the natural counterparty for appeals. The key difference: forum authors might not know they can appeal, but bridge operators are sophisticated actors who understand the economics. No mandatory challenge rate floor is needed — competitive pressure creates organic accountability.

**Why `max_bridges_per_peer ≥ 2` matters for security:** With a single bridge operator per peer, the challenge ecosystem is weaker — there's no competitor with infrastructure-level visibility. The `max_bridges_per_peer` minimum of 2 (already enforced for verification) creates the competitive dynamics that keep both operators and verifiers honest.

#### 3.9.6. Challenge Evidence Protocol

A key difference from the forum sentinel model: forum jury evidence is fully on-chain (the hidden post is immutable and always available), but federation challenge evidence is **off-chain and mutable**. The external content may change or be deleted between verification and jury deliberation. The challenge protocol is designed around this constraint.

**What the jury sees:**

When a challenge initiative is created, it includes:
1. `content_uri` — URL of the content on the external platform
2. `operator_hash` — SHA-256 hash submitted by the bridge operator
3. `verifier_hash` — SHA-256 hash submitted by the verifier
4. `challenger_hash` — SHA-256 hash submitted by the challenger
5. `evidence` — free-text field from the challenger (screenshots, archive.org links, timestamps, description of what they observed)
6. `remote_content_id` — identifier on the source system
7. `peer_id` — which federation peer the content came from

**How jurors decide:**

Jurors are expected to independently fetch the content from `content_uri` and compute the SHA-256 hash themselves. The judgment is objective — either the hash matches or it doesn't.

Three scenarios:

1. **Content is accessible and hashable.** Juror computes hash, compares to all three submitted hashes. Whichever party's hash matches the live content is correct. This is deterministic — all honest jurors will reach the same conclusion.

2. **Content was modified since verification.** The live hash matches neither party. **Key rule: if the external platform's edit timestamp is after the on-chain `verified_at` timestamp, the verifier was correct at the time of verification and must not be faulted.** The challenge should be rejected — the content changed after verification, not before. Arbiters and jurors check the edit/modified timestamp on the external content (ActivityPub `updated` field, AT Protocol `indexedAt`, etc.) against the `verified_at` block time on the VerificationRecord. Only if the content's edit timestamp predates the verification (or no edit timestamp exists) does a hash mismatch count against the verifier.

3. **Content was deleted or is inaccessible.** If content that was supposedly federated from an external platform no longer exists there, this is evidence in the challenger's favor — it suggests the operator may have fabricated the content or the verifier rubber-stamped without checking. However, legitimate deletion (the author removed their post) is also possible. Jurors weigh the timing: content that disappeared within hours of being challenged is more suspicious than content removed weeks later. The `evidence` field is important here — the challenger should document when they first noticed the content was missing.

**Why this works despite off-chain evidence:**

- The core judgment ("does this hash match?") is objective and independently reproducible by each juror, unlike forum moderation which is subjective
- External content that exists and hasn't changed (the common case) produces a deterministic outcome — all jurors will compute the same hash
- The `challenge_window` (default: 7 days) is short enough that most content won't change during the window
- The challenge fee (250 SPARK) plus tx costs make it uneconomical to challenge content that you know matches, even with a full refund on winning — you risk losing 125 SPARK (50% of fee) if the jury disagrees
- Arbiters who can't reach the content simply do not vote; a window without a quorum settles as no finding, and on escalation the Operations Committee policy vote decides

**Comparison to forum sentinel evidence model:**

| Aspect | Forum Sentinel | Federation Verifier |
|--------|---------------|-------------------|
| Evidence location | On-chain (immutable post) | Off-chain (mutable URL) |
| Judgment type | Subjective ("was hiding justified?") | Objective ("does hash match?") |
| Evidence availability | Always available | May change or disappear |
| Juror verification | Read the post, apply standards | Fetch URL, compute hash, compare |
| Temporal risk | None | Content may change before verdict |

#### 3.9.7. Challenge Resolution

Federation verification challenges involve an objective, deterministic question — "does the content at this URL hash to this value?" — that doesn't require human judgment. Routing these to a 14-day human jury wastes community time on a question a fetch-and-hash can answer in seconds. The module uses a **two-phase resolution** model: quorum-based auto-resolution first, an Operations Committee policy vote when a party escalates.

**Phase 1: Arbiter Quorum** (`arbiter_resolution_window`, default: 24 hours)

Two types of participants can submit arbiter hashes:

**1. Competing bridge operators** (identified, via `MsgSubmitArbiterHash`):

Registered bridge operators who serve the same peer can submit hashes directly. They already run infrastructure that fetches from the same external platform and have the strongest economic incentive — catching a competitor increases their relative x/split share. The submitting operator (whose content is being challenged) is excluded.

```protobuf
message MsgSubmitArbiterHash {
  string creator = 1;              // Bridge operator address (identified path) or shield module address (anonymous path)
  uint64 content_id = 2;
  bytes content_hash = 3;          // SHA-256 hash independently computed from content_uri
}
```

**Constraints for identified submissions:**
- Must hold a non-suspended `BridgeBinding` for the same peer as the challenged content
- Cannot be the bridge operator who submitted the challenged content (reject with `ErrSelfArbiter`)
- One submission per operator per content_id

**2. Anonymous community members** (via x/shield `MsgShieldedExec`):

Any ESTABLISHED+ member can submit anonymously:

```
MsgShieldedExec {
  inner_message: MsgSubmitArbiterHash {
    content_id: <challenged content ID>
    content_hash: <SHA-256 hash independently computed from content_uri>
  }
  zk_proof: <proves trust_level >= ESTABLISHED>
  nullifier: <scoped to "federation_arbiter:<content_id>" — one submission per member>
  domain: "FEDERATION_ARBITER"
}
```

The ZK proof (verified by x/shield's Groth16/BN254 verifier) proves the submitter is a member at the required trust level without revealing their identity. The scoped nullifier prevents any member from submitting twice for the same content.

**Quorum and auto-resolution:**

Both identified and anonymous submissions count toward the same quorum. When `arbiter_quorum` (default: 3) matching hashes accumulate:
1. The matching hash is compared against the challenger's hash and the verifier's hash
2. If the quorum hash matches the **challenger's** hash: auto-resolve as CHALLENGE_UPHELD (verifier was wrong)
3. If the quorum hash matches the **verifier's** hash: auto-resolve as CHALLENGE_REJECTED (challenger was wrong)
4. If the quorum hash matches **neither**: auto-resolve as CHALLENGE_UPHELD (both operator and verifier had wrong hashes — content was fabricated or corrupted)
5. Apply the standard slashing, refund, and reward logic (Section 6.25 verdict definitions). **Bridge-operator-side slashing** happens when the quorum hash differs from the operator's content hash: federation files `serviceKeeper.OpenSystemReport(callerModuleAddr=federationModuleAccount, operator=content.submitted_by, service_type, slash_bps=0 (→ ChallengeDefaultSlashBps), evidence_uri="content_id=… quorum_hash=…", dedupe_key=sha256(content_id ‖ ":federation:challenge"))`. The report enters PENDING; the peer's controller (per Decision 2) resolves it via `service.MsgResolveReport` and may adjust the final slash within `unilateral_slash_cap_bps`. `ReportTimeoutAction=ESCALATE` on both bridge `ServiceTypeConfigs` ensures a silent controller cannot park the slash forever — it auto-escalates to jury. The returned report id is stored on the record as `challenge_report_id`; `dedupe_key` guarantees idempotency on replay. A report x/service refuses under its per-caller rate limit (`max_system_reports_per_caller_per_window`) is not dropped: the evidence is kept in `pending_challenge_report`, the content is queued in `PendingChallengeReports`, and EndBlocker Phase 8b re-files it with the same dedupe key.
6. Start `arbiter_escalation_window` (default: 48 hours) — either party can escalate to the Operations Committee during this period. The first quorum is final: no later vote is accepted, so a competing quorum cannot replace the verdict and a vote above quorum cannot push the escalation deadline back.

**Escalation to Phase 2:**

Phase 2 (the Operations Committee) activates only when either party calls `MsgEscalateChallenge`
(pays `escalation_fee`, default: 100 SPARK) while the content is CHALLENGED or
DISPUTED. There is no automatic escalation: a window that closes with no quorum —
because the content is inaccessible, because participation was insufficient, or
because every submitted hash differed — settles terminally instead, per the
CHALLENGE_TIMEOUT rules in Section 6.x below. Escalation after an auto-resolution
must happen within `arbiter_escalation_window`, before the stashed verdict is
applied.

Escalating **before** any arbiter quorum is allowed by decision: it skips the
anonymous arbiter phase and sends the dispute straight to an Operations
Committee policy vote (`MsgResolveEscalatedChallenge`), and since there is no
auto-verdict to overturn, the escalator always forfeits the escalation fee.

If escalated, the Operations Committee sees all evidence including the arbiter hashes as additional signal. The stashed auto-verdict is discarded and replaced by the committee verdict. Escalation closes arbitration for the round: `MsgSubmitArbiterHash` refuses further votes (`ErrArbitrationClosed`), and the escalation-queue entry of a quorum reached before the escalation applies nothing.

**Anonymous arbiters and the parties.** An identified arbiter who is (`SameMember`) the challenger, the verifier or the submitting operator is refused. An anonymous (x/shield) arbiter cannot be checked the same way: the proof shows only an ESTABLISHED+ member, not who. A challenger with two colluding ESTABLISHED+ identities can therefore help form the first quorum. The bounds are the first-quorum rule (a quorum cannot be replaced later), one vote per identity per content (the shield nullifier), and either party's right to escalate the stashed verdict to the Operations Committee before it applies.

**Decided: a quorum does not need an identified arbiter.** A quorum made up only of anonymous (shield) votes is valid; there is no requirement that at least one vote come from an identified bridge operator. Such a requirement would bound collusion through anonymous identities, but it would stall arbitration on peers with few or no other bonded operators, and escalation to the Operations Committee already covers a suspicious quorum. The bounds above are the whole defense against an anonymous quorum.

**Phase 2: Operations Committee** (`challenge_jury_deadline`, default: 14 days)

An Operations Committee policy vote (`MsgResolveEscalatedChallenge`), used only when a party escalates. It sees the full evidence package from Section 3.9.6 plus any arbiter hashes submitted during Phase 1. With no verdict by the deadline the EndBlocker applies CHALLENGE_TIMEOUT.

**Arbiter incentives:**

Arbiters submit with **zero fee and zero reward**. This is deliberate:

- **No fee needed**: The scoped nullifier (one submission per member per content_id) prevents spam. A random hash can't match the quorum of honest arbiters who all compute the same deterministic SHA-256 from the same URL.
- **No reward needed**: Competing bridge operators are the primary arbiter pool and have direct economic incentive — every piece of a competitor's content that gets rejected increases their x/split share. Community members participate because they use federated content and want it to be authentic. This is crowd-verification, not paid labor.
- **No SPARK movement**: No SPARK fees or rewards flow to/from arbiters, which preserves anonymity for the x/shield path and avoids complexity. The challenger (named) is the one with skin in the game via the challenge fee.

Non-matching arbiters (submitted a hash that didn't match quorum) receive nothing and lose nothing. This encourages honest submission even when uncertain.

**Why this resists gaming:**

- **Operator collusion:** The submitting operator is excluded from arbitrating their own content. Even if they submit anonymously as a member, they're at most 1 of `arbiter_quorum` needed. For accessible content, honest hashes are deterministic — one dishonest hash can't swing the result.
- **Verifier collusion:** Same logic. The verifier is one participant. Even if operator and verifier collude and both submit, they're 2 of 3 needed — one honest arbiter (likely a competing bridge operator) breaks the collusion.
- **Sybil (anonymous path):** ZK proofs are tied to unique member identities via the trust tree. Creating multiple members requires multiple invitations at ESTABLISHED+ trust level — x/rep's invitation and trust system is the Sybil barrier.
- **Sybil (identified path):** Bridge operators are active members registered with SPARK stake on `x/service`. Creating multiple fake operators requires one membership (an invitation) and one `ServiceTypeConfig.min_bond` deposit each — there is no Operations Committee gate on `MsgRegisterBridge` itself (operator-signed), though the peer it binds to must already have been activated by a committee vote. Tuning `min_bond` per service_type is the lever for raising the Sybil floor beyond the invitation.
- **Mixed quorum strength:** A quorum containing both identified operators and anonymous members is harder to corrupt than either type alone — the attacker would need to compromise entities in both categories simultaneously. A mixed quorum is not required (decided, Section 3.9.7): an all-anonymous quorum is valid and is bounded by first-quorum-final, the nullifier and escalation.
- **No penalty for abstaining:** Members and operators who can't fetch the content simply don't submit. Natural self-selection ensures only participants who can actually verify participate.

#### 3.9.8. Verifier Bond Commitment

When a verifier confirms content, their bond is partially committed (like forum sentinel hide records):
- `committed_amount` = `verifier_slash_amount` per verification (default: 50 DREAM)
- `total_committed_bond` tracks sum of all pending commitments (within challenge window)
- Verifier cannot unbond while `total_committed_bond > 0`
- After `challenge_window` (default: 7 days) expires with no challenge, the commitment is released

**Invariant:** `total_committed_bond ≤ current_bond` — verifier cannot verify more content than their bond can cover.

#### 3.9.9. Bridge Operator Compensation

Bridge operators run the infrastructure that pulls content off ActivityPub /
AT Protocol and pay SPARK gas to submit it. Like the verifier's, that is real
off-chain cost denominated in SPARK, so the compensation is SPARK.

**Funding.** x/federation takes **one** capped claim on the community pool per
UTC day in `BeginBlock` and pays operators from it in `EndBlock` — the shape
x/shield uses for its gas reserve and x/rep for the bonded-role pools. It is
**not** an x/split allocation (§3.9.10, §15.6).

```
daily_allowance = annual_provisions * community_tax * operator_reward_inflation_share / 365
```

The base is the inflation *rate*, never the community pool balance: the
balance holds the genesis allocation x/split exists to hand to the councils.
The draw is additionally bounded by the pool's headroom under
`max_operator_reward_pool` and by what the pool actually holds, so a full pool
draws nothing and an idle operator roster costs the community pool nothing.
Federation is ordered **before x/split** in `BeginBlockers` for the same reason
x/rep and x/shield are.

**Distribution weight per binding per epoch:**
```
weight = epoch_verified
```
Where `epoch_verified` counts content items submitted by that binding which an
independent verifier confirmed this epoch. Independent means the verifier is
not the operator's inviter or invitee: `MsgVerifyContent` refuses either
(Section 6.22 step 4b), so every verification counts. Without this a member
and the account they invited could run a bridge and verify it for operator
pay.

**Why volume-weighted here when verifier pay is flat.** The asymmetry is
deliberate. A verifier self-certifies, so paying them per item funds
rubber-stamping — see §3.9.4. An operator's verified count has already been
confirmed by a second party who staked their own DREAM bond on being right, so
it is volume the operator cannot unilaterally manufacture, and it is the only
signal separating an operator actually bridging content from one sitting idle
on a bond.

**Eligibility** (evaluated in order, per binding):
- Binding not `suspended`. `AfterOperatorUnderfunded` sets this when a slash
  drops the bond below `min_bond`, so a stake that no longer backs the
  submissions earns nothing. A dissolving slash prunes the binding outright.
- The operator is still an active member: a bridge whose member was zeroed
  (or whose key was migrated away) earns nothing.
- `epoch_verified >= min_epoch_verified_submissions` (default 1)
- `epoch_rejected == 0` — nothing of theirs was falsified this epoch
- `epoch_unverified / epoch_submitted <= max_unverified_rate` (default 0.5)

> **Deviation from the original wording.** This section used to specify the
> third gate as "no slashing events within the current epoch". Federation
> cannot observe a *partial* slash — x/service fires hooks only on the terminal
> transitions (dissolved, retired, underfunded, refunded) — so implementing
> that literally would have meant adding an `AfterOperatorSlashed` hook to
> x/service and every implementor. Instead the gate keys on the
> federation-visible **cause** rather than the x/service-visible effect: a
> challenge upheld against the operator's content, which is what opens the
> slash report in the first place. Same property, no new cross-module surface.

`content_rejected` / `epoch_rejected` are incremented on `CHALLENGE_UPHELD`
(Section 11). Note that `content_rejected` was declared and documented from the
start but never actually incremented until this compensation shipped — it read
zero for every operator on chain, and the gate above is what made it
load-bearing.

**Per-epoch counters.** `epoch_submitted` / `epoch_verified` / `epoch_rejected`
/ `epoch_unverified` on `BridgeBinding` mirror the lifetime counters for the
current reward epoch and are reset on **every** distribution, eligible or not —
otherwise an ineligible binding carries stale activity into the next window and
is paid twice for the same work. The lifetime counters cannot score a reward
because they only grow: a long-serving operator would out-earn an equally
productive newcomer forever on history alone.

**Cost bound.** The distribution walks every `BridgeBinding` once per reward epoch, and the counter reset walks them again, outside the EndBlocker prune budget. The set is bounded by peers × `max_bridges_per_peer`, and each binding is backed by its own x/service SPARK bond of at least `min_bond`, so its size is paid for. The walk is documented rather than made resumable.

`last_reward_epoch` and `cumulative_rewards` on the binding record the payout.
Above `max_operator_reward_pool`, a fraction of the excess is burned once per
reward epoch, after that epoch's distribution
(`operator_reward_pool_overflow_burn_ratio`) so an over-funded pool cannot sit
as a standing prize that makes the role worth farming rather than doing.

Eligibility also requires the operator's `service.Operator` to be ACTIVE: an
UNBONDING operator (no hook suspends its bindings) or an UNDERFUNDED one earns
nothing, and `MsgSubmitFederatedContent` refuses submissions from a
non-ACTIVE operator (`ErrBindingNotActive`).

The pool is an ordinary bank sub-address, so a council can top it up with a
plain send. `query federation operator-reward-pool` reports balance, cap,
headroom, today's draw and the daily allowance — without it, "eligible but the
pool was empty" and "not eligible" are indistinguishable from outside.

#### 3.9.10. x/split Allocations — dropped

Neither federation role is paid through x/split. The "Federation Operations"
allocation this section once described was specified and never built, and both
halves have since been implemented elsewhere:

| Role | Paid by | Pool | Weight |
|---|---|---|---|
| Federation verifier | x/rep `DistributeVerifierRewards` | x/rep verifier reward pool (4th entry in `fundedRolePools`) | flat base + contested-accuracy bonus (§3.9.4) |
| Bridge operator | x/federation `DistributeOperatorRewards` | x/federation operator reward pool | independently-verified submissions (§3.9.9) |

Routing either through x/split would have made x/split import x/federation,
and x/split's job is dividing whatever **remains** among the councils — a
module that scores per-role payouts is doing something else. Each paying module
instead takes its own single capped claim on the community pool ahead of
x/split, which is also what x/shield does for its gas reserve.

`operator_reward_share` (the 60/40 operator-vs-verifier split of that
allocation) was removed with the design; it is not a parameter any more.

---

## 4. State Objects

### 4.1. Peer

```protobuf
message Peer {
  string id = 1;                      // Unique identifier (e.g., "sparkdream-2", "mastodon.social")
  string display_name = 2;            // Human-readable name
  PeerType type = 3;
  PeerStatus status = 4;
  string ibc_channel_id = 5;          // IBC channel (Spark Dream peers only)
  int64 registered_at = 6;            // Block time when registered
  int64 last_activity = 7;            // Last inbound or outbound activity
  string registered_by = 8;           // Council member who proposed registration
  string metadata = 9;                // Optional JSON metadata (chain-id, version, etc.)
  int64 removed_at = 10;              // Block time when removed (0 if not removed)
  string controller_group = 11;       // Optional x/commons Group policy address that resolves
                                      // tier-1 reports against this peer's bridge operators.
                                      // Empty → defaults to Operations Committee at
                                      // MsgRegisterBridge time. Resolved value is captured on
                                      // each new service.Operator; existing operators keep
                                      // their original controller.
  sparkdream.identity.v1.ChainIdentity peer_identity = 12;  // Optional peer chain identity
                                      // (denoms, display symbols); drives IBC voucher
                                      // metadata, see x-identity-spec.md §9.2.
  string ibc_transfer_channel_id = 13; // This chain's end of the ICS-20 `transfer`
                                      // channel to the peer. Distinct from ibc_channel_id
                                      // (the `federation` port channel). Voucher metadata
                                      // is keyed on it; empty skips it.
  string expected_chain_id = 14;      // Chain id the federation channel must lead to
                                      // (Spark Dream peers: required, a CometBFT chain id
                                      // of at most 50 bytes without whitespace; other
                                      // types: empty). MsgResumePeer compares it with the
                                      // channel's light client (Section 6.4).
}

enum PeerType {
  PEER_TYPE_UNSPECIFIED = 0;
  PEER_TYPE_SPARK_DREAM = 1;
  PEER_TYPE_ACTIVITYPUB = 2;
  PEER_TYPE_ATPROTO = 3;
  // One Peer = one NOSTR relay endpoint. The off-chain bridge daemon
  // subscribes to that relay's WebSocket and translates events to/from
  // MsgSubmitFederatedContent / MsgAttestOutbound.
  PEER_TYPE_NOSTR = 4;
  // One Peer = one Lens Chain deployment. The off-chain bridge daemon
  // is expected to query Lens Chain RPC to verify NFT ownership of
  // tokenized handles before attesting identity links. Future:
  // MsgLinkIdentityViaStateProof for on-chain EVM state-proof checks
  // (deferred — separate R&D track).
  PEER_TYPE_LENS = 5;
}

enum PeerStatus {
  PEER_STATUS_PENDING = 0;            // Registered but not yet active (awaiting IBC handshake or bridge)
  PEER_STATUS_ACTIVE = 1;
  PEER_STATUS_SUSPENDED = 2;          // Temporarily disconnected
  PEER_STATUS_REMOVED = 3;
}
```

### 4.2. PeerPolicy

Per-peer federation policies. Stored separately from `Peer` so policies can be updated by Operations Committee without a full council proposal.

```protobuf
message PeerPolicy {
  string peer_id = 1;

  // Content federation
  repeated string outbound_content_types = 2;     // e.g., ["blog_post", "forum_thread"]
  repeated string inbound_content_types = 3;
  uint32 min_outbound_trust_level = 4;             // Min trust level to have content federated out
  uint64 inbound_rate_limit_per_epoch = 5;         // Max inbound items per epoch
  uint64 outbound_rate_limit_per_epoch = 10;       // Max outbound items per epoch to this peer

  // Reputation (Spark Dream peers only)
  bool allow_reputation_queries = 6;               // Respond to inbound IBC reputation queries
  bool accept_reputation_attestations = 7;         // Accept reputation attestations from this peer

  // Moderation
  bool require_review = 8;                         // If true, inbound content starts hidden until reviewed
  repeated string blocked_identities = 9;         // Blocked remote identities (addresses, actor URIs, DIDs)

  // Provenance (ActivityPub peers only)
  repeated string content_hosts = 11;              // Extra hosts allowed in an inbound content_uri, beyond the peer id

  // Author curation (bridged content only)
  repeated string allowed_identities = 12;         // Admitted authors ("@user@host"), or "*" for any. Empty admits nobody
  IdentityCuration curation = 13;                  // Optional x/collect collection that must also list the author
}

message IdentityCuration {
  uint64 collection_id = 1;                        // x/collect collection whose active link items name the admitted authors
}
```

`content_hosts` lists hosts besides the peer id whose posts (`content_uri`) and authors
(`creator_identity`) the peer may carry (see `SubmitFederatedContent` steps 4b/4c). Two
uses:

- **A second domain of the same instance**: an instance whose AS2 ids live on a different
  host from its account domain (a Mastodon `WEB_DOMAIN` split).
- **Other servers under one peer**: a bridge on one instance anchors authors from other
  Mastodon servers it follows (the author follows the bridge account to consent, from
  wherever they are). Listing those servers here puts their posts under this peer: one
  author curation, one block list, one binding and one shared rate limit for all of them,
  and the peer id records which bridge carried a post while `content_uri` and
  `creator_identity` still show where it came from.

The alternative to the second is **one peer per server**: register each server as an
ActivityPub peer of its own, bound to the same bridge operator (an operator already bonded
for the service type binds to another peer with no further stake), with its own policy,
curation and rate limit, suspendable on its own. The two combine freely; a host should be
covered by one of them, since the bridge routes a post to the first peer that accepts its
host.

With neither, only the peer id's own host is accepted. `MsgUpdatePeerPolicy`
accepts it only for ActivityPub peers, at most 8 entries, each a lowercase hostname in
the peer-id grammar (no port), without duplicates.

#### Author curation

A bridge relays what its instance's accounts post, but which remote authors get anchored on this chain is the community's decision, not the operator's: the members chose the peer, so they also choose who from it is in scope. `allowed_identities` and `curation` are two gates on `MsgSubmitFederatedContent`, and an author is admitted only when **both** pass (`blocked_identities` still overrides both):

| `allowed_identities` | `curation` | Who is admitted |
|---|---|---|
| empty (the default) | unset | nobody: a new external peer anchors nothing until the committee decides |
| `["@a@host", ...]` | unset | the listed authors |
| `["*"]` | unset | any author of the peer |
| `["*"]` | set | exactly the collection's authors |
| `["@a@host", ...]` | set | authors who are both listed and in the collection |

The list is edited by committee proposal and is capped at 256 entries (`types.MaxAllowedIdentities`). The collection is the day-to-day tool: the usual setup is a collection **owned by the Operations Committee's policy address** (x/collect treats a commons group policy address as a member for collection ownership, so it is ACTIVE and permanent) with members added as `COLLABORATOR_ROLE_EDITOR` collaborators, who then curate by adding and removing link items without a proposal per author. The committee's genesis `AllowedMessages` carry the collect messages this needs (`MsgCreateCollection`, `MsgUpdateCollection`, `MsgAddCollaborator`, `MsgRemoveCollaborator`, `MsgUpdateCollaboratorRole`, `MsgAddItem`, `MsgRemoveItem`); `TestOpsCommitteeCanOwnCurationCollections` pins them. Only **active link items** (`LinkReference.uri`) of an **ACTIVE** collection count; hidden items and non-link items are ignored, and a hidden or missing collection admits nobody (`ErrCurationUnavailable`).

Entries and items may be written as `@user@host`, `user@host`, the profile URL `https://host/@user`, or the actor id `https://host/users/user`; all are normalized to lowercase `user@host` before comparing (`types.NormalizeAuthorIdentity`). An unattributed submission (empty `creator_identity`) passes only an open policy: `"*"` and no collection.

The chain gate is the enforcement. The bridge daemon reads the same policy and collection and applies them before submitting, and it keeps the bridge account's follows in sync with the admitted set on its own instance so curated authors' posts reach it. The author's own consent (following the bridge account) is a separate, bridge-side rule on top: a curated author who has not opted in is still not relayed.

### 4.3. BridgeBinding

> **Phase 1–5 federation→service migration.** The former `BridgeOperator` proto is gone. Economic state (bond, status, unbonding, slashing history) lives on the `service.Operator` keyed by `(address, service_type)`. Federation owns only the per-binding endpoint, content stats, and suspended flag. Per Decision 1a, one operator address may hold multiple `BridgeBinding`s under the same `service_type` (one per peer), all backed by a single shared `service.Operator` and a single shared bond.

```protobuf
message BridgeBinding {
  string address = 1;                              // Operator's bech32 address
  string peer_id = 2;                              // Which peer this binding serves
  string protocol = 3;                             // "activitypub", "atproto", "nostr", or "lens"
  string endpoint = 4;                             // Bridge endpoint URL (for monitoring/health checks)
  int64 registered_at = 5;
  uint64 content_submitted = 6;                    // Total inbound items submitted via this binding
  uint64 content_verified = 7;                     // Items that reached VERIFIED status
  uint64 content_rejected = 8;                     // Items a jury found false (CHALLENGE_UPHELD)
  uint64 content_unverified = 9;                   // Items that expired without verification
  int64 last_submission_at = 10;                   // Block time of last content submission (for inactivity checks)
  bool suspended = 11;                             // Set true by AfterOperatorUnderfunded;
                                                   // cleared by AfterOperatorReFunded. Federation
                                                   // refuses new content submissions and outbound
                                                   // attestations from suspended bindings.

  // Per-epoch mirrors of the lifetime counters above, reset on EVERY operator
  // reward distribution (§3.9.9). The lifetime counters cannot score a reward
  // because they only grow: a long-serving operator would out-earn an equally
  // productive newcomer forever on history alone.
  uint64 epoch_submitted = 12;
  uint64 epoch_verified = 13;
  uint64 epoch_rejected = 14;
  uint64 epoch_unverified = 15;

  int64 last_reward_epoch = 16;                    // Most recent epoch this binding was paid; 0 = never
  string cumulative_rewards = 17;                  // Lifetime SPARK paid [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
}
```

The legacy `BridgeStatus` enum (`ACTIVE`/`SUSPENDED`/`UNBONDING`/`REVOKED`) is retained in the proto file for backwards compatibility with old test fixtures but is no longer attached to bindings. Authoritative status lives on the `service.Operator` (`ACTIVE`/`UNDERFUNDED`/`UNBONDING`/`SLASHED`/`RETIRED`). Queries that previously returned `BridgeOperator` now return `BridgeBinding`; callers that need live economic state issue a parallel query to `x/service` keyed on `(address, service_type=federation-bridge-<protocol>)`.

### 4.4. Verifier state (split across x/rep and x/federation)

> **Phase 1–4 bonded-role generalization:** the former standalone `FederationVerifier` proto is gone. Generic bond/status/activity state now lives in x/rep as `BondedRole(ROLE_TYPE_FEDERATION_VERIFIER, addr)`. Federation owns only per-module counters in `VerifierActivity`.

**Generic bond state (x/rep):**

```protobuf
// See docs/x-rep-spec.md and proto/sparkdream/rep/v1/bonded_role.proto.
message BondedRole {
  string           address                       = 1;
  RoleType         role_type                     = 2; // ROLE_TYPE_FEDERATION_VERIFIER
  BondedRoleStatus bond_status                   = 3;
  string           current_bond                  = 4;
  string           total_committed_bond          = 5;
  int64            registered_at                 = 6;
  int64            last_active_epoch             = 7;
  uint64           consecutive_inactive_epochs   = 8;
  int64            demotion_cooldown_until       = 9;
  string           cumulative_rewards            = 10;
  int64            last_reward_epoch             = 11;
}
```

**Verifier accountability state lives in x/rep.** Per-kind verification
counters, verdict streaks, the overturn cooldown, the rolling accuracy ring
and the slash-epoch stamp are all on x/rep's shared `RoleActivity` record
under `ROLE_TYPE_FEDERATION_VERIFIER`, keyed by the `federation_verify`
action kind. Federation REPORTS actions (`RecordRoleAction` at
`MsgVerifyContent`) and verdicts (`RecordRoleOutcome` on challenge
resolution); x/rep applies every consequence — streaks, the escalating
cooldown, ring stamping, streak demotion — and pays the role. This is the
same ownership split x/forum and x/collect already use for the content
sentinel; see the RoleActivity section of [docs/x-rep-spec.md](x-rep-spec.md).

Federation's own record is correspondingly slim:

```protobuf
// proto/sparkdream/federation/v1/verifier_activity.proto
message VerifierActivity {
  string address = 1;
  // Challenge window expired with no challenge filed. Federation-local: an
  // unchallenged verification is not evidence of accuracy and deliberately
  // earns nothing, so it must never reach the accuracy ring.
  uint64 unchallenged_verifications = 2;
}
```

The `verifier-activity` query still returns the full historical field set as a
read-through `VerifierActivityView` PROJECTION over both state owners, so
clients and e2e scripts keep their field paths. `slash_count` is **derived**
from the overturned-verification count rather than stored — an upheld
challenge slashes exactly once, so a separate counter was duplication with a
chance to drift.

**Verdict-streak policy** is federation's to set and x/rep's to enforce,
written through to `BondedRoleConfig` by `SyncVerifierBondedRoleConfig`
alongside the bond thresholds:

| federation param | `BondedRoleConfig` field |
|---|---|
| `upheld_to_reset_overturns` | `upheld_to_reset_overturns` |
| `verifier_overturn_base_cooldown` | `overturn_base_cooldown` |
| (constant `true` for this role) | `overturn_cooldown_escalates` |

The escalation flag is what preserves the verifier's `base * 2^(streak-1)`
cooldown, capped at 7 days, where the moderation roles take a flat lockout.
The difference is deliberate: an overturned hide is a contested judgment
call, while an overturned verification means the holder attested to a hash
that was false.

**Bond status:** the shared `BondedRoleStatus` enum (`BONDED_ROLE_STATUS_NORMAL` / `_RECOVERY` / `_DEMOTED`) from x/rep replaces the pre-Phase-4 `VerifierBondStatus` enum.

### 4.5. VerificationRecord

Created when a verifier confirms content. Tracks the bond commitment and enables challenges.

```protobuf
message VerificationRecord {
  uint64 content_id = 1;                           // FederatedContent being verified
  string verifier = 2;                             // Verifier address
  bytes verifier_hash = 3;                         // Hash independently computed by verifier
  int64 verified_at = 4;                           // Block time of verification
  int64 challenge_window_ends = 5;                 // verified_at + challenge_window
  string committed_amount = 6;                     // DREAM committed (= verifier_slash_amount)
  string verifier_bond_snapshot = 7;               // Bond at verification time [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
  VerificationOutcome outcome = 8;
  uint32 prior_rejected_challenges = 9;            // Count of prior challenges rejected on this content (for fee escalation)
  int64 last_challenge_resolved_at = 10;           // Block time of last challenge resolution (for cooldown)
  string challenger = 11;                          // Set by MsgChallengeVerification; empty when no challenge has been filed
  // escrowed_challenge_fee snapshots the SPARK amount the challenger
  // escrowed (effective fee with prior_rejected_challenges multiplier
  // applied). Re-computing at resolution time would be fragile because
  // prior_rejected_challenges may move forward before resolution lands.
  string escrowed_challenge_fee = 12;              // [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
  // pending_verifier_verdict snapshots the would-be auto-verdict from
  // the arbiter-quorum branch. Set to VERIFIER_RIGHT or VERIFIER_WRONG
  // when quorum lands; applied by Phase 8 once the escalation window
  // closes; reset to UNSPECIFIED by MsgEscalateChallenge (deferring
  // resolution to the jury path).
  PendingVerifierVerdict pending_verifier_verdict = 13;
  bool commitment_released = 14;                   // CommittedAmount already given back via ReleaseBond
  int64 arbiter_escalation_deadline = 15;          // quorum time + arbiter_escalation_window; MsgEscalateChallenge refuses after it
  int64 arbiter_resolution_deadline = 16;          // round start + arbiter_resolution_window; arbiter votes refused after it; Phase 7 acts only on this round's entry
  uint64 challenge_report_id = 17;                 // x/service report id filed against the submitting operator (0 = none)
  string pending_challenge_report = 18;            // evidence of an operator report owed but refused by x/service's rate limit; retried by Phase 8b
  bool quorum_falsified_content = 19;              // set when the arbiter quorum hash differs from the operator's content hash
  SettlementKind settlement_retry_kind = 20;       // EndBlocker settlement owed a retry (NO_QUORUM / AUTO_VERDICT / JURY_TIMEOUT), FED-29
  uint32 settlement_attempts = 21;                 // failed attempts of that settlement
  int64 settlement_retry_at = 22;                  // unix time of the next retry (0: none queued)
}

enum VerificationOutcome {
  VERIFICATION_OUTCOME_UNSPECIFIED = 0;
  VERIFICATION_OUTCOME_PENDING = 1;                // Within challenge window
  VERIFICATION_OUTCOME_CONFIRMED = 2;              // Challenge window expired, no challenge
  VERIFICATION_OUTCOME_CHALLENGED = 3;             // Challenge filed, awaiting jury
  VERIFICATION_OUTCOME_UPHELD = 4;                 // Challenge rejected (verifier was right)
  VERIFICATION_OUTCOME_OVERTURNED = 5;             // Challenge upheld (verifier was wrong)
}

// PendingVerifierVerdict captures the Phase 1 arbiter-quorum auto-
// verdict that hasn't yet been applied. Drives the fee-disbursement
// + slash logic in EndBlocker Phase 8 (sub-pass A).
enum SettlementKind {                                // EndBlocker settlement owed a retry (FED-29)
  SETTLEMENT_KIND_UNSPECIFIED = 0;
  SETTLEMENT_KIND_NO_QUORUM = 1;                     // arbiter resolution window closed without a quorum
  SETTLEMENT_KIND_AUTO_VERDICT = 2;                  // escalation window of a stashed verdict closed
  SETTLEMENT_KIND_JURY_TIMEOUT = 3;                  // jury deadline passed
}

enum PendingVerifierVerdict {
  PENDING_VERIFIER_VERDICT_UNSPECIFIED = 0;        // No quorum yet, or escalation cleared it
  PENDING_VERIFIER_VERDICT_VERIFIER_RIGHT = 1;     // Quorum hash matches record.verifier_hash → CHALLENGE_REJECTED
  PENDING_VERIFIER_VERDICT_VERIFIER_WRONG = 2;     // Quorum hash differs from record.verifier_hash → CHALLENGE_UPHELD
}
```

### 4.6. ArbiterHashSubmission

Hash submissions for quorum-based challenge resolution. Supports two submission paths:
- **Identified**: Bridge operators submit `MsgSubmitArbiterHash` directly. `operator` field set to their address.
- **Anonymous**: Members submit via x/shield's `MsgShieldedExec`. `operator` field is empty, `nullifier` is set.

```protobuf
message ArbiterHashSubmission {
  uint64 content_id = 1;                           // Challenged content
  bytes content_hash = 2;                          // SHA-256 hash computed by arbiter
  int64 submitted_at = 3;                          // Block time
  string operator = 4;                             // Bridge operator address (empty for anonymous submissions)
  bytes nullifier = 5;                             // Scoped nullifier (empty for identified submissions)
}
```

**Storage:** Submissions are stored per content_id. Both identified and anonymous submissions count toward the same `arbiter_quorum`. When quorum matching hashes accumulate, auto-resolution triggers. Submissions are deleted after the challenge is fully resolved (including escalation window).

### 4.6a. EscalatedChallenge

Tracks the Phase 2 (human jury) lifecycle for a challenge whose Phase 1 auto-verdict was contested via `MsgEscalateChallenge`. Created at escalation; drained by `MsgResolveEscalatedChallenge` (Operations Committee verdict) or the EndBlocker Phase 8 sub-pass B jury-deadline sweep (TIMEOUT). The shared `applyJuryVerdict` keeper helper disposes of the escrowed `challenge_fee` (snapshotted on the `VerificationRecord`) and the escrowed `escalation_fee` (snapshotted here).

```protobuf
message EscalatedChallenge {
  uint64 content_id = 1;
  // Address that paid the escalation_fee. Either the challenger or
  // the verifier — both parties are eligible escalators.
  string escalator = 2;
  // SPARK amount escrowed at escalation time. Refunded to the
  // escalator if the jury verdict overturns the auto-verdict; burned
  // otherwise (including TIMEOUT).
  string escrowed_escalation_fee = 3;              // [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
  // Phase 1 verdict that was about to apply. Compared to the jury
  // verdict to determine if the jury "overturned" the auto-verdict
  // (escalation fee refund). UNSPECIFIED when escalation landed
  // before arbiter quorum — never counts as an overturn.
  PendingVerifierVerdict auto_verdict_before_escalation = 4;
  // Block-time after which the EndBlocker stamps TIMEOUT if no
  // MsgResolveEscalatedChallenge has landed. Set to
  // block_time + challenge_jury_deadline at escalation.
  int64 jury_deadline = 5;
}

// JuryVerdict is the Phase 2 outcome submitted via
// MsgResolveEscalatedChallenge or stamped automatically on jury-
// deadline expiry (TIMEOUT). Drives the final fee disbursement,
// content status, and verifier-side accounting in applyJuryVerdict.
enum JuryVerdict {
  JURY_VERDICT_UNSPECIFIED = 0;                    // Invalid — rejected by handler
  JURY_VERDICT_CHALLENGE_UPHELD = 1;               // Verifier was wrong
  JURY_VERDICT_CHALLENGE_REJECTED = 2;             // Verifier was right
  JURY_VERDICT_CHALLENGE_TIMEOUT = 3;              // No consensus; balanced outcome
}
```

**Storage**: keyed by `content_id`. Also indexed by a `(jury_deadline, content_id)` KeySet (`EscalatedChallengeDeadline`) for the EndBlocker timeout sweep. Both entries are removed atomically by `applyJuryVerdict` after the verdict is applied (or by the TIMEOUT sweep when the deadline expires without an OpsComm resolution).

### 4.7. FederatedContent

Inbound content from any federation peer.

```protobuf
message FederatedContent {
  uint64 id = 1;                                   // Auto-incrementing local ID
  string peer_id = 2;                              // Source peer
  string remote_content_id = 3;                    // ID on the source system
  string content_type = 4;                         // "blog_post", "forum_thread", "note", "article"
  string creator_identity = 5;                     // Remote identity (address, actor URI, DID)
  string creator_name = 6;                         // Human-readable name (if resolved)
  string title = 7;
  string body = 8;                                 // Content body (truncated to max_content_body_size)
  string content_uri = 9;                          // Full content URL (truncated to max_content_uri_size)
  bytes protocol_metadata = 10;                    // Protocol-specific metadata (truncated to max_protocol_metadata_size)
  int64 remote_created_at = 11;                    // When created on source
  int64 received_at = 12;                          // When received locally
  string submitted_by = 13;                        // Bridge operator address (empty for IBC)
  FederatedContentStatus status = 14;
  int64 expires_at = 15;                           // received_at + content_ttl (for expiration queue)
  bytes content_hash = 16;                         // SHA-256 hash of (title + body) for integrity verification and deduplication
  ContentRef supersedes = 17;                      // Earlier record of the same content_uri this one replaces (an edit); unset for a first version
  uint64 superseded_by = 18;                       // Newer record that replaced this one; 0 = none (a successor is never id 0)
  string license = 19;                             // "CC0-1.0" or "PDM-1.0": the public-domain license it entered under (Section 3.3)
  uint32 media_flags = 20;                         // Chain-computed: INLINE_DATA if body holds a data URI, EXTERNAL_URI if content_uri is set
  uint32 media_rules_version = 21;                 // Labelling rules version that produced media_flags
}

// Content ids start at 0, so "supersedes nothing" needs a nil ref, not a zero id.
message ContentRef {
  uint64 content_id = 1;
}

enum FederatedContentStatus {
  FEDERATED_CONTENT_STATUS_PENDING_VERIFICATION = 0; // Awaiting verifier confirmation (bridge content only)
  FEDERATED_CONTENT_STATUS_VERIFIED = 1;           // Independently verified by a federation verifier
  FEDERATED_CONTENT_STATUS_ACTIVE = 2;             // Active without verification requirement (IBC content)
  FEDERATED_CONTENT_STATUS_HIDDEN = 3;             // Locally moderated or unverified (hidden from default queries)
  FEDERATED_CONTENT_STATUS_DISPUTED = 4;           // Hash mismatch between operator and verifier, awaiting jury
  FEDERATED_CONTENT_STATUS_CHALLENGED = 5;         // Verified content challenged, awaiting jury
  FEDERATED_CONTENT_STATUS_REJECTED = 6;           // Rejected by policy, moderation, or jury verdict
  FEDERATED_CONTENT_STATUS_UNRESOLVED = 7;         // Disputed, arbiter window closed with no quorum: no finding was ever made
  FEDERATED_CONTENT_STATUS_SUPERSEDED = 8;         // Replaced by an edit while still pending: can never be verified
}

`UNRESOLVED` is **system-assigned and terminal**. It is written only by the EndBlocker,
for DISPUTED content whose `arbiter_resolution_window` closed without a quorum, and it
is rejected by `MsgModerateContent` as both a target and a source — an OpsComm member
must not be able to manufacture a VERIFIED status for content nobody verified. It was
chosen over reverting to PENDING_VERIFICATION because a revived record would carry no
`VerificationWindowQueue` entry (Phase 5 consumes that entry unconditionally) and a
verification deadline already in the past: unverifiable and unreapable until
`content_ttl`.

`SUPERSEDED` is **system-assigned and terminal** too. It is written only by
`MsgSubmitFederatedContent` when the same operator anchors a newer version of the same
`content_uri` (an edit at the source) and names this record in `supersedes` while it is
still PENDING_VERIFICATION. The anchored version no longer exists at the source, so no
verifier can ever confirm it; left PENDING, the verification-expiry sweep would move it
to HIDDEN and count it against an honest operator as `content_unverified`. The sweep
only touches PENDING records, so SUPERSEDED keeps it out. `MsgModerateContent` rejects it
as a source for the same reason as UNRESOLVED. A superseded record earns nothing and
costs nothing in operator pay: it never reaches `epoch_verified` or `epoch_unverified`.
```

**Note:** IBC content from Spark Dream peers enters as ACTIVE (verified by light client proof — no verifier needed). Bridge content from ActivityPub/AT Protocol peers enters as PENDING_VERIFICATION and must be independently verified.

### 4.8. IdentityLink

```protobuf
message IdentityLink {
  string local_address = 1;
  string peer_id = 2;
  string remote_identity = 3;                      // Address, actor URI, or DID
  IdentityLinkStatus status = 4;
  int64 linked_at = 5;
  int64 verified_at = 6;                           // 0 if unverified
  bytes challenge = 7;                             // echo-checked on confirmation
  uint32 verification_attempts = 8;                // Phase 1 deliveries sent (retry cap 3)
  int64 unverified_expires_at = 9;                 // the UnverifiedLinkExp key this link was written with
  string attested_by = 10;                         // bridge operator whose MsgAttestIdentityLink verified it (empty for IBC)
  string attestation_evidence = 11;                // the evidence_uri that operator attested with
}
```

`attested_by` and `attestation_evidence` are set only on VERIFIED links to bridge
peers (Section 3.4.1); they name the operator a false-attestation report goes
against and are cleared when the link returns to UNVERIFIED.

`unverified_expires_at` is what the Phase 3 sweep compares against the queue
key it walks: only the entry the live link was written with may prune it, so a
stale entry left by an earlier link of the same `(local_address, peer_id)` (an
unlink followed by a relink) can never delete the new link early. Unlink also
removes the link's own queue entry.

```protobuf
enum IdentityLinkStatus {
  IDENTITY_LINK_STATUS_UNVERIFIED = 0;
  IDENTITY_LINK_STATUS_VERIFIED = 1;
  IDENTITY_LINK_STATUS_REVOKED = 2;
}
```

### 4.9. PendingIdentityChallenge

Stored on the **receiving chain** during IBC identity verification. The remote user must sign a `MsgConfirmIdentityLink` transaction to prove key ownership before this challenge expires.

```protobuf
message PendingIdentityChallenge {
  string claimed_address = 1;          // Address on this chain being claimed
  string claimant_chain_peer_id = 2;   // Peer ID of the chain making the claim
  string claimant_address = 3;         // Address on the claiming chain
  bytes challenge = 4;                 // Random 32-byte challenge
  int64 received_at = 5;              // Block time when received
  int64 expires_at = 6;               // received_at + challenge_ttl (default: 7 days)
}
```

**Primary key:** `(claimed_address, claimant_chain_peer_id)` — one pending challenge per (address, peer) pair.

### 4.10. ReputationAttestation

Cached cross-chain reputation data (Spark Dream peers only).

```protobuf
message ReputationAttestation {
  string local_address = 1;                        // Local address that holds this attestation
  string peer_id = 2;                              // Source peer chain
  string remote_address = 3;                       // Address on source chain
  uint32 remote_trust_level = 4;                   // Trust level on source chain
  uint32 local_trust_credit = 5;                   // Discounted trust credit (set by receiving chain)
  repeated TagReputation remote_reputations = 6;   // Per-tag reputation scores
  int64 attested_at = 7;
  int64 expires_at = 8;
}

message TagReputation {
  string tag = 1;
  string score = 2;                                // cosmos.Int
}
```

### 4.11. OutboundAttestation

Audit trail for content published to federation peers. OutboundAttestations serve two purposes:

1. **Accountability**: Track which bridge operators published what content to which peers. If a peer complains about receiving spam or fabricated content, the Operations Committee can query outbound attestations to identify the responsible bridge operator and slash them.

2. **Provenance**: For IBC peers, outbound attestations are created automatically when a `ContentPacket` is sent. For bridge peers, bridge operators submit `MsgAttestOutbound` after publishing content to the external protocol. This creates an on-chain record linking local content IDs to outbound federation, enabling audits of bridge operator behavior.

```protobuf
message OutboundAttestation {
  uint64 id = 1;
  string peer_id = 2;
  string content_type = 3;
  string local_content_id = 4;                     // ID in the source content module
  string creator = 5;                              // Local creator address
  string submitted_by = 6;                         // Bridge operator (empty for IBC)
  int64 published_at = 7;
}
```

### 4.12. Params

```protobuf
message Params {
  // Bridge operator economics moved to x/service (Phase 1 migration). Fields
  // 1 (min_bridge_stake), 3 (bridge_revocation_cooldown), and 4
  // (bridge_unbonding_period) are reserved in the proto. Bond minimums,
  // revocation lifecycle, and unbonding period are now configured per
  // service_type on the x/service ServiceTypeConfig — federation seeds
  // configs for "federation-bridge-activitypub", "federation-bridge-atproto",
  // "federation-bridge-nostr", and "federation-bridge-lens".
  // max_bridges_per_peer is a kill-switch (Decision 6). Default 1000 leaves it
  // effectively no-op. Gov can dial it down without a chain upgrade if abuse
  // emerges. NOT a normal policy lever — real participation gating is
  // service.MinBond + content-hash dedup + per-peer rate limits.
  uint64 max_bridges_per_peer = 1;

  // Content types
  repeated string known_content_types = 2;         // Registry of valid content type strings (governance-managed)

  // Content federation
  uint64 max_inbound_per_block = 3;                // Global rate limit across all peers
  uint64 max_outbound_per_block = 19;              // Global outbound rate limit across all peers
  uint64 max_content_body_size = 4;                // Max bytes for FederatedContent.body
  uint64 max_content_uri_size = 5;                 // Max bytes for FederatedContent.content_uri
  uint64 max_protocol_metadata_size = 6;           // Max bytes for FederatedContent.protocol_metadata
  google.protobuf.Duration content_ttl = 7;       // How long to retain federated content

  // Reputation
  google.protobuf.Duration attestation_ttl = 8;   // How long reputation attestations are valid
  uint32 global_max_trust_credit = 9;             // Absolute cap on trust credit from any peer
                                                   // [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"]

  // Identity
  uint32 max_identity_links_per_user = 11;         // Max identity links per local address across all peers
  google.protobuf.Duration unverified_link_ttl = 12; // How long unverified identity links survive before pruning
  google.protobuf.Duration challenge_ttl = 13;     // How long pending identity challenges survive (default: 7 days)

  // Bridge monitoring
  uint64 bridge_inactivity_threshold = 14;         // Epochs without submissions before warning event

  // IBC
  string ibc_port = 15;                            // IBC port ID (default: "federation")
  string ibc_channel_version = 16;                 // Channel version string
  google.protobuf.Duration ibc_packet_timeout = 17; // Timeout for outbound IBC packets

  // Rate limiting
  uint64 max_prune_per_block = 18;                   // Bounds per-block EndBlocker cleanup work
  google.protobuf.Duration rate_limit_window = 20;   // Sliding window duration for per-peer rate limits (default: 24h)

  // Verification (sentinel-style)
  uint32 min_verifier_trust_level = 21;              // Min trust level to become verifier (default: ESTABLISHED = 2)
  string min_verifier_bond = 22;                     // Min DREAM bond [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
  string verifier_recovery_threshold = 23;           // Bond below this = DEMOTED [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
  string verifier_slash_amount = 24;                 // DREAM slashed per overturned verification [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
  google.protobuf.Duration verification_window = 25; // Time for verifier to check content after submission
  google.protobuf.Duration challenge_window = 26;    // Time to challenge a VERIFIED item
  // Bare-Int amount in the chain's bond denom (resolved at runtime
  // from x/identity). The msg server wraps it into sdk.Coin at the
  // point of use. The `_amount` suffix distinguishes it from a
  // sdk.Coin proto.
  string challenge_fee_amount = 27;                  // [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
  google.protobuf.Duration challenge_jury_deadline = 28; // Max time for jury to render verdict
  google.protobuf.Duration verifier_demotion_cooldown = 29; // Cooldown before re-bonding after demotion
  google.protobuf.Duration verifier_overturn_base_cooldown = 30; // Base cooldown after overturn (escalates 2x)
  uint32 upheld_to_reset_overturns = 31;             // Consecutive upheld verifications to reset overturn counter
  // Bridge operator compensation (§3.9.9). Federation draws one capped daily
  // claim on the community pool and pays operators from it.
  string operator_reward_inflation_share = 32;       // Share of the pool's inflation income drawn per UTC day [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"]
  string max_operator_reward_pool = 33;              // Pool cap; excess burned at the ratio below [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
  string operator_reward_pool_overflow_burn_ratio = 34; // [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"]
  uint64 operator_reward_epoch_blocks = 35;          // Distribution cadence
  uint32 min_epoch_verified_submissions = 36;        // Verified items needed in an epoch to earn
  string max_unverified_rate = 37;                   // Ceiling on epoch_unverified / epoch_submitted [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"]

  // Anonymous challenge resolution
  uint32 arbiter_quorum = 38;                        // Matching hashes needed for auto-resolution
  google.protobuf.Duration arbiter_resolution_window = 39; // Time for anonymous arbiters to submit hashes
  google.protobuf.Duration arbiter_escalation_window = 40; // Time to escalate auto-resolution to jury
  // Bare-Int amount in the chain's bond denom (same convention as
  // challenge_fee_amount above).
  string escalation_fee_amount = 40;                 // [(gogoproto.customtype) = "cosmossdk.io/math.Int"]
  google.protobuf.Duration challenge_cooldown = 41;  // Min time between challenges on the same content after a rejected challenge

  // Verifier unbond cooldown — period the verifier bond stays locked and
  // slashable after MsgUnbondRole. Propagated to x/rep BondedRoleConfig via
  // SyncVerifierBondedRoleConfig. Mirrors the bridge-operator unbonding
  // period now hosted on x/service. Default 14 days.
  google.protobuf.Duration verifier_unbond_cooldown = 42;

  // Idle-bond limits for the verifier role, projected into x/rep's
  // BondedRoleConfig (x-rep-spec.md "Idle-bond limits").
  string max_verifier_bond = 43;                 // math.Int string; "" or "0" = no cap (default 2,500 DREAM)
  uint64 verifier_inactivity_unbond_epochs = 44; // x/rep epochs; 0 = never (default 30)

  // Per-operator SPARK reward ceiling per distribution (bond-denom micro-units),
  // applied across all of an operator's bridge bindings. "0" = no cap. Governance only.
  string max_operator_reward_per_epoch = 45;     // [(gogoproto.customtype) = "cosmossdk.io/math.Int"]

  // Pruning
  uint64 max_prune_per_block = 21;                 // Max items pruned per EndBlocker invocation
}
```

### 4.13. FederationOperationalParams

Subset of `Params` updateable by Operations Committee without governance proposal.

```protobuf
message FederationOperationalParams {
  uint64 max_inbound_per_block = 1;
  uint64 max_outbound_per_block = 2;
  uint64 max_content_body_size = 3;
  uint64 max_content_uri_size = 4;
  uint64 max_protocol_metadata_size = 5;
  google.protobuf.Duration content_ttl = 6;
  google.protobuf.Duration attestation_ttl = 7;
  uint32 global_max_trust_credit = 8;
  uint64 bridge_inactivity_threshold = 10;
  uint64 max_prune_per_block = 11;
}
```

Governance-only fields: `max_bridges_per_peer`, `known_content_types`, `max_identity_links_per_user`, `unverified_link_ttl`, `challenge_ttl`, `rate_limit_window`, `min_verifier_trust_level`, `min_verifier_bond`, `verifier_recovery_threshold`, `verifier_slash_amount`, `verification_window`, `challenge_window`, `challenge_fee_amount`, `challenge_jury_deadline`, `verifier_demotion_cooldown`, `verifier_overturn_base_cooldown`, `verifier_unbond_cooldown`, `max_verifier_bond`, `verifier_inactivity_unbond_epochs`, `upheld_to_reset_overturns`, `operator_reward_inflation_share`, `max_operator_reward_pool`, `operator_reward_pool_overflow_burn_ratio`, `operator_reward_epoch_blocks`, `max_operator_reward_per_epoch`, `min_epoch_verified_submissions`, `max_unverified_rate`, `arbiter_quorum`, `arbiter_resolution_window`, `arbiter_escalation_window`, `escalation_fee_amount`, `challenge_cooldown`, `ibc_port`, `ibc_channel_version`, `ibc_packet_timeout`.

> Bridge bond minimums, revocation cooldown, and unbonding period are no longer federation params — they live on `service.ServiceTypeConfig` and are tunable per protocol via gov on `x/service`, not on `x/federation`.

**Validation ranges** (enforced on both `MsgUpdateParams` and `MsgUpdateOperationalParams` — `Params.Validate` holds the table, and the operational path validates the merged params). Every row is enforced. The size / per-block / prune / `arbiter_quorum` / `global_max_trust_credit` / `min_verifier_trust_level` rows, all ceilings and both bounds of the DREAM rows hold on every build. The **floors** of the duration rows (including `content_ttl` / `attestation_ttl`), of the SPARK fees and of `bridge_inactivity_threshold` are build-tagged (`ParamFloors` in `x/federation/types/params.go`, selected by `activeParamFloors` in `genesis_vals_*.go`): mainnet and testnet enforce exactly the table below (`SpecParamFloors`); devnet enforces its own lower floors (`DevnetParamFloors`: retention 1 h, `challenge_ttl` / `rate_limit_window` / `verification_window` / arbiter windows / `verifier_demotion_cooldown` 15 min, `challenge_window` / `challenge_jury_deadline` 1 h, `verifier_overturn_base_cooldown` / `challenge_cooldown` 5 min, challenge fee 10 SPARK, escalation fee 5 SPARK, inactivity 10), because its genesis deliberately runs hour-scale windows and a 10 SPARK escalation fee; the untagged test build enforces none beyond positivity (retention 1 s), so the e2e suites keep second-scale windows, 1 SPARK fees and an inactivity threshold of 1. `TestParamsValidate_NetworkFloors` checks every network genesis against its own floors.

| Field | Min | Max | Rationale |
|-------|-----|-----|-----------|
| `max_inbound_per_block` | 1 | 10000 | Prevent disabling rate limits or absurd values |
| `max_outbound_per_block` | 1 | 10000 | Prevent outbound flooding of IBC channels |
| `max_content_body_size` | 256 | 65536 | Meaningful preview without state bloat |
| `max_content_uri_size` | 64 | 2048 | Standard URL length bounds |
| `max_protocol_metadata_size` | 0 | 8192 | Allow disabling (0) up to reasonable JSON |
| `challenge_ttl` | 1 day | 30 days | Window for remote user to confirm identity |
| `content_ttl` | 1 day | 365 days | Prevent indefinite retention or instant pruning |
| `attestation_ttl` | 1 day | 365 days | Same rationale |
| `global_max_trust_credit` | 0 | 4 | Cannot exceed max trust level (CORE = 4) |
| `bridge_inactivity_threshold` | 10 | 10000 | Reasonable monitoring window |
| `max_prune_per_block` | 10 | 1000 | Bound EndBlocker gas without stalling cleanup |
| `rate_limit_window` | 1 hour | 7 days | Sliding window size for per-peer rate limits |
| `min_verifier_trust_level` | 1 (PROVISIONAL) | 4 (CORE) | Must have some community standing |
| `min_verifier_bond` | 100 DREAM | 10000 DREAM | Meaningful accountability without being prohibitive |
| `verifier_recovery_threshold` | 50 DREAM | `min_verifier_bond` | Must be less than min bond |
| `verifier_slash_amount` | 10 DREAM | 1000 DREAM | Per-overturn penalty |
| `verification_window` | 1 hour | 7 days | Time for verifier to check submitted content |
| `challenge_window` | 1 day | 30 days | Time to challenge verified content |
| `challenge_fee_amount` | 50 SPARK | 5000 SPARK | Must deter frivolous challenges |
| `challenge_jury_deadline` | 3 days | 30 days | Jury must have reasonable time |
| `verifier_demotion_cooldown` | 1 day | 30 days | Prevents accuracy-reset attacks |
| `verifier_unbond_cooldown` | 0 | 90 days | Period verifier bond stays locked and slashable after MsgUnbondRole; 0 = legacy instant-unbond path |
| `max_verifier_bond` | `min_verifier_bond` (or 0 = no cap) | none | Most DREAM one verifier may keep bonded; x/rep queues any excess for unbonding |
| `verifier_inactivity_unbond_epochs` | 0 (= never) | 3,650 | Consecutive x/rep epochs without a verification, while other verifiers verify, before the uncommitted bond is queued for unbonding |
| `verifier_overturn_base_cooldown` | 1 hour | 7 days | Base cooldown, escalates 2x per consecutive overturn |
| `min_verifier_accuracy` | 0.5 | 0.95 | Cannot be impossible to achieve |
| `operator_reward_inflation_share` | 0 | 1 | A fraction of inflation income; 0 disables automatic funding |
| `max_unverified_rate` | 0 | 1 | A rate |
| `min_epoch_verified_submissions` | 1 | — | Zero would pay an operator who got nothing verified all epoch |
| `verifier_dream_reward` | 1 DREAM | 50 DREAM | Must enable recovery without being excessive |
| `max_verifier_dream_mint_per_epoch` | 10 DREAM | 1000 DREAM | Cap total DREAM inflation from verification |
| `arbiter_quorum` | 2 | 10 | Min 2 for meaningful consensus; higher = harder to game but slower |
| `arbiter_resolution_window` | 1 hour | 7 days, or x/rep's `MaxAnonymousActionWindow` when lower (mainnet 7 d, testnet 1 d, devnet 6 h) | Time for anonymous hash submissions. Arbiter votes are one-per-content anonymous actions against the live member tree, so the round must close before a replaced ZK key activates (`zk_key_activation_delay`); x/rep refuses a delay shorter than this ceiling |
| `arbiter_escalation_window` | 1 hour | 7 days | Time to contest auto-resolution |
| `escalation_fee_amount` | 25 SPARK | 1000 SPARK | Deter frivolous escalation without blocking legitimate disputes |
| `challenge_cooldown` | 1 hour | 30 days | Prevents censorship-by-challenge (repeated challenges keeping content hidden) |

### 4.14. GenesisState

```protobuf
message GenesisState {
  Params params = 1 [(gogoproto.nullable) = false];
  string port_id = 2;
  repeated Peer peers = 3 [(gogoproto.nullable) = false];
  repeated PeerPolicy peer_policies = 4 [(gogoproto.nullable) = false];
  repeated BridgeBinding bridge_bindings = 5 [(gogoproto.nullable) = false];
  repeated FederatedContent federated_content = 6 [(gogoproto.nullable) = false];
  repeated IdentityLink identity_links = 7 [(gogoproto.nullable) = false];
  repeated ReputationAttestation reputation_attestations = 8 [(gogoproto.nullable) = false];
  repeated OutboundAttestation outbound_attestations = 9 [(gogoproto.nullable) = false];
  // Field 10 previously held FederationVerifier records; replaced by x/rep
  // BondedRole(ROLE_TYPE_FEDERATION_VERIFIER). Per-module counters live in
  // verifier_activities, which reuses the freed tag rather than reserving it.
  repeated VerifierActivity verifier_activities = 10 [(gogoproto.nullable) = false];
  repeated VerificationRecord verification_records = 11 [(gogoproto.nullable) = false];
  uint64 next_content_id = 12;
  uint64 next_outbound_attestation_id = 13;
  repeated OperatorRewardDayFunding operator_reward_day_funding_list = 14 [(gogoproto.nullable) = false];
  // ... fields 15-25: verification-lifecycle queues, escalations, arbiter
  // data, pending identity challenges, peer removal queue (see below)
  repeated AttesterRevocation attester_revocation_queue = 26 [(gogoproto.nullable) = false];
}

message AttesterRevocation {
  string operator = 1;
  string peer_id = 2;
}

message OperatorRewardDayFunding {
  uint64 day = 1;
  string amount_funded = 2 [(gogoproto.customtype) = "cosmossdk.io/math.Int", (gogoproto.nullable) = false];
}
```

`operator_reward_day_funding_list` carries the per-UTC-day community-pool draw
ledger for the bridge-operator reward pool (§3.9.9). It has to survive an
export/import: the daily allowance lives only in module state, so dropping it
hands the chain a fresh allowance and lets a mid-day restart take the same
day's draw twice. x/rep ledgers its `role_reward_day_funding_list` for the same
reason.

**Default genesis**: Empty peer list, no bridge bindings, no content. Only `params` and `port_id` are populated with defaults from Section 13.

**Genesis init order dependency**: `x/service` must run InitGenesis **before** `x/federation`. Bridge bindings reference `service.Operator` records keyed by `(address, service_type)` that must already exist in service state. The ServiceTypeConfigs for `federation-bridge-activitypub`, `federation-bridge-atproto`, `federation-bridge-nostr`, and `federation-bridge-lens` are seeded in x/service's genesis (NOT federation's), even though they conceptually belong to the federation use case — federation does not own ServiceTypeConfigs.

**Genesis validation** (`GenesisState.Validate`, `x/federation/types/genesis_validate.go`). InitGenesis `Set`s every list, so anything it would silently collapse, or could never settle, is rejected up front:
- **Uniqueness** per collection: peers, peer policies, bridge bindings `(address, peer_id)`, content ids, identity links `(local_address, peer_id)`, reputation attestations `(local_address, peer_id)`, outbound attestation ids, pending identity challenges, verification records, escalated challenges, arbiter submissions `(content_id, submitter_key)`, arbiter hash counts, peer removal entries
- **References**: every `peer_id` in policies, bindings, content, links, reputation attestations, outbound attestations, pending identity challenges and the peer removal queue names a peer in `peers`
- **Sequences**: `next_content_id` > the highest content id, `next_outbound_attestation_id` > the highest outbound attestation id, `next_arbiter_anon_submission_id` > the highest `anon:N` submission key
- **Enums and shapes**: peer type/status, content status, link status and pending verdict are known values; a content hash is empty or 32 bytes; escrowed challenge and escalation fees are non-negative
- **Disputes in flight**: CHALLENGED / DISPUTED content has a verification record; a stashed verdict has its `arbiter_escalation_queue` entry at the record's `arbiter_escalation_deadline`; an escalated challenge has its jury-deadline queue entry; each arbiter hash count equals the number of submissions carrying that hash, and every submitted hash has a count
- At most one VERIFIED link per `(peer_id, remote_identity)` (unverified claims may share one, Section 3.4); `attested_by` only on VERIFIED links
- Attester revocation entries name an operator and a peer, without duplicates
- No duplicate `day` in `operator_reward_day_funding_list`, and every `amount_funded` must be non-negative — a duplicate collapses silently on import, under-reporting the day's draw and handing back part of an allowance already spent
- Verification records may outlive their content (Phase 1 prunes content, not records), so a record without content is valid. Bindings are checked against x/service by the `orphan-bindings` invariant (Section 14), not by genesis validation, which cannot see x/service state.

**Reverse-index rebuild**: federation's InitGenesis rebuilds the derived indexes from the primary records — they are not exported:
- `BridgesByPeer` and `BindingsByOperator` from `bridge_bindings` (the service_type comes from the peer's type). The x/service hooks find an operator's bindings only through `BindingsByOperator`; without the rebuild a slashed operator's bindings would never be suspended after an import.
- `IdentityClaimsByRemote` (every link), `IdentityLinksByRemote` (VERIFIED links only), `IdentityLinksByAttester` (VERIFIED links with `attested_by`), `IdentityLinkCount` (re-counted, so `max_identity_links_per_user` survives; written only for members holding a link, and the live unlink and expiry paths remove a count that reaches zero rather than storing 0) and, for UNVERIFIED links, `UnverifiedLinkExp` (keyed by the link's stored `unverified_expires_at`) from `identity_links`.
- `RepAttestationsByPeer` from `reputation_attestations`, and `PendingChallengeReports` from the verification records whose `pending_challenge_report` is set.
- `PendingIdChallengeExp`, `PendingIdChallengesByPeer` and `PendingIdChallengeCount` from `pending_identity_challenges`.

**Not carried**: the sliding-window and per-block rate counters (`InboundRateLimits`, `OutboundRateLimits`, `InboundPerBlock`, `OutboundPerBlock`, all under `fed/rate/`) restart empty after an import: at worst a peer gets one fresh window on the restart. The per-source verification counters (`VerifierEpochSourceCount`, Section 6.22 step 8) are per-epoch counters and restart empty too: at worst a verifier is credited once more per source in the epoch the restart falls in.

**Also exported**: `pending_identity_challenges` (field 24; challenges awaiting the local owner's confirmation), `peer_removal_queue` (field 25, `PeerRemovalEntry{peer_id, state}`; a peer mid-removal resumes its Phase 9 cleanup instead of staying REMOVED with its data forever) and `attester_revocation_queue` (field 26; a slashed operator's attested links still being returned to UNVERIFIED by Phase 3b).

---

## 5. Storage Schema

| Collection | Key | Value | Purpose |
|------------|-----|-------|---------|
| `Peers` | `peer_id` | `Peer` | Peer registry (includes optional `controller_group`) |
| `PeerPolicies` | `peer_id` | `PeerPolicy` | Per-peer policies |
| `BridgeBindings` | `(address, peer_id)` | `BridgeBinding` | Federation-side binding (endpoint, content stats, suspended flag); economic state lives on `service.Operator` |
| `BridgesByPeer` | `(peer_id, address)` | — | Index: bindings serving a peer |
| `BindingsByOperator` | `(service_type, address, peer_id)` | — | Reverse index used by hook handlers to enumerate all bindings an operator holds under a service_type in O(N) without scanning `BridgesByPeer`. Multi-valued by design (Decision 1a: one operator may hold multiple peer bindings under one service_type sharing one bond) |
| `Content` | `id` (auto-increment) | `FederatedContent` | Inbound content |
| `ContentByPeer` | `(peer_id, id)` | — | Index: content from a peer |
| `ContentByType` | `(content_type, id)` | — | Index: content by type |
| `ContentByCreator` | `(creator_identity, id)` | — | Index: content by remote creator (for moderation/search) |
| `ContentByHash` | `content_hash` | `id` | Index: deduplication lookup by content hash |
| `ContentExpiration` | `(expires_at, id)` | — | Sorted index for efficient TTL pruning |
| `PendingIdChallenges` | `(claimed_address, peer_id)` | `PendingIdentityChallenge` | IBC identity verification challenges |
| `PendingIdChallengeExp` | `(expires_at, claimed_address, peer_id)` | — | Expiry queue the Phase 4 sweep range-walks |
| `PendingIdChallengesByPeer` | `(peer_id, claimed_address)` | — | Per-peer index for peer-removal cleanup |
| `PendingIdChallengeCount` | `peer_id` | `uint64` | Per-peer count enforcing `MaxPendingChallengesPerPeer` (10,000) |
| `IdentityLinks` | `(local_address, peer_id)` | `IdentityLink` | Identity mappings |
| `IdentityLinksByRemote` | `(peer_id, remote_identity)` | `local_address` | Reverse lookup of the VERIFIED link (unique constraint) |
| `IdentityClaimsByRemote` | `(peer_id, remote_identity, local_address)` | — | Every link, verified or not; several unverified claims may share a remote identity (§3.4). Peer-removal cleanup walks it |
| `IdentityLinksByAttester` | `(operator, peer_id, local_address)` | — | VERIFIED links each bridge operator attested (§3.4.1); rebuilt at InitGenesis |
| `AttesterRevocations` | `(operator, peer_id)` | — | Slashed operators whose attested links Phase 3b is returning to UNVERIFIED; exported in genesis |
| `IdentityLinkCount` | `local_address` | `uint32` | Per-user link count for cap enforcement |
| `UnverifiedLinkExp` | `(expires_at, local_address, peer_id)` | — | Sorted index for unverified link pruning |
| `RepAttestations` | `(local_address, peer_id)` | `ReputationAttestation` | Cached reputation |
| `AttestationExp` | `(expires_at, local_address, peer_id)` | — | Sorted index for attestation pruning |
| `RepAttestationsByPeer` | `(peer_id, local_address)` | — | Per-peer index for peer-removal cleanup |
| `OutboundAttestations` | `id` (auto-increment) | `OutboundAttestation` | Outbound audit trail |
| `VerifierActivity` | `address` | `VerifierActivity` | Federation-specific per-verifier counters. Generic bond state lives in x/rep as `BondedRoles[(ROLE_TYPE_FEDERATION_VERIFIER, address)]`. |
| `VerificationRecords` | `content_id` | `VerificationRecord` | Verification records (one per content item) |
| `OperatorRewardDayFunding` | `utc_day` | `math.Int` string | Ledgers the community-pool draw for the bridge-operator reward pool, so the daily allowance survives restarts and cannot be re-drawn within one day (§3.9.9) |
| `VerificationWindow` | `(expires_at, content_id)` | — | Sorted index for verification window expiry |
| `ChallengeWindow` | `(challenge_window_ends, content_id)` | — | Sorted index for challenge window expiry |
| `ArbiterSubmissions` | `(content_id, submitter_key)` | `ArbiterHashSubmission` | Arbiter hash submissions (submitter_key = operator address for identified, nullifier for anonymous) |
| `ArbiterHashCounts` | `(content_id, content_hash)` | `uint32` (count) | Count of matching hashes per content_id (for quorum detection) |
| `ArbiterResolutionQueue` | `(arbiter_resolution_deadline, content_id)` | — | Sorted index for arbiter window expiry |
| `ArbiterEscalationQueue` | `(arbiter_escalation_deadline, content_id)` | — | Sorted index for escalation window expiry |
| `PendingChallengeReports` | `content_id` | — | Records owing an x/service operator report that was refused for now (Phase 8b retries) |
| `SettlementRetryQueue` | `(settlement_retry_at, content_id)` | — | Records whose EndBlocker settlement failed and is retried (Phase 8a); rebuilt from the records at InitGenesis |
| `EscalatedChallenges` | `content_id` | `EscalatedChallenge` | Phase 2 jury lifecycle record (§4.6a); removed once a verdict is applied |
| `EscalatedChallengeDeadline` | `(jury_deadline, content_id)` | — | Sorted index for the jury-deadline sweep |
| `PeerRemovalQueue` | `peer_id` | `PeerRemovalState` | Peers pending data cleanup (with cursor) |
| `InboundRateLimits` | `(peer_id, window_start)` | `uint64` (count) | Sliding window inbound rate limit tracking |
| `OutboundRateLimits` | `(peer_id, window_start)` | `uint64` (count) | Sliding window outbound rate limit tracking |
| `InboundPerBlock` | `block_height` | `uint64` (count) | Global per-BLOCK inbound counter enforcing `max_inbound_per_block`; distinct from the per-peer sliding window above |
| `OutboundPerBlock` | `block_height` | `uint64` (count) | Global per-BLOCK outbound counter enforcing `max_outbound_per_block` |
| `Params` | — | `Params` | Module parameters |
| `Port` | — | `string` | IBC port ID |
| `ContentSeq` | — | `uint64` | Auto-increment counter for FederatedContent |
| `OutboundAttestSeq` | — | `uint64` | Auto-increment counter for OutboundAttestations |
| `ArbiterAnonSubSeq` | — | `uint64` | Auto-increment counter for anonymous arbiter submissions (shield-dispatched path) |

`BridgeUnbondingQueue` was removed in Phase 4 of the migration — x/service owns the unbonding queue via `UnderfundedQueue` and per-`ServiceTypeConfig.unbonding_period_blocks`. Federation reacts via `AfterOperatorRetired`/`AfterOperatorDissolved` hooks.

---

## 6. Messages

### 6.1. RegisterPeer (Commons Council)

Register a new federation peer. Submitted as a Commons Council proposal.

```protobuf
message MsgRegisterPeer {
  string authority = 1;            // Council policy address or governance
  string peer_id = 2;
  string display_name = 3;
  PeerType type = 4;
  string ibc_channel_id = 5;      // Required for Spark Dream peers
  string metadata = 6;
  string controller_group = 7;    // Optional x/commons Group policy address that resolves
                                  // tier-1 reports against this peer's bridge operators.
                                  // Empty → defaults to Operations Committee at
                                  // MsgRegisterBridge time.
  sparkdream.identity.v1.ChainIdentity peer_identity = 8;  // Optional; see Peer.peer_identity
  string ibc_transfer_channel_id = 9; // Optional ICS-20 transfer channel; must be a valid
                                      // channel id. See Peer.ibc_transfer_channel_id.
  string expected_chain_id = 10;      // Required for Spark Dream peers, empty otherwise.
                                      // See Peer.expected_chain_id.
}
```

**Logic:**
1. Verify authority via `commonsKeeper.IsCouncilAuthorized("commons", "operations")` — governance, the Commons Council policy, the Operations Committee policy, or any single Operations Committee member. Registration is cheap on purpose: a PENDING peer can do nothing, so this is closer to tabling a proposal than to granting anything. What a PENDING peer does cost is bounded: `display_name` is at most `MaxPeerDisplayNameSize` (128) bytes and `metadata` at most `MaxPeerMetadataSize` (4096) bytes (compiled caps, checked in `ValidateBasic`, the handler and `GenesisState.Validate`; `ErrInvalidRequest`), and no hot path decodes peer records by walking the registry (see "Channel index" below).
2. Validate peer ID format (lowercase alphanumeric + hyphens + dots, 3-64 chars)
2b. `expected_chain_id` must be a valid CometBFT chain id (non-empty, at most `MaxPeerChainIdSize` = 50 bytes, no whitespace or control characters) for a `PEER_TYPE_SPARK_DREAM` peer and empty for every other type (`ValidateExpectedChainID`; `ErrInvalidRequest`, checked in `ValidateBasic`, the handler and `GenesisState.Validate`). It is the chain the federation channel must lead to; activation verifies it (Section 6.4).
3. Check peer doesn't already exist (or is REMOVED — allow re-registration)
4. If peer is REMOVED, verify it is NOT in `PeerRemovalQueue` — reject with `ErrPeerCleanupInProgress` if cleanup is still running. Re-registration is only allowed after all associated data has been fully cleaned up.
5. If `controller_group` is non-empty, validate it via `commonsKeeper.IsGroupPolicyAddress(controller_group)` — reject garbage addresses up-front rather than silently falling back to OpsComm at bridge-registration time
5a. If `peer_identity` is supplied it must pass `ChainIdentity.Validate()` (`ErrInvalidRequest` otherwise); it is optional because ActivityPub and AT Protocol peers have no chain identity, but a malformed record is rejected rather than stored and served.
5b. If `ibc_channel_id` is non-empty, reject it when another non-REMOVED peer is already bound to it (`ErrInvalidRequest`). If `ibc_transfer_channel_id` is non-empty, it must be a well-formed channel id (`channel-N`), else `ErrInvalidRequest`; it is not checked for uniqueness, since vouchers are keyed per channel and two peers sharing one would only share a metadata entry.
6. Set status to PENDING. **The only transition out of PENDING is `MsgResumePeer`** (Section 6.4) — neither the IBC channel handshake nor a first bridge binding activates a peer.
6b. For a `PEER_TYPE_SPARK_DREAM` peer that supplies both `peer_identity` (with a `bond_denom`) and `ibc_transfer_channel_id`, the bank `DenomMetadata` for the peer's SPARK voucher, `ibc/HASH(transfer/<ibc_transfer_channel_id>/<bond_denom>)`, with symbol `<bond_display_symbol>.ibc` ([x-identity-spec.md §9.2](x-identity-spec.md)), is pre-registered **at activation** (`MsgResumePeer`, §6.4), not here: registration is 1-of-N and verifies nothing, so a display symbol must not be attached to whatever chain sits behind an unverified transfer channel (FED-201). Keyed on the **transfer** channel, never on `ibc_channel_id`: the two channels are opened separately and rarely share a number.
7. Create default PeerPolicy (empty content types, conservative defaults)
8. Emit `peer_registered` event

**Channel index.** Two derived indexes resolve a channel to its peer without reading the registry: `PeerByChannel` (federation channel id → peer id, every non-REMOVED peer) and `ActivePeerChannels` (`(channel id, peer id)` for the federation and transfer channels of every ACTIVE `SPARK_DREAM` peer). Every peer write goes through `SetPeer`, which updates both on registration, status change and removal; `InitGenesis` rebuilds them from `peers` (they are not exported). `OnRecvPacket`, acks and timeouts resolve the peer through `PeerByChannel`, and the app's relay-fee refund (`app/relayrefund`, `IsActivePeerChannel`) reads one prefix of `ActivePeerChannels`, so neither cost grows with the number of peers or their record size. The duplicate-channel check in step 5b uses `PeerByChannel` too, and `GenesisState.Validate` refuses two non-REMOVED peers on one federation channel.

### 6.2. RemovePeer (Governance or Council / Operations Committee policy)

Permanently remove a federation peer. Triggers cleanup of all associated data.

```protobuf
message MsgRemovePeer {
  string authority = 1;            // Council policy address or governance
  string peer_id = 2;
  string reason = 3;
}
```

**Logic:**
1. Verify authority is governance or the Commons Council / Operations Committee **policy** address (`IsCouncilOrCommitteePolicy`) — an executed proposal. A single committee member cannot remove a peer: removal starts the irreversible Phase 9 cleanup.
2. Verify peer exists and is not already REMOVED
3. **Reject an ACTIVE peer that still has bridge bindings** (`ErrPeerHasActiveBridges`). Operators unbond via `service.MsgUnbondOperator` first (the `AfterOperatorRetired` hook prunes their bindings), or the peer is suspended first. A SUSPENDED or PENDING peer is removed whatever bindings it has: none of them can act while the peer is not ACTIVE, and Phase 9 prunes them (see the escape hatch below).
4. Set peer status to REMOVED, set `removed_at` to current block time
5. Add peer to `PeerRemovalQueue` for EndBlocker cleanup
6. Immediately reject all pending inbound content from this peer (any `MsgSubmitFederatedContent` in the same block after removal will fail with `ErrPeerNotActive`)
7. Emit `peer_removed` event

**Cleanup lifecycle** (handled by EndBlocker, see Section 9):
- All FederatedContent for this peer: deleted (pruned from storage and all indexes)
- All IdentityLinks for this peer: deleted from the primary store and the reverse index, with the per-user `IdentityLinkCount` decremented, so a user can link again (including to the same peer id once it is re-registered). Each verified link emits `identity_link_revoked`, which is the audit trail; no REVOKED record is retained.
- All PendingIdentityChallenges from this peer: deleted
- Active disputes on this peer's content: cancelled — escrowed challenge fee refunded to the challenger, an open jury escalation's fee refunded to the escalator, verifier commitment released; `challenge_cancelled_peer_removed` emitted
- All ReputationAttestations for this peer: deleted
- All OutboundAttestations for this peer: deleted
- BridgeBindings for this peer: deleted with their `BridgesByPeer` and `BindingsByOperator` entries. They belong to operators that never unbonded before a suspended peer was removed, or that reached `RETIRED`/`SLASHED` meanwhile. Bond accounting is owned by x/service: an operator keeps its bond and status and unbonds normally; only the federation binding goes.
- PeerPolicy for this peer: deleted
- Peer record itself: deleted only after all associated data is cleaned up

**Stranded-peer escape hatch.** If a peer's operators stop responding (network partition, abandonment) or refuse to unbond, one proposal bundles `MsgSuspendPeer` and `MsgRemovePeer` for the peer (both are on the Commons Council's and the Commons Operations Committee's bootstrap `AllowedMessages` — the committee entries were added for FED-203, and `TestPolicyGatedMessagesAreAllowlisted` in `app/` pins them; suspension alone is also 1-of-N). The suspended peer passes step 3, and Phase 9 prunes the remaining bindings. No operator is slashed or dissolved for it: the bond stays in x/service, where the operator can unbond it, and real misconduct still goes through `MsgReportOperator`. (An earlier draft bundled `MsgReportOperator(..., dissolve=true)`; neither that message nor `MsgResolveReport` has a `dissolve` field, so that recipe could not be built.)

### 6.3. SuspendPeer (Operations Committee member)

Temporarily suspend a peer. Blocks all inbound/outbound federation. Reversible via ResumePeer.

Deliberately 1-of-N, and deliberately *looser* than ResumePeer: a single
member must be able to pull the emergency brake without assembling a quorum.
Hard to start a trust relationship, easy to stop one.

```protobuf
message MsgSuspendPeer {
  string authority = 1;            // Ops Committee member, council policy, or governance
  string peer_id = 2;
  string reason = 3;
}
```

### 6.4. ResumePeer (Operations Committee **vote**)

Move a peer to ACTIVE, from either SUSPENDED (resume) or PENDING (first
activation). This is the only way a peer becomes ACTIVE.

Authorization is stricter here than anywhere else in the peer lifecycle:
`commonsKeeper.IsCouncilOrCommitteePolicy` accepts the gov authority, the
Commons Council policy address, or the Operations Committee policy address —
but **not** an individual committee member. Activation is the trust decision
(a PENDING peer is inert; an ACTIVE one exchanges content and reputation), so
it takes a proposal that has been voted through.

**Channel checks (FED-106, FED-201).** A `PEER_TYPE_SPARK_DREAM` peer's
federation channel must exist on the `federation` port, be OPEN, and its
Tendermint light client (channel → connection → client) must name
`expected_chain_id`; a channel whose chain cannot be resolved is refused
(`ErrPeerChainIdMismatch`). The `ibc_transfer_channel_id`, when set, is held
to the same check on the `transfer` port: it is what the relay-fee refund
trusts and what the voucher metadata is keyed on. The voucher
`DenomMetadata` (§6.1 step 6b) is written here, after both checks pass, and
is idempotent so a SUSPENDED → ACTIVE resume changes nothing.

Authorization here takes **two** grants, not one: this keeper check, and the
target policy's `AllowedMessages` in x/commons. `genesis_bootstrap.go` puts
`MsgResumePeer` on both the Commons Operations Committee and the Commons
Council; dropping it from the committee's list makes activation unexecutable
even though the keeper accepts the committee, because the commons proposal is
rejected before the handler runs.

With committee decision policies at `percentage` 0.5, a single yes vote past
the threshold triggers early acceptance and sets
`execution_time = now + min_execution_period`, so the real cost is three
transactions plus 5 minutes on devnet, 10 on testnet, 24 hours on mainnet —
not the 5-day voting period. See
[x-federation-peer-authorization-plan.md](x-federation-peer-authorization-plan.md).

```protobuf
message MsgResumePeer {
  string authority = 1;            // Committee policy, council policy, or governance
  string peer_id = 2;
}
```

**Channel check and chain pin.** A `SPARK_DREAM` peer with an `ibc_channel_id` is activated only when that channel exists on this chain's `federation` port, is `OPEN` (`ErrInvalidRequest` otherwise), and leads to the chain the peer was registered for: the handler walks channel → first connection hop → client and requires the Tendermint light client's `chain_id` to equal the peer's `expected_chain_id` (`ErrPeerChainIdMismatch`, 2405). A channel whose chain cannot be resolved — no connection hop, a missing connection or client, a non-Tendermint client, or an unwired IBC keeper — is refused with the same error: activation is the trust point, and an unverifiable channel is not trusted. Channel ids are sequential, so a peer registered ahead of its handshake could otherwise be bound to whatever channel someone else opens next; with the pin, the attacker's channel fails the vote. `peer_resumed` carries `counterparty_chain_id`, the verified chain id. `ChainIdentity` deliberately holds no chain id (x/identity is genesis-only), which is why the pin lives on `Peer`. A wrong pin on a PENDING or SUSPENDED peer is corrected with `MsgUpdatePeerInfo` (Section 6.5a); on an ACTIVE peer it cannot change.

### 6.5. UpdatePeerPolicy (Operations Committee or Commons Council)

Update federation policies for a specific peer. Day-to-day operational tuning, normally by the Operations Committee. The Commons Council also carries it in its genesis `AllowedMessages`, so a council that registers and activates a peer can give it a working policy itself (a new peer's default policy is empty and federates nothing), including while the Operations Committee is still unstarted.

```protobuf
message MsgUpdatePeerPolicy {
  string authority = 1;            // Operations Committee member, Commons Council policy, or governance
  string peer_id = 2;
  PeerPolicy policy = 3;
}
```

**Authorization:** `isCouncilAuthorized(ctx, addr, "commons", "operations")`

**Validation:**
0. The peer must exist and must not be REMOVED (`ErrPeerNotActive`): the removal cleanup deletes a peer's policy once, so a policy written during cleanup would outlive the peer. PENDING and SUSPENDED peers can still be configured
1. Verify all entries in `outbound_content_types` and `inbound_content_types` are present in `params.known_content_types` — reject with `ErrUnknownContentType` if any are not recognized
2. Reject policies that include `"reveal_proposal"` or `"reveal_tranche"` in either content type list (see Section 15.7)
3. If peer type is anything other than SPARK_DREAM (ACTIVITYPUB, ATPROTO, NOSTR, or LENS), reject if `allow_reputation_queries` or `accept_reputation_attestations` is true — reputation bridging is only supported for Spark Dream peers (reject with `ErrPeerTypeMismatch`)
4. `content_hosts`: ActivityPub peers only, at most 8, lowercase hostnames, no duplicates (see Section 4.2)
5. **Author curation** (see Section 4.2): `allowed_identities` has at most 256 entries, each `"*"` or a recognizable author identity (`ErrInvalidAllowedIdentity`). `curation` is refused on SPARK_DREAM peers (`ErrPeerTypeMismatch`) and must name an existing ACTIVE collection (`ErrCurationUnavailable`) so a mistyped id cannot silently admit nobody

### 6.5a. UpdatePeerInfo (Operations Committee or Commons Council)

Correct a peer's descriptive fields. Authorized like `UpdatePeerPolicy` (governance, Commons Council, or Operations Committee).

```protobuf
message MsgUpdatePeerInfo {
  string authority = 1;
  string peer_id = 2;
  string display_name = 3;   // replaces peer.display_name
  string metadata = 4;       // replaces peer.metadata; resend the current value to keep it
  string expected_chain_id = 5; // non-empty replaces peer.expected_chain_id (Spark Dream
                                // peers that are not ACTIVE only); empty keeps it
}
```

**Logic:**
1. Verify authority.
2. Verify peer exists and is not REMOVED.
2b. If `expected_chain_id` is non-empty: the peer must be `PEER_TYPE_SPARK_DREAM` and not ACTIVE, and the value must be a valid chain id (`ErrInvalidRequest` otherwise); then it replaces `peer.expected_chain_id`. The pin is what `MsgResumePeer` verified the channel against, so moving it on an ACTIVE peer would re-trust the channel without a vote: suspend first, correct, then re-activate (which re-verifies). Empty leaves the pin unchanged.
3. Set `peer.display_name` and `peer.metadata`, capped like `RegisterPeer` (128 / 4096 bytes; `ValidateBasic` and handler).
4. Emit `peer_info_updated` (`peer_id`, `display_name`, `updated_by`).

`id`, `type` and the IBC channels are the peer's identity and cannot change; correcting those still means removing and re-registering the peer.

### 6.6. RegisterBridge (Bridge Operator — Self)

Register a `BridgeBinding` between an operator and a peer, and (on first registration for the operator under this protocol) escrow the operator's SPARK bond into x/service. Operator-signed.

```protobuf
message MsgRegisterBridge {
  string operator = 1;             // Operator address (signer)
  string peer_id = 2;
  string protocol = 3;             // "activitypub", "atproto", "nostr", or "lens"
  string endpoint = 4;
  cosmos.base.v1beta1.Coin stake = 5; // SPARK to escrow into x/service. Must be ≥
                                      // ServiceTypeConfig.min_bond on first registration;
                                      // added as a top-up on re-registration under an
                                      // existing operator.
}
```

**Logic.** Step ordering is load-bearing: any call into x/service that can fire a hook back into federation must happen **after** the new `BridgeBinding` and its reverse-index entry are written, otherwise the hook handler iterates `BindingsByOperator` and silently misses the in-flight binding.

1. Load peer; verify type is ACTIVITYPUB, ATPROTO, NOSTR, or LENS (SPARK_DREAM peers federate via IBC, not bridges).
2. **Require `peer.status == ACTIVE`**, else `ErrPeerNotActive`. A bridge binds to a peer governance has already approved; it does not confer approval. Checked after the type check in step 1, so an IBC peer still fails on type — the more specific error.
2b. **Require the operator to be an active x/rep member**, else `ErrOperatorNotMember` (Section 14, "Operator-verifier role overlap").
3. Check `bridges_count_for_peer < max_bridges_per_peer` (kill-switch).
4. Reject if a `BridgeBinding` already exists for `(operator, peer_id)`.
5. Map `peer.type` → `service_type`: `PEER_TYPE_ACTIVITYPUB` → `federation-bridge-activitypub`, `PEER_TYPE_ATPROTO` → `federation-bridge-atproto`, `PEER_TYPE_NOSTR` → `federation-bridge-nostr`, `PEER_TYPE_LENS` → `federation-bridge-lens`.
6. Resolve controller: `peer.controller_group` if non-empty (re-validated via `commonsKeeper.IsGroupPolicyAddress`), else Operations Committee policy address via `commonsKeeper.GetCouncilPolicyAddress("commons", "operations")`. The resolved address is captured on the resulting `service.Operator`.
7. Look up `service.Operator` for `(msg.operator, service_type)`:
   - **Exists** (Decision 1a re-registration for another peer): verify `existing.controller == resolved_controller`. Mismatch is `ErrControllerMismatch` with the message "use a different address for the new peer, or transfer the existing Operator's controller via `service.MsgOpenControllerTransferCase`." The operator must be ACTIVE or UNDERFUNDED (`ErrBindingNotActive` for UNBONDING or terminal); an UNDERFUNDED operator's new binding is written **suspended**, like its other bindings, so a slashed operator cannot dodge its suspension by binding a fresh peer — `AfterOperatorReFunded` clears it once the bond is back (e.g. via the top-up in step 9). Defer top-up to step 9.
   - **New**: call `serviceKeeper.RegisterOperator(ctx, operator, service_type, controller, stake, metadata, ServiceSourceNormal)`. x/service validates `stake >= min_bond` from the ServiceTypeConfig, escrows the bond, creates the `service.Operator`, and does **not** fire hooks. Skip step 9.
8. Write `BridgeBinding`, `BridgesByPeer`, and `BindingsByOperator(service_type, operator, peer_id)`. After this point, any hook firing on the operator sees the new binding.
9. **Exists branch only, when `stake.Amount > 0`**: call `serviceKeeper.TopUpBond(ctx, operator, service_type, stake)`. If the operator was UNDERFUNDED, this fires `AfterOperatorReFunded` synchronously; the hook iterates `BindingsByOperator` and correctly includes the binding written in step 8.
10. Emit `bridge_registered` event.

If any service call fails (`min_bond` violation, controller mismatch, service_type disabled), federation aborts the whole tx cleanly. The atomic-tx guarantee rolls back any partial writes from earlier steps.

**Standalone mode**: in unit-test environments where the service keeper is not wired, federation falls back to writing the `BridgeBinding` without a bond. This path is for testing only and is not reachable in a production binary.

### 6.7. UpdateBridge (Operations Committee)

Update a bridge binding's endpoint. Avoids the need to unbond and re-register for routine infrastructure changes.

```protobuf
message MsgUpdateBridge {
  string authority = 1;            // Operations Committee member
  string operator = 2;             // Bridge operator address
  string peer_id = 3;
  string endpoint = 4;             // New endpoint URL (empty string = no change)
}
```

**Logic:**
1. Verify authority is Operations Committee.
2. Verify binding exists for `(operator, peer_id)`.
3. Query `serviceKeeper.GetOperator(operator, service_type)`. Reject if status is `SLASHED` or the operator is gone (`RETIRED`/archived) — bindings are being cleaned up by hooks anyway. Allow `ACTIVE`, `UNDERFUNDED`, and `UNBONDING` (UNBONDING operators may need to redirect traffic to a successor during wind-down).
4. Update non-empty fields on the `BridgeBinding` record.
5. Emit `bridge_updated` event.

### 6.8. Bridge lifecycle — removed messages

> **Phase 4 federation→service migration.** The following messages were deleted from federation. The replacement path is in x/service:
>
> - `MsgUnbondBridge` → `service.MsgUnbondOperator` (operator-signed). Sets the operator to UNBONDING for the per-`ServiceTypeConfig.unbonding_period_blocks` window; bond stays slashable; federation reacts via `AfterOperatorRetired` at unbond completion (binding is pruned).
> - `MsgTopUpBridgeStake` → `service.MsgTopUpBond` (operator-signed). If the operator was UNDERFUNDED, fires `AfterOperatorReFunded` and federation clears the `suspended` flag on all of that operator's bindings under the service_type.
> - `MsgSlashBridge` → `service.MsgReportOperator` filed by any qualifying reporter (or by federation itself via `OpenSystemReport` on challenge-upheld quorum, see §6.24 / Section 10.4) → controller `MsgResolveReport` resolves with the chosen tier-1 slash within `unilateral_slash_cap_bps`. Larger slashes escalate to a jury via `MsgResolveReportByJury`.
> - `MsgRevokeBridge` → covered by `AfterOperatorDissolved` when a controller or jury verdict resolves with `dissolve=true`. Federation prunes the binding, decrements the peer's bridge count, and clears in-flight content state.
>
> Operator-facing CLI now mixes `tx federation register-bridge` and `tx federation update-bridge` with `tx service unbond-operator`, `tx service top-up-bond`, `tx service report-operator`, etc. The asymmetry is intentional: economic actions (bond changes, exit, slashing) are owned by x/service; only register and endpoint-update need federation orchestration.

### 6.12. LinkIdentity (User)

Link local identity to a remote identity on a federation peer.

```protobuf
message MsgLinkIdentity {
  string creator = 1;             // Local address
  string peer_id = 2;
  string remote_identity = 3;     // Address, actor URI, or DID
}
```

**Logic:**
1. Verify peer exists and is ACTIVE
2. Verify no existing link for `(creator, peer_id)` — reject with `ErrIdentityLinkExists`
3. Verify `(peer_id, remote_identity)` is not **verified** to any local address — reject with `ErrRemoteIdentityAlreadyClaimed`. Other members' unverified claims do not block this one (Section 3.4).
4. Verify creator has not exceeded `max_identity_links_per_user` — reject with `ErrMaxIdentityLinksExceeded`
5. Create IdentityLink with status UNVERIFIED, `linked_at` = current block time
6. Add to `UnverifiedLinkExpirationQueue` with expiry = `linked_at + unverified_link_ttl`
7. Increment `IdentityLinkCount` for creator; index the claim in `IdentityClaimsByRemote` (not the verified reverse index)
8. For Spark Dream peers: send the verification packet (challenge-response, see Section 8.3). A send failure fails the tx: a link whose challenge never left would sit UNVERIFIED with no timeout to retry it.
9. For bridge peers: nothing is sent; the link stays UNVERIFIED until a bridge operator attests it (Section 6.14a)
10. Emit `identity_linked` event (for a bridge peer with a `link_proof` attribute: the proof string of Section 3.4.1)

### 6.13. UnlinkIdentity (User)

Remove an identity link.

```protobuf
message MsgUnlinkIdentity {
  string creator = 1;
  string peer_id = 2;
}
```

**Logic:**
1. Verify link exists for `(creator, peer_id)`
2. Remove from `IdentityLinks`, `IdentityClaimsByRemote`, `IdentityLinksByRemote` (only when it names this address), `IdentityLinksByAttester` (if attested) and any expiration queue entry
3. Decrement `IdentityLinkCount` for creator
4. Emit `identity_unlinked` event

### 6.14. ConfirmIdentityLink (User on Remote Chain)

Confirm a pending identity challenge on this chain. Called by the user whose address was claimed in an `IdentityVerificationPacket` from another chain. The transaction signature proves key ownership. See Section 8.3 for the full protocol flow.

```protobuf
message MsgConfirmIdentityLink {
  string creator = 1;             // Must be the claimed_address (signer proves key ownership)
  string claimant_chain_peer_id = 2; // Peer ID of the chain that sent the challenge
}
```

**Logic:**
1. Look up `PendingIdentityChallenge` for `(creator, claimant_chain_peer_id)` — reject with `ErrNoPendingChallenge` if not found
2. Verify challenge has not expired — reject with `ErrChallengeExpired` if past `expires_at`
3. Send `IdentityVerificationConfirmPacket` via IBC to the claimant chain (see Section 8.3)
4. Delete the `PendingIdentityChallenge`
5. Emit `identity_challenge_confirmed` event

### 6.14a. AttestIdentityLink (Bridge Operator)

Verify a member's UNVERIFIED link to a bridge peer (Section 3.4.1). Not session-delegable.

```protobuf
message MsgAttestIdentityLink {
  string operator = 1;            // bridge operator (signer)
  string peer_id = 2;
  string local_address = 3;       // the member whose claim is attested
  string remote_identity = 4;     // must equal the claim's remote_identity
  string challenge = 5;           // hex of the claim's challenge, as published in the proof string
  string evidence_uri = 6;        // where the proof was published (1-512 bytes)
}
```

**Logic:**
1. `evidence_uri` is 1-512 bytes (`MaxAttestationEvidenceSize`), else `ErrInvalidAttestationEvidence`
2. A `BridgeBinding` exists for `(operator, peer_id)` (`ErrBridgeNotFound`) and is not suspended (`ErrBridgeNotActive`)
3. The peer is ACTIVE and a bridge peer; Spark Dream peers verify over IBC (`ErrPeerTypeMismatch`)
4. The operator is an active x/rep member (`ErrOperatorNotMember`) and its x/service record is ACTIVE (`ErrBindingNotActive`), so an UNBONDING operator cannot attest
5. The operator is not (`SameMember`) the member (`ErrSelfAttestation`)
6. The link `(local_address, peer_id)` exists and names `remote_identity` (`ErrIdentityLinkNotFound`), is UNVERIFIED (`ErrIdentityLinkAlreadyVerified` if verified), and has not reached its `unverified_expires_at` (`ErrIdentityLinkExpired`)
7. `challenge` decodes to the link's stored challenge (`ErrAttestationChallengeMismatch`)
8. ActivityPub peers: `evidence_uri` is on the peer's host or `content_hosts` (`ErrInvalidAttestationEvidence`), and so is `remote_identity` (`ErrCreatorHostMismatch`)
9. `(peer_id, remote_identity)` is not VERIFIED to another member (`ErrRemoteIdentityAlreadyClaimed`)
10. Remove the link's `UnverifiedLinkExp` entry; set status VERIFIED, `verified_at`, `attested_by`, `attestation_evidence`; index it in `IdentityLinksByRemote` and `IdentityLinksByAttester`
11. Emit `identity_verified` and `identity_link_attested` (operator, local_address, peer_id, remote_identity, evidence_uri)

### 6.15. SubmitFederatedContent (Bridge Operator)

Submit inbound content from an external protocol. Only callable by registered bridge operators.

```protobuf
message MsgSubmitFederatedContent {
  string operator = 1;             // Bridge operator address (signer)
  string peer_id = 2;
  string remote_content_id = 3;
  string content_type = 4;
  string creator_identity = 5;
  string creator_name = 6;
  string title = 7;
  string body = 8;
  string content_uri = 9;
  bytes protocol_metadata = 10;
  int64 remote_created_at = 11;
  bytes content_hash = 12;         // SHA-256 hash of original content (for integrity verification)
  ContentRef supersedes = 13;      // Optional: earlier record of the same content_uri this edit replaces
  string license = 14;             // "CC0-1.0" (#cc0) or "PDM-1.0" (#publicdomain); anything else is refused
}
```

**Validation:**
1. Verify a `BridgeBinding` exists for `(operator, peer_id)` and is not `suspended`. Federation does not re-query the `service.Operator` status on every content submission — the `suspended` flag is the authoritative gate, and it is kept in sync via `AfterOperatorUnderfunded`/`AfterOperatorReFunded` hooks. Dissolved/retired bindings are removed by `AfterOperatorDissolved`/`AfterOperatorRetired` so they cannot be found here.
2. Verify peer is ACTIVE
3. Verify `content_type` is in peer policy's `inbound_content_types`
   - 3b. **Open content.** `license` must be `CC0-1.0` or `PDM-1.0`; otherwise `ErrLicenseNotAccepted`. Not configurable per peer: it is the chain's content license (Section 3.3).
4. Verify `creator_identity` is not in `blocked_identities`
   - 4b. **Provenance (ActivityPub peers).** A non-empty `content_uri` must be an http(s) URL whose hostname (port and userinfo ignored) is the peer id or one of the policy's `content_hosts`; otherwise `ErrContentHostMismatch`. Without it a bridge bonded for one peer could anchor another instance's posts under that peer's name. AT Protocol ids are `at://` URIs whose authority is a DID, so the rule does not apply there. An empty `content_uri` is still accepted: nothing can fetch it, so no honest verifier can confirm it. The rule lives in `types.ContentURIHostAllowed`, which the bridge and verifier daemons call too.
   - 4c. **Attribution (ActivityPub peers).** A non-empty `creator_identity` (`@user@host`, leading `@` optional, port ignored) must have a host that is the peer id or one of its `content_hosts`; otherwise `ErrCreatorHostMismatch`. Without it a bridge could anchor the peer's own post as `@anyone@elsewhere`. An empty `creator_identity` is still accepted (unattributed). Rule: `types.CreatorIdentityHostAllowed`, also applied by both daemons.
   - 4d. **Author curation.** The author must pass the policy's `allowed_identities` gate (`ErrIdentityNotAllowed`) and, when `curation` is set, be an active link item of that collection (`ErrIdentityNotCurated`; `ErrCurationUnavailable` if the collection is no longer ACTIVE). See Section 4.2. Rule: `Keeper.CheckAuthorAdmitted`.
5. Check rate limits (see Section 10.2 for sliding window details)
6. **Content hash** (MUST be provided): The `content_hash` field is **required** — reject with `ErrContentHashRequired` if empty. The rule is **per peer type**:
    - **SPARK_DREAM (IBC) peers:** `SHA-256(title + body)` computed from the **full, untruncated** source content. The sending chain computes the hash itself and the receiving side never re-fetches anything, so this simpler rule is sufficient.
    - **Bridge (external protocol) peers:** `ap-canonical-v1` — `sha256(RFC 8785 JCS)` over the projection `{id, attributedTo, content, summary, published, updated, inReplyTo, attachment: [{mediaType, name}]}` of the remote AS2 object, absent fields emitted as `null`, `attachment[].url` excluded (signed object-storage URLs are unstable and would cause spurious verifier mismatches), attachment source order preserved. The reference implementation is [tools/apcanon](../tools/apcanon/apcanon.go); both the bridge daemon and the verifier runner import it — a second implementation of the rule is forbidden by design, because a canonicalizer disagreement is indistinguishable from verifier misconduct on-chain. Never hash raw fetched bytes: instances re-serialize JSON-LD differently across versions and even across fetches. The rule version string is recorded in `protocol_metadata.hash_rule`.

    **`ap-canonical-v2`** (the bridge daemon's default) is v1 plus the media: each attachment element also carries `digest`, `sha256:<hex>` of the file at its http(s) `url` (null when it has none, `oversize` past 128 MiB — a limit that is part of the rule, above Mastodon's largest upload). v1 binds an attachment's type and alt text but not its bytes, so a file swapped behind the same URL was invisible; under v2 it changes the hash. Files are fetched with the same destination guard as objects and `Accept-Encoding: identity`, so no transparent decompression changes the bytes hashed. A file that cannot be read fails the hash (the bridge retries; the verifier counts it toward its MEDIA UNFETCHABLE alarm) — nobody hashes a guess. How long a download may take is **not** part of the rule, since running out of time is an error, never a digest: each daemon allows `SDA_MEDIA_TIMEOUT` (default 2 min) for the response and extends it by the declared size at `SDA_MEDIA_MIN_RATE` (default 512 KiB/s, so about five minutes for a 99 MB video; an undeclared size is budgeted as 128 MiB). A file declared over 128 MiB is recorded as `oversize` without being downloaded. v1 records stay valid: the verifier recomputes each record under the rule its metadata names.

    In both cases the hash covers the **full, untruncated** source: verifiers independently re-fetch and recompute, so a bridge that hashed truncated content would force a false DISPUTED on every long item.
7. Truncate `body` to `max_content_body_size`, `content_uri` to `max_content_uri_size`, `protocol_metadata` to `max_protocol_metadata_size`. Note: truncation happens AFTER the hash is stored — the on-chain body is a preview, but the hash covers the full source content.
8. Check `ContentByHash` index for duplicates — if the same hash already anchors a live content record, reject with `ErrDuplicateContent`. An index entry whose record has been pruned counts as absent, so pruned content may be anchored again. On the IBC receive path the per-peer sliding window is counted **before** this check, so a peer replaying hashes it already sent spends its own inbound budget on the replays (each one still costs a peer walk and a relay-fee refund); the global per-block cap is charged only for new content, so replays from one peer cannot starve the others (FED-205). The daemon-side dedupe convention keys on `(uri, content_hash)`, **never** `uri` alone: an edit keeps the URI and changes the hash, and suppressing the re-anchor would kill edit detection — the most valuable thing the bridge produces. The chain's `ContentByHash` is the authority; a daemon's local store is a cache to avoid wasted transactions.
   - 8b. **Supersede.** If `supersedes` is set, it must name an existing record submitted by the **same operator** for the **same peer** with the **same** (non-empty) `content_uri`, not yet superseded; otherwise `ErrInvalidSupersede`. An operator can only retire its own records. After the new record is stored, the predecessor gets `superseded_by` = the new id, and if it was still PENDING_VERIFICATION it moves to `SUPERSEDED` (a predecessor past verification keeps its status and only gains the link). Emits `content_superseded` (`content_id`, `superseded_by`, `new_status`).
9. Set status to `PENDING_VERIFICATION` (bridge content requires independent verification — see Section 3.9). If peer policy `require_review` is true, content additionally needs Operations Committee review after verification: a successful `MsgVerifyContent` lands it HIDDEN until a restore publishes it (Section 6.22).
10. Compute `expires_at` = current block time + `content_ttl`
11. Store FederatedContent with `expires_at`, add to `ContentExpirationQueue`, `ContentByCreator`, and `ContentByHash` indexes
12. Add to `VerificationWindowQueue` with expiry = block_time + `verification_window`
13. Increment bridge's `content_submitted`, update `last_submission_at`
14. Emit `federated_content_received` event (with `license`)

**Bridge daemon conventions (inbound, external-protocol peers).** These are off-chain conventions, not chain rules — the chain does not interpret them — but they are normative for anyone building a bridge or verifier against this module (reference implementations: [cmd/sdapbridge](../cmd/sdapbridge), [cmd/sdapverify](../cmd/sdapverify)):

- **Discovery and ingestion are separate steps.** Discovery polls the bridge account's *home* timeline on its own instance (one REST request per cycle, regardless of follow-set size — never the *local* timeline, which only carries posts originating on the bridge's own instance). Ingestion fetches each new status at its canonical URI as `application/activity+json` and canonicalizes **that**. The REST Status is never hashed: the verifier has no follow relationship and no app token, so the AS2 object is the only representation both parties can reach, and the two shapes share neither field names nor values (`id`↔`uri`, `attributedTo`↔`account.uri`, `summary`↔`spoiler_text`, `published`↔`created_at`, `updated`↔`edited_at`, `inReplyTo`↔`in_reply_to_id`).
- **`content_uri` is the AS2 object `id`, never the web permalink.** The verifier
  re-fetches `content_uri` and must reach the exact representation that was hashed. A
  permalink resolves to AS2 only because Mastodon happens to content-negotiate, which no
  other ActivityPub server guarantees; and a *signed* fetch of a permalink redirects,
  invalidating a signature bound to `(request-target)`. The permalink belongs in
  `protocol_metadata.content_url`, informational. The same `id` is the key of the
  daemon's local dedupe cache, so anchoring anything else silently breaks warm-up.
- **Only public-domain posts are anchored.** Mastodon has no license field, so the author dedicates a post with a hashtag in its text: `#cc0` (claimed as `CC0-1.0`) or `#publicdomain` (`PDM-1.0`); with both, `CC0-1.0`. The hashtag must be whole (`#cc0art` does not count) and is read from the AS2 `content`, never the `tag` array: `content` is hashed under every ap-canonical rule, so a record whose hash verifies is bound to the hashtag that licensed it, where `tag` is not hashed at all. The rule is `apcanon.License`, shared by both daemons like the hash rule. The check runs after consent and before hashing, so no media is downloaded for a post that will not be anchored. An undedicated timeline post stays on the edit-revisit list, so an author who adds `#cc0` in an edit is anchored then; an anchored post edited to drop the tag keeps its anchored version (a dedication cannot be withdrawn) and the edit is not anchored. The tag is the author's own statement and covers only what they hold the rights to; quoted or third-party material is a moderation matter (`MsgModerateContent`).
- **Boosts are skipped** (`reblog != null` would anchor other people's posts under the booster), and **visibility is asserted from the AS2 audience** (`as#Public` present in `to` or `cc`), not from any REST field — followers-only posts reach a home timeline once the bridge is an accepted follower.
- **Discovery carries a cursor.** The home-timeline poll passes `since_id` and advances
  it only over statuses actually processed, oldest-first. A fixed-size window with no
  cursor drops any burst larger than one page, permanently and silently.
- **Nothing is recorded as anchored until DeliverTx confirms it.** Broadcasting in SYNC
  mode reports CheckTx only, and every rejection that matters here — duplicate hash,
  inbound rate limit, `ErrSelfVerification`, an unbonded verifier — is raised in
  DeliverTx. A daemon that treats CheckTx success as an anchor marks rejected content
  done forever. Confirmation is also how the assigned `content_id` is recovered, which
  is what makes `supersedes_content_id` possible at all.
- **Unattended daemons sign through an x/session key, not the account's own key.** The bridge operator's key controls the service bond, and the verifier's controls a DREAM bond, so neither belongs on a host someone else runs. Set `SDA_SESSION_KEY_FILE` and `SDA_GRANTER` in place of `SDA_MNEMONIC`: the daemon signs as the grantee and wraps each message in `MsgExecSession` for the granter, who pays the fees from the session's `spend_limit`. The granter scopes the grant to the one message the daemon sends (`MsgSubmitFederatedContent` for a bridge, `MsgVerifyContent` for a verifier). A leaked key can then send only that message, spend at most what is left of the fee budget, and last until the grant expires or the granter revokes it. A grant naming only daemon messages (at most two of x/session's `NarrowSessionMsgTypes`, which include both of these) may run to x/session's `narrow_session_max_expiration` (30 days by default) rather than the 7-day `max_expiration`; renew it before then, since a lapsed grant stalls the daemon. The key file is re-read before every tx, so rotation is a file write with no restart. While the file is missing, or the grant is gone, expired or spent, the daemon keeps polling and holds its work for the next cycle; it neither crashes nor drops content. Send the grantee any amount first: `MsgCreateSession` does not create the grantee's auth account, and an account that does not exist cannot sign.
- **Remote fetches carry no local credential.** The bridge's Mastodon OAuth token is
  scoped to its own instance; an actor's outbox lives on another server and is fetched
  unauthenticated (or HTTP-Signature-signed), never with the app token. The outbox root
  is an `OrderedCollection` with no inline items — the page is at `?page=true`.
- **Fetch destinations are constrained.** The URIs a daemon fetches originate in inbound
  federation traffic, so `https` is required, private/loopback/link-local destinations
  are refused, the redirect chain is short, every hop is re-checked, and signature
  headers are dropped on a cross-host redirect. An oversized body is an error rather
  than a truncation: hashing a truncated document would make two fetchers disagree.
- **An edit re-anchors with `supersedes`** naming the previous record when this operator anchored it (the chain refuses anyone else's), which retires a still-pending predecessor instead of letting it expire as unverified. `protocol_metadata.supersedes_content_id` is still written for every edit, including edits of another bridge's record, which get no chain link. If the chain refuses the link (a concurrent edit got there first), the daemon resubmits without it.
- **Media is referenced, never carried.** Images and video stay on the origin instance. `protocol_metadata.attachments` describes each attachment — `media_type`, `name` (alt text) and, when present, `width`, `height`, `blurhash` and (under v2) `digest` — so a client can lay out the post and check each file it shows against the anchored digest. **A `url` is recorded only for a file whose sha256 is recorded**: a record vouches for what it shows, and a client renders the link. An oversize file (and every file under v1, which hashes none) is described, marked, and left unlinked; the post at `object_id` still has the link for anyone who wants the unattested file. The verifier enforces this for v2 records, which also closes the opt-out where an origin declares a file oversize to have it displayed unattested. Under `ap-canonical-v2` the hash covers each file's bytes, so a swap before verification is caught and one after it is detectable by any client. The links still last only as long as the origin serves them. The bridge fits the metadata under `max_protocol_metadata_size` itself (the chain truncates bytes, and truncated JSON is unreadable): attachments that do not fit are counted in `attachments_omitted`, and the full list is one AS2 fetch away at `object_id`.
- **Edits are found by a revisit sweep, not discovery.** An edited status keeps its id, so the `since_id` cursor never re-lists it. The bridge re-checks recently anchored statuses in batches of 20 (`GET /api/v1/statuses?id[]=`) and fetches AS2 only when `edited_at` has moved past the version last hashed. Mastodon caches AS2 bodies for 3 minutes, keyed without `updated_at`, so an edit can be visible over REST before AS2 serves it; the daemon records the AS2 `updated` it actually hashed, never REST's `edited_at`, and retries next sweep until AS2 catches up.
- **Replies need a reconcile sweep.** Mastodon's home feed drops a reply unless the reader follows the account replied to, so home-timeline discovery never sees a followed author's reply to anyone else. The bridge periodically reads each followed account's recent public posts directly (`min_id`-paged, oldest-first) and anchors what the timeline did not deliver.
- **Consent before content.** Anchoring puts a post on a public chain, a bigger step than federating it, and fediverse norms around bridging are opt-in. By default (`opt-in`) the bridge anchors only authors who follow the bridge account; `indexable` accepts Mastodon's indexable setting instead; `none` exists for test instances only. Every mode refuses an author whose bio or profile fields carry `#nobridge` or `#nobot`. The check runs before anything of the author's is fetched, outbox backfill included. Consent covers what comes after it: the daemon records when it first observes consent (backdated by its followers-cache TTL, never past the last observed refusal) and never anchors a post published earlier, so neither the reconcile lookback nor the outbox pass reaches an author's history. An unfollow or a `#nobridge` stops new anchors and edit re-anchors; content already anchored stays until `content_ttl`.
- **Curation before consent, both required.** The daemon reads each peer's policy and curation collection over the LCD (cached 5 minutes, falling back to the last good read; an unreadable gate defers to the chain) and drops authors the chain would refuse (Section 4.2) before any consent check or fetch. Every `SDA_FOLLOW_SYNC` (default 5m) it follows each admitted author from the bridge account and unfollows those dropped from a curated list, so a curated author's posts reach the home timeline; it leaves follows alone on an open (`"*"`, no collection) or unreadable policy. Following an author is not consent: the author still has to follow back (or be indexable) before anything is anchored.
- **Follow-back of member followers (open peer, own instance).** On an open peer the daemon manages no follows, so an author who opts in by following the bridge account would never reach its home timeline. For the bridge's own instance it therefore follows back, every `SDA_FOLLOW_SYNC`, each **local** follower whose wallet is an active x/rep member of **this** chain, and unfollows the ones it followed back once they unfollow it or stop being members. Only the follows it made itself (recorded in its state file) are ever undone; curated follows and follows made by hand are left alone, and an unreachable chain changes nothing. It runs only while the instance's sign-ups are closed (`/api/v2/instance` `registrations.enabled` false), when a local account can exist only through wallet sign-in, and never for remote followers, who would otherwise let any fediverse account anchor content on an open peer. The follower's address comes from the instance's `/api/v1/sparkdream/wallet_addresses` (the launcher's Mastodon image), which answers only a token of the bridge app and only for accounts that follow that bridge. `SDA_FOLLOW_BACK=false` turns it off. Being followed back is not consent either: the author's follow of the bridge is, and posts from before it are still never anchored.
- **One process, many peers.** Each source instance is its own peer, and one operator may hold bindings on many under one bond. The daemon routes each post to the configured peer that owns its host by the provenance rule, skips every other instance, skips a post whose author handle is on a host the peer does not own (the chain would refuse it), and drops at startup any configured peer it holds no binding on. Rejections no retry of *that post* can fix (type not allowed, identity blocked, host mismatch, license not accepted, peer not ACTIVE, binding gone) are skipped, not retried, so they cannot pin the discovery cursor that all peers share.
- **Size `inbound_rate_limit_per_epoch` to the follow set.** The limit is per peer and every mirrored author on the instance shares it: roughly authors × posts per author per `rate_limit_window` × 1.3 (edits re-anchor), plus newly seen authors × the backfill depth. A submission over the limit is not lost, but every rejected attempt pays its fee and delays the post.
- **A retryable failure never stalls other peers.** A post that fails for a retryable reason (the peer's rate limit, its instance unreachable, a transient chain error) goes to a persistent per-post retry queue with exponential backoff (1 min doubling to 30 min, given up after 24 h, loudly), and discovery moves on. The failing peer is held until its next retry, and its new posts queue behind the earlier ones with no submit attempt, so a throttled peer costs one probe per backoff step rather than one fee per post. Only a global condition (the bridge's own instance throttling) or a full queue (2000 posts) holds the shared cursor, and then nothing is dropped.
- **First sight of an account runs one outbox pass** (bounded), because the home timeline only carries what arrived after the follow.
- **The verifier runner is a separate binary, separate account, separate host, and separate network vantage point** — independence is the anti-fraud property. It re-fetches `content_uri` anonymously (or HTTP-Signature-signed when the instance requires it), recomputes via the shared canonicalizer, and submits `MsgVerifyContent` on a match. During bring-up it **alarms on mismatch instead of auto-submitting**: a mismatch is more likely a canonicalizer bug than operator fraud, and a wrong DISPUTED strands the verifier's committed bond. It applies the provenance rule before fetching and alarms, without fetching or verifying, on a `content_uri` that is not the peer's. **A matching hash is not enough to verify:** `MsgVerifyContent` binds only the hash, and the body, title, content type, timestamps and `protocol_metadata` are the operator's claims, so the runner also checks that the record shows the post it fetched — body a byte-prefix of the content cut no earlier than `max_content_body_size`, title equal to the content warning, `blog_reply` exactly when there is an `inReplyTo`, `remote_created_at` equal to `published`, metadata links equal to the object's, attachment entries equal to the object's own in order (digests included), the `creator_identity` username equal to the author actor's `preferredUsername`, and the claimed `license` equal to what `apcanon.License` reads from the fetched post (a record admitted as `CC0-1.0` for a post with no `#cc0` was admitted on a false claim). Any difference raises a MISREPRESENTED alarm and the record is not verified. A mismatch whose fetched object has a later `updated` than the anchored `protocol_metadata.updated` is an edit, not fraud: it is logged once and neither verified nor alarmed, since the bridge anchors the new version as its own record.
- Daemon credentials are two-key: the chain key (raw operator/verifier key, or an x/session key scoped to the allowlisted federation daemon messages) and the Mastodon OAuth app token (scopes `read write:follows`, independently rotated; the follow scope is only for keeping the bridge account's follows in sync with author curation). HTTP Signatures (draft-cavage — **not** RFC 9421, which is a wire-incompatible scheme the fediverse does not implement) are only needed for fetching from secure-mode instances.

### 6.16. FederateContent (Content Creator)

Authorize outbound federation of local content to an IBC peer. **Must be signed by the content creator** — this prevents relayers from fabricating content attributed to arbitrary users. The relayer's role is to build and broadcast the transaction on behalf of the creator (using x/session delegation or by requesting the creator's signature).

```protobuf
message MsgFederateContent {
  string creator = 1;              // Content creator address (signer — proves authenticity)
  string peer_id = 2;              // Target IBC peer
  string content_type = 3;
  string local_content_id = 4;     // ID in the source content module
  string title = 5;
  string body = 6;
  string content_uri = 7;
  bytes content_hash = 8;          // SHA-256 of (title + body)
}
```

**Logic:**
1. Verify peer exists, is ACTIVE, and is type SPARK_DREAM (IBC only — bridge peers use `MsgAttestOutbound` instead)
2. Verify `content_type` is in peer policy's `outbound_content_types`
3. Verify `creator` meets `min_outbound_trust_level` from peer policy (query x/rep)
4. Check outbound rate limits (see Section 10.3)
5. Send `ContentPacket` via IBC to the peer's channel (with `creator` as the content creator, and `license = "CC0-1.0"`: everything on this chain is published under CC0, and a receiving Spark Dream chain refuses content without a public-domain license)
6. Store `OutboundAttestation` automatically
7. Emit `content_federated` event

**Authenticity model:** The content creator signs this message, so the receiving chain knows the sending chain's validator set attested that this user authorized the federation. The IBC light client verifies the sending chain's state transition, which includes signature verification. This makes content fabrication impossible without compromising the sending chain's validator set.

**Session key delegation:** Content creators who want automated federation can create an x/session session key for a relayer daemon, scoped to `MsgFederateContent` only. This allows the relayer to federate content on the creator's behalf without holding their main private key. The session key proves the creator authorized the delegation.

**Note:** The `content_creator` field from the previous design was removed — `creator` (the signer) IS the content creator. This eliminates the authenticity gap where a relayer could attribute fabricated content to any address.

### 6.17. AttestOutbound (Bridge Operator)

Record that content was published to an external (non-IBC) peer. Creates an on-chain audit trail so that the Operations Committee can verify bridge operator behavior — e.g., confirm that a bridge is actually publishing content it claims to publish, or identify which operator published problematic content to a peer.

For IBC peers, outbound attestations are created automatically by `MsgFederateContent`. For bridge peers, bridge operators submit this message after publishing content to the external protocol.

```protobuf
message MsgAttestOutbound {
  string operator = 1;
  string peer_id = 2;
  string content_type = 3;
  string local_content_id = 4;
}
```

**Logic:**
1. Verify a non-suspended `BridgeBinding` exists for `(operator, peer_id)` (same `suspended` gate as `MsgSubmitFederatedContent`)
1a. `local_content_id` is 1 to `MaxInboundIdentifierSize` (512) bytes (`ErrInvalidRequest`)
2. Verify peer is ACTIVE, and the operator passes `requireActiveOperator` like every other bridge message (an active member whose x/service record is ACTIVE with `min_bond`; an UNBONDING operator fires no hook, so its binding is never suspended and only this check stops it — `ErrBindingNotActive`)
3. Verify `content_type` is in peer policy's `outbound_content_types`
3a. Charge the outbound rate limits of Section 10.3: the global per-block cap (`max_outbound_per_block`) and the peer's `outbound_rate_limit_per_epoch` window, shared with `MsgFederateContent`
4. Store OutboundAttestation
5. Emit `outbound_attested` event

### 6.18. ModerateContent (Operations Committee)

Moderate inbound federated content (hide, reject, or restore).

```protobuf
message MsgModerateContent {
  string authority = 1;            // Operations Committee member (HIDDEN) or policy (REJECTED / restore)
  uint64 content_id = 2;
  FederatedContentStatus new_status = 3;  // HIDDEN, REJECTED, or ACTIVE (= restore)
  string reason = 4;
}
```

**Logic:**
1. Authority: any Operations Committee member (`IsCouncilAuthorized`) may **hide** — the fast brake, like `MsgSuspendPeer`. Rejecting or restoring changes what the record attests and needs x/gov or the committee **policy** address (`IsCouncilOrCommitteePolicy`).
2. UNRESOLVED and SUPERSEDED are terminal (`ErrContentTerminal`).
3. Targets are HIDDEN, REJECTED and ACTIVE. `VERIFIED` is **not** a target: a record moved there would have no `VerificationRecord`, no committed verifier bond and no challenge window, so it could never be challenged. `ACTIVE` means *restore*: IBC content (no submitting operator) returns to ACTIVE; bridged content returns to VERIFIED only if a verification of it stands (a `VerificationRecord` whose hash matched and whose challenge was not upheld), to PENDING_VERIFICATION while its verification window is still open, and otherwise cannot be restored.
3b. A **reject** of content whose verification is still `PENDING` (VERIFIED content nobody challenged) settles that verification at once as `OVERTURNED` **without** accuracy credit (FED-202): the verifier's commitment is released (nothing is slashed, since no jury found against them), the `ChallengeWindow` entry is dropped so Phase 6 can never confirm it as unchallenged, and `verification_rejected` is emitted. An `OVERTURNED` record is not a standing verification, so the content cannot afterwards be restored to VERIFIED (`ErrContentTerminal`).
4. Refused during an open dispute (`ErrDisputeInProgress`): content CHALLENGED or DISPUTED, a stashed arbiter auto-verdict, or an open jury escalation. Those paths own the status until they settle, and their fee settlement keys off it.

### 6.19. RequestReputationAttestation (User)

Request a reputation attestation from a Spark Dream peer via IBC.

```protobuf
message MsgRequestReputationAttestation {
  string creator = 1;             // Local address requesting attestation
  string peer_id = 2;             // Spark Dream peer to query
  string remote_address = 3;      // Address on the remote chain to query
}
```

**Logic:**
1. Verify peer is type SPARK_DREAM and ACTIVE
2. Verify peer policy `accept_reputation_attestations` is true
3. Verify the creator holds a **VERIFIED** `IdentityLink` on this peer whose
   `remote_identity` equals `remote_address`. Rejected with
   `ErrIdentityLinkNotFound` when there is no link, when the link is still
   UNVERIFIED, or when it names a different remote identity.
4. Send IBC `ReputationQueryPacket` to peer with timeout = `ibc_packet_timeout`
5. Response handled in `OnAcknowledgementPacket` — stores ReputationAttestation only while the peer is still an ACTIVE Spark Dream peer, its policy still has `accept_reputation_attestations` (the kill switch applies to answers in flight), the answer is about the queried address and the requester's link is still VERIFIED; otherwise the ack is dropped with `federation_ack_dropped`. The peer's per-tag scores are stored in `remote_reputations` after this side re-applies the bounds: well-formed tag names (x/common tag format, ≤ 64 bytes), positive scores, one entry per tag, sorted, at most 32.
6. Timeout handled in `OnTimeoutPacket` — emits `reputation_query_timeout` event, user must retry manually

**Why the link is required.** The attestation is keyed `(local_address,
peer_id)`. Without the link this message is a free cross-chain query about
anyone, and two requests naming different remote addresses on one peer would
overwrite each other — the surviving record claiming standing for whichever
was asked last. `MsgLinkIdentity` already enforces one link per
`(creator, peer)`, so requiring it makes one attestation per `(creator, peer)`
exactly right.

It also fixes what the credit asserts. An attestation now means "this local
member proved they control a remote identity, and the peer rates that identity
thus" — both halves cryptographically established — rather than "some member
asked about a stranger". The requester must complete the two-phase link
(§ Identity Linking) before any reputation can be requested about it.

### 6.20. Verifier bonding (moved to x/rep)

> **Phase 1–4 bonded-role generalization:** the former federation-local `MsgBondVerifier` / `MsgUnbondVerifier` have been subsumed by x/rep's generic `MsgBondRole` / `MsgUnbondRole`. Verifier bonding now flows through rep's role-typed endpoint; federation no longer owns a registration message.

Invoked as:

- `tx rep bond-role ROLE_TYPE_FEDERATION_VERIFIER <amount>` — bond DREAM to become a federation verifier.
- `tx rep unbond-role ROLE_TYPE_FEDERATION_VERIFIER <amount>` — withdraw bonded DREAM (subject to committed-bond constraints).

**Bond logic (implemented in rep against the federation-seeded `BondedRoleConfig`):**

1. Verify creator meets `MinTrustLevel` (seeded from federation's `min_verifier_trust_level`).
2. If re-bonding after demotion, verify `demotion_cooldown_until` has passed — reject with `ErrDemotionCooldown`.
3. Lock DREAM via rep's `LockDREAM` (moves from available balance to staked, non-decay).
4. Create or update `BondedRole(ROLE_TYPE_FEDERATION_VERIFIER, addr)`, increment `current_bond`.
5. Compute `bond_status` from config thresholds: `NORMAL` if `≥ min_bond`, `RECOVERY` if `≥ demotion_threshold`, otherwise `DEMOTED`.
6. Emit `bonded_role_bonded` event with `role_type=ROLE_TYPE_FEDERATION_VERIFIER`.

**Unbond logic:**

1. Reject if `bond_status == BONDED_ROLE_STATUS_UNBONDING` — one in-flight unbond per role.
2. Verify `amount ≤ current_bond - total_committed_bond` — reject with `ErrInsufficientBond` if insufficient available bond (in-flight `MsgVerifyContent` reservations and unresolved challenges lock committed portions).
3. **Queued path (`verifier_unbond_cooldown > 0`, default 14 days — mirrors the bridge-operator unbonding period now hosted on `service.ServiceTypeConfig.unbonding_period_blocks`):**
   - Set `pending_unbond_amount = amount` and `unbond_completion_time = block_time + verifier_unbond_cooldown`.
   - Flip `bond_status` to `BONDED_ROLE_STATUS_UNBONDING`. DREAM stays locked and slashable through the cooldown — `MsgChallengeVerification` and slashing on overturned verifications can still hit `current_bond`, capping `pending_unbond_amount` at the new floor.
   - `MsgVerifyContent` and other verifier actions reject on `UNBONDING` — bond pledged to leave can't back fresh verifications.
   - The rep EndBlocker's `MatureUnbonds` finalizes when `unbond_completion_time` elapses: unlocks remaining DREAM, drops `current_bond`, and recomputes status from the final bond against the role's thresholds (partial unbonds staying ≥ `min_verifier_bond` return to `NORMAL`; drops below `verifier_recovery_threshold` land at `DEMOTED` with `verifier_demotion_cooldown` gating re-bonding).
4. **Legacy path (`verifier_unbond_cooldown == 0`):** `UnlockDREAM` immediately, recompute `bond_status`, set `demotion_cooldown_until` if transitioning to `DEMOTED`.
5. The `BondedRole` record persists even at `current_bond == 0` to preserve the demotion cooldown; rep never deletes role records.
6. Emit `bonded_role_unbond_initiated` (queued) or `bonded_role_unbonded` (legacy); EndBlocker emits `bonded_role_unbond_matured` on maturity.

### 6.22. VerifyContent (Verifier)

Independently verify bridged content by providing a hash computed from the source platform.

```protobuf
message MsgVerifyContent {
  string creator = 1;             // Verifier address (signer)
  uint64 content_id = 2;          // FederatedContent ID to verify
  bytes content_hash = 3;         // SHA-256 hash independently computed by fetching source content
}
```

**Logic:**
1. Verify creator passes rep's `EligibleForRole` for `ROLE_TYPE_FEDERATION_VERIFIER`: NORMAL or RECOVERY, or UNBONDING while the staying bond (`current_bond - pending_unbond_amount`) still covers `min_verifier_bond` (a partial unbond keeps verifying; a full exit does not)
2. Verify creator is not in `overturn_cooldown_until`
3. Verify content exists and is in PENDING_VERIFICATION status — **first-verifier-wins**: if another verifier already changed the status (to VERIFIED or DISPUTED) in an earlier transaction in the same block, this check fails with `ErrContentNotPendingVerification`. Only one verifier can verify each piece of content.
4. Verify creator is NOT the bridge operator who submitted this content (`SameMember(content.submitted_by, creator)` is false, so an address left behind by a member key migration counts as the same member) — reject with `ErrSelfVerification`. This prevents an entity from operating as both bridge operator and verifier for the same content, which would bypass the accountability layer entirely. Note: this is enforced per-content (not per-role). The same person using two unrelated addresses cannot be detected on-chain (see "Operator-verifier role overlap" in Section 14), but they cannot use the *same* member for both roles on the *same* content.
   4b. Verify creator is not the submitting operator's inviter or invitee (`invited_by` in either direction) — reject with `ErrVerifierNotIndependent`. Such a pair could pay each other, so the verification would credit neither the verifier nor the operator; and because verification is first-verifier-wins, accepting it uncredited would take the operator's `epoch_verified` credit for the item away for good. Refused, the item stays open for a verifier at arm's length.
5. Verify content is still within `verification_window` (not expired)
6. Verify verifier has sufficient uncommitted bond: `current_bond - total_committed_bond ≥ verifier_slash_amount`
7. Compare `content_hash` with the bridge operator's submitted `content_hash` on the FederatedContent record:
   - **Match**: Content status → VERIFIED. Create VerificationRecord with `committed_amount = verifier_slash_amount`. Increment verifier's `total_committed_bond`. Emit `content_verified` event. If the peer policy has `require_review`, the content lands `HIDDEN` instead (`content_awaiting_review` event): the verification itself is unchanged, and an Operations Committee restore (`MsgModerateContent` to ACTIVE, which restores bridged content to VERIFIED while its verification stands) publishes it. Content awaiting review cannot be challenged until it is published.
   - **Mismatch**: Content status → DISPUTED. Create VerificationRecord with `committed_amount = verifier_slash_amount`. Increment verifier's `total_committed_bond`. Initiate two-phase resolution with verifier as implicit challenger (see Section 3.9.2 step 4 for dispute-specific verdict outcomes — no challenge fee, verifier bond at stake). Add to `ArbiterResolutionQueue`. Emit `content_disputed` event.
8. Increment verifier's `total_verifications`, `epoch_verifications`
   - **Anti-collusion reward-activity filter:** Before incrementing `x/rep`'s `RoleActivity` counter toward `MinEpochVerifications` (for the SPARK/DREAM verifier pool), `MsgVerifyContent` applies the **per-source epoch cap (`max_verifications_per_source_per_epoch`, default `1` in prod / `0` unlimited in testparams):** tracked in `VerifierEpochSourceCount[(epoch, verifier, peer_id, creator_identity)]`; additional verifications of the same remote creator on the same peer within the same epoch do not increment `RoleActivity` reward eligibility. A record with an empty `creator_identity` has no author to cap and is its own source (keyed by its content id), so unattributed records are each credited. (The verifier's 1-hop invitation neighborhood is refused earlier, at step 4b.)

     Limits of the per-source cap:
     - **`creator_identity` is the operator's claim.** The key uses the `creator_identity` the submitting bridge operator wrote on the record. On an ActivityPub peer its host must be the peer's (step 4c of `SubmitFederatedContent`), and nothing on chain ties the username to the real remote author. An operator colluding with a verifier can vary it, or leave attribution to many names, and the cap does not hold that pair. What still applies to them: the 1-hop refusal of step 4b, the verifier runner's own check of the username against the fetched post (an honest verifier refuses a misattributed record), challenges against the verifier's bond, and `max_operator_reward_per_epoch`.
     - **At the production value of 1 an honest verifier is credited once per remote author per epoch.** On a peer with few named authors a verifier who verifies everything submitted may be credited fewer times than `min_epoch_verifications` and earn nothing that epoch, although every verification was correct. Uncredited verifications still verify content and commit bond. Governance should size `max_verifications_per_source_per_epoch` and x/rep's `min_epoch_verifications` together against the number of distinct authors the allowed peers carry.
     - **The counters are per epoch and not exported.** `VerifierEpochSourceCount` is keyed by x/rep's verifier reward epoch, pruned by the EndBlocker once the epoch closes, and is not part of `GenesisState`: after a genesis export and restart the current epoch's counts start from zero, so a verifier can be credited again for a source already credited in that epoch. The effect ends with the epoch.
9. Update operator's counts (on match only): `content_verified` and `epoch_verified`, the weight of the operator's reward (Section 3.7)

### 6.23. ChallengeVerification (Member)

Challenge a VERIFIED piece of content by providing evidence that the verifier's hash is incorrect.

```protobuf
message MsgChallengeVerification {
  string creator = 1;             // Challenger address (signer)
  uint64 content_id = 2;          // FederatedContent ID to challenge
  bytes content_hash = 3;         // SHA-256 hash independently computed by challenger
  string evidence = 4;            // Description/URL of evidence supporting the challenge
}
```

**Logic:**
1. Verify creator meets `min_verifier_trust_level` (challengers need community standing)
2. Verify content exists and is VERIFIED
3. Look up VerificationRecord — verify `challenge_window_ends` has not passed (reject with `ErrChallengeWindowExpired`). HIDDEN content cannot be challenged, so its window does not lapse while it is hidden: Phase 6 holds the verifier's commitment and re-arms the window (one `challenge_window` at a time) while the content is HIDDEN — landed hidden for `require_review`, or hidden by a member — and a restore to VERIFIED (`MsgModerateContent`) restarts the window at `now + challenge_window`. A pruned record's commitment is released on the next Phase 6 pass; a committee reject settles the verification at once (§6.18).
4. Verify challenger is not the original verifier or the submitting bridge operator (reject with `ErrSelfChallenge`)
5. **Anti-censorship check**: If this content was previously challenged and the challenge was rejected (verifier was right), verify `challenge_cooldown` has elapsed since the last challenge resolution. Reject with `ErrChallengeCooldownActive` if too soon. The fee also escalates: `effective_fee = challenge_fee × 2^(prior_rejected_challenges)` for this content. This makes sustained censorship-by-challenge exponentially expensive while keeping the first legitimate challenge affordable.
6. Escrow `effective_fee` SPARK from challenger to federation module account
6. Content status → CHALLENGED
7. VerificationRecord outcome → CHALLENGED
8. Start Phase 1 (arbiter resolution): set the record's `arbiter_resolution_deadline` = block_time + `arbiter_resolution_window` and clear `arbiter_escalation_deadline`. Add to `ArbiterResolutionQueue`. A new round is refused (`ErrDisputeInProgress`) while an escalation is still open or the previous round's arbiter data has not yet been deleted (its cleanup runs against the prune budget); otherwise old votes would count in the new round and the old round's cleanup would delete the new round's votes.
9. Emit `verification_challenged` event with `content_id`, `challenger`, `verifier`

### 6.24. SubmitArbiterHash (Bridge Operator or Anonymous Member)

Submit an independent hash for quorum-based challenge resolution. Two submission paths: identified (bridge operator signs directly) or anonymous (member submits via x/shield `MsgShieldedExec`).

```protobuf
message MsgSubmitArbiterHash {
  string creator = 1;              // Bridge operator address (identified path) or shield module address (anonymous path)
  uint64 content_id = 2;
  bytes content_hash = 3;          // SHA-256 hash independently computed from content_uri
}
```

**Logic (identified path):**
1. Verify creator holds a non-suspended `BridgeBinding` for the same peer as the challenged content and its `service.Operator` is ACTIVE (i.e., is a live, bonded operator for that peer)
2. Verify creator is not (`SameMember`) the bridge operator who submitted the challenged content, the challenger, or the verifier (reject with `ErrSelfArbiter`) — a party holding a binding for the peer would otherwise vote in its own dispute
3. Verify content is in CHALLENGED or DISPUTED status and the round is open (`ErrArbitrationClosed` otherwise): block time ≤ the record's `arbiter_resolution_deadline`, no quorum stashed yet (the first quorum is final), no open escalation, and the peer is not being removed
4. Verify no existing submission from this operator for this content_id
5. Store `ArbiterHashSubmission` with `operator = creator`
6. Increment `ArbiterHashCounts[(content_id, content_hash)]`
7. If count reaches `arbiter_quorum`: trigger auto-resolution (see Section 3.9.7), add to `ArbiterEscalationQueue`
8. Emit `arbiter_hash_submitted` event

**Logic (anonymous path — dispatched by x/shield after ZK proof verification):**
1. Verify content is in CHALLENGED or DISPUTED status and the round is open (same checks as identified step 3). `IsShieldCompatible` applies the same checks before shield dispatches, so a closed round is rejected without spending module-paid gas. Content id 0 is an ordinary record (`ContentSeq` starts at 0), not a sentinel. The party check of identified step 2 cannot be applied (see Section 3.9.7).
2. x/shield has already verified: trust_level >= ESTABLISHED, nullifier is unique for this content_id
3. Store `ArbiterHashSubmission` with `nullifier` from x/shield context
4. Increment `ArbiterHashCounts[(content_id, content_hash)]`
5. If count reaches `arbiter_quorum`: trigger auto-resolution, add to `ArbiterEscalationQueue`
6. Emit `arbiter_hash_submitted` event

### 6.25. EscalateChallenge (Challenger or Verifier)

Escalate an auto-resolved challenge to the Operations Committee (Phase 2 jury). Either party can escalate if they disagree with the anonymous resolution verdict.

```protobuf
message MsgEscalateChallenge {
  string creator = 1;             // Challenger or verifier address (signer)
  uint64 content_id = 2;
}
```

**Logic:**
1. Verify content is in CHALLENGED or DISPUTED status
2. If the arbiter quorum has stashed an auto-verdict, verify the record's `arbiter_escalation_deadline` (quorum time + `arbiter_escalation_window`, stored on the `VerificationRecord`) has not passed — enforced in the handler even when EndBlocker Phase 8 is behind on its prune budget (`ErrEscalationWindowExpired`). Escalating **before** any quorum is allowed: it skips the arbiter phase and goes straight to the Operations Committee policy, and with no auto-verdict to overturn the escalator always forfeits the escalation fee.
3. Verify creator is the challenger or the verifier for this content (alias-aware: `CanActAs` against the stored addresses, so a party who migrated keys keeps the right and a tombstoned key loses it)
4. Escrow `escalation_fee` SPARK from creator into the federation module account (refunded if the jury overturns the auto-verdict; burned otherwise)
5. Reject double-escalation: an EscalatedChallenge entry must not already exist for this content
6. Snapshot the auto-verdict (`PendingVerifierVerdict`) into a new EscalatedChallenge record keyed by content_id, then clear `PendingVerifierVerdict` on the VerificationRecord so EndBlocker Phase 8 stops the auto-application path. Add the record to the jury-deadline queue at `block_time + challenge_jury_deadline`. The escrowed challenge_fee stays on the module account until the jury verdict lands.
7. No operator report is filed on escalation: the dispute is between verifier and challenger, and the operator's hash may well have been confirmed. The operator is reported where its content is actually falsified — at an arbiter quorum whose hash differs from the content hash, or by a committee verdict that finds the content hash false (below).
8. From here the round belongs to the committee: arbiter votes are refused and the automatic verdict never applies.
9. Emit `challenge_escalated` event with `jury_deadline` + snapshot `auto_verdict`

### 6.25a. ResolveEscalatedChallenge (Operations Committee)

Apply a Phase 2 jury verdict to an open EscalatedChallenge. Signed by the Operations Committee policy address (`commons/operations`).

```protobuf
message MsgResolveEscalatedChallenge {
  string authority = 1;            // Operations Committee policy address (signer)
  uint64 content_id = 2;
  JuryVerdict verdict = 3;         // CHALLENGE_UPHELD / REJECTED / TIMEOUT
  string reasoning = 4;
}
```

**Logic:**
1. Verify signer is x/gov or the Commons Council / Operations Committee **policy** address (`IsCouncilOrCommitteePolicy`). A single committee member cannot sign it: the verdict slashes or pays the verifier and decides who keeps the fees.
2. Verify verdict is CHALLENGE_UPHELD, CHALLENGE_REJECTED, or CHALLENGE_TIMEOUT
3. Verify an EscalatedChallenge entry exists for this content, and that the signer is not (`SameMember`) the challenger, the verifier or the escalator (`ErrConflictOfInterest`)
4. Verify the content is still CHALLENGED or DISPUTED (`ErrArbitrationClosed` otherwise): a settled dispute is never settled again
5. Dispatch to the resolution-verdict logic below (same path the EndBlocker uses on jury-deadline expiry for TIMEOUT). The escrowed challenge fee is zeroed once disbursed, and the round's arbiter escalation-queue entry is dropped
6. File the operator report when the verdict finds the operator's content hash false: CHALLENGED content with CHALLENGE_UPHELD (the verifier had matched the operator), or DISPUTED content with CHALLENGE_REJECTED (the verifier had disagreed with the operator and was right)
7. Compare jury verdict to the snapshot auto-verdict and refund the escalation_fee to the escalator if overturned; burn otherwise
8. Tear down both the EscalatedChallenge entry and its deadline-queue entry
9. Emit `jury_verdict_applied` event with the verdict + reasoning

Any failed side effect (bank send or burn, x/rep outcome / slash / mint / release) fails the tx, so nothing is half-applied and the verdict can be resubmitted; if it never is, the jury-deadline TIMEOUT settles the dispute.

**Resolution verdicts** (same outcomes for both Phase 1 auto-resolution and Phase 2 jury):

- **CHALLENGE_UPHELD** (verifier was wrong):
  1. Verifier slashed `verifier_slash_amount` DREAM: 50% to challenger as bounty (via x/rep), 50% burned
  2. Update verifier: `overturned_verifications++`, `consecutive_overturns++`, `consecutive_upheld = 0`
  3. Apply escalating cooldown: `overturn_cooldown_until = block_time + base_cooldown * 2^(consecutive_overturns - 1)`, capped at 7 days
  4. Update `bond_status` (may transition to RECOVERY or DEMOTED)
  5. Challenger refunded 100% of `challenge_fee`
  6. CHALLENGED content → REJECTED, operator's `content_rejected` incremented (the verifier had matched the operator, so the operator's hash is false too). DISPUTED content → VERIFIED, operator untouched (the verifier had disagreed with the operator, so the operator's hash stands) — except when an arbiter quorum matched neither of them (`quorum_falsified_content`): both were wrong, so the content is REJECTED and the operator counted.

- **CHALLENGE_REJECTED** (verifier was right):
  1. Verifier's `upheld_verifications++`, `consecutive_upheld++`
  2. If `consecutive_upheld ≥ upheld_to_reset_overturns` (default: 3): reset `consecutive_overturns = 0`
  3. Challenger loses fee: 50% to verifier (SPARK reward), 50% burned
  4. CHALLENGED content stays VERIFIED. DISPUTED content → REJECTED and the operator's `content_rejected` incremented (the verifier disagreed with the operator and was right).

- **CHALLENGE_TIMEOUT** (Phase 1: no quorum within `arbiter_resolution_window`):
  1. The EndBlocker settles the record terminally; it does **not** auto-escalate
     (auto-escalation was specified but never implemented, and escalation costs a fee
     nobody has paid). Either party can still escalate voluntarily while the content is
     CHALLENGED/DISPUTED, which is what routes it to Phase 2.
  2. The verifier's committed bond is released and `commitment_released` is stamped on
     the `VerificationRecord`. Before this was implemented the commitment leaked: the
     only release path ran off the `ChallengeWindow` queue, which a disputed record
     never enters.
  3. Terminal status follows the same "no finding was reached" rule as the Phase 2
     timeout above:
     - **CHALLENGED → VERIFIED.** The content was independently verified; a challenge
       that produced no quorum produced no finding, so the verification stands. Settling
       it to UNRESOLVED instead would let anyone permanently demote any verified content
       for the price of one challenge fee, by challenging and then doing nothing.
     - **DISPUTED → UNRESOLVED.** No verification was ever established here — the
       verifier's hash disagreed with the operator's and nobody broke the tie — so there
       is no earlier state to revert to.

- **CHALLENGE_TIMEOUT** (Phase 2: no jury verdict within `challenge_jury_deadline`):
  1. Challenger refunded 50% of `challenge_fee`. 50% burned.
  2. No slash. CHALLENGED content reverts to VERIFIED. DISPUTED content goes to HIDDEN (verifier-vs-operator hash disagreement remains unresolved).
  3. Verifier not penalized (balanced outcome).
  4. Escalator forfeits the escalation_fee (burned — TIMEOUT does not count as "overturning the auto-verdict").

**Escalation fee disposition (Phase 2 only):**
- The jury "overturns" the auto-verdict if the verdicts disagree: auto-verdict said VERIFIER_RIGHT and jury says CHALLENGE_UPHELD, or auto-verdict said VERIFIER_WRONG and jury says CHALLENGE_REJECTED. In either case the escalator gets the escalation_fee back (the escalation was useful — the system would have applied the wrong answer otherwise).
- Same direction or TIMEOUT: escalation_fee is burned (the escalator was wrong or undecided).
- UNSPECIFIED auto-verdict (escalation landed before arbiter quorum): never counts as overturn; fee burned.

**Content status during resolution:**
- During Phase 1 (arbiter quorum) and Phase 2 (jury): content remains in CHALLENGED status. It is excluded from default frontend listings (same visibility as HIDDEN). This prevents users from consuming content whose authenticity is actively disputed.
- During the escalation window (48h after the quorum): content stays CHALLENGED / DISPUTED; the stashed verdict is applied only when the window closes. If escalated, the stash is discarded.
- `MsgModerateContent` is refused during an open dispute (`ErrDisputeInProgress`); the dispute paths own the status until they settle.
- New challenges cannot be filed against CHALLENGED content (already in dispute).

### 6.26. UpdateParams (Governance)

```protobuf
message MsgUpdateParams {
  string authority = 1;            // x/gov module account
  Params params = 2;
}
```

**Logic:**
1. Verify authority is governance module account
2. Validate all params against ranges in Section 4.13
3. **Content type removal check**: If `known_content_types` is being reduced (types removed), scan all `PeerPolicy` records for references to the removed types. Automatically strip removed types from all `inbound_content_types` and `outbound_content_types` lists in affected PeerPolicies. Emit `peer_policy_auto_updated` event for each modified policy. This prevents stale type references from silently blocking content federation.
4. Set params

### 6.27. UpdateOperationalParams (Operations Committee)

```protobuf
message MsgUpdateOperationalParams {
  string authority = 1;
  FederationOperationalParams operational_params = 2;
}
```

**Logic:**
1. Verify authority is x/gov or the Operations Committee **policy** address (`IsCouncilOrCommitteePolicy`) — not a single member, who could otherwise set `content_ttl` to seconds or lift every state-growth limit with no proposal
2. Merge into current Params (only overwrite the operational subset)
3. Run `Params.Validate()` on the merged params, which carries the Section 4.13 range table, so this path can never reach values `MsgUpdateParams` could not
4. Emit `operational_params_updated` event with old and new values for each changed field

### 6.28. UpdatePeerController (Governance)

Change a peer's `controller_group` (the x/commons Group that resolves tier-1 reports against this peer's bridges). Gov-authority only.

```protobuf
message MsgUpdatePeerController {
  string authority = 1;            // x/gov module account
  string peer_id = 2;
  string controller_group = 3;     // New controller group policy address; empty resets to OpsComm default
}
```

**Logic:**
1. Verify authority is governance module account.
2. Verify peer exists and is not REMOVED.
3. If `controller_group` is non-empty, validate via `commonsKeeper.IsGroupPolicyAddress`.
4. Set `peer.controller_group`.
5. Emit a peer-policy/controller-updated event.

**Semantics**: the update applies only to **new** bridge registrations under this peer. Existing bridges keep the controller captured on their `service.Operator` at registration time. Transferring an existing operator's controller requires `service.MsgOpenControllerTransferCase` (separate jury-resolved flow). This split is documented as a feature, not a bug — it prevents gov from mass-rebinding existing operators away from a Group they originally consented to.

### 6.29. ResyncBridgeCount (Dual-Authority: Operations Committee OR Governance)

Re-count the per-peer bridge count by walking `BridgesByPeer` and return it. **Read-only**: there is no stored per-peer counter — `max_bridges_per_peer` is enforced by counting the index itself — so there is nothing to resync. Index repair is `MsgPruneOrphanBindings`' job.

```protobuf
message MsgResyncBridgeCount {
  string authority = 1;            // gov module account OR Operations Committee policy address
  string peer_id = 2;
}
message MsgResyncBridgeCountResponse {
  uint64 new_count = 1;
}
```

**Authorization rationale**: dual-authority because this is recovery cleanup. Gov-only would mean drift sits for weeks during incidents; OpsComm parallel authority lets the operational response happen in hours. Since the message cannot mutate value (only resync the counter), no privilege escalation risk.

### 6.30. PruneOrphanBindings (Dual-Authority: Operations Committee OR Governance)

Re-run the `AfterOperatorDissolved`/`Retired` cleanup logic on any `BridgeBinding` whose referenced `service.Operator` is in a terminal state (`SLASHED`, `RETIRED`, or missing entirely). Recovery path when the fail-soft hook pattern swallowed a panic and left an orphan.

```protobuf
message MsgPruneOrphanBindings {
  string authority = 1;            // gov module account OR Operations Committee policy address
  string peer_id = 2;
}
message MsgPruneOrphanBindingsResponse {
  uint64 pruned = 1;
}
```

**Authorization rationale**: same as ResyncBridgeCount — pure cleanup, no value mutation, dual-authority to enable timely recovery.

**Observability**: orphans are detected by the `orphan-bindings` invariant (Section 14) and signalled to operators via the `federation_hook_failure` event emitted by the fail-soft recover in every hook handler. Each hook body runs in a cache context and commits only if it completes, so a recovered panic leaves no half-applied prune behind (out-of-gas is re-panicked and fails the enclosing transaction rather than being swallowed). Off-chain monitors watch this event and the invariant query, then trigger this recovery message.

### 6.31. RevokeIdentityLink (Governance or Council / Operations Committee policy)

Remove one member's identity link: the remedy for a false bridge attestation once its operator has retired (Section 3.4.1).

```protobuf
message MsgRevokeIdentityLink {
  string authority = 1;            // gov, Commons Council policy or Operations Committee policy
  string local_address = 2;
  string peer_id = 3;
  string reason = 4;               // at most 512 bytes; carried on identity_link_revoked
}
```

**Logic:** verify the authority with `IsCouncilOrCommitteePolicy` (`ErrNotAuthorized` for a single member), bound `reason`, load the link (`ErrIdentityLinkNotFound`), then remove it with its claim/verified/attester indexes, its unverified-expiry entry and its share of `IdentityLinkCount`, and emit `identity_link_revoked`. The member, or the real owner of the remote identity, can link again.

---

## 7. Queries

| Query | Input | Output | Description |
|-------|-------|--------|-------------|
| `GetPeer` | peer_id | Peer | Peer details (includes `controller_group` if set) |
| `ListPeers` | status filter, pagination | []Peer | List peers |
| `GetPeerPolicy` | peer_id | PeerPolicy | Policy for a peer |
| `GetBridgeBinding` | address, peer_id | BridgeBinding | Federation-side binding (endpoint, content counters, `suspended` flag). For live economic state, query `x/service` separately at `(address, service_type=federation-bridge-<protocol>)`. |
| `ListBridgeBindings` | peer_id filter, pagination | []BridgeBinding | List bindings (Phase 7 of the migration enriches with joined `service.Operator` status; current responses carry only the federation-side binding) |
| `GetFederatedContent` | id | FederatedContent | Single content item |
| `ListFederatedContent` | peer_id, content_type, creator_identity, status filters, pagination | []FederatedContent | List federated content |
| `FederatedContentBody` | id | body, media_flags, content_hash | Stored body of one record, including bodies the queries above withhold |

**Media labels.** `media_flags` is computed on `MsgSubmitFederatedContent`, on IBC receive and on genesis import, never set by the submitter. Whenever it is non-zero, `GetFederatedContent` and `ListFederatedContent` return `body = ""` and the body is read through `FederatedContentBody`. Every record with a `content_uri` (all bridged posts) is labelled, so consumers that need the body, such as `sdapverify`'s display check, fetch it there. See [content-scanning.md](content-scanning.md).
| `GetIdentityLink` | local_address, peer_id | IdentityLink | Identity link details |
| `ListIdentityLinks` | local_address or peer_id filter, pagination | []IdentityLink | List identity links |
| `ResolveRemoteIdentity` | peer_id, remote_identity | local_address | Reverse lookup: remote → local. Resolves VERIFIED links only; an unverified claim is not found |
| `GetPendingIdentityChallenge` | claimed_address, peer_id | PendingIdentityChallenge | Pending challenge details |
| `ListPendingIdentityChallenges` | claimed_address filter, pagination | []PendingIdentityChallenge | List pending challenges for an address |
| `GetReputationAttestation` | local_address, peer_id | ReputationAttestation | Cached reputation |
| `ListOutboundAttestations` | peer_id filter, pagination | []OutboundAttestation | Outbound audit trail |
| `VerifierActivity` | address | VerifierActivityView | Read-through projection: federation's slim stored record overlaid with x/rep's shared `RoleActivity` (§4.4). Generic bond state is at `query rep bonded-role ROLE_TYPE_FEDERATION_VERIFIER <addr>`. |
| (use `query rep bonded-roles-by-type ROLE_TYPE_FEDERATION_VERIFIER`) | role_type filter, pagination | []BondedRole | List bonded verifiers (lives in x/rep) |
| `GetVerificationRecord` | content_id | VerificationRecord | Verification record for content |
| `GetEscalatedChallenge` | content_id | EscalatedChallenge | Phase 2 jury lifecycle record. Returns `ErrEscalatedChallengeNotFound` when no jury lifecycle is currently open for the content (no escalation has fired, or the verdict has already been applied). |
| `OperatorRewardPool` | — | balance, cap, headroom, funded_today, daily_funding_cap, inflation_share | Bridge-operator SPARK pool status (§3.9.9). Without it, "eligible but the pool was empty" and "not eligible" are indistinguishable from outside. |
| `Params` | — | Params | Module parameters |

> `GetBridgeOperator` and `ListBridgeOperators` were removed in Phase 7 of the migration. Their replacements are `GetBridgeBinding` and `ListBridgeBindings` above.

---

## 8. IBC Protocol

### 8.1. Port and Channel

- **Port ID**: `federation` (configurable via params)
- **Channel version**: `federation-1`
- **Channel ordering**: UNORDERED (content and reputation queries are independent)

### 8.2. Channel Handshake

On `OnChanOpenInit` / `OnChanOpenTry`:
1. Verify the channel is UNORDERED
2. Verify port is `federation`
3. Verify counterparty port is `federation`
4. Verify channel version matches or is compatible (see Section 8.5)

On `OnChanOpenAck` / `OnChanOpenConfirm`:
1. Verify the counterparty version matches

The handshake deliberately does **not** activate the peer. A completed channel
proves two chains agreed on a transport, not that either one's governance
approved the relationship — and the handshake is driven by whoever runs the
relayer. Activation stays a governance decision via `MsgResumePeer`
(Section 6.4), so bringing up a channel and trusting a peer remain separate
steps with separate authorization.

### 8.3. Packet Types

**Which end identifies the peer.** `Peer.ibc_channel_id` is **this chain's
end** of the federation channel (what `SendFederationPacket` sends on). On
receive (`OnRecvPacket`) the sending peer is resolved from the packet's
**destination** port and channel — this chain's end; the destination port must
be the federation port. The packet's source channel is the sending chain's own
channel id and is never used: any chain can open a channel to the federation
port and name its end after a registered peer's channel, and channel numbers of
two independent chains differ anyway. On acknowledgement and timeout the packet
was sent by this chain, so its **source** channel is this chain's end and
identifies the peer. A REMOVED peer's channel is unknown; a packet from a
SUSPENDED (or PENDING) peer gets an error acknowledgement — suspension blocks
all inbound federation (§6.3).

An acknowledgement that cannot be applied (undecodable, from a channel no
longer bound to a peer, or about a link or peer that changed since) is dropped
with a `federation_ack_dropped` event and **never** returned as an error: an
error fails `MsgAcknowledgement`, and the commitment of a packet the peer
already received could then never be cleared.

```protobuf
message FederationPacketData {
  oneof packet {
    ReputationQueryPacket reputation_query = 1;
    ContentPacket content = 2;
    IdentityVerificationPacket identity_verification = 3;
    IdentityVerificationConfirmPacket identity_confirmation = 4;
  }
}
```

#### ReputationQueryPacket

```protobuf
message ReputationQueryPacket {
  string queried_address = 1;      // Address on the receiving chain
  string requester = 2;            // Address on the sending chain
}
```

**OnRecvPacket** (receiving chain):
1. Resolve the ACTIVE Spark Dream peer from the destination channel; check peer policy `allow_reputation_queries`
2. Look up member via x/rep: trust level, `is_active` (`IsActiveMember` — a zeroed or inactive member reports false), `member_since` (`joined_at`), and per-tag reputations (whole-number scores, sorted by tag, at most 32)
3. Return acknowledgement with `ReputationResponseData`

```protobuf
message ReputationResponseData {
  string address = 1;
  uint32 trust_level = 2;
  bool is_active = 3;
  int64 member_since = 4;
  repeated TagReputation reputations = 5;
}
```

**OnAcknowledgementPacket** (sending chain):
1. Parse `ReputationResponseData` from ack
2. Resolve the answering peer from the acknowledgement's source channel. The
   `ReputationQueryPacket` carries only the requester and the queried address,
   so the channel is the only thing identifying which peer replied.
3. Cap the claim: `local_credit = min(remote_trust_level, global_max_trust_credit)`.
   Applied on write, so the stored value is already safe for any reader — a
   consumer that forgot to cap would otherwise import the peer's own trust
   level. `global_max_trust_credit` is the single knob; there is no per-peer
   cap and no separate discount rate.
   An inactive member (`is_active = false`) is credited 0.
4. Write only if the query's premises still hold when the answer lands: the
   peer is ACTIVE, `resp.address` equals the queried address, and the
   requester's identity link to it is still VERIFIED (otherwise the ack is
   dropped). Store the ReputationAttestation keyed `(local_address, peer_id)`
   with `peer_id` populated and `expires_at` = now + `attestation_ttl`, add to
   `AttestationExpirationQueue` (replacing any earlier entry)
4. Emit `reputation_attested` event

**OnTimeoutPacket** (sending chain):
1. Emit `reputation_query_timeout` event with `peer_id`, `queried_address`, `requester`
2. No automatic retry — user must submit a new `MsgRequestReputationAttestation`

#### ContentPacket

```protobuf
message ContentPacket {
  string content_type = 1;
  string remote_content_id = 2;
  string creator = 3;
  string creator_name = 4;
  string title = 5;
  string body = 6;
  string content_uri = 7;
  int64 created_at = 8;
  bytes content_hash = 9;          // SHA-256 hash of original content
  bytes protocol_metadata = 10;    // Protocol-specific metadata (e.g., chain-specific tags, categories)
  string license = 11;             // License on the sending chain: "CC0-1.0" for Spark Dream content
}
```

**OnRecvPacket** (receiving chain):
1. Identify the source peer from the **destination** channel (this chain's end); it must be ACTIVE
2. Validate against peer policy: content type allowed; `creator` not in `blocked_identities` (`ErrIdentityBlocked` — Operations Committee blocks apply federation-wide, §14.4)
   - 2b. `license` must be `CC0-1.0` or `PDM-1.0`, else `ErrLicenseNotAccepted`. A packet from a peer on a binary predating the field carries no license and is refused: the receiver cannot know the content is public domain.
   - 2c. `content_hash` must be a 32-byte SHA-256 digest (`ErrInvalidContentHash`); `creator` and `remote_content_id` at most 512 bytes (`ErrInvalidInboundField` — identifiers are refused, not cut). `MsgFederateContent` refuses a non-32-byte hash on the sending side too.
3. Charge the peer's `inbound_rate_limit_per_epoch` sliding window (§10.2); over it, an error ack (the counter rolls back with the failed receive). This runs before the duplicate check so a peer replaying hashes it already sent spends its own budget on them.
3b. Check `ContentByHash` for duplicates — idempotent success if the same hash already anchors a live record (an entry whose record was pruned counts as absent)
4. Charge the global `max_inbound_per_block` cap; over it, an error ack. Only new content is charged to the global cap (FED-205): replays are charged to the sending peer's window alone, so one peer's replays cannot consume the block's budget and starve the other peers.
5. Store `content_hash` from the packet directly (hash covers full source content, computed by the sending chain). Truncate `body` to `max_content_body_size`, `content_uri` to `max_content_uri_size`, `protocol_metadata` to `max_protocol_metadata_size`, `title` to 512 bytes and `creator_name` to 256 bytes — text always on a rune boundary, so stored strings stay valid UTF-8 (truncation is for storage only — hash covers full content)
6. Store as FederatedContent with computed `expires_at`, add to `ContentExpirationQueue`, `ContentByCreator`, `ContentByHash`
7. Return success/rejection ack

**OnTimeoutPacket** (sending chain):
1. Emit `content_send_timeout` event with `peer_id`, `content_type`, `remote_content_id`
2. No automatic retry — content is considered undelivered. Bridge operators or the module can retry by sending a new packet.

#### IdentityVerificationPacket (Two-Phase Protocol)

Cross-chain identity verification uses a two-phase protocol that proves key ownership. The user must sign a transaction on the remote chain — the signature on that transaction IS the proof.

**Phase 1: Challenge Delivery**

When a user on Chain A calls `MsgLinkIdentity`, Chain A sends a challenge to Chain B:

```protobuf
message IdentityVerificationPacket {
  string claimed_address = 1;      // Address on Chain B being claimed
  string claimant_address = 2;     // Address on Chain A making the claim
  bytes challenge = 3;             // Random 32-byte challenge
}
```

**OnRecvPacket** on Chain B:
1. Check `claimed_address` is a well-formed local address with an x/auth account — if not, ack with `exists = false` and store nothing. `claimant_address` (≤ 512 bytes) and `challenge` (1–64 bytes) are bounded.
2. Refuse (error ack, `ErrTooManyChallenges`) when the peer already has `MaxPendingChallengesPerPeer` (10,000) challenges pending. Otherwise store a `PendingIdentityChallenge` keyed by `(claimed_address, sending_chain_peer_id)` with expiry = block_time + `challenge_ttl`, indexed in the expiry queue the EndBlocker range-walks
3. Ack with `exists = true` (challenge stored, awaiting user confirmation)
4. Emit `identity_challenge_received` event so frontends can notify the user

```protobuf
message IdentityVerificationAck {
  bool exists = 1;                 // Whether claimed_address exists on Chain B
}
```

**OnAcknowledgementPacket** on Chain A:
1. If `exists = false`, revoke the link (remote address doesn't exist): it is deleted with its reverse-index and unverified-expiry entries and its share of `IdentityLinkCount`, and `identity_link_revoked` (reason "remote address does not exist") is emitted — no REVOKED record is retained, as with peer removal. Only the link this packet was sent for (same remote identity and challenge, still UNVERIFIED) is touched.
2. If `exists = true`, link remains UNVERIFIED — waiting for Phase 2

**Phase 2: User Confirmation**

The user who controls `claimed_address` on Chain B signs a `MsgConfirmIdentityLink` transaction. The signature on this transaction proves they control the private key for `claimed_address`.

```protobuf
message MsgConfirmIdentityLink {
  string creator = 1;             // Must be the claimed_address (signer proves key ownership)
  string claimant_chain_peer_id = 2; // Peer ID of the chain that sent the challenge
}
```

**Logic** on Chain B:
1. Look up `PendingIdentityChallenge` for `(creator, claimant_chain_peer_id)` — reject with `ErrNoPendingChallenge` if not found
2. Verify challenge has not expired — reject with `ErrChallengeExpired` if past `expires_at`
3. The fact that `creator` signed this transaction proves they own the private key for `claimed_address` — no separate signature verification needed
4. Send `IdentityVerificationConfirmPacket` to Chain A via IBC:

```protobuf
message IdentityVerificationConfirmPacket {
  string claimed_address = 1;      // Address on Chain B (confirmed)
  string claimant_address = 2;     // Address on Chain A
  bytes challenge = 3;             // Echoed challenge (for matching)
  bool confirmed = 4;             // Always true (only sent on successful confirmation)
}
```

   If the send fails the transaction fails: the confirmation is never lost silently.
5. Keep the `PendingIdentityChallenge` until it expires (Phase 4), so a confirmation whose packet times out can be re-sent by submitting `MsgConfirmIdentityLink` again. The peer must be ACTIVE.
6. Emit `identity_challenge_confirmed` event

**OnRecvPacket** on Chain A (receiving confirmation):
1. Match the `challenge` and `claimant_address` against the pending IdentityLink. A repeat confirmation of a link already VERIFIED is a no-op success.
2. Refuse (`ErrRemoteIdentityAlreadyClaimed`) when the remote identity is already verified to another local address; other members' unverified claims to it stay until their TTL.
3. Upgrade IdentityLink status to VERIFIED, set `verified_at` = block_time, and record it in `IdentityLinksByRemote`
4. Remove from `UnverifiedLinkExpirationQueue`
5. Emit `identity_verified` event

**Timeout handling:**
- Phase 1 timeout (challenge delivery): Emit `identity_verification_timeout` event. Link remains UNVERIFIED. The timeout callback re-sends the same challenge while the link (unchanged and still UNVERIFIED, peer ACTIVE) has fewer than 3 deliveries (`IdentityLink.verification_attempts`, 1 at link time); after the third, emit `identity_verification_failed` and the link stays UNVERIFIED until pruned by TTL.
- Phase 2 timeout (confirmation delivery): Emit `identity_confirmation_timeout` event on Chain B. User can re-submit `MsgConfirmIdentityLink` which sends a new confirmation packet.
- Challenge expiry: If the user on Chain B doesn't confirm within `challenge_ttl` (default 7 days), the `PendingIdentityChallenge` is pruned by EndBlocker. The link on Chain A remains UNVERIFIED and will be pruned by `unverified_link_ttl`.

**Why this proves ownership:** The security comes from the Tendermint/CometBFT transaction signing model. `MsgConfirmIdentityLink` is a standard Cosmos SDK transaction signed by `creator`. The chain verifies the signature against `creator`'s public key before executing the message. If the signature doesn't match, the transaction is rejected at the ante handler level. Therefore, successful execution of this message is proof that the signer controls the private key for `claimed_address`.

### 8.4. Packet Timeout Configuration

All outbound IBC packets use the `ibc_packet_timeout` parameter (default: 10 minutes) as the timeout duration. This is set relative to the sending chain's block time when the packet is created.

**Timeout behavior by packet type:**

| Packet Type | On Timeout | Retry? |
|-------------|-----------|--------|
| `ReputationQueryPacket` | Emit event, no state change | Manual (user re-submits `MsgRequestReputationAttestation`) |
| `ContentPacket` | Emit event, content not delivered | Manual (bridge or module re-sends) |
| `IdentityVerificationPacket` | Emit event, link stays UNVERIFIED | Automatic on next block if link still exists; give up after 3 attempts, emit `identity_verification_failed` |

Identity verification is the only packet type with automatic retry, because it is triggered by user action (`MsgLinkIdentity`) and the user cannot easily re-trigger verification without unlinking and re-linking.

### 8.5. Channel Version Compatibility

If `ibc_channel_version` is updated via governance (e.g., from `federation-1` to `federation-2`):

1. **Existing channels remain open** with their original version. They continue to function with the packet format they were opened with.
2. **New `RegisterPeer` calls** create channels with the new version.
3. **`OnChanOpenTry` version negotiation**: If the counterparty proposes a different version, accept if the proposed version is in the set of supported versions (the module maintains a hardcoded list: `["federation-1"]` at launch, extended via chain upgrades).
4. **`OnRecvPacket` compatibility**: The module inspects the channel version to determine packet format. If a new packet type is added in `federation-2`, it is simply ignored by `federation-1` receivers (the `oneof` will have no matching case, and the packet is acked with an error).
5. **Migration**: To upgrade an existing peer to a new channel version, the Operations Committee should: (a) register a new IBC channel with the new version, (b) update the peer's `ibc_channel_id`, (c) close the old channel. This is a manual process — no automatic migration.

---

## 9. EndBlocker

The EndBlocker handles periodic cleanup and monitoring. All pruning phases share a single `pruned` counter capped at `max_prune_per_block` to bound gas consumption. Phases execute in order; if the cap is reached, remaining work is deferred to the next block.

### Phase 1: Prune Expired Federated Content

Walk `ContentExpirationQueue` from earliest entry. For each entry where `expires_at <= block_time`:
1. Delete FederatedContent from primary store and all indexes (`ContentByPeer`, `ContentByType`, `ContentByCreator`, `ContentByHash` — the hash entry only while it still names this record)
2. Delete the expiration queue entry
3. Increment `pruned` counter
4. Stop when `pruned >= max_prune_per_block` or queue is exhausted

This is O(expired_count) per block, not O(total_content).

### Phase 2: Prune Expired Reputation Attestations

Walk `AttestationExpirationQueue` from earliest entry. For each entry where `expires_at <= block_time`:
1. Delete ReputationAttestation from primary store
2. Delete the expiration queue entry
3. Emit `reputation_expired` event
4. Increment `pruned` counter

### Phase 3: Prune Expired Unverified Identity Links

Walk `UnverifiedLinkExpirationQueue` from earliest entry. For each entry where the expiry time <= block_time:
1. Look up the IdentityLink — if still UNVERIFIED, delete it from `IdentityLinks` and `IdentityClaimsByRemote`, decrement `IdentityLinkCount`
2. If the link was already VERIFIED (verification completed before TTL), just remove the queue entry
3. Emit `identity_link_expired` event for deleted links
4. Increment `pruned` counter

### Phase 3b: Withdraw Slashed Operators' Identity Attestations

Walk `AttesterRevocations` (queued by `AfterOperatorDissolved`, Section 3.4.1). For each `(operator, peer_id)`, walk `IdentityLinksByAttester` at that prefix and return each link still VERIFIED and `attested_by` that operator to UNVERIFIED: remove it from the verified indexes, clear `attested_by`/`attestation_evidence`/`verified_at`, set `unverified_expires_at = now + unverified_link_ttl` with its `UnverifiedLinkExp` entry, and emit `identity_attestation_revoked`. One unit of `max_prune_per_block` per link; the queue entry is removed once its prefix is empty, so a large set resumes next block.

### Phase 4: Prune Expired Identity Challenges

Range-walk the `PendingIdChallengeExp` expiry queue up to `block_time` and delete each expired challenge with its index entries (the walk's cost is the number of challenges that actually expired, not the number pending — inbound challenges are attacker-influenced). An entry whose challenge was since replaced with a later expiry is dropped without touching the challenge. Increment `pruned` counter. Emit `identity_challenge_expired` event for each.

> **EndBlocker numbering.** The original Phase 5 (Release Unbonded Bridge Stakes) was removed in the federation→service migration; x/service's EndBlocker now owns operator-bond release via its `UnderfundedQueue`/unbonding-period accounting, and federation prunes affected bindings reactively from `AfterOperatorRetired` / `AfterOperatorDissolved` hooks (Section 7). The phase numbering below was compacted afterwards — what the early spec called Phases 6–13 are now Phases 5–12.

### Phase 5: Expire Unverified Content

Walk `VerificationWindowQueue` from earliest entry. For each entry where `expires_at <= block_time`:
1. Look up FederatedContent — if still `PENDING_VERIFICATION`, set status to `HIDDEN`
2. Increment the submitting bridge operator's `content_unverified` counter
3. Delete the queue entry
4. Emit `content_verification_expired` event
5. Increment `pruned` counter

Unverified content stays in storage (queryable) but is excluded from default frontend listings.

### Phase 6: Release Verifier Bond Commitments

Walk `ChallengeWindowQueue` from earliest entry. For each entry where `challenge_window_ends <= block_time`:
1. Look up VerificationRecord — if outcome is still `PENDING` (no challenge filed) and the content is **HIDDEN** (awaiting `require_review`, or hidden by a member), nobody could challenge it: keep the commitment, move `challenge_window_ends` to `block_time + challenge_window` and re-queue it (FED-104). `MsgModerateContent` restoring it to VERIFIED restarts the window at `now + challenge_window`; once it is pruned the next pass releases it.
   If outcome is still `PENDING` and the content is **REJECTED** (a committee reject that reached the record before `MsgModerateContent` settled it, §6.18): set outcome to `OVERTURNED`, release the committed bond and emit `verification_rejected`; no `unchallenged_verifications` credit and no slash (FED-202).
   Otherwise, if outcome is still `PENDING`:
   - Set outcome to `CONFIRMED`
   - Release verifier's committed bond: `total_committed_bond -= committed_amount`
   - Increment verifier's `unchallenged_verifications`
2. Delete the queue entry
3. Increment `pruned` counter

### Phase 7: Expire Arbiter Resolution Windows

Walk `ArbiterResolutionQueue` from earliest entry. For each entry where `arbiter_resolution_deadline <= block_time`:
0. Act only on the entry written for the record's current round (its key equals the record's `arbiter_resolution_deadline`). An entry left over from an earlier round of the same content is dropped untouched; a missing record means peer removal already cleaned up.
1. If no quorum was reached (no stashed auto-verdict and no open escalation) and the content is still CHALLENGED / DISPUTED — a no-finding exit:
   - Release the verifier's commitment and stamp `last_challenge_resolved_at`
   - Settle the content: CHALLENGED reverts to VERIFIED, DISPUTED goes to UNRESOLVED
   - Disburse the escrowed challenge fee by the jury-TIMEOUT rule: half refunded to the challenger (odd unit included), half burned; the record's escrow is zeroed. (It used to stay in the module account forever.) This also holds when the content record was TTL-pruned during the dispute (Phase 1 does not check for one): the record's escrow is then the only trace and is split all the same.
   - Emit `arbiter_resolution_expired` event
2. Clean up `ArbiterHashSubmissions` and `ArbiterHashCounts` for this content_id, each deletion charged to the prune budget. If the budget runs out the entry stays and the next block resumes the cleanup (step 1 does not repeat: the content is no longer in dispute). The set is finite and closed — no vote is accepted after the deadline — so the cleanup converges.
3. Delete the queue entry
4. Increment `pruned` counter

### Phase 8: Finalize Auto-Resolutions

Two sub-passes share the `pruned` budget:

**Sub-pass A: `ArbiterEscalationQueue`**. Walk from earliest entry. For each entry where `arbiter_escalation_deadline <= block_time`:
1. Apply any stashed `PendingVerifierVerdict` on the VerificationRecord — only when the entry's key equals the record's `arbiter_escalation_deadline`, no EscalatedChallenge is open (an escalated dispute is settled only by the committee or its TIMEOUT), and the content is still CHALLENGED / DISPUTED. No-op otherwise. The escrowed challenge fee is zeroed once disbursed:
   Both verdicts are reported to x/rep via `RecordRoleOutcome(ROLE_TYPE_FEDERATION_VERIFIER, addr, "federation_verify", upheld)`. Rep owns the consequence: the per-kind upheld/overturned counters, `epoch_appeals_resolved`, the accuracy ring, the verdict streaks, the overturn cooldown, and streak demotion. Federation writes none of it and reads the results back only for its event payloads.
   - **VERIFIER_RIGHT (CHALLENGE_REJECTED)**: report an upheld verdict; rep bumps the upheld counter and `consecutive_upheld`, and resets `consecutive_overturns` once the streak reaches the role's configured `upheld_to_reset_overturns`. Increment `prior_rejected_challenges` so the next challenger pays the escalating fee. CHALLENGED content → VERIFIED; DISPUTED content → REJECTED with the operator's `content_rejected` incremented. Disburse the escrowed challenge fee 50/50 (verifier as SPARK reward / burn — odd unit rounds to verifier). Emit `challenge_rejected`.
   - **VERIFIER_WRONG (CHALLENGE_UPHELD)**: report an overturned verdict; rep bumps the overturned counter and `consecutive_overturns`, resets `consecutive_upheld`, sets `overturn_cooldown_until` via `base * 2^(consecutive_overturns - 1)` capped at 7 days (the escalation the role opts into through `BondedRoleConfig.overturn_cooldown_escalates`), and demotes the bond once the overturn streak crosses the threshold. Slash `verifier_slash_amount` DREAM from the bond (burned) and mint half-slash bounty back to the challenger (net: 50% to challenger, 50% burned); `SlashBond` stamps `last_slash_epoch = current_reward_epoch`, which disqualifies the verifier from that epoch's payout. CHALLENGED content → REJECTED with the operator's `content_rejected` incremented; DISPUTED content → VERIFIED when the quorum hash is the operator's, REJECTED (operator counted) when it matches neither side. Refund 100% of the escrowed challenge fee to the challenger. Emit `challenge_upheld` + `verifier_cooldown_applied`.
2. Stamp `last_challenge_resolved_at = block_time` and reset `pending_verifier_verdict` to UNSPECIFIED (re-org safety).
3. Clean up `ArbiterHashSubmissions` and `ArbiterHashCounts` for this content_id against the prune budget (resumed next block if it runs out, as in Phase 7).
4. Delete the queue entry.
5. Increment `pruned` counter.

**Sub-pass B: `EscalatedChallengeDeadline`**. Walk from earliest entry. For each entry where `jury_deadline <= block_time`:
1. Apply `JURY_VERDICT_CHALLENGE_TIMEOUT` via the same path `MsgResolveEscalatedChallenge` uses: half-refund/half-burn the escrowed challenge fee, revert content to VERIFIED (CHALLENGED) or HIDDEN (DISPUTED), no slash, no counter penalty.
2. Burn the escrowed escalation fee (TIMEOUT never counts as an overturn, so the escalator forfeits).
3. Remove both the `EscalatedChallenge` entry and its deadline-queue entry.
4. Emit `challenge_timeout`.
5. Increment `pruned` counter.

Every EndBlocker settlement (the Phase 7 no-quorum expiry, the Phase 8 automatic verdict and the jury TIMEOUT) runs in its own cache context and commits only when every side effect succeeded. When one fails (a challenger refund bank send, a burn, an x/rep slash / mint / outcome / release), nothing of the settlement commits: the escrowed fees stay on the records (the escrow-solvency invariant keeps holding), the content stays in dispute, and the record is queued in `SettlementRetryQueue` with `settlement_retry_kind`, `settlement_attempts` and `settlement_retry_at = now + 300 s × 2^(attempt-1)` (`settlement_failure`: content_id, step, attempt, retry_at, error). The original queue entry is consumed (a failed TIMEOUT drops its jury-deadline entry; the escalation itself stays open), so the walk keeps draining. After `MaxSettlementAttempts = 5` failures the record leaves the retry queue (`settlement_abandoned`) and keeps its escrow until peer removal refunds it or, for a TIMEOUT, `MsgResolveEscalatedChallenge` settles it. The tx path (`MsgResolveEscalatedChallenge`) fails instead, rolling everything back.

**Phase 8a: Retry failed settlements.** Walk `SettlementRetryQueue` up to the block time (charged to the prune budget). A stale entry (record gone, or settled by another path, which clears the retry fields) is dropped; otherwise the owed settlement re-runs in a cache context with the same guards (no verdict stashed / no open escalation / still in dispute), so a retry after another path settled the dispute is a no-op. Success clears the retry fields; failure re-queues with the next backoff or abandons.

**Phase 8b: Retry pending operator reports.** Walk `PendingChallengeReports` (charged to the prune budget) and re-file each owed operator report with its original dedupe key. A filed report stores its id in `challenge_report_id` and leaves the queue; one still rate-limited stops the walk (the limit is per caller, so every later entry would be refused too); a record or content that is gone, or an error that cannot succeed later (operator no longer in x/service), drops the entry with a `federation_hook_failure` event.

### Phase 9: Process Peer Removal Queue

Each entry in `PeerRemovalQueue` stores a `PeerRemovalState` that tracks cleanup progress with a cursor:

```protobuf
message PeerRemovalState {
  int64 removed_at = 1;
  uint64 last_pruned_content_id = 2;   // Cursor: resume content deletion from here
  bool content_done = 3;
  bool links_done = 4;
  bool attestations_done = 5;
  bool outbound_done = 6;
  bool bridges_done = 7;
  bool policy_done = 8;
}
```

For each peer in `PeerRemovalQueue` (bounded by remaining prune budget):
1. **Content cleanup (cursor-based):** Walk `ContentByPeer` index starting from `last_pruned_content_id + 1`. For each content item, first delete its arbiter submissions and tallies against the prune budget (a content with more than the remaining budget resumes next block), then, before deleting:
   - If content is in CHALLENGED or DISPUTED status: cancel the dispute. Refund any escrowed `challenge_fee` to the challenger. Release verifier's `committed_bond`. Refund an open jury escalation's fee to the escalator and delete the `EscalatedChallenge`. Delete associated `VerificationRecord` and `ArbiterHashSubmissions`. Emit `challenge_cancelled_peer_removed` event. Queue entries keyed on deadlines the record does not store (`ArbiterResolutionQueue`, `ArbiterEscalationQueue`, `VerificationWindowQueue`) are left to drain: their walks no-op on a missing record or content, and content ids are never reused.
   - If content is VERIFIED with active challenge window: release verifier's committed bond, delete `VerificationRecord` and `ChallengeWindowQueue` entry.
   - Delete the content from primary store and all indexes.
   Update `last_pruned_content_id` to the last deleted ID. Set `content_done = true` when the index walk finds no more items. This guarantees O(N) total operations across all blocks, not O(N^2).
2. **Identity links** (if `content_done` and budget remains): Walk `IdentityClaimsByRemote` under the peer prefix (every link, verified or not); delete each link, its claim, reverse-index and unverified-expiry entries, and decrement `IdentityLinkCount`. Emit `identity_link_revoked` for each verified link. Then delete the peer's `PendingIdentityChallenges`. Set `links_done = true`.
3. **Reputation attestations** (if `links_done`): Delete all for this peer, found through the `(peer_id, local_address)` index `RepAttestationsByPeer` (so only this peer's entries are visited), with their `AttestationExpirationQueue` entries. Set `attestations_done = true`.
4. **Outbound attestations** (if `attestations_done`): Delete all for this peer. The store has no peer index, so the walk is cursor-based: `last_pruned_content_id` (spent once `content_done`, reset to 0 on entering step 2) holds the next outbound attestation id, and every visited entry consumes budget. Set `outbound_done = true`.
5. **Bridge bindings** (if `outbound_done`): by `MsgRemovePeer`'s step-3 precondition, peers reach this phase only after their bindings have been unbound via x/service (or force-dissolved by gov bundle). Any remaining bindings here are orphans whose `service.Operator` already moved to `RETIRED`/`SLASHED` — federation deletes them with both reverse-index entries (`BridgesByPeer` and `BindingsByOperator`), each charged to the prune budget; x/service owns bond accounting. Set `bridges_done = true` once none remain.
6. **Peer policy** (if `bridges_done`): Delete. Set `policy_done = true`.
7. If ALL flags are true, delete the Peer record itself and remove from `PeerRemovalQueue`. Emit `peer_cleanup_complete` event.
8. If budget exhausted at any step, save cursor state — remaining work resumes from exactly where it left off next block.

### Phase 10: (retired) Verifier Epoch Rewards

Federation's EndBlocker no longer has a verifier reward phase. Verifier pay —
the SPARK pool share **and** the DREAM stipend — is distributed by x/rep's
`DistributeVerifierRewards` on its own EndBlocker, because the payout is
scored from the shared `RoleActivity` record x/rep owns and a distribution
resets that record's per-epoch counters. See Section 3.9.4.

What x/rep does at each `verifier_reward_epoch_blocks` boundary:

1. Walk `BondedRoles` under `ROLE_TYPE_FEDERATION_VERIFIER` and apply the
   eligibility gates in order: `EligibleForRole` (NORMAL / RECOVERY, or UNBONDING with staying bond ≥ `min_verifier_bond`);
   `epoch_actions["federation_verify"] >= min_epoch_verifications`; windowed
   accuracy ≥ `min_verifier_accuracy`; no slash stamped in the window being
   paid for. That last gate is a window test, not `last_slash_epoch ==
   current_epoch`: the distribution runs at the boundary of epoch N but the
   counters accrued in epoch N-1, so it accepts either. See the RoleActivity
   section of [x-rep-spec.md](x-rep-spec.md).
2. Score each eligible verifier `1 + accuracy * sqrt(epoch_appeals_resolved)`
   and pay the SPARK pool out pro-rata. SPARK is paid straight out even in
   RECOVERY — it reimburses gas already spent, and withholding it would make
   recovery hardest exactly when the holder can least fund the work.
3. Mint the flat `verifier_dream_reward` per eligible verifier, scaling all of
   them down equally if the roster would breach
   `max_verifier_dream_mint_per_epoch`. For a RECOVERY verifier below
   `min_bond` (read from the role's `BondedRoleConfig`, which federation
   write-throughs from `min_verifier_bond`), re-lock the smaller of
   `(reward, min_bond - current_bond)` via `IncreaseBond` — crossing
   `min_bond` flips RECOVERY → NORMAL. A per-verifier auto-bond failure logs
   and leaves the reward as available balance rather than aborting the
   distribution for everyone else.
4. Record `last_reward_epoch` + `cumulative_rewards` on the BondedRole.
5. Reset per-epoch counters on EVERY verifier, eligible or not, via
   `ResetRoleEpochCounters` — otherwise an ineligible verifier carries stale
   epoch activity into the next window.

`last_active_epoch` and `consecutive_inactive_epochs` are maintained by
`repKeeper.RecordActivity`, called on every successful `MsgVerifyContent`.

### Phase 11: Bridge Binding Monitoring

This phase checks binding-level activity. To bound gas cost, it processes at most `max_bridges_per_peer × number_of_active_peers` bindings (still a small number under any realistic deployment). Bindings that were checked recently (within the last `bridge_inactivity_threshold / 2` epochs) are skipped, ensuring O(stale_bindings) work per block, not O(total_bindings).

For each non-suspended binding checked:
1. If `last_submission_at` is set and `(block_time - last_submission_at) / epoch_duration > bridge_inactivity_threshold`, emit `bridge_inactive_warning` event.

Stake/bond monitoring is owned by `x/service` — it tracks `min_bond` violations against `ServiceTypeConfig` and fires `AfterOperatorUnderfunded` directly. Federation's `suspended` flag on the binding reflects that signal, so a stale binding under an underfunded operator is naturally inactive (`MsgSubmitFederatedContent` rejects on the suspended check).

### Phase 12: Clean Stale Rate Limit Counters

Delete `InboundRateLimits` and `OutboundRateLimits` entries where `window_start + 2 * rate_limit_window < block_time`. This is bounded by the number of active peers (small).

---

## 10. Business Logic

### 10.1. Trust Capping

When a reputation attestation arrives, the receiving chain caps the peer's
claim at what it is willing to credit. The cap is applied **on write**, in
`OnAckReputationQuery`, so the stored `local_trust_credit` is already safe for
any reader — a consumer that forgot to cap cannot import a peer's own trust
level:

```go
// keeper_ibc.go, OnAckReputationQuery
discountedTrust := resp.TrustLevel
if discountedTrust > params.GlobalMaxTrustCredit {
    discountedTrust = params.GlobalMaxTrustCredit
}
```

`global_max_trust_credit` defaults to `1` — PROVISIONAL-equivalent, however
high the peer rates the member. `remote_trust_level` is stored alongside,
unmodified, so the peer's original claim stays auditable.

**There is deliberately no discount rate and no per-peer cap.** Both existed
and both were removed:

- `params.trust_discount_rate` (a LegacyDec percentage) was redundant with the
  cap. Over a 4-level trust ladder, multiplying by 0.5 and then clamping to 1
  is just clamping to 1 for every input the clamp does not already dominate —
  two knobs describing one decision, with the percentage contributing nothing
  a reader could predict from its value alone.
- `PeerPolicy.max_trust_credit` was never read. It was written by
  `MsgUpdatePeerPolicy` and stored, but no code path consulted it, so a peer
  policy that set it to 3 was silently capped at the global 1 anyway.

Removing both leaves one knob that means exactly what it says. Since the
imported credit is advisory (see §10.2 — nothing grants a permission from it),
a single global ceiling is the whole of the policy.

With the default `global_max_trust_credit = 1`:
- Remote NEW (0) → local credit 0
- Remote PROVISIONAL (1) → local credit 0
- Remote ESTABLISHED (2) → local credit 1 (PROVISIONAL equivalent)
- Remote TRUSTED (3) → local credit 1 (capped)
- Remote CORE (4) → local credit 1 (capped)

This means cross-chain reputation can provide at most a PROVISIONAL-equivalent signal. Full trust must be earned locally.

### 10.2. Content Rate Limiting

Rate limits are enforced at two levels using a **sliding window** model:

**Global per-block limit** (`max_inbound_per_block`):
- Tracked in transient store (reset each block automatically)
- Incremented on each `MsgSubmitFederatedContent` and each `OnRecvPacket` for content
- If the counter reaches `max_inbound_per_block`, subsequent content submissions in the same block are rejected with `ErrRateLimitExceeded`

**Per-peer sliding window** (`inbound_rate_limit_per_epoch`):
- Tracked in persistent `InboundRateLimits` store, keyed by `(peer_id, window_start)`
- `window_start` is computed as `block_time - (block_time % rate_limit_window)` where `rate_limit_window` is a governance parameter (default: 86400 seconds / 24 hours)
- On each inbound content item, the counter for the current window AND the previous window are consulted:
  ```
  current_count = InboundRateLimits[(peer_id, current_window_start)]
  prev_count = InboundRateLimits[(peer_id, prev_window_start)]
  elapsed_fraction = (block_time - current_window_start) / rate_limit_window
  effective_count = current_count + prev_count * (1 - elapsed_fraction)
  ```
- If `effective_count >= inbound_rate_limit_per_epoch`, reject with `ErrRateLimitExceeded`
- This sliding window prevents the epoch boundary burst attack: submitting N items at 23:59:59 and N more at 00:00:00 is caught because the previous window's count is still weighted.

**Implementation note (consensus determinism):** The `effective_count` computation involves fractional arithmetic, but the rate-limit collections store `uint64`. To avoid precision loss and ensure all nodes compute identical results, use integer-only arithmetic: `effective_count = current_count + (prev_count * remaining_seconds) / window_seconds` where `remaining_seconds = rate_limit_window - (block_time - current_window_start)`. This avoids floating-point entirely. All division is integer floor division (truncating). This matches the `cosmossdk.io/math.LegacyDec` pattern used elsewhere in the codebase for deterministic fixed-point arithmetic.

**Stale counter cleanup**: EndBlocker Phase 12 removes counters older than 2 windows.

### 10.3. Outbound Rate Limiting

Outbound rate limits prevent a single chain from flooding IBC channels or being used as a spam amplifier.

**Global per-block limit** (`max_outbound_per_block`):
- Tracked in transient store (reset each block automatically)
- Incremented on each `MsgFederateContent` that successfully sends a `ContentPacket`
- If the counter reaches `max_outbound_per_block`, subsequent federation requests in the same block are rejected with `ErrRateLimitExceeded`

**Per-peer sliding window** (`outbound_rate_limit_per_epoch`):
- Uses the same sliding window model as inbound rate limiting (Section 10.2)
- Tracked in persistent `OutboundRateLimits` store, keyed by `(peer_id, window_start)`
- Prevents a burst of federation requests to a single peer at epoch boundaries

Outbound rate limits do NOT apply to `MsgAttestOutbound` — that message records content already published by a bridge and does not generate IBC packets.

### 10.4. Bridge Slashing

Bridge operators can be slashed for:
- Submitting fabricated content (content that doesn't exist on the source)
- Spamming (excessive submissions beyond rate limits)
- Protocol violations (malformed data, incorrect translations)
- Relaying content from blocked identities

**All slashing flows through `x/service`.** Federation has no direct slash message; `MsgSlashBridge` and `MsgRevokeBridge` were deleted in Phase 4 of the migration. The paths are:

1. **Community-reported misbehavior**: any qualifying reporter calls `service.MsgReportOperator(operator, service_type, slash_bps, evidence_uri)` (posts `report_deposit` SPARK as an anti-griefing bond). Federation does not see the report directly; the peer's controller — `peer.controller_group` if set, Operations Committee by default (Decision 2) — resolves it via `service.MsgResolveReport(T1_SLASH)` within the per-service-type `unilateral_slash_cap_bps` (default 5% of current bond, bounded by `tier1_aggregate_cap_bps` over ~90d). Slashes larger than the unilateral cap, or contested by the operator, escalate to an x/rep jury via `MsgResolveReportByJury`.
2. **Challenge-derived slashes** (Section 3.9.7): when an arbiter quorum or jury upholds a challenge against an operator's content, federation files a system report on the operator's behalf via `serviceKeeper.OpenSystemReport(callerModuleAddr=federationModuleAccount, operator, service_type, slash_bps=ChallengeDefaultSlashBps, dedupeKey)`. The same controller-resolves / cap-bounded / jury-escalation pipeline applies. `ReportTimeoutAction=ESCALATE` on all four federation-bridge `ServiceTypeConfigs` ensures a silent controller cannot stall a slash for more than one timeout window.
3. **Dissolution** (hard revoke): when a controller or jury verdict resolves `T1_SLASH` with `dissolve=true`, x/service fires `AfterOperatorDissolved`. Federation's hook prunes the binding, decrements the peer's bridge count, and clears in-flight content state. There is no separate revoke path — dissolution is always slash-driven.

**Underfunding (auto-suspension)**: when a slash drops the operator's bond below `service.ServiceTypeConfig.min_bond`, x/service fires `AfterOperatorUnderfunded`. Federation marks all of that operator's bindings under that `service_type` as `suspended=true`. Suspended bindings refuse new content submissions; the binding is not deleted, and a subsequent `service.MsgTopUpBond` fires `AfterOperatorReFunded` which clears the flag.

**Tier-1 escrow**: tier-1 slashes are escrowed in a tagged sub-pool of the x/service module account for `report_contest_window_blocks`, so an operator-contested slash that succeeds at jury can be reversed. Slashed SPARK that survives the contest window is released to the community pool. Federation never sees the slashed SPARK directly — it stays on x/service's books throughout.

---

## 11. Error Codes

| Error | Code | Description |
|-------|------|-------------|
| `ErrPeerNotFound` | 2300 | Peer ID does not exist |
| `ErrPeerAlreadyExists` | 2301 | Peer ID already registered |
| `ErrPeerNotActive` | 2302 | Peer is not in ACTIVE status |
| `ErrPeerTypeMismatch` | 2303 | Operation not valid for this peer type |
| `ErrInvalidPeerID` | 2304 | Peer ID format validation failed |
| `ErrBridgeNotFound` | 2305 | Bridge operator not registered for this peer |
| `ErrBridgeAlreadyExists` | 2306 | Bridge operator already registered for this peer |
| `ErrBridgeNotActive` | 2307 | Bridge is suspended or revoked |
| `ErrInsufficientStake` | 2308 | Below minimum bridge stake requirement |
| `ErrMaxBridgesExceeded` | 2309 | Peer has reached max bridge operators |
| `ErrContentTypeNotAllowed` | 2310 | Content type not in peer policy |
| `ErrRateLimitExceeded` | 2311 | Inbound rate limit exceeded |
| `ErrIdentityBlocked` | 2312 | Remote identity is blocked |
| `ErrIdentityLinkExists` | 2313 | Identity link already exists for this peer |
| `ErrIdentityLinkNotFound` | 2314 | No identity link for this peer |
| `ErrContentNotFound` | 2315 | Federated content ID not found |
| `ErrAttestationNotFound` | 2316 | Reputation attestation not found |
| `ErrReputationNotSupported` | 2317 | Reputation queries not supported for this peer type |
| `ErrNotAuthorized` | 2318 | Sender not authorized for this action |
| `ErrInvalidSigner` | 1100 | Non-governance signer for UpdateParams |
| `ErrInvalidPacketTimeout` | 1500 | Invalid packet timeout |
| `ErrInvalidVersion` | 1501 | Invalid version |
| `ErrInvalidRequest` | 1502 | Invalid request |
| `ErrSlashExceedsStake` | 2320 | Slash amount exceeds operator's remaining stake |
| `ErrContentTooLarge` | 2321 | Content body exceeds max_content_body_size |
| `ErrRemoteIdentityAlreadyClaimed` | 2322 | Another local address already claims this remote identity |
| `ErrMaxIdentityLinksExceeded` | 2323 | Local address has reached max_identity_links_per_user |
| `ErrCooldownNotElapsed` | 2324 | Bridge revocation cooldown has not elapsed |
| `ErrInvalidParamValue` | 2325 | Operational or governance param outside valid range |
| `ErrContentUriTooLarge` | 2326 | Content URI exceeds max_content_uri_size |
| `ErrMetadataTooLarge` | 2327 | Protocol metadata exceeds max_protocol_metadata_size |
| `ErrDuplicateContent` | 2328 | Content with same hash already exists for this peer |
| `ErrNoPendingChallenge` | 2329 | No pending identity challenge for this address/peer |
| `ErrChallengeExpired` | 2330 | Identity challenge has expired |
| `ErrUnknownContentType` | 2331 | Content type not in known_content_types registry |
| `ErrPeerCleanupInProgress` | 2332 | Peer removal cleanup still in progress, cannot re-register |
| `ErrBridgeNotOwnedBySigner` | 2333 | Signer is not the bridge operator |
| `ErrInvalidStakeDenom` | 2334 | Stake denomination must be uspark |
| `ErrVerifierNotFound` | 2335 | Address is not a registered verifier |
| `ErrVerifierNotActive` | 2336 | Verifier fails `EligibleForRole`: DEMOTED, or UNBONDING with the staying bond below `min_verifier_bond` |
| `ErrInsufficientVerifierBond` | 2337 | Verifier bond too low for this operation |
| `ErrBondCommitted` | 2338 | Cannot unbond — bond committed against pending challenges |
| `ErrDemotionCooldown` | 2339 | Demotion cooldown has not elapsed |
| `ErrVerifierOverturnCooldown` | 2340 | Verifier in overturn cooldown, cannot verify |
| `ErrContentNotPendingVerification` | 2341 | Content is not in PENDING_VERIFICATION status |
| `ErrVerificationWindowExpired` | 2342 | Verification window has expired |
| `ErrContentNotVerified` | 2343 | Content is not in VERIFIED status (cannot challenge) |
| `ErrChallengeWindowExpired` | 2344 | Challenge window has expired |
| `ErrSelfChallenge` | 2345 | Challenger cannot be the verifier or submitting operator |
| `ErrTrustLevelInsufficient` | 2346 | Sender does not meet minimum trust level |
| `ErrSelfArbiter` | 2347 | Submitting operator cannot arbitrate their own content |
| `ErrNotChallengeParty` | 2348 | Escalation signer is not the challenger or verifier |
| `ErrNoAutoResolutionToEscalate` | 2349 | Content has no pending auto-resolution to escalate |
| `ErrEscalationWindowExpired` | 2350 | Escalation window has passed |
| `ErrContentHashRequired` | 2351 | Content hash is required (must be SHA-256 of full source content) |
| `ErrSelfVerification` | 2352 | Verifier cannot verify content submitted by their own bridge operator address |
| `ErrChallengeCooldownActive` | 2353 | Challenge cooldown has not elapsed since last rejected challenge on this content |
| `ErrContentTerminal` | 2354 | `MsgModerateContent` on content in a system-assigned terminal status (`UNRESOLVED`, `SUPERSEDED`) |
| `ErrIBCNotAvailable` | 2360 | IBC channel keeper not available |
| `ErrControllerMismatch` | 2370 | Operator already has a `service.Operator` under this `service_type` with a different controller; use a different address for the new peer, or transfer the existing operator's controller via `service.MsgOpenControllerTransferCase` |
| `ErrPeerHasActiveBridges` | 2371 | Peer cannot be removed while it has live bridge bindings — operators must unbond via `service.MsgUnbondOperator` first, or the gov proposal must bundle force-dissolves for abandoned operators |
| `ErrEscalatedChallengeNotFound` | 2380 | No EscalatedChallenge entry for this content — either the challenge was never escalated to jury, or the jury verdict has already been applied (entry torn down) |
| `ErrInvalidJuryVerdict` | 2381 | `MsgResolveEscalatedChallenge` verdict must be `CHALLENGE_UPHELD`, `CHALLENGE_REJECTED`, or `CHALLENGE_TIMEOUT` (UNSPECIFIED rejected) |
| `ErrContentHostMismatch` | 2382 | `MsgSubmitFederatedContent` on an ActivityPub peer: `content_uri` host is neither the peer id nor one of its `content_hosts` |
| `ErrInvalidSupersede` | 2383 | `MsgSubmitFederatedContent.supersedes` does not name an unsuperseded record of the same `content_uri`, operator and peer |
| `ErrCreatorHostMismatch` | 2384 | `MsgSubmitFederatedContent` on an ActivityPub peer: `creator_identity` host is neither the peer id nor one of its `content_hosts` |
| `ErrIdentityNotAllowed` | 2385 | `MsgSubmitFederatedContent`: the author is not in the peer policy's `allowed_identities` (and it is not `"*"`) |
| `ErrIdentityNotCurated` | 2386 | `MsgSubmitFederatedContent`: the author is not an active link item of the policy's curation collection |
| `ErrCurationUnavailable` | 2387 | The policy's curation collection does not exist or is not ACTIVE |
| `ErrInvalidAllowedIdentity` | 2388 | `allowed_identities` entry is neither `"*"` nor a recognizable author identity |
| `ErrLicenseNotAccepted` | 2389 | `MsgSubmitFederatedContent` / `ContentPacket`: `license` is not `CC0-1.0` or `PDM-1.0` (Section 3.3) |
| `ErrIdentityLinkAlreadyVerified` | 2399 | `MsgAttestIdentityLink`: the link is already VERIFIED |
| `ErrIdentityLinkExpired` | 2400 | `MsgAttestIdentityLink`: the claim reached its `unverified_expires_at` |
| `ErrAttestationChallengeMismatch` | 2401 | `MsgAttestIdentityLink`: `challenge` is not the hex of the link's challenge |
| `ErrInvalidAttestationEvidence` | 2402 | `MsgAttestIdentityLink`: `evidence_uri` empty, over 512 bytes, or (ActivityPub) not on the peer's hosts |
| `ErrSelfAttestation` | 2403 | `MsgAttestIdentityLink`: the operator is the member whose link it attests |
| `ErrOperatorNotMember` | 2404 | `MsgRegisterBridge`, `MsgSubmitFederatedContent`, `MsgAttestOutbound`, `MsgAttestIdentityLink`, identified `MsgSubmitArbiterHash`: the operator is not an active x/rep member |
| `ErrPeerChainIdMismatch` | 2405 | `MsgResumePeer`: the Tendermint light client behind the Spark Dream peer's federation channel names a chain other than `expected_chain_id`, or the channel's chain cannot be resolved (no connection hop, missing connection or client, non-Tendermint client) |
| `ErrVerifierNotIndependent` | 2406 | `MsgVerifyContent`: the verifier invited the submitting operator or was invited by it; the content stays open for another verifier |

> `ErrInsufficientStake`, `ErrSlashExceedsStake`, `ErrCooldownNotElapsed`, and `ErrInvalidStakeDenom` are retained in `errors.go` for legacy test fixtures but are no longer produced by federation handlers — bond enforcement runs on `x/service` and surfaces the corresponding service-side errors instead.

---

## 12. Events

| Event | Attributes | Trigger |
|-------|------------|---------|
| `peer_registered` | peer_id, type, display_name, registered_by | New peer registered |
| `peer_activated` | peer_id | Peer transitioned to ACTIVE |
| `peer_suspended` | peer_id, reason | Peer suspended |
| `peer_resumed` | peer_id | Peer resumed |
| `peer_removed` | peer_id, reason | Peer removed |
| `peer_cleanup_complete` | peer_id | All data for removed peer cleaned up |
| `peer_policy_updated` | peer_id, updated_by | Peer policy changed |
| `peer_info_updated` | peer_id, display_name, updated_by | Peer display name / metadata corrected |
| `bridge_registered` | operator, peer_id, protocol | Binding registered (and `service.Operator` created on first registration under this `(address, service_type)`) |
| `bridge_updated` | operator, peer_id, updated_fields | Binding endpoint updated |
| `bridge_unbound` | operator, peer_id, service_type, reason | Binding pruned by `AfterOperatorDissolved` / `AfterOperatorRetired` hook (or by `MsgPruneOrphanBindings` recovery) |
| `bridge_suspended` | operator, peer_id, service_type | Binding suspended by `AfterOperatorUnderfunded` hook |
| `bridge_resumed` | operator, peer_id, service_type | Binding resumed by `AfterOperatorReFunded` hook |
| `federation_hook_failure` | hook, operator, service_type, error | Fail-soft `defer recover` caught a panic in a federation hook handler — off-chain monitors trigger `MsgPruneOrphanBindings` recovery |
| `bridge_inactive_warning` | operator, peer_id, last_submission_at | Binding has not submitted content within `bridge_inactivity_threshold` epochs |

> The legacy `bridge_revoked`, `bridge_auto_revoked`, `bridge_slashed`, `bridge_self_unbonded`, `bridge_stake_topped_up`, `bridge_unbonding_complete`, and `bridge_stake_insufficient` event constants remain in `events.go` for backward-compat with archived indexers but are no longer emitted by federation handlers. The equivalent signals now flow from x/service (`operator_slashed`, `operator_dissolved`, `operator_underfunded`, `operator_refunded`, `operator_unbonding_started`, `operator_unbond_completed`) — observers should subscribe there.
>
> **Re-registration event asymmetry**: first `MsgRegisterBridge` for a given `(address, service_type)` emits `service.operator_registered` (from x/service) AND `bridge_registered` (from federation). Subsequent registrations for additional peers under the same operator (Decision 1a) emit only `bridge_registered`. Indexers expecting paired events must handle this.
| `federated_content_received` | id, peer_id, content_type, creator_identity, license | Inbound content stored |
| `federated_content_moderated` | id, new_status, reason, moderated_by | Content moderation action |
| `content_federated` | peer_id, content_type, local_content_id, creator | Outbound IBC content sent |
| `outbound_attested` | peer_id, content_type, local_content_id | Outbound bridge attestation |
| `identity_linked` | local_address, peer_id, remote_identity, link_proof (bridge peers) | Identity link created; `link_proof` is the string to publish from the remote identity (§3.4.1) |
| `identity_verified` | local_address, peer_id, remote_identity | Identity link verified (IBC confirmation or bridge attestation) |
| `identity_link_attested` | operator, local_address, peer_id, remote_identity, evidence_uri | A bridge operator attested a link (§3.4.1); the record a false-attestation report cites |
| `identity_attestation_revoked` | operator, local_address, peer_id, remote_identity, evidence_uri | Phase 3b returned a slashed operator's attested link to UNVERIFIED |
| `identity_unlinked` | local_address, peer_id | Identity link removed |
| `identity_link_revoked` | local_address, peer_id, remote_identity | Identity link revoked (peer removed) |
| `identity_link_expired` | local_address, peer_id, remote_identity | Unverified identity link pruned by TTL |
| `identity_verification_timeout` | local_address, peer_id | IBC verification packet timed out |
| `identity_verification_failed` | local_address, peer_id | Verification failed after max retries |
| `identity_challenge_received` | claimed_address, claimant_address, claimant_chain_peer_id | Challenge stored, awaiting user confirmation |
| `identity_challenge_confirmed` | claimed_address, claimant_chain_peer_id | User confirmed identity challenge |
| `identity_challenge_expired` | claimed_address, claimant_chain_peer_id | Pending challenge pruned by TTL |
| `identity_confirmation_timeout` | claimed_address, claimant_chain_peer_id | Confirmation packet timed out |
| `reputation_attested` | local_address, peer_id, remote_trust_level, local_trust_credit | Reputation attestation stored |
| `reputation_expired` | local_address, peer_id | Attestation expired and pruned |
| `reputation_query_timeout` | peer_id, queried_address, requester | IBC reputation query timed out |
| `content_send_timeout` | peer_id, content_type, remote_content_id | IBC content packet timed out |
| `operational_params_updated` | updated_by, changed_fields | Operational params changed |
| `peer_policy_auto_updated` | peer_id, removed_content_types | Policy auto-cleaned after known_content_types change |
| `verifier_bonded` | address, amount, bond_status | Verifier bonded DREAM |
| `verifier_unbonded` | address, amount, bond_status | Verifier unbonded DREAM |
| `verifier_demoted` | address, remaining_bond | Verifier bond dropped below recovery threshold |
| `content_verified` | content_id, verifier, peer_id | Content independently verified |
| `content_disputed` | content_id, verifier, peer_id, operator_hash, verifier_hash | Hash mismatch, jury initiated |
| `content_verification_expired` | content_id, peer_id, operator | Verification window expired without verification |
| `content_superseded` | content_id, superseded_by, new_status | An edit anchored by the same operator named this record in `supersedes`; `new_status` is `SUPERSEDED` if it was still pending, otherwise its unchanged status |
| `content_unresolved` | content_id, verifier | DISPUTED content's arbiter window closed with no quorum; moved to the terminal `UNRESOLVED` |
| `verifier_commitment_released` | content_id, verifier, amount | The verifier's committed bond for a record was released as the record left its verification lifecycle |
| `verification_challenged` | content_id, challenger, verifier | VERIFIED content challenged |
| `challenge_upheld` | content_id, verifier, challenger, slash_amount | Verifier wrong, slashed |
| `challenge_rejected` | content_id, verifier, challenger | Verifier right, challenger loses fee |
| `challenge_timeout` | content_id, verifier, challenger | No jury consensus |
| `verifier_slashed` | address, amount, remaining_bond, bond_status | Verifier DREAM slashed |
| `verifier_cooldown_applied` | address, cooldown_until, consecutive_overturns | Escalating cooldown after overturn |
| `verifier_spark_reward_paid` | verifier, amount, accuracy, epoch | Emitted by x/rep: SPARK pool share paid to an eligible verifier |
| `verifier_dream_reward_paid` | verifier, amount, epoch | Emitted by x/rep: DREAM stipend minted to an eligible verifier |
| `verifier_dream_reward_auto_bonded` | verifier, amount, epoch | Emitted by x/rep: stipend re-locked into a RECOVERY bond |
| `verifier_bond_restored` | address, new_bond | Verifier bond restored to NORMAL via auto-bonding |
| `arbiter_hash_submitted` | content_id, content_hash, is_identified | Arbiter hash received (operator address included if identified, omitted if anonymous) |
| `arbiter_quorum_reached` | content_id, quorum_hash, matching_count | Quorum of matching hashes reached |
| `challenge_auto_resolved` | content_id, verdict, quorum_hash | Challenge auto-resolved by anonymous quorum |
| `challenge_escalated` | content_id, updated_by, jury_deadline, auto_verdict | Dispute escalated to the Operations Committee; arbitration closed |
| `arbiter_resolution_expired` | content_id | Arbiter window closed with no quorum and no escalation; settled as no finding (CHALLENGED → VERIFIED, DISPUTED → UNRESOLVED) |
| `settlement_failure` | content_id, step, attempt, retry_at, error | An EndBlocker settlement failed; nothing committed and it is retried at `retry_at` |
| `settlement_abandoned` | content_id, step, attempt, error | The last retry of an EndBlocker settlement failed; the record keeps its escrow |
| `challenge_report_filed` | content_id, operator, report_id | x/service operator report filed for falsified content |
| `challenge_report_deferred` | content_id, operator, error | x/service refused the operator report for now (rate limit); Phase 8b retries it |
| `content_awaiting_review` | content_id, peer_id | Content landed HIDDEN because the peer policy has `require_review` |
| `challenge_cancelled_peer_removed` | content_id, peer_id, challenger_refunded | Active dispute cancelled due to peer removal |
| `jury_verdict_applied` | content_id, verdict, authority, reasoning | Operations Committee applied a Phase 2 jury verdict via `MsgResolveEscalatedChallenge` |
| `escalation_fee_refunded` | content_id, escalator, amount | Escalation fee refunded to escalator after the jury overturned the auto-verdict |
| `escalation_fee_burned` | content_id, amount | Escalation fee burned (jury agreed with the auto-verdict, or TIMEOUT) |
| `operator_reward_pool_funded` | amount, day | Community-pool draw into the bridge-operator reward pool |
| `operator_reward_paid` | operator, peer_id, amount, verified, epoch | SPARK paid to a bridge operator for independently-verified submissions |
| `operator_reward_epoch_skipped` | epoch, reason | A reward epoch fired but nothing was distributed (`no_eligible_operators` or `empty_pool`) |
| `operator_reward_pool_overflow_burned` | amount | Excess above `max_operator_reward_pool` partially burned |
| `federation_packet_send_failed` | peer_id, packet_kind, content_type / local_address, local_content_id, error | Outbound IBC send failed. The tx still SUCCEEDS — the local state change (attestation record, content federation intent) is kept and only the packet is lost, so this event is the only signal a relayer or operator gets. |
| `verifier_reward_epoch_skipped` | epoch, reason | Emitted by x/rep: a reward epoch fired but nothing was distributed (`no_eligible_verifiers` or `reward_zero_after_scaling`) |

---

## 13. Default Parameters

| Parameter | Default | Rationale |
|-----------|---------|-----------|
| `max_bridges_per_peer` | 1000 | Kill-switch only (Decision 6). Real participation gate is `service.ServiceTypeConfig.min_bond`; this is a no-op against any realistic legit use, but kept so gov can dial it down without a chain upgrade if abuse emerges |
| `known_content_types` | `["blog_post", "blog_reply", "forum_thread", "forum_reply", "collection"]` | Exhaustive registry of valid content types; prevents typo-based silent failures |

> **Bridge bond defaults now live on `x/service`**, seeded for all four federation `service_type`s (`federation-bridge-activitypub`, `federation-bridge-atproto`, `federation-bridge-nostr`, `federation-bridge-lens`) at genesis. Initial values: `min_bond` = 1000 SPARK; `unbonding_period_blocks` ≈ 14 days; `unilateral_slash_cap_bps` = 500 (5%); `tier1_aggregate_cap_bps` = 1500 (15%); `tier1_cooldown_blocks` ≈ 7 days; `challenge_default_slash_bps` = 100 (1%); `report_timeout_blocks` ≈ 14 days; `report_timeout_action` = `ESCALATE`; `report_deposit` = 10 SPARK; `min_reporter_trust_level` = `TRUST_LEVEL_ESTABLISHED`. Tune these via gov on `x/service`, not `x/federation`.

| `max_inbound_per_block` | 50 | Prevent state bloat from high-volume peers |
| `max_outbound_per_block` | 50 | Prevent outbound IBC channel flooding |
| `max_content_body_size` | 4096 bytes | Enough for a meaningful preview; full content via `content_uri` |
| `max_content_uri_size` | 2048 bytes | Standard maximum URL length |
| `max_protocol_metadata_size` | 8192 bytes | Reasonable JSON metadata cap |
| `content_ttl` | 90 days | Balance between useful history and state management |
| `attestation_ttl` | 12 hours | Reputation is dynamic; attestations must be refreshed |
| `global_max_trust_credit` | 1 | At most PROVISIONAL equivalent from any remote chain |
| `max_identity_links_per_user` | 10 | Generous but bounded |
| `unverified_link_ttl` | 30 days | Unverified links should not persist indefinitely |
| `challenge_ttl` | 7 days | Reasonable window for remote user to confirm identity |
| `bridge_inactivity_threshold` | 100 epochs | ~100 days before warning (assumes 1-day epochs) |
| `ibc_port` | "federation" | Standard port for this module |
| `ibc_channel_version` | "federation-1" | Versioned for upgrade compatibility |
| `ibc_packet_timeout` | 10 minutes | Reasonable timeout for cross-chain packets |
| `max_prune_per_block` | 100 | Bound EndBlocker gas while keeping cleanup responsive |
| `rate_limit_window` | 24 hours | Matches natural daily cycle for rate limit accounting |
| `min_verifier_trust_level` | 2 (ESTABLISHED) | Must have demonstrated community standing |
| `min_verifier_bond` | 500 DREAM | Meaningful accountability, consistent with forum sentinel model |
| `verifier_recovery_threshold` | 250 DREAM | Half of min bond — gives recovery runway |
| `verifier_slash_amount` | 50 DREAM | Per-overturn penalty, allows ~10 mistakes before demotion |
| `verification_window` | 24 hours | Matches rate limit epoch; content visible within a day |
| `challenge_window` | 7 days | Enough time to spot-check verified content |
| `challenge_fee_amount` | 250 SPARK | Deters frivolous challenges without being prohibitive |
| `challenge_jury_deadline` | 14 days | Matches forum appeal deadline |
| `verifier_demotion_cooldown` | 7 days | Matches forum sentinel demotion cooldown |
| `verifier_unbond_cooldown` | 14 days | Period verifier bond stays locked and slashable after `MsgUnbondRole`; mirrors the bridge-operator unbonding period now hosted on x/service |
| `verifier_overturn_base_cooldown` | 24 hours | Escalates 2x per consecutive overturn, capped at 7 days |
| `upheld_to_reset_overturns` | 3 | Consecutive correct verifications to reset overturn counter |
| `operator_reward_inflation_share` | 0.05 | Share of the community pool's inflation income federation may draw per UTC day for operator pay. An order of magnitude below x/rep's 0.5 because this funds ONE role, not four, and federation is the third module skimming ahead of x/split |
| `max_operator_reward_pool` | 100,000 SPARK | Matches x/rep's bonded-role pool caps |
| `operator_reward_pool_overflow_burn_ratio` | 0.5 | Partial burn: a temporary spike is not destroyed outright |
| `operator_reward_epoch_blocks` | ~7 days (mainnet) | Long enough that submissions can plausibly be verified before the epoch that pays for them closes |
| `max_operator_reward_per_epoch` | 175 SPARK (mainnet) / 25 SPARK (devnet, testnet) | Per-operator payout ceiling per distribution (applied across all of an operator's bridge bindings); matches x/rep's 25 SPARK/day bonded-role cap; 0 disables |
| `min_epoch_verified_submissions` | 1 | Must have got at least one item independently verified to earn |
| `max_unverified_rate` | 0.5 | Above half your submissions expiring unverified, you are spending verifier attention rather than producing value |
| `arbiter_quorum` | 3 | Minimum for meaningful consensus; odd number avoids ties |
| `arbiter_resolution_window` | 24 hours | Matches verification_window; most accessible content resolved same day |
| `arbiter_escalation_window` | 48 hours | Enough time for losing party to review and decide whether to escalate |
| `escalation_fee_amount` | 100 SPARK | Low enough to not block legitimate disputes, high enough to deter spam |
| `challenge_cooldown` | 7 days | Matches challenge_window; prevents re-challenge immediately after resolution |

**Verifier PAY defaults live in x/rep params**, not here — x/rep runs the
distribution (§3.9.4). For reference: `max_verifier_reward_pool` 100,000 SPARK,
`verifier_reward_pool_overflow_burn_ratio` 0.5, `verifier_reward_epoch_blocks`
~7 days on mainnet (one full `challenge_window`; the longest of the four role cadences on production networks),
`min_verifier_accuracy` 0.8 (higher than the forum sentinel's 0.7 because
verification is more objective), `verifier_accuracy_window_epochs` 6,
`min_epoch_verifications` 3, `verifier_dream_reward` 5 DREAM (≈10 epochs to
recover from one 50 DREAM slash), `max_verifier_dream_mint_per_epoch` 100
DREAM. [x/rep/types/params.go](../x/rep/types/params.go) is the source of
truth.

---

## 14. Security Considerations

### 14.1. Sovereignty Guarantees

The module is designed with hard guarantees against governance capture from external chains:

- **No shared governance**: There is no mechanism for peers to vote on, propose, or influence local governance decisions. Federation is purely for content and reputation exchange.
- **No token bridging**: SPARK and DREAM cannot cross chain boundaries. No IBC transfer, no wrapped tokens, no shared pools.
- **No binding reputation**: Cross-chain reputation is advisory. A CORE member on Chain B has no automatic rights on Chain A. Local invitation requirements are never bypassed.
- **Unilateral control**: Any chain can suspend or remove any peer instantly, without coordination or approval from the peer.
- **Policy independence**: Each chain sets its own content types, rate limits, trust caps, and moderation rules per peer. No "standard federation agreement" is imposed.

### 14.2. Bridge Trust Model

Bridges introduce a trust assumption (operator honesty) that IBC avoids. Mitigations (all economic primitives owned by `x/service`; federation owns the orchestration and per-binding endpoint state only):

- **Bonded operators**: each operator escrows SPARK via `x/service` keyed on `(address, service_type)`, where `service_type` is one of `federation-bridge-activitypub`, `federation-bridge-atproto`, `federation-bridge-nostr`, or `federation-bridge-lens`. Per Decision 1a, one operator address holds one bond per protocol and shares it across all of its bindings under that protocol.
- **Per-peer controller** (Decision 2): each peer carries an optional `controller_group`. Reports against that peer's bridges are resolved by that Group; if unset, the Operations Committee resolves them. Partner-run peers can nominate a joint-stewardship Group; most local peers use the OpsComm default. Controller is captured on the `service.Operator` at registration time so a later `MsgUpdatePeerController` (gov-authority) doesn't silently re-bind existing operators.
- **Tier-1 controller slashes** are bounded by per-`ServiceTypeConfig` `unilateral_slash_cap_bps` (default 5% per slash) and `tier1_aggregate_cap_bps` (default 15% over ~90d). Larger slashes or operator-contested tier-1 verdicts escalate to an x/rep jury via `MsgResolveReportByJury`.
- **Escrowed tier-1 slashes**: slashed SPARK sits in a tagged sub-pool of the x/service module account for `report_contest_window_blocks`. Operators can contest within the window; jury-overturned slashes are reversed in full. Surviving slashes go to the community pool.
- **Auto-escalation on report timeout**: federation's two `ServiceTypeConfigs` set `ReportTimeoutAction=ESCALATE` so a silent or captured controller cannot stall a slash beyond one timeout window — the report goes to jury automatically.
- **Unbonding period**: `service.MsgUnbondOperator` puts the operator in `UNBONDING` for `ServiceTypeConfig.unbonding_period_blocks` (~14 days). Bond stays slashable through the window. Operators cannot run out the clock during an open report — x/service pauses the unbonding clock while reports are PENDING or ESCALATED.
- **Dissolution** clears bindings: `T1_SLASH(dissolve=true)` or a jury verdict fires `AfterOperatorDissolved`; federation prunes the bindings and decrements peer state. There is no separate revoke path.
- **Underfunded suspension** (auto): slashing below `min_bond` fires `AfterOperatorUnderfunded`. Federation suspends all of that operator's bindings under the service_type; new content is rejected until a top-up clears the suspension.
- **Anti-griefing on reports**: `service.MsgReportOperator` requires a `report_deposit` (default 10 SPARK), refunded on T1_SLASH and burned on T1_DISMISS. Per-(reporter, operator) sliding-ring-buffer rate limit prevents flood-reporting. Reporters who are members of the operator's controller Group are blocked (closes the self-route drainage attack).
- **Competition**: Multiple bindings per peer (capped at the `max_bridges_per_peer` kill-switch) means no single operator is a bottleneck.
- **Auditability**: all bridge submissions are on-chain with full provenance. OutboundAttestations create a verifiable record of what was published.
- **Separation**: bridge operators cannot modify policies, register peers, or perform governance actions.
- **Session keys**: operators can use x/session to limit daemon key exposure (see Section 3.7).
- **Two-way recovery**: the `orphan-bindings` and `bindings-by-operator-index` invariants (Section 14.X) catch state drift from fail-soft hook panics; `MsgPruneOrphanBindings` and `MsgResyncBridgeCount` are dual-authority cleanup messages (OpsComm OR gov) so operational response happens in hours, not weeks.

### 14.3. Reputation Gaming

An attacker could create a permissive Spark Dream chain with inflated reputation to gain trust credit on a target chain. Mitigations:

- **Heavy discounting**: Default 50% discount + cap at PROVISIONAL equivalent
- **Per-peer caps**: Each chain sets max trust credit per peer independently
- **Manual peer registration**: Commons Council must explicitly register each peer — no automatic discovery
- **Time-limited**: Attestations expire and must be refreshed
- **Advisory only**: Trust credit doesn't bypass local requirements (invitations, staking)

### 14.4. Content Spam via Federation

Mitigations:
- **Sliding window rate limits**: Per-peer and global limits using sliding window (Section 10.2) prevent epoch-boundary burst attacks
- Bridge operator accountability (submissions tracked, slashable)
- Content type allowlists (not denylists)
- `require_review` flag for untrusted peers
- Operations Committee can block specific remote identities
- **Field size limits**: `max_content_body_size`, `max_content_uri_size`, `max_protocol_metadata_size` prevent oversized content from consuming disproportionate storage. Applied to both bridge submissions and IBC packets.
- **Efficient pruning**: `ContentExpirationQueue` ensures O(expired_count) cleanup, not O(total_content)

### 14.5. Identity Spoofing

An attacker claims a false identity link. Mitigations:
- IBC links use a two-phase verification protocol where the remote user must sign a `MsgConfirmIdentityLink` transaction on the remote chain, cryptographically proving key ownership (see Section 8.3)
- Links to bridge peers are verified only by a bonded bridge operator's attestation that the remote identity published the claim's challenge (Section 3.4.1). A false attestation is reportable against the operator's x/service bond, and a slashed operator's attestations are unwound. Until an operator attests, a bridge link stays UNVERIFIED and does not resolve. The trust in a bridge-attested link is the trust in one bonded operator, not a cryptographic proof: consumers that need more should treat `attested_by` as part of the answer.
- Unverified links are clearly marked — consumers should treat them differently
- Users can only link their own local address
- **Unique verified remote identity**: each `(peer_id, remote_identity)` can be verified to only one local address, so reverse lookups never collide. An unverified claim does not reserve the identity, so nobody can squat someone else's handle by claiming it first (Section 3.4)
- **Per-user link cap**: `max_identity_links_per_user` prevents link explosion attacks
- **Unverified link TTL**: Stale unverified claims are automatically pruned

### 14.6. Verification and Challenge Gaming

The verification system is a multi-layered accountability stack. Potential attacks and mitigations:

**Verifier rubber-stamping (verifying without actually checking):**
- Challenged by any ESTABLISHED+ member or competing bridge operator
- Verifier DREAM bond at risk (50 DREAM per overturn)
- Escalating cooldowns prevent repeat offenders from continuing (24h → 48h → 96h → 7d cap)
- Demotion below `verifier_recovery_threshold` removes all verification privileges
- Accuracy below `min_verifier_accuracy` (80%) disqualifies from x/split rewards

**Challenger spoofing content to frame a verifier:**
- Challengers must be ESTABLISHED+ members (reputation at stake beyond the challenge fee)
- Edit timestamp rule (Section 3.9.6): if external content was modified after `verified_at`, verifier is not faulted
- Losing a challenge costs 50% of `challenge_fee` (125 SPARK) — meaningful deterrent
- Arbiter quorum independently fetches the content, so a challenger who submits a false hash is outvoted by honest arbiters

**Operator-verifier collusion (operator submits fabricated content, friendly verifier rubber-stamps):**
- Challenges from competing bridge operators are the primary accountability mechanism — they already run infrastructure monitoring the same external platform
- Arbiter quorum (default 3) requires majority consensus — even if operator and verifier are both members and submit as anonymous arbiters, they can only contribute 2 of 3 needed votes
- Collusion requires both SPARK (operator) and DREAM (verifier) at risk simultaneously

**Operator-verifier role overlap:**
- `MsgVerifyContent` and `MsgChallengeVerification` refuse a signer who is the same member (`SameMember`, alias-aware) as the submitting operator or the verifier.
- Bridge operators must be active members (`ErrOperatorNotMember`). Operator pay is weighted by `epoch_verified` on the premise that verification is independent; if operators could be any address, one person could run a bridge from a fresh address and verify its submissions from their member address, collecting operator pay for self-verified volume, and the chain could not link the two. With operators as members, the `SameMember` check sees the person, so playing both roles takes two memberships, each behind its own staked invitation.
- Membership is rechecked on every operator action and at each pay epoch, so a zeroed member's bridge stops submitting, attesting, arbitrating and earning without a hook. A key migration re-keys the member record, so the old operator address stops passing too (x/service already moves a migrated member's operator to UNBONDING on the RECOVERY and COUNCIL paths).
- Residual: two different people (or one person holding two memberships) can still collude. The backstops are challenges by competing operators and members (the verifier's DREAM bond is at stake), the arbiter quorum and the jury.

**Arbiter quorum manipulation:**
- Anonymous path: ZK proof ties to unique member identity via trust tree; scoped nullifier prevents double-submission; Sybil requires multiple ESTABLISHED+ invitations
- Identified path: bridge operators are registered with a `service.Operator` bond per protocol; `MsgRegisterBridge` is operator-signed (no OpsComm gate), so the Sybil cost is multiple `service.ServiceTypeConfig.min_bond` deposits
- Mixed quorums (identified + anonymous) require compromising both categories simultaneously; an all-anonymous quorum is also valid by decision (Section 3.9.7), bounded by escalation
- Deterministic hash comparison means all honest arbiters produce the same result — dishonest submissions are mathematically outvoted

**Escalation abuse (losing party always escalates to delay resolution):**
- `escalation_fee` (100 SPARK) makes routine escalation expensive
- Escalation fee returned only if jury overturns the auto-verdict — frivolous escalation loses the fee
- Most challenges resolve in Phase 1 (24h) — escalation is the exception, not the norm

**Verification window boundary (implementation note):**
Cosmos SDK processes all `DeliverTx` (message execution) before running `EndBlocker`. A verifier submitting `MsgVerifyContent` in the same block where the verification window expires will succeed — the message executes before Phase 5 sets the content to HIDDEN. This is deterministic behavior, not a race condition. No special handling needed.

**IBC content trust model:**
IBC content enters as ACTIVE without verifier confirmation. This is an intentional trust model decision, not a gap. The trust chain is: Commons Council registers the peer → IBC light client proves the sending chain committed the content packet → the sending chain's validator set attested to the packet's validity. A malicious Spark Dream chain could send fabricated content, but: (a) Commons Council must have explicitly registered that chain as a peer, (b) the Operations Committee can suspend/remove any peer at any time, (c) `MsgModerateContent` can hide/reject any individual piece of IBC content, (d) the `require_review` flag on PeerPolicy forces all inbound IBC content to start HIDDEN (`content_awaiting_review`), published by an Operations Committee restore (`MsgModerateContent` to ACTIVE). The verification system is for bridge peers specifically because bridges introduce a weaker trust model (operator honesty) that IBC's light client proofs avoid.

### 14.7. Operational Parameter Abuse

An Operations Committee member could attempt to weaken security by adjusting operational params (e.g., setting `global_max_trust_credit = 4` or `max_inbound_per_block = 10000`).

Mitigations:
- **Validation ranges**: All operational params are validated against strict bounds (see Section 4.13 table). Values outside the allowed range are rejected.
- **Audit events**: Every `MsgUpdateOperationalParams` emits an event listing old and new values for each changed field, creating a transparent audit trail.
- **Governance-only fields**: Critical security parameters can only be changed via governance proposal, not by the Operations Committee. This includes `max_bridges_per_peer`, `max_identity_links_per_user`, `min_verifier_bond`, `challenge_fee`, and the verifier slashing / unbond parameters. Bond minimums and unbonding periods for bridge operators live on `x/service` and are gov-tuned there.

### 14.8. Outbound Attestation Integrity

`MsgAttestOutbound` (Section 6.17) creates an audit trail of content published to bridge peers, but attestations are **self-reported by the bridge operator**. The module cannot verify that the operator actually published the content, or that the published content matches what was attested. Mitigations:

- **Audit, not proof**: Outbound attestations serve as a verifiable claim, not a proof. The Operations Committee can compare attestations against the actual state of the external platform (e.g., checking if a claimed ActivityPub post exists at the expected URI).
- **Reputation consequence**: An operator caught making false attestations (claiming publications that don't exist) is reported via `service.MsgReportOperator` and slashed by the peer's controller (Section 10.4).
- **No content guarantee**: Bridge peers should independently verify content they receive via their own protocol mechanisms (e.g., ActivityPub HTTP signatures). The attestation is for the *sending chain's* audit trail, not the receiving peer's trust model.

### 14.9. Bridge Stake Economics

Bridge operator bonds are escrowed in the **`x/service` module account**, not the federation module account, and **not delegated via x/staking**. This means:

- **No staking rewards**: bonded SPARK does not earn inflation rewards or fee distributions. This is an intentional design trade-off — staking rewards would complicate slashing mechanics and create misaligned incentives (operators rewarded for holding a bridge position regardless of service quality).
- **Opportunity cost**: operators forgo staking yield on their bonded SPARK. `service.ServiceTypeConfig.min_bond` should be set considering this cost — too high and no one operates bridges, too low and there's insufficient accountability. The four federation `ServiceTypeConfigs` (activitypub / atproto / nostr / lens) can be tuned independently per protocol via gov on `x/service`.
- **Operator compensation**: bridge operators receive automatic SPARK compensation via x/split, proportional to their **verified** submissions per epoch (see Section 3.9). Only content independently confirmed by a federation verifier counts. This covers infrastructure costs and offsets bond opportunity cost. The compensation rate is governance-controlled via the x/split Federation Operations allocation.
- **Tier-1 escrow**: tier-1 slashes are held in a tagged sub-pool of the x/service module account for `report_contest_window_blocks` before being released to the community pool. Slashed SPARK never returns to the operator, never goes to the controller, and never flows through federation.

### 14.10. State Invariants and Recovery

Federation registers two invariants via `RegisterInvariants` to catch state drift from fail-soft hook panics (`x/federation/keeper/invariants.go`). The chain does not wire `x/crisis`; registered invariants run in `app/invariants_test.go` against every e2e post-setup genesis snapshot (`go test ./app -run TestInvariants`).

- **`orphan-bindings`**: every `BridgeBinding` must reference a live `service.Operator` (status `ACTIVE`, `UNDERFUNDED`, or `UNBONDING`) at the binding's derived `service_type`. Bindings pointing at a `SLASHED`/`RETIRED` or missing operator are orphans — they accumulate when a hook handler panics and the fail-soft `defer recover` swallows the cleanup. In standalone test mode (service keeper not wired), this invariant is a no-op.
- **`bindings-by-operator-index`**: the `BindingsByOperator` reverse index `(service_type, address, peer_id)` must agree with the primary `BridgeBindings` map in both directions. The check is a two-way walk: every primary binding must have a reverse-index entry; every reverse-index entry must resolve to a primary binding. Catches index corruption from hook bugs.
- **`escrow-solvency`**: the federation module account must hold at least the open escrow it owes, in the bond denom: every `VerificationRecord.escrowed_challenge_fee` plus every `EscalatedChallenge.escrowed_escalation_fee`. Settlement zeroes an escrow as it disburses it, so a dispute paid twice (the second payout drawn from other users' escrow) shows up as a shortfall.

**Recovery messages** (both dual-authority: Operations Committee OR governance):

- `MsgPruneOrphanBindings(peer_id)` re-runs the dissolve/retire cleanup for every binding whose operator is in a terminal state. Pure deletion; no value mutation.
- `MsgResyncBridgeCount(peer_id)` re-counts `BridgesByPeer` by walking the primary index. Pure counter recovery.

**Observability**: the fail-soft `defer recover` in every hook handler emits `federation_hook_failure` on a swallowed panic. Off-chain monitors subscribe to that event (there is no on-chain crisis query; `MsgPruneOrphanBindings` is idempotent and can be run on suspicion) so a stuck orphan triggers a human-initiated `MsgPruneOrphanBindings` within hours, not weeks.

### 14.11. IBC Gas Cost Model

IBC packet processing (both sending and receiving) follows the standard Cosmos IBC gas model:

- **Sending chain**: The signer of the message that triggers packet creation (`MsgFederateContent`, `MsgRequestReputationAttestation`, `MsgLinkIdentity`) pays gas for packet commitment and event emission.
- **Receiving chain**: The IBC relayer pays gas for `MsgRecvPacket`, which covers `OnRecvPacket` execution including state writes (storing `FederatedContent`, `ReputationAttestation`, etc.). Between sister Spark Dream chains the fee comes back (below).
- **Acknowledgement**: The relayer pays gas for `MsgAcknowledgement` on the sending chain, which covers `OnAcknowledgementPacket` execution. It is refunded on the same terms.

**Relay fee refund (app/relayrefund).** A relayer signs with a raw key on a host it usually does not control: Hermes cannot sign through an x/session key. Whatever that key holds is at the host's mercy. ICS-29 fee middleware, the usual incentive, was removed from ibc-go v10. So the chain refunds the relays it wants carried, and the key needs only a float of a few fees. The relayer pays each fee up front, and a post handler returns it from the fee collector when the tx succeeds. A tx is refunded when all of the following hold:

- It contains only `MsgUpdateClient`, `MsgRecvPacket`, `MsgAcknowledgement`, `MsgTimeout` and `MsgTimeoutOnClose` (IBC v1).
- It carries at least one packet message.
- Every packet travels on this chain's end of the federation or transfer channel of an ACTIVE `PEER_TYPE_SPARK_DREAM` peer (`Keeper.IsActivePeerChannel`, matching `ibc_channel_id` / `ibc_transfer_channel_id`).
- Every client update is for a client under one of those packets' connections.
- Every packet is still undelivered when the tx starts executing:
  - a receive has no receipt, or on an ordered channel its sequence is not below `next_sequence_recv`;
  - an ack or timeout still has its commitment;
  - no packet appears twice in the tx.

Freshness is decided before execution by plain state reads, and validity by execution itself: a bad proof fails the tx, and a failed tx is never refunded. When two relayers race one packet in a block, the second tx's ante runs after the first executed, sees the packet delivered, and pays its fee. In CheckTx, ibc-go's `RedundantRelayDecorator` turns away txs whose packets are all delivered before they cost anyone. Only block execution refunds, never CheckTx or simulation. Each refund emits `relay_fee_refund` (`relayer`, `amount`).

Anyone may relay and be refunded; the peer-channel rule is what keeps refunds from turning into free block space. A packet on a peer channel was sent, and paid for, by a user on a chain this one chose to federate with. A channel anyone could open would let them relay junk from a chain they control for free. Other traffic is not refunded: standalone client refreshes, channels to non-peers, and external chains. A relayer's key therefore still needs a small, capped balance on those.
- **Content storage cost**: Inbound `ContentPacket` processing involves multiple store writes (primary record + up to 5 indexes). The `max_content_body_size` and field size limits bound the per-packet gas cost.

---

## 15. Integration Points

### 15.1. x/commons

```go
// Check council authorization for peer registration
k.commonsKeeper.HasMember(ctx, "Commons Council", addr)

// Check Operations Committee for policy/bridge management
k.commonsKeeper.IsCouncilAuthorized(ctx, addr, "commons", "operations")

// Get council policy address for authorization checks
group, _ := k.commonsKeeper.GetGroup(ctx, "Commons Council")
```

### 15.2. x/rep

```go
// Look up member reputation for outbound attestation responses
member, _ := k.repKeeper.GetMember(ctx, address)
trustLevel := member.TrustLevel
reputations := k.repKeeper.GetReputationsByMember(ctx, address)

// Verifier DREAM bonding (bond held in federation module, tracked via x/rep)
k.repKeeper.TransferDream(ctx, verifierAddr, federationModuleAddr, bondAmount)
k.repKeeper.BurnDream(ctx, federationModuleAddr, slashAmount)

// Verification disputes are not juried in x/rep: escalated challenges are
// resolved by the Operations Committee policy (MsgResolveEscalatedChallenge,
// §6.25a); operator slashes go through x/service, whose tier-2 cases use
// x/rep CreateSeatedAppeal.
```

### 15.3. x/name

```go
// Resolve local name for outbound content creator attribution
name, _ := k.nameKeeper.ReverseResolve(ctx, creatorAddress)
```

### 15.4. x/bank

x/bank usage by federation is now limited to challenge-fee escrow, escalation-fee escrow, and challenger/verifier reward payouts. Bridge-operator bond movement is owned by `x/service` and never flows through federation's module account.

```go
// Escrow challenge fee from challenger (Section 6.23)
k.bankKeeper.SendCoinsFromAccountToModule(ctx, challenger, "federation", challengeFee)

// Pay challenger bounty on CHALLENGE_UPHELD or refund on CHALLENGE_TIMEOUT
k.bankKeeper.SendCoinsFromModuleToAccount(ctx, "federation", recipient, amount)

// Burn the burned half of a challenge fee on resolution
k.bankKeeper.BurnCoins(ctx, "federation", burnedHalf)
```

### 15.5. x/service

Federation's primary new dependency. The federation keeper holds a `ServiceKeeper` interface wired in `app.go` after depinject via `SetServiceKeeper()`; the interface is a slim subset of x/service's concrete keeper, adapted in `app/service_adapters.go` so federation does not import service-internal types.

```go
// Bridge registration (Section 6.6, step 6 "new" branch). Escrows the bond and creates the
// service.Operator atomically; does NOT fire hooks, so safe to call before writing the binding.
k.serviceKeeper.RegisterOperator(ctx, operator, serviceType, controller, stake, metadata, ServiceSourceNormal)

// Top-up on re-registration (Section 6.6, step 8). May fire AfterOperatorReFunded
// synchronously; the binding must already be written.
k.serviceKeeper.TopUpBond(ctx, operatorBytes, serviceType, stake)

// Challenge-derived slashing (Section 3.9.7, Section 10.4). Bypasses min_reporter_trust_level
// and report_deposit; gated by an allowlist + auth-keeper module-name lookup on
// callerModuleAddr. dedupeKey is MimcHash(challenge.id, challenge.evidence_hash) for
// idempotency.
k.serviceKeeper.OpenSystemReport(ctx, k.federationModuleAddr, operator, serviceType,
                                  cfg.ChallengeDefaultSlashBps, evidenceURI, dedupeKey)

// Queries used by federation's own validation paths
k.serviceKeeper.GetOperator(ctx, operatorBytes, serviceType)
k.serviceKeeper.HasSlashedRecord(ctx, operatorBytes, serviceType)
k.serviceKeeper.GetServiceTypeConfig(ctx, serviceType)
```

**Hooks**: federation implements `servicetypes.ServiceHooks` in `x/federation/keeper/hooks.go`:

- `AfterOperatorDissolved(operator, service_type)` → walk `BindingsByOperator` for the `(service_type, operator)` prefix, delete each `BridgeBinding`, decrement peer's bridge count, clear in-flight content claims. Emit `bridge_unbound`.
- `AfterOperatorRetired(operator, service_type)` → same cleanup; no punitive side effects.
- `AfterOperatorUnderfunded(operator, service_type)` → set `suspended=true` on all of that operator's bindings under the service_type. Emit `bridge_suspended`.
- `AfterOperatorReFunded(operator, service_type)` → clear `suspended`. Emit `bridge_resumed`. Defensive no-op if status is `UNBONDING`.

Every hook body is wrapped in `defer recoverHookPanic` (fail-soft pattern). A bug in federation must never roll back an x/service slash, which would brick all bridge accountability chain-wide. The cost is potential orphan bindings, caught by the `orphan-bindings` invariant and recoverable via `MsgPruneOrphanBindings`.

**Hook ordering** (`app/service_adapters.go`): federation hooks fire **before** commons hooks on Dissolved/Retired so federation cleans bindings first, then commons cancels recurring spends. Both follow the fail-soft pattern.

**App init order**: x/commons must construct before x/federation (OpsComm policy address must exist for `MsgRegisterBridge`); x/service must construct before x/federation (federation depends on service keeper). **EndBlocker order**: x/service before x/federation, so hook-fired binding state mutations settle before federation's own per-block work runs.

### 15.6. x/split — NOT used for verifier pay

**Verifier SPARK pay does not route through x/split.** It is a fourth entry in
x/rep's `fundedRolePools`, paid by `DistributeVerifierRewards` in x/rep's
EndBlocker (Section 3.9.4).

An earlier revision of this spec assigned the SPARK half of verifier
compensation to a "Federation Operations" x/split allocation, fed by
`GetActiveOperatorWeights` / `GetActiveVerifierWeights` keeper methods. That
design was never implemented and has been dropped. It would have made x/split
— whose whole job is the simple councils split — import x/federation, and it
would have put a second per-role skim on the community pool, when x/rep's
single capped intake exists precisely so the pool sees one claim from this
chain's bonded roles no matter how many of them there are.

**Bridge operator** compensation is now implemented the same way, in
x/federation itself: federation owns the data it is scored from
(`BridgeBinding` submission counters) and operators are x/service Operators
rather than x/rep bonded roles, so neither x/split nor x/rep is the right
home. See §3.9.9.

### 15.7. Content Modules (Blog, Forum, Collect)

No direct keeper dependency. Federation consumes events emitted by content modules:
- `EventCreatePost` (blog)
- `EventCreateThread` (forum)
- `EventCreateCollection` (collect)

Bridges watch these events and decide what to federate based on peer policies.

One inbound dependency on x/collect: a peer policy's `curation` names a collection whose active link items are the admitted authors (Section 4.2). Federation reads it through the late-wired `CollectKeeper.ActiveLinkURIs(ctx, collectionID)` (`app.FederationKeeper.SetCollectKeeper` in `app/app.go`); without x/collect wired, any curated policy admits nobody.

### 15.8. x/reveal (NOT Federated)

Reveal contributions are explicitly excluded from federation. Reveal content involves contributor bonds, holdback mechanics, tranche-based payouts, and IP licensing (the `initial_license`/`final_license` fields) that are inherently local to the chain. The PeerPolicy `outbound_content_types` allowlist should never include reveal-related types. This is enforced by validation: `MsgUpdatePeerPolicy` rejects policies that include `"reveal_proposal"` or `"reveal_tranche"` in `outbound_content_types` or `inbound_content_types`.

### 15.9. x/shield

```go
// Anonymous challenge resolution: x/federation registers as a ShieldAware module
// so that MsgShieldedExec can dispatch MsgSubmitArbiterHash to x/federation
k.shieldKeeper.RegisterShieldAwareModule("/sparkdream.federation.v1.", app.FederationKeeper)

// x/shield handles:
// - ZK proof verification (trust_level >= ESTABLISHED)
// - Nullifier checking (scoped to "federation_arbiter:<content_id>")
// - Module-paid gas (arbiter pays nothing, preserving anonymity)
// - Inner message dispatch to x/federation's MsgSubmitArbiterHash handler
```

x/federation implements the `ShieldAwareModule` interface so x/shield can route `MsgSubmitArbiterHash` after verifying the ZK proof and nullifier. The federation module only sees the hash and nullifier — never the submitter's identity.

---

## 16. CLI

The module uses **autocli** for all transaction and query commands. No custom CLI handlers are needed — autocli generates commands from the proto service definitions.

**Transaction commands** (generated from `Msg` service):
```
sparkdreamd tx federation register-peer --authority ... --peer-id ... --display-name ... --type ... [--controller-group ...]
sparkdreamd tx federation remove-peer --authority ... --peer-id ... --reason ...
sparkdreamd tx federation suspend-peer --authority ... --peer-id ... --reason ...
sparkdreamd tx federation resume-peer --authority ... --peer-id ...
sparkdreamd tx federation update-peer-policy --authority ... --peer-id ... --policy ...
sparkdreamd tx federation update-peer-info [peer-id] [display-name] --metadata ...
sparkdreamd tx federation update-peer-controller --authority ... --peer-id ... --controller-group ...
sparkdreamd tx federation register-bridge --peer-id ... --protocol ... --endpoint ... --stake ...
sparkdreamd tx federation update-bridge --authority ... --operator ... --peer-id ... --endpoint ...
sparkdreamd tx federation resync-bridge-count --authority ... --peer-id ...
sparkdreamd tx federation prune-orphan-bindings --authority ... --peer-id ...
sparkdreamd tx federation submit-federated-content --peer-id ... --content-type ... --body ...
sparkdreamd tx federation federate-content --peer-id ... --content-type ... --local-content-id ... --title ... --body ...
sparkdreamd tx federation attest-outbound --peer-id ... --content-type ... --local-content-id ...
sparkdreamd tx federation moderate-content --authority ... --content-id ... --new-status ... --reason ...
sparkdreamd tx federation link-identity --peer-id ... --remote-identity ...
sparkdreamd tx federation confirm-identity-link --claimant-chain-peer-id ...
sparkdreamd tx federation attest-identity-link [peer-id] [local-address] [remote-identity] [challenge-hex] [evidence-uri]   # bridge operator key, not a session key
sparkdreamd tx federation unlink-identity --peer-id ...
sparkdreamd tx federation request-reputation-attestation --peer-id ... --remote-address ...
sparkdreamd tx federation verify-content --content-id ... --content-hash ...
sparkdreamd tx federation challenge-verification --content-id ... --content-hash ... --evidence ...
sparkdreamd tx federation submit-arbiter-hash --content-id ... --content-hash ...
sparkdreamd tx federation escalate-challenge --content-id ...
sparkdreamd tx federation update-params --authority ... --params ...
sparkdreamd tx federation update-operational-params --authority ... --operational-params ...
```

**Migration guide for operator-facing CLI** (Phase 4 of the federation→service migration deleted these):

| Old | New |
|-----|-----|
| `tx federation revoke-bridge ...` | Community calls `tx service report-operator ...`; the peer's controller resolves with `tx service resolve-report ... --decision T1_SLASH --dissolve true` |
| `tx federation slash-bridge ...` | Same as revoke — `tx service report-operator ...` → `tx service resolve-report ...` |
| `tx federation unbond-bridge ...` | `tx service unbond-operator --service-type federation-bridge-<protocol>` (operator-signed) |
| `tx federation top-up-bridge-stake ...` | `tx service top-up-bond --service-type federation-bridge-<protocol> --amount ...` (operator-signed) |
| `tx federation bond-verifier ...` | `tx rep bond-role ROLE_TYPE_FEDERATION_VERIFIER <amount>` |
| `tx federation unbond-verifier ...` | `tx rep unbond-role ROLE_TYPE_FEDERATION_VERIFIER <amount>` |

**Query commands** (generated from `Query` service):
```
sparkdreamd query federation get-peer [peer-id]
sparkdreamd query federation list-peers
sparkdreamd query federation get-peer-policy [peer-id]
sparkdreamd query federation get-bridge-binding [address] [peer-id]
sparkdreamd query federation list-bridge-bindings
sparkdreamd query federation get-federated-content [id]
sparkdreamd query federation list-federated-content
sparkdreamd query federation get-identity-link [local-address] [peer-id]
sparkdreamd query federation list-identity-links
sparkdreamd query federation resolve-remote-identity [peer-id] [remote-identity]
sparkdreamd query federation get-pending-identity-challenge [claimed-address] [peer-id]
sparkdreamd query federation list-pending-identity-challenges [claimed-address]
sparkdreamd query federation get-reputation-attestation [local-address] [peer-id]
sparkdreamd query federation list-outbound-attestations
sparkdreamd query federation verifier-activity [address]
sparkdreamd query federation operator-reward-pool
sparkdreamd query federation get-verification-record [content-id]
sparkdreamd query federation params

# For verifier bond/status (lives in x/rep):
sparkdreamd query rep bonded-role ROLE_TYPE_FEDERATION_VERIFIER [address]
sparkdreamd query rep bonded-roles-by-type ROLE_TYPE_FEDERATION_VERIFIER
# For bridge operator bond/status (lives in x/service):
sparkdreamd query service get-operator [address] federation-bridge-<protocol>
sparkdreamd query service get-service-type-config federation-bridge-<protocol>
```

---

## 17. Future Considerations

1. **ZK Reputation Proofs**: Allow members to prove trust level on a remote chain without revealing identity, using x/shield's existing ZK infrastructure. The flow would be: user generates a ZK proof using x/shield's `TRUST_TREE` domain proving `min_trust_level >= PROVISIONAL` without revealing identity → proof is sent via IBC → receiving chain verifies using x/shield's Groth16 verifier → result stored as a `ZkReputationProof` (distinct from `ReputationAttestation`). This uses x/shield's existing circuit and verification infrastructure — no new circuit is needed. Trust tree roots can be shared via IBC light client state proofs.
2. **Cross-Chain Initiatives**: Shared projects across Spark Dream chains with independent DREAM budgets per chain, coordinated via IBC messaging
3. **ActivityPub Extensions**: Custom ActivityPub extensions for Spark Dream-specific features (reputation badges, conviction signals, trust level indicators)
4. **AT Protocol Lexicons**: Custom lexicon schemas for Spark Dream content types
5. **NOSTR NIP support**: Reference list of NIPs the bridge daemon should implement (NIP-01 events, NIP-05 DNS-based identity verification, NIP-11 relay metadata, NIP-19 bech32 encoding for pubkey-as-`remote_identity`, NIP-23 long-form content for blog posts). Identity linking on NOSTR maps to NIP-05 or a kind-1 event signed by the pubkey carrying the link proof string; the check lives in the off-chain bridge, and on-chain only sees the operator's `MsgAttestIdentityLink` (Section 3.4.1).
6. **Lens on-chain identity verification (`MsgLinkIdentityViaStateProof`)**: Lens identity is a tokenized handle NFT on Lens Chain (zkSync L2 + Avail DA). Today, the Lens bridge daemon verifies NFT ownership via Lens Chain RPC and attests with `MsgAttestIdentityLink`, matching the trust model of the other bridges (Section 3.4.1). A future `MsgLinkIdentityViaStateProof` would let users prove NFT ownership on-chain via either (a) a gnark/PLONK zk proof of NFT ownership against a trusted Lens Chain state root, (b) a Lens Chain light client embedded in federation (substantial work — multi-month integration), or (c) IBC-EVM relay via Polymer/Hyperlane. All three paths still require a trusted source of Lens Chain block headers. Deferred as a separate R&D track; the immediate Lens integration uses the off-chain bridge pattern.
5. **Federation Discovery**: Optional peer discovery protocol (still requires manual council approval to activate)
6. **Content Threading**: Federated replies and reactions (not just top-level content)
7. **Bridge SDK**: Reference implementation and SDK for bridge operators
8. **Sentinel Integration**: Allow x/forum sentinels to flag federated content for moderation via a keeper interface. Sentinel would call `federationKeeper.FlagContent(ctx, contentID, sentinelAddr, reason)` which sets status to HIDDEN. Appeals go through x/rep jury system.
9. **Multi-Hop Federation**: Chain A federates content from Chain B to Chain C (with full provenance chain)

---

## 18. File References

- Proto definitions: `proto/sparkdream/federation/v1/types.proto`, `tx.proto`, `query.proto`, `params.proto`, `genesis.proto`, `events.proto`, `verifier_activity.proto`
- Module config: `proto/sparkdream/federation/module/v1/module.proto`
- Keeper logic: `x/federation/keeper/`
  - Bridge registration orchestrator: `x/federation/keeper/msg_server_register_bridge.go`
  - x/service hook implementation (fail-soft `defer recover`): `x/federation/keeper/hooks.go`
  - Invariants (`orphan-bindings`, `bindings-by-operator-index`, `escrow-solvency`): `x/federation/keeper/invariants.go`
  - Dual-authority recovery messages: `x/federation/keeper/msg_server_prune_orphan_bindings.go`, `msg_server_resync_bridge_count.go`
  - Gov-authority controller update: `x/federation/keeper/msg_server_update_peer_controller.go`
  - EndBlocker: `x/federation/keeper/abci.go`
  - IBC handler: `x/federation/keeper/ibc.go`
- Types and errors: `x/federation/types/`
- Module setup: `x/federation/module/`
- App wiring: `app/app.go` (federation keeper + composite hooks); `app/service_adapters.go` (`FederationServiceAdapter`, hook ordering)
- Integration tests: `test/federation/`
