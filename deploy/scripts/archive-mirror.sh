#!/bin/bash
#
# sparkdream-archive-mirror.sh
#
# Keeps a complete, verified copy of a chain's block archives on a machine
# that is NOT part of the fleet, and regularly proves that copy can rebuild
# the chain from genesis.
#
# Why off the fleet: archives written by the node-side cron live on that
# node's volume. When a provider disappears and the node is redeployed, the
# files, the progress marker and the cron job go with it. This script needs
# nothing from any node except a public RPC endpoint: it runs the same
# block-archiver against that endpoint, so a redeployed, replaced or renamed
# node changes nothing here. Every node returns identical /block,
# /block_results and /commit data for a height, so any endpoint will do.
#
# The vault directory holds everything a rebuild needs:
#
#   blocks_<from>_to_<to>.jsonl.gz           complete ranges (immutable)
#   blocks_<from>_to_<to>.partial.jsonl.gz   the tail up to the last run
#   genesis.json                             fetched from the chain once
#   SHA256SUMS                               one line per complete range
#   status.json / rebuild-status.json        result of the last sync / rebuild
#   VERSIONS                                 app versions the chain has run
#   checkpoint/                              state of the last passed rebuild
#   bin/sparkdreamd-<version>                binaries built for rebuild checks
#   logs/                                    one log per rebuild check
#   mirror.env                               configuration (see below)
#
# Commands:
#   sync      Fetch new blocks (complete ranges plus the tail), then verify.
#             Run from a timer, hourly by default.
#   verify    Check the vault only: checksums, gzip integrity, line counts,
#             block heights, no gaps from block 1. No network.
#   rebuild   Replay every archived block from genesis into a throwaway
#             home with app-hash validation, then compare the final app hash
#             with the live chain. Run from a timer, weekly by default.
#             Blocks are replayed with the version that produced them: see
#             "Chain upgrades" below. A check that passed leaves a checkpoint
#             the next one starts from: see "Checkpoints" below.
#             With --from-arweave the blocks replayed are not this vault's
#             but the permanent copy's: see "The Arweave copy" below.
#   status    Print the last sync and rebuild results.
#
# Usage:
#   archive-mirror.sh <command> [-c <mirror.env>]
#   archive-mirror.sh rebuild --full [-c <mirror.env>]   # ignore the checkpoint
#   archive-mirror.sh rebuild --from-arweave [--full] [-c <mirror.env>]
#
# Configuration, from the environment or the env file (default:
# $VAULT_DIR/mirror.env, or the path given with -c):
#   VAULT_DIR        - The vault directory (required)
#   CHAIN_ID         - Chain id the endpoints must report (required)
#   RPC_URLS         - Space-separated RPC endpoints, tried in order (required)
#   NETWORK          - Build tag for the rebuild binary: testnet, mainnet,
#                      devnet (default: testnet)
#   SRC_REPO         - Chain repo clone holding the release tags; the rebuild
#                      check builds each version in VERSIONS from it with
#                      `git archive`, never touching the working tree
#                      (default: $HOME/cosmos/sparkdream/sparkdream)
#   SPARKDREAMD_BIN  - Use this one binary for rebuild checks instead of
#                      building (only for a chain that has never upgraded)
#   TAIL             - "true" keeps a tail of the blocks after the last
#                      complete range, so at most one sync interval of blocks
#                      is ever unarchived (default: true)
#   REBUILD_MAX_LAG  - Fail a rebuild check when the vault is more than this
#                      many blocks behind the chain (default: 5000)
#   REBUILD_FULL_DAYS - Shortest time between two replays from genesis, in
#                      days (default: 90). The time grows with the chain,
#                      see "Checkpoints" below.
#   REBUILD_FULL_MAX_DAYS - Longest time between two replays from genesis, in
#                      days (default: 365)
#   ARWEAVE_OWNER    - Arweave wallet address of the chain's archiver; with
#                      it, rebuild --from-arweave finds the copy through the
#                      gateway's index and accepts only ranges that wallet
#                      signed
#   ARCHIVER_OPERATOR, LCD_URL - Instead of ARWEAVE_OWNER: the archiver's
#                      operator address on the chain and a REST endpoint;
#                      the copy is then found from the operator's checkpoint
#                      and checked against the wallets in its metadata
#   ARWEAVE_GATEWAY  - Arweave gateway (default: https://arweave.net)
#   ARCHIVEWORKER_BIN - The archiveworker binary (default: bin/archiveworker
#                      in the vault, else the one on PATH)
#   ARWEAVE_MAX_LAG  - REBUILD_MAX_LAG for the Arweave copy, which holds only
#                      complete ranges that are confirmed (default: 34560,
#                      about two days: a late range with a range of slack)
#   NTFY_URL         - ntfy topic URL to POST failures to (optional)
#   NTFY_TOKEN       - Bearer token for NTFY_URL (optional)
#   NOTIFY_SUCCESS   - "true" also posts successful rebuild checks (default: false)
#   STATUS_S3_BUCKET, STATUS_S3_ENDPOINT, STATUS_S3_ACCESS_KEY,
#   STATUS_S3_SECRET_KEY - Publish status.json and rebuild-status.json to
#                      this S3-compatible bucket after every sync and rebuild
#                      check, so a status page can show the mirror: see
#                      "Publishing the status" below (optional; all four)
#   STATUS_S3_PREFIX - Key prefix for the two files (default: mirror/$CHAIN_ID)
#   STATUS_S3_REGION - Signing region (default: us-west-2)
#
# Chain upgrades. A chain upgraded in place (x/upgrade) can only be replayed
# with the binary that produced each stretch of blocks: the old binary up to
# the upgrade height, the new one from there. VERSIONS lists the app versions
# the chain has run, oldest first, one "<version> <height first seen>" line
# each. sync appends a line whenever the endpoint reports a new version.
# rebuild starts with the first version and moves to the next one each time
# the replay halts at an upgrade height. Only the order of the lines matters.
# A vault started after the chain's first upgrade never saw the earlier
# versions: add them by hand above the first line (rebuild does not read the
# height, write 0; archiveworker reads it to tag each range with the
# versions that may have produced it, and takes 0 as unknown).
#
# Checkpoints. Replaying from genesis takes longer every week the chain
# lives. A rebuild check that passes therefore keeps the home it rebuilt as
# checkpoint/home, with its height and app hash in checkpoint/checkpoint.json,
# and the next check copies it and replays only the blocks archived since.
# The checkpoint is replaced only by a check that passed, so it always holds
# state that every archived app hash agreed with. From time to time, and with
# `rebuild --full`, the check replays from genesis again and writes a new
# checkpoint. How often follows from how long the last replay from genesis
# took, so the machine spends the same small share of its time on them however
# long the chain gets: 180 times that duration (a 12 hour replay every 90
# days, a 1 day replay every 180), never less than REBUILD_FULL_DAYS and
# never more than REBUILD_FULL_MAX_DAYS. A replay from the checkpoint that fails is repeated from genesis
# in the same run, so a damaged checkpoint is never reported as a damaged
# archive. Deleting checkpoint/ is always safe: the next check starts from
# genesis.
#
# The Arweave copy. The chain's archiver (cmd/archiveworker) posts every
# complete range of a vault like this one to Arweave. rebuild --from-arweave
# proves that copy, not this disk, can rebuild the chain: it downloads the
# archiver's ranges, genesis and version list into arweave-copy/ (laid out as
# a vault; files already there with the right hash are kept), checking every
# signature, link and hash on the way, and then runs the ordinary rebuild
# check on that directory. Its results, logs and checkpoint live in
# arweave-copy/ and never mix with this vault's; the binaries are shared.
#
# Publishing the status. This machine is outside the fleet and nothing can
# look in, so with STATUS_S3_BUCKET set the script uploads the result of each
# sync and rebuild check to <endpoint>/<bucket>/<prefix>/status.json and
# .../rebuild-status.json (a signed PUT with curl, no other tool; tested with curl 8.5, and an older
# curl may sign the request in a way the bucket refuses). The bucket
# must serve its objects publicly; the UI reads the first address
# (ARCHIVE_MIRROR_STATUS_URL) and finds the second beside it. Only the fields
# listed in publish_status are published, so what this machine alone should
# know stays here: the endpoint used, error text and log paths. A run that
# fails before it has a result (no endpoint, a failed build, a vault that
# does not verify) republishes the last result with last_failed_at added.
# Give the access key write access to that prefix and nothing else. The
# secret is passed to curl on its standard input, never on its command line.
# Publishing is best effort and never fails a run: a status that stops
# arriving shows as stale on the page. The check of the Arweave copy is not
# published.
#
# A chain reset keeps the chain id but starts a different chain. sync notices
# (the endpoint's block hash at the vault's last height no longer matches) and
# refuses to continue, so two chains are never mixed in one vault: move the
# old vault aside and start an empty one.
#
set -eo pipefail

