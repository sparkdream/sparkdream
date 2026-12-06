#!/bin/bash
# Project approvals recuse the project's admins as well as its creator
# (docs/x-commons-spec.md, "Project approvals: one per proposal, creator and
# admins recused").
#
# poster1, who holds no council seat, proposes a budget-backed project to
# the Commons Council and names bob an admin; bob accepts. The council seats
# alice, bob and carol at weight 1 with a 0.51 threshold. On the council
# proposal that approves the project's budget:
#   - bob (the admin) and carol vote yes and the proposal stays SUBMITTED:
#     bob is out of the count and of the body, so it is 1 of 2. Counted, it
#     would be 2 of 3 and pass.
#   - alice's yes passes it (2 of 2).
#
# Needs poster1 as an x/rep member (setup_test_accounts.sh).

echo "--- TESTING: PROJECT APPROVAL RECUSES PROJECT ADMINS ---"

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"
source "$SCRIPT_DIR/../lib/denoms.sh"
source "$SCRIPT_DIR/../lib/ops_committee.sh"

PASS=0
FAIL=0
pass() { echo "  [ OK ] $1"; PASS=$((PASS + 1)); }
fail() { echo "  [FAIL] $1"; FAIL=$((FAIL + 1)); }
finish() {
    echo ""
    echo "Project admin recusal: $PASS passed, $FAIL failed"
    [ $FAIL -eq 0 ] && exit 0 || exit 1
}

ALICE_ADDR=$($BINARY keys show alice -a --keyring-backend test 2>/dev/null)
BOB_ADDR=$($BINARY keys show bob -a --keyring-backend test 2>/dev/null)
CAROL_ADDR=$($BINARY keys show carol -a --keyring-backend test 2>/dev/null)
MAKER_ADDR=$($BINARY keys show poster1 -a --keyring-backend test 2>/dev/null)
if [ -z "$ALICE_ADDR" ] || [ -z "$BOB_ADDR" ] || [ -z "$CAROL_ADDR" ] || [ -z "$MAKER_ADDR" ]; then
    echo "[FAIL] alice, bob, carol and poster1 keys are required"
    exit 1
fi

COUNCIL="Commons Council"
COUNCIL_POLICY=$($BINARY query commons get-group "$COUNCIL" --output json 2>/dev/null | jq -r '.group.policy_address // empty')
if [ -z "$COUNCIL_POLICY" ]; then
    echo "[FAIL] $COUNCIL not found"
    exit 1
fi
echo "Council policy: $COUNCIL_POLICY"

# tx <from> <fees> <args...>: broadcast, wait for delivery, leave the
# delivered tx JSON in LAST_TX. A tx refused at CheckTx has no hash; its
# broadcast answer is kept instead.
LAST_TX=""
tx() {
    local from=$1 fees=$2; shift 2
    local res hash
    res=$($BINARY tx "$@" --from "$from" --chain-id "$CHAIN_ID" --keyring-backend test \
        --fees "$fees" -y --output json 2>&1)
    hash=$(echo "$res" | jq -r '.txhash // empty' 2>/dev/null)
    if [ -z "$hash" ] || [ "$(echo "$res" | jq -r '.code // 0')" != "0" ]; then
        LAST_TX="$res"
        return 1
    fi
    LAST_TX=$(_ops_wait_tx "$BINARY" "$hash")
    [ "$(echo "$LAST_TX" | jq -r '.code // 1')" = "0" ]
}
log() { echo "$LAST_TX" | jq -r '.raw_log // .' 2>/dev/null | head -c 300; }
SMALL_FEE="5000${BOND_DENOM}"
PROPOSAL_FEE="5000000${BOND_DENOM}"

council_members() {
    $BINARY query commons get-council-members "$COUNCIL" --output json 2>/dev/null \
        | jq -r '.members[]?.address'
}
proposal_status() {
    $BINARY query commons get-proposal "$1" --output json 2>/dev/null | jq -r '.proposal.status // empty'
}

# The test reads its result from who sits on the council: three seats, the
# admin among them, the creator not.
MEMBERS=$(council_members)
if [ "$(echo "$MEMBERS" | grep -c .)" != "3" ] || ! echo "$MEMBERS" | grep -qx "$ALICE_ADDR" \
    || ! echo "$MEMBERS" | grep -qx "$BOB_ADDR" || ! echo "$MEMBERS" | grep -qx "$CAROL_ADDR"; then
    echo "[FAIL] $COUNCIL is expected to seat alice, bob and carol; got: $(echo $MEMBERS)"
    exit 1
fi

