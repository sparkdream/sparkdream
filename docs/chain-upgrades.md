# Chain upgrades

How a release that changes the state machine reaches a running chain without
a reset. The machinery is wired (handler registration, store loader, the
Technical Council's `MsgForceUpgrade`). `upgrades.All` holds five entries.

The fifth, `session-inscribe`, is listed for the next release and no network
has applied it yet. It carries **x/session v4**: `MsgInscribe` joins the
session ceiling and the active list (`ArtifactInscribeMsgTypes`), which only
an upgrade can do. The message carries the whole image, more than a hardware
wallet can sign, so such a member inscribes through a session key. With the
same release x/artifact debits the burned fee from the key's SPARK budget
(x-artifact-spec.md §7.13); that part has no stored state. After the upgrade,
check `sparkdreamd q session params` lists
`/sparkdream.artifact.v1.MsgInscribe` in both lists, and inscribe one small
image through a session key as the smoke test.

The same entry carries **x/rep v4**: an invitation now creates its invitee's
account, and the fee of a new invitee's acceptance is waived (x-rep-spec.md
"Accepting without funds"). The migration creates the missing accounts of
the invitees of invitations still pending. After the upgrade, check that
`sparkdreamd q auth account <invitee>` answers for an address invited before
it, and have a never-funded address accept an invitation with no fee.

The fourth, `artifact-inscriptions`, shipped with v1.1.4 and was applied by
the devnet at block 585,900 and by the testnet at block 451,300. It carries **x/artifact v2**, for inscriptions and the end of artifact
moderation
([x-artifact-spec.md](x-artifact-spec.md) §3.17, §5.14, §7.28): x/artifact
stores PNG and JPEG files on chain (`MsgInscribe`) as immutable records that
classes, tokens and editions name with the uri `inscription:<id>`. The
inscription stores are new prefixes in the artifact store and start empty.
The migration sets the five inscription params (`inscription_min_trust_level`,
`max_inscription_bytes`, `max_inscriptions_per_day`,
`inscription_fee_per_byte`, `inscriptions_enabled`) to the build's defaults:
they are new, so they decode as zero on a running network, where the zero
size cap and fee would fail validation and block every later params update.
Every other artifact param keeps the value the network holds. After the
upgrade, check `sparkdreamd q artifact params` shows the five values, and
inscribe one small image as the smoke test.

The same entry takes moderation out of x/artifact
([x-artifact-spec.md](x-artifact-spec.md) §7.11): nothing on chain hides,
withholds or deletes a class, a token, an edition or an inscription.
`MsgHideContent`, `MsgUnhideContent` and `MsgAppealHide` have no handler any
more; their types stay registered, so a transaction in block history that
carries one still decodes. The x/artifact v2 migration gives a sentinel back
the DREAM reserved on a hide that is still open and deletes every hide
record, index and queue. A class, token or edition that was hidden shows
again; metadata that a standing hide had erased stays erased, and a listing
or auction a hide cancelled stays cancelled. The four sentinel hide params
are gone. **x/commons v7** takes the two hide messages out of every stored
allowlist and gives every council and standing committee the messages to own
an artifact class and inscribe an image (x-artifact-spec.md §7.14). An x/rep appeal of an artifact hide that is still open is closed
by the artifact migration as OVERTURNED, with the appellant's whole bond
refunded: the hide it contested is gone. After the upgrade, check that
`sparkdreamd q artifact params` no longer lists `hide_expiry_blocks` and that
a token hidden before the upgrade is returned by `q artifact token`. Node
operators who must not serve a given inscribed file set
`inscription-takedown-file` in `app.toml` (x-artifact-spec.md §7.28); that
filters the body query only, so such a node also keeps its CometBFT RPC
private or filtered.

The third, `scanner-session-profile`, shipped with v1.1.3 and was applied by
the devnet at block 508,000 and by the testnet at block 407,100. Its
x/session change has no migration: x/session lets a session
key that names only an approved storage scanner's `MsgFlagRemoved` and
`MsgSubmitCheckpoint` live up to `narrow_session_max_expiration`, 30 days,
instead of 7 (the second `NarrowSessionProfiles` entry). A node on the old
binary would refuse such a grant, so it ships with the upgrade.