# ---------------------------------------------------------------------------
# Arguments and configuration
# ---------------------------------------------------------------------------
usage() {
    sed -n '2,/^set -eo/{ /^#/s/^# \?//p }' "$0"
    exit "${1:-0}"
}

COMMAND=""
FULL=false
FROM_ARWEAVE=false
CONFIG_FILE=""
while [ $# -gt 0 ]; do
    case "$1" in
        sync|verify|rebuild|status) COMMAND="$1"; shift ;;
        --full) FULL=true; shift ;;
        --from-arweave) FROM_ARWEAVE=true; shift ;;
        -c) CONFIG_FILE="$2"; shift 2 ;;
        -h|--help) usage 0 ;;
        *) echo "ERROR: Unknown argument '$1' (try --help)." >&2; exit 1 ;;
    esac
done
[ -n "$COMMAND" ] || usage 1

if [ -z "$CONFIG_FILE" ] && [ -n "$VAULT_DIR" ] && [ -f "$VAULT_DIR/mirror.env" ]; then
    CONFIG_FILE="$VAULT_DIR/mirror.env"
fi
if [ -n "$CONFIG_FILE" ]; then
    [ -f "$CONFIG_FILE" ] || { echo "ERROR: Config file '$CONFIG_FILE' not found." >&2; exit 1; }
    # shellcheck disable=SC1090
    . "$CONFIG_FILE"
fi

NETWORK="${NETWORK:-testnet}"
SRC_REPO="${SRC_REPO:-$HOME/cosmos/sparkdream/sparkdream}"
TAIL="${TAIL:-true}"
REBUILD_MAX_LAG="${REBUILD_MAX_LAG:-5000}"
REBUILD_FULL_DAYS="${REBUILD_FULL_DAYS:-90}"
REBUILD_FULL_MAX_DAYS="${REBUILD_FULL_MAX_DAYS:-365}"
# Days between two replays from genesis, per day the last one took.
FULL_REPLAY_RATIO=180
NOTIFY_SUCCESS="${NOTIFY_SUCCESS:-false}"
ARWEAVE_GATEWAY="${ARWEAVE_GATEWAY:-https://arweave.net}"
ARWEAVE_MAX_LAG="${ARWEAVE_MAX_LAG:-34560}"
STATUS_S3_PREFIX="${STATUS_S3_PREFIX:-mirror/$CHAIN_ID}"
STATUS_S3_REGION="${STATUS_S3_REGION:-us-west-2}"

for var in VAULT_DIR CHAIN_ID RPC_URLS; do
    if [ -z "${!var}" ]; then
        echo "ERROR: $var is not set (environment or mirror.env)." >&2
        exit 1
    fi
done
[ -d "$VAULT_DIR" ] || { echo "ERROR: Vault directory '$VAULT_DIR' does not exist." >&2; exit 1; }
VAULT_DIR="$(cd "$VAULT_DIR" && pwd)"

for cmd in curl jq gzip sha256sum flock base64; do
    command -v "$cmd" >/dev/null 2>&1 || { echo "ERROR: '$cmd' is required but not installed." >&2; exit 1; }
done

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
ARCHIVER="$SCRIPT_DIR/block-archiver"
[ -x "$ARCHIVER" ] || ARCHIVER="$SCRIPT_DIR/block-archiver.sh"

SUMS_FILE="$VAULT_DIR/SHA256SUMS"
STATUS_FILE="$VAULT_DIR/status.json"
REBUILD_STATUS_FILE="$VAULT_DIR/rebuild-status.json"
VERSIONS_FILE="$VAULT_DIR/VERSIONS"
CHECKPOINT_DIR="$VAULT_DIR/checkpoint"
CHECKPOINT_FILE="$CHECKPOINT_DIR/checkpoint.json"
GENESIS_FILE="$VAULT_DIR/genesis.json"
LOG_DIR="$VAULT_DIR/logs"
BIN_DIR="$VAULT_DIR/bin"
WORK_ROOT="$VAULT_DIR/rebuild"

# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------
now_utc() { date -u +%Y-%m-%dT%H:%M:%SZ; }

rpc() {
    curl -s --connect-timeout 10 --max-time 30 --retry 2 --retry-delay 2 --retry-all-errors "$1"
}

notify() {
    # notify <title> <message> — best effort, never fails the run
    [ -n "$NTFY_URL" ] || return 0
    local auth=()
    [ -n "$NTFY_TOKEN" ] && auth=(-H "Authorization: Bearer $NTFY_TOKEN")
    curl -s --max-time 20 "${auth[@]}" -H "Title: $1" -d "$2" "$NTFY_URL" >/dev/null 2>&1 || true
}

# Fields of status.json and rebuild-status.json that are published. A field
# added to either file stays on this machine until it is listed here.
STATUS_PUBLIC_FIELDS='["finished_at","started_at","chain_id","app_version","chain_height",
  "complete_to","tip","lag_blocks","archiver_ok","vault_ok","genesis_sha256","ok","mode",
  "versions","replayed_from","expected_height","rebuilt_height","final_app_hash",
  "network_check","replay_seconds","full_replay_at","full_replay_seconds",
  "full_replay_every_days"]'
