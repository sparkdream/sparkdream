#!/bin/bash
#
# Unit test for the rebuild check of archive-mirror.sh: replaying across a
# chain upgrade with the versions listed in VERSIONS, and starting from the
# checkpoint of the last passed check.
#
# No chain, no network: the vault holds synthetic archives and bin/ holds
# stand-ins for sparkdreamd that behave as the real one does where the script
# looks (init, version, replay-from-archive resuming from the home's height,
# a halt at an upgrade height with data/upgrade-info.json written, an app
# hash failure when a version replays blocks older than itself). The RPC
# endpoint does not resolve, so every check runs without the network
# comparison.
#
source "$(dirname "$0")/helpers.sh"

echo "=== Archive Mirror Rebuild Test ==="
echo ""

MIRROR="$SCRIPTS_DIR/archive-mirror.sh"
TEST_DIR=$(mktemp -d)
trap 'find "$TEST_DIR" -depth -delete' EXIT

# write_blocks <vault> <from> <to> — a complete range of synthetic blocks.
write_blocks() {
    local vault="$1" from="$2" to="$3" h
    for h in $(seq "$from" "$to"); do
        echo "{\"block_id\":{\"hash\":\"H$h\"},\"block\":{\"header\":{\"height\":\"$h\"}},\"block_results\":{\"height\":\"$h\"}}"
    done | gzip > "$vault/blocks_${from}_to_${to}.jsonl.gz"
}

# stub <vault> <version> <first height it can replay> <upgrade height it halts at, 0 = none>
#      [<height whose block it cannot apply, 0 = none>]
stub() {
    local vault="$1" version="$2" first="$3" halt="$4" bad="${5:-0}"
    mkdir -p "$vault/bin"
    cat > "$vault/bin/sparkdreamd-$version" <<EOF
#!/bin/bash
VERSION=$version; FIRST=$first; HALT=$halt; BAD=$bad
EOF
    cat >> "$vault/bin/sparkdreamd-$version" <<'EOF'
cmd="$1"; shift
home=""; dir=""
while [ $# -gt 0 ]; do
    case "$1" in
        --home) home="$2"; shift 2 ;;
        --archive-dir) dir="$2"; shift 2 ;;
        *) shift ;;
    esac
done
case "$cmd" in
    version) echo "$VERSION" ;;
    init) mkdir -p "$home/config" "$home/data"; echo 0 > "$home/data/height" ;;
    replay-from-archive)
        [ -f "$home/data/corrupt" ] && { echo "failed to load state: corrupt database"; exit 1; }
        h=$(cat "$home/data/height")
        last=$(ls "$dir" | sed -n 's/^blocks_[0-9]*_to_\([0-9]*\)\..*/\1/p' | sort -n | tail -n 1)
        while [ "$h" -lt "$last" ]; do
            next=$(( h + 1 ))
            if [ "$next" -lt "$FIRST" ] || [ "$next" -eq "$BAD" ]; then
                echo "failed to apply block $(( next + 1 )): wrong Block.Header.AppHash.  Expected AA, got BB"
                exit 1
            fi
            if [ "$HALT" -gt 0 ] && [ "$next" -ge "$HALT" ]; then
                echo "{\"name\":\"test-upgrade\",\"height\":$HALT}" > "$home/data/upgrade-info.json"
                echo "ERR UPGRADE \"test-upgrade\" NEEDED at height: $HALT"
                exit 1
            fi
            h=$next
            echo "$h" > "$home/data/height"
            echo "INF committed state block_app_hash=AB$h height=$h module=state"
        done
        echo "INF Replay complete end_height=$h final_app_hash=AB$h"
        ;;
esac
EOF
    chmod +x "$vault/bin/sparkdreamd-$version"
}

# new_vault <name> — a vault of blocks 1 to 10 on a chain that upgraded from
# v1 to v2 at block 8.
new_vault() {
    local vault="$TEST_DIR/$1"
    mkdir -p "$vault"
    echo '{"chain_id":"mirror-test-1"}' > "$vault/genesis.json"
    write_blocks "$vault" 1 10
    stub "$vault" v1 1 8
    stub "$vault" v2 8 0
    echo "$vault"
}

# rebuild <vault> [args...] — runs the check; output in $OUT, status in $RC.
rebuild() {
    local vault="$1"; shift
    RC=0
    OUT=$(VAULT_DIR="$vault" CHAIN_ID=mirror-test-1 RPC_URLS="http://rpc.invalid" \
        SPARKDREAMD_BIN="" NTFY_URL="" bash "$MIRROR" rebuild "$@" 2>&1) || RC=$?
}

status() { jq -r "$2" "$1/rebuild-status.json"; }

expect() {
    # expect <description> <actual> <wanted>
    if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got '$2', wanted '$3')"; echo "$OUT" | sed 's/^/    /'; fi
}

# -------------------------------------------------------------------------
# Replay across an upgrade
# -------------------------------------------------------------------------
V=$(new_vault upgraded)
printf 'v1 0\nv2 8\n' > "$V/VERSIONS"
rebuild "$V"
expect "a chain that upgraded rebuilds" "$RC" 0
expect "each version replays its own blocks" \
    "$(status "$V" '.versions | map("\(.version)@\(.from_height)") | join(" ")')" "v1@1 v2@8"
