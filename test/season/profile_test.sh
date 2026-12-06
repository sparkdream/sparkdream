#!/bin/bash

echo "--- TESTING: MEMBER PROFILES (DISPLAY NAME, PROFILE POINTERS, DISPLAY TITLE) ---"

# --- 0. SETUP ---
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

# Load test environment
if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing)"
    echo "   Run: bash setup_test_accounts.sh"
    exit 1
fi

source "$SCRIPT_DIR/.test_env"

echo "Test Accounts:"
echo "  Display User: $DISPLAY_USER_ADDR"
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
        echo "Transaction failed with code: $CODE"
        echo "$TX_RESULT" | jq -r '.raw_log'
        return 1
    fi
    return 0
}

# check_broadcast inspects the JSON response from `tx ... -y --output json` and
# rejects CheckTx failures (non-zero, non-null .code) BEFORE we wait_for_tx —
# otherwise CheckTx-rejected txs sit forever in q-tx-not-found land and the
# only signal back to the test is the unhelpful "Transaction not found after N
# attempts" timeout. Returns 0 if the broadcast was accepted into mempool
# (code is 0 or absent), 1 otherwise.
check_broadcast() {
    local TX_RES=$1
    # jq with `// 0` so a missing .code (older CLI output formats) is treated
    # as success, matching the existing TX_CODE extraction in this file.
    local CODE=$(echo "$TX_RES" | jq -r '.code // 0' 2>/dev/null)
    if [ "$CODE" != "0" ] && [ "$CODE" != "null" ]; then
        echo "Broadcast rejected at CheckTx (code=$CODE)"
        echo "$TX_RES" | jq -r '.raw_log // .'
        return 1
    fi
    return 0
}

FAILURES=0
PASSES=0

pass() {
    echo "  PASS: $1"
    PASSES=$((PASSES + 1))
}

fail() {
    echo "  FAIL: $1"
    FAILURES=$((FAILURES + 1))
}

assert_equals() {
    local LABEL=$1
    local EXPECTED=$2
    local ACTUAL=$3

    if [ "$EXPECTED" == "$ACTUAL" ]; then
        pass "$LABEL (=$ACTUAL)"
    else
        fail "$LABEL (expected=$EXPECTED, actual=$ACTUAL)"
    fi
}

# ========================================================================
# PART 1: CHECK INITIAL PROFILE STATE
# ========================================================================
echo "--- PART 1: CHECK INITIAL PROFILE STATE ---"

PROFILE_INFO=$($BINARY query season get-member-profile $DISPLAY_USER_ADDR --output json 2>&1)

if echo "$PROFILE_INFO" | grep -q "not found"; then
    echo "  Note: x/season profiles are created when member is registered in x/rep"
    echo "  display_user profile not yet created (will be created on first action)"
    pass "Initial profile state checked for display_user"
else
    DISPLAY_NAME=$(echo "$PROFILE_INFO" | jq -r '.member_profile.display_name // "not set"')
    DISPLAY_TITLE=$(echo "$PROFILE_INFO" | jq -r '.member_profile.display_title // "not set"')
    SEASON_XP=$(echo "$PROFILE_INFO" | jq -r '.member_profile.season_xp // "0"')
    SEASON_LEVEL=$(echo "$PROFILE_INFO" | jq -r '.member_profile.season_level // "0"')

    echo "  Display Name: $DISPLAY_NAME"
    echo "  Display Title: $DISPLAY_TITLE"
    echo "  Season XP: $SEASON_XP"
    echo "  Season Level: $SEASON_LEVEL"
    pass "Profile query succeeded"
fi

echo ""

# ========================================================================
# PART 2: SET DISPLAY NAME
# ========================================================================
echo "--- PART 2: SET DISPLAY NAME ---"

DISPLAY_NAME_TO_SET="CryptoEnthusiast_$(date +%s)"
echo "Setting display name to: $DISPLAY_NAME_TO_SET"

TX_RES=$($BINARY tx season set-display-name \
    "$DISPLAY_NAME_TO_SET" \
    --from display_user \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 5000${BOND_DENOM} \
    -y \
    --output json 2>&1)

TXHASH=$(echo "$TX_RES" | jq -r '.txhash')