# The file a failure must still publish: set while a sync or rebuild check
# has no result of its own yet (see fail).
PUBLISH_ON_FAIL=""

publish_status() {
    # publish_status <file> <name> [failed_at] — upload the public fields of
    # a status file, with last_failed_at when given. Best effort, never fails
    # the run.
    [ -n "$STATUS_S3_BUCKET" ] || return 0
    if [ -z "$STATUS_S3_ENDPOINT" ] || [ -z "$STATUS_S3_ACCESS_KEY" ] || [ -z "$STATUS_S3_SECRET_KEY" ]; then
        echo "  Status not published: STATUS_S3_ENDPOINT, STATUS_S3_ACCESS_KEY and STATUS_S3_SECRET_KEY must all be set." >&2
        return 0
    fi
    local body url code cred
    if ! body=$(jq -c --argjson keep "$STATUS_PUBLIC_FIELDS" --arg failed "${3:-}" \
        'with_entries(select(.key as $k | $keep | index($k)))
         + (if $failed != "" then {last_failed_at: $failed} else {} end)' "$1" 2>/dev/null); then
        echo "  Status not published: $1 could not be read." >&2
        return 0
    fi
    url="${STATUS_S3_ENDPOINT%/}/$STATUS_S3_BUCKET/${STATUS_S3_PREFIX#/}"
    url="${url%/}/$2"
    # The credentials go to curl as a config line on stdin, so they never
    # show in the process list.
    cred="$STATUS_S3_ACCESS_KEY:$STATUS_S3_SECRET_KEY"
    cred="${cred//\\/\\\\}"
    cred="${cred//\"/\\\"}"
    code=$(curl -s -o /dev/null -w '%{http_code}' --connect-timeout 10 --max-time 30 \
        --aws-sigv4 "aws:amz:$STATUS_S3_REGION:s3" -K - \
        -X PUT -H "Content-Type: application/json" -H "Cache-Control: no-cache" \
        --data-binary "$body" "$url" 2>/dev/null <<< "user = \"$cred\"") || code="000"
    case "$code" in
        2*) ;;
        *) echo "  Status not published: $2 got HTTP $code from the bucket." >&2 ;;
    esac
    return 0
}

fail() {
    # fail <what> <message> — record, notify, exit non-zero
    echo "ERROR: $2" >&2
    # A run that failed before it had a result of its own: the page still
    # learns of it, on top of the last result.
    if [ -n "$PUBLISH_ON_FAIL" ] && [ -f "$VAULT_DIR/$PUBLISH_ON_FAIL" ]; then
        publish_status "$VAULT_DIR/$PUBLISH_ON_FAIL" "$PUBLISH_ON_FAIL" "$(now_utc)"
    fi
    notify "$CHAIN_ID archive $1 FAILED" "$2"
    exit 1
}

# Complete ranges as "from to path" lines, sorted by starting height.
complete_ranges() {
    local f base from to
    for f in "$VAULT_DIR"/blocks_*_to_*.jsonl.gz; do
        [ -f "$f" ] || continue
        base="$(basename "$f")"
        case "$base" in *.partial.jsonl.gz) continue ;; esac
        from="${base#blocks_}"; from="${from%%_to_*}"
        to="${base##*_to_}"; to="${to%.jsonl.gz}"
        case "$from$to" in ''|*[!0-9]*) continue ;; esac
        echo "$from $to $f"
    done | sort -n
}

# Tails as "from to path" lines.
partial_ranges() {
    local f base from to
    for f in "$VAULT_DIR"/blocks_*_to_*.partial.jsonl.gz; do
        [ -f "$f" ] || continue
        base="$(basename "$f")"
        from="${base#blocks_}"; from="${from%%_to_*}"
        to="${base##*_to_}"; to="${to%.partial.jsonl.gz}"
        case "$from$to" in ''|*[!0-9]*) continue ;; esac
        echo "$from $to $f"
    done | sort -n
}

# check_content <from> <to> <path> — gzip integrity, one line per height,
# first and last heights as named. Prints the problem and returns 1 if not.
check_content() {
    local from="$1" to="$2" path="$3" lines first last
    if ! gzip -t "$path" 2>/dev/null; then
        echo "$(basename "$path"): gzip integrity check failed"; return 1
    fi
    lines=$(gzip -dc "$path" | wc -l)
    if [ "$lines" -ne $(( to - from + 1 )) ]; then
        echo "$(basename "$path"): $lines lines, expected $(( to - from + 1 ))"; return 1
    fi
    first=$(gzip -dc "$path" 2>/dev/null | head -n 1 | jq -r '.block.header.height' 2>/dev/null || true)
    last=$(gzip -dc "$path" | tail -n 1 | jq -r '.block.header.height' 2>/dev/null)
    if [ "$first" != "$from" ] || [ "$last" != "$to" ]; then
        echo "$(basename "$path"): holds blocks ${first:-?} to ${last:-?}"; return 1
    fi
    return 0
}

# Sets VAULT_COMPLETE_TO (last block covered without a gap from block 1) and
# VAULT_TIP (that, or the end of a tail continuing it). Returns 1 and prints
# every problem found when the vault is not sound.
verify_vault() {
    local problems=0 expected=1 from to path base sum recorded msg
    VAULT_COMPLETE_TO=0
    VAULT_TIP=0
    touch "$SUMS_FILE"

    while read -r from to path; do
        [ -n "$path" ] || continue
        base="$(basename "$path")"
        if [ "$from" -ne "$expected" ]; then
            echo "  GAP: blocks ${expected} to $(( from - 1 )) are missing before ${base}"
            problems=$(( problems + 1 ))
        fi
        expected=$(( to + 1 ))

        sum=$(sha256sum "$path" | cut -d' ' -f1)
        recorded=$(awk -v f="$base" '$2 == f { print $1 }' "$SUMS_FILE")
        if [ -n "$recorded" ]; then
            if [ "$recorded" != "$sum" ]; then
                echo "  CORRUPT: ${base} no longer matches SHA256SUMS"
                problems=$(( problems + 1 ))
            fi
        elif msg=$(check_content "$from" "$to" "$path"); then
            # First sight of a complete range: checked once, then pinned.
            echo "$sum  $base" >> "$SUMS_FILE"
            echo "  Recorded ${base}"
        else
            echo "  BAD: $msg"
            problems=$(( problems + 1 ))
        fi
    done < <(complete_ranges)
    [ "$problems" -eq 0 ] && VAULT_COMPLETE_TO=$(( expected - 1 ))

    while read -r recorded base; do
        [ -n "$base" ] || continue
        if [ ! -f "$VAULT_DIR/$base" ]; then
            echo "  MISSING: ${base} is in SHA256SUMS but not in the vault"
            problems=$(( problems + 1 ))
        fi
    done < "$SUMS_FILE"

    VAULT_TIP=$VAULT_COMPLETE_TO
    while read -r from to path; do
        [ -n "$path" ] || continue
        if ! msg=$(check_content "$from" "$to" "$path"); then
            echo "  BAD: $msg"
            problems=$(( problems + 1 ))
        elif [ "$from" -le $(( VAULT_TIP + 1 )) ] && [ "$to" -gt "$VAULT_TIP" ]; then
            VAULT_TIP=$to
        fi
    done < <(partial_ranges)

    [ "$problems" -eq 0 ]
}

