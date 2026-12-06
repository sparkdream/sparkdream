# `x/blog`

The `x/blog` module is an on-chain content management system for blog posts with threaded replies, reactions, anonymous posting via `x/shield`, and ephemeral content lifecycle management.

## Overview

This module provides:

- **On-chain publishing** — any address can create blog posts
- **Author-controlled audience** — post authors set `min_reply_trust_level` to govern who can reply AND react: `-1` opens to anyone, `0` (default) requires active `x/rep` membership, `1-4` require a minimum trust level
- **Anonymous posting** — ZK proof-based anonymous posts, replies, and reactions
- **Author moderation** — hide/unhide controls for posts and replies
- **Reactions** — fixed-set reaction system (Like, Insightful, Disagree, Funny)
- **Ephemeral content** — non-member and anonymous content auto-expires with TTL
- **Conviction renewal** — community conviction staking can extend ephemeral content indefinitely
- **Make-permanent** — trusted members promote ephemeral content to permanent (own per-day quota); **Pinning** is a separate display-only marker on already-permanent content
- **Rate limiting** — per-address daily limits on all content actions
- **Storage fees** — per-byte fees burned on creation/expansion

## Concepts

### Two-Tier Content System

Active `x/rep` members get permanent posts (no expiry). Non-members and anonymous posters get ephemeral content with a configurable TTL (default: 7 days). Ephemeral content is automatically tombstoned by the EndBlocker when it expires.

### Non-Destructive Deletion

Posts and replies are **tombstoned** rather than fully removed — content is cleared but structural metadata (IDs, timestamps, parent references) is preserved. This keeps thread structure and child content intact. Tombstones stay in `ListReplies` and `ListPostsByCreator` (empty body) like in `ListPost`. Manual deletion keeps reactions; TTL expiry garbage-collects the reactions of what it tombstones, at most 200 expiries per block.

### Anonymous Posting

Members with sufficient trust level can post anonymously via `x/shield`'s `MsgShieldedExec`, which wraps blog messages with ZK proofs demonstrating membership and minimum trust level without revealing identity. Nullifiers (one post per member per 12-epoch window, ~1 hour; one reply per post) prevent double-posting while preserving privacy. The shield module pays gas fees so submitters need zero balance.

