#!/bin/bash

echo "--- TESTING: CHAIN ARCHIVER (chain-archiver type, cmd/archiveworker against the chain) ---"
# deploy/docs/archival-strategy.md, "Chain archiver". Builds a vault from
# this chain's own blocks with block-archiver, registers an archiver, and
# runs the worker's own code against the chain: real queries, a real
# MsgSubmitCheckpoint signed with a session key, and a stand-in for the
# Arweave gateway (no AR is spent). The worker's test then reads the archive
# back starting from the checkpoint on the chain and compares the last block
# of every range with the chain's.
# The type sets no checkpoint_max_lag_blocks (archiving is best effort), so
# no liveness report is filed; the liveness mechanism itself is covered by
# x/service/keeper/checkpoints_test.go.
#
# The archiver's controller is the Technical Operations Committee. The last
# part files a report against the archiver and has that committee answer it
# by proposal, which it can only do with MsgResolveReport on its list: before
# the committee held the message, such a report could only time out.

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
PROJECT_ROOT="$( cd "$SCRIPT_DIR/../.." && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    exit 1
fi
source "$SCRIPT_DIR/.test_env"
source "$SCRIPT_DIR/../lib/ops_committee.sh"

SERVICE_TYPE="chain-archiver"
CONTROLLER_NAME="Technical Operations Committee"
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
if [ "$ENABLED" == "true" ] && [ "${LAG:-0}" == "0" ] && [ "$QUORUM" == "0" ] &&
   [ "$ACTION" == "REPORT_TIMEOUT_ACTION_DISMISS" ] && [ "$MIN_BOND" == "100000000" ]; then
    pass "chain-archiver enabled: no liveness limit, min_bond=$MIN_BOND, no attestations, reports dismiss"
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

# The controller: the committee that answers for the chain's own
# infrastructure operators.
CONTROLLER=$($BINARY query commons get-group "$CONTROLLER_NAME" --output json 2>/dev/null | jq -r '.group.policy_address // empty')
if [ -z "$CONTROLLER" ]; then
    fail "no $CONTROLLER_NAME on this chain"
    finish
fi
CONTROLLER_MSGS=$($BINARY query commons get-policy-permissions "$CONTROLLER" --output json 2>/dev/null | jq -r '.policy_permissions.allowed_messages[]?')
if echo "$CONTROLLER_MSGS" | grep -qx "/sparkdream.service.v1.MsgResolveReport" &&
   echo "$CONTROLLER_MSGS" | grep -qx "/sparkdream.service.v1.MsgResolveReportByJury"; then
    pass "the $CONTROLLER_NAME holds the two messages a controller needs"
else
    fail "the $CONTROLLER_NAME lacks MsgResolveReport or MsgResolveReportByJury (a snapshot taken before they were granted needs /save-setup)"
fi

META=$(printf '{"v":1,"backend":"arweave","wallets":["%s"]}' "$WALLET_ADDR" | base64 -w0)
submit_and_wait "$($BINARY tx service register-operator "$SERVICE_TYPE" "$CONTROLLER" "$MIN_BOND" "$META" --from "$OP_NAME" $TXFLAGS 2>&1)"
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

# ========================================================================
# PART 5: the controller answers a report against the archiver
# ========================================================================
echo "--- PART 5: the $CONTROLLER_NAME answers a report ---"
REGISTERED=$($BINARY query service operator "$OP_ADDR" "$SERVICE_TYPE" --output json 2>/dev/null | jq -r '.operator.controller // empty')
if [ "$REGISTERED" == "$CONTROLLER" ]; then
    pass "the archiver's controller is the $CONTROLLER_NAME"
else
    fail "the archiver's controller is $REGISTERED, want $CONTROLLER"
fi