if [ -z "$TXHASH" ] || [ "$TXHASH" == "null" ]; then
    fail "Set display name - no txhash"
    echo "  $TX_RES"
elif ! check_broadcast "$TX_RES"; then
    # CheckTx already rejected this — q tx will never find it. Fail fast with
    # the real reason instead of timing out in wait_for_tx.
    fail "Set display name - broadcast rejected at CheckTx"
else
    echo "  Transaction: $TXHASH"
    sleep 6
    TX_RESULT=$(wait_for_tx $TXHASH)

    if check_tx_success "$TX_RESULT"; then
        # Verify the change
        PROFILE_INFO=$($BINARY query season get-member-profile $DISPLAY_USER_ADDR --output json 2>&1)
        NEW_DISPLAY_NAME=$(echo "$PROFILE_INFO" | jq -r '.member_profile.display_name // "not set"')

        assert_equals "Display name set correctly" "$DISPLAY_NAME_TO_SET" "$NEW_DISPLAY_NAME"
    else
        fail "Set display name transaction failed"
    fi
fi

echo ""

# ========================================================================
# PART 3: TEST DISPLAY NAME VALIDATION
# ========================================================================
echo "--- PART 3: TEST DISPLAY NAME VALIDATION ---"

# Test empty display name (should fail)
echo "Testing empty display name (should fail)..."

TX_RES=$($BINARY tx season set-display-name \
    "" \
    --from display_user \
    --chain-id $CHAIN_ID \
    --keyring-backend test \
    --fees 5000${BOND_DENOM} \
    -y \
    --output json 2>&1)

TXHASH=$(echo "$TX_RES" | jq -r '.txhash')

if [ -z "$TXHASH" ] || [ "$TXHASH" == "null" ]; then
    pass "Empty display name rejected at broadcast"
else
    sleep 6
    TX_RESULT=$(wait_for_tx $TXHASH)
    TX_CODE=$(echo "$TX_RESULT" | jq -r '.code')

    if [ "$TX_CODE" != "0" ]; then
        pass "Empty display name rejected on-chain"
    else
        fail "Empty display name was accepted (should have been rejected)"
    fi
fi

echo ""

# ========================================================================
# PART 4: PROFILE POINTERS (BIO, LINKS, AVATAR)
# ========================================================================
# A profile points at content other modules own: a blog post (bio), a
# collection without collaborators (links) and a token of a single-token
# artifact class (avatar). `q season profile` returns the pointers that hold
# at the time of the query. alice owns all three pieces here.
echo "--- PART 4: PROFILE POINTERS (BIO, LINKS, AVATAR) ---"

# run_tx <module> <args...>: broadcast, wait for delivery, leave the
# delivered tx in TX_RESULT. Returns 0 only for a delivered code 0.
run_tx() {
    local RES HASH
    RES=$($BINARY tx "$@" --chain-id $CHAIN_ID --keyring-backend test \
        --gas 1500000 --fees 500000${BOND_DENOM} -y --output json 2>&1)
    HASH=$(echo "$RES" | jq -r '.txhash // empty' 2>/dev/null)
    if [ -z "$HASH" ] || ! check_broadcast "$RES" >/dev/null; then
        TX_RESULT="$RES"
        return 1
    fi
    TX_RESULT=$(wait_for_tx "$HASH") || return 1
    [ "$(echo "$TX_RESULT" | jq -r '.code')" == "0" ]
}

# tx_event <event type> <attribute key>: read an attribute of TX_RESULT.
tx_event() {
    echo "$TX_RESULT" | jq -r --arg t "$1" --arg k "$2" \
        '[.events[] | select(.type == $t) | .attributes[] | select(.key == $k) | .value] | first // empty' | tr -d '"'
}

# profile_field <address> <jq path>: a field of `q season profile`.
profile_field() {
    $BINARY query season profile "$1" --output json 2>/dev/null | jq -r "$2"
}

POINTERS_READY=true

if run_tx blog create-post "About alice" "Founder of the phoenix guild." --from alice; then
    BIO_POST_ID=$(tx_event "blog.post.created" "post_id")
    pass "alice creates the blog post for her bio (id $BIO_POST_ID)"
else
    fail "alice creates the blog post for her bio"
    echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
    POINTERS_READY=false
fi

