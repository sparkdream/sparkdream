# Session Keys: Fluid On-Chain Interactions

## Problem

Every on-chain action (post, reply, react, upvote) requires a wallet-signed transaction. For content-heavy modules like `x/blog` and `x/forum`, constant wallet popups destroy the user experience and block adoption.

## Solution

Use an x/session **SessionKey** grant: a scoped, time-limited delegation with integrated fee delegation. x/session is the chain's clean-room replacement for `x/authz` + `x/feegrant` (neither is wired); spec: [x-session-spec.md](x-session-spec.md).

### How It Works

1. User connects wallet to the frontend
2. Frontend generates an **ephemeral session key** (keypair stored in browser memory)
3. User signs **one** `MsgCreateGrant` with a `session_key` payload (or the legacy `MsgCreateSession`) — the **only wallet popup** for the session. It names the message types the key may send (a subset of the chain's `allowed_msg_types`), a fee `spend_limit`, a `max_exec_count` and an expiration (at most `max_expiration`, 7 days by default; a key naming at most 2 message types without `allow_self_revoke` may run to `narrow_session_max_expiration`, 30 days by default)
4. For the rest of the session the frontend wraps each action in `MsgExecSession { granter, grantee, msgs }` and signs it with the session key — **zero wallet popups**. The chain rewrites each inner message's signer field to the granter. The first time this wallet grants to this session key, the grant starts `PENDING` and that first exec accepts it (the key's signature is its consent); the wallet's 1 SPARK `pending_grant_deposit` comes back on acceptance, and the key is from then on an allowed granter's key, so later grants are active at creation. Nothing changes in the flow
5. On logout the user revokes the grant (`MsgRevokeGrant`); on expiry it stops working by itself

### Flow Diagram

```
User Wallet                           Session Key (browser)
    |                                        |
    |-- MsgCreateGrant{session_key} -------->|  <-- only wallet approval
    |                                        |
    |                                        |-- MsgExecSession[MsgCreateReply] (auto-signed)
    |                                        |-- MsgExecSession[MsgReact]       (auto-signed)
    |                                        |-- MsgExecSession[MsgUpvotePost]  (auto-signed)
    |                                        |-- MsgExecSession[MsgUpdateReply] (auto-signed)
    |                                        |-- ... (no popups)
    |                                        |
    |                                        |  (grant expires or user revokes)
```

---

## Grant Scoping

The SessionKey grant is scoped to specific message types. This means the session key can only perform actions the user explicitly authorized — it cannot drain funds, delete accounts, or perform governance actions.

### Recommended Grants by Module

#### x/blog

**Safe for session key (high-frequency, low-risk):**

| Message | Rationale |
|---------|-----------|
| `MsgCreatePost` | Content creation |
| `MsgUpdatePost` | Editing own posts |
| `MsgCreateReply` | Replying to posts |
| `MsgUpdateReply` | Editing own replies |
| `MsgReact` | Adding/changing reactions |
| `MsgRemoveReaction` | Removing own reactions |
| `MsgHidePost` / `MsgUnhidePost` | Author-only self-curation, reversible, no bond or funds. In the allowlist so a moderation bot running on a session key can hide and unhide the author's own content |
| `MsgHideReply` / `MsgUnhideReply` | Same: post author only, reversible. Bots may hide |
| `MsgPinReply` / `MsgUnpinReply` | Display-only, reversible; the trust-level gate is re-checked against the granter at dispatch |

**Keep behind main wallet (destructive or irreversible):**

| Message | Rationale |
|---------|-----------|
| `MsgDeletePost` | Permanent tombstone (clears title/body; replies and reactions preserved) |
| `MsgDeleteReply` | Permanent tombstone (clears body; child replies preserved) |
| `MsgMakePostPermanent` / `MsgMakeReplyPermanent` | Irreversible promotion that burns the granter's per-day quota |

#### x/forum

**Safe for session key (high-frequency, low-risk):**

| Message | Rationale |
|---------|-----------|
| `MsgCreatePost` | Creating posts and replies |
| `MsgEditPost` | Editing own content |
| `MsgUpvotePost` | Reacting to content |
| `MsgDownvotePost` | Reacting to content |
| `MsgFollowThread` | Thread subscription |
| `MsgUnfollowThread` | Thread unsubscription |
| `MsgMarkAcceptedReply` | Author marks a solution; a bonded sentinel may instead *propose* one (sentinel bond re-checked at dispatch) |
| `MsgConfirmProposedReply` | Author confirms a sentinel's accepted-reply proposal |
| `MsgRejectProposedReply` | Author rejects a sentinel's accepted-reply proposal |
| `MsgHidePost` / `MsgUnhidePost` | Sentinel moderation — admitted as an exception; the msg server re-checks the granter's sentinel bond at dispatch, so the session key grants no power the granter doesn't already hold |