# Runs verify_vault in this shell (it sets variables, so no command
# substitution) and leaves what it printed in VERIFY_OUTPUT.
run_verify() {
    local out="$VAULT_DIR/.verify.out" rc=0
    verify_vault > "$out" 2>&1 || rc=1
    VERIFY_OUTPUT=$(cat "$out")
    rm -f "$out"
    return $rc
}

# First few real problems from the last run_verify, on one line.
verify_summary() {
    echo "$VERIFY_OUTPUT" | grep -v '^  Recorded' | head -n 3 | tr '\n' ' '
}

# Block hash the vault holds for its last complete block (empty if none).
vault_last_hash() {
    local last
    last=$(complete_ranges | tail -n 1)
    [ -n "$last" ] || return 0
    gzip -dc "${last##* }" | tail -n 1 | jq -r '.block_id.hash'
}

# pick_rpc <height> <hash> — the first endpoint that is on CHAIN_ID, in sync,
# still holds block <height>+1, and (when <hash> is given) reports that hash
# for block <height>. Sets RPC_URL, CHAIN_HEIGHT and APP_VERSION. An endpoint
# on a different chain under the same id sets RPC_FOREIGN.
pick_rpc() {
    local height="$1" hash="$2" url status net earliest catching their
    RPC_URL=""; RPC_FOREIGN=""
    for url in $RPC_URLS; do
        url="${url%/}"
        status=$(rpc "$url/status" || true)
        net=$(echo "$status" | jq -r '.result.node_info.network // empty' 2>/dev/null || true)
        if [ "$net" != "$CHAIN_ID" ]; then
            echo "  skip $url: reports chain '${net:-none}'"; continue
        fi
        catching=$(echo "$status" | jq -r '.result.sync_info.catching_up')
        earliest=$(echo "$status" | jq -r '.result.sync_info.earliest_block_height')
        if [ "$catching" != "false" ]; then
            echo "  skip $url: still catching up"; continue
        fi
        if [ "$earliest" -gt $(( height + 1 )) ]; then
            echo "  skip $url: history starts at block $earliest, block $(( height + 1 )) is needed"; continue
        fi
        if [ -n "$hash" ] && [ "$earliest" -le "$height" ]; then
            their=$(rpc "$url/block?height=$height" | jq -r '.result.block_id.hash // empty' 2>/dev/null || true)
            if [ "$their" != "$hash" ]; then
                echo "  skip $url: block $height is ${their:-unavailable}, the vault holds $hash"
                [ -n "$their" ] && RPC_FOREIGN="$url"
                continue
            fi
        fi
        RPC_URL="$url"
        CHAIN_HEIGHT=$(echo "$status" | jq -r '.result.sync_info.latest_block_height')
        APP_VERSION=$(rpc "$url/abci_info" | jq -r '.result.response.version // empty' 2>/dev/null || true)
        return 0
    done
    return 1
}

fetch_genesis() {
    local total chunk=0 tmp="$GENESIS_FILE.tmp" data
    : > "$tmp"
    total=$(rpc "$RPC_URL/genesis_chunked?chunk=0" | jq -r '.result.total // empty')
    [ -n "$total" ] || { rm -f "$tmp"; return 1; }
    while [ "$chunk" -lt "$total" ]; do
        data=$(rpc "$RPC_URL/genesis_chunked?chunk=$chunk" | jq -r '.result.data // empty')
        [ -n "$data" ] || { rm -f "$tmp"; return 1; }
        echo "$data" | base64 -d >> "$tmp"
        chunk=$(( chunk + 1 ))
    done
    if [ "$(jq -r '.chain_id' "$tmp" 2>/dev/null)" != "$CHAIN_ID" ]; then
        rm -f "$tmp"; return 1
    fi
    mv "$tmp" "$GENESIS_FILE"
}

# App versions the chain has run, oldest first, one per line.
known_versions() {
    [ -f "$VERSIONS_FILE" ] || return 0
    awk '$1 != "" && $1 !~ /^#/ { print $1 }' "$VERSIONS_FILE"
}

# record_version <version> <height> — appends the version to VERSIONS unless
# it is the last one listed already.
record_version() {
    local version="$1" height="$2" last
    [ -n "$version" ] || return 0
    last=$(known_versions | tail -n 1)
    [ "$last" = "$version" ] && return 0
    echo "$version ${height:-0}" >> "$VERSIONS_FILE"
    echo "  Recorded app version $version in VERSIONS (seen at block ${height:-0})."
}

write_json() {
    # write_json <file> <jq args...> — atomic
    local file="$1"; shift
    jq -n "$@" > "$file.tmp" && mv "$file.tmp" "$file"
}