expect "the rebuild reaches the vault's tip" "$(status "$V" '.rebuilt_height')" 10
expect "the first check replays from genesis" "$(status "$V" '.mode')" full
expect "a passed check leaves a checkpoint" "$(jq -r '.height' "$V/checkpoint/checkpoint.json" 2>/dev/null)" 10
expect "the work directory is removed" "$(ls "$V/rebuild" | wc -l)" 0

# -------------------------------------------------------------------------
# Checkpoints
# -------------------------------------------------------------------------
write_blocks "$V" 11 15
rebuild "$V"
expect "the next check passes" "$RC" 0
expect "it starts from the checkpoint" "$(status "$V" '.mode') $(status "$V" '.replayed_from')" "checkpoint 11"
expect "it reaches the new tip" "$(status "$V" '.rebuilt_height')" 15
expect "the checkpoint moves up" "$(jq -r '.height' "$V/checkpoint/checkpoint.json")" 15
expect "the replay from genesis keeps its date" \
    "$(jq -r '.full_replay_at' "$V/checkpoint/checkpoint.json")" "$(status "$V" '.full_replay_at')"

rebuild "$V"
expect "a check with no new blocks passes" "$RC $(status "$V" '.ok') $(status "$V" '.rebuilt_height')" "0 true 15"

rebuild "$V" --full
expect "--full replays from genesis" "$RC $(status "$V" '.mode') $(status "$V" '.replayed_from')" "0 full 1"

write_blocks "$V" 16 20
RC=0
OUT=$(VAULT_DIR="$V" CHAIN_ID=mirror-test-1 RPC_URLS="http://rpc.invalid" REBUILD_FULL_DAYS=0 \
    bash "$MIRROR" rebuild 2>&1) || RC=$?
expect "an old replay from genesis is repeated" "$RC $(status "$V" '.mode')" "0 full"

# How often a replay from genesis is due follows from how long the last one
# took: 180 times its duration, between 90 days and a year.
# aged <vault> <days since the replay from genesis> <seconds it took>
aged() {
    jq --arg at "$(date -u -d "$2 days ago" +%Y-%m-%dT%H:%M:%SZ)" --argjson secs "$3" \
        '.full_replay_at = $at | .full_replay_seconds = $secs' "$1/checkpoint/checkpoint.json" > "$1/checkpoint.tmp"
    mv "$1/checkpoint.tmp" "$1/checkpoint/checkpoint.json"
}
aged "$V" 80 60
rebuild "$V"
expect "a quick replay from genesis is not repeated before 90 days" "$RC $(status "$V" '.mode')" "0 checkpoint"
aged "$V" 100 60
rebuild "$V"
expect "it is repeated after 90 days" "$RC $(status "$V" '.mode')" "0 full"
aged "$V" 100 86400
rebuild "$V"
expect "a replay that took a day is not repeated after 100 days" \
    "$RC $(status "$V" '.mode') $(status "$V" '.full_replay_every_days')" "0 checkpoint 180"
expect "the checkpoint keeps how long it took" "$(jq -r '.full_replay_seconds' "$V/checkpoint/checkpoint.json")" 86400
aged "$V" 200 86400
rebuild "$V"
expect "it is repeated after 180 days" "$RC $(status "$V" '.mode')" "0 full"
aged "$V" 300 864000
rebuild "$V"
expect "a replay that took ten days waits a year at most" "$RC $(status "$V" '.mode')" "0 checkpoint"
aged "$V" 370 864000
rebuild "$V"
expect "and is repeated after a year" "$RC $(status "$V" '.mode')" "0 full"

# A damaged checkpoint: the check falls back to genesis and still passes.
write_blocks "$V" 21 25
touch "$V/checkpoint/home/data/corrupt"
rebuild "$V"
expect "a damaged checkpoint does not fail the check" "$RC $(status "$V" '.ok')" "0 true"
expect "the check was repeated from genesis" "$(status "$V" '.mode') $(status "$V" '.rebuilt_height')" "full 25"
expect "the status says the checkpoint failed" \
    "$(status "$V" '.checkpoint_error | test("corrupt database")')" true
expect "the new checkpoint is sound" \
    "$([ -f "$V/checkpoint/home/data/corrupt" ] && echo damaged || echo sound) $(jq -r '.height' "$V/checkpoint/checkpoint.json")" "sound 25"

# A checkpoint taken on another genesis is not used.
echo '{"chain_id":"mirror-test-1","other":true}' > "$V/genesis.json"
write_blocks "$V" 26 30
rebuild "$V"
expect "a checkpoint of another genesis is ignored" "$RC $(status "$V" '.mode')" "0 full"

