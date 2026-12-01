#!/bin/bash

echo "--- TESTING: DYNAMIC FEE UPDATE & SPAM PROTECTION ---"

# --- 0. SETUP ---
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
PROPOSAL_DIR="$SCRIPT_DIR/proposals"
mkdir -p "$PROPOSAL_DIR"

BINARY="sparkdreamd"
CHAIN_ID="sparkdream"
ALICE_ADDR=$($BINARY keys show alice -a --keyring-backend test)
BOB_ADDR=$($BINARY keys show bob -a --keyring-backend test)

# Robust Address Lookup
GOV_ADDR=$($BINARY query auth module-account gov --output json | jq -r '.account.base_account.address // .account.value.address')
echo "Gov Address: $GOV_ADDR"

# --- 1. SNAPSHOT CURRENT STATE ---
# Post-M10: commons Params holds only proposal_fee. The recurring-spend
# fields (min_recurring_period_seconds, max_recurring_duration_seconds,
# max_active_recurring_spends_per_group) were removed and the proto
# rejects them as unknown fields, so MsgUpdateParams must carry just
# proposal_fee.
PARAMS_JSON=$($BINARY query commons params --output json)
CURRENT_FEE=$(echo $PARAMS_JSON | jq -r '.params.proposal_fee')

# DISCOVERY: Find a valid Council Policy Address from the Registry
COUNCIL_ADDR=$($BINARY query commons get-group "Commons Council" --output json | jq -r '.group.policy_address')

echo "Current Fee:     $CURRENT_FEE"
echo "Council Address: $COUNCIL_ADDR"

if [ -z "$COUNCIL_ADDR" ] || [ "$COUNCIL_ADDR" == "null" ]; then
    echo "SETUP ERROR: Could not find 'Commons Council'. Run bootstrap first."
    exit 1
fi

# Define Test Fee (Double the default)
NEW_FEE_AMOUNT="10000000"
NEW_FEE_STR="${NEW_FEE_AMOUNT}${BOND_DENOM}"

# Helper Function: Get Proposal ID (for x/gov proposals)
get_proposal_id() {
    local tx_hash=$1
    local retries=0
    local max_retries=10
    local prop_id=""

    while [ $retries -lt $max_retries ]; do
        sleep 1
        TX_RES=$($BINARY query tx $tx_hash --output json 2>/dev/null)
        if [ $? -eq 0 ]; then
            prop_id=$(echo $TX_RES | jq -r '.events[] | select(.type=="submit_proposal") | .attributes[] | select(.key=="proposal_id") | .value' | tr -d '"')
            if [ -z "$prop_id" ] || [ "$prop_id" == "null" ]; then
                prop_id=$(echo $TX_RES | jq -r '.logs[0].events[] | select(.type=="submit_proposal") | .attributes[] | select(.key=="proposal_id") | .value' | tr -d '"')
            fi

            if [ ! -z "$prop_id" ] && [ "$prop_id" != "null" ]; then
                echo "$prop_id"
                return 0
            fi
        fi
        ((retries++))
    done
    return 1
}

