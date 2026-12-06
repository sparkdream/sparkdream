#!/bin/bash

# E2E for discussion subjects (docs/x-forum-spec.md section 19).
#
# A thread says what it is about with content references; the forum indexes
# them so any content has a discussion list. This script covers, against a
# testparams chain:
#   - subject validation at thread creation (spelling, kind, existence,
#     replies, the 3-subject cap)
#   - the discussions query: threads listed per subject, by_manager
#   - set-thread-subjects: attaching an existing thread after the fact,
#     subjects_updated_at, author only, no-op refusal, clearing
#   - pin-discussion / unpin-discussion: managers only, the thread must be
#     about the subject, no double pin
#   - on-read resolution: a hidden subject has an empty list and gets it
#     back when shown again; a deleted thread leaves the list and the pins
#
# The subject is a blog post alice writes here, so alice manages it.
# Accounts: alice (genesis member), poster1 and poster2 (members from
# setup_test_accounts.sh). Re-runnable: every run creates its own subject.

echo "--- TESTING: DISCUSSION SUBJECTS ---"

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

# submit <from> <module> <tx args...>
submit() {
    local FROM=$1 MODULE=$2; shift 2
    finish_tx "$($BINARY tx "$MODULE" "$@" --from "$FROM" --chain-id "$CHAIN_ID" \
        --keyring-backend test --gas 500000 --fees 5000${BOND_DENOM} -y --output json 2>&1)"
}

tx_code() { echo "$1" | jq -r '.code'; }
tx_log() { echo "$1" | jq -r '.raw_log // ""' | head -c 240; }
expect_ok() {
    if [ "$(tx_code "$2")" = "0" ]; then pass "$1"; else fail "$1: $(tx_log "$2")"; fi
}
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
event_attr() {
    echo "$1" | jq -r --arg t "$2" --arg k "$3" '.events[]? | select(.type==$t) | .attributes[]? | select(.key==$k) | .value' | tr -d '"' | head -1
}

disc() { $BINARY query forum discussions "$1" --output json 2>/dev/null; }
# Sorted thread ids of a subject's list, e.g. [12,15]. Empty lists and
# zero-valued fields are omitted from the CLI JSON.
disc_threads() { disc "$1" | jq -c '[.threads[]?.post_id | tonumber] | sort'; }
disc_pinned() { disc "$1" | jq -c '[.pinned[]?.post_id | tonumber]'; }
disc_field() { disc "$1" | jq -r --arg id "$2" --arg f "$3" '.threads[]? | select(.post_id==$id) | .[$f] // "unset"'; }

STAMP=$(date +%s)

# =========================================================================
echo "--- SETUP: a blog post by alice is the subject ---"
# =========================================================================
R=$(submit alice blog create-post "Field recordings $STAMP" "A post the forum will discuss.")
BLOG_ID=$(event_attr "$R" "blog.post.created" "post_id")
[ -z "$BLOG_ID" ] && BLOG_ID=$(echo "$R" | jq -r '.events[]? | .attributes[]? | select(.key=="post_id" or .key=="id") | .value' | tr -d '"' | head -1)
if [ "$(tx_code "$R")" != "0" ] || [ -z "$BLOG_ID" ]; then
    fail "create the blog post: $(tx_log "$R")"
    echo ">>> cannot continue without a subject <<<"
    exit 1
fi
SUBJECT="blog/post/$BLOG_ID"
echo "  subject: $SUBJECT"

# =========================================================================
echo "--- TEST 1: validation at thread creation ---"
# =========================================================================
R=$(submit poster1 forum create-post "$TEST_CATEGORY_ID" 0 "Bad spelling $STAMP" --subjects "blog/post/0$BLOG_ID")
expect_reject "a non-canonical id is refused" "$R" "invalid discussion subject"

R=$(submit poster1 forum create-post "$TEST_CATEGORY_ID" 0 "Bad kind $STAMP" --subjects "rep/member/1")
expect_reject "a kind that is not a subject is refused" "$R" "invalid discussion subject"

R=$(submit poster1 forum create-post "$TEST_CATEGORY_ID" 0 "Missing $STAMP" --subjects "blog/post/999999")
expect_reject "a subject that does not exist is refused" "$R" "not found or not visible"

R=$(submit poster1 forum create-post "$TEST_CATEGORY_ID" 0 "Too many $STAMP" \
    --subjects "$SUBJECT,blog/post/999991,blog/post/999992,blog/post/999993")