# reporter1 is a member outside the controller group (a member of it may
# not report its operators). The report costs a refundable deposit.
DEPOSIT=$($BINARY query service params --output json 2>/dev/null | jq -r '.params.report_deposit_amount // "0"')
submit_and_wait "$($BINARY tx bank send alice "$REPORTER1_ADDR" $(( DEPOSIT + 1000000 ))${BOND_DENOM} $TXFLAGS 2>&1)"
submit_and_wait "$($BINARY tx service report-operator "$OP_ADDR" "$SERVICE_TYPE" "e2e: a range does not verify" --from reporter1 $TXFLAGS 2>&1)"
REPORT_ID=$(echo "$TX_RESULT" | jq -r '.events[]? | select(.type=="service.report_filed").attributes[]? | select(.key=="report_id").value' 2>/dev/null | tr -d '"' | head -1)
if [ "$(tx_code "$TX_RESULT")" == "0" ] && [ -n "$REPORT_ID" ]; then
    pass "report $REPORT_ID filed against the archiver"
else
    fail "report-operator: $(raw_log "$TX_RESULT")"
    finish
fi

# The committee dismisses it by proposal (alice is its one e2e member). The
# proposal is refused at submission unless MsgResolveReport is on the
# committee's list, and the handler takes it only from the operator's
# controller.
SAVED_COMMITTEE=$OPS_COMMITTEE_NAME
OPS_COMMITTEE_NAME=$CONTROLLER_NAME
if ops_committee_exec "$(jq -nc --arg id "$REPORT_ID" \
    '{"@type":"/sparkdream.service.v1.MsgResolveReport",report_id:$id,verdict:"RESOLVE_VERDICT_T1_DISMISS",slash_bps:0}')" controller; then
    STATUS=$($BINARY query service report "$REPORT_ID" --output json 2>/dev/null | jq -r '.report.status // empty')
    BOND=$($BINARY query service operator "$OP_ADDR" "$SERVICE_TYPE" --output json 2>/dev/null | jq -r '.operator.bond_amount // "0"')
    if [ "$STATUS" == "REPORT_STATUS_RESOLVED_T1" ] && [ "$BOND" == "$MIN_BOND" ]; then
        pass "the committee dismissed the report by proposal: status $STATUS, bond untouched"
    else
        fail "after the committee's proposal: status=$STATUS bond=$BOND (want RESOLVED_T1, $MIN_BOND)"
    fi
else
    fail "the $CONTROLLER_NAME could not resolve the report: $OPS_COMMITTEE_ERROR"
fi
OPS_COMMITTEE_NAME=$SAVED_COMMITTEE

# Another group cannot answer for it: the Commons Operations Committee holds
# the message too, but it is not this operator's controller.
submit_and_wait "$($BINARY tx service report-operator "$OP_ADDR" "$SERVICE_TYPE" "e2e: second report" --from reporter1 $TXFLAGS 2>&1)"
REPORT2=$(echo "$TX_RESULT" | jq -r '.events[]? | select(.type=="service.report_filed").attributes[]? | select(.key=="report_id").value' 2>/dev/null | tr -d '"' | head -1)
if [ -n "$REPORT2" ]; then
    if ops_committee_exec "$(jq -nc --arg id "$REPORT2" \
        '{"@type":"/sparkdream.service.v1.MsgResolveReport",report_id:$id,verdict:"RESOLVE_VERDICT_T1_DISMISS",slash_bps:0}')" controller; then
        fail "the Commons Operations Committee resolved a report against an operator it does not control"
    else
        # The refusal must be the service handler's, at execution: a proposal
        # that never got that far (fee, vote, a changed list) proves nothing.
        STATUS2=$($BINARY query service report "$REPORT2" --output json 2>/dev/null | jq -r '.report.status // empty')
        if [ "$STATUS2" == "REPORT_STATUS_PENDING" ] && [ -n "$OPS_COMMITTEE_PROPOSAL_ID" ] &&
           echo "$OPS_COMMITTEE_ERROR" | grep -qi "controller"; then
            pass "another committee's proposal is refused by the handler and the report stays pending"
        else
            fail "second report: status=$STATUS2 proposal=${OPS_COMMITTEE_PROPOSAL_ID:-none} error=$OPS_COMMITTEE_ERROR (want PENDING and the handler's not-the-controller refusal)"
        fi
    fi
else
    echo "  [WARN] a second report could not be filed (refile limits): $(raw_log "$TX_RESULT")"
fi

finish
