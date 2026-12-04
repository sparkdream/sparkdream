#!/bin/bash

# E2E for member polls (docs/x-forum-spec.md section 18).
#
# A member poll is a non-binding, single-choice poll attached to a new forum
# thread. This script covers, against a testparams chain:
#   - the creator gate (poll_min_trust_level, default ESTABLISHED) and the
#     option / duration validation
#   - open-poll, the poll and polls queries
#   - cancel-poll (only before the first vote)
#   - vote-poll: one final vote per member, option range, the audience gate
#     (the poll's min_trust_level), the poll-vote / poll-votes queries
#   - the thread hooks: the question cannot be edited or deleted once voted
#   - the per-creator daily opening limit (3 per UTC day)
#   - the EndBlocker: a poll closes at its deadline (test build minimum
#     duration is 10 s) and its vote records are pruned after the retention
#     window (120 s in the test build) while the tallies stay
#   - secret-ballot polls: open votes refused, shielded votes counted, the
#     proof must name exactly the poll's trust level, a nullifier votes once
#
# Accounts: alice (CORE) and bob (ESTABLISHED) are genesis members and open
# the polls; poster1 and poster2 (NEW, from setup_test_accounts.sh) vote.
#
# alice opens exactly three polls here, which is her whole daily allowance:
# a second run on the same chain within the same UTC day fails at the first
# opening. Run it from a restored post-setup snapshot.

echo "--- TESTING: MEMBER POLLS ---"

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "Test environment not found (.test_env missing). Run: bash setup_test_accounts.sh"
    exit 1
fi
source "$SCRIPT_DIR/.test_env"
BOND_DENOM="${BOND_DENOM:-uspark}"

PASS_COUNT=0
FAIL_COUNT=0
RESULTS=()
pass() { echo "  PASS: $1"; PASS_COUNT=$((PASS_COUNT + 1)); RESULTS+=("PASS  $1"); }
fail() { echo "  FAIL: $1"; FAIL_COUNT=$((FAIL_COUNT + 1)); RESULTS+=("FAIL  $1"); }

wait_for_tx() {
    local TXHASH=$1 ATTEMPT=0 R
    while [ $ATTEMPT -lt 30 ]; do
        R=$($BINARY q tx "$TXHASH" --output json 2>/dev/null)
        if echo "$R" | jq -e '.code' >/dev/null 2>&1; then echo "$R"; return 0; fi
        ATTEMPT=$((ATTEMPT + 1)); sleep 1
    done
    echo '{"code":99,"raw_log":"tx not found"}'; return 1
}

# finish_tx <broadcast-response>: echo the delivered tx, or the broadcast
# response itself when the tx never reached a block.
finish_tx() {
    local R=$1 TXHASH BCODE
    TXHASH=$(echo "$R" | jq -r '.txhash // empty' 2>/dev/null)
    if [ -z "$TXHASH" ]; then
        echo "{\"code\":98,\"raw_log\":$(echo "$R" | jq -Rs .)}"; return 0
    fi
    BCODE=$(echo "$R" | jq -r '.code // 0')
    if [ "$BCODE" != "0" ]; then echo "$R"; return 0; fi
    wait_for_tx "$TXHASH"
}

# submit <from> <forum tx args...>
submit() {
    local FROM=$1; shift
    finish_tx "$($BINARY tx forum "$@" --from "$FROM" --chain-id "$CHAIN_ID" \
        --keyring-backend test --gas 500000 --fees 5000${BOND_DENOM} -y --output json 2>&1)"
}

tx_code() { echo "$1" | jq -r '.code'; }
tx_log() { echo "$1" | jq -r '.raw_log // ""' | head -c 240; }

# expect_ok <name> <tx-result>
expect_ok() {
    if [ "$(tx_code "$2")" = "0" ]; then pass "$1"; else fail "$1: $(tx_log "$2")"; fi
}

# expect_reject <name> <tx-result> <pattern in raw_log>
expect_reject() {
    local CODE
    CODE=$(tx_code "$2")
    if [ "$CODE" = "0" ]; then
        fail "$1: accepted, expected a refusal matching '$3'"
    elif echo "$2" | jq -r '.raw_log // ""' | grep -qi -- "$3"; then
        pass "$1"
    else
        fail "$1: refused for another reason (code $CODE): $(tx_log "$2")"
    fi
}