if run_tx collect create-collection link public false 0 "alice-links-$(date +%s)" "Where to find alice" "" "" --from alice; then
    LINKS_ID=$(tx_event "collection_created" "id")
    pass "alice creates the collection for her links (id $LINKS_ID)"
else
    fail "alice creates the collection for her links"
    echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
    POINTERS_READY=false
fi

if run_tx artifact create-class "Phoenix Portraits" "CC0-1.0" --symbol PHXP \
        --flags '{"transferable":true,"token_metadata_mutable":true}' --from alice; then
    AVATAR_CLASS_ID=$(tx_event "artifact_class_created" "class_id")
    if run_tx artifact mint "$AVATAR_CLASS_ID" "CC0-1.0" \
            --entries '{"metadata":{"name":"portrait-1","uri":"ipfs://bafyportrait1"}}' --from alice; then
        pass "alice mints the token for her avatar ($AVATAR_CLASS_ID/1)"
    else
        fail "alice mints the token for her avatar"
        echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
        POINTERS_READY=false
    fi
else
    fail "alice creates the artifact class for her avatar"
    echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
    POINTERS_READY=false
fi

if [ -z "$BIO_POST_ID" ] || [ -z "$LINKS_ID" ] || [ -z "$AVATAR_CLASS_ID" ]; then
    POINTERS_READY=false
fi

if [ "$POINTERS_READY" != "true" ]; then
    fail "Profile pointers: fixtures missing, pointer checks skipped"
