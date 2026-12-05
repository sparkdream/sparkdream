#!/bin/bash

echo "--- TESTING: UNFUNDED GRANTEE ---"
echo ""

# A fresh session key that was never sent any coins can act: creating the
# session key creates the grantee's account (docs/x-session-spec.md §9.5),
# so its first MsgExecSession signs with a known account number, and the
# granter's spend_limit pays the fee.

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    exit 1
fi
source "$SCRIPT_DIR/.test_env"

PASS_COUNT=0
FAIL_COUNT=0
RESULTS=()
TEST_NAMES=()

record_result() {
    TEST_NAMES+=("$1")
    RESULTS+=("$2")
    if [ "$2" == "PASS" ]; then
        PASS_COUNT=$((PASS_COUNT + 1))
    else
        FAIL_COUNT=$((FAIL_COUNT + 1))
    fi
    echo "  => $2"
    echo ""
}

# Wait for a broadcast tx to land; sets TX_RESULT (the delivered tx, or the
# broadcast response when CheckTx refused it).
submit_tx_and_wait() {
    local TX_RES="$1"
    local TXHASH
    TXHASH=$(echo "$TX_RES" | jq -r '.txhash' 2>/dev/null)
    if [ -z "$TXHASH" ] || [ "$TXHASH" == "null" ]; then
        TX_RESULT="$TX_RES"
        return 1
    fi
    if [ "$(echo "$TX_RES" | jq -r '.code // "0"')" != "0" ]; then
        TX_RESULT="$TX_RES"
        return 0
    fi
    for _ in $(seq 1 30); do
        TX_RESULT=$($BINARY q tx "$TXHASH" --output json 2>/dev/null)
        if echo "$TX_RESULT" | jq -e '.code' > /dev/null 2>&1; then
            return 0
        fi
        sleep 1
    done
    TX_RESULT='{"code":98,"raw_log":"tx not found"}'
    return 1
}

tx_code() { echo "$TX_RESULT" | jq -r '.code // "99"'; }
tx_log() { echo "$TX_RESULT" | jq -r '.raw_log // "unknown"'; }

balance_of() {
    $BINARY q bank balance "$1" "$BOND_DENOM" --output json 2>/dev/null | jq -r '.balance.amount // "0"'
}

account_exists() {
    $BINARY q auth account "$1" --output json > /dev/null 2>&1
}

# A brand new key, never funded.
KEY="unfunded_grantee_$(date +%s)"
$BINARY keys add "$KEY" --keyring-backend test > /dev/null 2>&1
GRANTEE=$($BINARY keys show "$KEY" -a --keyring-backend test)

# Leave nothing behind: the session would hold one of the granter's
# max_sessions_per_granter slots for the rest of the suite, and the key
# would pile up in the keyring across runs.
UNSIGNED=""
SIGNED=""
SESSION_CREATED=""
cleanup() {
    if [ -n "$SESSION_CREATED" ]; then
        local RES
        RES=$($BINARY tx session revoke-session "$GRANTEE" --from session_granter \
            --chain-id $CHAIN_ID --keyring-backend test --fees 50000${BOND_DENOM} \
            --gas 300000 -y --output json 2>&1)
        submit_tx_and_wait "$RES" > /dev/null 2>&1
    fi
    $BINARY keys delete "$KEY" --keyring-backend test -y > /dev/null 2>&1
    rm -f "$UNSIGNED" "$SIGNED"
}
trap cleanup EXIT

echo "  granter=$GRANTER_ADDR"
echo "  grantee=$GRANTEE (fresh key)"
echo ""

# ========================================================================
# TEST 1: the fresh key has no account
# ========================================================================
echo "--- TEST 1: Fresh key has no on-chain account ---"
if account_exists "$GRANTEE"; then
    echo "  account already exists"
    record_result "Fresh key has no account" "FAIL"
else
    record_result "Fresh key has no account" "PASS"
fi

# ========================================================================
# TEST 2: creating the session key creates the grantee's account
# ========================================================================
echo "--- TEST 2: Creating the session key creates the grantee account ---"
EXPIRATION=$(date -u -d "+2 hours" +"%Y-%m-%dT%H:%M:%SZ")
TX_RES=$($BINARY tx session create-session \
    "$GRANTEE" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "5" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 400000 \
    -y \
    --output json 2>&1)
submit_tx_and_wait "$TX_RES"
SESSION_CREATED=1
if [ "$(tx_code)" != "0" ]; then
    SESSION_CREATED=""
    echo "  create-session failed: $(tx_log)"
    record_result "Session key creates grantee account" "FAIL"
    echo ">>> SOME TESTS FAILED <<<"
    exit 1
fi

ACCT_INFO=$($BINARY q auth account "$GRANTEE" --output json 2>/dev/null)
ACCT_NUM=$(echo "$ACCT_INFO" | jq -r '.account.value.account_number // empty')
SEQ=$(echo "$ACCT_INFO" | jq -r '.account.value.sequence // "0"')
GRANTEE_BAL=$(balance_of "$GRANTEE")
if [ -n "$ACCT_NUM" ] && [ "$GRANTEE_BAL" = "0" ]; then
    echo "  account_number=$ACCT_NUM sequence=$SEQ balance=0"
    record_result "Session key creates grantee account" "PASS"