> **Sentinel-privilege exception.** `MsgMarkAcceptedReply` (sentinel-propose branch), `MsgHidePost`, and `MsgUnhidePost` are the only session-allowed forum messages that touch a bonded-role privilege. Each re-checks the granter's sentinel `BondedRole` status at dispatch, so a limited or stolen session key can never act as a sentinel unless the granter already is one. Curation rewards / moderation bonds accrue to the granter, not the session key.

**Keep behind main wallet (financial or irreversible):**

| Message | Rationale |
|---------|-----------|
| `MsgDeletePost` | Permanent deletion |
| `MsgBondRole` (x/rep) | Locks DREAM tokens against a bonded role (sentinel / curator / verifier) |
| `MsgUnbondRole` (x/rep) | Unlocks DREAM tokens from a bonded role |
| `MsgCreateBounty` | Escrows DREAM |
| `MsgAwardBounty` | Transfers escrowed DREAM |
| `MsgFlagPost` | A compromised session key could mass-flag to grief creators |
| `MsgAppealPost` | Initiates dispute resolution |

#### x/rep (initiative work and staking)

**Allow via session key:**

| Message | Rationale |
|---------|-----------|
| `MsgCreateInitiative` | Commissioning a task under your own project |
| `MsgAssignInitiative` | Taking a task, or handing one of your project's tasks to a member |
| `MsgSubmitInitiativeWork` / `MsgCompleteInitiative` / `MsgUnassignInitiative` | Your own assigned work |
| `MsgCloseInitiative` | Retiring an initiative of your project |
| `MsgStake` / `MsgUnstake` | Staking on initiatives, projects, members, tags and content |
| `MsgClaimStakingRewards` / `MsgCompoundStakingRewards` | Rewards of your stakes |

> **Three-layer safety model for DREAM & SPARK work.** Creating an initiative draws on your project's budget, self-assignment locks a bond, and a stake locks DREAM until it is withdrawn. `spend_limit` covers transaction fees only; value-committing `x/rep` calls through a session key are bounded by three orthogonal layers:
> 1. **Protocol ceilings (Layer 1, gov-only):** Every session-executed `MsgCreateInitiative` is capped at `max_session_spark_reward` (default 200 SPARK), and every session-executed `MsgStake` is capped at `max_session_stake_amount` (default 500 DREAM).
> 2. **Non-delegable high-value SPARK attachment (Layer 2):** `MsgReserveInitiativeSpark` is permanently on `ForbiddenAllowlistMsgs` and rejected whenever `sessionDelegated(ctx)` is true. An assistant or AI agent can create and assign initiatives at zero or small SPARK via its session key, while the human owner's main key attaches full project SPARK in one explicit approval transaction.
> 3. **Per-session cumulative & per-exec caps (Layer 3):** `SessionKeyPayload` supports optional `max_spark_per_exec`, `max_spark_total`, `max_dream_per_exec`, and `max_dream_total` fields (0 = rely on protocol ceilings). The per-exec cap bounds one whole `MsgExecSession` (the sum over its inner messages, up to 10), not each inner message. The SPARK caps count the `spark_reward` of a created initiative and the fee an inscription burns (`MsgInscribe`; set `max_spark_total` on a key that may inscribe, since `spend_limit` covers transaction fees only). The DREAM caps count your own DREAM that the key locks or burns: stakes, the creation fee and minimum review bounty of an initiative in a permissionless project, and your self-assignment bond. An initiative's DREAM budget is not counted (it is the project's, not yours). Cumulative spend is tracked in a stored-only `SessionBudgetUsage` record per `grant_id` (not in the signed payload, so amino sign bytes stay clean), rolled back automatically if an execution fails, and kept when you migrate your key.
>
> Grant only what the key's holder needs (an assistant that plans tasks does not need the staking messages), set tight Layer 3 budgets, keep the expiry short, and revoke when the work is done.
>
> **Personal standing only.** A session key acts as the project creator or assignee you are. If you sit on an Operations Committee, the committee's standing in these handlers stays with your wallet.

**Keep behind main wallet:** proposing, cancelling and completing projects, reserving additional project SPARK (`MsgReserveInitiativeSpark`), approving initiatives, reviews, bounties, DREAM transfers, invitations, challenges, jury duty and role bonds.

---

## Fee Delegation

