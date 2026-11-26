# Block Archival and Recovery Strategy

SparkDream uses a layered archival approach that ensures no chain data
is ever permanently lost, while minimizing storage costs and avoiding
data duplication.

## Core Principle

Blocks are incremental state diffs. The genesis file defines the
initial state, and each subsequent block transforms that state
deterministically. If you have genesis + every block, you can
reconstruct the complete chain state at any height by replaying
from the beginning. No snapshots, no duplication — each archive
file is purely additive.

## Archival Layers

### Layer 1: Live Nodes

Running nodes (validator, sentry, archive) maintain the current
block store and application state. This is the primary data source
for day-to-day operations and queries.

- Validator: `pruning = "default"`, keeps recent state, all blocks
- Sentry: `pruning = "everything"`, minimal state, all blocks
- Archive node (home LAN): `pruning = "nothing"`, full state, all blocks

### Layer 2: Incremental Block Archives

The `block-archiver.sh` script periodically fetches new blocks from
the sentry's RPC and saves them as gzipped JSONL files:

```
blocks_1_to_10000.jsonl.gz
blocks_10001_to_20000.jsonl.gz
blocks_20001_to_30000.jsonl.gz
```

Each file contains only new blocks since the previous archive. A
state file (`.last_archived_height`) tracks progress, ensuring zero
overlap between runs.

Archive format includes both `/block` and `/block_results` data
for each height, providing everything needed for replay.

#### Tail archives (`--finalize`)

Normal runs only ever emit boundary-aligned files, so the blocks
between the last boundary and the chain tip (up to `BATCH_SIZE - 1`
of them) exist in no archive. That is fine while the network is
running — a rebuilt node replays to the last boundary and p2p syncs
the remainder from a live peer.

It is not fine when there is no peer to sync from: a full cold
restore, an air-gapped rebuild, or a chain that has halted. For those
cases, `--finalize` writes the remainder as a tail file:

```
blocks_20001_to_23421.partial.jsonl.gz
```

The state file is deliberately **not** advanced. The next normal run
still fetches from block 20001 and produces the clean
`blocks_20001_to_30000.jsonl.gz`, at which point the archiver deletes
the now-redundant local tail. Complete 10K ranges keep working exactly
as before; the tail is an extra artifact, never a replacement.

The tail and the complete range covering it overlap on purpose.
`replay-from-archive` sorts archives by range and skips blocks at or
below the node's current height, so having both present is a no-op.
Uploads skip `.partial` files by default (`UPLOAD_PARTIALS=true` to
include them) — on pay-once storage like Arweave, a tail uploaded on
every cron tick is permanent payment for data superseded within hours.

Finalize is a deliberate operation — node shutdown, migration, or
prepping a cold-restore set. **Keep the cron on the default,
non-finalize path.**

```bash
# Normal incremental run (what the cron does)
block-archiver

# ... plus a tail covering everything after the last boundary
block-archiver --finalize
```

### Layer 3: Permanent Storage on Arweave

Every complete range is posted to Arweave by the chain's archiver,
an x/service operator, and the chain records how far that copy
reaches. See "Chain Archiver" below.

Arweave storage is pay-once, permanent. Once uploaded, the data
is available forever without ongoing fees.

### Layer 4: Redundant Storage on Storacha/IPFS (optional)

Archive files can also be uploaded to Storacha (formerly web3.storage)
for IPFS availability. This provides a second retrieval path and
faster access via IPFS gateways. The free tier covers 5 GiB.

### Layer 5: IPFS Pinning on Pinata (optional)

Archive files can be pinned on IPFS via Pinata, a managed pinning
service. Unlike self-hosted IPFS nodes, Pinata guarantees your pins
stay available without maintaining infrastructure. Files are tagged
with block range metadata for easy discovery.

Pinata only requires a JWT token (no CLI install) and works with
plain `curl`, making it a good fit for the Alpine container. The
free tier covers 1 GiB. Files are retrievable from Pinata's gateway
or any public IPFS gateway.

