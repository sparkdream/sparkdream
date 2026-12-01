#!/bin/bash

echo "--- TESTING: CREATE SESSION ---"
echo ""

# ========================================================================
# Setup
# ========================================================================
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    exit 1
fi

source "$SCRIPT_DIR/.test_env"

# Initialize tracking
PASS_COUNT=0
FAIL_COUNT=0
RESULTS=()
TEST_NAMES=()

# ========================================================================
# Helper Functions
# ========================================================================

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
    local CODE=$(echo "$TX_RESULT" | jq -r '.code')
    if [ "$CODE" != "0" ]; then
        return 1
    fi
    return 0
}

check_tx_failure() {
    local TX_RESULT=$1
    local CODE=$(echo "$TX_RESULT" | jq -r '.code')
    if [ "$CODE" != "0" ]; then
        return 0
    fi
    return 1
}

submit_tx_and_wait() {
    local TX_RES="$1"
    TXHASH=$(echo "$TX_RES" | jq -r '.txhash')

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

# Compute an expiration timestamp in the future
get_future_expiration() {
    local HOURS=${1:-1}
    date -u -d "+${HOURS} hours" +"%Y-%m-%dT%H:%M:%SZ"
}

# Grantee consent (x-session-spec §31): a session key from a granter the
# grantee has not allowed yet is created PENDING, indexed under the granter
# only, and a granter may hold at most 4 pending grants. The sessions this
# script creates are never exec'd, so each one is either accepted by its
# (funded) grantee or revoked by the granter before the next test, or the
# 5th create would be refused and query_test.sh would not find grantee1's
# session in sessions-by-grantee.
pending_grant_id() {
    local GRANTEE=$1
    $BINARY query session grants-by-granter "$GRANTER_ADDR" --output json 2>/dev/null \
        | jq -r --arg g "$GRANTEE" '[.grants[]? | select(.grantee==$g and .status=="GRANT_STATUS_PENDING")][0].id // empty'
}

accept_pending_session() {
    local GRANTEE_KEY=$1
    local GRANTEE_ADDR=$2
    local ID
    ID=$(pending_grant_id "$GRANTEE_ADDR")
    if [ -z "$ID" ]; then
        echo "  No pending grant for $GRANTEE_ADDR to accept"
        return 1
    fi
    local RES
    RES=$($BINARY tx session accept-grant "$ID" --from "$GRANTEE_KEY" \
        --chain-id $CHAIN_ID --keyring-backend test --fees 50000${BOND_DENOM} --gas 300000 -y --output json 2>&1)
    if submit_tx_and_wait "$RES" && check_tx_success "$TX_RESULT"; then
        local STATUS
        STATUS=$($BINARY query session grant "$ID" --output json 2>/dev/null | jq -r '.grant.status // empty')
        echo "  Grant $ID accepted by the grantee (status=$STATUS)"
        [ "$STATUS" = "GRANT_STATUS_ACTIVE" ]
        return $?
    fi
    echo "  accept-grant failed: $(echo "$TX_RESULT" | jq -r '.raw_log // "unknown"' 2>/dev/null)"
    return 1
}

revoke_pending_session() {
    local GRANTEE_ADDR=$1
    local RES
    RES=$($BINARY tx session revoke-session "$GRANTEE_ADDR" --from session_granter \
        --chain-id $CHAIN_ID --keyring-backend test --fees 50000${BOND_DENOM} --gas 300000 -y --output json 2>&1)
    if submit_tx_and_wait "$RES" && check_tx_success "$TX_RESULT"; then
        echo "  Pending session for $GRANTEE_ADDR revoked (deposit refunded)"
        return 0
    fi
    echo "  revoke-session failed: $(echo "$TX_RESULT" | jq -r '.raw_log // "unknown"' 2>/dev/null)"
    return 1
}

# ========================================================================
# TEST 1: Create session with single message type
# ========================================================================
echo "--- TEST 1: Create session with single message type ---"

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$GRANTEE1_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
    # Verify session was created
    SESSION=$($BINARY query session session "$GRANTER_ADDR" "$GRANTEE1_ADDR" --output json 2>&1)
    SESS_GRANTER=$(echo "$SESSION" | jq -r '.session.granter // empty')
    SESS_GRANTEE=$(echo "$SESSION" | jq -r '.session.grantee // empty')
    if [ "$SESS_GRANTER" = "$GRANTER_ADDR" ] && [ "$SESS_GRANTEE" = "$GRANTEE1_ADDR" ]; then
        echo "  Session created: granter=$SESS_GRANTER, grantee=$SESS_GRANTEE"
        record_result "Create session with single msg type" "PASS"
        # SES-202: a PENDING grant sits on no grantee-keyed index, so the
        # grantee discovers its id through pending-grants-for-grantee
        # (QueryPendingGrantsForGranteeRequest.grantee -> .grants[]).
        PENDING_ID=$(pending_grant_id "$GRANTEE1_ADDR")
        PENDING_LISTED=$($BINARY query session pending-grants-for-grantee "$GRANTEE1_ADDR" --output json 2>/dev/null \
            | jq -r --arg id "$PENDING_ID" --arg g "$GRANTER_ADDR" \
                '[.grants[]? | select((.id // "0") == $id and .granter == $g and .status == "GRANT_STATUS_PENDING")] | length')
        if [ -n "$PENDING_ID" ] && [ "$PENDING_LISTED" = "1" ]; then
            echo "  [ OK ] pending-grants-for-grantee lists pending grant $PENDING_ID for grantee1"
            record_result "pending-grants-for-grantee lists the PENDING grant" "PASS"
        else
            echo "  [FAIL] pending grant id=$PENDING_ID listed=$PENDING_LISTED under pending-grants-for-grantee"
            record_result "pending-grants-for-grantee lists the PENDING grant" "FAIL"
        fi
        # First grant from this granter to grantee1: PENDING until accepted.
        if accept_pending_session session_grantee1 "$GRANTEE1_ADDR"; then
            record_result "Grantee accepts pending session (consent)" "PASS"
        else
            record_result "Grantee accepts pending session (consent)" "FAIL"
        fi
    else
        echo "  Session query returned unexpected data"
        record_result "Create session with single msg type" "FAIL"
    fi
else
    echo "  TX failed: $(echo "$TX_RESULT" | jq -r '.raw_log // .txhash // "unknown"' 2>/dev/null)"
    record_result "Create session with single msg type" "FAIL"
fi

# ========================================================================
# TEST 2: Create session with multiple message types
# ========================================================================
echo "--- TEST 2: Create session with multiple message types ---"

EXPIRATION=$(get_future_expiration 2)
TX_RES=$($BINARY tx session create-session \
    "$GRANTEE2_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost,/sparkdream.blog.v1.MsgUpdatePost,/sparkdream.blog.v1.MsgReact" \
    "20000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "5" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
    SESSION=$($BINARY query session session "$GRANTER_ADDR" "$GRANTEE2_ADDR" --output json 2>&1)
    MSG_TYPES_COUNT=$(echo "$SESSION" | jq '.session.allowed_msg_types | length')
    MAX_EXEC=$(echo "$SESSION" | jq -r '.session.max_exec_count // "0"')
    if [ "$MSG_TYPES_COUNT" = "3" ] && [ "$MAX_EXEC" = "5" ]; then
        echo "  Session created with 3 msg types, max_exec_count=5"
        record_result "Create session with multiple msg types" "PASS"
        accept_pending_session session_grantee2 "$GRANTEE2_ADDR" || echo "  (grantee2 accept failed; later tests may hit the pending cap)"
    else
        echo "  Unexpected: msg_types=$MSG_TYPES_COUNT, max_exec=$MAX_EXEC"
        record_result "Create session with multiple msg types" "FAIL"
    fi
else
    echo "  TX failed: $(echo "$TX_RESULT" | jq -r '.raw_log // "unknown"' 2>/dev/null)"
    record_result "Create session with multiple msg types" "FAIL"
fi

# ========================================================================
# TEST 3: Error - self-delegation (granter == grantee)
# ========================================================================
echo "--- TEST 3: Error - self-delegation ---"

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$GRANTER_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "self"; then
        echo "  Correctly rejected: self-delegation"
        record_result "Error: self-delegation" "PASS"
    else
        echo "  TX failed but with unexpected error: $RAW_LOG"
        record_result "Error: self-delegation" "PASS"
    fi
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: self-delegation" "FAIL"
fi

# ========================================================================
# TEST 4: Error - duplicate session (same granter-grantee pair)
# ========================================================================
echo "--- TEST 4: Error - duplicate session ---"

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$GRANTEE1_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "already exists"; then
        echo "  Correctly rejected: session already exists"
    else
        echo "  TX failed (expected): $RAW_LOG"
    fi
    record_result "Error: duplicate session" "PASS"
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: duplicate session" "FAIL"
fi

# ========================================================================
# TEST 5: Error - non-delegable message type (session module msg)
# ========================================================================
echo "--- TEST 5: Error - non-delegable message type ---"

# Create a temp grantee for this test
if ! $BINARY keys show session_temp1 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp1 --keyring-backend test > /dev/null 2>&1
fi
TEMP1_ADDR=$($BINARY keys show session_temp1 -a --keyring-backend test)

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$TEMP1_ADDR" \
    "/sparkdream.session.v1.MsgCreateSession" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qiE "forbidden|non.?delegable|NonDelegable"; then
        echo "  Correctly rejected: non-delegable message type"
    else
        echo "  TX failed (expected): $RAW_LOG"
    fi
    record_result "Error: non-delegable msg type" "PASS"
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: non-delegable msg type" "FAIL"
fi

# ========================================================================
# TEST 6: Error - message type not in allowlist
# ========================================================================
echo "--- TEST 6: Error - message type not in allowlist ---"

if ! $BINARY keys show session_temp2 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp2 --keyring-backend test > /dev/null 2>&1
fi
TEMP2_ADDR=$($BINARY keys show session_temp2 -a --keyring-backend test)

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$TEMP2_ADDR" \
    "/sparkdream.rep.v1.MsgInviteMember" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "not in.*allowlist\|allowed_msg_types"; then
        echo "  Correctly rejected: msg type not in allowlist"
    else
        echo "  TX failed (expected): $RAW_LOG"
    fi
    record_result "Error: msg type not in allowlist" "PASS"
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: msg type not in allowlist" "FAIL"
fi

# ========================================================================
# TEST 7: Error - spend limit too high
# ========================================================================
echo "--- TEST 7: Error - spend limit too high ---"

if ! $BINARY keys show session_temp3 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp3 --keyring-backend test > /dev/null 2>&1
fi
TEMP3_ADDR=$($BINARY keys show session_temp3 -a --keyring-backend test)

EXPIRATION=$(get_future_expiration 1)
# Default max is 100 SPARK = 100000000${BOND_DENOM}, try 200 SPARK
TX_RES=$($BINARY tx session create-session \
    "$TEMP3_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "200000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "spend.limit.*too.high\|exceeds.*max_spend_limit"; then
        echo "  Correctly rejected: spend limit too high"
    else
        echo "  TX failed (expected): $RAW_LOG"
    fi
    record_result "Error: spend limit too high" "PASS"
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: spend limit too high" "FAIL"
fi

# ========================================================================
# TEST 8: Error - expiration too long (broad session, >7 days)
# ========================================================================
# A session naming more than NarrowSessionMaxMsgTypes (2) types is held
# to max_expiration (7 days).
echo "--- TEST 8: Error - expiration too long (broad session) ---"

if ! $BINARY keys show session_temp4 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp4 --keyring-backend test > /dev/null 2>&1
fi
TEMP4_ADDR=$($BINARY keys show session_temp4 -a --keyring-backend test)

# 8 days = 192 hours, exceeds 7-day max
EXPIRATION=$(get_future_expiration 192)
TX_RES=$($BINARY tx session create-session \
    "$TEMP4_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost,/sparkdream.blog.v1.MsgUpdatePost,/sparkdream.blog.v1.MsgReact" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "exceeds.*max_expiration"; then
        echo "  Correctly rejected: expiration too long"
        record_result "Error: expiration too long (broad)" "PASS"
    else
        echo "  TX failed with unexpected error: $RAW_LOG"
        record_result "Error: expiration too long (broad)" "FAIL"
    fi
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: expiration too long (broad)" "FAIL"
fi

# ========================================================================
# TEST 8b: Narrow session (1 type) may outlive max_expiration
# ========================================================================
# Up to narrow_session_max_expiration (30 days): the daemon-key case. Only
# the daemon types in x/session's NarrowSessionMsgTypes qualify (SES-103);
# a single MsgCreatePost key is still held to 7 days.
echo "--- TEST 8b: Narrow session past 7 days ---"

EXPIRATION=$(get_future_expiration 192)
TX_RES=$($BINARY tx session create-session \
    "$TEMP4_ADDR" \
    "/sparkdream.service.v1.MsgSubmitCheckpoint" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
    echo "  Narrow 8-day session created"
    record_result "Narrow session past 7 days" "PASS"
    # The unfunded temp grantee cannot accept: free the pending slot.
    revoke_pending_session "$TEMP4_ADDR" || true
else
    echo "  TX failed: $(echo "$TX_RESULT" | jq -r '.raw_log // .txhash // "unknown"' 2>/dev/null)"
    record_result "Narrow session past 7 days" "FAIL"
fi

# ========================================================================
# TEST 8c: Error - narrow session past narrow_session_max_expiration
# ========================================================================
echo "--- TEST 8c: Error - narrow session past 30 days ---"

if ! $BINARY keys show session_temp4b --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp4b --keyring-backend test > /dev/null 2>&1
fi
TEMP4B_ADDR=$($BINARY keys show session_temp4b -a --keyring-backend test)

# 31 days = 744 hours
EXPIRATION=$(get_future_expiration 744)
TX_RES=$($BINARY tx session create-session \
    "$TEMP4B_ADDR" \
    "/sparkdream.service.v1.MsgSubmitCheckpoint" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "exceeds.*max_expiration"; then
        echo "  Correctly rejected: narrow session past 30 days"
        record_result "Error: narrow session past 30 days" "PASS"
    else
        echo "  TX failed with unexpected error: $RAW_LOG"
        record_result "Error: narrow session past 30 days" "FAIL"
    fi
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: narrow session past 30 days" "FAIL"
fi

# ========================================================================
# TEST 8d: A worker profile (storage operator, 5 types) past 7 days
# ========================================================================
# NarrowSessionProfiles: a key naming only the storage operator worker's
# messages is narrow as a whole, though it names more than 2 types.
echo "--- TEST 8d: Storage worker profile past 7 days ---"

if ! $BINARY keys show session_temp4c --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp4c --keyring-backend test > /dev/null 2>&1
fi
TEMP4C_ADDR=$($BINARY keys show session_temp4c -a --keyring-backend test)

EXPIRATION=$(get_future_expiration 192)
TX_RES=$($BINARY tx session create-session \
    "$TEMP4C_ADDR" \
    "/sparkdream.storage.v1.MsgClaimRequest,/sparkdream.storage.v1.MsgExtendClaim,/sparkdream.storage.v1.MsgCompleteRequest,/sparkdream.storage.v1.MsgDeclineRequest,/sparkdream.service.v1.MsgSubmitCheckpoint" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
    echo "  Storage worker 8-day session created"
    record_result "Storage worker profile past 7 days" "PASS"
    # The unfunded temp grantee cannot accept: free the pending slot.
    revoke_pending_session "$TEMP4C_ADDR" || true
else
    echo "  TX failed: $(echo "$TX_RESULT" | jq -r '.raw_log // .txhash // "unknown"' 2>/dev/null)"
    record_result "Storage worker profile past 7 days" "FAIL"
fi

# ========================================================================
# TEST 8e: The scanner worker profile (flag + checkpoint) past 7 days
# ========================================================================
# The second NarrowSessionProfiles entry: a key naming only an approved
# storage scanner's MsgFlagRemoved and the checkpoint is narrow.
echo "--- TEST 8e: Scanner worker profile past 7 days ---"

if ! $BINARY keys show session_temp4d --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp4d --keyring-backend test > /dev/null 2>&1
fi
TEMP4D_ADDR=$($BINARY keys show session_temp4d -a --keyring-backend test)

EXPIRATION=$(get_future_expiration 192)
TX_RES=$($BINARY tx session create-session \
    "$TEMP4D_ADDR" \
    "/sparkdream.storage.v1.MsgFlagRemoved,/sparkdream.service.v1.MsgSubmitCheckpoint" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
    echo "  Scanner worker 8-day session created"
    record_result "Scanner worker profile past 7 days" "PASS"
    # The unfunded temp grantee cannot accept: free the pending slot.
    revoke_pending_session "$TEMP4D_ADDR" || true
else
    echo "  TX failed: $(echo "$TX_RESULT" | jq -r '.raw_log // .txhash // "unknown"' 2>/dev/null)"
    record_result "Scanner worker profile past 7 days" "FAIL"
fi

# ========================================================================
# TEST 8f: Error - types of two profiles past 7 days
# ========================================================================
# The scanner's flag beside an operator message belongs to no one profile,
# so the key keeps max_expiration.
echo "--- TEST 8f: Error - two profiles past 7 days ---"

EXPIRATION=$(get_future_expiration 192)
TX_RES=$($BINARY tx session create-session \
    "$TEMP4D_ADDR" \
    "/sparkdream.storage.v1.MsgFlagRemoved,/sparkdream.storage.v1.MsgClaimRequest" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "exceeds.*max_expiration"; then
        echo "  Correctly rejected: two profiles past 7 days"
        record_result "Error: two profiles past 7 days" "PASS"
    else
        echo "  TX failed with unexpected error: $RAW_LOG"
        record_result "Error: two profiles past 7 days" "FAIL"
    fi
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: two profiles past 7 days" "FAIL"
    revoke_pending_session "$TEMP4D_ADDR" || true
fi

# ========================================================================
# TEST 9: Create session with zero spend limit (no fee delegation)
# ========================================================================
echo "--- TEST 9: Create session with zero spend limit ---"

if ! $BINARY keys show session_temp5 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp5 --keyring-backend test > /dev/null 2>&1
fi
TEMP5_ADDR=$($BINARY keys show session_temp5 -a --keyring-backend test)

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$TEMP5_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "0${BOND_DENOM}" \
    "$EXPIRATION" \
    "10" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

# Zero spend limit should be rejected (SESSION-4 fix: positive SpendLimit required)
if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
    echo "  Unexpectedly succeeded — zero spend limit should be rejected"
    record_result "Create session with zero spend limit rejected" "FAIL"
else
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // "unknown"' 2>/dev/null)
    if echo "$RAW_LOG" | grep -q "spend_limit must be positive"; then
        echo "  Correctly rejected: zero spend limit"
        record_result "Create session with zero spend limit rejected" "PASS"
    else
        echo "  TX failed but with unexpected error: $RAW_LOG"
        record_result "Create session with zero spend limit rejected" "FAIL"
    fi
fi

# ========================================================================
# TEST 10: Error - invalid denom
# ========================================================================
echo "--- TEST 10: Error - invalid denom ---"

if ! $BINARY keys show session_temp6 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp6 --keyring-backend test > /dev/null 2>&1
fi
TEMP6_ADDR=$($BINARY keys show session_temp6 -a --keyring-backend test)

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$TEMP6_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "50000000uatom" \
    "$EXPIRATION" \
    "100" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "denom\|uspark"; then
        echo "  Correctly rejected: invalid denom"
    else
        echo "  TX failed (expected): $RAW_LOG"
    fi
    record_result "Error: invalid denom" "PASS"
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: invalid denom" "FAIL"
fi

# ========================================================================
# TEST 11: Error - max_exec_count = 0 (legacy "unlimited" no longer allowed)
# ========================================================================
echo "--- TEST 11: Error - max_exec_count = 0 ---"

if ! $BINARY keys show session_temp7 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp7 --keyring-backend test > /dev/null 2>&1
fi
TEMP7_ADDR=$($BINARY keys show session_temp7 -a --keyring-backend test)

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$TEMP7_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "0" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "max_exec_count must be positive"; then
        echo "  Correctly rejected: zero max_exec_count"
        record_result "Error: zero max_exec_count" "PASS"
    else
        echo "  TX failed but with unexpected error: $RAW_LOG"
        record_result "Error: zero max_exec_count" "FAIL"
    fi
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: zero max_exec_count" "FAIL"
fi

# ========================================================================
# TEST 12: Error - max_exec_count exceeds params.max_exec_count
# ========================================================================
echo "--- TEST 12: Error - max_exec_count exceeds params cap ---"

if ! $BINARY keys show session_temp8 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp8 --keyring-backend test > /dev/null 2>&1
fi
TEMP8_ADDR=$($BINARY keys show session_temp8 -a --keyring-backend test)

# Read the live param so the test stays correct after governance changes,
# then request +1 over the cap.
PARAMS_MAX_EXEC=$($BINARY query session params --output json 2>&1 \
    | jq -r '.params.max_exec_count // "10000"')
OVER_CAP=$((PARAMS_MAX_EXEC + 1))

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$TEMP8_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "$OVER_CAP" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW_LOG=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW_LOG" | grep -qi "exceeds params.max_exec_count\|max_exec_count.*exceed"; then
        echo "  Correctly rejected: max_exec_count over cap ($OVER_CAP > $PARAMS_MAX_EXEC)"
        record_result "Error: max_exec_count exceeds cap" "PASS"
    else
        echo "  TX failed but with unexpected error: $RAW_LOG"
        record_result "Error: max_exec_count exceeds cap" "FAIL"
    fi
else
    echo "  Expected failure but TX succeeded"
    record_result "Error: max_exec_count exceeds cap" "FAIL"
fi

# ========================================================================
# TEST 13: Create session with max_exec_count = params cap (boundary)
# ========================================================================
echo "--- TEST 13: Create session with max_exec_count at params cap ---"

if ! $BINARY keys show session_temp9 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add session_temp9 --keyring-backend test > /dev/null 2>&1
fi
TEMP9_ADDR=$($BINARY keys show session_temp9 -a --keyring-backend test)

EXPIRATION=$(get_future_expiration 1)
TX_RES=$($BINARY tx session create-session \
    "$TEMP9_ADDR" \
    "/sparkdream.blog.v1.MsgCreatePost" \
    "50000000${BOND_DENOM}" \
    "$EXPIRATION" \
    "$PARAMS_MAX_EXEC" \
    --from session_granter \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    --gas 300000 \
    -y \
    --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
    SESSION=$($BINARY query session session "$GRANTER_ADDR" "$TEMP9_ADDR" --output json 2>&1)
    STORED_MAX_EXEC=$(echo "$SESSION" | jq -r '.session.max_exec_count // "0"')
    if [ "$STORED_MAX_EXEC" = "$PARAMS_MAX_EXEC" ]; then
        echo "  Session created with max_exec_count=$STORED_MAX_EXEC (== params cap)"
        record_result "Create session at max_exec_count cap" "PASS"
        revoke_pending_session "$TEMP9_ADDR" || true
    else
        echo "  Stored max_exec_count=$STORED_MAX_EXEC, expected $PARAMS_MAX_EXEC"
        record_result "Create session at max_exec_count cap" "FAIL"
    fi
else
    echo "  TX failed: $(echo "$TX_RESULT" | jq -r '.raw_log // "unknown"' 2>/dev/null)"
    record_result "Create session at max_exec_count cap" "FAIL"
fi

# ========================================================================
# Cleanup
# ========================================================================
# Sessions from tests 1 & 2 are accepted and left for query_test.sh; the
# temp-grantee sessions were revoked above so the granter holds no pending
# grants (cap 4) when exec_session_test.sh creates more.

# ========================================================================
# Results
# ========================================================================
echo "============================================"
echo "CREATE SESSION TEST RESULTS"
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
else
    echo ">>> ALL TESTS PASSED <<<"
    exit 0
fi
