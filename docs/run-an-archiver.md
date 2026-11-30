# Running a chain archiver

A chain archiver keeps the permanent copy of a Spark Dream chain's
block history on [Arweave](https://arweave.org). It uploads every
complete range of 10,000 blocks from its own Arweave wallet and records
on the chain how far the copy reaches. Anyone can then rebuild the
chain from that copy
([Rebuilding a Spark Dream chain from Arweave](rebuild-from-arweave.md)).

This page is for a community member who wants to run one. You should
be comfortable with a Linux server and the command line. The examples
use the testnet, `sparkdream-test-1`.

## What you take on

- **You pay for the uploads in AR.** Arweave charges once per file, by
  size. The chain holds no AR and does not refund it. The Technical
  Operations Committee can pay an archiver in SPARK by vote; ask it
  before you count on that.
- **You lock a bond of 100 SPARK.** It is returned after the unbonding
  period when you stop.
- **Falling behind costs nothing.** Archiving is voluntary. The chain
  files nothing against an archiver that stops or lags.
- **A wrong copy can cost the bond.** Anyone can check the copy and
  report a fault: a checkpoint for an upload that was never mined, a
  break in the links back to block 1, data that does not match the
  chain, or a range signed by a wallet you did not list. The Technical
  Operations Committee answers the report and can slash the bond. A
  gateway being down is not a fault.

More than one archiver can run at once. Each keeps its own copy under
its own wallet.

## What you need

- A Linux machine that is **not** one of the chain's nodes, with
  systemd, Go 1.25 or newer, `git`, `jq` and `curl`. The point is that
  losing every node loses no blocks.
- A clone of the chain repository with its release tags.
- Disk for the block files and the weekly rebuild check. The testnet's
  first 200,000 blocks are about 110 MB of block files; allow several
  times that for the rebuilt state.
- AR for the uploads, and a Spark Dream account holding the bond plus
  a little for fees.

## Step 1: mirror the blocks

The archiver uploads from a local folder called the vault. The mirror
fills the vault from a public RPC endpoint every hour, checks each
complete range, and once a week replays everything to prove the vault
can rebuild the chain.

From the clone of the chain repository:

```bash
mkdir -p ~/sparkdream/testnet
CHAIN_ID=sparkdream-test-1 RPC_URLS="https://rpc-test.sparkdream.io" \
  deploy/scripts/setup-archive-mirror.sh ~/sparkdream/testnet

# Timers and the last sync and rebuild results
deploy/scripts/setup-archive-mirror.sh ~/sparkdream/testnet --status
```

Wait for the first sync to finish before you go on. It downloads the
whole history, so it takes a while.

## Step 2: build the worker and make a wallet

```bash
go build -o ~/bin/archiveworker ./cmd/archiveworker

archiveworker wallet ~/archiver/arweave-wallet.json
```

The second command creates the wallet file and prints its address. Run
it again at any time to see the balance. Send AR to that address. Keep
only what the next few months of uploads need in it: the file sits on
a server and is not encrypted.

Back the wallet file up. Every range you upload is signed by it, and
readers accept your copy only under that address.

## Step 3: upload the history

```bash
ARW_VAULT=~/sparkdream/testnet \
ARW_CHAIN_ID=sparkdream-test-1 \
ARW_ARWEAVE_WALLET=~/archiver/arweave-wallet.json \
ARW_SRC_REPO=~/sparkdream-src \
ARW_BUILD_TAGS=testnet \
archiveworker run
```

`ARW_SRC_REPO` is the clone of the chain repository. With it the worker
also uploads the source code of every version the chain has run, so
that someone with only your wallet address can replay the blocks. Set
it from the start.

Without a chain endpoint the worker only uploads. It posts the genesis
file, then each range in order, three at a time, and waits for each to
be confirmed. It stops and says so when the wallet cannot pay for the
next range.

The worker keeps its notes in `archiveworker-state.json` in the vault.
Keep that file. It holds the transactions the worker has signed, so a
restart sends the same ones again and nothing is paid for twice.

## Step 4: register on the chain

You can register before or after the upload has caught up. Uploading
first makes sense for a long history, because the bond is locked from
the moment you register.

```bash
# The Technical Operations Committee's policy address is the controller
sparkdreamd query commons get-group "Technical Operations Committee"

WALLET_ADDRESS=<your Arweave wallet address>
TECH_OPS_POLICY=<the policy address from the query>

META=$(printf '{"v":1,"backend":"arweave","wallets":["%s"]}' "$WALLET_ADDRESS" | base64 -w0)

sparkdreamd tx service register-operator chain-archiver \
  "$TECH_OPS_POLICY" 100000000 "$META" --from archiver
```

`100000000` is the bond in the chain's smallest unit, 100 SPARK. The
metadata lists the Arweave wallets you sign with. If you ever change
wallets, add the new address with `tx service update-metadata` and
keep the old one listed: your earlier ranges are still signed by it.

Tell the project your wallet address when you register, so that it is
added to the list of known archiver wallets. After a total loss the
chain cannot say who its archivers were, and a rebuild accepts only
ranges signed by a known wallet.

## Step 5: give the worker a session key

The worker needs to sign one kind of message, the checkpoint. A session
key lets it do that without your account's key ever being on the
server. The key can sign nothing else, and its fees come out of a
budget you set.

```bash
# On your own machine: a new key for the worker
sparkdreamd keys add archiver-worker
```

Save the recovery phrase it prints into a file on the server, for
example `~/archiver/session.key`, readable only by you
(`chmod 600`). Send the new address a small amount once, 0.1 SPARK is
plenty: an account exists on the chain only after it has received
something, and the worker cannot sign before that. The amount is never
spent, since the session pays the fees from your account.

```bash
WORKER_KEY_ADDR=$(sparkdreamd keys show archiver-worker -a)
EXPIRY=$(date -u -d "+30 days" +"%Y-%m-%dT%H:%M:%SZ")

sparkdreamd tx session create-session "$WORKER_KEY_ADDR" \
  /sparkdream.service.v1.MsgSubmitCheckpoint \
  5000000uspark.sparkdreamtest "$EXPIRY" 1000 --from archiver
```

The arguments after the message type are the fee budget, the expiry
and the number of uses. A session key lasts 30 days at most, so
**renew it every month** by running the last command again with a new
expiry. When the key has expired the worker keeps uploading but cannot
checkpoint, and the status page shows the copy falling behind.

## Step 6: run it with the chain

Stop the worker and start it again with three more settings:

```bash
ARW_VAULT=~/sparkdream/testnet \
ARW_CHAIN_ID=sparkdream-test-1 \
ARW_ARWEAVE_WALLET=~/archiver/arweave-wallet.json \
ARW_SRC_REPO=~/sparkdream-src \
ARW_BUILD_TAGS=testnet \
ARW_LCD=https://api-test.sparkdream.io \
ARW_SESSION_KEY_FILE=~/archiver/session.key \
ARW_GRANTER=<your archiver account address> \
archiveworker run
```

Run it under systemd or another supervisor so that it restarts with
the machine. Once a range has 10 confirmations on Arweave and the
gateway serves it back intact, the worker submits a checkpoint: the
range's last block and its Arweave transaction id.

## Checking that it works

```bash
# Your checkpoint on the chain
sparkdreamd query service checkpoints-by-service-type chain-archiver

# Walk the links from your checkpoint and list every range
archiveworker list -chain-id sparkdream-test-1 \
  -lcd https://api-test.sparkdream.io -operator <your archiver account address>

# Download and check every range against the chain
archiveworker verify -chain-id sparkdream-test-1 \
  -lcd https://api-test.sparkdream.io -operator <your archiver account address>
```

The app's status page shows the same under "Permanent block archive":
how far the copy reaches, the newest upload, the wallet's balance and
the session key's expiry.

## Keeping it running

| Check | How often | What to do |
|---|---|---|
| Wallet balance | Monthly | `archiveworker wallet <file>`; send more AR before it runs out. |
| Session key | Every 30 days | Create a new session before the old one expires. |
| Mirror | Weekly | `setup-archive-mirror.sh <vault> --status`; a failed sync or rebuild shows there. |
| Disk | Monthly | The vault grows with the chain. |

## Stopping

```bash
sparkdreamd tx service unbond-operator chain-archiver --from archiver
```

The bond is released after the unbonding period with
`tx service claim-unbonded-bond`. What you uploaded stays on Arweave
and stays valid: a rebuild can still start from your wallet address.

## More detail

The operator's reference, with the tags on each upload, the reporting
rules and the worker's other settings, is "Chain Archiver" in
`deploy/docs/archival-strategy.md` in the chain repository. The
worker's full list of settings is at the top of
`cmd/archiveworker/main.go`.