poll_json() { $BINARY query forum poll "$1" --output json 2>/dev/null; }
poll_field() { poll_json "$1" | jq -r ".poll.$2"; }
# Zero-valued uint64s are omitted from the CLI JSON.
poll_total() { poll_json "$1" | jq -r '.poll.total_votes // "0"'; }
poll_tallies() { poll_json "$1" | jq -c '[.poll.tallies[]? | tonumber]'; }
opened_id() {
    echo "$1" | jq -r '.events[]? | select(.type=="poll_opened") | .attributes[]? | select(.key=="post_id") | .value' | tr -d '"' | head -1
}

SHIELD_MODULE_ADDR=$($BINARY query auth module-account shield --output json 2>/dev/null | jq -r '.account.value.address' 2>/dev/null)
BOB_ADDR=$($BINARY keys show bob -a --keyring-backend test)
STAMP=$(date +%s)

# =========================================================================
echo "--- TEST 1: creator gate and validation ---"
# =========================================================================
GATE=$($BINARY query forum params --output json 2>/dev/null | jq -r '.params.poll_min_trust_level // 0')
if [ "$GATE" = "2" ]; then pass "poll_min_trust_level defaults to ESTABLISHED (2)"; else fail "poll_min_trust_level is '$GATE', expected 2"; fi

R=$(submit poster1 open-poll "$TEST_CATEGORY_ID" 3600 "Refused poll $STAMP" "Yes" "No")
expect_reject "a NEW member cannot open a poll" "$R" "trust level too low"

R=$(submit alice open-poll "$TEST_CATEGORY_ID" 3600 "One option $STAMP" "Only")
expect_reject "a poll needs at least two options" "$R" "invalid poll"

R=$(submit alice open-poll "$TEST_CATEGORY_ID" 3600 "Same options $STAMP" "Same" "Same")
expect_reject "options must be distinct" "$R" "invalid poll"

R=$(submit alice open-poll "$TEST_CATEGORY_ID" 5 "Too short $STAMP" "Yes" "No")
expect_reject "a duration under the minimum is refused" "$R" "invalid poll"

R=$(submit alice open-poll "$TEST_CATEGORY_ID" 3600 "Bad audience $STAMP" "Yes" "No" --min-trust-level 5)
expect_reject "an audience above CORE is refused" "$R" "invalid poll"

# None of the refused openings may have used up alice's daily allowance: the
# three openings below would otherwise fail.

# =========================================================================
echo "--- TEST 2: open, query, cancel ---"
# =========================================================================
R=$(submit alice open-poll "$TEST_CATEGORY_ID" 3600 "Which season theme? $STAMP" "Phoenix" "Aurora" "Zenith")
P1=$(opened_id "$R")
if [ "$(tx_code "$R")" = "0" ] && [ -n "$P1" ]; then
    pass "alice opens a poll (thread $P1)"
else
    fail "open poll: $(tx_log "$R")"
    echo ">>> cannot continue without a poll <<<"
    exit 1
fi

PJ=$(poll_json "$P1")
[ "$(echo "$PJ" | jq -r '.poll.status')" = "POLL_STATUS_OPEN" ] && pass "the poll is OPEN" || fail "poll status: $(echo "$PJ" | jq -r '.poll.status')"
[ "$(echo "$PJ" | jq -c '.poll.options')" = '["Phoenix","Aurora","Zenith"]' ] && pass "options stored in order" || fail "options: $(echo "$PJ" | jq -c '.poll.options')"
[ "$(echo "$PJ" | jq -r '.poll.creator')" = "$ALICE_ADDR" ] && pass "creator is the thread author" || fail "creator: $(echo "$PJ" | jq -r '.poll.creator')"
OPENED_AT=$(echo "$PJ" | jq -r '.poll.opened_at'); DEADLINE=$(echo "$PJ" | jq -r '.poll.deadline')
[ $((DEADLINE - OPENED_AT)) -eq 3600 ] && pass "deadline is opened_at + duration" || fail "deadline $DEADLINE vs opened_at $OPENED_AT"

ROOT=$($BINARY query forum show-post "$P1" --output json 2>/dev/null)
[ "$(echo "$ROOT" | jq -r '.post.author')" = "$ALICE_ADDR" ] && pass "the poll's thread root exists" || fail "thread root $P1 not found"