Anonymous content carries the **shield module address** as creator, shared by every anonymous member, so x/blog treats it specially:
- Posts and replies always stay ephemeral (even though the shield address passes the membership gate) and rely on conviction renewal; they are skipped by the `EphemeralByAuthor` index and promotion queue
- Trust gates compare the level the ZK proof established (`shieldtypes.ProvenTrustLevel`); no proven level means refused, and the thread-author exemption never applies
- Per-address daily rate limits exempt the shield address (x/shield's per-identity rate limit applies instead)
- No per-action SPARK charge applies (storage fee, edit delta fee, reaction fee): the shield account's balance is the communal gas reserve, not the member's. x/shield's per-identity exec limit and per-op rate-limit windows bound anonymous volume instead
- Reactions are count-only: no per-creator record, so each one increments the counts and cannot be changed or removed

### Conviction-Sustained Content

Anonymous ephemeral content can be **conviction-sustained**: if community conviction staking on the content meets a configurable threshold, the TTL is automatically extended. This allows valuable anonymous contributions to persist based on community support. Posts are staked on with x/rep target type `STAKE_TARGET_BLOG_CONTENT`, replies with `STAKE_TARGET_BLOG_REPLY_CONTENT` (posts and replies have separate id sequences).

### Author Bonds

Posts and replies can optionally include a DREAM author bond created via `x/rep`. This bond can be slashed if content is later flagged or challenged, providing economic accountability.

### Initiative Links

Posts can reference an `x/rep` initiative (set at creation, immutable). This enables conviction propagation between the post and the initiative. Links are managed automatically on hide/unhide/delete.

## State

### Objects

| Object | Description | Key |
|--------|-------------|-----|
| `Post` | Blog post with title, body, metadata, and lifecycle state | `Post/value/{id}` |
| `Reply` | Threaded reply with nesting up to configurable depth | `Reply/value/{id}` |
| `Reaction` | Per-user reaction on a post or reply (one per target) | `Reaction/value/{post_id}/{reply_id}/{creator}` |
| `ReactionCounts` | Denormalized aggregate counts per target | `Reaction/counts/{post_id}/{reply_id}` |
| `RateLimitEntry` | Per-address daily action counter | `RateLimit/{action_type}/{address}` |

### Indexes

| Index | Purpose |
|-------|---------|
| `Post/creator/{creator}/{id}` | List posts by creator |
| `Reply/post/{post_id}/{id}` | List replies by post |
| `Reaction/creator/{creator}/{post_id}/{reply_id}` | List reactions by creator |
| `Expiry/{expires_at}/{type}/{id}` | Efficient TTL expiry processing |

### Post Status Lifecycle

```
                  ┌─── MsgHidePost ───► HIDDEN ───► MsgUnhidePost ──┐
                  │                                                   │
ACTIVE ◄──────────┴───────────────────────────────────────────────────┘
  │
  ├─── MsgDeletePost ──► DELETED (tombstoned, irreversible)
  │
  └─── TTL expiry ──► DELETED (auto-tombstoned by EndBlocker)
```

### Reaction Types

| Type | Value | Purpose |
|------|-------|---------|
| `LIKE` | 1 | General positive sentiment |
| `INSIGHTFUL` | 2 | Intellectual value |
| `DISAGREE` | 3 | Respectful disagreement |
| `FUNNY` | 4 | Humor appreciation |

Each user can have at most one reaction per target. Reacting again changes the reaction type atomically.

## Messages

### Post Operations

| Message | Description | Access |
|---------|-------------|--------|
| `MsgCreatePost` | Create a blog post with optional title, body, content type, trust gate, author bond, and initiative link | Any address |
| `MsgUpdatePost` | Update post content (title, body, content type, replies_enabled, min_reply_trust_level) | Post creator only |
| `MsgDeletePost` | Tombstone a post (clears content, preserves structure) | Post creator only |
| `MsgHidePost` | Soft-hide a post (excluded from lists, content preserved) | Post creator only |
| `MsgUnhidePost` | Restore a hidden post | Post creator only |
| `MsgMakePostPermanent` | Promote an ephemeral post to permanent (clears `expires_at`); display markers untouched | PROVISIONAL+ trust level |
| `MsgPinPost` | Set the pinned display marker on an already-permanent post | ESTABLISHED+ trust level |
| `MsgUnpinPost` | Clear the pinned display marker (post stays permanent) | ESTABLISHED+ trust level |

### Reply Operations

| Message | Description | Access |
|---------|-------------|--------|
| `MsgCreateReply` | Create a threaded reply (supports nesting) | Active members meeting post's trust gate |
| `MsgUpdateReply` | Update reply body and content type | Reply creator only |
| `MsgDeleteReply` | Tombstone a reply | Reply creator only |
| `MsgHideReply` | Soft-hide a reply on your post | Post author only |
| `MsgUnhideReply` | Restore a hidden reply | Post author only |
| `MsgMakeReplyPermanent` | Promote an ephemeral reply to permanent (clears `expires_at`); display markers untouched | PROVISIONAL+ trust level |
| `MsgPinReply` | Set the pinned display marker on an already-permanent reply | ESTABLISHED+ trust level |
| `MsgUnpinReply` | Clear the pinned display marker (reply stays permanent) | ESTABLISHED+ trust level |

### Reactions

| Message | Description | Access |
|---------|-------------|--------|
| `MsgReact` | Add or change reaction on a post or reply (anonymous reactions only add to the counts) | Subject to post `min_reply_trust_level` |
| `MsgRemoveReaction` | Remove your reaction | Reaction creator only |

### Anonymous Operations (via x/shield)

Anonymous posts, replies, and reactions are submitted via `x/shield`'s `MsgShieldedExec` wrapping the standard blog messages (`MsgCreatePost`, `MsgCreateReply`, `MsgReact`). The shield module handles ZK proof verification, nullifier management, and module-paid gas. The blog module implements the `ShieldAware` interface to validate shielded messages.

### Parameter Updates

| Message | Description | Access |
|---------|-------------|--------|
| `MsgUpdateParams` | Update governance-controlled parameters | `x/gov` authority |
| `MsgUpdateOperationalParams` | Update operational parameters | Commons Council Operations Committee |

## Queries

| Query | Description |
|-------|-------------|
| `Params` | Module parameters |
| `ShowPost` | Single post by ID |
| `ListPost` | Paginated list of all active posts (optional: `exclude_profile_bios`) |
| `ListPostsByCreator` | Posts by a specific creator (optional: include hidden, `exclude_profile_bios`) |
| `ListPostsByTag` | Posts carrying a tag (optional: `exclude_profile_bios`) |
| `ShowReply` | Single reply by ID |
| `ListReplies` | Replies for a post (optional: filter by parent, include hidden) |
| `ReactionCounts` | Aggregate reaction counts for a post or reply |
| `UserReaction` | Check a user's reaction on a target |
| `ListReactions` | Individual reaction records for a target |
| `ListReactionsByCreator` | All reactions by a specific user |
| `ListExpiringContent` | Find ephemeral content expiring before a given timestamp |
| `PostBody` | Stored body of one post, including a media-labelled body the queries above withhold |
| `ReplyBody` | Stored body of one reply, including a media-labelled body |

**Profile bios.** A member's x/season profile can name one of their posts as their bio (`MsgSetProfile`). The post stays an ordinary post; x/season marks it (`Post.profile_bio`, written only through `SetPostProfileBio`) so a feed can leave bios out with `exclude_profile_bios` on the three list queries. See "Profile bios" in the [spec](../../docs/x-blog-spec.md).

**Media labels.** Every post and reply carries chain-computed `media_flags`, `media_rules_version` and `body_hash` (recomputed on every body write and on genesis import). When `media_flags != 0` every query above returns `body = ""`; clients fetch it through `PostBody` / `ReplyBody` after scanner verdicts clear it, and check it against `body_hash`. See [docs/content-scanning.md](../../docs/content-scanning.md).

## Parameters

### Governance-Controlled

These can only be changed via `x/gov` proposal (`MsgUpdateParams`).

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `max_title_length` | uint64 | 200 | Maximum post title length (chars) |
| `max_body_length` | uint64 | 10,000 | Maximum post body length (chars) |
| `max_reply_length` | uint64 | 2,000 | Maximum reply body length (bytes) |
| `max_reply_depth` | uint32 | 5 | Maximum reply nesting depth |
| `pin_min_trust_level` | uint32 | 2 | Minimum trust level to set the pinned display marker |
| `make_permanent_min_trust_level` | uint32 | 1 | Minimum trust level to promote ephemeral content to permanent |
| `min_ephemeral_content_ttl` | int64 | 86,400 | Floor for ephemeral TTL (seconds) |
| `max_cost_per_byte` | Coin | 1,000 uspark | Ceiling for storage fee |
| `max_reaction_fee` | Coin | 500 uspark | Ceiling for reaction fee |
| `media_min_trust_level` | uint32 | 1 | Trust level an active member needs to post media (writes the chain labels as media) |
| `media_author_bond_min` | Int (micro-DREAM) | 100 DREAM | Author bond that admits a lower-trust member's media at creation (0 disables) |
| `media_scan_fee` | Int (uspark) | 0 | Flat fee, burned, on every media write |

Media from non-members and anonymous (shield) authors is always refused (`ErrMediaNotPermitted`).

### Operationally-Controlled

These can be updated by the Commons Council Operations Committee via `MsgUpdateOperationalParams`.

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `cost_per_byte` | Coin | 100 uspark | Storage fee per byte, burned |
| `cost_per_byte_exempt` | bool | false | Disable storage fees entirely |
| `reaction_fee` | Coin | 50 uspark | Flat fee per reaction, burned |
| `reaction_fee_exempt` | bool | false | Disable reaction fees entirely |
| `max_posts_per_day` | uint32 | 10 | Per-address daily post limit |
| `max_replies_per_day` | uint32 | 50 | Per-address daily reply limit |
| `max_reactions_per_day` | uint32 | 100 | Per-address daily reaction limit |
| `max_pins_per_day` | uint32 | 20 | Per-address daily pin / unpin limit |
| `max_make_permanent_per_day` | uint32 | 10 | Per-address daily limit for `MakePostPermanent` + `MakeReplyPermanent` (shared counter, independent of `max_pins_per_day` and `max_posts_per_day`) |
| `ephemeral_content_ttl` | int64 | 604,800 | TTL for ephemeral content (seconds, default 7 days) |
| `conviction_renewal_threshold` | LegacyDec | 100.0 | Minimum conviction score to extend TTL |
| `conviction_renewal_period` | int64 | 604,800 | Duration to extend TTL by (seconds) |

## Dependencies

| Module | Required | Purpose |
|--------|----------|---------|
| `x/auth` | Yes | Address codec, account access |
| `x/bank` | Yes | Storage fee collection and burning |
| `x/rep` | Yes | Membership, trust levels, conviction staking, author bonds |
| `x/shield` | No | ZK proof verification and module-paid gas for anonymous posting |
| `x/commons` | No | Council-gated operational parameter updates |

## EndBlocker

The EndBlocker runs each block and processes content past its `expires_at` timestamp:

1. **Member upgrade** — if a non-anonymous creator is now an active `x/rep` member, the content is upgraded to permanent (`expires_at = 0`)
2. **Conviction renewal** — if anonymous content has community conviction staking at or above `conviction_renewal_threshold`, the TTL is extended by `conviction_renewal_period`; on first renewal the `conviction_sustained` flag is set
3. **Tombstoning** — otherwise, content is cleared and marked DELETED; reply counts on parent posts are decremented

## Events

All state-changing operations emit typed events for indexing and client notification.

## Client

### CLI

CLI commands follow the module's naming conventions. Examples:

```bash
# Posts
sparkdreamd tx blog create-post --title "Hello" --body "World" --from alice
sparkdreamd tx blog update-post 1 --title "Updated" --from alice
sparkdreamd tx blog delete-post 1 --from alice
sparkdreamd tx blog hide-post 1 --from alice
sparkdreamd tx blog unhide-post 1 --from alice
sparkdreamd tx blog make-post-permanent 1 --from alice  # promote ephemeral -> permanent
sparkdreamd tx blog pin-post 1 --from bob               # display marker (post must already be permanent)

# Replies
sparkdreamd tx blog create-reply 1 --body "Great post!" --from bob
sparkdreamd tx blog delete-reply 1 --from bob
sparkdreamd tx blog hide-reply 1 --from alice  # post author hides reply

# Reactions
sparkdreamd tx blog react 1 0 LIKE --from bob
sparkdreamd tx blog remove-reaction 1 0 --from bob

# Queries
sparkdreamd q blog show-post 1
sparkdreamd q blog list-post
sparkdreamd q blog list-replies 1
sparkdreamd q blog reaction-counts 1 0
sparkdreamd q blog params
```

### gRPC/REST

All queries are available via gRPC and REST (grpc-gateway). See `proto/sparkdream/blog/v1/query.proto` for the full API surface.
