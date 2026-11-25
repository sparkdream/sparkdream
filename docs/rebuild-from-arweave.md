# Rebuilding a Spark Dream chain from Arweave

Every Spark Dream chain keeps a permanent copy of its history on
[Arweave](https://arweave.org): the genesis file, every block, and the
source code of every version of the software that produced those blocks.
Anyone can download that copy, check it, and rebuild the chain's state
on their own machine. Nobody's permission or help is needed, and the
copy stays available if the project's own servers disappear.

This page is for someone who has never worked with the project.

## What you need

- **The chain id and the archiver's Arweave wallet address.** These two
  values are the whole starting point:

  | Network | Chain id | Archiver wallet address | Genesis sha256 |
  |---|---|---|---|
  | Testnet | `sparkdream-test-1` | `10tJ9DsLQ97USrpb7xKYTW0jwXJ9IGhmjqqce6mcEP0` | `e24ac2166b589ecd8be9a99149dde4209864c88ab9869f7bf1ba3286aa5d14a4` |

- **Go 1.25 or newer**, on Linux or macOS.
- **Disk and time.** The testnet's first 200,000 blocks are about
  110 MB to download and take one to two hours to replay on an ordinary
  machine. Both grow with the chain.

The wallet address is the one thing you are trusting. Everything you
download is accepted only if that wallet signed it. Get the address
from a source you trust, and compare it with more than one if you can:

- this page and the project's website;
- the chain itself while it runs
  (`sparkdreamd query service operators-by-service-type chain-archiver`
  shows it in the operator's metadata, base64-encoded);
- Ethereum, which the project does not control. The address that the
  name `sparkdream.eth` resolves to sent itself a transaction whose
  input data is the wallet address in plain text:

  | Network | Ethereum transaction |
  |---|---|
  | Testnet | [0x503875fe36bc106359c01674799873bc466c20576019004a5f1f227a63261f02](https://etherscan.io/tx/0x503875fe36bc106359c01674799873bc466c20576019004a5f1f227a63261f02) |

  Open it in any Ethereum explorer, view the input data as text, and
  check that the sender is `sparkdream.eth`. The project's
  `provenance.md` lists these transactions.

## Step 1: get the tool

The tool is `archiveworker`. It is part of the chain's source code, in
`cmd/archiveworker`. Build it from the source repository (linked from
[sparkdream.io](https://sparkdream.io)):

```bash
go build -o archiveworker ./cmd/archiveworker
```

If the repository is gone, the source is on Arweave too: see
"Getting the source from Arweave" below. Releases after `v1.1.1`
contain the tool.

## Step 2: rebuild

```bash
./archiveworker restore \
  -chain-id sparkdream-test-1 \
  -owner 10tJ9DsLQ97USrpb7xKYTW0jwXJ9IGhmjqqce6mcEP0 \
  -dir ./restore
```

This one command:

1. Finds the archiver's newest block range on Arweave and follows the
   link in each range back to block 1.
2. Downloads the genesis, every range and the source code of every
   version, and checks each one: signed by the archiver wallet, the
   right hash, one block per height, each block naming the one before
   it.
3. Builds the chain's program (`sparkdreamd`) for each version from
   its source.
4. Replays every block from the genesis into `./restore/home`. After
   each block it compares the state it computed with the state the
   block recorded. At each upgrade height it switches to the next
   version.

It prints the height and app hash it reached. If it is interrupted, run
the same command again: finished downloads, builds and blocks are kept.
The full log is `./restore/restore.log`.

To only look, without building or replaying:

```bash
./archiveworker list   -chain-id sparkdream-test-1 -owner 10tJ9DsLQ97USrpb7xKYTW0jwXJ9IGhmjqqce6mcEP0
./archiveworker verify -chain-id sparkdream-test-1 -owner 10tJ9DsLQ97USrpb7xKYTW0jwXJ9IGhmjqqce6mcEP0
```

## Step 3: run it

What you have now is the chain's state at the end of the last block
range in the copy. Ranges are 10,000 blocks, so the copy can be up to
about 14 hours behind the chain.

**If the network is running**, add its peers to
`./restore/home/config/config.toml` and start the node with the newest
binary. It fetches the remaining blocks from the network and follows
the chain from there:

```bash
./restore/bin/sparkdreamd-<newest version> start --home ./restore/home
```

**If the network is gone**, the state you rebuilt is complete and
consistent, but two things are true:

- The blocks after the last range are not in the copy. Whatever
  happened in them is lost.
- The original chain cannot simply be resumed. Producing new blocks
  takes the validators' keys, and those are not in any archive. The
  chain can be restarted from the rebuilt state under a new set of
  validators (`sparkdreamd in-place-testnet`, or `sparkdreamd export`
  and a new genesis). That is a new beginning that its participants
  have to agree on, not a restore.

## What the checks prove

- **The replay** proves that the blocks, applied to the genesis with
  the published code, give exactly the state each block recorded. A
  changed transaction anywhere would change the state and stop the
  replay.
- **The signatures** prove that the archiver wallet published these
  blocks and this code.
- **The genesis hash** in the table lets you confirm you started from
  the right genesis: `sha256sum ./restore/genesis.json`.
- While the network runs, `archiveworker verify -lcd <a REST endpoint>
  -operator <the archiver's chain address>` also compares the last
  block of every range with the live chain.

## Getting the source from Arweave

Each version's source is one Arweave transaction, a `.tar.gz` made by
`git archive` from the release tag. To list them, send this query to
`https://arweave.net/graphql` (any Arweave gateway with an index will
do):

```graphql
{
  transactions(
    owners: ["10tJ9DsLQ97USrpb7xKYTW0jwXJ9IGhmjqqce6mcEP0"]
    tags: [
      { name: "App-Name", values: ["sparkdream-block-archive"] }
      { name: "Chain-ID", values: ["sparkdream-test-1"] }
      { name: "Archive-Kind", values: ["source"] }
    ]
  ) {
    edges { node { id tags { name value } } }
  }
}
```

Each result carries `App-Version`, `Source-Commit`, `Build-Tags` and
`Content-SHA256` tags. Download one and unpack it:

```bash
curl -L -o source.tar.gz https://arweave.net/<transaction id>
sha256sum source.tar.gz        # compare with the Content-SHA256 tag
tar xzf source.tar.gz
cd sparkdream-<version>
go build -o archiveworker ./cmd/archiveworker
```

## Doing it by hand

No step needs the tool. The layout is simple enough to follow with
`curl`:

- The same query with `Archive-Kind` set to `blocks` lists the block
  ranges. Each has `Block-Range-From`, `Block-Range-To`,
  `Content-SHA256`, a `Prev-Range` tag holding the id of the range
  before it, and a `Genesis` tag holding the id of the genesis file.
- A range is a gzip file of JSON lines, one block per line, named
  `blocks_<from>_to_<to>.jsonl.gz`. Download each from
  `https://arweave.net/<id>`, save it under that name and check its
  hash.
- Build `sparkdreamd` for each version named in the `App-Version`
  tags: `go build -tags <Build-Tags> -o sparkdreamd-<version> ./cmd/sparkdreamd`.
- Replay, starting with the oldest version:

  ```bash
  sparkdreamd-<version> init rebuild --chain-id <chain id> --home ./home
  cp genesis.json ./home/config/genesis.json
  sparkdreamd-<version> replay-from-archive --home ./home --archive-dir . --validate
  ```

  When a version stops with "UPGRADE ... NEEDED at height", run the
  same `replay-from-archive` command with the next version. It carries
  on from that height.

If you do it by hand, check who signed each transaction (`owner` in
`https://arweave.net/tx/<id>`): tags can be copied by anyone, the
signature cannot.

## Limits

- The copy holds complete ranges only, so it trails the chain by up to
  one range.
- Finding the transactions uses a gateway's index. The index cannot
  forge anything, since every transaction is checked against the
  wallet's signature, but an index that omits transactions can make the
  copy look shorter than it is. If a result looks short, ask another
  gateway.
- Building needs the Go modules the source depends on, which Go
  downloads from the public module mirror.

## Licence

The chain's published content, which is what the blocks hold, is
dedicated to the public domain under CC0 1.0
([content-license.md](content-license.md)). The software is under the
Apache License 2.0; the `LICENSE` file is in every source release.