The same entry carries the x/gov tally records
([x-commons-spec.md](x-commons-spec.md) §3.8b), also without a migration:
from the upgrade height on, the tally that ends an x/gov proposal's voting
period writes a `GovTallyRecord` to a new prefix in the commons store.
Proposals tallied before the upgrade have no record.

It also carries the frozen results of x/commons group proposals
([x-commons-spec.md](x-commons-spec.md) §3.5), again without a migration: a
proposal that leaves `SUBMITTED` after the upgrade stores the vote as it was
counted in a new `result` field, and the proposal queries report it. A
proposal that closed earlier has no `result` and its tally is still recounted
against the group's current members.

Its main migration is **x/season v3**, for nominations as one member, one
voice ([x-season-spec.md](x-season-spec.md), "Retroactive Public Goods
Funding"). `MsgNominate` now opens a nomination or adds the signer's support
to the one the content already has, `MsgStakeNomination` and
`MsgUnstakeNomination` are gone, and the reward goes to the content's author.
The migration:

- unlocks every DREAM stake on a nomination back to its staker and removes
  its record (a stake whose lock is already gone, because the staker was
  zeroed, is dropped). A stake that cannot be returned for any other reason
  does not stop the upgrade: its record is kept and
  `nomination_stake_return_failed` is emitted, so look for that event after
  the upgrade;
- rebuilds the nomination indexes around support records, giving each
  nomination of the current season its nominator's support where the
  nominator is still an active member and the support rules allow it;
- sets `retro_reward_min_supporters` and `xp_nomination`, new params that
  decode as zero, and moves `nomination_min_trust_level` from ESTABLISHED to
  PROVISIONAL where the network still holds the old default.

The four stake params (`retro_reward_min_conviction`,
`nomination_conviction_half_life_epochs`, `nomination_stake_min_trust_level`,
`nomination_min_stake`) are removed from `Params` and
`SeasonOperationalParams` with their tags reserved, so a governance or
Operations Committee proposal written before the upgrade that still names
them is refused after it. A nomination awarded before the upgrade whose
payout is still being retried is paid to its nominator, as it was awarded.

**Apply it outside a nomination window where possible.** Only the nominator's
support is carried over; the members who had staked on a nomination get their
DREAM back but are not recorded as supporters. Inside a window they can
nominate the content again to add their voice. After a window has closed
nobody can, so a nomination that had many stakers but fewer than
`retro_reward_min_supporters` supporters after the upgrade is not rewarded
that season. Nothing in the code enforces the timing.

One event changes shape: `season_zeroed_stakes_dropped`, emitted when a
zeroed member's records are removed, no longer carries `stakes_dropped` (the
nomination stakes dropped). It carries `nomination_support_dropped` (the
member's support records removed) beside the unchanged display-name
attributes. An indexer reading the old attribute needs the new name.

The entry also carries **x/rep v3**, which makes the rep epoch cheap to read.
The current epoch is `height / epoch_blocks`, and rep read its whole params
(several KB) for that one field, from inside other modules' transactions
(`GetMember`, the alias lookups, every per-epoch counter). Rep now keeps a
copy of `epoch_blocks` beside its params, written with every params write,
and reads the epoch from it; the migration writes the copy by rewriting the
params. Until then the epoch is read from the params as before, so the
result is the same and only the gas differs. The copy is not exported in
genesis (import rebuilds it) and the `epoch-blocks-copy` invariant checks it
against the params. The same release stops several rep paths from reading
the params twice and reads a member's earlier addresses' epoch only for a
member who migrated keys, all without stored state.

x/rep v3 also changes projects ([x-rep-spec.md](x-rep-spec.md), "Project
Messages"):

- **Categories are names.** The migration sets the new governance-only param
  `project_categories` to the default list, gives every stored project its
  `category_name` from the enum value it was written with, and rewrites
  stored council names to the short form (`commons`, `technical`,
  `ecosystem`). A stored council that names no council is left as written.
  Clients send and read `category_name` in place of `category`.
- **Admins, offers and project updates** need no migration: the new fields
  start empty on stored records. `MsgAssignInitiative` for another member is
  now an offer (`offered = true`) the member takes up themself, so a client
  or script that assigned work to someone else must have that member send
  the message too. `Initiative.apprentice`, which no message ever set, is
  reserved. `VerificationPolicy.requires_creator_approval`, which no review
  could meet, is no longer read and is refused on a new policy.

**x/commons v6** puts project management on the three councils as well as
their Operations Committees. A council gets `MsgCancelProject` and
`MsgCompleteProject`, which its committee already held, and all six bodies
get `MsgSetProjectAdmins`. x/rep accepts that last one from a body's policy
only for an `ACTIVE` project whose creator is no longer an active member. A
body that does not exist on the network is skipped, and an entry a body was
already granted by proposal is not added twice.

The same migration removes two permission entries that date from the first
bootstrap and that their holders cannot use: `MsgVoteProposal` from the
Technical Operations Committee (its policy is a member of no group) and
`MsgUpdateGroupConfig` from the Ecosystem Operations Committee (it is the
parent of no group). Nothing a committee can do today changes. If a network
has since given one of these committees a seat in a group or a child group,
governance has to grant the entry again after the upgrade.

**x/forum v3** also removes deleted thread roots that a reversed move had
put back in the pinned index (`PruneStalePinnedRoots`); the fix that stops
new ones ships with it.

The second, `forum-category-index`, shipped with v1.1.2 and was applied by
the testnet at block 313,760. It carries x/forum
v2: a reversed thread move no longer puts a root that was deleted while the
move appeal was open back into
the per-category root index, and the migration removes the entries that
left behind (a deleted thread that kept counting toward its category). It
also carries x/commons v5, which gives the Technical and Ecosystem
Operations Committees x/service's `MsgResolveReport` and
`MsgResolveReportByJury`, and their councils the second, so that each can be
the controller of service operators (the Technical one is the chain
archivers'); a network that granted them by an x/gov proposal first keeps
its entries. With it, x/service asks an operator's own controller about a
jury's verdict instead of the Commons Operations Committee, a change with no
stored state. The same migration gives the Technical Operations Committee
the operator side of x/storage (approve, remove, void a completion) and the
storage price message, which it takes off the Commons Operations Committee's
list: x/storage accepts a price change from the Technical committee with
this release. No store is added. The release needs this upgrade because the fix changes what
the chain writes: a node on the new binary would otherwise diverge from one
on the old binary the first time such a move is reversed.

The same entry carries SPARK pay ([x-rep-spec.md](x-rep-spec.md), "SPARK
Pay"). The x/rep v2 migration sets the per-tier `max_spark` caps and
`min_initiative_sponsorship`, which decode as unset on a running network
(unset, no initiative could carry treasury SPARK and nobody could sponsor
one), and sets `approved_spark` to zero on every stored project: before this
release the figure was only recorded and no SPARK was escrowed for it. The
x/commons v5 migration gives the six bodies with a treasury x/rep's
`MsgSponsorInitiative` and `MsgReclaimSponsorship`, and the three councils
`MsgApproveProjectBudget`, which their Operations Committees always held.
The release adds two rep escrow sub-addresses (bank balances, no store) and
one collection in the existing rep store (`InitiativeSponsorship`). It also
makes x/forum's genesis import rebuild the locked-threads index for locked
roots that were later deleted, as the live chain keeps them; that changes
only what an import writes, not a running chain's state.

On the testnet only, the same two migrations lengthen the season from 7.5
days to five weeks (`reptypes.SeasonRescale`, built in under the `testnet`
tag; a no-op on every other build). x/season's and x/rep's
`season_duration_epochs` go from 75 to 350 epochs, and with them
`invitation_accountability_epochs` (75 to 350), `trusted_min_seasons` (2 to
1) and `reputation_decay_rate` (0.5% to 0.2% per epoch). Each value is
replaced only while the network still holds the old one, so anything
governance changed first is kept. The season in progress keeps its end
block; the next season is the first long one. Until that rollover x/rep
sizes the staking pool's per-epoch slice against 350 epochs, so the current
season distributes less of its pool than it would have (nothing is minted in
excess, and the pool is re-initialized at the rollover). The testnet binary
also compiles a wider alias dedup horizon (450 epochs instead of 240), which
x/season's params validation needs for a season that can run 409 epochs.

One more change of the entry has no migration: x/session lets a session key
that names only the storage operator worker's five messages live up to
`narrow_session_max_expiration`, 30 days, instead of 7
([x-session-spec.md](x-session-spec.md) §8.3, `NarrowSessionProfiles`). A
node on the old binary would refuse such a grant, so it ships with the
upgrade.

The same `forum-category-index` entry also carries the pre-upgrade
economic and governance hardening suite across eight modules:

- **x/rep v2** sets the six new gov-only params (`spark_conviction_weight = 10`,
  `max_session_spark_reward = 200 SPARK`, `max_session_stake_amount = 500 DREAM`,
  `max_treasury_sponsorship_slots = 10`, `established_min_reviewed_initiatives = 2`,
  `post_completion_audit_bps = 1000` — with test-only zero defaults under
  `-tags testparams`), backfills the `ChallengesByInitiative` index for existing
  challenges, enforces mandatory review on SPARK-bearing initiatives, adds
  non-delegable `MsgReserveInitiativeSpark`, enforces parent/child group
  sponsorship exclusion and assignee-on-`SparkFunder` self-assignment checks,
  caps review-fee spend at 1× initiative budget (and one payout per canonical
  reviewer), applies staked decay on bounty reclaims, schedules random
  post-completion `INTERIM_TYPE_AUDIT` checks, supports zero-stake anonymous
  whistleblower challenges scoped per review round, and settles held invitation
  stakes past a closed accountability window as `LAPSED`.
- **x/session** adds Layer 3 per-session spending ceilings
  (`max_spark_per_exec`, `max_spark_total`, `max_dream_per_exec`,
  `max_dream_total`) on `SessionKeyPayload` backed by a stored-only
  `SessionBudgetUsage` collection (`grant_id → SessionBudgetUsageEntry`,
  deleted with the grant, carried across a granter's key migration; the
  per-exec ceilings bound one whole `MsgExecSession`), and adds `/sparkdream.rep.v1.MsgReserveInitiativeSpark`
  to `ForbiddenAllowlistMsgs`. No migration is required because existing grants
  decode with zero ceilings (protocol ceilings still apply) and empty usage.
- **x/season v2** removes `epoch_blocks` and `season_duration_epochs` from
  `SeasonOperationalParams` (gov-only timing with compiled floors
  `MinEpochBlocks = 300` and `MinSeasonDurationEpochs = 10`), sets
  `retro_reward_min_stakers_for_full_floor = 10` (`0` under `testparams`; counts
  stakers who are neither nominator nor author of a qualifying nomination), and
  applies staked decay on `MsgUnstakeNomination`.
- **x/forum v2** sets the three curation anti-farming params
  (`curation_reciprocal_cooldown_epochs = 7`, `max_rewarded_curations_per_epoch = 5`,
  `max_rewarded_curations_per_season = 100`) and adds `CurationPairCooldown`
  (symmetric canonical `(min(A,B), max(A,B))` keyed by x/rep epoch) and
  `CurationSeasonCount`, both read across each member's recent addresses so a
  key migration resets neither.
- **x/federation v2** sets `max_verifications_per_source_per_epoch = 1` (`0`
  under `testparams`), buckets per-source counts by x/rep's verifier reward
  epoch (pruned in EndBlocker), and refuses a verification by the submitting
  operator's inviter or invitee (`ErrVerifierNotIndependent`).
- **x/commons v5** backfills the `GroupsByParent` derived index (making
  `IsGroupOrRelatedMember` fail-closed and O(children)), enforces project
  creator vote recusal on `MsgApproveProjectBudget`, and tags Confidence Vote
  markets with `target_group_policy`, those open at the upgrade included.
- **x/futarchy v2** (v1→v2) settles `RESOLVED_INVALID` markets at the
  time-weighted price instead of the final pool price (no state change:
  already-resolved markets keep their stored price), caps
  `min_resolution_volume` at 100,000 SPARK, sets `min_resolution_volume = 100 SPARK` and
  `twap_warmup_bps = 1000` (`0` under `testparams`), snapshots
  `twap_start_height` and `min_resolution_volume` on every new market at
  creation (exempting pre-upgrade markets during migration), tracks
  `Market.total_volume`, and rejects target-council self-trading on Confidence
  Vote markets (`ErrCouncilMemberCannotTrade`).
- **x/shield v2** (v1→v2) activates `/sparkdream.rep.v1.MsgCreateChallenge`
  (`TRUST_TREE`, `min_trust_level = 2`, domain `41`, `EPOCH` scope, `EITHER`
  batch mode) for anonymous whistleblower challenges and injects
  `ContextKeyShieldExec` into inner execution contexts.

The first, `storage-pinned-index-rep-sessions`, was applied by the testnet at
block 169,850 (release v1.1.1) and is closed. It carries the
x/blog v2 pinned post index, the x/session v2 migration that admits the
x/rep work and staking messages and the x/storage worker messages to the
session allowlist, and the new x/storage module (its store, the x/service v2
migration that writes the `storage-arweave` service type, and the x/commons
v3 migration that gives the Commons Council and its Operations Committee the
storage council messages, and the Technical and Ecosystem Councils the
messages to propose and vote as members of the Commons Supervisory Board).
The x/commons v4 migration, folded into the same entry, gives the three
councils and their Operations Committees the treasury staking messages
([x-commons-spec.md](x-commons-spec.md) §7.2); the x/gov tally change
(treasury stake has no voting power) ships with it and has no stored state
to migrate. The same migration removes every forbidden message, the raw
staking messages included, from every stored allowlist, and writes the
`TreasuryStakers` index for any group that already holds a delegation.
The veto-seat and golden-share recusal rules of x/commons ship with it and
need no stored state. It also carries one change with no migration: x/rep
refuses a `council_migration_delay` of zero or below
`recovery_migration_delay`. The delay's new default (7 days, 2 on testnet,
1 on devnet) is a genesis value, so a running network keeps its stored 21 days
until an x/gov `MsgUpdateParams` changes it. Before that
upgrade, consensus-affecting releases shipped by resetting
the networks (or by swapping binaries at a `halt-height`, which works only
when replaying old blocks on the new binary gives the same results). A reset
needs no migrations: a fresh genesis starts every module at its current
`ConsensusVersion`.

## When a release needs a named upgrade

A release needs one when it changes what the chain computes from the same
blocks:

- new or changed messages, payload variants, validation or errors in any
  `x/*/keeper` or `x/*/types` path that runs in a transaction, BeginBlock or
  EndBlock;
- a changed proto field type or number on anything stored (this also needs a
  migration, see below);
- new params, stores or modules.

Simulation, REST gateway, CLI and docs changes do not. When unsure, add one:
an upgrade with nothing to migrate costs a coordinated restart and nothing
else.

## Adding an upgrade

1. Append an entry to `upgrades.All` in [app/upgrades/upgrades.go](../app/upgrades/upgrades.go).
   A release adds at most one entry: a binary that already holds the handler
   for a plan still pending panics with `BINARY UPDATED BEFORE TRIGGER`, so a
   second new entry could never be scheduled on the binary that carries it.
   Fold every consensus change of a release into its one upgrade until a
   network applies it, and name the upgrade for what it carries. Never
   rename or remove an entry once a network has applied it; a node replaying
   through that height needs the handler to still exist.
2. Handler: `RunMigrations` covers both "nothing to migrate" and "migrations
   registered on bumped module versions". For a stored-state change, bump the
   module's `ConsensusVersion`, register the migration in the module's
   `RegisterServices` (`cfg.RegisterMigration(types.ModuleName, from, fn)`), and
   keep `RunMigrations`. Write a custom handler only for cross-module work.
3. `StoreUpgrades`: list stores added, renamed or deleted (a new module's store
   key goes in `Added`). [app/upgrades.go](../app/upgrades.go) applies them when
   the node restarts at the upgrade height.
4. Params added to an existing module decode as zero on a running chain until
   a migration sets them. Set them in the migration, or prefer a constant when
   the value never needs governance (as `MaxSignInGrantsPerGranter` does).
5. `go test ./app/ -run Upgrade` checks that every listed upgrade has a handler
   and applies cleanly.

## Running an upgrade

1. **Release.** Ship the release as usual (prepare-release, images). The
   release binary must carry the handler before any node reaches the plan
   height.
2. **Schedule.** The Technical Council's standard policy submits
   `MsgForceUpgrade{plan: {name, height, info}}` through
   `sparkdreamd tx commons submit-proposal`. The council holds the lead
   developer's weight-3 seat and the Commons Council policy's seat, whose
   weight always equals all other members' together, under a 66% threshold.
   The plan executes only after the Commons Council passes its own proposal
   voting yes on it (the golden share,
   [test/commons/tech_upgrade_golden_share.sh](../test/commons/tech_upgrade_golden_share.sh)).
   Pick a height far enough out for both votes plus the image rollout. `info`
   may carry the release tag. Query the pending plan with
   `GET /cosmos/upgrade/v1beta1/current_plan`.
3. **Halt.** At the plan height every node running the old binary stops with
   `UPGRADE "<name>" NEEDED at height: <h>` and writes
   `data/upgrade-info.json`. Nothing advances until the new binary starts.
4. **Copy.** Before starting the new binary, copy the data directory of each
   validator, or at least of one full node per operator. Every node is
   stopped at the same height here, so this copy is the state just before the
   upgrade, and it is the only way back if the migration writes wrong state
   ([When an upgrade goes wrong](#when-an-upgrade-goes-wrong), case 3). On a
   fleet run by the launcher, its halt upgrade takes this copy by itself: it
   holds one spare sentry back on the old image, copies its data directory
   to the backup bucket as a kept backup while the other nodes upgrade, and
   upgrades that sentry afterwards. This needs a backup bucket and a sentry
   besides the serving one; without them the launcher says that no copy was
   taken, and the copy is made by hand before the swap
   ([DEPLOYMENT.md](../deploy/docs/DEPLOYMENT.md), "Launcher hold"). Keep the
   copy and the old image until the new version has run for a few days; a
   kept backup stays in the bucket until it is deleted in the launcher.
5. **Swap.** Restart every validator and sentry on the release image. The new
   binary reads `upgrade-info.json`, applies any store upgrades, runs the
   handler in the plan-height block, and the chain resumes once two-thirds of
   voting power is back.
6. **Check.** `GET /cosmos/upgrade/v1beta1/applied_plan/<name>` returns the
   height it ran at.

A node that starts the new binary before the plan height panics with
`BINARY UPDATED BEFORE TRIGGER! UPGRADE "<name>"`: put the old image back
until the halt. A node still on the old binary after the halt repeats the
`NEEDED` panic: give it the new image.

To change a pending plan, the Technical Council passes another
`MsgForceUpgrade`: x/upgrade keeps one plan and the new one replaces it. To
call it off, an x/gov proposal carries `/cosmos.upgrade.v1beta1.MsgCancelUpgrade`
(the council does not hold that message). As a last resort every node starts
with `--unsafe-skip-upgrades <height>`; the handler then never runs, so only
for a plan whose release changed nothing.

## When an upgrade goes wrong

A halted chain cannot pass a proposal, so none of these remedies goes
through governance. The validators agree off chain, and a remedy works once
two-thirds of the voting power has applied the same one. The remedy depends
on where the upgrade failed.

**1. The upgrade fails at the plan height.** The handler or a migration
panics, on every node, in the plan-height block. That block is not
committed, so every node still holds the state of the block before it.

- Fix forward: release a patched binary that keeps the upgrade's name and
  corrects the handler or migration, and start it on every node. The upgrade
  runs again from the same state. This is the usual remedy.
- Skip it: start the old binary on every node with
  `--unsafe-skip-upgrades <height>`. The chain continues on the old code and
  the plan is spent. The fix then ships as a later upgrade under a new name.

**2. The upgrade applies and the new code halts the chain later.**

- A panic every node hits at the same block: no node got past it, so a
  patched binary started on every node resumes the chain. The patch must give
  the same results as the released binary for every block already committed.
- Nodes disagree on the app hash: the code is not deterministic, or some
  nodes ran a different binary. After the patch, a node on the wrong side
  runs `sparkdreamd rollback` (state goes back one block and the block is
  executed again), or restores a snapshot and syncs.

**3. The upgrade applies, blocks continue, and the migration wrote wrong
state.** The chain cannot run a migration backwards.

- Repair forward: a new upgrade whose migration corrects the state. Prefer
  this whenever the wrong state can be told apart from the right one.
- Roll the network back: every validator restores the data directory copied
  at the halt (step 4 of "Running an upgrade") and starts the old binary with
  `--unsafe-skip-upgrades <height>`. Every block produced after the upgrade
  is discarded, with the transactions in it. This is a decision for the
  community, not only for the validators, and it cannot be done without the
  copies. It also makes every validator sign the discarded heights a second
  time, with different blocks. Anyone holding the discarded blocks can submit
  those two signatures as double-sign evidence on the restored chain while
  the evidence is still within its age limit, and x/slashing would tombstone
  the validator. Where that risk cannot be accepted, restart from the copy
  as a new chain instead (`sparkdreamd export` and a new genesis with a new
  chain id), which the old signatures do not apply to.

If the copies are lost, the state can still be rebuilt by replaying the
block archive ([archival-strategy.md](../deploy/docs/archival-strategy.md),
[rebuild-from-arweave.md](rebuild-from-arweave.md)), but only through the end
of the last complete range the archive holds. The archive is the fallback
behind the validators' own copies, not a replacement for them.

A plan that has not reached its height yet is simply replaced or cancelled
(end of "Running an upgrade").

## Rehearsing an upgrade

`go test ./app/ -run Upgrade` runs the handler against state the test writes
itself. A rehearsal runs it on a node, against state the previous release
wrote. Do one before every release that carries an entry:

1. Build the previous release and start a chain from it. Take the source with
   `git archive <tag> | tar -x -C <dir>` and run
   `ignite chain init --build.tags testparams` there; this installs the old
   `sparkdreamd` and writes a fresh home. Start it.
2. Write state the migrations touch (for `storage-pinned-index-rep-sessions`:
   a pinned blog post; for `forum-category-index`: a thread moved by a
   council, appealed by its author, deleted, and the appeal overturned).
3. Schedule the plan through the councils, as a network would:
   `UPGRADE_NAME=<name> UPGRADE_HEIGHT=<height> bash test/commons/tech_upgrade_golden_share.sh`.
   Pick a height about 120 blocks out.
4. Wait for `UPGRADE "<name>" NEEDED at height: <h>` in the node log, stop the
   node, and check that starting the old binary again repeats the message.
5. Build the current tree (`ignite chain build --build.tags testparams`) and
   start it on the same home. The log shows `applying upgrade` and one
   `migrating module` line per bumped module, and blocks continue.
6. Check `sparkdreamd query upgrade applied <name>`, the migrated state, and
   run the e2e suite of every module the release adds on the upgraded chain
   (`bash test/<module>/run_all_tests.sh --no-auto-snapshot`).

`storage-pinned-index-rep-sessions` was rehearsed this way from v1.0.58: the
old node halted at the plan height, the new one migrated blog, commons,
service and session, the post pinned before the upgrade appeared in
`list-pinned-posts`, the session allowlist grew from 76 to 91 types, both
Commons bodies held the storage council messages, and the x/storage suite
passed on the upgraded chain. That rehearsal predates the x/commons v4 migration
(treasury staking), which was folded in afterwards and is covered by
`TestUpgradeGrantsTreasuryStakingMsgs` only.

`forum-category-index` was rehearsed this way from v1.1.1: on the old node a
council moved a thread, its author appealed and then deleted it, and the
Operations Committee overturned the appeal, which left the deleted thread in
the index. The old node halted at the plan height and repeated the message
on restart; the new one logged `migrating module forum from version 1 to
version 2` and `pruned stale category root index entries removed=1`, blocks
continued, and `query upgrade applied` returned the plan height. The index
has no query, so the log line and `TestForumCategoryIndexUpgradePrunes` are
the evidence for the migrated state.
