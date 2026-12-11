# Technical Specification: `x/artifact` (NFTs)

Status: **implemented** in [x/artifact](../x/artifact/) (unit, simulation and e2e coverage in `x/artifact/...` and [test/artifact/](../test/artifact/)).

## 1. Abstract

The `x/artifact` module lets accounts on Spark Dream mint, hold, transfer, trade and burn non-fungible tokens (NFTs). An NFT is a unique, ownable on-chain record, `<class_id>/<token_id>`, that points at media and carries a small amount of on-chain metadata. A **class** groups tokens issued under one set of rules: who may mint, how many can exist, whether tokens can change hands, and whether metadata can still change.

Uses on this chain:

- **Art and media editions.** A member issues numbered or open editions of their own CC0 work. Collectors support the artist through primary sales and royalties on resale.
- **Credentials and badges.** A council issues non-transferable ("soulbound") tokens: event attendance, completed initiatives, committee service.
- **Provenance and patronage.** A token is a public, transferable record that "this address supported this work first", independent of any copyright.
- **Collection items.** `x/collect` can reference a local NFT and show its live owner instead of an unverified external pointer.
- **Game items, tickets and editions.** Semi-fungible editions hold N identical units as balances; items can be crafted from other items, rented out, and nested (a character holding its equipment).
- **Impact certificates.** Share-divisible records of completed work (optionally an x/rep initiative) that retroactive funders reward in SPARK.
- **On-chain images.** A member inscribes a small PNG or JPEG on chain, and a class, token or edition names it instead of an off-chain file (§3.17), so an avatar or a piece of pixel art needs no host.
- **Shared assets.** Harberger classes keep tokens in circulation: the holder names a price, anyone may buy at it, and the holder pays a tax on it to the community pool.

### 1.1. Design Goals

1. **Minimal, auditable core.** Mint, transfer and burn are small and hard to get wrong. Trading and royalties are separate layers on top of that core.
2. **Holders' property is protected from issuers.** Every power an issuer keeps over issued tokens (editing metadata, revoking, minting more) is visible on the class, fixed or reducible only, and never extensible after the fact.
3. **No blanket approvals.** There is no "operator for all my tokens" approval, the primitive behind most NFT wallet drains elsewhere. Delegation goes through `x/session` (scoped, expiring, revocable, one registry), and the value-moving messages stay outside its ceiling.
4. **Spam costs the spammer.** Every live token is backed by a SPARK storage deposit, refunded to whoever burns it. Unsolicited tokens from unaccountable senders wait in a capped inbox, and each inbox item burns a small non-refundable fee.
5. **Consistent with the chain's commitments.** CC0 content, SPARK-only pricing (DREAM is never tradeable), no oracles, no cross-chain tokens.

### 1.2. Non-Goals (v1)

- **No IBC transfer of NFTs** (no ICS-721). Federation's sovereignty rule is "no cross-chain tokens" ([x-federation-spec.md](x-federation-spec.md)). See §16.
- **No licensing layer.** Owning a token grants no copyright or usage rights. Everything on the chain is CC0 ([content-license.md](content-license.md)), and the referenced media must be too (§7.10).
- **No smart-contract or transfer hooks.** Classes run no code on transfer.
- **No fractionalization, NFT-collateralized lending or token-bound accounts.** A token never holds fungible value beyond its own storage deposit. Renting out usage rights (§7.22) and holding other tokens (§7.23) are separate matters: neither puts fungible value inside a token. Editions (§7.20) are distinct token ids of identical units, not fractions of one token.
- **No anonymous ownership via x/shield.** Addresses are already pseudonymous, and shielded custody would need a note-based design of its own (§16).
- **No approval primitive and no on-chain moderation.** Delegation goes through x/session only (§7.13); nothing hides or deletes a class, token, edition or inscription (§7.11).

### 1.3. Clean-Room Provenance

This module is a **clean-room implementation**, the same posture as `x/session` and the speculative `x/dex`. This specification was written from first principles, from Spark Dream's own module conventions, and from the general concept of a non-fungible token as public standards documents describe it. Implementers:

- **MUST NOT** read, copy, port or translate source code from the Cosmos SDK `x/nft` module, IRISnet `nft`, CosmWasm `cw721`/`cw-nfts`, Stargaze, OmniFlix, or any EVM NFT or marketplace contract (ERC-721 reference implementations, OpenZeppelin, Seaport and similar), whatever their license.
- **MAY** use this document, Spark Dream's own modules (`x/collect`, `x/name` and `x/session` for conventions), and Cosmos SDK *framework* APIs the chain already depends on (`collections`, `bank`, `auth`, `msgservice`).
- The Cosmos SDK `x/nft` module **is not and must not be** wired into the app (it is absent from `go.mod` and `app_config.go`). To rule out any store-key or name collision with it, this module is named `artifact` (Ignite reserves `nft` and every `nft*` prefix): module name and store key `artifact`, proto package `sparkdream.artifact.v1`, CLI `sparkdreamd tx|query artifact ...`. "Artifact" is Spark Dream's name for an NFT.
- The implementing PR states in its description that it was written from this spec without consulting the sources listed above.

---

## 2. Dependencies

| Module | Usage |
|--------|-------|
| `x/auth` | Address codec, module account (`artifact`, `Burner` permission only, for fee burns) |
| `x/bank` | Storage deposits (escrow + refund), creation/inbox fee burns, sale settlement, blocked-address check |
| `x/identity` | `BondDenom(ctx)` (the only accepted denom for prices, fees and deposits) and `DreamDenom(ctx)` (explicitly rejected) |
| `x/rep` | Membership and trust-level gates; `GetInitiative` for impact certificates; the member-migration alias contract |
| `x/commons` | Operational-params authority; council-body policy check (trusted senders, council-owned classes) |
| `x/distribution` | Sale fee routed to the community pool with `FundCommunityPool`, where x/split distributes it. Wired through a distribution adapter (§11.5) |
| `x/common` (package) | `MediaFlag` bits, `ContainsDataURI`, content-license constants |

**Dependents:** `x/collect`, optionally (§11.4). Nothing else depends on `x/artifact`. Cross-module keepers are late-wired in `app.go`, never added as optional depinject inputs (CLAUDE.md, depinject cycles).

---

## 3. State Objects

All amounts are `cosmossdk.io/math.Int` in the bond denom's base unit (`uspark` on the main network). User-facing windows (mint windows, listings, inbox expiry, class handover) use **block time in unix seconds**.

### 3.1. Class

```protobuf
message Class {
  uint64 id = 1;                         // Auto-assigned, monotonically increasing, never reused
  string owner = 2;                      // Current class owner (account or group policy address)
  string creator = 3;                    // Original creator; immutable
  string name = 4;                       // ≤ max_name_length; NOT unique
  string symbol = 5;                     // ≤ max_symbol_length; [A-Z0-9]; NOT unique
  string description = 6;                // ≤ max_description_length
  string uri = 7;                        // Class metadata / cover media (§7.9); optional
  string uri_hash = 8;                   // Optional lowercase hex SHA-256 of the bytes at uri
  string token_uri_base = 9;             // Optional; clients resolve token_uri_base + token_id when a token has no uri
  ClassFlags flags = 10;                 // Immutable after creation (§3.2)
  bool metadata_frozen = 11;             // One-way: false → true
  uint64 max_supply = 12;                // 0 = unlimited; may only be lowered, or set from 0 to N (§7.4)
  bool minting_closed = 13;              // One-way: false → true
  uint64 next_token_id = 14;             // Next id to assign; starts at 1
  uint64 supply = 15;                    // Live tokens
  uint64 reserved_supply = 16;           // Pending mints (§3.7)
  uint64 burned = 17;                    // Lifetime burned + revoked count
  repeated string minters = 18;          // ≤ max_minters_per_class; owner is implicitly a minter; stored inline
  MintPolicy mint_policy = 19;           // Public mint configuration (§3.3)
  string payout_address = 20;            // Receives public-mint proceeds; defaults to creator
  uint32 royalty_bps = 21;               // ≤ max_royalty_bps; may only be lowered (§7.8)
  repeated RoyaltyShare royalty_recipients = 22; // How the royalty divides; weights sum to 10000; defaults to the creator alone
  uint32 media_flags = 24;               // sparkdream.common.v1.MediaFlag bits (§7.9)
  uint32 media_rules_version = 25;
  int64 created_at = 26;
  int64 updated_at = 27;
}
```

**Supply accounting.** Three counters cover every token that exists or might: `supply` (live), `burned` (gone) and `reserved_supply` (pending acceptance). The cap counts tokens **ever issued**:

```
issued = supply + burned + reserved_supply
mint allowed iff max_supply == 0 || issued + n ≤ max_supply
```

Burning frees no capacity, so an edition of 100 stays an edition of 100. A rejected or expired pending mint *does* free its slot (`reserved_supply--` without `burned++`), since that token never existed.

**Ids are identifiers, not edition numbers.** A rejected pending mint consumes its id permanently (ids are never reused, so an indexer never sees one id name two different tokens). A capped class can therefore have token `#105` in an edition of 100. Clients that show "N of M" use mint order, not the id.

### 3.2. ClassFlags

Set at creation and **immutable for the life of the class**. Clients show them prominently, because they define what the issuer can still do to holders.

```protobuf
message ClassFlags {
  bool transferable = 1;                       // false = soulbound: no transfer, listing or pending transfer
  BurnAuthorization burn_authorization = 2;    // Who may burn tokens; ISSUER and HOLDER_OR_ISSUER require transferable == false
  bool token_metadata_mutable = 3;             // true = class owner may edit token metadata until frozen; false = fixed at mint
}

enum BurnAuthorization {
  BURN_AUTHORIZATION_HOLDER = 0;               // Holder only (MsgBurn). The default
  BURN_AUTHORIZATION_ISSUER = 1;               // Class owner only (MsgRevoke); the holder cannot burn
  BURN_AUTHORIZATION_HOLDER_OR_ISSUER = 2;     // Either one, alone
  BURN_AUTHORIZATION_NEITHER = 3;              // Nobody: the token is permanent (§7.26)
}

message RoyaltyShare {
  string address = 1;                          // Recipient rule applies (§5)
  uint32 weight_bps = 2;                       // Share of the royalty; a class's weights sum to 10000
}
```

The zero value of `burn_authorization` is holder-only, so a class that sets nothing behaves as a plain holder-burnable class. Under `NEITHER` nobody may burn, so nobody could ever reclaim a deposit: the deposit is charged as a non-refundable fee instead, and a `NEITHER` token reaches nobody without their acceptance (§7.26).

**Invariant:** an issuer who can burn (`ISSUER` or `HOLDER_OR_ISSUER`) implies `!transferable`. An issuer-burnable, transferable token would let an issuer sell a token and then destroy it in the buyer's hands. Revocation exists only for credentials, which are never sold.

**Consent for unburnable tokens.** Under `ISSUER` and `NEITHER` the holder cannot get rid of the token, so nobody may be given one without accepting it: every `MsgMint` of such a class to another address goes to the recipient's inbox, whatever their receive policy and whoever the minter is, council bodies included (§7.6). A `NEITHER` class may be transferable, and its transfers wait in the inbox the same way.

### 3.3. MintPolicy

Controls **public minting** (`MsgPublicMint`). Minting by the owner and listed minters (`MsgMint`) ignores this policy.

```protobuf
message MintPolicy {
  bool public_mint_enabled = 1;
  cosmos.base.v1beta1.Coin price = 2;     // Per token; denom MUST be bond_denom; amount may be 0
  int64 start_time = 3;                   // 0 = immediately
  int64 end_time = 4;                     // 0 = no end; must be > start_time when both set
  uint32 per_address_limit = 5;           // 0 = unlimited; counted per (class, address) for the class's life
}
```

`per_address_limit` only limits casual over-minting, since anyone can create new addresses. Classes that need sybil resistance should use minter-only issuance.

### 3.4. Token

```protobuf
message Token {
  uint64 class_id = 1;
  uint64 id = 2;                          // Assigned from Class.next_token_id
  string owner = 3;
  string minter = 4;                      // Address that signed the mint; immutable
  TokenMetadata metadata = 5;
  bool metadata_frozen = 6;               // One-way. Always true when the class has token_metadata_mutable == false
  TokenLock lock = 7;                     // NONE | LISTED | PENDING_TRANSFER (§7.2)
  uint64 listing_seq = 8;                 // Monotonic per token; bumped on every MsgList / MsgUpdateListing (§7.7)
  string deposit = 9;                     // math.Int in the bond denom; held in the module account; refunded on burn/revoke
  uint32 media_flags = 11;
  uint32 media_rules_version = 12;
  int64 minted_at = 13;
}

message TokenMetadata {
  string name = 1;                        // Optional; ≤ max_name_length
  string description = 2;                 // Optional; ≤ max_description_length
  string uri = 3;                         // Optional media / metadata URI (§7.9)
  string uri_hash = 4;                    // Optional lowercase hex SHA-256
  repeated Attribute attributes = 5;      // ≤ max_attributes
}

message Attribute {
  string key = 1;    // [a-z0-9_]{1,max_attribute_key_length}; unique within the token
  string value = 2;  // ≤ max_attribute_value_length
}

message TokenRef {
  uint64 class_id = 1;
  uint64 token_id = 2;
}

enum TokenLock {                          // One exclusive lock at a time; future locks are appended (§16.2)
  TOKEN_LOCK_NONE = 0;
  TOKEN_LOCK_LISTED = 1;
  TOKEN_LOCK_PENDING_TRANSFER = 2;
}
```

`Class` tag 23 and `Token` tag 10 held a moderation status. They are reserved and never reused (§7.11).

**Metadata hash.** `metadata_hash(m) = SHA-256(deterministic proto encoding of TokenMetadata m)`, lowercase hex. Queries return it with every token and pending mint. `MsgAcceptIncoming` and `MsgBuy` can pin it (§12.2).

The deposit is recorded **per token** at mint, so a later change to `token_deposit` never changes what an existing token refunds. The module account always holds at least the sum of recorded deposits (§13).

### 3.5. ReceivePolicy

```protobuf
enum ReceivePolicy {
  RECEIVE_POLICY_UNSPECIFIED = 0;  // Use params.default_receive_policy
  RECEIVE_POLICY_OPEN = 1;         // Accept every incoming token immediately
  RECEIVE_POLICY_MEMBERS = 2;      // Accept immediately from trusted senders (§7.6); others go to the inbox
  RECEIVE_POLICY_INBOX = 3;        // Every incoming token goes to the inbox
}
```

Stored per address only when set. A missing entry means `params.default_receive_policy`.

### 3.6. PendingTransfer

An existing token on its way to a recipient who has not yet accepted it. The token stays owned by the sender with `lock = PENDING_TRANSFER` until it resolves.

```protobuf
message PendingTransfer {
  uint64 class_id = 1;
  uint64 token_id = 2;
  string from = 3;
  string to = 4;
  int64 created_at = 5;
  int64 expires_at = 6;      // created_at + pending_ttl
}
```

### 3.7. PendingMint

A mint to a recipient whose policy sends it to the inbox. The token id is reserved and the deposit escrowed, but no `Token` exists until the recipient accepts. A soulbound token is therefore never owned by anyone except its final holder.

```protobuf
message PendingMint {
  uint64 class_id = 1;
  uint64 token_id = 2;                    // Reserved id
  string minter = 3;                      // Signer and deposit payer
  string to = 4;
  TokenMetadata metadata = 5;
  string deposit = 6;                     // math.Int in the bond denom
  int64 created_at = 7;
  int64 expires_at = 8;
  // ... schedule = 9, unrevealed = 10
  string deposit_payer = 11;              // Set when a session key minted: carried to Token.deposit_payer (§7.13)
}

enum InboxKind {
  INBOX_KIND_UNSPECIFIED = 0;
  INBOX_KIND_TRANSFER = 1;
  INBOX_KIND_MINT = 2;
}
```

**Inbox origin.** Inbox caps are keyed by *origin*, not by signer. For a transfer the origin is the sender's address. For a mint it is the class (`"class/<id>"`), so a class owner cannot get past the per-pair cap by rotating minters.

### 3.8. Listing

A fixed-price offer to sell. **No funds or tokens are escrowed.** The token stays with the seller, locked, and settlement is atomic in `MsgBuy`.

```protobuf
message Listing {
  uint64 class_id = 1;
  uint64 token_id = 2;
  string seller = 3;
  cosmos.base.v1beta1.Coin price = 4;     // denom MUST be bond_denom; amount > 0
  int64 created_at = 5;
  int64 expires_at = 6;                   // ≤ now + max_listing_duration
  uint64 nonce = 7;                       // = Token.listing_seq at the last list/update; MsgBuy must match it
}
```

### 3.9. PendingClassOwner

```protobuf
message PendingClassOwner {
  uint64 class_id = 1;
  string proposed_owner = 2;
  int64 expires_at = 3;                   // proposed_at + pending_ttl
}
```

### 3.10. Retired: moderation records

`x/artifact` has no moderation (§7.11). `HideRecord`, `HideTargetKind` (`CLASS`, `TOKEN`, `EDITION`) and `HideOutcome` are still defined in `types.proto`, for two uses only: the retired messages of §5.5, which must still decode from block history, and the x/artifact v2 migration, which reads the old hide records once and deletes them. No state holds a `HideRecord` after that migration, no query returns one, and genesis does not carry them. The `ContentStatus` enum is deleted.

### 3.11. Params

Governance-controlled. `MsgUpdateParams` validates the whole set, including the hard bounds in §3.13.

```protobuf
message Params {
  // --- Gates (GOVERNANCE) ---
  rep.v1.TrustLevel min_trust_level_create_class = 1;  // default PROVISIONAL
  uint32 max_classes_per_creator = 2;                  // Live classes created by the address; default 50
  ReceivePolicy default_receive_policy = 3;            // default MEMBERS; must not be UNSPECIFIED

  // --- Size limits (GOVERNANCE) ---
  uint32 max_name_length = 4;                          // default 128
  uint32 max_symbol_length = 5;                        // default 16
  uint32 max_description_length = 6;                   // default 2048
  uint32 max_uri_length = 7;                           // default 512
  uint32 max_attributes = 8;                           // default 16
  uint32 max_attribute_key_length = 9;                 // default 64
  uint32 max_attribute_value_length = 10;              // default 256
  uint32 max_minters_per_class = 11;                   // default 10
  uint32 max_batch_size = 12;                          // Entries per mint/transfer/accept/reject/burn; default 50
  repeated string allowed_uri_schemes = 13;            // default ["ipfs", "ar", "https"]

  // --- Market bounds (GOVERNANCE) ---
  uint32 max_royalty_bps = 14;                         // default 1000 (10%)
  uint32 sale_fee_bps = 15;                            // default 100 (1%); to community pool

  // --- Operational (also in ArtifactOperationalParams) ---
  string class_creation_fee = 16;                      // SPARK, burned; default 10 SPARK
  string token_deposit = 17;                           // SPARK, held per token; default 0.1 SPARK
  string inbox_fee = 18;                               // SPARK, burned per inbox item created; default 0.02 SPARK
  int64 pending_ttl = 19;                              // Seconds; default 7 days
  int64 max_listing_duration = 20;                     // Seconds; default 90 days
  uint32 max_pending_per_pair = 21;                    // Open inbox items per (origin, recipient); default 5
  uint32 max_inbox_per_recipient = 22;                 // Open inbox items per recipient; default 100
  uint32 max_expirations_per_block = 23;               // EndBlocker cap per pass; default 200
  bool market_enabled = 24;                            // Circuit breaker for MsgList/MsgUpdateListing/MsgBuy; default true
  bool public_mint_enabled = 25;                       // Circuit breaker for MsgPublicMint; default true
}
```

Tags 26–29 held the four moderation params. They are reserved and never reused; later params start at 30 (§3.14–§3.17).

### 3.12. ArtifactOperationalParams

Fields 16–25 of `Params` in the same order (tags 1–10), plus `renderers_enabled` (15), `inscription_fee_per_byte` (16) and `inscriptions_enabled` (17). Tags 11–14 held the moderation params and are reserved. They are applied by `MsgUpdateOperationalParams`, which **replaces all of them at once**, so clients must send every field (see the `OperationalParams` full-replacement convention in other modules). Gates, size limits, URI schemes and market bounds stay governance-only.

### 3.13. Hard Bounds

Compiled constants, checked by both `Params.Validate()` and `ArtifactOperationalParams.Validate()`. Neither governance nor the Operations Committee can set values outside them; only a chain upgrade can change them. The ops authority includes individual committee members (§5.6), so these bounds are the real safety net for the operational fields.

| Field | Min | Max |
|-------|-----|-----|
| `max_royalty_bps` | 0 | 2500 |
| `sale_fee_bps` | 0 | 1000 |
| `class_creation_fee` | 1 SPARK | 10,000 SPARK |
| `token_deposit` | 0.01 SPARK | 100 SPARK |
| `inbox_fee` | 0.001 SPARK | 10 SPARK |
| `pending_ttl` | 1 day | 30 days |
| `max_listing_duration` | 1 day | 365 days |
| `max_pending_per_pair` | 1 | 50 |
| `max_inbox_per_recipient` | 10 | 1000 |
| `max_expirations_per_block` | 10 | 1000 |
| `max_batch_size` | 1 | 100 |

`max_royalty_bps + sale_fee_bps ≤ 10000` holds by construction. `allowed_uri_schemes` must be non-empty and must never contain `data`, `javascript`, `file`, `blob` or `http`.

---

### 3.14. Wave 1 and 2 Policies

Shipped from the §16.2 build order: attendance issuance, mutual attestations, expiring and redeemable tokens, locked royalty splits (wave 1); price curves, blind and generative mints, metadata schedules, renderers and multi-asset tokens (wave 2). Every new field's zero value means "exactly as before", so a class that sets nothing behaves as a v1 class.

