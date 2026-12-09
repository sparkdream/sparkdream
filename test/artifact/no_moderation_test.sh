#!/bin/bash
# x/artifact has no moderation: nothing on chain hides, withholds or deletes
# a class, a token, an edition or an inscription. The three messages that
# did are retired: the chain still decodes them (transactions in block
# history carry them) but refuses to run one, and the CLI, the params and
# the query views no longer know hides.
# alice is the genesis Operations Committee member, who could hide before.

echo "--- TESTING ARTIFACT: NO MODERATION ---"
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
source "$SCRIPT_DIR/_common.sh"

WORK=$(mktemp -d)
trap 'rm -f "$WORK"/*; rmdir "$WORK"' EXIT

expect_ok "bob creates a class" create-class "Phoenix Gallery" "$LICENSE" \
    --flags '{"transferable":true}' --uri "ipfs://bafygallery" --from bob
CLASS_ID=$(tx_event class_id artifact_class_created)
expect_ok "bob mints a token" mint "$CLASS_ID" "$LICENSE" \
    --entries '{"metadata":{"name":"g1","uri":"ipfs://bafyg1"}}' --from bob

echo ""
echo "=== The retired messages are refused ==="
# The CLI no longer builds them, so each is put into a transaction by hand:
# an unsigned update-class is the envelope, its message is swapped out.
$BINARY tx artifact update-class "$CLASS_ID" --description "envelope" --update-mask description \
    --from alice --chain-id "$CHAIN_ID" --keyring-backend test --gas 300000 --fees 60000"$BOND_DENOM" \
    --generate-only --output json > "$WORK/envelope.json" 2>"$WORK/envelope.err"
if ! jq -e '.body.messages[0]' "$WORK/envelope.json" > /dev/null 2>&1; then
    fail "could not build the envelope transaction -- $(head -c 300 "$WORK/envelope.err")"
    finish
fi

# send_retired <desc> <message json>: sign and broadcast, expect a refusal
# that names the missing route (never a decode error, never success).
send_retired() {
    local desc=$1 msg=$2 res hash code log
    jq --argjson m "$msg" '.body.messages = [$m]' "$WORK/envelope.json" > "$WORK/unsigned.json"
    if ! $BINARY tx sign "$WORK/unsigned.json" --from alice --chain-id "$CHAIN_ID" --keyring-backend test \
        --output-document "$WORK/signed.json" > "$WORK/sign.out" 2>&1; then
        fail "$desc -- the chain no longer encodes the message: $(head -c 300 "$WORK/sign.out")"
        return 1
    fi
    pass "$desc: still encodes and signs"
    res=$($BINARY tx broadcast "$WORK/signed.json" --output json 2>&1)
    hash=$(echo "$res" | jq -r '.txhash // empty' 2>/dev/null)
    code=$(echo "$res" | jq -r '.code // 0' 2>/dev/null)
    log=$(echo "$res" | jq -r '.raw_log // .' 2>/dev/null)
    if [ -n "$hash" ] && [ "$code" = "0" ]; then
        res=$(wait_for_tx "$hash")
        code=$(echo "$res" | jq -r '.code // 0')
        log=$(echo "$res" | jq -r '.raw_log // ""')
    fi
    if [ "$code" = "0" ]; then
        fail "$desc: unexpectedly ran"
        return 1
    fi
    if echo "$log" | grep -qiE "unrecognized|unknown|no handler|route"; then
        pass "$desc: refused, no handler"
    else
        fail "$desc: wrong error -- $(echo "$log" | head -c 300)"
    fi
}

send_retired "MsgHideContent" "$(jq -nc --arg a "$ALICE_ADDR" --arg c "$CLASS_ID" \
    '{"@type":"/sparkdream.artifact.v1.MsgHideContent",authority:$a,target_kind:"HIDE_TARGET_KIND_TOKEN",class_id:$c,token_id:"1",reason:"MODERATION_REASON_SPAM"}')"
send_retired "MsgUnhideContent" "$(jq -nc --arg a "$ALICE_ADDR" \
    '{"@type":"/sparkdream.artifact.v1.MsgUnhideContent",authority:$a,hide_id:"1"}')"
send_retired "MsgAppealHide" "$(jq -nc --arg a "$ALICE_ADDR" \
    '{"@type":"/sparkdream.artifact.v1.MsgAppealHide",appellant:$a,hide_id:"1",reason:"not spam"}')"

echo ""
echo "=== Nothing was hidden ==="
TOKEN=$(q token "$CLASS_ID" 1)
check "the token keeps its metadata" "$(echo "$TOKEN" | jq -r '.token.token.metadata.uri')" "ipfs://bafyg1"
check "the token view has no withheld flag" "$(echo "$TOKEN" | jq -r '.token | has("withheld")')" "false"
check "the token has no moderation status" "$(echo "$TOKEN" | jq -r '.token.token | has("status")')" "false"
CLASS=$(q class "$CLASS_ID")
check "the class keeps its uri" "$(echo "$CLASS" | jq -r '.class.class.uri')" "ipfs://bafygallery"
check "the class has no moderation status" "$(echo "$CLASS" | jq -r '.class.class | has("status")')" "false"

echo ""
echo "=== No hide commands, queries or params ==="
for cmd in hide-content unhide-content appeal-hide; do
    if $BINARY tx artifact "$cmd" --help 2>&1 | grep -q "^  sparkdreamd tx artifact $cmd"; then
        fail "tx artifact $cmd still exists"
    else
        pass "tx artifact $cmd is gone"
    fi
done
for cmd in hide-record hide-records-by-target; do
    if $BINARY query artifact "$cmd" --help 2>&1 | grep -q "^  sparkdreamd query artifact $cmd"; then
        fail "query artifact $cmd still exists"
    else
        pass "query artifact $cmd is gone"
    fi
done
PARAMS=$(q params | jq '.params')
for p in max_hides_per_sentinel_per_day sentinel_unhide_window_blocks hide_expiry_blocks sentinel_hide_commit_dream; do
    check "params have no $p" "$(echo "$PARAMS" | jq -r --arg p "$p" 'has($p)')" "false"
done

finish