### Layer 6: S3-Compatible IPFS on Filebase (optional)

Archive files can be uploaded to Filebase, which provides an
S3-compatible API that automatically pins uploads to IPFS. This
means you can use the standard `aws` CLI (or any S3 client) and
get IPFS CIDs back in the response metadata.

Filebase is a good fit if you already use S3 tooling or want a
familiar API. The free tier covers 5 GiB. Requires the `aws` CLI
and Filebase access keys.

### Layer 7: Cosmos-Native Storage on Jackal (optional)

Archive files can be uploaded to Jackal Protocol, a Cosmos SDK chain
with proof-of-persistence storage. Jackal providers must regularly
submit Merkle proofs that they still hold the data, so archives are
actively maintained rather than passively stored.

Jackal uses a recurring payment model (JKL tokens per duration per
byte), so it complements Arweave (permanent, pay-once) rather than
replacing it. Files are encrypted client-side and replicated across
3+ providers automatically.

Requires a running `jackalapi` instance and an active storage plan.
See `deploy/scripts/jackal-upload.sh` for details.

## Off-Fleet Mirror (the copy that survives a redeploy)

Layer 2 as described above writes to the node's own volume. That is
not a backup: when a provider disappears and the node is redeployed,
the archive files, the progress marker (`.last_archived_height`) and
the cron job installed by `setup-archive-cron` all go with the volume,
and nothing reinstalls them.

`archive-mirror.sh` removes the fleet from the picture. It runs on a
machine that is not part of the deployment and uses only a public RPC
endpoint, so a redeployed, replaced or renamed node changes nothing:

- **sync** (hourly) runs the same `block-archiver` against the RPC
  endpoint, writing complete 10,000-block ranges plus a `.partial`
  tail up to the chain tip. At most one sync interval of blocks is
  ever unarchived. Every node returns identical `/block`,
  `/block_results` and `/commit` data for a height, so any endpoint
  can serve any range; `RPC_URLS` takes several and uses the first
  that is on the right chain, in sync and still holds the next block
  needed.
- Every complete range is checked once (gzip integrity, one line per
  height, first and last heights as named) and pinned in
  `SHA256SUMS`. Every later run re-checks the checksums and that the
  ranges run from block 1 without a gap.
- **rebuild** (weekly) proves the vault is sufficient on its own: it
  builds each version the chain has run from its release tag
  (`git archive`, the working tree is never touched), replays every
  archived block from the vault's `genesis.json` into a throwaway
  home with app-hash validation, and compares the final app hash with
  the header of the next block on the live chain.
- Blocks are replayed with the version that produced them. sync
  records every app version the endpoint reports in the vault's
  `VERSIONS` file, oldest first. rebuild starts with the first one;
  when the replay halts at an upgrade height (the binary writes
  `data/upgrade-info.json` and stops, as a node does), it continues
  from that block with the next version listed. A vault started after
  the chain's first upgrade never saw the earlier versions: add them
  by hand above the first line of `VERSIONS`.
- A replay from genesis takes longer every week the chain lives, so a
  check that passes keeps the home it rebuilt as `checkpoint/` (with
  its height and app hash in `checkpoint/checkpoint.json`), and the
  next check copies it and replays only the blocks archived since.
  The checkpoint is replaced only by a check that passed. From time
  to time, and with `rebuild --full`, the check replays from genesis
  again. How often follows from how long the last replay from genesis
  took, so those replays use the same small share of the machine's
  time however long the chain gets: 180 times that duration (a 12
  hour replay every 90 days, a 1 day replay every 180), never less
  than `REBUILD_FULL_DAYS` (default 90) and never more than
  `REBUILD_FULL_MAX_DAYS` (default 365). A replay from the checkpoint that
  fails is repeated from genesis in the same run, so a damaged
  checkpoint is never reported as a damaged archive. Deleting
  `checkpoint/` is always safe.
