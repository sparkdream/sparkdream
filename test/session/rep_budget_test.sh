#!/bin/bash

# x/session <-> x/rep 3-layer AI-agent safety E2E test:
#   Layer 2: MsgReserveInitiativeSpark is permanently forbidden from session allowlists.
#   Layer 3: SessionKeyPayload per-session SPARK/DREAM caps (max_*_per_exec, max_*_total)
#            validated at MsgCreateGrant and enforced across MsgExecSession with
#            stored-only SessionBudgetUsage + atomic rollback on failed executions.

echo "--- TESTING: SESSION LAYER 2 & LAYER 3 REP VALUE BUDGETS ---"
echo ""

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    exit 1
fi
source "$SCRIPT_DIR/.test_env"
source "$SCRIPT_DIR/../lib/denoms.sh"

BOB_ADDR=$($BINARY keys show bob -a --keyring-backend test 2>/dev/null || echo "")
TARGET_MEMBER="${BOB_ADDR:-$GRANTER_ADDR}"

PASS_COUNT=0
FAIL_COUNT=0
RESULTS=()
TEST_NAMES=()

wait_for_tx() {
    local TXHASH=$1
    local ATTEMPT=0
    while [ $ATTEMPT -lt 25 ]; do
        local RESULT=$($BINARY q tx "$TXHASH" --output json 2>&1)
        if echo "$RESULT" | jq -e '.code' > /dev/null 2>&1; then
            echo "$RESULT"
            return 0
        fi
        ATTEMPT=$((ATTEMPT + 1))
        sleep 1
    done
    echo '{"code": 999, "raw_log": "tx not found"}'
}