```protobuf
message ClassFlags {                      // additions; fixed at creation
  bool mutual = 4;                        // Every mint waits for the recipient's acceptance; either party may burn.
                                          // Requires burn_authorization == HOLDER_OR_ISSUER (hence soulbound)
  bool redeemable = 5;                    // The class owner or a listed minter may MsgRedeem
  bool redeemed_transferable = 6;         // Redeemed tokens keep trading as souvenirs; requires redeemable && transferable
}

message ExpiryPolicy {                    // Class.expiry; fixed at creation
  ExpiryMode mode = 1;                    // NONE (default) | MARK (stays, marked expired) | BURN (EndBlocker burns, deposit refunded)
  int64 term = 2;                         // Seconds per mint and per renewal; [MinTokenTerm, MaxTokenTerm]
  cosmos.base.v1beta1.Coin renewal_price = 3; // What a holder pays the class per renewal (bond denom; may be 0). Issuer renewals are free
}

message MintPolicy {                      // additions
  MintPricing pricing = 6;                // FIXED (default) | LINEAR_SUPPLY | DUTCH; fixed once public minting has opened (§7.18)
  string price_step = 7;                  // LINEAR_SUPPLY: added per public mint so far
  string floor_price = 8;                 // DUTCH: the price at end_time (<= price); start_time and end_time required
}

message RevealPolicy {                    // Class.reveal; kind, commitment and deadline fixed at creation
  RevealKind kind = 1;                    // NONE | BLIND_METADATA | GENERATIVE_SEED
  string commitment = 2;                  // Merkle root (blind) or SHA-256(seed) (generative), lowercase hex
  int64 deadline = 3;                     // After it, an unrevealed token's holder may burn for a full refund (§7.15)
  int64 revealed_at = 4;                  // GENERATIVE_SEED: block time of MsgRevealSeed
  string seed = 5;                        // GENERATIVE_SEED: the revealed seed
}

message Renderer {                        // Class.renderer; fixed at creation (§7.16)
  string pkg_path = 1;                    // Pure gno.land/p/... package; "" = none
  string source_hash = 2;                 // SHA-256 over the package's .gno files; must match the stored package
}

message MetadataStage { int64 from_time = 1; TokenMetadata metadata = 2; }   // Token.schedule / MintEntry.schedule
message MediaProposal { uint64 class_id = 1; uint64 token_id = 2; uint64 id = 3; string proposer = 4; TokenMetadata metadata = 5; int64 created_at = 6; }

message Class {                           // additions
  ExpiryPolicy expiry = 28;  RevealPolicy reveal = 29;  Renderer renderer = 30;
  bool royalty_locked = 31;               // One-way; freezes royalty_bps and royalty_recipients
  uint64 public_minted = 32;              // Public mints so far; drives LINEAR_SUPPLY
}

message Token {                           // additions
  int64 expires_at = 14;                  // 0 = never
  int64 redeemed_at = 15;                 // 0 = not redeemed
  repeated MetadataStage schedule = 16;   // Fixed at mint; metadata is the stage before the first from_time
  repeated TokenMetadata media_versions = 17; // Holder-accepted versions, in acceptance order
  uint32 displayed_version = 18;          // 0 = metadata/schedule; n = media_versions[n-1]
  bool unrevealed = 19;                   // BLIND_METADATA: metadata still committed
  string paid = 20;                       // Public-mint price escrowed until reveal (math.Int)
  uint64 next_media_proposal_id = 21;
}
```

`PendingMint` gains `schedule` and `unrevealed`, so an inbox mint carries the same future as a live one. New params: `max_issue_batch_size` (recipients per `MsgIssue`), `max_schedule_stages`, `max_media_proposals_per_token`, `max_media_versions_per_token`, and the operational `renderers_enabled`. Compiled bounds: `MinTokenTerm`/`MaxTokenTerm`, `MinRevealWindow` (build-tagged), `MaxRevealProofDepth = 32`, `MaxRevealSecretBytes = 64`, `MaxRenderOutputBytes = 64 KiB`.

### 3.15. Wave 3 and 4 State

Shipped from the §16.2 build order: semi-fungible editions and impact certificates, crafting (wave 3); rentals, nesting and Harberger tokens (wave 4); the `NEITHER` burn mode and renderer state (any time). Offers and auctions follow in §3.16. Every new field's zero value again means "exactly as before".

```protobuf
enum TokenModel {                         // Class.token_model; fixed at creation
  TOKEN_MODEL_UNIQUE = 0;                 // One owner per token id (Token). The default
  TOKEN_MODEL_EDITIONS = 1;               // Semi-fungible: editions held as per-address balances
}
enum TokenLock   { ...; TOKEN_LOCK_RENTED = 3; TOKEN_LOCK_NESTED = 4; }
enum InboxKind   { ...; INBOX_KIND_UNIT_TRANSFER = 3; INBOX_KIND_UNIT_MINT = 4; }

message Class {                           // additions
  TokenModel token_model = 33;
  HarbergerPolicy harberger = 34;         // Fixed at creation; tax_bps_per_year 0 = plain class
  bool crafting_locked = 35;              // Set by the first craft: recipes can then only be removed
  uint64 next_recipe_id = 36;
}

message Token {                           // additions
  HarbergerState harberger = 22;          // Harberger classes only
  TokenRef parent = 23;                   // Set while nested (lock = NESTED)
  uint32 descendants = 24;                // Tokens nested under this one, at any depth
  string deposit_payer = 25;              // Set when a session key paid the deposit: the refund goes here (§7.13)
}

message Renderer { ...; uint32 state_version = 3; }   // 0 = Render, 1 = RenderState v1 (§7.16)

// Editions (EDITIONS classes). Editions take their ids from Class.next_token_id;
// Class.supply counts editions and Class.max_supply caps them.
message Edition {
  uint64 class_id = 1; uint64 id = 2; string creator = 3;
  TokenMetadata metadata = 4; bool metadata_frozen = 5;
  uint64 max_supply = 6;                  // Units ever issued (supply + burned + reserved); 0 = unlimited; lower-only
  uint64 supply = 7; uint64 burned = 8; uint64 reserved = 9;   // Live / burned / pending-mint units
  uint32 media_flags = 11; uint32 media_rules_version = 12; int64 created_at = 13;   // 10 reserved (was the moderation status)
  ImpactClaim claim = 14;                 // Set = impact certificate (§7.21)
  string reward_per_unit = 15;            // Retro-funding accumulator, scaled by RewardScale = 10^18
  string rewards_funded = 16;             // Lifetime SPARK paid to holders
  uint64 holders = 17;                    // Balance records
}
message Balance {                         // Key (class_id, edition_id, owner)
  uint64 class_id = 1; uint64 edition_id = 2; string owner = 3;
  uint64 amount = 4;                      // Free units
  uint64 locked = 5;                      // Units in unit listings and pending transfers
  string deposit = 6;                     // Record deposit, refunded to the holder who empties it
  string reward_debt = 7; string unclaimed = 8;   // Accumulator snapshot, settled rewards
  string deposit_payer = 9;               // Set when a session-key mint paid the deposit: the refund goes here (§7.13)
}
message PendingUnits {                    // Inbox ref (0, id): class 0 is never a real class
  uint64 id = 1; InboxKind kind = 2; uint64 class_id = 3; uint64 edition_id = 4;
  string from = 5; string to = 6; uint64 amount = 7;
  string deposit = 8;                     // Escrowed record deposit for the recipient
  int64 created_at = 9; int64 expires_at = 10;
  string deposit_payer = 11;              // Carried to Balance.deposit_payer (§7.13)
}
message UnitListing {                     // Listed units are locked in the seller's balance
  uint64 id = 1; uint64 class_id = 2; uint64 edition_id = 3; string seller = 4;
  uint64 quantity = 5;                    // Still for sale; buyers may take part
  Coin unit_price = 6; int64 created_at = 7; int64 expires_at = 8;
}
message ImpactClaim {
  string scope = 1; repeated string contributors = 2;   // <= MaxImpactContributors (20)
  int64 work_start = 3; int64 work_end = 4;
  uint64 initiative_id = 5;               // A completed x/rep initiative; its assignee issues, once
}

// Crafting
message CraftInput  { uint64 class_id = 1; uint64 edition_id = 2; uint64 quantity = 3; }   // edition_id 0 = UNIQUE tokens
message CraftRecipe {
  uint64 class_id = 1; uint64 id = 2; repeated CraftInput inputs = 3;   // 1..MaxCraftInputs (8)
  TokenMetadata output_metadata = 4;      // UNIQUE target
  uint64 output_edition_id = 5; uint64 output_quantity = 6;   // EDITIONS target
  uint64 crafts = 7;
}

// Rentals
message RentalOffer {
  uint64 class_id = 1; uint64 token_id = 2; string owner = 3;
  string user = 4;                        // "" = anyone may accept
  Coin price = 5; int64 duration = 6; bool owner_may_end = 7;
  int64 created_at = 8; int64 expires_at = 9;
  uint64 nonce = 10;                      // Token.listing_seq when offered
}
message Rental {
  uint64 class_id = 1; uint64 token_id = 2; string owner = 3; string user = 4;
  int64 started_at = 5; int64 expires_at = 6; bool owner_may_end = 7; Coin price = 8;
}

// Harberger
message HarbergerPolicy {                 // Class.harberger
  uint32 tax_bps_per_year = 1;            // (0, 10000]
  int64 tax_period = 2;                   // Seconds per tax pull; the RecurringPull period must match
  int64 foreclosure_duration = 3;         // Seconds for the price to fall to zero after a missed payment
}
message HarbergerState {                  // Token.harberger
  string price = 1;                       // Self-assessed price
  uint64 grant_id = 2;                    // x/session RecurringPull paying the tax; 0 = none
  int64 next_due = 3; int64 grace_until = 4;
  int64 foreclosed_at = 5;                // 0 = not foreclosed
  string tax_paid = 6;                    // By the current holder
  string paid_price = 7;                  // Price the paid-through window was assessed at
}
```

New params (governance): `max_nest_depth` (default 3), `max_nested_tokens` (descendants per tree, default 20), `max_rental_duration` (default 90 days), `max_craft_recipes_per_class` (default 10). Compiled bounds: `HardMaxNestDepth = 8`, `HardMaxNestedTokens = 100`, `MinHarbergerPeriod`/`MaxHarbergerPeriod` (build-tagged: 5 s / 1 day minimum, 365 days maximum), `MaxHarbergerTaxBps = 10000`, `MaxCraftInputs = 8`, `MaxImpactContributors = 20`, `HardMaxCraftRecipes = 50`, `MinRentalDuration`/`MaxRentalDurationCap`.

Class shape rules (`MsgCreateClass`, `ErrInvalidFlags`):

- **EDITIONS** classes take no mutual, redeemable, expiry, commit-reveal, renderer, Harberger or public mint; flags and royalties work as for tokens.
- **Harberger** classes are UNIQUE, transferable and holder-burnable (`HOLDER`), with no mutual, redeemable, expiry or commit-reveal.
- **NEITHER** refuses `EXPIRY_MODE_BURN` and commit-reveal (both need a burn), and Harberger.

### 3.16. Offers and Auctions

Escrowed bids on UNIQUE tokens (§5.13, §7.27). The SPARK sits in the module account from the moment it is bid until it settles or comes back, so a seller who accepts is always paid.

```protobuf
enum TokenLock { ...; TOKEN_LOCK_AUCTION = 5; }   // Set while the token is auctioned

message Offer {
  uint64 id = 1;
  string bidder = 2;
  uint64 class_id = 3;
  uint64 token_id = 4;                    // 0 = collection offer: any token of the class
  Coin price = 5;                         // Escrowed in the module account
  int64 created_at = 6; int64 expires_at = 7;
  string expected_metadata_hash = 8;      // Token offers only; checked at acceptance
  string expected_contents_hash = 9;      // Token offers only; required on a token holding nested tokens
}
message Auction {
  uint64 id = 1; uint64 class_id = 2; uint64 token_id = 3; string seller = 4;
  Coin reserve_price = 5;                 // The first bid must reach it
  uint32 min_increment_bps = 6;           // Each later bid beats the high bid by at least this, in [0, 10000]
  int64 created_at = 7; int64 ends_at = 8;    // ends_at moves out under anti-sniping
  string high_bidder = 9;                 // "" = no bids yet
  string high_bid = 10;                   // Escrowed in the module account
  uint32 bids = 11;
}
```

New params (governance): `max_offers_per_bidder` (default 50, range [1, 500] = `HardMaxOffersPerBidder`), `auction_extension` (anti-sniping window, default 600 s; build-tagged bounds 60 s to 24 h, 1 s minimum and a 5 s default under `testparams`).

### 3.17. Inscriptions

An inscription is an image file stored on chain (§5.14, §7.28). It is a standalone, immutable record: it belongs to no class, has no owner powers, and nobody can change, hide or delete it: not its inscriber, not a council. Classes, tokens, editions and media versions name it with the uri `inscription:<id>`.

```protobuf
message Inscription {
  uint64 id = 1;                 // Starts at 1
  string inscriber = 2;
  string content_type = 3;       // "image/png" or "image/jpeg"
  string hash = 4;               // Lowercase hex SHA-256 of the bytes; unique
  uint64 byte_size = 5;
  string fee = 6;                // SPARK burned
  int64 created_at = 7;
  uint32 width = 8; uint32 height = 9;   // Read from the file header
}
message InscriptionQuota { string address = 1; int64 day = 2; uint32 count = 3; }   // One per inscriber
```

The bytes are not part of the record. They sit in their own store entry and only `Query/InscriptionBody` returns them, so no list or token query ever carries image data.

Params: `inscription_min_trust_level` (governance, default `PROVISIONAL`), `max_inscription_bytes` (governance, default 64 KiB, range [1 KiB, 256 KiB] = `HardMaxInscriptionBytes`), `max_inscriptions_per_day` (governance, default 10, range [1, 1000]), `inscription_fee_per_byte` (ops, default 100 uspark, range [10, 100000]) and `inscriptions_enabled` (ops, default true). `MaxInscriptionDimension` (2048 pixels a side) is compiled.

## 4. Storage Schema

Inscriptions (prefixes 62–67):

| Collection | Key | Value | Purpose |
|------------|-----|-------|---------|
| `InscriptionSeq`, `Inscriptions` | `inscription_id` | `Inscription` | |
| `InscriptionData` | `inscription_id` | bytes | One per inscription, for good |
| `InscriptionByHash` | `hash` | `inscription_id` | One inscription per file |
| `InscriptionsByInscriber` | `(inscriber, id)` | — | |
| `InscriptionQuotas` | `address` | `InscriptionQuota` | `max_inscriptions_per_day` |

Wave 1–2 collections: `TokenExpiry` (prefix 30, `(expires_at, class, token)` for `EXPIRY_MODE_BURN` tokens), `MediaProposals` (31, `(class, token, proposal_id) → MediaProposal`), `ClassReleaseQueue` (32, `class_id → cursor`, drains escrowed payments after a seed reveal).

Wave 3–4 collections (prefixes 33–51):

| Collection | Key | Value | Purpose |
|------------|-----|-------|---------|
| `Editions` | `(class_id, edition_id)` | `Edition` | Shares the class id space with tokens |
| `Balances` | `(class_id, edition_id, owner)` | `Balance` | Edition-prefix iterable (holders) |
| `BalancesByOwner` | `(owner, class_id, edition_id)` | — | Wallet listing |
| `PendingUnitSeq`, `PendingUnits` | `id` | `PendingUnits` | Inbox and outbox entries use `(addr, 0, id)`, expiry `(expires_at, 0, id)` |
| `UnitListingSeq`, `UnitListings` | `id` | `UnitListing` | |
| `UnitListingsByEdition` / `UnitListingsBySeller` / `UnitListingExpiry` | `(class, edition, id)` / `(seller, id)` / `(expires_at, id)` | — | |
| `CertificatesByInitiative` | `(initiative_id, class_id, edition_id)` | — | One certificate per initiative |
| `CraftRecipes` | `(class_id, recipe_id)` | `CraftRecipe` | |
| `Rentals` / `RentalsByUser` / `RentalExpiry` | `(class, token)` / `(user, class, token)` / `(expires_at, class, token)` | `Rental` / — / — | |
| `RentalOffers` / `RentalOfferExpiry` | `(class, token)` / `(expires_at, class, token)` | `RentalOffer` / — | |
| `Children` | `((parent_class, parent_token), (child_class, child_token))` | — | Direct children; rebuilt from `Token.parent` |
| `HarbergerDue` | `(next_due, class, token)` | — | Tax pulls; rebuilt from `Token.harberger` |

Offers and auctions (prefixes 52–61):

| Collection | Key | Value | Purpose |
|------------|-----|-------|---------|
| `OfferSeq`, `Offers` | `offer_id` | `Offer` | |
| `OffersByToken` / `OffersByBidder` / `OfferExpiry` | `(class, token, id)` / `(bidder, id)` / `(expires_at, id)` | — | Token 0 holds collection offers; the bidder index enforces `max_offers_per_bidder` |
| `AuctionSeq`, `Auctions` | `auction_id` | `Auction` | |
| `AuctionByToken` / `AuctionEnds` / `AuctionsBySeller` | `(class, token)` / `(ends_at, id)` / `(seller, id)` | `auction_id` / — / — | At most one auction per token |

Cosmos SDK `collections`:

| Collection | Key | Value | Purpose |
|------------|-----|-------|---------|
| `Params` | — | `Params` | |
| `ClassSeq` | — | `uint64` | Next class id (starts at 1) |
| `Classes` | `class_id` | `Class` | |
| `ClassesByOwner` | `(owner, class_id)` | — | Owner index |
| `ClassCountByCreator` | `creator` | `uint32` | `max_classes_per_creator` |
| `Tokens` | `(class_id, token_id)` | `Token` | |
| `TokensByOwner` | `(owner, class_id, token_id)` | — | Wallet listing |
| `PublicMintCount` | `(class_id, address)` | `uint32` | `per_address_limit` |
| `ReceivePolicies` | `address` | `ReceivePolicy` | Explicit settings only |
| `PendingTransfers` | `(class_id, token_id)` | `PendingTransfer` | At most one per token |
| `PendingMints` | `(class_id, token_id)` | `PendingMint` | |
| `InboxByRecipient` | `(to, class_id, token_id)` | `InboxKind` | Recipient view |
| `OutboxBySender` | `(signer, class_id, token_id)` | `InboxKind` | Sender view (transfer `from`, mint `minter`) |
| `PendingPairCount` | `(origin, to)` | `uint32` | `max_pending_per_pair` |
| `InboxCount` | `to` | `uint32` | `max_inbox_per_recipient` |
| `PendingExpiry` | `(expires_at, class_id, token_id)` | — | EndBlocker |
| `Listings` | `(class_id, token_id)` | `Listing` | Class-prefix iterable |
| `ListingsBySeller` | `(seller, class_id, token_id)` | — | |
| `ListingExpiry` | `(expires_at, class_id, token_id)` | — | EndBlocker |
| `PendingClassOwners` | `class_id` | `PendingClassOwner` | |
| `PendingOwnerExpiry` | `(expires_at, class_id)` | — | EndBlocker |

Indexes are updated in the same function that writes the primary record. `PendingPairCount` and `InboxCount` are derived counters and are rebuilt at genesis import (§14).

The hide collections (`HideSeq`, `HideRecords`, `HideByTarget`, `HidesByTargetAll`, `HideExpiry`, `SentinelDailyHides`) and the two class queues a hide filled (`ClassCancelQueue`, `ClassScrubQueue`) are gone: the x/artifact v2 migration deletes their entries (§7.11) and their prefixes are never reused.

---

## 5. Messages

Every signer message carries `option (cosmos.msg.v1.signer)` and `option (amino.name) = "sparkdream/x/artifact/Msg<Name>"`, for Ledger amino-JSON signing (CLAUDE.md). Add a service-walking guard modelled on [x/collect/types/amino_name_test.go](../x/collect/types/amino_name_test.go) so new messages are covered automatically.

General validation that applies to every message:

- Addresses decode with the chain's bech32 prefix.
- **Recipient rule.** Every address that receives a token, funds or class ownership (token recipient, `payout_address`, every `royalty_recipients` address, proposed class owner) must **not** be a bank-blocked (module) address, or the token or funds would be stranded (`ErrInvalidRecipient`). `MsgTransfer` and `MsgProposeClassOwner` also reject recipient == signer. Minting to yourself is allowed. The rule also applies where the signer is the receiving party: the buyer of `MsgPublicMint`, the bidder of `MsgMakeOffer`/`MsgBid`, the renter of `MsgAcceptRental`, the crafter of `MsgCraft` and the recipient of `MsgAcceptIncoming`.
- **Coin rule.** Every `Coin` must be in `BondDenom`. A `DreamDenom` coin is rejected with `ErrDreamNotAccepted`, any other denom with `ErrInvalidDenom`.
- Every metadata string passes the metadata rules (§7.9).
- Batches hold 1..`max_batch_size` entries with no duplicate `(class_id, token_id)` (`ErrInvalidBatch`). A batch is all-or-nothing.

### 5.1. Class Lifecycle

#### 5.1.1. MsgCreateClass

```protobuf
message MsgCreateClass {
  string creator = 1;
  string name = 2;
  string symbol = 3;
  string description = 4;
  string uri = 5;
  string uri_hash = 6;
  string token_uri_base = 7;
  ClassFlags flags = 8;
  uint64 max_supply = 9;
  MintPolicy mint_policy = 10;
  string payout_address = 11;            // Empty → creator
  uint32 royalty_bps = 12;
  repeated RoyaltyShare royalty_recipients = 13; // Empty → the creator takes the whole royalty
  repeated string minters = 14;
  string accepted_content_license = 15;  // MUST equal "CC0-1.0" (§7.10)
}
```

**Logic:**
1. The creator is an active `x/rep` member with trust level ≥ `min_trust_level_create_class`, **or** a council-body policy address (§7.6), so councils can issue badges by proposal. Otherwise `ErrInsufficientTrust`.
2. `ClassCountByCreator[creator] < max_classes_per_creator` (`ErrTooManyClasses`).
3. `accepted_content_license == "CC0-1.0"` (`ErrContentLicenseNotAccepted`).
4. Flags: `burn_authorization` is a known value, and an issuer who can burn implies `!transferable` (`ErrInvalidFlags`).
5. `royalty_bps ≤ max_royalty_bps` (`ErrRoyaltyTooHigh`). A non-transferable class must have `royalty_bps == 0` and a public mint price of 0, since soulbound tokens cannot be sold (`ErrInvalidFlags`).
6. The royalty split validates: 1 to 10 distinct addresses (`MaxRoyaltyRecipients`), each weight in (0, 10000], weights summing to exactly 10000 (`ErrInvalidRoyaltySplit`), and every address passes the recipient rule.
7. The mint policy validates (§3.3). `minters` is deduplicated, ≤ `max_minters_per_class`, and excludes the creator.
8. Burn `class_creation_fee` from the creator. The fee is a non-refundable anti-spam cost.
9. Assign `id = ClassSeq++`, `owner = creator`, `next_token_id = 1`, `status = ACTIVE`. Compute media flags. Write the class and its indexes, and increment `ClassCountByCreator`.
10. Emit `artifact_class_created`.

#### 5.1.2. MsgUpdateClass

Owner only. Updates `name`, `description`, `uri`, `uri_hash`, `token_uri_base`, `payout_address`, `royalty_recipients` and `royalty_bps`. Only the fields named in `update_mask` are changed (`name`, `description`, `uri`, `uri_hash`, `token_uri_base`, `payout_address`, `royalty_recipients`, `royalty_bps`); every other field of the message is ignored. An empty mask or an unknown name is refused (`ErrInvalidMetadata`).

