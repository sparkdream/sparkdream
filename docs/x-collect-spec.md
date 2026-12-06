# Technical Specification: `x/collect`

## 1. Abstract

The `x/collect` module provides a generalized on-chain collection management system. Users create **Collections** — curated, ordered groupings of **Items** that reference things both on-chain and off-chain.

The initial motivation is tracking NFT collections across chains, but the module is designed to handle any type of curated reference:
- **NFTs**: Cross-chain NFT portfolio tracking (ERC-721, CW-721, etc.)
- **Links**: Bookmarks, resource lists, reading lists
- **On-chain references**: Pointers to blog posts, forum threads, reveal contributions, or any module entity
- **Custom items**: Arbitrary typed references with user-defined metadata

Key principles:
- **Referential, not custodial**: Collections store metadata and pointers, not the assets themselves
- **Nomination-eligible**: Collections created during a season can be nominated for retroactive DREAM rewards via the `x/season` retroactive public goods funding system
- **Type-flexible**: A single Item model supports NFTs, URIs, on-chain references, and custom types via a `reference_type` discriminator
- **Economically sustainable**: Storage deposits, per-item fees, endorsement fees, and per-item spam taxes ensure that on-chain data is never a net cost to validators
- **True privacy**: Private collections use client-side encryption — all content is packed into a single opaque blob, revealing nothing about internal structure
- **Collaborative**: Members can share write access to collections via an on-chain collaborator list (requires `x/rep` membership)
- **Ephemeral by default for non-members**: Non-members can only create TTL collections — their state is self-cleaning. Permanence requires `x/rep` membership or sponsorship by a trusted member
- **Endorsement gateway for non-members**: Non-member collections start in PENDING state and require member endorsement before becoming publicly visible. This keeps discovery opt-in for adventurous members and prevents moderator burden from unknown content
- **Sponsorship pathway**: Trusted members can sponsor non-member collections for permanence. The non-member pays the full permanent deposit; the sponsor pays a small fee and vouches for quality. Two-party commitment creates a strong quality signal
- **Ephemeral or permanent for members**: Members can freely choose TTL or permanent collections; TTL deposits are refunded at expiry, permanent deposits are burned
- **Tiered capacity**: Collection limits scale with `x/rep` trust level — higher trust earns more capacity
- **Ordered**: Items have explicit positions for deliberate curation
- **Quality-rated**: Bonded curators rate public collections (up/down + descriptive tags), with challenge/appeals via x/rep jury
- **Community reactions**: Members can upvote (free) or downvote (25 SPARK burned) public collections and items, providing lightweight sentiment signals separate from expert curation. Owners can opt out via `community_feedback_enabled`
- **Sentinel- and council-moderated**: x/forum sentinels (bonded, rate-limited, appealable) and the Commons Operations Committee / governance (no bond, no rate limit, still appealable) can hide inappropriate public collections and items via one shared lifecycle — a collect hide is a staged deletion (unappealed hides are permanently deleted at the deadline), reversible by the hiding sentinel's self-correct window, a council unhide (any unresolved, unappealed hide), the owner's appeal to the x/rep jury, or jury timeout. Unlike forum's gov hides, council hides ARE appealable — in a deleting lifecycle an unappealable council hide would be an irreversible deletion with no check. See §3.21 for the full lifecycle and §5.25/§5.26a for the authority model. Moderation applies to all public collections regardless of owner preferences
- **Public domain (CC0)**: everything a curator writes (collection and item titles, descriptions, tags, custom metadata, reactions' context) is dedicated to the public domain under CC0 1.0 by submitting it. An item that references an NFT, a URL or another module's entity is a pointer: the dedication covers the reference and what the curator wrote about it, not the work it points at. Private collections are covered too; the dedication applies to the published blob, and only the key holders can read it. See [content-license.md](content-license.md)

---

## 2. Dependencies

| Module | Purpose |
|--------|---------|
| `x/gov` | Authority for full parameter updates |
| `x/auth` | Address codec for bech32 conversion |
| `x/bank` | Storage deposit collection, per-item fees, endorsement fee escrow, per-item spam tax burns, deposit refunds, downvote cost burns |
| `x/commons` | Council/committee authorization for operational parameter updates; native proposal/voting pipeline |
| `x/name` | Optional: resolve owner names for display |
| `x/rep` | Membership verification, trust level checks, per-item spam tax exemption, curator bonding, jury resolution, endorser DREAM staking, content conviction staking, author bonds, trust tree Merkle roots for ZK proof validation |
| `x/forum` | Sentinel bond system: sentinel status checks, bond commitment/release/slash for content moderation |
| `x/shield` | Unified privacy layer: all anonymous collection operations (creation, reactions, and management of an anonymous collection by its creator) go through `MsgShieldedExec`. Owns ZK proof verification, nullifier management, TLE infrastructure, and module-paid gas. x/collect implements the `ShieldAware` interface to register compatible operations. See `docs/x-shield-spec.md` |

---

## 3. State Objects

### 3.1. Collection

A collection is a named, ordered container of items owned by a single address.

```protobuf
message Collection {
  uint64 id = 1;
  string owner = 2;

  // --- Public collection content fields (used when encrypted = false) ---
  string name = 3;
  string description = 4;
  string cover_uri = 5;
  repeated string tags = 6;

  // --- Private collection content (used when encrypted = true) ---
  bytes encrypted_data = 7;     // Single opaque blob (see Encryption Model)

  CollectionType type = 8;      // Plaintext even on private collections
  Visibility visibility = 9;    // PUBLIC or PRIVATE (immutable after creation)
  bool encrypted = 10;          // Immutable after creation; true = blob mode

  uint64 item_count = 11;
  uint32 collaborator_count = 12;

  int64 created_at = 13;
  int64 updated_at = 14;
  int64 expires_at = 15;        // 0 = permanent

  // --- Deposit tracking ---
  string deposit_amount = 16 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string item_deposit_total = 17 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // Sum of per-item deposits held (TTL only)
  bool deposit_burned = 18;     // True if deposits were burned (permanent collection)

  // --- Sponsorship ---
  string sponsored_by = 19;     // Address of member who sponsored permanence (empty if not sponsored)

  // --- Community feedback ---
  bool community_feedback_enabled = 20;  // Owner opt-in for reactions + curation (default true)

  // --- Moderation ---
  CollectionStatus status = 21;          // ACTIVE, HIDDEN (default ACTIVE)

  // --- Reactions (counter-only) ---
  uint64 upvote_count = 22;
  uint64 downvote_count = 23;

  // --- Non-member endorsement ---
  string endorsed_by = 24;              // Address of member who endorsed (empty if not endorsed)
  bool seeking_endorsement = 25;        // Non-member signals readiness for endorsement
  bool immutable = 26;                  // True after endorsement; unlocked when owner becomes member

  // --- Conviction-sustained state (anonymous collections only) ---
  bool conviction_sustained = 27;       // True if anonymous collection has entered conviction-sustained state

  // --- Cross-module conviction propagation ---
  uint64 initiative_id = 28;            // x/rep initiative referenced by this collection (0 = none, immutable)

  // --- Display-only pin marker ---
  bool pinned = 29;                     // Set by MsgPinCollection, cleared by MsgUnpinCollection. Requires the collection to already be permanent (expires_at == 0); does not affect lifecycle. The lifecycle change (ephemeral → permanent + deposit burn) is owned by MsgMakeCollectionPermanent.

  // --- Non-member collaboration ---
  uint32 non_member_collaborator_count = 30;  // How many of collaborator_count are stake-bearing non-members. Bounded by Params.max_non_member_collaborators_per_collection.

  // --- Anonymous owner claim (set only for collections created through x/shield; see section 18.3) ---
  uint32 anon_owner_domain = 31;        // Nullifier domain of the creating shielded exec (21)
  uint64 anon_owner_scope = 32;         // Raw nullifier scope of the creating exec (its shield epoch)
  bytes  anon_owner_tag = 33;           // The creating exec's nullifier; only the creator's secret key reproduces it over (domain, scope)
  uint64 anon_owner_sequence = 34;      // Bound into every ownership proof's message hash; advanced after each one so proofs can't be replayed

  // --- Media labels (chain-computed; see section 3.4 "Media labels") ---
  uint32 media_flags = 35;              // MEDIA_FLAG_EXTERNAL_URI when cover_uri is set
  uint32 media_rules_version = 36;      // Labelling rules version that produced media_flags

  // --- Endorsement stage snapshots (PENDING collections) ---
  int64  endorsement_pending_until = 37; // Block height of the EndorsementPending index entry, fixed at creation (created_at + endorsement_expiry_blocks at that time). Every removal path (endorse, auto-promotion, membership grant, delete) and the genesis rebuild use this stored value, never the current param. Zero once the stage is over.
  string endorsement_fee_escrowed = 38; // Endorsement creation fee actually escrowed at creation (math.Int). Refunds, the endorser share and burns use this amount, never the current endorsement_creation_fee. Zero once settled.
}
```

### 3.1.1. Encryption Model (Blob)

Private collections use a **single encrypted blob** approach. All decryption happens offchain.

**Public collections** (`encrypted = false`): Use the structured fields (`name`, `description`, `cover_uri`, `tags`). The `encrypted_data` field is empty. The chain validates field lengths and tag counts.

**Private collections** (`encrypted = true`): The client packs all content (name, description, cover URI, tags, and any other metadata) into a single payload (JSON or protobuf), encrypts it with a symmetric key, and stores the ciphertext in `encrypted_data`. Structured content fields are left empty. The chain:
- Cannot interpret the content — it is a single opaque blob
- Cannot validate individual field lengths (only total blob size via `max_encrypted_data_size`)
- Reveals nothing about internal structure — only that a collection exists, its `type`, `item_count`, and approximate total size
- Does not store, manage, or verify encryption keys

For collaborative private collections, the owner shares the symmetric encryption key with collaborators through an off-chain side channel. Key management is entirely the frontend's responsibility.

**Constraint**: `encrypted = true` requires `visibility = PRIVATE`. The combination `encrypted = true` + `visibility = PUBLIC` is rejected (would place encrypted gibberish in public listings).

**Visibility and encryption are both immutable after creation.** Changing visibility from PRIVATE to PUBLIC would expose ciphertext. Changing from PUBLIC to PRIVATE would require retroactively encrypting all existing plaintext items. Changing `encrypted` would corrupt existing item data.

### 3.1.2. Fee Model (Storage Deposit + Per-Item Fees + Endorsement Fee)

All fees are denominated in **SPARK** because on-chain storage has a real hardware cost borne by validators. The fee model ensures stored data is never a net cost to the chain.

**Collection deposit** (`base_collection_deposit`): Paid at creation by all users.

**Per-item fee** (`per_item_deposit`): Paid each time an item is added. Scales linearly with collection size, ensuring large collections pay proportionally.

**Endorsement creation fee** (`endorsement_creation_fee`): Non-member collection creation fee (10 SPARK). Escrowed in the module account. On endorsement, 80% is sent to the endorser and 20% is burned. On deletion or auto-prune, refunded (minus `endorsement_deletion_burn_fraction`); on membership-driven promotion, refunded in full. Every payout uses the amount recorded on the collection at creation (`endorsement_fee_escrowed`), never the current param. Replaces the old per-collection spam tax with better incentive alignment.

**Per-item spam tax** (`per_item_spam_tax`): Additional fee for non-members on each item addition. Always burned. Ensures the non-refundable cost scales with the number of items stored.

The deposit fate depends on the collection type and membership:
- **TTL collections** (`expires_at > 0`): Collection deposit and per-item deposits are held in the module account and **refunded** on expiry, manual deletion, or item removal.
- **Permanent collections** (`expires_at = 0`): All deposits are **burned immediately**. No refund — the cost reflects the permanent state burden. **Only `x/rep` members can create permanent collections directly.**
- **Non-member permanent**: Not allowed at creation. Non-members must create TTL collections. Permanence is achieved through the **sponsorship mechanism** (see §3.16).

| Scenario | Collection Deposit | Per-Item Deposit | Non-Member Surcharge | On Expiry / Delete |
|----------|-------------------|-----------------|---------------------|-------------------|
| Member + TTL | Held | Held per item | None | All refunded |
| Member + permanent | Burned | Burned per item | None | No refund |
| Non-member + TTL | Held | Held per item + `per_item_spam_tax` burned per item | `endorsement_creation_fee` escrowed (split on endorsement) | Deposits refunded (taxes are not; endorsement fee refunded minus burn fraction) |
| Non-member + permanent | **Not allowed** — must use sponsorship (§3.16) | — | — | — |
| Sponsored (non-member → permanent) | Original TTL deposit refunded; permanent deposit burned | Original per-item deposits refunded; permanent per-item deposits burned | Original per-item spam taxes already burned | No refund (permanent) |
| Anonymous (shield-signed, TTL only) | None (`deposit_amount = 0`) | None (`item_deposit_total` stays 0) | None | Nothing to refund or burn (§18.13) |

**Example costs** (at defaults): A non-member creating a TTL collection and adding 100 items pays: 1 SPARK (collection deposit, held) + 10 SPARK (100 × 0.1 SPARK item deposits, held) + 10 SPARK (endorsement creation fee, escrowed) + 50 SPARK (100 × 0.5 SPARK per-item spam tax, burned) = **71 SPARK total** (11 refundable, 10 escrowed, 50 burned). On endorsement, the 10 SPARK endorsement fee is split: 8 SPARK to endorser, 2 SPARK burned. A member creating a permanent 100-item collection pays: 1 SPARK + 10 SPARK = **11 SPARK burned**. A non-member requesting sponsorship for that same TTL collection additionally escrows: 1 SPARK + 10 SPARK = **11 SPARK** (burned on sponsorship approval, refunded on cancel/expiry). The sponsor pays a `sponsor_fee` of **1 SPARK** (burned). After sponsorship, the collection is permanent — any new items added cost `per_item_deposit` each (burned, since the collection is now permanent). The non-member owner still pays `per_item_spam_tax` on future item additions (spam tax is based on the adder's membership status, not the collection's sponsorship status).

### 3.1.3. Tiered Collection Limits

The maximum number of collections an address can own scales with `x/rep` trust level:

```
max_collections = max_collections_base + (trust_level_index × max_collections_per_trust_level)
```

Where `trust_level_index` is:
- Non-member: 0
- PROVISIONAL: 1
- ESTABLISHED: 2
- TRUSTED: 3
- COUNCIL: 4

| Trust Level | Default Max Collections |
|------------|------------------------|
| Non-member | 5 |
| PROVISIONAL | 20 |
| ESTABLISHED | 35 |
| TRUSTED | 50 |
| COUNCIL | 65 |

Both parameters are governance-adjustable.

**Non-member TTL cap**: Non-members are additionally constrained by `max_non_member_ttl_blocks`, which limits the maximum lifetime of their collections. This is typically shorter than `max_ttl_blocks` (e.g., ~30 days vs unlimited for members).

### 3.2. CollectionType

Hint for client applications about the primary content type. Does not restrict what items can be added.

```protobuf
enum CollectionType {
  COLLECTION_TYPE_UNSPECIFIED = 0;
  COLLECTION_TYPE_NFT = 1;
  COLLECTION_TYPE_LINK = 2;
  COLLECTION_TYPE_ONCHAIN = 3;
  COLLECTION_TYPE_MIXED = 4;
}
```

### 3.3. Visibility

```protobuf
enum Visibility {
  VISIBILITY_UNSPECIFIED = 0;
  VISIBILITY_PUBLIC = 1;
  VISIBILITY_PRIVATE = 2;
}
```

### 3.4. Item

An individual entry within a collection.

```protobuf
message Item {
  uint64 id = 1;
  uint64 collection_id = 2;
  string added_by = 3;

  // --- Public item content (used when parent collection encrypted = false) ---
  string title = 4;
  string description = 5;
  string image_uri = 6;
  ReferenceType reference_type = 7;
  oneof reference {
    NftReference nft = 8;
    LinkReference link = 9;
    OnChainReference on_chain = 10;
    CustomReference custom = 11;
  }
  map<string, string> attributes = 12;

  // --- Private item content (used when parent collection encrypted = true) ---
  bytes encrypted_data = 13;

  uint64 position = 14;
  int64 added_at = 15;

  // --- Moderation ---
  ItemStatus status = 16;              // ACTIVE, HIDDEN (default ACTIVE)

  // --- Reactions (counter-only) ---
  uint64 upvote_count = 17;
  uint64 downvote_count = 18;

  // --- Media labels (chain-computed) ---
  uint32 media_flags = 19;             // MEDIA_FLAG_EXTERNAL_URI when image_uri is set or reference_type is LINK / NFT
  uint32 media_rules_version = 20;     // Labelling rules version that produced media_flags
}
```

**Media labels and data URIs.** Collect records point at content elsewhere and never carry media bytes. Add, batch-add and update of items, and create and update of collections, reject an RFC 2397 data URI (`ErrDataURINotAllowed`) in `image_uri`, `cover_uri`, `link.uri`, `nft.token_uri`, `custom.value`, `custom.extra` values and `attributes` values. The chain does not look for links in these fields. Labels come only from which URI fields are set and are recomputed on every write and on genesis import; collect records are **not** withheld from queries. A record imported from a genesis that predates the rejection and still holds a data URI gets `MEDIA_FLAG_INLINE_DATA`, and clients do not render the affected fields. See [content-scanning.md](content-scanning.md) §3.3.

**Public items** (parent `encrypted = false`): Use structured fields. Chain validates field lengths, attribute counts, reference type consistency, and reference field lengths.

**Private items** (parent `encrypted = true`): Client packs all content into a single encrypted blob in `encrypted_data`. Structured fields left empty. Chain enforces only `max_encrypted_data_size`.

### 3.5. ReferenceType

```protobuf
enum ReferenceType {
  REFERENCE_TYPE_UNSPECIFIED = 0;
  REFERENCE_TYPE_NFT = 1;
  REFERENCE_TYPE_LINK = 2;
  REFERENCE_TYPE_ON_CHAIN = 3;
  REFERENCE_TYPE_CUSTOM = 4;
}
```

### 3.6. NftReference

```protobuf
message NftReference {
  string chain_id = 1;            // All string fields ≤ max_reference_field_length
  string contract_address = 2;
  string token_id = 3;
  string token_standard = 4;
  string token_uri = 5;
}
```

### 3.7. LinkReference

```protobuf
message LinkReference {
  string uri = 1;                 // ≤ max_reference_field_length
  string content_hash = 2;        // ≤ max_reference_field_length
  string content_type = 3;        // ≤ max_reference_field_length
}
```

### 3.8. OnChainReference

```protobuf
message OnChainReference {
  string module = 1;              // ≤ max_reference_field_length
  string entity_type = 2;         // ≤ max_reference_field_length
  string entity_id = 3;           // ≤ max_reference_field_length
}
```

The three fields are one content reference in the chain-wide spelling
(`commontypes.ParseContentRef`): `module/entity_type/entity_id`, lower-case
names and canonical decimal ids, the spelling x/forum discussion subjects
(x-forum-spec §19) and x/season nominations use. A kind with two ids puts
both in `entity_id` (`"3/17"` for `artifact/token/3/17`). One piece of
content therefore has exactly one reference and one `ItemsByOnChainRef` key.
`module` and `entity_type` are single names: a slash in either is refused,
so the ids are always in `entity_id`. The REST route of
`CollectionsByContent` takes the rest of the path as `entity_id`
(`.../collections_by_content/artifact/token/3/17`).

When an item is added or updated (`validateOnChainReference`):

- A reference outside that spelling, or with another number of ids than its
  kind takes, is refused (`ErrInvalidOnChainRef`).
- The content must exist and be shown (`ErrOnChainRefNotFound`). Each kind is
  answered by a `commontypes.ContentSource` wired from
  `app/discussion_subjects.go`: every forum discussion subject kind
  (`blog/post`, `collect/collection`, `rep/project`, `rep/initiative`,
  `artifact/class`, `artifact/token`, `commons/proposal`, `commons/poll`,
  `gov/proposal`, `reveal/contribution`) under the same visibility rule,
  plus `forum/post` and `forum/reply` (an ACTIVE post). `blog/reply` is
  checked for existence through `BlogKeeper`.
- A kind nobody answers for is refused (`ErrInvalidOnChainRef`): a
  reference the chain cannot check is a `CustomReference`.

The check runs when the reference is written. An item keeps a reference
whose content is later hidden or deleted; clients resolve it on display.
Items stored before this rule keep the reference they were written with.
`MsgUpdateItem` re-sends the whole item, so it checks the reference only
when it differs from the one the item holds: the rest of such an item stays
editable.

### 3.9. CustomReference

```protobuf
message CustomReference {
  string type_label = 1;          // ≤ max_reference_field_length
  string value = 2;               // ≤ max_reference_field_length
  map<string, string> extra = 3;  // Count ≤ max_attributes_per_item; key/value lengths ≤ attribute limits
}
```

**Note**: `CustomReference.extra` shares the same limits as `Item.attributes` (`max_attributes_per_item`, `max_attribute_key_length`, `max_attribute_value_length`). The combined count of `attributes` + `extra` must not exceed `max_attributes_per_item`.

### 3.10. Collaborator

```protobuf
message Collaborator {
  uint64 collection_id = 1;
  string address = 2;             // x/rep member, OR a non-member invited as EDITOR (see below)
  CollaboratorRole role = 3;
  int64 added_at = 4;
  string inviter = 5;             // Member who added a non-member collaborator (empty for member collaborators). Identifies the address whose DREAM stake is locked behind this collaboration.
  string dream_stake = 6 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // DREAM the inviter locked when adding a non-member (zero for member collaborators)
}
```

**Non-member collaborators.** A non-member may be added as an `EDITOR`
collaborator on a member-owned collection. The inviter (collection owner or an
`ADMIN`, who must meet `params.min_sponsor_trust_level`) locks
`params.non_member_collab_dream_stake` DREAM as accountability. Non-members
**cannot** hold `ADMIN` and cannot be promoted to `ADMIN` via
`MsgUpdateCollaboratorRole` (both rejected with `ErrNonMemberAdminRole`).
Per-collection non-member slots are capped by
`params.max_non_member_collaborators_per_collection` (a sub-cap of
`max_collaborators_per_collection`, rejected with
`ErrMaxNonMemberCollaborators`).

Stake settlement on removal / deletion (`releaseOrSlashCollabStake`):
- Collection status `ACTIVE` at settlement → the inviter's full stake is unlocked and refunded.
- Collection status `HIDDEN` at settlement → `params.non_member_collab_burn_fraction` of the stake is burned (the remainder refunded), and the inviter takes a per-tag `collab_inviter_rep_penalty` reputation deduction across the collection's tags.
- When the new member is admitted, the EndBlocker promotion queue (§10.0) releases the inviter's stake in full (admission is not misconduct) and clears the `inviter` / `dream_stake` fields.

### 3.11. CollaboratorRole

```protobuf
enum CollaboratorRole {
  COLLABORATOR_ROLE_UNSPECIFIED = 0;
  COLLABORATOR_ROLE_EDITOR = 1;   // Add, update, remove, reorder items
  COLLABORATOR_ROLE_ADMIN = 2;    // Editor + manage collaborators (not delete collection)
}
```

The collection **owner** has full control. Owner is not represented as a Collaborator.

### 3.12. Curator

> **Phase 1–4 bonded-role generalization:** curator bond/status state now lives in x/rep as `BondedRole(ROLE_TYPE_COLLECT_CURATOR, addr)`. Collect owns only the per-module counters (`CuratorActivity`, below). See [bonded-role-generalization.md](untracked/bonded-role-generalization.md).

A curator is an `x/rep` member who stakes DREAM (via rep's `MsgBondRole ROLE_TYPE_COLLECT_CURATOR`) to rate public collection quality. Same generic bonded-role pattern as x/forum sentinels and x/federation verifiers, specialized for quality assessment.

Bond state (address, `current_bond`, `total_committed_bond`, `bond_status`, `registered_at`, `demotion_cooldown_until`, `cumulative_rewards`) lives on rep's `BondedRole` record. Collect reads it via `repKeeper.GetBondedRole(ROLE_TYPE_COLLECT_CURATOR, addr)` when validating a `MsgRateCollection` or resolving a challenge.

Per-module counters live on `CuratorActivity`:

```protobuf
// proto/sparkdream/collect/v1/curator_activity.proto
message CuratorActivity {
  string address = 1;
  uint64 total_reviews = 2;
  uint64 challenged_reviews = 3;
  uint64 upheld_reviews = 4;
  uint64 overturned_reviews = 5;
  uint64 consecutive_overturns = 6;
  uint64 consecutive_upheld = 7;
  uint64 epoch_reviews = 8;
}
```

### 3.13. CurationReview

```protobuf
message CurationReview {
  uint64 id = 1;
  uint64 collection_id = 2;
  string curator = 3;
  CurationVerdict verdict = 4;
  repeated string tags = 5;       // Descriptive quality tags
  string comment = 6;
  int64 created_at = 7;
  bool challenged = 8;
  bool overturned = 9;
  string challenger = 10;          // Address that filed the challenge (empty if unchallenged)
  string committed_slash = 11;     // Bond amount reserved on the curator's BondedRole at challenge time (math.Int string; zero until challenged)
  string challenge_deposit = 12;   // DREAM actually locked from the challenger (math.Int string). Every unlock / burn of the deposit uses this amount, never the current challenge_deposit param. Zero once settled.
}
```

### 3.14. CurationVerdict

```protobuf
enum CurationVerdict {
  CURATION_VERDICT_UNSPECIFIED = 0;
  CURATION_VERDICT_UP = 1;
  CURATION_VERDICT_DOWN = 2;
}
```

### 3.15. CurationSummary

Denormalized aggregate quality signal, updated on each review or overturn.

```protobuf
message CurationSummary {
  uint64 collection_id = 1;
  uint32 up_count = 2;
  uint32 down_count = 3;
  repeated TagCount top_tags = 4;
  int64 last_reviewed_at = 5;
}

message TagCount {
  string tag = 1;
  uint32 count = 2;
}
```

### 3.16. SponsorshipRequest

A pending request from a non-member collection owner to have their TTL collection sponsored for permanence.

```protobuf
message SponsorshipRequest {
  uint64 collection_id = 1;
  string requester = 2;             // Non-member collection owner
  string collection_deposit = 3 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // Escrowed permanent collection deposit
  string item_deposit_total = 4 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // Escrowed permanent per-item deposits
  int64 requested_at = 5;           // Block height of request
  int64 expires_at = 6;             // Block height when request expires (escrowed deposits refunded)
}
```

**Lifecycle:**
1. Non-member calls `MsgRequestSponsorship` — pays `base_collection_deposit + (item_count × per_item_deposit)` into escrow in the module account. `SponsorshipRequest` created.
2. **Item count is locked** while the request is pending. `MsgAddItem`, `MsgAddItems`, `MsgRemoveItem`, and `MsgRemoveItems` are rejected on this collection. This ensures the escrowed deposit always matches the actual item count. Updates and reorders remain allowed (they don't affect item count or deposits).
3. A trusted member calls `MsgSponsorCollection` — pays `sponsor_fee` (burned). Escrowed permanent deposits are burned. Original TTL deposits (collection + per-item) are refunded to the owner. Collection converted to permanent. `sponsored_by` set.
4. If the request expires (EndBlocker) or the owner cancels (`MsgCancelSponsorshipRequest`), escrowed deposits are refunded and the item lock is released.
5. Only one active sponsorship request per collection at a time.

### 3.17. CollectionStatus

```protobuf
enum CollectionStatus {
  COLLECTION_STATUS_UNSPECIFIED = 0;
  COLLECTION_STATUS_ACTIVE = 1;       // Normal, visible
  COLLECTION_STATUS_PENDING = 2;      // Non-member collection awaiting endorsement (not publicly listed)
  COLLECTION_STATUS_HIDDEN = 3;       // Hidden by sentinel, pending appeal or expiry
}
```

**PENDING** collections are only visible to: (1) the owner via `CollectionsByOwner`, (2) members browsing the endorsement discovery feed via `PendingCollections`. They do not appear in `PublicCollections` or `PublicCollectionsByType`.

**HIDDEN** collections are excluded from all public listing queries but remain accessible via direct `Collection` query by ID (with status = HIDDEN visible). Items within a hidden collection are also excluded from public queries.

### 3.18. ItemStatus

```protobuf
enum ItemStatus {
  ITEM_STATUS_UNSPECIFIED = 0;
  ITEM_STATUS_ACTIVE = 1;
  ITEM_STATUS_HIDDEN = 2;            // Hidden by sentinel
}
```

### 3.19. CollectionFlag

Lightweight reporting mechanism. Members flag public collections or items for inappropriate content. When total flag weight reaches the review threshold, the content enters the sentinel review queue.

```protobuf
message CollectionFlag {
  uint64 target_id = 1;             // Collection ID or Item ID
  FlagTargetType target_type = 2;   // COLLECTION or ITEM
  repeated FlagRecord flag_records = 3;
  string total_weight = 4 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  int64 first_flag_at = 5;
  int64 last_flag_at = 6;
  bool in_review_queue = 7;
  int64 expires_at = 8;             // Height of this flag's FlagExpiry entry (last_flag_at + flag_expiration_blocks at flag time); cleanup and genesis rebuild the key from it, and the pruner ignores entries that no longer match it
}

message FlagRecord {
  string flagger = 1 [(cosmos_proto.scalar) = "cosmos.AddressString"];
  ModerationReason reason = 2;
  string reason_text = 3;           // Custom text for REASON_OTHER
  int64 flagged_at = 4;
  string weight = 5 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // Member = 2, non-member not allowed
}

enum FlagTargetType {
  FLAG_TARGET_TYPE_UNSPECIFIED = 0;
  FLAG_TARGET_TYPE_COLLECTION = 1;
  FLAG_TARGET_TYPE_ITEM = 2;
}
```

### 3.20. ModerationReason

Shared enum for both flags and sentinel hide actions. Mirrors x/forum's moderation reasons.

```protobuf
enum ModerationReason {
  MODERATION_REASON_UNSPECIFIED = 0;
  MODERATION_REASON_SPAM = 1;
  MODERATION_REASON_HARASSMENT = 2;
  MODERATION_REASON_MISINFORMATION = 3;
  MODERATION_REASON_INAPPROPRIATE = 4;
  MODERATION_REASON_IMPERSONATION = 5;
  MODERATION_REASON_POLICY_VIOLATION = 6;
  MODERATION_REASON_COPYRIGHT = 7;
  MODERATION_REASON_SCAM = 8;
  MODERATION_REASON_OTHER = 9;       // Requires reason_text
}
```

### 3.21. HideRecord

Created when a sentinel hides a collection or item. Tracks the sentinel's bond commitment for accountability.

```protobuf
message HideRecord {
  uint64 id = 1;
  uint64 target_id = 2;             // Collection ID or Item ID
  FlagTargetType target_type = 3;   // COLLECTION or ITEM
  string sentinel = 4 [(cosmos_proto.scalar) = "cosmos.AddressString"];
  int64 hidden_at = 5;
  string committed_amount = 6 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // DREAM committed for this hide
  ModerationReason reason_code = 7;
  string reason_text = 8;
  int64 appeal_deadline = 9;        // Block height after which auto-deleted if no appeal
  bool appealed = 10;
  bool resolved = 11;               // True after appeal verdict, self-correct, or auto-deletion
  bool self_corrected = 12;         // True when the hiding sentinel reversed via MsgUnhideContent
  string author_bond_amount = 13 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];       // Snapshot of the author bond slashed at hide time
  string author_rep_penalty = 14 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"]; // Snapshot of the per-tag rep penalty applied at hide time
  repeated string rep_penalty_tags = 15;                                                    // Tags the penalty was applied to (tags are owner-editable)
  repeated string rep_penalty_amounts = 16;                                                 // ACTUAL per-tag deductions (min(score, penalty) — deduction floors at zero), aligned with rep_penalty_tags; restore paths use these, never the raw param, so hide/reversal cycles cannot mint rep
}
```

**Lifecycle.** A collect hide is a *staged deletion with an appeal window*,
not a reversible visibility flag like x/forum's (whose hides stay hidden
indefinitely unless acted on). Every HideRecord terminates through exactly
one of the exits below:

1. A sentinel or the council calls `MsgHideContent` (the `authority` field selects the path — AUTO prefers sentinel; see §5.25). Target set to HIDDEN, HideRecord created. Sentinel path: `committed_amount` (100 DREAM) locked from the shared x/forum sentinel bond and a `max_hides_per_sentinel_per_day` slot consumed. Council path: no bond, no rate limit, `sentinel = ""` (the gov-hide marker convention), `committed_amount = 0`. Both paths apply the author bond slash and per-tag rep penalty, snapshotted onto the record (fields 13-16) so reversal paths can restore exactly what was taken.
2. **Pre-appeal reversal** (`MsgUnhideContent`): the hiding sentinel within `sentinel_unhide_window_blocks` (~24h), or the council at any time — for council hides AND as an override of sentinel hides. Content restored to ACTIVE; author bond + rep penalty restored from the snapshots. Sentinel self-correct retains the committed bond until the original `appeal_deadline` and does NOT refund the day's rate-limit slot (anti-cycling); a council unhide of a sentinel hide releases the bond immediately (not self-serve).
3. **Auto-deletion**: If no appeal within `hide_expiry_blocks` (~7 days), the EndBlocker deletes the target (collection or item) with deposit refunds and marks the HideRecord as resolved. For collections, this triggers full cleanup (items, collaborators, curation, sponsorship). Author penalties stay burned — this is the only exit that does not restore them.
4. **Appeal**: Owner calls `MsgAppealHide` within the window. This opens an x/rep moderation appeal (`GOV_ACTION_TYPE_COLLECT_HIDE`, action target = HideRecord id), the same machinery forum post hides use. x/rep charges its standard appeal bond, seats a jury and owns the deadline. The HideRecord is marked `appealed = true` **before** the x/rep call (x/rep reads the hiding sentinel through `GetActionSentinel`, which reports only an appealed record, to keep the sentinel off its own jury, COL-102) and gets the x/rep `appeal_id` after it. Auto-deletion stops (the expiry entry is removed). Once appealed, self-correct is no longer possible: x/rep owns the outcome.
5. **Resolution**: an x/rep verdict, from the jury or from the Commons Operations Committee via `MsgResolveGovActionAppeal`, calls back into collect's `RepAppealTarget`:
   - **OVERTURNED:** content restored and author penalties restored. x/rep slashes the sentinel and refunds the bond.
   - **UPHELD:** content deleted. x/rep releases the sentinel bond.
   - **Timeout (no verdict):** favors the appellant: content and author penalties restored, and collect releases the sentinel bond without a slash.

### 3.22. Endorsement

Created when a member endorses a non-member's PENDING collection.

```protobuf
message Endorsement {
  uint64 collection_id = 1;
  string endorser = 2 [(cosmos_proto.scalar) = "cosmos.AddressString"];
  string dream_stake = 3 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // DREAM staked by endorser
  int64 endorsed_at = 4;
  int64 stake_release_at = 5;       // Block height when stake is released (endorsed_at + endorsement_stake_duration)
  bool stake_released = 6;          // True after clean period or after slash
}
```

**Lifecycle:**
1. Non-member creates collection → status = PENDING
2. Non-member adds/edits items freely, toggles `seeking_endorsement = true` when ready
3. Member calls `MsgEndorseCollection` — pays nothing in SPARK (the non-member already paid the creation fee), stakes `endorsement_dream_stake` (100 DREAM)
4. Collection status → ACTIVE, `endorsed_by` set, `immutable = true`
5. **Creation fee split**: 80% of the non-member's original creation fee (`endorsement_creation_fee`, 10 SPARK) is sent from the module account to the endorser. 20% is burned.
6. After `endorsement_stake_duration` (~30 days) with no sentinel action: endorser's DREAM stake is released
7. If content is hidden by sentinel during the stake period: endorser's DREAM stake is slashed (burned), endorser receives a small reputation penalty via x/rep
8. If the non-member later becomes a member: `immutable` is set to `false`, unlocking full edit capabilities

### 3.23. Params

```protobuf
message Params {
  // --- Collection limits (tiered) — GOVERNANCE ONLY ---
  uint32 max_collections_base = 1;              // Base limit for non-members
  uint32 max_collections_per_trust_level = 2;   // Additional per trust level index

  // --- Size limits — GOVERNANCE ONLY ---
  uint32 max_items_per_collection = 3;
  uint32 max_title_length = 4;
  uint32 max_name_length = 5;
  uint32 max_description_length = 6;
  uint32 max_tag_length = 7;                    // Per-tag character limit
  uint32 max_tags_per_collection = 8;
  uint32 max_attributes_per_item = 9;           // Shared with CustomReference.extra
  uint32 max_attribute_key_length = 10;
  uint32 max_attribute_value_length = 11;
  uint32 max_reference_field_length = 12;       // Per-field limit for all reference types
  uint32 max_encrypted_data_size = 13;          // Max bytes per encrypted blob
  uint32 max_collaborators_per_collection = 14;
  uint32 max_batch_size = 15;
  int64 max_ttl_blocks = 16;                    // 0 = no upper limit
  int64 max_non_member_ttl_blocks = 17;         // Max TTL for non-member collections (shorter than max_ttl_blocks)

  // --- EndBlocker — GOVERNANCE ONLY ---
  uint32 max_prune_per_block = 35;              // Cap on entries pruned per block to prevent DoS

  // --- Fee parameters (SPARK) — OPERATIONAL ---
  string base_collection_deposit = 18 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string per_item_deposit = 19 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string per_item_spam_tax = 20 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // Non-member surcharge per item added; always burned

  // --- Sponsorship parameters — OPERATIONAL ---
  string sponsor_fee = 22 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];          // SPARK fee paid by sponsor (burned)
  string min_sponsor_trust_level = 23;           // Min trust level to sponsor (default: ESTABLISHED)
  int64 sponsorship_request_ttl_blocks = 24;     // How long a request stays open before expiry

  // --- Curation parameters — OPERATIONAL ---
  string min_curator_bond = 25 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string min_curator_trust_level = 26;
  int64 min_curator_age_blocks = 27;            // Blocks after registration before first review allowed
  uint32 max_tags_per_review = 28;
  uint32 max_review_comment_length = 29;
  uint32 max_reviews_per_collection = 30;
  string curator_slash_fraction = 31 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
  string challenge_reward_fraction = 36 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];  // Fraction of slashed bond sent to challenger; remainder burned
  int64 challenge_window_blocks = 32;
  string challenge_deposit = 33 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  uint32 max_challenge_reason_length = 34;

  // --- Reaction parameters — OPERATIONAL ---
  string downvote_cost = 37 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // SPARK burned per downvote (default 25 SPARK)
  uint32 max_upvotes_per_day = 38;    // Rate limit for upvotes per member per rolling 24h
  uint32 max_downvotes_per_day = 39;  // Rate limit for downvotes per member per rolling 24h

  // --- Flagging parameters — OPERATIONAL ---
  uint32 flag_review_threshold = 40;  // Total flag weight to enter sentinel review queue (default 5)
  uint32 max_flags_per_day = 41;      // Max flags per member per rolling 24h (default 20)
  uint32 max_flaggers_per_target = 42; // Max flag records tracked per target (default 50)
  int64 flag_expiration_blocks = 43;  // Flags expire after this many blocks (default ~7 days)
  uint32 max_flag_reason_length = 44; // Custom reason text limit for OTHER

  // --- Sentinel moderation parameters — OPERATIONAL ---
  string sentinel_commit_amount = 45 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // DREAM committed per hide (default 100)
  int64 hide_expiry_blocks = 46;      // Blocks before auto-deletion if no appeal (default ~7 days)
  int64 appeal_cooldown_blocks = 48;  // Blocks after hide before appeal allowed (default ~1 hour)
  // (no appeal fee / appeal deadline params: x/rep's appeal bond and deadline apply)
  int64 sentinel_unhide_window_blocks = 76;  // Blocks after hide during which the hiding sentinel may self-correct via MsgUnhideContent (default ~24h; must be < hide_expiry_blocks)
  uint32 max_hides_per_sentinel_per_day = 77;  // Max MsgHideContent actions per sentinel per block-height day (default 50, forum parity); self-correct does not refund the slot

  // --- Endorsement parameters — OPERATIONAL ---
  string endorsement_creation_fee = 50 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];  // SPARK fee for non-member collection creation (default 10 SPARK)
  string endorsement_dream_stake = 51 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];   // DREAM staked by endorser (default 100)
  int64 endorsement_stake_duration = 52;  // Blocks before endorser stake is released (default ~30 days)
  int64 endorsement_expiry_blocks = 53;   // Blocks before unendorsed collection auto-prunes (default ~30 days)
  string endorsement_fee_endorser_share = 54 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];  // Fraction of creation fee to endorser (default 0.80)
  string endorsement_deletion_burn_fraction = 55 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];  // Fraction of endorsement fee burned on PENDING deletion (default 0.10)

  // --- Conviction renewal parameters — OPERATIONAL ---
  string conviction_renewal_threshold = 56 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];  // Min conviction score to renew anonymous collections at TTL expiry (default: 0 = disabled)
  int64 conviction_renewal_period = 57;                          // Blocks to extend TTL by when conviction-renewed (default: same as collection's original TTL)

  // --- Pinning parameters — OPERATIONAL ---
  uint32 pin_min_trust_level = 61;    // Min trust level to pin collections (default: 2 = ESTABLISHED)
  uint32 max_pins_per_day = 62;       // Max pins per address per day (default: 10)

  // --- Make-permanent parameters ---
  uint32 make_permanent_min_trust_level = 67;  // OPERATIONAL. Min trust level to call MsgMakeCollectionPermanent (default: 1 = PROVISIONAL — lower than pin_min_trust_level)
  uint32 max_make_permanent_per_day = 75;      // OPERATIONAL. Max MsgMakeCollectionPermanent per address per UTC day (default: 5). Independent of max_pins_per_day.

  // --- Non-member collaboration parameters ---
  string non_member_collab_dream_stake = 68 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];      // OPERATIONAL. DREAM the inviter locks per non-member collaborator (default: 100 DREAM)
  string non_member_collab_burn_fraction = 69 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];  // OPERATIONAL. Fraction of locked stake burned when the collaborator exits a HIDDEN collection (default: 0.5)
  uint32 max_non_member_collaborators_per_collection = 70;  // GOVERNANCE ONLY. Per-collection non-member slot cap (default: 2). Must be <= max_collaborators_per_collection.

  // --- Membership-driven promotion queue ---
  uint32 max_promotions_per_block = 71;  // GOVERNANCE ONLY. Cap on EndBlocker Phase 0 promotion-queue work units per block (default: 50). Zero disables the drain.

  // --- Slash rep-penalty parameters — OPERATIONAL ---
  string endorser_rep_penalty = 72 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];        // Per-tag rep deducted from an endorser when their endorsed collection is hidden and the hide stands (default: 10)
  string collab_inviter_rep_penalty = 73 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];  // Per-tag rep deducted from a collaborator-inviter on HIDDEN-exit stake burn (default: 5 — lowest)
  string author_rep_penalty = 74 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];          // Per-tag rep deducted from a collection creator when a sentinel hides it (default: 15 — highest)
}
```

The three `*_rep_penalty` values are **per-tag** deductions applied alongside
their respective DREAM-burn slash paths. The deduction loops over the
collection's own tags so the penalty lands in the topic areas the actor
claimed expertise in, and is floored at zero by x/rep's `DeductReputation`.
Relative magnitudes: `author_rep_penalty` (15) > `endorser_rep_penalty` (10) >
`collab_inviter_rep_penalty` (5) — the author authored the bad content,
the endorser vouched for content quality, and the inviter only vouched for a
person's future contributions.

### 3.24. CollectOperationalParams

Subset of `Params` tunable by the Commons Operations Committee without a full governance proposal. Covers fees, sponsorship thresholds, and curation economics — parameters that may need frequent adjustment based on real-world usage.

```protobuf
message CollectOperationalParams {
  // --- Fee parameters (SPARK) ---
  string base_collection_deposit = 1 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string per_item_deposit = 2 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string per_item_spam_tax = 3 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];

  // --- Sponsorship parameters ---
  string sponsor_fee = 5 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string min_sponsor_trust_level = 6;
  int64 sponsorship_request_ttl_blocks = 7;

  // --- Curation parameters ---
  string min_curator_bond = 8 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string min_curator_trust_level = 9;
  int64 min_curator_age_blocks = 10;
  uint32 max_tags_per_review = 11;
  uint32 max_review_comment_length = 12;
  uint32 max_reviews_per_collection = 13;
  string curator_slash_fraction = 14 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
  string challenge_reward_fraction = 18 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
  int64 challenge_window_blocks = 15;
  string challenge_deposit = 16 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  uint32 max_challenge_reason_length = 17;

  // --- Reaction parameters ---
  string downvote_cost = 19 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  uint32 max_upvotes_per_day = 20;
  uint32 max_downvotes_per_day = 21;

  // --- Flagging parameters ---
  uint32 flag_review_threshold = 22;
  uint32 max_flags_per_day = 23;
  uint32 max_flaggers_per_target = 24;
  int64 flag_expiration_blocks = 25;
  uint32 max_flag_reason_length = 26;

  // --- Sentinel moderation parameters ---
  string sentinel_commit_amount = 27 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  int64 hide_expiry_blocks = 28;
  int64 appeal_cooldown_blocks = 30;
  int64 sentinel_unhide_window_blocks = 56;
  uint32 max_hides_per_sentinel_per_day = 57;

  // --- Endorsement parameters ---
  string endorsement_creation_fee = 32 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string endorsement_dream_stake = 33 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  int64 endorsement_stake_duration = 34;
  int64 endorsement_expiry_blocks = 35;
  string endorsement_fee_endorser_share = 36 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
  string endorsement_deletion_burn_fraction = 37 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];

  // --- Conviction renewal parameters ---
  string conviction_renewal_threshold = 38 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
  int64 conviction_renewal_period = 39;

  // --- Pinning parameters ---
  uint32 pin_min_trust_level = 43;
  uint32 max_pins_per_day = 44;

  // --- Make-permanent parameters ---
  uint32 make_permanent_min_trust_level = 49;
  uint32 max_make_permanent_per_day = 55;

  // --- Non-member collaboration parameters ---
  // (max_non_member_collaborators_per_collection is governance-only and is NOT in op params)
  string non_member_collab_dream_stake = 50 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string non_member_collab_burn_fraction = 51 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];

  // --- Slash rep-penalty parameters ---
  string endorser_rep_penalty = 52 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
  string collab_inviter_rep_penalty = 53 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
  string author_rep_penalty = 54 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
}
```

**Governance-only fields** (require full `x/gov` proposal via `MsgUpdateParams`): collection limits (`max_collections_base`, `max_collections_per_trust_level`), all size limits (`max_items_per_collection`, `max_title_length`, `max_name_length`, `max_description_length`, `max_tag_length`, `max_tags_per_collection`, `max_attributes_per_item`, `max_attribute_key_length`, `max_attribute_value_length`, `max_reference_field_length`, `max_encrypted_data_size`, `max_collaborators_per_collection`, `max_batch_size`), TTL policies (`max_ttl_blocks`, `max_non_member_ttl_blocks`), EndBlocker config (`max_prune_per_block`, `max_promotions_per_block`), and the non-member collaborator slot cap (`max_non_member_collaborators_per_collection`). These are structural constraints that affect validation rules, capacity planning, and consensus behavior.

---

## 4. Storage Schema

| Key Prefix | Value | Description |
|------------|-------|-------------|
| `Collection/value/{id}` | `Collection` | Collection by ID |
| `Collection/count/` | `uint64` | Next collection ID counter |
| `Collection/owner/{owner}/{id}` | `[]byte{}` | Index: collections by owner |
| `Collection/expiry/{expires_at}/{id}` | `[]byte{}` | Index: by expiry block |
| `Item/value/{id}` | `Item` | Item by ID |
| `Item/count/` | `uint64` | Next item ID counter |
| `Item/collection/{collection_id}/{position}` | `uint64` | Index: items by collection, ordered |
| `Item/owner/{collection_owner}/{id}` | `[]byte{}` | Index: items by collection owner (not `added_by`) |
| `Collaborator/{collection_id}/{address}` | `Collaborator` | Collaborator record |
| `Collaborator/address/{address}/{collection_id}` | `[]byte{}` | Reverse index |
| `Curator/{address}` | `Curator` | Curator record |
| `CurationReview/value/{id}` | `CurationReview` | Review by ID |
| `CurationReview/count/` | `uint64` | Next review ID counter |
| `CurationReview/collection/{collection_id}/{id}` | `[]byte{}` | Index: reviews by collection |
| `CurationReview/curator/{curator}/{id}` | `[]byte{}` | Index: reviews by curator |
| `CurationSummary/{collection_id}` | `CurationSummary` | Aggregate quality signal |
| `SponsorshipRequest/{collection_id}` | `SponsorshipRequest` | Pending sponsorship request |
| `SponsorshipRequest/expiry/{expires_at}/{collection_id}` | `[]byte{}` | Index: by request expiry block |
| `Flag/{target_type}/{target_id}` | `CollectionFlag` | Flag state for a collection or item |
| `Flag/review/{target_type}/{target_id}` | `[]byte{}` | Index: flagged content in review queue |
| `Flag/expiry/{expires_at}/{target_type}/{target_id}` | `[]byte{}` | Index: flag expiry |
| `HideRecord/value/{id}` | `HideRecord` | Hide record by ID |
| `HideRecord/count/` | `uint64` | Next hide record ID counter |
| `HideRecord/target/{target_type}/{target_id}/{id}` | `[]byte{}` | Index: hide records by target |
| `HideRecord/expiry/{appeal_deadline}/{id}` | `[]byte{}` | Index: unappealed hide deadline (auto-delete) and self-correct bond release. Appealed hides are not indexed; x/rep owns their deadline |
| `Endorsement/{collection_id}` | `Endorsement` | Endorsement record by collection ID |
| `Endorsement/expiry/{stake_release_at}/{collection_id}` | `[]byte{}` | Index: endorsement stake release |
| `Endorsement/pending/{endorsement_expiry}/{collection_id}` | `[]byte{}` | Index: unendorsed collection auto-prune |
| `ReactionLimit/{address}/{day}` | `ReactionCount` | Daily reaction counter (upvotes, downvotes, flags) |
| `ReactionDedup/{address}/{target_type}/{target_id}` | `uint8` | Dedup: 1 = upvoted, 2 = downvoted. Prevents same member from voting same target twice |
| `reaction/by_target/({target_type}/{target_id}, address)` | — | Reverse index of `ReactionDedup`; deleting a collection or item drops its dedup markers through it (no full scan) |
| `Item/by_onchain_ref/{module}:{entity_type}:{entity_id}/{item_id}` | `[]byte{}` | Reverse index for OnChainReference lookups |
| `Collection/by_status/{status}/{id}` | `[]byte{}` | Index: collections by status (for PendingCollections query) |
| `promotion_queue/{address}` | `int64` | Membership-driven promotion queue: addresses awaiting EndBlocker §10.0 drain, stamped with enqueue block height; exported verbatim in genesis (`promotion_queue`) since it is hook-driven (`pin` and `make_permanent` daily counters reuse the `ReactionLimit` prefix with category keys) |

**Module account** (`x/collect`): Holds **SPARK** (TTL collection deposits, TTL per-item deposits, sponsorship escrow deposits, endorsement creation fee escrow; hide-appeal bonds are held by x/rep) and **DREAM** (curator bonds, challenge deposits). Endorser DREAM stakes are held via x/rep keeper (not in the module account directly). Permanent deposits, sponsor fees, downvote costs, and all spam taxes are sent directly to the burn address.

---

## 5. Messages

### 5.1. MsgCreateCollection

```protobuf
message MsgCreateCollection {
  string creator = 1;
  CollectionType type = 2;
  Visibility visibility = 3;
  bool encrypted = 4;
  int64 expires_at = 5;

  // Public content (encrypted = false)
  string name = 6;
  string description = 7;
  string cover_uri = 8;
  repeated string tags = 9;

  // Private content (encrypted = true)
  bytes encrypted_data = 10;

  // Optional DREAM amount to lock as author bond
  string author_bond = 11 [(gogoproto.customtype) = "cosmossdk.io/math.Int", (gogoproto.nullable) = true];

  // Optional x/rep initiative to link for conviction propagation (0 = none, immutable)
  uint64 initiative_id = 12;
}

message MsgCreateCollectionResponse {
  uint64 id = 1;
}
```

**Fee logic:**
1. **Members**: Charge `base_collection_deposit` only. No surcharge.
2. **Non-members**: Charge `endorsement_creation_fee` (10 SPARK) — escrowed in module account (paid out on endorsement or refunded on pruning/deletion). Plus `base_collection_deposit` (held for TTL). `per_item_spam_tax` still applies when non-members add items.
3. TTL (`expires_at > 0`): transfer `base_collection_deposit` to module account
4. Permanent (`expires_at = 0`): burn `base_collection_deposit` (**members only** — non-members rejected)

"Member" here means an owner with member treatment: an `x/rep` member, **or a commons council/committee policy address** (`CommonsKeeper.IsGroupPolicyAddress`) acting for the community through a proposal. That covers ownership only (ACTIVE status, permanent collections, member fees); voting, flagging and other member actions stay with `x/rep` members. The motivating case is a federation peer's author-curation list, owned by the Operations Committee with members added as editor collaborators (see Section 15.2).

**Status assignment:**
- **Members**: `status = ACTIVE`, `community_feedback_enabled = true` (default)
- **Non-members**: `status = PENDING`, `seeking_endorsement = true`, `immutable = false`, `community_feedback_enabled = true` (default). Non-member collections start seeking endorsement immediately to appear in the endorsement discovery feed. Non-members can toggle this off via `MsgSetSeekingEndorsement` if they want to curate items before seeking endorsement

**Validation:**
- Owner must not exceed tiered `max_collections` for their trust level. Anonymous (shield-signed) creates skip this limit: every anonymous collection is owned by the shared shield address, so it would be one chain-wide cap; x/shield's epoch-scoped nullifier (domain 21, `epoch_window` 288) allows each member one anonymous collection per window (~1 day) instead
- **Anonymous creates** must be `PUBLIC` and unencrypted (`ErrAnonymousMustBePublic`), must set `expires_at > 0` (`ErrAnonymousPermanent`), and must not carry a positive `author_bond` (`ErrAnonymousAuthorBond`: a bond locked from the shield account holds no one accountable). They must run inside a consume-mode shielded exec whose `ExecNullifier` is in the context (`ErrAnonymousNoOwnerClaim` otherwise); its domain, scope and nullifier are stored as `anon_owner_domain/scope/tag` (section 18.3). They otherwise follow the member path (ACTIVE, TTL ≤ `max_ttl_blocks`) but take **no deposit and no fee**: the shield module account's balance is the communal gas reserve, not the member's money, so `deposit_amount` is recorded as 0 and nothing is escrowed or burned (§18.13)
- **Non-members must set `expires_at > 0`** — permanent collections require `x/rep` membership (or sponsorship after creation)
- Non-member TTL must be ≤ `max_non_member_ttl_blocks`; member TTL must be ≤ `max_ttl_blocks` (when `max_ttl_blocks > 0`)
- If `encrypted = false`: `name` 1–`max_name_length`; `description` ≤ `max_description_length`; `cover_uri` ≤ `max_reference_field_length`; each tag ≤ `max_tag_length`; tag count ≤ `max_tags_per_collection`; `encrypted_data` must be empty
- If `encrypted = true`: `encrypted_data` ≤ `max_encrypted_data_size`; structured fields must be empty; `visibility` must be `PRIVATE`
- If `visibility = PRIVATE`, `encrypted` must be `true`
- `encrypted = true` + `visibility = PUBLIC` is rejected
- If `expires_at > 0`, must be in the future

### 5.2. MsgUpdateCollection

```protobuf
message MsgUpdateCollection {
  string creator = 1;
  uint64 id = 2;
  CollectionType type = 3;
  int64 expires_at = 4;

  // Public content (collection encrypted = false)
  string name = 5;
  string description = 6;
  string cover_uri = 7;
  repeated string tags = 8;

  // Private content (collection encrypted = true)
  bytes encrypted_data = 9;

  // Community feedback toggle
  bool community_feedback_enabled = 10;
  bool update_community_feedback = 11;  // true to apply community_feedback_enabled value
}

message MsgUpdateCollectionResponse {}
```

**Validation:**
- `creator` must be collection owner. For an anonymous collection (owner = shield module account) the exec must also carry an x/shield ownership proof for this collection: `GetOwnershipTag(ctx)` must equal `anon_owner_tag` (section 18.3), else `ErrUnauthorized`
- **Anonymous owner restrictions** (`ErrAnonymousFixedField`): `expires_at` must stay equal to the current value (`expires_at = 0` would make the collection permanent, and moving it out would keep it alive without the community), and `update_community_feedback = true` with `community_feedback_enabled = false` is rejected (community feedback is how anonymous collections are held accountable)
- **Collection must not be `immutable`** (endorsed non-member collections cannot be edited until owner becomes member)
- Collection must have `status = ACTIVE` or `status = PENDING` (hidden collections cannot be edited)
- Same size constraints as create
- `visibility` and `encrypted` are immutable (not present in message)
- `community_feedback_enabled`: if `update_community_feedback = true`, applies the `community_feedback_enabled` value. Disabling freezes existing reaction/curation data (no new reactions or reviews accepted). Re-enabling allows new reactions and reviews. No effect on sentinel moderation — flagging and hiding always apply
- **Non-members cannot set `expires_at = 0`** — TTL→permanent conversion requires membership (or sponsorship via §5.17–5.19)
- **Permanent collections cannot set `expires_at > 0`** — permanent→TTL conversion is not allowed (deposits already burned; use MsgDeleteCollection instead)
- If `expires_at > 0`, must be in the future
- Member TTL update must remain ≤ `max_ttl_blocks` (when `max_ttl_blocks > 0`)
- Non-member TTL extension must remain ≤ `max_non_member_ttl_blocks` from original creation block

**TTL conversion (members only):** Setting `expires_at = 0` on a TTL collection converts it to permanent: the held collection deposit and all held item deposits are burned from the module account. `deposit_burned` set to `true`. Collection removed from expiry index. If a pending `SponsorshipRequest` exists, the escrowed deposits are refunded to the owner, the request is deleted, and its expiry index entry is removed (the direct conversion supersedes sponsorship).

### 5.3. MsgDeleteCollection

Deletes a collection and all associated state: items, collaborators, curation reviews, curation summary, sponsorship request, flags, hide records, endorsement record, and reaction dedup records for the collection and its items.

```protobuf
message MsgDeleteCollection {
  string creator = 1;
  uint64 id = 2;
}

message MsgDeleteCollectionResponse {}
```

**Validation:**
- `creator` must be collection owner. For an anonymous collection the exec must also carry an x/shield ownership proof whose tag equals `anon_owner_tag` (section 18.3), else `ErrUnauthorized`. An anonymous collection holds no deposits, so its deletion refunds nothing (§18.13)
- Collection must not be `HIDDEN` (`ErrCannotDeleteHidden`). A standing sentinel hide must be appealed first; allowing self-delete here would let the owner dodge the endorsement / collaborator slash decision (forfeit-by-delete). If the appeal upholds, status restores to ACTIVE and delete becomes available again.

**Cleanup:** If the collection has a TTL (`expires_at > 0`), its expiry index entry is removed. If a pending `SponsorshipRequest` exists, the escrowed permanent deposits are also refunded to the owner, the request deleted, and its expiry index entry removed.

**Deposit refund:** If `deposit_burned = false` (TTL): `deposit_amount` + `item_deposit_total` refunded from module account to owner. If `deposit_burned = true`: no refund.

**Pending challenge cleanup:** For each curation review on this collection where `challenged = true` and `overturned = false` (unresolved challenge): refund `challenge_deposit` from module account to the challenger, and decrement `pending_challenges` on the reviewed curator. This prevents permanent fund lockup and ensures curators can eventually unregister.

**PENDING collection deletion:** If the collection still holds an escrowed endorsement fee (`endorsement_fee_escrowed > 0`, a PENDING collection or one hidden while PENDING), that escrowed amount is partially refunded: `endorsement_deletion_burn_fraction` (default 10%) is burned to cover network costs, the remainder is refunded to the owner.

**Endorsed collection deletion:** If the collection was endorsed (`endorsed_by` is not empty) and the endorser's DREAM stake has not yet been released (`stake_released = false` on the `Endorsement` record): when status is **not** HIDDEN, the endorser's stake is released (unlocked) immediately via x/rep keeper — they already received their fee share and should not be penalized for the owner's own deletion. When status is **HIDDEN** (a sentinel hide stands and the appeal lane is settled), the endorser's locked DREAM is instead **burned** and an `endorser_rep_penalty` per-tag reputation deduction is applied across the collection's tags (this is the same slash branch as a rejected hide appeal). Since `MsgDeleteCollection` rejects HIDDEN outright, this HIDDEN-slash path is only reached via EndBlocker deletion of an unappealed expired hide (§10.3).

**Non-member collaborator stake settlement:** for each collaborator record carrying a `dream_stake`, the inviter's stake is settled via `releaseOrSlashCollabStake` during the collaborator-cleanup walk — full refund when the collection is ACTIVE, fractional burn (`non_member_collab_burn_fraction`) plus a per-tag `collab_inviter_rep_penalty` when the collection is HIDDEN. Failures are logged and never block deletion.

**Active appeal cleanup:** If there is an active hide appeal on this collection or any of its items (i.e., a `HideRecord` with `appealed = true` and `resolved = false`), the sentinel's bond commitment is released (no slash since there is no verdict) and the HideRecord is marked `resolved = true`. The x/rep appeal still settles its own bond when it ends, but collect's `RepAppealTarget` treats a resolved record as closed, so the verdict callbacks are no-ops and report no sentinel. No bond is released or slashed twice.

### 5.4. MsgAddItem

```protobuf
message MsgAddItem {
  string creator = 1;
  uint64 collection_id = 2;
  uint64 position = 3;

  // Public item content
  string title = 4;
  string description = 5;
  string image_uri = 6;
  ReferenceType reference_type = 7;
  NftReference nft = 8;
  LinkReference link = 9;
  OnChainReference on_chain = 10;
  CustomReference custom = 11;
  map<string, string> attributes = 12;

  // Private item content
  bytes encrypted_data = 13;
}

message MsgAddItemResponse {
  uint64 id = 1;
}
```

**Fee logic:**
- `per_item_deposit` charged to the **message signer** (`creator`) in SPARK — the adder always pays, even when adding to another owner's collection as a collaborator. This prevents collaborators from draining the owner's funds by adding items on their behalf. Deposit refunds on item removal or collection expiry go to the collection **owner** (not the original adder).
- Permanent collection (including sponsored): `per_item_deposit` burned immediately
- TTL collection: `per_item_deposit` held in module account; `item_deposit_total` incremented on parent
- Non-member: additionally charged `per_item_spam_tax` per item (burned)
- Anonymous collection (owner = shield module account): no `per_item_deposit` and no `per_item_spam_tax`; `item_deposit_total` stays 0 (§18.13)
- Removal refunds are capped at the `item_deposit_total` actually held, so a param change or a deposit-free (anonymous) collection never releases SPARK that was not collected

**Validation:**
- `creator` must be owner or EDITOR/ADMIN collaborator
- If `creator` is a collaborator (not owner), they must still be an active `x/rep` member (see §14.8)
- **Collection must not be `immutable`** (endorsed non-member collections cannot be modified)
- **Collection must not be HIDDEN** (`ErrContentHidden`): hidden content is the evidence an appeal jury judges, so it cannot change while moderation is open
- Collection must not have a pending `SponsorshipRequest` (item count is locked during sponsorship — see §3.16)
- Collection must not exceed `max_items_per_collection`
- `position`: insertion index in range [0, current `item_count`]. Items at `position` and above are shifted right by one. Use `position = item_count` (or omit / set to max uint64) to append at the end.
- If public: `title` ≤ `max_title_length`; `description` ≤ `max_description_length`; `image_uri` ≤ `max_reference_field_length`; exactly one reference matching `reference_type`; all reference string fields ≤ `max_reference_field_length`; `attributes` + `CustomReference.extra` combined count ≤ `max_attributes_per_item`; attribute key/value within length limits; `encrypted_data` must be empty
- If encrypted: `encrypted_data` ≤ `max_encrypted_data_size`; structured fields must be empty

### 5.5. MsgAddItems

```protobuf
message AddItemEntry {
  string title = 1;
  string description = 2;
  string image_uri = 3;
  ReferenceType reference_type = 4;
  NftReference nft = 5;
  LinkReference link = 6;
  OnChainReference on_chain = 7;
  CustomReference custom = 8;
  map<string, string> attributes = 9;
  bytes encrypted_data = 10;
}

message MsgAddItems {
  string creator = 1;
  uint64 collection_id = 2;
  repeated AddItemEntry items = 3;
}

message MsgAddItemsResponse {
  repeated uint64 ids = 1;
}
```

**Fee logic:** `items.length × per_item_deposit` charged to the **message signer** (`creator`) as a single transfer. Same burn/hold logic per collection type. Non-members additionally pay `items.length × per_item_spam_tax` (burned). Deposit refunds go to the collection owner (see §5.4). Items added to an anonymous collection pay neither (§18.13).

**Validation:**
- Same per-item validation as MsgAddItem (including immutability and sponsorship lock checks)
- `items` count 1–`max_batch_size`
- Total item count after addition ≤ `max_items_per_collection`

**Position assignment:** Batch-added items are appended sequentially at the end of the collection in the order they appear in the `items` array. The first item gets position `current_item_count`, the second `current_item_count + 1`, and so on.

### 5.6. MsgUpdateItem

```protobuf
message MsgUpdateItem {
  string creator = 1;
  uint64 id = 2;
  string title = 3;
  string description = 4;
  string image_uri = 5;
  ReferenceType reference_type = 6;
  NftReference nft = 7;
  LinkReference link = 8;
  OnChainReference on_chain = 9;
  CustomReference custom = 10;
  map<string, string> attributes = 11;
  bytes encrypted_data = 12;
}

message MsgUpdateItemResponse {}
```

**Validation:**
- Item must exist
- `creator` must be owner or EDITOR/ADMIN collaborator
- If `creator` is a collaborator (not owner), they must still be an active `x/rep` member (see §14.8)
- **Parent collection must not be `immutable`**
- **Neither the item nor its collection may be HIDDEN** (`ErrContentHidden`): hidden content is the evidence an appeal jury judges, so an owner cannot edit or remove it mid-appeal
- Same size constraints as MsgAddItem (title, description, image_uri, reference fields, attributes, encrypted_data)
- No additional deposit charged for updates
- No per-item spam tax charged for updates
- Updates are allowed during pending sponsorship (item count does not change)

### 5.7. MsgRemoveItem

Removes a single item. Positions compacted.

```protobuf
message MsgRemoveItem {
  string creator = 1;
  uint64 id = 2;
}

message MsgRemoveItemResponse {}
```

**Validation:**
- `creator` must be owner or EDITOR/ADMIN collaborator
- If `creator` is a collaborator (not owner), they must still be an active `x/rep` member (see §14.8)
- **Parent collection must not be `immutable`**
- **Neither the item nor its collection may be HIDDEN** (`ErrContentHidden`): hidden content is the evidence an appeal jury judges, so an owner cannot edit or remove it mid-appeal
- Item must exist
- Parent collection must not have a pending `SponsorshipRequest` (item count is locked during sponsorship)

**Deposit refund:** If parent collection `deposit_burned = false`, the `per_item_deposit` for this item is refunded from module account to collection owner. `item_deposit_total` decremented.

**Hide records:** an item that was hidden and restored keeps its `HideRecord`s. Removing the item drops their by-target index entries (`HideRecordByTarget`) and closes any record still open, as collection deletion and TTL expiry do; the records themselves stay for the sentinel's history. `MsgRemoveItems` does the same for every item of the batch.

### 5.8. MsgRemoveItems

Batch remove. All items must belong to the same collection. Positions compacted once after all removals (not per-item).

```protobuf
message MsgRemoveItems {
  string creator = 1;
  repeated uint64 ids = 2;
}

message MsgRemoveItemsResponse {}
```

**Validation:**
- All items must exist
- No duplicate IDs
- All items must belong to the same collection
- `creator` must be owner or EDITOR/ADMIN collaborator on that collection
- If `creator` is a collaborator (not owner), they must still be an active `x/rep` member (see §14.8)
- **Parent collection must not be `immutable`**
- **Neither the item nor its collection may be HIDDEN** (`ErrContentHidden`): hidden content is the evidence an appeal jury judges, so an owner cannot edit or remove it mid-appeal
- Parent collection must not have a pending `SponsorshipRequest` (item count is locked during sponsorship)
- `ids` count 1–`max_batch_size`

**Position compaction:** Items are removed, then remaining positions are compacted in a single pass to avoid O(N²) reshuffling.

### 5.9. MsgReorderItem

```protobuf
message MsgReorderItem {
  string creator = 1;
  uint64 id = 2;
  uint64 new_position = 3;
}

message MsgReorderItemResponse {}
```

**Validation:**
- `creator` must be owner or EDITOR/ADMIN collaborator
- If `creator` is a collaborator (not owner), they must still be an active `x/rep` member (see §14.8)
- **Parent collection must not be `immutable`** (endorsed non-member collections cannot be modified until owner becomes member)
- **Neither the item nor its collection may be HIDDEN** (`ErrContentHidden`): hidden content is the evidence an appeal jury judges, so an owner cannot edit or remove it mid-appeal
- Item must exist and belong to a collection where `creator` has write access
- `new_position` must be in range [0, `item_count - 1`]

### 5.10. MsgAddCollaborator

```protobuf
message MsgAddCollaborator {
  string creator = 1;
  uint64 collection_id = 2;
  string address = 3;
  CollaboratorRole role = 4;
}

message MsgAddCollaboratorResponse {}
```

**Validation:**
- `role` must be `EDITOR` or `ADMIN` (`ErrInvalidCollaboratorRole`)
- `creator` must be owner or ADMIN
- **Collection must not be `immutable`** (endorsed non-member collections cannot add collaborators until owner becomes member)
- `address` not already a collaborator or the owner
- Collection ≤ `max_collaborators_per_collection`
- **Member `address`**: added directly (no stake), any role.
- **Non-member `address`** (the address is not an active `x/rep` member): allowed only as `EDITOR` (else `ErrNonMemberAdminRole`). The inviter (`creator`) must meet `params.min_sponsor_trust_level` (else `ErrInviterTrustLevelTooLow`) and the collection's non-member slots must be below `params.max_non_member_collaborators_per_collection` (else `ErrMaxNonMemberCollaborators`). The inviter locks `params.non_member_collab_dream_stake` DREAM; the record's `inviter` and `dream_stake` are set and `non_member_collaborator_count` is incremented.

### 5.11. MsgRemoveCollaborator

```protobuf
message MsgRemoveCollaborator {
  string creator = 1;
  uint64 collection_id = 2;
  string address = 3;
}

message MsgRemoveCollaboratorResponse {}
```

**Validation:**
- `creator` must be owner or ADMIN (ADMIN cannot remove other ADMINs)
- **Collection must not be `immutable`** (endorsed non-member collections cannot modify collaborators until owner becomes member), unless self-removal
- Self-removal always allowed

**Stake settlement (non-member collaborators):** when the removed record carries a `dream_stake`, the inviter's stake is settled via `releaseOrSlashCollabStake` — full refund when the collection is `ACTIVE`, otherwise (`HIDDEN`) a `params.non_member_collab_burn_fraction` slice is burned (remainder refunded) and the inviter takes a per-tag `collab_inviter_rep_penalty` deduction across the collection's tags. `non_member_collaborator_count` is decremented. Stake-settlement failures in x/rep are logged and never block removal.

### 5.12. MsgUpdateCollaboratorRole

```protobuf
message MsgUpdateCollaboratorRole {
  string creator = 1;
  uint64 collection_id = 2;
  string address = 3;
  CollaboratorRole role = 4;
}

message MsgUpdateCollaboratorRoleResponse {}
```

**Validation:**
- `role` must be `EDITOR` or `ADMIN` (`ErrInvalidCollaboratorRole`)
- **Collection must not be `immutable`** (endorsed non-member collections cannot modify collaborator roles until owner becomes member)
- Only owner can grant/revoke ADMIN
- A stake-bearing (non-member) collaborator cannot be promoted to `ADMIN` (`ErrNonMemberAdminRole`)

### 5.13. Curator bonding (moved to x/rep)

> **Phase 1–4 bonded-role generalization:** the former collect-local `MsgRegisterCurator` / `MsgUnregisterCurator` have been subsumed by x/rep's generic `MsgBondRole` / `MsgUnbondRole`. Curator bonding flows through rep's role-typed endpoint; collect no longer owns a registration message.

Invoked as `tx rep bond-role ROLE_TYPE_COLLECT_CURATOR <amount>` / `tx rep unbond-role ROLE_TYPE_COLLECT_CURATOR <amount>`.

**Bond validation (enforced in rep against the collect-seeded `BondedRoleConfig`):**
- `creator` must be active `x/rep` member at or above `min_trust_level` (seeded from collect's `min_curator_trust_level`).
- Initial `amount` ≥ `min_bond` (seeded from collect's `min_curator_bond`).
- If previously demoted, must wait past `demotion_cooldown_until`.
- Age gate (`min_age_blocks`, seeded from collect's `min_curator_age_blocks`) is enforced at action time by x/rep's shared `EligibleForRole` gate (`ErrRoleTooNew`, wrapped in `ErrNotCurator` by `MsgRateCollection`), not at bond time.

**Unbond validation (enforced in rep):**
- Record must exist.
- `bond_status` must not already be `UNBONDING` — one in-flight unbond per role at a time.
- Available bond (`current_bond - total_committed_bond`) must cover the unbond amount. Slash budgets reserved by in-flight `MsgChallengeReview` lock the corresponding chunk until the challenge resolves.

**Unbond mechanics (queued path, `curator_unbond_cooldown > 0`, default 7 days):**
- DREAM stays locked and slashable. `BondedRole.pending_unbond_amount` is set; `unbond_completion_time = now + curator_unbond_cooldown`.
- `bond_status` flips to `BONDED_ROLE_STATUS_UNBONDING`. `MsgRateCollection` keeps working while the staying bond (`current_bond - pending_unbond_amount`) still covers `min_curator_bond` (a partial unbond), and rejects once it does not (a full exit) — the same `EligibleForRole` gate as `MsgHideContent`. Liability containment comes from rep's pending-aware `ReserveBond`: a rating reserved mid-unbond draws only on staying bond.
- The rep EndBlocker's `MatureUnbonds` finalizes when `unbond_completion_time` elapses: unlocks the remaining `pending_unbond_amount` (after any mid-cooldown slashes), reduces `current_bond` by the unlocked amount, and recomputes status from the final bond against `min_curator_bond` / `curator_demotion_threshold` (partial unbonds that stay ≥ `min_bond` return to `NORMAL`; drops below `demotion_threshold` land at `DEMOTED` with `curator_demotion_cooldown` gating re-bonding).

When `curator_unbond_cooldown == 0` the legacy immediate-unlock path applies: DREAM is released in the same transaction and `bond_status` is recomputed from the new `current_bond` (NORMAL / RECOVERY / DEMOTED).

**Idle-bond limits.** Two governance-only params, `max_curator_bond` (field 72, math.Int string, default 2,500 DREAM, empty or 0 = no cap) and `curator_inactivity_unbond_epochs` (field 73, default 30, 0 = never), are projected into the curator's `BondedRoleConfig`; `MsgUpdateParams` writes the config through. A curator bond cannot exceed the cap, and a curator who rates nothing for that many x/rep epochs, while other curators do, has the uncommitted bond queued for unbonding by x/rep. See "Idle-bond limits" in [x-rep-spec.md](x-rep-spec.md).

### 5.15. MsgRateCollection

```protobuf
message MsgRateCollection {
  string creator = 1;
  uint64 collection_id = 2;
  CurationVerdict verdict = 3;
  repeated string tags = 4;
  string comment = 5;
}

message MsgRateCollectionResponse {
  uint64 review_id = 1;
}
```

**Validation:**
- `creator` must be a registered active curator with `bond_amount ≥ min_curator_bond`
- `creator` must still meet `min_curator_trust_level` (trust level re-checked on every rating, not just at registration)
- Curator must have been registered for at least `min_curator_age_blocks` (prevents register-rate-unregister sybil)
- Collection must be `VISIBILITY_PUBLIC` with `status = ACTIVE`
- Collection must have `community_feedback_enabled = true`
- Collection must not be expired (`expires_at = 0` or `expires_at > current_block`)
- `creator` must not be owner or collaborator of the collection
- `creator` must not have an active (non-overturned) review for this collection — curators may re-review after a successful challenge overturns their previous review
- Active (non-overturned) reviews for collection < `max_reviews_per_collection`
- `tags` count ≤ `max_tags_per_review`; each tag 1–`max_tag_length`, lowercase alphanumeric + hyphens
- `comment` ≤ `max_review_comment_length`
- `verdict` must be UP or DOWN
- Curator must not have exceeded `max_reviews_per_collection` reviews today (curator daily rate limit using the shared daily reaction counter)

**Logic:**
1. Create CurationReview record
2. Increment `total_reviews` on the curator
3. Increment daily review counter for the curator
4. Update CurationSummary (increment `up_count` or `down_count`, merge tags)

### 5.16. MsgChallengeReview

```protobuf
message MsgChallengeReview {
  string creator = 1;
  uint64 review_id = 2;
  string reason = 3;
}

message MsgChallengeReviewResponse {}
```

**Validation:**
- `creator` must be active `x/rep` member
- Review must exist, not already challenged or overturned
- Review's parent collection must not be expired (`expires_at = 0` or `expires_at > current_block`)
- Review within `challenge_window_blocks` of creation
- `creator` must not be the review's curator (alias-aware `SameMember`: a migrated curator cannot challenge its own review from the new key)
- `reason` ≤ `max_challenge_reason_length`
- `creator` must post `challenge_deposit` (DREAM, held in module account)

**Logic:**
1. Mark review `challenged = true`, set `challenger = creator`
2. Increment `pending_challenges` on the reviewed curator
3. Transfer `challenge_deposit` from `creator` to module account

The locked amount is recorded on the review (`challenge_deposit`); every later unlock or burn uses it.

**Resolution** (via `MsgResolveCurationChallenge`, §5.16a):
- **Upheld**: Review marked `overturned = true`, CurationSummary recalculated. The curator's `committed_slash` is slashed (burned) on the `COLLECT_CURATOR` bonded role; `challenge_reward_fraction` (default 80%) of it is **minted** to the challenger as fresh DREAM (net supply change: minus the unrewarded remainder). Overturned outcome recorded on rep's `RoleActivity`; consecutive-overturn demotion applies. Challenge deposit refunded (unlocked).
- **Rejected**: Review stands. Committed slash released, upheld outcome recorded. Challenge deposit burned out of the lock (`BurnLockedDREAM`). `challenger` is cleared so neither collection deletion nor the timeout refunds the burned deposit.
- **Not adjudicated** (timeout, §10.7): a challenge with no verdict `ChallengeResolutionTimeoutBlocks` (compiled constant, 201,600 blocks ≈ 14 days) after filing is resolved neutrally: the curator's `committed_slash` is released, the challenge deposit refunded, no curator outcome recorded. The review stays `challenged = true` (cannot be re-challenged) with `challenger` cleared; a later verdict is refused.
- **Review missing** (collection deleted or expired during jury deliberation): No-op — the deletion/expiry cleanup already refunded the challenge deposit and decremented `pending_challenges`. `ResolveChallengeResult` returns nil without modifying any state. This prevents double-refunds, unwarranted bond slashing, and `pending_challenges` underflow.

### 5.16a. MsgResolveCurationChallenge

```protobuf
message MsgResolveCurationChallenge {
  string creator = 1;    // gov authority, Commons Council policy or Commons Operations Committee policy
  uint64 review_id = 2;
  bool upheld = 3;       // true = challenger wins (review overturned, curator slashed)
  string reason = 4;     // <= max_challenge_reason_length
}
```

Delivers the verdict on a pending curation challenge. Curation challenges have no x/rep jury of their own (rep's moderation-appeal machinery slashes the content-sentinel role, not the curator role), so the verdict is a committee decision: `x/commons.IsCouncilOrCommitteePolicy(ctx, creator, "commons", "operations")` — an executed Operations Committee (or Commons Council) proposal or x/gov, never an individual committee member. The message is in the Operations Committee's `AllowedMessages`. It calls `ResolveChallengeResult` (outcomes above); the challenge's `CurationChallengeDeadline` entry is dropped as stale by the timeout sweep. Not session-delegable.

### 5.17. MsgRequestSponsorship

Non-member collection owner requests sponsorship for permanence. Escrows the full permanent deposit.

```protobuf
message MsgRequestSponsorship {
  string creator = 1;
  uint64 collection_id = 2;
}

message MsgRequestSponsorshipResponse {}
```

**Validation:**
- `creator` must be the collection owner
- Collection must not be HIDDEN (`ErrCollectionNotActive`); a PENDING (unendorsed) collection can be sponsored
- Collection must be a TTL collection (`expires_at > 0`, `deposit_burned = false`)
- `creator` must **not** be an active `x/rep` member (members can convert to permanent directly via MsgUpdateCollection)
- No existing sponsorship request for this collection
- Collection must not have already been sponsored

**Fee logic:**
1. Calculate permanent deposit: `base_collection_deposit + (item_count × per_item_deposit)`
2. Transfer full amount from `creator` to module account (escrow)
3. Create `SponsorshipRequest` with `expires_at = current_block + sponsorship_request_ttl_blocks`

### 5.18. MsgCancelSponsorshipRequest

Owner cancels a pending sponsorship request. Escrowed deposits refunded.

```protobuf
message MsgCancelSponsorshipRequest {
  string creator = 1;
  uint64 collection_id = 2;
}

message MsgCancelSponsorshipRequestResponse {}
```

**Validation:**
- `creator` must be the collection owner
- Active sponsorship request must exist for this collection

**Logic:**
1. Refund escrowed `collection_deposit + item_deposit_total` from module account to `creator`
2. Delete `SponsorshipRequest` and its expiry index entry

### 5.19. MsgSponsorCollection

Trusted member sponsors a non-member collection for permanence.

```protobuf
message MsgSponsorCollection {
  string creator = 1;
  uint64 collection_id = 2;
}

message MsgSponsorCollectionResponse {}
```

**Validation:**
- `creator` must be an active `x/rep` member at or above `min_sponsor_trust_level`
- `creator` must **not** be the collection owner (no self-sponsorship)
- Collection must not be HIDDEN (`ErrCollectionNotActive`)
- Sponsoring a PENDING collection completes its endorsement stage in the endorser's place: it leaves the `EndorsementPending` prune (which would otherwise delete it after it became permanent, burning the sponsor fee and the escrow), turns ACTIVE, and its escrowed endorsement fee is refunded to the owner (no endorser earned it). It does not become `immutable` (no endorser stake stands behind the content), so the owner can keep adding items, paying the permanent per-item deposit
- Active sponsorship request must exist for this collection
- Collection must still be a TTL collection (not expired)

**Logic:**
1. Charge `sponsor_fee` from `creator` — **burned** (skin in the game)
2. Burn the escrowed permanent deposits (`collection_deposit + item_deposit_total`) from module account
3. Refund the original TTL deposits (`deposit_amount + item_deposit_total` on Collection) from module account to collection owner
4. Update collection deposit fields: `deposit_amount` = escrowed `collection_deposit`, `item_deposit_total` = escrowed `item_deposit_total` (reflects the permanent amounts that were burned)
5. Convert collection to permanent: set `expires_at = 0`, `deposit_burned = true`
6. Set `sponsored_by = creator` on Collection
7. Delete `SponsorshipRequest` and its expiry index entry
8. Remove collection from expiry index

### 5.20. MsgUpdateParams

```protobuf
message MsgUpdateParams {
  string authority = 1;  // Must be x/gov module account
  Params params = 2;
}

message MsgUpdateParamsResponse {}
```

**Validation:**
- `authority` must be the `x/gov` module account (strict bytes-equal check)

### 5.21. MsgUpdateOperationalParams

Update operational (non-critical) parameters via Commons Operations Committee.

```protobuf
message MsgUpdateOperationalParams {
  string authority = 1;  // Must be authorized by x/commons Operations Committee
  CollectOperationalParams operational_params = 2;
}

message MsgUpdateOperationalParamsResponse {}
```

**Validation:**
- `authority` must pass `x/commons.IsCouncilOrCommitteePolicy(ctx, authority, "commons", "operations")` — x/gov authority, Commons Council policy address, or Operations Committee **policy** address (an executed committee proposal). An individual committee member is refused: these params move value (fees, deposits, commits) and set clocks.
- `operational_params` must pass field-level validation (positive fees, valid trust levels, positive timeouts, etc.)
- The merged params must stay inside compiled hard bounds (`ValidateOperationalBounds`, x/collect/types/params.go): `hide_expiry_blocks`, `endorsement_expiry_blocks`, `endorsement_stake_duration`, `flag_expiration_blocks` and `challenge_window_blocks` in [14,400, 1,296,000] blocks (~1-90 days); `appeal_cooldown_blocks` <= 14,400; `sentinel_commit_amount` and `challenge_deposit` in [1, 10,000] DREAM; `endorsement_creation_fee` <= 1,000,000 SPARK. Governance (`MsgUpdateParams`) and genesis are not bound by these (e2e configs use short test windows).

**Logic:**
1. Verify council authorization
2. Validate operational params in isolation
3. Fetch current full `Params`
4. Merge: apply operational fields onto current params (governance-only fields preserved)
5. Validate merged params (cross-field invariants)
6. Store merged params

### 5.22. MsgUpvoteContent

```protobuf
message MsgUpvoteContent {
  string creator = 1;
  uint64 target_id = 2;
  FlagTargetType target_type = 3;   // COLLECTION or ITEM
}

message MsgUpvoteContentResponse {}
```

**Validation:**
- `creator` must be an active `x/rep` member
- Target must exist and have status = ACTIVE
- Target must be a public, active collection (`visibility = PUBLIC`, `status = ACTIVE`) or an item within such a collection
- If `target_type = COLLECTION`: collection must have `community_feedback_enabled = true`
- If `target_type = ITEM`: parent collection must have `community_feedback_enabled = true`
- `creator` must not be the collection owner or a collaborator
- `creator` must not have already voted (upvote or downvote) on this target (`ReactionDedup` key must not exist)
- `creator` must not exceed `max_upvotes_per_day` (rolling 24h window)
- Anonymous `creator` (shield module account, via `MsgShieldedExec`): the owner/collaborator check, the `ReactionDedup` check, and the daily limit are skipped. Every anonymous member shares that address, so x/shield's nullifier (one vote per member per target) and per-identity rate limit apply instead

**Logic:**
1. Increment `upvote_count` on target
2. Store `ReactionDedup/{creator}/{target_type}/{target_id} = 1` (upvote marker; not written for anonymous votes)
3. Emit `content_upvoted` event

### 5.23. MsgDownvoteContent

```protobuf
message MsgDownvoteContent {
  string creator = 1;
  uint64 target_id = 2;
  FlagTargetType target_type = 3;   // COLLECTION or ITEM
}

message MsgDownvoteContentResponse {}
```

**Validation:**
- `creator` must be an active `x/rep` member
- Target must exist and have status = ACTIVE
- Target must be a public, active collection (`visibility = PUBLIC`, `status = ACTIVE`) or an item within such a collection
- If `target_type = COLLECTION`: collection must have `community_feedback_enabled = true`
- If `target_type = ITEM`: parent collection must have `community_feedback_enabled = true`
- `creator` must not be the collection owner or a collaborator
- `creator` must not have already voted (upvote or downvote) on this target (`ReactionDedup` key must not exist)
- `creator` must not exceed `max_downvotes_per_day` (rolling 24h window)
- Anonymous `creator` (shield module account): the owner/collaborator check, the `ReactionDedup` check, and the daily limit are skipped, as for `MsgUpvoteContent`

**Fee logic:** `downvote_cost` (25 SPARK) is **burned immediately**. No refund. This ensures downvotes represent serious signals. Anonymous downvotes pay no `downvote_cost`: the shield module account would pay it from its gas reserve, not the anonymous member.

**Logic:**
1. Burn `downvote_cost` from `creator` (skipped for anonymous downvotes)
2. Increment `downvote_count` on target
3. Store `ReactionDedup/{creator}/{target_type}/{target_id} = 2` (downvote marker; not written for anonymous votes)
4. Emit `content_downvoted` event

### 5.24. MsgFlagContent

```protobuf
message MsgFlagContent {
  string creator = 1;
  uint64 target_id = 2;
  FlagTargetType target_type = 3;   // COLLECTION or ITEM
  ModerationReason reason = 4;
  string reason_text = 5;           // Required if reason = OTHER
}

message MsgFlagContentResponse {}
```

**Validation:**
- `creator` must be an active `x/rep` member (members-only flagging)
- Target must exist and have status = ACTIVE
- Target must be a public, active collection (`visibility = PUBLIC`, `status = ACTIVE`) or an item within such a collection
- `creator` must not have already flagged this target
- `creator` must not exceed `max_flags_per_day` (rolling 24h window)
- If `reason = OTHER`: `reason_text` must be 1–`max_flag_reason_length`
  (`ErrFlagReasonTextRequired` / `ErrFlagReasonTextTooLong`)
- If `reason != OTHER`: `reason_text` must be empty (`ErrFlagReasonTextForbidden`)

**CLI:** `reason` takes the autocli short spelling — the enum-name prefix
stripped and kebab-cased, e.g. `low-quality`, not `MODERATION_REASON_LOW_QUALITY`.
`reason-text` is an optional trailing positional, so a non-OTHER flag is three
arguments:

```
sparkdreamd tx collect flag-content 1 collection low-quality --from alice
sparkdreamd tx collect flag-content 1 collection other "links to a phishing clone" --from alice
```

**Logic:**
1. Create or update `CollectionFlag` for the target:
   - Add `FlagRecord` with weight = 2 (member weight)
   - Increment `total_weight`
   - Update `last_flag_at`
   - If `total_weight ≥ flag_review_threshold` and not already `in_review_queue`: set `in_review_queue = true`
2. Cap `flag_records` at `max_flaggers_per_target` (oldest records dropped after cap)
3. Emit `content_flagged` event

### 5.25. MsgHideContent

Sentinel hides a public collection or item for policy violation. Uses the shared x/forum sentinel identity — sentinels bonded for x/forum automatically have moderation authority in x/collect.

```protobuf
message MsgHideContent {
  string creator = 1;
  uint64 target_id = 2;
  FlagTargetType target_type = 3;   // COLLECTION or ITEM
  ModerationReason reason_code = 4;
  string reason_text = 5;
}

message MsgHideContentResponse {
  uint64 hide_record_id = 1;
}
```

**Authority selection** (the `authority` field, mirroring forum — see
the Shared ModerationAuthority section of docs/x-forum-spec.md):
- `AUTO` (default): sentinel path if `creator` is an eligible bonded sentinel, else council path if council-authorized, else error
- `SENTINEL`: force the sentinel path; no silent fallback to council
- `COUNCIL`: force the council path (x/gov authority, Commons Council policy address, or Operations Committee member via `IsCouncilAuthorized`); the deliberate "act as committee" choice

**Validation (both paths):**
- Target must exist and have status = ACTIVE
- Target must not already be hidden (prevents duplicate hide records for the same target)
- Target must be a public, active collection (`visibility = PUBLIC`, `status = ACTIVE`) or an item within such a collection
- If `reason_code = OTHER`: `reason_text` must be non-empty and ≤ `max_flag_reason_length`
- If `reason_code != OTHER`: `reason_text` must be empty (structured reasons don't allow free text)

**Validation (sentinel path only):**
- `creator` must not be the collection owner or, for an item, the address that added it (`ErrSelfModeration`, alias-aware): a sentinel hide is a rewarded action, so moderating one's own content would be paid self-dealing (as forum's FRM-28). The council path is unaffected
- `creator` must pass x/rep's shared `EligibleForRole` gate (same check forum uses): NORMAL/RECOVERY eligible; UNBONDING eligible only while the staying bond (current - pending_unbond) covers the role's configured `min_bond`; DEMOTED never. Rep tier / trust gates were already enforced at bond time by `MsgBondRole`.
- `creator` must not be in the shared overturn cooldown (`RoleActivity.overturn_cooldown_until` on x/rep's shared content-sentinel record — a lost appeal on EITHER moderation surface starts it)
- Every successful sentinel-path hide is credited to x/rep's shared `RoleActivity` record (action kind `collect_hide`) for reward-epoch activity; collect appeals record `collect_appeal_filed` (cross-surface Gate 4 appeal rate) and jury verdicts feed the shared streaks, accuracy ring, and streak demotion via `RecordRoleOutcome`
- Sentinel must have available bond ≥ `sentinel_commit_amount` (available = current bond - total committed across x/forum + x/collect)
- Sentinel must be under `max_hides_per_sentinel_per_day` for the current block-height day (same daily-counter family as pins/flags/reactions); a later self-correct unhide does not refund the slot
- The council path skips the bond and rate limit (matches forum's gov path — council accountability is political, not bonded)

**Logic:**
1. Set target status to HIDDEN
2. Sentinel path: commit `sentinel_commit_amount` (100 DREAM) from the sentinel's bond (cross-module bond commitment). Council path: `Sentinel = ""`, `CommittedAmount = 0` — the appeal/expiry handlers skip all bond operations via `IsPositive()` guards
3. Create `HideRecord` with `appeal_deadline = current_block + hide_expiry_blocks`
4. Clear any existing `CollectionFlag` for this target (moderation action supersedes flags)
5. When hiding a **collection**: slash the author's bond (`SlashAuthorBond`) and apply a per-tag `author_rep_penalty` deduction across the collection's tags (best-effort; skipped if no tags or zero penalty). Applies on BOTH paths (a hide is a hide from the author's perspective); snapshotted for restore by author-favoring reversals.
6. If hiding a collection: all items within are implicitly hidden (excluded from queries)
7. Emit `content_hidden` event (carries `authority` = sentinel|council, `creator`, and `author`/`rep_penalty`/`rep_penalty_tags` attributes when the author penalty was applied)

### 5.26. MsgAppealHide

Collection or item owner appeals a hide action — sentinel or council alike (council hides are appealable in collect, unlike forum's gov hides, because collect's lifecycle deletes at the deadline). Routed to x/rep jury for resolution.

```protobuf
message MsgAppealHide {
  string creator = 1;
  uint64 hide_record_id = 2;
}

message MsgAppealHideResponse {}
```

**Validation:**
- `creator` must be the owner of the hidden collection, or for hidden items, the item adder (`added_by`) or the parent collection owner
- `HideRecord` must exist, not already appealed, not resolved
- Must wait at least `appeal_cooldown_blocks` after hide
- Appeal deadline must not have passed (`current_block < appeal_deadline`)

**Logic:**
1. Open an x/rep moderation appeal: `CreateGovActionAppeal(GOV_ACTION_TYPE_COLLECT_HIDE, "<hide_record_id>", creator, reason)`. x/rep charges its standard appeal bond (`DefaultAppealBondAmount`, 10 SPARK), seats a jury (excluding the appellant and the hiding sentinel) and sets its own deadline (`DefaultAppealDeadline`, 14 days).
2. Remove the HideRecord's `HideRecord/expiry/` entry (no auto-deletion while appealed).
3. Mark `HideRecord.appealed = true` and store `appeal_id`.
4. Record `collect_appeal_filed` on the sentinel's RoleActivity (Gate 4 appeal rate).
5. Emit `hide_appealed` (with `appeal_id`); x/rep emits `gov_action_appealed`.

x/rep's `MsgAppealGovAction` rejects `COLLECT_HIDE`. Collect appeals must be filed here, where the appellant and record checks live.

**Resolution** (x/rep calls collect's `RepAppealTarget`, [x/collect/keeper/appeal_target.go](../x/collect/keeper/appeal_target.go), registered in `app.go` via `RepKeeper.RegisterModerationAppealTarget`). x/rep applies the appeal bond flow, the sentinel bond release or slash, and the `RecordRoleOutcome` verdict itself; collect only changes its own state:
- **OVERTURNED (appellant wins; `ReverseSentinelAction`):**
  - Target restored to ACTIVE.
  - Author bond and per-tag rep penalty restored from the HideRecord snapshots (mint-back, so supply is net zero across slash and restore).
  - An endorsed non-member collection's endorser stake is NOT slashed.
  - HideRecord marked `resolved = true`; emits `hide_appeal_overturned`.
  - x/rep refunds the appeal bond in full and slashes the sentinel by the committed amount.
- **UPHELD (hide stands; `OnAppealOutcome`):**
  - HideRecord marked `resolved = true` first, so the endorsement slash gate does not treat the appeal as in flight.
  - Target deleted exactly as for an unappealed expired hide (§10.3), including the endorser burn and `endorser_rep_penalty` for an endorsed non-member collection.
  - Emits `hide_appeal_rejected`.
  - x/rep burns half the bond, sends the other half to the sentinel reward pool, and releases the sentinel bond.
- **Timeout (no verdict by x/rep's deadline; `OnAppealOutcome`):**
  - Target restored to ACTIVE (favors the appellant), and author penalties restored.
  - Collect releases the sentinel's committed bond (no penalty), since x/rep does not touch it on a timeout.
  - HideRecord marked `resolved = true`; emits `hide_appeal_timeout`.
  - x/rep refunds half the bond and burns half.

### 5.26a. MsgUnhideContent

Reverses a hide before an appeal is filed. Two authorization paths:
sentinel self-correction (the hiding sentinel fixing an honest mistake at
zero cost to the innocent owner) and council unhide (reversing council
hides and overriding sentinel hides — closes the "nobody noticed the bad
hide before the deletion deadline" gap).

```protobuf
message MsgUnhideContent {
  string creator = 1;
  uint64 hide_record_id = 2;
}

message MsgUnhideContentResponse {}
```

**Validation:**
- `HideRecord` must exist, not resolved, not appealed — for BOTH paths (once appealed, the jury owns the outcome; deliberate deviation from forum, whose council unhide ignores appeal state — collect's appeal opens an x/rep appeal case with its own bond)
- Council path (`IsCouncilAuthorized`): any unresolved, unappealed hide — council hides and sentinel hides alike — at any time before resolution; no window
- Sentinel path: `creator` must be the sentinel who created the hide, within `sentinel_unhide_window_blocks` of `hidden_at` (boundary inclusive); no owner self-unhide
- No bonded-role status check on the sentinel path: a since-demoted or unbonded sentinel can still walk back their own hide (unhide undoes harm)
- Target must still exist (deleted-while-hidden fails without resolving the record; expiry cleanup handles it)

**Logic:**
1. Target restored to ACTIVE (collections also move in the `CollectionsByStatus` index)
2. Author bond + per-tag rep penalty restored from the HideRecord snapshots (best-effort, mirroring the hide-side slash) — both paths
3. HideRecord marked `resolved = true`; `self_corrected = true` only on the sentinel path
4. Bond handling differs by path:
   - **Sentinel self-correct**: the `HideRecord/expiry/` entry is retained and the committed bond stays reserved until the original `appeal_deadline`; the EndBlocker releases it there. Combined with the unrefunded daily-cap slot, hide/unhide cycling costs a `max_hides_per_sentinel_per_day` slot AND a second `sentinel_commit_amount` reservation per cycle
   - **Council unhide**: any committed bond (i.e. when overriding a sentinel hide) is released immediately and the expiry entry removed — the override is not the sentinel's doing, so no anti-cycling retention; the sentinel's daily slot stays consumed
5. Emit `content_unhidden` event (`unhidden_by`, `is_council`, `is_self_correct`, restore attributes)

### 5.27. MsgEndorseCollection

A member endorses a non-member's PENDING collection, making it publicly visible but immutable.

```protobuf
message MsgEndorseCollection {
  string creator = 1;
  uint64 collection_id = 2;
}

message MsgEndorseCollectionResponse {}
```

**Validation:**
- `creator` must be an active `x/rep` member
- Collection must exist and have status = PENDING
- Collection owner must NOT be an `x/rep` member (member collections don't need endorsement)
- `seeking_endorsement` must be `true`
- `creator` must NOT be the collection owner
- Collection must not already be endorsed

**Logic:**
1. Stake `endorsement_dream_stake` (100 DREAM) from `creator` via x/rep keeper
2. Create `Endorsement` record with `stake_release_at = current_block + endorsement_stake_duration`
3. Set collection `status = ACTIVE`, `endorsed_by = creator`, `immutable = true`
4. Split the escrowed creation fee (the collection's `endorsement_fee_escrowed`, not the current `endorsement_creation_fee`):
   - 80% (`endorsement_fee_endorser_share`) sent from module account to `creator`
   - 20% burned from module account
5. Emit `collection_endorsed` event

### 5.28. MsgSetSeekingEndorsement

Non-member collection owner signals that their collection is ready for endorsement review.

```protobuf
message MsgSetSeekingEndorsement {
  string creator = 1;
  uint64 collection_id = 2;
  bool seeking = 3;                 // true = ready for endorsement, false = not ready
}

message MsgSetSeekingEndorsementResponse {}
```

**Validation:**
- `creator` must be the collection owner
- Collection must have status = PENDING (not yet endorsed)
- Collection must not already be endorsed

**Logic:**
1. Set `seeking_endorsement = seeking` on the collection
2. Emit `seeking_endorsement_updated` event

### 5.29. MsgPinCollection

**Strict separation (mirrors x/blog and x/forum).** Pin is a **display-only
marker** — it sets `Collection.pinned = true` and does **not** touch the
lifecycle. The target must already be permanent; lifecycle promotion is owned
exclusively by `MsgMakeCollectionPermanent` (§5.31). An ephemeral target is
rejected with `ErrCannotPinEphemeral` so callers can't conflate "feature this"
with "preserve this".

```protobuf
message MsgPinCollection {
  string creator = 1;           // Member pinning the collection
  uint64 collection_id = 2;
}

message MsgPinCollectionResponse {}
```

**Validation:**
1. `creator` must be an active x/rep member at or above `pin_min_trust_level` (default ESTABLISHED)
2. Collection must exist and have `status = ACTIVE`
3. Collection must already be permanent (`expires_at == 0`) — ephemeral targets rejected with `ErrCannotPinEphemeral`
4. Collection must not already be pinned (`ErrCollectionAlreadyPinned`)
5. `creator` must not exceed `max_pins_per_day` (rolling 24h window; shared counter with Unpin so a Pin → Unpin → Pin rotation can't bypass the cap)

**Logic:**
1. Set `pinned = true`
2. Emit `collect.collection.pinned` event with `collection_id`, `pinned_by`

### 5.30. MsgUnpinCollection

Clears the display-only `pinned` marker.

```protobuf
message MsgUnpinCollection {
  string creator = 1;
  uint64 collection_id = 2;
}

message MsgUnpinCollectionResponse {}
```

**Validation:**
1. Collection must exist and currently be pinned (`ErrCollectionNotPinned` otherwise — the message is rejected, not silently no-op'd, when already unpinned)
2. `creator` must be an active x/rep member at or above `pin_min_trust_level`
3. `creator` must not exceed `max_pins_per_day` (same shared counter as Pin)

**Logic:**
1. Set `pinned = false`
2. Emit `collect.collection.unpinned` event with `collection_id`, `unpinned_by`

### 5.31. MsgMakeCollectionPermanent

Flips an ephemeral collection to permanent by burning its escrowed deposits —
the lifecycle action that the pre-rework `MsgPinCollection` used to perform.
Gated on its own trust level (`make_permanent_min_trust_level`, default
PROVISIONAL — lower than `pin_min_trust_level`, since preservation is a smaller
curator action than featuring) and its own daily quota.

```protobuf
message MsgMakeCollectionPermanent {
  string creator = 1;
  uint64 collection_id = 2;
}

message MsgMakeCollectionPermanentResponse {}
```

**Validation:**
1. `creator` must be an active x/rep member at or above `make_permanent_min_trust_level` (default PROVISIONAL = 1); failures wrap `ErrMakePermanentTrustLevelTooLow`
2. Collection must exist and have `status = ACTIVE`
3. Expired-but-not-yet-pruned targets (`expires_at > 0 && expires_at <= current_block`) are rejected with `ErrCollectionExpired` to avoid racing the next EndBlocker
4. **Idempotent on already-permanent** (`expires_at == 0`): returns success without state change (and without spending a daily slot), so callers can blindly upgrade-then-pin
5. `creator` must not exceed `max_make_permanent_per_day` (per-UTC-day counter, independent of `max_pins_per_day`)

**Logic:**
1. Set `expires_at = 0`, `deposit_burned = true`; clear `conviction_sustained` if set
2. Settle the deposits (`deposit_amount + item_deposit_total`):
   - `creator` is the owner (alias-aware): burn the escrowed deposits.
   - `creator` is a third party: the escrowed deposits are refunded to the owner and the caller burns an equal amount from its own balance (as sponsorship does). Preserving someone else's collection therefore never destroys the owner's refundable deposit.
3. Remove the `CollectionsByExpiry` entry so the TTL prune never fires; pin markers are untouched
4. If a `SponsorshipRequest` is pending, refund its escrow to the requester and delete it with its expiry index entry (the direct conversion supersedes sponsorship, as in `MsgUpdateCollection`)
5. Emit `collect.collection.upgraded` event with `collection_id`, `owner`, `by`, `via=make_permanent`, `deposit_burned`, `paid_by_caller`

---

## 6. Queries

| Query | Input | Output | Description |
|-------|-------|--------|-------------|
| `Collection` | `uint64 id` | `Collection` | Get collection by ID (any visibility) |
| `CollectionsByOwner` | `string owner`, pagination | `[]Collection` | All collections for an owner |
| `PublicCollections` | pagination | `[]Collection` | Public collections only |
| `PublicCollectionsByType` | `CollectionType`, pagination | `[]Collection` | Public, filtered by type |
| `CollectionsByCollaborator` | `string address`, pagination | `[]Collection` | Collections where address collaborates |
| `Item` | `uint64 id` | `Item` | Single item |
| `Items` | `uint64 collection_id`, pagination | `[]Item` | Items in collection (by position) |
| `ItemsByOwner` | `string owner`, pagination | `[]Item` | All items across owner's collections |
| `Collaborators` | `uint64 collection_id` | `[]Collaborator` | Collaborators for a collection |
| `Curator` | `string address` | `Curator` | Single curator record |
| `ActiveCurators` | pagination | `[]Curator` | All active curators |
| `CurationSummary` | `uint64 collection_id` | `CurationSummary` | Aggregate quality signal |
| `CurationReviews` | `uint64 collection_id`, pagination | `[]CurationReview` | Reviews for a collection |
| `CurationReviewsByCurator` | `string curator`, pagination | `[]CurationReview` | All reviews by a curator |
| `SponsorshipRequest` | `uint64 collection_id` | `SponsorshipRequest` | Pending sponsorship request for a collection |
| `SponsorshipRequests` | pagination | `[]SponsorshipRequest` | All pending sponsorship requests (for discovery by potential sponsors) |
| `ContentFlag` | `uint64 target_id`, `FlagTargetType` | `CollectionFlag` | Flag state for a collection or item |
| `FlaggedContent` | pagination | `[]CollectionFlag` | All content in the sentinel review queue (`in_review_queue = true`) |
| `HideRecord` | `uint64 id` | `HideRecord` | Single hide record by ID |
| `HideRecordsByTarget` | `uint64 target_id`, `FlagTargetType` | `[]HideRecord` | All hide records for a target |
| `HideRecordsBySentinel` | `string sentinel`, pagination | `[]HideRecord` | Hide records created by a sentinel, most recent first |
| `PendingCollections` | pagination | `[]Collection` | Non-member collections with `seeking_endorsement = true` (endorsement discovery feed) |
| `Endorsement` | `uint64 collection_id` | `Endorsement` | Endorsement record for a collection |
| `CollectionConviction` | `uint64 collection_id` | `ConvictionResponse` | Current conviction score, stake count, total staked, and author bond for any collection (delegates to x/rep) |
| ~~`AnonymousCollections`~~ | — | — | **REMOVED** — not implemented. Anonymous collections can be found via `CollectionsByOwner` with the shield module account address |
| ~~`IsCollectNullifierUsed`~~ | — | — | **REMOVED** — nullifier queries are now centralized in x/shield (`QueryNullifierUsed`) |
| `CollectionsByContent` | `string module`, `string entity_type`, `string entity_id`, pagination | `[]Collection` | Collections containing items with the given `OnChainReference` (uses `Item/by_onchain_ref` index) |
| `Params` | — | `Params` | Current parameters |

```protobuf
message ConvictionResponse {
  string conviction_score = 1 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];
  uint32 stake_count = 2;
  string total_staked = 3 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
  string author_bond = 4 [(gogoproto.customtype) = "cosmossdk.io/math.Int"];
}
```

**Conviction ranking (design-only):** the optional `order_by = CONVICTION` ranking for `PublicCollections` and `PublicCollectionsByType` is not implemented; the queries page in id order. Clients rank with the per-collection conviction query and `CurationSummary`.

**Privacy note:** `Collection` by ID returns any collection (including HIDDEN, with status visible). Privacy is enforced by encryption, not query restriction. `PublicCollections` filters to `VISIBILITY_PUBLIC` + `status = ACTIVE` only.

**Sponsorship discovery:** `SponsorshipRequests` is the primary way for members to discover collections seeking sponsorship. Clients can combine this with `CurationSummary` to prioritize well-rated collections.

**Endorsement discovery:** `PendingCollections` returns non-member collections where `seeking_endorsement = true`. This is the primary feed for members looking to endorse promising non-member content. Members browse this feed voluntarily — there is no moderator obligation.

**Moderation queries:** `FlaggedContent` returns content that has reached the flag review threshold. This is used by sentinels to find content requiring moderation attention. `HideRecordsByTarget` provides the full moderation history for a target. `HideRecordsBySentinel` provides the moderation history of a sentinel (newest first, paginated) — useful for accountability review; council (gov) hides carry no sentinel address and never appear in it.

`FlaggedContent` pages by **offset**, not by key: it does not accept `PageRequest.key` and never returns a `next_key`. `PageResponse.total` is the full size of the review queue (the walk always runs to completion), so a client that receives `limit` rows can tell from `total` whether to re-request at `offset += limit`. Default page size is 100 when `pagination` is omitted or `limit = 0`.

A queue index row whose `CollectionFlag` no longer exists is skipped entirely — it is neither returned nor counted toward `total` or the offset, so an orphan cannot silently consume a slot in a page. `MsgHideContent` removes the flag *and* its queue row together, so a `FlaggedContent` read taken after a hide correctly no longer lists that target.

---

## 7. Keeper Interface

```go
type Keeper interface {
    // Collection CRUD
    CreateCollection(ctx context.Context, msg *MsgCreateCollection) (uint64, error)
    UpdateCollection(ctx context.Context, msg *MsgUpdateCollection) error
    DeleteCollection(ctx context.Context, owner string, id uint64) error
    GetCollection(ctx context.Context, id uint64) (Collection, error)
    GetCollectionsByOwner(ctx context.Context, owner string, pagination *query.PageRequest) ([]Collection, *query.PageResponse, error)
    GetPublicCollections(ctx context.Context, pagination *query.PageRequest) ([]Collection, *query.PageResponse, error)
    GetPublicCollectionsByType(ctx context.Context, ctype CollectionType, pagination *query.PageRequest) ([]Collection, *query.PageResponse, error)
    GetCollectionsByCollaborator(ctx context.Context, address string, pagination *query.PageRequest) ([]Collection, *query.PageResponse, error)
    GetMaxCollections(ctx context.Context, address string) (uint32, error)  // Resolve tiered limit

    // Item CRUD
    AddItem(ctx context.Context, msg *MsgAddItem) (uint64, error)
    AddItems(ctx context.Context, msg *MsgAddItems) ([]uint64, error)
    UpdateItem(ctx context.Context, msg *MsgUpdateItem) error
    RemoveItem(ctx context.Context, creator string, id uint64) error
    RemoveItems(ctx context.Context, msg *MsgRemoveItems) error
    ReorderItem(ctx context.Context, creator string, id uint64, newPosition uint64) error
    GetItem(ctx context.Context, id uint64) (Item, error)
    GetItems(ctx context.Context, collectionID uint64, pagination *query.PageRequest) ([]Item, *query.PageResponse, error)
    GetItemsByOwner(ctx context.Context, owner string, pagination *query.PageRequest) ([]Item, *query.PageResponse, error)

    // Collaborators
    AddCollaborator(ctx context.Context, msg *MsgAddCollaborator) error
    RemoveCollaborator(ctx context.Context, msg *MsgRemoveCollaborator) error
    UpdateCollaboratorRole(ctx context.Context, msg *MsgUpdateCollaboratorRole) error
    GetCollaborators(ctx context.Context, collectionID uint64) ([]Collaborator, error)
    IsCollaborator(ctx context.Context, collectionID uint64, address string) (bool, CollaboratorRole, error)
    HasWriteAccess(ctx context.Context, collectionID uint64, address string) (bool, error)

    // Curation (bonding lives in x/rep as MsgBondRole/MsgUnbondRole with
    // role_type = ROLE_TYPE_COLLECT_CURATOR; collect owns only rating and
    // challenge-resolution flows, plus per-module activity counters).
    RateCollection(ctx context.Context, msg *MsgRateCollection) (uint64, error)
    ChallengeReview(ctx context.Context, msg *MsgChallengeReview) error
    ResolveChallengeResult(ctx context.Context, reviewID uint64, upheld bool) error
    GetCuratorActivity(ctx context.Context, address string) (CuratorActivity, error)
    GetCurationSummary(ctx context.Context, collectionID uint64) (CurationSummary, error)
    GetCurationReviews(ctx context.Context, collectionID uint64, pagination *query.PageRequest) ([]CurationReview, *query.PageResponse, error)
    GetCurationReviewsByCurator(ctx context.Context, curator string, pagination *query.PageRequest) ([]CurationReview, *query.PageResponse, error)
    RecalculateSummary(ctx context.Context, collectionID uint64) error
    CleanupCollectionCuration(ctx context.Context, collectionID uint64) error  // Refund pending challenge deposits, release committed slash budgets, then delete all reviews + summary

    // Sponsorship
    RequestSponsorship(ctx context.Context, msg *MsgRequestSponsorship) error
    CancelSponsorshipRequest(ctx context.Context, creator string, collectionID uint64) error
    SponsorCollection(ctx context.Context, msg *MsgSponsorCollection) error
    GetSponsorshipRequest(ctx context.Context, collectionID uint64) (SponsorshipRequest, error)
    GetSponsorshipRequests(ctx context.Context, pagination *query.PageRequest) ([]SponsorshipRequest, *query.PageResponse, error)

    // Reactions
    UpvoteContent(ctx context.Context, msg *MsgUpvoteContent) error
    DownvoteContent(ctx context.Context, msg *MsgDownvoteContent) error

    // Flagging
    FlagContent(ctx context.Context, msg *MsgFlagContent) error
    GetContentFlag(ctx context.Context, targetID uint64, targetType FlagTargetType) (CollectionFlag, error)
    GetFlaggedContent(ctx context.Context, pagination *query.PageRequest) ([]CollectionFlag, *query.PageResponse, error)
    PruneExpiredFlags(ctx context.Context, currentBlock int64) (uint64, error)

    // Sentinel moderation
    HideContent(ctx context.Context, msg *MsgHideContent) error
    GetHideRecord(ctx context.Context, id uint64) (HideRecord, error)
    GetHideRecordsByTarget(ctx context.Context, targetID uint64, targetType FlagTargetType) ([]HideRecord, error)
    PruneUnappealedHides(ctx context.Context, currentBlock int64) (uint64, error)

    // Appeals
    AppealHide(ctx context.Context, msg *MsgAppealHide) error

    // Endorsement
    EndorseCollection(ctx context.Context, msg *MsgEndorseCollection) error
    SetSeekingEndorsement(ctx context.Context, msg *MsgSetSeekingEndorsement) error
    GetEndorsement(ctx context.Context, collectionID uint64) (Endorsement, error)
    GetPendingCollections(ctx context.Context, pagination *query.PageRequest) ([]Collection, *query.PageResponse, error)
    ReleaseExpiredEndorsementStakes(ctx context.Context, currentBlock int64) (uint64, error)
    PruneUnendorsedCollections(ctx context.Context, currentBlock int64) (uint64, error)

    // Membership transition (called by x/rep on new member)
    OnMembershipGranted(ctx context.Context, address string) error

    // TTL / expiry
    PruneExpired(ctx context.Context, currentBlock int64) (uint64, error)
    PruneExpiredSponsorshipRequests(ctx context.Context, currentBlock int64) (uint64, error)

    // Deposits
    CollectCollectionDeposit(ctx context.Context, creator string, expiresAt int64) error
    CollectItemDeposit(ctx context.Context, creator string, collection Collection, count uint64) error
    RefundCollectionDeposit(ctx context.Context, collection Collection) error
    RefundItemDeposit(ctx context.Context, collection Collection, count uint64) error

    // Params
    GetParams(ctx context.Context) (Params, error)
    SetParams(ctx context.Context, params Params) error
    UpdateOperationalParams(ctx context.Context, msg *MsgUpdateOperationalParams) error

    // Pinning / preservation
    PinCollection(ctx context.Context, msg *MsgPinCollection) error
    UnpinCollection(ctx context.Context, msg *MsgUnpinCollection) error
    MakeCollectionPermanent(ctx context.Context, msg *MsgMakeCollectionPermanent) error

    // Membership-driven promotion queue (EndBlocker §10.0)
    EnqueueMemberForPromotion(ctx context.Context, addr string) error

    // Conviction (delegates to x/rep)
    GetCollectionConviction(ctx context.Context, collectionID uint64) (ConvictionResponse, error)

    // Council authorization (delegates to x/commons)
    IsCouncilAuthorized(ctx context.Context, addr string, council string, committee string) bool

    // ShieldAware interface (see x/collect/keeper/shield_aware.go)
    IsShieldCompatible(ctx context.Context, msg sdk.Msg) bool
}
```

---

## 8. Parameters

**Gov** = governance-only (`MsgUpdateParams`). **Ops** = operational (`MsgUpdateOperationalParams` via an executed Operations Committee proposal; an individual committee member cannot sign it). Ops updates must also stay inside the compiled hard bounds listed in §5.21.

The four daily limits `max_upvotes_per_day`, `max_downvotes_per_day`, `max_pins_per_day` and `max_make_permanent_per_day` must be positive: a limit is enforced as `count >= max`, so zero would silently disable the action (and, for pins, unpinning too).

| Parameter | Default | Gov/Ops | Rationale |
|-----------|---------|---------|-----------|
| `max_collections_base` | `5` | Gov | Non-member collection limit |
| `max_collections_per_trust_level` | `15` | Gov | Additional collections per trust level index |
| `max_items_per_collection` | `500` | Gov | Keeps individual collections manageable |
| `max_title_length` | `128` | Gov | Item title limit |
| `max_name_length` | `128` | Gov | Collection name limit |
| `max_description_length` | `1024` | Gov | Description limit (collections and items) |
| `max_tag_length` | `32` | Gov | Per-tag character limit |
| `max_tags_per_collection` | `10` | Gov | Tag count limit |
| `max_attributes_per_item` | `20` | Gov | Attribute count limit (shared with CustomReference.extra) |
| `max_attribute_key_length` | `64` | Gov | Key length limit |
| `max_attribute_value_length` | `256` | Gov | Value length limit |
| `max_reference_field_length` | `256` | Gov | Per-field limit for all reference type strings |
| `max_encrypted_data_size` | `4096` | Gov | Max bytes per encrypted blob |
| `max_collaborators_per_collection` | `20` | Gov | Collaborator count limit |
| `max_batch_size` | `50` | Gov | Batch operation cap |
| `max_ttl_blocks` | `0` | Gov | Max TTL in blocks (0 = unlimited) |
| `max_non_member_ttl_blocks` | `432000` (~30 days) | Gov | Max TTL for non-member collections |
| `max_prune_per_block` | `100` | Gov | EndBlocker prune cap per block |
| `base_collection_deposit` | `1000000usprkdrm` (1 SPARK) | Ops | Per-collection storage deposit |
| `per_item_deposit` | `100000usprkdrm` (0.1 SPARK) | Ops | Per-item storage deposit; scales with collection size |
| `per_item_spam_tax` | `500000usprkdrm` (0.5 SPARK) | Ops | Non-member per-item addition surcharge; always burned |
| `sponsor_fee` | `1000000usprkdrm` (1 SPARK) | Ops | Fee paid by sponsor (burned) |
| `min_sponsor_trust_level` | `TRUST_LEVEL_ESTABLISHED` | Ops | Min trust level to sponsor a collection |
| `sponsorship_request_ttl_blocks` | `100800` (~7 days) | Ops | How long a request stays open before auto-expiry |
| `min_curator_bond` | `500` DREAM | Ops | Min DREAM bond for curators |
| `min_curator_trust_level` | `TRUST_LEVEL_PROVISIONAL` | Ops | Adjustable by council based on community needs |
| `min_curator_age_blocks` | `14400` (~1 day) | Ops | Cooldown after registration before first review |
| `max_tags_per_review` | `5` | Ops | Review tag limit |
| `max_review_comment_length` | `512` | Ops | Review comment limit |
| `max_reviews_per_collection` | `20` | Ops | Prevents dogpiling |
| `curator_slash_fraction` | `0.10` (10%) | Ops | Bond slashed per successful challenge |
| `challenge_reward_fraction` | `0.80` (80%) | Ops | Fraction of slashed curator bond sent to challenger; remainder burned |
| `challenge_window_blocks` | `100800` (~7 days) | Ops | Challenge submission window |
| `challenge_deposit` | `250` DREAM | Ops | Challenge deposit; refunded if upheld, burned if rejected |
| `max_challenge_reason_length` | `1024` | Ops | Reason field limit |
| `downvote_cost` | `25000000usprkdrm` (25 SPARK) | Ops | SPARK burned per downvote; high cost ensures serious signal |
| `max_upvotes_per_day` | `100` | Ops | Rate limit for upvotes per member per rolling 24h |
| `max_downvotes_per_day` | `20` | Ops | Rate limit for downvotes per member per rolling 24h |
| `flag_review_threshold` | `5` | Ops | Total flag weight to enter sentinel review queue (member flags weight 2 each) |
| `max_flags_per_day` | `20` | Ops | Max flags per member per rolling 24h |
| `max_flaggers_per_target` | `50` | Ops | Max flag records tracked per target |
| `flag_expiration_blocks` | `100800` (~7 days) | Ops | Flags expire after this many blocks |
| `max_flag_reason_length` | `512` | Ops | Custom reason text limit for OTHER |
| `sentinel_commit_amount` | `100` DREAM | Ops | DREAM committed per hide from sentinel bond |
| `hide_expiry_blocks` | `100800` (~7 days) | Ops | Blocks before auto-deletion if no appeal |
| `appeal_cooldown_blocks` | `600` (~1 hour) | Ops | Blocks after hide before appeal is allowed |
| `endorsement_creation_fee` | `10000000usprkdrm` (10 SPARK) | Ops | Non-member collection creation fee (80% to endorser, 20% burned) |
| `endorsement_dream_stake` | `100` DREAM | Ops | DREAM staked by endorser (returned after clean period, slashed if hidden) |
| `endorsement_stake_duration` | `432000` (~30 days) | Ops | Blocks before endorser stake is released |
| `endorsement_expiry_blocks` | `432000` (~30 days) | Ops | Blocks before unendorsed collection auto-prunes |
| `endorsement_fee_endorser_share` | `0.80` (80%) | Ops | Fraction of creation fee sent to endorser |
| `endorsement_deletion_burn_fraction` | `0.10` (10%) | Ops | Fraction of endorsement fee burned when owner deletes PENDING collection (remainder refunded) |
| `conviction_renewal_threshold` | `0` (disabled) | Ops | Min conviction score to renew anonymous collections at TTL expiry (0 = disabled) |
| `conviction_renewal_period` | `432000` (~30 days) | Ops | Blocks to extend TTL by when conviction-renewed |
| `pin_min_trust_level` | `2` (ESTABLISHED) | Ops | Minimum trust level to pin / unpin collections |
| `max_pins_per_day` | `10` | Ops | Max pins per address per rolling 24h (shared Pin/Unpin counter) |
| `make_permanent_min_trust_level` | `1` (PROVISIONAL) | Ops | Minimum trust level to call `MsgMakeCollectionPermanent` (lower than pin) |
| `max_make_permanent_per_day` | `5` | Ops | Max `MsgMakeCollectionPermanent` per address per UTC day (independent of pins) |
| `non_member_collab_dream_stake` | `100` DREAM | Ops | DREAM the inviter locks per non-member collaborator |
| `non_member_collab_burn_fraction` | `0.50` (50%) | Ops | Fraction of locked stake burned when the collaborator exits a HIDDEN collection |
| `max_non_member_collaborators_per_collection` | `2` | Gov | Per-collection non-member slot cap (≤ `max_collaborators_per_collection`) |
| `max_promotions_per_block` | `50` | Gov | EndBlocker Phase 0 promotion-queue work-unit cap (0 disables the drain) |
| `endorser_rep_penalty` | `10` | Ops | Per-tag rep deducted from an endorser on a standing-hide stake burn |
| `collab_inviter_rep_penalty` | `5` | Ops | Per-tag rep deducted from a collaborator-inviter on a HIDDEN-exit stake burn |
| `author_rep_penalty` | `15` | Ops | Per-tag rep deducted from the author when a sentinel hides their collection |

---

## 9. Genesis State

```protobuf
message GenesisState {
  Params params = 1;
  repeated Collection collections = 2;
  uint64 collection_count = 3;
  repeated Item items = 4;
  uint64 item_count = 5;
  repeated Collaborator collaborators = 6;
  repeated CuratorActivity curator_activities = 7;   // collect-local curator counters (bonds live in x/rep)
  repeated CurationReview curation_reviews = 8;
  uint64 curation_review_count = 9;
  repeated CurationSummary curation_summaries = 10;
  repeated SponsorshipRequest sponsorship_requests = 11;
  repeated CollectionFlag flags = 12;
  repeated HideRecord hide_records = 13;
  uint64 hide_record_count = 14;
  repeated Endorsement endorsements = 15;
  repeated ReactionCounterEntry reaction_dedups = 16;  // per-(voter, target) reaction markers
  repeated ReactionCounterEntry reaction_limits = 17;  // per-(address, day, category) daily counters
  repeated CurationChallengeDeadline curation_challenge_deadlines = 18;  // challenge timeout schedule
}

message CurationChallengeDeadline {
  int64 deadline = 1;
  uint64 review_id = 2;
}

message ReactionCounterEntry {
  string key = 1;
  uint32 value = 2;
}
```

InitGenesis rebuilds every derived index from the exported records: owner,
expiry, status and tag indexes; `ItemsByCollection`, `ItemsByOwner` and
`ItemsByOnChainRef` from items; `ReactionsByTarget` from the reaction dedup
keys; `FlagExpiry` from each flag's stored `expires_at`; `HideRecordExpiry`
for unresolved unappealed hides (an appealed hide belongs to the x/rep appeal
and `MsgAppealHide` drops its entry) and for self-corrected hides whose bond is
still held; `HideRecordByTarget` for every hide except those on a deleted
collection (`deleteCollectionFull` drops their entries and keeps the records);
`EndorsementPending` from each PENDING collection's stored
`endorsement_pending_until`. The not-adjudicated challenge timeout schedule is
exported as `curation_challenge_deadlines` (`CurationChallengeDeadline
{deadline, review_id}`, stale entries of settled challenges included) and
imported verbatim; a pending challenge the genesis leaves unscheduled gets the
latest possible deadline (review `created_at` + `challenge_window_blocks` +
`ChallengeResolutionTimeoutBlocks`), and the backfill cursor is marked done.
The round trip therefore reproduces the store exactly.

---

## 10. Module Lifecycle

| Hook | Behavior |
|------|----------|
| `InitGenesis` | Import params, collections, items, collaborators, curators, reviews, summaries, sponsorship requests, and all counters |
| `ExportGenesis` | Export all state |
| `BeginBlock` | None |
| `EndBlock` | Drain membership-driven promotion queue (10.0), prune expired collections/sponsorship requests (10.1), unappealed hides (10.3), expired flags (10.4), unendorsed collections (10.5), release endorsement stakes (10.6), time out unadjudicated curation challenges (10.7) |

### 10.0. EndBlocker: Membership-Driven Promotion Queue (Phase 0)

Runs **first**, against its own independent cap (`max_promotions_per_block`,
default 50; zero disables the drain) so a busy prune cycle never starves the
promotion queue and vice versa.

When x/rep admits a new member, `CollectRepHooks.AfterMemberAdmitted` (wired
via the `RepHooks` interface) enqueues the address into `PromotionQueue`. The
EndBlocker drains the queue up to the per-block budget, where each **work
unit** is one of:

1. **Inviter-stake release.** For each collaborator record where the new member
   is the (formerly non-member) collaborator carrying a non-zero `dream_stake`,
   the inviter's locked DREAM is **fully refunded** (admission is not
   misconduct), the `inviter` / `dream_stake` fields are cleared, and the
   collection's `non_member_collaborator_count` is decremented. Emits
   `collect.collab_stake.released` (`via=member_admitted`).
2. **Owned-ephemeral promotion.** For each ephemeral collection the new member
   owns (PENDING or ACTIVE+TTL, including endorsed/immutable ones), the
   collection is flipped to permanent — burning its escrowed collection + item
   deposits, clearing the TTL and `CollectionsByExpiry` entry, transitioning
   PENDING→ACTIVE (with `CollectionsByStatus` reindex), refunding the
   endorsement creation fee and clearing the `EndorsementPending` entry for
   PENDING collections, and releasing the endorser's stake for endorsed ones
   (the pre-member insurance is no longer needed). Emits
   `collect.collection.upgraded` (`via=promotion_queue`). HIDDEN collections
   are **skipped** (deferred until moderation resolves) and already-permanent
   collections are no-ops.

Per address the two passes run in order (stake releases first, then
promotions). Partial progress is preserved: if the budget is exhausted
mid-address, the address stays queued and the next block resumes where this one
stopped; an address whose work fully drains is removed from the queue. All
units are best-effort — missing records, missing collections, and rep-keeper
failures are logged-and-skipped rather than aborting the drain.

### 10.1. EndBlocker: TTL Pruning

Each block, the EndBlocker processes expiry indexes up to `max_prune_per_block` entries total:

```
pruned = 0
for each expired collection expiry index entry (where expires_at ≤ current_block and pruned < max_prune_per_block):
    if Collection no longer exists (already deleted by owner via MsgDeleteCollection):
        delete stale expiry index entry only
    else:
        // --- Conviction check (anonymous collections only) ---
        if collection.owner == module_account_address AND params.conviction_renewal_threshold > 0:
            conviction = repKeeper.GetContentConviction(ctx, "collect/collection/{id}")
            if conviction.Score >= params.conviction_renewal_threshold:
                new_expires_at = current_block + params.conviction_renewal_period
                update collection.expires_at = new_expires_at
                remove old expiry index entry
                add new expiry index entry at new_expires_at
                if NOT collection.conviction_sustained:
                    // First entry into conviction-sustained state
                    collection.conviction_sustained = true
                    emit collection_conviction_sustained event
                else:
                    // Subsequent renewal
                    emit collection_renewed event (conviction_score, new_expires_at)
                pruned += 1
                continue   // skip deletion — collection survives
            else:
                // Conviction below threshold — clear sustained flag
                if collection.conviction_sustained:
                    collection.conviction_sustained = false
                // Fall through to normal deletion below

        // --- Defer deletion while a hide appeal is in flight ---
        if status = HIDDEN AND a HideRecord on this collection has appealed = true AND resolved = false:
            // The jury hasn't ruled; deleting now would force a verdict by
            // deletion and over-slash a possibly-legitimate endorser. Leave the
            // CollectionsByExpiry entry in place (it is permitted to outlive
            // expires_at only here), do NOT increment pruned, retry next block.
            // x/rep's appeal deadline is the backstop: if no verdict lands,
            // the timeout callback restores status to ACTIVE and a later
            // §10.1 pass deletes via the normal refund/unlock path.
            // Deferred entries do not consume the prune budget, and the scan
            // reads up to 100 entries (maxDeferredExpiryScan) past the
            // budget, so a run of deferred collections at the head of the
            // queue never blocks the expiries behind it.
            emit collection_expiry_deferred (id, reason=hide_appeal_in_flight)
            continue

        if deposit_burned = false:
            refund deposit_amount + item_deposit_total from module account to owner
        if pending SponsorshipRequest exists for this collection:
            refund escrowed deposits from module account to requester
            delete SponsorshipRequest and its expiry index entry
        if status = PENDING (non-member collection):
            refund escrowed endorsement_creation_fee (minus endorsement_deletion_burn_fraction) to owner
            delete Endorsement/pending/ index entry
        if endorsed_by is not empty and endorser stake not yet released:
            release endorser's DREAM stake via x/rep keeper
            delete Endorsement/expiry/ index entry
        for each open (unappealed, unresolved) hide on the collection or its items:
            release sentinel's bond commitment (no slash); mark resolved
        an appealed, unresolved hide (e.g. on an item) is left to x/rep: the
            verdict still slashes or releases the sentinel's reservation and
            records the outcome; restoring the content soft-skips the missing
            target. Deleting the collection (owner or TTL) cannot void an
            item-hide appeal.
        delete all items in collection
        delete all collaborators for collection
        for each curation review where challenged = true and overturned = false:
            refund challenge_deposit from module account to challenger
            decrement pending_challenges on reviewed curator
        delete all curation reviews and summary for collection
        delete all flags, hide records, and endorsement records for collection
        delete collection
        emit collection_expired event
        pruned += item_count + 1   // each item deletion + the collection itself
        continue
    pruned += 1

for each expired sponsorship request index entry (where expires_at ≤ current_block and pruned < max_prune_per_block):
    if SponsorshipRequest no longer exists (already deleted by collection cleanup, cancellation, or sponsorship):
        delete stale expiry index entry only
    else:
        refund escrowed collection_deposit + item_deposit_total from module account to requester
        delete SponsorshipRequest and expiry index entry
        emit sponsorship_request_expired event
    pruned += 1
```

Remaining expired entries are processed in subsequent blocks. The `max_prune_per_block` cap ensures the EndBlocker never consumes unbounded gas.

Every EndBlocker collection delete (TTL, unendorsed pruning §10.5, unappealed hide expiry §10.3) runs in a cache context and commits only on success. A failure (e.g. a refund or burn the module account cannot cover) leaves no trace, so the retry in a later block cannot pay the deposit refund a second time.

Deleting an item (with its collection or on its own) drops its hide records' `HideRecord/by_target/` entries, as deleting a collection does; the records themselves stay. `MsgHideContent` checks only the newest record on a target for an open hide (at most one is open at a time, and a resolved record never reopens), so a long hide history on a target does not grow the check. `GenesisState.Validate` enforces that invariant on import: hide record ids are unique and no two unresolved records share a target.

### 10.2. Position Compaction

When items are removed (single or batch via MsgRemoveItem/MsgRemoveItems), positions are compacted in a **single pass** over the remaining items for each affected collection. This avoids O(N²) per-item reshuffling:

1. Iterate items in position order for the affected collection
2. Assign new sequential positions starting from 0
3. Update the position index entries

For batch removes (MsgRemoveItems), all removals happen first, then one compaction pass runs.

> **Implementation note:** compaction is not wired. Positions are allowed to stay sparse after a removal (`MsgRemoveItem`, `MsgRemoveItems`, hide expiry); `CompactPositions` exists in the keeper but has no caller. Item order is still the position order, so clients see no difference beyond gaps in the numbering.

### 10.3. EndBlocker: Unappealed Hide Expiry

Each block, processes the hide expiry index for hide records where `appeal_deadline ≤ current_block` and `appealed = false` and `resolved = false`:

1. Release the sentinel's committed bond (no penalty — content was not appealed, implying owner accepted the hide) and mark the HideRecord `resolved = true` **before** deleting, so the delete's per-target hide cleanup sees it settled and the reservation is released exactly once (a second release would free another action's reservation, since rep's `ReleaseBond` saturates at zero).
2. Delete the hidden content (collection with full cleanup, or item with position compaction). Because the collection's status is still HIDDEN at deletion (no appeal flipped it back), `deleteCollectionFull` takes the **slash** branches: an endorser's locked DREAM is burned with an `endorser_rep_penalty` per-tag deduction, and any non-member collaborator stakes are fractionally burned (`non_member_collab_burn_fraction`) with a `collab_inviter_rep_penalty`. This is the only path that reaches the HIDDEN-slash branch (since `MsgDeleteCollection` rejects HIDDEN). The x/rep UPHELD-appeal callback deletes through the same path.
3. Refund deposits per standard deletion logic
4. Emit `unappealed_hide_expired` event

Respects `max_prune_per_block` cap shared with TTL pruning.

**Content reputation clawback.** `deleteCollectionFull`, which every deletion of a collection goes through, calls `repKeeper.ClawBackContentRep(STAKE_TARGET_COLLECTION_CONTENT, collection_id)` when the collection is HIDDEN at that point: the reputation the collection's conviction stakes earned its owner is taken back exactly (§16.7a). HIDDEN at deletion means the hide stands, on this path, on the UPHELD appeal path (§10.3a) and on the §10.1 TTL prune of a hidden collection, which waits while an appeal is in flight. An ACTIVE collection that reaches its TTL keeps what it earned, and a hidden item leaves its collection's record alone. An owner who deletes a collection with `MsgDeleteCollection` forfeits what it earned: the handler calls `ClawBackContentRep` before the delete and fails if that cannot run.

**Failed delete (retry).** The collection delete is atomic (§10.1) and can fail, e.g. on a refund the module account cannot cover. The record is already settled at that point (bond released, `resolved = true`) and every other exit is closed (`MsgUnhideContent` refuses a resolved record, `MsgDeleteCollection` refuses HIDDEN), so the EndBlocker re-indexes the record at `HideRecord/expiry/{current_block + 1}/{id}` and emits `hidden_target_delete_deferred`. The next block's walk finds a resolved, non-self-corrected record and retries the delete while the collection is still HIDDEN; it defers again on failure or while a newer hide on the collection is under appeal, and drops the entry if the collection is gone or was restored by a later verdict. The bond is never released a second time. Genesis import re-indexes a resolved, unappealed record whose collection is still HIDDEN at its `appeal_deadline` so the retry survives a restart. Item deletes are best-effort and never fail.

### 10.3a. Appeal Timeout (owned by x/rep)

Appealed hides are not in collect's expiry index. x/rep's `TimeoutExpiredAppeals` gives every pending appeal a terminal outcome at its own deadline. On a timeout it calls collect's `RepAppealTarget.OnAppealOutcome(TIMEOUT)`, which applies the timeout policy described in §5.26: restore the content, release the sentinel bond, restore author penalties, and mark the record resolved.

### 10.3b. EndBlocker: Self-Corrected Hide Bond Release

Hide records that were self-corrected via `MsgUnhideContent` are already
`resolved = true` but deliberately keep their `HideRecord/expiry/` entry:
the sentinel's committed bond stays reserved until the original
`appeal_deadline` (the anti hide/unhide-cycling throttle). When the same
expiry walk reaches such an entry:

1. Release the sentinel's committed bond (no penalty)
2. Remove the expiry index entry and zero the record's `committed_amount`
   (so genesis import and deletion cleanup know the hold is over)
3. Emit `self_corrected_hide_bond_released` event

The content itself was already restored to ACTIVE at unhide time and is
not touched. If the target is deleted before `appeal_deadline` (owner
delete, TTL prune, another hide that stands), deletion cleanup leaves a
self-corrected record whose bond is still held untouched, so this pass
still releases it at the original deadline; genesis import rebuilds the
expiry entry for such records (`resolved && self_corrected &&
committed_amount > 0`).

### 10.4. EndBlocker: Flag Expiry

Prunes expired flags whose `FlagExpiry` entry is `≤ current_block`. The entry
height is the flag's stored `expires_at` (set at each flag); an entry whose
height no longer matches the flag's `expires_at` is stale and is dropped
without touching the flag, so a param change can never delete a newer flag
early.

1. Delete `CollectionFlag` record and all index entries
2. Emit `flags_expired` event

### 10.5. EndBlocker: Unendorsed Collection Pruning

Processes the `Endorsement/pending/` index for entries where `endorsement_expiry ≤ current_block`:

1. If the collection no longer exists (already deleted by TTL pruning §10.1 or owner deletion): delete stale index entry only
2. If the collection is not `PENDING`, is already endorsed, or its stored `endorsement_pending_until` is a different height: delete the stale index entry only. The pruner never deletes an endorsed, promoted, permanent or hidden collection.
3. Otherwise:
   - Refund the escrowed `endorsement_fee_escrowed` to the collection owner (minus `endorsement_deletion_burn_fraction` burned)
   - Refund TTL deposits per standard deletion logic
   - Delete collection and all associated state (items, collaborators)
   - Emit `unendorsed_collection_pruned` event

### 10.6. EndBlocker: Endorsement Stake Release

Releases endorser DREAM stakes where `stake_release_at ≤ current_block` and `stake_released = false`:

1. Release `endorsement_dream_stake` to endorser via x/rep keeper
2. Set `stake_released = true` on the Endorsement record
3. Emit `endorsement_stake_released` event

### 10.7. EndBlocker: Curation Challenge Timeout

`MsgChallengeReview` writes `(filed_at + ChallengeResolutionTimeoutBlocks, review_id)` to the `CurationChallengeDeadline` index. Each block, entries with `deadline ≤ current_block` (sharing the `max_prune_per_block` budget) whose review is still pending (`challenged`, not `overturned`, `challenger` set) are resolved as not adjudicated (§5.16) and emit `challenge_timed_out`; stale entries (review deleted or already resolved) are dropped.

Challenges filed before the index existed (or imported via genesis, which does not carry it) are picked up by a one-time backfill that scans `ChallengeBackfillScanPerBlock` (100) reviews per block from a stored cursor, using the latest possible deadline `created_at + challenge_window_blocks + ChallengeResolutionTimeoutBlocks`.

---

## 11. Access Control

| Operation | Who Can Execute |
|-----------|----------------|
| Create collection (member) | x/rep members: TTL or permanent, no endorsement needed |
| Create collection (non-member) | Any account: TTL only, pays `endorsement_creation_fee` (escrowed), status = PENDING until endorsed |
| Create permanent collection | x/rep members only (or via sponsorship) |
| Update collection | Owner only (non-members cannot convert TTL→permanent; immutable collections blocked; an anonymous owner proves ownership via x/shield ownership mode and cannot change `expires_at` or disable community feedback, section 18.3) |
| Delete collection | Owner only (anonymous owner via x/shield ownership mode, section 18.3) |
| Add item | Owner, EDITOR, ADMIN (blocked during pending sponsorship; blocked if collection immutable). For item ops on an anonymous collection, "owner" means an x/shield ownership-mode exec reproducing `anon_owner_tag` |
| Update item | Owner, EDITOR, ADMIN (blocked if collection immutable) |
| Remove item | Owner, EDITOR, ADMIN (blocked during pending sponsorship; blocked if collection immutable) |
| Reorder item | Owner, EDITOR, ADMIN (blocked if collection immutable) |
| Add collaborator | Owner, ADMIN (blocked if collection immutable) |
| Remove collaborator | Owner, ADMIN (ADMIN cannot remove other ADMINs), or self |
| Update collaborator role | Owner, ADMIN (only owner can grant/revoke ADMIN) |
| Set seeking endorsement | Non-member collection owner (PENDING collections only) |
| Endorse collection | Any x/rep member (not the collection owner) |
| Request sponsorship | Non-member collection owner (TTL collections only) |
| Cancel sponsorship request | Collection owner (with pending request) |
| Sponsor a collection | x/rep member at `min_sponsor_trust_level`+ (not the collection owner) |
| Register as curator | x/rep member at `min_curator_trust_level`+ |
| Unregister as curator | Curator (no pending challenges) |
| Rate a collection | Active curator with age ≥ `min_curator_age_blocks` (not owner/collaborator; requires `community_feedback_enabled`) |
| Challenge a review | Any x/rep member (not the review's curator) |
| Upvote | Any x/rep member (not owner/collaborator; requires `community_feedback_enabled`) |
| Downvote | Any x/rep member (not owner/collaborator; requires `community_feedback_enabled`; burns 25 SPARK) |
| Flag content | Any x/rep member (public content only) |
| Hide content | Active x/forum sentinel (bonded, not demoted, not in cooldown) |
| Appeal hide | Owner of hidden content (pays 5 SPARK) |
| Pin collection | Active x/rep member at `pin_min_trust_level`+ |
| Update params | Governance (`x/gov`) |
| Update operational params | Commons Operations Committee (via `x/commons`), or governance |

---

## 12. Events

| Event | Attributes | Trigger |
|-------|------------|---------|
| `collection_created` | `id`, `owner`, `type`, `visibility`, `encrypted`, `expires_at`, `deposit_amount`, `endorsement_fee_escrowed` | MsgCreateCollection |
| `collection_updated` | `id`, `owner`, `expires_at`, `deposit_burned` | MsgUpdateCollection |
| `collection_deleted` | `id`, `owner`, `item_count`, `deposit_refunded`, `item_deposit_refunded` | MsgDeleteCollection |
| `collection_conviction_sustained` | `id`, `conviction_score`, `new_expires_at` | EndBlocker: first entry into conviction-sustained state |
| `collection_renewed` | `id`, `conviction_score`, `new_expires_at` | EndBlocker: subsequent conviction renewal |
| `collection_expired` | `id`, `owner`, `item_count`, `deposit_refunded`, `item_deposit_refunded` | EndBlocker |
| `deposit_burned` | `collection_id`, `owner`, `collection_deposit`, `item_deposit_total` | Permanent creation or TTL→permanent conversion |
| `item_added` | `id`, `collection_id`, `added_by`, `reference_type`, `position`, `deposit`, `per_item_spam_tax_burned` | MsgAddItem |
| `items_added` | `collection_id`, `added_by`, `count`, `total_deposit`, `per_item_spam_tax_burned` | MsgAddItems |
| `item_updated` | `id`, `collection_id`, `creator` | MsgUpdateItem |
| `item_removed` | `id`, `collection_id`, `creator`, `deposit_refunded` | MsgRemoveItem |
| `items_removed` | `collection_id`, `creator`, `count`, `deposit_refunded` | MsgRemoveItems |
| `item_reordered` | `id`, `collection_id`, `old_position`, `new_position` | MsgReorderItem |
| `collaborator_added` | `collection_id`, `address`, `role`, `added_by` (+ `inviter`, `dream_stake` for non-member invites) | MsgAddCollaborator |
| `collaborator_removed` | `collection_id`, `address`, `removed_by` (+ `inviter`, `dream_burned`, `dream_refunded`, and `rep_penalty`/`rep_penalty_tags` on HIDDEN-exit burn) | MsgRemoveCollaborator |
| `collect.collab_stake.released` | `collection_id`, `address`, `inviter`, `dream_refunded`, `via=member_admitted` | EndBlocker §10.0 (member admitted) |
| `collaborator_role_updated` | `collection_id`, `address`, `old_role`, `new_role` | MsgUpdateCollaboratorRole |
| `bonded_role_bonded` (role_type=ROLE_TYPE_COLLECT_CURATOR) | `address`, `amount`, `total_bond`, `bond_status` | Emitted by x/rep on `MsgBondRole` |
| `bonded_role_unbonded` (role_type=ROLE_TYPE_COLLECT_CURATOR) | `address`, `amount`, `remaining_bond`, `bond_status` | Emitted by x/rep on `MsgUnbondRole` |
| `bonded_role_status_updated` (role_type=ROLE_TYPE_COLLECT_CURATOR) | `address`, `bond_status`, `cooldown_until` | Emitted by x/rep on slash-triggered demotion |
| `collection_rated` | `review_id`, `collection_id`, `curator`, `verdict`, `tags` | MsgRateCollection |
| `review_challenged` | `review_id`, `challenger` | MsgChallengeReview |
| `challenge_resolved` | `review_id`, `upheld`, `curator`, `slash_amount`, `reward_amount`, `burn_amount`, `curator_demoted`, `challenger_refunded` | x/rep jury callback |
| `challenge_timed_out` | `review_id`, `collection_id`, `curator`, `challenger`, `bond_released`, `challenger_refunded` | EndBlocker §10.7 |
| `sponsorship_requested` | `collection_id`, `requester`, `escrowed_deposit`, `expires_at` | MsgRequestSponsorship |
| `sponsorship_cancelled` | `collection_id`, `requester`, `deposit_refunded` | MsgCancelSponsorshipRequest |
| `collection_sponsored` | `collection_id`, `owner`, `sponsored_by`, `sponsor_fee_burned`, `permanent_deposit_burned`, `ttl_deposit_refunded` | MsgSponsorCollection |
| `sponsorship_request_expired` | `collection_id`, `requester`, `deposit_refunded` | EndBlocker |
| `operational_params_updated` | `authority` | MsgUpdateOperationalParams |
| `content_upvoted` | `target_id`, `target_type`, `voter` | MsgUpvoteContent |
| `content_downvoted` | `target_id`, `target_type`, `voter`, `cost_burned` | MsgDownvoteContent |
| `content_flagged` | `target_id`, `target_type`, `flagger`, `reason`, `total_weight`, `in_review_queue` | MsgFlagContent |
| `content_hidden` | `hide_record_id`, `sentinel` ("" for council hides), `creator`, `authority` (sentinel\|council), `target_id`, `target_type`, `reason_code`, `appeal_deadline` (+ `author`, `rep_penalty`, `rep_penalty_tags` when an author rep penalty is applied) | MsgHideContent |
| `hide_appealed` | `hide_record_id`, `appellant`, `target_id`, `target_type`, `appeal_id` | MsgAppealHide |
| `hide_appeal_overturned` | `hide_record_id`, `appeal_id`, `target_id`, `target_type`, `author_bond_restored`, `rep_penalty_restored` | x/rep verdict OVERTURNED (`RepAppealTarget.ReverseSentinelAction`) |
| `content_unhidden` | `hide_record_id`, `target_id`, `target_type`, `unhidden_by`, `is_council`, `is_self_correct`, `author_bond_restored`, `rep_penalty_restored` | MsgUnhideContent |
| `self_corrected_hide_bond_released` | `hide_record_id`, `sentinel`, `released` | EndBlocker |
| `hide_appeal_rejected` | `hide_record_id`, `appeal_id`, `target_id`, `target_type`, `target_deleted` | x/rep verdict UPHELD (`RepAppealTarget.OnAppealOutcome`) |
| `hide_appeal_timeout` | `hide_record_id`, `appeal_id`, `target_id`, `target_type`, `author_bond_restored`, `rep_penalty_restored` | x/rep appeal timeout (`RepAppealTarget.OnAppealOutcome`) |
| `unappealed_hide_expired` | `hide_record_id`, `target_id`, `target_type`, `target_deleted` | EndBlocker |
| `hidden_target_delete_deferred` | `hide_record_id`, `target_id`, `target_type`, `retry_at` | EndBlocker: the settled hide's collection delete failed and is retried next block (§10.3) |
| `collection_endorsed` | `collection_id`, `endorser`, `dream_staked`, `endorser_reward` | MsgEndorseCollection |
| `seeking_endorsement_updated` | `collection_id`, `seeking` | MsgSetSeekingEndorsement |
| `endorsement_stake_released` | `collection_id`, `endorser`, `amount` | EndBlocker |
| `endorsement_stake_slashed` | `collection_id`, `endorser`, `amount`, `rep_penalty`, `rep_penalty_tags` | Endorsed HIDDEN collection deleted (standing hide / rejected appeal) |
| `unendorsed_collection_pruned` | `collection_id`, `owner`, `deposit_refunded` | EndBlocker |
| `flags_expired` | `target_id`, `target_type` | EndBlocker |
| `collect.collection.pinned` | `collection_id`, `pinned_by` | MsgPinCollection (display-only marker set) |
| `collect.collection.unpinned` | `collection_id`, `unpinned_by` | MsgUnpinCollection (marker cleared) |
| `collect.collection.upgraded` | `collection_id`, `owner`, `deposit_burned`, `via` (`make_permanent` or `promotion_queue`) (+ `by` for make_permanent) | MsgMakeCollectionPermanent / EndBlocker §10.0 |
| `collection_expiry_deferred` | `id`, `reason=hide_appeal_in_flight` | EndBlocker §10.1 (deletion deferred while appeal in flight) |

---

## 13. Error Codes

| Error | Code | Description |
|-------|------|-------------|
| `ErrCollectionNotFound` | 1100 | Collection ID does not exist |
| `ErrItemNotFound` | 1101 | Item ID does not exist |
| `ErrUnauthorized` | 1102 | Caller lacks permission |
| `ErrMaxCollections` | 1103 | Owner has reached tiered collection limit |
| `ErrMaxItems` | 1104 | Collection has reached `max_items_per_collection` |
| `ErrInvalidName` | 1105 | Name empty or exceeds `max_name_length` |
| `ErrInvalidTitle` | 1106 | Title empty or exceeds `max_title_length` |
| `ErrInvalidDescription` | 1107 | Description exceeds `max_description_length` |
| `ErrInvalidReference` | 1108 | Reference type/data mismatch |
| `ErrReferenceFieldTooLong` | 1109 | Reference string field exceeds `max_reference_field_length` |
| `ErrInvalidPosition` | 1110 | Position out of range |
| `ErrTagTooLong` | 1111 | Tag exceeds `max_tag_length` |
| `ErrMaxTags` | 1112 | Tag count exceeds limit |
| `ErrMaxAttributes` | 1113 | Attribute count exceeds `max_attributes_per_item` |
| `ErrAttributeTooLong` | 1114 | Attribute key/value exceeds length limit |
| `ErrMaxCollaborators` | 1115 | Collection at `max_collaborators_per_collection` |
| `ErrNotMember` | 1116 | Address is not an active x/rep member |
| `ErrAlreadyCollaborator` | 1117 | Already a collaborator |
| `ErrCannotCollaborateSelf` | 1118 | Cannot add owner as collaborator |
| `ErrBatchTooLarge` | 1119 | Batch size exceeds `max_batch_size` |
| `ErrInvalidExpiry` | 1120 | Expiry in past or exceeds `max_ttl_blocks` |
| `ErrCannotChangeEncryption` | 1121 | `encrypted` is immutable |
| `ErrCannotChangeVisibility` | 1122 | `visibility` is immutable |
| `ErrEncryptedRequiresPrivate` | 1123 | `encrypted = true` requires `VISIBILITY_PRIVATE` |
| `ErrPrivateRequiresEncryption` | 1124 | `VISIBILITY_PRIVATE` requires `encrypted = true` |
| `ErrBatchItemsMixedCollections` | 1125 | Batch items span multiple collections |
| `ErrAdminRemoveAdmin` | 1126 | ADMIN cannot remove another ADMIN |
| `ErrAdminOnlyOwner` | 1127 | Only owner can grant/revoke ADMIN |
| `ErrInsufficientFunds` | 1128 | Insufficient SPARK for deposit + fees |
| `ErrEncryptedDataTooLarge` | 1129 | Blob exceeds `max_encrypted_data_size` |
| `ErrEncryptedFieldMismatch` | 1130 | Structured fields on encrypted collection or blob on public |
| `ErrNotCurator` | 1131 | Not a registered active curator |
| `ErrAlreadyCurator` | 1132 | Already registered |
| `ErrInsufficientBond` | 1133 | Bond below `min_curator_bond` |
| `ErrTrustLevelTooLow` | 1134 | Below `min_curator_trust_level` |
| `ErrCannotRateOwnCollection` | 1136 | Curator is owner/collaborator |
| `ErrAlreadyReviewed` | 1137 | One active (non-overturned) review per curator per collection |
| `ErrMaxReviews` | 1138 | Collection at `max_reviews_per_collection` |
| `ErrCannotRatePrivate` | 1139 | Cannot rate private collections |
| `ErrReviewNotFound` | 1140 | Review ID does not exist |
| `ErrReviewAlreadyChallenged` | 1141 | Review already challenged |
| `ErrChallengeWindowExpired` | 1142 | Past `challenge_window_blocks` |
| `ErrCannotChallengeSelf` | 1143 | Cannot challenge own review |
| `ErrReasonTooLong` | 1144 | Challenge reason exceeds `max_challenge_reason_length` |
| `ErrCuratorHasPendingChallenges` | 1145 | Retained for backwards-compat; after Phase 3, committed-bond reservations in x/rep enforce this at unbond time via `ErrInsufficientBond`. |
| `ErrCuratorBondInsufficient` | 1146 | Curator bond dropped below `min_curator_bond` (auto-deactivated) |
| `ErrNonMemberPermanent` | 1147 | Non-members cannot create permanent collections (must use TTL + sponsorship) |
| `ErrNonMemberTTLExceeded` | 1148 | Non-member TTL exceeds `max_non_member_ttl_blocks` |
| `ErrSponsorshipRequestExists` | 1149 | Collection already has a pending sponsorship request |
| `ErrSponsorshipRequestNotFound` | 1150 | No pending sponsorship request for this collection |
| `ErrMemberCannotRequestSponsorship` | 1151 | Members can convert to permanent directly (no need for sponsorship) |
| `ErrCannotSponsorOwn` | 1152 | Sponsor cannot be the collection owner |
| `ErrSponsorTrustLevelTooLow` | 1153 | Sponsor below `min_sponsor_trust_level` |
| `ErrAlreadySponsored` | 1154 | Collection has already been sponsored |
| `ErrCollectionExpired` | 1155 | Collection has already expired |
| `ErrCollectionAlreadyPermanent` | 1156 | Collection is already permanent (no sponsorship needed) |
| `ErrItemsLockedForSponsorship` | 1157 | Cannot add/remove items while sponsorship request is pending |
| `ErrDuplicateIDs` | 1158 | Batch contains duplicate item IDs |
| `ErrCannotRevertPermanent` | 1159 | Permanent collection cannot set `expires_at > 0` (deposits already burned) |
| `ErrCollectionImmutable` | 1160 | Collection is immutable (endorsed non-member collection; owner must become member to unlock) |
| `ErrNotSentinel` | 1161 | Caller is not an active x/forum sentinel |
| `ErrNotPublicActive` | 1162 | Target must be a public, active collection or item |
| `ErrSentinelInCooldown` | 1163 | Sentinel is in overturn cooldown |
| `ErrInsufficientBondAvailable` | 1164 | Sentinel bond insufficient for commit |
| `ErrAlreadyHidden` | 1165 | Content is already hidden |
| `ErrContentNotHidden` | 1166 | Target is not hidden (cannot appeal) |
| `ErrHideRecordNotFound` | 1167 | Hide record does not exist |
| `ErrAppealAlreadyFiled` | 1168 | Appeal already filed for this hide record |
| `ErrAppealCooldown` | 1169 | Must wait `appeal_cooldown_blocks` after hide before appealing |
| `ErrAppealDeadlinePassed` | 1170 | Appeal deadline has passed |
| `ErrAlreadyFlagged` | 1171 | Caller has already flagged this target |
| `ErrFlagRateLimitExceeded` | 1172 | Caller has exceeded `max_flags_per_day` |
| `ErrMaxDailyReactions` | 1173 | Daily reaction limit reached |
| `ErrDownvoteRateLimitExceeded` | 1174 | Downvote rate limit exceeded |
| `ErrNotContentOwner` | 1175 | Only content owner can appeal |
| `ErrCannotVoteOwnContent` | 1176 | Cannot vote on own content |
| `ErrCollectionNotPending` | 1177 | Collection is not in PENDING state (cannot endorse) |
| `ErrNotSeekingEndorsement` | 1178 | Collection is not seeking endorsement |
| `ErrAlreadyEndorsed` | 1179 | Collection has already been endorsed |
| `ErrCannotEndorseOwn` | 1180 | Cannot endorse own collection |
| `ErrEndorsementNotFound` | 1181 | No endorsement record for this collection |
| `ErrAlreadyVoted` | 1182 | Member has already upvoted or downvoted this target |
| `ErrCannotModifyPrivateContent` | 1183 | Cannot flag/hide/react to private/encrypted collections |
| `ErrHideRecordResolved` | 1184 | Hide record already resolved |
| `ErrInvalidFlagReason` | 1185 | Invalid or unspecified flag reason code |
| `ErrMaxFlagsPerTarget` | 1186 | Target has reached `max_flaggers_per_target` |
| `ErrFlagReasonTextRequired` | 1187 | `reason_text` required when `reason_code = OTHER` |
| `ErrFlagReasonTextTooLong` | 1188 | `reason_text` exceeds `max_flag_reason_length` |
| `ErrInvalidOnChainRef` | 1189 | Invalid on-chain reference: not in the content reference spelling (§3.8), or a kind the chain cannot check |
| `ErrOnChainRefNotFound` | 1190 | On-chain referenced content not found |
| `ErrCannotPinActive` | 1214 | (Legacy — retained for proto codec compat with replayed historical txs; Pin no longer rejects permanent targets) |
| `ErrPinTrustLevelTooLow` | 1215 | Below required pin/unpin trust level |
| `ErrCannotPinEphemeral` | 1216 | Collection is ephemeral; promote with MsgMakeCollectionPermanent before pinning |
| `ErrCollectionNotPinned` | 1217 | Collection is not pinned (cannot unpin) |
| `ErrMakePermanentTrustLevelTooLow` | 1218 | Below required make-permanent trust level (or not a member / rep unavailable) |
| `ErrCollectionAlreadyPinned` | 1219 | Collection is already pinned |
| `ErrInvalidInitiativeRef` | 1230 | Invalid initiative reference for conviction propagation |
| `ErrNonMemberAdminRole` | 1250 | Non-members cannot hold or be promoted to ADMIN role |
| `ErrMaxNonMemberCollaborators` | 1251 | Collection at `max_non_member_collaborators_per_collection` |
| `ErrInviterTrustLevelTooLow` | 1252 | Inviter below `min_sponsor_trust_level` (non-member invite) |
| `ErrCannotDeleteHidden` | 1260 | Cannot delete a collection while it is HIDDEN; appeal the hide first |
| `ErrHideAppealed` | 1261 | Hide has been appealed; resolution is owned by the jury (blocks sentinel self-correct) |
| `ErrUnhideWindowExpired` | 1262 | `sentinel_unhide_window_blocks` has elapsed since the hide |
| `ErrInvalidModerationAuthority` | 1263 | Invalid `authority` on MsgHideContent, or caller not eligible for the requested authority |
| `ErrSentinelCooldown` | 1264 | Sentinel is in overturn cooldown (see x/rep `BondedRoleConfig`) |
| `ErrFlagReasonTextForbidden` | 1265 | `reason_text` supplied with a reason other than `OTHER` |
| `ErrAnonymousMustBePublic` | 1266 | Anonymous (shield-signed) collection is not `PUBLIC` or is encrypted |
| `ErrAnonymousPermanent` | 1267 | Anonymous (shield-signed) collection has `expires_at = 0` |
| `ErrAnonymousAuthorBond` | 1268 | Anonymous (shield-signed) collection carries a positive `author_bond` |
| `ErrAnonymousNoOwnerClaim` | 1269 | Anonymous collection has no owner claim: create ran without an x/shield exec nullifier in context, or an ownership-mode op targets a collection that is not anonymously owned |
| `ErrAnonymousFixedField` | 1270 | Anonymous owner tried to change `expires_at` or disable community feedback via `MsgUpdateCollection` |
| `ErrDataURINotAllowed` | 1271 | A data URI in `image_uri`, `cover_uri`, `link.uri`, `nft.token_uri`, `custom.value`, `custom.extra` or `attributes` values (section 3.4) |
| `ErrContentHidden` | 1272 | Item add / update / remove / reorder on a HIDDEN item or inside a HIDDEN collection (the hidden content is appeal evidence) |
| `ErrCollectionNotActive` | 1273 | Sponsorship requested for, or sponsoring, a HIDDEN collection |
| `ErrSelfModeration` | 1274 | Sentinel hiding its own collection or an item it added |
| `ErrInvalidCollaboratorRole` | 1275 | `MsgAddCollaborator` / `MsgUpdateCollaboratorRole` with a role other than EDITOR or ADMIN |

**Rate-limit error note:** Errors 1172 (`ErrFlagRateLimitExceeded`), 1173 (`ErrMaxDailyReactions`), and 1174 (`ErrDownvoteRateLimitExceeded`) cover distinct rate-limiting aspects: flagging, general daily reactions, and downvotes respectively. Each has an independent daily counter tracked in `ReactionLimit/{address}/{day}`.

---

## 14. Security Considerations

### 14.1. State Bloat
All entities are bounded by governance-controlled parameters. Non-member collections are ephemeral by design (forced TTL). TTL expiry, per-item deposits, tiered collection limits, and sponsorship gating for permanence provide layered defense against state bloat.

### 14.2. Storage Economics
The per-item deposit (`per_item_deposit`) ensures that storage cost scales linearly with actual data stored. A max-size collection (500 items) costs 51 SPARK in deposits (1 collection + 50 item deposits). For permanent collections this is burned, directly compensating the network for perpetual storage. For TTL collections, the deposits are held (opportunity cost to the user) and refunded at expiry when state is reclaimed. Governance can adjust deposit amounts if SPARK price changes make them too cheap or too expensive relative to hardware costs.

### 14.3. No Custodial Claims
Collections are purely informational. Adding an NFT does not prove ownership. Clients should verify externally.

### 14.4. Content Moderation
Public collections and items are moderated through three on-chain layers: (1) member flagging with weight-based sentinel review queue, (2) sentinel hiding with bond commitment and appeal rights, and (3) expert curation by bonded curators. Private (encrypted) collections cannot be inspected or moderated by content — they are exempt from flagging, reactions, and sentinel moderation. Sentinel moderation applies to all public collections regardless of `community_feedback_enabled` — owners cannot opt out of policy enforcement.

### 14.5. Encryption and Privacy
Privacy is enforced by client-side encryption. Private collections store all content in a single `encrypted_data` blob — the chain cannot see individual fields, counts, or structure. Anyone can query by ID but gets useless ciphertext without the key. Key management is the frontend's responsibility.

### 14.6. Encrypted Blob Size
Ciphertext includes overhead (nonce, auth tag, padding). `max_encrypted_data_size` caps the stored size. Clients must account for overhead.

### 14.7. Encrypted Storage Limits
A single address can store at most: `max_collections × max_items_per_collection × max_encrypted_data_size` bytes. At defaults: 5 collections × 500 items × 4096 bytes = ~10MB for a non-member, ~130MB for a COUNCIL member. The per-item deposit ensures this storage is paid for: 500 items × 0.1 SPARK = 50 SPARK per collection. Non-member storage is further constrained: all non-member collections are ephemeral (TTL ≤ ~30 days), so non-member encrypted storage is always temporary and self-cleaning.

### 14.8. Collaborator Membership Lapse
Member collaborator records persist after membership lapses, but write operations are rejected at execution time. Owner/ADMIN can remove stale collaborators. **Non-member collaborators** (see §3.10) are a distinct, explicitly-staked class: the inviter locks `non_member_collab_dream_stake` DREAM as accountability, the non-member is limited to `EDITOR`, and exiting a HIDDEN collection burns a fraction of the inviter's stake plus a per-tag `collab_inviter_rep_penalty`. When the non-member is later admitted as a member, the EndBlocker promotion queue (§10.0) refunds the inviter's stake in full and clears the stake bookkeeping.

### 14.9. Spam Prevention
Five layers: (1) non-member collections are ephemeral (self-cleaning), (2) storage deposits scale with data size, (3) non-member endorsement creation fee (10 SPARK escrowed) gates collection creation, (4) non-member per-item spam tax is burned on every item addition — ensuring the non-refundable cost scales linearly with items stored, (5) tiered collection limits cap non-members at `max_collections_base`. Together these make spam attacks expensive, bounded, and temporary.

### 14.10. EndBlocker DoS Prevention
`max_prune_per_block` caps the number of expired entries processed per block. If many entries expire simultaneously, cleanup is spread across multiple blocks. This prevents a single block from consuming excessive gas.

### 14.11. Position Compaction Cost
Removing items triggers position compaction. For a 500-item collection, this is O(500) in the worst case. Batch removes compact once (not per-item). The `max_items_per_collection` bounds the worst case. Lazy compaction (compacting only on next read/reorder rather than on every delete) is an implementation optimization that doesn't change the spec.

### 14.12. Curation Gaming
- **Sybil attack**: Each sybil curator costs `min_curator_bond` DREAM + must wait `min_curator_age_blocks` before rating. At defaults: 500 DREAM × 20 curators × ~1 day wait = 10,000 DREAM investment over 20 days to fill a collection's review slots. Governance can raise the bond or age requirement if needed.
- **Self-rating prevented**: Owners and collaborators cannot rate their own collections.
- **Challenge mechanism**: Bad reviews can be overturned via x/rep jury. Curators face bond slashing; auto-deactivation when bond < `min_curator_bond` creates escalating consequences.
- **Review cap**: `max_reviews_per_collection` limits coordinated dogpiling.
- **Challenge economics**: `challenge_deposit` (250 DREAM) is set high enough relative to `curator_slash_fraction` (10% of 500 = 50 DREAM slashed) that frivolous challenges are costly. A successful challenger recovers their 250 DREAM deposit plus earns 80% of the 50 DREAM slash (40 DREAM reward); the remaining 10 DREAM is burned. This 16% return on the deposit creates a meaningful incentive to identify bad curation. Frivolous challenges lose the full 250 DREAM deposit (burned), creating asymmetric risk that deters griefing.

### 14.13. Module Account Mixed Denomination
The module account holds both SPARK (TTL collection/item deposits, sponsorship escrow, endorsement creation fee escrow, appeal fee escrow) and DREAM (curator bonds, challenge deposits). Both denominations are tracked separately through their respective deposit fields. Permanent deposits, sponsor fees, downvote costs, and per-item spam taxes bypass the module account entirely (sent to burn address).

### 14.14. Sponsorship Abuse

- **Self-sponsorship prevented**: The sponsor cannot be the collection owner.
- **Sponsor fee cost**: Even a small sponsor fee (1 SPARK) prevents rubber-stamping. A member who sponsors 100 collections spends 100 SPARK in fees, creating real economic friction.
- **Trust level gating**: Only ESTABLISHED+ members can sponsor, ensuring sponsors have demonstrated commitment to the community.
- **Escrow timeout**: `sponsorship_request_ttl_blocks` (~7 days) prevents deposits from being locked indefinitely. If no sponsor appears, the non-member gets their escrow back automatically.
- **Non-member pays full deposit**: The non-member bears the full storage cost for permanence — the sponsor is vouching, not subsidizing. This prevents a single generous sponsor from creating permanent state on behalf of many spam accounts.
- **Item count locked during request**: Add/remove operations are blocked while a sponsorship request is pending. This guarantees the escrowed deposit always matches the actual item count at approval time — no stale escrow, no under/over-payment.
- **Collection must still exist**: Sponsorship checks that the collection hasn't expired. An expired collection cannot be retroactively sponsored.

### 14.15. Ephemeral Non-Member State
Non-member collections are guaranteed to self-clean via TTL (max ~30 days at default `max_non_member_ttl_blocks`). Even in a spam attack, the chain returns to clean state within 30 days without manual intervention. This is a stronger guarantee than deposit-based deterrence alone.

### 14.16. Non-Member Endorsement Gate
Non-member collections start in PENDING state and are invisible to public queries until endorsed by a member. This design ensures:
- **Zero moderator burden from non-member content**: Sentinels and juries never see unendorsed content. Discovery is opt-in for adventurous members browsing the pending feed.
- **Bait-and-switch prevention**: Endorsed collections become immutable. The non-member cannot add, remove, or modify items after endorsement. If they want full editing, they must become a member.
- **Endorser accountability**: The endorser stakes 100 DREAM for 30 days. If the endorsed content is hidden by a sentinel during this period, the stake is burned and the endorser receives a reputation penalty.
- **Revenue sharing**: 80% of the 10 SPARK creation fee goes to the endorser, incentivizing members to actively scout the pending feed. 20% is burned.
- **Auto-cleanup**: Unendorsed collections auto-prune after ~30 days (`endorsement_expiry_blocks`), preventing indefinite PENDING state bloat.
- **Membership transition**: When a non-member becomes an `x/rep` member, their PENDING collections transition to ACTIVE and immutability is lifted (see §14.20).

### 14.17. Sentinel Cross-Module Bond
x/collect shares the sentinel identity with x/forum. A sentinel bonded in x/forum can moderate x/collect content using the same bond. Bond commitments are tracked across both modules — the sentinel's "available bond" is their current bond minus total commitments in x/forum and x/collect combined. This prevents a sentinel from over-committing by hiding content across both modules simultaneously.

### 14.18. Reaction Economics
Upvotes are free for members (counter-only, no cost) to encourage positive engagement. Downvotes cost 25 SPARK (burned) to ensure they represent serious signals and prevent drive-by negativity. The asymmetric cost reflects the asymmetric social impact: upvotes are constructive, downvotes are consequential. Rate limits (100 upvotes/day, 20 downvotes/day) prevent gaming.

### 14.19. Community Feedback Opt-Out
Collection owners can set `community_feedback_enabled = false` to disable reactions and curation on their collection and its items. This is useful for personal/utility collections where public ratings are unwanted. However, sentinel moderation (flagging, hiding) always applies regardless of this setting — no one can opt out of policy enforcement. If the owner disables feedback on a collection that already has reactions/reviews, existing data is frozen (retained but no new reactions/reviews accepted).

### 14.20. Non-Member → Member Transition

When a non-member who owns collections becomes an `x/rep` member, their existing collections are upgraded:

1. **PENDING → ACTIVE**: All collections with `status = PENDING` are set to `status = ACTIVE`. They become visible in `PublicCollections` and `PublicCollectionsByType` queries.
2. **Immutability lifted**: `immutable = false` on all collections owned by the new member. The owner regains full editing rights.
3. **Seeking endorsement cleared**: `seeking_endorsement = false` on any collections still awaiting endorsement.
4. **Unendorsed collections preserved**: PENDING collections that were not yet endorsed are transitioned directly — no endorsement is needed when the owner becomes a member.
5. **Ephemeral → permanent (deferred to EndBlocker §10.0)**: The owner's ephemeral collections (PENDING or ACTIVE+TTL) are flipped to permanent — matching the member-creates-permanent path that would have applied at create time — by the membership-driven promotion queue, bounded by `max_promotions_per_block`. This burns the escrowed deposits, clears the TTL index, refunds the endorsement creation fee for PENDING collections, and releases the endorser's stake for endorsed ones. HIDDEN collections are skipped until moderation resolves.
6. **Inviter collaborator stakes released (deferred to EndBlocker §10.0)**: For every non-member-collaborator record the new member holds, the inviter's locked DREAM is refunded in full and the stake bookkeeping is cleared (admission is not misconduct).

**Implementation (two stages):**
- **Synchronous callback** `collectKeeper.OnMembershipGranted(ctx, address)` applies the immediate, cheap transitions (PENDING→ACTIVE status + index reindex, immutability lift, `seeking_endorsement` clear) over the owner's collections. Idempotent.
- **Asynchronous promotion queue.** `CollectRepHooks.AfterMemberAdmitted` (the `RepHooks` interface, fired from `MsgAcceptInvitation`) enqueues the address; the EndBlocker §10.0 drains the deposit-burning lifecycle promotions and inviter-stake releases at the per-block cap so a burst of admissions stays bounded.

---

## 14a. Module Invariants

The module registers the following invariants via `RegisterInvariants` for state consistency verification:

| Invariant | Check |
|-----------|-------|
| `collection-counter` | Highest collection ID in store ≤ collection sequence counter |
| `item-counter` | Highest item ID in store ≤ item sequence counter |
| `item-collection-reference` | Every item's `collection_id` references an existing collection |
| `hide-record-consistency` | Every hide record references a target that exists in store, except an appealed, unresolved record whose target was deleted while the appeal was in flight: the record is kept for x/rep's verdict (§10.1) |
| `status-index-consistency` | Every collection in the status index has the matching status in its record |

The chain does not wire `x/crisis`; registered invariants run in `app/invariants_test.go` against every e2e post-setup genesis snapshot (`go test ./app -run TestInvariants`).

---

## 15. Integration Points

### 15.1. x/name (Identity)
Client-side join: resolve `owner` → name for display. No keeper dependency.

### 15.2. x/commons (Council Authorization)
- **Operational params**: `IsCouncilAuthorized(ctx, addr, "commons", "operations")` gates `MsgUpdateOperationalParams`.
- **Three-level check**: accepts x/gov authority, Commons Council policy address, or Operations Committee member.
- **Optional dependency**: if `x/commons` is not wired (e.g., during development), falls back to x/gov authority check only.
- **Committee-owned collections**: `IsGroupPolicyAddress(ctx, addr)` gives a council or committee policy address member treatment as a collection *owner* (Section 5.1), so a committee can own a permanent, ACTIVE list and delegate its day-to-day curation to member collaborators.
- **Federation author curation**: x/federation reads a collection's active link item URIs (`Keeper.ActiveLinkURIs(ctx, id)`, false unless the collection exists and is ACTIVE) as the admitted authors of a bridged peer (`PeerPolicy.curation`, see x-federation-spec Section 4.2). Removing an item or hiding the collection takes effect on the next bridged submission.

### 15.3. x/rep (Membership, Reputation, Jury)
- **Permanent collections**: Only members can create permanent collections directly.
- **Sponsorship**: Member trust level verified for `min_sponsor_trust_level` at sponsorship time.
- **Collaborators**: Active membership verified at add time and on every write.
- **Curators**: Membership and trust level verified at registration and on every rating.
- **Reactions**: Membership required for all reactions (upvote, downvote, flag).
- **Fee exemptions**: Members are exempt from `endorsement_creation_fee` (collections start ACTIVE, not PENDING) and `per_item_spam_tax` (no surcharge on item additions). Anonymous (shield-signed) collections additionally pay no deposits at all (§18.13).
- **Tiered limits**: Trust level checked to determine collection cap.
- **Curator rewards**: Curators earn DREAM staking rewards on bonded DREAM. Unchallenged reviews contribute to "curation" reputation tag.
- **Reputation impact**: Collection owners with high UP ratings gain "curation" reputation. DOWN ratings carry no direct penalty.
- **Active membership**: every member gate uses `RepKeeper.IsActiveMember` (Member status ACTIVE). A zeroed or inactive member keeps its x/rep Member record but gets non-member treatment here (PENDING collections, spam tax, no reactions or flags), so zeroing is not cosmetic in collect. The interface no longer exposes `IsMember`.
- **Challenge resolution**: Challenge verdicts are delivered by `MsgResolveCurationChallenge` (§5.16a; Operations Committee / Commons Council policy or gov) through `ResolveChallengeResult`; the challenger's reward is minted with `MintDREAM`. Hide appeals are x/rep moderation appeals (`GOV_ACTION_TYPE_COLLECT_HIDE`) whose verdicts and timeouts reach collect through `RepAppealTarget`.
- **Endorser DREAM staking**: Endorser stakes are managed via x/rep keeper (`LockDREAM` / `UnlockDREAM`, slashes through `BurnLockedDREAM`, which releases the lock and burns in one step).
- **Non-member collaborator stakes**: Inviter stakes for non-member collaborators are also locked/unlocked/burned via the same x/rep DREAM keeper methods (see §3.10).
- **Slash rep-penalties**: On the standing-hide slash paths, x/collect calls `repKeeper.DeductReputation(ctx, addr, tag, amount)` per collection tag for the endorser (`endorser_rep_penalty`), the collaborator-inviter (`collab_inviter_rep_penalty`), and the author (`author_rep_penalty`). Deductions are best-effort (floored at zero by x/rep; non-member targets are skipped).
- **Membership admission hook**: x/collect implements `reptypes.RepHooks` (`CollectRepHooks.AfterMemberAdmitted`), fired from x/rep's `MsgAcceptInvitation`, which enqueues the new member into the EndBlocker promotion queue (§10.0, §14.20) to release inviter stakes and promote owned ephemeral collections.
- **Community conviction staking**: Any active member can stake DREAM on a public collection via `MsgStake` (x/rep) with `target_type = STAKE_TARGET_CONTENT` and `target_identifier = "collect/collection/{id}"`. Conviction builds over time using the `content_conviction_half_life_epochs` half-life formula (see x/rep spec §Content Staking). No DREAM rewards — conviction is the only output. Authors cannot stake conviction on their own collections (use author bonds instead). `max_content_stake_per_member` caps individual whale influence. Works for both anonymous and regular collections; for an anonymous collection the recorded author is the shield module account, so this exclusion does not stop the anonymous creator from staking from an identified account (section 18.9).
- **Author bonds**: Collection creators can deposit DREAM as an author bond via x/rep's `CreateAuthorBond()`, keyed to `"collect/collection/{id}"`. Bonds signal skin-in-the-game quality commitment; slashable via sentinel moderation. Author bonds do NOT contribute to conviction score — the two signals are independent (see x/rep spec §Author Bonds).

### 15.4. OnChainReference Validation (content sources, x/blog)
- **Content sources**: an on-chain reference is checked through the `commontypes.ContentSource` wired for its kind (§3.8), the same sources x/forum asks about discussion subjects. x/collect imports none of the owning modules.
- **Blog fallback**: `BlogKeeper.HasPost()` and `BlogKeeper.HasReply()` answer for `blog/post` and `blog/reply` when no source is wired for the kind (`blog/reply` always). If `BlogKeeper` is nil (standalone tests), those references are accepted on spelling alone.

**BlogKeeper interface** (defined in `x/collect/types/expected_keepers.go`):

```go
type BlogKeeper interface {
    HasPost(ctx context.Context, id uint64) bool
    HasReply(ctx context.Context, id uint64) bool
}
```

### 15.5. x/forum (Sentinel Moderation)
- **Shared sentinel identity**: x/collect uses the same sentinel bond system as x/forum. Sentinels bonded in x/forum automatically have moderation authority in x/collect.
- **Cross-module bond tracking**: Bond commitments in x/collect are tracked alongside x/forum commitments. A sentinel's available bond = current bond - total committed (x/forum + x/collect).
- **Sentinel state reads**: x/collect reads sentinel bond status, backing, cooldown, and metrics via `ForumKeeper` interface.
- **Bond operations**: Hide actions commit DREAM from the sentinel's x/forum bond. Appeal resolutions slash or release via x/forum keeper.
- **Collections shareable in forum threads**: Forum posts can reference collections via `OnChainReference`.

**ForumKeeper interface** (defined in `x/collect/types/expected_keepers.go`):

```go
type ForumKeeper interface {
    // Sentinel status checks
    IsSentinelActive(ctx context.Context, sentinel string) (bool, error)
    GetAvailableBond(ctx context.Context, sentinel string) (math.Int, error)  // current bond - total committed across all modules

    // Bond commitment operations
    CommitBond(ctx context.Context, sentinel string, amount math.Int, module string, referenceID uint64) error
    ReleaseBondCommitment(ctx context.Context, sentinel string, amount math.Int, module string, referenceID uint64) error
    SlashBondCommitment(ctx context.Context, sentinel string, amount math.Int, module string, referenceID uint64) error

    // Tag registry operations (shared tag system)
    TagExists(ctx context.Context, name string) (bool, error)
    IsReservedTag(ctx context.Context, name string) (bool, error)

    // Post existence check for OnChainReference validation
    HasPost(ctx context.Context, id uint64) bool
}
```

### 15.6. x/reveal (Progressive Open-Source)
Track contributions via `OnChainReference` with `module: "reveal"`.

### 15.7. x/season (Nominations, Profile Links)
- **Nominations**: x/season checks a nominated collection through `HasCollection` / `LiveCollection`.
- **Profile links**: a member's season profile can name one of their collections as their links (x-season-spec.md "Profile pointers"). x/season asks `ProfileLinksCollection(id)`, which returns the owner only while the collection is ACTIVE, public, not encrypted and has **no collaborators** (`collaborator_count == 0`), so every item on a profile was put there by its owner. The check runs when the pointer is set and on every profile read: adding a collaborator, making the collection private or a hide that stands takes the links off the profile without any message. x/collect stores nothing for this and refuses nothing because of it.

---

## 16. Future Considerations

### 16.1. Forking / Cloning
Fork public collections into the user's own ownership.

### 16.2. Attestation
Optional NFT ownership verification via IBC or signed attestation.

### 16.3. Collection Following
Subscribe to public collection updates.

### 16.4. SPARK Fee Split for Curators
Governance-controlled split of burned SPARK fees into a curation reward pool. Deferred to v1+ after observing real usage.

### 16.5. Encryption Key Rotation
Re-encrypt collection data after collaborator removal. Client-side operation, potentially facilitated by a `MsgReEncryptCollection`.

### 16.6. Ownership Transfer
Transfer collection ownership to another address. Would require deposit tracking updates and collaborator/curation state reconciliation. Currently, if an owner loses their key, the collection is orphaned (TTL collections are eventually cleaned up; permanent collections persist as dead state).

### 16.7. Cross-Module Conviction Propagation

Collections (both regular and anonymous) can optionally reference an x/rep initiative by setting `initiative_id` at creation time. When a collection accumulates community conviction stakes, a fraction of that conviction propagates back to the referenced initiative, boosting its completion score. This creates a virtuous feedback loop: popular curated collections about an initiative accelerate the initiative's progress.

#### How It Works

1. **Collection creation:** When a collection is created with `initiative_id > 0`, the keeper validates the initiative exists (via `repKeeper.ValidateInitiativeReference()`) and registers a content→initiative link (via `repKeeper.RegisterContentInitiativeLink(ctx, initiativeID, STAKE_TARGET_COLLECT_CONTENT, collection_id)`).

2. **Conviction staking:** Community members stake DREAM on collections via x/rep's `Stake` message with `target_type = STAKE_TARGET_COLLECT_CONTENT` and `target_id = collection_id`. Conviction is time-weighted: `conviction = amount * min(1, t / (2 * half_life))` where `half_life = 14 epochs`.

3. **Propagation:** When x/rep evaluates an initiative's conviction, it calls `GetPropagatedRawConvictionByStakerIn()` which:
   - Iterates all content items linked to the initiative (across blog, forum, and collect modules)
   - Aggregates external (non-affiliated, outside 1 invitation hop) content conviction × `conviction_propagation_ratio` (default 10%) per **canonical staker**
   - Folds each staker's raw propagated conviction into that staker's direct initiative raw conviction before applying `sqrt` dampening, the `max_conviction_share_per_member` (35%) cap, and trust-level external conviction weights
   - The resulting marginal external conviction counts toward **external conviction** on the initiative without bypassing quadratic dampening or per-member caps

4. **Link cleanup:** When a collection is pruned (TTL expiry with insufficient conviction), deleted by its owner, or hidden-expired, the keeper calls `repKeeper.RemoveContentInitiativeLink()` to clean up the propagation link.

#### Proto Changes

**Collection** (add to §3.1):
```protobuf
message Collection {
  // ... existing fields ...
  uint64 initiative_id = 28;           // x/rep initiative referenced by this collection (0 = none, immutable)
}
```

**MsgCreateCollection** (add to §5.1):
```protobuf
message MsgCreateCollection {
  // ... existing fields ...
  string author_bond = 11;             // Optional DREAM amount to lock as author bond
  uint64 initiative_id = 12;           // Optional: reference an x/rep initiative (0 = none, immutable)
}
```

**Anonymous collection creation via x/shield** (replaces MsgCreateAnonymousCollection §18.7):
When `MsgCreateCollection` is executed via `MsgShieldedExec`, the `initiative_id` field works the same way — it is part of the standard `MsgCreateCollection` message.

*Note: `conviction_sustained` (field 27) and conviction renewal params already exist — see §18.9 and §18.15.*

#### Parameters

No new parameters needed. The existing `conviction_renewal_threshold` and `conviction_renewal_period` (§18.15) control the TTL renewal behavior. The `conviction_propagation_ratio` that controls how much content conviction flows to the initiative is an x/rep parameter (default 0.10 = 10%), not an x/collect parameter — it applies uniformly across all content modules (blog, forum, collect).

#### Conviction Renewal Interaction

Ephemeral collections with `initiative_id > 0` that reach their TTL expiry are candidates for conviction renewal (§18.9, §10.1). This works the same whether or not an initiative is referenced — conviction renewal is based on the collection's own conviction score, not the linked initiative's score. The initiative link is a one-way propagation: collection conviction → initiative, not the reverse.

If a collection has both initiative-propagated conviction AND is eligible for conviction renewal, both mechanisms operate independently:
- The collection's conviction score determines whether its TTL is renewed
- The same conviction score (multiplied by `conviction_propagation_ratio`) propagates to the initiative

#### RepKeeper Interface Additions

The following methods must be added to `RepKeeper` in `x/collect/types/expected_keepers.go`:

```go
// Conviction propagation (initiative ↔ content linking)
ValidateInitiativeReference(ctx context.Context, initiativeID uint64) error
RegisterContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error
RemoveContentInitiativeLink(ctx context.Context, initiativeID uint64, targetType int32, targetID uint64) error
```

These match the identical methods on x/blog and x/forum RepKeeper interfaces.

#### Keeper Changes

**MsgCreateCollection:** After deposit handling, before event emission:
```
if msg.InitiativeId > 0 and repKeeper is not nil:
    validate initiative reference via repKeeper.ValidateInitiativeReference(msg.InitiativeId)
    set collection.InitiativeId = msg.InitiativeId
    register link via repKeeper.RegisterContentInitiativeLink(msg.InitiativeId, STAKE_TARGET_COLLECT_CONTENT, collection_id)
```

**Anonymous collection creation (via x/shield → MsgCreateCollection):** The same `MsgCreateCollection` handler logic above applies when the message is dispatched via `MsgShieldedExec`. No separate handler needed.

**MsgDeleteCollection:** Before cleanup:
```
if collection.InitiativeId > 0 and repKeeper is not nil:
    remove link via repKeeper.RemoveContentInitiativeLink(collection.InitiativeId, STAKE_TARGET_COLLECT_CONTENT, collection_id)
    (best-effort — log error, don't fail deletion)
```

**EndBlocker TTL Pruning (§10.1):** Before deleting an expired collection:
```
if collection.InitiativeId > 0 and repKeeper is not nil:
    remove link via repKeeper.RemoveContentInitiativeLink(collection.InitiativeId, STAKE_TARGET_COLLECT_CONTENT, collection_id)
    (best-effort — log error, don't halt chain)
```

#### Error Codes

| Error | Code | Description |
|-------|------|-------------|
| `ErrInvalidInitiativeRef` | 1230 | Invalid initiative reference for conviction propagation |

#### Events

| Event | Attributes | Trigger |
|-------|------------|---------|
| `collect.collection.initiative_linked` | `collection_id`, `initiative_id` | Collection created with initiative reference |
| `collect.collection.initiative_unlinked` | `collection_id`, `initiative_id` | Initiative link removed (deletion or TTL expiry) |

*Note: `collection_conviction_sustained` and `collection_renewed` events (§18.16) continue to fire as before for conviction renewal — they are independent of initiative linking.*

#### Example Flow

```
1. Alice creates a curated collection of resources about Initiative #42 (improve documentation):
   MsgCreateCollection{creator: alice, name: "Docs Initiative Resources", initiative_id: 42, ...}

2. Bob stakes 500 DREAM on Alice's collection (believes it's valuable curation):
   x/rep MsgStake{staker: bob, target_type: STAKE_TARGET_COLLECT_CONTENT, target_id: 101, amount: 500}

3. After 14 epochs, Bob's stake reaches full conviction:
   content_conviction = 500 DREAM

4. When Initiative #42 is evaluated for completion:
   propagated_conviction = 500 * 0.10 = 50 DREAM (counts as external conviction on Initiative #42)

5. Combined with direct initiative stakes and conviction from blog/forum content,
   this helps Initiative #42 reach completion threshold.
```

#### Interaction with Other Features

| Feature | Interaction |
|---------|-------------|
| **Author bonds** | Author bonds (`CreateAuthorBond`) are separate from content conviction stakes. An author can bond DREAM and the community can also conviction-stake — these are independent mechanisms. |
| **Anonymous collections** | Anonymous collections can reference initiatives. x/rep's author exclusion sees only the shield module account as the author, so it cannot stop the anonymous creator from staking on their own collection from an identified account (section 18.9). |
| **Sponsorship** | Sponsored collections retain their initiative link after becoming permanent. Conviction continues to propagate. |
| **Made permanent / pinning** | Collections made permanent (`MsgMakeCollectionPermanent`) retain their initiative link. The `conviction_sustained` flag is cleared (§18.12) but the initiative link persists — making the collection permanent does not affect conviction propagation, which continues independently. The display-only `pinned` marker has no effect on the link. |
| **Collection hiding** | Hiding a collection does NOT remove the initiative link — the collection may be restored on appeal. Link is only removed on deletion or TTL expiry. |
| **Collection deletion** | Deleting a collection removes the initiative link immediately (owner chose to remove their content). |
| **Endorsement** | Non-member collections in PENDING status can reference initiatives. The initiative link is created at collection creation time, regardless of endorsement status. If the collection is pruned before endorsement, the link is cleaned up. |
| **Curation reviews** | Curation quality ratings are independent of initiative linking — a collection can be highly rated by curators and also propagate conviction to an initiative. |

---

### 16.7a. Content Reputation (x/rep)

Backing a collection is x/rep's content conviction stake: `MsgStake` on `STAKE_TARGET_COLLECTION_CONTENT`. Besides counting as conviction it earns the collection's owner per-tag reputation once per rep epoch, under x/rep's rules (staker ESTABLISHED or higher, owner an active member, a per-author cap per epoch; see [x-rep-spec.md, "Content reputation"](x-rep-spec.md#content-reputation)). A collection needs no author bond for this, because a sentinel can hide it whether bonded or not.

- x/collect implements x/rep's `ContentRepSource` (`Keeper.ContentRepInfo`, `keeper/helpers.go`): it reports the collection's owner, its tags and whether it is live. A collection is live only while `COLLECTION_STATUS_ACTIVE`: a PENDING or HIDDEN collection earns its owner nothing. A collection with no tags is credited under x/rep's reserved `untagged` tag. An anonymous collection (owner = the x/shield account) earns nothing.
- When a hide on a collection stands (unappealed expiry, §10.3, an UPHELD appeal, or the TTL prune of a hidden collection), `deleteCollectionFull` calls `ClawBackContentRep`, which takes back exactly what the collection earned. This is separate from the flat `author_rep_penalty` applied at hide time and restored on a reversal; an OVERTURNED or timed-out hide claws nothing back.

## 17. CLI Commands

```bash
# Collections
sparkdreamd tx collect create-collection "My NFTs" --description "My NFT portfolio" --type nft --visibility public --tags "art,pfp" --from alice
sparkdreamd tx collect create-collection --type nft --visibility private --encrypted --encrypted-data "base64..." --expires-at 1000000 --from alice
sparkdreamd tx collect update-collection 1 --name "My Art NFTs" --from alice
sparkdreamd tx collect delete-collection 1 --from alice

# Items (single)
sparkdreamd tx collect add-item 1 --title "CryptoPunk #1234" --reference-type nft --chain-id ethereum --contract 0xb47e3cd837dDF8e4c57F05d70Ab865de6e193BBB --token-id 1234 --token-standard ERC-721 --from alice
sparkdreamd tx collect add-item 1 --title "Cosmos SDK Docs" --reference-type link --uri "https://docs.cosmos.network" --from alice
sparkdreamd tx collect add-item 1 --title "Forum Thread" --reference-type on-chain --module forum --entity-type thread --entity-id 42 --from alice
sparkdreamd tx collect update-item 5 --title "Updated Title" --from alice
sparkdreamd tx collect remove-item 5 --from alice
sparkdreamd tx collect reorder-item 5 --position 0 --from alice

# Items (batch)
sparkdreamd tx collect add-items 1 --items-file ./my-nfts.json --from alice
sparkdreamd tx collect remove-items 5 6 7 8 --from alice

# Collaborators
sparkdreamd tx collect add-collaborator 1 --address sprkdrm1xyz... --role editor --from alice    # Non-member target: inviter locks non_member_collab_dream_stake DREAM (EDITOR only)
sparkdreamd tx collect remove-collaborator 1 --address sprkdrm1xyz... --from alice
sparkdreamd tx collect update-collaborator-role 1 --address sprkdrm1xyz... --role admin --from alice

# Preservation & pinning
sparkdreamd tx collect make-collection-permanent 1 --from alice    # Burn deposits, clear TTL (PROVISIONAL+)
sparkdreamd tx collect pin-collection 1 --from alice               # Display marker; collection must already be permanent (ESTABLISHED+)
sparkdreamd tx collect unpin-collection 1 --from alice             # Clear display marker

# Sponsorship
sparkdreamd tx collect request-sponsorship 1 --from bob                    # Non-member requests sponsorship for collection 1
sparkdreamd tx collect cancel-sponsorship-request 1 --from bob             # Cancel and get escrow back
sparkdreamd tx collect sponsor-collection 1 --from alice                   # Trusted member sponsors collection 1

# Curators
sparkdreamd tx collect register-curator --bond 500dream --from alice
sparkdreamd tx collect unregister-curator --from alice
sparkdreamd tx collect rate-collection 1 --verdict up --tags "well-organized,comprehensive" --comment "Great showcase" --from alice
sparkdreamd tx collect challenge-review 7 --reason "Biased rating without justification" --from bob
# Verdict (wrapped in an Operations Committee proposal; the committee policy is the signer)
sparkdreamd tx collect resolve-curation-challenge 7 true "Rating contradicted the collection contents" --from <ops-committee-policy>

# Reactions
sparkdreamd tx collect upvote-content 1 --target-type collection --from alice
sparkdreamd tx collect upvote-content 5 --target-type item --from alice
sparkdreamd tx collect downvote-content 1 --target-type collection --from alice      # Burns 25 SPARK
sparkdreamd tx collect downvote-content 5 --target-type item --from alice

# Flagging
sparkdreamd tx collect flag-content 1 --target-type collection --reason spam --from alice
sparkdreamd tx collect flag-content 5 --target-type item --reason other --reason-text "Plagiarized content" --from alice

# Sentinel moderation
sparkdreamd tx collect hide-content 1 --target-type collection --reason inappropriate --from sentinel1
sparkdreamd tx collect hide-content 5 --target-type item --reason copyright --reason-text "Stolen artwork" --from sentinel1
sparkdreamd tx collect appeal-hide 1 --from alice                                     # Appeals hide record 1, costs 5 SPARK

# Endorsement (non-member collections)
sparkdreamd tx collect set-seeking-endorsement 1 --seeking true --from bob            # Non-member signals readiness
sparkdreamd tx collect endorse-collection 1 --from alice                              # Member endorses, stakes 100 DREAM

# Queries
sparkdreamd query collect collection 1
sparkdreamd query collect collections-by-owner sprkdrm1abc...
sparkdreamd query collect public-collections
sparkdreamd query collect public-collections-by-type nft
sparkdreamd query collect collections-by-collaborator sprkdrm1xyz...
sparkdreamd query collect item 5
sparkdreamd query collect items 1
sparkdreamd query collect items-by-owner sprkdrm1abc...
sparkdreamd query collect collaborators 1
sparkdreamd query collect sponsorship-request 1
sparkdreamd query collect sponsorship-requests
sparkdreamd query collect curator sprkdrm1abc...
sparkdreamd query collect active-curators
sparkdreamd query collect curation-summary 1
sparkdreamd query collect curation-reviews 1
sparkdreamd query collect curation-reviews-by-curator sprkdrm1abc...
sparkdreamd query collect content-flag 1 --target-type collection
sparkdreamd query collect flagged-content
sparkdreamd query collect hide-record 1
sparkdreamd query collect hide-records-by-target 1 --target-type collection
sparkdreamd query collect hide-records-by-sentinel sprkdrm1abc...
sparkdreamd query collect pending-collections
sparkdreamd query collect collection-conviction 1
sparkdreamd query collect public-collections --order-by conviction
sparkdreamd query collect endorsement 1
sparkdreamd query collect params
```

---

## 18. Anonymous Collections via x/shield

> **Architecture change (x/shield migration):** All per-module anonymous messages (`MsgCreateAnonymousCollection`, `MsgManageAnonymousCollection`, `MsgAnonymousReact`) and their corresponding query endpoints (`AnonymousCollectionMeta`, `IsCollectNullifierUsed`) have been **removed** from x/collect. Anonymous operations now go through x/shield's unified `MsgShieldedExec` entry point, which handles ZK proof verification, nullifier management, and module-paid gas centrally. x/collect implements the **ShieldAware interface** (see `x/collect/keeper/shield_aware.go`) to register which messages support anonymous execution via shield. The proto definitions, keeper code, and simulation files for the removed messages have been deleted.
>
> **What moved to x/shield:**
> - ZK proof verification (Groth16 over BN254, verification keys stored on-chain)
> - Nullifier storage and dedup (centralized per-domain scoping replaces per-module stores)
> - TLE infrastructure (DKG ceremony, epoch decryption, encrypted batching)
> - Module-paid gas (shield module account pays tx fees; submitter needs zero balance)
> - Relay/subsidy infrastructure
>
> **What remains in x/collect:**
> - ShieldAware interface implementation (`IsShieldCompatible()`) and the `ShieldOwnershipResolver` that lets the anonymous creator manage the collection (section 18.3)
> - The anonymous owner claim on the `Collection` (`anon_owner_domain/scope/tag/sequence`)
> - Regular (non-anonymous) message handlers for all collection operations
> - Conviction staking, curation, endorsement, sentinel moderation (unchanged)
> - Anonymous collection properties (module-account ownership, TTL requirement, public-only) still apply when collections are created via `MsgShieldedExec`

Members can create and manage collections without revealing their identity, using x/shield's unified privacy infrastructure. The submitter sends a `MsgShieldedExec` to x/shield, which verifies the ZK proof, checks nullifiers, and dispatches the inner message (e.g., `MsgCreateCollection`, `MsgUpvoteContent`, `MsgDownvoteContent`, or a management message such as `MsgAddItem` in ownership mode) to x/collect. The creator proves they are an active member meeting a minimum trust level without revealing *which* member they are. Community conviction staking (via x/rep's existing content staking system) provides a complementary quality signal alongside expert curation — bonded curators can rate anonymous collections just like any other public collection.

See **[docs/x-shield-spec.md](x-shield-spec.md)** for the full specification covering ZK proof verification, nullifier management, shielded execution modes, and the ShieldAware interface.

### 18.1. Design Rationale

Anonymous collections serve use cases where the curator's identity must be protected:

- **Fraud watchlists**: Tracking suspected fraudulent art or scams without exposing the reporter to retaliation
- **Whistleblower evidence**: Curated evidence collections linked to anonymous blog posts and forum threads
- **Controversial curation**: Assembling politically sensitive or culturally contentious resource lists

Anonymous collections benefit from two quality signals working together: **expert curation** (bonded curators rate the collection as they would any public collection, providing attributed expert judgment) and **community conviction** (members stake DREAM to signal belief in the collection's value, providing broad economic consensus). The absence of a known author means neither signal alone is sufficient — curators provide credibility through their bonded reputation, while conviction staking surfaces community-wide endorsement.

### 18.2. Collect-Specific Nullifier Domains

> **Note:** Nullifier storage and dedup are now managed centrally by x/shield. The per-module `AnonNullifier/` store prefix and `IsCollectNullifierUsed` query have been removed from x/collect. x/shield uses the same domain/scope scheme below but stores nullifiers in its own centralized store with per-domain scoping.

The following shielded operations are registered via x/collect's ShieldAware interface (see `x/collect/keeper/shield_aware.go`):

| Domain | Inner Message | Scope | Effect | Proof Domain |
|--------|--------------|-------|--------|-------------|
| `21` | `MsgCreateCollection` | Current epoch window (`epoch / 288`) | One anonymous collection per member per 288 shield epochs (~1 day) | `PROOF_DOMAIN_TRUST_TREE` |
| `22` | `MsgUpvoteContent`, `MsgDownvoteContent` | `(target_type << 56) \| target_id` | One anonymous vote (up or down) per member per target; the type prefix keeps a collection and an item with the same id apart | `PROOF_DOMAIN_TRUST_TREE` |
| `23` (label only) | `MsgUpdateCollection`, `MsgDeleteCollection`, `MsgAddItem`, `MsgAddItems`, `MsgUpdateItem`, `MsgRemoveItem`, `MsgRemoveItems`, `MsgReorderItem` | The collection's owner claim (`anon_owner_domain` = 21, `anon_owner_scope` = creation epoch) | `NULLIFIER_MODE_OWNERSHIP`: the proof reproduces the collection's `anon_owner_tag`; nothing is recorded under domain 23 (section 18.3) | `PROOF_DOMAIN_TRUST_TREE` |

All operations require `min_trust_level=1`. Domains 21 and 22 support `batch_mode=EITHER` (both immediate and encrypted batch execution); the domain-23 management ops are `IMMEDIATE_ONLY` (an ownership proof binds the owner sequence at execution time, which an encrypted batch submitter cannot predict).

The proof's public `Scope` is x/shield's domain-separated scope element `ScopeElement(domain, raw_scope)`, not the raw scope in the table, so a member's anonymous collection in epoch N and their anonymous blog post in epoch N carry unrelated nullifiers.

Because anonymous votes carry the shared shield address, x/collect keeps no per-voter state for them (no `ReactionDedup`, no daily vote counters, no owner check) and charges no `downvote_cost`; this nullifier and x/shield's per-identity rate limit are the only per-member bounds.

**Removed domains (legacy):** Domains 6, 7, 10, 11 were previously used by the per-module anonymous messages (`MsgCreateAnonymousCollection`, `MsgManageAnonymousCollection`, `MsgAnonymousReact`). These have been replaced by the shield-managed domains above.

### 18.3. Anonymous Ownership (Management via Owner Tags)

> **History:** the per-module design used a pseudonymous **management key** (`AnonymousCollectionMeta`, `MsgManageAnonymousCollection`) for ongoing curation. That infrastructure was removed with the x/shield migration. Management now uses x/shield's `NULLIFIER_MODE_OWNERSHIP`: the anonymous creator proves, with a fresh ZK proof per operation, that they hold the secret key behind the collection's creation nullifier.

**Owner claim.** An anonymous `MsgCreateCollection` runs inside a consume-mode `MsgShieldedExec`, which puts `ExecNullifier{Domain, Scope, Nullifier}` in the context (`shieldtypes.GetExecNullifier`). `CreateCollection` stores it on the collection:

| Field | Value |
|-------|-------|
| `anon_owner_domain` | The creating op's nullifier domain (21) |
| `anon_owner_scope` | The creating op's raw scope (the shield epoch of creation) |
| `anon_owner_tag` | The creating exec's nullifier, `MiMC(sk, ScopeElement(21, epoch))` |
| `anon_owner_sequence` | Starts at 0; advanced after every accepted ownership proof |

A shield-signed create with no exec nullifier in its context is rejected (`ErrAnonymousNoOwnerClaim`), so every anonymous collection has a claim.

**Ownership resolver.** x/collect implements `ShieldOwnershipResolver` (`x/collect/keeper/shield_aware.go`) for `MsgUpdateCollection`, `MsgDeleteCollection`, `MsgAddItem`, `MsgAddItems`, `MsgUpdateItem`, `MsgRemoveItem`, `MsgRemoveItems` and `MsgReorderItem`. `ResolveOwnership` finds the target collection (by `id`/`collection_id`, or from the item for item ops; every id in `MsgRemoveItems` must belong to the same collection, else `ErrUnauthorized`; a missing item is `ErrItemNotFound`), requires that it is owned by the shield address with a non-empty tag (`ErrAnonymousNoOwnerClaim`, a missing collection `ErrCollectionNotFound`), and returns `{anon_owner_domain, anon_owner_scope, anon_owner_tag, anon_owner_sequence}`. `AdvanceOwnership` increments `anon_owner_sequence` and saves the collection. x/shield wraps resolver errors as its `ErrNotOwnable`.

**Owner check.** `isCollectionOwner` (`x/collect/keeper/helpers.go`), used by `HasWriteAccess`, `IsOwnerOrAdmin`, `UpdateCollection` and `DeleteCollection`: an ordinary owner is the owner; the shield address is the owner only if `shieldtypes.GetOwnershipTag(ctx)` is present and equals the collection's `anon_owner_tag`. Without the tag the shield address owns nothing, so one anonymous member cannot manage another's collection although both act as the same shield account, and consume-mode anonymous execs (votes, creates) get no owner rights.

**Replay protection.** The ownership proof's message hash is `ShieldOwnedMessageHash(type_url, value, anon_owner_sequence)`, and the sequence advances on every accepted op (and in the CheckTx state, so rewrapped mempool copies are dropped). A replayed or re-randomized proof binds a stale sequence and fails verification. The sequence lives on the `Collection`, so it is pruned with the collection; x/shield keeps no ownership state.

**Client flow** (managing "my" anonymous collection):

1. Read the collection (`Collection` query): `owner` (the shield address), `anon_owner_domain`, `anon_owner_scope`, `anon_owner_tag`, `anon_owner_sequence`.
2. Check locally that `crypto.ComputeScopedNullifier(sk, anon_owner_domain, anon_owner_scope) == anon_owner_tag`. Running this over the chain's anonymous collections finds the ones the member created from public data alone, so a wallet-derived secret key (`DeriveSecretKeyFromSignature`) restores management on a new device.
3. Build the inner message with `creator` = the shield module address.
4. Prove with the claim's domain and scope (not domain 23) and `owner_sequence` = `anon_owner_sequence` (wasm `prove` input `"domain"`, `"scope"`, `"owner_sequence"`). The returned nullifier must equal `anon_owner_tag`.
5. Submit `MsgShieldedExec` in immediate mode from the public anonymous submitter. If another management op on the same collection lands first, the sequence has moved: re-read it and re-prove.

**Limitations:**
- **ZK key rotation loses management.** The tag is derived from the secret key; after `MsgRegisterZkPublicKey` with a new key the member can no longer prove membership with the old one, so old owner tags become unprovable. A transfer message to re-key ownership is a planned follow-up.
- **Membership is re-proven every time.** Each management op needs a fresh trust-tree proof (`min_trust_level` 0), so a member who loses membership loses management of their anonymous collections (they still expire normally). A drop in trust level does not.
- **Linkable within one collection.** All management ops on a collection carry its tag, which is its creation nullifier, so they are linkable to each other and to the creation (inherent: they prove the same owner). They are not linkable to the member or to the member's other collections.
- **Collaborators unsupported.** `MsgAddCollaborator` and the other collaborator messages are not shield-compatible; anonymous collections stay single-curator.

### 18.4. State Objects

> **Status: REMOVED.** The `AnonymousCollectionMeta`, `AnonNullifierEntry`, and `AnonCollectionNonce` state objects have been removed from x/collect. Nullifier state is now managed centrally by x/shield. The only anonymous-specific state is the owner claim on the `Collection` itself (`anon_owner_domain`, `anon_owner_scope`, `anon_owner_tag`, `anon_owner_sequence`, fields 31-34; section 3, section 18.3).

### 18.5. Storage Schema Additions

> **Status: REMOVED.** The `AnonCollectionMeta/` and `AnonNullifier/` key prefixes have been removed from x/collect's store. Nullifier storage is now centralized in x/shield. No anonymous-specific key prefixes remain in x/collect; the owner claim is stored in the `Collection` record.

### 18.6. Collection Properties

Anonymous collections have specific constraints that differ from regular collections:

- **Owner**: The shield module account address (x/shield dispatches the inner message with it as `creator`), shared by every anonymous member
- **Deposits and fees**: none. The shield module account signs the create, and its balance is the communal gas reserve, not the member's money, so an anonymous collection takes no `base_collection_deposit` (recorded `deposit_amount = 0`, `deposit_burned = false`), no endorsement creation fee, and its items take no `per_item_deposit` or `per_item_spam_tax` (`item_deposit_total` stays 0). Anonymous volume is bounded instead by x/shield's per-op rate-limit windows (one anonymous collection per member per window) and, for items, by x/shield's per-identity exec limit and `max_items_per_collection` (§18.13)
- **Visibility**: Must be `PUBLIC` — anonymous private collections are rejected (encrypted content from an unknown author has no discoverability or accountability path)
- **Encrypted**: Must be `false` (follows from `PUBLIC` visibility)
- **TTL**: Must have `expires_at > 0` — anonymous collections are always ephemeral. Permanence requires community action (see §18.12 Pinning)
- **Owner claim**: `anon_owner_domain`, `anon_owner_scope`, `anon_owner_tag` copied from the creating exec's nullifier; `anon_owner_sequence` starts at 0 (section 18.3). Required: a create without it is rejected (`ErrAnonymousNoOwnerClaim`)
- **Management**: only by the anonymous creator, through ownership-mode shielded execs reproducing `anon_owner_tag` (section 18.3); the owner may update metadata, add/update/remove/reorder items, and delete the collection
- **Collection limit**: the tiered per-owner `max_collections` limit is skipped (it would be one chain-wide cap on the shared shield address); x/shield's epoch-scoped domain-21 nullifier (`epoch_window` 288) allows one anonymous collection per member per window (~1 day)
- **Collaborators**: Not supported — anonymous collections are single-curator only
- **Endorsement/Sponsorship**: Not applicable — anonymous collections are not created by non-members (they require ZK membership proof), so the non-member endorsement and sponsorship pathways do not apply
- **Community feedback**: Always enabled at creation; the anonymous owner cannot disable it via `MsgUpdateCollection` (`ErrAnonymousFixedField`)
- **TTL fixed**: the anonymous owner cannot change `expires_at` via `MsgUpdateCollection` (`ErrAnonymousFixedField`); the lifetime changes only through community action (conviction renewal section 18.9, `MsgMakeCollectionPermanent` section 18.12)
- **Author bond**: Rejected - a positive `author_bond` on an anonymous create fails with `ErrAnonymousAuthorBond`. A bond locked from the shield module account would be the shared reserve's, not the creator's, and holds no one accountable

### 18.7. Messages

> **Status: REMOVED.** `MsgCreateAnonymousCollection`, `MsgManageAnonymousCollection`, and `MsgAnonymousReact` (see §18.10) have been **deleted** from x/collect. Their proto definitions, keeper handlers, simulation files, and CLI commands have been removed.
>
> **Replacement:** Anonymous collection operations now use x/shield's `MsgShieldedExec`, which wraps a standard inner message:
>
> | Old Message (REMOVED) | Replacement via x/shield |
> |----------------------|--------------------------|
> | `MsgCreateAnonymousCollection` | `MsgShieldedExec` wrapping `MsgCreateCollection` (domain 21, epoch-scoped) |
> | `MsgManageAnonymousCollection` (ADD_ITEM) | `MsgShieldedExec` wrapping `MsgAddItem` or `MsgAddItems` (ownership mode, section 18.3) |
> | `MsgManageAnonymousCollection` (REMOVE_ITEM) | `MsgShieldedExec` wrapping `MsgRemoveItem` or `MsgRemoveItems` (ownership mode) |
> | `MsgManageAnonymousCollection` (UPDATE_ITEM) | `MsgShieldedExec` wrapping `MsgUpdateItem` (ownership mode) |
> | `MsgManageAnonymousCollection` (REORDER_ITEM) | `MsgShieldedExec` wrapping `MsgReorderItem` (ownership mode) |
> | `MsgManageAnonymousCollection` (UPDATE_METADATA) | `MsgShieldedExec` wrapping `MsgUpdateCollection` (ownership mode; `expires_at` and community feedback fixed) |
> | (none - deletion was not possible) | `MsgShieldedExec` wrapping `MsgDeleteCollection` (ownership mode) |
> | `MsgAnonymousReact` (upvote) | `MsgShieldedExec` wrapping `MsgUpvoteContent` (domain 22, target-scoped) |
> | `MsgAnonymousReact` (downvote) | `MsgShieldedExec` wrapping `MsgDownvoteContent` (domain 22, shared with upvotes) |
>
> The management messages are registered at shield genesis as `NULLIFIER_MODE_OWNERSHIP`, `IMMEDIATE_ONLY`, `min_trust_level=0`, nullifier domain 23 (a label; nothing is recorded under it). Their proof is made over the collection's owner claim, its nullifier must equal `anon_owner_tag`, and it binds `anon_owner_sequence` (section 18.3).
>
> x/shield sets the inner message's `creator` field to the shield module account address before dispatching to x/collect, so an anonymously created collection's `owner` is the shield module account address. x/shield handles ZK proof verification, nullifier dedup, module-paid gas, and rate limiting. x/collect's standard message handlers execute the inner message as if it came from a regular sender, except that per-voter vote bookkeeping and the downvote cost are skipped (section 18.2), and trust gates (`meetsMinTrustLevel`) compare the level the ZK proof established (`shieldtypes.ProvenTrustLevel(ctx)`); with no proven level in the context the check fails. No SPARK is charged for anonymous collection creation or item adds: the shield module account's balance is the communal gas reserve (§18.13).
>
> See `docs/x-shield-spec.md` for `MsgShieldedExec` details.

### 18.8. Nonce Management

> **Status: REMOVED.** The `AnonCollectionNonce/` store prefix has been removed from x/collect. Replay protection for anonymous creates and votes is handled by x/shield's nullifier system — each consume-mode `MsgShieldedExec` includes a unique nullifier that is checked and stored centrally by x/shield. Ownership-mode management ops reuse the owner tag, so their replay protection is `anon_owner_sequence` on the collection (bound into the proof's message hash, advanced by `AdvanceOwnership` after each op; section 18.3) - a nonce in all but name, now proven inside the ZK proof rather than signed by a management key.

### 18.9. Conviction, Curation, and Lifetime Extension

Anonymous collections participate in the same conviction staking and expert curation systems as regular collections (see §6 `CollectionConviction` query, §15.3 x/rep integration). The only anonymous-specific constraint:

- **Self-conviction is not prevented.** x/rep's author exclusion compares the staker with the content's recorded author, which for an anonymous collection is the shield module account. The anonymous creator can therefore stake conviction on their own collection from an identified account, and the chain cannot tell (the earlier design tied exclusion to the management key's author bond; both were removed, and anonymous creates now reject author bonds). The same holds for anonymous blog and forum content. Such a stake is attributed, so it does reveal a likely interest, and it costs `min_stake_duration_seconds` of locked DREAM like any other stake.

For anonymous collections where the curator's identity is unknown, conviction score and curation reviews together provide the quality signal that curator identity would normally reinforce for regular collections.

**Conviction-based lifetime extension:** Anonymous collections are ephemeral by default (TTL required, §18.6). When a collection's TTL expires, the EndBlocker (§10.1) checks its community conviction score. If the score meets or exceeds `params.conviction_renewal_threshold`, the TTL is extended by `params.conviction_renewal_period` instead of pruning — the collection survives as long as the community actively supports it with staked DREAM. Anonymous collections hold no deposits (§18.13), so renewal, final pruning and promotion move no SPARK. See [x-shield-spec.md](x-shield-spec.md) for the unified privacy architecture.

This creates a three-tier lifecycle for anonymous collections:

| Stage | Trigger | Effect |
|-------|---------|--------|
| **Ephemeral** (default) | Creation with `expires_at > 0` | Pruned by EndBlocker at TTL expiry |
| **Conviction-sustained** | Conviction score ≥ threshold at expiry | TTL extended; rolling renewal as long as community supports |
| **Permanent** | PROVISIONAL+ member calls `MsgMakeCollectionPermanent` | TTL cleared; deposits burned; permanently stored (optionally additionally `pinned` via `MsgPinCollection`) |

### 18.10. Anonymous Reactions (Upvote/Downvote)

> **Status: `MsgAnonymousReact` REMOVED.** Anonymous reactions now use x/shield's `MsgShieldedExec` wrapping the standard `MsgUpvoteContent` or `MsgDownvoteContent` (both domain 22). x/shield handles ZK proof verification, nullifier dedup (one anonymous reaction per member per target, either direction, via `(target_type << 56) | target_id`-scoped nullifiers), and module-paid gas.

Members can upvote or downvote any public collection or item without revealing their identity. This applies to **all** public collections — both anonymous and regular. The mechanism uses x/shield's unified privacy infrastructure.

**How it works:** The anonymous member submits a `MsgShieldedExec` to x/shield with the inner message set to `MsgUpvoteContent` or `MsgDownvoteContent`. x/shield verifies the ZK proof (Groth16/BN254, `PROOF_DOMAIN_TRUST_TREE`, `min_trust_level=1`), checks the nullifier (domain 22, scoped to `(target_type << 56) | target_id`), and dispatches the inner message to x/collect with the `creator` field set to the shield module account. x/collect's standard `MsgUpvoteContent` / `MsgDownvoteContent` handlers execute normally.

**Parity with public reactions:**

| Property | Public | Anonymous (via x/shield) |
|----------|--------|--------------------------|
| One vote per user per target | `ReactionDedup` keyed storage | x/shield nullifier (domain=22, scope=`(target_type << 56) \| target_id`) |
| Removable | No (public votes are also permanent) | No — nullifier is permanent |
| Rate limit | `max_upvotes_per_day` / `max_downvotes_per_day` | x/shield per-identity rate limiting |
| Downvote cost | 25 SPARK burned | None: `downvote_cost` is skipped for anonymous downvotes (it would come from the shield gas reserve, not the member); module-paid gas via x/shield |
| Voter identity | Stored in `ReactionDedup` | Hidden by ZK proof |
| Self-vote prevention | Owner/collaborator check | Not enforced (ZK proof hides identity; economic cost + nullifier uniqueness provide sufficient spam deterrence) |

### 18.11. Queries

> **Status: `AnonymousCollectionMeta` and `IsCollectNullifierUsed` queries REMOVED.** These have been replaced by x/shield queries:
> - Nullifier status: use x/shield's `QueryNullifierUsed` (centralized nullifier store)
> - Shielded operation registration: use x/shield's `QueryShieldedOps` to discover registered operations for x/collect

The `AnonymousCollections` query has been removed. Anonymous collections (where `owner = module_account_address`) can be found via `CollectionsByOwner` with the module account address. The `Collection` query returns the owner claim fields (`anon_owner_domain`, `anon_owner_scope`, `anon_owner_tag`, `anon_owner_sequence`) a client needs to recognize and manage its own anonymous collections (section 18.3). The `CollectionConviction` query remains (works for all collections).

### 18.12. Preservation and Pinning (strict separation)

Anonymous collections are ephemeral by default (TTL required). Two **separate**
curator actions apply to them (mirroring the x/blog and x/forum rework):

1. **`MsgMakeCollectionPermanent`** (§5.31) — the *lifecycle* action. Any active
   x/rep member at or above `make_permanent_min_trust_level` (default
   PROVISIONAL, lower than the pin threshold) clears the TTL and burns the held
   collection + item deposits, making the collection permanent. Gated by its
   own daily quota `max_make_permanent_per_day`, independent of pins. Removes
   the collection from the conviction-renewal cycle. This is the action that
   the pre-rework `MsgPinCollection` used to perform.
2. **`MsgPinCollection`** / **`MsgUnpinCollection`** (§5.29, §5.30) — the
   *display-only* marker. Pin sets `Collection.pinned = true` for featuring on
   curated lists; it does **not** touch the lifecycle and **rejects ephemeral
   targets** with `ErrCannotPinEphemeral`. A collection must therefore be made
   permanent first. Gated by `pin_min_trust_level` (default ESTABLISHED) and
   the shared `max_pins_per_day` counter (one counter across Pin and Unpin so a
   rotation can't bypass the cap). Unpin clears the marker.

**Rationale:** Separating preservation from featuring prevents conflating "this
is valuable enough to persist" (a lower-bar deposit commitment) with "feature
this on the pinned list" (a higher-trust curation signal). Combined with
conviction staking and conviction-based lifetime extension (§18.9), this yields
a layered quality filter: low-quality anonymous collections expire at TTL,
community-supported ones survive through conviction renewal, valuable ones are
preserved via `MsgMakeCollectionPermanent`, and the best are additionally
pinned for display. Making a conviction-sustained collection permanent removes
it from the renewal cycle entirely.

### 18.13. Deposits, Fees and Refunds

Anonymous collections carry **no SPARK deposits, fees or spam tax**. Every anonymous action is signed by the shield module account, whose balance is the communal gas reserve that pays module-paid gas for all anonymous users, not the anonymous member's money. Charging it would let any member drain the shared reserve by creating collections or adding items, and refunds would pay the shield account out of escrow other owners funded.

- **Create**: no `base_collection_deposit` and no `endorsement_creation_fee`; the collection records `deposit_amount = 0`, `deposit_burned = false`
- **Item adds** (`MsgAddItem` / `MsgAddItems` in ownership mode): no `per_item_deposit` and no `per_item_spam_tax`; `item_deposit_total` stays 0
- **Item removal** (owner `MsgRemoveItem`/`MsgRemoveItems`, sentinel hide expiry, upheld item hide): no refund — per-item refunds are capped at the `item_deposit_total` actually held, and anonymous collections are skipped outright
- **TTL expiry / owner deletion / sentinel deletion**: the refund is the tracked `deposit_amount + item_deposit_total`, which is 0
- **Made permanent** (`MsgMakeCollectionPermanent` §18.12, or auto-promotion): burns the tracked held deposits, i.e. nothing
- **Votes**: anonymous downvotes pay no `downvote_cost` (§18.2)

Anonymous volume is bounded by x/shield instead of by fees: its per-op rate-limit windows allow one anonymous collection per member per window, and item adds are bounded by x/shield's per-identity exec limit together with `max_items_per_collection`. Anonymous collections are TTL-only (`ErrAnonymousPermanent`), so unsupported ones self-clean.

### 18.14. Cross-Module Linking

Anonymous collections can reference content across modules via the existing `OnChainReference` item type:

```
OnChainReference { module: "blog",  entity_type: "post",   entity_id: "42" }
OnChainReference { module: "forum", entity_type: "thread",  entity_id: "17" }
OnChainReference { module: "collect", entity_type: "collection", entity_id: "5" }
```

**Use case flow** (fraud watchlist example):
1. Anonymous member creates a blog post with detailed evidence (x/blog anonymous post)
2. Anonymous member creates a collection with structured items (each item referencing a suspected fraudulent artwork)
3. Each item links to the blog post and/or a forum thread for discussion
4. Community members stake conviction on the collection (x/rep content staking)
5. High-conviction collections surface in ranked queries
6. If validated, a PROVISIONAL+ member makes the collection permanent (`MsgMakeCollectionPermanent`); an ESTABLISHED+ member may additionally pin it for display

The anonymous author can also add items over time as new evidence emerges, through ownership-mode shielded execs (section 18.3).

### 18.15. Parameters

> **Status: Partially removed.** Parameters related to per-module anonymous infrastructure have been removed or moved:
> - **Removed from x/collect**: `anonymous_posting_enabled`, `anonymous_min_trust_level`, `max_anonymous_collections_per_key`, `anon_subsidy_budget_per_epoch`, `anon_subsidy_max_per_action`, `anon_subsidy_relay_addresses` — these are now controlled by x/shield's params (shielded operation registration, rate limiting, funding)
> - **Retained in x/collect**: `pin_min_trust_level`, `conviction_renewal_threshold`, `conviction_renewal_period` — these control x/collect-specific behavior (pinning and conviction renewal)

Remaining parameters in `Params` and `CollectOperationalParams`:

| Parameter | Default | Gov/Ops | Description |
|-----------|---------|---------|-------------|
| `pin_min_trust_level` | `2` (ESTABLISHED) | Ops | Minimum trust level to pin / unpin collections |
| `max_pins_per_day` | `10` | Ops | Max pins per address per rolling 24h (shared Pin/Unpin counter) |
| `make_permanent_min_trust_level` | `1` (PROVISIONAL) | Ops | Minimum trust level to make a collection permanent (§5.31) |
| `max_make_permanent_per_day` | `5` | Ops | Max `MsgMakeCollectionPermanent` per address per UTC day |
| `conviction_renewal_threshold` | `0` (disabled) | Ops | Min conviction score to renew anonymous collections at TTL expiry (0 = disabled). See §18.9 and §10.1 |
| `conviction_renewal_period` | `432000` (~30 days) | Ops | Blocks to extend TTL by when conviction-renewed |

### 18.16. Events

> **Status: Partially removed.** Events for deleted messages (`anonymous_collection_created`, `anonymous_item_*`, `anonymous_collection_updated`, `anonymous_content_upvoted`, `anonymous_content_downvoted`) are no longer emitted by x/collect. x/shield emits its own `shielded_exec` event for each immediate anonymous operation (with a `nullifier_mode` attribute: `NULLIFIER_MODE_OWNERSHIP` for management ops). The standard x/collect events (`collection_created`, `item_added`, `content_upvoted`, etc.) are still emitted by the inner message handlers when dispatched via x/shield.

Remaining anonymous-specific events:

| Event | Attributes | Trigger |
|-------|------------|---------|
| `collect.collection.pinned` | `collection_id`, `pinned_by` | MsgPinCollection (display marker set) |
| `collect.collection.unpinned` | `collection_id`, `unpinned_by` | MsgUnpinCollection |
| `collect.collection.upgraded` | `collection_id`, `owner`, `by`, `via=make_permanent`, `deposit_burned` | MsgMakeCollectionPermanent |
| `collection_conviction_sustained` | `id`, `conviction_score`, `new_expires_at` | EndBlocker: first entry into conviction-sustained state |
| `collection_renewed` | `id`, `conviction_score`, `new_expires_at` | EndBlocker: subsequent conviction renewal |

### 18.17. Error Codes

> **Status: Partially removed.** Error codes related to per-module ZK verification, nullifiers, management keys, and nonces (1200-1212) have been removed from x/collect. These error conditions are now handled by x/shield. Remaining errors relate to pinning, collection-level constraints and anonymous ownership. Ownership-proof failures themselves (tag mismatch, unresolvable owner, batch mode) are x/shield errors (`ErrOwnershipMismatch`, `ErrNotOwnable`, `ErrOwnershipBatchMode`).

| Error | Code | Status | Description |
|-------|------|--------|-------------|
| `ErrAnonymousPostingUnavailable` | 1200 | REMOVED | Now handled by x/shield |
| `ErrAnonymousPostingDisabled` | 1201 | REMOVED | Now handled by x/shield params |
| `ErrInsufficientAnonTrustLevel` | 1202 | REMOVED | Now handled by x/shield shielded op registration (`min_trust_level`) |
| `ErrStaleMerkleRoot` | 1203 | REMOVED | Now handled by x/shield |
| `ErrNullifierUsed` | 1204 | REMOVED | Now handled by x/shield centralized nullifier store |
| `ErrInvalidZKProof` | 1205 | REMOVED | Now handled by x/shield |
| `ErrAnonymousRequiresTTL` | 1206 | REMOVED | Replaced by `ErrAnonymousPermanent` (1267), enforced in `CreateCollection` |
| `ErrInvalidManagementKey` | 1207 | REMOVED | Management key pattern eliminated |
| `ErrInvalidManagementSignature` | 1208 | REMOVED | Management key pattern eliminated |
| `ErrInvalidNonce` | 1209 | REMOVED | Replay protection handled by x/shield nullifiers |
| `ErrNotAnonymousCollection` | 1210 | REMOVED | No per-module anonymous metadata |
| `ErrMaxAnonymousCollections` | 1211 | REMOVED | Rate limiting handled by x/shield |
| `ErrAnonymousCannotBePrivate` | 1212 | REMOVED | Replaced by `ErrAnonymousMustBePublic` (1266), enforced in `CreateCollection` |
| `ErrCannotPinActive` | 1214 | Legacy | Retained for proto codec compat; Pin no longer rejects permanent targets |
| `ErrPinTrustLevelTooLow` | 1215 | Retained | Caller below `pin_min_trust_level` (Pin/Unpin) |
| `ErrCannotPinEphemeral` | 1216 | New | Target is ephemeral; make it permanent first |
| `ErrCollectionNotPinned` | 1217 | New | Target is not pinned (cannot unpin) |
| `ErrMakePermanentTrustLevelTooLow` | 1218 | New | Caller below `make_permanent_min_trust_level` |
| `ErrCollectionAlreadyPinned` | 1219 | New | Target is already pinned |
| `ErrAnonymousMustBePublic` | 1266 | New | Anonymous create is not `PUBLIC` or is encrypted |
| `ErrAnonymousPermanent` | 1267 | New | Anonymous create has `expires_at = 0` |
| `ErrAnonymousAuthorBond` | 1268 | New | Anonymous create carries a positive `author_bond` |
| `ErrAnonymousNoOwnerClaim` | 1269 | New | Anonymous create ran without an x/shield exec nullifier in context, or an ownership-mode op targets a collection with no anonymous owner claim |
| `ErrAnonymousFixedField` | 1270 | New | Anonymous owner tried to change `expires_at` or disable community feedback |

### 18.18. Access Control

| Operation | Who Can Execute |
|-----------|-----------------|
| Create anonymous collection | Via `MsgShieldedExec` wrapping `MsgCreateCollection`; x/shield verifies ZK proof (domain 21, `min_trust_level=1`) |
| Manage anonymous collection (add/remove/update/reorder items, update metadata) | **Only the anonymous creator**, via ownership-mode `MsgShieldedExec` wrapping the inner message; the proof must reproduce `anon_owner_tag` and bind `anon_owner_sequence` (section 18.3). `expires_at` and community feedback cannot be changed |
| Make anonymous collection permanent | Active x/rep member at `make_permanent_min_trust_level`+ (`MsgMakeCollectionPermanent`) |
| Pin / unpin anonymous collection (display marker; collection must already be permanent) | Active x/rep member at `pin_min_trust_level`+ |
| Flag anonymous collection | Any x/rep member (same as regular collections) |
| Hide anonymous collection | Active x/forum sentinel (same as regular collections) |
| Appeal hide on anonymous collection | **Nobody** — owner is module account (cannot sign). Anonymous collections rely on TTL expiry or sentinel discretion |
| Upvote/downvote anonymous collection | Any x/rep member (regular), or via `MsgShieldedExec` wrapping `MsgUpvoteContent`/`MsgDownvoteContent` (anonymous, shared domain 22) |
| Rate anonymous collection (curator) | Active curator (same as regular collections) |
| Stake conviction on anonymous collection | Any active x/rep member (via x/rep content staking). The author exclusion sees only the shield account, so it does not exclude the anonymous creator's identified account (section 18.9) |
| Delete anonymous collection | The anonymous creator via ownership-mode `MsgShieldedExec` wrapping `MsgDeleteCollection` (not while HIDDEN; no deposits are held, so nothing is refunded); otherwise it expires via TTL or is deleted by sentinel moderation |
| Add collaborators to anonymous collection | **Nobody** - collaborator messages are not shield-compatible |

**Appeal limitation:** Since the collection owner is the module account (set by x/shield during shielded execution), no one can sign an `MsgAppealHide` on behalf of an anonymous collection (`MsgAppealHide` is not shield-compatible, so ownership mode does not reach it). A HIDDEN anonymous collection also cannot be deleted by its creator (`ErrCannotDeleteHidden`). If a sentinel hides an anonymous collection unfairly, the community's recourse is: (1) flag the sentinel for abuse via x/forum sentinel accountability mechanisms, (2) re-create the collection anonymously after the hide expires, or (3) raise the issue through governance. This tradeoff is inherent to anonymity — accountability and anonymity are in tension, and sentinel moderation provides the safety net.

### 18.19. Security Considerations

> **Note:** Many security concerns previously handled per-module (ZK proof verification, nullifier uniqueness, management key security, relay correlation) are now handled centrally by x/shield. The considerations below reflect the current architecture.

#### 18.19.1. Anonymity Set

The anonymity set for anonymous collection creation is all active members at or above the proven trust level. x/shield registers x/collect's ops at `min_trust_level=0`, so the set is every active member; only an action whose target asks for more (a curator or sponsor gate) proves a higher level. x/shield governance can adjust the minimum trust level per registered operation if the anonymity set is too small or quality guarantees need tightening.

#### 18.19.2. Execution Mode Privacy

x/shield offers two execution modes: **Immediate** (lower latency, inner message content visible on-chain) and **Encrypted Batch** (maximum privacy via TLE + batching, inner message content hidden until epoch decryption). For sensitive anonymous collections (e.g., fraud watchlists), encrypted batch mode prevents observers from correlating submission timing with content. See `docs/x-shield-spec.md` for details. Encrypted batch applies to creation (and anonymous votes) only: the ownership-mode management ops are `IMMEDIATE_ONLY`, so later curation of an anonymous collection is visible with its timing.

#### 18.19.3. Ownership Proofs

- **Owner isolation**: every anonymous collection is owned by the same shield address, so ownership hinges on the tag: `isCollectionOwner` grants the shield address owner rights only when the exec's proven `GetOwnershipTag(ctx)` equals the collection's `anon_owner_tag`. Consume-mode anonymous execs carry no ownership tag and get no owner rights on any collection.
- **Replay and malleability**: the ownership proof binds the exact inner message and `anon_owner_sequence`; the sequence advances after each accepted op (and in CheckTx state, which drops rewrapped mempool copies). A re-randomized Groth16 proof has the same public inputs, so it can only run the owner's own pending op once.
- **Batch mode excluded**: management ops are `IMMEDIATE_ONLY`; their content and timing are visible like any immediate exec.
- **Linkability**: management ops on one collection are linkable to each other and to its creation (same tag). Nullifiers are domain-separated, so the tag does not link to the member's other anonymous activity.
- **Key rotation / membership loss**: rotating the ZK key or losing membership/trust makes the tag unprovable and ends management (section 18.3); the collection still expires on its TTL. Ownership transfer is a planned follow-up.

#### 18.19.4. Conviction Gaming

The anonymous creator **can** stake conviction on their own collection from an identified account: x/rep's author exclusion sees only the shield module account as author (section 18.9). This also exposes the staker as a likely interested party. Sybil conviction staking costs `min_stake_duration_seconds` of locked DREAM per fake identity, making it expensive.

#### 18.19.5. Fraud Accusation Abuse

Anonymous fraud watchlists can themselves be weaponized (false accusations to damage rivals). Mitigations:
- Conviction staking requires economic commitment — false accusations don't attract genuine community conviction
- Sentinel moderation can hide defamatory collections
- Ephemeral TTL ensures false watchlists expire naturally without community support (pinning)
- ESTABLISHED+ trust level requirement raises the Sybil cost for creating malicious watchlists

### 18.20. Module-Paid Gas (via x/shield)

> **Status: Per-module subsidy REMOVED.** The per-module anonymous posting subsidy (`anon_subsidy_budget_per_epoch`, `anon_subsidy_max_per_action`, `anon_subsidy_relay_addresses`) has been removed from x/collect. Gas subsidies for anonymous operations are now handled centrally by x/shield's module-paid gas system.

x/shield's module account pays transaction fees for all `MsgShieldedExec` operations, funded automatically from the community pool via BeginBlocker with a governance-controlled epoch cap (`max_funding_per_epoch`). The submitter of a shielded execution needs zero balance. Per-identity rate limiting in x/shield prevents gas abuse. See `docs/x-shield-spec.md` for details.

### 18.21. CLI Commands

> **Status: Partially removed.** CLI commands for `create-anonymous-collection`, `manage-anonymous-collection`, `anonymous-react`, and queries `anonymous-collection-meta` and `is-collect-nullifier-used` have been removed. Anonymous operations are now submitted via x/shield CLI.

```bash
# Anonymous collection creation (via x/shield)
sparkdreamd tx shield shielded-exec \
  --inner-msg '{"@type":"/sparkdream.collect.v1.MsgCreateCollection","creator":"","type":1,"visibility":1,"name":"Fraud Watchlist","description":"Suspected fraudulent art","tags":["fraud","watchlist"],"expires_at":432000}' \
  --proof <base64-proof> --nullifier <hex> --merkle-root <hex> \
  --from relay1

# Make anonymous collection permanent, then optionally pin it (member actions — remain in x/collect)
sparkdreamd tx collect make-collection-permanent 42 --from alice
sparkdreamd tx collect pin-collection 42 --from alice
sparkdreamd tx collect unpin-collection 42 --from alice

# Queries (remaining in x/collect)
sparkdreamd query collect collection-conviction 42

# Nullifier queries (now via x/shield)
sparkdreamd query shield nullifier-used --domain 21 --scope 12345 --nullifier <hex>
```

### 18.22. Genesis State Additions

> **Status: REMOVED.** The `anonymous_collection_metas`, `anon_nullifiers`, and `anon_collection_nonces` genesis fields have been removed from x/collect's `GenesisState`. Nullifier state is now part of x/shield's genesis. No anonymous-specific genesis fields remain in x/collect.

### 18.23. Keeper Interface Additions

> **Status: Partially removed.** The `CreateAnonymousCollection`, `ManageAnonymousCollection`, `GetAnonymousCollectionMeta`, `IsCollectNullifierUsed`, and `SetCollectNullifierUsed` methods have been removed from x/collect's keeper. Anonymous operations are dispatched by x/shield to x/collect's standard message handlers.

Keeper additions:

```go
// Pinning / preservation (msgServer methods)
PinCollection(ctx context.Context, msg *MsgPinCollection) (*MsgPinCollectionResponse, error)
UnpinCollection(ctx context.Context, msg *MsgUnpinCollection) (*MsgUnpinCollectionResponse, error)
MakeCollectionPermanent(ctx context.Context, msg *MsgMakeCollectionPermanent) (*MsgMakeCollectionPermanentResponse, error)

// Membership-driven promotion queue (EndBlocker §10.0)
EnqueueMemberForPromotion(ctx context.Context, addr string) error

// ShieldAware interface (see x/collect/keeper/shield_aware.go)
IsShieldCompatible(ctx context.Context, msg sdk.Msg) bool

// ShieldOwnershipResolver (x/shield ownership mode, section 18.3)
ResolveOwnership(ctx context.Context, msg sdk.Msg) (shieldtypes.OwnershipClaim, error)
AdvanceOwnership(ctx context.Context, msg sdk.Msg) error

// Owner check used by HasWriteAccess, IsOwnerOrAdmin, UpdateCollection, DeleteCollection
isCollectionOwner(ctx context.Context, coll types.Collection, address string) bool
```

The `IsShieldCompatible` method implements x/shield's `ShieldAware` interface, returning `true` for `MsgCreateCollection`, `MsgUpvoteContent`, and `MsgDownvoteContent` (consume mode) and for the management messages `MsgUpdateCollection`, `MsgDeleteCollection`, `MsgAddItem`, `MsgAddItems`, `MsgUpdateItem`, `MsgRemoveItem`, `MsgRemoveItems`, `MsgReorderItem` (ownership mode) - the messages that support anonymous execution via `MsgShieldedExec`.

### 18.24. Dependencies

> **Status: Updated.** x/vote has been eliminated. x/common anonymous helpers are no longer used by x/collect (nullifiers are centralized in x/shield).

New dependencies for anonymous functionality (in addition to existing §2):

| Module | Purpose |
|--------|---------|
| `x/shield` | Unified privacy layer: handles `MsgShieldedExec` dispatch, ZK proof verification, nullifier management, module-paid gas. x/collect implements x/shield's `ShieldAware` interface |
| `x/rep` | `GetMemberTrustTreeRoot()`, `GetPreviousMemberTrustTreeRoot()` for trust tree roots (used by x/shield for proof validation); content conviction staking queries (author bonds are rejected on anonymous creates) |

x/shield is a **leaf dependency** (depends on x/rep, x/distribution, bank, auth; no keeper depends on x/shield). x/collect imports only `x/shield/types` (context accessors `ProvenTrustLevel`, `GetExecNullifier`, `GetOwnershipTag`, and the `OwnershipClaim` type); there is no keeper dependency - x/shield calls x/collect through the `ShieldAware` / `ShieldOwnershipResolver` interfaces at runtime.

---

## 19. File References

- Proto definitions: `proto/sparkdream/collect/v1/`
- Module code: `x/collect/`
- Keeper: `x/collect/keeper/`
- Types: `x/collect/types/`
- Integration tests: `test/collect/`
