#!/bin/bash

echo "--- TESTING: RETROACTIVE PUBLIC GOODS FUNDING (NOMINATIONS) ---"

# --- 0. SETUP ---
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    exit 1
fi

source "$SCRIPT_DIR/.test_env"

echo "Test Accounts:"
echo "  Alice:        $ALICE_ADDR"
echo "  Bob:          $BOB_ADDR"
echo "  Carol:        $CAROL_ADDR"
echo ""

# ========================================================================
# Helper Functions
# ========================================================================

wait_for_tx() {
    local TXHASH=$1
    local MAX_ATTEMPTS=60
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

extract_event_value() {
    local TX_RESULT=$1
    local EVENT_TYPE=$2
    local ATTR_KEY=$3
    echo "$TX_RESULT" | jq -r ".events[] | select(.type==\"$EVENT_TYPE\") | .attributes[] | select(.key==\"$ATTR_KEY\") | .value" | tr -d '"'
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

# ========================================================================
# PREREQUISITE: Check season status and transition to NOMINATION if needed
# ========================================================================
echo "=== PREREQUISITE: Check Season Status ==="
echo ""

SEASON_Q=$($BINARY query season current-season --output json 2>&1)
SEASON_STATUS=$(echo "$SEASON_Q" | jq -r '.status // "unknown"')
SEASON_NUMBER=$(echo "$SEASON_Q" | jq -r '.number // "0"')
echo "  Current season: #$SEASON_NUMBER"
echo "  Status: $SEASON_STATUS"

# Nominations require SEASON_STATUS_NOMINATION phase (status=5)
# Status 5 = NOMINATION, status 1 = ACTIVE. The nomination window opens automatically
# in BeginBlocker at (season.end_block - nomination_window_epochs * epoch_blocks).
# We can't force the transition via a msg — wait for the chain to reach that block.
if [ "$SEASON_STATUS" != "5" ] && [ "$SEASON_STATUS" != "SEASON_STATUS_NOMINATION" ]; then
    echo ""
    echo "  Season is not in NOMINATION phase (status: $SEASON_STATUS)."
    echo "  Waiting for nomination window to open via BeginBlocker..."

    # Compute nomination start block
    PARAMS_Q=$($BINARY query season params --output json 2>&1)
    NOM_WIN_EPOCHS=$(echo "$PARAMS_Q" | jq -r '.params.nomination_window_epochs // "5"')
    EPOCH_BLOCKS=$(echo "$PARAMS_Q" | jq -r '.params.epoch_blocks // "100"')
    END_BLOCK=$(echo "$SEASON_Q" | jq -r '.end_block // "1001"')
    NOM_START_BLOCK=$((END_BLOCK - NOM_WIN_EPOCHS * EPOCH_BLOCKS))
    CURRENT_BLOCK=$($BINARY status 2>&1 | jq -r '.sync_info.latest_block_height // "0"')
    echo "  Nomination start block: $NOM_START_BLOCK, current: $CURRENT_BLOCK, end: $END_BLOCK"

    if [ "$CURRENT_BLOCK" -ge "$END_BLOCK" ] 2>/dev/null; then
        echo "  Current block is past end_block — season already transitioning; aborting nomination tests."
    else
        WAIT_TARGET=$((NOM_START_BLOCK + 2))
        if [ "$CURRENT_BLOCK" -lt "$WAIT_TARGET" ] 2>/dev/null; then
            WAIT_BLOCKS=$((WAIT_TARGET - CURRENT_BLOCK))
            echo "  Waiting ~${WAIT_BLOCKS} blocks (${WAIT_BLOCKS}s) for nomination window..."
            WAITED=0
            MAX_WAIT=600
            while [ $WAITED -lt $MAX_WAIT ]; do
                CURRENT_BLOCK=$($BINARY status 2>&1 | jq -r '.sync_info.latest_block_height // "0"')
                if [ "$CURRENT_BLOCK" -ge "$WAIT_TARGET" ] 2>/dev/null; then
                    break
                fi
                sleep 5
                WAITED=$((WAITED + 5))
            done
        fi
        SEASON_Q=$($BINARY query season current-season --output json 2>&1)
        SEASON_STATUS=$(echo "$SEASON_Q" | jq -r '.status // "unknown"')
        echo "  Season status after wait: $SEASON_STATUS (block $CURRENT_BLOCK)"
        if [ "$SEASON_STATUS" != "5" ] && [ "$SEASON_STATUS" != "SEASON_STATUS_NOMINATION" ]; then
            echo "  Season still not in NOMINATION phase; nomination tests will fail."
        fi
    fi
fi

echo ""

# ========================================================================
# Helpers for this suite
# ========================================================================

# season_tx <from> <args...>: broadcast a season tx and wait for it.
# Sets TX_RESULT; returns 0 when the tx was delivered with code 0.
season_tx() {
    local FROM=$1
    shift
    local TX_RES
    TX_RES=$($BINARY tx season "$@" \
        --from "$FROM" \
        --chain-id $CHAIN_ID \
        --keyring-backend test \
        --fees 50000${BOND_DENOM} \
        -y \
        --output json 2>&1)
    submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"
}

# create_post <from> <title> <body>: echoes the new blog post id (empty on failure).
create_post() {
    local TX_RES
    TX_RES=$($BINARY tx blog create-post "$2" "$3" \
        --from "$1" \
        --chain-id $CHAIN_ID \
        --keyring-backend test \
        --fees 50000${BOND_DENOM} \
        -y \
        --output json 2>&1)
    if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
        extract_event_value "$TX_RESULT" "blog.post.created" "post_id"
    fi
}

# nomination_field <id> <field>: a field of the nomination. proto3 omits a
# zero uint64 from the CLI JSON, so a missing counter reads as 0.
nomination_field() {
    $BINARY query season get-nomination "$1" --output json 2>/dev/null | jq -r ".nomination.$2 // \"0\""
}

# supporter_counted <id> <address>: "true"/"false" for a supporter, "" if absent.
supporter_counted() {
    $BINARY query season list-nomination-supporters "$1" --output json 2>/dev/null |
        jq -r --arg a "$2" '.supporters[]? | select(.support.supporter == $a) | (.counted // false)'
}

raw_log() {
    echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null
}

# nomination_xp_granted: the XP the last tx granted from the "nomination"
# source (empty when it granted none).
nomination_xp_granted() {
    echo "$TX_RESULT" | jq -r '
        .events[]? | select(.type == "xp_granted")
        | (.attributes | map({(.key): .value}) | add)
        | select(.source == "nomination") | .amount' 2>/dev/null | tr -d '"' | head -1
}

# xp_nomination is read at runtime: an Operations Committee can change it.
XP_NOMINATION=$($BINARY query season params --output json 2>/dev/null | jq -r '.params.xp_nomination // "0"')

# expect_count <label> <id> <field> <want>
expect_count() {
    local GOT
    GOT=$(nomination_field "$2" "$3")
    if [ "$GOT" == "$4" ]; then
        echo "  $3 = $GOT"
        record_result "$1" "PASS"
    else
        echo "  $3 = $GOT, expected $4"
        record_result "$1" "FAIL"
    fi
}

# We need blog posts to reference in nominations
echo "=== PREREQUISITE: Create blog posts for content references ==="
echo ""

POST_ALICE=$(create_post alice "Outstanding Community Contribution" "This blog post documents a significant community contribution worthy of retroactive reward.")
echo "  Post by alice:        ID=$POST_ALICE"
POST_BOB=$(create_post bob "Second Contribution" "Another contribution for nomination testing.")
echo "  Post by bob:          ID=$POST_BOB"
POST_ALICE_2=$(create_post alice "A Later Contribution" "A second post by the same author.")
echo "  Second post by alice: ID=$POST_ALICE_2"
# quest_user was invited by alice in setup_test_accounts.sh.
POST_INVITEE=$(create_post quest_user "A Newcomer's Notes" "A post by a member alice invited.")
echo "  Post by quest_user:   ID=$POST_INVITEE"

if [ -z "$POST_ALICE" ] || [ -z "$POST_BOB" ] || [ -z "$POST_ALICE_2" ]; then
    echo "  Failed to create the blog posts the suite needs"
    exit 1
fi

echo ""
echo "=== NOMINATION TESTS ==="
echo ""

# ========================================================================
# TEST 1: The first nomination of a post opens it
# ========================================================================
echo "--- TEST 1: Nominate opens the nomination ---"

NOMINATION_ID=""
if season_tx bob nominate "blog/post/$POST_ALICE" "This contribution improved community engagement and should be retroactively rewarded."; then
    NOMINATION_ID=$(extract_event_value "$TX_RESULT" "nomination_created" "nomination_id")
    COUNTED=$(extract_event_value "$TX_RESULT" "nomination_supported" "counted")
    echo "  Nomination created: ID=$NOMINATION_ID (counted=$COUNTED)"
    if [ -n "$NOMINATION_ID" ] && [ "$COUNTED" == "true" ]; then
        record_result "Nominate opens the nomination" "PASS"
    else
        record_result "Nominate opens the nomination" "FAIL"
    fi
else
    echo "  Failed to nominate: $(raw_log)"
    record_result "Nominate opens the nomination" "FAIL"
fi

if [ -z "$NOMINATION_ID" ]; then
    echo "  No nomination to work with; the remaining tests cannot run."
    exit 1
fi

# ========================================================================
# TEST 2: Query get-nomination: author, nominator, supporter counts
# ========================================================================
echo "--- TEST 2: Query get-nomination ---"

NOM_Q=$($BINARY query season get-nomination $NOMINATION_ID --output json 2>&1)
NOM_REF=$(echo "$NOM_Q" | jq -r '.nomination.content_ref // empty')
NOM_NOMINATOR=$(echo "$NOM_Q" | jq -r '.nomination.nominator // empty')
NOM_AUTHOR=$(echo "$NOM_Q" | jq -r '.nomination.author // empty')
NOM_COUNT=$(echo "$NOM_Q" | jq -r '.nomination.supporter_count // "0"')
echo "  content_ref=$NOM_REF nominator=$NOM_NOMINATOR author=$NOM_AUTHOR supporter_count=$NOM_COUNT"
if [ "$NOM_REF" == "blog/post/$POST_ALICE" ] && [ "$NOM_NOMINATOR" == "$BOB_ADDR" ] && [ "$NOM_AUTHOR" == "$ALICE_ADDR" ] && [ "$NOM_COUNT" == "1" ]; then
    record_result "Query get-nomination" "PASS"
else
    record_result "Query get-nomination" "FAIL"
fi

# ========================================================================
# TEST 3: Query list-nominations
# ========================================================================
echo "--- TEST 3: Query list-nominations ---"

LIST_COUNT=$($BINARY query season list-nominations --output json 2>&1 | jq -r '.nominations | length' 2>/dev/null)
echo "  Total nominations: $LIST_COUNT"
if [ "${LIST_COUNT:-0}" -ge 1 ] 2>/dev/null; then
    record_result "Query list-nominations" "PASS"
else
    record_result "Query list-nominations" "FAIL"
fi

# ========================================================================
# TEST 4: Query list-nominations-by-creator
# ========================================================================
echo "--- TEST 4: Query list-nominations-by-creator ---"

BY_CREATOR=$($BINARY query season list-nominations-by-creator $BOB_ADDR --output json 2>&1 | jq -r '.nominations | length' 2>/dev/null)
echo "  Nominations opened by bob: $BY_CREATOR"
if [ "${BY_CREATOR:-0}" -ge 1 ] 2>/dev/null; then
    record_result "Query list-nominations-by-creator" "PASS"
else
    record_result "Query list-nominations-by-creator" "FAIL"
fi

# ========================================================================
# TEST 5: Fail: invalid content reference
# ========================================================================
echo "--- TEST 5: Fail: invalid content reference ---"

if season_tx bob nominate "invalid-ref" "This should fail"; then
    echo "  Should have been rejected"
    record_result "Invalid content ref rejected" "FAIL"
else
    echo "  Correctly rejected"
    record_result "Invalid content ref rejected" "PASS"
fi

# ========================================================================
# TEST 6: A second member nominating the same post adds support
# ========================================================================
echo "--- TEST 6: Nominating nominated content adds support ---"

if season_tx carol nominate "blog/post/$POST_ALICE" ""; then
    SUPPORTED_ID=$(extract_event_value "$TX_RESULT" "nomination_supported" "nomination_id")
    CREATED_ID=$(extract_event_value "$TX_RESULT" "nomination_created" "nomination_id")
    echo "  Supported nomination: ID=$SUPPORTED_ID (new nomination: '${CREATED_ID}')"
    if [ "$SUPPORTED_ID" == "$NOMINATION_ID" ] && [ -z "$CREATED_ID" ]; then
        record_result "Second nomination adds support" "PASS"
    else
        record_result "Second nomination adds support" "FAIL"
    fi
else
    echo "  Failed: $(raw_log)"
    record_result "Second nomination adds support" "FAIL"
fi
expect_count "Two supporters counted" "$NOMINATION_ID" supporter_count 2

# A nomination that counts earns xp_nomination. The grant is capped by the
# member's per-epoch XP allowance, so it may be smaller, never larger.
XP_GOT=$(nomination_xp_granted)
echo "  xp_nomination=$XP_NOMINATION, granted to carol: '${XP_GOT}'"
if [ "$XP_NOMINATION" == "0" ]; then
    if [ -z "$XP_GOT" ]; then
        record_result "No nomination XP while xp_nomination is 0" "PASS"
    else
        record_result "No nomination XP while xp_nomination is 0" "FAIL"
    fi
elif [ -n "$XP_GOT" ] && [ "$XP_GOT" -gt 0 ] 2>/dev/null && [ "$XP_GOT" -le "$XP_NOMINATION" ] 2>/dev/null; then
    record_result "Counted nomination earns XP" "PASS"
else
    record_result "Counted nomination earns XP" "FAIL"
fi

# ========================================================================
# TEST 7: Fail: the same member nominates the same content twice
# ========================================================================
echo "--- TEST 7: Fail: nominate the same content twice ---"

if season_tx bob nominate "blog/post/$POST_ALICE" ""; then
    echo "  Should have been rejected"
    record_result "Double nomination rejected" "FAIL"
elif raw_log | grep -q "already nominated this content"; then
    echo "  Correctly rejected: already nominated"
    record_result "Double nomination rejected" "PASS"
else
    echo "  Rejected for another reason: $(raw_log)"
    record_result "Double nomination rejected" "FAIL"
fi

# ========================================================================
# TEST 8: Fail: one voice per author
# ========================================================================
echo "--- TEST 8: Fail: a second nomination of the same author ---"

if season_tx bob nominate "blog/post/$POST_ALICE_2" "Another post by the author bob already backs"; then
    echo "  Should have been rejected"
    record_result "One voice per author" "FAIL"
elif raw_log | grep -q "already nominated content by this author"; then
    echo "  Correctly rejected: one voice per author"
    record_result "One voice per author" "PASS"
else
    echo "  Rejected for another reason: $(raw_log)"
    record_result "One voice per author" "FAIL"
fi

# ========================================================================
# TEST 9: Fail: one invitation hop from the author
# ========================================================================
echo "--- TEST 9: Fail: the author's inviter cannot nominate ---"

if [ -n "$POST_INVITEE" ]; then
    if season_tx alice nominate "blog/post/$POST_INVITEE" "A post by a member alice invited"; then
        echo "  Should have been rejected"
        record_result "Inviter of the author rejected" "FAIL"
    elif raw_log | grep -q "you invited this content's author"; then
        echo "  Correctly rejected: not independent of the author"
        record_result "Inviter of the author rejected" "PASS"
    else
        echo "  Rejected for another reason: $(raw_log)"
        record_result "Inviter of the author rejected" "FAIL"
    fi
else
    echo "  quest_user could not publish a post"
    record_result "Inviter of the author rejected" "FAIL"
fi

# ========================================================================
# TEST 10: Traded support does not count
# ========================================================================
echo "--- TEST 10: Traded support does not count ---"

# bob supports alice's post (test 1). alice now supports bob's post.
TRADE_ID=""
if season_tx alice nominate "blog/post/$POST_BOB" "Returning the favour"; then
    TRADE_ID=$(extract_event_value "$TX_RESULT" "nomination_supported" "nomination_id")
    COUNTED=$(extract_event_value "$TX_RESULT" "nomination_supported" "counted")
    echo "  alice nominated bob's post: ID=$TRADE_ID (counted=$COUNTED)"
    if [ -n "$TRADE_ID" ] && [ "$COUNTED" == "false" ]; then
        record_result "Returned support is not counted" "PASS"
    else
        record_result "Returned support is not counted" "FAIL"
    fi
else
    echo "  Failed: $(raw_log)"
    record_result "Returned support is not counted" "FAIL"
fi
# bob's support of alice's post stops counting; carol's still does.
expect_count "The first side stops counting" "$NOMINATION_ID" supporter_count 1
expect_count "Both supporters still listed" "$NOMINATION_ID" total_supporters 2

# ========================================================================
# TEST 11: Query list-nomination-supporters
# ========================================================================
echo "--- TEST 11: Query list-nomination-supporters ---"

BOB_COUNTED=$(supporter_counted "$NOMINATION_ID" "$BOB_ADDR")
CAROL_COUNTED=$(supporter_counted "$NOMINATION_ID" "$CAROL_ADDR")
echo "  bob counted=$BOB_COUNTED carol counted=$CAROL_COUNTED"
if [ "$BOB_COUNTED" == "false" ] && [ "$CAROL_COUNTED" == "true" ]; then
    record_result "Query list-nomination-supporters" "PASS"
else
    record_result "Query list-nomination-supporters" "FAIL"
fi

# ========================================================================
# TEST 12: Withdrawing one side of a trade makes the other count again
# ========================================================================
echo "--- TEST 12: Withdraw nomination ---"

if [ -n "$TRADE_ID" ] && season_tx alice withdraw-nomination "$TRADE_ID"; then
    echo "  alice withdrew from nomination $TRADE_ID"
    record_result "Withdraw nomination" "PASS"
else
    echo "  Failed: $(raw_log)"
    record_result "Withdraw nomination" "FAIL"
fi
expect_count "Support counts again after the withdrawal" "$NOMINATION_ID" supporter_count 2
if [ -n "$TRADE_ID" ]; then
    expect_count "Withdrawn nomination has no supporters" "$TRADE_ID" total_supporters 0
fi

# ========================================================================
# TEST 13: Fail: withdraw a nomination the member does not hold
# ========================================================================
echo "--- TEST 13: Fail: withdraw without a nomination ---"

if season_tx alice withdraw-nomination "$NOMINATION_ID"; then
    echo "  Should have been rejected"
    record_result "Withdraw without nomination rejected" "FAIL"
elif raw_log | grep -q "you have not nominated this content"; then
    echo "  Correctly rejected"
    record_result "Withdraw without nomination rejected" "PASS"
else
    echo "  Rejected for another reason: $(raw_log)"
    record_result "Withdraw without nomination rejected" "FAIL"
fi

# ========================================================================
# TEST 14: An author may nominate their own content, but it never counts
# ========================================================================
echo "--- TEST 14: Self-nomination opens but does not count ---"

SELF_ID=""
if season_tx alice nominate "blog/post/$POST_ALICE_2" "My own post, in case nobody else puts it forward"; then
    SELF_ID=$(extract_event_value "$TX_RESULT" "nomination_created" "nomination_id")
    COUNTED=$(extract_event_value "$TX_RESULT" "nomination_supported" "counted")
    echo "  alice nominated her own post: ID=$SELF_ID (counted=$COUNTED)"
    if [ -n "$SELF_ID" ] && [ "$COUNTED" == "false" ]; then
        record_result "Self-nomination opens the nomination" "PASS"
    else
        record_result "Self-nomination opens the nomination" "FAIL"
    fi
else
    echo "  Failed: $(raw_log)"
    record_result "Self-nomination opens the nomination" "FAIL"
fi
if [ -n "$SELF_ID" ]; then
    XP_GOT=$(nomination_xp_granted)
    expect_count "Self-nomination is not counted" "$SELF_ID" supporter_count 0
    if [ -z "$XP_GOT" ]; then
        echo "  no nomination XP for the author's own nomination"
        record_result "Self-nomination earns no XP" "PASS"
    else
        echo "  the author's own nomination earned $XP_GOT XP"
        record_result "Self-nomination earns no XP" "FAIL"
    fi
fi

# ========================================================================
# TEST 15: No DREAM is locked by a nomination
# ========================================================================
echo "--- TEST 15: Nominating locks no DREAM ---"

STAKED_BEFORE=$($BINARY query rep get-member $CAROL_ADDR --output json 2>/dev/null | jq -r '.member.staked_dream // "0"')
if season_tx carol nominate "blog/post/$POST_BOB" ""; then
    STAKED_AFTER=$($BINARY query rep get-member $CAROL_ADDR --output json 2>/dev/null | jq -r '.member.staked_dream // "0"')
    echo "  carol staked_dream before=$STAKED_BEFORE after=$STAKED_AFTER"
    if [ "$STAKED_BEFORE" == "$STAKED_AFTER" ]; then
        record_result "Nominating locks no DREAM" "PASS"
    else
        record_result "Nominating locks no DREAM" "FAIL"
    fi
else
    echo "  Failed: $(raw_log)"
    record_result "Nominating locks no DREAM" "FAIL"
fi

# ========================================================================
# SUMMARY
# ========================================================================
echo "============================================"
echo "NOMINATION TEST RESULTS"
echo "============================================"

for i in "${!TEST_NAMES[@]}"; do
    printf "  %-50s %s\n" "${TEST_NAMES[$i]}" "${RESULTS[$i]}"
done

echo ""
echo "  Passed: $PASS_COUNT / $((PASS_COUNT + FAIL_COUNT))"
echo ""

if [ $FAIL_COUNT -gt 0 ]; then
    echo ">>> SOME NOMINATION TESTS FAILED <<<"
    exit 1
else
    echo ">>> ALL NOMINATION TESTS PASSED <<<"
    exit 0
fi
