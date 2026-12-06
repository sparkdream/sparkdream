# Technical Specification: `x/blog`

## 1. Abstract

The `x/blog` module is an on-chain content management system for blog posts with threaded replies and reactions. It provides CRUD operations for posts, nested replies (member-only), and a fixed-set reaction system, all with creator-based access control, configurable content length constraints, per-byte storage fees that are burned on use, and per-address daily rate limits.

Deleted posts and replies are tombstoned (content cleared, structural metadata preserved) so that thread structure and child content remain intact. Hidden posts and replies are excluded from list query results for effective moderation — content is preserved in state for restoration via unhide.

This module serves as:
- A simple on-chain publishing mechanism for any address
- A member-gated discussion layer (replies and reactions require x/rep membership)
- Author-moderated comment sections with hide/delete controls
- A foundation for more complex content systems (e.g., x/forum)
- A content source for retroactive public goods nominations (x/season) — blog posts and replies created during a season can be nominated for retroactive DREAM rewards

**Content license.** Every post and reply is dedicated to the public domain under CC0 1.0 by the act of submitting it, anonymous ones included. It is the chain's license, not a per-post choice, so posts carry no license field. See [content-license.md](content-license.md).

---

## 2. Dependencies

| Module | Purpose |
|--------|---------|
| `x/gov` | Authority for full parameter updates (`MsgUpdateParams`) |
| `x/auth` | Address codec for bech32 conversion |
| `x/bank` | Storage fee collection and burning |
| `x/rep` | Membership and trust-level checks for replies, reactions, content conviction staking queries, and author bond creation |
| `x/shield` | Unified privacy layer -- all anonymous blog operations (create post, reply, react) are routed through `MsgShieldedExec`. x/blog implements the `ShieldAware` interface to opt in. x/blog no longer manages its own nullifier store or ZK proof verification; these are owned by x/shield. See `docs/x-shield-spec.md` |
| `x/commons` | *(optional)* Council-gated operational parameter updates via native proposal system (`SubmitProposal`/`VoteProposal`/`ExecuteProposal`) |
| `x/season` | *(optional)* Epoch duration for nullifier scoping (`GetEpochDuration`); falls back to `DefaultEpochDuration` constant if not wired |

---

## 3. State Objects

### 3.1. Post

Primary content storage object.

```protobuf
message Post {
  string title = 1;                                    // Post title
  string body = 2;                                     // Post content
  string creator = 3;                                  // Creator's bech32 address
  uint64 id = 4;                                       // Auto-incremented unique identifier
  sparkdream.common.v1.ContentType content_type = 5;   // Content encoding hint
  bool replies_enabled = 6;                            // Whether replies are accepted (default: true)
  uint64 reply_count = 7;                              // Denormalized reply count (active replies only)
  int32 min_reply_trust_level = 8;                     // Minimum trust level to reply (default: 0)
  int64 created_at = 9;                                // Unix timestamp of creation
  int64 updated_at = 10;                               // Unix timestamp of last update (0 if never)
  PostStatus status = 11;                              // ACTIVE, HIDDEN, or DELETED
  string hidden_by = 12;                               // Address that hid the post (empty if not hidden)
  int64 hidden_at = 13;                                // Unix timestamp when hidden (0 if not hidden)
  int64 expires_at = 14;                               // Unix timestamp when post auto-tombstones (0 = permanent)
  string pinned_by = 15;                               // Address of member who pinned (empty if not pinned)
  int64 pinned_at = 16;                                // Unix timestamp when pinned (0 if not pinned)
  uint64 fee_bytes_high_water = 17;                    // Highest byte count for which storage fees have been paid
  bool edited = 18;                                    // Whether post content has been edited (via UpdatePost)
  int64 edited_at = 19;                                // Unix timestamp of last content edit (0 if never)
  uint64 initiative_id = 20;                            // x/rep initiative reference (0 = none, set at creation, immutable)
  bool conviction_sustained = 21;                       // True if anonymous content has entered conviction-sustained state (TTL extended by community conviction)
  repeated string tags = 22;                            // Tags referenced against the shared x/rep tag registry
  uint32 media_flags = 23;                              // OR of common.v1.MediaFlag bits; chain-computed (see Media labels)
  uint32 media_rules_version = 24;                      // Labelling rules version that produced media_flags
  bytes body_hash = 25;                                 // sha256 of body as stored (nil when body is empty)
  bool profile_bio = 26;                                // True while the creator's x/season profile names this post as their bio (see Profile bios)
}
```

**Profile bios.** A member's x/season profile can name one of their blog posts as their bio (`MsgSetProfile`, [x-season-spec.md](x-season-spec.md) "Profile pointers"). The post stays an ordinary post: edited with `MsgUpdatePost`, moderated, backed, replied to and deleted like any other, and x/blog has no message of its own for it. x/season tells x/blog which post is named (`SetPostProfileBio`, the only writer of `profile_bio`), so that a client can keep bios out of post feeds: every list response carries the flag, and `ListPost`, `ListPostsByCreator` and `ListPostsByTag` take `exclude_profile_bios`. The flag follows the profile's stored pointer and no other state of the post: hiding or deleting the post does not clear it. x/season clears the pointer and the flag when x/rep zeroes the member. The filter is applied after a page is cut, like the skip of hidden posts, so a page can come back shorter than its limit, or empty, while more posts follow: clients page on `pagination.next_key`, never on the page length.

The `initiative_id` field links a blog post to an x/rep initiative for conviction propagation. It is set once at creation via `MsgCreatePost` and cannot be changed. When a post is hidden, the initiative link is removed; when unhidden, it is re-registered. When a post is deleted, the link is permanently removed.

The `content_type` field is an enum from `sparkdream.common.v1` indicating how to interpret the post content (e.g., `CONTENT_TYPE_TEXT`, `CONTENT_TYPE_MARKDOWN`, `CONTENT_TYPE_GZIP`, `CONTENT_TYPE_IPFS`).

**Media labels.** `media_flags`, `media_rules_version` and `body_hash` are recomputed by the chain on every body write (create, update, delete, expiry tombstone, genesis import) and are never author-set. `GZIP`/`ZSTD` bodies get `MEDIA_FLAG_COMPRESSED`, `IPFS`/`ARWEAVE`/`FILECOIN`/`JACKAL` get `MEDIA_FLAG_OFFCHAIN_REF`, and every other type is scanned once for an RFC 2397 data URI (`MEDIA_FLAG_INLINE_DATA`). The chain never decompresses bodies or looks for links. Whenever `media_flags != 0`, every show and list query returns `body = ""`; clients fetch the body through `PostBody` once off-chain scanner verdicts clear it, and check it against `body_hash`. Replies follow the same rules (`ReplyBody`). See [content-scanning.md](content-scanning.md).

**`min_reply_trust_level`** controls who can reply to **and react to** this post. The post author sets this value when creating or updating the post. Values map to `sparkdream.rep.v1.TrustLevel` with one additional sentinel:

| Value | Meaning | Who can reply / react |
|-------|---------|-----------------------|
| `-1` | Open | Any valid address (no membership required) |
| `0` | `TRUST_LEVEL_NEW` | Any active member (default) |
| `1` | `TRUST_LEVEL_PROVISIONAL` | Provisional members and above |
| `2` | `TRUST_LEVEL_ESTABLISHED` | Established members and above |
| `3` | `TRUST_LEVEL_TRUSTED` | Trusted members and above |
| `4` | `TRUST_LEVEL_CORE` | Core members only |

Default is `0` (any active member), consistent with participation being a membership perk. Authors who want fully open discussion can set `-1` — that opens the post to non-member replies AND non-member reactions, since the same audience-control knob governs both. Reactions on a reply use the parent post's setting (the post author chooses the audience).

**Thread-author exemption.** The author of the root post may always *reply* and *react* within their own thread — including replying to and reacting on replies — even as a non-member and even when `min_reply_trust_level` would otherwise exclude them. Non-members can author posts (they get ephemeral content), so without this carve-out a non-member could start a conversation and then be locked out of it. The exemption is scoped to the trust gate only: `replies_enabled`, moderation state (deleted/hidden post/reply), the per-day rate limits, the storage/reaction fees, and the ephemeral TTL for non-member content all still apply, so a non-member author's self-replies are throttled, charged, and garbage-collected exactly like their post. It never lets anyone reply or react into a thread they did not author. It also never applies to anonymous replies or reactions: every anonymous post, reply, and reaction carries the shield module address as creator, so an anonymous reaction on an anonymous post matching creators says nothing about who wrote the post, and the post's trust gate applies in full.

### 3.2. PostStatus

```protobuf
enum PostStatus {
  POST_STATUS_UNSPECIFIED = 0;
  POST_STATUS_ACTIVE = 1;      // Visible and functional
  POST_STATUS_DELETED = 2;     // Tombstoned — title/body cleared, replies/reactions preserved
  POST_STATUS_HIDDEN = 3;      // Soft-deleted — title/body preserved in state, excluded from list queries
}
```

### 3.3. Reply

Threaded reply to a blog post. Reply access is governed by the parent post's `min_reply_trust_level`: default `0` requires active membership (via x/rep), but authors may set `-1` to allow non-member replies.

```protobuf
message Reply {
  uint64 id = 1;                                       // Global auto-incremented ID
  uint64 post_id = 2;                                  // Parent blog post
  uint64 parent_reply_id = 3;                          // 0 = top-level reply, >0 = nested under another reply
  string creator = 4;                                  // Reply author (subject to min_reply_trust_level)
  string body = 5;                                     // Reply content
  sparkdream.common.v1.ContentType content_type = 6;   // Content encoding hint
  int64 created_at = 7;                                // Unix timestamp of creation
  bool edited = 8;                                     // Whether reply has been edited
  int64 edited_at = 9;                                 // Unix timestamp of last edit (0 if never)
  uint32 depth = 10;                                   // Nesting level (0 = top-level)
  ReplyStatus status = 11;                             // ACTIVE, HIDDEN, or DELETED
  string hidden_by = 12;                               // Address of post author who hid it
  int64 hidden_at = 13;                                // Unix timestamp when hidden
  int64 expires_at = 14;                               // Unix timestamp when reply auto-tombstones (0 = permanent)
  string pinned_by = 15;                               // Address of member who pinned (empty if not pinned)
  int64 pinned_at = 16;                                // Unix timestamp when pinned (0 if not pinned)
  uint64 fee_bytes_high_water = 17;                    // Highest byte count for which storage fees have been paid
  bool conviction_sustained = 18;                      // True if anonymous reply has entered conviction-sustained state
  uint32 media_flags = 19;                             // Chain-computed media label (see Post: Media labels)
  uint32 media_rules_version = 20;                     // Labelling rules version
  bytes body_hash = 21;                                // sha256 of body as stored
}
```

### 3.4. ReplyStatus

```protobuf
enum ReplyStatus {
  REPLY_STATUS_UNSPECIFIED = 0;
  REPLY_STATUS_ACTIVE = 1;      // Visible to all
  REPLY_STATUS_DELETED = 2;     // Tombstoned — body cleared, structural metadata preserved
  REPLY_STATUS_HIDDEN = 3;      // Soft-deleted by post author; excluded from all query results
}
```

### 3.5. ReactionType

Fixed set of reactions. Extensible via governance parameter update in the future.

```protobuf
enum ReactionType {
  REACTION_TYPE_UNSPECIFIED = 0;
  REACTION_TYPE_LIKE = 1;          // General positive sentiment
  REACTION_TYPE_INSIGHTFUL = 2;    // Adds intellectual value
  REACTION_TYPE_DISAGREE = 3;      // Respectful disagreement
  REACTION_TYPE_FUNNY = 4;         // Humor appreciation
}
```

### 3.6. Reaction

Individual reaction record. One reaction per user per target (post or reply). Users can change their reaction type or remove it entirely.

```protobuf
message Reaction {
  string creator = 1;              // Reactor address (must be active member)
  ReactionType reaction_type = 2;  // Selected reaction
  uint64 post_id = 3;             // Target post ID
  uint64 reply_id = 4;            // Target reply ID (0 = reacting to the post itself)
}
```

### 3.7. ReactionCounts

Denormalized aggregate counts per target, maintained atomically when reactions are added, changed, or removed.

```protobuf
message ReactionCounts {
  uint64 like_count = 1;
  uint64 insightful_count = 2;
  uint64 disagree_count = 3;
  uint64 funny_count = 4;
}
```

### 3.8. Params

Configurable module parameters.

```protobuf
message Params {
  uint64 max_title_length = 1;                    // Maximum title length in bytes (default: 200)
  uint64 max_body_length = 2;                     // Maximum body length in bytes (default: 10,000)
  cosmos.base.v1beta1.Coin cost_per_byte = 3;     // Storage fee per byte (default: 100uspark)
  bool cost_per_byte_exempt = 4;                  // Disable storage fees (default: false)
  uint64 max_reply_length = 5;                    // Maximum reply body length in bytes (default: 2,000)
  uint32 max_reply_depth = 6;                     // Maximum nesting depth for replies (default: 5)
  cosmos.base.v1beta1.Coin reaction_fee = 7;      // Flat fee per reaction (default: 50uspark)
  bool reaction_fee_exempt = 8;                   // Disable reaction fees (default: false)
  uint32 max_posts_per_day = 9;                   // Max posts per address per day (default: 10)
  uint32 max_replies_per_day = 10;                // Max replies per address per day (default: 50)
  uint32 max_reactions_per_day = 11;              // Max reactions per address per day (default: 100)
  // Fields 12-16 removed — anonymous posting parameters (anonymous_posting_enabled,
  // anonymous_min_trust_level, anon_subsidy_budget_per_epoch, anon_subsidy_max_per_post,
  // anon_subsidy_relay_addresses) have been eliminated. Anonymous operations are now
  // managed entirely by x/shield. See docs/x-shield-spec.md.
  int64 ephemeral_content_ttl = 17;                                 // TTL in seconds for ephemeral content: anonymous and non-member posts/replies (default: 604800 = 7 days; 0 = no expiry)
  uint32 pin_min_trust_level = 18;                               // Minimum trust level to set the pinned display marker on a permanent post (default: 2 = ESTABLISHED)
  uint32 max_pins_per_day = 19;                                  // Max pin / unpin actions per address per day (default: 20)
  int64 min_ephemeral_content_ttl = 20;                          // Governance-only floor for ephemeral_content_ttl (default: 86400 = 1 day)
  cosmos.base.v1beta1.Coin max_cost_per_byte = 21;              // Governance-only ceiling for cost_per_byte (default: 1000uspark)
  cosmos.base.v1beta1.Coin max_reaction_fee = 22;               // Governance-only ceiling for reaction_fee (default: 500uspark)
  string conviction_renewal_threshold = 23 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];  // Min conviction score to renew anonymous content at TTL expiry (default: 100.0; 0 = disabled)
  int64 conviction_renewal_period = 24;                          // Duration in seconds to extend TTL by when conviction-renewed (default: 604800 = 7 days, same as ephemeral_content_ttl)
  // Field 25-26 reserved (tag fields covered in §3.x cross-module overview).
  uint32 max_promotions_per_block = 27;                          // Per-block cap on the EndBlocker membership-promotion drain (default: 50; 0 disables eager drain — relies solely on lazy TTL-time promotion)
  uint32 make_permanent_min_trust_level = 28;                    // Minimum trust level to call MsgMakePostPermanent / MsgMakeReplyPermanent (default: 1 = PROVISIONAL; lower than pin gate because preservation is a smaller curator action than featuring)
  uint32 max_make_permanent_per_day = 29;                        // Max MsgMakePostPermanent + MsgMakeReplyPermanent calls per address per day (shared counter, default: 10; independent of max_pins_per_day and max_posts_per_day)
  uint32 media_min_trust_level = 30;                             // Trust level to post media without a bond (default: 1 = PROVISIONAL)
  string media_author_bond_min = 31;                             // DREAM author bond (micro-DREAM) admitting lower-trust members' media at creation (default: 100 DREAM; 0 = no bond path)
  string media_scan_fee = 32;                                    // Flat bond-denom fee, burned, on every write labelled as media (default: 0 = off)
}
```

**Media rules.** A create or update whose media labels are non-zero (see §3.1, Media labels) is accepted only from an active member at `media_min_trust_level`, or, on `MsgCreatePost` / `MsgCreateReply`, one whose `author_bond` is at least `media_author_bond_min`. Edits that introduce media have no bond path; non-members and anonymous (shield) authors can never post media. Rejections are `ErrMediaNotPermitted`. Accepted media writes pay `media_scan_fee` (burned). See [content-scanning.md](content-scanning.md) §9.

**Strict pin-vs-lifecycle separation (post-rework).** Two distinct curator actions sit on independent trust gates:

- **Pin** = display-only "feature this" marker, gated on `pin_min_trust_level` (ESTABLISHED). Requires the target to already be permanent — ephemeral content is rejected with `ErrCannotPinEphemeral`.
- **MakePermanent** = lifecycle promotion from ephemeral to permanent, gated on `make_permanent_min_trust_level` (PROVISIONAL). Does **not** set any pin marker.

