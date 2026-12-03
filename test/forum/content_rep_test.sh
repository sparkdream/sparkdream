#!/bin/bash

echo "--- TESTING: FORUM CONTENT REPUTATION (backing a post earns its author rep) ---"

# Backing a forum post is the x/rep content conviction stake
# (tx rep stake stake-target-forum-content <post> <amount>). Besides counting
# as conviction it earns the post's author per-tag reputation once per rep
# epoch (x/rep keeper/content_rep.go; forum's own post conviction stake is
# gone). This exercises, on forum posts:
#   - the retired stake commands are no longer there
#   - an ESTABLISHED+ staker's stake credits the author under the post's tags
#     and x/rep records what the post earned (query rep content-rep)
#   - a reply with no tags is credited under its thread root's tags
#   - a post with no tags anywhere is credited under the "untagged" bucket
#   - a stake from a member below ESTABLISHED counts as conviction and earns
#     the author nothing
#   - a self-stake is refused
#   - a hide that stands takes back exactly what the post earned
#   - an author who deletes a post forfeits what it earned
#
# Timing: the rep epoch is 10 blocks on this chain and a stake earns from
# the second per-epoch pass that sees it (it must be held a whole epoch), so
# the waits below poll for up to three epochs. hidden_expiration is 15s in
# the testparams build, which drives the clawback.

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
source "$SCRIPT_DIR/../lib/denoms.sh"
source "$SCRIPT_DIR/../lib/ops_committee.sh"
source "$SCRIPT_DIR/_lib_params.sh"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    echo "   Run: bash setup_test_accounts.sh"
    exit 1
fi

source "$SCRIPT_DIR/.test_env"

# Ephemeral posts must outlive the accrual waits and the hide window.
bump_ephemeral_ttl 900 || {
    echo "Failed to bump ephemeral_ttl; aborting."
    exit 1
}

echo "Alice (CORE, staker):                $ALICE_ADDR"
echo "Poster 2 (member, post author):      $POSTER2_ADDR"
echo "Sentinel 1 (hides the post):         $SENTINEL1_ADDR"
echo "Category for test posts:             ${TEST_CATEGORY_ID:-1}"
echo ""

# x/rep StakeTargetType numbers, as the content queries take them.
FORUM_CONTENT=5

# ============================================================================
# Helpers
# ============================================================================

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
    [ "$CODE" == "0" ]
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

# Build COUNT EPIC interims for $ACCOUNT to push it past the ESTABLISHED trust
# gate that bonding a content-sentinel requires (mirrors unhide_post_test.sh).
bootstrap_reputation() {
    local ACCOUNT=$1
    local COUNT=$2
    echo "  Bootstrapping $COUNT EPIC interims for $ACCOUNT..."

    for i in $(seq 1 $COUNT); do
        TX_RES=$($BINARY tx rep create-interim other 0 "cr-sentinel-$i" epic 999999999 \
            --from $ACCOUNT \
            --chain-id $CHAIN_ID \
            --keyring-backend test \
            --fees 5000${BOND_DENOM} \
            -y \
            --output json 2>&1)
        if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
            echo "    Failed to create interim $i"
            return 1
        fi
        INTERIM_ID=$(extract_event_value "$TX_RESULT" "interim_created" "interim_id")
        if ! ops_approve_interim "$INTERIM_ID" "content rep test setup"; then
            echo "    Failed to approve interim $INTERIM_ID: $OPS_COMMITTEE_ERROR"
            return 1
        fi
        echo "    Completed interim $i/$COUNT (ID: $INTERIM_ID)"
    done
    echo "  Reputation bootstrapped for $ACCOUNT"
}

# forum_rep_for returns the member's forum_rep_per_tag entry for the tag as a
# decimal string (zero when absent).
forum_rep_for() {
    local ADDR=$1 TAG=$2
    $BINARY query rep get-member "$ADDR" --output json 2>/dev/null \
        | jq -r --arg t "$TAG" '.member.forum_rep_per_tag[$t] // "0"'
}

# content_rep_total returns what the post earned its author this season
# (zero when it has no record).
content_rep_total() {
    local POST_ID=$1
    $BINARY query rep content-rep $FORUM_CONTENT "$POST_ID" --output json 2>/dev/null \
        | jq -r '.total // "0"'
}