- Rejected when `metadata_frozen` and any of `name`, `description`, `uri`, `uri_hash` or `token_uri_base` changes (`ErrMetadataFrozen`). `payout_address` and `royalty_recipients` stay editable after a freeze, because they are payment routing, not content.
- `royalty_bps` may only **decrease** (`ErrRoyaltyIncrease`).
- `symbol` and `flags` never change.
- Media flags are recomputed. Emits `artifact_class_updated` with the changed field names.

#### 5.1.3. MsgFreezeClassMetadata

Owner only. Sets `metadata_frozen = true`, which freezes `token_uri_base` and **every token's metadata** in the class. This step cannot be undone. Emits `artifact_class_metadata_frozen`.

#### 5.1.4. MsgSetMintPolicy

Owner only. Replaces `mint_policy`. Rejected when `minting_closed` or for a non-transferable class with a non-zero price. A price change takes effect immediately; buyers are protected by `max_price` in `MsgPublicMint`. Emits `artifact_mint_policy_set`.

#### 5.1.5. MsgSetMinters

Owner only. `{add[], remove[]}` applied atomically. The resulting set must be ≤ `max_minters_per_class` and must not contain the owner. Removing a minter leaves tokens it already minted and its pending mints untouched. The class owner can cancel those pending mints with `MsgCancelOutgoing`. Emits `artifact_minters_set`.

#### 5.1.6. MsgSetMaxSupply

Owner only. Rejected when `minting_closed`. The new value must be **≥ `supply + burned + reserved_supply`** and must either:
- be strictly lower than the current non-zero `max_supply`, or
- be non-zero when the current value is 0 (unlimited → capped).

Raising or removing a cap is never allowed (`ErrSupplyIncrease`). Collectors rely on edition sizes.

#### 5.1.7. MsgCloseMinting

Owner only. Sets `minting_closed = true` permanently. No further `MsgMint` or `MsgPublicMint` succeeds. Mints already pending can still be accepted until they expire: the id was reserved before minting closed. Emits `artifact_minting_closed`.

#### 5.1.8. MsgProposeClassOwner / MsgAcceptClassOwner / MsgCancelClassOwner

A two-step ownership handover, so a typo cannot send a class to an address nobody controls.

- `MsgProposeClassOwner{owner, class_id, proposed_owner}` writes `PendingClassOwner`, replacing any earlier proposal and its expiry entry.
- `MsgAcceptClassOwner{proposed_owner, class_id}` must arrive before `expires_at` (`ErrPendingOwnerNotFound` otherwise). The signer must be able to act as the proposed address (`CanActAs`): if the proposed member migrated its key since, its successor accepts and becomes the owner, and the tombstone cannot. x/artifact therefore never vetoes a member migration. On accept:
  - `owner` moves and `ClassesByOwner` is updated.
  - **`minters` is cleared and `mint_policy.public_mint_enabled` set to false**, so the previous owner cannot keep a minting backdoor through a minter key they planted.
  - `payout_address` is reset to the new owner and, unless the split is locked (§5.1.12), `royalty_recipients` to the new owner alone, **so revenue never silently keeps flowing to the seller**. A locked split survives the handover unchanged: it is a promise to its collaborators that no owner can take back.
  - Pending mints of the class stay valid. The new owner can cancel them.
- `MsgCancelClassOwner{owner, class_id}` deletes the proposal.

The new owner needs no membership: the creator's membership gated the class's creation, not its ownership. `creator` and `ClassCountByCreator` never change.

#### 5.1.9. MsgDeleteClass

Owner only. Requires `supply == 0` and `reserved_supply == 0` (`ErrClassNotEmpty`). Deletes the class (including its inline minters and mint policy), its `ClassesByOwner` entry, its `PublicMintCount` entries, any `PendingClassOwner` and its expiry entry, any `ClassReleaseQueue` entry, and the class's own `CraftRecipes`. Recipes of other classes that take the deleted class as an input stay until their owner removes them (`MsgRemoveCraftRecipe`); `MsgCraft` refuses them because the input class no longer exists. Decrements `ClassCountByCreator[creator]`. The class id is never reused, and the creation fee stays burned.

#### 5.1.12. MsgLockRoyalty

`MsgLockRoyalty{owner, class_id}` sets `royalty_locked` (one-way, like `metadata_frozen`). Afterwards `MsgUpdateClass` refuses `royalty_recipients` and `royalty_bps` (`ErrRoyaltyLocked`); content fields stay editable and a class handover neither unlocks nor rewrites the split (§5.1.8 resets only `payout_address` for a locked class). A collaborator's share no longer depends on the owner's word.

### 5.2. Minting

#### 5.2.1. MsgMint

```protobuf
message MsgMint {
  string minter = 1;
  uint64 class_id = 2;
  repeated MintEntry entries = 3;          // 1..max_batch_size
  string accepted_content_license = 4;     // MUST equal "CC0-1.0"
}

message MintEntry {
  string recipient = 1;                    // Empty → minter
  TokenMetadata metadata = 2;
}
```

**Logic** (all or nothing):
1. The class exists and is ACTIVE, and minting is not closed.
2. The minter is the class owner or is listed in `minters` (`ErrNotMinter`).
3. Supply check (§3.1) for `len(entries)`.
4. For each entry, in order:
   1. Validate the metadata (§7.9). A class with `token_metadata_mutable == false`, or with `metadata_frozen`, mints with `metadata_frozen = true`.
   2. Collect `token_deposit` from the minter into the module account.
   3. Assign `token_id = next_token_id++`.
   4. Resolve the recipient's receive policy (§7.6), with the minter as sender:
      - **Accepted:** create the `Token` owned by the recipient. `supply++`.
      - **Inbox:** check both inbox caps with origin `"class/<id>"` (`ErrInboxFull`). Burn `inbox_fee` from the minter. Create a `PendingMint`. `reserved_supply++`.
5. Emit `artifact_minted` (one per live token) or `artifact_mint_pending`.

**Response:** for each entry, the assigned token id and whether it is live or pending.

#### 5.2.2. MsgPublicMint

```protobuf
message MsgPublicMint {
  string buyer = 1;
  uint64 class_id = 2;
  uint32 quantity = 3;                     // 1..max_batch_size
  cosmos.base.v1beta1.Coin max_price = 4;  // Per token; reject if the current price is higher
}
```

**Logic:**
1. `params.public_mint_enabled` and `class.mint_policy.public_mint_enabled`. The class is ACTIVE and not closed, and the block time is in `[start_time, end_time)` (`ErrMintWindow`).
2. `mint_policy.price ≤ max_price` (`ErrPriceExceeded`). This protects the buyer against an owner raising the price while the tx is in the mempool.
3. `PublicMintCount[(class, buyer)] + quantity ≤ per_address_limit` when the limit is non-zero (`ErrPerAddressLimit`). Run the supply check.
4. Payment for `total = quantity × price`, with `fee = floor(total × sale_fee_bps / 10000)`:
   - `fee` goes to the community pool.
   - `total − fee` goes to `payout_address`.
   - No royalty applies on primary sales. Zero amounts are skipped.
5. Collect `quantity × token_deposit` from the buyer.
6. Mint `quantity` tokens **to the buyer** with empty per-token metadata. Clients render class metadata and `token_uri_base + token_id`. The buyer's own receive policy does not apply; they asked for the tokens.
7. Emit `artifact_public_minted` with the ids, the price paid and the fee.

#### 5.2.3. MsgIssue

`MsgIssue{minter, class_id, recipients, metadata, accepted_content_license}` mints one shared metadata to 1..`max_issue_batch_size` distinct recipients (attendance and participation badges). Each recipient's token follows the §5.2.1 rules exactly (deposit, receive policy, inbox caps and fee, mutual and `ISSUER` consent), through the same `mintOne` path; the metadata is validated once. Response: one `MintResult` per recipient. Blind classes refuse it (their metadata is committed, §7.15).

**Mutual attestations.** On a class with `flags.mutual`, every `MsgMint`/`MsgIssue` waits in the recipient's inbox whatever their receive policy and whoever the minter is: the acceptance is the recipient's signature. The minter cannot name itself. Public mint is refused. Either party may end it: the holder with `MsgBurn`, and the class owner **or the minter who signed that token** with `MsgRevoke`.

### 5.3. Ownership

#### 5.3.1. MsgTransfer

```protobuf
message MsgTransfer {
  string sender = 1;
  repeated TransferEntry entries = 2;      // 1..max_batch_size
}

message TransferEntry {
  uint64 class_id = 1;
  uint64 token_id = 2;
  string recipient = 3;
}
```

**Logic** (all or nothing), per entry:
1. The token exists, `owner == sender`, `lock == NONE` (`ErrTokenLocked`), and the class is `transferable` (`ErrNotTransferable`).
2. The recipient rule (§5).
3. Resolve the recipient's receive policy (§7.6):
   - **Accepted:** move ownership (§7.1).
   - **Inbox:** check both inbox caps with origin = sender. Burn `inbox_fee` from the sender. Write a `PendingTransfer` and set `lock = PENDING_TRANSFER`.
4. Emit `artifact_transferred` or `artifact_transfer_pending`.

#### 5.3.2. MsgAcceptIncoming / MsgRejectIncoming

```protobuf
message MsgAcceptIncoming {
  string recipient = 1;
  repeated AcceptEntry entries = 2;        // 1..max_batch_size
}
message AcceptEntry {
  uint64 class_id = 1;
  uint64 token_id = 2;
  string expected_metadata_hash = 3;       // Optional; if set, must equal the current metadata_hash (§3.4)
}
message MsgRejectIncoming {
  string recipient = 1;
  repeated TokenRef refs = 2;
}
```

Each ref must be in the signer's inbox (`ErrPendingNotFound`). **Expiry is checked at use:** an item with `expires_at ≤ now` is not accepted (`ErrPendingExpired`); it is resolved as expired on the spot, or by the EndBlocker. Rejecting an expired item succeeds and resolves it as expired.

- **Accept a transfer:** clear the lock and move ownership from `from` to the recipient (§7.1). The class must still be transferable, which is always true because flags are immutable.
- **Accept a mint:** create the `Token` from the `PendingMint`. `reserved_supply--`, `supply++`. Acceptance works even if minting has since closed, because the id was reserved first. The escrowed deposit becomes the token's deposit.
- **Reject or expire a transfer:** clear the lock. The token stays with the sender.
- **Reject or expire a mint:** `reserved_supply--` (no `burned++`). Refund the deposit to the minter. The id stays consumed. The `inbox_fee` is never refunded.

All resolutions delete the pending record and its indexes, and decrement `PendingPairCount` and `InboxCount`.

#### 5.3.3. MsgCancelOutgoing

`{signer, repeated TokenRef refs}`. The `from` of a pending transfer, the `minter` of a pending mint, or the **current class owner** for any pending mint of their class may withdraw it. The effect is the same as a rejection.

#### 5.3.4. MsgSetReceivePolicy

`{owner, policy}`. `UNSPECIFIED` deletes the entry, so the default applies again. Existing inbox items are not resolved. Emits `artifact_receive_policy_set`.

#### 5.3.5. MsgBurn

`{owner, repeated TokenRef refs}`. The signer owns each token.

- A `LISTED` token is delisted first. This is allowed and implicit.
- A `PENDING_TRANSFER` token must be cancelled first (`ErrTokenLocked`), so a recipient never sees an inbox item vanish without a resolution event.
- Soulbound tokens can be burned too: **a holder can always get rid of a token**, except under `burn_authorization = ISSUER` (`ErrHolderBurnNotAllowed`). Those tokens only ever reach a holder who accepted them from the inbox, or who minted them to themselves (§3.2).

Effects:
- Delete the token and its owner index. `supply--`, `burned++`.
- Refund `token.deposit` **to the burner**, or to `token.deposit_payer` when a session key paid it (§7.13).
- Emit `artifact_burned`.

The refund goes to the holder, not the original minter, so a sender of unwanted tokens pays the recipient to clean them up (§12.3). The one exception is a deposit paid through a delegated session key (§7.13): it always returns to the granter, whoever burns, revokes or expires the token.

#### 5.3.6. MsgRevoke

`{owner (class owner), class_id, token_ids[], reason}`. `reason` is ≤ 256 characters. Requires `burn_authorization` of `ISSUER` or `HOLDER_OR_ISSUER` (`ErrNotRevocable`). The effects match `MsgBurn`, except that **the deposit is refunded to the holder**, never to the issuer, so revocation never pays the revoker. An issuer-burnable class is necessarily non-transferable, so no listing or pending transfer can exist on its tokens. Emits `artifact_revoked` with the holder and reason.

#### 5.3.7. MsgUpdateToken / MsgFreezeTokenMetadata

`MsgUpdateToken{owner (class owner), class_id, token_id, metadata}` replaces a token's `TokenMetadata` wholesale and recomputes media flags. It requires:
- `flags.token_metadata_mutable`
- `!class.metadata_frozen` and `!token.metadata_frozen` (`ErrMetadataFrozen`)

It also works on a pending mint, by updating `PendingMint.metadata`. The recipient can pin `expected_metadata_hash` at acceptance, so a swap in the meantime makes the acceptance fail instead of delivering something else (§12.2).

`MsgFreezeTokenMetadata{signer, refs[]}` freezes individual tokens (one-way). Either the **class owner** or the **token holder** may sign. A buyer can lock in what they bought, so the issuer can no longer change it.

#### 5.3.7. MsgRenew

`MsgRenew{signer, class_id, token_id, max_price}` extends an expiring token by the class `term` from `max(now, expires_at)`. The holder pays `expiry.renewal_price` to the class (`sale_fee_bps` to the community pool, the rest to `payout_address`) and is protected by `max_price` (`ErrPriceExceeded`); the class owner or a listed minter renews for free. An expired `MARK` token, or a `BURN` token the EndBlocker has not reached yet, can still be renewed. Non-expiring classes are refused.

#### 5.3.8. MsgRedeem

`MsgRedeem{signer, class_id, token_ids}` by the class owner or a listed minter (the venue) sets `redeemed_at` (one-way). Ownership never moves. An active listing is cancelled so nobody buys a spent ticket; expired, already-redeemed and pending-transfer tokens are refused. A token under auction (a running sale with escrowed bids) or nested inside another token (it travels with that tree) is refused too (`ErrTokenLocked`): settle or cancel the auction, or detach the token, first. A rented token can be redeemed (a decided behaviour: the renter may be the one using it); the rental runs on unchanged. A token that would not be sellable on its own (expired, or a spent non-transferable ticket) cannot be nested, and every sale path (list, buy, accept offer, start auction, bid, auction settlement) checks the whole nested tree, so such a token never rides along with a sellable root. Unless the class has `redeemed_transferable`, a redeemed token can no longer be transferred or listed (`ErrRedeemedNotTransferable`); it can always be burned for its deposit.

### 5.4. Market

The market is a convenience layer for trustless sales. It holds no funds. Royalties are enforced **only** on sales through it (§7.8).

#### 5.4.1. MsgList

`{seller, class_id, token_id, price, duration}`.

1. `params.market_enabled` (`ErrMarketDisabled`).
2. The class is `transferable`.
3. `owner == seller` and `lock == NONE`.
4. `price.denom == BondDenom` and `price.amount > 0`.
5. `0 < duration ≤ max_listing_duration`.

Effects: `token.listing_seq++`. Write the `Listing` with `nonce = listing_seq` and `seller = token.owner` (the stored owner, which a migrated member's successor acts for through the alias contract; the same rule applies to `Auction.seller`, `RentalOffer.owner` and `PendingTransfer.from`, so genesis validation and the lock invariants keep comparing stored addresses), set `lock = LISTED`, and add the expiry and seller indexes. Emit `artifact_listed`.

#### 5.4.2. MsgUpdateListing

`{seller, class_id, token_id, price, duration}`. It runs the same checks as `MsgList`, including the circuit breaker. It changes the price, resets `expires_at = now + duration`, sets `token.listing_seq++`, and sets `nonce = listing_seq`. Emits `artifact_listing_updated`.

#### 5.4.3. MsgDelist

`{seller, class_id, token_id}`. Deletes the listing and its indexes and clears the lock. Emits `artifact_delisted`. Always allowed, even when the market is disabled, so a seller can always get their token back.

#### 5.4.4. MsgBuy

```protobuf
message MsgBuy {
  string buyer = 1;
  uint64 class_id = 2;
  uint64 token_id = 3;
  cosmos.base.v1beta1.Coin expected_price = 4;  // Must equal listing.price exactly
  uint64 expected_nonce = 5;                    // Must equal listing.nonce
  string expected_metadata_hash = 6;            // Optional; must equal the token's current metadata_hash if set
}
```

**Logic:**
1. `params.market_enabled`. The listing exists, `expires_at > now` (`ErrListingExpired`).
2. The buyer is not the seller and passes the recipient rule.
3. `expected_price == listing.price` and `expected_nonce == listing.nonce` (`ErrListingChanged`). If `expected_metadata_hash` is set, it must match (`ErrMetadataChanged`).
4. Settlement (§7.7): pay the fee, royalty and proceeds directly from the buyer.
5. Delete the listing and its indexes, clear the lock, and move ownership to the buyer (§7.1). The buyer's receive policy does not apply.
6. Emit `artifact_sold`.

All of this runs in one message, under the SDK's transactional state. A failure at any step reverts everything.

### 5.5. Retired messages

`MsgHideContent`, `MsgUnhideContent` and `MsgAppealHide` are retired. They are not in the Msg service and have no handler, so a new transaction carrying one is refused as an unrecognized message. The three types stay defined in `tx.proto` and registered in the interface registry for one reason: transactions already in block history must still decode. They never get a handler again and their names are never reused. §7.11 says why the module has no moderation.

### 5.6. Administration

- `MsgUpdateParams`: the `x/gov` authority. Runs the full validation, including §3.13.
- `MsgUpdateOperationalParams{authority, operational_params}`: authorized by `commonsKeeper.IsCouncilAuthorized(ctx, authority, "commons", "operations")`, the same convention as `x/collect` and `x/federation`. That admits gov, the Commons Council policy, the Operations Committee policy **and any individual Operations Committee member**. Because a single member can change these fields, every one of them is clamped by the hard bounds in §3.13. The message replaces all operational fields and validates the merged result.

---

### 5.7. Reveal and Presentation

- `MsgReveal{signer, class_id, token_id, metadata, salt, proof}` (class owner or listed minter): sets a blind-minted token's metadata when `RevealLeaf(class, token, salt, metadata)` proves into the class commitment (§7.15). Works on pending (inbox) mints too. Releases the token's escrowed price to the class. Errors: `ErrInvalidReveal`, `ErrAlreadyRevealed`, `ErrNotMinter`.
- `MsgRevealSeed{owner, class_id, seed}`: `SHA-256(seed)` must equal the commitment; sets `revealed_at` and `seed`, and queues the class in `ClassReleaseQueue` so the EndBlocker pays out escrowed prices capped per block.
- `MsgProposeMedia{owner, class_id, token_id, metadata}` (class owner): offers the holder a media version; validated like metadata; at most `max_media_proposals_per_token` open; refused on unrevealed tokens.
- `MsgAcceptMedia{owner, class_id, token_id, proposal_id, display}` (holder): appends the version (cap `max_media_versions_per_token`) and optionally displays it. `MsgRejectMedia{signer, ...}` (holder or class owner) drops a proposal. `MsgSetDisplayedMedia{owner, class_id, token_id, version}` (holder) picks `0` (stored/schedule) or `n`.

### 5.8. Editions and Impact Certificates

Messages on an EDITIONS class. The unique-token messages (`MsgMint`, `MsgIssue`, `MsgPublicMint`) refuse EDITIONS classes and these refuse UNIQUE ones (`ErrWrongTokenModel`).

- `MsgCreateEdition{minter, class_id, metadata, max_supply, claim, accepted_content_license}` (class owner or listed minter, class ACTIVE and not closed): takes the next id from `next_token_id`, counts against the class `max_supply` (editions), and **burns** `token_deposit` as its fee (editions are never deleted, so there is nothing to refund). Metadata follows §7.9 and freezes like token metadata. A non-empty `claim` makes the edition an impact certificate (§7.21); a `claim.initiative_id` must be a COMPLETED x/rep initiative whose assignee signs, at most one certificate per initiative (`ErrInitiativeNotEligible`, `ErrCertificateExists`).
- `MsgMintUnits{minter, class_id, edition_id, entries[{recipient, amount}]}` (owner or minter): 1..`max_batch_size` distinct recipients; the edition cap counts units ever issued. Every edition, an uncapped one (`max_supply = 0`) included, is also bounded by the compiled `HardMaxEditionSupply` (10^15 units, `ErrSupplyExceeded`), which also caps `max_supply` at creation and a recipe's input and output quantities; every addition to a unit counter or balance is checked and fails rather than wraps, so `supply` (the divisor of retro funding) can never wrap below what holders hold. Each recipient follows the §7.6 receive-policy rules with origin `"class/<id>"`; a new balance record costs the minter `token_deposit`. Inbox items escrow one `token_deposit` for the recipient's record.
- `MsgTransferUnits{sender, entries[{class_id, edition_id, recipient, amount}]}`: free units only; the class must be transferable. Direct delivery debits the sender and credits the recipient (the sender pays the deposit of a new record and gets their own back if the transfer empties it). Inbox delivery locks the units in the sender's balance.
- Inbox items use the **reserved class 0 namespace**: their ref is `(0, pending_id)`, so the existing `MsgAcceptIncoming`, `MsgRejectIncoming`, `MsgCancelOutgoing`, the `Inbox`/`Outbox` queries, the inbox caps and the pending-expiry pass all handle them unchanged. Accepting credits the recipient (the escrowed deposit funds a new record, or goes back to the sender); rejecting, cancelling or expiring returns the units and the escrow.
- `MsgBurnUnits{owner, class_id, edition_id, amount}` (holder; `HolderMayBurn`) and `MsgRevokeUnits{owner, class_id, edition_id, holder, amount, reason}` (class owner; `IssuerMayBurn`) destroy free units: `supply -= amount`, `burned += amount`. `holder` may name either a migrated member's current or earlier address: the balance is resolved through the alias contract, like every other unit handler. A unit handler signed by a tombstoned address resolves to no balance at all, not even the one keyed by that address (`ErrNotAuthorized`). Revocation touches free units only; a revocable class is never transferable, so its units can never be listed or pending a transfer.
- `MsgListUnits{seller, class_id, edition_id, quantity, unit_price, duration}` locks `quantity` units under a new listing id. `MsgBuyUnits{buyer, listing_id, quantity, expected_unit_price, expected_metadata_hash}` buys part or all of it, settled like `MsgBuy` on `unit_price × quantity` (§7.7, class royalty applies). `MsgUpdateUnitListing{seller, listing_id, quantity, unit_price, duration}` reprices a listing in place, resizes it (locking more free units or unlocking the difference) and resets `expires_at = now + duration`; it needs the market enabled, like `MsgListUnits`, and refuses a listing already past `expires_at` (`ErrListingNotFound`, as does `MsgUpdateListing`): an expired listing the EndBlocker has not pruned yet cannot be revived in place, only relisted. `MsgDelistUnits{seller, listing_id}` is always allowed.
- `MsgFundEdition{funder, class_id, edition_id, amount}` pays SPARK to every current holder, pro rata to the units they hold (`ErrNoCirculatingUnits` with none). `MsgClaimEditionRewards{holder, refs}` pays out what accrued.
- `MsgUpdateToken`, `MsgFreezeTokenMetadata` and `MsgSetMaxSupply` (with `edition_id`) work on editions: `token_id` names the edition. Only the class owner may freeze an edition.

### 5.9. Nesting

- `MsgNest{owner, child, parent}`: the signer owns both; the child is unlocked; the receiving tree's root is unlocked or RENTED (and, when RENTED, the child's tree does not expire before the rental ends); the parent is not inside the child (`ErrNestCycle`); the tree stays within `max_nest_depth` levels and `max_nested_tokens` descendants (`ErrNestTooDeep`); Harberger tokens never nest (`ErrNestNotAllowed`); a soulbound child sits only inside non-transferable tokens, at every level. Effects: `child.lock = NESTED`, `child.parent`, every ancestor's `descendants` grows, any rental offer on the child is dropped. "Owns both" is read through the alias contract, so a migrated member can nest a token still stored under its old address into one stored under its new address (or the reverse); the child and its subtree are then re-keyed to the receiving tree's stored owner (an `artifact_transferred` event with `via = nest`), because a tree always has one stored owner.
- `MsgDetach{owner, child}`: refused while the root is listed, pending transfer or rented, so neither a buyer nor a renter loses contents they relied on. The child (with its own subtree) becomes a root.