submit_tx_and_wait() {
    local TX_RES="$1"
    if ! echo "$TX_RES" | jq -e . > /dev/null 2>&1; then
        TX_RESULT="{\"code\": 998, \"raw_log\": $(echo "$TX_RES" | jq -Rs '.')}"
        return 0
    fi
    local TXHASH=$(echo "$TX_RES" | jq -r '.txhash // empty')
    if [ -z "$TXHASH" ] || [ "$TXHASH" == "null" ]; then
        TX_RESULT="$TX_RES"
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

check_tx_success() {
    local CODE=$(echo "$1" | jq -r '.code // "999"')
    [ "$CODE" = "0" ]
}

record_result() {
    local NAME=$1
    local RESULT=$2
    TEST_NAMES+=("$NAME")
    RESULTS+=("$RESULT")
    if [ "$RESULT" = "PASS" ]; then
        PASS_COUNT=$((PASS_COUNT + 1))
    else
        FAIL_COUNT=$((FAIL_COUNT + 1))
    fi
    echo "  => $RESULT"
    echo ""
}

get_future_expiration() {
    local HOURS=${1:-2}
    date -u -d "+${HOURS} hours" +"%Y-%m-%dT%H:%M:%SZ"
}

# Build, sign, and broadcast an arbitrary single-message JSON tx.
send_json_tx() {
    local SIGNER_KEY=$1
    local SIGNER_ADDR=$2
    local MSG_JSON=$3
    local GAS=${4:-450000}
    local FEES=${5:-50000}

    local ACCT_INFO=$($BINARY query auth account "$SIGNER_ADDR" --output json 2>&1)
    local ACCT_NUM=$(echo "$ACCT_INFO" | jq -r '.account.account_number // .account.base_account.account_number // "0"')
    local SEQ=$(echo "$ACCT_INFO" | jq -r '.account.sequence // .account.base_account.sequence // "0"')

    cat > /tmp/session_budget_unsigned.json <<TXEOF
{
  "body": {
    "messages": [$MSG_JSON],
    "memo": "",
    "timeout_height": "0",
    "extension_options": [],
    "non_critical_extension_options": []
  },
  "auth_info": {
    "signer_infos": [],
    "fee": {
      "amount": [{"denom": "${BOND_DENOM}", "amount": "$FEES"}],
      "gas_limit": "$GAS",
      "payer": "",
      "granter": ""
    }
  },
  "signatures": []
}
TXEOF

    rm -f /tmp/session_budget_signed.json
    local SIGN_OUT=$($BINARY tx sign /tmp/session_budget_unsigned.json \
        --from "$SIGNER_KEY" \
        --chain-id "$CHAIN_ID" \
        --keyring-backend test \
        --account-number "$ACCT_NUM" \
        --sequence "$SEQ" \
        --output-document /tmp/session_budget_signed.json 2>&1)

    if [ ! -f /tmp/session_budget_signed.json ] || [ ! -s /tmp/session_budget_signed.json ]; then
        TX_RESULT="{\"code\": 99, \"raw_log\": $(echo "sign failed: $SIGN_OUT" | jq -Rs '.')}"
        return 1
    fi

    local TX_RES=$($BINARY tx broadcast /tmp/session_budget_signed.json --output json 2>&1)
    submit_tx_and_wait "$TX_RES"
    return $?
}

# ========================================================================
# Setup dedicated grantee key for budget tests
# ========================================================================
if ! $BINARY keys show rep_budget_grantee --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add rep_budget_grantee --keyring-backend test > /dev/null 2>&1
fi
BUDGET_GRANTEE_ADDR=$($BINARY keys show rep_budget_grantee -a --keyring-backend test)

# Fund grantee account so it exists on-chain for tx signing + accept-grant
TX_RES=$($BINARY tx bank send alice "$BUDGET_GRANTEE_ADDR" 10000000${BOND_DENOM} \
    --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json 2>&1)
sleep 6

echo "Granter (alice): $ALICE_ADDR"
echo "Grantee:         $BUDGET_GRANTEE_ADDR"
echo "Stake target:    $TARGET_MEMBER"
echo ""

# ========================================================================
# TEST 1: Layer 2 — MsgReserveInitiativeSpark forbidden in session allowlist
# ========================================================================
echo "--- TEST 1: Layer 2 — MsgReserveInitiativeSpark rejected in session allowlist ---"

EXPIRATION=$(get_future_expiration 2)
TX_RES=$($BINARY tx session create-session \
    "$BUDGET_GRANTEE_ADDR" \
    "/sparkdream.rep.v1.MsgReserveInitiativeSpark" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "5" \
    --from alice \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 350000 \
    -y \
    --output json 2>&1)

submit_tx_and_wait "$TX_RES"
if ! check_tx_success "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    echo "  Correctly refused: ${RAW_LOG:0:160}"
    record_result "Layer 2: MsgReserveInitiativeSpark forbidden" "PASS"
else
    echo "  ERROR: MsgReserveInitiativeSpark should never be delegable via session key"
    record_result "Layer 2: MsgReserveInitiativeSpark forbidden" "FAIL"
fi

# ========================================================================
# TEST 2: Layer 3 — MsgCreateGrant rejects per_exec > total budget
# ========================================================================
echo "--- TEST 2: Layer 3 — MsgCreateGrant rejects max_dream_per_exec > max_dream_total ---"

BAD_GRANT_MSG=$(cat <<MSGEOF
{
  "@type": "/sparkdream.session.v1.MsgCreateGrant",
  "granter": "$ALICE_ADDR",
  "grantee": "$BUDGET_GRANTEE_ADDR",
  "expires_at": "$EXPIRATION",
  "note": "invalid budget test",
  "session_key": {
    "allowed_msg_types": ["/sparkdream.rep.v1.MsgStake"],
    "spend_limit": {"denom": "${BOND_DENOM}", "amount": "50000000"},
    "spent": {"denom": "${BOND_DENOM}", "amount": "0"},
    "max_exec_count": "10",
    "exec_count": "0",
    "last_used_at": "1970-01-01T00:00:00Z",
    "allow_self_revoke": false,
    "max_spark_per_exec": "0",
    "max_spark_total": "0",
    "max_dream_per_exec": "10000000",
    "max_dream_total": "5000000"
  }
}
MSGEOF
)

send_json_tx "alice" "$ALICE_ADDR" "$BAD_GRANT_MSG"
if ! check_tx_success "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    echo "  Correctly refused: ${RAW_LOG:0:160}"
    record_result "Layer 3: per_exec > total rejected" "PASS"
else
    echo "  ERROR: expected max_dream_per_exec > max_dream_total to be rejected"
    record_result "Layer 3: per_exec > total rejected" "FAIL"
fi

# ========================================================================
# TEST 3: Layer 3 — Create & accept SessionKey grant with DREAM caps (5 per-exec, 8 total)
# ========================================================================
echo "--- TEST 3: Layer 3 — Create SessionKey grant with DREAM caps (5M per-exec, 8M total) ---"

GRANT_MSG=$(cat <<MSGEOF
{
  "@type": "/sparkdream.session.v1.MsgCreateGrant",
  "granter": "$ALICE_ADDR",
  "grantee": "$BUDGET_GRANTEE_ADDR",
  "expires_at": "$EXPIRATION",
  "note": "rep budget e2e",
  "session_key": {
    "allowed_msg_types": ["/sparkdream.rep.v1.MsgStake"],
    "spend_limit": {"denom": "${BOND_DENOM}", "amount": "50000000"},
    "spent": {"denom": "${BOND_DENOM}", "amount": "0"},
    "max_exec_count": "10",
    "exec_count": "0",
    "last_used_at": "1970-01-01T00:00:00Z",
    "allow_self_revoke": false,
    "max_spark_per_exec": "0",
    "max_spark_total": "0",
    "max_dream_per_exec": "5000000",
    "max_dream_total": "8000000"
  }
}
MSGEOF
)

GRANT_ID=""
send_json_tx "alice" "$ALICE_ADDR" "$GRANT_MSG"
if check_tx_success "$TX_RESULT"; then
    GRANT_ID=$(echo "$TX_RESULT" | jq -r '[.events[]? | select(.type=="grant_created") | .attributes[]? | select(.key=="id") | .value] | first // empty' | tr -d '"')
    G_JSON=$($BINARY query session grant "$GRANT_ID" --output json 2>/dev/null)
    STORED_PER=$(echo "$G_JSON" | jq -r '.grant.Payload.value.session_key.max_dream_per_exec // .grant.session_key.max_dream_per_exec // "0"')
    STORED_TOT=$(echo "$G_JSON" | jq -r '.grant.Payload.value.session_key.max_dream_total // .grant.session_key.max_dream_total // "0"')
    echo "  Created grant_id=$GRANT_ID (max_dream_per_exec=$STORED_PER, max_dream_total=$STORED_TOT)"

    # Accept pending grant if needed so exec tests run cleanly on ACTIVE grant
    STATUS=$(echo "$G_JSON" | jq -r '.grant.status // empty')
    if [ "$STATUS" = "GRANT_STATUS_PENDING" ]; then
        ACC_RES=$($BINARY tx session accept-grant "$GRANT_ID" --from rep_budget_grantee \
            --chain-id $CHAIN_ID --keyring-backend test --fees 50000${BOND_DENOM} --gas 300000 -y --output json 2>&1)
        submit_tx_and_wait "$ACC_RES"
    fi

    if [ -n "$GRANT_ID" ] && [ "$STORED_PER" = "5000000" ] && [ "$STORED_TOT" = "8000000" ]; then
        record_result "Layer 3: create grant with DREAM caps" "PASS"
    else
        echo "  Unexpected stored caps: per=$STORED_PER total=$STORED_TOT"
        record_result "Layer 3: create grant with DREAM caps" "FAIL"
    fi
else
    echo "  TX failed: $(echo "$TX_RESULT" | jq -r '.raw_log // "unknown"')"
    record_result "Layer 3: create grant with DREAM caps" "FAIL"
fi

exec_stake_via_session() {
    local AMOUNT=$1
    local EXEC_MSG=$(cat <<MSGEOF
{
  "@type": "/sparkdream.session.v1.MsgExecSession",
  "grantee": "$BUDGET_GRANTEE_ADDR",
  "granter": "$ALICE_ADDR",
  "msgs": [
    {
      "@type": "/sparkdream.rep.v1.MsgStake",
      "staker": "$ALICE_ADDR",
      "target_type": "STAKE_TARGET_MEMBER",
      "target_id": "0",
      "target_identifier": "$TARGET_MEMBER",
      "amount": "$AMOUNT"
    }
  ]
}
MSGEOF
)
    send_json_tx "rep_budget_grantee" "$BUDGET_GRANTEE_ADDR" "$EXEC_MSG" 500000 50000
}

# ========================================================================
# TEST 4: Layer 3 — Per-exec DREAM cap rejects 6M > 5M
# ========================================================================
echo "--- TEST 4: Layer 3 — Per-exec DREAM cap rejects 6M > 5M ---"
if [ -n "$GRANT_ID" ]; then
    exec_stake_via_session "6000000"
    if ! check_tx_success "$TX_RESULT"; then
        RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
        echo "  Correctly rejected 6M stake: ${RAW_LOG:0:160}"
        record_result "Layer 3: per-exec cap enforced" "PASS"
    else
        echo "  ERROR: 6M stake should have exceeded 5M per-exec cap"
        record_result "Layer 3: per-exec cap enforced" "FAIL"
    fi
else
    record_result "Layer 3: per-exec cap enforced" "FAIL"
fi

# ========================================================================
# TEST 5: Layer 3 — Valid 5M stake succeeds (cumulative = 5M / 8M)
# ========================================================================
echo "--- TEST 5: Layer 3 — Valid 5M stake succeeds ---"
if [ -n "$GRANT_ID" ]; then
    exec_stake_via_session "5000000"
    if check_tx_success "$TX_RESULT"; then
        echo "  5M DREAM stake succeeded via session key"
        record_result "Layer 3: valid stake within per-exec cap" "PASS"
    else
        echo "  TX failed: $(echo "$TX_RESULT" | jq -r '.raw_log // "unknown"')"
        record_result "Layer 3: valid stake within per-exec cap" "FAIL"
    fi
else
    record_result "Layer 3: valid stake within per-exec cap" "FAIL"
fi

# ========================================================================
# TEST 6: Layer 3 — Cumulative DREAM cap rejects 4M (5M + 4M = 9M > 8M)
# ========================================================================
echo "--- TEST 6: Layer 3 — Cumulative DREAM cap rejects 4M (5+4 > 8) ---"
if [ -n "$GRANT_ID" ]; then
    exec_stake_via_session "4000000"
    if ! check_tx_success "$TX_RESULT"; then
        RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
        echo "  Correctly rejected 4M stake (cumulative > 8M): ${RAW_LOG:0:160}"
        record_result "Layer 3: cumulative cap enforced" "PASS"
    else
        echo "  ERROR: 4M stake should have exceeded 8M total cap"
        record_result "Layer 3: cumulative cap enforced" "FAIL"
    fi
else
    record_result "Layer 3: cumulative cap enforced" "FAIL"
fi

# ========================================================================
# TEST 7: Layer 3 — Remaining 3M stake succeeds (proves rollback on failed tx)
# ========================================================================
echo "--- TEST 7: Layer 3 — Remaining 3M stake succeeds (5+3 = 8M exact) ---"
if [ -n "$GRANT_ID" ]; then
    exec_stake_via_session "3000000"
    if check_tx_success "$TX_RESULT"; then
        echo "  3M DREAM stake succeeded at exact 8M cumulative ceiling"
        record_result "Layer 3: exact remaining budget + rollback" "PASS"
    else
        echo "  TX failed: $(echo "$TX_RESULT" | jq -r '.raw_log // "unknown"')"
        record_result "Layer 3: exact remaining budget + rollback" "FAIL"
    fi
else
    record_result "Layer 3: exact remaining budget + rollback" "FAIL"
fi

# Cleanup: revoke grant so no lingering grant/usage remains
if [ -n "$GRANT_ID" ]; then
    $BINARY tx session revoke-grant "$GRANT_ID" --from alice \
        --chain-id $CHAIN_ID --keyring-backend test --fees 50000${BOND_DENOM} --gas 300000 -y --output json > /dev/null 2>&1
    sleep 6
fi

echo "============================================"
echo "SESSION REP BUDGET TEST RESULTS"
echo "============================================"
for i in "${!TEST_NAMES[@]}"; do
    printf "  %-48s %s\n" "${TEST_NAMES[$i]}" "${RESULTS[$i]}"
done
echo ""
echo "  Passed: $PASS_COUNT / $((PASS_COUNT + FAIL_COUNT))"
echo ""
if [ $FAIL_COUNT -gt 0 ]; then
    echo ">>> SOME TESTS FAILED <<<"
    exit 1
fi
echo ">>> ALL TESTS PASSED <<<"
exit 0
