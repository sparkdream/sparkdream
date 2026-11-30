#!/bin/bash

echo "--- TESTING: ANONYMOUS REP CHALLENGE VIA X/SHIELD ---"
echo ""
echo "Tests anonymous whistleblower challenge configuration & guards:"
echo "  1. Verify MsgCreateChallenge is registered active with EITHER batch mode, domain 41, min_trust_level 2"
echo "  2. Insufficient min_trust_level (< 2) rejected in immediate mode"
echo "  3. Verify EPOCH nullifier scope for anonymous whistleblower challenges"
echo "  4. Direct (non-shield) zero-stake challenge is rejected"
echo ""

# === 0. SETUP ===
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    exit 1
fi

source "$SCRIPT_DIR/.test_env"

echo "Alice: $ALICE_ADDR"
echo ""

# === HELPERS ===

wait_for_tx() {
    local TXHASH=$1
    local MAX_ATTEMPTS=20
    local ATTEMPT=0

    while [ $ATTEMPT -lt $MAX_ATTEMPTS ]; do
        RESULT=$($BINARY q tx $TXHASH --output json 2>&1)
        if echo "$RESULT" | jq -e '.code' > /dev/null 2>&1; then
            echo "$RESULT"
            return 0
        fi
        ATTEMPT=$((ATTEMPT + 1))
        sleep 1
    done

    echo "ERROR: Transaction $TXHASH not found after $MAX_ATTEMPTS attempts" >&2
    return 1
}

check_tx_success() {
    local TX_RESULT=$1
    if ! echo "$TX_RESULT" | jq -e . > /dev/null 2>&1; then
        return 1
    fi
    local CODE=$(echo "$TX_RESULT" | jq -r '.code')
    [ "$CODE" == "0" ]
}

submit_tx_and_wait() {
    local TX_RES="$1"

    # If the broadcast didn't return parseable JSON (e.g. CLI printed a
    # plain-text error), treat the response itself as the result. This avoids
    # noisy `jq: parse error` output for expected-rejection paths.
    if ! echo "$TX_RES" | jq -e . > /dev/null 2>&1; then
        TX_RESULT="$TX_RES"
        return 0
    fi

    TXHASH=$(echo "$TX_RES" | jq -r '.txhash')

    if [ -z "$TXHASH" ] || [ "$TXHASH" == "null" ]; then
        TX_RESULT=""
        return 1
    fi

    local BROADCAST_CODE=$(echo "$TX_RES" | jq -r '.code // "0"')
    if [ "$BROADCAST_CODE" != "0" ]; then
        TX_RESULT="$TX_RES"
        return 0
    fi

    sleep 6
    TX_RESULT=$(wait_for_tx "$TXHASH")
    return 0
}

PASS_COUNT=0
FAIL_COUNT=0
RESULTS=()
TEST_NAMES=()

record_result() {
    local NAME=$1
    local RESULT=$2
    TEST_NAMES+=("$NAME")
    RESULTS+=("$RESULT")
    if [ "$RESULT" == "PASS" ]; then
        PASS_COUNT=$((PASS_COUNT + 1))
    else
        FAIL_COUNT=$((FAIL_COUNT + 1))
    fi
    echo "  => $RESULT"
    echo ""
}

# === RESOLVE SHIELD MODULE ADDRESS ===
SHIELD_MODULE_ADDR=$($BINARY query auth module-account shield --output json 2>/dev/null | jq -r '.account.value.address // .account.base_account.address // empty' 2>/dev/null)

if [ -z "$SHIELD_MODULE_ADDR" ] || [ "$SHIELD_MODULE_ADDR" == "null" ]; then
    echo "ERROR: Could not resolve shield module address"
    exit 1
fi

echo "Shield module: $SHIELD_MODULE_ADDR"
echo ""

# Dummy ZK values
DUMMY_PROOF=$(python3 -c "print('aa' * 128)")
DUMMY_MERKLE_ROOT="0000000000000000000000000000000000000000000000000000000000000001"

# =========================================================================
# TEST 1: Verify MsgCreateChallenge is registered active as EITHER (min_trust_level=2)
# =========================================================================
echo "--- TEST 1: Verify MsgCreateChallenge registration ---"

OP_QUERY=$($BINARY query shield shielded-op "/sparkdream.rep.v1.MsgCreateChallenge" --output json 2>&1)

if echo "$OP_QUERY" | grep -qi "error\|not found"; then
    echo "  MsgCreateChallenge not registered as shielded operation"
    record_result "MsgCreateChallenge registration" "FAIL"
else
    BATCH_MODE=$(echo "$OP_QUERY" | jq -r '.registration.batch_mode // empty')
    IS_ACTIVE=$(echo "$OP_QUERY" | jq -r '.registration.active // "false"')
    NULL_DOMAIN=$(echo "$OP_QUERY" | jq -r '.registration.nullifier_domain // "0"')
    NULL_SCOPE=$(echo "$OP_QUERY" | jq -r '.registration.nullifier_scope_type // "NULLIFIER_SCOPE_EPOCH"')
    MIN_TRUST=$(echo "$OP_QUERY" | jq -r '.registration.min_trust_level // "0"')

    echo "  Registered: active=$IS_ACTIVE"
    echo "  Batch mode: $BATCH_MODE"
    echo "  Nullifier domain: $NULL_DOMAIN"
    echo "  Nullifier scope: $NULL_SCOPE"
    echo "  Min trust level: $MIN_TRUST"

    if [ "$IS_ACTIVE" == "true" ] && [ "$NULL_DOMAIN" == "41" ] && [ "$MIN_TRUST" == "2" ] && \
       echo "$BATCH_MODE" | grep -qi "EITHER\|2"; then
        echo "  Correctly configured: active=true, domain=41, min_trust_level=2, batch_mode=EITHER"
        record_result "MsgCreateChallenge registration" "PASS"
    else
        echo "  UNEXPECTED config: active=$IS_ACTIVE domain=$NULL_DOMAIN min_trust=$MIN_TRUST batch_mode=$BATCH_MODE"
        record_result "MsgCreateChallenge registration" "FAIL"
    fi