# ---------------------------------------------------------------------------
# sync
# ---------------------------------------------------------------------------
cmd_sync() {
    exec 9> "$VAULT_DIR/.mirror.lock"
    flock -n 9 || { echo "Another sync is running. Exiting."; exit 0; }

    local started hash archiver_ok=true vault_ok=true lag
    started=$(now_utc)
    PUBLISH_ON_FAIL="status.json"
    echo "[$started] sync $CHAIN_ID -> $VAULT_DIR"

    # The archiver resumes from its state file; rebuild it from the files if
    # it is missing so a restored or hand-filled vault continues in place.
    local last_line last_to=0
    last_line=$(complete_ranges | tail -n 1)
    if [ -n "$last_line" ]; then
        last_to=$(echo "$last_line" | cut -d' ' -f2)
    fi
    if [ ! -f "$VAULT_DIR/.last_archived_height" ] && [ "$last_to" -gt 0 ]; then
        echo "$last_to" > "$VAULT_DIR/.last_archived_height"
        echo "  Seeded the archiver's progress marker at block $last_to."
    fi
    last_to=$(cat "$VAULT_DIR/.last_archived_height" 2>/dev/null || echo 0)

    hash=$(vault_last_hash)
    if ! pick_rpc "$last_to" "$hash"; then
        if [ -n "$RPC_FOREIGN" ]; then
            fail sync "$RPC_FOREIGN serves a different chain than this vault (block $last_to differs). The network was probably reset: move this vault aside and start an empty one."
        fi
        fail sync "No usable RPC endpoint among: $RPC_URLS"
    fi
    echo "  Using $RPC_URL (height $CHAIN_HEIGHT, app ${APP_VERSION:-unknown})"
    record_version "$APP_VERSION" "$CHAIN_HEIGHT"

    if [ ! -f "$GENESIS_FILE" ]; then
        fetch_genesis || fail sync "Could not fetch genesis from $RPC_URL"
        echo "  Saved genesis.json ($(sha256sum "$GENESIS_FILE" | cut -c1-16)...)"
    fi

    local finalize=()
    [ "$TAIL" = "true" ] && finalize=(--finalize)
    if ! RPC_URL="$RPC_URL" OUTPUT_DIR="$VAULT_DIR" "$ARCHIVER" "${finalize[@]}" > "$VAULT_DIR/.last-archiver.log" 2>&1; then
        archiver_ok=false
        echo "  Archiver failed:"
        tail -n 5 "$VAULT_DIR/.last-archiver.log" | sed 's/^/    /'
    fi

    echo "  Verifying the vault..."
    run_verify || vault_ok=false
    [ -n "$VERIFY_OUTPUT" ] && echo "$VERIFY_OUTPUT"

    lag=$(( CHAIN_HEIGHT - VAULT_TIP ))
    write_json "$STATUS_FILE" \
        --arg at "$(now_utc)" --arg started "$started" --arg chain "$CHAIN_ID" \
        --arg rpc "$RPC_URL" --arg app "$APP_VERSION" \
        --argjson height "$CHAIN_HEIGHT" --argjson complete "$VAULT_COMPLETE_TO" \
        --argjson tip "$VAULT_TIP" --argjson lag "$lag" \
        --argjson archiver_ok "$archiver_ok" --argjson vault_ok "$vault_ok" \
        --arg genesis "$(sha256sum "$GENESIS_FILE" | cut -d' ' -f1)" \
        '{finished_at: $at, started_at: $started, chain_id: $chain, rpc: $rpc,
          app_version: $app, chain_height: $height, complete_to: $complete,
          tip: $tip, lag_blocks: $lag, archiver_ok: $archiver_ok,
          vault_ok: $vault_ok, genesis_sha256: $genesis}'
    publish_status "$STATUS_FILE" status.json
    PUBLISH_ON_FAIL=""

    [ "$vault_ok" = true ] || fail sync "Vault check failed: $(verify_summary)"
    [ "$archiver_ok" = true ] || fail sync "Archiver failed against $RPC_URL: $(tail -n 2 "$VAULT_DIR/.last-archiver.log" | tr '\n' ' ')"
    echo "  OK: complete to block $VAULT_COMPLETE_TO, tail to $VAULT_TIP, chain at $CHAIN_HEIGHT."
}

# ---------------------------------------------------------------------------
# verify
# ---------------------------------------------------------------------------
cmd_verify() {
    echo "Verifying $VAULT_DIR ..."
    if run_verify; then
        [ -n "$VERIFY_OUTPUT" ] && echo "$VERIFY_OUTPUT"
        echo "OK: complete from block 1 to $VAULT_COMPLETE_TO, tail to $VAULT_TIP."
    else
        echo "$VERIFY_OUTPUT"
        fail verify "Vault check failed: $(verify_summary)"
    fi
}

# ---------------------------------------------------------------------------
# rebuild
# ---------------------------------------------------------------------------

# Removes a rebuild work directory. Refuses anything outside WORK_ROOT.
remove_work_dir() {
    local dir="$1"
    case "$dir" in
        "$WORK_ROOT"/run-*) [ -d "$dir" ] && find "$dir" -depth -delete ;;
        *) echo "WARNING: refusing to remove '$dir'" >&2 ;;
    esac
}

# Sets BINARY to a sparkdreamd of the given version, building it from the
# release tag in SRC_REPO when the vault does not hold it yet.
ensure_binary() {
    local version="$1" build commit
    if [ -n "$SPARKDREAMD_BIN" ]; then
        BINARY="$SPARKDREAMD_BIN"
        [ -x "$BINARY" ] || fail rebuild "SPARKDREAMD_BIN '$BINARY' is not executable"
        return 0
    fi
    BINARY="$BIN_DIR/sparkdreamd-$version"
    [ -x "$BINARY" ] && return 0

    command -v go >/dev/null 2>&1 || fail rebuild "No binary for $version in $BIN_DIR and 'go' is not installed to build one"
    commit=$(git -C "$SRC_REPO" rev-parse -q --verify "refs/tags/$version^{commit}" 2>/dev/null) \
        || fail rebuild "Tag $version is not in $SRC_REPO: fetch the release tags there, or put the binary at $BINARY"
    echo "  Building sparkdreamd $version ($NETWORK) from $SRC_REPO ..."
    mkdir -p "$BIN_DIR" "$WORK_ROOT"
    build="$WORK_ROOT/run-build-$$"
    mkdir "$build"
    git -C "$SRC_REPO" archive "$commit" | tar -x -C "$build"
    if ! ( cd "$build" && CGO_ENABLED=0 go build -mod=readonly -tags "$NETWORK" \
            -ldflags "-X github.com/cosmos/cosmos-sdk/version.Name=sparkdream -X github.com/cosmos/cosmos-sdk/version.AppName=sparkdreamd -X github.com/cosmos/cosmos-sdk/version.Version=$version -X github.com/cosmos/cosmos-sdk/version.Commit=$commit -X github.com/cosmos/cosmos-sdk/version.BuildTags=$NETWORK" \
            -o "$BINARY.tmp" ./cmd/sparkdreamd/main.go ) > "$LOG_DIR/build-$version.log" 2>&1; then
        remove_work_dir "$build"
        fail rebuild "Building sparkdreamd $version failed, see $LOG_DIR/build-$version.log"
    fi
    remove_work_dir "$build"
    mv "$BINARY.tmp" "$BINARY"
    echo "  Built $BINARY"
}

# full_interval_days <seconds the last replay from genesis took> — days to
# wait before the next one (see "Checkpoints" in the header).
full_interval_days() {
    local days=$(( ${1:-0} * FULL_REPLAY_RATIO / 86400 ))
    [ "$days" -gt "$REBUILD_FULL_MAX_DAYS" ] && days=$REBUILD_FULL_MAX_DAYS
    [ "$days" -lt "$REBUILD_FULL_DAYS" ] && days=$REBUILD_FULL_DAYS
    echo "$days"
}