# content_rep_for_tag returns the amount recorded under one tag for a post.
content_rep_for_tag() {
    local POST_ID=$1 TAG=$2
    $BINARY query rep content-rep $FORUM_CONTENT "$POST_ID" --output json 2>/dev/null \
        | jq -r --arg t "$TAG" '[.record.amounts[]? | select(.tag==$t) | .amount] | first // "0"'
}

# dec_gt returns 0 (true) when $1 > $2 as decimals.
dec_gt() {
    awk -v a="$1" -v b="$2" 'BEGIN{exit !(a+0 > b+0)}'
}

# wait_for_content_rep polls until the post has earned something, for up to
# $2 seconds (default 240: three 10-block epochs with margin).
wait_for_content_rep() {
    local POST_ID=$1 TIMEOUT=${2:-240} WAITED=0
    while [ $WAITED -lt $TIMEOUT ]; do
        if dec_gt "$(content_rep_total "$POST_ID")" "0"; then
            return 0
        fi
        sleep 6
        WAITED=$((WAITED + 6))
    done
    return 1
}

create_post() {
    # $1 = account, $2 = parent id (0 = new thread), $3 = content, $4 = tags ("" = none)
    local ACCOUNT=$1 PARENT=$2 CONTENT=$3 TAGS=$4
    local TAG_ARGS=()
    if [ -n "$TAGS" ]; then
        TAG_ARGS=(--tags "$TAGS")
    fi
    TX_RES=$($BINARY tx forum create-post --gas 500000 \
        $CATEGORY_ID "$PARENT" "$CONTENT" \
        "${TAG_ARGS[@]}" \
        --from "$ACCOUNT" \
        --chain-id $CHAIN_ID \
        --keyring-backend test \
        --fees 50000${BOND_DENOM} \
        -y \
        --output json 2>&1)
    NEW_POST_ID=""
    if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
        NEW_POST_ID=$(extract_event_value "$TX_RESULT" "post_created" "post_id")
        return 0
    fi
    echo "  create-post failed: $(echo "$TX_RESULT" | jq -r '.raw_log // empty')"
    return 1
}

