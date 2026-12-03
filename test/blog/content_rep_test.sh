#!/bin/bash

echo "--- TESTING: BLOG CONTENT REPUTATION (backing a bonded dream earns its author rep) ---"

# Backing a dream is the x/rep content conviction stake
# (tx rep stake stake-target-blog-content <post> <amount>). It earns the
# author per-tag reputation once per rep epoch (x/rep keeper/content_rep.go),
# but only for a dream whose author bond is at least
# content_rep_min_author_bond: nobody but the author can hide a dream, so an
# upheld content challenge, which needs a bond, is the only verdict that can
# take the reputation back. This exercises:
#   - a bonded dream earns its author reputation under its tags
#   - an unbonded dream earns nothing, though the stake counts as conviction
#   - a bonded reply is credited under its post's tags
#   - taking the bond below the minimum forfeits what the dream earned and
#     stops the accrual
#   - an author who deletes their own reply forfeits what it earned
#
# Author: bob (a genesis member who posts nothing else in this suite, so the
# blog post rate limit that earlier tests use up for alice is not in the
# way). Staker: alice (CORE). The rep epoch is 10 blocks; a stake earns from
# the second per-epoch pass that sees it, so the waits poll for up to three
# epochs.

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    exit 1
fi
source "$SCRIPT_DIR/.test_env"

ALICE_ADDR=$($BINARY keys show alice -a --keyring-backend test)
BOB_ADDR=$($BINARY keys show bob -a --keyring-backend test)
AUTHOR=bob
AUTHOR_ADDR=$BOB_ADDR
STAKER=alice
echo "Bob (author):   $BOB_ADDR"
echo "Alice (staker): $ALICE_ADDR"
echo ""

# x/rep StakeTargetType numbers, as the content queries take them.
BLOG_CONTENT=4
BLOG_AUTHOR_BOND=7
BLOG_REPLY_CONTENT=11

wait_for_tx() {
    local TXHASH=$1
    local ATTEMPT=0
    while [ $ATTEMPT -lt 20 ]; do
        RESULT=$($BINARY q tx $TXHASH --output json 2>&1)
        if echo "$RESULT" | jq -e '.code' > /dev/null 2>&1; then
            echo "$RESULT"
            return 0
        fi
        ATTEMPT=$((ATTEMPT + 1))
        sleep 1
    done
    return 1
}

# submit_tx_and_wait sets TX_RESULT to the delivered tx (or the broadcast
# response when the tx was rejected at CheckTx).
submit_tx_and_wait() {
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
    sleep 4
    TX_RESULT=$(wait_for_tx "$TXHASH")
    return 0
}

tx_code() { echo "$1" | jq -r '.code // "1"' 2>/dev/null; }
raw_log() { echo "$1" | jq -r '.raw_log // empty' 2>/dev/null; }

extract_event_value() {
    echo "$1" | jq -r ".events[] | select(.type==\"$2\") | .attributes[] | select(.key==\"$3\") | .value" 2>/dev/null | tr -d '"' | head -1
}

PASS_COUNT=0
FAIL_COUNT=0
pass() { echo "  [ OK ] $1"; PASS_COUNT=$((PASS_COUNT + 1)); }
fail() { echo "  [FAIL] $1"; FAIL_COUNT=$((FAIL_COUNT + 1)); }

dec_gt() { awk -v a="$1" -v b="$2" 'BEGIN{exit !(a+0 > b+0)}'; }
dec_eq() { awk -v a="$1" -v b="$2" 'BEGIN{d=a-b; if (d<0) d=-d; exit !(d < 0.0000005)}'; }

forum_rep_for() { # addr tag
    $BINARY query rep get-member "$1" --output json 2>/dev/null \
        | jq -r --arg t "$2" '.member.forum_rep_per_tag[$t] // "0"'
}

content_rep_total() { # target_type id
    $BINARY query rep content-rep "$1" "$2" --output json 2>/dev/null | jq -r '.total // "0"'
}