# Reads the checkpoint a passed rebuild check left (see "Checkpoints" in the
# header) into CP_HEIGHT, CP_HASH, CP_VERSION, CP_FULL_AT and CP_FULL_SECS
# (when the last replay from genesis ran, and for how long). Returns 1, with
# the reason in CP_SKIP, when there is none or it must not be used.
load_checkpoint() {
    local expected="$1" genesis age every
    CP_HEIGHT=""; CP_HASH=""; CP_VERSION=""; CP_FULL_AT=""; CP_FULL_SECS=0; CP_SKIP=""
    if [ ! -f "$CHECKPOINT_FILE" ] || [ ! -d "$CHECKPOINT_DIR/home/data" ]; then
        CP_SKIP="there is no checkpoint yet"; return 1
    fi
    CP_HEIGHT=$(jq -r '.height // empty' "$CHECKPOINT_FILE" 2>/dev/null || true)
    CP_HASH=$(jq -r '.app_hash // empty' "$CHECKPOINT_FILE" 2>/dev/null || true)
    CP_VERSION=$(jq -r '.app_version // empty' "$CHECKPOINT_FILE" 2>/dev/null || true)
    CP_FULL_AT=$(jq -r '.full_replay_at // empty' "$CHECKPOINT_FILE" 2>/dev/null || true)
    CP_FULL_SECS=$(jq -r '.full_replay_seconds // 0' "$CHECKPOINT_FILE" 2>/dev/null || true)
    case "$CP_FULL_SECS" in ''|*[!0-9]*) CP_FULL_SECS=0 ;; esac
    genesis=$(jq -r '.genesis_sha256 // empty' "$CHECKPOINT_FILE" 2>/dev/null || true)
    case "$CP_HEIGHT" in ''|*[!0-9]*) CP_SKIP="checkpoint.json is unreadable"; return 1 ;; esac
    if [ -z "$CP_HASH" ] || [ -z "$CP_VERSION" ] || [ -z "$CP_FULL_AT" ]; then
        CP_SKIP="checkpoint.json is incomplete"; return 1
    fi
    if [ "$genesis" != "$(sha256sum "$GENESIS_FILE" | cut -d' ' -f1)" ]; then
        CP_SKIP="the checkpoint was taken on another genesis"; return 1
    fi
    if [ "$CP_HEIGHT" -gt "$expected" ]; then
        CP_SKIP="the checkpoint (block $CP_HEIGHT) is ahead of the vault (block $expected)"; return 1
    fi
    age=$(( ( $(date +%s) - $(date -d "$CP_FULL_AT" +%s 2>/dev/null || echo 0) ) / 86400 ))
    every=$(full_interval_days "$CP_FULL_SECS")
    if [ "$age" -ge "$every" ]; then
        CP_SKIP="the last replay from genesis was $age days ago (one is due every $every days)"; return 1
    fi
    return 0
}

# replay_blocks <home> <first version index> <from height> — replays the
# snapshot into <home>, one run of the replay command per version. A binary
# halts at the height of an upgrade it does not carry, after writing
# data/upgrade-info.json, exactly as a node does; the replay command resumes
# from the home's height, so the next version listed continues from there. A
# halt anywhere else, or one that no listed version gets past, is a failure.
# Uses cmd_rebuild's versions, snapshot, log and expected. Sets REPLAY_VERSION
# (the last version run), REPLAY_SEGMENTS, and on failure (return 1)
# REPLAY_ERROR and REPLAY_REACHED.
#
# The replay command logs every store write at debug level (gigabytes over a
# full chain) and has no level switch, so only the other lines are kept. Its
# exit status is read from the pipeline, not from grep.
replay_blocks() {
    local home="$1" idx="$2" from="$3" rc halt_height halt_name
    REPLAY_ERROR=""; REPLAY_REACHED=$(( from - 1 ))
    while :; do
        REPLAY_VERSION="${versions[$idx]}"
        ensure_binary "$REPLAY_VERSION"
        REPLAY_SEGMENTS=$(jq -c --arg v "$REPLAY_VERSION" --argjson from "$from" \
            '. + [{version: $v, from_height: $from}]' <<< "$REPLAY_SEGMENTS")
        echo "  Replaying blocks $from to $expected with $("$BINARY" version 2>&1 | head -n 1) ..."
        echo "=== replay from block $from with $REPLAY_VERSION ===" >> "$log"
        rc=0
        set +o pipefail
        "$BINARY" replay-from-archive --home "$home" --archive-dir "$snapshot" --validate 2>&1 \
            | { grep -a -v ' DBG ' || true; } >> "$log"
        rc=${PIPESTATUS[0]}
        set -o pipefail
        [ "$rc" -eq 0 ] && return 0

        REPLAY_ERROR="$(tail -n 1 "$log" | cut -c1-300)"
        # The last block this run committed (none: it stopped where it began).
        REPLAY_REACHED=$(sed -n '/^=== replay from block /h;//!H;${g;p}' "$log" | grep -a 'committed state' \
            | tail -n 1 | sed -n 's/.*height=\([0-9]*\).*/\1/p')
        REPLAY_REACHED="${REPLAY_REACHED:-$(( from - 1 ))}"
        halt_height=$(jq -r '.height // empty' "$home/data/upgrade-info.json" 2>/dev/null || true)
        halt_name=$(jq -r '.name // empty' "$home/data/upgrade-info.json" 2>/dev/null || true)
        if [ -n "$halt_height" ] && [ "$REPLAY_REACHED" -eq $(( halt_height - 1 )) ]; then
            if [ $(( idx + 1 )) -lt "${#versions[@]}" ]; then
                echo "  Upgrade '$halt_name' at block $halt_height: $REPLAY_VERSION stops here."
                idx=$(( idx + 1 ))
                from=$halt_height
                continue
            fi
            REPLAY_ERROR="The chain upgraded at block $halt_height ('$halt_name') and $VERSIONS_FILE lists no version after $REPLAY_VERSION that carries it"
        fi
        return 1
    done
}