### 5.10. Rentals

- `MsgOfferRental{owner, class_id, token_id, user, price, duration, owner_may_end, offer_duration}`: transferable, non-Harberger, not-nested tokens; `duration ≤ max_rental_duration`; `user = ""` lets anyone accept. Nothing is locked. The nonce is the token's `listing_seq`, bumped, so a signed acceptance never matches a later offer. A new offer replaces the old one; a transfer, sale or nesting of the token drops it. The offer records the token's stored owner, not the signer, so a migrated member's successor can rent out a token still stored under the old address.
- `MsgAcceptRental{renter, class_id, token_id, expected_price, expected_nonce, expected_metadata_hash, expected_contents_hash}`: the token is still owned by the offerer and unlocked, not expired, and the rental ends no later than the earliest `expires_at` of the token and every token nested in it, so nothing the renter pinned expires mid-rental. The price is settled like a sale (circuit breaker included); the token becomes `RENTED`. A token holding nested tokens needs the contents pin (fail closed).
- `MsgEndRental{signer, class_id, token_id}`: the renter at any time; the owner when `owner_may_end` or once expired (`ErrRentalActive` otherwise). The EndBlocker ends expired rentals.

### 5.11. Harberger Tokens

- `MsgSetHarbergerPrice{owner, class_id, token_id, price, grant_id}`: a positive price names an x/session RecurringPull from the holder to the artifact module address that pays at least `TaxPerPeriod(price)` every `tax_period`, whose first pull falls within one `tax_period` of now (`ErrInvalidHarbergerGrant`); it also cures a foreclosure. The time between what the holder has paid through and the grant's first pull is charged up front from the signer to the community pool (§7.24). A zero price takes no grant and abandons the token.
- `MsgForceBuy{buyer, class_id, token_id, max_price, expected_metadata_hash}`: buys at the current price (§7.24) whatever the holder wants, settled like a sale; a pending transfer is cancelled first. Refused while the market is disabled. `MsgList`, rentals and nesting are refused on Harberger classes: the token is always for sale.

### 5.12. Crafting

- `MsgAddCraftRecipe{owner, class_id, inputs, output_metadata, output_edition_id, output_quantity, accepted_content_license}`: class owner, not `crafting_locked`, at most `max_craft_recipes_per_class`; 1..8 distinct inputs of existing classes whose holders may burn, at most `max_batch_size` unique tokens in total; the output is metadata (UNIQUE target, not commit-reveal) or an existing edition and a positive quantity (EDITIONS target).
- `MsgRemoveCraftRecipe{owner, class_id, recipe_id}`: at any time.
- `MsgCraft{crafter, class_id, recipe_id, input_tokens}`: the target class is mintable; `input_tokens` match the recipe's UNIQUE inputs exactly; each is owned by the crafter and unlocked. Inputs are burned (deposits to the crafter), edition inputs debited, and the output minted to the crafter directly (deposit, class cap and edition cap apply). The first craft sets `crafting_locked`.

### 5.13. Offers and Auctions

Both work on transferable UNIQUE, non-Harberger classes (`marketable`: edition units trade through unit listings, Harberger tokens are always for sale at their own price), need `market_enabled` except to cancel, and settle like a sale (§7.7, fee, royalty and circuit breaker included) with the module account as the payer.

- `MsgMakeOffer{bidder, class_id, token_id, price, duration, expected_metadata_hash, expected_contents_hash}`: `token_id = 0` makes a **collection offer** on any token of the class (no pins allowed). The bidder passes the recipient rule, does not already hold the token, and has fewer than `max_offers_per_bidder` open offers (`ErrTooManyOffers`); `0 < duration ≤ max_listing_duration`. The price is collected into escrow at once. Several bidders may hold offers on one token; one bidder may hold several.
- `MsgCancelOffer{bidder, offer_id}`: always allowed; the escrow comes back.
- `MsgAcceptOffer{seller, offer_id, token_id, expected_price}`: the holder sells. `expected_price` must equal the offer (`ErrListingChanged`); a collection offer takes the `token_id` being sold, a token offer refuses any other. The offer is unexpired (`ErrOfferNotFound`), the token sellable (unexpired, not a spent non-transferable ticket), the offer's metadata and contents pins hold, and the token is unlocked or `LISTED` (the listing is dropped). The buyer asked for the token, so no receive policy applies. Other offers on the token stay open: they are the bidders' money, and they expire or are cancelled on their own.
- `MsgStartAuction{seller, class_id, token_id, reserve_price, min_increment_bps, duration}`: the holder of an unlocked, sellable token; `min_increment_bps ≤ 10000`; `0 < duration ≤ max_listing_duration`, ending at least `auction_extension` seconds before the earliest `expires_at` of the token and every token nested in it (`ErrTokenExpired`; renew first). Any rental offer is dropped and the token is `AUCTION`-locked.
- `MsgBid{bidder, auction_id, amount, expected_metadata_hash, expected_contents_hash}`: before `ends_at` (`ErrAuctionEnded`), not the seller, passing the recipient rule, on a still-sellable token with the pins holding; `amount ≥ MinNextBid` (`ErrBidTooLow`). The bid is escrowed and the previous high bid refunded in the same message. A bid inside the last `auction_extension` seconds moves `ends_at` to `now + auction_extension`, capped at `expires_at − auction_extension` of the tree (§7.27).
- `MsgSettleAuction{signer, auction_id}`: anyone, once `ends_at` has passed (`ErrAuctionActive` before). The EndBlocker settles ended auctions too. The winning bid's pins are stored on the `Auction` (`high_bid_metadata_hash`, `high_bid_contents_hash`) and re-checked at settlement: if the token's metadata or its nested contents changed after the bid (for example through `MsgUpdateToken` on a mutable class), the bid is refunded and the token unlocks unsold (reason `pin_mismatch`), so the winner never pays for something it did not bid on. A sale that cannot settle for any other reason ends the auction unsold too (reason `settlement_failed`, bid refunded), both in `MsgSettleAuction` and in the EndBlocker, so a high bid is never stranded.
- `MsgCancelAuction{seller, auction_id}`: only before the first bid (`ErrAuctionActive` after); the token unlocks.

### 5.14. Inscriptions

`MsgInscribe{creator, content_type, data, accepted_content_license}` stores one image file and returns its `id`, `hash` and the `fee` burned.

1. `inscriptions_enabled` must be true (`ErrInscriptionsDisabled`).
2. `accepted_content_license` must be `"CC0-1.0"` (`ErrContentLicenseNotAccepted`, §7.10).
3. The signer is a council body or an active member at `inscription_min_trust_level` (`ErrInsufficientTrust`). Every council and standing committee holds `MsgInscribe` in its x/commons allowlist (§7.14), so a body inscribes by proposal and pays the fee from its own policy address; the record then names the body as inscriber. A body can also name an image a member inscribed, since an inscription is ownerless.
4. `content_type` is `image/png` or `image/jpeg`; `data` is not empty, at most `max_inscription_bytes` long and at most 2048 pixels a side (`ErrInscriptionTooLarge`), and inside the storage file profile for its type (`ErrInvalidInscription`, §7.28).
5. No inscription has the same SHA-256 (`ErrInscriptionExists`).
6. The signer has made fewer than `max_inscriptions_per_day` inscriptions in the current day (`ErrInscriptionQuota`). The count is the member's: it is summed over the signer's recent addresses (`RecentAddressesOf`), so a key migration does not start a new allowance.
7. `inscription_fee_per_byte × len(data)` is burned from the signer (`ErrInsufficientFunds`).

Emits `artifact_inscribed`. There is no message that edits, transfers, hides or deletes an inscription. The message is session-delegable (§7.13), the one fee-burning artifact message that is: it carries the whole image, which a hardware wallet cannot sign. Under a session key the gate, the quota and the fee are the granter's, the record names the granter as inscriber, and the fee counts against the key's SPARK budget. It is not shield-compatible: an inscription always has a named inscriber.

`sparkdreamd tx artifact inscribe [file] [accepted-content-license]` reads the file, takes the content type from its extension (or `--content-type`) and refuses a file outside the rules before anything is sent. The license is an argument the sender types (`CC0-1.0`), as in every other command that publishes content; nothing is filled in for them.

## 6. Queries

All list queries are paginated (`cosmos.base.query.v1beta1.PageRequest`) with a server-side page limit of 100. No class, token, edition or inbox response blanks or withholds content: the chain returns what is stored (§7.11). Every token and pending-mint response includes `metadata_hash`.

| Query | Request | Response |
|-------|---------|----------|
| `Params` | — | `Params` |
| `Class` | `class_id` | `Class` |
| `Classes` | pagination | `[]Class` |
| `ClassesByOwner` | `owner` | `[]Class` |
| `Token` | `class_id, token_id` | `Token` + `listing` if LISTED |
| `Tokens` | `class_id` | `[]Token` |
| `TokensByOwner` | `owner`, optional `class_id` | `[]Token` |
| `Owner` | `class_id, token_id` | `owner` (cheap lookup for clients and other modules) |
| `Supply` | `class_id` | `supply, burned, reserved_supply, max_supply, minting_closed` |
| `Listing` | `class_id, token_id` | `Listing` |
| `Listings` | optional `class_id` | `[]Listing` (excludes expired listings) |
| `ListingsBySeller` | `seller` | `[]Listing` |
| `Inbox` | `address` | `[]PendingTransfer`, `[]PendingMint` (excludes expired items), with `inbox_count` |
| `Outbox` | `address` | same |
| `ReceivePolicy` | `address` | effective policy + `is_default` |
| `PendingClassOwner` | `class_id` | `PendingClassOwner`, or not-found when expired |
| `PublicMintQuote` | `class_id, buyer, quantity` | total price under the curve, `unit_price`, `max_unit_price` (what `max_price` must cover), fee, deposit, remaining per-address allowance, mint-window state |
| `MediaProposals` | `class_id, token_id` | `[]MediaProposal` |
| `Edition` / `Editions` | `class_id, edition_id` / `class_id` | `EditionView` |
| `Balance` | `class_id, edition_id, owner` | `BalanceView` with `claimable` retro funding |
| `BalancesByOwner` / `EditionHolders` | `owner` / `class_id, edition_id` | `[]BalanceView` |
| `UnitListing` / `UnitListings` | `listing_id` / `class_id, edition_id` | `UnitListing` (expired listings filtered) |
| `CraftRecipes` | `class_id` | `[]CraftRecipe`, `locked` |
| `Rental` / `RentalOffer` / `RentalsByUser` | `class_id, token_id` / same / `user` | `Rental` / `RentalOffer` (both not-found once expired) / unexpired `[]Rental` |
| `RentalOffers` | optional `user` | unexpired `[]RentalOffer`; with `user`, only offers addressed to that user (alias-aware), otherwise all including open ones |
| `Children` | `class_id, token_id` | direct children, `contents_hash`, `descendants` |
| `HarbergerQuote` | `class_id, token_id` | state, `current_price`, `tax_per_period`, `foreclosed`, `for_sale` |
| `Offer` / `Offers` / `OffersByBidder` | `offer_id` / `class_id, token_id` (0 = collection offers) / `bidder` | `Offer` (expired offers filtered) |
| `Auction` / `Auctions` | `auction_id` / optional `class_id` | `Auction` with `min_next_bid` |
| `AuctionsBySeller` | `seller` | the seller's unsettled `[]Auction`, ended-but-unsettled ones included (alias-aware) |
| `Inscription` / `InscriptionByHash` | `id` / `hash` | `Inscription` (the record, never the bytes) |
| `InscriptionBody` | `id` | `data`, `content_type`, `hash`, `withheld`; `data` is empty and `withheld` true when the answering node's operator does not serve the file (§7.28); the chain itself never withholds one |
| `Inscriptions` / `InscriptionsByInscriber` | pagination / `inscriber` | `[]Inscription` (alias-aware for the inscriber) |
| `NextClassId` | — | the id the next `MsgCreateClass` assigns (pass it as `expected_class_id` when the id is bound into data, e.g. a blind-mint commitment) |