- A failed sync, vault check or rebuild exits non-zero (the systemd
  unit shows as failed) and is posted to `NTFY_URL` when that is set.
- With `STATUS_S3_BUCKET`, `STATUS_S3_ENDPOINT`, `STATUS_S3_ACCESS_KEY`
  and `STATUS_S3_SECRET_KEY` set in `mirror.env`, every sync and
  rebuild check uploads its result to the bucket as
  `mirror/<chain id>/status.json` and `rebuild-status.json`
  (`STATUS_S3_PREFIX` changes the path, `STATUS_S3_REGION` the signing
  region, default `us-west-2`). Only a fixed list of fields is
  published, so the endpoint used, error text and log paths stay on
  the machine. A run that fails before it has a result republishes the
  last one with `last_failed_at` added. The bucket must serve these
  objects publicly, and the access key should be allowed to write
  that prefix and nothing else. The UI's status page shows the mirror
  from them (`ARCHIVE_MIRROR_STATUS_URL`, the public address of
  `status.json`). The upload never fails a run.

The vault holds everything a rebuild needs: the block ranges, the
genesis (fetched from the chain on the first sync), the list of
versions the chain has run, the binaries built for the rebuild
checks, and the checkpoint of the last one that passed.

```bash
# On the archive machine, from a checkout of this repo
mkdir -p ~/sparkdream/testnet
CHAIN_ID=sparkdream-test-1 RPC_URLS="https://rpc-test.sparkdream.io" \
  deploy/scripts/setup-archive-mirror.sh ~/sparkdream/testnet

# Timers and the last sync / rebuild results
deploy/scripts/setup-archive-mirror.sh ~/sparkdream/testnet --status

# Run either by hand
~/sparkdream/testnet/bin/archive-mirror sync    -c ~/sparkdream/testnet/mirror.env
~/sparkdream/testnet/bin/archive-mirror rebuild -c ~/sparkdream/testnet/mirror.env

# Replay from genesis, ignoring the checkpoint
~/sparkdream/testnet/bin/archive-mirror rebuild --full -c ~/sparkdream/testnet/mirror.env
```

**Network resets.** A reset keeps the chain id but starts a different
chain. sync notices (the endpoint's block hash at the vault's last
height no longer matches) and refuses to continue rather than mix two
chains in one vault. Move the old vault aside, create an empty
directory and run `setup-archive-mirror.sh` on it again.

**What an endpoint must provide.** Full block history is only needed
for the first fill. Afterwards the mirror asks for blocks above its
own tip, so a node restored from a chain-data backup, or even a
state-synced one, serves it as long as its earliest block is not
above the mirror's next height. If every endpoint has pruned past
that height the sync fails loudly instead of leaving a gap.

**The mirror is one copy.** The chain archiver below posts the
vault's complete ranges to Arweave for the permanent one. The scripts
under "Manual workflow" upload them to the optional layers; they skip
files already uploaded.

## Chain Archiver (the permanent copy, tracked on chain)

The archiver is an x/service operator under the `chain-archiver`
service type, controlled and paid by the Technical Operations
Committee. It runs
`archiveworker` (`cmd/archiveworker`) beside the mirror, on the
machine that holds the vault. Uploads are ordinary Arweave
transactions signed by the operator's own wallet and sent straight to
a gateway: no bundler, no upload service, no account with anyone.

**What it posts.** One transaction for `genesis.json`, then one per
complete range that the mirror has pinned in `SHA256SUMS`. Tails are
never posted. Anything larger than 256 KiB is sent chunk by chunk:
a gateway may refuse a large file sent in one request.