$BINARY query forum polls --output json 2>/dev/null | jq -e --arg id "$P1" '.polls[]? | select(.post_id==$id)' >/dev/null \
    && pass "the open poll is listed" || fail "poll $P1 missing from the open list"

R=$(submit poster1 cancel-poll "$P1")
expect_reject "only the creator cancels" "$R" "."
[ "$(poll_field "$P1" status)" = "POLL_STATUS_OPEN" ] || fail "a stranger's cancel changed the poll"

R=$(submit alice cancel-poll "$P1")
expect_ok "the creator cancels a poll nobody voted on" "$R"
[ "$(poll_field "$P1" status)" = "POLL_STATUS_CANCELLED" ] && pass "the poll is CANCELLED" || fail "status after cancel: $(poll_field "$P1" status)"

$BINARY query forum polls --status cancelled --output json 2>/dev/null | jq -e --arg id "$P1" '.polls[]? | select(.post_id==$id)' >/dev/null \
    && pass "the cancelled poll is listed under its status" || fail "poll $P1 missing from the cancelled list"
if $BINARY query forum polls --output json 2>/dev/null | jq -e --arg id "$P1" '.polls[]? | select(.post_id==$id)' >/dev/null; then
    fail "the cancelled poll is still in the open list"
else
    pass "the cancelled poll left the open list"
fi

R=$(submit poster1 vote-poll "$P1" 0)
expect_reject "a cancelled poll takes no votes" "$R" "not open for voting"

# =========================================================================
echo "--- TEST 3: voting ---"
# =========================================================================
# 60 s: long enough for the votes below, short enough to watch it close.
R=$(submit alice open-poll "$TEST_CATEGORY_ID" 60 "Short poll $STAMP" "Yes" "No")
P2=$(opened_id "$R")
[ "$(tx_code "$R")" = "0" ] && [ -n "$P2" ] && pass "alice opens a 60 s poll (thread $P2)" || fail "open short poll: $(tx_log "$R")"

R=$(submit alice edit-post "$P2" "A different question")
expect_reject "the question of an open poll cannot be edited, even unvoted" "$R" "poll is still open"

R=$(submit poster1 vote-poll "$P2" 1)
expect_ok "a NEW member votes on a poll open to all members" "$R"

R=$(submit poster1 vote-poll "$P2" 0)
expect_reject "a vote is final: no second vote" "$R" "already voted"

R=$(submit poster2 vote-poll "$P2" 2)
expect_reject "an option out of range is refused" "$R" "out of range"

R=$(submit poster2 vote-poll "$P2" 0)
expect_ok "a second member votes" "$R"

[ "$(poll_tallies "$P2")" = "[1,1]" ] && pass "tallies are [1,1]" || fail "tallies: $(poll_tallies "$P2")"
[ "$(poll_total "$P2")" = "2" ] && pass "total_votes is 2" || fail "total_votes: $(poll_total "$P2")"

# option 0 is omitted from the CLI JSON as a zero value.
V=$($BINARY query forum poll-vote "$P2" "$POSTER1_ADDR" --output json 2>/dev/null | jq -r '.vote.option // "0"')
[ "$V" = "1" ] && pass "poll-vote returns poster1's vote" || fail "poster1's vote: '$V'"
N=$($BINARY query forum poll-votes "$P2" --output json 2>/dev/null | jq -r '.votes | length')
[ "$N" = "2" ] && pass "poll-votes lists both votes" || fail "poll-votes lists $N"

R=$(submit alice cancel-poll "$P2")
expect_reject "a poll with votes cannot be cancelled" "$R" "already has votes"

R=$(submit alice edit-post "$P2" "A different question")
expect_reject "the question cannot be edited once voted on" "$R" "poll"

R=$(submit alice delete-post "$P2")
expect_reject "the thread cannot be deleted while its voted poll is open" "$R" "poll"

# =========================================================================
echo "--- TEST 4: audience gate and daily limit ---"
# =========================================================================
R=$(submit alice open-poll "$TEST_CATEGORY_ID" 3600 "Established only $STAMP" "For" "Against" --min-trust-level 2)
P3=$(opened_id "$R")
[ "$(tx_code "$R")" = "0" ] && [ -n "$P3" ] && pass "alice opens a poll for ESTABLISHED and above (thread $P3)" || fail "open audience poll: $(tx_log "$R")"