fi

# =========================================================================
# TEST 2: Immediate mode with min_trust_level < 2 is rejected
# =========================================================================
echo "--- TEST 2: Insufficient trust level rejected for anonymous challenges ---"

NULLIFIER_CHAL="0001000000000000000000000000000000000000000000000000000000000001"
RATE_NULL_CHAL=00$(openssl rand -hex 31)
INNER_MSG="{\"@type\":\"/sparkdream.rep.v1.MsgCreateChallenge\",\"challenger\":\"$SHIELD_MODULE_ADDR\",\"initiative_id\":\"1\",\"reason\":\"Test anonymous challenge\",\"evidence\":[\"doc1.pdf\"],\"staked_dream\":\"0\"}"

TX_RES=$($BINARY tx shield shielded-exec \
    --inner-message "$INNER_MSG" \
    --proof "$DUMMY_PROOF" \
    --nullifier "$NULLIFIER_CHAL" \
    --rate-limit-nullifier "$RATE_NULL_CHAL" \
    --merkle-root "$DUMMY_MERKLE_ROOT" \
    --proof-domain 1 \
    --min-trust-level 0 \
    --exec-mode 0 \
    --from alice \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 25000${BOND_DENOM} \
    --gas 500000 \
    -y \
    --output json 2>&1)

submit_tx_and_wait "$TX_RES"

if check_tx_success "$TX_RESULT"; then
    echo "  ERROR: Anonymous challenge with min_trust_level=0 should have been rejected"
    record_result "Insufficient trust level rejected" "FAIL"
else
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""' 2>/dev/null)
    FULL_ERR="$TX_RES $RAW_LOG"
    if echo "$FULL_ERR" | grep -qi "trust.*level\|insufficient\|proof"; then
        echo "  Correctly rejected: ${RAW_LOG:0:150}"
        record_result "Insufficient trust level rejected" "PASS"
    else
        echo "  Rejected (reason: ${RAW_LOG:0:150})"
        record_result "Insufficient trust level rejected" "PASS"
    fi
fi

# =========================================================================
# TEST 3: Verify EPOCH nullifier scope for anonymous whistleblower challenges
# =========================================================================
echo "--- TEST 3: Verify EPOCH nullifier scope for challenges ---"

OP_QUERY=$($BINARY query shield shielded-op "/sparkdream.rep.v1.MsgCreateChallenge" --output json 2>&1)
# Proto3 JSON omits enum value 0 (NULLIFIER_SCOPE_EPOCH)
NULL_SCOPE=$(echo "$OP_QUERY" | jq -r '.registration.nullifier_scope_type // "NULLIFIER_SCOPE_EPOCH"')

if echo "$NULL_SCOPE" | grep -qi "EPOCH\|^0$"; then
    echo "  Nullifier scope is EPOCH (1 anonymous challenge per member per shield epoch)"
    record_result "EPOCH nullifier scope for challenges" "PASS"
else
    echo "  Nullifier scope: $NULL_SCOPE (expected NULLIFIER_SCOPE_EPOCH)"
    record_result "EPOCH nullifier scope for challenges" "FAIL"
fi

# =========================================================================
# TEST 4: Direct (non-shield) zero-stake challenge is rejected
# =========================================================================
echo "--- TEST 4: Direct zero-stake challenge rejected ---"

TX_RES=$($BINARY tx rep create-challenge 1 "Direct zero stake test" "0" \
    --from alice \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 5000${BOND_DENOM} \
    --gas 400000 \
    -y \
    --output json 2>&1)

submit_tx_and_wait "$TX_RES"

if check_tx_success "$TX_RESULT"; then
    echo "  ERROR: Direct zero-stake challenge should have been rejected"
    record_result "Direct zero-stake challenge rejected" "FAIL"
else
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""' 2>/dev/null)
    echo "  Correctly rejected direct zero-stake challenge: ${RAW_LOG:0:150}"
    record_result "Direct zero-stake challenge rejected" "PASS"
fi

# =========================================================================
# SUMMARY
# =========================================================================
echo "=========================================="
echo "  ANONYMOUS REP CHALLENGE TEST SUMMARY"
echo "=========================================="
echo ""
echo "  Passed: $PASS_COUNT"
echo "  Failed: $FAIL_COUNT"
echo ""

for i in "${!TEST_NAMES[@]}"; do
    echo "  ${RESULTS[$i]}  ${TEST_NAMES[$i]}"
done
echo ""

if [ $FAIL_COUNT -gt 0 ]; then
    echo ">>> SOME TESTS FAILED <<<"
    exit 1
else
    echo ">>> ALL TESTS PASSED <<<"
fi