content_rep_for_tag() { # target_type id tag
    $BINARY query rep content-rep "$1" "$2" --output json 2>/dev/null \
        | jq -r --arg t "$3" '[.record.amounts[]? | select(.tag==$t) | .amount] | first // "0"'
}

# wait_until_total_above polls until the content's recorded total exceeds a
# floor, for up to $4 seconds (default 240).
wait_until_total_above() { # target_type id floor [timeout]
    local TIMEOUT=${4:-240} WAITED=0
    while [ $WAITED -lt $TIMEOUT ]; do
        if dec_gt "$(content_rep_total "$1" "$2")" "$3"; then
            return 0
        fi
        sleep 6
        WAITED=$((WAITED + 6))
    done
    return 1
}

create_post() { # title body tags [extra flags...]
    local TITLE=$1 BODY=$2 TAGS=$3
    shift 3
    $BINARY tx blog create-post "$TITLE" "$BODY" --tags "$TAGS" "$@" \
        --from $AUTHOR --chain-id $CHAIN_ID --keyring-backend test \
        --fees 50000${BOND_DENOM} --gas 500000 -y --output json 2>&1
}

stake_on() { # account target-type-name id amount ; sets TX_RESULT
    TX_RES=$($BINARY tx rep stake --gas 500000 "$2" "$3" "$4" \
        --from "$1" --chain-id $CHAIN_ID --keyring-backend test \
        --fees 50000${BOND_DENOM} -y --output json 2>&1)
    submit_tx_and_wait "$TX_RES"
}

BONDED_TAG="cryptography"
UNBONDED_TAG="security"
REPLY_TAG="documentation"
STAKE_AMOUNT="20000000" # 20 DREAM: 1 reputation per epoch at the default rate

# ============================================================================
# The minimum bond comes from x/rep's params.
# ============================================================================
echo "--- Content reputation params ---"
REP_PARAMS=$($BINARY query rep params --output json 2>&1)
MIN_BOND=$(echo "$REP_PARAMS" | jq -r '.params.content_rep_min_author_bond // "0"')
CR_RATE=$(echo "$REP_PARAMS" | jq -r '.params.content_rep_per_dream_per_epoch // "0"')
echo "  content_rep_min_author_bond=$MIN_BOND content_rep_per_dream_per_epoch=$CR_RATE"
if dec_gt "$MIN_BOND" "0" && dec_gt "$CR_RATE" "0"; then
    pass "content reputation params are set"
else
    fail "content reputation params unset (min_bond=$MIN_BOND rate=$CR_RATE)"
    echo "Passed: $PASS_COUNT  Failed: $FAIL_COUNT"
    exit 1
fi

# ============================================================================
# FIXTURES: a bonded dream, an unbonded dream, and a bonded reply on a third.
# ============================================================================
echo "--- Fixtures ---"
TX_RES=$(create_post "Bonded Dream Phoenix" "A dream with an author bond." "$BONDED_TAG" --author-bond "$MIN_BOND")
if ! submit_tx_and_wait "$TX_RES" || [ "$(tx_code "$TX_RESULT")" != "0" ]; then
    fail "bonded dream not created: $(raw_log "$TX_RESULT")"
    exit 1
fi
BONDED_ID=$(extract_event_value "$TX_RESULT" "blog.post.created" "post_id")

TX_RES=$(create_post "Unbonded Dream Aurora" "A dream with no author bond." "$UNBONDED_TAG")
if ! submit_tx_and_wait "$TX_RES" || [ "$(tx_code "$TX_RESULT")" != "0" ]; then
    fail "unbonded dream not created: $(raw_log "$TX_RESULT")"
    exit 1
fi
UNBONDED_ID=$(extract_event_value "$TX_RESULT" "blog.post.created" "post_id")