Each action has its own per-address daily rate-limit counter. Pin / unpin draw from `max_pins_per_day` (default 20); the two MakePermanent messages draw from a **separate** `max_make_permanent_per_day` counter (default 10). The MakePermanent counter is shared across `MsgMakePostPermanent` and `MsgMakeReplyPermanent` (so an attacker cannot double promotion throughput by alternating between post and reply promotion) but is **independent** of both `max_pins_per_day` and `max_posts_per_day` — promoting an ephemeral to permanent is a distinct curator action with its own quota.

**Length limits apply to the stored byte representation**, not to decompressed or resolved content. When `content_type` is `CONTENT_TYPE_GZIP` or an off-chain reference like `CONTENT_TYPE_IPFS`, the limit governs the size of the compressed data or the CID string stored on-chain. Interpretation of referenced or compressed content is entirely the client's responsibility.

### 3.9. BlogOperationalParams

Subset of `Params` that can be updated by the Operations Committee without a full governance proposal.

```protobuf
message BlogOperationalParams {
  cosmos.base.v1beta1.Coin cost_per_byte = 1;     // Storage fee per byte
  bool cost_per_byte_exempt = 2;                   // Disable storage fees
  cosmos.base.v1beta1.Coin reaction_fee = 3;       // Flat fee per reaction
  bool reaction_fee_exempt = 4;                    // Disable reaction fees
  uint32 max_posts_per_day = 5;                    // Max posts per address per day
  uint32 max_replies_per_day = 6;                  // Max replies per address per day
  uint32 max_reactions_per_day = 7;                // Max reactions per address per day
  // Fields 8-11 removed — anonymous posting parameters (anonymous_min_trust_level,
  // anon_subsidy_budget_per_epoch, anon_subsidy_max_per_post, anon_subsidy_relay_addresses)
  // have been eliminated. Anonymous operations are now managed entirely by x/shield.
  int64 ephemeral_content_ttl = 12;                                 // TTL for ephemeral content (anonymous + non-member)
  uint32 max_pins_per_day = 13;                                  // Max pin / unpin actions per address per day
  string conviction_renewal_threshold = 14 [(gogoproto.customtype) = "cosmossdk.io/math.LegacyDec"];  // Operations Committee can adjust conviction renewal threshold
  int64 conviction_renewal_period = 15;                          // Operations Committee can adjust conviction renewal period
  uint32 max_promotions_per_block = 16;                          // Per-block cap on the EndBlocker membership-promotion drain (0 = disabled)
  uint32 max_make_permanent_per_day = 17;                        // Max MsgMakePostPermanent + MsgMakeReplyPermanent calls per address per day (shared counter)
}
```

`pin_min_trust_level` and `make_permanent_min_trust_level` are intentionally **not** in `BlogOperationalParams` — both are trust gates that bound curator authority and only governance can move them. `max_promotions_per_block` is ops-tunable because it's a throughput knob, not a policy gate.

### 3.10. RateLimitEntry

Internal storage type for per-address daily action counters. Not exposed in any API response — used only as the serialized value for `RateLimit/` KV store keys.

```protobuf
message RateLimitEntry {
  uint32 count = 1;   // Number of actions taken today
  uint64 day = 2;     // Day identifier: block_time / 86400
}
```

### 3.11. AnonNullifierEntry [REMOVED]

Removed -- nullifier storage is now managed by x/shield's centralized nullifier management with per-domain scoping. x/blog no longer maintains its own nullifier store. See `docs/x-shield-spec.md`.

### 3.12. AnonymousPostMetadata [REMOVED]

Removed -- anonymous post metadata (nullifiers, merkle roots, proven trust levels) is now tracked by x/shield as part of its centralized shielded execution records. x/blog no longer stores per-post ZK proof metadata. Clients should query x/shield for shielded execution audit trails.

---

## 4. Storage Schema

| Key | Prefix | Value | Purpose |
|-----|--------|-------|---------|
| Params | `p_blog` | Params | Module parameters |
| Post | `Post/value/{id}` | Post | Individual post storage |
| PostCount | `Post/count/` | uint64 | Auto-increment counter for post IDs |
| Reply | `Reply/value/{id}` | Reply | Individual reply storage |
| ReplyCount | `Reply/count/` | uint64 | Auto-increment counter for reply IDs |
| ReplyPostIndex | `Reply/post/{post_id}/{reply_id}` | []byte | Index: all replies for a post |
| Reaction | `Reaction/value/{post_id}/{reply_id}/{creator}` | Reaction | Individual reaction (one per user per target) |
| ReactionCounts | `Reaction/counts/{post_id}/{reply_id}` | ReactionCounts | Aggregate counts per target |
| RateLimit | `RateLimit/{action_type}/{address}` | RateLimitEntry | Per-address daily action counter |
| ExpiryIndex | `Expiry/{expires_at}/{type}/{id}` | []byte | Index: content by expiry time (type = `post` or `reply`) |
| CreatorPostIndex | `Post/creator/{creator}/{post_id}` | []byte | Index: all posts by a specific creator |
| ReactorIndex | `Reaction/creator/{creator}/{post_id}/{reply_id}` | []byte | Index: all reactions by a specific creator |
| EphemeralByAuthorIndex | `Ephemeral/creator/{creator}/{kind}/{id}` | []byte | Index: still-ephemeral content (`kind = 1` post, `kind = 2` reply) grouped by author. Anonymous (shield-creator) ephemerals are NOT tracked. Maintained in lockstep with `ExpiryIndex`. |
| PromotionQueue | `Promotion/queue/{creator}` | uint64 (enqueue block height, big-endian, telemetry only) | Set of authors with pending ephemeral content awaiting eager EndBlocker promotion to permanent. Enqueued by the `AfterMemberAdmitted` hook from x/rep. Exported verbatim in genesis (`promotion_queue`, with heights): it is hook-driven and cannot be rebuilt from the posts. |

**ID Assignment:**
- Post and reply IDs are each auto-incrementing starting from 0 (separate counters)
- Tombstoned posts/replies retain their IDs; IDs are never reused
- Counters persist across deletions

**Reaction Keys:**
- `reply_id = 0` in the key means the reaction targets the post itself
- `reply_id > 0` means the reaction targets that specific reply