The grant's `spend_limit` is a fee budget paid by the granter: the session key never holds funds. `SessionFeeDecorator` moves each `MsgExecSession` tx fee from the granter to the fee collector and debits the session's `spent`. Rules a client must follow:

- **The fee must meet the node's minimum gas prices**, exactly as for any other tx. A zero or token fee is refused in CheckTx.
- A tx may only contain `MsgExecSession` messages, all for the same granter, each with at least one inner message.
- The fee is in the spend-limit denom and must fit the remaining budget. An exhausted budget, or a batch that would exceed `max_exec_count`, is refused before anything is charged.
- A failing inner message still costs the fee (the ante has already charged it), as for any tx.
- A key the user has not been allowed by before is `PENDING` until the hot key's first exec accepts it (spec §31). That exec is fee-delegated like any other, so the hot key still never holds funds; the ante refuses it before charging anything when the acceptance itself would fail (the hot key already holds 256 access grants, or the user is at `max_sessions_per_granter`), so a pending key cannot bill the user for execs that never activate it.

---

## Security Considerations

### Session Key Lifecycle

| Phase | Action |
|-------|--------|
| **Create** | Frontend generates keypair; private key stored in browser memory (not localStorage for maximum security) |
| **Activate** | User signs one MsgCreateGrant (session_key payload) |
| **Use** | Frontend auto-signs with session key; no wallet interaction |
| **Expire** | Grant has time-based expiration (e.g., 24h); session key becomes useless |
| **Revoke** | User can explicitly revoke via MsgRevokeGrant at any time |
| **Logout** | Frontend discards session key from memory |

### Threat Model

| Threat | Mitigation |
|--------|------------|
| Session key stolen (XSS) | Grant is time-limited and message-type-scoped; attacker can only post/reply as the user, not drain funds |
| Session key used after logout | Grant expiration ensures automatic invalidation |
| Malicious frontend abuses grant | User reviews grant scope before signing; destructive actions excluded |
| Fee drain via gas spam | spend_limit caps the fee budget; fees must meet the node's minimum gas prices; max_exec_count caps the number of executions |

### Best Practices

- **Expiration**: Default 24 hours; configurable by user
- **Memory storage**: Prefer in-memory over localStorage (cleared on tab close)
- **Scope minimally**: Only grant the message types the user actually needs for their current activity
- **Revoke on logout**: Call MsgRevokeGrant when the user explicitly logs out (don't rely solely on expiration)
- **Display active grants**: Show the user what their session key can do and when it expires

## Multisig Accounts as Granters

A native k-of-n multisig account ([multisig-accounts.md](multisig-accounts.md))
is the recommended cold root for a session key: the multisig signs one grant
(threshold-signed through the CLI multisign flow), and the hot key acts day to
day with no further signature collection. Two rules follow from the account
being a multisig:

- **Identity messages are never delegable.** `MsgRegisterZkPublicKey` and
  `MsgClearZkPublicKey` join the member-key-migration messages on rep's
  identity list (`reptypes.IdentityMsgTypeURLs()`), which x/session's
  `ForbiddenAllowlistMsgs` is built from: a hot key must not be able to
  re-point the member's anonymous identity around the account's threshold.
- **Sign-in goes through a `SignIn` grant.** sdaplogin's ADR-036 sign-in
  accepts a single secp256k1 key only, so a multisig member grants `SignIn` to a
  single-key grantee for the service and signs in with that key. Unless that key
  already allows the multisig (it does once it has exec'd a session key from it),
  the grant is `PENDING` and the key must sign `tx session accept-grant <id>`
  before sdaplogin sees it; nothing executes through a sign-in grant, so there
  is no implicit acceptance (x-session-spec §31).

Multisig signers should pass `--gas 300000` on governance txs: a 3-of-5 tx
costs about 25k gas more than a single-key tx.

---

## Implementation Notes

x/session implements the chain side: grant storage, the allowlist (`allowed_msg_types` ⊆ the upgrade-only `max_allowed_msg_types`), signer rewriting (from each message's `cosmos.msg.v1.signer` proto option), DREAM-field stripping and fee delegation. Messages guarded by an ante-only rule (commons `MsgSubmitProposal`, gnovm VM messages) and identity / vault messages can never be delegated.

The frontend is responsible for:
1. Generating the session keypair
2. Constructing and broadcasting the grant transaction
3. Storing the session private key securely
4. Wrapping actions in `MsgExecSession` and auto-signing them with the session key, with a fee at the node's minimum gas price
5. Revoking on logout

CLI equivalents: `sparkdreamd tx session create-grant [grantee] [expires-at] [payload.json]` and `sparkdreamd tx session exec-session [granter] [msgs.json]`.