| Tag | Value |
|---|---|
| `App-Name` | `sparkdream-block-archive` |
| `Chain-ID` | the chain id |
| `Archive-Kind` | `blocks`, `genesis`, or `source` |
| `Archive-Format` | `1` |
| `Content-SHA256` | sha256 of the file, as in `SHA256SUMS` |
| `Block-Range-From`, `Block-Range-To` | first and last height |
| `Prev-Range` | id of the range ending at `Block-Range-From - 1`; absent on the first |
| `Genesis` | id of the genesis transaction |
| `App-Version` | the app versions that may have produced blocks of the range, oldest first, comma-separated |

Tags are covered by the transaction's signature, so the id of the
newest range fixes every range behind it: a reader walks `Prev-Range`
back to block 1 with one small request per range and has the whole
list, the genesis and the versions to replay with.

**The code.** Blocks can only be replayed with the version that
produced them, so with `ARW_SRC_REPO` set (a clone holding the release
tags) the worker also posts one source release per app version in the
vault's `VERSIONS` file: the output of `git archive` for that tag,
tagged `Archive-Kind: source`, `App-Version` (that one version),
`Source-Commit` and `Build-Tags` (the network's Go build tag). The
wallet that vouches for the blocks vouches for the code that replays
them, and someone who knows only the wallet address reaches both.

**What the chain holds.** Once a range has 10 confirmations and the
gateway serves its bytes back intact, the worker submits
`MsgSubmitCheckpoint` with `height` = the range's last block and
`root` = the range's Arweave transaction id (the same 32 bytes:
base64 on the chain, base64url on Arweave). The claim is: every block
from 1 through `height` is in a range reachable from `root`, each
signed by a wallet listed in the operator's metadata.

```bash
sparkdreamd query service checkpoints-by-service-type chain-archiver
```

**When it stops.** Nothing is filed against it. Archiving is voluntary
and best effort: the operator pays for the uploads in AR, so the type
sets no `checkpoint_max_lag_blocks` and the chain does not report an
archiver for falling behind. The checkpoint shows how far the copy
reaches, and the UI's status page marks one that trails the chain by
more than 34,560 blocks (about two days: a range is 10,000 blocks, so
that is a late range with a full range of slack). What an absence is
worth is for the Technical Operations Committee, which pays the
operator, to decide. A report of a wrong copy (below) still goes to
that committee, its controller: it dismisses the report, slashes up
to the type's cap, or sends it to a jury.

**Why that committee, and what it needs.** A controller answers a
report through a proposal carrying `MsgResolveReport`, and decides a
reduced slash or a dissolution after a jury's verdict through one
carrying `MsgResolveReportByJury`. A group can only execute the
messages on its list. The genesis bootstrap gives the Technical
Operations Committee both, and the x/commons v5 migration adds them on
a network that started without them; on such a network before the
upgrade, an x/gov proposal adds them
(`deploy/config/network/testnet/proposals/grant-service-controller-messages.json`,
which does the same for the Ecosystem Operations Committee and gives
the two councils the second message). Register an archiver under a
group that lacks the first message and no report against it can ever
be answered: each one only times out. The committee, not the Technical
Council, because a council decision also needs the Commons Council to
vote its seat, which is heavy for a routine lapse.

After a jury's verdict, x/service asks the operator's own controller:
a member of the Technical Operations Committee relays the verdict as
the jury gave it, and only the committee by vote, the Technical
Council, or governance can reduce the slash or dissolve the operator.
No Commons body decides anything about the archiver. (A member of the
Commons Operations Committee may still relay a verdict unchanged, for
any operator, so that one never waits on a quiet controller.)

**When it is wrong.** Anyone can check the copy (below) and report a
failure with `MsgReportOperator`, citing the checkpoint and the
transaction id. A checkpoint whose transaction was never mined, links
that do not reach block 1, data that is not what the tags or the
chain say, or a range signed by a wallet the operator does not list
are grounds for a slash. A gateway being down is not: check with more
than one.

### Setting one up