**Rate Limit Entries:**
- Each `RateLimitEntry` stores `{count: uint32, day: uint64}` where `day = block_time / 86400`
- `action_type` is one of: `post`, `reply`, `react`, `pin`
- On read, if `entry.day != current_day`, the count resets to 0 (lazy cleanup — no EndBlocker needed)
- Each address has at most one entry per action type (current day's counter)

---

## 5. Messages

### 5.1. CreatePost

Create a new blog post.

```protobuf
message MsgCreatePost {
  string creator = 1;                                  // Post author address
  string title = 2;                                    // Post title
  string body = 3;                                     // Post content
  sparkdream.common.v1.ContentType content_type = 4;   // Content encoding hint
  int32 min_reply_trust_level = 5;                     // Minimum trust level to reply (-1 to 4, default: 0)
  string author_bond = 6;                              // Optional DREAM amount to lock as author bond (cosmossdk.io/math.Int, nullable)
  uint64 initiative_id = 7;                            // Optional: reference an x/rep initiative (0 = none, immutable after creation)
}

message MsgCreatePostResponse {
  uint64 id = 1;  // Assigned post ID
}
```

**Validation:**
- Creator address must be valid bech32
- Title must be non-empty
- Body must be non-empty
- `len(title)` ≤ `params.max_title_length`
- `len(body)` ≤ `params.max_body_length`
- `min_reply_trust_level` must be between -1 and 4 inclusive
- Creator must not exceed `params.max_posts_per_day`
- If `author_bond` is non-nil and positive: validated by `RepKeeper.CreateAuthorBond` (checks cap, existing bond, DREAM balance)
- If `initiative_id` is non-zero: validated by `RepKeeper.ValidateInitiativeReference` (checks initiative exists and is active)

**Storage Fee:**
1. `contentBytes = len(title) + len(body)`
2. `fee = cost_per_byte.amount * contentBytes`
3. Fee sent from creator to the `blog` module account, then immediately burned
4. Skipped if `cost_per_byte_exempt` is true or `cost_per_byte` is zero/nil

**Logic:**
1. Validate creator address
2. Retrieve params and validate content lengths
3. Check rate limit for posts (`params.max_posts_per_day`; the shield module address is exempt, see section 23.4)
4. Charge and burn storage fee (skipped for anonymous posts: the shield module account would pay it from its gas reserve, not the anonymous member)
5. Determine TTL: if `RepKeeper.IsActiveMember(ctx, creator)` is true and the creator is not the shield module address, `expires_at = 0` (permanent); otherwise `expires_at = block_time + params.ephemeral_content_ttl` (ephemeral, 0 if `ephemeral_content_ttl == 0`). Anonymous posts pass the membership gate but always stay ephemeral; conviction renewal is what keeps them alive
6. Create Post object with creator, content, content_type, `created_at = block_time`, `status = POST_STATUS_ACTIVE`, `replies_enabled = true`, `fee_bytes_high_water = len(title) + len(body)`, `expires_at` from step 5
7. Call `AppendPost` to assign ID, store post, increment counter, and add to `CreatorPostIndex`
8. If `initiative_id` is non-zero and `RepKeeper` is available: call `RepKeeper.ValidateInitiativeReference(ctx, initiativeId)`. Fail the tx if validation fails. Then call `RepKeeper.RegisterContentInitiativeLink(ctx, initiativeId, targetType, postID)` to link the content for conviction propagation.
9. If `author_bond` is non-nil and positive and `RepKeeper` is available: call `RepKeeper.CreateAuthorBond(ctx, creator, STAKE_TARGET_BLOG_AUTHOR_BOND, postID, amount)`. Fail the tx if bond creation fails.
10. If `expires_at > 0`: add to `ExpiryIndex`
11. Increment rate limit counter
12. Emit `blog.post.created` event
13. Return assigned ID

### 5.2. UpdatePost

Update an existing post. This is a **full-replacement** operation — all fields are applied from the message. Callers must fetch the current post state and re-specify all fields, modifying only the ones they wish to change.

```protobuf
message MsgUpdatePost {
  string creator = 1;                                  // Must be original creator
  string title = 2;                                    // New title
  string body = 3;                                     // New body
  uint64 id = 4;                                       // Post ID to update
  sparkdream.common.v1.ContentType content_type = 5;   // Content encoding hint
  bool replies_enabled = 6;                            // Whether replies are accepted
  int32 min_reply_trust_level = 7;                     // Minimum trust level to reply (-1 to 4)
}

message MsgUpdatePostResponse {}
```

**Validation:**
- Creator address must be valid bech32
- Post must exist and have `status = POST_STATUS_ACTIVE` (`ErrPostDeleted` if tombstoned, `ErrPostHidden` if hidden)
- Sender must be original creator (`ErrUnauthorized` otherwise)
- New content must satisfy length constraints
- `min_reply_trust_level` must be between -1 and 4 inclusive

**Storage Fee (high-water mark):**
1. `newBytes = len(new_title) + len(new_body)`
2. `highWater = post.fee_bytes_high_water`
3. If `newBytes > highWater`: charge `cost_per_byte.amount * (newBytes - highWater)`, then burn; update `post.fee_bytes_high_water = newBytes`
4. If `newBytes ≤ highWater`: no fee charged; `fee_bytes_high_water` unchanged

This prevents the shrink-then-expand exploit: a user cannot shrink a post to 1 byte and then expand to max size for near-zero cost, because the high-water mark remembers the peak size already paid for.

**Logic:**
1. Validate creator address
2. Retrieve existing post, verify it is active and verify ownership
3. Validate new content lengths and `min_reply_trust_level`
4. Charge and burn storage fee (if new size exceeds high-water mark; skipped when the creator is the shield module account)
5. Update post fields: title, body, content_type, replies_enabled, min_reply_trust_level
6. Set `updated_at = block_time`, `edited = true`, `edited_at = block_time`; update `fee_bytes_high_water` if applicable
7. **`expires_at` is not modified** — updates do not reset or extend the TTL. Ephemeral content cannot be kept alive by periodic edits
8. Store updated post
9. Emit `blog.post.updated` event

### 5.3. DeletePost

Tombstone a post. The post's title and body are cleared and its status is set to `POST_STATUS_DELETED`. All replies, reactions, and reaction counts are preserved intact.

```protobuf
message MsgDeletePost {
  string creator = 1;  // Must be original creator
  uint64 id = 2;       // Post ID to delete
}

message MsgDeletePostResponse {}
```

**Validation:**
- Post must exist and have `status = POST_STATUS_ACTIVE` or `status = POST_STATUS_HIDDEN` (`ErrPostDeleted` otherwise)
- Sender must be original creator

**Logic:**
1. Validate creator address
2. Retrieve existing post and verify it is not tombstoned
3. Verify ownership
4. Set `title = ""`, `body = ""`, `status = POST_STATUS_DELETED`, `updated_at = block_time`, clear `hidden_by` and `hidden_at`
5. If `expires_at > 0`: remove from `ExpiryIndex` (prevents stale entry iteration in EndBlocker)
6. If `initiative_id > 0`: remove content initiative link via `RepKeeper.RemoveContentInitiativeLink`
7. Store tombstoned post (retains `CreatorPostIndex` entry — `ListPostsByCreator` includes tombstoned posts)
8. Emit `blog.post.deleted` event

### 5.4. HidePost

Hide a post (author self-moderation). Hidden posts are excluded from `ListPost` query results. The post title and body are preserved in state so that `UnhidePost` can restore it. Replies, reactions, and reaction counts are preserved intact.

```protobuf
message MsgHidePost {
  string creator = 1;  // Must be post author
  uint64 id = 2;       // Post ID to hide
}

message MsgHidePostResponse {}
```

**Validation:**
- Post must exist and have `status = POST_STATUS_ACTIVE` (`ErrPostDeleted` if tombstoned, `ErrPostHidden` if already hidden)
- Creator must be the post author

**Logic:**
1. Validate creator address
2. Retrieve existing post and verify it is active
3. Verify creator is post author
4. If `initiative_id > 0`: remove content initiative link via `RepKeeper.RemoveContentInitiativeLink` (link is re-registered on unhide)
5. Set `status = POST_STATUS_HIDDEN`, `hidden_by = creator`, `hidden_at = block_time`
6. **`expires_at` is not modified** — hiding does not pause or extend the TTL. If the post is ephemeral, it will still be tombstoned by the EndBlocker when the TTL elapses, making the hide irreversible
7. Store hidden post
8. Emit `blog.post.hidden` event

### 5.5. UnhidePost

Restore a previously hidden post.

```protobuf
message MsgUnhidePost {
  string creator = 1;  // Must be post author
  uint64 id = 2;       // Post ID to unhide
}

message MsgUnhidePostResponse {}
```

**Validation:**
- Post must currently have `status = POST_STATUS_HIDDEN` (`ErrPostNotHidden` otherwise)
- Creator must be the post author

**Logic:**
1. Validate creator address
2. Retrieve existing post and verify it is hidden
3. Verify creator is post author
4. Set `status = POST_STATUS_ACTIVE`, clear `hidden_by` and `hidden_at`
5. Store restored post
6. If `initiative_id > 0`: re-register content initiative link via `RepKeeper.RegisterContentInitiativeLink`
7. Emit `blog.post.unhidden` event

### 5.6. UpdateParams

Governance parameter update (all fields).

```protobuf
message MsgUpdateParams {
  string authority = 1;  // Must be x/gov module account
  Params params = 2;     // New parameters
}

message MsgUpdateParamsResponse {}
```

**Validation:**
- Sender must be governance authority
- New params must pass `Validate()`

### 5.7. UpdateOperationalParams

Council-gated update for operational parameters only. This allows the Operations Committee to adjust fees and rate limits without a full governance proposal.

```protobuf
message MsgUpdateOperationalParams {
  string authority = 1;                            // Must be council-authorized
  BlogOperationalParams operational_params = 2;    // New operational parameters
}

message MsgUpdateOperationalParamsResponse {}
```

**Authorization:**
- Checked via `CommonsKeeper.IsCouncilAuthorized(ctx, addr, "commons", "operations")`
- Falls back to governance authority check if `CommonsKeeper` is not wired

**Validation:**
- Operational params must pass `BlogOperationalParams.Validate()`
- Merged params (current params with operational fields replaced) must pass full `Params.Validate()`

**Logic:**
1. Verify authority is council-authorized
2. Validate operational params
3. Get current params
4. Apply operational params: `currentParams.ApplyOperationalParams(op)`
5. Validate merged result
6. Store merged params
7. Emit `blog.operational_params.updated` event

### 5.8. CreateReply

Create a threaded reply to a blog post. Access is controlled by the post's `min_reply_trust_level` setting.

```protobuf
message MsgCreateReply {
  string creator = 1;                                  // Reply author
  uint64 post_id = 2;                                 // Target blog post
  uint64 parent_reply_id = 3;                         // 0 = top-level, >0 = nested under reply
  string body = 4;                                     // Reply content
  sparkdream.common.v1.ContentType content_type = 5;   // Content encoding hint
  string author_bond = 6;                              // Optional DREAM amount to lock as author bond (cosmossdk.io/math.Int, nullable)
}

message MsgCreateReplyResponse {
  uint64 id = 1;  // Assigned reply ID
}
```

**Validation:**
- Creator must be valid bech32
- Post must exist and have `status = POST_STATUS_ACTIVE` (`ErrPostDeleted` if tombstoned, `ErrPostHidden` if hidden)
- `post.replies_enabled` must be true
- Creator must meet the post's `min_reply_trust_level` requirement:
  - If `-1` (open): any valid address (no membership check)
  - If `0` (NEW): creator must be an active member (`RepKeeper.IsActiveMember`)
  - If `1-4`: creator must be an active member with `RepKeeper.GetTrustLevel(ctx, addr) >= min_reply_trust_level`
  - Anonymous (shield module) creator: compared against the trust level the ZK proof established (`shieldtypes.ProvenTrustLevel(ctx)`); with no proven level in the context the reply is refused. The thread-author exemption never applies
- Body must be non-empty
- `len(body)` ≤ `params.max_reply_length`
- If `parent_reply_id > 0`: parent reply must exist, belong to the same post, have `status = REPLY_STATUS_ACTIVE` (`ErrReplyDeleted` if tombstoned, `ErrReplyHidden` if hidden), and `parent.depth + 1` ≤ `params.max_reply_depth`
- Creator must not exceed `params.max_replies_per_day`
- If `author_bond` is non-nil and positive: validated by `RepKeeper.CreateAuthorBond` (checks cap, existing bond, DREAM balance)

**Storage Fee:**
- `fee = cost_per_byte.amount * len(body)` (same model as posts)

**Logic:**
1. Validate creator address
2. Retrieve params
3. Validate post exists, is active, and accepts replies
4. Check creator meets the post's `min_reply_trust_level`
5. If nested: validate parent reply exists and is active (not tombstoned or hidden), compute depth
6. Validate body length (`params.max_reply_length`)
7. Check rate limit for replies (`params.max_replies_per_day`; the shield module address is exempt)
8. Charge and burn storage fee (skipped for anonymous replies: the shield module account would pay it from its gas reserve, not the anonymous member)
9. Determine TTL: if `RepKeeper.IsActiveMember(ctx, creator)` is true and the creator is not the shield module address, `expires_at = 0` (permanent); otherwise `expires_at = block_time + params.ephemeral_content_ttl` (ephemeral, 0 if `ephemeral_content_ttl == 0`). Note: when `min_reply_trust_level >= 0`, creator is already verified as an active member in step 4, so TTL is always 0; this check only produces non-zero TTL for the `-1` (open) case and for anonymous replies
10. Create Reply with `depth`, `created_at = block_time`, `status = REPLY_STATUS_ACTIVE`, `fee_bytes_high_water = len(body)`, `expires_at` from step 9
11. Store reply via `AppendReply`
12. If `author_bond` is non-nil and positive and `RepKeeper` is available: call `RepKeeper.CreateAuthorBond(ctx, creator, STAKE_TARGET_BLOG_AUTHOR_BOND, replyID, amount)`. Fail the tx if bond creation fails.
13. Increment `post.reply_count`
14. If `expires_at > 0`: add to `ExpiryIndex`
15. Increment rate limit counter
16. Emit `blog.reply.created` event
17. Return assigned ID

### 5.9. UpdateReply

Update an existing reply. Only the reply author can update.

```protobuf
message MsgUpdateReply {
  string creator = 1;                                  // Must be reply author
  uint64 id = 2;                                       // Reply ID to update
  string body = 3;                                     // New body content
  sparkdream.common.v1.ContentType content_type = 4;   // Content encoding hint
}

message MsgUpdateReplyResponse {}
```

**Validation:**
- Creator must be reply author
- Reply must exist and have `status = REPLY_STATUS_ACTIVE` (`ErrReplyDeleted` or `ErrReplyHidden` otherwise)
- New body must be non-empty and ≤ `params.max_reply_length`

**Storage Fee (high-water mark):**
- Same model as UpdatePost: charged only when new size exceeds `fee_bytes_high_water`

**Logic:**
1. Validate creator and ownership
2. Validate new body length
3. Charge fee if `len(new_body) > reply.fee_bytes_high_water`; update high-water mark if applicable
4. Update reply: set new body, content_type, `edited = true`, `edited_at = block_time`
5. **`expires_at` is not modified** — same as UpdatePost, updates do not extend the TTL
6. Store updated reply
7. Emit `blog.reply.updated` event

### 5.10. DeleteReply

Tombstone a reply. The reply's body is cleared and its status is set to `REPLY_STATUS_DELETED`. Child replies and reactions are preserved intact — no reparenting is needed since the parent tombstone remains in the tree.

```protobuf
message MsgDeleteReply {
  string creator = 1;  // Reply author OR post author
  uint64 id = 2;       // Reply ID to delete
}

message MsgDeleteReplyResponse {}
```

**Authorization:**
- Reply author can delete their own reply
- Post author can delete any reply on their post

**Logic:**
1. Validate creator address
2. Retrieve reply and its parent post
3. Verify reply has `status = REPLY_STATUS_ACTIVE` or `status = REPLY_STATUS_HIDDEN` (`ErrReplyDeleted` otherwise)
4. Verify authorization (reply author or post author)
5. Set `body = ""`, `status = REPLY_STATUS_DELETED`
6. If `expires_at > 0`: remove from `ExpiryIndex` (prevents stale entry iteration in EndBlocker)
7. Store tombstoned reply
8. If reply was `REPLY_STATUS_ACTIVE`: decrement `post.reply_count` (skip if reply was already hidden — `reply_count` was decremented by HideReply)
9. Emit `blog.reply.deleted` event

### 5.11. HideReply

Hide a reply (post author moderation). Hidden replies are excluded from all query results. The reply body is preserved in state so that `UnhideReply` can restore it.

```protobuf
message MsgHideReply {
  string creator = 1;  // Must be post author
  uint64 id = 2;       // Reply ID to hide
}

message MsgHideReplyResponse {}
```

**Validation:**
- Creator must be the author of the post that the reply belongs to
- Reply must have `status = REPLY_STATUS_ACTIVE`

**Logic:**
1. Retrieve reply and parent post
2. Verify creator is post author
3. Set `status = REPLY_STATUS_HIDDEN`, `hidden_by = creator`, `hidden_at = block_time`
4. **`expires_at` is not modified** — hiding does not pause or extend the TTL. If the reply is ephemeral, it will still be tombstoned by the EndBlocker when the TTL elapses, making the hide irreversible (same behavior as HidePost — see Section 5.4)
5. Decrement `post.reply_count` (hidden replies are not "active")
6. Store hidden reply
7. Emit `blog.reply.hidden` event

### 5.12. UnhideReply

Restore a previously hidden reply.

```protobuf
message MsgUnhideReply {
  string creator = 1;  // Must be post author
  uint64 id = 2;       // Reply ID to unhide
}

message MsgUnhideReplyResponse {}
```

**Validation:**
- Creator must be the post author
- Reply must currently have `status = REPLY_STATUS_HIDDEN` (`ErrReplyNotHidden` otherwise)

**Logic:**
1. Retrieve reply and parent post
2. Verify creator is post author and reply is hidden
3. Set `status = REPLY_STATUS_ACTIVE`, clear `hidden_by` and `hidden_at`
4. Increment `post.reply_count`
5. Store restored reply
6. Emit `blog.reply.unhidden` event

### 5.13. React

Add or change a reaction on a post or reply. Eligibility is governed by the post's `min_reply_trust_level` — the same knob that controls replies (see §3.1). One reaction per user per target — calling again with a different type replaces the previous reaction. Anonymous reactions are the exception: see **Anonymous reactions** below.

```protobuf
message MsgReact {
  string creator = 1;              // Reactor (subject to post.min_reply_trust_level)
  uint64 post_id = 2;             // Target post
  uint64 reply_id = 3;            // Target reply (0 = reacting to the post)
  ReactionType reaction_type = 4;  // Selected reaction
}

message MsgReactResponse {}
```

**Validation:**
- Creator must be valid bech32
- Post must exist and have `status = POST_STATUS_ACTIVE` (`ErrPostDeleted` if tombstoned, `ErrPostHidden` if hidden)
- If `reply_id > 0`: reply must exist, belong to the post, and have `status = REPLY_STATUS_ACTIVE` (`ErrReplyDeleted` or `ErrReplyHidden` otherwise)
- `reaction_type` must not be `UNSPECIFIED`
- Creator must meet the post's `min_reply_trust_level` requirement (see §3.1 for the value table):
  - If `-1`: no membership required (open to all)
  - If `0`: creator must be an active member (`RepKeeper.IsActiveMember(ctx, creator)`)
  - If `1-4`: creator must be an active member with `RepKeeper.GetTrustLevel(ctx, creator) >= min_reply_trust_level`
  - For reactions on a reply (`reply_id > 0`), the parent post's setting applies
  - Anonymous (shield module) creator: compared against the proven trust level (`shieldtypes.ProvenTrustLevel(ctx)`); no proven level in the context means refused. The thread-author exemption never applies
  - Returns `ErrNotMember` when the post requires membership and the creator isn't an active member; `ErrInsufficientTrustLevel` when the creator is a member but doesn't meet a higher trust-level bar
- Creator must not exceed `params.max_reactions_per_day` (only counted for new reactions, not changes)

> **Note on validation order.** Post/reply existence and active-status checks run *before* the eligibility check (eligibility needs `post.min_reply_trust_level`). As a result, an ineligible reactor on a missing or hidden post will see `ErrPostNotFound` / `ErrPostHidden` / `ErrPostDeleted` rather than the eligibility error. Post visibility on a public blog is already public, so this is acceptable; documented here to make the ordering explicit.

**Reaction Fee:**
- A flat `params.reaction_fee` is charged when adding a **new** reaction (sent to blog module, then burned)
- **Changing** an existing reaction to a different type: no additional fee
- **Removing** a reaction: no fee
- Skipped if `reaction_fee_exempt` is true or `reaction_fee` is zero/nil
- Never charged for anonymous reactions: the shield module account would pay it from its gas reserve, not the anonymous member

**Anonymous reactions.** Every anonymous reaction carries the shield module address as creator, so reactions cannot be tracked per creator. An anonymous reaction stores no `Reaction` record and no `ReactorIndex` entry, skips the existing-reaction lookup (no change or no-op path), and simply increments the type count in `ReactionCounts`. x/shield's nullifier (domain 8, scoped by `reply_id|post_id` — the reply when reacting to one, else the post; section 21.1) limits each member to one anonymous reaction per post and one per reply, matching the one-reaction-per-target rule identified members get, and the per-address daily rate limit does not apply. Anonymous reactions therefore cannot be changed or removed. The two limits are independent: the chain cannot tell which member is behind an anonymous reaction (that is the point), so a member may react once openly and once anonymously to the same post or reply, and both count in `ReactionCounts`. The counts are therefore reactions, not distinct people: at most two per member per target. Clients must not present them as a head count. Forum and collect up/downvotes behave the same way.

**Logic:**
1. Validate creator address and reaction type, look up the post (and reply if `reply_id > 0`), check post/reply are active
2. Check creator meets the post's `min_reply_trust_level`
3. Check for existing reaction by this user on this target
4. If exists with same type: no-op
5. If exists with different type: decrement old type count, increment new type count, update record (no fee)
6. If new: check rate limit, charge and burn reaction fee, create reaction record, add to `ReactorIndex`, increment type count in `ReactionCounts`, increment rate limit counter
7. Emit `blog.reaction.added` or `blog.reaction.changed` event

### 5.14. RemoveReaction

Remove your own reaction from a post or reply.

```protobuf
message MsgRemoveReaction {
  string creator = 1;   // Must be the reactor
  uint64 post_id = 2;   // Target post
  uint64 reply_id = 3;  // Target reply (0 = post reaction)
}

message MsgRemoveReactionResponse {}
```

**Validation:**
- Reaction must exist for this creator on this target
- Active membership is **not** required — deactivated members can still clean up their own reactions (deliberate design choice)

**Logic:**
1. Retrieve existing reaction
2. Decrement the appropriate count in `ReactionCounts`
3. Delete reaction record and remove from `ReactorIndex`
4. Emit `blog.reaction.removed` event

### 5.15. PinPost

Set the pinned **display** marker on a post that is already permanent. Pin is intentionally split from the lifecycle promotion of ephemeral content (which lives in `MsgMakePostPermanent`, §5.17). Pinning leaves `expires_at` and the conviction-sustained flag untouched.

```protobuf
message MsgPinPost {
  string creator = 1;  // Must be active member at pin_min_trust_level+
  uint64 id = 2;       // Post ID to pin (must already be permanent)
}

message MsgPinPostResponse {}
```

**Validation:**
- Post must exist and have `status = POST_STATUS_ACTIVE` (rejects `POST_STATUS_HIDDEN` and `POST_STATUS_DELETED`)
- Post must already be permanent (`expires_at == 0`); ephemeral posts are rejected with `ErrCannotPinEphemeral`. The caller must promote with `MsgMakePostPermanent` first.
- Post must not already be pinned (`ErrAlreadyPinned`)
- Creator must be an active member with `RepKeeper.GetTrustLevel(ctx, addr) >= params.pin_min_trust_level`
  - Returns `ErrNotMember` when the caller isn't an active member (regardless of `pin_min_trust_level`); `ErrInsufficientTrustLevel` when the caller is a member but the trust level is below the bar — same dual-error semantics used for `MsgReact` and `MsgCreateReply` (see §5.13)
- Creator must not exceed `params.max_pins_per_day` (shared counter with `MsgUnpinPost`, `MsgPinReply`, `MsgUnpinReply`; MakePermanent draws from the separate `max_make_permanent_per_day` counter)

**Logic:**
1. Validate creator address
2. Retrieve post, verify status, permanence, and not-already-pinned
3. Verify membership/trust level
4. Check rate limit (`params.max_pins_per_day`)
5. Set `pinned_by = creator`, `pinned_at = block_time`. **No change to `expires_at` or `conviction_sustained`** (strict separation).
6. Increment rate limit counter
7. Store updated post
8. Emit `blog.post.pinned` event

### 5.16. PinReply

Set the pinned display marker on a reply that is already permanent. Mirrors `MsgPinPost`: pin no longer promotes; pair with `MsgMakeReplyPermanent` for ephemeral replies.

```protobuf
message MsgPinReply {
  string creator = 1;  // Must be active member at pin_min_trust_level+
  uint64 id = 2;       // Reply ID to pin (must already be permanent)
}

message MsgPinReplyResponse {}
```

**Validation:**
- Reply must exist and have `status = REPLY_STATUS_ACTIVE`
- Reply must already be permanent (`expires_at == 0`); ephemeral replies are rejected with `ErrCannotPinEphemeral`
- Reply must not already be pinned (`ErrAlreadyPinned`)
- Creator must be an active member with `RepKeeper.GetTrustLevel(ctx, addr) >= params.pin_min_trust_level` (dual-error semantics as `MsgPinPost`)
- Creator must not exceed `params.max_pins_per_day` (shared counter with all pin / unpin messages; MakePermanent draws from the separate `max_make_permanent_per_day` counter)

**Logic:**
1. Validate creator address
2. Retrieve reply, verify status, permanence, and not-already-pinned
3. Verify membership/trust level
4. Check rate limit
5. Set `pinned_by = creator`, `pinned_at = block_time`. No change to `expires_at` or `conviction_sustained`.
6. Increment rate limit counter
7. Store updated reply
8. Emit `blog.reply.pinned` event

### 5.17. MakePostPermanent

Promote an ephemeral post to permanent by clearing `expires_at`, dropping its `ExpiryIndex` and `EphemeralByAuthorIndex` entries, and clearing any `conviction_sustained` flag. **Display markers (`pinned_by`, `pinned_at`) are not touched** — strict separation from `MsgPinPost`.

```protobuf
message MsgMakePostPermanent {
  string creator = 1;  // Must be active member at make_permanent_min_trust_level+
  uint64 id = 2;       // Post ID to promote
}

message MsgMakePostPermanentResponse {}
```

**Validation:**
- Post must exist and have `status = POST_STATUS_ACTIVE` (rejects HIDDEN and DELETED)
- Post must not have already expired (`block_time < expires_at`); the EndBlocker may otherwise race the promotion with tombstoning (`ErrPostExpired`)
- Caller must meet `params.make_permanent_min_trust_level` (default PROVISIONAL); dual-error semantics with `ErrNotMember` / `ErrInsufficientTrustLevel` as elsewhere
- Caller must not exceed `params.max_make_permanent_per_day` (the dedicated MakePermanent counter, shared with `MsgMakeReplyPermanent` and independent of `max_pins_per_day` / `max_posts_per_day`)

**Idempotence:** Calling `MsgMakePostPermanent` on an already-permanent post (`expires_at == 0`) is a success no-op. The caller still consumes a MakePermanent rate-limit slot, so the post can't be used as a free probe of trust-level eligibility.

**Logic:**
1. Validate caller address
2. Retrieve post and verify status and not-expired
3. Verify caller's trust level
4. Check rate limit
5. If `expires_at == 0`: idempotent success — increment rate limit and return.
6. Capture `old_expires_at`, set `expires_at = 0`. If `conviction_sustained == true`: clear it.
7. Store updated post
8. Remove the matching `ExpiryIndex` entry and the matching `EphemeralByAuthorIndex` entry
9. Increment rate limit
10. Emit `blog.post.upgraded` event with `via = make_permanent` (distinguishes the curator-driven path from `via = promotion_queue` and the TTL-time lazy upgrade)

### 5.18. MakeReplyPermanent

Mirror of `MsgMakePostPermanent` for replies.

```protobuf
message MsgMakeReplyPermanent {
  string creator = 1;
  uint64 id = 2;
}

message MsgMakeReplyPermanentResponse {}
```

**Validation:** identical shape to `MsgMakePostPermanent` against the reply.

**Logic:** identical shape; emits `blog.reply.upgraded` with `via = make_permanent`.

### 5.19. UnpinPost

Clear the pinned display marker. The post **stays permanent** — no TTL is re-introduced.

```protobuf
message MsgUnpinPost {
  string creator = 1;
  uint64 id = 2;
}

message MsgUnpinPostResponse {}
```

**Validation:**
- Post must exist, be `POST_STATUS_ACTIVE`, and currently pinned (`ErrNotPinned` otherwise)
- Caller must meet `params.pin_min_trust_level` (same gate as Pin)
- Shared `max_pins_per_day` rate limit applies

**Logic:**
1. Verify caller, post status, and that `pinned_by != ""`
2. Verify trust level + rate limit
3. Clear `pinned_by = ""`, `pinned_at = 0`. **`expires_at` stays 0** (permanence is preserved; Unpin is purely a marker reversal).
4. Increment rate limit
5. Emit `blog.post.unpinned` (attributes include the prior `was_pinned_by` for audit)

### 5.20. UnpinReply

Mirror of `MsgUnpinPost` for replies. Emits `blog.reply.unpinned`.

---

## 6. Queries

| Query | Endpoint | Input | Output |
|-------|----------|-------|--------|
| `Params` | `/sparkdream/blog/v1/params` | - | Current Params |
| `ShowPost` | `/sparkdream/blog/v1/show_post/{id}` | id (uint64) | Post |
| `ListPost` | `/sparkdream/blog/v1/list_post` | pagination, exclude_profile_bios | []Post |
| `ShowReply` | `/sparkdream/blog/v1/show_reply/{id}` | id (uint64) | Reply |
| `ListReplies` | `/sparkdream/blog/v1/list_replies/{post_id}` | post_id, filters, include_hidden, pagination | []Reply |
| `ReactionCounts` | `/sparkdream/blog/v1/reaction_counts/{post_id}` | post_id, reply_id | ReactionCounts |
| `UserReaction` | `/sparkdream/blog/v1/user_reaction/{creator}/{post_id}` | creator, post_id, reply_id | Reaction |
| `ListReactions` | `/sparkdream/blog/v1/list_reactions/{post_id}` | post_id, reply_id, pagination | []Reaction |
| `ListReactionsByCreator` | `/sparkdream/blog/v1/list_reactions_by_creator/{creator}` | creator, pagination | []Reaction |
| `ListPostsByCreator` | `/sparkdream/blog/v1/list_posts_by_creator/{creator}` | creator, include_hidden, exclude_profile_bios, pagination | []Post |
| `ListExpiringContent` | `/sparkdream/blog/v1/list_expiring_content` | expires_before, content_type, pagination | []Post + []Reply |
| `PostBody` | `/sparkdream/blog/v1/post_body/{id}` | id (uint64) | body, content_type, media_flags, body_hash |
| `ReplyBody` | `/sparkdream/blog/v1/reply_body/{id}` | id (uint64) | body, content_type, media_flags, body_hash |

Every query that returns `Post` or `Reply` records returns `body = ""` for media-labelled content (`media_flags != 0`); `PostBody` / `ReplyBody` return the stored body (see §3.1, Media labels).

### 6.1. Params

Returns current module parameters. Returns default params if none are set.

```protobuf
message QueryParamsRequest {}

message QueryParamsResponse {
  Params params = 1;
}
```

### 6.2. ShowPost

Returns a single post by ID. Tombstoned posts are returned with `status = POST_STATUS_DELETED` and empty title/body. Hidden posts are returned with `status = POST_STATUS_HIDDEN` and full content preserved — this allows post authors to view their hidden posts by ID for unhide decisions. Clients should check the `status` field and display accordingly.

```protobuf
message QueryShowPostRequest {
  uint64 id = 1;
}

message QueryShowPostResponse {
  Post post = 1;
}
```

**Errors:**
- Returns `ErrKeyNotFound` if post doesn't exist (never assigned or invalid ID)

### 6.3. ListPost

Returns paginated list of all posts. Hidden posts are excluded from the default listing. Tombstoned posts are included with `status = POST_STATUS_DELETED` and empty title/body — clients should check the `status` field and display accordingly (e.g., "[deleted]" placeholder).

```protobuf
message QueryListPostRequest {
  cosmos.base.query.v1beta1.PageRequest pagination = 1;
}

message QueryListPostResponse {
  repeated Post post = 1;
  cosmos.base.query.v1beta1.PageResponse pagination = 2;
}
```

### 6.4. ShowReply

Returns a single reply by ID. Tombstoned replies are returned with `status = REPLY_STATUS_DELETED` and empty body. Hidden replies are returned with `status = REPLY_STATUS_HIDDEN` and full content preserved — this allows post authors to view hidden replies by ID for unhide decisions. Clients should check the `status` field and display accordingly.

```protobuf
message QueryShowReplyRequest {
  uint64 id = 1;
}

message QueryShowReplyResponse {
  Reply reply = 1;
}
```

**Errors:**
- Returns `ErrKeyNotFound` if reply doesn't exist

### 6.5. ListReplies

Returns paginated replies for a post with optional parent filtering. Hidden replies are excluded by default; set `include_hidden = true` to include them (useful for post authors reviewing their moderation actions). Tombstoned replies are always included (with empty body) to preserve thread structure.

```protobuf
message QueryListRepliesRequest {
  uint64 post_id = 1;                                        // Required: which post
  bool filter_by_parent = 2;                                 // Whether to filter by parent_reply_id
  uint64 parent_reply_id = 3;                                // Only used when filter_by_parent = true (0 = top-level only)
  cosmos.base.query.v1beta1.PageRequest pagination = 4;
  bool include_hidden = 5;                                   // Include hidden replies in results (default: false)
}

message QueryListRepliesResponse {
  repeated Reply replies = 1;
  cosmos.base.query.v1beta1.PageResponse pagination = 2;
}
```

**Filtering behavior:**
- `filter_by_parent = false`: returns ALL non-hidden replies for the post (any depth)
- `filter_by_parent = true, parent_reply_id = 0`: returns only top-level replies
- `filter_by_parent = true, parent_reply_id = N`: returns only direct children of reply N
- `include_hidden = true`: includes hidden replies (with `status = REPLY_STATUS_HIDDEN`) in the results alongside active and tombstoned replies. Since queries are unauthenticated, this is available to anyone — the privacy model is that hidden content is excluded from *default* listings, not that it is secret

### 6.6. ListPostsByCreator

Returns paginated posts by a specific creator address. Hidden posts are excluded by default; set `include_hidden = true` to include them (useful for authors reviewing their own hidden posts for unhide decisions). Tombstoned posts are always included. Uses the `CreatorPostIndex` for efficient lookup.

```protobuf
message QueryListPostsByCreatorRequest {
  string creator = 1;                                          // Creator address
  cosmos.base.query.v1beta1.PageRequest pagination = 2;
  bool include_hidden = 3;                                     // Include hidden posts in results (default: false)
}

message QueryListPostsByCreatorResponse {
  repeated Post posts = 1;
  cosmos.base.query.v1beta1.PageResponse pagination = 2;
}
```

Since queries are unauthenticated, `include_hidden` is available to anyone — the privacy model is that hidden content is excluded from *default* listings, not that it is secret. Clients can use the `status` field to filter or display hidden posts differently.

`MsgDeletePost` keeps the post's `CreatorPostIndex` entry (genesis rebuilds the index from every post, tombstones included), so a creator's tombstones stay listed with empty title and body.

**Migrated authors (alias contract).** The canonical address's index prefix and each pre-migration address's prefix (`RepKeeper.AllAddressesOf`, canonical first) are paginated as **one ordered stream**: `limit` (default 100) bounds every page, `next_key` is the full index key (`{address}/{post_id}`) to resume at, `offset` and `count_total` count index keys across all the member's addresses, and no page repeats another page's posts. (Before, every alias's posts were appended in full to every page.)

### 6.7. ReactionCounts

Returns aggregate reaction counts for a post or a specific reply.

```protobuf
message QueryReactionCountsRequest {
  uint64 post_id = 1;    // Target post
  uint64 reply_id = 2;   // Target reply (0 = post counts)
}

message QueryReactionCountsResponse {
  ReactionCounts counts = 1;
}
```

### 6.8. UserReaction

Check what reaction (if any) a specific user has on a target.

```protobuf
message QueryUserReactionRequest {
  string creator = 1;     // User address
  uint64 post_id = 2;     // Target post
  uint64 reply_id = 3;    // Target reply (0 = post reaction)
}

message QueryUserReactionResponse {
  Reaction reaction = 1;  // nil if user has not reacted
}
```

### 6.9. ListExpiringContent

Returns paginated list of ephemeral content expiring before a given timestamp. Useful for curators who want to review and pin valuable content before it expires. Uses the `ExpiryIndex` for efficient prefix iteration.

```protobuf
message QueryListExpiringContentRequest {
  int64 expires_before = 1;                                  // Return content expiring at or before this Unix timestamp (0 = no time bound)
  string content_type = 2;                                   // Filter by type: "post", "reply", or "" (both)
  cosmos.base.query.v1beta1.PageRequest pagination = 3;
}

message QueryListExpiringContentResponse {
  repeated Post posts = 1;
  repeated Reply replies = 2;
  cosmos.base.query.v1beta1.PageResponse pagination = 3;
}
```

**Notes:**
- Hidden content is included (curators may want to review and pin it before expiry)
- Tombstoned content is excluded (already expired or manually deleted)
- Results are ordered by `expires_at` ascending (soonest to expire first)
- **Pagination** is key-based over the `ExpiryIndex` (timestamp-ordered, interleaving posts and replies); `pagination.offset` is not supported. A page holds at most `min(limit, 100)` results (default 100). Every visited index key counts against a scan budget of `limit x 10`, including keys the `content_type` filter or a tombstone skips, so a page may return fewer results (even none) together with a `next_key`; keep paging until `next_key` is empty. No single query walks the whole index, whatever `expires_before` is

### 6.10. ListReactions

Returns paginated individual reaction records for a post or reply. Useful for clients that want to display reactor identities alongside aggregate counts (e.g., "Alice, Bob, and 3 others liked this").

```protobuf
message QueryListReactionsRequest {
  uint64 post_id = 1;                                        // Target post
  uint64 reply_id = 2;                                       // Target reply (0 = post reactions)
  cosmos.base.query.v1beta1.PageRequest pagination = 3;
}

message QueryListReactionsResponse {
  repeated Reaction reactions = 1;
  cosmos.base.query.v1beta1.PageResponse pagination = 2;
}
```

**Notes:**
- Uses prefix iteration on `Reaction/value/{post_id}/{reply_id}/`
- Returns all reaction types; clients can filter by `reaction_type` as needed
- Post must exist; returns `ErrKeyNotFound` if post doesn't exist
- If `reply_id > 0`: reply must exist and belong to the post
- Reactions on content tombstoned by `MsgDeletePost`/`MsgDeleteReply` are returned (manual deletion preserves reactions). TTL expiry is different: the EndBlocker garbage-collects the reaction records **and** the aggregate counts of the content it tombstones (ephemeral content is the state-bloat path, Section 14 Pass 2), so an expired post or reply lists no reactions and reports zero counts
- Reactions on hidden content are returned (reactions are not affected by hide/unhide)

### 6.11. ListReactionsByCreator

Returns paginated reactions by a specific creator address. Useful for "my reactions" views where a user wants to see everything they've reacted to.

```protobuf
message QueryListReactionsByCreatorRequest {
  string creator = 1;                                          // Reactor address
  cosmos.base.query.v1beta1.PageRequest pagination = 2;
}

message QueryListReactionsByCreatorResponse {
  repeated Reaction reactions = 1;
  cosmos.base.query.v1beta1.PageResponse pagination = 2;
}
```

**Notes:**
- Uses prefix iteration on `ReactorIndex` (`Reaction/creator/{creator}/`), then fetches each `Reaction` record
- Returns reactions on all targets (posts and replies) regardless of target status — reactions on tombstoned or hidden content are included
- Creator address must be valid bech32

### 6.12. PostBody / ReplyBody

Return the stored body of one post or reply, including bodies the show and list queries withhold because `media_flags != 0`. Clients call these only after the combined scanner verdict for the record is clean, and must check `sha256(body) == body_hash`.

```protobuf
message QueryPostBodyRequest { uint64 id = 1; }

message QueryPostBodyResponse {
  string body = 1;
  sparkdream.common.v1.ContentType content_type = 2;
  uint32 media_flags = 3;
  bytes body_hash = 4;
}
// QueryReplyBodyRequest / QueryReplyBodyResponse: same shape.
```

**Errors:** `ErrKeyNotFound` if the record doesn't exist.

---

## 7. Keeper Methods

### 7.1. Post Operations

```go
// AppendPost creates a new post with auto-incremented ID
func (k Keeper) AppendPost(ctx context.Context, post types.Post) uint64

// SetPost stores/updates a post at its current ID
func (k Keeper) SetPost(ctx context.Context, post types.Post)

// GetPost retrieves a post by ID
func (k Keeper) GetPost(ctx context.Context, id uint64) (val types.Post, found bool)

// RemovePost deletes a post record from the store. Internal method — not called by any message handler; normal deletion uses tombstoning via MsgDeletePost.
func (k Keeper) RemovePost(ctx context.Context, id uint64)
```

### 7.2. Counter Operations

```go
// GetPostCount returns the current post counter (0 if unset)
func (k Keeper) GetPostCount(ctx context.Context) uint64

// SetPostCount updates the post counter
func (k Keeper) SetPostCount(ctx context.Context, count uint64)
```

### 7.3. Helper Methods

```go
// IsGovAuthority returns true if addr matches the module authority
func (k Keeper) IsGovAuthority(addr string) bool

// isCouncilAuthorized delegates to CommonsKeeper.IsCouncilAuthorized,
// falling back to IsGovAuthority if CommonsKeeper is nil
func (k Keeper) isCouncilAuthorized(ctx context.Context, addr string, council string, committee string) bool
```

### 7.4. Reply Operations

```go
// AppendReply creates a new reply with auto-incremented ID
func (k Keeper) AppendReply(ctx context.Context, reply types.Reply) uint64

// SetReply stores/updates a reply at its current ID
func (k Keeper) SetReply(ctx context.Context, reply types.Reply)

// GetReply retrieves a reply by ID
func (k Keeper) GetReply(ctx context.Context, id uint64) (val types.Reply, found bool)

// RemoveReply deletes a reply record from the store. Internal method — not called by any message handler; normal deletion uses tombstoning via MsgDeleteReply.
func (k Keeper) RemoveReply(ctx context.Context, id uint64)

// GetReplyCount returns the current reply counter (0 if unset)
func (k Keeper) GetReplyCount(ctx context.Context) uint64

// SetReplyCount updates the reply counter
func (k Keeper) SetReplyCount(ctx context.Context, count uint64)
```

### 7.5. Reaction Operations

```go
// SetReaction stores a reaction record (one per user per target)
func (k Keeper) SetReaction(ctx context.Context, reaction types.Reaction)

// GetReaction retrieves a user's reaction on a target
func (k Keeper) GetReaction(ctx context.Context, postId uint64, replyId uint64, creator string) (val types.Reaction, found bool)

// RemoveReaction deletes a reaction record
func (k Keeper) RemoveReaction(ctx context.Context, postId uint64, replyId uint64, creator string)

// GetReactionCounts retrieves aggregate counts for a target
func (k Keeper) GetReactionCounts(ctx context.Context, postId uint64, replyId uint64) types.ReactionCounts

// SetReactionCounts stores aggregate counts for a target
func (k Keeper) SetReactionCounts(ctx context.Context, postId uint64, replyId uint64, counts types.ReactionCounts)
```

### 7.6. Trust Level Check

```go
// meetsReplyTrustLevel checks if addr meets the post's min_reply_trust_level.
// If min_reply_trust_level == -1: always returns true (open to all).
// If min_reply_trust_level == 0: checks IsActiveMember.
// If min_reply_trust_level >= 1: checks IsActiveMember AND GetTrustLevel >= required.
// Network builds panic if RepKeeper is nil (hasRep; RepKeeper is required).
func (k Keeper) meetsReplyTrustLevel(ctx context.Context, addr sdk.AccAddress, minLevel int32) bool

// isActiveMember checks if addr is an active member via RepKeeper.
// Network builds panic if RepKeeper is nil (hasRep; RepKeeper is required).
func (k Keeper) isActiveMember(ctx context.Context, addr sdk.AccAddress) bool
```

### 7.6a. Author Bond (via RepKeeper)

Author bond operations are delegated to `RepKeeper` — x/blog does not implement these methods directly. The following RepKeeper methods are called from message handlers:

```go
// CreateAuthorBond locks DREAM as an author bond on content.
// Called from MsgCreatePost and MsgCreateReply when author_bond is non-nil and positive.
// targetType: STAKE_TARGET_BLOG_AUTHOR_BOND for both posts and replies.
RepKeeper.CreateAuthorBond(ctx context.Context, author sdk.AccAddress, targetType reptypes.StakeTargetType, targetID uint64, amount math.Int) (uint64, error)

// SlashAuthorBond burns the author bond on moderation action.
// NOT used by x/blog — blog hide is author-only self-moderation, not sentinel moderation.
// Authors can voluntarily unstake their bonds via x/rep's MsgUnstake.
RepKeeper.SlashAuthorBond(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) error

// GetAuthorBond retrieves the author bond stake for a content target.
RepKeeper.GetAuthorBond(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (reptypes.Stake, error)

// GetContentConviction returns the total conviction score for a content target.
// Clients query this via x/rep's ContentConviction RPC — x/blog does not embed conviction in its responses.
RepKeeper.GetContentConviction(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) (math.LegacyDec, error)

// GetContentStakes returns all conviction stakes on a content target.
RepKeeper.GetContentStakes(ctx context.Context, targetType reptypes.StakeTargetType, targetID uint64) ([]reptypes.Stake, error)
```

**Design note:** x/blog has no external moderation (no sentinel system), so `SlashAuthorBond` is never called from x/blog handlers. Author bonds are purely voluntary skin-in-the-game. If cross-module council moderation is added later, slash wiring can be added at that point.

### 7.6b. Content Reputation (x/rep)

Backing a dream is x/rep's content conviction stake: `MsgStake` on `STAKE_TARGET_BLOG_CONTENT`, or `STAKE_TARGET_BLOG_REPLY_CONTENT` for a reply. Besides counting as conviction it earns the author per-tag reputation once per rep epoch, under x/rep's rules (staker ESTABLISHED or higher, author an active member, a per-author cap per epoch; see [x-rep-spec.md, "Content reputation"](x-rep-spec.md#content-reputation)). Two things are specific to blog:

- **Only bonded dreams earn.** Nobody but the author can hide a dream, so an upheld x/rep content challenge is the only verdict that can take the reputation back, and a challenge needs an author bond. A post or a reply earns only while its author bond (§7.6a) is at least x/rep's `content_rep_min_author_bond` (default 100 DREAM). The bond is read at every accrual: withdrawn below the minimum, the dream stops earning and keeps what it earned. An unbonded dream can still be staked on for conviction (TTL renewal, initiative propagation) and earns its author nothing. A bond can only be attached when the post or reply is created.
- **Tags.** x/blog implements x/rep's `ContentRepSource` (`Keeper.ContentRepInfo`, `keeper/post.go`): a post reports its creator, its tags and whether it is `ACTIVE`. A reply carries no tags and is credited under its post's; it is live only while both it and its post are `ACTIVE`. A post with no tags is credited under x/rep's reserved `untagged` tag.

On a verdict x/blog makes no clawback call of its own: x/rep's `UpholdContentChallenge` takes back what the dream earned (`ClawBackContentRep`) when it burns the bond. Anonymous dreams earn nothing, since the author is the x/shield account. Deletion is different: `MsgDeletePost` calls `ClawBackContentRep(STAKE_TARGET_BLOG_CONTENT, id)` before it tombstones the post, and `MsgDeleteReply` calls it for the reply when the signer is the reply's own author, so an author who deletes their content forfeits what it earned (the delete fails if the forfeit cannot run). A reply the post's author deletes, and the replies under a deleted post, keep what they earned and stop earning. Taking the author bond to nothing or below `content_rep_min_author_bond` forfeits the same way (x/rep's `RemoveStake`), since the bond is what keeps the content challengeable.

### 7.7. Rate Limit Check

```go
// checkRateLimit reads the current day's counter for the given action type and address.
// Returns ErrRateLimitExceeded if the counter >= the configured limit.
// If the stored day differs from the current day, resets the counter (lazy cleanup).
func (k Keeper) checkRateLimit(ctx context.Context, actionType string, addr sdk.AccAddress, limit uint32) error

// incrementRateLimit increments the current day's counter for the given action type and address.
func (k Keeper) incrementRateLimit(ctx context.Context, actionType string, addr sdk.AccAddress)
```

### 7.8. Expiry Operations

```go
// AddToExpiryIndex adds a post or reply to the expiry index at the given timestamp.
// Called when creating ephemeral (anonymous or non-member) content with a non-zero expires_at.
func (k Keeper) AddToExpiryIndex(ctx context.Context, expiresAt int64, contentType string, id uint64)

// RemoveFromExpiryIndex removes a post or reply from the expiry index.
// Called when content is pinned (cleared TTL) or manually tombstoned before expiry.
func (k Keeper) RemoveFromExpiryIndex(ctx context.Context, expiresAt int64, contentType string, id uint64)

// TombstoneExpiredContent iterates the expiry index up to block_time and tombstones
// all expired anonymous posts and replies. Returns the count of tombstoned items.
// Called by EndBlocker (Pass 2).
func (k Keeper) TombstoneExpiredContent(ctx context.Context) uint64

// AddEphemeralAuthorIndex / RemoveEphemeralAuthorIndex maintain the author-keyed
// shadow of ExpiryIndex. Skipped automatically when `creator` is the shield
// module account (anonymous content is not tracked here).
func (k Keeper) AddEphemeralAuthorIndex(ctx context.Context, creator string, kind byte, id uint64)
func (k Keeper) RemoveEphemeralAuthorIndex(ctx context.Context, creator string, kind byte, id uint64)

// EnqueueAuthorForPromotion places `creator` in the promotion queue. Idempotent;
// invoked by BlogRepHooks.AfterMemberAdmitted.
func (k Keeper) EnqueueAuthorForPromotion(ctx context.Context, creator string)

// IsAuthorQueuedForPromotion reports whether the given author is currently in the
// promotion queue (exposed for tests and observability).
func (k Keeper) IsAuthorQueuedForPromotion(ctx context.Context, creator string) bool
```

**EndBlocker Pass 1 (promotion queue drain)** is implemented as a single private method on the keeper; callers do not invoke the drain directly. The two public Enqueue / IsQueued surfaces are intentionally narrow to keep the queue's internal data shape (FIFO + cursor handling) free to evolve.

### 7.9. Parameter Helpers (types)

```go
// ApplyOperationalParams copies cost_per_byte, cost_per_byte_exempt, reaction_fee,
// reaction_fee_exempt, max_posts_per_day, max_replies_per_day, max_reactions_per_day,
// ephemeral_content_ttl, max_pins_per_day, max_make_permanent_per_day,
// max_promotions_per_block, conviction_renewal_threshold, and
// conviction_renewal_period from op,
// preserving all governance-only fields (max_title_length, max_body_length,
// max_reply_length, max_reply_depth, pin_min_trust_level,
// make_permanent_min_trust_level, min_ephemeral_content_ttl, max_cost_per_byte,
// max_reaction_fee)
func (p Params) ApplyOperationalParams(op BlogOperationalParams) Params

// ExtractOperationalParams pulls the operational subset out of the full params.
func (p Params) ExtractOperationalParams() BlogOperationalParams
```

---

## 8. Default Parameters

| Parameter | Default | Rationale |
|-----------|---------|-----------|
| `max_title_length` | 200 | Standard headline length |
| `max_body_length` | 10,000 | Reasonable blog post size (~2,000 words) |
| `cost_per_byte` | 100uspark | Discourages state bloat; fees are burned |
| `cost_per_byte_exempt` | false | Storage fees active by default |
| `max_reply_length` | 2,000 | Shorter than posts; encourages concise replies |
| `max_reply_depth` | 5 | Prevents excessive nesting; balances readability with threading |
| `reaction_fee` | 50uspark | Small flat fee to prevent reaction spam; burned |
| `reaction_fee_exempt` | false | Reaction fees active by default |
| `max_posts_per_day` | 10 | Prevents post flooding; reasonable for active authors |
| `max_replies_per_day` | 50 | Prevents reply spam; allows active discussion participation |
| `max_reactions_per_day` | 100 | Prevents mass reaction manipulation; generous for normal use |
| `ephemeral_content_ttl` | 604,800 (7 days) | Ephemeral content (anonymous + non-member) expires unless promoted; balances free speech with no obligation to preserve bad content |
| `pin_min_trust_level` | 2 (ESTABLISHED) | Floor for setting the pinned display marker — a curator action that elevates visibility |
| `make_permanent_min_trust_level` | 1 (PROVISIONAL) | Floor for promoting ephemeral content to permanent — preservation is a smaller curator action than featuring, so the gate is one rung lower |
| `max_pins_per_day` | 20 | Per-address counter shared by `MsgPinPost`, `MsgUnpinPost`, `MsgPinReply`, and `MsgUnpinReply` — prevents an attacker from doubling pin/unpin throughput by alternating action types |
| `max_make_permanent_per_day` | 10 | Per-address counter shared by `MsgMakePostPermanent` and `MsgMakeReplyPermanent` — independent of `max_pins_per_day` and `max_posts_per_day` because promoting an ephemeral to permanent is a distinct curator action with its own quota |
| `max_promotions_per_block` | 50 | Per-block cap on the EndBlocker membership-promotion drain; 0 disables eager draining (relies solely on lazy TTL-time promotion) |
| `min_ephemeral_content_ttl` | 86,400 (1 day) | **Governance-only.** Floor for `ephemeral_content_ttl` — prevents Operations Committee from setting TTL near-zero to suppress ephemeral content |
| `max_cost_per_byte` | 1,000uspark | **Governance-only.** Ceiling for `cost_per_byte` (10x default) — prevents economic censorship via extreme fee increases |
| `max_reaction_fee` | 500uspark | **Governance-only.** Ceiling for `reaction_fee` (10x default) — prevents economic censorship via extreme reaction fees |
| `conviction_renewal_threshold` | 100.0 | Minimum conviction score required to renew anonymous content at TTL expiry; 0 disables conviction renewal (all anonymous content expires normally) |
| `conviction_renewal_period` | 604,800 (7 days) | Duration in seconds to extend TTL by when conviction-renewed; defaults to same as `ephemeral_content_ttl` |

**`Params.Validate()` Rules:**
- `max_title_length` must be > 0
- `max_body_length` must be > 0
- `cost_per_byte` amount must be ≥ 0 (or nil)
- `max_reply_length` must be > 0
- `max_reply_depth` must be > 0 and ≤ 20 (hard ceiling)
- `reaction_fee` amount must be ≥ 0 (or nil)
- `max_posts_per_day` must be > 0
- `max_replies_per_day` must be > 0
- `max_reactions_per_day` must be > 0
- `ephemeral_content_ttl` must be ≥ 0; zero disables TTL (all content is permanent regardless of authorship)
- `pin_min_trust_level` must be between 0 and 4 inclusive
- `make_permanent_min_trust_level` must be between 0 and 4 inclusive
- `max_pins_per_day` must be > 0
- `max_make_permanent_per_day` must be > 0
- `min_ephemeral_content_ttl` must be > 0
- `max_cost_per_byte` amount must be > 0
- `max_reaction_fee` amount must be > 0
- `conviction_renewal_threshold` must be ≥ 0 (zero disables conviction renewal)
- `conviction_renewal_period` must be ≥ 0; if `conviction_renewal_threshold > 0`, must be > 0
- **Cross-field:** if `ephemeral_content_ttl > 0`: must be ≥ `min_ephemeral_content_ttl` (zero is always valid — it disables TTL entirely, making all content permanent)
- **Cross-field:** if `cost_per_byte` is non-nil and non-zero: `cost_per_byte.amount` ≤ `max_cost_per_byte.amount`
- **Cross-field:** if `reaction_fee` is non-nil and non-zero: `reaction_fee.amount` ≤ `max_reaction_fee.amount`

**`BlogOperationalParams.Validate()` Rules:**
- `cost_per_byte` amount must be ≥ 0 (or nil)
- `reaction_fee` amount must be ≥ 0 (or nil)
- `max_posts_per_day` must be > 0
- `max_replies_per_day` must be > 0
- `max_reactions_per_day` must be > 0
- `ephemeral_content_ttl` must be ≥ 0
- `max_pins_per_day` must be > 0
- `max_make_permanent_per_day` must be > 0
- `conviction_renewal_threshold` must be ≥ 0
- `conviction_renewal_period` must be ≥ 0
- `max_promotions_per_block` has no lower bound (0 disables the EndBlocker promotion drain)

Note: `BlogOperationalParams.Validate()` is a subset of `Params.Validate()` covering only the operational fields. In `MsgUpdateOperationalParams`, both `BlogOperationalParams.Validate()` and the merged `Params.Validate()` are called (Section 5.7), so structural constraints (e.g., all lengths > 0, reply depth ≤ 20) and **cross-field constraints** (e.g., `ephemeral_content_ttl >= min_ephemeral_content_ttl`, `cost_per_byte <= max_cost_per_byte`, `reaction_fee <= max_reaction_fee`) are enforced on the final merged result. The governance-only params (`min_ephemeral_content_ttl`, `max_cost_per_byte`, `max_reaction_fee`, `pin_min_trust_level`, `make_permanent_min_trust_level`) cannot be changed via `MsgUpdateOperationalParams`, so the Operations Committee cannot bypass these guardrails.

---

## 9. Error Codes

| Error | Code | Description |
|-------|------|-------------|
| `ErrInvalidSigner` | 1100 | Non-governance/non-council signer for parameter updates |
| `ErrNotMember` | 1200 | Creator is not an active member (required for reactions, and replies when trust level ≥ 0) |
| `ErrPostNotFound` | 1202 | Post ID doesn't exist |
| `ErrPostDeleted` | 1203 | Post is tombstoned and cannot be updated, replied to, or reacted to |
| `ErrPostHidden` | 1204 | Post is hidden and cannot be updated, replied to, or reacted to (note: queries return hidden posts with HIDDEN status -- see Sections 6.2, 6.6) |
| `ErrPostNotHidden` | 1205 | Cannot unhide a post that is not hidden |
| `ErrReplyNotFound` | 1206 | Reply ID doesn't exist |
| `ErrReplyDeleted` | 1207 | Reply is tombstoned and cannot be updated, replied to, or reacted to |
| `ErrReplyHidden` | 1208 | Reply is hidden and cannot be updated, replied to, or reacted to (note: queries return hidden replies with HIDDEN status -- see Sections 6.4, 6.5) |
| `ErrReplyNotHidden` | 1209 | Cannot unhide a reply that is not hidden |
| `ErrRepliesDisabled` | 1210 | Post has replies disabled |
| `ErrMaxReplyDepth` | 1211 | Reply nesting exceeds `max_reply_depth` |
| `ErrUnauthorized` | 1212 | Non-creator attempting update/delete, non-post-author attempting hide |
| `ErrRateLimitExceeded` | 1213 | Address has exceeded the daily rate limit for this action |
| `ErrInvalidReactionType` | 1214 | Invalid reaction type value |
| `ErrReactionNotFound` | 1215 | No reaction to remove for this user on this target |
| `ErrContentNotEphemeral` | 1216 | **Legacy.** Was raised by the pre-rework `PinPost`/`PinReply` when the target was already permanent. Reserved (no current handler raises it) — the strict-separation rework makes "already permanent" the *required* precondition for Pin, not an error. |
| `ErrAlreadyPinned` | 1217 | Content is already pinned |
| `ErrInsufficientTrustLevel` | 1218 | Caller's trust level is below the required minimum (e.g., post's `min_reply_trust_level`, `pin_min_trust_level`, or `make_permanent_min_trust_level`) |
| `ErrPostExpired` | 1222 | Post has expired (TTL elapsed, not yet tombstoned by EndBlocker) |
| `ErrReplyExpired` | 1223 | Reply has expired |
| `ErrInvalidInitiativeRef` | 1224 | Invalid initiative reference for conviction propagation |
| `ErrNotPinned` | 1230 | `MsgUnpinPost` / `MsgUnpinReply` target has no pin marker to clear |
| `ErrMediaNotPermitted` | 1232 | A write labelled as media from an author who does not meet the media rules (§3.8): non-member, anonymous, or below `media_min_trust_level` without a large enough author bond |
| `ErrCannotPinEphemeral` | 1231 | `MsgPinPost` / `MsgPinReply` target is still ephemeral (`expires_at > 0`); the caller must promote with `MsgMakePostPermanent` / `MsgMakeReplyPermanent` first. Strict-separation guard. |

Standard SDK errors used inline:
- `sdkerrors.ErrInvalidRequest` — empty or over-length content, `min_reply_trust_level` out of range (-1 to 4)

---

## 10. Access Control

### 10.1. Post Operations

| Operation | Who Can Execute |
|-----------|-----------------|
| CreatePost | Any valid address |
| UpdatePost | Original creator only (includes reply settings) |
| DeletePost | Original creator only |
| HidePost | Post author only (self-moderation) |
| UnhidePost | Post author only |
| PinPost | Active member at `pin_min_trust_level`+ (post must already be permanent — strict separation) |
| UnpinPost | Active member at `pin_min_trust_level`+ |
| MakePostPermanent | Active member at `make_permanent_min_trust_level`+ (lower gate than Pin — preservation is a smaller curator action than featuring) |
| UpdateParams | Governance authority only |
| UpdateOperationalParams | Operations Committee member (or governance authority as fallback) |

### 10.2. Reply Operations

| Operation | Who Can Execute |
|-----------|-----------------|
| CreateReply | Depends on post's `min_reply_trust_level` (-1 = anyone, 0 = any member, 1-4 = member at that trust level+) |
| UpdateReply | Reply author only |
| DeleteReply | Reply author OR post author |
| HideReply | Post author only |
| UnhideReply | Post author only |
| PinReply | Active member at `pin_min_trust_level`+ (reply must already be permanent) |
| UnpinReply | Active member at `pin_min_trust_level`+ |
| MakeReplyPermanent | Active member at `make_permanent_min_trust_level`+ |

### 10.3. Reaction Operations

| Operation | Who Can Execute |
|-----------|-----------------|
| React | Any active member (x/rep) |
| RemoveReaction | Reactor only (own reaction) |

### 10.4. Query Operations

All queries are public and require no authentication. Hidden posts and hidden replies are excluded from list query results by default; callers can set `include_hidden = true` on `ListPostsByCreator` and `ListReplies` to include them. `ShowPost` and `ShowReply` return hidden content with the `HIDDEN` status field set (clients should check `status` and display accordingly). Tombstoned posts and replies are returned with empty content and their `DELETED` status field set.

---

## 11. CLI Commands

### 11.1. Post Transactions

```bash
# Create a new post
sparkdreamd tx blog create-post "Title" "Body content" --from alice

# Create a post with content type
sparkdreamd tx blog create-post "Title" "Body content" --content-type CONTENT_TYPE_MARKDOWN --from alice

# Create a post open to non-member replies
sparkdreamd tx blog create-post "Title" "Body" --min-reply-trust-level -1 --from alice

# Create a post requiring ESTABLISHED+ trust to reply
sparkdreamd tx blog create-post "Title" "Body" --min-reply-trust-level 2 --from alice

# Create a post with an author bond (locks 500 DREAM as skin-in-the-game)
sparkdreamd tx blog create-post "Title" "Body" --author-bond 500 --from alice

# Update an existing post (full replacement — fetches current state, overrides specified flags)
sparkdreamd tx blog update-post "New Title" "New Body" 1 --from alice

# Update post and disable replies
sparkdreamd tx blog update-post "Title" "Body" 1 --replies-enabled=false --from alice

# Update post and set minimum trust level to ESTABLISHED+
sparkdreamd tx blog update-post "Title" "Body" 1 --min-reply-trust-level 2 --from alice

# Delete a post (tombstones — clears content, preserves replies)
sparkdreamd tx blog delete-post 1 --from alice

# Hide a post (soft-delete — excluded from list queries, content preserved)
sparkdreamd tx blog hide-post 1 --from alice

# Unhide a post
sparkdreamd tx blog unhide-post 1 --from alice
```

### 11.2. Reply Transactions

```bash
# Create a top-level reply (member-only)
sparkdreamd tx blog create-reply 1 "Great post!" --from bob

# Create a reply with an author bond
sparkdreamd tx blog create-reply 1 "In-depth analysis..." --author-bond 200 --from bob

# Create a nested reply (under reply ID 5)
sparkdreamd tx blog create-reply 1 "I agree" --parent-reply-id 5 --from carol

# Update a reply
sparkdreamd tx blog update-reply 3 "Updated reply text" --from bob

# Delete a reply (tombstones — clears body, preserves thread structure)
sparkdreamd tx blog delete-reply 3 --from bob

# Hide a reply (post author moderation — excluded from all queries)
sparkdreamd tx blog hide-reply 3 --from alice

# Unhide a reply
sparkdreamd tx blog unhide-reply 3 --from alice
```

### 11.3. Reaction Transactions

```bash
# React to a post (member-only)
sparkdreamd tx blog react 1 REACTION_TYPE_LIKE --from bob

# React to a reply
sparkdreamd tx blog react 1 REACTION_TYPE_INSIGHTFUL --reply-id 5 --from carol

# Remove your reaction
sparkdreamd tx blog remove-reaction 1 --from bob
sparkdreamd tx blog remove-reaction 1 --reply-id 5 --from carol
```

Note: `UpdateParams` and `UpdateOperationalParams` are skipped from AutoCLI (authority/council-gated).

### 11.4. Pin / Unpin / MakePermanent Transactions

Under the strict-separation design these are three distinct curator actions:
preservation (`make-*-permanent`), featuring (`pin-*`), and unfeaturing
(`unpin-*`). Pin requires the target to already be permanent; promote
ephemeral content with `make-*-permanent` first.

```bash
# Promote an ephemeral post to permanent (requires PROVISIONAL+ trust)
sparkdreamd tx blog make-post-permanent 1 --from alice

# Promote an ephemeral reply to permanent
sparkdreamd tx blog make-reply-permanent 3 --from alice

# Set the pinned display marker on a permanent post (requires ESTABLISHED+ trust)
sparkdreamd tx blog pin-post 1 --from alice

# Clear the pinned marker (post stays permanent)
sparkdreamd tx blog unpin-post 1 --from alice

# Pin / unpin a permanent reply
sparkdreamd tx blog pin-reply 3 --from alice
sparkdreamd tx blog unpin-reply 3 --from alice

# Two-step "feature this ephemeral post" flow
sparkdreamd tx blog make-post-permanent 7 --from alice && \
  sparkdreamd tx blog pin-post 7 --from alice
```

### 11.5. Anonymous Posting [REMOVED]

Removed -- per-module anonymous posting CLI commands no longer exist. All anonymous blog operations are now submitted through x/shield's unified `MsgShieldedExec` entry point. The shield module handles ZK proof verification, nullifier management, and module-paid gas. See `docs/x-shield-spec.md` for the CLI interface.

### 11.6. Queries

```bash
# Get module parameters
sparkdreamd query blog params

# Get a specific post
sparkdreamd query blog show-post 1

# List all posts with pagination
sparkdreamd query blog list-post --limit 10 --offset 0

# List posts by a specific creator
sparkdreamd query blog list-posts-by-creator sprkdrm1abc...

# List posts by creator including hidden posts
sparkdreamd query blog list-posts-by-creator sprkdrm1abc... --include-hidden

# Get a specific reply
sparkdreamd query blog show-reply 3

# List all replies on a post
sparkdreamd query blog list-replies 1

# List all replies including hidden ones (for post author moderation review)
sparkdreamd query blog list-replies 1 --include-hidden

# List top-level replies only
sparkdreamd query blog list-replies 1 --filter-by-parent --parent-reply-id 0

# List children of a specific reply
sparkdreamd query blog list-replies 1 --filter-by-parent --parent-reply-id 5

# Get reaction counts for a post
sparkdreamd query blog reaction-counts 1

# Get reaction counts for a reply
sparkdreamd query blog reaction-counts 1 --reply-id 5

# Check your reaction on a post
sparkdreamd query blog user-reaction 1 sprkdrm1abc...

# Check your reaction on a reply
sparkdreamd query blog user-reaction 1 sprkdrm1abc... --reply-id 5

# List all reactions on a post
sparkdreamd query blog list-reactions 1

# List all reactions on a reply
sparkdreamd query blog list-reactions 1 --reply-id 5

# List all your reactions across all posts/replies
sparkdreamd query blog list-reactions-by-creator sprkdrm1abc...

# List ephemeral content expiring in the next 24 hours
sparkdreamd query blog list-expiring-content --expires-before $(date -d '+1 day' +%s)

# List only expiring posts (exclude replies)
sparkdreamd query blog list-expiring-content --expires-before $(date -d '+1 day' +%s) --content-type post
```

---

## 12. Storage Fee Economics

Posts and replies incur a per-byte storage fee that is burned, creating deflationary pressure proportional to on-chain content usage.

| Operation | Fee Charged |
|-----------|-------------|
| CreatePost | `cost_per_byte * (len(title) + len(body))` |
| UpdatePost | `cost_per_byte * max(0, new_size - fee_bytes_high_water)` (high-water mark) |
| DeletePost | No fee |
| HidePost | No fee |
| UnhidePost | No fee |
| CreateReply | `cost_per_byte * len(body)` |
| UpdateReply | `cost_per_byte * max(0, new_size - fee_bytes_high_water)` (high-water mark) |
| DeleteReply | No fee |
| React (new) | `reaction_fee` flat fee (burned) |
| React (change type) | No fee |
| RemoveReaction | No fee |
| PinPost | No fee |
| UnpinPost | No fee |
| MakePostPermanent | No fee |
| PinReply | No fee |
| UnpinReply | No fee |
| MakeReplyPermanent | No fee |

- Fees are sent from the creator to the `blog` module account and immediately burned
- For anonymous operations routed through x/shield's `MsgShieldedExec`, the shield module account pays gas fees; no per-action SPARK charge applies to the inner message (storage fees, edit delta fees, reaction fees), since the shield module account would pay it out of the communal gas reserve rather than the anonymous member. Anonymous volume is bounded by x/shield's per-identity exec limit and per-op rate-limit windows instead
- Setting `cost_per_byte_exempt = true` disables storage fees (posts and replies)
- Setting `reaction_fee_exempt = true` disables reaction fees (independent of storage fees)
- The Operations Committee can adjust fees and rate limits via `MsgUpdateOperationalParams` without a governance vote

---

## 13. Genesis

```protobuf
message GenesisState {
  Params params = 1;
  repeated Post posts = 2;
  uint64 post_count = 3;
  repeated Reply replies = 4;
  uint64 reply_count = 5;
  repeated Reaction reactions = 6;
  repeated GenesisReactionCounts reaction_counts = 7;
  // Fields 8-11 reserved — formerly anonymous metadata, nullifiers, and subsidy epoch
  // tracker, now managed by x/shield.
}

// Wrapper to store keyed ReactionCounts in genesis
message GenesisReactionCounts {
  uint64 post_id = 1;
  uint64 reply_id = 2;
  ReactionCounts counts = 3;
}
```

| Hook | Implementation |
|------|----------------|
| `InitGenesis` | Sets params, restores all posts, replies, reactions, reaction counts, counters; rebuilds derived indexes |
| `ExportGenesis` | Exports params and all state (posts, replies, reactions, reaction counts, counters) |

All state is preserved across genesis import/export. This includes tombstoned posts, hidden posts, hidden replies, tombstoned replies, and pin/expiry fields on posts and replies -- the full state is exported and restored faithfully.

**Daily rate-limit counters are not exported.** The `RateLimit/{action_type}/{address}` entries restart empty after an import, so each address gets one fresh daily allowance on the restart day.

**Derived indexes are not exported.** `ReplyPostIndex`, `CreatorPostIndex`, `ExpiryIndex`, `EphemeralByAuthorIndex`, and `ReactorIndex` are rebuilt during `InitGenesis` by iterating imported posts, replies, and reactions. `EphemeralByAuthorIndex` is rebuilt at the same time as `ExpiryIndex`: any imported post or reply with `expires_at > 0` and a creator other than the shield module account gets both index entries.

**The promotion queue is not exported either.** `PromotionQueue` is a strictly forward-looking eager-drain hint. It's safe to start empty after a chain restart — the EndBlocker Pass 2 lazy member-now check still catches every ephemeral whose author is a member at TTL time, so no content is ever stranded. Any author who had pending eager promotion at export time loses only the "expires_at displayed as 0 sooner" UX benefit until they post again or the TTL hits.

**Rate limit entries are not exported.** `RateLimitEntry` records are ephemeral (day-scoped with lazy cleanup) and reset to zero on chain restart. This is intentional — rate limits serve as real-time spam prevention, not persistent state.

**Genesis Validation (`InitGenesis`):**
- All posts must have `status` of `POST_STATUS_ACTIVE`, `POST_STATUS_HIDDEN`, or `POST_STATUS_DELETED` (not `UNSPECIFIED`)
- All replies must have `status` of `REPLY_STATUS_ACTIVE`, `REPLY_STATUS_HIDDEN`, or `REPLY_STATUS_DELETED` (not `UNSPECIFIED`)
- All post IDs must be < `post_count`; all reply IDs must be < `reply_count`
- All `reply.post_id` must reference an existing post
- All `reply.parent_reply_id` must reference an existing reply (or 0 for top-level)
- All `reply.depth` must be consistent with the parent chain (top-level = 0, each nesting +1)
- No duplicate reactions (same `post_id`/`reply_id`/`creator`)
- All reaction targets must reference existing posts/replies
- All `reaction_counts` entries must match recomputed counts from individual reactions
- `post.reply_count` must match the count of `REPLY_STATUS_ACTIVE` replies for each post
- All posts with `pinned_by != ""` must have `expires_at == 0` (pinned content has cleared TTL)
- All replies with `pinned_by != ""` must have `expires_at == 0`
- No active member-authored post or reply should have `expires_at > 0` (member content is permanent at creation; note: this is a soft invariant — membership may have changed since creation, so genesis validation only warns, does not reject)
- All posts and replies with `edited = true` must have `edited_at > 0` and `edited_at >= created_at`; conversely `edited = false` must have `edited_at == 0` (soft check — warns, does not reject, since these are informational fields)
- Params must pass `Validate()`

**Consensus Version:** 1

---

## 14. Module Lifecycle

| Hook | Implementation |
|------|----------------|
| `BeginBlock` | No-op |
| `EndBlock` | Two ordered passes: (1) drain the membership-promotion queue up to `params.max_promotions_per_block`, (2) process expired ephemeral content (auto-upgrade or tombstone) |

**EndBlock — Pass 1: Promotion Queue Drain**

Subscribes to x/rep's `RepHooks.AfterMemberAdmitted` via `BlogRepHooks` (wired in `app.go` through `repmoduletypes.NewMultiRepHooks(...)`). When a non-member becomes a member via `MsgAcceptInvitation`, x/rep invokes the hook; x/blog enqueues the new member's address into `PromotionQueue` (no-op if the address is the shield module account — anonymous content has its own conviction-renewal lifecycle and is never queued).

At each block end, before the TTL pruner, the queue is drained with `params.max_promotions_per_block` total promotions as a budget across all queued authors:

1. Iterate `PromotionQueue` in bech32-string order
2. For each queued author, iterate their entries in `EphemeralByAuthorIndex` in `(kind, id)` order:
   - Load the post or reply.
   - If gone, deleted, already permanent, or its `creator` no longer matches: drop the stale index entry and continue (cleanup-only path, doesn't consume budget).
   - Otherwise: set `expires_at = 0`, clear `conviction_sustained` if set, remove from both `ExpiryIndex` and `EphemeralByAuthorIndex`, emit `blog.post.upgraded` / `blog.reply.upgraded` with `via = promotion_queue`, and consume one slot of budget.
3. When an author's `EphemeralByAuthorIndex` is fully drained, remove them from `PromotionQueue` (also handles the "re-invitation with no ephemerals" case — queue entry is dropped on first drain).
4. If the budget is reached mid-author, that author stays queued; the next block resumes from the next un-promoted entry.

Setting `max_promotions_per_block = 0` disables Pass 1 entirely; in that mode the only path to permanent for pre-admission content is the lazy member-now check in Pass 2. The Pass 1 implementation never sets pin markers — strict separation is preserved through the entire automated path.

**EndBlock — Pass 2: TTL Expiry**

Iterates the `ExpiryIndex` for all entries where `expires_at <= block_time`. For each expired entry:

1. Retrieve the post or reply
2. If already tombstoned (e.g., manually deleted before TTL): remove from expiry index, skip
3. If already hidden: proceed to step 4 (hidden ephemeral content is not shielded from expiry — see note below)
4. **Membership auto-upgrade check (non-anonymous only):** If the creator is a real address (not the shield module account, i.e. non-anonymous) and `RepKeeper.IsActiveMember(ctx, creator)` is true: the creator has since joined x/rep. Clear `expires_at = 0`, remove from `ExpiryIndex` AND `EphemeralByAuthorIndex`, and emit `blog.post.upgraded` or `blog.reply.upgraded` event (with no `via` attribute — `via` is reserved for the explicit MakePermanent and queue-drain paths). **No additional fee is charged** — the creator already paid full storage fees at creation, and membership itself is the qualifying event. Skip tombstoning. **In practice this lazy path is rarely hit post-rework** — Pass 1's eager drain promotes nearly all member-author content within a few blocks of admission; this branch survives as a safety net for queue-drained chain restarts and `max_promotions_per_block = 0` configurations.
5. **Conviction check (anonymous only):** If the creator is the shield module account (anonymous content) and `params.conviction_renewal_threshold > 0`: query `RepKeeper.GetContentConviction(ctx, targetType, id)` with `targetType` = `STAKE_TARGET_BLOG_CONTENT` for a post and `STAKE_TARGET_BLOG_REPLY_CONTENT` for a reply. Posts and replies have separate id sequences, so replies have their own stake target: conviction staked on post N never keeps reply N alive. To support an anonymous reply, stake on `STAKE_TARGET_BLOG_REPLY_CONTENT` with the reply id (x/rep resolves the reply's author through `BlogKeeper.GetReplyAuthor` for the self-stake check).
   - **Entering conviction-sustained state (first expiry):** If `conviction_sustained == false` and conviction score ≥ threshold: set `conviction_sustained = true`, set `expires_at = block_time + params.conviction_renewal_period`, update `ExpiryIndex`, and emit `blog.post.conviction_sustained` or `blog.reply.conviction_sustained` event. Skip tombstoning.
   - **Renewal (already conviction-sustained):** If `conviction_sustained == true` and conviction score ≥ threshold: set `expires_at = block_time + params.conviction_renewal_period`, update `ExpiryIndex`, emit `blog.post.renewed` or `blog.reply.renewed` event. Skip tombstoning.
   - **Expiry (conviction dropped):** If conviction score < threshold: set `conviction_sustained = false`. Proceed to tombstone (step 6).
6. Tombstone the content: clear title/body (post) or body (reply), set `status = DELETED`, and delete the content's reaction records and aggregate counts (unlike manual deletion, which keeps them)
7. If tombstoning a reply with `status = REPLY_STATUS_ACTIVE`: decrement `post.reply_count`. If `status = REPLY_STATUS_HIDDEN`: do NOT decrement (already decremented by HideReply)
8. Remove from `ExpiryIndex`
9. Emit `blog.post.expired` or `blog.reply.expired` event

**Why no unstake enforcement is needed:** Time-weighted conviction (`conviction(t) = stake_amount * (1 - 2^(-t / half_life))`) means flash-staking is ineffective — a stake placed moments before a renewal check contributes near-zero conviction. Stakers can freely unstake at any time; if conviction drops below threshold, the content expires at the next renewal check. See [anonymous-posting.md](anonymous-posting.md) § "Conviction-Based Lifetime Extension" for the full cross-module pattern.

**Hidden ephemeral content still expires (or enters conviction-sustained).** If a non-member hides their own post (self-moderation) and the TTL elapses, the EndBlocker tombstones it. For anonymous hidden content, the conviction check still runs — if the community supports hidden content via conviction staking, it enters conviction-sustained state (the hide remains visible but the content is not tombstoned).

The expiry scan handles at most `MaxExpiriesPerBlock` (200, a compiled constant) entries per block, oldest first; the rest stay in the index and are picked up by the following blocks. Non-members post ephemeral content from free addresses, so without the cap many items timed to expire in the same second would make one block do all the work. Otherwise the scan is bounded by the number of entries with `expires_at <= block_time`. With the default 7-day TTL and moderate ephemeral content volume (anonymous + non-member posts), this is a small number per block. The `ExpiryIndex` key is ordered by timestamp, enabling efficient prefix iteration up to the current block time. The membership check (step 4) adds one keeper call per non-anonymous expiring item. The conviction check (step 5) adds one keeper call per anonymous expiring item. Non-expired content incurs zero overhead.

---

## 15. Dependency Injection

The module is wired via `depinject` with the following inputs:

| Input | Required | Purpose |
|-------|----------|---------|
| `Config` (*Module) | yes | Proto module config (optional custom authority) |
| `StoreService` | yes | KV store access |
| `Cdc` (codec.Codec) | yes | Protobuf serialization |
| `AddressCodec` | yes | Bech32 address encoding |
| `AuthKeeper` | yes | Address codec, account lookups (simulation) |
| `BankKeeper` | yes | Storage fee collection and burning |
| `RepKeeper` | **yes** | Membership and trust-level checks for replies and reactions; author bond creation on post/reply; content conviction staking queries |
| `CommonsKeeper` | **no** | Council authorization for operational params via native proposal system |
| `SeasonKeeper` | **no** | Epoch duration for nullifier scoping (`GetEpochDuration`); falls back to `DefaultEpochDuration = 13_140_000s` if nil |

> **Note:** Anonymous blog operations are handled by x/shield. ZK proof verification, nullifier management, and module-paid gas are owned by x/shield. Anonymous operations are routed through x/shield's `MsgShieldedExec`, which verifies the ZK proof, checks nullifiers, and then dispatches the inner message (e.g., `MsgCreatePost`) to x/blog with the shield module account as sender. x/blog implements the `ShieldAware` interface (see Section 23) to opt into this execution path.

If `Config.Authority` is not set, defaults to the `x/gov` module account.

**`RepKeeper` is a required dependency.** It is late-wired in `app.go` (`SetRepKeeper`). Every keeper path that uses it goes through `hasRep()`: in network builds (`-tags mainnet|testnet|devnet`, `types.RepKeeperRequired`) a nil `RepKeeper` panics there, so a tx fails (baseapp recovers the panic) and a block hook halts the chain instead of skipping the rep side of the operation (author bonds, initiative links, tag registry, alias resolution, conviction renewal, membership gates). Untagged test builds keep the standalone fallbacks (address equality for aliases, non-member for membership, tag registry unavailable, rep side effects skipped) so keeper unit tests run without a rep keeper.

**`RepHooks` subscription (post-depinject wiring).** x/blog implements `reptypes.RepHooks` via `BlogRepHooks` and subscribes through `RepKeeper.SetHooks(repmoduletypes.NewMultiRepHooks(blogmodulekeeper.NewBlogRepHooks(&app.BlogKeeper)))` in `app.go`, after the `depinject.Inject` call. The hook's only current consumer is `AfterMemberAdmitted`, which enqueues the new member into x/blog's `PromotionQueue`. Hook invocation is non-tx-halting: x/rep logs and continues on error so a buggy implementation cannot brick `MsgAcceptInvitation`. The hook is invented from scratch in x/rep — there was no prior hooks plumbing in that module.

---

## 16. Simulation

| Operation | Weight | Description |
|-----------|--------|-------------|
| `SimulateMsgCreatePost` | 100 | Random 20-char title, 200-char body |
| `SimulateMsgUpdatePost` | 100 | Random 25-char title, 250-char body on existing post |
| `SimulateMsgDeletePost` | 100 | Random existing post tombstoning |
| `SimulateMsgHidePost` | 30 | Post author hides random active post |
| `SimulateMsgUnhidePost` | 20 | Post author unhides previously hidden post |
| `SimulateMsgCreateReply` | 80 | Random 100-char reply on existing post |
| `SimulateMsgUpdateReply` | 50 | Random 120-char update on existing reply |
| `SimulateMsgDeleteReply` | 50 | Random existing reply tombstoning |
| `SimulateMsgHideReply` | 30 | Post author hides random reply |
| `SimulateMsgUnhideReply` | 20 | Post author unhides previously hidden reply |
| `SimulateMsgReact` | 80 | Random reaction on existing post/reply |
| `SimulateMsgRemoveReaction` | 30 | Remove existing reaction |
| `SimulateMsgPinPost` | 15 | Exercises the two-step ephemeral → permanent → pinned flow via direct keeper calls (the on-chain `MsgPinPost` rejects ephemeral targets; sim covers the bundled state transition with both index removals) |
| `SimulateMsgPinReply` | 15 | Same as `SimulateMsgPinPost` for replies |

Each operation has a unique configuration key (`op_weight_msg_blog_<operation>`) so weights can be individually tuned via simulation app params.

Anonymous operations are simulated via x/shield's `SimulateMsgShieldedExec` -- x/blog does not have separate anonymous simulation operations.

---

## 17. Events

Each state-changing message handler emits an event for off-chain indexers and frontends.

| Event Type | Attributes | Emitted By |
|------------|------------|------------|
| `blog.post.created` | `post_id`, `creator`, `expires_at` | CreatePost |
| `blog.post.updated` | `post_id`, `creator` | UpdatePost |
| `blog.post.deleted` | `post_id`, `creator` | DeletePost |
| `blog.post.hidden` | `post_id`, `hidden_by` | HidePost |
| `blog.post.unhidden` | `post_id`, `creator` | UnhidePost |
| `blog.reply.created` | `reply_id`, `post_id`, `creator`, `parent_reply_id`, `expires_at` | CreateReply |
| `blog.reply.updated` | `reply_id`, `creator` | UpdateReply |
| `blog.reply.deleted` | `reply_id`, `post_id`, `creator` | DeleteReply |
| `blog.reply.hidden` | `reply_id`, `post_id`, `hidden_by` | HideReply |
| `blog.reply.unhidden` | `reply_id`, `post_id`, `creator` | UnhideReply |
| `blog.reaction.added` | `creator`, `post_id`, `reply_id`, `reaction_type` | React (new) |
| `blog.reaction.changed` | `creator`, `post_id`, `reply_id`, `old_type`, `new_type` | React (change) |
| `blog.reaction.removed` | `creator`, `post_id`, `reply_id`, `reaction_type` | RemoveReaction |
| `blog.post.pinned` | `post_id`, `pinned_by` | PinPost |
| `blog.post.unpinned` | `post_id`, `unpinned_by`, `was_pinned_by` | UnpinPost |
| `blog.reply.pinned` | `reply_id`, `post_id`, `pinned_by` | PinReply |
| `blog.reply.unpinned` | `reply_id`, `post_id`, `unpinned_by`, `was_pinned_by` | UnpinReply |
| `blog.post.upgraded` | `post_id`, `creator`, optional `by`, optional `via` | Lifecycle promotion. `via` distinguishes paths: `make_permanent` (MsgMakePostPermanent, `by` = caller), `promotion_queue` (EndBlock Pass 1 drain after AfterMemberAdmitted), or absent (EndBlock Pass 2 lazy member-now check at TTL). |
| `blog.reply.upgraded` | `reply_id`, `post_id`, `creator`, optional `by`, optional `via` | Same `via` semantics as the post equivalent |
| `blog.post.conviction_sustained` | `post_id`, `conviction_score`, `new_expires_at` | EndBlock: first entry into conviction-sustained state |
| `blog.reply.conviction_sustained` | `reply_id`, `post_id`, `conviction_score`, `new_expires_at` | EndBlock: first entry into conviction-sustained state |
| `blog.post.renewed` | `post_id`, `conviction_score`, `new_expires_at` | EndBlock: subsequent conviction renewal |
| `blog.reply.renewed` | `reply_id`, `post_id`, `conviction_score`, `new_expires_at` | EndBlock: subsequent conviction renewal |
| `blog.post.expired` | `post_id` | EndBlock TTL expiry |
| `blog.reply.expired` | `reply_id`, `post_id` | EndBlock TTL expiry |
| `blog.params.updated` | `authority` | UpdateParams |
| `blog.operational_params.updated` | `authority` | UpdateOperationalParams |

---

## 18. Invariants

The module registers the following invariants via `RegisterInvariants`:

### 18.1. ReactionCounts Consistency

For every target (post_id, reply_id), the stored `ReactionCounts` must equal the counts derived by iterating all individual `Reaction` records for that target. If drift is detected, the invariant fails.

The chain does not wire `x/crisis`; registered invariants run in `app/invariants_test.go` against every e2e post-setup genesis snapshot (`go test ./app -run TestInvariants`).

**Recovery:** If counts drift due to a bug, they can be reconciled via a chain upgrade migration that recomputes `ReactionCounts` from individual `Reaction` records.

### 18.2. ReplyCount Consistency

For every post, `post.reply_count` must equal the count of replies with `status = REPLY_STATUS_ACTIVE` that reference that `post_id`. Tombstoned and hidden replies are excluded from this count. Additionally, the invariant checks for uint64 wrap-around: if `post.reply_count > total_replies_for_post` (including all statuses), a decrement bug has caused underflow.

### 18.3. Counter Consistency

`PostCount` must be greater than the ID of every stored post (`post.id < PostCount` for all posts). `ReplyCount` must be greater than the ID of every stored reply (`reply.id < ReplyCount` for all replies). This ensures the auto-increment counters have never been corrupted or rolled back.

### 18.4. Expiry Index Consistency

Every entry in the `ExpiryIndex` must reference a post or reply that (a) exists and (b) has `expires_at > 0` matching the index key. Conversely, every active post/reply with `expires_at > 0` must have a corresponding `ExpiryIndex` entry. Pinned content (`pinned_by != ""`) must have `expires_at == 0` and no expiry index entry — strict separation guarantees this: `MsgPinPost` / `MsgPinReply` reject ephemeral targets, and `MsgUnpin*` never reintroduce a TTL.

The registered `expiry-index` invariant checks pinned content and both directions of the `ExpiryIndex` relation (a missing entry, an entry at the wrong time, an entry for nothing live, a malformed key or a duplicate).

**EphemeralByAuthor consistency.** For every active post/reply with `expires_at > 0` AND a non-anonymous (non-shield) creator, there must be exactly one matching `EphemeralByAuthorIndex` entry keyed by `{creator}/{kind}/{id}`. Anonymous (shield-creator) ephemerals are tracked only in `ExpiryIndex`. The EndBlocker promotion drain and the keeper add/remove helpers maintain both indexes in lockstep at every state-mutating site (create, delete, pin/unpin is a no-op here, MakePermanent, EndBlock member-now path, EndBlock tombstone, EndBlock queue drain).

**PromotionQueue is purely informational.** It may contain authors with no remaining `EphemeralByAuthorIndex` entries — the next EndBlock drain dequeues them as a no-op. There is no consistency relation between the queue and any other state worth an invariant; the queue is self-pruning.

### 18.5. High-Water Mark Consistency

For every non-tombstoned post, `fee_bytes_high_water >= len(title) + len(body)` (the high-water mark must be at least as large as the current content). For every non-tombstoned reply, `fee_bytes_high_water >= len(body)`. Tombstoned content is skipped — content is cleared to empty on tombstone, making the check trivially true and uninformative. This ensures the high-water mark was never corrupted to allow fee-free expansion on active content.

---

## 19. Security Considerations

### 19.1. Content Storage

- All content is stored on-chain (no IPFS or external storage by default)
- The `content_type` field supports hints for off-chain storage (e.g., `CONTENT_TYPE_IPFS`)
- `max_body_length` and `max_reply_length` limit the stored byte size — for compressed types (e.g., `CONTENT_TYPE_GZIP`), this governs the compressed payload, not the decompressed content; for off-chain references (e.g., `CONTENT_TYPE_IPFS`), this governs the CID string length
- `max_reply_depth` caps nesting to prevent deep tree traversals
- `content_type` is a client hint only — the module does **not** validate that the body matches the declared type (e.g., a post claiming `CONTENT_TYPE_GZIP` may contain plain text). Interpretation and validation of content encoding is entirely the client's responsibility

### 19.2. Access Control

- Creator address is immutable after post creation
- No transfer of ownership mechanism
- Tombstoned posts and replies retain structural metadata; content is irrecoverably cleared
- Hidden posts retain all content in state; only restorable via `UnhidePost`
- Reply tombstoning preserves thread structure — child replies remain attached to the tombstone node, avoiding orphaned subtrees
- `RepKeeper` is a required dependency — the module panics on startup if not wired, preventing silent access control bypass in production

### 19.3. Spam Prevention

- Per-byte storage fees burned on creation/expansion discourage state bloat; high-water mark tracking prevents the shrink-then-expand exploit (where a user shrinks content to 1 byte then re-expands for near-zero cost)
- Flat reaction fee burned on new reactions discourages mass reaction spam
- Per-address daily rate limits cap posts, replies, and reactions independently
- Gas costs for transactions provide additional spam deterrence
- Fees and rate limits can be adjusted by the Operations Committee without governance delay
- Per-post trust-level gating lets authors protect their comment sections from low-trust accounts
- Default membership requirement (trust level 0) prevents anonymous Sybil spam
- **Rate limit day-boundary note:** Rate limits reset at UTC midnight (`day = block_time / 86400`). A user can theoretically double their throughput across a 2-minute window straddling midnight. This is an accepted trade-off for the simplicity of day-based counters — storage fees and gas costs remain effective economic deterrents in this edge case

### 19.4. Reaction Gaming

- One reaction per user per target prevents vote stuffing; with the anonymous path a member can add one open and one anonymous reaction to a target (both count, see §Anonymous reactions), so `ReactionCounts` overstates distinct reactors by at most 2x
- Membership requirement raises the cost of Sybil attacks (each fake reactor needs a real invitation)
- Reaction fee adds economic cost beyond gas, making mass reaction manipulation expensive
- Daily reaction rate limit caps the number of new reactions per address
- Aggregate counts are maintained atomically — no race conditions between individual records and counts
- Module invariants detect count drift; chain upgrade migration can reconcile if needed

### 19.5. Author Moderation

- Post authors can hide/unhide their own posts (self-moderation) and moderate replies on their own posts
- Only the post author can delete, hide, or unhide their posts — no Operations Committee override at the blog level (content moderation for the broader platform belongs in x/forum)
- Hide is reversible (unhide); tombstone (delete) is permanent
- Hidden posts are excluded from `ListPost` results by default; `ShowPost` returns them with `POST_STATUS_HIDDEN` status, and `ListPostsByCreator` includes them when `include_hidden = true` — title/body are preserved in state for unhide
- Hidden replies are excluded from list query results by default; `ShowReply` returns them with `REPLY_STATUS_HIDDEN` status, and `ListReplies` includes them when `include_hidden = true` — the body is preserved in state for unhide
- Authors cannot hide/delete reactions — only the reactor can remove their own reaction

### 19.6. Ephemeral Content Lifecycle

Two categories of content are **ephemeral** (subject to TTL expiry):

1. **Anonymous posts/replies** (creator = shield module account) — no author identity for moderation
2. **Non-member posts/replies** — creator is a valid address but not an active x/rep member

Both carry a TTL (`params.ephemeral_content_ttl`, default 7 days) set at creation time and are automatically tombstoned by the EndBlocker when the TTL elapses. Member posts and replies are always permanent (`expires_at = 0`).

This design upholds **free speech** — anyone can post to x/blog, and anonymous members can contribute without revealing identity — while ensuring the **community is not obligated to preserve bad content**. Unendorsed ephemeral content naturally expires; valuable content is preserved by community action.

An ESTABLISHED+ member can **pin** ephemeral content via `MsgPinPost` / `MsgPinReply`, which clears the TTL and makes the content permanent. Pinning is a one-way operation — once pinned, content cannot be unpinned (though the post author's standard hide/delete capabilities still apply for identified parent posts with ephemeral replies).

If `ephemeral_content_ttl` is set to 0, all content is permanent regardless of authorship (pinning becomes a no-op).

**Membership is checked at creation time and again at expiry.** If a member loses their membership after creating a post, the post remains permanent — the TTL was set to 0 at creation and is not retroactively applied. Conversely, if a non-member creates a post (gets TTL) and then joins x/rep before the TTL expires, the EndBlocker automatically upgrades the post to permanent at expiry time — no additional fee is charged because the creator already paid full storage fees at creation. This prevents the frustrating case of a new member's onboarding-era posts expiring shortly after they join.

### 19.7. Censorship Resistance Guardrails

The Operations Committee can adjust fees, rate limits, TTL, and anonymous posting parameters without governance. This operational agility is valuable for responding to spam waves, but creates a censorship surface: a hostile committee could combine parameter changes to suppress speech classes without deleting individual posts.

Four governance-only parameters bound the committee's power:

| Guardrail | Protects Against | Mechanism |
|-----------|------------------|-----------|
| `min_ephemeral_content_ttl` (default: 1 day) | TTL suppression -- setting TTL near-zero to make ephemeral content expire before anyone can read or pin it | `ephemeral_content_ttl` must be 0 (disabled) or >= `min_ephemeral_content_ttl` |
| `max_cost_per_byte` (default: 1,000uspark) | Economic censorship -- setting storage fees prohibitively high to price out posting | `cost_per_byte.amount` <= `max_cost_per_byte.amount` |
| `max_reaction_fee` (default: 500uspark) | Economic censorship -- setting reaction fees prohibitively high to suppress engagement | `reaction_fee.amount` <= `max_reaction_fee.amount` |
| `pin_min_trust_level` (governance-only) | Pin suppression -- raising the trust level required to preserve ephemeral content, concentrating preservation power in a small group aligned with the committee | Not in `BlogOperationalParams`; only changeable via `MsgUpdateParams` (x/gov) |

Anonymous posting enablement is now controlled by x/shield's `ShieldedOpRegistration` governance whitelist rather than a per-module parameter.

**What the committee can still do:**
- Set `max_posts_per_day = 1` to throttle output
- Adjust storage fees and reaction fees (within governance ceilings)
- Adjust conviction renewal threshold and period

**What the committee cannot do:**
- Set `ephemeral_content_ttl` below the governance floor (unless they set it to 0, which makes all content permanent -- the opposite of censorship)
- Set `cost_per_byte` or `reaction_fee` above the governance ceiling
- Change who can pin ephemeral content (`pin_min_trust_level` is governance-only)
- Delete, hide, or modify any post or reply

The remaining committee levers (rate limits, fee adjustments, conviction parameters) are intentionally left as operational parameters. The Three Pillars hierarchy (Section 19.2 of the architecture spec) provides accountability: the Commons Council can override committee actions, and governance can override the council. The x/futarchy confidence vote mechanism provides ongoing accountability pressure on all councils.

### 19.8. Anonymous Post Mempool Visibility

> **Note:** With the migration to x/shield, anonymous operations now have two execution modes. **Immediate mode** submits in cleartext (same visibility as before). **Encrypted Batch mode** uses TLE (timelock encryption) — content is encrypted in the mempool and only decrypted after block inclusion, providing maximum privacy. See `docs/x-shield-spec.md` for details.

Anonymous post and reply transactions submitted in **Immediate mode** are visible in the mempool in cleartext. The ZK proof protects the **author's identity** but not the **content**: a validator or mempool observer can read the title, body, and content_type before the transaction is confirmed. This creates two risks:

1. **Content front-running:** An observer could extract the content and publish it non-anonymously (under their own name) in a transaction with higher gas, landing it on-chain first. The anonymous post would still land (different nullifier), but the observer claims "first post."
2. **Targeted censorship:** A validator could selectively exclude anonymous transactions from their blocks based on content inspection.

**Mitigations (outside this module's scope):**
- **Private relay submission:** Relays can submit transactions directly to a validator via private channels (e.g., gRPC), bypassing the public mempool
- **Encrypted mempools:** Protocol-level transaction encryption (e.g., threshold encryption) prevents content inspection before block inclusion — a future Cosmos SDK or CometBFT feature
- **Content hashing:** The anonymous poster could publish a content hash first, then reveal the content in a follow-up transaction (commit-reveal). This adds latency and complexity but prevents front-running

These are inherent limitations of transparent blockchains, not specific to x/blog. The ZK proof's core guarantee — that the poster's identity is hidden from everyone, including validators — remains intact regardless of mempool visibility.

---

## 20. Client Integration: Session Keys

For fluid user interactions without repeated wallet popups, frontends should implement the **session key pattern** using `x/authz` and `x/feegrant`. This allows users to approve a single grant, after which all blog actions (posting, replying, reacting) are auto-signed by an ephemeral session key.

See **[docs/session-keys.md](session-keys.md)** for the full specification, grant scoping recommendations, fee delegation setup, and security considerations.

---

## 21. Anonymous Posting [REMOVED]

Per-module anonymous posting has been fully removed from x/blog. The legacy messages (`MsgCreateAnonymousPost`, `MsgCreateAnonymousReply`, `MsgAnonymousReact`) no longer exist. All anonymous blog operations are now routed through x/shield's single `MsgShieldedExec` entry point, which handles ZK proof verification (Groth16 over BN254), nullifier management, and module-paid gas. x/blog implements the `ShieldAware` interface (Section 23) to opt into shielded execution.

For the current architecture, see `docs/x-shield-spec.md`.

The following subsections document the anonymous content behavior now that operations are routed through x/shield.

### 21.1. Nullifier Domains

Nullifier domains for blog operations are registered with and enforced by x/shield's centralized nullifier management system:

| Domain | Action | Scope | Effect |
|--------|--------|-------|--------|
| `1` | Anonymous post | Current epoch window (`epoch / 12`) | One anonymous post per member per 12 shield epochs (~1 hour) |
| `2` | Anonymous reply | `post_id` | One anonymous reply per member per post |
| `8` | Anonymous reaction (`MsgReact`, on the post or any of its replies) | `reply_id\|post_id` (`(1 << 56) \| reply_id` on a reply, else `post_id`) | One anonymous reaction per member per post, and per reply |

### 21.2. Access Control for Anonymous Content

| Operation | Who Can Execute |
|-----------|-----------------|
| Create anonymous post/reply/reaction | Via x/shield `MsgShieldedExec` wrapping the regular message |
| Update anonymous post/reply | **Nobody** -- anonymous content is immutable |
| Delete/hide anonymous post | **Nobody** directly -- creator is shield module account (cannot sign). Content is naturally tombstoned by TTL expiry |
| Make anonymous post/reply permanent | Member at `make_permanent_min_trust_level`+ via `MsgMakePostPermanent`/`MsgMakeReplyPermanent` (clears TTL); pinning then requires `pin_min_trust_level` |
| Hide anonymous reply | Post author (same as regular replies -- only available when post has an identified author) |
| Delete anonymous reply | Post author only (reply author path is shield module account, so only post author path applies) |

Anonymous posts and replies cannot be updated, deleted, or hidden by their author (there is no known author). Like all ephemeral content (see Section 19.6), anonymous posts carry a TTL (`params.ephemeral_content_ttl`, default 7 days). At TTL expiry, the EndBlocker checks the content's community conviction score (via x/rep's content staking system). If conviction >= `params.conviction_renewal_threshold`, the TTL is extended by `params.conviction_renewal_period` instead of tombstoning. If conviction is below the threshold, the content is tombstoned normally. Additionally, a member at `make_permanent_min_trust_level`+ can promote the content at any time via `MsgMakePostPermanent`/`MsgMakeReplyPermanent`, clearing the TTL entirely.

**Moderation on anonymous posts:** Since the post author is the shield module account (which cannot sign transactions), the "post author" moderation path is unavailable for replies on anonymous posts. This means:
- **Regular replies on anonymous posts** can only be self-deleted by the reply author
- **Anonymous replies on anonymous posts** cannot be hidden/deleted by anyone -- they expire via TTL unless made permanent

For use cases needing stronger moderation of anonymous or non-member content, x/forum provides platform-level tools (sentinel bonds, appeals, council oversight).

---

## 22. Future Considerations

1. **Content Hashing**: Store content hash for verification
2. **Categories/Tags**: Add taxonomy support
3. **Version History**: Track edit history for posts and replies
4. **Integration with x/name**: Display author names instead of addresses
5. **Reaction-Weighted Ranking**: Use reaction counts to surface popular posts/replies
6. **Reply Notifications**: Notify post authors when new replies are posted (off-chain indexer)
7. ~~**Reaction Trust Gating**: Per-post minimum trust level for reactions~~ — **Implemented** (reactions share the post's `min_reply_trust_level`, see Section 5.13)
8. **Custom Reaction Sets**: Governance-configurable reaction types beyond the default four
9. ~~**Reply Pinning**: Post author can pin important replies to the top~~ — **Implemented** (see Section 5.15, 5.16)
10. **External Moderation & Author Bond Slashing**: x/blog currently uses author-only self-moderation. If a sentinel or council-driven moderation system is added, `SlashAuthorBond` can be wired into the hide flow (as x/forum and x/collect already do)

---

## 23. x/shield Integration (ShieldAware Interface)

x/blog implements the `ShieldAware` interface defined in `x/shield/types/shield_aware.go` to opt into anonymous execution via x/shield's unified privacy layer. This replaces the per-module anonymous messages (`MsgCreateAnonymousPost`, `MsgCreateAnonymousReply`, `MsgAnonymousReact`) that were removed in the x/shield migration.

### 23.1. How It Works

1. A user submits `MsgShieldedExec` to x/shield with an inner message (e.g., `MsgCreatePost`) and a ZK proof
2. x/shield verifies the ZK proof (Groth16 over BN254), checks the nullifier, and validates the proof against the trust tree
3. x/shield checks that the inner message type is registered in the governance whitelist (`ShieldedOpRegistration`)
4. x/shield calls `IsShieldCompatible(ctx, innerMsg)` on x/blog's msg server — **both gates must pass**
5. x/shield dispatches the inner message to x/blog's normal message handler with the **shield module account** as the `creator`/sender
6. x/blog processes the message normally (e.g., creates a post with `creator = shield_module_account_address`)
7. The shield module account pays all tx fees (module-paid gas)

### 23.2. Whitelisted Messages

x/blog's `IsShieldCompatible` implementation (in `x/blog/keeper/shield_aware.go`) whitelists the following message types for shielded execution:

| Message Type | Anonymous Operation |
|-------------|-------------------|
| `MsgCreatePost` | Anonymous blog post creation (replaces `MsgCreateAnonymousPost`) |
| `MsgCreateReply` | Anonymous reply creation (replaces `MsgCreateAnonymousReply`) |
| `MsgReact` | Anonymous reaction (replaces `MsgAnonymousReact`) |

All other message types (e.g., `MsgUpdatePost`, `MsgDeletePost`, `MsgHidePost`) return `false` from `IsShieldCompatible` and cannot be executed via `MsgShieldedExec`. This prevents anonymous users from performing operations that require author identity (updates, deletes, moderation).

x/shield registers the three at genesis (`x/shield/types/genesis.go`), all `TRUST_TREE`, `NULLIFIER_MODE_CONSUME`, batch mode `EITHER`:

| Message Type | Min Trust | Null. Domain | Scope | Effect |
|-------------|-----------|-------------|-------|--------|
| `MsgCreatePost` | 0 | 1 | EPOCH (window 12) | One anonymous post per member per 12 epochs (~1 hour) |
| `MsgCreateReply` | 0 | 2 | MESSAGE_FIELD (`post_id`) | One anonymous reply per member per post |
| `MsgReact` | 0 | 8 | MESSAGE_FIELD (`reply_id`, falling back to `post_id`) | One anonymous reaction per member per post and per reply |

The registered floor of 0 means the proof shows membership and nothing else, so every member is in the anonymity set. A post's `min_reply_trust_level` is enforced by x/blog, not by the registration: to reply to or react on a post that asks for more, the client proves that level (`MsgShieldedExec.min_trust_level`) for that action only, and x/blog compares it with the post's requirement (see 23.4).

### 23.3. What x/blog No Longer Manages

With the migration to x/shield, x/blog no longer:

- **Stores or verifies ZK proofs** — x/shield owns all Groth16/BN254 verification
- **Manages nullifiers** — x/shield's centralized nullifier store with per-domain scoping replaces the per-module `AnonNullifier/` KV entries
- **Stores anonymous post metadata** — x/shield tracks shielded execution records (nullifiers, merkle roots, proven trust levels)
- **Draws subsidy from council treasury** — x/shield's module account is auto-funded from the community pool via BeginBlocker
- **Prunes stale nullifiers in EndBlocker** — x/shield's EndBlocker handles nullifier pruning
- **Defines per-module anonymous messages** — all anonymous operations use x/shield's `MsgShieldedExec` as the single entry point

### 23.4. Anonymous Content Behavior

When x/shield dispatches an inner message to x/blog, the resulting content behaves identically to the old per-module anonymous posts:

- **Creator** is the shield module account address (`authtypes.NewModuleAddress("shield")`), shared by every anonymous member. The EndBlocker, `EphemeralByAuthorIndex`, and `PromotionQueue` recognise anonymous content by this address (not the blog module address)
- **Ephemeral TTL** applies: `expires_at = block_time + params.ephemeral_content_ttl`. x/blog treats the shield address as an active member for gating, but explicitly keeps its posts and replies ephemeral
- **Trust gates** compare the level the ZK proof established (the exec's `min_trust_level`), which x/shield passes in the context (`shieldtypes.ProvenTrustLevel(ctx)`); with no proven level the action is refused. A reply or reaction on a post with `min_reply_trust_level` 2 therefore needs a proof made at level 2 or higher. The thread-author exemption never applies
- **Rate limits**: the per-address daily limits (`checkRateLimit`/`incrementRateLimit`) exempt the shield address; x/shield's per-identity rate limit bounds each member instead
- **Fees**: none beyond module-paid gas — storage fees, edit delta fees, and reaction fees are all skipped for the shield module account (it would pay them from the gas reserve); x/shield's per-identity exec limit and per-op rate-limit windows bound volume instead
- **Reactions** are count-only: no per-creator `Reaction` record, so they cannot be changed or removed (section 5.13)
- **Replies enabled**; `min_reply_trust_level` is whatever the anonymous author set in `MsgCreatePost`
- **Immutable** — anonymous content cannot be updated, hidden, or deleted by the author (shield module account cannot sign follow-up transactions)
- **MakePermanent** by members at `make_permanent_min_trust_level`+ still works (clears TTL); pinning then works as for any permanent post
- **Conviction-based renewal** at TTL expiry still works (community stakes extend lifetime)

---

## 24. File References

- Proto definitions: `proto/sparkdream/blog/v1/*.proto`
- Keeper logic: `x/blog/keeper/`
- Types and errors: `x/blog/types/`
- Module setup: `x/blog/module/`
- ShieldAware implementation: `x/blog/keeper/shield_aware.go`
- Session key pattern: `docs/session-keys.md`
- Shield module spec: `docs/x-shield-spec.md`
- Anonymous posting (legacy reference): `docs/anonymous-posting.md`