# -------------------------------------------------------------------------
# The Arweave copy (rebuild --from-arweave)
# -------------------------------------------------------------------------
# A stand-in for archiveworker: `fetch` lays out the copy it is told to serve
# as a vault in -dir, as the real one does after checking every range.
V=$(new_vault arweave)
printf 'v1 0\nv2 8\n' > "$V/VERSIONS"
SERVED="$TEST_DIR/served"
mkdir -p "$SERVED"
cp "$V/genesis.json" "$V/blocks_1_to_10.jsonl.gz" "$V/VERSIONS" "$SERVED/"
( cd "$SERVED" && sha256sum blocks_1_to_10.jsonl.gz > SHA256SUMS )
cat > "$V/bin/archiveworker" <<STUB
#!/bin/bash
[ "\$1" = fetch ] || exit 2
echo "\$*" > "$TEST_DIR/worker.args"
[ -f "$TEST_DIR/worker.fail" ] && { echo "range 1 to 10: the gateway serves bytes with another hash"; exit 1; }
dir=""
while [ \$# -gt 0 ]; do [ "\$1" = -dir ] && dir="\$2"; shift; done
cp "$SERVED"/* "\$dir/"
echo "fetched blocks 1 to 10 into \$dir"
STUB
chmod +x "$V/bin/archiveworker"
# The vault itself is ahead of the copy and holds something the copy does
# not: only the copy's blocks may be replayed.
write_blocks "$V" 11 15

# from_arweave <vault> [VAR=value...] [-- args...] — the check on the copy.
from_arweave() {
    local vault="$1"; shift
    local -a vars=()
    while [ $# -gt 0 ] && [ "$1" != "--" ]; do vars+=("$1"); shift; done
    [ "$1" = "--" ] && shift
    RC=0
    OUT=$(env VAULT_DIR="$vault" CHAIN_ID=mirror-test-1 RPC_URLS="http://rpc.invalid" SPARKDREAMD_BIN="" NTFY_URL="" \
        "${vars[@]}" bash "$MIRROR" rebuild --from-arweave "$@" 2>&1) || RC=$?
}

from_arweave "$V"
expect "without a wallet or an operator it refuses" "$RC" 1
from_arweave "$V" ARWEAVE_OWNER=owner-address
expect "the Arweave copy rebuilds" "$RC $(status "$V/arweave-copy" '.ok')" "0 true"
expect "only the copy's blocks are replayed" "$(status "$V/arweave-copy" '.rebuilt_height')" 10
expect "each version replays its own blocks" \
    "$(status "$V/arweave-copy" '.versions | map("\(.version)@\(.from_height)") | join(" ")')" "v1@1 v2@8"
expect "the copy is asked for by owner and chain" \
    "$(grep -c -- '-chain-id mirror-test-1 .*-owner owner-address' "$TEST_DIR/worker.args")" 1
expect "the vault's own results are untouched" "$([ -e "$V/rebuild-status.json" ] && echo written || echo none)" none
expect "the copy keeps its own checkpoint" "$(jq -r '.height' "$V/arweave-copy/checkpoint/checkpoint.json" 2>/dev/null)" 10

from_arweave "$V" ARCHIVER_OPERATOR=operator-address LCD_URL=http://lcd.invalid -- --full
expect "the copy can be found from the operator's checkpoint" \
    "$RC $(grep -c -- '-operator operator-address -lcd http://lcd.invalid' "$TEST_DIR/worker.args") $(status "$V/arweave-copy" '.mode')" "0 1 full"

touch "$TEST_DIR/worker.fail"
from_arweave "$V" ARWEAVE_OWNER=owner-address
expect "a copy that does not check out fails the rebuild" \
    "$RC $(echo "$OUT" | grep -c 'could not be fetched and checked')" "1 1"

# -------------------------------------------------------------------------
# Failures
# -------------------------------------------------------------------------
V=$(new_vault newest-only)
printf 'v2 8\n' > "$V/VERSIONS"
rebuild "$V"
expect "replaying old blocks with the newest version fails" "$RC $(status "$V" '.ok')" "1 false"
expect "the error is the app hash" "$(status "$V" '.error | test("AppHash")')" true
expect "a failed check leaves no checkpoint" "$([ -e "$V/checkpoint" ] && echo yes || echo no)" no

V=$(new_vault missing-version)
printf 'v1 0\n' > "$V/VERSIONS"
rebuild "$V"
expect "an upgrade no listed version carries fails" "$RC $(status "$V" '.ok')" "1 false"
expect "the error names the upgrade and the height" \
    "$(status "$V" '.error | test("upgraded at block 8 \\(.test-upgrade.\\).*no version after v1")')" true
expect "the status says how far it got" "$(status "$V" '.rebuilt_height')" 7

# A failure after the upgrade is not taken for another upgrade halt.
V=$(new_vault bad-after-upgrade)
printf 'v1 0\nv2 8\nv3 9\n' > "$V/VERSIONS"
stub "$V" v2 8 0 9
stub "$V" v3 9 0
rebuild "$V"
expect "an app hash failure after an upgrade fails the check" "$RC $(status "$V" '.error | test("AppHash")')" "1 true"
expect "no later version is tried on it" \
    "$(status "$V" '.versions | map(.version) | join(" ")')" "v1 v2"

finish