stake_on_post() {
    # $1 = account, $2 = post id, $3 = amount (uDREAM). Sets TX_RESULT.
    TX_RES=$($BINARY tx rep stake --gas 500000 \
        "stake-target-forum-content" "$2" "$3" \
        --from "$1" \
        --chain-id $CHAIN_ID \
        --keyring-backend test \
        --fees 50000${BOND_DENOM} \
        -y \
        --output json 2>&1)
    submit_tx_and_wait "$TX_RES"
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

CATEGORY_ID="${TEST_CATEGORY_ID:-1}"
# Registered tags of the test genesis, one per fixture so each post's credit
# can be read on its own.
MAIN_TAG="cryptography"     # poster2's tagged post (the clawback target)
THREAD_TAG="documentation"  # alice's thread root; poster2's untagged reply inherits it
LOW_TAG="security"          # poster2's post backed only by carol (PROVISIONAL)
UNTAGGED="untagged"         # x/rep's reserved bucket

# 20 DREAM earns 1 reputation per epoch at the default 0.05 per DREAM, so
# three backed posts stay under the author's cap of 5 per epoch.
STAKE_AMOUNT="20000000"

# ============================================================================
# TEST 1: the retired forum stake is gone.
# ============================================================================
echo "--- TEST 1: forum's own stake commands and queries are gone ---"
GONE_OK=true
# An unknown subcommand with --help prints the parent's help and exits 0, so
# look for the names in the command lists instead.
FORUM_TX_HELP=$($BINARY tx forum --help 2>&1)
FORUM_Q_HELP=$($BINARY query forum --help 2>&1)
for CMD in stake-post-conviction release-post-conviction; do
    if echo "$FORUM_TX_HELP" | grep -q "$CMD"; then
        echo "  tx forum $CMD still exists"
        GONE_OK=false
    fi
done
for CMD in get-post-conviction-stake post-conviction-stakes-by-staker post-conviction-stakes-by-post; do
    if echo "$FORUM_Q_HELP" | grep -q "$CMD"; then
        echo "  query forum $CMD still exists"
        GONE_OK=false
    fi
done
if $BINARY query forum params --output json 2>/dev/null | jq -e '.params | has("post_conviction_lock_seconds")' > /dev/null 2>&1; then
    echo "  forum params still carry post_conviction_lock_seconds"
    GONE_OK=false
fi
if [ "$GONE_OK" == "true" ]; then
    record_result "Retired forum stake is gone" "PASS"
else
    record_result "Retired forum stake is gone" "FAIL"
fi

# ============================================================================
# TEST 2: the content reputation params are set.
# ============================================================================
echo "--- TEST 2: x/rep carries the content reputation params ---"
REP_PARAMS=$($BINARY query rep params --output json 2>&1)
CR_RATE=$(echo "$REP_PARAMS" | jq -r '.params.content_rep_per_dream_per_epoch // "0"')
CR_CAP=$(echo "$REP_PARAMS" | jq -r '.params.max_content_rep_per_author_per_epoch // "0"')
CR_BOND=$(echo "$REP_PARAMS" | jq -r '.params.content_rep_min_author_bond // "0"')
echo "  rate=$CR_RATE cap=$CR_CAP min_author_bond=$CR_BOND"
if dec_gt "$CR_RATE" "0" && dec_gt "$CR_CAP" "0" && dec_gt "$CR_BOND" "0"; then
    record_result "Content reputation params set" "PASS"
else
    record_result "Content reputation params set" "FAIL"
fi

# ============================================================================
# FIXTURES
# ============================================================================
echo "=== FIXTURES ==="
create_post alice 0 "Alice's own post (self-stake reject)." "$MAIN_TAG" || exit 1
ALICE_POST_ID=$NEW_POST_ID
create_post poster2 0 "Poster2's tagged post: backed, then hidden." "$MAIN_TAG" || exit 1
MAIN_POST_ID=$NEW_POST_ID
create_post alice 0 "Alice's tagged thread; poster2 replies without tags." "$THREAD_TAG" || exit 1
THREAD_ROOT_ID=$NEW_POST_ID
create_post poster2 "$THREAD_ROOT_ID" "Poster2's reply, no tags of its own." "" || exit 1
REPLY_POST_ID=$NEW_POST_ID
create_post poster2 0 "Poster2's post with no tags at all." "" || exit 1
BARE_POST_ID=$NEW_POST_ID
create_post poster2 0 "Poster2's post backed only by a PROVISIONAL member." "$LOW_TAG" || exit 1
LOW_POST_ID=$NEW_POST_ID
echo "  alice post=$ALICE_POST_ID main=$MAIN_POST_ID thread_root=$THREAD_ROOT_ID reply=$REPLY_POST_ID bare=$BARE_POST_ID low=$LOW_POST_ID"
echo ""

# ============================================================================
# TEST 3: self-stake refused.
# ============================================================================
echo "--- TEST 3: alice cannot back her own post ---"
stake_on_post alice "$ALICE_POST_ID" "$STAKE_AMOUNT"
TX_CODE=$(echo "$TX_RESULT" | jq -r '.code // "0"')
if [ "$TX_CODE" != "0" ]; then
    record_result "Self-stake refused" "PASS"
else
    echo "  Expected a refusal; the stake went through"
    record_result "Self-stake refused" "FAIL"
fi

# ============================================================================
# TEST 4: alice backs three posts by poster2; carol (PROVISIONAL) backs the
# fourth.
# ============================================================================
echo "--- TEST 4: stakes open on tagged, untagged-reply and untagged posts ---"
MAIN_REP_PRE=$(forum_rep_for "$POSTER2_ADDR" "$MAIN_TAG")
THREAD_REP_PRE=$(forum_rep_for "$POSTER2_ADDR" "$THREAD_TAG")
BARE_REP_PRE=$(forum_rep_for "$POSTER2_ADDR" "$UNTAGGED")
LOW_REP_PRE=$(forum_rep_for "$POSTER2_ADDR" "$LOW_TAG")

STAKES_OK=true
for POST in "$MAIN_POST_ID" "$REPLY_POST_ID" "$BARE_POST_ID"; do
    stake_on_post alice "$POST" "$STAKE_AMOUNT"
    if ! check_tx_success "$TX_RESULT"; then
        echo "  stake on post $POST failed: $(echo "$TX_RESULT" | jq -r '.raw_log // empty')"
        STAKES_OK=false
    fi
done
if [ "$STAKES_OK" == "true" ]; then
    record_result "Stakes open on untagged posts too" "PASS"
else
    record_result "Stakes open on untagged posts too" "FAIL"
fi

# carol is a genesis member at PROVISIONAL with DREAM of her own.
CAROL_ADDR=$($BINARY keys show carol -a --keyring-backend test)
CAROL_TRUST=$($BINARY query rep get-member "$CAROL_ADDR" --output json 2>/dev/null | jq -r '.member.trust_level // "TRUST_LEVEL_NEW"')
LOW_STAKED=false
case "$CAROL_TRUST" in
    TRUST_LEVEL_NEW|TRUST_LEVEL_PROVISIONAL)
        stake_on_post carol "$LOW_POST_ID" "$STAKE_AMOUNT"
        if check_tx_success "$TX_RESULT"; then
            LOW_STAKED=true
        else
            echo "  carol's stake failed: $(echo "$TX_RESULT" | jq -r '.raw_log // empty')"
        fi
        ;;
    *)
        echo "  carol is $CAROL_TRUST (an earlier test raised her); skipping the below-ESTABLISHED case"
        ;;