TX_RES=$(create_post "Thread Dream Zenith" "A dream whose reply is bonded." "$REPLY_TAG")
if ! submit_tx_and_wait "$TX_RES" || [ "$(tx_code "$TX_RESULT")" != "0" ]; then
    fail "thread dream not created: $(raw_log "$TX_RESULT")"
    exit 1
fi
THREAD_ID=$(extract_event_value "$TX_RESULT" "blog.post.created" "post_id")

TX_RES=$($BINARY tx blog create-reply "$THREAD_ID" "A bonded reply." --author-bond "$MIN_BOND" \
    --from $AUTHOR --chain-id $CHAIN_ID --keyring-backend test \
    --fees 50000${BOND_DENOM} --gas 500000 -y --output json 2>&1)
if ! submit_tx_and_wait "$TX_RES" || [ "$(tx_code "$TX_RESULT")" != "0" ]; then
    fail "bonded reply not created: $(raw_log "$TX_RESULT")"
    exit 1
fi
REPLY_ID=$(extract_event_value "$TX_RESULT" "blog.reply.created" "reply_id")
echo "  bonded dream=$BONDED_ID unbonded dream=$UNBONDED_ID thread=$THREAD_ID bonded reply=$REPLY_ID"

BOND_Q=$($BINARY query rep author-bond $BLOG_AUTHOR_BOND "$BONDED_ID" --output json 2>&1)
BOND_STAKE_ID=$(echo "$BOND_Q" | jq -r '.stake_id // "0"')
BOND_AMOUNT=$(echo "$BOND_Q" | jq -r '.bond_amount // "0"')
if [ "$BOND_AMOUNT" == "$MIN_BOND" ]; then
    pass "the bonded dream holds an author bond of $BOND_AMOUNT (stake $BOND_STAKE_ID)"
else
    fail "author bond is $BOND_AMOUNT, want $MIN_BOND"
fi

BONDED_REP_PRE=$(forum_rep_for "$AUTHOR_ADDR" "$BONDED_TAG")
UNBONDED_REP_PRE=$(forum_rep_for "$AUTHOR_ADDR" "$UNBONDED_TAG")
REPLY_REP_PRE=$(forum_rep_for "$AUTHOR_ADDR" "$REPLY_TAG")

# ============================================================================
# Alice backs all three; the author cannot back his own.
# ============================================================================
echo "--- Stakes ---"
stake_on $AUTHOR "stake-target-blog-content" "$BONDED_ID" "$STAKE_AMOUNT"
if [ "$(tx_code "$TX_RESULT")" != "0" ]; then
    pass "the author cannot back his own dream"
else
    fail "a self-stake went through"
fi

STAKES_OK=true
stake_on $STAKER "stake-target-blog-content" "$BONDED_ID" "$STAKE_AMOUNT"
[ "$(tx_code "$TX_RESULT")" == "0" ] || { echo "  $(raw_log "$TX_RESULT")"; STAKES_OK=false; }
stake_on $STAKER "stake-target-blog-content" "$UNBONDED_ID" "$STAKE_AMOUNT"
[ "$(tx_code "$TX_RESULT")" == "0" ] || { echo "  $(raw_log "$TX_RESULT")"; STAKES_OK=false; }
stake_on $STAKER "stake-target-blog-reply-content" "$REPLY_ID" "$STAKE_AMOUNT"
[ "$(tx_code "$TX_RESULT")" == "0" ] || { echo "  $(raw_log "$TX_RESULT")"; STAKES_OK=false; }
if [ "$STAKES_OK" == "true" ]; then
    pass "alice backs the bonded dream, the unbonded dream and the bonded reply"
else
    fail "a stake by alice failed"
fi