expect_reject "more than 3 subjects are refused" "$R" "too many discussion subjects"

[ "$(disc_threads "$SUBJECT")" = "[]" ] && pass "the subject starts with no discussion" || fail "unexpected list: $(disc_threads "$SUBJECT")"

# =========================================================================
echo "--- TEST 2: threads about the subject ---"
# =========================================================================
R=$(submit poster1 forum create-post "$TEST_CATEGORY_ID" 0 "Which recordings belong here? $STAMP" --subjects "$SUBJECT")
T1=$(event_attr "$R" "post_created" "post_id")
if [ "$(tx_code "$R")" = "0" ] && [ -n "$T1" ]; then
    pass "poster1 opens a thread about the subject (thread $T1)"
else
    fail "open a thread about the subject: $(tx_log "$R")"
    echo ">>> cannot continue without a thread <<<"
    exit 1
fi
R2=$(submit poster2 forum create-post "$TEST_CATEGORY_ID" "$T1" "A reply $STAMP" --subjects "$SUBJECT")
expect_reject "a reply cannot carry subjects" "$R2" "subjects cannot be set here"

[ "$(event_attr "$R" "post_created" "subjects")" = "$SUBJECT" ] && pass "post_created carries the subjects" || fail "post_created subjects: $(event_attr "$R" "post_created" "subjects")"

STORED=$($BINARY query forum get-post "$T1" --output json 2>/dev/null | jq -c '.post.subjects // []')
[ "$STORED" = "[\"$SUBJECT\"]" ] && pass "the thread stores its subject" || fail "stored subjects: $STORED"

R=$(submit alice forum create-post "$TEST_CATEGORY_ID" 0 "Notes from the author $STAMP" --subjects "$SUBJECT")
T2=$(event_attr "$R" "post_created" "post_id")
expect_ok "the subject's author opens a second thread" "$R"

[ "$(disc_threads "$SUBJECT")" = "[$T1,$T2]" ] && pass "both threads are listed" || fail "list: $(disc_threads "$SUBJECT"), expected [$T1,$T2]"
[ "$(disc_field "$SUBJECT" "$T1" by_manager)" = "unset" ] && pass "poster1's thread is not by a manager" || fail "by_manager of $T1: $(disc_field "$SUBJECT" "$T1" by_manager)"
[ "$(disc_field "$SUBJECT" "$T2" by_manager)" = "true" ] && pass "alice's thread is marked by_manager" || fail "by_manager of $T2: $(disc_field "$SUBJECT" "$T2" by_manager)"

# =========================================================================
echo "--- TEST 3: attach an existing thread after the fact ---"
# =========================================================================
R=$(submit poster2 forum create-post "$TEST_CATEGORY_ID" 0 "An older thread $STAMP")
T3=$(event_attr "$R" "post_created" "post_id")
expect_ok "poster2 opens a thread with no subject" "$R"

R=$(submit alice forum pin-discussion "$SUBJECT" "$T3")
expect_reject "a thread that is not about the subject cannot be pinned" "$R" "not a live discussion"

R=$(submit poster1 forum set-thread-subjects "$T3" "$SUBJECT")
expect_reject "only the author sets a thread's subjects" "$R" "author"

R=$(submit poster2 forum set-thread-subjects "$T3" "blog/post/999999")
expect_reject "an added subject must exist" "$R" "not found or not visible"

R=$(submit poster2 forum set-thread-subjects "$T3" "$SUBJECT")
expect_ok "poster2 attaches the thread to the subject" "$R"
[ "$(disc_threads "$SUBJECT")" = "[$T1,$T2,$T3]" ] && pass "the attached thread is listed" || fail "list: $(disc_threads "$SUBJECT")"
UPDATED=$(disc_field "$SUBJECT" "$T3" subjects_updated_at)
if [ "$UPDATED" != "unset" ] && [ "$UPDATED" -gt 0 ] 2>/dev/null; then pass "subjects_updated_at is stamped ($UPDATED)"; else fail "subjects_updated_at: $UPDATED"; fi
[ "$(disc_field "$SUBJECT" "$T1" subjects_updated_at)" = "unset" ] && pass "a thread created with its subject has no stamp" || fail "stamp on $T1: $(disc_field "$SUBJECT" "$T1" subjects_updated_at)"

R=$(submit poster2 forum set-thread-subjects "$T3" "$SUBJECT")
expect_reject "setting the same subjects again is refused" "$R" "already has exactly these subjects"

