# Technical Specification: `x/name`

## 1. Abstract

The `x/name` module implements a name registration and identity system for the Spark Dream appchain. It provides human-readable identity mapping (e.g., "alice" → `sprkdrm1x...`), opt-in ENS-style resolver targets, reverse name resolution, owner-to-owner transfers, and dispute resolution mechanisms.

Key principles:
- **Membership-gated registration**: Any active x/rep member may register a name. Invitation acceptance creates the Member record, so newly invited accounts (including AI agents) can claim a handle immediately. Squatting / impersonation is bounded by the registration fee, the per-address name cap, the blocked-names list, and the dispute mechanism — invitation already provides the staked-DREAM accountability that previously justified a council-only gate.
- **ENS-style resolver target**: A name's owner can point it at any address (`target`). Forward resolution returns `target` when set, owner otherwise. Reverse resolution requires explicit consent from the target via `MsgAcceptTarget` to prevent identity hijacking.
- **Direct transfers**: Owner-to-owner name transfers (`MsgTransferName`) for cooperative handoffs (e.g., reserving an agent's name at genesis and transferring it post-launch).
- **Name scavenging**: Inactive owners lose names after expiration period
- **DREAM-staked disputes**: Formal challenge mechanism with DREAM staking, owner contest option, and council arbitration (x/gov, the Commons Council or its Operations Committee; no x/rep jury is opened)
- **BeginBlocker auto-resolution**: Uncontested disputes auto-resolve after timeout

---

## 2. Dependencies

| Module | Purpose |
|--------|---------|
| `x/rep` | Active-membership gate for registration / transfer (`IsActiveMember`); DREAM token operations (Lock/Unlock/Burn) for dispute staking via `dreamutil.Ops` |
| `x/commons` | Policy address + Operations Committee authorization for dispute resolution and operational param updates |
| `x/bank` | Registration fee collection and burn |
| `x/auth` | Address codec for bech32 conversion |

---

## 3. State Objects

### 3.1. NameRecord

Primary mapping from name to owner. `target` is an optional ENS-style
resolver: when non-empty, forward resolution returns it instead of `owner`.
`target_accepted` flips to true only after the target signs `MsgAcceptTarget`,
and is reset whenever `target` changes (re-consent required).

```protobuf
message NameRecord {
  string name = 1;             // Registered name (lowercase, validated)
  string owner = 2;            // Owner's bech32 address
  string data = 3;             // Arbitrary metadata (IPFS hash, profile JSON, etc.)
  string target = 4;           // Optional resolver target; empty = resolve to owner
  bool   target_accepted = 5;  // True once target has signed MsgAcceptTarget
}
```

### 3.2. OwnerInfo

Owner metadata for reverse lookups and expiration tracking.

```protobuf
message OwnerInfo {
  string address = 1;          // Owner's address (bech32)
  string primary_name = 2;     // Primary name for reverse resolution
  int64 last_active_time = 3;  // Unix timestamp of last activity
  reserved 4;                  // was display_name (retired, see below)
  bool scavengeable = 5;       // Set by the x/rep zeroing hook: every name
                               // of this address is released (§7.8)
}
```

> **Retired: the x/name display name.** `OwnerInfo` used to carry a free-form `display_name` that any address, member or not, could set with `MsgSetDisplayName`: no moderation, no cooldown, and nothing on chain read it. A member's display name is the one on their x/season profile, which is reported, appealed and blocked per member (x-season-spec "Display Name"). The message and the field are gone (tag 4 and error code 1115 are not reused); the v1 → v2 migration rewrites every owner record without the value and deletes a record that is left saying nothing: no primary name, not scavengeable, and an address that owns no name. The removed message also stamped `last_active_time`, which is only read for the owner of a name, so the time alone does not keep a record. Stored records need no other care: a record written with tag 4 decodes on the new binary, which skips the unknown field. A node on this binary cannot decode a historical transaction that carries the message, and a stored record that carries it as an inner message no longer marshals to JSON, so the same upgrade removes those: scheduled execs in x/session (deposit refunded) and proposals in x/vault are deleted, and an x/commons proposal keeps its record without the message (`commontypes.RetiredMsgTypeURLs`).

`scavengeable` makes `IsOwnerExpired` report true whatever
`last_active_time` says; nothing clears it (a zeroed address restarts
under a new one).

### 3.3. Dispute

Active dispute record with DREAM staking and contest tracking.

```protobuf
message Dispute {
  string name = 1;                    // Name being disputed
  string claimant = 2;               // Address claiming ownership
  int64 filed_at = 3;                // Block height when filed
  string stake_amount = 4;           // Claimant's DREAM stake (cosmos.Int)
  bool active = 5;                   // Whether dispute is pending
  string contest_challenge_id = 6;   // Set when owner contests (keys the ContestStake row)
  int64 contested_at = 7;            // Block height when contested
  bool contest_succeeded = 8;        // Resolution: did owner's contest win?
  bool awaiting_review = 9;          // Left to council review by the BeginBlocker; never re-queued for auto-resolution
}
```

### 3.4. DisputeStake

Tracks the claimant's DREAM stake for a name dispute.

```protobuf
message DisputeStake {
  string challenge_id = 1;  // "name_dispute:<name>:<block>"
  string staker = 2;        // Claimant address
  string amount = 3;        // DREAM stake amount (cosmos.Int)
}
```

### 3.5. ContestStake

Tracks the owner's DREAM stake when contesting a dispute.

```protobuf
message ContestStake {
  string challenge_id = 1;  // "name_contest:<name>:<block>"
  string owner = 2;         // Current owner address
  string amount = 3;        // DREAM stake amount (cosmos.Int)
}
```

### 3.6. Params

```protobuf
message Params {
  repeated string blocked_names = 1;                 // Reserved names (admin, founder, etc.)
  uint64 min_name_length = 2;                        // Minimum characters (default: 3)
  uint64 max_name_length = 3;                        // Maximum characters (default: 30)
  uint64 max_names_per_address = 4;                  // Names per owner limit (default: 5)
  google.protobuf.Duration expiration_duration = 5;  // Inactivity timeout (default: 1 year)
  cosmos.base.v1beta1.Coin registration_fee = 6;     // Fee to register (default: 10 SPARK)
  string dispute_stake_dream = 7;                    // DREAM staked by claimant (cosmos.Int, default: 50)
  uint64 dispute_timeout_blocks = 8;                 // Blocks before uncontested dispute auto-resolves (default: 100800 ~7 days)
  string contest_stake_dream = 9;                    // DREAM staked by owner when contesting (cosmos.Int, default: 100)
}
```

### 3.7. NameOperationalParams

Subset of `Params` updateable by an executed Commons Council or Commons Operations Committee proposal without a full governance proposal. Governance-only fields (`blocked_names`, `min_name_length`, `max_name_length`, `max_names_per_address`) are excluded.

The committee path is held inside compiled bounds (`x/name/types/params.go`); x/gov's `MsgUpdateParams` is not:

| Field | Bound |
|---|---|
| `expiration_duration` | 180 days to 10 years |
| `dispute_timeout_blocks` | 43,200 to 864,000 blocks (about 3 to 60 days at 6 s) |
| `dispute_stake_dream` | at least 1 DREAM |
| `contest_stake_dream` | 1 to 1,000 DREAM |
| `registration_fee` | at most 1,000 SPARK |

Without them one committee member could set a one-second expiry (every name scavengeable) or a one-block dispute timeout (any name auto-transferred to a sock's dispute).

```protobuf
message NameOperationalParams {
  google.protobuf.Duration expiration_duration = 1;
  cosmos.base.v1beta1.Coin registration_fee = 2;
  string dispute_stake_dream = 3;      // cosmos.Int
  uint64 dispute_timeout_blocks = 4;
  string contest_stake_dream = 5;      // cosmos.Int
}
```

---

## 4. Storage Schema

Using Cosmos SDK collections framework:

| Collection | Key | Value | Purpose |
|------------|-----|-------|---------|
| `Names` | name (string) | NameRecord | Primary lookup: name → owner + data + target |
| `Owners` | address (string) | OwnerInfo | Reverse lookup + activity tracking |
| `Disputes` | name (string) | Dispute | Active dispute tracking |
| `OwnerNames` | (address, name) pair | - | Secondary index for "names by owner" queries |
| `AcceptedTargets` | (target_address, name) pair | - | Secondary index for "names where this address is the accepted target" |
| `DisputeStakes` | challenge_id (string) | DisputeStake | Claimant DREAM stake tracking |
| `ContestStakes` | challenge_id (string) | ContestStake | Owner contest DREAM stake tracking |
| `TargetNames` | (target_address, name) pair | - | Every name whose resolver target is set (accepted or not); maintained by `SetName`, read by the migration hook |
| `PendingDisputes` | (filed_at_height, name) pair | - | Active uncontested disputes not `awaiting_review`; maintained by `SetDispute` (genesis import rebuilds it the same way), walked by the BeginBlocker |
| `ReviewDisputes` | (filed_at_height, name) pair | - | Active disputes waiting for a council decision: contested ones and uncontested ones `awaiting_review`; maintained by `SetDispute`, walked by the BeginBlocker for the review window (§7.4) |
| `ClaimantDisputes` | (claimant, name) pair | - | Active disputes by claimant; maintained by `SetDispute`, read by the zeroing hook (§7.8) |

---

## 5. Messages

### 5.1. RegisterName

Register a new name or scavenge an expired name.

```protobuf
message MsgRegisterName {
  string authority = 1;  // Must be an active x/rep member
  string name = 2;       // Name to register
  string data = 3;       // Optional metadata
}
```

**Validation:**
- Name format: lowercase alphanumeric, hyphens, and underscores (`^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?$`). Underscores are permitted anywhere (including leading/trailing) to mirror X / Twitter handle conventions. Hyphens remain restricted to the interior — leading/trailing hyphens are rejected to avoid DNS-like ambiguity and URL parsing edge cases.
- Length: `min_name_length` ≤ len ≤ `max_name_length`
- Not in `blocked_names` list (compared case-insensitively)
- `data` at most 2,048 bytes (also on `MsgUpdateName`)
- Registrant is an active x/rep member (`MEMBER_STATUS_ACTIVE`)

**Logic:**
1. Validate name format and length
2. Check `x/rep` active membership (`IsActiveMember`)
3. Deduct `registration_fee` from registrant and burn it (the x/name module account holds only the Burner permission; like every other creation fee, the fee leaves supply)
4. If name exists:
   - If owner active → reject with `ErrNameTaken`
   - If owner expired and the name has an active dispute → reject with `ErrNameTaken` (the dispute would otherwise resolve against the scavenger, who never had a contest window); the name becomes scavengeable once the dispute resolves
   - If owner expired → scavenge (transfer ownership): remove the old owner's index entry and primary, and end any resolver-target relationship — remove `(target, name)` from `AcceptedTargets` and clear the old target's primary if it is this name. The new record carries no target.
5. Enforce `max_names_per_address` limit
6. Store NameRecord, update OwnerInfo
7. Auto-set as primary if first name for owner
8. Emit `name_registered` or `name_scavenged` event

### 5.2. SetPrimary

Set the primary name for reverse resolution. The signer must either own the
name or be its accepted resolver target — see §7.6 for the rationale.

```protobuf
message MsgSetPrimary {
  string authority = 1;  // Owner OR accepted target
  string name = 2;       // Name to set as primary
}
```

**Logic:**
1. Verify sender is the owner OR the accepted target (`target == authority && target_accepted`)
2. If sender is the target but `target_accepted == false`, return `ErrTargetNotAccepted`
3. Update `OwnerInfo.PrimaryName`

### 5.3. UpdateName

Update metadata for an owned name.

```protobuf
message MsgUpdateName {
  string creator = 1;  // Must own the name
  string name = 2;     // Name to update
  string data = 3;     // New metadata
}
```

**Logic:**
1. Verify sender owns the name
2. Update `NameRecord.Data`
3. Emit `name_updated` event

### 5.4. FileDispute

Challenge name ownership with DREAM staking (any address can file).

```protobuf
message MsgFileDispute {
  string authority = 1;  // Claimant address
  string name = 2;       // Name being disputed
  string reason = 3;     // Why the claimant believes they should own this name
}
```

**Logic:**
1. Verify name exists and has an owner
2. Check no active dispute already exists for this name
3. Lock claimant's DREAM stake (`dispute_stake_dream` from params) via `dreamOps.Lock()`
4. Create Dispute record with `filed_at` block height, `active = true`
5. Store DisputeStake record with challenge ID `"name_dispute:<name>:<block>"`
6. Emit `name_dispute_filed` event

### 5.5. ContestDispute

Allows the current name owner to contest a filed dispute. A contested dispute is never auto-*upheld*: it waits for `MsgResolveDispute` until the review window closes (`filed_at + 2 * dispute_timeout_blocks`), after which it is dismissed in the owner's favour (§7.4). Contesting is therefore a way to put the owner's own stake behind the name, not a prerequisite for keeping it: an active owner who does not contest sees an undecided dispute dismissed on the same schedule.

```protobuf
message MsgContestDispute {
  string authority = 1;  // Current owner address
  string name = 2;       // Name with active dispute
  string reason = 3;     // Why the dispute is invalid
}
```

**Logic:**
1. Verify active dispute exists for the name
2. Verify dispute has not already been contested (`contest_challenge_id` must be empty)
3. Verify sender is the current name owner
4. Verify contest period hasn't expired (current block <= `filed_at + dispute_timeout_blocks`)
5. Lock owner's DREAM stake (`contest_stake_dream` from params) via `dreamOps.Lock()`
6. Generate contest challenge ID `"name_contest:<name>:<block>"` and update dispute record (`contest_challenge_id`, `contested_at`)
7. Store ContestStake record
8. Emit `name_dispute_contested` event

### 5.6. ResolveDispute

Resolves a dispute by a governance or council decision. No x/rep jury is involved; the deciding bodies are listed under Authorization.

```protobuf
message MsgResolveDispute {
  string authority = 1;       // Must be governance authority, Council policy, or Operations Committee policy
  string name = 2;            // Disputed name
  string new_owner = 3;       // Only used if transfer_approved
  bool transfer_approved = 4; // true = name transfers to claimant, false = dismiss dispute
}
```

**Authorization:** `IsCouncilOrCommitteePolicy(addr, "commons", "operations")` — the governance authority, the Commons Council policy address, or the Commons Operations Committee policy address, resolved by x/commons from the real committee record. A group a council registered under some other name (for example "Operations Committee") is not accepted, and a single committee member's signature never is.

**Logic:**
1. Normalize `name` (lowercase, trimmed) and verify the sender is authorized
2. Verify active dispute exists
3. `new_owner` must be empty or the claimant (a resolution transfers to the claimant or nowhere)
4. An uncontested dispute can be upheld only after the owner's contest window (`filed_at + dispute_timeout_blocks`) has closed
5. Resolve based on whether the dispute was contested:
   - **Contested path** (`contest_challenge_id` is set; a missing ContestStake row is an explicit error):
     - If `transfer_approved`: the claimant must still be an active x/rep member below `max_names_per_address` (else refused; dismiss instead); transfer name to claimant, unlock claimant stake, burn owner's contest stake
     - If dismissed: name stays, unlock owner's contest stake, burn claimant stake, `contest_succeeded = true`
     - Clean up ContestStake record
   - **Uncontested path** (`contest_challenge_id` is empty):
     - If `transfer_approved` and the claimant is still eligible: transfer name to claimant, unlock claimant stake
     - If `transfer_approved` and the claimant is no longer eligible: void the dispute, unlock the claimant stake, no transfer
     - If dismissed: name stays, burn claimant stake
6. Clean up DisputeStake record
7. Set dispute `active = false`
8. Emit `name_dispute_resolved` event with outcome (`upheld`, `dismissed` or `voided`) and contested flag

### 5.7. SetTarget

Point a name at a resolver target address (or clear an existing target).
Setting always resets `target_accepted` to false; the new target must
re-consent via `MsgAcceptTarget`.

```protobuf
message MsgSetTarget {
  string authority = 1;  // Must own the name
  string name = 2;
  string target = 3;     // Empty clears the target (resolution falls back to owner)
}
```

**Logic:**
1. Verify name exists and `authority` is the owner
2. If `target` is non-empty, validate bech32
3. If a previous target was accepted, remove `(prev_target, name)` from `AcceptedTargets`; if their `OwnerInfo.PrimaryName == name`, clear it (reverse resolution must reflect current consent)
4. Update `NameRecord.Target` and set `target_accepted = false`
5. Refresh owner activity
6. Emit `name_target_set`

### 5.8. AcceptTarget

Consent to being the resolver target of a name. After acceptance, the signer
is eligible to set this name as its primary for reverse resolution.

```protobuf
message MsgAcceptTarget {
  string authority = 1;  // Must equal NameRecord.target
  string name = 2;
}
```

**Logic:**
1. Verify name exists and has a non-empty `target`
2. Verify `authority == target`
3. Idempotent if already accepted
4. Set `target_accepted = true`; insert `(target, name)` into `AcceptedTargets`
5. Emit `name_target_accepted`

### 5.9. TransferName

Owner-to-owner transfer of a name. Used for cooperative handoffs (e.g.,
reserving an agent's name at genesis and transferring it post-launch). The
adversarial path (dispute) is unchanged.

```protobuf
message MsgTransferName {
  string authority = 1;  // Must own the name
  string name = 2;
  string new_owner = 3;  // Must be an active x/rep member
}
```

**Logic:**
1. Verify name exists and `authority` is the owner
2. Reject if `new_owner == authority` (`ErrCannotTransferToSelf`)
2a. Reject if the owner's `OwnerInfo.scavengeable` is set (`ErrNotAuthorized`): a zeroed member's names are released for scavenging (§7.8) and cannot be handed to a chosen successor
3. Reject if the name has an active dispute (`ErrCannotTransferDisputed`) — prevents dumping disputed names on third parties to escape stake-burn
4. Verify `new_owner` is an active x/rep member (`ErrRecipientNotMember`)
5. Enforce `max_names_per_address` against the recipient (`ErrTooManyNames`)
6. Move primary record (`Owner` field), swap secondary indexes (`OwnerNames`)
7. Existing `target` / `target_accepted` carry over — the new owner can revoke by re-setting target. (Adversarial transfer via dispute resolution clears them; see §7.7.)
8. Clear old owner's `PrimaryName` if it was this name
9. Refresh both parties' activity timestamps
10. Emit `name_transferred`

### 5.10. UpdateParams

Governance parameter update.

```protobuf
message MsgUpdateParams {
  string authority = 1;  // Must be x/gov module account
  Params params = 2;     // New parameters
}
```

### 5.11. UpdateOperationalParams

Operational parameter update by Commons Council Operations Committee (no full governance proposal required).

```protobuf
message MsgUpdateOperationalParams {
  string authority = 1;                          // Commons Council / Operations Committee policy, or governance authority
  NameOperationalParams operational_params = 2;  // Operational parameters to update
}
```

**Logic:**
1. Verify sender is authorized via `IsCouncilOrCommitteePolicy(ctx, addr, "commons", "operations")`: an executed proposal, never an individual committee member
2. Validate the operational params, including the compiled bounds of §3.7
3. Merge with current params (governance-only fields preserved, operational fields overwritten)
4. Validate merged params
5. Store merged params

---

## 6. Queries

| Query | Input | Output | Description |
|-------|-------|--------|-------------|
| `Resolve` | name | NameRecord | Name → full record (owner + data + target + target_accepted). Forward resolution: prefer `target` when set, else `owner`. |
| `ReverseResolve` | address | string | Address → primary name lookup |
| `Names` | address, pagination | []NameRecord | List names owned by address |
| `Targets` | address, pagination | []NameRecord | List names where address is the accepted resolver target |
| `GetDispute` | name | Dispute | Get active dispute for name |
| `ListDispute` | pagination | []Dispute | List all active disputes |
| `GetOwnerInfo` | address | OwnerInfo | OwnerInfo (primary_name, last_active_time) |
| `Params` | - | Params | Get current module parameters |

---

## 7. Business Logic

### 7.1. Active-Membership Gate

Registration and direct transfer both check x/rep active membership. Any
account with `MEMBER_STATUS_ACTIVE` qualifies — including accounts that were
just created by accepting an invitation (`TRUST_LEVEL_NEW`). The earlier
"Commons Council only" gate has been retired; invitation already provides the
staked-DREAM accountability that the council gate was meant to backstop.

```go
func (k Keeper) IsActiveRepMember(ctx context.Context, memberAddr string) (bool, error) {
    addr, err := sdk.AccAddressFromBech32(memberAddr)
    if err != nil {
        return false, err
    }
    return k.repKeeper.IsActiveMember(ctx, addr), nil
}
```

### 7.2. Name Scavenging

Names become available for scavenging when the owner is inactive beyond `expiration_duration`, or when x/rep zeroed the owner (`OwnerInfo.scavengeable`, §7.8):

```go
func (k Keeper) IsOwnerExpired(ctx sdk.Context, ownerAddr sdk.AccAddress) bool {
    info, err := k.Owners.Get(ctx, ownerAddr.String())
    if err == nil && info.Scavengeable {
        return true // zeroed owner: released at once, whatever the clock says
    }
    lastActive := info.LastActiveTime // 0 when there is no record
    // A zero last_active_time counts as expired. It never arises in normal
    // operation: AddNameToOwner seeds it whenever an owner gains a name, so
    // only an inconsistent genesis record has zero, and treating it as
    // active would let such a record squat forever.
    expiryTime := time.Unix(lastActive, 0).Add(params.ExpirationDuration)
    return ctx.BlockTime().After(expiryTime)
}
```

When registering an existing name:
- If owner is expired → name is scavenged (transferred to new registrant)
- If owner is active → registration rejected

### 7.3. Activity Tracking

`last_active_time` is updated on every owner-driven x/name message:
registration (and `ClaimName`), `MsgUpdateName`, `MsgSetPrimary`,
`MsgSetTarget`, `MsgAcceptTarget`, `MsgTransferName`,
`MsgFileDispute` and `MsgContestDispute`. Activity in other modules does not
count: an owner keeps their names by touching x/name at least once per
`expiration_duration`.

This creates a simple inactivity-based expiration without oracles.

### 7.4. BeginBlocker: Auto-Resolution of Expired Disputes

The BeginBlocker walks only the `PendingDisputes` index (active uncontested disputes by filing height, at most 50 per block) and handles those whose `dispute_timeout_blocks` has passed:

**Auto-resolution rules:**
- Only **uncontested** disputes (no `contest_challenge_id`) can be auto-*upheld*
- Contested disputes wait for an explicit decision via `MsgResolveDispute` until the review window below closes
- If the owner is **expired** (no x/name activity within `expiration_duration`): the dispute is **upheld** — the name transfers to the claimant and the claimant's DREAM stake is returned. If the claimant is no longer an active x/rep member or is at `max_names_per_address`, the dispute is voided and the stake returned. Emits `name_dispute_expired_upheld`
- If the owner is still **active**: silence is not consent (an owner may simply lack the contest stake). The dispute is marked `awaiting_review` (so a genesis import does not re-queue it), leaves the auto-resolution queue, stays active, and waits for a Commons Council or Operations Committee decision via `MsgResolveDispute`. Emits `name_dispute_needs_review`. Council review (rather than an automatic transfer) is the decided behaviour for an uncontested dispute against an active owner
- Each resolution runs in a cache context and commits only on success. A failure closes the dispute without a transfer, returns the claimant's stake and emits `name_dispute_auto_resolve_failed`, instead of retrying every block with half-applied writes. If the stake cannot be returned either, the still-locked DREAM is never left unaccounted for: the dispute stays active with its `DisputeStakes` row, leaves the auto-resolution queue and emits `name_dispute_needs_review` (`reason=auto_resolve_failed`); `MsgResolveDispute` then settles it and the stake
- **Review window (NAM-102, NAM-201).** A dispute left to a council decision, whether uncontested and `awaiting_review` or **contested** (it joins `ReviewDisputes` the moment the owner contests), is dismissed once block height > `filed_at + 2 * dispute_timeout_blocks`: exactly a `MsgResolveDispute` dismissal, the name stays with its owner, the claimant's stake is burned and a contesting owner's stake is returned (`contest_succeeded = true`). Emits `name_dispute_resolved` (`outcome=dismissed`, `contested`) and `name_dispute_review_expired`. Without the window an undecided dispute froze the name (no transfer, no KEY migration) for good; with it only for uncontested disputes, contesting turned a 2-window freeze into an indefinite one and the rational owner never contested. The BeginBlocker walks the `ReviewDisputes` index, at most 50 per block, each in a cache context; a failure is logged and the dispute parked for 100 blocks (`ParkedReviewDisputes` / `ParkedReviewDisputeAt`, keyed by the `ReviewDisputes` key, not exported), then retried. The walk reads past parked disputes (at most 500 entries per block), so disputes whose dismissal keeps failing cannot fill every block's batch and freeze the overdue disputes behind them; expired parks are pruned at the start of the pass
- Errors never halt the chain

```go
func (k Keeper) BeginBlocker(ctx context.Context) error {
    if err := k.processExpiredDisputes(ctx); err != nil {
        return err
    }
    return k.processUnreviewedDisputes(ctx)
}
```

### 7.5. Dispute Resolution Flow

Two resolution paths exist:

**Path 1: Uncontested (owner does not respond)**
1. Claimant files dispute → DREAM locked
2. `dispute_timeout_blocks` pass with no contest
3. Owner expired: BeginBlocker auto-resolves (name transfers, claimant stake returned). Owner still active: the Commons Council or Operations Committee decides with `MsgResolveDispute` after the window; undecided after one more `dispute_timeout_blocks`, the dispute is dismissed

**Path 2: Contested (owner responds)**
1. Claimant files dispute → claimant DREAM locked
2. Owner contests within timeout → owner DREAM locked
3. x/gov, the Commons Council or its Operations Committee decides via `MsgResolveDispute` before `filed_at + 2 * dispute_timeout_blocks`; undecided by then, the dispute is dismissed (owner keeps the name and the contest stake, claimant's stake burned)
4. Winner's stake returned, loser's stake burned

**Zeroed owner (either path):** the x/rep zeroing hook decides the dispute at once (§7.8).

### 7.6. Forward vs. Reverse Resolution (Hijacking Prevention)

Forward resolution (`name → address`) is a claim about the *name*. The owner
controls the name, so it is fine for them to point `target` wherever they
want — anyone querying `Resolve("alice")` knows they are looking up a name,
and the answer is whatever its owner says.

Reverse resolution (`address → name`) is a claim about the *address*. It
controls how that address gets *displayed* to other people. Letting one
address dictate another address's apparent identity unilaterally would
enable a hijacking attack:

> Mallory registers `"vitalik"` (assuming it is not blocked), sets
> `target = bob.address`. Without acceptance, any UI doing reverse
> resolution on bob's address would display `"vitalik"`.

To block this, reverse resolution requires the target's explicit consent:
- `MsgSetTarget` (owner-signed) sets the forward pointer but always leaves
  `target_accepted = false`.
- `MsgAcceptTarget` (target-signed) flips `target_accepted` to `true` and
  inserts `(target, name)` into `AcceptedTargets`.
- `MsgSetPrimary` accepts either the owner or the *accepted* target — never
  an unaccepted one.
- Any change to `target` (including clearing it), adversarial transfer
  (dispute resolution) and scavenging revoke acceptance and clear the
  previous target's primary if it pointed at this name.
- `ReverseResolve` verifies the forward mapping before answering: the
  primary name must still be owned by the address, or target it with
  `target_accepted = true`; otherwise it returns NotFound.

The result: forward pointers are unilateral; reverse identity always
requires the target's signed opt-in.

### 7.7. Adversarial vs. Cooperative Transfer

Two transfer paths exist with different policies:

| Path | Trigger | Target / acceptance | Primary cleanup |
|------|---------|---------------------|-----------------|
| Cooperative (`MsgTransferName`) | Current owner signs; recipient must be active x/rep member; rejected if name has active dispute | Carry over (new owner can revoke via `MsgSetTarget`) | Old owner's primary cleared if it was this name |
| Adversarial (dispute resolution) | Council / Operations Committee / governance / claimant-as-victor | Cleared (target & acceptance reset, prior target's primary cleared) | Old owner's primary cleared if it was this name |

Adversarial transfer wipes target/acceptance because the prior target's
consent was tied to the prior owner's identity. The new owner must
re-establish any resolver pointer.

---

### 7.8. Zeroed Parties (NAM-101, NAM-202)

x/rep's `ZeroMember` burns a member's whole DREAM balance, locks included, so a dispute or contest stake the member held has no DREAM behind it. A zeroing punishes the position, not the person, and a name is a position: the member restarts under a new address, and their names are released rather than squatting until the one-year clock. x/name registers a `MemberZeroingHook` (wired in `app.go`) that runs over every address the member held:

- **Disputes the member filed** (found through `ClaimantDisputes`) are closed: the stake record goes, a contesting owner's stake is unlocked (`contest_succeeded = true`), the name stays with its owner. Emits `name_dispute_resolved` with `outcome=claimant_zeroed`.
- **Disputes against the member's names** are decided at once instead of waiting for the review window (which would default to a dismissal burning an innocent claimant's stake): the dispute is **upheld** when the claimant can still receive the name (active member, under the name cap) — the name transfers, the claimant's stake is returned — and **voided** otherwise (stake returned, name stays and is released like the rest). The zeroed owner's contest stake record goes (its DREAM went with the balance). Emits `name_dispute_resolved` with `outcome=upheld|voided`, `reason=owner_zeroed`.
- **Every `OwnerInfo` the member held is marked `scavengeable`**: `IsOwnerExpired` reports true at once, so any active member can take the names through the normal `MsgRegisterName` scavenge path (`name_scavenged`), and `MsgTransferName` refuses to move them to a chosen successor. Owner activity never clears the mark.

Emits `name_zeroed_stakes_settled` (`disputes_closed`, `disputes_decided`, `owners_released`) when anything was touched.

The records are dropped in the hook rather than tolerated at resolution: after an overturned zeroing gives the member a balance back, a kept record would release an unrelated lock. As a fallback (for example a hook that failed), resolution settles stakes with dreamutil's `UnlockOrGone` / `BurnLockedOrGone` / `SettleStakesOrGone`, which treat a lock x/rep reports as gone as already settled. Before this, every resolution path failed on the zeroed side, the other party's stake stayed locked and the name was frozen for good. Covered by `app/zeroing_cross_module_test.go`.

## 8. Default Parameters

| Parameter | Default | Rationale |
|-----------|---------|-----------|
| `blocked_names` | 100+ reserved | Prevent impersonation (admin, founder, etc.) |
| `min_name_length` | 3 | Prevent single-char squatting |
| `max_name_length` | 30 | Reasonable display length |
| `max_names_per_address` | 5 | Prevent hoarding |
| `expiration_duration` | 1 year | Balance between ownership security and cleanup |
| `registration_fee` | 10 SPARK | Spam prevention |
| `dispute_stake_dream` | 50 DREAM | Skin-in-the-game for challengers (aligned with x/season report stake) |
| `dispute_timeout_blocks` | 100800 (~7 days) | Time for owner to contest before auto-resolution (aligned with x/season appeal period) |
| `contest_stake_dream` | 100 DREAM | Higher stake for owner to show conviction (aligned with x/season appeal stake) |

---

## 9. Error Codes

| Error | Code | Description |
|-------|------|-------------|
| `ErrInvalidSigner` | 1100 | Non-governance signer for UpdateParams |
| `ErrNameTaken` | 1101 | Name already registered with active owner |
| `ErrNameNotFound` | 1102 | Name doesn't exist |
| `ErrInvalidName` | 1103 | Failed format validation |
| `ErrNameReserved` | 1104 | Name in blocked list |
| `ErrTooManyNames` | 1105 | Owner hit max names limit |
| `ErrDisputeNotFound` | 1106 | No active dispute for name |
| `ErrDisputeAlreadyExists` | 1107 | Active dispute already exists for this name |
| `ErrDisputeNotActive` | 1108 | Dispute is not active |
| `ErrNotNameOwner` | 1109 | Sender is not the name owner |
| `ErrContestAlreadyFiled` | 1110 | Dispute has already been contested |
| `ErrContestPeriodExpired` | 1111 | Contest period has expired |
| `ErrDREAMOperationFailed` | 1112 | DREAM token operation failed (lock/unlock/burn) |
| `ErrNotAuthorized` | 1113 | Sender not authorized for this action |
| `ErrCannotDisputeOwnName` | 1114 | Cannot file a dispute against your own name |
| (retired) | 1115 | Was `ErrInvalidDisplayName`; not reused |
| `ErrTargetNotSet` | 1116 | Name has no resolver target set |
| `ErrNotTarget` | 1117 | Sender is not the current target of this name |
| `ErrTargetNotAccepted` | 1118 | Target has not accepted this name |
| `ErrCannotTransferDisputed` | 1119 | Cannot transfer a name with an active dispute |
| `ErrRecipientNotMember` | 1120 | Recipient is not an active x/rep member |
| `ErrCannotTransferToSelf` | 1121 | Cannot transfer name to current owner |

---

## 10. Events

| Event | Attributes | Trigger |
|-------|------------|---------|
| `name_registered` | name, owner | New name registration |
| `name_scavenged` | name, old_owner, new_owner | Expired name transferred |
| `name_updated` | name, owner, new_data | Metadata changed |
| `name_dispute_filed` | name, claimant, stake_amount, reason, filed_at | New dispute created with DREAM stake |
| `name_dispute_contested` | name, owner, contest_stake, contest_challenge_id, reason, contested_at | Owner contests a dispute |
| `name_dispute_resolved` | name, claimant, outcome (upheld/dismissed/voided/claimant_zeroed), contested, [reason=owner_zeroed] | Dispute resolved by authority, BeginBlocker or the zeroing hook |
| `name_dispute_review_expired` | name, claimant, contested | A dispute left to a council decision (contested, or uncontested awaiting review) past the review window was dismissed |
| `name_zeroed_stakes_settled` | member, disputes_closed, disputes_decided, owners_released | x/rep zeroed a member holding names, dispute or contest stakes |
| `name_dispute_expired_upheld` | name, claimant, expired_at_block | Uncontested dispute against an expired owner auto-resolved by BeginBlocker |
| `name_dispute_needs_review` | name, claimant, owner (or reason, error, unlock_error) | Uncontested dispute against an active owner, or a failed auto-resolution whose stake could not be returned, left for a council decision |
| `name_dispute_auto_resolve_failed` | name, claimant, error | Auto-resolution failed; dispute closed without transfer |
| `name_target_set` | name, owner, target | Resolver target set or cleared by owner |
| `name_target_accepted` | name, target | Target signed `MsgAcceptTarget` for this name |
| `name_transferred` | name, old_owner, new_owner | Cooperative ownership transfer via `MsgTransferName` |

---

## 11. Integration Points

### 11.1. x/rep Integration (Membership Gate)

```go
// Registration / transfer gate: any active x/rep member qualifies.
isMember := k.repKeeper.IsActiveMember(ctx, addr)
```

### 11.2. x/commons Integration

```go
// Check Operations Committee authorization for operational param updates
authorized := k.commonsKeeper.IsCouncilAuthorized(ctx, addr, "commons", "operations")

// Get council policy address for dispute resolution authorization
group, _ := k.commonsKeeper.GetGroup(ctx, "Commons Council")
policyAddr := group.PolicyAddress
```

### 11.2. x/bank Integration

```go
// Collect and burn the registration fee
k.bankKeeper.SendCoinsFromAccountToModule(ctx, registrant, "name", fee)
k.bankKeeper.BurnCoins(ctx, "name", fee)
```

### 11.3. x/rep Integration (DREAM Token Operations)

DREAM operations are performed through the `dreamutil.Ops` abstraction, which delegates to the `RepKeeper` interface:

```go
// Lock DREAM tokens when filing a dispute
k.dreamOps.Lock(ctx, claimantAddr, stakeAmount)

// Lock DREAM tokens when contesting a dispute
k.dreamOps.Lock(ctx, ownerAddr, contestStakeAmount)

// Unlock DREAM tokens for the winning party
k.dreamOps.Unlock(ctx, winnerAddr, stakeAmount)

// Slash the losing party's escrowed stake: x/rep's BurnLockedDREAM releases
// the lock and burns the amount in one call (Burn alone spends only unlocked
// DREAM and is for fees)
k.dreamOps.BurnLocked(ctx, loserAddr, stakeAmount)

// Settle stakes in contested disputes (unlock winner, burn loser)
k.dreamOps.SettleStakes(ctx, winnerAddr, winnerAmount, loserAddr, loserAmount)
```

**RepKeeper interface:**
```go
type RepKeeper interface {
    LockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
    UnlockDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
    BurnDREAM(ctx context.Context, addr sdk.AccAddress, amount math.Int) error
    IsActiveMember(ctx context.Context, addr sdk.AccAddress) bool
}
```

---

## 12. Security Considerations

### 12.1. Membership-Only Registration

Registration is restricted to active x/rep members. The squatting /
impersonation / namespace-pollution properties are upheld by a layered
defense, not by a single council gate:

- **Invitation accountability** — every member traces back to an inviter who
  staked DREAM on their behalf; bad behavior is slashable up the chain.
- **Registration fee** — `registration_fee` (default 10 SPARK, burned) makes
  large-scale squatting expensive.
- **Per-address cap** — `max_names_per_address` (default 5) caps hoarding.
- **Blocked names** — see §12.2.
- **Disputes** — see §12.4.

### 12.2. Blocked Names

A comprehensive list of reserved names prevents:
- `admin`, `administrator`, `root`, `system` - System impersonation
- `founder`, `council`, `committee` - Governance impersonation
- Brand names and trademarks

### 12.3. Identity Hijacking via Resolver Target

ENS-style targets are an attack surface for reverse resolution: an attacker
could register a name and point it at a victim's address, making the victim
appear to be that name in any UI doing reverse resolution. The defense is
asymmetric: forward resolution is unilateral (owner controls), reverse
resolution requires explicit target consent (`MsgAcceptTarget`), and any
change to `target` revokes acceptance. See §7.6 for full rationale.

### 12.4. Dispute Resolution

The dispute mechanism uses DREAM staking with two resolution paths:

**Uncontested path:** If the owner does not contest within `dispute_timeout_blocks`, the BeginBlocker auto-resolves the dispute in favor of an eligible claimant only when the owner is expired (inactive); an active owner's dispute goes to the Commons Council or its Operations Committee, so an owner who cannot afford the contest stake is not dispossessed by silence.

**Contested path:** If the owner contests, both parties have DREAM at stake. A governance or council decision (`MsgResolveDispute`) determines the outcome; no x/rep jury is opened. The loser's DREAM stake is burned; the winner's is returned. A contested dispute the council leaves undecided past `filed_at + 2 * dispute_timeout_blocks` is dismissed in the owner's favour (§7.4), so the freeze a dispute puts on a name (no transfer, no KEY migration) is bounded for every owner, contesting or not.

**Zeroed owner:** a dispute against a name whose owner x/rep zeroed is decided by the zeroing hook (§7.8); the claimant's stake is never burned for a dispute the owner's zeroing made moot.

- Requires 50 DREAM stake to file (skin-in-the-game, not just fees)
- Owner must stake 100 DREAM to contest (higher conviction required)
- Losing party's stake is burned (prevents frivolous challenges and bad-faith contests)
- Resolution authorized for governance or an executed Commons Council / Commons Operations Committee proposal (`IsCouncilOrCommitteePolicy`), never a single member or a group looked up by a free-form name
- The committee cannot shorten the dispute window or make filing free: `dispute_timeout_blocks` and the stakes are held inside compiled bounds (§3.7)
- A dispute transfer re-checks the claimant's active membership and the per-address name cap
- See also docs/x-rep-spec.md (member key migration): an owner with an **active** dispute on one of their names cannot take the KEY migration path until it resolves (a resolved dispute record never blocks). On the RECOVERY and COUNCIL paths the dispute does not veto: it is keyed by name and follows the name to the new owner, since any member can file one and the owner of a lost key could not settle it
- `new_owner` in `MsgResolveDispute` may name the claimant under any of its addresses (`SameMember`), and the name always transfers to the claimant's current (canonical) address
- Direct transfer (`MsgTransferName`) is rejected while a dispute is active so an owner cannot dump a disputed name on a third party

### 12.5. Scavenging Attack Prevention

- Only active x/rep members can register (limits attackers and ties names to invitation-accountable identities)
- 1-year expiration gives owners ample time to renew activity; the committee cannot lower it below 180 days
- A name under an active dispute cannot be scavenged
- A zeroed member's names are scavengeable at once (`OwnerInfo.scavengeable`, §7.8); the zeroing hook settles any dispute on them first
- Scavenging emits events for monitoring

### 12.6. Genesis Handle Squat Protection

Without seeding, founders are vulnerable to handle-snipes during the open
registration window after chain start: any active x/rep member could
register `kingofbitchain` (or any other founder's canonical handle) and
become the address that resolves under that name in mentions/links.
Display names alone do not protect against this: the x/season display name
is not unique, so a squatter can also show "King of Bitchain" on their own
profile.

Mitigation: the x/commons genesis bootstrap pre-claims a list of canonical
handles per founding address (`GenesisHandles` in
`x/commons/keeper/genesis_vals_*.go`), iterating addresses in sorted order
for determinism. The first handle in each address's slice is set as that
address's primary, so reverse resolution returns the correct handle from
block 1. Handles are claimed via `NameKeeper.ClaimName`, which bypasses the
fee and membership gate (the founder is being seeded, not registering on
their own behalf) but still enforces format rules, blocked names, and the
per-address cap.

x/season also claims names through `ClaimName`, for guild names: it burns
DREAM on its side (`guild_creation_cost`) instead of charging the SPARK
`registration_fee`. Those names count toward `max_names_per_address`,
so a member's guild names compete with their own handles. (x/season once
claimed a second kind, the season username, now retired: a member's handle
is their primary name here, which x/season reads through `PrimaryNameOf`
for its `Query/Profile`. Names claimed as usernames remain ordinary names
of their members, with `data` = `username`.)
When x/season no longer needs a guild name (guild dissolution) it
calls `ReleaseName(name, owner)`, which deletes the record together with its
`OwnerNames`, `TargetNames` and `AcceptedTargets` entries and any primary-name
pointer to it, so the name is claimable again. A name the owner no longer
holds (transferred, scavenged, lost in a dispute) is left untouched. Dropping
only the owner index entry would leave a record with no index entry, which
the `owner-index` invariant flags and a genesis import silently re-indexes.

### 12.7. Invariants

`x/name/keeper/invariants.go` (run by app's `TestInvariants`; x/crisis is
not wired): `OwnerNames` matches every record's owner and nothing else;
`AcceptedTargets` matches exactly the records with `target_accepted`; every
active dispute has its claimant stake, and every active contested dispute its
contest stake. Genesis `Validate` also refuses an active contested dispute
without its contest stake row.

### 12.8. Known gaps

- An `OwnerInfo` without a primary name (an activity timestamp left behind)
  does not make an address count as used for a member key migration target.
- `MsgTransferName` carries the accepted target over to the new owner (§7.7).

---

## 13. Future Considerations

1. **Subdomain Support**: Hierarchical names (e.g., `project.alice`)
2. **Name Auctions**: Auction mechanism for premium names
3. **Trust-level gating**: Optionally tighten registration to a higher trust level (e.g., `PROVISIONAL+`) if name-spam becomes a problem in practice
4. **ENS Compatibility**: Cross-chain name resolution and federation bridges

---

## 14. File References

- Proto definitions: `proto/sparkdream/name/v1/*.proto`
- Keeper logic: `x/name/keeper/`
- Types and errors: `x/name/types/`
- Module setup: `x/name/module/`
- Integration tests: `test/name/`