```bash
# 1. A wallet. Fund the address it prints with AR. Keep little in it.
archiveworker wallet ~/archiver/arweave-wallet.json
#    To fund it from another wallet file:
#    archiveworker send <wallet file> <address> <winston | all>

# 2. Upload the history. With no ARW_LCD the worker only uploads.
ARW_VAULT=/home/vega/sparkdream/testnet ARW_CHAIN_ID=sparkdream-test-1 \
ARW_ARWEAVE_WALLET=~/archiver/arweave-wallet.json archiveworker run

# 3. When it has caught up: register the operator, with the wallet in
#    its metadata, controller = the Technical Operations Committee's
#    policy address (sparkdreamd query commons get-group "Technical Operations Committee").
META=$(printf '{"v":1,"backend":"arweave","wallets":["%s"]}' "$WALLET_ADDRESS" | base64 -w0)
sparkdreamd tx service register-operator chain-archiver "$TECH_OPS_POLICY" 100000000 "$META" --from archiver

# 4. A session key for the worker, so the operator's key stays off the
#    machine. It covers one message.
sparkdreamd tx session create-session "$WORKER_KEY_ADDR" \
  /sparkdream.service.v1.MsgSubmitCheckpoint 5000000uspark "$EXPIRY" 1000 --from archiver

# 5. Run it with the chain: the same command plus
#    ARW_LCD, ARW_SESSION_KEY_FILE and ARW_GRANTER (the operator).
```

Set `ARW_SRC_REPO` and `ARW_BUILD_TAGS` (for example `testnet`) from
the start, so the source releases go up with the blocks.

**Upload and register in either order.** No clock starts at
registration: the type sets no liveness limit, so an operator that
registers before its upload has caught up is not reported. Uploading
first still makes sense for a long history, since the bond is locked
from registration and the first checkpoint only comes once a range is
confirmed. Should governance give the type a limit, a new operator
would have one window from registration to make its first checkpoint,
and the worker would not checkpoint a copy further behind than that.

The worker keeps its notes in `archiveworker-state.json` in the vault:
the signed transactions, without their data. A restart, or a gateway
that lost a transaction, gets the same bytes again under the same id,
so nothing is paid for twice. Keep that file. A transaction a node
will no longer take is signed again, together with every range after
it, since their links name its id.

On a running network the `chain-archiver` type is created by a
governance `MsgUpdateServiceTypeConfig`; new networks have it from
genesis. No chain upgrade is involved. The testnet's proposal was
`deploy/config/network/testnet/proposals/add-chain-archiver.json`,
which set a liveness limit of 34,560 blocks;
`chain-archiver-best-effort.json` beside it removes the limit and
leaves the testnet with the config new networks get from genesis:

```bash
sparkdreamd tx gov submit-proposal \
  deploy/config/network/testnet/proposals/chain-archiver-best-effort.json \
  --from <proposer> --chain-id sparkdream-test-1 \
  --node https://rpc-test.sparkdream.io:443 --fees 5000uspark.sparkdreamtest
```

### Funding

The Technical Operations Committee pays the operator in SPARK with a recurring
spend (`MsgScheduleRecurringSpend`). The operator buys AR by whatever
route is open to it and keeps the wallet funded; the chain holds no AR
and reads no price. The wallet's balance and everything it paid for
are public on Arweave, so the council can see what its SPARK bought,
and it revises the amount by vote. The worker stops and says so when
the wallet cannot pay for the next range.

### Checking the copy

No key is needed. Start from the operator's checkpoint, a transaction
id, or the wallet's address:

```bash
# List the ranges the checkpoint leads to
archiveworker list -chain-id sparkdream-1 -lcd https://api.sparkdream.io -operator <archiver address>

# Download and check every range: signatures, links, hashes, one block
# per height, each block naming the one before it, and the last block
# of every range against the chain
archiveworker verify -chain-id sparkdream-1 -lcd https://api.sparkdream.io -operator <archiver address>

# The full proof: replay the Arweave copy, not the vault
archive-mirror rebuild --from-arweave -c mirror.env
```

### Rebuilding the chain from the copy