# ============================================================================
# The bonded dream and the bonded reply earn; the unbonded dream does not.
# ============================================================================
echo "--- Accrual (waiting up to 240s for the per-epoch pass) ---"
if wait_until_total_above $BLOG_CONTENT "$BONDED_ID" "0"; then
    REC=$($BINARY query rep content-rep $BLOG_CONTENT "$BONDED_ID" --output json 2>&1)
    REC_AUTHOR=$(echo "$REC" | jq -r '.record.author // ""')
    TAG_AMOUNT=$(content_rep_for_tag $BLOG_CONTENT "$BONDED_ID" "$BONDED_TAG")
    BONDED_REP_POST=$(forum_rep_for "$AUTHOR_ADDR" "$BONDED_TAG")
    echo "  author forum_rep[$BONDED_TAG]: $BONDED_REP_PRE -> $BONDED_REP_POST; record author=$REC_AUTHOR amount=$TAG_AMOUNT"
    if [ "$REC_AUTHOR" == "$AUTHOR_ADDR" ] && dec_gt "$TAG_AMOUNT" "0" && dec_gt "$BONDED_REP_POST" "$BONDED_REP_PRE"; then
        pass "a bonded dream earns its author reputation under its tag"
    else
        fail "bonded dream record or reputation is wrong"
    fi
else
    fail "the bonded dream earned nothing within the wait"
fi

if wait_until_total_above $BLOG_REPLY_CONTENT "$REPLY_ID" "0" 120; then
    REPLY_AMOUNT=$(content_rep_for_tag $BLOG_REPLY_CONTENT "$REPLY_ID" "$REPLY_TAG")
    REPLY_REP_POST=$(forum_rep_for "$AUTHOR_ADDR" "$REPLY_TAG")
    echo "  author forum_rep[$REPLY_TAG]: $REPLY_REP_PRE -> $REPLY_REP_POST; reply record amount[$REPLY_TAG]=$REPLY_AMOUNT"
    if dec_gt "$REPLY_AMOUNT" "0" && dec_gt "$REPLY_REP_POST" "$REPLY_REP_PRE"; then
        pass "a bonded reply is credited under its post's tag"
    else
        fail "bonded reply record or reputation is wrong"
    fi
else
    fail "the bonded reply earned nothing within the wait"
fi

# The unbonded dream was in the same passes as the two above.
UNBONDED_TOTAL=$(content_rep_total $BLOG_CONTENT "$UNBONDED_ID")
UNBONDED_REP_POST=$(forum_rep_for "$AUTHOR_ADDR" "$UNBONDED_TAG")
CONV=$($BINARY query rep content-conviction $BLOG_CONTENT "$UNBONDED_ID" --output json 2>&1)
UNBONDED_STAKED=$(echo "$CONV" | jq -r '.total_staked // "0"')
echo "  unbonded dream: record total=$UNBONDED_TOTAL forum_rep[$UNBONDED_TAG]: $UNBONDED_REP_PRE -> $UNBONDED_REP_POST staked=$UNBONDED_STAKED"
if ! dec_gt "$UNBONDED_TOTAL" "0" && dec_eq "$UNBONDED_REP_POST" "$UNBONDED_REP_PRE" && dec_gt "$UNBONDED_STAKED" "0"; then
    pass "an unbonded dream earns nothing, and its stake still counts as conviction"
else
    fail "an unbonded dream earned reputation"
fi

# ============================================================================
# Taking the bond below the minimum forfeits what the dream earned, and the
# dream earns nothing more.
# ============================================================================
echo "--- Bond withdrawn below the minimum ---"
DREAM_EARNED=$(content_rep_total $BLOG_CONTENT "$BONDED_ID")
TX_RES=$($BINARY tx rep unstake "$BOND_STAKE_ID" "1" \
    --from $AUTHOR --chain-id $CHAIN_ID --keyring-backend test \
    --fees 50000${BOND_DENOM} --gas 500000 -y --output json 2>&1)