else
    # Someone else's content is refused, and nothing is written.
    if run_tx season set-profile --bio-post-id "$BIO_POST_ID" --from bob; then
        fail "bob cannot name alice's post as his bio (was accepted)"
    else
        pass "bob cannot name alice's post as his bio"
    fi
    if run_tx season set-profile --bio-post-id 999999999 --from alice; then
        fail "a post that does not exist is refused (was accepted)"
    else
        pass "a post that does not exist is refused"
    fi

    if run_tx season set-profile --bio-post-id "$BIO_POST_ID" --links --links-collection-id "$LINKS_ID" \
            --avatar-class-id "$AVATAR_CLASS_ID" --avatar-token-id 1 --from alice; then
        pass "alice sets her bio, links and avatar"
    else
        fail "alice sets her bio, links and avatar"
        echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
    fi

    # Zero-valued fields are omitted from CLI JSON (a collection id can be 0).
    assert_equals "profile shows the bio post" "$BIO_POST_ID" "$(profile_field "$ALICE_ADDR" '.bio_post_id // "0"')"
    assert_equals "profile shows the links collection" "true/$LINKS_ID" \
        "$(profile_field "$ALICE_ADDR" '"\(.has_links_collection // false)/\(.links_collection_id // "0")"')"
    assert_equals "profile shows the avatar token" "$AVATAR_CLASS_ID/1" \
        "$(profile_field "$ALICE_ADDR" '"\(.avatar_class_id // "0")/\(.avatar_token_id // "0")"')"
    assert_equals "profile reports an active member" "true" "$(profile_field "$ALICE_ADDR" '.active_member // false')"

    # x/blog marks the bio post, and a feed can leave it out.
    assert_equals "the bio post is marked in x/blog" "true" \
        "$($BINARY query blog show-post "$BIO_POST_ID" --output json 2>/dev/null | jq -r '.post.profile_bio // false')"
    IN_FEED=$($BINARY query blog list-posts-by-creator "$ALICE_ADDR" --exclude-profile-bios --output json 2>/dev/null \
        | jq -r --arg id "$BIO_POST_ID" '[.posts[]? | select(.id == $id)] | length')
    assert_equals "exclude-profile-bios leaves the bio out of alice's posts" "0" "$IN_FEED"
    IN_ALL=$($BINARY query blog list-posts-by-creator "$ALICE_ADDR" --output json 2>/dev/null \
        | jq -r --arg id "$BIO_POST_ID" '[.posts[]? | select(.id == $id)] | length')
    assert_equals "without the flag the bio is listed" "1" "$IN_ALL"

    # A collaborator on the collection takes the links off the profile,
    # with no message from alice to x/season.
    if run_tx collect add-collaborator "$LINKS_ID" "$BOB_ADDR" editor --from alice; then
        assert_equals "links stop showing once the collection has a collaborator" "false" \
            "$(profile_field "$ALICE_ADDR" '.has_links_collection // false')"
        assert_equals "the stored pointer is untouched" "true" \
            "$(profile_field "$ALICE_ADDR" '.profile.has_links_collection // false')"
    else
        fail "alice adds bob as a collaborator"
        echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
    fi

    # A transferred token stops being the avatar at once.
    if run_tx artifact transfer \
            --entries "{\"class_id\":\"$AVATAR_CLASS_ID\",\"token_id\":\"1\",\"recipient\":\"$BOB_ADDR\"}" --from alice; then
        assert_equals "avatar stops showing once the token is transferred" "0" \
            "$(profile_field "$ALICE_ADDR" '.avatar_class_id // "0"')"
    else
        fail "alice transfers the avatar token"
        echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
    fi
    assert_equals "the bio still shows" "$BIO_POST_ID" "$(profile_field "$ALICE_ADDR" '.bio_post_id // "0"')"

    # The message replaces all three: naming nothing clears them and
    # takes the mark off the post.
    if run_tx season set-profile --from alice; then
        assert_equals "an empty set-profile clears the bio" "0" "$(profile_field "$ALICE_ADDR" '.profile.bio_post_id // "0"')"
        assert_equals "the post is no longer marked as a bio" "false" \
            "$($BINARY query blog show-post "$BIO_POST_ID" --output json 2>/dev/null | jq -r '.post.profile_bio // false')"
    else
        fail "alice clears her profile pointers"
        echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
    fi

    # MsgSetProfile is on the session allowlist: a session key of alice's
    # sets her bio without her wallet signing. The grantee's first exec
    # accepts the pending key (x-session-spec section 31).
    if ! $BINARY keys show profile_session_key --keyring-backend test > /dev/null 2>&1; then
        $BINARY keys add profile_session_key --keyring-backend test > /dev/null 2>&1
    fi
    SESSION_KEY_ADDR=$($BINARY keys show profile_session_key -a --keyring-backend test)
    SESSION_EXPIRES=$(date -u -d "+2 hours" +"%Y-%m-%dT%H:%M:%SZ")
    if run_tx bank send alice "$SESSION_KEY_ADDR" 10000000${BOND_DENOM} \
        && run_tx session create-session "$SESSION_KEY_ADDR" "/sparkdream.season.v1.MsgSetProfile" \
            "50000000${BOND_DENOM}" "$SESSION_EXPIRES" "3" --from alice; then
        SESSION_TMP=$(mktemp -d)
        SESSION_ACCT=$($BINARY query auth account "$SESSION_KEY_ADDR" --output json 2>/dev/null)
        cat > "$SESSION_TMP/unsigned.json" <<TXEOF
{
  "body": {
    "messages": [
      {
        "@type": "/sparkdream.session.v1.MsgExecSession",
        "grantee": "$SESSION_KEY_ADDR",
        "granter": "$ALICE_ADDR",
        "msgs": [
          {
            "@type": "/sparkdream.season.v1.MsgSetProfile",
            "creator": "$ALICE_ADDR",
            "bio_post_id": "$BIO_POST_ID"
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
      "amount": [{"denom": "${BOND_DENOM}", "amount": "50000"}],
      "gas_limit": "500000",
      "payer": "",
      "granter": ""
    }
  },
  "signatures": []
}
TXEOF
        $BINARY tx sign "$SESSION_TMP/unsigned.json" --from profile_session_key \
            --chain-id $CHAIN_ID --keyring-backend test \
            --account-number "$(echo "$SESSION_ACCT" | jq -r '.account.account_number // .account.base_account.account_number // .account.value.account_number // "0"')" \
            --sequence "$(echo "$SESSION_ACCT" | jq -r '.account.sequence // .account.base_account.sequence // .account.value.sequence // "0"')" \
            --output-document "$SESSION_TMP/signed.json" > /dev/null 2>&1
        SESSION_RES=$($BINARY tx broadcast "$SESSION_TMP/signed.json" --output json 2>&1)
        SESSION_HASH=$(echo "$SESSION_RES" | jq -r '.txhash // empty' 2>/dev/null)
        TX_RESULT="$SESSION_RES"
        if [ -n "$SESSION_HASH" ] && check_broadcast "$SESSION_RES" >/dev/null \
            && TX_RESULT=$(wait_for_tx "$SESSION_HASH") \
            && [ "$(echo "$TX_RESULT" | jq -r '.code')" == "0" ]; then
            assert_equals "a session key sets alice's bio" "$BIO_POST_ID" \
                "$(profile_field "$ALICE_ADDR" '.bio_post_id // "0"')"
        else
            fail "a session key sets alice's bio"
            echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
        fi
        rm -f "$SESSION_TMP/unsigned.json" "$SESSION_TMP/signed.json"
        rmdir "$SESSION_TMP" 2>/dev/null
        # Leave no session key behind: a second run on the same chain state
        # would collide on the (alice, key) pair.
        run_tx session revoke-session "$SESSION_KEY_ADDR" --from alice \
            || echo "  [WARN] could not revoke the test session key"
    else
        fail "alice grants a session key for MsgSetProfile"
        echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
    fi
fi

# Only an active member has a display name: an address outside the
# membership is refused and gets no profile record.
if ! $BINARY keys show profile_outsider --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add profile_outsider --keyring-backend test > /dev/null 2>&1
fi
OUTSIDER_ADDR=$($BINARY keys show profile_outsider -a --keyring-backend test)
if run_tx bank send alice "$OUTSIDER_ADDR" 10000000${BOND_DENOM}; then
    if run_tx season set-display-name "Zenith Outsider" --from profile_outsider; then
        fail "a non-member sets a display name"
    elif echo "$TX_RESULT" | grep -q "only an active member has a display name"; then
        pass "a non-member cannot set a display name"
    else
        fail "a non-member is refused for the wrong reason"
        echo "$TX_RESULT" | jq -r '.raw_log // .' 2>/dev/null | head -3
    fi
    if $BINARY query season get-member-profile "$OUTSIDER_ADDR" --output json 2>&1 | grep -q "not found"; then
        pass "the non-member has no profile record"
    else
        fail "the non-member has no profile record"
    fi
else
    fail "alice funds the non-member account"
fi

echo ""

# ========================================================================
# PART 5: QUERY PROFILES
# ========================================================================
echo "--- PART 5: QUERY PROFILES ---"

echo "Listing all member profiles..."

PROFILES=$($BINARY query season list-member-profile --output json 2>&1)

if echo "$PROFILES" | grep -q "error"; then
    fail "List profiles query failed"
    echo "  $PROFILES"
else
    PROFILE_COUNT=$(echo "$PROFILES" | jq -r '.member_profile | length' 2>/dev/null || echo "0")
    echo "  Total profiles: $PROFILE_COUNT"

    if [ "$PROFILE_COUNT" -gt 0 ]; then
        pass "List profiles returned $PROFILE_COUNT profiles"
        echo ""
        echo "  Sample profiles:"
        echo "$PROFILES" | jq -r '.member_profile[0:3] | .[] | "    - \(.address) (Name: \(.display_name // "none"), XP: \(.season_xp // 0))"' 2>/dev/null
    else
        fail "List profiles returned 0 profiles"
    fi
fi

echo ""

# ========================================================================
# PART 6: QUERY BY DISPLAY NAME
# ========================================================================
echo "--- PART 6: QUERY BY DISPLAY NAME ---"

echo "Querying member by display name: $DISPLAY_NAME_TO_SET"

MEMBER_RESULT=$($BINARY query season member-by-display-name "$DISPLAY_NAME_TO_SET" --output json 2>&1)

if echo "$MEMBER_RESULT" | grep -q "error\|not found"; then
    fail "Query by display name returned no result"
else
    FOUND_ADDR=$(echo "$MEMBER_RESULT" | jq -r '.member_profile.address // .address // "unknown"')

    assert_equals "Query by display name found correct member" "$DISPLAY_USER_ADDR" "$FOUND_ADDR"
fi

echo ""

# ========================================================================
# PART 7: CHECK AVAILABLE TITLES
# ========================================================================
echo "--- PART 7: CHECK AVAILABLE TITLES ---"

TITLES=$($BINARY query season titles --output json 2>&1)

if echo "$TITLES" | grep -q "error"; then
    fail "Titles query failed"
else
    TITLE_COUNT=$(echo "$TITLES" | jq -r '.titles | length' 2>/dev/null || echo "0")
    echo "  Available titles: $TITLE_COUNT"

    if [ "$TITLE_COUNT" -gt 0 ]; then
        pass "Titles query returned $TITLE_COUNT titles"
        echo ""
        echo "  Title examples:"
        echo "$TITLES" | jq -r '.titles[0:3] | .[] | "    - \(.title_id): \(.name) (\(.rarity))"' 2>/dev/null
    else
        fail "Titles query returned 0 titles"
    fi
fi

echo ""

# ========================================================================
# PART 8: CHECK AVAILABLE ACHIEVEMENTS
# ========================================================================
echo "--- PART 8: CHECK AVAILABLE ACHIEVEMENTS ---"

ACHIEVEMENTS=$($BINARY query season achievements --output json 2>&1)

if echo "$ACHIEVEMENTS" | grep -q "error"; then
    fail "Achievements query failed"
else
    ACH_COUNT=$(echo "$ACHIEVEMENTS" | jq -r '.achievements | length' 2>/dev/null || echo "0")
    echo "  Available achievements: $ACH_COUNT"

    if [ "$ACH_COUNT" -gt 0 ]; then
        pass "Achievements query returned $ACH_COUNT achievements"
        echo ""
        echo "  Achievement examples:"
        echo "$ACHIEVEMENTS" | jq -r '.achievements[0:3] | .[] | "    - \(.achievement_id): \(.name) (XP: \(.xp_reward))"' 2>/dev/null
    else
        fail "Achievements query returned 0 achievements"
    fi
fi

echo ""

# ========================================================================
# PART 9: VERIFY GENESIS PROFILES (ALICE, BOB, CAROL)
# ========================================================================
echo "--- PART 9: VERIFY GENESIS PROFILES ---"

# Test Alice (high level, multiple achievements/titles)
echo "Verifying Alice's profile..."
ALICE_PROFILE=$($BINARY query season get-member-profile $ALICE_ADDR --output json 2>&1)

if echo "$ALICE_PROFILE" | grep -q "not found"; then
    fail "Alice profile not found"
else
    ALICE_XP=$(echo "$ALICE_PROFILE" | jq -r '.member_profile.season_xp // "0"')
    ALICE_LEVEL=$(echo "$ALICE_PROFILE" | jq -r '.member_profile.season_level // "0"')
    ALICE_ACH=$(echo "$ALICE_PROFILE" | jq -r '.member_profile.achievements | length' 2>/dev/null || echo "0")
    ALICE_TITLES=$(echo "$ALICE_PROFILE" | jq -r '.member_profile.unlocked_titles | length' 2>/dev/null || echo "0")
    ALICE_DISPLAY=$(echo "$ALICE_PROFILE" | jq -r '.member_profile.display_title // "none"')

    assert_equals "Alice season XP" "5000" "$ALICE_XP"
    assert_equals "Alice season level" "8" "$ALICE_LEVEL"
    assert_equals "Alice achievements count" "3" "$ALICE_ACH"
    assert_equals "Alice unlocked titles count" "3" "$ALICE_TITLES"
    assert_equals "Alice display title" "veteran" "$ALICE_DISPLAY"
fi

echo ""

# Test Bob (medium level)
echo "Verifying Bob's profile..."
BOB_PROFILE=$($BINARY query season get-member-profile $BOB_ADDR --output json 2>&1)

if echo "$BOB_PROFILE" | grep -q "not found"; then
    fail "Bob profile not found"
else
    BOB_XP=$(echo "$BOB_PROFILE" | jq -r '.member_profile.season_xp // "0"')
    BOB_LEVEL=$(echo "$BOB_PROFILE" | jq -r '.member_profile.season_level // "0"')
    BOB_ACH=$(echo "$BOB_PROFILE" | jq -r '.member_profile.achievements | length' 2>/dev/null || echo "0")
    BOB_TITLES=$(echo "$BOB_PROFILE" | jq -r '.member_profile.unlocked_titles | length' 2>/dev/null || echo "0")

    assert_equals "Bob season XP" "1500" "$BOB_XP"
    assert_equals "Bob season level" "6" "$BOB_LEVEL"
    assert_equals "Bob achievements count" "2" "$BOB_ACH"
    assert_equals "Bob unlocked titles count" "1" "$BOB_TITLES"
fi

echo ""

# Test Carol (low level)
echo "Verifying Carol's profile..."
CAROL_PROFILE=$($BINARY query season get-member-profile $CAROL_ADDR --output json 2>&1)

if echo "$CAROL_PROFILE" | grep -q "not found"; then
    fail "Carol profile not found"
else
    CAROL_XP=$(echo "$CAROL_PROFILE" | jq -r '.member_profile.season_xp // "0"')
    CAROL_LEVEL=$(echo "$CAROL_PROFILE" | jq -r '.member_profile.season_level // "0"')
    CAROL_ACH=$(echo "$CAROL_PROFILE" | jq -r '.member_profile.achievements | length' 2>/dev/null || echo "0")
    CAROL_TITLES=$(echo "$CAROL_PROFILE" | jq -r '.member_profile.unlocked_titles | length' 2>/dev/null || echo "0")

    assert_equals "Carol season XP" "300" "$CAROL_XP"
    assert_equals "Carol season level" "2" "$CAROL_LEVEL"
    assert_equals "Carol achievements count" "1" "$CAROL_ACH"
    assert_equals "Carol unlocked titles count" "1" "$CAROL_TITLES"
fi

echo ""

# ========================================================================
# PART 10: TEST CHANGING ALICE'S DISPLAY TITLE
# ========================================================================
echo "--- PART 10: TEST CHANGING DISPLAY TITLE (ALICE) ---"

# Alice has multiple titles unlocked, test changing between them
CURRENT_TITLE=$(echo "$ALICE_PROFILE" | jq -r '.member_profile.display_title // "none"')

# Get a title different from the current one
SECOND_TITLE=$(echo "$ALICE_PROFILE" | jq -r '.member_profile.unlocked_titles[0] // "none"')
if [ "$SECOND_TITLE" == "$CURRENT_TITLE" ]; then
    SECOND_TITLE=$(echo "$ALICE_PROFILE" | jq -r '.member_profile.unlocked_titles[1] // "none"')
fi

if [ "$SECOND_TITLE" != "none" ] && [ "$SECOND_TITLE" != "null" ] && [ -n "$SECOND_TITLE" ]; then
    echo "Alice's current title: $CURRENT_TITLE"
    echo "Changing Alice's title to: $SECOND_TITLE"

    TX_RES=$($BINARY tx season set-display-title \
        "$SECOND_TITLE" \
        --from alice \
        --chain-id $CHAIN_ID \
        --keyring-backend test \
        --fees 5000${BOND_DENOM} \
        -y \
        --output json 2>&1)

    TXHASH=$(echo "$TX_RES" | jq -r '.txhash')
    if [ -z "$TXHASH" ] || [ "$TXHASH" == "null" ]; then
        fail "Set display title - no txhash"
    elif ! check_broadcast "$TX_RES"; then
        fail "Set display title - broadcast rejected at CheckTx"
    else
        echo "  Transaction: $TXHASH"
        sleep 6
        TX_RESULT=$(wait_for_tx $TXHASH)

        if check_tx_success "$TX_RESULT"; then
            # Verify the change
            ALICE_PROFILE=$($BINARY query season get-member-profile $ALICE_ADDR --output json 2>&1)
            NEW_TITLE=$(echo "$ALICE_PROFILE" | jq -r '.member_profile.display_title // "not set"')

            assert_equals "Alice display title changed" "$SECOND_TITLE" "$NEW_TITLE"
        else
            fail "Set display title transaction failed"
        fi
    fi
else
    fail "Alice doesn't have a second title to change to"
fi

echo ""

# ========================================================================
# SUMMARY
# ========================================================================
echo "--- PROFILE TEST SUMMARY ---"
echo ""
echo "  Passed: $PASSES"
echo "  Failed: $FAILURES"
echo ""

if [ "$FAILURES" -gt 0 ]; then
    echo "RESULT: $FAILURES ASSERTION(S) FAILED"
    exit 1
else
    echo "RESULT: ALL $PASSES TESTS PASSED"
fi

echo ""
echo "PROFILE TEST COMPLETED"
echo ""