For someone outside the project, with nothing but the chain id, the
archiver's wallet address and a Go toolchain. The page written for
them is [docs/rebuild-from-arweave.md](../../docs/rebuild-from-arweave.md);
add each network's wallet address and genesis hash to its table.

```bash
archiveworker restore -chain-id sparkdream-1 -owner <archiver wallet address> -dir ./restore
```

It downloads the genesis, every range and the source release of every
version, checking signatures, links and hashes; builds each version's
binary from its source; and replays the blocks into `./restore/home`
with app-hash validation, switching binaries at each upgrade height.
It can be stopped and run again: files, binaries and blocks already
done are kept. `archiveworker` itself is built from the newest source
release (`go build ./cmd/archiveworker`), which a gateway serves at
`https://arweave.net/<source transaction id>`.

The result is the chain's state at the end of the last complete
range. If the network is running, the node is started with its peers
and syncs the rest. If the network is gone, that state is whole and
consistent but the blocks after it (up to one range, about 14 hours)
are not in the copy, and the chain can only continue under a new
validator set (`in-place-testnet`, or `export` and a new genesis),
which is a decision for the people restarting it, not a restore.

`verify` checks structure and the chain of block hashes as archived;
it does not recompute a block's hash from its contents. Replaying is
what proves the contents, which is why the mirror's rebuild check has
`--from-arweave`: it downloads the copy into `arweave-copy/` in the
vault and runs the ordinary rebuild check on it, with its own results
and checkpoint. It needs `ARWEAVE_OWNER` (the wallet address), or
`ARCHIVER_OPERATOR` and `LCD_URL`, in `mirror.env`.

### Archiver wallets

After a total loss the chain cannot say who its archiver was, and
anyone can post a transaction carrying our tags. Recovery therefore
accepts only ranges signed by a known wallet. Record every archiver's
Arweave address here when it registers.

| Network | Operator | Arweave wallet address |
|---|---|---|
| Mainnet | (none yet) | |
| Testnet | (not registered yet) | `10tJ9DsLQ97USrpb7xKYTW0jwXJ9IGhmjqqce6mcEP0` |

Each wallet address is also recorded on Ethereum, in the input data of
a transaction the `sparkdream.eth` address sent to itself, and listed in
`provenance.md` (testnet: `0x503875fe36bc106359c01674799873bc466c20576019004a5f1f227a63261f02`).
Do the same for every new archiver wallet.

## Archival Workflow

### Automated (recommended)