R=$(submit poster1 vote-poll "$P3" 0)
expect_reject "a NEW member is outside an ESTABLISHED audience" "$R" "trust level too low"

R=$(submit bob vote-poll "$P3" 0)
expect_ok "an ESTABLISHED member votes" "$R"

R=$(submit alice open-poll "$TEST_CATEGORY_ID" 3600 "Fourth today $STAMP" "Yes" "No")
expect_reject "a fourth opening in one UTC day is refused" "$R" "limit reached for today"

# =========================================================================
echo "--- TEST 5: secret ballot ---"
# =========================================================================
# Proof verification is skipped while no verifying key is stored (test
# mode), so the proof is a dummy and the nullifiers are chosen here.
DUMMY_PROOF=$(python3 -c "print('aa' * 128)")
DUMMY_MERKLE_ROOT="0000000000000000000000000000000000000000000000000000000000000001"
# x/shield's ErrIncompatibleOperation: the target module refused the message.
INCOMPATIBLE="rejects this message type"

SHIELD_BAL=$($BINARY query bank balances "$SHIELD_MODULE_ADDR" --output json 2>/dev/null | jq -r --arg denom "$BOND_DENOM" '[.balances[] | select(.denom==$denom) | .amount][0] // "0"')
if [ -z "$SHIELD_BAL" ] || [ "$SHIELD_BAL" = "0" ]; then
    finish_tx "$($BINARY tx bank send alice "$SHIELD_MODULE_ADDR" 50000000${BOND_DENOM} --chain-id "$CHAIN_ID" \
        --keyring-backend test --fees 5000${BOND_DENOM} -y --output json 2>&1)" >/dev/null
fi

# shielded_vote <from> <post-id> <option> <proven-level> <nullifier>
shielded_vote() {
    local INNER="{\"@type\":\"/sparkdream.forum.v1.MsgVotePoll\",\"voter\":\"$SHIELD_MODULE_ADDR\",\"post_id\":\"$2\",\"option\":\"$3\"}"
    finish_tx "$($BINARY tx shield shielded-exec \
        --inner-message "$INNER" \
        --proof "$DUMMY_PROOF" \
        --nullifier "$5" \
        --rate-limit-nullifier "00$(openssl rand -hex 31)" \
        --merkle-root "$DUMMY_MERKLE_ROOT" \
        --proof-domain 1 \
        --min-trust-level "$4" \
        --exec-mode 0 \
        --from "$1" --chain-id "$CHAIN_ID" --keyring-backend test \
        --fees 25000${BOND_DENOM} --gas 500000 -y --output json 2>&1)"
}

R=$(submit bob open-poll "$TEST_CATEGORY_ID" 3600 "Secret poll $STAMP" "Agree" "Disagree" --min-trust-level 1 --secret-ballot)
S1=$(opened_id "$R")
[ "$(tx_code "$R")" = "0" ] && [ -n "$S1" ] && pass "bob opens a secret poll for PROVISIONAL and above (thread $S1)" || fail "open secret poll: $(tx_log "$R")"
[ "$(poll_json "$S1" | jq -r '.poll.secret_ballot // false')" = "true" ] && pass "the poll is marked secret_ballot" || fail "secret_ballot not set"

R=$(submit bob vote-poll "$S1" 0)
expect_reject "an open vote on a secret poll is refused" "$R" "secret ballot"

NULL_A="00$(openssl rand -hex 31)"
R=$(shielded_vote poster1 "$S1" 1 1 "$NULL_A")
expect_ok "a shielded vote proving the poll's level is counted" "$R"
[ "$(poll_tallies "$S1")" = "[0,1]" ] && pass "the secret tally is [0,1]" || fail "secret tallies: $(poll_tallies "$S1")"

N=$($BINARY query forum poll-votes "$S1" --output json 2>/dev/null | jq -r '.votes | length')
[ "$N" = "0" ] && pass "a secret poll stores no vote records" || fail "secret poll lists $N vote records"

R=$(shielded_vote poster1 "$S1" 0 1 "$NULL_A")
expect_reject "the same nullifier cannot vote twice" "$R" "nullifier"