Every `TokenView` also carries `displayed_metadata` and `display_source` (`stored` / `schedule` / `media_version` / `renderer` / `unrevealed`), `render_error` when a renderer fell back, `expired`, and `seed` for revealed generative classes (§7.17). Only the single-token `Token` query evaluates renderers, and only it fills `contents_hash` (tokens holding nested tokens), `user` (rented tokens; empty once the rental's term is over, even before the EndBlocker ends it) and `harberger_price`; the `Token` response also carries the token's `auction` while it is auctioned. `InboxItem` gains `unit_class_id`, `edition_id` and `amount` for unit items, whose `class_id` is 0 and `token_id` the pending id.

Queries never write state. Expired records the EndBlocker has not yet drained (pending items, listings, unit listings, offers, rental offers and rentals) are filtered from query responses. Auctions are the exception: an auction past `ends_at` is still returned until it settles, because anyone may settle it (`MsgSettleAuction`) and clients need it to do so; compare `ends_at` with block time to tell it apart.

---

## 7. Business Logic

### 7.1. Ownership Move

The single internal function `moveToken(token, newOwner)` is the only code path that changes `Token.owner` on an existing token. It requires `lock == NONE` (the caller clears any lock first), deletes `TokensByOwner[(old, class, id)]`, writes `TokensByOwner[(new, class, id)]`, and sets the owner. Transfers, inbox acceptances and purchases all go through it. Token creation (mint, pending-mint acceptance) writes the owner index through the single `createToken` function. The §13 owner-index invariant catches any write that bypasses both.

### 7.2. Locks

A token holds **at most one** lock:

| Lock | Set by | Cleared by | While set, rejects |
|------|--------|-----------|---------------------|
| `LISTED` | `MsgList` | `MsgDelist`, `MsgBuy`, listing expiry, burn (implicit delist) | `MsgTransfer`, `MsgList` |
| `PENDING_TRANSFER` | `MsgTransfer` to an inbox | accept, reject, cancel, expiry | `MsgTransfer`, `MsgList`, `MsgBurn` |
| `RENTED` | `MsgAcceptRental` | `MsgEndRental`, rental expiry, revocation or expiry burn (implicit) | `MsgTransfer`, `MsgList`, `MsgBurn`, `MsgNest`, a second rental, `MsgDetach` of anything in its tree |
| `NESTED` | `MsgNest` | `MsgDetach`, destruction of the parent, revocation or expiry burn of the child (implicit) | `MsgTransfer`, `MsgList`, `MsgBurn`, rentals |
| `AUCTION` | `MsgStartAuction` | settlement (`MsgSettleAuction` or the EndBlocker), `MsgCancelAuction` before the first bid, burn, revocation or expiry burn (implicit, refunding the high bid) | `MsgTransfer`, `MsgList`, `MsgBurn`, `MsgAcceptOffer`, rentals, `MsgNest` |

Metadata edits and freezes do not depend on lock state. Buyers pin `expected_metadata_hash` instead (§12.2). Every lock has its record (`Listing` / `PendingTransfer` / `Rental` / `Token.parent` with its `Children` entry / `Auction`), and the reverse holds too (§13). A nested tree's root carries the tree's lock: while the root is listed or pending, nothing in the tree can be detached, and while it is rented nothing can be detached but more can be nested.

### 7.3. Identifiers

- **Class ids** are sequential `uint64`. They are not names, so there is nothing to squat. `name` and `symbol` are deliberately **not unique**: two classes may both be called "Phoenix". Clients must show the class id and the owner's `x/name` handle next to a class name, and must not treat a matching name or symbol as proof of identity (§12.6).
- **Token ids** are sequential `uint64` per class, starting at 1, never reused. The canonical reference is `<class_id>/<token_id>`.
- There are no caller-chosen string ids anywhere. That rules out collisions, Unicode confusables and injection into keys.

### 7.4. Supply Rules

- `max_supply` counts tokens **ever issued** (§3.1), so burning cannot be used to mint past an edition size.
- Lowering is one-way. `0 → N` is allowed (capping an open class). `N → 0` and `N → N+k` are not.
- `minting_closed` is one-way and stops all future mints. It is the strongest commitment an issuer can make after creation.

### 7.5. Issuer Powers (what holders must check)

| Power | Controlled by | Can it be given up later? |
|-------|---------------|---------------------------|
| Edit class metadata | `metadata_frozen` | Yes: freeze (one-way) |
| Edit token metadata | `flags.token_metadata_mutable` | Yes: freeze the class (all tokens), or freeze one token (the issuer **or the holder** can) |
| Mint more | `max_supply`, `minting_closed` | Yes: lower the cap or close minting |
| Revoke | `flags.burn_authorization` (soulbound only) | No: fixed at creation |
| Change royalty | `royalty_bps` | Only downward |
| Block transfers | `flags.transferable` | No: fixed at creation; cannot be toggled |

Issuers can never move a holder's token, list it, or stop its transfer. Clients should show "Frozen", "Closed supply", "Revocable" and (for `ISSUER`) "Cannot be discarded" badges from these fields.

### 7.6. Receive Policy Resolution

**Trusted sender.** A sender is trusted when it is either:
- an active `x/rep` member (any trust level), or
- a **council-body policy address**: the gov authority, or the policy address of one of the three councils (Commons, Technical, Ecosystem) or of one of their standing committees.

This needs a new, narrow commons helper, `IsCouncilBodyPolicy(ctx, addr) bool`, implemented as `IsCouncilOrCommitteePolicy` over each council and standing committee. It deliberately does **not** use `IsGroupPolicyAddress`, which also matches every sub-group a council registers, including groups with arbitrary members.

**Resolution.** Given a sender (transfer `sender` or mint `minter`) and a recipient:

1. The effective policy is the stored one, or `default_receive_policy` if none is stored.
2. `OPEN` → accept. `MEMBERS` → accept if the sender is trusted, otherwise inbox. `INBOX` → inbox.
3. Purchases (`MsgBuy`) and public mints (`MsgPublicMint`) always deliver directly, because the recipient is the signer.
4. A `MsgMint` of a `burn_authorization = ISSUER` class to anyone but the minter always goes to the inbox, overriding steps 1 and 2: the holder could never burn it, so it needs their consent (§3.2).

**Inbox caps.** An inbox item is refused (`ErrInboxFull`) when either cap is reached:
- `PendingPairCount[(origin, to)] ≥ max_pending_per_pair`, where origin is the sender address or `"class/<id>"` (§3.7);
- `InboxCount[to] ≥ max_inbox_per_recipient`.

Each item burns `inbox_fee` from the signer and expires after `pending_ttl`. Trusted senders never touch the inbox under `MEMBERS`, so filling a victim's inbox cap blocks only other untrusted senders. That is the intended outcome for an address under attack.

### 7.7. Sale Settlement

For a sale price `P` (an `Int` in the bond denom):

```
fee       = floor(P × sale_fee_bps / 10000)
royalty   = floor(P × min(class.royalty_bps, params.max_royalty_bps) / 10000)
proceeds  = P − fee − royalty            // ≥ 0 because the hard bounds keep max_royalty_bps + sale_fee_bps ≤ 3500
```

- `fee` → the community pool via `FundCommunityPool(ctx, fee, buyer)`, which x/split distributes. Skipped when 0.
- `royalty` → divided across `class.royalty_recipients`: each share is `floor(royalty × weight_bps / 10000)` and the remainder goes to the first share, so the shares sum to `royalty` exactly. Zero shares are skipped, and a share is paid even when its recipient is the seller.
- `proceeds` → the seller. Skipped when 0.
- Rounding dust stays with the seller. Integer math only, no `LegacyDec`.
- The royalty is clamped to the **current** `max_royalty_bps`, so governance can lower the ceiling for existing classes without a migration.
- Payments go directly from the buyer via `SendCoins`, and the module account never holds sale funds.
- If a royalty recipient has become a blocked address (impossible through this module's own validation, but checked anyway), its share is paid to the seller instead and `artifact_sold` records `royalty_redirected = true`. A sale never fails because of the issuer's routing.

**Nonce.** `listing_seq` lives on the token and only ever grows, across delist and relist too. A signed `MsgBuy` can therefore never match a later listing of the same token, even at the same price.

### 7.8. Royalties Are Market-Only

A royalty is collected only when a token is sold through `MsgBuy`. A `MsgTransfer` carries no price, so the chain cannot tell a gift from an off-chain sale, and it does not try. The spec says so openly instead of pretending to enforce it:

- Clients describe royalties as "paid on sales through the Spark Dream market".
- Off-chain sales settled with `MsgTransfer` pay no royalty.
- There is no transfer tax on NFTs, unlike DREAM's 3%. A tax on gifts and wallet moves would hit honest users, and anyone could avoid it by moving tokens without the market.

### 7.9. Metadata Rules and Media Labels

Every metadata string (class `name`, `symbol`, `description`, `uri`, `uri_hash`, `token_uri_base`; every `TokenMetadata` field; attribute keys and values; the revoke `reason`):

1. Valid UTF-8 within its length limit, with no control characters except `\n` and `\t` in descriptions.
2. **No data URIs anywhere.** `x/common` `ContainsDataURI` (the rule in [content-scanning.md](content-scanning.md) §3.2) rejects them at validation (`ErrInlineData`), as `x/collect` does. Media is always referenced, never embedded in a metadata field. The one way to put an image on chain is an inscription (§7.28), which a `uri` then references like any other file.
3. `uri` and `token_uri_base` must be absolute URIs whose scheme is in `allowed_uri_schemes` (default `ipfs`, `ar`, `https`). A `uri` may instead be exactly `inscription:<id>` (§7.28); that scheme is compiled, cannot be listed in the param, and is refused in `token_uri_base`. Also refused: userinfo (`user@host`), non-ASCII or IP-literal hosts (so no homoglyph or internal-network hosts), and whitespace.
4. `uri_hash`, when set, is exactly 64 lowercase hex characters. Clients that fetch `uri` should verify it and warn on mismatch. Content-addressed schemes (`ipfs`, `ar`) are self-verifying.
5. Attribute keys match `[a-z0-9_]{1,max_attribute_key_length}` and are unique within a token.

**Media labels.** Class, token and edition carry `media_flags` and `media_rules_version`, computed on every write and recomputed for every imported record in `InitGenesis` (the file's labels are never trusted). `MEDIA_FLAG_EXTERNAL_URI` is set when `uri` is set, or, for a class, when `token_uri_base` is set. `INLINE_DATA` can never occur, because data URIs are rejected. An `inscription:<id>` uri sets `EXTERNAL_URI` like any other: the flag says a structured uri field is set, and clients tell the two apart by the scheme.
- The labelling helpers are **new code**: `LabelNftClass` / `LabelNftToken`. Put them in `x/common/types/media_labels.go` beside `LabelBody`, or keep them in `x/artifact/keeper/media_labels.go` as collect keeps its private `applyItemMediaLabels`.
- NFT records belong in the **URI-only, not-withheld** category of [content-scanning.md](content-scanning.md) §3, like collect items. On-chain text is always returned; clients follow §6 (fetch media only after a clean scanner verdict).
- The reference scanner lists these addresses itself (`cmd/contentscan/artifacts.go`, content-scanning §5.1). A client may also treat an `ar://` address as cleared when it is the permanent copy x/storage records for the file `uri_hash` names: a copy is made only of a scanned file. A held or removed verdict for the address still wins.
- Do **not** add NFT kinds to `sparkdream.common.v1.ContentType`. That enum describes body *encodings* (TEXT, GZIP, IPFS…), not record kinds. Scanners identify NFT records by module and record id.

### 7.10. Content License

Spark Dream content is CC0 ([content-license.md](content-license.md)), and an NFT does not change that:

- On-chain metadata (names, descriptions, attributes) is published content and is CC0, like any other record.
- **Referenced media must also be CC0 or already public domain.** `MsgCreateClass` and `MsgMint` require `accepted_content_license = "CC0-1.0"`, mirroring `MsgAcceptInvitation`. The signer affirms that the work is theirs to dedicate or is already public domain. Public mints carry no new media (they use class metadata), so they need no affirmation.
- **A token is not a copyright.** Holding `7/42` means holding the token: its provenance, its place in the class, its resale value, and whatever off-chain perks an issuer attaches. Anyone may copy, print or remix the image. Clients state this on every token page.
- No field selects a license. New content surfaces must not introduce license choices (CLAUDE.md). The `ContentLicense` query covers this module unchanged.

The chain cannot remove content minted without the right to dedicate it (§7.11). The member who minted it answers for it through x/rep member reports.

### 7.11. Moderation

`x/artifact` has no on-chain moderation. No message, council, committee or bonded role hides, withholds, scrubs or deletes a class, a token, an edition or an inscription. Queries return what is stored, and no handler checks a moderation status, because none exists.

**Why.** A token is worth holding only if nobody, a moderator included, can take its content away afterwards. A hide that blanks a token's metadata, or a scrub that erases it, is a power over every holder's property. Deleting content from state would not remove it either: the transaction that carried it stays in block history, and any archive node can replay it.

**What stands in its place.**

- **Entry gates.** Creating a class needs a trust level and burns a fee (§5.1.1). Every live token holds a SPARK deposit. A token from a sender the recipient does not trust waits in a capped inbox that burns a fee per item (§7.6); the default receive policy is `MEMBERS`. Inscribing needs a trust level, is capped in size and count per day and burns a per-byte fee (§7.28).
- **Scanner verdicts.** `content-scanner` operators judge artifact media (class, token and edition `uri`, and inscriptions) and publish signed verdicts ([content-scanning.md](content-scanning.md)). Clients show media only after a clean verdict. On-chain text (names, descriptions, attributes) is always returned; a client may filter what it displays.
- **A node's own takedown list.** An operator may stop their node serving the bytes of listed inscriptions (§7.28). This is node-local and never consensus.
- **Accountability of the person.** Issuers and inscribers are named members. Abuse and impersonation are handled by x/rep member reports, which act on the member's position, not on the content. Bad content and impersonating classes cannot be removed from the chain.

**What the upgrade did with old hides.** Earlier releases let content sentinels and the Commons Operations Committee hide classes, tokens and editions, with appeals to an x/rep jury. The x/artifact v1 → v2 migration (`MigrateRemoveModeration`, in the `artifact-inscriptions` upgrade) removed that state:

- DREAM a sentinel had reserved on a hide that was still open (`PENDING`) went back to their bond, best effort. That hide counts neither as upheld nor as overturned in the sentinel's record.
- Every hide record, its indexes, the daily hide counters and the two class queues a hide filled were deleted.
- A class, token or edition that was hidden shows again. The stored status is no longer read and leaves the store the next time the record is written.
- Metadata that a standing hide had already scrubbed stays erased: the chain no longer has it.
- A listing or auction that a hide cancelled stays cancelled. The holder lists again.
- An x/rep appeal of a hide that was still open was closed as `OVERTURNED` and the appellant got the whole appeal bond back (x/rep `OverturnOpenAppeals`): the hide it contested was gone. Left open, it could still have been upheld or have timed out, and burned half of that bond. No sentinel was slashed and no outcome was recorded for one. A jury already seated on such an appeal finds it closed when it tallies; its jurors are paid as usual.

In the same upgrade, x/commons v6 → v7 removed `MsgHideContent` and `MsgUnhideContent` from every stored group allowlist. The same migration gives every council and committee the artifact issuer messages (§7.14). x/rep keeps `GOV_ACTION_TYPE_ARTIFACT_HIDE` and the `RoleActivity` kinds `artifact_hide` and `artifact_appeal_filed` for existing records and counters, with no target registered. x/rep's `MsgAppealGovAction` still refuses the type. The retired messages and record types are in §5.5 and §3.10.

### 7.12. EndBlocker

Ordered passes, each capped at `max_expirations_per_block` and walking an ordered index, so each pass is O(cap):

1. **Pending expiry.** For `PendingExpiry` entries with `expires_at ≤ now`, resolve as expired (§5.3.2).
2. **Listing expiry.** For `ListingExpiry` entries with `expires_at ≤ now`, delete the listing and clear the lock.
3. **Pending owner expiry.** For `PendingOwnerExpiry` entries with `expires_at ≤ now`, delete the proposal.
4. **Rental expiry**, **rental offer expiry** and **unit listing expiry** (rentals end before token expiry runs, so an expiring rented token is free first).
5. **Token expiry** (§7.19) and the **release queue** (§7.15).
6. **Harberger tax** (§7.24): take each due RecurringPull pull in its own cached context; a failure forecloses the token, a pull session defers (its per-day ceiling) is re-queued for the next UTC day.
7. **Offer expiry** (refund the escrow) and **auction settlement** (§7.27) for auctions whose `ends_at` has passed.

Pending unit items expire through pass 1.

No pass is needed for safety. Every message checks expiry at use, so a backlog only delays the release of locks, deposits and records. The owner of an expired item can always resolve it directly (`MsgDelist`, `MsgCancelOutgoing`, `MsgRejectIncoming`).

Each record is processed in a cached context. A failure is logged, emits `artifact_expiry_error`, and skips that record by moving its index entry to a `FailedExpiry` set for manual inspection, so it never blocks the queue. The EndBlocker never halts the chain. Two passes recover instead of only dropping the entry, in a second cached context: a failed auction settlement ends the auction unsold (the high bid is refunded and the token unlocked, reason `settlement_failed`), and a failed Harberger pass (a store error, not a failed pull, which forecloses) re-queues the token one `tax_period` later, so tax and foreclosure never stop for good. Only if that fallback fails too is the entry dropped.

The class queue (`ClassReleaseQueue`) never drops its cursor on a failure, and the pass reads at most `max_expirations_per_block` queued classes, so its cost stays O(cap) however many classes are queued. A failed write of a queue cursor is logged, recorded in `FailedExpiry` as `(queue, "class/<id>")` and emitted as `artifact_expiry_error`. Each token visit runs in its own cached context, so a failure rolls back only that token. The first failure of a token records `(queue, "class/token")` in `FailedExpiry` and holds the cursor at it, so the next block retries; a token that fails again on that retry is skipped (its record stays) so a permanent fault cannot stall the rest of the class, and a retry that succeeds clears the record. A skipped generative-mint escrow stays on the token's `paid` (still counted by the escrow invariant) and is released when the token is burned. Every pass reads its due index through one helper that logs an iterator or key-decode failure (`artifact endblock: due index ...`) instead of silently skipping the pass.

### 7.13. Delegation (x/session)

There are no NFT-native approvals. To let another key act for them, a holder grants an `x/session` SessionKey scoped to specific message types.

The session ceiling (`max_allowed_msg_types`) and active list (`allowed_msg_types`) gate **both** SessionKey execution and ScheduledOneshot `Exec`; there is no separate oneshot allowlist. So anything put in the ceiling can also be scheduled to fire later. The genesis allowlist (`DefaultAllowedMsgTypes`, [x/session/types/params.go](../x/session/types/params.go)) carries these `x/artifact` messages; [x/session/types/artifact_allowlist_test.go](../x/session/types/artifact_allowlist_test.go) walks the artifact Msg service and fails when a message is added without a decision here:

| Delegable | Message types | Why |
|-----------|---------------|-----|
| **Yes**: game-server and issuer ergonomics | `MsgMint`, `MsgIssue`, `MsgMintUnits`, `MsgUpdateToken`, `MsgRedeem` | A game server or door scanner works on a key the account does not keep at home. Mints take deposits from the granter, only into classes it owns or mints for. A deposit paid through `MsgExecSession` records the granter as `deposit_payer` (on the token, pending mint, balance record or pending units) and is refunded to the granter whoever burns, revokes, expires or empties the record, so a leaked key cannot mint to an address it controls and burn for the granter's SPARK. What a leaked key can still do until the grant is revoked is lock the granter's balance in deposits and burn inbox fees. `MsgUpdateToken` and `MsgRedeem` move no funds and never change ownership |
| **Yes**: inbox triage | `MsgAcceptIncoming`, `MsgRejectIncoming`, `MsgSetReceivePolicy` | Moves nothing out of the account. A leaked key can accept unwanted tokens or reject wanted ones (the sender can resend). The recipient pays nothing to accept; a HOLDER-burnable token can be burned for its deposit, but an ISSUER or NEITHER token (a soulbound record) stays attached to the granter until its issuer revokes it, or for good. Accepting a soulbound or consent-required delivery through a session key is allowed by decision: the session key is the holder's own delegated key |
| **Yes**: presentation | `MsgProposeMedia`, `MsgAcceptMedia`, `MsgRejectMedia`, `MsgSetDisplayedMedia` | Stored metadata never changes and no funds move |
| **Yes**: game play | `MsgNest`, `MsgDetach`, `MsgEndRental` | Equipment moves within one owner's tree; a renter can hand an item back |
| **Yes**: undo and claims | `MsgDelist`, `MsgDelistUnits`, `MsgCancelRentalOffer`, `MsgCancelOffer`, `MsgCancelOutgoing`, `MsgClaimEditionRewards` | Withdrawing an offer or listing returns the granter's own token, units or escrow to it; claims pay the granter |
| **Yes**: inscribing | `MsgInscribe` | The exception to the burned-fee rule below. The message carries the whole image (up to `max_inscription_bytes`, base64 in an amino sign document), and a hardware wallet signs only a few kilobytes, so a member on one could not inscribe a larger file at all. The trust gate, the daily quota and the fee are the granter's and the record names the granter as inscriber. The burned fee is debited from the key's `max_spark_per_exec` / `max_spark_total` budget when the granter set one (x-session-spec §8); without one a leaked key can burn at most `max_inscriptions_per_day` × the fee of a full-size file a day. Nothing bounds permanence: a file a leaked key inscribes stays on chain under the granter's name for good, so the grant should be short, name this type alone and carry a SPARK budget. On a running chain the x/session v3 → v4 migration admits it (`ArtifactInscribeMsgTypes`) |
| **No** | Every other `x/artifact` message | Anything that sells, buys, prices, bids, transfers, burns, freezes, reveals, renews, burns a fee (`MsgCreateClass`, `MsgCreateEdition`) or reroutes payment needs the owner's key |

For bulk issuance, a class owner adds a dedicated **minter key** to the class (`MsgSetMinters`). That key pays deposits from its own balance, so the exposure is limited to what it holds, and the owner can remove it at any time.

### 7.14. Council-Owned Classes

A council or committee policy can own a class: for example, the Commons Council issuing "Season 3 Initiative Contributor" badges, or a committee marking a milestone, created by a proposal of that body (§5.1.1). A proposal can only execute messages in its policy's `PolicyPermissions.allowed_messages`. All nine bodies x/artifact accepts as a council body (`IsCouncilBodyPolicy`: the Commons, Technical and Ecosystem Councils and each one's Operations and Governance Committee) hold the same set, `ArtifactIssuerMsgs` in [x/commons/keeper/migrations.go](../x/commons/keeper/migrations.go):

| Messages | Use |
|----------|-----|
| `MsgCreateClass`, `MsgSetMinters`, `MsgCloseMinting`, `MsgLockRoyalty` | Create and run a class |
| `MsgMint`, `MsgIssue`, `MsgRevoke`, `MsgCancelOutgoing`, `MsgRedeem`, `MsgRenew` | Issue, revoke, redeem and renew its tokens |
| `MsgReveal`, `MsgRevealSeed`, `MsgProposeMedia` | Blind and generative reveals, media versions |
| `MsgCreateEdition`, `MsgMintUnits`, `MsgRevokeUnits`, `MsgFundEdition` | Editions and retroactive funding of impact certificates |
| `MsgInscribe` | Inscribe an image for the class (§7.28) |

The Commons Operations Committee also holds `MsgUpdateOperationalParams`. The Commons Supervisory Board holds none of these and is not a council body.

The genesis bootstrap ([x/commons/keeper/genesis_bootstrap.go](../x/commons/keeper/genesis_bootstrap.go)) seeds the set on a new chain. On a running chain only the two Commons bodies held it, without `MsgInscribe`; the x/commons v6 → v7 migration grants the rest to all nine. `TestCouncilsCanRunArtifactBadges` pins the bootstrap lists against `ArtifactIssuerMsgs` and `TestMigrateV6ToV7GrantsArtifactIssuerMsgs` the migration. The e2e `test/artifact/council_inscribe_test.sh` runs it on a chain.

**The body pays.** The class creation fee, token deposits, inbox fees and the inscription fee are taken from the body's own policy address. They are burned or held by x/artifact directly, not spent through x/commons, so they do not count against `MaxSpendPerEpoch`. A body with no treasury share (the three Governance Committees have a funding weight of 0) can use the grant only after SPARK is sent to its policy address.

Routine issuance without a proposal per badge: the owning council passes **one** proposal executing `MsgSetMinters` to add a bot minter key, or the Operations Committee policy, and later removes it the same way. Beyond minting as a listed minter, the Operations Committee has no power over a class it does not own. In particular, only the class owner can revoke.

**Group deletion.** If `MsgDeleteGroup` removes a council body that owns classes, those classes have no one left to manage them. Their tokens remain fully owned and transferable by their holders. Before deleting a group, transfer its classes with `MsgProposeClassOwner` (the implementation should make `MsgDeleteGroup` warn when the policy owns classes). The same applies to tokens and inbox items held by the policy address.

---

### 7.15. Commit-Reveal (Blind and Generative Mints)

A class with `reveal.kind != NONE` escrows every public-mint price on the token (`Token.paid`) instead of paying the class, so a collector who never gets a reveal is made whole.

- **Blind metadata.** The creator commits a Merkle root over `leaf = SHA-256(0x00 || be64(class_id) || be64(token_id) || salt || SHA-256(metadata))`, with nodes `SHA-256(0x01 || min(a,b) || max(a,b))` (sorted pairs, so a proof is just sibling hashes). Minters mint empty metadata (`ErrInvalidReveal` otherwise), tokens carry `unrevealed = true`, `MsgUpdateToken` and `MsgProposeMedia` are refused until `MsgReveal`. A reveal validates the metadata (§7.9), binds it to that token id (no swapping between tokens) and releases the escrow: sale fee at the current rate to the community pool, the rest to `payout_address`. `cmd/artifactcommit tree` builds the root and proofs off-chain. Because every leaf binds the class id, the creator builds the tree for the id the class is about to get (`NextClassId`) and sets `MsgCreateClass.expected_class_id` to it: if another class is created first, the create fails with `ErrClassIdMismatch` (before the fee is burned) instead of producing a class whose tokens could never reveal.
- **Generative seed.** The creator commits `SHA-256(seed)`; tokens carry their stored metadata, and every token's seed `SHA-256("sparkdream/artifact/seed/v1" || seed || be64(class) || be64(token))` becomes visible once `MsgRevealSeed` lands. Ids are sequential and the seed unknown, so neither side can pick rarities (no oracle randomness). Payouts drain through `ClassReleaseQueue`.
- **Deadline.** After `reveal.deadline`, while the token (blind) or the class seed (generative) is unrevealed, `MsgBurn` by the holder refunds `paid` **and** the deposit. Before the deadline a voluntary burn releases `paid` to the class. `MsgRevoke` and expiry burns always refund `paid` to the holder. The escrow invariant (§13) counts `paid`. **A late reveal does not take the refund back.** `MsgReveal` and `MsgRevealSeed` stay allowed after the deadline (holders of free-minted tokens still want their metadata or seed), but the escrow they unlock then belongs to the holders: a blind token revealed late refunds `paid` to its holder at once, and a seed revealed late (`artifact_seed_revealed` with `late = true`) makes the release queue refund every token's `paid` to its holder (`artifact_payment_refunded`, reason `late_reveal`) instead of paying the class; a holder burn between the late reveal and the queue's visit refunds the same. The class is paid only for reveals that land before the deadline it set.

### 7.16. Renderers

A class may name a Gno package that `x/gnovm` evaluates **at query time** (never in a tx) to produce the displayed metadata. Checked once, at `MsgCreateClass`, against the package `x/gnovm` has stored:

1. a pure `p/` path (`gnolang.IsPPackagePath`), not `private` in `gnomod.toml`, importing no `r/` or `e/` path;
2. `func Render(classID uint64, tokenID uint64, seed string, blockTime int64, height int64) string` exported;
3. `source_hash == RendererSourceHash(files)`: SHA-256 over the `.gno` files sorted by name (`name || 0 || body || 0`). Module files are excluded because `x/gnovm` rewrites them on deploy. `cmd/artifactcommit source-hash <dir>` computes it.

Gno refuses to redeploy a public package path, so the code a collector read at purchase is the code that runs. The `Token` query calls `Render(class, token, seed, blockTime, height)` through the narrow `GnoVMKeeper` adapter (late-wired in `app.go`; without it renderer classes cannot be created, `ErrRendererUnavailable`), with panics recovered. Each evaluation runs under a renderer gas budget of 10M (`renderMaxGas` in `app/gnovm_adapter.go`, sent as the gnovm `Query/Eval` `max_gas`) instead of the VM's 3B query cap; the VM charges one gas per byte of peak allocation, so the budget also bounds memory to about 10 MB. A renderer that runs out falls back to stored metadata with `render_error`. The adapter further bounds what a public RPC can be made to spend: at most two renders run at once (a query that finds them busy falls back the same way), and every result, a failure included, is cached for the block height it was computed at, so repeating a `Token` query costs one evaluation per block. The output must be `TokenMetadata` JSON under `MaxRenderOutputBytes` and pass §7.9; otherwise the view falls back to stored metadata and reports `render_error`. The operational `renderers_enabled` switch turns evaluation off chain-wide. A renderer declared with `state_version = 1` exports `func RenderState(classID uint64, tokenID uint64, seed string, blockTime int64, height int64, state string) string` instead and receives the token's own state as a versioned JSON document: `{"v":1, owner, minter, minted_at, expires_at, redeemed_at, lock, user, parent, descendants, displayed_version, class_supply, class_burned, owner_member, owner_trust_level}` (the last two read from x/rep). `state_version = 2` passes v1's fields in v1's order followed by `season_number`, `season_status` (the current x/season season), `owner_season_level`, `owner_season_xp` (the owner's season profile; zero without one), `children` (direct children as `"class/token"`) and `contents_hash` (§7.23; empty for a token holding nothing). x/season is read through a late-wired `SeasonKeeper` adapter (`app/artifact_season_adapter.go`). Each version's field set is frozen once shipped, so a renderer reads exactly what it declared at creation; new state ships as a new version, and `MsgCreateClass` refuses a version above `MaxRenderStateVersion`. Passing state as an argument needs no gnovm release.

The adapter evaluates through the x/gnovm module's `Query/Eval` handler on the app's query router, not through a second keeper copy: Gno keeps preprocessed package nodes only in the memory of the VM that loaded them (rebuilt at VM initialisation, never persisted), so a second VM could not evaluate a renderer deployed after it started.

### 7.17. Query-Time Display

Stored state never changes for a schedule or a media choice. `TokenView.displayed_metadata` is chosen, in order: the holder's `displayed_version` (`media_version`), the renderer (`Token` query only), the schedule stage with the largest `from_time <= block time` (`schedule`), else the stored metadata (`stored`). Unrevealed tokens show nothing (`unrevealed`). `metadata_hash` still pins the stored metadata only, so `MsgBuy`/`MsgAcceptIncoming` pins are unaffected; clients show the schedule, the renderer path and hash beside the token. `media_flags` is the OR over stored metadata, every stage and every accepted version.

### 7.18. Price Curves

`UnitPrice(policy, public_minted, now)`: `FIXED` = `price`; `LINEAR_SUPPLY` = `price + price_step × public_minted`; `DUTCH` = linear fall from `price` at `start_time` to `floor_price` at `end_time` (floor division on the drop, clamped outside the window). A batch prices each token in turn; `MsgPublicMint.max_price` must cover the most expensive one. Once the curve has **opened** (`public_minted > 0`, or `public_mint_enabled` with `start_time` reached) `MsgSetMintPolicy` may change `per_address_limit` and `public_mint_enabled` but no pricing field (`ErrMintPolicyLocked`). This holds for `FIXED` too: an opened fixed price can neither be changed nor switched to a curve, so the early buyers' price is the price that runs. Soulbound classes run no curve.

### 7.19. Expiry

A token of an expiring class gets `expires_at = minted_at + term` (pending mints: at acceptance). `MARK`: the token stays, `TokenView.expired` is set, it cannot be listed, bought or redeemed, but can be transferred or burned, and renewed at any time. `BURN`: indexed in `TokenExpiry`; the EndBlocker pass `expireTokens` cancels a pending transfer, removes a listing, burns the token and refunds the deposit (and any escrowed price) to the holder. Renewals re-index; a stale index entry (expiry moved) is dropped when visited.

### 7.20. Editions

An edition is one semi-fungible token id whose identical units are held as balances. The parallel store (`Editions`, `Balances`, `PendingUnits`, `UnitListings`) never touches `Token`, so every UNIQUE code path is unchanged.

- **Supply.** `edition.supply` is the units in balances (free or locked), `reserved` the units in pending mints, `burned` the units destroyed; `max_supply` caps their sum and may only be lowered. `class.supply` counts editions, `class.max_supply` caps them, and editions share the class id space with nothing else.
- **Deposits.** Every balance record holds `token_deposit`, paid by whoever created it (minter, sender, buyer, crafter) and refunded to whoever empties it. An emptied record is deleted, with its deposit and unclaimed rewards paid to its holder. The edition record itself burns `token_deposit` as a fee. N units cost one record and one deposit per holder, not N.
- **Locks.** Units in listings and pending transfers move from `amount` to `locked`; they keep earning rewards for the holder.
- **Flags.** Soulbound EDITIONS classes cannot transfer or list units; `ISSUER`/`HOLDER_OR_ISSUER` allow `MsgRevokeUnits`; `ISSUER`/`NEITHER` force the inbox for every mint and transfer to someone else.

### 7.21. Impact Certificates and Retro Funding

An edition with a claim is an impact certificate: a share-divisible record of a piece of work (scope, contributors, period), optionally tied to a completed x/rep initiative. Funders buy units on the market; retroactive funders (anyone, or a council by proposal) later reward the holders.

- `MsgFundEdition` adds `floor(amount × 10^18 / supply)` to `reward_per_unit`; the division dust stays in the module account. Each balance accrues `(reward_per_unit − reward_debt) × (amount + locked) / 10^18`, settled into `unclaimed` before every change to its units, so units moved after a funding never take what their previous holder earned.
- **DREAM never touches a certificate** (§12.8). Funding is SPARK only (`ErrDreamNotAccepted`); x/season's DREAM retro rewards reach a certificate only as a nomination (`artifact/certificate/<class_id>/<edition_id>`), paid to the certificate's creator (the content's author, as for any other nominated content), never to the holders.
- x/rep integration is pull-based: artifact reads the initiative through `RepKeeper.GetInitiative`; x/rep never calls artifact.

### 7.22. Rentals

A rental is a time-limited user right on one token without moving ownership, the right an off-chain app checks ("may this address play this item"). It rides the single-lock model as `TOKEN_LOCK_RENTED`: while set the token cannot be transferred, listed, burned, nested or re-rented, and the owner cannot end it early unless the offer said so, so a renter always gets what they paid for. Rentals sit in `Rentals` with `RentalsByUser` and an expiry index; the EndBlocker ends them. A rental never outlasts an expiring token or anything nested in it, and an expiry burn or revocation never needs to wait for it: `destroyToken` ends the rental first. Payments settle like sales (fee, royalty, owner proceeds).

### 7.23. Nesting

A token can own other tokens: a game character holding its equipment. The whole tree shares one owner and moves as one through `moveToken`, which re-indexes every descendant; children hold no fungible value, so §1.2 is untouched.

- A nested child is `TOKEN_LOCK_NESTED` with `parent` set; every ancestor's `descendants` counts it, and the `Children` index lists each token's direct children. Depth and tree size are capped by params (compiled ceilings 8 and 100), which bounds every tree walk.
- **Sales pin contents.** `ContentsHash` is SHA-256 over every descendant `class/token<parent:metadata_hash` line, sorted by (class, token), and `""` for an empty token. `MsgBuy` and `MsgAcceptRental` carry `expected_contents_hash`; a token holding anything refuses an empty or stale pin (`ErrContentsChanged`), and a listed tree cannot be detached from.
- **Burn and revoke.** Destroying a parent detaches its direct children to the holder as roots (grandchildren stay in their own parents); a nested token that is revoked or expiry-burned is detached first. Child deposits stay with the child.
- **Rented trees.** A child (or a tree) that would expire before the root's rental ends cannot be nested into a RENTED tree (`ErrNestNotAllowed`): the renter pinned what they rented and must not watch a later addition burn away mid-rental.
- **Soulbound.** A soulbound child can sit only inside non-transferable tokens, at every level, so nesting never makes it movable.

### 7.24. Harberger Tokens

Partial common ownership: the holder self-assesses a price, anyone may buy the token at that price at any time, and the holder pays a yearly tax on it to the community pool.

- **Tax.** `TaxPerPeriod(price) = ceil(price × tax_bps_per_year × tax_period / (10000 × 31,536,000))`. It is collected through an **x/session RecurringPull** from the holder to the artifact module address: `MsgSetHarbergerPrice` checks the grant (granter = holder, grantee = artifact module, ACTIVE, bond denom, amount ≥ tax, period = `tax_period`), the `HarbergerDue` EndBlocker pass claims each due period through `ClaimRecurringPullForGrantee` (the artifact module is in session's default `authorized_grant_creators`) and forwards it to the community pool. The holder's SPARK stays liquid until each pull.
- **Paid through, and re-assessment.** Each pull pays the period that starts at it, so a holder's tax is settled up to the next due pull of its grant, or, without one, up to the end of the grace period (or the start of a foreclosure). The state records the price that paid-through window was assessed at (`paid_price`: the arrival price for the grace period, then the price at each pull or up-front charge). A re-assessment may name a new grant, but its first pull must fall within one `tax_period` of now, and `MsgSetHarbergerPrice` charges up front, from the signer to the community pool (event attribute `arrears`, added to `tax_paid`), with `TaxFor(price, seconds) = ceil(price × tax_bps_per_year × seconds / (10000 × 31,536,000))`:
  - the time the new grant skips, from the paid-through point (or now, once foreclosed) to its first pull, at the **higher of the price held so far and the new price**, so swapping through a cheap intermediate price in the same block moves the due date for exactly the tax on the price actually held;
  - the rest of the window already paid for, from now to the paid-through point, at the **difference** between the new price and `paid_price` when the new price is higher, so lowering the price just before a pull (which then pays almost nothing) and raising it again inside the period that pull covered costs that period at the higher price.
  Nothing is held for less than the tax on it: a holder can lower the price for free, but never make time already paid for cheaper to hold at a higher one. Curing a foreclosure costs one period up front. The grace period is paid at the arrival price, so the first assessment of a minted token (which arrives at price 0) pays the rest of its grace at the assessed price, and a forced buyer's grace is free only at the price they paid.
- **Foreclosure.** A failed pull (revoked, paused, expired or underfunded grant) forecloses the token from its due time; so does the end of the grace period (one `tax_period` after the token arrived) for a priced token without a grant. The current price then falls linearly from the assessed price to zero over `foreclosure_duration`. A new grant cures it. An unpriced token inside its grace period is not for sale (`ErrNotForSale`). A pull x/session **defers** (its per-UTC-day `max_per_epoch` ceiling, `ErrTaxPullDeferred`) is not a failed pull: the token is re-queued for the first second of the next UTC day (`artifact_harberger_tax_deferred`) and never foreclosed for it. To keep that case rare the grant's `max_per_epoch` must cover two pulls (`≥ 2 × amount_per_period`), so a pull delayed into the day of the next one still goes through.
- **Arrivals.** A paid move (forced buy, accepted offer, settled auction) restarts the state for the buyer: priced at what was paid, no grant, one period of grace assessed at that price. A gift or accepted transfer settles nothing, so it hands the obligation on: the assessed price, `paid_price` and any foreclosure carry over, and the new holder's grace ends where the previous holder's tax was paid through (never more than one `tax_period` from now). Passing a token back and forth therefore never restarts the grace period. Public mints start at the mint price. Residual: two colluding holders can still restart grace with forced buys of each other at the assessed price; each one pays the sale fee and royalty on that price, and while the price is low anyone may buy the token.
- **Exclusions.** Soulbound, issuer-burnable, NEITHER, expiring, commit-reveal and EDITIONS classes cannot be Harberger classes; Harberger tokens cannot be listed, rented or nested; `market_enabled` stops forced buys.

### 7.25. Crafting

Burn a set of tokens to mint one new token (or units), under a recipe fixed on the target class. Recipes can be removed but never added after the first craft, so holders of the inputs know what their tokens can become. Crafting is minting: `minting_closed` and both caps apply. Inputs are burned through `destroyToken` (deposits to the crafter; an escrowed mint price follows §7.15), edition inputs through the unit debit path.

### 7.26. NEITHER Burn Mode

`BURN_AUTHORIZATION_NEITHER` makes a token permanent: neither `MsgBurn` nor `MsgRevoke` works. Since no deposit could ever come back, the module **burns** `token_deposit` at delivery as a non-refundable fee and records `deposit = 0` (a pending mint escrows it as usual and burns it on acceptance, or refunds it on rejection). Every mint and transfer to someone other than the signer waits in the recipient's inbox, whatever their policy. NEITHER classes may be transferable (the issuer cannot burn either), but refuse `EXPIRY_MODE_BURN`, commit-reveal, crafting inputs and Harberger. Edition balance records keep refundable deposits, since a holder can always empty a record by transferring.

### 7.27. Offers and Auctions

- **Escrow.** An offer's price and an auction's high bid are collected into the module account when made and leave it exactly once: to the seller side through §7.7 settlement (`settleSale` with the module as payer) or back to the bidder on cancel, expiry, outbid, abort or an unsellable settlement. §13 item 5 counts both.
- **Bidder protection.** Token offers pin metadata and contents like `MsgBuy`; collection offers cannot pin and so cannot buy a token holding nested tokens (contents pins fail closed). `MsgAcceptOffer` takes `expected_price`, so a seller cannot be front-run into a lower offer.
- **Minimum bid.** `MinNextBid` is the reserve before the first bid, then `ceil(high_bid × (10000 + min_increment_bps) / 10000)`, and always at least `high_bid + 1`.
- **Anti-sniping.** A bid that lands within `auction_extension` of the end pushes the end to `now + auction_extension`, so the last bidder always leaves the others a window to answer.
- **Expiring tokens.** An auction always ends at least `auction_extension` seconds before the earliest `expires_at` in the auctioned tree: `MsgStartAuction` refuses a later end, and the anti-sniping extension is capped at `expires_at − auction_extension` (it may be partial or nothing). The margin is the settling window: any block in it settles the auction while the token is live, so a late bid cannot turn the sale into an unsold settlement (`MARK`) or an expiry burn (`BURN`). Only if no block lands in that window does the expiry win, and then the high bid is refunded. A renewal during the auction moves the cap out.
- **Settlement.** At or after `ends_at`, a high bid buys the token if it is still sellable and the market is enabled; otherwise the bid is refunded and the token unlocks (`artifact_auction_settled` with `sold = false`, `reason` `no_bids` / `unsellable`). A burn, revocation or expiry burn aborts the auction and refunds the high bid first.
- **Not on Harberger or edition classes.** Harberger tokens are already permanently for sale (§7.24); edition units have unit listings (§5.8).

### 7.28. Inscriptions

- **What may be inscribed.** One still image inside the file profile x/storage already uses ([x-storage-spec.md](x-storage-spec.md), "The file profile"; `tools/fileprofile`): a PNG with 8-bit grey, RGB or palette pixels, no transparency, no interlace and no ancillary chunks but `sRGB`, or a baseline or progressive JPEG with 8-bit samples and nothing but a plain JFIF header. No metadata, no colour management, nothing after the end of the image. The pixels a scanner's model sees are the pixels a viewer sees, and nothing scriptable (SVG, HTML) can ever be inscribed. Clients re-encode an image into the profile before sending it.
- **Bounded checking.** Width and height are read from the header and capped at 2048 before the profile check runs, because that check inflates a PNG's pixel data; the handler refuses a file past `max_inscription_bytes` first, then charges gas for the check before it runs: one per byte, plus one per 16 pixels for a PNG. A JPEG's pixels are never decoded (its segments are walked), so its dimensions add no gas. A panic in the checker is a refusal.
- **Immutable, ownerless.** An inscription is CC0 like everything on the chain. Anyone may name anyone's inscription, and the inscriber keeps no power over it. This is what makes a token that names one safe to buy: the issuer can still change the token's `uri` while the metadata is unfrozen (§7.5), but nobody can change the image behind `inscription:<id>`.
- **Naming one.** `uri = "inscription:<id>"` is accepted wherever a `uri` is (class, token, edition, media version, schedule stage, recipe output, renderer output), in that one spelling: a positive decimal id without leading zeros. Where a signer chooses the uri now (`MsgCreateClass`, `MsgUpdateClass` when it changes the uri, `MsgMint` for the token's metadata and every stage of its schedule, `MsgIssue`, `MsgUpdateToken` when it changes the uri or its hash, `MsgProposeMedia`, `MsgCreateEdition`, `MsgAddCraftRecipe`) the inscription must exist (`ErrInscriptionNotFound`), and a `uri_hash` given with it must be the inscription's hash. Reveals and renderer output are checked for the spelling only, and a schedule stage is not checked again when it comes into view: their content was fixed earlier.
- **One per file.** The SHA-256 is unique for good.
- **Cost.** The fee is per byte and burned, with a compiled floor, so on-chain bytes are never free; the daily count per address bounds how fast one member can add state. There is no deposit: an inscription is never deleted, so there is nothing to refund.
- **Serving.** Records are returned by every inscription query; bytes only by `Query/InscriptionBody`. Clients fetch the body after a clean scanner verdict, as for off-chain media ([content-scanning.md](content-scanning.md) §6), verify it against `hash`, and display it as an image of the recorded `content_type`, never as a document.
- **No moderation on chain.** No message hides, withholds or deletes an inscription. The reason is what an inscription is for: a token that names one is worth buying only because nobody, a moderator included, can take the image away afterwards. Deleting the bytes from state would not remove them either, since the transaction that carried them stays in block history. What keeps bad files out is at the door: inscribing needs a trust level, is capped in size and count, burns a fee, is never anonymous, and always has a named inscriber who answers for it as a member (x/rep member reports).
- **Scanner verdicts.** Content scanners judge every inscription and publish signed verdicts ([content-scanning.md](content-scanning.md)). A client fetches a body only after a clean verdict, so a file the scanners removed is not shown by any client that follows them, without the chain changing.
- **A node's own takedown list.** An operator decides what their node serves. `app.toml` `[artifact] inscription-takedown-file` names a file of SHA-256 hashes: a scanner's `takedown-hashes.json`, or plain lines of 64 hex characters (a `#` line is a comment). For a listed file that node's `Query/InscriptionBody` answers `withheld = true` with no data. This is not chain state and no part of consensus: no transaction reads the list, the record and every token that names the inscription are unchanged, the node still holds the bytes in its state like every other node, and another node may serve them. It filters this one query only. The same node still returns the bytes through its CometBFT RPC, inside the block and the `MsgInscribe` transaction that carried them, and through a raw store query (`abci_query` on the module's store), so an operator who must not serve a file also keeps that node's RPC private or filters those routes at the proxy in front of it. The file is read again when it changes (checked at most every 10 seconds); if it becomes unreadable the last list that loaded stays in force and the node logs the error, and a node whose configured file cannot be read at start does not start. A client that gets `withheld` may ask another node.

## 8. Default Parameters

| Parameter | Default | Authority |
|-----------|---------|-----------|
| `min_trust_level_create_class` | `PROVISIONAL` | gov |
| `max_classes_per_creator` | 50 | gov |
| `default_receive_policy` | `MEMBERS` | gov |
| `max_name_length` / `max_symbol_length` | 128 / 16 | gov |
| `max_description_length` | 2048 | gov |
| `max_uri_length` | 512 | gov |
| `max_attributes` / key / value | 16 / 64 / 256 | gov |
| `max_minters_per_class` | 10 | gov |
| `max_batch_size` | 50 | gov |
| `allowed_uri_schemes` | `ipfs`, `ar`, `https` | gov |
| `max_royalty_bps` | 1000 (10%) | gov |
| `sale_fee_bps` | 100 (1%) | gov |
| `class_creation_fee` | 10 SPARK (burned) | ops |
| `token_deposit` | 0.1 SPARK (refundable) | ops |
| `inbox_fee` | 0.02 SPARK (burned) | ops |
| `pending_ttl` | 7 days | ops |
| `max_listing_duration` | 90 days | ops |
| `max_pending_per_pair` / `max_inbox_per_recipient` | 5 / 100 | ops |
| `max_expirations_per_block` | 200 | ops |
| `market_enabled` / `public_mint_enabled` | true / true | ops |
| `max_issue_batch_size` / `max_schedule_stages` | 200 / 8 | gov |
| `max_media_proposals_per_token` / `max_media_versions_per_token` | 5 / 8 | gov |
| `renderers_enabled` | true | ops |
| `max_nest_depth` / `max_nested_tokens` | 3 / 20 | gov |
| `max_rental_duration` | 90 days | gov |
| `max_craft_recipes_per_class` | 10 | gov |
| `max_offers_per_bidder` | 50 | gov |
| `auction_extension` | 10 min | gov |
| `inscription_min_trust_level` | `PROVISIONAL` | gov |
| `max_inscription_bytes` | 65536 (64 KiB) | gov |
| `max_inscriptions_per_day` | 10 | gov |
| `inscription_fee_per_byte` | 100 uspark (burned; about 6.5 SPARK for 64 KiB) | ops |
| `inscriptions_enabled` | true | ops |

Block-height defaults use the chain's block-time constant, as collect does. Per the config.yml pin policy, networks pin these only when they differ from the code defaults.

**Example.** A member issuing a 100-piece edition to themselves pays 10 SPARK, burned, plus 10 SPARK in deposits, held. The 10 SPARK comes back if all 100 tokens are ever burned. Airdropping the edition to 100 non-members whose policy is `MEMBERS` costs the same, plus 2 SPARK in burned inbox fees.

---

## 9. Error Codes

Codespace `artifact`. Codes start at 1100 (1100 is the scaffolded `ErrInvalidSigner`); the names below are authoritative, the numbers are assigned in [x/artifact/types/errors.go](../x/artifact/types/errors.go). The gaps in the table (35, 41–45, 48–50; registered codes 1134, 1140–1144, 1147–1149) are the retired moderation errors. Their codes are not reused.

| Code | Name | Meaning |
|------|------|---------|
| 2 | `ErrClassNotFound` | |
| 3 | `ErrTokenNotFound` | |
| 4 | `ErrNotClassOwner` | |
| 5 | `ErrNotTokenOwner` | |
| 6 | `ErrNotMinter` | |
| 7 | `ErrInsufficientTrust` | Creator not a member at the required trust level, nor a council-body policy |
| 8 | `ErrTooManyClasses` | |
| 9 | `ErrInvalidFlags` | Issuer-burnable with `transferable`, unknown `burn_authorization`, or soulbound with royalty/price |
| 10 | `ErrSupplyExceeded` | |
| 11 | `ErrSupplyIncrease` | Raising or removing a cap |
| 12 | `ErrMintingClosed` | |
| 13 | `ErrMintWindow` | Outside the window, or public mint disabled |
| 14 | `ErrPerAddressLimit` | |
| 15 | `ErrPriceExceeded` | Public-mint price above `max_price` |
| 16 | `ErrMetadataFrozen` | |
| 17 | `ErrNotTransferable` | |
| 18 | `ErrTokenLocked` | |
| 19 | `ErrInvalidRecipient` | Self (where disallowed), blocked address, or malformed |
| 20 | `ErrPendingNotFound` | |
| 21 | `ErrPendingExpired` | |
| 22 | `ErrInboxFull` | Pair or recipient cap |
| 23 | `ErrListingNotFound` | |
| 24 | `ErrListingExpired` | |
| 25 | `ErrListingChanged` | Price or nonce mismatch |
| 26 | `ErrMetadataChanged` | `expected_metadata_hash` mismatch |
| 27 | `ErrMarketDisabled` | |
| 28 | `ErrRoyaltyTooHigh` | |
| 29 | `ErrRoyaltyIncrease` | |
| 30 | `ErrInvalidDenom` | |
| 31 | `ErrDreamNotAccepted` | |
| 32 | `ErrInvalidMetadata` | Length, charset, scheme, host, hash format, duplicate attribute |
| 33 | `ErrInlineData` | Data URI in any field |
| 34 | `ErrContentLicenseNotAccepted` | |
| 36 | `ErrClassNotEmpty` | |
| 37 | `ErrNotRevocable` | `burn_authorization` does not allow the issuer |
| 38 | `ErrInvalidBatch` | Empty, too large, or duplicate entries |
| 39 | `ErrPendingOwnerNotFound` | Missing or expired |
| 40 | `ErrNotAuthorized` | Wrong authority for operational params, or a signer who is not a party to the item |
| 46 | `ErrInvalidParams` | Includes hard-bound violations (§3.13) |
| 47 | `ErrInsufficientFunds` | |
| 51 | `ErrHolderBurnNotAllowed` | `burn_authorization = ISSUER` |
| 52 | `ErrInvalidRoyaltySplit` | Empty, more than 10 recipients, duplicate, zero weight, or weights not summing to 10000 |
| 53 | `ErrRoyaltyLocked` | |
| 54 | `ErrInvalidExpiry` | Term outside the bounds, or fields without a mode |
| 55 | `ErrTokenExpired` | List, buy or redeem of an expired token |
| 56 | `ErrNotExpiring` | Renew on a class without expiry |
| 57 | `ErrNotRedeemable` | |
| 58 | `ErrAlreadyRedeemed` | |
| 59 | `ErrRedeemedNotTransferable` | |
| 60 | `ErrInvalidMintPricing` | Curve fields inconsistent with `pricing` |
| 61 | `ErrMintPolicyLocked` | Pricing change after the curve opened |
| 62 | `ErrInvalidReveal` | Bad commitment/salt/proof, metadata on a blind mint, wrong seed |
| 63 | `ErrAlreadyRevealed` | |
| 64 | `ErrNotRevealed` | Edit or media proposal on an unrevealed token |
| 65 | `ErrInvalidSchedule` | |
| 66 | `ErrInvalidRenderer` | Not pure, private, realm import, missing `Render`, hash mismatch, not deployed |
| 67 | `ErrRendererUnavailable` | gnovm not wired, or `renderers_enabled` off |
| 68 | `ErrMediaProposalNotFound` | |
| 69 | `ErrTooManyMediaProposals` | |
| 70 | `ErrTooManyMediaVersions` | |
| 71 | `ErrInvalidMediaVersion` | |
| 72 | `ErrWrongTokenModel` | A unique-token message on an EDITIONS class, or a unit message on a UNIQUE class |
| 73 | `ErrEditionNotFound` | |
| 74 | `ErrInsufficientUnits` | Not enough free (or locked) units, or more than a listing holds |
| 75 | `ErrBalanceNotFound` | |
| 76 | `ErrNoCirculatingUnits` | Funding an edition with no units in balances |
| 77 | `ErrInvalidClaim` | Missing scope, bad or duplicate contributor, reversed period |
| 78 | `ErrCertificateExists` | The initiative already has a certificate |
| 79 | `ErrInitiativeNotEligible` | Initiative missing or not COMPLETED, or the signer is not its assignee |
| 80 | `ErrRecipeNotFound` | |
| 81 | `ErrInvalidRecipe` | Inputs or output malformed, or the recipe cap reached |
| 82 | `ErrRecipesLocked` | Adding a recipe after the class's first craft |
| 83 | `ErrCraftInputMismatch` | Supplied tokens do not match the recipe |
| 84 | `ErrRentalNotFound` | |
| 85 | `ErrRentalOfferNotFound` | Missing, expired, or the token changed hands |
| 86 | `ErrRentalActive` | The owner may not end the rental yet |
| 87 | `ErrNotRentable` | Soulbound or Harberger class, bad duration, or a rental outlasting the token or something nested in it |
| 88 | `ErrNestNotAllowed` | Harberger tokens, soulbound child in a transferable tree, not nested |
| 89 | `ErrNestTooDeep` | `max_nest_depth` or `max_nested_tokens` exceeded |
| 90 | `ErrNestCycle` | |
| 91 | `ErrContentsChanged` | `expected_contents_hash` mismatch (or missing on a token holding nested tokens) |
| 92 | `ErrNotHarberger` | |
| 93 | `ErrInvalidHarberger` | Policy outside the bounds |
| 94 | `ErrInvalidHarbergerGrant` | Grant missing, inactive, too small, wrong period, granter or grantee |
| 95 | `ErrNotForSale` | An unpriced token inside its grace period |
| 96 | `ErrHarbergerToken` | `MsgList` (or an offer or auction) on a Harberger token |
| 97 | `ErrOfferNotFound` | Missing or expired offer |
| 98 | `ErrTooManyOffers` | `max_offers_per_bidder` reached |
| 99 | `ErrAuctionNotFound` | |
| 100 | `ErrAuctionEnded` | Bidding after `ends_at` |
| 101 | `ErrAuctionActive` | Settling before `ends_at`, or cancelling after the first bid |
| 102 | `ErrBidTooLow` | Below `MinNextBid`, or `min_increment_bps` above 10000 |
| 103 | `ErrTaxPullFailed` | A Harberger tax pull moved nothing (the RecurringPull paused for lack of funds, or its window closed); the token forecloses |
| 104 | `ErrClassIdMismatch` | `MsgCreateClass.expected_class_id` is not the id the class would get |
| 105 | `ErrTaxPullDeferred` | x/session deferred a Harberger tax pull (its per-day `max_per_epoch` ceiling); the token is re-queued for the next UTC day, not foreclosed |
| 106 | `ErrInscriptionsDisabled` | `MsgInscribe` while `inscriptions_enabled` is false |
| 107 | `ErrInscriptionNotFound` | Unknown inscription, in a query or a uri |
| 108 | `ErrInscriptionExists` | A file with this SHA-256 is already inscribed |
| 109 | `ErrInvalidInscription` | Unlisted content type, empty data, an image of zero width or height, or a file outside the file profile |
| 110 | `ErrInscriptionTooLarge` | Above `max_inscription_bytes` or 2048 pixels a side |
| 111 | `ErrInscriptionQuota` | `max_inscriptions_per_day` reached |

---

## 10. Events

Every state change emits an event. Attributes always include `class_id`, plus `token_id` where relevant.

| Event | Extra attributes |
|-------|------------------|
| `artifact_class_created` | `creator`, `transferable`, `burn_authorization`, `token_metadata_mutable`, `max_supply` |
| `artifact_class_updated` | `fields` |
| `artifact_class_metadata_frozen` | |
| `artifact_mint_policy_set` | `enabled`, `price`, `start_time`, `end_time`, `per_address_limit` |
| `artifact_minters_set` | `added`, `removed` |
| `artifact_max_supply_set` | `old`, `new` |
| `artifact_minting_closed` | |
| `artifact_class_owner_proposed` / `_accepted` / `_cancelled` / `_expired` | `from`, `to` |
| `artifact_class_deleted` | |
| `artifact_minted` | `minter`, `owner`, `deposit` |
| `artifact_mint_pending` | `minter`, `to`, `expires_at`, `inbox_fee` |
| `artifact_public_minted` | `buyer`, `token_ids`, `price`, `fee` |
| `artifact_transferred` | `from`, `to`, `via` (`transfer` / `accept` / `sale`) |
| `artifact_transfer_pending` | `from`, `to`, `expires_at`, `inbox_fee` |
| `artifact_pending_resolved` | `kind`, `outcome` (`accepted` / `rejected` / `cancelled` / `expired`), `refund` |
| `artifact_receive_policy_set` | `address`, `policy` |
| `artifact_burned` | `owner`, `refund`, `refund_to` |
| `artifact_revoked` | `holder`, `reason`, `refund`, `refund_to` |
| `artifact_token_updated` / `artifact_token_metadata_frozen` | `by`, `metadata_hash` |
| `artifact_listed` / `artifact_listing_updated` | `seller`, `price`, `expires_at`, `nonce` |
| `artifact_delisted` | `seller`, `reason` (`seller` / `expired` / `burned` / `sold`) |
| `artifact_sold` | `seller`, `buyer`, `price`, `fee`, `royalty`, `royalty_recipients` (`addr=amount,...`, paid shares only, after redirects), `royalty_redirected` |
| `artifact_class_drain_progress` | `queue` (`release`), `cursor`, `done` |
| `artifact_expiry_error` | `pass`, `key`, `error` |
| `artifact_issued` | `minter`, `count`, `live`, `metadata_hash` |
| `artifact_renewed` | `by`, `expires_at`, `paid` |
| `artifact_redeemed` | `by`, `holder` |
| `artifact_token_expired` | `holder`, `refund`, `refund_to` |
| `artifact_royalty_locked` | |
| `artifact_revealed` | `by`, `metadata_hash` |
| `artifact_seed_revealed` | `seed`, `late` |
| `artifact_payment_released` | `amount`, `fee`, `payout_address` |
| `artifact_payment_refunded` | `amount`, `holder`, `reason` (`late_reveal`) |
| `artifact_media_proposed` / `_accepted` / `_rejected` | `proposal_id`, plus `proposer` / `version`, `displayed` / `by` |
| `artifact_displayed_media_set` | `version` |
| `artifact_edition_created` | `edition_id`, `creator`, `max_supply`, `certificate`, `initiative_id`, `metadata_hash` |
| `artifact_units_minted` / `_transferred` / `_burned` / `_revoked` | `edition_id`, `amount`, plus `minter`/`owner`, `from`/`to`/`via`, `owner`, `holder`/`reason` |
| `artifact_units_pending` | `edition_id`, `pending_id`, `kind`, `from`, `to`, `amount`, `expires_at`, `inbox_fee` |
| `artifact_units_listed` / `_delisted` / `_sold` | `edition_id`, `listing_id`, `seller`, plus `quantity`/`unit_price`/`expires_at`, `reason`, `buyer`/`quantity`/`price`/`fee`/`royalty`/`royalty_recipients`/`royalty_redirected` |
| `artifact_edition_funded` / `artifact_edition_rewards_claimed` | `edition_id`, `funder`/`holder`, `amount`, `units` |
| `artifact_craft_recipe_added` / `_removed` / `artifact_crafted` | `recipe_id`, plus `inputs`, `crafter`/`token_id`/`edition_id`/`amount` |
| `artifact_rental_offered` / `_offer_cancelled` / `artifact_rented` / `artifact_rental_ended` | `owner`, `user`, `price`, `duration`, `expires_at`, `nonce`, `reason`, `fee`, `royalty_recipients` |
| `artifact_nested` / `artifact_detached` | `parent`, `owner` |
| `artifact_harberger_price_set` / `_tax_paid` / `_tax_deferred` / `_foreclosed` / `artifact_force_bought` | `holder`, `price`, `grant_id`, `tax_per_period`, `next_due`, `amount`, `error`, `seller`/`buyer`/`foreclosed`/`fee`/`royalty` |
| `artifact_units_listing_updated` | `edition_id`, `listing_id`, `quantity`, `unit_price`, `expires_at` |
| `artifact_offer_made` / `artifact_offer_closed` | `offer_id`, `bidder`, plus `price`/`expires_at`, `reason` (`cancelled` / `expired` / `accepted`)/`refund` |
| `artifact_auction_started` / `artifact_bid_placed` | `auction_id`, `seller`/`reserve_price`/`ends_at`, `bidder`/`amount`/`ends_at` |
| `artifact_auction_settled` | `auction_id`, `sold`, plus `reason` (`no_bids` / `unsellable` / `cancelled` / `settlement_failed` / ...) or `seller`/`buyer`/`price`/`fee`/`royalty`/`royalty_recipients`/`royalty_redirected` |
| `artifact_inscribed` | `inscription_id`, `inscriber`, `content_type`, `hash`, `byte_size`, `fee` |

An accepted offer also emits `artifact_sold` with `offer_id`. `artifact_class_created` also carries `mutual`, `redeemable`, `expiry_mode`, `reveal_kind`, `renderer`, `token_model`, `harberger`; `artifact_public_minted` carries `escrowed`; `artifact_burned` carries `reveal_overdue` (and `via = craft` for crafting inputs); `refund_to` on `artifact_burned`, `artifact_revoked` and `artifact_token_expired` is who the deposit went to (the `deposit_payer` granter when a session key paid it, §7.13); `artifact_pending_resolved` carries `pending_id` with kind `unit_transfer` / `unit_mint`.

---

## 11. Integration Points

### 11.1. x/identity

```go
k.identityKeeper.BondDenom(ctx)   // the only accepted denom
k.identityKeeper.DreamDenom(ctx)  // explicitly rejected with ErrDreamNotAccepted
```

No `"uspark"` or `"dream"` literals anywhere in the module.

### 11.2. x/rep

```go
k.repKeeper.IsActiveMember(ctx, addr)              // trusted sender, class creation
k.repKeeper.GetTrustLevel(ctx, addr)               // class creation gate; renderer state v1
k.repKeeper.GetInitiative(ctx, id)                 // impact certificates (read-only, §7.21)
k.repKeeper.CanActAs(ctx, signer, stored)          // member key migration alias contract, with SameMember,
                                                   // RecentAddressesOf and AllAddressesOf
k.repKeeper.OverturnOpenAppeals(ctx, ARTIFACT_HIDE, resolver, reason) // v2 migration only: closes open hide appeals, bond refunded
k.repKeeper.ReleaseBond(ctx, role, addr, amount)   // v2 migration only: returns DREAM a sentinel had reserved on an open hide (§7.11)
```

`x/artifact` does not use the content sentinel bonded role, reports nothing to `RoleActivity` and opens no appeal. x/rep never calls into `x/artifact`.

Zeroing a member does **not** touch their NFTs or classes. Tokens are property, and "punish position, not person" applies. A zeroed creator's classes keep working; the chain does not remove them (§7.11). Zeroing does take away trusted-sender status, so a zeroed member's transfers to `MEMBERS` recipients go to the inbox.

Season resets do not touch NFTs.

### 11.3. x/commons

```go
k.commonsKeeper.IsCouncilBodyPolicy(ctx, addr)                                   // NEW helper (§7.6)
k.commonsKeeper.IsCouncilAuthorized(ctx, authority, "commons", "operations")     // MsgUpdateOperationalParams
```

The council-owned class permissions are in §7.14.

### 11.4. x/collect

A collect item with `reference_type = REFERENCE_TYPE_NFT` and

```
NftReference{chain_id = <this chain's id>, token_standard = "sparkdream-artifact-v1",
             contract_address = "<class_id>", token_id = "<token_id>", token_uri = ""}
```

refers to a local token. Collect **may** call `ArtifactKeeper.GetToken` when the item is added, to reject references to tokens that do not exist. Clients resolve the live owner and media through `x/artifact` instead of any stored `token_uri`. Local references to tokens burned later are left as they are, like any other dead reference.

Read-only interface exposed to other modules:

```go
type ArtifactKeeper interface {
    GetClass(ctx context.Context, classID uint64) (artifacttypes.Class, bool, error)
    GetToken(ctx context.Context, classID, tokenID uint64) (artifacttypes.Token, bool, error)
    GetOwner(ctx context.Context, classID, tokenID uint64) (sdk.AccAddress, error)
}
```

No other module writes `x/artifact` state: there is no inbound callback from x/rep or x/collect.

### 11.5. x/distribution

Sale fees use `FundCommunityPool`. Rep's `DistrKeeperAdapter` (app/distr_keeper_adapter.go) does **not** expose it. x/artifact follows x/service instead: it receives a distribution adapter exposing `FundCommunityPool`, either by reusing `NewServiceDistributionAdapter(app.DistrKeeper)` or a twin of it, wired in `app.go` through a `SetCrossModuleKeepers`-style setter after `depinject.Inject()`.

### 11.6. x/session

See §7.13 for delegation. Harberger taxes (§7.24) are the one place `x/artifact` reads session grants, through a narrow `SessionKeeper` adapter (`app/artifact_session_adapter.go`): `RecurringPull(grant_id)` to check a holder's tax grant and `ClaimRecurringPull(grant_id)` to take each due period via `ClaimRecurringPullForGrantee` with the artifact module address as both caller and grantee. A pull that pauses for lack of funds, or finds its window closed, succeeds in x/session (the grant's new status persists) and reports `paused`/`completed`; the adapter turns either into `ErrTaxPullFailed`, which forecloses the token. A claim session refuses under its per-day `max_per_epoch` ceiling becomes `ErrTaxPullDeferred` (re-queued, §7.24); `RecurringPull` exposes `max_per_epoch` so the grant check can require room for two pulls. The adapter reports what a claim moved as the artifact module's balance delta, not the grant's nominal amount, so a future session catch-up could never strand a surplus in the module account. Session genesis seeds that address in `authorized_grant_creators` ([x-session-spec.md](x-session-spec.md) §28.4).

### 11.7. x/federation

None in v1. NFTs are neither federated content nor bridged. Each federated chain runs its own `x/artifact` with its own denoms, via x/identity.

### 11.8. x/season

`artifact/certificate/{class_id}/{edition_id}` nominates an impact certificate for retroactive rewards (x/season checks it through `ArtifactKeeper.ImpactCertificateInfo`, which also returns the creator). The DREAM reward goes to the certificate's creator, who is the author of the nominated content, never to the certificate's holders (§7.21). Renderer state v2 (§7.16) reads the current season and the owner's season level and XP through the late-wired `SeasonKeeper` adapter (`CurrentSeason`, `MemberSeason`). A member's season profile can name a token as their avatar (x-season-spec.md "Profile pointers"): x/season asks `AvatarToken(class_id, token_id)`, which returns the owner of a token of a `TOKEN_MODEL_UNIQUE` class, and checks it on every profile read, so a sold, transferred or burned token stops being an avatar at once. An edition is never an avatar. x/artifact stores nothing for this and the token is not locked.

---

## 12. Security Considerations

### 12.1. Approval Phishing

On other chains, one signed "approve all" lets an attacker drain every token in a wallet in a single transaction. `x/artifact` has **no approval primitive**. A token moves only through:
- a message signed by its owner;
- a purchase of a listing the owner created, at a price the owner set;
- a session key, but only for the three inbox-triage messages in the recommended ceiling, none of which moves a token out (§7.13).

A phishing page can still ask a user to sign `MsgTransfer` directly. Wallets must render NFT messages in human-readable amino JSON (the `amino.name` requirement ensures that), and clients should show "you are giving away N tokens" before signing.

### 12.2. Front-Running and Bait-and-Switch

- **Listings.** `MsgBuy` must name the exact price and the nonce. The nonce comes from a per-token monotonic counter, so a seller who changes the price or relists between the buyer's signature and inclusion makes the buy fail; the buyer is never overcharged.
- **Metadata swaps.** On a token with mutable metadata, the issuer could swap the media between a buyer's (or inbox recipient's) review and inclusion. `expected_metadata_hash` on `MsgBuy` and `MsgAcceptIncoming` pins what the user saw. Clients **must** set it whenever the token's metadata is not frozen.
- **Public mint.** `max_price` bounds what the buyer pays.
- **Atomicity.** The token moves only if every payment succeeds, and payment happens only if the token can move.

### 12.3. Airdrop Spam and Malicious Media

Unsolicited tokens carrying scam URIs ("claim your reward at…") are a common phishing channel. The defenses:
- **Inbox by default.** The default receive policy is `MEMBERS`: tokens from untrusted senders wait in the inbox, and only members (accountable through reputation) and council bodies deliver directly.
- **Spam costs the sender.** Every inbox item burns `inbox_fee` for good, and is capped per origin and per recipient.
  - Delivered tokens carry a deposit the recipient can **burn and keep**, so direct spam pays its victims.
  - Inbox spam is never refunded its fee, and minters cannot be rotated to get around the per-pair cap (§3.7).
- **Bounded issuers.** Only members at `min_trust_level_create_class`, or council bodies, can create classes, and every class burns a fee.
- **No inline media in metadata.** Data URIs are rejected; media is external, or an inscription (§7.28), and either way passes through the scanner verdict feed before clients fetch it. Inscription bytes never ride along in a token or class response: a client has to ask for them by id.
- **Client rules.** Clients should not render URIs from inbox items, or from classes without a clean verdict, as clickable links.

### 12.4. Issuer Rug-Pulls

Metadata swaps ("your NFT is now a blank image"), surprise extra mints and revocations are bounded by §7.5:
- Every issuer power is visible on the class, and every reduction is one-way.
- Revocation exists only on non-transferable classes, so nobody can buy a revocable token. A token its holder cannot burn is only ever delivered with the holder's consent (§3.2).
- Holders can freeze their own token's metadata.
- A class handover clears the minters, resets payout routing and disables public mint (§5.1.8), so a seller cannot keep a hidden minting or revenue backdoor.

### 12.5. State Bloat and DoS

- Every live token and pending mint is backed by a refundable deposit, and every inbox item by a burned fee. Classes cost a burned fee and are capped per creator.
- Strings, batches and pages are capped.
- Expiry work is index-ordered and capped per block. It is never needed for safety, since every message checks expiry at use.
- Hiding a class with thousands of listings or tokens is drained by cursor over subsequent blocks (§7.11), never in one block.
- Ops-tunable fields are clamped by hard bounds (§3.13). A single Operations Committee member, who can sign operational updates, cannot zero the deposit or fee, or lift the caps without limit.

### 12.6. Impersonation

Names and symbols are neither unique nor reserved, so anyone can name a class "Commons Council Badge". Mitigations:
- Clients identify a class by **id + owner**. They show the owner's `x/name` handle and, for council-body policies, the council name. A matching display name proves nothing.
- The chain cannot remove an impersonating class (§7.11). Impersonators face `x/rep` member reports, and clients follow scanner verdicts for the media.
- Councils publish their class ids (for example in a pinned forum post), and clients may ship a list of verified class ids.
- URI host rules (§7.9) rule out homoglyph and userinfo tricks in on-chain links.

### 12.7. Royalty and Fee Arithmetic

- `sale_fee_bps ≤ 1000` and `max_royalty_bps ≤ 2500` are hard bounds.
- The royalty is clamped to the current ceiling at settlement.
- All arithmetic uses `math.Int` with floor division, so `proceeds ≥ 0` and `fee + royalty + proceeds == P` exactly.
- Zero-amount sends are skipped (bank rejects empty coin sends).
- A royalty recipient that has become unpayable redirects to the seller instead of blocking the sale.

### 12.8. DREAM Isolation

DREAM is never a price, fee, deposit or payout in this module. Every `Coin` field is checked against `BondDenom`, and DREAM gets its own error so a misconfigured client fails loudly.

### 12.9. Stranded Tokens and Funds

- Recipients, payout addresses and royalty recipients cannot be module (blocked) addresses.
- Class handover is two-step.
- Pending transfers and mints always resolve, by action or by expiry, and expiry is checked at use, so a pending item never stays live past its expiry.
- A seller can always delist, and a holder can always burn.
- The one gap is a council policy owner being deleted (§7.14). It is documented, and the commons implementation should warn about it.

### 12.10. Re-entrancy and Hooks

The module calls out only to bank (sends and burns), distribution (`FundCommunityPool`) and read-only rep/commons queries. None of them calls back into `x/artifact`, and no other module writes its state. There are no transfer hooks, so a token move cannot trigger code. If hooks are ever added (§16), state must be fully written before they run, as in federation's `MsgRegisterBridge`.

### 12.11. Content is permanent

Nothing on chain scrubs or deletes the content of a class, a token, an edition or an inscription (§7.11). A scrub would not remove it anyway: committed blocks contain the original transactions, and archive nodes can replay them. Clients therefore decide what to display from the scanner verdict feed ([content-scanning.md](content-scanning.md)), never from chain state.

---

## 13. Invariants

Registered via `RegisterInvariants`. The chain does not wire `x/crisis`; registered invariants run in `app/invariants_test.go` against every e2e post-setup genesis snapshot (`go test ./app -run TestInvariants`):

1. **Owner index:** every token has exactly one `TokensByOwner[(owner, class, id)]`, and every index entry points at a token with that owner.
2. **Supply:**
   - For every class, `supply == count(Tokens in class)` and `reserved_supply == count(PendingMints in class)`.
   - When `max_supply > 0`, `supply + burned + reserved_supply ≤ max_supply`.
3. **Ids:** every token id and pending-mint id in a class is `< next_token_id`, and no token shares its id with a pending mint.
4. **Locks:**
   - `lock == LISTED ⇔ Listing exists`, and `lock == PENDING_TRANSFER ⇔ PendingTransfer exists`.
   - The record's `seller` / `from` equals the token owner.
   - `Listing.nonce == Token.listing_seq`.
5. **Escrow:** the module account's balance in `BondDenom` ≥ Σ `Token.deposit` + Σ `PendingMint.deposit`. It is `≥`, not `==`, because anyone can send coins to a module address.
6. **Flags:** no issuer-burnable class is `transferable`, and every class has a valid royalty split (§5.1.1 step 6). No non-transferable class has a listing, a pending transfer, a non-zero royalty or a non-zero mint price.
7. **Inbox counters:** `PendingPairCount` and `InboxCount` equal the counts derived from the pending stores.
8. **No DREAM:** no listing, mint-policy price or deposit is in `DreamDenom`.
9. **Escrowed payments:** item 5 counts Σ `Token.paid` as well; `paid > 0` and `unrevealed` appear only on commit-reveal classes.
10. **Token expiry index:** every `EXPIRY_MODE_BURN` token with an expiry has its `TokenExpiry` entry, every entry points at a live token with that expiry, and every token of an expiring class has `expires_at`.
11. **Policies:** every class's expiry, pricing and reveal fields are well-formed (revealed seeds match their commitment); `displayed_version ≤ len(media_versions)`; redeemed tokens sit on redeemable classes; every media proposal has its token.
12. **Editions:** an EDITIONS class's `supply` equals its edition count; every edition's `supply`, `holders` and `reserved` equal its balances' units, its balance records and its pending unit mints; caps hold; no empty balance; every balance's `locked` equals its open unit listings plus outgoing pending unit transfers; item 5 counts balance deposits, pending-unit escrows and every balance's claimable rewards.
13. **Trees and rentals:** `RENTED ⇔` a rental naming the token's owner; `NESTED ⇔` a parent with its `Children` entry and the same owner; every `descendants` equals its tree; no tree is deeper than the hard cap; rental offers and the renter index point at tokens and rentals.
14. **Harberger:** state exists exactly on Harberger classes' tokens, `grant_id = 0 ⇔ next_due = 0`, and `HarbergerDue` holds exactly the due dates.
15. **Inbox counters** (item 7) include pending unit items.
16. **Offers and auctions:** `AUCTION ⇔` an auction of the token by its owner; every offer and auction index points at its record; no high bid sits below the reserve; item 5 counts every offer's price and every high bid.
17. **Inscriptions:** every inscription has its hash and inscriber index entries and no entry is orphaned; its bytes are stored at the recorded size and hash.

---

## 14. Genesis

`GenesisState` exports and imports:

| Field | Notes |
|-------|-------|
| `params` | Validated, including hard bounds |
| `class_seq` | Must exceed every stored id |
| `classes` | With inline minters and mint policy |
| `class_count_by_creator` | Recomputed and checked against `classes` |
| `tokens` | Owner index rebuilt on import |
| `public_mint_counts` | |
| `receive_policies` | |
| `pending_transfers`, `pending_mints` | Inbox/outbox/expiry indexes and both counters rebuilt on import |
| `listings` | Seller and expiry indexes rebuilt |
| `pending_class_owners` | Expiry index rebuilt |
| `media_proposals` | Open media versions offered to holders (§5.7) |
| `class_release_queue` | Cursors |
| `editions`, `balances` | `BalancesByOwner` and `CertificatesByInitiative` rebuilt |
| `pending_unit_seq`, `pending_units` | Inbox/outbox/expiry entries and both inbox counters rebuilt |
| `unit_listing_seq`, `unit_listings` | Edition, seller and expiry indexes rebuilt |
| `craft_recipes`, `rentals`, `rental_offers` | Renter and expiry indexes rebuilt; `Children` and `HarbergerDue` rebuilt from `tokens` |
| `inscription_seq`, `inscriptions`, `inscription_bodies`, `inscription_quotas` | Hash and inscriber indexes rebuilt; each body must match its record's size and hash and pass the file profile; every record has one |
| `offer_seq`, `offers`, `auction_seq`, `auctions` | Token, bidder, seller, expiry and end indexes rebuilt; an auction's token must be `AUCTION`-locked by its seller |

Derived indexes are not exported. `ValidateGenesis` rejects duplicates of every keyed record (pending mints and transfers, listings, pending class owners, the class release queue, pending units, unit listings, craft recipes, rentals, rental offers, offers, auctions), so an import can never bump a counter twice for one record; auctions need a valid positive `reserve_price` coin, `min_increment_bps ≤ 10000` and a non-negative `high_bid` (zero without a bidder), offers a valid positive price coin. It checks every §13 invariant except escrow (balances live in bank genesis; the invariant runs after the first block). Default genesis is empty except for params. Nothing is seeded, and no config.yml pins are needed unless a network departs from the defaults.

---

## 15. Testing Requirements

- **Unit (keeper):**
  - The happy path and every error code for each message.
  - The one-way ratchets: freeze, supply, royalty, close.
  - Lock exclusivity.
  - Class handover clears minters and payout routing.
  - Receive-policy matrix: policy × trusted/untrusted sender × mint/transfer/buy/public mint × cap reached.
  - Expiry checked at use for accept, buy and owner acceptance.
  - Settlement arithmetic, table-driven over prices from 1 to 10^18 and every fee/royalty combination, asserting `fee + royalty + proceeds == P`; royalty splits sum to the royalty exactly.
  - Burn authorization: each mode × `MsgBurn`/`MsgRevoke`; an `ISSUER` mint always lands in the inbox, even from a council body.
- **Invariants:** run every §13 invariant after each unit-test mutation helper.
- **Params:** every hard bound rejected at both the gov and ops entry points; ops full replacement rejects zeroed fields.
- **Genesis:** export → import round-trip, including pending items, listings, queues and sequences. `ValidateGenesis` rejects every invariant violation.
- **Amino:** the service-walking `amino_name_test.go` covers every `Msg` type.
- **Simulation:** random mint, transfer, list, buy, burn and expiry operations, with invariants checked every block.
- **E2E (`test/artifact/`):**
  - A member creates an edition, and a non-member receives it through the inbox.
  - A public mint with a mid-flight price change fails with `ErrPriceExceeded`.
  - A relist between sign and broadcast fails with `ErrListingChanged`.
  - A metadata swap before acceptance fails with `ErrMetadataChanged`.
  - A soulbound badge is issued by a member and then revoked by its issuer (`public_mint_soulbound_test.sh`), and by a committee through proposals (`council_inscribe_test.sh`).
  - `council_inscribe_test.sh`: all nine councils and committees hold `MsgInscribe` and `MsgCreateClass` and the Supervisory Board holds no artifact message; the Technical Governance Committee, which has no treasury, cannot pay the inscription fee until it is sent SPARK, then inscribes an image by proposal (the record names its policy as inscriber), creates a revocable badge class that names it, mints a badge to a member and revokes it, every fee and the token deposit taken from its own address and the deposit refunded to the holder.
  - `no_moderation_test.sh`: the three retired messages are refused, the CLI has no hide commands or queries, the params have no hide fields and the views have no `withheld`.
  - `inscription_test.sh`: a JPEG inscribed by a member and read back by hash, the per-byte fee burned, a non-member and a duplicate refused, a class, a token and a schedule stage naming `inscription:<id>` (unknown id, other spelling and wrong `uri_hash` refused), the body still served after the token naming it is edited, a session key that may only inscribe doing so for its granter (the record names the granter, who pays the burned fee; a second file over the key's `max_spark_total` refused), and the Operations Committee switching inscriptions off and on.
  - Expiry passes, polled against block time rather than wall-clock sleeps.
  - `attestation_lifecycle_test.sh`: batch issuance, a mutual attestation signed by both sides and withdrawn, a MARK pass expiring and renewed by holder and issuer, a BURN pass burned by the EndBlocker, a ticket redeemed by the venue, a locked royalty split.
  - `mint_pricing_reveal_test.sh`: linear and Dutch curves with the lock after opening, a blind mint revealed with a Merkle proof and refunded after the deadline, a generative seed reveal draining the escrow.
  - `presentation_test.sh`: a metadata schedule, holder-accepted media versions, and a renderer package deployed through x/gnovm.
  - `editions_certificates_test.sh`: editions with unit mints, an untrusted transfer through the inbox (ref `(0, pending_id)`), partial-quantity listings and buys, burns, an impact certificate funded by a retro funder and claimed pro rata, DREAM refused, and the NEITHER burn mode.
  - `crafting_rentals_test.sh`: a recipe over unique and edition inputs, the append lock after the first craft, a paid rental with RENTED-lock refusals and EndBlocker expiry, an owner early end and an offer dropped by a transfer.
  - `nesting_harberger_test.sh`: a nested tree, a refused unpinned purchase and a pinned one moving the whole tree, detaching; Harberger forced buys, grace-period foreclosure with a falling price, and a tax grant created as an x/session RecurringPull.

---

## 16. Future Considerations

- **IBC transfer (ICS-721).** This conflicts with federation's "no cross-chain tokens" rule today. If it is ever adopted:
  - Implement the public ICS-721 *protocol* clean-room.
  - Everything that crosses the wire falls under the append-only proto rule (CLAUDE.md).
  - A received class must never claim the identity of a local class.
- **Escrowed offers and auctions** — **shipped** (§3.16, §5.13, §7.27).
- **Shielded ownership via x/shield.** Needs note commitments rather than an address owner field.
- **x/season achievements as soulbound tokens.** Season would become an issuer through a narrow `MintSoulbound` keeper interface.
- **Per-recipient trusted-sender allowlists**, beyond the `MEMBERS` default.
- **Spending-capped session minting.** If `x/session` gains per-grant spend caps for module-collected fees and deposits, `MsgMint` could become delegable.
- **Transfer hooks** for issuer-defined rules. Deliberately left out: hooks are where most NFT exploits live.

### 16.1. Token Designs

Candidate extensions, grouped by what they change. Every one must keep the §1.1 principles: issuer powers visible on the class, fixed or one-way; no blanket approvals; SPARK-only pricing; CC0 content. All are implemented clean-room (§1.3), from the concept, never from a reference contract. Token-bound accounts and fractionalization stay non-goals (§1.2).

**Ownership**

- **Semi-fungible tokens.** A token id held as a per-address balance instead of by a single owner, for tickets, game items and large editions where minting N identical tokens costs N records and N deposits. It needs its own ownership model, and decisions on how deposits, the inbox, listings (partial quantities) and the soulbound/revocable flags apply to balances.
- **Rentals (a separate user role).** The owner grants an address a time-limited `user` right on one token (play the item, attend the event) without moving ownership. The right expires through an EndBlocker queue. While it runs the token is locked against transfer and listing, and the owner cannot revoke it early unless the grant says so; otherwise the owner could end a rental by moving the token to another address, and a renter would have no guarantee. Close in spirit to an `x/session` grant scoped to one token.
- **Nested tokens.** A token owns other tokens, e.g. a game character holding its equipment, and the whole set moves as one. Children hold no fungible value, so the §1.2 rule is untouched. Rules: a child is locked while nested (no transfer, listing or burn on its own) and the parent's holder can detach it; a sale pins the full contents (a hash over the tree in `MsgBuy`), so a seller cannot strip children before settlement; depth and children per parent are capped by params; a burn or revocation of the parent detaches children to its holder instead of burning them; a soulbound child can nest only in a non-transferable parent, so nesting never makes it transferable; child deposits stay with the child.

**Lifecycle**

- **Expiring tokens.** Memberships and passes carry an `expires_at`, renewable by the holder (paying the class) or by the issuer. Whether an expired token is burned, kept as a record, or only marked expired is a class flag, fixed at creation.
- **Redeemable tokens.** A one-way `redeemed` state for tickets and vouchers, set by the class owner or a listed minter (the venue). Redemption never moves ownership. A class flag decides whether redeemed tokens stay transferable as souvenirs.
- **Burn authorization: `NEITHER`** — **shipped** (§7.26). Nobody may burn; the deposit is charged as a non-refundable fee in its place.
- **Crafting.** Burn a set of tokens to mint one new token, under a recipe fixed on the target class (input classes and quantities). Burned deposits refund to the crafter and the new token takes a fresh deposit. Recipes can be removed but never added after the first craft, so holders of the inputs know what their tokens can become.

**Presentation**

- **Multi-asset tokens.** The issuer proposes additional media versions for a token. The holder accepts or rejects each one and picks which accepted version is displayed. The issuer can add options but never changes what the holder shows, which makes this the holder-safe form of a changing token. Proposals go through the same media validation as metadata (§7.9), and pending proposals are capped per token.
- **Dynamic tokens.** Tokens whose displayed metadata depends on time or chain state, with no write path and no hooks:
  - *Schedules.* The minter commits a list of `(from_time, metadata)` stages at mint, and queries return the stage in effect at block time. The token's whole future is visible at purchase.
  - *Renderers.* The class names a Gno package that `x/gnovm` evaluates at query time to produce the displayed metadata. Stored state never changes. Rules: the renderer is a pure `p/` package (no persistent state, cannot import realms; `private` packages are refused); its path and source hash are fixed at class creation; its chain-state inputs are read-only native bindings added to the gnovm module (`github.com/sparkdream/gnovm`), versioned and append-only; rendered output passes the metadata rules like stored metadata; and a render that panics or runs out of gas falls back to stored metadata. Gno refuses to redeploy a public package path, so the rule a collector reads at purchase is the rule that runs. `expected_metadata_hash` still pins stored metadata only, so clients show the renderer path and hash beside the token.
- **Blind mints with reveal.** Metadata is committed by hash at mint and revealed later, so early minters cannot pick rare items. The reveal must match the commitment, and an unrevealed token past a deadline becomes burnable by the holder with a full refund of what they paid.
- **Generative tokens.** Art derived from a seed fixed at mint. A seed from block data can be predicted or ground by minters and validators, so a fair seed needs commit-reveal; there is no oracle randomness (no oracles).

**Economics**

- **Locked royalty splits.** Royalty splits ship at launch (§3.2, §7.7), but the class owner can re-split at any time, so a collaborator's share is only as safe as the owner's word. A one-way class flag could freeze the split, the same way `metadata_frozen` freezes content.
- **Curve and declining-price mints.** `MintPolicy` pricing that follows a bonding curve over supply, or a Dutch auction over time. The curve is fixed when public mint opens.
- **Partial common ownership (Harberger tokens).** The holder sets a public price, anyone may buy at that price at any time, and the holder pays a periodic tax on it to the community pool, collected through an `x/session` RecurringPull. Missing a payment opens the token to purchase at a falling price. It discourages hoarding of shared assets and funds the commons. Needs care around forced sales of soulbound tokens (excluded) and around the market circuit breaker.

**Attestation and impact**

- **Attendance and participation badges.** Soulbound proof of presence or contribution, issued by event organizers or councils. Mostly existing primitives (soulbound, revocable, council-owned classes §7.14); the addition is cheap batch issuance.
- **Impact certificates.** Semi-fungible claims that describe a piece of work — scope, contributors, time period — which funders can hold shares of and retroactive funders reward later. The natural pairing is `x/season` retroactive public-goods funding and `x/rep` initiatives: a completed initiative issues its certificate, and retro rewards flow to its holders. Builds on semi-fungible tokens. DREAM never touches the certificate itself (§12.8).
- **Mutual attestations.** A token that exists only when both issuer and recipient sign — endorsements, co-authorship, vouching. The recipient's signature replaces the inbox, and either party may burn it. Related to x/rep invitations and accountability.

### 16.2. Rolling Out in Upgrades

None of §16.1 has to ship at launch. Each item can arrive in its own chain upgrade, under these rules:

- **Defaults preserve behaviour.** Every new class field's zero value means "exactly as before the upgrade". Existing classes keep their rules, and only classes created afterwards can opt in. An upgrade never turns on a new issuer power for a class that already exists, because holders acquired their tokens under the old rules (§1.1).
- **Additive wire changes.** New fields go on the end of their messages and new enum values on the end of their enums. After launch the dense-renumbering proto rule no longer applies to live state: a removed field is `reserved`, never renumbered.
- **Fail closed on old clients.** Where a feature adds a protection field to a message (for example a contents hash on `MsgBuy` for nested tokens), a request that leaves it empty on a token that needs it is refused, not settled.
- **Mechanics.** Bump the module's `ConsensusVersion`, register a store migration that sets defaults for any new params (the op-params full-replacement rule means e2e builders must list them too), and add an upgrade entry to `upgrades.All` ([docs/chain-upgrades.md](chain-upgrades.md); the plumbing in `app/` is in place).

**Decided at launch, so later upgrades need no migration:**

- `burn_authorization` replaced the `revocable` bool before launch, so `NEITHER` is one appended enum value rather than a second flag that every code path would have to reconcile with the first.
- `royalty_recipients` is a list from launch, so collaborative splits need no migration of every class.
- **The single-lock model stays.** `TokenLock` remains one exclusive lock per token. Rentals and nesting each add one value: a rented token cannot be listed, transferred or nested, and a nested child cannot be rented, listed or burned on its own. A rented parent can still hold nested children, since the children carry their own `NESTED` lock. No planned feature needs two locks on one token, so no migration of every token is needed.

**Build order.** Mission-aligned additive work first, the lock and market changes last. Demand can reorder items between waves, but never against a dependency.

| Wave | Items, in order | What changes |
|------|-----------------|--------------|
| 1. Additive, mission-aligned — **shipped** (§3.14, §5.1.12, §5.2.3, §5.3.7–8, §7.19) | Attendance batch issuance; mutual attestations; expiring and redeemable tokens; locked royalty splits | A class flag or new messages; no existing records rewritten. Shipped before launch, so no upgrade handler was needed |
| 2. Minting and presentation — **shipped** (§5.7, §7.15–7.18) | Curve and Dutch mints; blind mints → generative; schedules → renderers; multi-asset | Mint-policy variants, commit-reveal, query-time display. Renderers call x/gnovm through the late-wired `GnoVMKeeper` adapter, render under a 10M-gas renderer budget with fallback to stored metadata, and are checked for purity and source hash at class creation. Renderers that read only time and block height work with today's bindings |
| 3. New ownership model — **shipped** (§3.15, §5.8, §5.12, §7.20, §7.21, §7.25) | Semi-fungible tokens → impact certificates; crafting | A parallel balance store with its own messages, not a retrofit of `Token`; the inbox messages and queries carry unit items in the class 0 namespace. Certificates read x/rep initiatives and can be nominated in x/season |
| 4. Locks and market — **shipped** (§5.9–5.11, §7.22–7.24) | Rentals → nesting; Harberger tokens | `RENTED` and `NESTED` locks, a contents-hash pin on `MsgBuy` and `MsgAcceptRental`, x/session RecurringPull, forced sales |
| Any time — **shipped** (§7.26, §7.16) | `NEITHER` burn mode; renderer chain-state bindings | `NEITHER` burns the deposit as a fee. Renderer state v1 passes the token's own fields and its owner's x/rep standing as a versioned `RenderState` argument; v2 adds the current x/season season, the owner's season standing and the token's nested contents, so no native gnovm binding was needed |
| Market follow-ups — **shipped** (§3.16, §5.8, §5.13, §7.27) | Escrowed offers (token and collection) and English auctions; `MsgUpdateUnitListing` | An `AUCTION` lock, module-held escrow settled through §7.7 |
| Inscriptions — **shipped** (§3.17, §5.14, §7.28) | On-chain PNG and JPEG files named by `inscription:<id>` | New store prefixes and one message; the x/artifact v2 migration sets the five new params. No existing class or token changes: a uri names an inscription only when its owner writes one |

Fixed dependencies: blind mints before generative tokens, schedules before renderers, semi-fungible tokens before impact certificates, rentals before nesting.

---

## 17. File References (planned)

| Path | Contents |
|------|----------|
| `proto/sparkdream/artifact/v1/{types,params,genesis,tx,query}.proto` | State, messages, queries |
| `x/artifact/keeper/move.go` | `moveToken` / `createToken` (§7.1) |
| `x/artifact/keeper/settlement.go` | §7.7 |
| `x/artifact/keeper/receive_policy.go` | §7.6 |
| `x/artifact/keeper/migrations.go` | v1 → v2: inscription params, `MigrateRemoveModeration` (§7.11) |
| `x/artifact/keeper/inscriptions.go`, `msg_server_inscribe.go`, `types/inscription.go`, `invariants_inscriptions.go` | Inscriptions: validation, fee, quota, `checkInscriptionRef`, invariant (§7.28, §13 item 17) |
| `x/artifact/keeper/takedown.go` | A node's own inscription takedown list, read only by `Query/InscriptionBody` (§7.28) |
| `x/artifact/client/cli/tx.go` | Hand-written `tx artifact inscribe [file]` |
| `x/artifact/types/retired_msgs_test.go` | Guard: the retired moderation messages have no Msg service method and stay registered (§5.5) |
| `x/artifact/keeper/endblock.go` | §7.12, plus `expireTokens` (§7.19) and `drainReleaseQueues` (§7.15) |
| `x/artifact/keeper/mint_common.go` | `mintOne`, shared by `MsgMint` and `MsgIssue` (§5.2) |
| `x/artifact/keeper/display.go` | Query-time display and renderer evaluation (§7.16, §7.17) |
| `x/artifact/keeper/editions.go`, `crafting.go`, `rentals.go`, `nesting.go`, `harberger.go` | Waves 3–4 (§7.20–7.25) |
| `x/artifact/keeper/invariants_wave34.go` | §13 items 12–16 |
| `x/artifact/types/wave34.go`, `render_state.go`, `render_state_v2.go` | Harberger math, impact claims, reward accrual, contents hash, renderer state v1 and v2 |
| `x/artifact/keeper/offers.go` | Offer and auction escrow, `MinNextBid`, settlement (§7.27) |
| `app/artifact_session_adapter.go` | `SessionKeeper` adapter over x/session (Harberger taxes) |
| `app/artifact_season_adapter.go` | `SeasonKeeper` adapter over x/season (renderer state v2) |
| `x/artifact/types/commitment.go`, `pricing.go`, `renderer.go`, `display.go` | Merkle commit-reveal, price curves, renderer checks, display selection |
| `app/gnovm_adapter.go` | `GnoVMKeeper` adapter: package reads from the x/gnovm keeper, evaluation through the module's `Query/Eval` handler |
| `cmd/artifactcommit/` | Off-chain tool: blind-mint trees, seed commitments, renderer source hashes |
| `x/artifact/keeper/invariants.go` | §13 |
| `x/artifact/keeper/msg_server_*.go` | One per message |
| `x/artifact/types/params.go` | Hard bounds (§3.13) |
| `x/artifact/types/amino_name_test.go` | Service-walking amino guard |
| `x/commons/keeper/keeper_helpers.go` | New `IsCouncilBodyPolicy` |
| `x/rep/types/role_activity_kinds.go` | Retired `artifact_hide`, `artifact_appeal_filed` kinds, kept for existing counters (§7.11) |
| `test/artifact/` | E2E scripts |

Scaffolded with `ignite scaffold module artifact --dep bank,auth -y` and `ignite scaffold message <name> ... --module artifact --signer <signer> -y`. Then late-wire `RepKeeper`, `CommonsKeeper`, `IdentityKeeper` and the distribution adapter in `app.go`.
