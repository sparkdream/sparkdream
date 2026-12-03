#!/bin/bash
# =========================================================================
# x/collect E2E: content reputation (backing a collection earns its owner rep)
#
# Backing a collection is the x/rep content conviction stake
# (tx rep stake stake-target-collection-content <id> <amount>). It earns the
# collection's owner per-tag reputation once per rep epoch (x/rep
# keeper/content_rep.go), and a sentinel hide that stands takes back exactly
# what the collection earned. A collection needs no author bond for this: a
# sentinel can hide it whether bonded or not.
#
# Owner: alice (CORE). Staker and sentinel: bob (ESTABLISHED, a genesis
# member). The rep epoch is 10 blocks; a stake earns from the second
# per-epoch pass that sees it, so the waits poll. hide_expiry_blocks is 40 in
# the test config, after which an unappealed hide stands.
# =========================================================================

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
source "$SCRIPT_DIR/test_helpers.sh"
source "$SCRIPT_DIR/.test_env"

echo "========================================================================="
echo "  X/COLLECT - CONTENT REPUTATION TESTS"
echo "========================================================================="
echo ""

ALICE_ADDR=$(get_address alice)
BOB_ADDR=$(get_address bob)
if [ -z "$ALICE_ADDR" ] || [ -z "$BOB_ADDR" ]; then
    echo "FAIL: alice or bob key not found in keyring"
    exit 1
fi

# x/rep StakeTargetType number of collection content, as the queries take it.
COLLECTION_CONTENT=6
# A registered tag no other collect test puts on alice's collections.
REP_TAG="quantum-computing"
STAKE_AMOUNT="20000000" # 20 DREAM: 1 reputation per epoch at the default rate

dec_gt() { awk -v a="$1" -v b="$2" 'BEGIN{exit !(a+0 > b+0)}'; }

alice_forum_rep() {
    $BINARY query rep get-member "$ALICE_ADDR" -o json 2>/dev/null \
        | jq -r --arg t "$1" '.member.forum_rep_per_tag[$t] // "0"'
}

content_rep_total() {
    query rep content-rep $COLLECTION_CONTENT "$1" | jq -r '.total // "0"' 2>/dev/null
}

# poll_content_rep_above <collection_id> <floor> <max_seconds>
poll_content_rep_above() {
    local id=$1 floor=$2 max=$3 waited=0
    while [ "$waited" -lt "$max" ]; do
        if dec_gt "$(content_rep_total "$id")" "$floor"; then
            return 0
        fi
        sleep 6
        waited=$((waited + 6))
    done
    return 1
}

# poll_collection_deleted <collection_id> <max_seconds> (as in
# endorsement_slash_test.sh: polling absorbs the suite's block-rate drift).
poll_collection_deleted() {
    local id=$1 max=$2 waited=0 q status
    while [ "$waited" -lt "$max" ]; do
        q=$(query collect collection "$id" 2>&1)
        if echo "$q" | grep -qE "not found|NotFound"; then
            return 0
        fi
        status=$(echo "$q" | jq -r '.collection.status // empty' 2>/dev/null)
        if [ -z "$status" ]; then
            return 0
        fi
        sleep 6
        waited=$((waited + 6))
    done
    return 1
}

# ----------------------------------------------------------------------------
# Setup: bob is a bonded content sentinel (idempotent), so he can hide.
# ----------------------------------------------------------------------------
echo "--- Setup: Bond bob as content-sentinel ---"
EXISTING_BOND=$($BINARY query rep bonded-role content-sentinel "$BOB_ADDR" -o json 2>/dev/null \
    | jq -r '.bonded_role.current_bond // "0"')
if [ "$EXISTING_BOND" -gt 0 ] 2>/dev/null; then
    echo "  bob already bonded (current_bond=$EXISTING_BOND), reusing"
else
    TX_OUT=$(send_tx rep bond-role content-sentinel "2500000000" --from bob)
    assert_tx_success "Bond bob as content-sentinel" "$TX_OUT"
fi

# ----------------------------------------------------------------------------
# Test 1: a backed collection earns its owner reputation under its tag.
# ----------------------------------------------------------------------------
echo ""
echo "--- Test 1: A backed collection earns its owner reputation ---"

TX_OUT=$(send_tx collect create-collection --gas 400000 \
    nft public false 0 "RepPhoenix" "Content reputation fixture" "" "$REP_TAG" \
    --from alice)
assert_tx_success "alice creates a tagged permanent collection" "$TX_OUT"
COLL_ID=$(extract_event_attr "$TX_RESULT_OUT" "collection_created" "id")
if [ -z "$COLL_ID" ]; then
    COLL_ID=$(resolve_collection_id "$ALICE_ADDR" "RepPhoenix")
fi
echo "  Collection ID: $COLL_ID"

REP_BEFORE=$(alice_forum_rep "$REP_TAG")
echo "  alice forum_rep[$REP_TAG] before: $REP_BEFORE"