cmd_rebuild() {
    exec 8> "$VAULT_DIR/.rebuild.lock"
    flock -n 8 || { echo "Another rebuild check is running. Exiting."; exit 0; }
    mkdir -p "$LOG_DIR" "$WORK_ROOT"

    local started stamp run home snapshot log version expected
    local end_height final_hash elapsed chain_hash network_check="skipped" lag="null" t0
    started=$(now_utc)
    PUBLISH_ON_FAIL="rebuild-status.json"
    stamp=$(date -u +%Y%m%dT%H%M%SZ)
    log="$LOG_DIR/rebuild-$stamp.log"
    echo "[$started] rebuild check $CHAIN_ID from $VAULT_DIR"

    [ -f "$GENESIS_FILE" ] || fail rebuild "No genesis.json in the vault (run sync first)"

    # Hold the sync lock while checking and snapshotting, so the file set
    # replayed is exactly the one verified. Hard links keep the snapshot
    # stable when a later sync replaces the tail.
    run="$WORK_ROOT/run-$stamp"
    home="$run/home"
    snapshot="$run/archives"
    mkdir -p "$snapshot"
    exec 9> "$VAULT_DIR/.mirror.lock"
    flock -w 7200 9 || fail rebuild "Timed out waiting for a running sync"
    if ! run_verify; then
        remove_work_dir "$run"
        fail rebuild "Vault check failed: $(verify_summary)"
    fi
    expected=$VAULT_TIP
    [ "$expected" -gt 0 ] || { remove_work_dir "$run"; fail rebuild "The vault holds no blocks"; }
    { complete_ranges; partial_ranges; } | while read -r _ _ path; do ln "$path" "$snapshot/"; done

    RPC_URL=""; CHAIN_HEIGHT=""; APP_VERSION=""
    pick_rpc "$VAULT_COMPLETE_TO" "$(vault_last_hash)" || echo "  No endpoint reachable: rebuilding without the network comparison."
    # Still under the sync lock: VERSIONS has one writer at a time.
    record_version "$APP_VERSION" "$CHAIN_HEIGHT"
    flock -u 9

    # The versions to replay with, oldest first (see "Chain upgrades" in the
    # header). A vault that predates VERSIONS falls back to the version of
    # its last sync.
    local -a versions=()
    if [ -n "$SPARKDREAMD_BIN" ]; then
        versions=("${APP_VERSION:-custom}")
    else
        mapfile -t versions < <(known_versions)
        if [ "${#versions[@]}" -eq 0 ]; then
            version=$(jq -r '.app_version // empty' "$STATUS_FILE" 2>/dev/null || true)
            [ -n "$version" ] && versions=("$version")
        fi
    fi
    if [ "${#versions[@]}" -eq 0 ]; then
        remove_work_dir "$run"
        fail rebuild "The chain's app version is unknown (no endpoint reachable, no VERSIONS file and no earlier sync status)"
    fi

    if [ -n "$CHAIN_HEIGHT" ]; then
        lag=$(( CHAIN_HEIGHT - expected ))
    fi

    # Where to start: the checkpoint of the last passed check, or genesis.
    local mode="full" from=1 idx=0 i full_at="$started" full_secs=0
    if [ "$FULL" = "true" ]; then
        echo "  Replaying from genesis (--full)."
    elif load_checkpoint "$expected"; then
        idx=-1
        for i in "${!versions[@]}"; do [ "${versions[$i]}" = "$CP_VERSION" ] && idx=$i; done
        if [ "$idx" -ge 0 ]; then
            mode="checkpoint"; from=$(( CP_HEIGHT + 1 )); full_at="$CP_FULL_AT"; full_secs="$CP_FULL_SECS"
            echo "  Starting from the checkpoint at block $CP_HEIGHT (last replay from genesis: $CP_FULL_AT)."
        else
            idx=0
            echo "  Replaying from genesis: the checkpoint's version $CP_VERSION is not in $VERSIONS_FILE."
        fi
    else
        echo "  Replaying from genesis: $CP_SKIP."
    fi

    # A replay from the checkpoint that fails is repeated from genesis before
    # anything is reported: the checkpoint is a copy of state on this
    # machine's disk, and only the replay from genesis says whether the
    # archive is at fault.
    local replay_ok=true checkpoint_error=""
    REPLAY_SEGMENTS="[]"; REPLAY_VERSION="${versions[$idx]}"
    : > "$log"
    t0=$(date +%s)
    while :; do
        if [ "$mode" = "checkpoint" ]; then
            # The checkpoint itself is only ever replaced by a passed check.
            cp -a "$CHECKPOINT_DIR/home" "$home"
            if [ "$CP_HEIGHT" -eq "$expected" ]; then
                echo "  The checkpoint already stands at block $expected: nothing to replay."
                end_height=$CP_HEIGHT; final_hash=$CP_HASH
                break
            fi
        else
            ensure_binary "${versions[0]}"
            if ! "$BINARY" init rebuild-check --chain-id "$CHAIN_ID" --home "$home" >> "$log" 2>&1; then
                remove_work_dir "$run"
                fail rebuild "sparkdreamd init failed, see $log"
            fi
            cp "$GENESIS_FILE" "$home/config/genesis.json"
        fi

        if replay_blocks "$home" "$idx" "$from"; then
            end_height=$(grep -a 'Replay complete' "$log" | tail -n 1 | sed -n 's/.*end_height=\([0-9]*\).*/\1/p')
            final_hash=$(grep -a 'Replay complete' "$log" | tail -n 1 | sed -n 's/.*final_app_hash=\([0-9A-Fa-f]*\).*/\1/p')
            break
        fi
        if [ "$mode" = "checkpoint" ]; then
            checkpoint_error="replay from the checkpoint at block $CP_HEIGHT failed after block $REPLAY_REACHED: $REPLAY_ERROR"
            echo "  WARNING: $checkpoint_error"
            echo "  Repeating from genesis."
            mv "$home" "$run/home-from-checkpoint"
            mode="full"; from=1; idx=0; full_at="$started"; REPLAY_SEGMENTS="[]"
            t0=$(date +%s)
            continue
        fi
        replay_ok=false
        break
    done
    version="$REPLAY_VERSION"
    elapsed=$(( $(date +%s) - t0 ))
    [ "$mode" = "full" ] && full_secs=$elapsed

    if [ "$replay_ok" != true ]; then
        write_json "$REBUILD_STATUS_FILE" --arg at "$(now_utc)" --arg started "$started" \
            --arg version "$version" --arg log "$log" --arg err "$REPLAY_ERROR" \
            --arg cperr "$checkpoint_error" \
            --argjson expected "$expected" --argjson reached "$REPLAY_REACHED" --argjson versions "$REPLAY_SEGMENTS" \
            '{finished_at: $at, started_at: $started, ok: false, mode: "full", app_version: $version,
              versions: $versions, expected_height: $expected, rebuilt_height: $reached,
              error: $err, checkpoint_error: $cperr, log: $log}'
        publish_status "$REBUILD_STATUS_FILE" rebuild-status.json
        PUBLISH_ON_FAIL=""
        fail rebuild "Replay failed after block $REPLAY_REACHED (work dir kept at $run): $REPLAY_ERROR"
    fi

    local ok=true error=""
    if [ "$end_height" != "$expected" ]; then
        ok=false; error="Replay ended at block ${end_height:-?}, the vault holds blocks to $expected"
    fi

    # The app hash after block N is recorded in the header of block N+1, so
    # the live chain can confirm the rebuilt state bit for bit.
    if [ "$ok" = true ] && [ -n "$RPC_URL" ]; then
        chain_hash=$(rpc "$RPC_URL/block?height=$(( expected + 1 ))" | jq -r '.result.block.header.app_hash // empty' 2>/dev/null || true)
        if [ -z "$chain_hash" ]; then
            network_check="unavailable"
        elif [ "$chain_hash" = "$final_hash" ]; then
            network_check="match"
        else
            network_check="MISMATCH"
            ok=false; error="Rebuilt app hash $final_hash differs from the chain's $chain_hash after block $expected"
        fi
    fi
    if [ "$ok" = true ] && [ "$lag" != "null" ] && [ "$lag" -gt "$REBUILD_MAX_LAG" ]; then
        ok=false; error="Rebuild succeeded, but the vault is $lag blocks behind the chain (limit $REBUILD_MAX_LAG): sync is not keeping up"
    fi
    # A checkpoint that failed is reported even when the replay from genesis
    # then passed: the archive is sound, this machine's copy of state was not.
    if [ "$ok" = true ] && [ -n "$checkpoint_error" ]; then
        notify "$CHAIN_ID rebuild check: checkpoint discarded" "The $checkpoint_error. The replay from genesis passed, so the archive is sound; check this machine's disk."
    fi

    local genesis_sha
    genesis_sha=$(sha256sum "$GENESIS_FILE" | cut -d' ' -f1)
    write_json "$REBUILD_STATUS_FILE" --arg at "$(now_utc)" --arg started "$started" \
        --arg version "$version" --arg log "$log" --arg err "$error" \
        --arg hash "$final_hash" --arg network "$network_check" \
        --arg genesis "$genesis_sha" --arg mode "$mode" --arg full_at "$full_at" \
        --arg cperr "$checkpoint_error" \
        --argjson ok "$ok" --argjson expected "$expected" --argjson versions "$REPLAY_SEGMENTS" \
        --argjson from "$from" --argjson full_secs "$full_secs" \
        --argjson full_every "$(full_interval_days "$full_secs")" \
        --argjson end "${end_height:-0}" --argjson elapsed "$elapsed" --argjson lag "$lag" \
        '{finished_at: $at, started_at: $started, ok: $ok, mode: $mode, app_version: $version,
          versions: $versions, replayed_from: $from, expected_height: $expected,
          rebuilt_height: $end, final_app_hash: $hash,
          network_check: $network, lag_blocks: $lag, replay_seconds: $elapsed,
          full_replay_at: $full_at, full_replay_seconds: $full_secs,
          full_replay_every_days: $full_every, genesis_sha256: $genesis, error: $err,
          checkpoint_error: $cperr, log: $log}'
    publish_status "$REBUILD_STATUS_FILE" rebuild-status.json
    PUBLISH_ON_FAIL=""

    if [ "$ok" != true ]; then
        fail rebuild "$error (work dir kept at $run)"
    fi

    # The rebuilt home becomes the checkpoint the next check starts from. It
    # is state every archived app hash agreed with; the last block's hash is
    # the one the network comparison above covers.
    mkdir -p "$run/checkpoint"
    mv "$home" "$run/checkpoint/home"
    write_json "$run/checkpoint/checkpoint.json" --arg at "$(now_utc)" --arg chain "$CHAIN_ID" \
        --arg version "$version" --arg hash "$final_hash" --arg network "$network_check" \
        --arg genesis "$genesis_sha" --arg full_at "$full_at" --argjson height "$end_height" \
        --argjson full_secs "$full_secs" \
        '{chain_id: $chain, height: $height, app_hash: $hash, app_version: $version,
          network_check: $network, genesis_sha256: $genesis, saved_at: $at,
          full_replay_at: $full_at, full_replay_seconds: $full_secs}'
    if [ -e "$CHECKPOINT_DIR" ]; then
        mv "$CHECKPOINT_DIR" "$run/checkpoint-old"
    fi
    mv "$run/checkpoint" "$CHECKPOINT_DIR"
    remove_work_dir "$run"

    # Keep the ten most recent rebuild logs, compressed.
    gzip -f "$log" && log="$log.gz"
    jq --arg log "$log" '.log = $log' "$REBUILD_STATUS_FILE" > "$REBUILD_STATUS_FILE.tmp" \
        && mv "$REBUILD_STATUS_FILE.tmp" "$REBUILD_STATUS_FILE"
    ls -1t "$LOG_DIR"/rebuild-*.log* 2>/dev/null | tail -n +11 | while read -r old; do rm -f "$old"; done

    echo "  OK: rebuilt blocks $from to $end_height in ${elapsed}s, app hash $final_hash (network check: $network_check)."
    echo "  Checkpoint saved at block $end_height (next replay from genesis: $(full_interval_days "$full_secs") days after $full_at)."
    if [ "$NOTIFY_SUCCESS" = "true" ]; then
        notify "$CHAIN_ID rebuild check passed" "Blocks $from to $end_height replayed in ${elapsed}s; network check: $network_check."
    fi
}