# Helper Function: check the x/gov tally record of a concluded proposal
# (spec 3.8b). $1 = gov proposal id, $2 = the proposal_fee the proposal
# replaced. The record holds what the votes were measured against and, for
# each parameter update, the params the module held before it executed.
check_gov_tally_record() {
    local prop_id=$1 want_prev_fee=$2
    local rec gov_params verdict
    rec=$($BINARY query commons gov-tally-record "$prop_id" --output json 2>&1)
    if ! echo "$rec" | jq -e '.record' >/dev/null 2>&1; then
        echo "FAILURE: no tally record for gov proposal $prop_id: $rec"
        return 1
    fi
    gov_params=$($BINARY query gov params --output json)
    verdict=$(echo "$rec" | jq -r \
        --arg id "$prop_id" --arg fee "$want_prev_fee" --arg gov "$GOV_ADDR" \
        --arg quorum "$(echo "$gov_params" | jq -r '.params.quorum')" \
        --arg threshold "$(echo "$gov_params" | jq -r '.params.threshold')" \
        --arg veto "$(echo "$gov_params" | jq -r '.params.veto_threshold')" '
        .record as $r
        # autocli prints an Any as {"type": ..., "value": {...}}; gRPC/REST
        # JSON prints it as {"@type": ..., <fields>}. Accept both.
        | ($r.replaced_params[0].previous // {}) as $p
        | (if $p | has("@type") then $p else (($p.value // {}) + {"@type": $p.type}) end) as $prev
        | if ($r.proposal_id // "0") != $id then "proposal_id is \($r.proposal_id)"
          elif (($r.height // "0") | tonumber) <= 0 then "height missing"
          elif (($r.bonded_tokens // "0") | tonumber) <= 0 then "bonded_tokens is not positive"
          elif $r.quorum != $quorum then "quorum \($r.quorum) != \($quorum)"
          elif $r.threshold != $threshold then "threshold \($r.threshold) != \($threshold)"
          elif $r.veto_threshold != $veto then "veto_threshold \($r.veto_threshold) != \($veto)"
          elif (($r.replaced_params // []) | length) != 1 then "expected 1 replaced_params entry, got \(($r.replaced_params // []) | length)"
          elif (($r.replaced_params[0].message_index // 0) | tonumber) != 0 then "message_index is not 0"
          elif $prev["@type"] != "/sparkdream.commons.v1.MsgUpdateParams" then "previous is a \($prev["@type"])"
          elif $prev.authority != $gov then "previous authority is not x/gov"
          elif $prev.params.proposal_fee != $fee then "previous proposal_fee \($prev.params.proposal_fee) != \($fee)"
          else "ok" end')
    if [ "$verdict" == "ok" ]; then
        echo "SUCCESS: tally record of gov proposal $prop_id holds the replaced fee ($want_prev_fee), bonded $(echo "$rec" | jq -r '.record.bonded_tokens')."
        return 0
    fi
    echo "FAILURE: tally record of gov proposal $prop_id: $verdict"
    echo "$rec" | jq -c '.record'
    return 1
}

# --- 2. STEP 1: UPDATE FEE VIA GOVERNANCE ---
echo "--- STEP 1: PROPOSING FEE INCREASE TO $NEW_FEE_STR ---"

# Post-M10 the commons Params blob is just proposal_fee.
echo '{
  "messages": [
    {
      "@type": "/sparkdream.commons.v1.MsgUpdateParams",
      "authority": "'$GOV_ADDR'",
      "params": {
        "proposal_fee": "'$NEW_FEE_STR'"
      }
    }
  ],
  "deposit": "100000000'"$BOND_DENOM"'",
  "title": "Increase Council Spam Fee",
  "summary": "Raising the ante handler fee to 10 SPARK."
}' > "$PROPOSAL_DIR/gov_fee_update.json"

# Submit Gov Proposal
SUBMIT_RES=$($BINARY tx gov submit-proposal --gas 1000000 "$PROPOSAL_DIR/gov_fee_update.json" --from alice -y --chain-id $CHAIN_ID --keyring-backend test --output json)
TX_HASH=$(echo $SUBMIT_RES | jq -r '.txhash')
echo "Gov Prop Tx: $TX_HASH"

echo "Waiting for block inclusion..."
GOV_PROP_ID=$(get_proposal_id $TX_HASH)

if [ -z "$GOV_PROP_ID" ]; then
    echo "ERROR: Failed to find Proposal ID after retries."
    exit 1
fi
echo "Proposal ID: $GOV_PROP_ID"

# Vote YES (Alice 75% stake)
$BINARY tx gov vote $GOV_PROP_ID yes --from alice -y --chain-id $CHAIN_ID --keyring-backend test

echo "Waiting for Gov Voting Period (60s)..."
sleep 70

# Verify Update
UPDATED_FEE=$($BINARY query commons params --output json | jq -r '.params.proposal_fee')
if [ "$UPDATED_FEE" == "$NEW_FEE_STR" ]; then
    echo "SUCCESS: Fee updated to $UPDATED_FEE"
else
    echo "FAILURE: Fee did not update. Current: $UPDATED_FEE"
    exit 1
fi

# The proposal executed, so the chain no longer holds the old fee: the tally
# record is where it is kept. A failure here is reported at the end: the fee
# must still be reset below, or every later commons test pays the raised fee.
TALLY_FAILED=0
check_gov_tally_record "$GOV_PROP_ID" "$CURRENT_FEE" || TALLY_FAILED=1

# A proposal that was never tallied has no record.
if $BINARY query commons gov-tally-record 999999 --output json >/dev/null 2>&1; then
    echo "FAILURE: gov-tally-record answered for a proposal that does not exist."
    TALLY_FAILED=1
else
    echo "SUCCESS: no tally record for an unknown proposal (NotFound)."
fi

# --- 3. STEP 2: VERIFY ENFORCEMENT ---
echo "--- STEP 2: VERIFYING ANTEHANDLER ENFORCEMENT ---"

# Create Dummy Commons Proposal
echo '{
  "policy_address": "'$COUNCIL_ADDR'",
  "messages": [
    {
      "@type": "/sparkdream.commons.v1.MsgSpendFromCommons",
      "authority": "'$COUNCIL_ADDR'",
      "recipient": "'$ALICE_ADDR'",
      "amount": [
        {
          "denom": "'"$BOND_DENOM"'",
          "amount": "1"
        }
      ]
    }
  ],
  "metadata": "Testing fee enforcement"
}' > "$PROPOSAL_DIR/msg_spam_check.json"

# TEST A: FAIL (Pay Old Fee)
echo "Attempting submission with OLD FEE (5000000${BOND_DENOM})... (Expect Failure)"
FAIL_OUTPUT=$($BINARY tx commons submit-proposal "$PROPOSAL_DIR/msg_spam_check.json" --from alice -y --chain-id $CHAIN_ID --keyring-backend test --fees 5000000${BOND_DENOM} 2>&1)

echo "Waiting for block inclusion (3s)..."
sleep 5

# YAML text output wraps long lines, so "insufficient fee" may appear split
# across two lines. Collapse whitespace before matching to handle wrap.
if echo "$FAIL_OUTPUT" | tr -s '[:space:]' ' ' | grep -q "insufficient fee"; then
    echo "SUCCESS: Transaction rejected correctly (Insufficient Fee)."
else
    echo "FAILURE: Transaction was accepted or wrong error!"
    echo "Output: $FAIL_OUTPUT"
    exit 1
fi

# TEST B: SUCCESS (Pay New Fee)
echo "Attempting submission with NEW FEE ($NEW_FEE_STR)... (Expect Success)"
SUCCESS_RES=$($BINARY tx commons submit-proposal "$PROPOSAL_DIR/msg_spam_check.json" --from alice -y --chain-id $CHAIN_ID --keyring-backend test --fees $NEW_FEE_STR --output json)
SUCCESS_CODE=$(echo $SUCCESS_RES | jq -r '.code')

echo "Waiting for block inclusion (3s)..."
sleep 5

if [ "$SUCCESS_CODE" == "0" ]; then
    echo "SUCCESS: Transaction accepted with correct fee."
else
    echo "FAILURE: Transaction rejected even with correct fee."
    echo "Raw Log: $(echo $SUCCESS_RES | jq -r '.raw_log')"
    exit 1
fi

# --- 4. STEP 3: RESET FEE ---
echo "--- STEP 3: RESETTING FEE TO ORIGINAL ---"

echo '{
  "messages": [
    {
      "@type": "/sparkdream.commons.v1.MsgUpdateParams",
      "authority": "'$GOV_ADDR'",
      "params": {
        "proposal_fee": "'$CURRENT_FEE'"
      }
    }
  ],
  "deposit": "100000000'"$BOND_DENOM"'",
  "title": "Reset Council Fee",
  "summary": "Restoring default values."
}' > "$PROPOSAL_DIR/gov_fee_reset.json"

SUBMIT_RES=$($BINARY tx gov submit-proposal --gas 1000000 "$PROPOSAL_DIR/gov_fee_reset.json" --from alice -y --chain-id $CHAIN_ID --keyring-backend test --output json)
TX_HASH=$(echo $SUBMIT_RES | jq -r '.txhash')

echo "Waiting for block inclusion..."
GOV_PROP_ID=$(get_proposal_id $TX_HASH)

if [ -z "$GOV_PROP_ID" ]; then
    echo "ERROR: Failed to find Reset Proposal ID."
    exit 1
fi
echo "Reset Proposal ID: $GOV_PROP_ID"

# Vote YES
$BINARY tx gov vote $GOV_PROP_ID yes --from alice -y --chain-id $CHAIN_ID --keyring-backend test

echo "Waiting for Gov Voting Period (60s)..."
sleep 70

# Verify Reset
FINAL_FEE=$($BINARY query commons params --output json | jq -r '.params.proposal_fee')
if [ "$FINAL_FEE" == "$CURRENT_FEE" ]; then
    echo "SUCCESS: Fee reset to original value ($FINAL_FEE)."
else
    echo "FAILURE: Fee did not reset. Current: $FINAL_FEE"
fi

# The reset proposal replaced the raised fee.
check_gov_tally_record "$GOV_PROP_ID" "$NEW_FEE_STR" || exit 1
[ "$TALLY_FAILED" -eq 0 ] || exit 1