TX_OUT=$(send_tx rep stake --gas 500000 "stake-target-collection-content" "$COLL_ID" "$STAKE_AMOUNT" --from alice)
SELF_HASH=$(get_txhash "$TX_OUT")
SELF_CODE="999"
if [ -n "$SELF_HASH" ]; then
    SELF_CODE=$(get_tx_code "$(wait_for_tx "$SELF_HASH")")
else
    SELF_CODE=$(get_tx_code "$TX_OUT")
fi
if [ "$SELF_CODE" != "0" ]; then
    echo "PASS: the owner cannot back her own collection"
    TESTS_PASSED=$((TESTS_PASSED + 1))
else
    echo "FAIL: a self-stake on the owner's collection went through"
    TESTS_FAILED=$((TESTS_FAILED + 1))
fi

TX_OUT=$(send_tx rep stake --gas 500000 "stake-target-collection-content" "$COLL_ID" "$STAKE_AMOUNT" --from bob)
assert_tx_success "bob backs the collection with 20 DREAM" "$TX_OUT"

echo "  Polling up to ~240s for the per-epoch pass..."
if poll_content_rep_above "$COLL_ID" "0" 240; then
    RECORD=$(query rep content-rep $COLLECTION_CONTENT "$COLL_ID")
    REC_AUTHOR=$(echo "$RECORD" | jq -r '.record.author // ""')
    REC_TAG=$(echo "$RECORD" | jq -r '.record.amounts[0].tag // ""')
    REP_AFTER=$(alice_forum_rep "$REP_TAG")
    echo "  record author=$REC_AUTHOR tag=$REC_TAG total=$(echo "$RECORD" | jq -r '.total'); alice forum_rep[$REP_TAG]=$REP_AFTER"
    assert_equal "the record names the collection's owner" "$ALICE_ADDR" "$REC_AUTHOR"
    assert_equal "the reputation is recorded under the collection's tag" "$REP_TAG" "$REC_TAG"
    if dec_gt "$REP_AFTER" "$REP_BEFORE"; then
        echo "PASS: the owner's reputation in the tag increased"
        TESTS_PASSED=$((TESTS_PASSED + 1))
    else
        echo "FAIL: the owner's reputation did not increase ($REP_BEFORE -> $REP_AFTER)"
        TESTS_FAILED=$((TESTS_FAILED + 1))
    fi
else
    echo "FAIL: the collection earned nothing within the wait"
    TESTS_FAILED=$((TESTS_FAILED + 1))
fi

# ----------------------------------------------------------------------------
# Test 2: a hide that stands takes back what the collection earned.
# ----------------------------------------------------------------------------
echo ""
echo "--- Test 2: A standing hide takes back the collection's reputation ---"

TX_OUT=$(send_tx collect hide-content "$COLL_ID" collection spam --from bob)
assert_tx_success "bob hides the collection" "$TX_OUT"

# A hidden collection stops earning, so both figures are stable from here
# until the hide stands.
EARNED=$(content_rep_total "$COLL_ID")
REP_PRE_CLAW=$(alice_forum_rep "$REP_TAG")
echo "  collection earned $EARNED; alice forum_rep[$REP_TAG] before the hide stands: $REP_PRE_CLAW"

echo "  Polling up to ~180s for the unappealed hide to stand..."
if poll_collection_deleted "$COLL_ID" 180; then
    echo "PASS: collection deleted after the unappealed hide expired"
    TESTS_PASSED=$((TESTS_PASSED + 1))
else
    echo "FAIL: the hidden collection is still there"
    TESTS_FAILED=$((TESTS_FAILED + 1))
fi

EARNED_AFTER=$(content_rep_total "$COLL_ID")
REP_POST_CLAW=$(alice_forum_rep "$REP_TAG")
EXPECTED=$(awk -v a="$REP_PRE_CLAW" -v b="$EARNED" 'BEGIN{d=a-b; if (d<0) d=0; printf "%.6f", d}')
GOT=$(awk -v a="$REP_POST_CLAW" 'BEGIN{printf "%.6f", a+0}')
echo "  record total now $EARNED_AFTER; alice forum_rep[$REP_TAG] now $REP_POST_CLAW (expected $EXPECTED)"

if dec_gt "$EARNED" "0"; then
    echo "PASS: the collection had earned reputation to take back"
    TESTS_PASSED=$((TESTS_PASSED + 1))
else
    echo "FAIL: the collection had earned nothing before the hide"
    TESTS_FAILED=$((TESTS_FAILED + 1))
fi
if ! dec_gt "$EARNED_AFTER" "0"; then
    echo "PASS: the collection's record is gone"
    TESTS_PASSED=$((TESTS_PASSED + 1))
else
    echo "FAIL: the collection's record survived the clawback"
    TESTS_FAILED=$((TESTS_FAILED + 1))
fi
assert_equal "the owner's reputation dropped by exactly what the collection earned" "$EXPECTED" "$GOT"

echo ""
print_summary
exit $?