# x/shield asks the forum before it spends a nullifier, so a vote the forum
# would refuse costs the member nothing: the same nullifier votes afterwards.
NULL_B="00$(openssl rand -hex 31)"
R=$(shielded_vote poster2 "$S1" 0 2 "$NULL_B")
expect_reject "a proof of a higher level than the poll's is refused" "$R" "$INCOMPATIBLE"
R=$(shielded_vote poster2 "$S1" 5 1 "$NULL_B")
expect_reject "a shielded vote for an option out of range is refused" "$R" "$INCOMPATIBLE"
R=$(shielded_vote poster2 "$S1" 0 1 "$NULL_B")
expect_ok "the refused votes did not spend the member's nullifier" "$R"
[ "$(poll_tallies "$S1")" = "[1,1]" ] && pass "the secret tally is [1,1]" || fail "secret tallies: $(poll_tallies "$S1")"
[ "$(poll_total "$S1")" = "2" ] && pass "refused shielded votes left the tally alone" || fail "secret total_votes: $(poll_total "$S1")"

R=$(shielded_vote poster1 "$P3" 0 2 "00$(openssl rand -hex 31)")
expect_reject "a shielded vote on an open-ballot poll is refused" "$R" "$INCOMPATIBLE"

# =========================================================================
echo "--- TEST 6: the poll closes at its deadline ---"
# =========================================================================
STATUS=""
for _ in $(seq 1 90); do
    STATUS=$(poll_field "$P2" status)
    [ "$STATUS" = "POLL_STATUS_CLOSED" ] && break
    sleep 2
done
if [ "$STATUS" = "POLL_STATUS_CLOSED" ]; then
    pass "the EndBlocker closed the 60 s poll"
else
    fail "poll $P2 still $STATUS after its deadline"
fi
[ "$(poll_tallies "$P2")" = "[1,1]" ] && pass "the final tallies are kept" || fail "tallies after close: $(poll_tallies "$P2")"
CLOSED_AT=$(poll_field "$P2" closed_at)
[ "${CLOSED_AT:-0}" -gt 0 ] 2>/dev/null && pass "closed_at is set" || fail "closed_at: '$CLOSED_AT'"

R=$(submit bob vote-poll "$P2" 0)
expect_reject "a closed poll takes no votes" "$R" "not open for voting"

$BINARY query forum polls --status closed --output json 2>/dev/null | jq -e --arg id "$P2" '.polls[]? | select(.post_id==$id)' >/dev/null \
    && pass "the closed poll is listed under its status" || fail "poll $P2 missing from the closed list"

# =========================================================================
echo "--- TEST 7: vote records are pruned after the retention window ---"
# =========================================================================
# 120 s after closing in the test build. Wait on chain state, not the clock.
N=""
for _ in $(seq 1 120); do
    N=$($BINARY query forum poll-votes "$P2" --output json 2>/dev/null | jq -r '.votes | length')
    [ "$N" = "0" ] && break
    sleep 2
done
[ "$N" = "0" ] && pass "the vote records were pruned" || fail "$N vote records left after the retention window"
[ "$(poll_tallies "$P2")" = "[1,1]" ] && pass "the tallies outlive the vote records" || fail "tallies after prune: $(poll_tallies "$P2")"
[ "$(poll_field "$P2" status)" = "POLL_STATUS_CLOSED" ] && pass "the closed poll record stays" || fail "poll $P2 changed after the prune"

# With the poll closed the thread is an ordinary thread again.
R=$(submit alice delete-post "$P2")
expect_ok "the author deletes the thread once its poll has closed" "$R"
if poll_json "$P2" | jq -e '.poll.post_id' >/dev/null 2>&1; then
    fail "the poll of a deleted thread is still there"
else
    pass "deleting the thread removed its poll"
fi

# =========================================================================
echo ""
echo "=========================================="
echo "  MEMBER POLL TEST SUMMARY"
echo "=========================================="
echo "  Passed: $PASS_COUNT"
echo "  Failed: $FAIL_COUNT"
echo ""
for line in "${RESULTS[@]}"; do echo "  $line"; done
echo ""
if [ $FAIL_COUNT -gt 0 ]; then
    echo ">>> SOME TESTS FAILED <<<"
    exit 1
fi
echo ">>> ALL TESTS PASSED <<<"