esac

# ============================================================================
# TEST 5: the tagged post earns its author reputation under its tag.
# ============================================================================
echo "--- TEST 5: a backed post credits its author under the post's tag ---"
echo "  Waiting for the per-epoch pass (up to 240s)..."
if wait_for_content_rep "$MAIN_POST_ID"; then
    MAIN_REP_POST=$(forum_rep_for "$POSTER2_ADDR" "$MAIN_TAG")
    RECORD=$($BINARY query rep content-rep $FORUM_CONTENT "$MAIN_POST_ID" --output json 2>&1)
    REC_AUTHOR=$(echo "$RECORD" | jq -r '.record.author // ""')
    REC_TAG_AMOUNT=$(content_rep_for_tag "$MAIN_POST_ID" "$MAIN_TAG")
    echo "  poster2 forum_rep[$MAIN_TAG]: $MAIN_REP_PRE -> $MAIN_REP_POST; record author=$REC_AUTHOR amount[$MAIN_TAG]=$REC_TAG_AMOUNT"
    if dec_gt "$MAIN_REP_POST" "$MAIN_REP_PRE" && [ "$REC_AUTHOR" == "$POSTER2_ADDR" ] && dec_gt "$REC_TAG_AMOUNT" "0"; then
        record_result "Backed post credits author under its tag" "PASS"
    else
        record_result "Backed post credits author under its tag" "FAIL"
    fi
else
    echo "  Post $MAIN_POST_ID earned nothing within the wait"
    record_result "Backed post credits author under its tag" "FAIL"
fi

# ============================================================================
# TEST 6: the untagged reply is credited under its thread root's tag.
# ============================================================================
echo "--- TEST 6: an untagged reply is credited under its thread root's tag ---"
if wait_for_content_rep "$REPLY_POST_ID" 120; then
    THREAD_REP_POST=$(forum_rep_for "$POSTER2_ADDR" "$THREAD_TAG")
    REPLY_TAG_AMOUNT=$(content_rep_for_tag "$REPLY_POST_ID" "$THREAD_TAG")
    REPLY_UNTAGGED=$(content_rep_for_tag "$REPLY_POST_ID" "$UNTAGGED")
    echo "  poster2 forum_rep[$THREAD_TAG]: $THREAD_REP_PRE -> $THREAD_REP_POST; record amount[$THREAD_TAG]=$REPLY_TAG_AMOUNT amount[$UNTAGGED]=$REPLY_UNTAGGED"
    if dec_gt "$THREAD_REP_POST" "$THREAD_REP_PRE" && dec_gt "$REPLY_TAG_AMOUNT" "0" && ! dec_gt "$REPLY_UNTAGGED" "0"; then
        record_result "Untagged reply inherits root tags" "PASS"
    else
        record_result "Untagged reply inherits root tags" "FAIL"
    fi
else
    echo "  Reply $REPLY_POST_ID earned nothing within the wait"
    record_result "Untagged reply inherits root tags" "FAIL"
fi

# ============================================================================
# TEST 7: the post with no tags at all is credited under "untagged".
# ============================================================================
echo "--- TEST 7: a post with no tags is credited under the untagged bucket ---"
if wait_for_content_rep "$BARE_POST_ID" 120; then
    BARE_REP_POST=$(forum_rep_for "$POSTER2_ADDR" "$UNTAGGED")
    BARE_AMOUNT=$(content_rep_for_tag "$BARE_POST_ID" "$UNTAGGED")
    echo "  poster2 forum_rep[$UNTAGGED]: $BARE_REP_PRE -> $BARE_REP_POST; record amount[$UNTAGGED]=$BARE_AMOUNT"
    if dec_gt "$BARE_REP_POST" "$BARE_REP_PRE" && dec_gt "$BARE_AMOUNT" "0"; then
        record_result "Untagged post uses the untagged bucket" "PASS"
    else
        record_result "Untagged post uses the untagged bucket" "FAIL"
    fi