The Docker image includes `dcron` (Dillon's cron daemon) and the
`setup-archive-cron` helper script. Run once after deploying the
sentry to start automated archival:

```bash
ssh -p <port> root@<sentry_provider> setup-archive-cron
```

This installs a dcron job that runs `block-archiver` every 6 hours,
saving archives to `/root/.sparkdream/archives` on the persistent
volume. The job is not reinstalled when the node is redeployed, and
the archives do not survive losing the volume: treat it as a
convenience copy next to the node and rely on the off-fleet mirror
above. Customize the schedule:

```bash
# Archive every hour instead
ssh -p <port> root@<sentry_provider> \
  'ARCHIVE_INTERVAL="0 * * * *" setup-archive-cron'
```

Manage the automation:

```bash
# Check if archival is active
ssh -p <port> root@<sentry_provider> setup-archive-cron --status

# Disable archival and stop dcron
ssh -p <port> root@<sentry_provider> setup-archive-cron --disable
```

### Manual workflow

For upload to the optional redundant layers, periodically download
archives from the sentry and upload from your local machine (the
Arweave copy is the chain archiver's, above):

```bash
# 1. Download new archives to local machine (the node image has no
#    scp or rsync, so stream a tar over ssh). With the off-fleet mirror
#    the vault directory already is this copy.
ssh -p <port> -i ~/.ssh/key root@<sentry_provider> \
  'cd /root/.sparkdream/archives && tar cf - *.jsonl.gz' | tar xf - -C ./archives/

# 2. Optionally upload to Storacha (IPFS redundancy)
./storacha-upload.sh ./archives/

# 3. Optionally upload to Pinata (IPFS pinning)
PINATA_JWT="your-jwt-token" ./pinata-upload.sh ./archives/

# 4. Optionally upload to Filebase (S3-compatible IPFS)
FILEBASE_BUCKET="sparkdream-archives" ./filebase-upload.sh ./archives/

# 5. Optionally upload to Jackal (Cosmos-native, proof-of-persistence)
./jackal-upload.sh ./archives/
```

All upload scripts track which files have already been uploaded
and skip duplicates automatically.

## Recovery Scenarios

### Scenario 1: Sentry goes down

Deploy a new sentry on Akash. State sync from the validator over
Tailscale. The sentry is operational in minutes.

### Scenario 2: Validator goes down

Deploy a new validator on Akash. State sync from the sentry (or
restore from the archive node on your home LAN). Reconnect TMKMS.

### Scenario 3: All Akash nodes are lost

1. Start from your home archive node (if running)
2. Or state sync a new node from any surviving peer
3. Redeploy validator and sentry on Akash
4. Reconnect the mesh via Headscale

### Scenario 4: Complete network loss (all nodes down)

This is the worst case — no running peers to sync from. Recovery
relies entirely on the archived data, so the last sub-boundary blocks
have to come from a tail archive. If any node is still reachable,
capture one *before* tearing it down:

```bash
# On the surviving node, while its RPC still answers
block-archiver --finalize
# then upload the tail to one of the optional layers with UPLOAD_PARTIALS=true
```

Without a tail, replay stops at the last 10K boundary and the blocks
after it are unrecoverable from archives alone. The Arweave copy holds
complete ranges only, and the off-fleet mirror's vault holds the tail
as of its last hourly sync.

```bash
# 1. Initialize a fresh node
sparkdreamd init recovery --chain-id sparkdream-1

# Steps 1 to 4 in one command (see "Rebuilding the chain from the copy"):
#   archiveworker restore -chain-id sparkdream-1 -owner <archiver wallet address> -dir ./restore
# or by hand:

# 2. Download the genesis, every range and the source releases from
#    Arweave, starting from the archiver's wallet address (see
#    "Archiver wallets"). Every signature, link and hash is checked on
#    the way.
archiveworker fetch -chain-id sparkdream-1 -owner <archiver wallet address> -dir ./archives

# 3. Copy genesis. ./archives/VERSIONS lists the app versions to
#    replay with, oldest first: start with the first and move to the
#    next each time the replay halts at an upgrade height.
cp ./archives/genesis.json ~/.sparkdream/config/genesis.json

# 4. Replay all blocks from genesis
sparkdreamd replay-from-archive \
  --home ~/.sparkdream \
  --archive-dir ./archives \
  --validate true

# 5. Start the node
sparkdreamd start --home ~/.sparkdream
```

### Scenario 5: Fast recovery with state sync + archive fill

For a quicker restore that also has full block history:

```bash
# 1. State sync to a recent height (minutes)
#    Configure statesync in config.toml, start, wait, stop

# 2. Download only the archive files beyond the sync height
#    No need to download the full history initially

# 3. Replay from the sync point
sparkdreamd replay-from-archive \
  --home ~/.sparkdream \
  --archive-dir ./archives

# 4. Optionally, replay older archives later to fill
#    complete block history for a true archive node
```

### Scenario 6: Resume interrupted replay

The replay tool auto-detects the last committed height. If a
replay is interrupted (crash, power loss), simply run it again:

```bash
sparkdreamd replay-from-archive \
  --home ~/.sparkdream \
  --archive-dir ./archives
# Automatically resumes from where it left off
```

## Discovering Archives on Arweave

While the chain runs, the archiver's checkpoint is the way in
(`archiveworker list -operator`). Without the chain, the gateway's
index is, filtered by the archiver's wallet: tags alone prove
nothing, anyone can post them. `archiveworker fetch -owner` runs this
query, takes the range with the highest `Block-Range-To` and walks
the links from there:

```graphql
{
  transactions(
    owners: ["<archiver wallet address>"]
    tags: [
      { name: "App-Name", values: ["sparkdream-block-archive"] }
      { name: "Chain-ID", values: ["sparkdream-1"] }
      { name: "Archive-Kind", values: ["blocks"] }
      { name: "Archive-Format", values: ["1"] }
    ]
    sort: HEIGHT_DESC
  ) {
    edges {
      node {
        id
        tags { name value }
      }
    }
  }
}
```

Query this at `https://arweave.net/graphql`. The index is a hint:
every transaction it names is fetched and its signature checked.

## Storage Cost Estimates

At current chain activity (~90MB/day total node growth, blocks
are approximately 1.5KB each):

- 10,000 blocks ≈ 15MB compressed archive
- 1 year of blocks ≈ 5-10GB on Arweave
- Arweave cost: one-time payment that moves with the AR price; ask
  a gateway for the current figure in winston per byte count
  (`https://arweave.net/price/<bytes>`)
- Storacha: free tier covers 5 GiB, paid plans from $3/month
- Pinata: free tier covers 1 GiB, paid plans from $20/month
- Filebase: free tier covers 5 GiB, paid plans from $5.99/month
- Jackal: ~8-10 JKL per TB/month (recurring, check current params)

These estimates assume low transaction volume. Costs scale with
chain activity.

## Recommended Storage Per Network

Not every network needs every storage layer. Choose based on how
critical the data is and whether you're willing to pay ongoing fees.

| Network | Primary         | Secondary        | Notes                              |
|---------|-----------------|------------------|------------------------------------|
| Devnet  | Pinata          | —                | Free tier (1 GiB), disposable data |
| Testnet | Storacha        | Pinata           | Free tiers, two IPFS providers     |
| Mainnet | Arweave         | Filebase + Jackal| Permanent + IPFS + active proofs   |

**Devnet** — throwaway by nature, frequent resets. A single free
IPFS pin is enough in case you need to inspect historical state.

**Testnet** — longer-lived and useful for debugging production-like
issues, but not critical if lost. Two free-tier IPFS providers
give redundancy at zero cost.

**Mainnet** — real chain history that must never be lost.

- Arweave is **required** as the immutable baseline. It is the only
  option where data survives if you stop paying or the company
  disappears. Pay once, available forever. The chain archiver keeps
  it, and the chain reports an archiver that stops.
- Filebase provides IPFS redundancy for faster retrieval (S3-
  compatible, 5 GiB free tier).
- Jackal adds Cosmos-native proof-of-persistence — providers must
  regularly prove they still hold the data, giving active
  verification that IPFS pinning and Arweave do not.

## Verification

`archiveworker fetch` and `verify` do these checks on the Arweave
copy. For archives from any other source, verify integrity before
replaying:

```bash
# Check each file decompresses without errors
for f in archives/blocks_*.jsonl.gz; do
  gzip -t "$f" && echo "OK: $f" || echo "CORRUPT: $f"
done

# Verify block continuity (no gaps)
# Each file's first block should be the previous file's last + 1.
# A .partial tail is the exception: it overlaps the complete range
# covering the same starting height, which replay handles by skipping
# already-applied blocks.
for f in $(ls archives/blocks_*.jsonl.gz | sort -t_ -k2 -n); do
  FIRST=$(zcat "$f" | head -1 | jq -r '.block.header.height')
  LAST=$(zcat "$f" | tail -1 | jq -r '.block.header.height')
  echo "$f: blocks $FIRST to $LAST"
done
```

The `replay-from-archive` tool validates block structure and app
hashes during replay by default, catching any corruption or
tampering before it affects state. It also detects gaps in archive
coverage before replay begins.
