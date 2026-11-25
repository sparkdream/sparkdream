#!/bin/bash

echo "--- TESTING: CHAIN ARCHIVER (chain-archiver type, cmd/archiveworker against the chain) ---"
# deploy/docs/archival-strategy.md, "Chain archiver". Builds a vault from
# this chain's own blocks with block-archiver, registers an archiver, and
# runs the worker's own code against the chain: real queries, a real
# MsgSubmitCheckpoint signed with a session key, and a stand-in for the
# Arweave gateway (no AR is spent). The worker's test then reads the archive
# back starting from the checkpoint on the chain and compares the last block
# of every range with the chain's.
# The liveness report needs checkpoint_max_lag_blocks (~2 days) to elapse; it
# is covered by x/service/keeper/checkpoints_test.go.

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
PROJECT_ROOT="$( cd "$SCRIPT_DIR/../.." && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    exit 1
fi
source "$SCRIPT_DIR/.test_env"

SERVICE_TYPE="chain-archiver"
TXFLAGS="--chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json"

wait_for_tx() {
    local ATTEMPT=0
    while [ $ATTEMPT -lt 20 ]; do
        RESULT=$($BINARY q tx $1 --output json 2>&1)
        if echo "$RESULT" | jq -e '.code' > /dev/null 2>&1; then
            echo "$RESULT"
            return 0
        fi
        ATTEMPT=$((ATTEMPT + 1))
        sleep 1
    done
    return 1
}

submit_and_wait() {
    local TX_RES="$1"
    TXHASH=$(echo "$TX_RES" | jq -r '.txhash' 2>/dev/null)
    if [ -z "$TXHASH" ] || [ "$TXHASH" == "null" ]; then
        TX_RESULT="$TX_RES"
        return 1
    fi
    if [ "$(echo "$TX_RES" | jq -r '.code // "0"')" != "0" ]; then
        TX_RESULT="$TX_RES"
        return 0
    fi
    TX_RESULT=$(wait_for_tx "$TXHASH")
}
tx_code() { echo "$1" | jq -r '.code // "1"' 2>/dev/null; }
raw_log() { echo "$1" | jq -r '.raw_log // empty' 2>/dev/null | head -c 400; }

FAIL_COUNT=0
pass() { echo "  [ OK ] $1"; }
fail() { echo "  [FAIL] $1"; FAIL_COUNT=$((FAIL_COUNT + 1)); }
finish() {
    echo ""
    if [ "$FAIL_COUNT" -eq 0 ]; then
        echo "Chain archiver tests: all passed"
        exit 0
    fi
    echo "Chain archiver tests: $FAIL_COUNT failed"
    exit 1
}

WORK=$(mktemp -d)
worker_go() { (cd "$PROJECT_ROOT" && go test -count=1 -v -run "$1" ./cmd/archiveworker/ 2>&1); }

# This suite's node (run_parallel.sh offsets the ports).
NODE_HOME="${CHAIN_HOME:-$HOME/.sparkdream}"
API_ADDR=$(sed -n '/^\[api\]/,/^\[[a-z]/p' "$NODE_HOME/config/app.toml" | grep -E '^[[:space:]]*address[[:space:]]*=' | head -1 | sed 's|.*tcp://||' | tr -d '"')
LCD="http://${API_ADDR/0.0.0.0/127.0.0.1}"
RPC_ADDR=$(sed -n '/^\[rpc\]/,/^\[[a-z]/p' "$NODE_HOME/config/config.toml" | grep -E '^[[:space:]]*laddr[[:space:]]*=' | head -1 | sed 's|.*tcp://||' | tr -d '"')
RPC="http://${RPC_ADDR/0.0.0.0/127.0.0.1}"
echo "  REST endpoint: $LCD, RPC endpoint: $RPC"