else
    echo "  Post $BARE_POST_ID earned nothing within the wait"
    record_result "Untagged post uses the untagged bucket" "FAIL"
fi

# ============================================================================
# TEST 8: a stake from a member below ESTABLISHED is conviction only.
# ============================================================================
if [ "$LOW_STAKED" == "true" ]; then
    echo "--- TEST 8: a PROVISIONAL member's stake counts as conviction and earns the author nothing ---"
    # The posts above were credited by passes this stake was also in.
    LOW_TOTAL=$(content_rep_total "$LOW_POST_ID")
    LOW_REP_POST=$(forum_rep_for "$POSTER2_ADDR" "$LOW_TAG")
    CONV=$($BINARY query rep content-conviction $FORUM_CONTENT "$LOW_POST_ID" --output json 2>&1)
    LOW_STAKERS=$(echo "$CONV" | jq -r '.staker_count // "0"')
    LOW_STAKED_TOTAL=$(echo "$CONV" | jq -r '.total_staked // "0"')
    echo "  record total=$LOW_TOTAL forum_rep[$LOW_TAG]: $LOW_REP_PRE -> $LOW_REP_POST; stakers=$LOW_STAKERS staked=$LOW_STAKED_TOTAL"
    if ! dec_gt "$LOW_TOTAL" "0" && ! dec_gt "$LOW_REP_POST" "$LOW_REP_PRE" && [ "$LOW_STAKERS" == "1" ] && dec_gt "$LOW_STAKED_TOTAL" "0"; then
        record_result "Stake below ESTABLISHED earns no rep" "PASS"
    else
        record_result "Stake below ESTABLISHED earns no rep" "FAIL"
    fi
fi

# ============================================================================
# SETUP FOR TEST 9: sentinel1 must be a bonded content sentinel.
# ============================================================================
echo "--- SETUP: ensure sentinel1 is a bonded content-sentinel ---"
SENTINEL_READY=true
SENTINEL_STATUS=$($BINARY query rep bonded-role content-sentinel "$SENTINEL1_ADDR" --output json 2>&1)
if echo "$SENTINEL_STATUS" | grep -qi "error\|not found"; then
    if ! bootstrap_reputation sentinel1 3; then
        echo "  Failed to bootstrap sentinel1 reputation; skipping the clawback test."
        SENTINEL_READY=false
    else
        echo "  Bonding sentinel1 (500 DREAM)..."
        TX_RES=$($BINARY tx rep bond-role content-sentinel \
            "500000000" \
            --from sentinel1 \
            --chain-id $CHAIN_ID \
            --keyring-backend test \
            --fees 5000${BOND_DENOM} \
            -y \
            --output json 2>&1)
        if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
            echo "  Failed to bond sentinel1: $(echo "$TX_RESULT" | jq -r '.raw_log')"
            SENTINEL_READY=false
        else
            echo "  Sentinel1 bonded"
        fi
    fi
else
    echo "  Sentinel1 already bonded (skipping bootstrap)"
fi
echo ""

# ============================================================================
# TEST 9: a hide that stands takes back what the post earned.
# ============================================================================
echo "--- TEST 9: a standing hide takes back the post's reputation ---"
if [ "$SENTINEL_READY" != "true" ]; then
    echo "  Sentinel1 prerequisite unmet; cannot exercise the clawback."
    record_result "Standing hide claws back content rep" "FAIL"