# --- 1. The project and its admin -----------------------------------------
echo ""
echo "Step 1: poster1 proposes a project to the Commons Council, bob becomes its admin"
RUN_TAG=$(date +%s)
BUDGET="1000000"
# Proposing burns the project creation fee in DREAM, and the suite's setup
# makes poster1 a member without any. Alice tips what is missing.
MAKER_DREAM=$($BINARY query rep get-member "$MAKER_ADDR" --output json 2>/dev/null | jq -r '.member.dream_balance // "0"')
if [ "${MAKER_DREAM:-0}" -lt 20000000 ] 2>/dev/null; then
    tx alice "$SMALL_FEE" rep transfer-dream "$MAKER_ADDR" 50000000 tip "project creation fee" --gas 400000 \
        || { fail "funding poster1 with DREAM: $(log)"; finish; }
fi
if tx poster1 "$SMALL_FEE" rep propose-project --gas 600000 "recusal-$RUN_TAG" "admin recusal target" \
        infrastructure commons "$BUDGET" 0; then
    PID=$(echo "$LAST_TX" | jq -r '[.events[]?.attributes[]? | select(.key=="project_id") | .value] | last // empty' | tr -d '"')
    pass "project #$PID proposed by poster1"
else
    fail "propose-project: $(log)"
    finish
fi
project_status() { $BINARY query rep get-project "$PID" --output json 2>/dev/null | jq -r '.project.status // "PROJECT_STATUS_PROPOSED"'; }
[ "$(project_status)" = "PROJECT_STATUS_PROPOSED" ] && pass "project is PROPOSED" || { fail "project status $(project_status)"; finish; }

tx poster1 "$SMALL_FEE" rep set-project-admins --gas 400000 "$PID" "$BOB_ADDR" \
    && pass "poster1 invites bob as admin" || { fail "set-project-admins: $(log)"; finish; }
tx bob "$SMALL_FEE" rep accept-project-admin --gas 400000 "$PID" \
    && pass "bob accepts the seat" || { fail "accept-project-admin: $(log)"; finish; }
ADMINS=$($BINARY query rep get-project "$PID" --output json 2>/dev/null | jq -r '.project.admins // [] | join(",")')
[ "$ADMINS" = "$BOB_ADDR" ] && pass "bob is the project's admin" || { fail "admins: $ADMINS"; finish; }

# --- 2. The approval vote --------------------------------------------------
echo ""
echo "Step 2: the approval proposal, voted by the admin, carol and then alice"
FILE=$(mktemp "${TMPDIR:-/tmp}/admin_recusal_XXXXXX.json")
jq -n --arg p "$COUNCIL_POLICY" --arg id "$PID" --arg b "$BUDGET" '{
    policy_address: $p,
    metadata: "e2e: approve a project whose admin sits on the council",
    messages: [{"@type":"/sparkdream.rep.v1.MsgApproveProjectBudget",approver:$p,project_id:$id,approved_budget:$b,approved_spark:"0"}]
}' > "$FILE"
if tx alice "$PROPOSAL_FEE" commons submit-proposal "$FILE" --gas 600000; then
    PROP=$(echo "$LAST_TX" | jq -r '.events[] | select(.type=="submit_proposal") | .attributes[] | select(.key=="proposal_id") | .value' | tr -d '"' | head -1)
    pass "approval proposal #$PROP submitted"
else
    fail "submit-proposal: $(log)"
    rm -f "$FILE"
    finish
fi
rm -f "$FILE"

tx bob "$PROPOSAL_FEE" commons vote-proposal "$PROP" yes --gas 600000 \
    && pass "bob's vote is accepted" || fail "bob's vote was refused: $(log)"
tx carol "$PROPOSAL_FEE" commons vote-proposal "$PROP" yes --gas 600000 \
    && pass "carol votes yes" || fail "carol's vote: $(log)"
ST=$(proposal_status "$PROP")
[ "$ST" = "PROPOSAL_STATUS_SUBMITTED" ] && pass "two yes votes, one the admin's, do not pass it (1 of 2, still SUBMITTED)" \
    || fail "after bob and carol voted the proposal is $ST: the admin's seat was counted"
[ "$(project_status)" = "PROJECT_STATUS_PROPOSED" ] && pass "project still PROPOSED" || fail "project is $(project_status)"

tx alice "$PROPOSAL_FEE" commons vote-proposal "$PROP" yes --gas 600000 \
    && pass "alice votes yes" || fail "alice's vote: $(log)"
ST=$(proposal_status "$PROP")
[ "$ST" = "PROPOSAL_STATUS_ACCEPTED" ] && pass "both seats that are not recused pass it" \
    || fail "after alice's vote the proposal is $ST"

EXECUTED=0
for _ in 1 2 3 4 5; do
    tx alice "$PROPOSAL_FEE" commons execute-proposal "$PROP" --gas 2000000
    [ "$(proposal_status "$PROP")" = "PROPOSAL_STATUS_EXECUTED" ] && { EXECUTED=1; break; }
    sleep 3
done
[ "$EXECUTED" = "1" ] && pass "proposal executed" || fail "proposal not executed ($(proposal_status "$PROP")): $(log)"
[ "$(project_status)" = "PROJECT_STATUS_ACTIVE" ] && pass "project is ACTIVE" || fail "project is $(project_status)"

finish