# ========================================================================
# PART 1: the chain-archiver type is seeded at genesis
# ========================================================================
echo "--- PART 1: chain-archiver service type ---"
CFG=$($BINARY query service service-type "$SERVICE_TYPE" --output json 2>&1)
LAG=$(echo "$CFG" | jq -r '.config.checkpoint_max_lag_blocks // "0"' 2>/dev/null)
ENABLED=$(echo "$CFG" | jq -r '.config.enabled // false' 2>/dev/null)
QUORUM=$(echo "$CFG" | jq -r '.config.attestation_quorum // "0"' 2>/dev/null)
ACTION=$(echo "$CFG" | jq -r '.config.report_timeout_action // "REPORT_TIMEOUT_ACTION_DISMISS"' 2>/dev/null)
MIN_BOND=$(echo "$CFG" | jq -r '.config.min_bond_amount // empty' 2>/dev/null)
if [ "$ENABLED" == "true" ] && [ "${LAG:-0}" -gt 20000 ] && [ "$QUORUM" == "0" ] &&
   [ "$ACTION" == "REPORT_TIMEOUT_ACTION_DISMISS" ] && [ "$MIN_BOND" == "100000000" ]; then
    pass "chain-archiver enabled: checkpoint_max_lag_blocks=$LAG, min_bond=$MIN_BOND, no attestations, reports dismiss"
else
    fail "chain-archiver config (a snapshot taken before the type existed needs /save-setup): $(echo "$CFG" | head -c 400)"
    finish
fi

# ========================================================================
# PART 2: a vault of this chain's blocks
# ========================================================================
echo "--- PART 2: build a vault from the chain ---"
VAULT="$WORK/vault"
mkdir -p "$VAULT"
H=$($BINARY status --node "tcp://${RPC#http://}" 2>/dev/null | jq -r '.sync_info.latest_block_height')
# Three ranges: the first, one that names it, one that names that.
BATCH=$(( H / 3 ))
if [ "$BATCH" -lt 1 ]; then
    fail "the chain is at block $H, too short to cut three ranges"
    finish
fi
if OUT=$(RPC_URL="$RPC" OUTPUT_DIR="$VAULT" BATCH_SIZE="$BATCH" SLEEP_MS=0 bash "$PROJECT_ROOT/deploy/scripts/block-archiver.sh" 2>&1); then
    :
else
    fail "block-archiver: $(echo "$OUT" | tail -5)"
    finish
fi
cp "$NODE_HOME/config/genesis.json" "$VAULT/genesis.json"
echo "$($BINARY version 2>&1 | head -1) 0" > "$VAULT/VERSIONS"
( cd "$VAULT" && for f in blocks_*.jsonl.gz; do case "$f" in *.partial.*) ;; *) sha256sum "$f" ;; esac; done > SHA256SUMS )
RANGES=$(wc -l < "$VAULT/SHA256SUMS")
TOP=$(( BATCH * RANGES ))
if [ "$RANGES" -ge 3 ]; then
    pass "vault: $RANGES ranges of $BATCH blocks, blocks 1 to $TOP"
else
    fail "vault holds $RANGES ranges: $(ls "$VAULT")"
    finish
fi

# ========================================================================
# PART 3: register the archiver with its Arweave wallet, session key
# ========================================================================
echo "--- PART 3: register the archiver ---"
OUT=$(ARW_LIVE_WALLET_OUT="$WORK/wallet.json" worker_go 'TestLiveWallet$')
if [ ! -s "$WORK/wallet.json.address" ]; then
    fail "creating the wallet: $(echo "$OUT" | tail -5)"
    finish
fi
WALLET_ADDR=$(cat "$WORK/wallet.json.address")

OP_NAME="archiver-$(date +%s)"
$BINARY keys add "$OP_NAME" --keyring-backend test --output json > /dev/null 2>&1
OP_ADDR=$($BINARY keys show "$OP_NAME" -a --keyring-backend test)
submit_and_wait "$($BINARY tx bank send alice "$OP_ADDR" $(( MIN_BOND + 10000000 ))${BOND_DENOM} $TXFLAGS 2>&1)"

META=$(printf '{"v":1,"backend":"arweave","wallets":["%s"]}' "$WALLET_ADDR" | base64 -w0)
submit_and_wait "$($BINARY tx service register-operator "$SERVICE_TYPE" "$COMMONS_POLICY" "$MIN_BOND" "$META" --from "$OP_NAME" $TXFLAGS 2>&1)"
if [ "$(tx_code "$TX_RESULT")" == "0" ]; then
    pass "archiver registered under $SERVICE_TYPE with its Arweave wallet in the metadata"
else
    fail "register-operator: $(raw_log "$TX_RESULT")"
    finish
fi