if submit_tx_and_wait "$TX_RES" && [ "$(tx_code "$TX_RESULT")" == "0" ]; then
    BONDED_AFTER=$(content_rep_total $BLOG_CONTENT "$BONDED_ID")
    BONDED_REP_AFTER=$(forum_rep_for "$AUTHOR_ADDR" "$BONDED_TAG")
    echo "  dream had earned $DREAM_EARNED; record total now $BONDED_AFTER; author forum_rep[$BONDED_TAG] now $BONDED_REP_AFTER (was $BONDED_REP_PRE before the dream)"
    # BONDED_TAG is credited by nothing else here, so the tag is back where
    # it was before the dream was backed.
    if dec_gt "$DREAM_EARNED" "0" && ! dec_gt "$BONDED_AFTER" "0" && dec_eq "$BONDED_REP_AFTER" "$BONDED_REP_PRE"; then
        pass "taking the bond below the minimum forfeits what the dream earned"
    else
        fail "the dream kept reputation after its bond dropped below the minimum"
    fi

    # The reply keeps its bond, so one more credit on the reply proves a pass
    # ran; the dream must have earned nothing in it.
    REPLY_SNAPSHOT=$(content_rep_total $BLOG_REPLY_CONTENT "$REPLY_ID")
    REPLY_FLOOR=$(awk -v a="$REPLY_SNAPSHOT" 'BEGIN{printf "%.6f", a+0.5}')
    echo "  reply total=$REPLY_SNAPSHOT; waiting for the reply to pass $REPLY_FLOOR (up to 240s)..."
    if wait_until_total_above $BLOG_REPLY_CONTENT "$REPLY_ID" "$REPLY_FLOOR" 240; then
        BONDED_LATER=$(content_rep_total $BLOG_CONTENT "$BONDED_ID")
        if ! dec_gt "$BONDED_LATER" "0"; then
            pass "below the minimum bond the dream earns nothing"
        else
            fail "the dream kept earning after its bond dropped below the minimum (now $BONDED_LATER)"
        fi
    else
        fail "the reply did not earn another credit within the wait"
    fi
else
    fail "could not withdraw part of the author bond: $(raw_log "$TX_RESULT")"
fi

# ============================================================================
# An author who deletes their own reply forfeits what it earned.
# ============================================================================
echo "--- The author deletes the bonded reply ---"
REPLY_EARNED=$(content_rep_total $BLOG_REPLY_CONTENT "$REPLY_ID")
TX_RES=$($BINARY tx blog delete-reply "$REPLY_ID" \
    --from $AUTHOR --chain-id $CHAIN_ID --keyring-backend test \
    --fees 50000${BOND_DENOM} --gas 500000 -y --output json 2>&1)
if submit_tx_and_wait "$TX_RES" && [ "$(tx_code "$TX_RESULT")" == "0" ]; then
    REPLY_EARNED_AFTER=$(content_rep_total $BLOG_REPLY_CONTENT "$REPLY_ID")
    REPLY_REP_AFTER=$(forum_rep_for "$AUTHOR_ADDR" "$REPLY_TAG")
    echo "  reply had earned $REPLY_EARNED; record total now $REPLY_EARNED_AFTER; author forum_rep[$REPLY_TAG] now $REPLY_REP_AFTER (was $REPLY_REP_PRE before the reply)"
    # REPLY_TAG is credited by nothing else here, so the tag is back where
    # it was before the reply was backed.
    if dec_gt "$REPLY_EARNED" "0" && ! dec_gt "$REPLY_EARNED_AFTER" "0" && dec_eq "$REPLY_REP_AFTER" "$REPLY_REP_PRE"; then
        pass "deleting a reply forfeits the reputation it earned"
    else
        fail "the deleted reply's reputation was not forfeited"
    fi
else
    fail "could not delete the reply: $(raw_log "$TX_RESULT")"
fi

echo ""
echo "============================================"
echo "BLOG CONTENT REPUTATION TEST RESULTS"
echo "============================================"
echo "Passed: $PASS_COUNT  Failed: $FAIL_COUNT"
if [ $FAIL_COUNT -gt 0 ]; then
    exit 1
fi