# ---------------------------------------------------------------------------
# rebuild --from-arweave
# ---------------------------------------------------------------------------
cmd_rebuild_arweave() {
    local copy="$VAULT_DIR/arweave-copy" worker="$ARCHIVEWORKER_BIN" out
    local -a start=() args=()
    if [ -z "$worker" ]; then
        worker="$BIN_DIR/archiveworker"
        [ -x "$worker" ] || worker=$(command -v archiveworker 2>/dev/null || true)
    fi
    [ -n "$worker" ] && [ -x "$worker" ] \
        || fail rebuild "archiveworker not found: set ARCHIVEWORKER_BIN, or put the binary at $BIN_DIR/archiveworker"
    if [ -n "$ARCHIVER_OPERATOR" ] && [ -n "$LCD_URL" ]; then
        start=(-operator "$ARCHIVER_OPERATOR" -lcd "$LCD_URL")
    elif [ -n "$ARWEAVE_OWNER" ]; then
        start=(-owner "$ARWEAVE_OWNER")
    else
        fail rebuild "rebuild --from-arweave needs ARWEAVE_OWNER, or ARCHIVER_OPERATOR and LCD_URL"
    fi

    mkdir -p "$copy" "$BIN_DIR"
    echo "[$(now_utc)] fetching the Arweave copy of $CHAIN_ID into $copy"
    if ! out=$("$worker" fetch -chain-id "$CHAIN_ID" -gateway "$ARWEAVE_GATEWAY" "${start[@]}" -dir "$copy" 2>&1); then
        echo "$out" | tail -n 20
        fail rebuild "The Arweave copy could not be fetched and checked: $(echo "$out" | tail -n 1)"
    fi
    echo "$out" | tail -n 1 | sed 's/^/  /'

    # The copy is a vault of its own. It shares this vault's binaries.
    [ -e "$copy/bin" ] || ln -s "$BIN_DIR" "$copy/bin"
    [ "$FULL" = "true" ] && args=(--full)
    export CHAIN_ID RPC_URLS NETWORK SRC_REPO SPARKDREAMD_BIN TAIL REBUILD_FULL_DAYS REBUILD_FULL_MAX_DAYS \
        NTFY_URL NTFY_TOKEN NOTIFY_SUCCESS
    # The copy's result is its own: it must not replace the vault's published one.
    VAULT_DIR="$copy" REBUILD_MAX_LAG="$ARWEAVE_MAX_LAG" STATUS_S3_BUCKET="" exec "$0" rebuild "${args[@]}"
}

# ---------------------------------------------------------------------------
# status
# ---------------------------------------------------------------------------
cmd_status() {
    echo "Vault: $VAULT_DIR ($CHAIN_ID)"
    echo ""
    echo "Last sync:"
    if [ -f "$STATUS_FILE" ]; then jq . "$STATUS_FILE"; else echo "  (never)"; fi
    echo ""
    echo "Last rebuild check:"
    if [ -f "$REBUILD_STATUS_FILE" ]; then jq . "$REBUILD_STATUS_FILE"; else echo "  (never)"; fi
    echo ""
    echo "Checkpoint:"
    if [ -f "$CHECKPOINT_FILE" ]; then jq . "$CHECKPOINT_FILE"; else echo "  (none)"; fi
    if [ -f "$VAULT_DIR/arweave-copy/rebuild-status.json" ]; then
        echo ""
        echo "Last rebuild check of the Arweave copy:"
        jq . "$VAULT_DIR/arweave-copy/rebuild-status.json"
    fi
}

case "$COMMAND" in
    sync) cmd_sync ;;
    verify) cmd_verify ;;
    rebuild) if [ "$FROM_ARWEAVE" = "true" ]; then cmd_rebuild_arweave; else cmd_rebuild; fi ;;
    status) cmd_status ;;
esac