KEY_NAME="archiverkey-$(date +%s)"
$BINARY keys add "$KEY_NAME" --keyring-backend test --output json 2>/dev/null | jq -r '.mnemonic' > "$WORK/session.key"
KEY_ADDR=$($BINARY keys show "$KEY_NAME" -a --keyring-backend test)
submit_and_wait "$($BINARY tx bank send alice "$KEY_ADDR" 1000000${BOND_DENOM} $TXFLAGS 2>&1)"
EXP=$(date -u -d "+2 hours" +"%Y-%m-%dT%H:%M:%SZ")
submit_and_wait "$($BINARY tx session create-session "$KEY_ADDR" "/sparkdream.service.v1.MsgSubmitCheckpoint" "5000000${BOND_DENOM}" "$EXP" 100 --from "$OP_NAME" $TXFLAGS 2>&1)"
if [ "$(tx_code "$TX_RESULT")" == "0" ]; then
    pass "the archiver gives its worker a session key for MsgSubmitCheckpoint"
else
    fail "create-session: $(raw_log "$TX_RESULT")"
    finish
fi

if $BINARY query service checkpoint "$OP_ADDR" "$SERVICE_TYPE" --output json > /dev/null 2>&1; then
    fail "the archiver has a checkpoint before the worker ran"
fi

# ========================================================================
# PART 4: the worker uploads, links and checkpoints
# ========================================================================
echo "--- PART 4: the worker archives and checkpoints ---"
OUT=$(ARW_LIVE_LCD="$LCD" ARW_LIVE_CHAIN_ID="$CHAIN_ID" ARW_LIVE_DENOM="$BOND_DENOM" \
      ARW_LIVE_VAULT="$VAULT" ARW_LIVE_WALLET="$WORK/wallet.json" ARW_LIVE_OUT="$WORK" \
      ARW_LIVE_SESSION_KEY_FILE="$WORK/session.key" ARW_LIVE_GRANTER="$OP_ADDR" worker_go 'TestLiveChain$')
if echo "$OUT" | grep -q '^ok'; then
    pass "the worker ran against the chain and read its archive back from the checkpoint"
else
    fail "worker run: $(echo "$OUT" | tail -40)"
fi

CP=$($BINARY query service checkpoint "$OP_ADDR" "$SERVICE_TYPE" --output json 2>&1)
CP_HEIGHT=$(echo "$CP" | jq -r '.checkpoint.height // "0"' 2>/dev/null)
CP_ROOT=$(echo "$CP" | jq -r '.checkpoint.root // ""' 2>/dev/null)
# The root is the newest range's Arweave transaction id: the same 32 bytes,
# base64 on the chain and base64url without padding on Arweave.
CP_ID=$(printf '%s' "$CP_ROOT" | tr '+/' '-_' | tr -d '=')
if [ "$CP_HEIGHT" == "$TOP" ] && [ -s "$WORK/newest" ] && [ "$CP_ID" == "$(cat "$WORK/newest")" ]; then
    pass "checkpoint on chain: height $CP_HEIGHT, root = the newest range's transaction id"
else
    fail "checkpoint: height=$CP_HEIGHT (want $TOP) id=$CP_ID newest=$(cat "$WORK/newest" 2>/dev/null) $(echo "$CP" | head -c 200)"
fi

FETCHED=$(ls "$WORK/fetched"/blocks_*.jsonl.gz 2>/dev/null | wc -l)
if [ "$FETCHED" == "$RANGES" ] && cmp -s "$WORK/fetched/genesis.json" "$VAULT/genesis.json" &&
   ( cd "$WORK/fetched" && sha256sum -c --quiet SHA256SUMS > /dev/null 2>&1 ) &&
   diff -q <(sort "$WORK/fetched/SHA256SUMS") <(sort "$VAULT/SHA256SUMS") > /dev/null; then
    pass "the archive read back from the checkpoint is the vault: $FETCHED ranges and the genesis"
else
    fail "fetched archive differs from the vault ($FETCHED of $RANGES ranges)"
fi

LIST=$($BINARY query service checkpoints-by-service-type "$SERVICE_TYPE" --output json 2>&1)
if echo "$LIST" | jq -e --arg op "$OP_ADDR" '.checkpoints[] | select(.operator == $op)' > /dev/null 2>&1; then
    pass "checkpoints-by-service-type lists the archiver"
else
    fail "checkpoints-by-service-type: $(echo "$LIST" | head -c 300)"
fi

finish