# =========================================================================
echo "--- TEST 4: pins ---"
# =========================================================================
R=$(submit poster1 forum pin-discussion "$SUBJECT" "$T1")
expect_reject "a thread's author cannot pin it" "$R" "does not manage the subject"

R=$(submit alice forum pin-discussion "$SUBJECT" "$T3")
expect_ok "the subject's author pins a thread" "$R"
R=$(submit alice forum pin-discussion "$SUBJECT" "$T1")
expect_ok "and a second one" "$R"
[ "$(disc_pinned "$SUBJECT")" = "[$T3,$T1]" ] && pass "pinned threads come in pin order" || fail "pinned: $(disc_pinned "$SUBJECT"), expected [$T3,$T1]"
[ "$(disc_field "$SUBJECT" "$T3" pinned)" = "true" ] && pass "the list marks the pinned thread" || fail "pinned flag of $T3: $(disc_field "$SUBJECT" "$T3" pinned)"

R=$(submit alice forum pin-discussion "$SUBJECT" "$T1")
expect_reject "a thread is pinned once" "$R" "already pinned"

R=$(submit poster2 forum unpin-discussion "$SUBJECT" "$T3")
expect_reject "only a manager unpins" "$R" "does not manage the subject"

# =========================================================================
echo "--- TEST 5: resolved on read ---"
# =========================================================================
# Re-pointing a pinned thread away takes it out of the list and the pins.
R=$(submit poster2 forum set-thread-subjects "$T3")
expect_ok "poster2 clears the thread's subjects" "$R"
[ "$(disc_threads "$SUBJECT")" = "[$T1,$T2]" ] && pass "the cleared thread left the list" || fail "list: $(disc_threads "$SUBJECT")"
[ "$(disc_pinned "$SUBJECT")" = "[$T1]" ] && pass "its pin stopped counting" || fail "pinned: $(disc_pinned "$SUBJECT")"

# A hidden subject has no discussion list; the threads stay in the forum.
R=$(submit alice blog hide-post "$BLOG_ID")
expect_ok "alice hides the blog post" "$R"
[ "$(disc_threads "$SUBJECT")" = "[]" ] && pass "a hidden subject has an empty list" || fail "list while hidden: $(disc_threads "$SUBJECT")"
STATUS=$($BINARY query forum get-post "$T1" --output json 2>/dev/null | jq -r '.post.status')
[ "$STATUS" = "POST_STATUS_ACTIVE" ] && pass "the thread itself is untouched" || fail "thread status: $STATUS"
R=$(submit poster2 forum set-thread-subjects "$T3" "$SUBJECT")
expect_reject "a hidden subject cannot be added" "$R" "not found or not visible"
R=$(submit alice blog unhide-post "$BLOG_ID")
expect_ok "alice shows the blog post again" "$R"
[ "$(disc_threads "$SUBJECT")" = "[$T1,$T2]" ] && pass "the list is back with no cleanup" || fail "list after unhide: $(disc_threads "$SUBJECT")"
[ "$(disc_pinned "$SUBJECT")" = "[$T1]" ] && pass "so is the pin" || fail "pinned after unhide: $(disc_pinned "$SUBJECT")"

# A deleted thread leaves the list and the pins.
R=$(submit poster1 forum delete-post "$T1")
expect_ok "poster1 deletes the pinned thread" "$R"
[ "$(disc_threads "$SUBJECT")" = "[$T2]" ] && pass "the deleted thread left the list" || fail "list after delete: $(disc_threads "$SUBJECT")"
[ "$(disc_pinned "$SUBJECT")" = "[]" ] && pass "and the pins" || fail "pinned after delete: $(disc_pinned "$SUBJECT")"

R=$(submit alice forum unpin-discussion "$SUBJECT" "$T1")
expect_ok "a manager can still clear the stale pin" "$R"
R=$(submit alice forum unpin-discussion "$SUBJECT" "$T1")
expect_reject "what is not pinned cannot be unpinned" "$R" "not pinned"

# =========================================================================
echo ""
echo "============================================================================"
echo "  DISCUSSION SUBJECTS TEST SUMMARY"
echo "============================================================================"
for r in "${RESULTS[@]}"; do echo "  $r"; done
echo ""
echo "  Passed: $PASS_COUNT   Failed: $FAIL_COUNT"
if [ "$FAIL_COUNT" -gt 0 ]; then
    echo ">>> SOME TESTS FAILED <<<"
    exit 1
fi
echo ">>> ALL TESTS PASSED <<<"
exit 0