else
    TX_RES=$($BINARY tx forum hide-post \
        "$MAIN_POST_ID" \
        "1" \
        "Content rep e2e: hidden by sentinel1" \
        --gas 400000 \
        --from sentinel1 \
        --chain-id $CHAIN_ID \
        --keyring-backend test \
        --fees 5000${BOND_DENOM} \
        -y \
        --output json 2>&1)
    if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
        echo "  Failed to hide the post: $(echo "$TX_RESULT" | jq -r '.raw_log')"
        record_result "Standing hide claws back content rep" "FAIL"
    else
        # A hidden post stops earning, so both figures are stable from here
        # until the hide stands. MAIN_TAG is on no other backed post.
        EARNED=$(content_rep_total "$MAIN_POST_ID")
        REP_PRE_CLAW=$(forum_rep_for "$POSTER2_ADDR" "$MAIN_TAG")
        echo "  post earned $EARNED; poster2 forum_rep[$MAIN_TAG] before the hide stands: $REP_PRE_CLAW"

        echo "  Waiting for the hide to stand (hidden_expiration 15s)..."
        sleep 20
        POLL_ATTEMPTS=0
        POST_STATUS=""
        while [ $POLL_ATTEMPTS -lt 10 ]; do
            POST_STATUS=$($BINARY query forum get-post "$MAIN_POST_ID" --output json 2>&1 | jq -r '(.post.status // "")')
            if [ "$POST_STATUS" == "POST_STATUS_DELETED" ]; then
                break
            fi
            POLL_ATTEMPTS=$((POLL_ATTEMPTS + 1))
            sleep 6
        done

        EARNED_AFTER=$(content_rep_total "$MAIN_POST_ID")
        REP_POST_CLAW=$(forum_rep_for "$POSTER2_ADDR" "$MAIN_TAG")
        EXPECTED=$(awk -v a="$REP_PRE_CLAW" -v b="$EARNED" 'BEGIN{d=a-b; if (d<0) d=0; printf "%.6f", d}')
        GOT=$(awk -v a="$REP_POST_CLAW" 'BEGIN{printf "%.6f", a+0}')
        echo "  post status: $POST_STATUS; record total now $EARNED_AFTER; forum_rep[$MAIN_TAG] now $REP_POST_CLAW (expected $EXPECTED)"

        CLAW_OK=true
        if [ "$POST_STATUS" != "POST_STATUS_DELETED" ]; then
            echo "  FAIL: the hide did not stand (post not tombstoned)"
            CLAW_OK=false
        fi
        if ! dec_gt "$EARNED" "0"; then
            echo "  FAIL: the post had earned nothing to take back"
            CLAW_OK=false
        fi
        if dec_gt "$EARNED_AFTER" "0"; then
            echo "  FAIL: the post's record survived the clawback"
            CLAW_OK=false
        fi
        if [ "$GOT" != "$EXPECTED" ]; then
            echo "  FAIL: the author's reputation did not drop by exactly what the post earned"
            CLAW_OK=false
        fi
        if [ "$CLAW_OK" == "true" ]; then
            record_result "Standing hide claws back content rep" "PASS"
        else
            record_result "Standing hide claws back content rep" "FAIL"
        fi
    fi
fi

# ============================================================================
# TEST 10: an author who deletes a post forfeits what it earned.
# ============================================================================
echo "--- TEST 10: deleting a post forfeits the reputation it earned ---"
# poster2's untagged post: its credit sits under "untagged", which no other
# backed post of poster2 uses.
BARE_EARNED=$(content_rep_total "$BARE_POST_ID")
TX_RES=$($BINARY tx forum delete-post "$BARE_POST_ID" \
    --gas 400000 \
    --from poster2 \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 50000${BOND_DENOM} \
    -y \
    --output json 2>&1)
if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
    BARE_EARNED_AFTER=$(content_rep_total "$BARE_POST_ID")
    BARE_REP_AFTER=$(forum_rep_for "$POSTER2_ADDR" "$UNTAGGED")
    echo "  post had earned $BARE_EARNED; record total now $BARE_EARNED_AFTER; poster2 forum_rep[$UNTAGGED] now $BARE_REP_AFTER"
    # A pass may have credited the post between the read above and the
    # delete, so assert on the end state: nothing recorded, nothing kept.
    if dec_gt "$BARE_EARNED" "0" && ! dec_gt "$BARE_EARNED_AFTER" "0" && ! dec_gt "$BARE_REP_AFTER" "0"; then
        record_result "Deleting a post forfeits its content rep" "PASS"
    else
        record_result "Deleting a post forfeits its content rep" "FAIL"
    fi
else
    echo "  delete-post failed: $(echo "$TX_RESULT" | jq -r '.raw_log // empty')"
    record_result "Deleting a post forfeits its content rep" "FAIL"
fi

# ============================================================================
# SUMMARY
# ============================================================================
echo "============================================"
echo "FORUM CONTENT REPUTATION TEST RESULTS"
echo "============================================"
echo ""
for i in "${!TEST_NAMES[@]}"; do
    printf "  %-50s %s\n" "${TEST_NAMES[$i]}" "${RESULTS[$i]}"
done
echo ""
echo "Total: $((PASS_COUNT + FAIL_COUNT))   Passed: $PASS_COUNT   Failed: $FAIL_COUNT"
echo ""
if [ $FAIL_COUNT -gt 0 ]; then
    exit 1
fi