else
    echo "  account: $ACCT_INFO"
    echo "  balance: $GRANTEE_BAL"
    record_result "Session key creates grantee account" "FAIL"
fi

# ========================================================================
# TEST 3: the unfunded key's first exec succeeds, paid by the granter
# ========================================================================
echo "--- TEST 3: Unfunded key's first exec succeeds, granter pays ---"
GRANTER_BEFORE=$(balance_of "$GRANTER_ADDR")
FEES=50000
UNSIGNED=$(mktemp)
SIGNED=$(mktemp)
cat > "$UNSIGNED" <<TXEOF
{
  "body": {
    "messages": [
      {
        "@type": "/sparkdream.session.v1.MsgExecSession",
        "grantee": "$GRANTEE",
        "granter": "$GRANTER_ADDR",
        "msgs": [
          {
            "@type": "/sparkdream.blog.v1.MsgCreatePost",
            "creator": "$GRANTER_ADDR",
            "title": "Unfunded Key Post",
            "body": "Posted by a session key that was never funded"
          }
        ]
      }
    ],
    "memo": "",
    "timeout_height": "0",
    "extension_options": [],
    "non_critical_extension_options": []
  },
  "auth_info": {
    "signer_infos": [],
    "fee": {
      "amount": [{"denom": "${BOND_DENOM}", "amount": "$FEES"}],
      "gas_limit": "400000",
      "payer": "",
      "granter": ""
    }
  },
  "signatures": []
}
TXEOF

# Sign online: the CLI reads the account number and sequence itself, as a
# wallet would, which only works because the account now exists.
SIGN_OUT=$($BINARY tx sign "$UNSIGNED" --from "$KEY" --chain-id "$CHAIN_ID" \
    --keyring-backend test --output-document "$SIGNED" 2>&1)
if [ ! -s "$SIGNED" ]; then
    echo "  sign failed: $SIGN_OUT"
    record_result "Unfunded key exec succeeds" "FAIL"
else
    TX_RES=$($BINARY tx broadcast "$SIGNED" --output json 2>&1)
    submit_tx_and_wait "$TX_RES"
    if [ "$(tx_code)" = "0" ]; then
        GRANTER_AFTER=$(balance_of "$GRANTER_ADDR")
        GRANTEE_AFTER=$(balance_of "$GRANTEE")
        SESSION=$($BINARY q session session "$GRANTER_ADDR" "$GRANTEE" --output json 2>/dev/null)
        EXEC_COUNT=$(echo "$SESSION" | jq -r '.session.exec_count // "0"')
        SPENT=$(echo "$SESSION" | jq -r '.session.spent.amount // "0"')
        PAID=$((GRANTER_BEFORE - GRANTER_AFTER))
        echo "  exec_count=$EXEC_COUNT spent=$SPENT granter_balance_change=$((-PAID)) grantee_balance=$GRANTEE_AFTER"
        # The fee is read from the session's spent, which counts only
        # fees. The granter's balance is no measure: accepting the PENDING
        # key refunds its pending deposit in the same tx.
        if [ "$EXEC_COUNT" = "1" ] && [ "$SPENT" = "$FEES" ] && [ "$GRANTEE_AFTER" = "0" ]; then
            record_result "Unfunded key exec succeeds" "PASS"
        else
            record_result "Unfunded key exec succeeds" "FAIL"
        fi
    else
        echo "  exec failed: $(tx_log)"
        record_result "Unfunded key exec succeeds" "FAIL"
    fi
fi

# ========================================================================
# TEST 4: the key's public key is now on its account
# ========================================================================
echo "--- TEST 4: First signature stored the key's public key ---"
PUBKEY=$($BINARY q auth account "$GRANTEE" --output json 2>/dev/null \
    | jq -r '.account.value.public_key.value // empty')
if [ -n "$PUBKEY" ] && [ "$PUBKEY" != "null" ]; then
    record_result "Public key stored on first exec" "PASS"
else
    echo "  no pub key on account"
    record_result "Public key stored on first exec" "FAIL"
fi

# ========================================================================
# Results
# ========================================================================
echo "============================================"
echo "UNFUNDED GRANTEE TEST RESULTS"
echo "============================================"
for i in "${!TEST_NAMES[@]}"; do
    printf "  %-45s %s\n" "${TEST_NAMES[$i]}" "${RESULTS[$i]}"
done
echo ""
echo "  Passed: $PASS_COUNT / $((PASS_COUNT + FAIL_COUNT))"
echo ""
if [ $FAIL_COUNT -gt 0 ]; then
    echo ">>> SOME TESTS FAILED <<<"
    exit 1
fi
echo ">>> ALL TESTS PASSED <<<"
