#!/bin/bash

echo "--- TESTING: PROJECT LIFECYCLE (PROPOSAL CAPS + TTL EXPIRY) ---"
echo ""
echo "Covers:"
echo "  • Proposal-time hard caps on requested_budget / requested_spark"
echo "    (defaults: 1M DREAM / 100K SPARK). Distinct from"
echo "    large_project_budget_threshold (an approval-time routing rule)."
echo "  • TTL on PROPOSED projects: EndBlocker transitions stale proposals"
echo "    to PROJECT_STATUS_EXPIRED after proposed_project_expiry_blocks."
echo "  • MsgCompleteProject: committee policy only; releases project stakes."
echo "  • Proposal input checks (council, category) and MsgAmendProject."
echo "  • Project admins, initiative offers and MsgUpdateProject."
echo ""

# ========================================================================
# Setup
# ========================================================================
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
PROPOSAL_DIR="$SCRIPT_DIR/proposals"
mkdir -p "$PROPOSAL_DIR"

BINARY="sparkdreamd"
CHAIN_ID="sparkdream"
source "$(dirname "${BASH_SOURCE[0]}")/../lib/initiative_offer.sh"
# Resolve BOND_DENOM / DREAM_DENOM. Honours an already-exported value first,
# so this is a no-op under run_all_tests.sh and makes the script runnable
# standalone — without it BOND_DENOM is empty and every --fees flag becomes
# a bare amount with no denom, which the CLI rejects as an invalid coin.
source "$SCRIPT_DIR/../lib/denoms.sh"
# MsgCompleteProject, and MsgCancelProject on an approved budget-backed
# project, are accepted only from the council / Operations Committee policy
# address, so TESTS 7-10 route them through a committee proposal.
source "$SCRIPT_DIR/../lib/ops_committee.sh"

# ops_cancel_project <project_id> <reason>: cancel through a proposal of the
# Technical Operations Committee (the projects below name the Technical
# Council). On success TX_RESULT holds the execute tx, whose events include
# the inner message's.
ops_cancel_project() {
    local pid=$1 reason=$2
    if OPS_COMMITTEE_NAME="Technical Operations Committee" ops_committee_exec \
        "$(jq -nc --arg id "$pid" --arg r "$reason" '{"@type":"/sparkdream.rep.v1.MsgCancelProject",project_id:$id,reason:$r}')" creator; then
        TX_RESULT=$OPS_COMMITTEE_TX
        return 0
    fi
    TX_RESULT=$(jq -nc --arg e "$OPS_COMMITTEE_ERROR" '{code:1,raw_log:$e}')
    return 1
}

ALICE_ADDR=$($BINARY keys show alice -a --keyring-backend test)
echo "Alice: $ALICE_ADDR"

# Tracking
PASS_COUNT=0
FAIL_COUNT=0
RESULTS=()
TEST_NAMES=()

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

submit_tx_and_wait() {
    local TX_RES="$1"
    TXHASH=$(echo "$TX_RES" | jq -r '.txhash')
    if [ -z "$TXHASH" ] || [ "$TXHASH" == "null" ]; then
        TX_RESULT="$TX_RES"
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

check_tx_success() { [ "$(echo "$1" | jq -r '.code')" = "0" ]; }
check_tx_failure() { [ "$(echo "$1" | jq -r '.code')" != "0" ]; }

record_result() {
    local NAME=$1
    local RESULT=$2
    TEST_NAMES+=("$NAME")
    RESULTS+=("$RESULT")
    if [ "$RESULT" = "PASS" ]; then
        PASS_COUNT=$((PASS_COUNT + 1))
    else
        FAIL_COUNT=$((FAIL_COUNT + 1))
    fi
    echo "  => $RESULT"
    echo ""
}

# Look up Commons Ops Committee policy (needed for the TTL test's op-params
# proposal). Operational params are committee-gated, not gov-gated.
COMMITTEE_NAME="Commons Operations Committee"
COMMITTEE_INFO=$($BINARY query commons get-group "$COMMITTEE_NAME" --output json 2>/dev/null)
COMMITTEE_POLICY=$(echo "$COMMITTEE_INFO" | jq -r '.group.policy_address // empty')
if [ -z "$COMMITTEE_POLICY" ] || [ "$COMMITTEE_POLICY" == "null" ]; then
    echo "SETUP ERROR: '$COMMITTEE_NAME' not found. Run genesis/bootstrap first."
    exit 1
fi
echo "Commons Ops Committee policy: $COMMITTEE_POLICY"

# Read initial caps and expiry from chain so the tests stay correct if
# governance moves them.
PARAMS_JSON=$($BINARY query rep params --output json)
BUDGET_CAP=$(echo "$PARAMS_JSON" | jq -r '.params.max_project_requested_budget')
SPARK_CAP=$(echo "$PARAMS_JSON" | jq -r '.params.max_project_requested_spark')
INITIAL_EXPIRY=$(echo "$PARAMS_JSON" | jq -r '.params.proposed_project_expiry_blocks')
# The chain rejects zero/empty expiry at param validation time, so if the
# query came back nil we'd be unable to restore. Fall back to the production
# default so a malformed query doesn't leave the chain in a broken state.
if [ -z "$INITIAL_EXPIRY" ] || [ "$INITIAL_EXPIRY" == "null" ] || [ "$INITIAL_EXPIRY" -le 0 ] 2>/dev/null; then
    echo "WARNING: proposed_project_expiry_blocks query returned '$INITIAL_EXPIRY'; will restore to 200000"
    INITIAL_EXPIRY=200000
fi
echo "Caps: budget=$BUDGET_CAP udream, spark=$SPARK_CAP uspark"
echo "Initial proposed_project_expiry_blocks: $INITIAL_EXPIRY"
echo ""

# ========================================================================
# Op-params proposal helpers (used only by TEST 4 — TTL expiry)
# ========================================================================

# Resolve a tx hash to the commons proposal_id it created.
get_group_proposal_id() {
    local tx_hash=$1
    local retries=0
    local max_retries=10
    while [ $retries -lt $max_retries ]; do
        sleep 1
        TX_RES=$($BINARY query tx $tx_hash --output json 2>/dev/null)
        if [ $? -eq 0 ]; then
            local code=$(echo $TX_RES | jq -r '.code')
            if [ "$code" != "0" ]; then return 1; fi
            local prop_id=$(echo $TX_RES | jq -r '.events[] | select(.type=="submit_proposal") | .attributes[] | select(.key=="proposal_id") | .value' | tr -d '"')
            if [ -n "$prop_id" ] && [ "$prop_id" != "null" ]; then
                echo "$prop_id"
                return 0
            fi
        fi
        ((retries++))
    done
    return 1
}

# Vote YES + execute. The Commons Ops Committee uses threshold=1, so a single
# member's YES vote is sufficient to pass.
vote_and_execute() {
    local prop_id=$1
    $BINARY tx commons vote-proposal $prop_id yes \
        --from alice -y --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000000${BOND_DENOM} --output json > /dev/null 2>&1
    sleep 6
    $BINARY tx commons execute-proposal $prop_id \
        --from alice -y --chain-id $CHAIN_ID --keyring-backend test \
        --gas 2000000 --fees 5000000${BOND_DENOM} --output json > /dev/null 2>&1
    sleep 6
    local status=$($BINARY query commons get-proposal $prop_id --output json 2>/dev/null | jq -r '.proposal.status // empty')
    [ "$status" == "PROPOSAL_STATUS_EXECUTED" ]
}

# The CLI query renders LegacyDec fields as raw 18-precision integers, but
# proto-JSON unmarshaling via the proposal expects decimal strings. Mirror the
# converter from operational_params_test.sh; keep the field list in sync.
convert_op_params_for_proposal() {
    local params_json="$1"
    python3 -c "
import json, sys
DEC_FIELDS = [
    'unstaked_decay_rate', 'transfer_tax_rate',
    'referral_reward_rate',
    'invitation_cost_multiplier',
    'challenger_reward_rate', 'jury_super_majority',
    'min_juror_reputation', 'solo_expert_bonus_rate',
    'project_completion_bonus_rate',
    'member_stake_revenue_share', 'tag_stake_revenue_share',
    'content_challenge_reward_share', 'conviction_propagation_ratio',
    'reputation_decay_rate', 'max_conviction_share_per_member',
    'max_reputation_gain_per_epoch',
    'juror_reward_rate',
    'abandoned_jury_seat_penalty',
    'min_juror_selection_weight', 'initiative_completion_bonus_rate',
    'jury_acceptance_window_ratio',
    'reviewer_bond_reserve_rate', 'review_fee_rate',
    'reviewer_reward_pool_overflow_burn_ratio', 'min_reviewer_accuracy',
    'staked_decay_rate',
    'sentinel_reward_pool_overflow_burn_ratio',
    'min_sentinel_accuracy', 'min_appeal_rate',
    'curator_reward_pool_overflow_burn_ratio', 'min_curator_accuracy',
    'verifier_reward_pool_overflow_burn_ratio', 'min_verifier_accuracy',
    'role_reward_inflation_share', 'permissionless_min_review_bounty_rate',
    'initiative_bounty_max_budget_ratio',
    'staking_reward_yield_per_epoch', 'staking_pool_mint_share',
    'staking_pool_cap_rate', 'max_completion_bonus_stake_multiple'
]
PRECISION = 18
params = json.loads(sys.argv[1])
for field in DEC_FIELDS:
    if field in params and params[field]:
        raw = str(params[field])
        if '.' in raw:
            params[field] = raw.rstrip('0').rstrip('.')
        else:
            padded = raw.zfill(PRECISION + 1)
            int_part = padded[:len(padded) - PRECISION]
            dec_part = padded[len(padded) - PRECISION:]
            params[field] = (int_part + '.' + dec_part).rstrip('0').rstrip('.')
print(json.dumps(params))
" "$params_json"
}

# Build the full operational params JSON from current chain state, with one
# field override applied. Returns the converted (proposal-ready) JSON.
build_op_params_with_override() {
    local override_field="$1"
    local override_value="$2"

    local raw_params=$($BINARY query rep params --output json)
    local op_params=$(echo "$raw_params" | jq '.params | {
      epoch_blocks, season_duration_epochs, unstaked_decay_rate,
      transfer_tax_rate, max_tip_amount, max_tips_sent_per_epoch,
      max_gift_per_invitee,
      gift_only_to_invitees: (.gift_only_to_invitees // false),
      default_review_period_epochs,
      default_challenge_period_epochs, min_invitation_stake,
      invitation_accountability_epochs, referral_reward_rate,
      invitation_cost_multiplier, min_challenge_stake,
      challenger_reward_rate, jury_size, jury_super_majority,
      min_juror_reputation, simple_complexity_budget,
      standard_complexity_budget, complex_complexity_budget,
      expert_complexity_budget, solo_expert_bonus_rate,
      interim_deadline_epochs,
      project_completion_bonus_rate, member_stake_revenue_share,
      tag_stake_revenue_share, min_stake_duration_seconds,
      allow_self_member_stake: (.allow_self_member_stake // false),
      challenge_response_deadline_epochs, max_transfer_received_per_epoch,
      max_transfer_received_per_season, content_conviction_half_life_epochs,
      max_content_stake_per_member, max_total_content_stake_per_member, max_author_bond_per_content,
      author_bond_slash_on_moderation: (.author_bond_slash_on_moderation // false),
      content_challenge_reward_share, conviction_propagation_ratio,
      reputation_decay_rate, max_conviction_share_per_member,
      max_reputation_gain_per_epoch,
      max_tags_per_initiative, max_staking_rewards_per_season,
      staking_reward_yield_per_epoch, staking_pool_mint_share,
      staking_pool_cap_base, staking_pool_cap_rate,
      staked_decay_rate, new_member_decay_grace_epochs,
      max_treasury_balance,
      treasury_funds_interims: (.treasury_funds_interims // false),
      treasury_funds_retro_pgf: (.treasury_funds_retro_pgf // false),
      max_initiative_stake_per_member, min_stake_amount,
      max_initiative_rewards_per_season,
      max_interim_rewards_per_season,
      large_project_budget_threshold, project_creation_fee,
      initiative_creation_fee_apprentice, initiative_creation_fee_standard,
      tag_creation_fee, max_sentinel_reward_pool,
      sentinel_reward_pool_overflow_burn_ratio, sentinel_reward_epoch_blocks,
      min_sentinel_accuracy, min_appeals_for_accuracy,
      min_epoch_activity_for_reward, min_appeal_rate,
      sentinel_accuracy_window_epochs,
      max_active_initiatives_per_member, max_active_interims_per_member,
      max_dream_mint_per_epoch,
      max_project_requested_budget, max_project_requested_spark,
      proposed_project_expiry_blocks,
      juror_reward_rate,
      abandoned_jury_seat_penalty,
      min_juror_reward,
      min_juror_selection_weight,
      min_jury_seatings_for_weighting,
      initiative_completion_bonus_rate,
      max_completion_bonus_stake_multiple,
      jury_acceptance_window_ratio,
      max_jury_redraws,
      reviewer_bond_reserve_rate,
      review_fee_rate,
      max_review_rounds,
      min_reviewer_bond,
      reviewer_demotion_threshold,
      min_reviewer_trust_level,
      min_reviewer_rep_tier,
      min_reviewer_age_blocks,
      reviewer_demotion_cooldown,
      reviewer_unbond_cooldown,
      max_reviewer_reward_pool,
      reviewer_reward_pool_overflow_burn_ratio,
      reviewer_reward_epoch_blocks,
      min_reviewer_accuracy,
      reviewer_accuracy_window_epochs,
      role_reward_inflation_share,
      max_curator_reward_pool,
      curator_reward_pool_overflow_burn_ratio,
      curator_reward_epoch_blocks,
      min_curator_accuracy,
      curator_accuracy_window_epochs,
      max_verifier_reward_pool,
      verifier_reward_pool_overflow_burn_ratio,
      verifier_reward_epoch_blocks,
      min_verifier_accuracy,
      verifier_accuracy_window_epochs,
      min_epoch_verifications,
      verifier_dream_reward,
      max_verifier_dream_mint_per_epoch,
      review_required_above_budget,
      review_bounty_reclaim_delay,
      permissionless_min_review_bounty_rate,
      initiative_bounty_max_budget_ratio,
      max_initiative_bounty_per_funder_epoch,
      min_initiative_bounty_contribution,
      max_initiative_bounty_contributions,
      initiative_bounty_reclaim_delay,
      min_initiative_sponsorship
    }')

    # Apply the override. int64 fields are JSON numbers in the query output;
    # string-typed Int fields (e.g. max_project_requested_budget) come back as
    # quoted strings to preserve precision. Preserve whichever type the
    # existing field uses so the proposal JSON round-trips cleanly.
    op_params=$(echo "$op_params" | jq --arg f "$override_field" --arg v "$override_value" '
      .[$f] = (if (.[$f] | type) == "number" then ($v | tonumber) else $v end)
    ')

    convert_op_params_for_proposal "$op_params"
}

# Submit + vote + execute a one-field operational params update.
update_operational_param() {
    local field="$1"
    local value="$2"
    local label="$3"

    local op_params=$(build_op_params_with_override "$field" "$value")
    local proposal_file="$PROPOSAL_DIR/proj_lifecycle_${field}.json"

    jq -n \
      --arg policy "$COMMITTEE_POLICY" \
      --argjson op_params "$op_params" \
    '{
      policy_address: $policy,
      metadata: ($ARGS.positional[0]),
      messages: [{
        "@type": "/sparkdream.rep.v1.MsgUpdateOperationalParams",
        authority: $policy,
        operational_params: $op_params
      }]
    }' --args "$label" > "$proposal_file"

    local submit_res=$($BINARY tx commons submit-proposal "$proposal_file" \
        --from alice -y --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000000${BOND_DENOM} --output json)
    local tx_hash=$(echo "$submit_res" | jq -r '.txhash')
    local prop_id=$(get_group_proposal_id "$tx_hash")
    if [ -z "$prop_id" ] || [ "$prop_id" == "null" ]; then
        echo "  ERROR: could not submit op-params proposal ($label)"
        return 1
    fi
    if ! vote_and_execute "$prop_id"; then
        echo "  ERROR: op-params proposal $prop_id failed to execute ($label)"
        return 1
    fi
    return 0
}

# ========================================================================
# TEST 1 — requested_budget over the cap is rejected
# ========================================================================
# Single-shot rejection at message-server time. The error string includes
# both ErrRequestedBudgetExceedsCap's registered text and the requested-vs-cap
# values, so we grep on the stable substring.
echo "--- TEST 1: requested_budget over cap is rejected ---"

OVER_BUDGET=$(echo "$BUDGET_CAP + 1" | bc)
TX_RES=$($BINARY tx rep propose-project \
    "lifecycle-over-budget" "Over the budget cap" "infrastructure" \
    "Technical Council" "$OVER_BUDGET" "0" \
    --from alice --chain-id $CHAIN_ID --keyring-backend test \
    --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW" | grep -qi "requested project budget exceeds"; then
        echo "  Correctly rejected: $RAW"
        record_result "TEST 1: budget over cap rejected" "PASS"
    else
        echo "  Rejected but with unexpected error: $RAW"
        record_result "TEST 1: budget over cap rejected" "FAIL"
    fi
else
    echo "  Expected rejection but tx succeeded"
    record_result "TEST 1: budget over cap rejected" "FAIL"
fi

# ========================================================================
# TEST 2 — requested_spark over the cap is rejected
# ========================================================================
echo "--- TEST 2: requested_spark over cap is rejected ---"

OVER_SPARK=$(echo "$SPARK_CAP + 1" | bc)
TX_RES=$($BINARY tx rep propose-project \
    "lifecycle-over-spark" "Over the SPARK cap" "infrastructure" \
    "Technical Council" "0" "$OVER_SPARK" \
    --from alice --chain-id $CHAIN_ID --keyring-backend test \
    --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
    RAW=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    if echo "$RAW" | grep -qi "requested project SPARK exceeds"; then
        echo "  Correctly rejected: $RAW"
        record_result "TEST 2: spark over cap rejected" "PASS"
    else
        echo "  Rejected but with unexpected error: $RAW"
        record_result "TEST 2: spark over cap rejected" "FAIL"
    fi
else
    echo "  Expected rejection but tx succeeded"
    record_result "TEST 2: spark over cap rejected" "FAIL"
fi

# ========================================================================
# TEST 3 — exactly at the cap is accepted (boundary, GT not GTE)
# ========================================================================
# A request equal to the cap must pass — this is the same convention the
# existing large_project_budget_threshold uses, and our new tests pin it.
# The project is left in PROPOSED state; nothing else relies on it.
echo "--- TEST 3: budget exactly at cap is accepted ---"

TX_RES=$($BINARY tx rep propose-project \
    "lifecycle-at-cap" "Budget exactly at cap" "infrastructure" \
    "Technical Council" "$BUDGET_CAP" "0" \
    --from alice --chain-id $CHAIN_ID --keyring-backend test \
    --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)

if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
    echo "  Accepted at budget=$BUDGET_CAP (cap)"
    record_result "TEST 3: at-cap accepted" "PASS"
else
    RAW=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
    echo "  Expected acceptance but tx failed: $RAW"
    record_result "TEST 3: at-cap accepted" "FAIL"
fi

# ========================================================================
# TEST 4 — TTL: stale PROPOSED projects are auto-expired by EndBlocker
# ========================================================================
# The default expiry (200,000 blocks ≈ 11.5 days) is way longer than any e2e
# run, so we lower it via an op-params proposal, then propose a fresh project
# and let the EndBlocker sweep transition it to PROJECT_STATUS_EXPIRED. We
# restore the original value at the end so subsequent tests / reruns are not
# affected.
echo "--- TEST 4: PROPOSED project auto-expires via EndBlocker ---"

# 4a. Lower expiry to 5 blocks (~25-30s at 5s block time, plenty for one
# sweep but still well below any other test's propose→approve window).
echo "  Lowering proposed_project_expiry_blocks to 5..."
if ! update_operational_param "proposed_project_expiry_blocks" "5" "TTL test: lower expiry"; then
    record_result "TEST 4: TTL expiry" "FAIL"
else
    # 4b. Propose a project that no one will approve.
    TX_RES=$($BINARY tx rep propose-project \
        "lifecycle-ttl-target" "Will be expired by EndBlocker" "infrastructure" \
        "Technical Council" "100000000" "0" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
        echo "  Failed to propose TTL target project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        record_result "TEST 4: TTL expiry" "FAIL"
    else
        TTL_PID=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="project_proposed") | .attributes[] | select(.key=="project_id") | .value' | tr -d '"')
        echo "  Proposed TTL target project #$TTL_PID"

        # 4c. Sleep through the expiry window. 5 blocks at ~5s/block ≈ 25s;
        # add headroom for block-time jitter and the EndBlocker landing on
        # the right boundary.
        echo "  Sleeping 35s to let the EndBlocker sweep run..."
        sleep 35

        # 4d. Status must now be EXPIRED. Read via get-project; expiry must
        # be cleared (we set it to 0 on transition).
        PROJ_JSON=$($BINARY query rep get-project "$TTL_PID" --output json 2>/dev/null)
        FINAL_STATUS=$(echo "$PROJ_JSON" | jq -r '.project.status // empty')
        FINAL_EXPIRY=$(echo "$PROJ_JSON" | jq -r '.project.expiry_block_height // "0"')

        echo "  Project #$TTL_PID status: $FINAL_STATUS (expiry_block_height=$FINAL_EXPIRY)"
        if [ "$FINAL_STATUS" == "PROJECT_STATUS_EXPIRED" ] && [ "$FINAL_EXPIRY" == "0" ]; then
            record_result "TEST 4: TTL expiry" "PASS"
        else
            echo "  Expected PROJECT_STATUS_EXPIRED and expiry_block_height=0"
            record_result "TEST 4: TTL expiry" "FAIL"
        fi
    fi

    # 4e. Restore the original expiry so subsequent tests / reruns aren't
    # affected. Best-effort: a failure here is logged but not propagated.
    echo "  Restoring proposed_project_expiry_blocks to $INITIAL_EXPIRY..."
    if ! update_operational_param "proposed_project_expiry_blocks" "$INITIAL_EXPIRY" "TTL test: restore expiry"; then
        echo "  WARNING: failed to restore proposed_project_expiry_blocks; subsequent runs may see a short expiry"
    fi
fi

# ========================================================================
# TEST 5 — cancel authorization: a non-creator, non-ops member is rejected
# ========================================================================
# MsgCancelProject is gated to the project council's / Operations Committee's
# policy (or gov), plus the creator's own withdrawal of a PROPOSED project. A
# plain member (challenger) is neither, so their cancel attempt must be
# rejected and the project must stay non-terminal.
echo "--- TEST 5: non-creator, non-ops cancel is rejected ---"

# Propose a fresh project as alice (left PROPOSED; PROPOSED is cancellable).
TX_RES=$($BINARY tx rep propose-project \
    "lifecycle-cancel-target" "Cancel authorization target" "infrastructure" \
    "Technical Council" "100000000" "0" \
    --from alice --chain-id $CHAIN_ID --keyring-backend test \
    --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)

if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
    echo "  Failed to propose cancel-target project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    record_result "TEST 5: unauthorized cancel rejected" "FAIL"
    record_result "TEST 6: creator cancel succeeds" "FAIL"
else
    CANCEL_PID=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="project_proposed") | .attributes[] | select(.key=="project_id") | .value' | tr -d '"')
    echo "  Proposed cancel-target project #$CANCEL_PID"

    # 5a. challenger (plain member) attempts to cancel — must be rejected.
    TX_RES=$($BINARY tx rep cancel-project \
        "$CANCEL_PID" "unauthorized attempt" \
        --from challenger --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)

    if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
        RAW=$(echo "$TX_RESULT" | jq -r '.raw_log // ""')
        if echo "$RAW" | grep -qi "only the project creator"; then
            echo "  Correctly rejected: $RAW"
            record_result "TEST 5: unauthorized cancel rejected" "PASS"
        else
            echo "  Rejected but with unexpected error: $RAW"
            record_result "TEST 5: unauthorized cancel rejected" "FAIL"
        fi
    else
        echo "  Expected rejection but cancel succeeded"
        record_result "TEST 5: unauthorized cancel rejected" "FAIL"
    fi

    # 5b. The project must be untouched by the rejected cancel.
    MID_STATUS=$($BINARY query rep get-project "$CANCEL_PID" --output json 2>/dev/null | jq -r '.project.status // empty')
    echo "  Project #$CANCEL_PID status after rejected cancel: $MID_STATUS"
    if [ "$MID_STATUS" == "PROJECT_STATUS_CANCELLED" ]; then
        echo "  ERROR: project was cancelled by an unauthorized caller"
    fi

    # ====================================================================
    # TEST 6 — cancel authorization: the project creator can cancel
    # ====================================================================
    echo "--- TEST 6: project creator can cancel ---"
    TX_RES=$($BINARY tx rep cancel-project \
        "$CANCEL_PID" "creator retires the project" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)

    if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
        FINAL_STATUS=$($BINARY query rep get-project "$CANCEL_PID" --output json 2>/dev/null | jq -r '.project.status // empty')
        echo "  Project #$CANCEL_PID status after creator cancel: $FINAL_STATUS"
        if [ "$FINAL_STATUS" == "PROJECT_STATUS_CANCELLED" ]; then
            record_result "TEST 6: creator cancel succeeds" "PASS"
        else
            echo "  Expected PROJECT_STATUS_CANCELLED, got $FINAL_STATUS"
            record_result "TEST 6: creator cancel succeeds" "FAIL"
        fi
    else
        echo "  Expected success but cancel failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        record_result "TEST 6: creator cancel succeeds" "FAIL"
    fi
fi

# ========================================================================
# TEST 7 — cancel cascade: OPEN and in-flight initiatives are both retired
# ========================================================================
# Cancelling a project cascade-terminates every non-terminal initiative under
# it (OPEN and in-flight alike) and returns their reserved budget. We need an
# ACTIVE project for that, so this test proposes a small (under-threshold)
# project, has alice approve it directly, adds one OPEN and one self-assigned
# (in-flight) initiative, then cancels the project and checks both landed in
# CANCELLED with allocation fully returned.
echo "--- TEST 7: project cancel cascades to OPEN and in-flight initiatives ---"

CASCADE_OK=1

# 7a. Propose a small budget-backed project (5,000 DREAM).
TX_RES=$($BINARY tx rep propose-project \
    "lifecycle-cascade" "Cancel cascade target" "infrastructure" \
    "Technical Council" "5000000000" "0" \
    --from alice --chain-id $CHAIN_ID --keyring-backend test \
    --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
    echo "  Failed to propose cascade project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    CASCADE_OK=0
fi
CASCADE_PID=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="project_proposed") | .attributes[] | select(.key=="project_id") | .value' | tr -d '"')

# 7b. Approve it through the Technical Operations Committee.
if [ "$CASCADE_OK" == "1" ]; then
    # alice created it, so a committee proposal approves it (REP-E-105).
    if ! ops_approve_project_budget "$CASCADE_PID" "5000000000" "0"; then
        echo "  Failed to approve cascade project: $OPS_COMMITTEE_ERROR"
        CASCADE_OK=0
    fi
fi

# 7c. Create one OPEN apprentice initiative (budget 50 DREAM) under it.
CASCADE_INIT=""
if [ "$CASCADE_OK" == "1" ]; then
    TX_RES=$($BINARY tx rep create-initiative \
        "$CASCADE_PID" "Cascade initiative" "Will be cancelled with the project" \
        "0" "1" "50000000" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
        echo "  Failed to create cascade initiative: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        CASCADE_OK=0
    else
        CASCADE_INIT=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="initiative_created") | .attributes[] | select(.key=="initiative_id") | .value' | tr -d '"')
        echo "  Created OPEN initiative #$CASCADE_INIT under project #$CASCADE_PID"
    fi
fi

# 7d. Create a second apprentice initiative and self-assign it to alice so it
# is in-flight (ASSIGNED, not OPEN) at cancel time. Apprentice tier has no
# reputation floor, so alice qualifies.
CASCADE_INIT2=""
if [ "$CASCADE_OK" == "1" ]; then
    TX_RES=$($BINARY tx rep create-initiative \
        "$CASCADE_PID" "Cascade in-flight" "Assigned, then cancelled with the project" \
        "0" "1" "50000000" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
        echo "  Failed to create second initiative: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        CASCADE_OK=0
    else
        CASCADE_INIT2=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="initiative_created") | .attributes[] | select(.key=="initiative_id") | .value' | tr -d '"')
        ALICE_ADDR=$($BINARY keys show alice -a --keyring-backend test)
        TX_RES=$($BINARY tx rep assign-initiative \
            "$CASCADE_INIT2" "$ALICE_ADDR" \
            --from alice --chain-id $CHAIN_ID --keyring-backend test \
            --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
        if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
            echo "  Failed to self-assign second initiative: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
            CASCADE_OK=0
        else
            IN_FLIGHT_STATUS=$($BINARY query rep get-initiative "$CASCADE_INIT2" --output json 2>/dev/null | jq -r '.initiative.status // ""')
            echo "  Created + self-assigned in-flight initiative #$CASCADE_INIT2 (status $IN_FLIGHT_STATUS)"
        fi
    fi
fi

# 7e. Both initiatives now reserve budget on the project (2 x 50000000).
if [ "$CASCADE_OK" == "1" ]; then
    ALLOC_BEFORE=$($BINARY query rep get-project "$CASCADE_PID" --output json 2>/dev/null | jq -r '.project.allocated_budget // "0"')
    echo "  Allocated budget before cancel: $ALLOC_BEFORE"

    # 7f. Cancel the project and verify the cascade over both initiatives.
    # An approved budget-backed project: the creator alone may not cancel it.
    if ! ops_cancel_project "$CASCADE_PID" "retire with cascade"; then
        echo "  Cancel failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        CASCADE_OK=0
    fi
fi

if [ "$CASCADE_OK" == "1" ]; then
    INIT_STATUS=$($BINARY query rep get-initiative "$CASCADE_INIT" --output json 2>/dev/null | jq -r '.initiative.status // "INITIATIVE_STATUS_OPEN"')
    INIT2_STATUS=$($BINARY query rep get-initiative "$CASCADE_INIT2" --output json 2>/dev/null | jq -r '.initiative.status // "INITIATIVE_STATUS_OPEN"')
    ALLOC_AFTER=$($BINARY query rep get-project "$CASCADE_PID" --output json 2>/dev/null | jq -r '.project.allocated_budget // "0"')
    echo "  OPEN initiative #$CASCADE_INIT status after cancel:      $INIT_STATUS"
    echo "  In-flight initiative #$CASCADE_INIT2 status after cancel: $INIT2_STATUS"
    echo "  Allocated budget after cancel: $ALLOC_AFTER"

    if [ "$INIT_STATUS" == "INITIATIVE_STATUS_CLOSED" ] && \
       [ "$INIT2_STATUS" == "INITIATIVE_STATUS_CLOSED" ] && \
       [ "$ALLOC_AFTER" == "0" ]; then
        record_result "TEST 7: cancel cascades to OPEN + in-flight initiatives" "PASS"
    else
        echo "  Expected both initiatives CLOSED and allocated_budget 0"
        record_result "TEST 7: cancel cascades to OPEN + in-flight initiatives" "FAIL"
    fi
else
    record_result "TEST 7: cancel cascades to OPEN + in-flight initiatives" "FAIL"
fi

# ========================================================================
# TEST 8 — cancel voids an active challenge and refunds the challenger
# ========================================================================
# A CHALLENGED initiative under a cancelled project must not leave the dispute
# dangling: the cascade voids the challenge (CHALLENGE_STATUS_VOIDED) and
# refunds the challenger's staked DREAM in full. Flow: alice proposes+approves
# a project, creates an apprentice initiative, assigns it to expert, expert
# submits work, challenger challenges it, alice cancels the project.
echo "--- TEST 8: project cancel voids active challenge, refunds stake ---"

T8_OK=1
EXPERT_ADDR=$($BINARY keys show expert -a --keyring-backend test 2>/dev/null)
CHALLENGER_ADDR=$($BINARY keys show challenger -a --keyring-backend test 2>/dev/null)
if [ -z "$EXPERT_ADDR" ] || [ -z "$CHALLENGER_ADDR" ]; then
    echo "  [WARN] expert/challenger keys not found (setup_test_accounts.sh not run?); skipping"
    T8_OK=0
    record_result "TEST 8: cancel voids challenge + refunds" "FAIL"
fi

# Read the min challenge stake from live params instead of hardcoding.
MIN_CHALLENGE_STAKE=$($BINARY query rep params --output json 2>/dev/null | jq -r '.params.min_challenge_stake // "50000000"')

# 8a. Propose + approve a small project.
VOID_PID=""
if [ "$T8_OK" == "1" ]; then
    TX_RES=$($BINARY tx rep propose-project \
        "lifecycle-void" "Challenge void target" "infrastructure" \
        "Technical Council" "5000000000" "0" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
        VOID_PID=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="project_proposed") | .attributes[] | select(.key=="project_id") | .value' | tr -d '"')
        # alice created it, so a committee proposal approves it (REP-E-105).
        if ! ops_approve_project_budget "$VOID_PID" "5000000000" "0"; then
            echo "  Failed to approve void-target project: $OPS_COMMITTEE_ERROR"
            T8_OK=0
        fi
    else
        echo "  Failed to propose void-target project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        T8_OK=0
    fi
fi

# 8b. Create an apprentice initiative, assign to expert, expert submits work.
VOID_INIT=""
if [ "$T8_OK" == "1" ]; then
    TX_RES=$($BINARY tx rep create-initiative \
        "$VOID_PID" "Void-challenge initiative" "Will be challenged, then voided" \
        "0" "1" "50000000" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
        VOID_INIT=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="initiative_created") | .attributes[] | select(.key=="initiative_id") | .value' | tr -d '"')
        TX_RES=$($BINARY tx rep assign-initiative \
            "$VOID_INIT" "$EXPERT_ADDR" \
            --from alice --chain-id $CHAIN_ID --keyring-backend test \
            --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
        accept_initiative_offer "$VOID_INIT" "$EXPERT_ADDR"
        if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
            echo "  Failed to assign initiative to expert: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
            T8_OK=0
        fi
    else
        echo "  Failed to create void-target initiative: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        T8_OK=0
    fi
fi
if [ "$T8_OK" == "1" ]; then
    TX_RES=$($BINARY tx rep submit-initiative-work \
        "$VOID_INIT" "ipfs://deliverable" "done" \
        --from expert --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
        echo "  Failed to submit work: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        T8_OK=0
    fi
fi

# 8c. Challenger stakes a challenge against the submitted work.
VOID_CHALLENGE=""
STAKED_BEFORE="0"
if [ "$T8_OK" == "1" ]; then
    STAKED_BEFORE=$($BINARY query rep get-member "$CHALLENGER_ADDR" -o json 2>/dev/null | jq -r '.member.staked_dream // "0"')
    TX_RES=$($BINARY tx rep create-challenge \
        "$VOID_INIT" "Work does not meet requirements" "$MIN_CHALLENGE_STAKE" \
        --from challenger --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if submit_tx_and_wait "$TX_RES" && check_tx_success "$TX_RESULT"; then
        VOID_CHALLENGE=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="challenge_created") | .attributes[] | select(.key=="challenge_id") | .value' | tr -d '"')
        STAKED_DURING=$($BINARY query rep get-member "$CHALLENGER_ADDR" -o json 2>/dev/null | jq -r '.member.staked_dream // "0"')
        echo "  Challenge #$VOID_CHALLENGE created (staked: $STAKED_BEFORE -> $STAKED_DURING)"
        # The assignee answers at once: an unanswered challenge is auto-upheld
        # after challenge_response_deadline_epochs (one short e2e epoch),
        # sooner than the committee cancel below can execute. A responded
        # challenge sits IN_JURY_REVIEW, which the cancel cascade voids.
        TX_RES=$($BINARY tx rep respond-to-challenge \
            "$VOID_CHALLENGE" "The work meets the requirements" \
            --from expert --chain-id $CHAIN_ID --keyring-backend test \
            --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
        if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
            echo "  Assignee response failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
            T8_OK=0
        fi
    else
        echo "  Failed to create challenge: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        T8_OK=0
    fi
fi

# 8d. Cancel the project; assert challenge VOIDED, initiative CANCELLED, and
# the challenger's staked DREAM back at its pre-challenge level.
if [ "$T8_OK" == "1" ]; then
    # An approved budget-backed project: the creator alone may not cancel it.
    if ! ops_cancel_project "$VOID_PID" "retire with active challenge"; then
        echo "  Cancel failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        T8_OK=0
    fi
fi

if [ "$T8_OK" == "1" ]; then
    VOID_INIT_STATUS=$($BINARY query rep get-initiative "$VOID_INIT" -o json 2>/dev/null | jq -r '.initiative.status // "INITIATIVE_STATUS_OPEN"')
    VOID_CH_STATUS=$($BINARY query rep get-challenge "$VOID_CHALLENGE" -o json 2>/dev/null | jq -r '.challenge.status // "CHALLENGE_STATUS_ACTIVE"')
    STAKED_AFTER=$($BINARY query rep get-member "$CHALLENGER_ADDR" -o json 2>/dev/null | jq -r '.member.staked_dream // "0"')
    echo "  Initiative #$VOID_INIT status: $VOID_INIT_STATUS"
    echo "  Challenge #$VOID_CHALLENGE status:  $VOID_CH_STATUS"
    echo "  Challenger staked: before=$STAKED_BEFORE after=$STAKED_AFTER"

    # The refund is asserted as a proportion of what was locked, not as exact
    # restoration of the pre-challenge figure. staked_dream also carries the
    # challenger's other reward-bearing stakes, and those decay at
    # staked_decay_rate every epoch that elapses between these two snapshots —
    # so "after == before" fails for a reason that has nothing to do with the
    # refund. Requiring >=90% of the locked stake back distinguishes a refund
    # that happened from one that did not, while tolerating any plausible
    # number of decay epochs (0.025%/epoch cannot erode 10% of the stake).
    LOCKED=$((STAKED_DURING - STAKED_BEFORE))
    RETURNED=$((STAKED_DURING - STAKED_AFTER))
    REFUND_OK=false
    if [ "$LOCKED" -gt 0 ] && [ "$RETURNED" -ge $((LOCKED * 9 / 10)) ]; then
        REFUND_OK=true
    fi
    echo "  Challenge stake locked=$LOCKED returned=$RETURNED (>=90% required)"

    if [ "$VOID_INIT_STATUS" == "INITIATIVE_STATUS_CLOSED" ] && \
       [ "$VOID_CH_STATUS" == "CHALLENGE_STATUS_VOIDED" ] && \
       [ "$REFUND_OK" == true ]; then
        record_result "TEST 8: cancel voids challenge + refunds" "PASS"
    else
        echo "  Expected CLOSED initiative, VOIDED challenge, challenge stake refunded"
        record_result "TEST 8: cancel voids challenge + refunds" "FAIL"
    fi
elif [ -n "$EXPERT_ADDR" ] && [ -n "$CHALLENGER_ADDR" ]; then
    record_result "TEST 8: cancel voids challenge + refunds" "FAIL"
fi

# ========================================================================
# TEST 9 - cancel releases the project's own stakes
# ========================================================================
# Cancelling is a retirement, not a confiscation. A terminal project's stakes
# cannot earn (stakeAccruing is false off ACTIVE) and cannot signal, so leaving
# their principal locked only diluted the seasonal divisor for everyone still
# backing live work, until each staker happened to unstake by hand.
# releaseProjectStakes now returns the principal on the transition: the staker's
# staked_dream drops and the stake record is gone.
echo "--- TEST 9: project cancel releases project stakes ---"

STAKE_OK=1
STAKER_ADDR=$($BINARY keys show alice -a --keyring-backend test 2>/dev/null)

# 9a. A small budget-backed project.
TX_RES=$($BINARY tx rep propose-project \
    "lifecycle-stake-release" "Stake release target" "infrastructure" \
    "Technical Council" "5000000000" "0" \
    --from alice --chain-id $CHAIN_ID --keyring-backend test \
    --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
    echo "  Failed to propose stake-release project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    STAKE_OK=0
fi
STAKE_PID=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="project_proposed") | .attributes[] | select(.key=="project_id") | .value' | tr -d '"')

if [ "$STAKE_OK" == "1" ]; then
    # alice created it, so a committee proposal approves it (REP-E-105).
    if ! ops_approve_project_budget "$STAKE_PID" "5000000000" "0"; then
        echo "  Failed to approve stake-release project: $OPS_COMMITTEE_ERROR"
        STAKE_OK=0
    fi
fi

# 9b. Stake conviction on the ACTIVE project.
STAKE_AMOUNT=100000000
if [ "$STAKE_OK" == "1" ]; then
    STAKED_BEFORE=$($BINARY query rep get-member "$STAKER_ADDR" --output json 2>/dev/null | jq -r '.member.staked_dream // "0"')
    # AutoCLI binds the positional enum by its kebab-case short form; the full
    # constant name (STAKE_TARGET_PROJECT) fails client-side before broadcast,
    # same as the --decision flag on complete-interim.
    TX_RES=$($BINARY tx rep stake \
        "stake-target-project" "$STAKE_PID" "$STAKE_AMOUNT" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
        echo "  Failed to stake on project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        STAKE_OK=0
    fi
fi

if [ "$STAKE_OK" == "1" ]; then
    STAKED_STAKED=$($BINARY query rep get-member "$STAKER_ADDR" --output json 2>/dev/null | jq -r '.member.staked_dream // "0"')
    echo "  staked_dream before stake: $STAKED_BEFORE, after stake: $STAKED_STAKED"
    if [ "$STAKED_STAKED" == "$STAKED_BEFORE" ]; then
        echo "  Expected staked_dream to rise after staking"
        STAKE_OK=0
    fi
fi

# 9c. Cancel, and the principal must come back on the transition.
if [ "$STAKE_OK" == "1" ]; then
    # An approved budget-backed project: the creator alone may not cancel it.
    if ! ops_cancel_project "$STAKE_PID" "retire with stakes"; then
        echo "  Cancel failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        STAKE_OK=0
    fi
fi

if [ "$STAKE_OK" == "1" ]; then
    RELEASED=$(echo "$TX_RESULT" | jq -r '[.events[] | select(.type=="project_stake_released")] | length')
    STAKED_AFTER=$($BINARY query rep get-member "$STAKER_ADDR" --output json 2>/dev/null | jq -r '.member.staked_dream // "0"')
    PROJ_STATUS=$($BINARY query rep get-project "$STAKE_PID" --output json 2>/dev/null | jq -r '.project.status // ""')
    # Assert on the DROP, not on a return to the exact pre-stake figure. DREAM
    # decays lazily, so any staked balance the account already carried shrinks a
    # little between the two reads -- alice ran ~2,400 micro-DREAM below her own
    # baseline in a full-suite run, where earlier suites had left her with 9.6M
    # already staked. Standalone the baseline is 0, decays to 0, and the exact
    # comparison happens to hold, which is exactly the kind of assertion that
    # passes alone and fails in the suite. The release itself is what matters:
    # the drop must account for essentially the whole principal.
    RELEASED_DROP=$((STAKED_STAKED - STAKED_AFTER))
    MIN_DROP=$((STAKE_AMOUNT * 99 / 100))
    echo "  project_stake_released events: $RELEASED"
    echo "  staked_dream after cancel: $STAKED_AFTER (was $STAKED_STAKED)"
    echo "  released: $RELEASED_DROP of $STAKE_AMOUNT staked (>= $MIN_DROP required, decay-tolerant)"
    echo "  project status: $PROJ_STATUS"

    if [ "$PROJ_STATUS" == "PROJECT_STATUS_CANCELLED" ] && \
       [ "$RELEASED" -ge 1 ] && \
       [ "$RELEASED_DROP" -ge "$MIN_DROP" ]; then
        record_result "TEST 9: cancel releases project stakes" "PASS"
    else
        echo "  Expected CANCELLED project, a project_stake_released event, and a staked_dream drop >= $MIN_DROP (got $RELEASED_DROP)"
        record_result "TEST 9: cancel releases project stakes" "FAIL"
    fi
else
    record_result "TEST 9: cancel releases project stakes" "FAIL"
fi

# ========================================================================
# TEST 10 - MsgCompleteProject: committee policy only, releases stakes
# ========================================================================
# Completion mints the staker bonus and settles every project stake, so a
# single Operations Committee member is refused; the committee completes the
# project through an executed proposal. The project carries no initiatives,
# so the open-work precondition is met.
echo "--- TEST 10: complete-project (committee policy only) ---"

COMPLETE_OK=1
TX_RES=$($BINARY tx rep propose-project \
    "lifecycle-complete" "Completion target" "infrastructure" \
    "Commons Council" "5000000000" "0" \
    --from alice --chain-id $CHAIN_ID --keyring-backend test \
    --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
    echo "  Failed to propose completion project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    COMPLETE_OK=0
fi
COMPLETE_PID=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="project_proposed") | .attributes[] | select(.key=="project_id") | .value' | tr -d '"')

if [ "$COMPLETE_OK" == "1" ]; then
    # alice created it, so a committee proposal approves it (REP-E-105).
    if ! ops_approve_project_budget "$COMPLETE_PID" "5000000000" "0" "Commons Operations Committee"; then
        echo "  Failed to approve completion project: $OPS_COMMITTEE_ERROR"
        COMPLETE_OK=0
    fi
fi

if [ "$COMPLETE_OK" == "1" ]; then
    TX_RES=$($BINARY tx rep stake \
        "stake-target-project" "$COMPLETE_PID" "$STAKE_AMOUNT" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if ! submit_tx_and_wait "$TX_RES" || ! check_tx_success "$TX_RESULT"; then
        echo "  Failed to stake on completion project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        COMPLETE_OK=0
    fi
fi

# 10a. alice alone (a committee member, not the policy) is refused.
if [ "$COMPLETE_OK" == "1" ]; then
    TX_RES=$($BINARY tx rep complete-project "$COMPLETE_PID" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    if submit_tx_and_wait "$TX_RES" && check_tx_failure "$TX_RESULT"; then
        echo "  Single-member completion refused: $(echo "$TX_RESULT" | jq -r '.raw_log // ""' | head -c 200)"
    else
        echo "  Expected a single committee member's complete-project to fail"
        COMPLETE_OK=0
    fi
fi

# 10b. The committee completes it through a proposal.
if [ "$COMPLETE_OK" == "1" ]; then
    STAKED_PRE=$($BINARY query rep get-member "$STAKER_ADDR" --output json 2>/dev/null | jq -r '.member.staked_dream // "0"')
    if ops_committee_exec "$(jq -nc --arg id "$COMPLETE_PID" '{"@type":"/sparkdream.rep.v1.MsgCompleteProject",project_id:$id}')" creator; then
        PROJ_STATUS=$($BINARY query rep get-project "$COMPLETE_PID" --output json 2>/dev/null | jq -r '.project.status // ""')
        STAKED_POST=$($BINARY query rep get-member "$STAKER_ADDR" --output json 2>/dev/null | jq -r '.member.staked_dream // "0"')
        RELEASED_DROP=$((STAKED_PRE - STAKED_POST))
        MIN_DROP=$((STAKE_AMOUNT * 99 / 100))
        echo "  project status: $PROJ_STATUS; released $RELEASED_DROP of $STAKE_AMOUNT staked"
        if [ "$PROJ_STATUS" != "PROJECT_STATUS_COMPLETED" ] || [ "$RELEASED_DROP" -lt "$MIN_DROP" ]; then
            COMPLETE_OK=0
        fi
    else
        echo "  Committee completion failed: $OPS_COMMITTEE_ERROR"
        COMPLETE_OK=0
    fi
fi

if [ "$COMPLETE_OK" == "1" ]; then
    record_result "TEST 10: complete-project via committee policy" "PASS"
else
    record_result "TEST 10: complete-project via committee policy" "FAIL"
fi

# ========================================================================
# TEST 11/12 — proposal input checks, and amending a PROPOSED project
# ========================================================================
# A proposal names a council (commons, technical, ecosystem; the full group
# name is accepted and stored in the short form) and a category from
# params.project_categories. Both are refused when unknown, before the fee
# is burned. The creator of a PROPOSED project re-points it at another
# council or changes its category with amend-project.
echo "--- TEST 11: unknown council and unknown category are rejected ---"

propose_as_alice() {
    TX_RES=$($BINARY tx rep propose-project "$1" "input check" "$2" "$3" "100000000" "0" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    submit_tx_and_wait "$TX_RES"
}
amend_as() {
    local who=$1 pid=$2; shift 2
    TX_RES=$($BINARY tx rep amend-project "$pid" "$@" \
        --from "$who" --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    submit_tx_and_wait "$TX_RES"
}
rejected_with() {
    # CheckTx refusals come back without a txhash, DeliverTx ones through
    # the tx query; either way TX_RESULT holds the log.
    echo "$TX_RESULT" | jq -r '.raw_log // ""' | grep -qi "$1"
}

INPUT_OK=1
propose_as_alice "lifecycle-bad-council" "infrastructure" "Zenith Council"
if check_tx_success "$TX_RESULT" || ! rejected_with "council must be"; then
    echo "  unknown council was not refused: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"; INPUT_OK=0
fi
propose_as_alice "lifecycle-bad-category" "zenith" "technical"
if check_tx_success "$TX_RESULT" || ! rejected_with "project category"; then
    echo "  unknown category was not refused: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"; INPUT_OK=0
fi
[ "$INPUT_OK" == "1" ] && record_result "TEST 11: unknown council / category rejected" "PASS" \
    || record_result "TEST 11: unknown council / category rejected" "FAIL"

echo "--- TEST 12: creator amends a PROPOSED project ---"
AMEND_OK=1
# Sent to the wrong council, under its full name.
if propose_as_alice "lifecycle-amend-target" "infrastructure" "Ecosystem Council" && check_tx_success "$TX_RESULT"; then
    AMEND_PID=$(echo "$TX_RESULT" | jq -r '.events[] | select(.type=="project_proposed") | .attributes[] | select(.key=="project_id") | .value' | tr -d '"')
    P=$($BINARY query rep get-project "$AMEND_PID" --output json 2>/dev/null)
    OLD_INTERIM=$(echo "$P" | jq -r '.project.approval_interim_id // "0"')
    OLD_EXPIRY=$(echo "$P" | jq -r '.project.expiry_block_height // "0"')
    echo "  Proposed #$AMEND_PID: council=$(echo "$P" | jq -r '.project.council') category=$(echo "$P" | jq -r '.project.category_name') interim=$OLD_INTERIM"
    if [ "$(echo "$P" | jq -r '.project.council')" != "ecosystem" ]; then
        echo "  council was not stored in its short form"; AMEND_OK=0
    fi

    # Not the creator.
    amend_as challenger "$AMEND_PID" --council technical
    if check_tx_success "$TX_RESULT" || ! rejected_with "only the project creator"; then
        echo "  a non-creator amend was not refused"; AMEND_OK=0
    fi
    # Changes nothing.
    amend_as alice "$AMEND_PID" --council ecosystem
    if check_tx_success "$TX_RESULT" || ! rejected_with "changes nothing"; then
        echo "  a no-op amend was not refused"; AMEND_OK=0
    fi

    if amend_as alice "$AMEND_PID" --council "Technical Council" --category research && check_tx_success "$TX_RESULT"; then
        P=$($BINARY query rep get-project "$AMEND_PID" --output json 2>/dev/null)
        NEW_INTERIM=$(echo "$P" | jq -r '.project.approval_interim_id // "0"')
        echo "  Amended #$AMEND_PID: council=$(echo "$P" | jq -r '.project.council') category=$(echo "$P" | jq -r '.project.category_name') interim=$NEW_INTERIM changes=$(echo "$P" | jq -r '.project.council_changes // 0')"
        [ "$(echo "$P" | jq -r '.project.council')" == "technical" ] || { echo "  council not changed"; AMEND_OK=0; }
        [ "$(echo "$P" | jq -r '.project.category_name')" == "research" ] || { echo "  category not changed"; AMEND_OK=0; }
        [ "$(echo "$P" | jq -r '.project.council_changes // 0')" == "1" ] || { echo "  council_changes is not 1"; AMEND_OK=0; }
        # PROPOSED is the zero enum value, which the CLI omits from JSON.
        [ "$(echo "$P" | jq -r '.project.status // "PROJECT_STATUS_PROPOSED"')" == "PROJECT_STATUS_PROPOSED" ] || { echo "  project left PROPOSED"; AMEND_OK=0; }
        [ "$(echo "$P" | jq -r '.project.expiry_block_height // "0"')" == "$OLD_EXPIRY" ] || { echo "  expiry moved"; AMEND_OK=0; }
        # The Technical Operations Committee has members, so its review opens.
        if [ "$NEW_INTERIM" == "0" ] || [ "$NEW_INTERIM" == "$OLD_INTERIM" ]; then
            echo "  no new review interim was opened"; AMEND_OK=0
        else
            COMMITTEE=$($BINARY query rep get-interim "$NEW_INTERIM" --output json 2>/dev/null | jq -r '.interim.committee // ""')
            [ "$COMMITTEE" == "technical_operations" ] || { echo "  new interim committee is '$COMMITTEE'"; AMEND_OK=0; }
        fi
        if [ "$OLD_INTERIM" != "0" ]; then
            OLD_STATUS=$($BINARY query rep get-interim "$OLD_INTERIM" --output json 2>/dev/null | jq -r '.interim.status // ""')
            [ "$OLD_STATUS" == "INTERIM_STATUS_EXPIRED" ] || { echo "  old interim is $OLD_STATUS, expected EXPIRED"; AMEND_OK=0; }
        fi
        BY_COUNCIL=$($BINARY query rep projects-by-council "Technical Council" --output json 2>/dev/null | jq -r --arg id "$AMEND_PID" '[.projects[]? | select(.id==$id)] | length')
        [ "$BY_COUNCIL" == "1" ] || { echo "  projects-by-council \"Technical Council\" does not list the project"; AMEND_OK=0; }
    else
        echo "  amend failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"; AMEND_OK=0
    fi

    # Withdraw it; a cancelled project is no longer amendable.
    TX_RES=$($BINARY tx rep cancel-project "$AMEND_PID" "amend test done" \
        --from alice --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    submit_tx_and_wait "$TX_RES"
    amend_as alice "$AMEND_PID" --category creative
    if check_tx_success "$TX_RESULT" || ! rejected_with "only a PROPOSED project"; then
        echo "  amending a cancelled project was not refused"; AMEND_OK=0
    fi
else
    echo "  Failed to propose amend-target project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    AMEND_OK=0
fi
[ "$AMEND_OK" == "1" ] && record_result "TEST 12: creator amends a PROPOSED project" "PASS" \
    || record_result "TEST 12: creator amends a PROPOSED project" "FAIL"

# ========================================================================
# TEST 13 — project admins, initiative offers, project update
# ========================================================================
# The creator names admins; an invited member has no power until they
# accept. An admin edits the project text and offers its initiatives. An
# offer reserves the OPEN initiative for one member: nobody else can take
# it. An admin holding open work of the project cannot leave the seat. Runs on a permissionless project (ACTIVE at once, no approval needed).
echo "--- TEST 13: project admins and initiative offers ---"
ADMIN_OK=1
tx_as() {
    local who=$1; shift
    TX_RES=$($BINARY tx rep "$@" --from "$who" --chain-id $CHAIN_ID --keyring-backend test \
        --fees 5000${BOND_DENOM} --gas 400000 -y --output json 2>&1)
    submit_tx_and_wait "$TX_RES"
}
admin_fail() { echo "  $1"; ADMIN_OK=0; }
project_ids() { echo "$1" | jq -r --arg id "$2" '[.projects[]? | select(.id==$id)] | length'; }

BOB_ADDR=$($BINARY keys show bob -a --keyring-backend test 2>/dev/null)
EXPERT_ADDR=$($BINARY keys show expert -a --keyring-backend test 2>/dev/null)
CHALLENGER_ADDR=$($BINARY keys show challenger -a --keyring-backend test 2>/dev/null)

if tx_as alice propose-project "lifecycle-admins" "Admin and offer target" "infrastructure" "technical" "0" "0" && check_tx_success "$TX_RESULT"; then
    ADMIN_PID=$(echo "$TX_RESULT" | jq -r '[.events[]?.attributes[]? | select(.key=="project_id") | .value] | last // empty' | tr -d '"')
    echo "  Permissionless project #$ADMIN_PID"

    # 13a. Only the creator names admins; a named member is invited.
    tx_as bob set-project-admins "$ADMIN_PID" "$BOB_ADDR"
    if check_tx_success "$TX_RESULT" || ! rejected_with "only the project creator"; then admin_fail "a non-creator set the admins"; fi
    if tx_as alice set-project-admins "$ADMIN_PID" "$BOB_ADDR" && check_tx_success "$TX_RESULT"; then
        [ "$(project_ids "$($BINARY query rep projects-by-admin "$BOB_ADDR" --invited --output json 2>/dev/null)" "$ADMIN_PID")" == "1" ] \
            || admin_fail "projects-by-admin --invited does not list the invitation"
        [ "$(project_ids "$($BINARY query rep projects-by-admin "$BOB_ADDR" --output json 2>/dev/null)" "$ADMIN_PID")" == "0" ] \
            || admin_fail "an invited member is listed as an admin"
    else
        admin_fail "set-project-admins failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    fi

    # 13b. Invited is not admin: no update yet.
    tx_as bob update-project "$ADMIN_PID" "lifecycle-admins-early" "too early"
    if check_tx_success "$TX_RESULT" || ! rejected_with "creator or one of its admins"; then admin_fail "an invited member updated the project"; fi

    # 13c. Accept, then update the text.
    if tx_as bob accept-project-admin "$ADMIN_PID" && check_tx_success "$TX_RESULT"; then
        [ "$(project_ids "$($BINARY query rep projects-by-admin "$BOB_ADDR" --output json 2>/dev/null)" "$ADMIN_PID")" == "1" ] \
            || admin_fail "projects-by-admin does not list the accepted admin"
    else
        admin_fail "accept-project-admin failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    fi
    if tx_as bob update-project "$ADMIN_PID" "lifecycle-admins-v2" "Edited by an admin" --milestones "draft" --milestones "final" && check_tx_success "$TX_RESULT"; then
        P=$($BINARY query rep get-project "$ADMIN_PID" --output json 2>/dev/null)
        [ "$(echo "$P" | jq -r '.project.name')" == "lifecycle-admins-v2" ] || admin_fail "name was not updated"
        [ "$(echo "$P" | jq -r '.project.milestones | length')" == "2" ] || admin_fail "milestones were not stored"
        [ "$(echo "$P" | jq -r '.project.text_updated_at // "0"')" != "0" ] || admin_fail "text_updated_at was not stamped"
    else
        admin_fail "admin update-project failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    fi

    # 13d. An initiative reserved for one member from creation.
    if tx_as alice create-initiative "$ADMIN_PID" "Offered task" "Reserved for a member" 0 1 "50000000" --offer-to "$CHALLENGER_ADDR" && check_tx_success "$TX_RESULT"; then
        OFFER_INIT=$(echo "$TX_RESULT" | jq -r '[.events[]?.attributes[]? | select(.key=="initiative_id") | .value] | last // empty' | tr -d '"')
        I=$($BINARY query rep get-initiative "$OFFER_INIT" --output json 2>/dev/null)
        [ "$(echo "$I" | jq -r '.initiative.offered_to // ""')" == "$CHALLENGER_ADDR" ] || admin_fail "initiative is not offered to the named member"
        [ "$(echo "$I" | jq -r '.initiative.status // "INITIATIVE_STATUS_OPEN"')" == "INITIATIVE_STATUS_OPEN" ] || admin_fail "an offered initiative is not OPEN"
        OFFERED=$($BINARY query rep initiatives-offered-to "$CHALLENGER_ADDR" --output json 2>/dev/null | jq -r --arg id "$OFFER_INIT" '[.initiatives[]? | select(.id==$id)] | length')
        [ "$OFFERED" == "1" ] || admin_fail "initiatives-offered-to does not list the offer"
        AVAILABLE=$($BINARY query rep available-initiatives --output json 2>/dev/null | jq -r --arg id "$OFFER_INIT" '[.initiatives[]? | select(.id==$id)] | length')
        [ "$AVAILABLE" == "0" ] || admin_fail "a reserved initiative is listed as available"

        # 13e. The admin re-offers it; the first member can no longer take it,
        # and a plain member cannot offer at all.
        tx_as challenger assign-initiative "$OFFER_INIT" "$EXPERT_ADDR"
        if check_tx_success "$TX_RESULT" || ! rejected_with "may assign"; then admin_fail "a plain member offered the initiative"; fi
        if tx_as bob assign-initiative "$OFFER_INIT" "$EXPERT_ADDR" && check_tx_success "$TX_RESULT"; then
            I=$($BINARY query rep get-initiative "$OFFER_INIT" --output json 2>/dev/null)
            [ "$(echo "$I" | jq -r '.initiative.offered_to // ""')" == "$EXPERT_ADDR" ] || admin_fail "the admin's offer did not replace the first"
            [ -z "$(echo "$I" | jq -r '.initiative.assignee // ""')" ] || admin_fail "an offer assigned the initiative"
        else
            admin_fail "admin offer failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        fi
        tx_as challenger assign-initiative "$OFFER_INIT" "$CHALLENGER_ADDR"
        if check_tx_success "$TX_RESULT" || ! rejected_with "offered to"; then admin_fail "a reserved initiative was taken by another member"; fi

        # 13f. The admin closes it.
        if tx_as bob close-initiative "$OFFER_INIT" "admin test done" && check_tx_success "$TX_RESULT"; then :; else
            admin_fail "admin close-initiative failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        fi
    else
        admin_fail "create-initiative --offer-to failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    fi

    # 13g. An admin who holds open work of the project keeps the seat:
    # no resigning and no removal by the creator until the work is released.
    # (Work taken as an insider must be judged as an insider's.)
    if tx_as alice create-initiative "$ADMIN_PID" "Admin task" "Taken by the admin" 0 1 "50000000" && check_tx_success "$TX_RESULT"; then
        HELD_INIT=$(echo "$TX_RESULT" | jq -r '[.events[]?.attributes[]? | select(.key=="initiative_id") | .value] | last // empty' | tr -d '"')
        if tx_as bob assign-initiative "$HELD_INIT" "$BOB_ADDR" && check_tx_success "$TX_RESULT"; then
            tx_as bob resign-project-admin "$ADMIN_PID"
            if check_tx_success "$TX_RESULT" || ! rejected_with "finished or released"; then admin_fail "an admin holding open work resigned"; fi
            tx_as alice set-project-admins "$ADMIN_PID"
            if check_tx_success "$TX_RESULT" || ! rejected_with "finished or released"; then admin_fail "the creator removed an admin holding open work"; fi
            [ "$(project_ids "$($BINARY query rep projects-by-admin "$BOB_ADDR" --output json 2>/dev/null)" "$ADMIN_PID")" == "1" ] \
                || admin_fail "the admin lost the seat while holding work"
            if tx_as bob unassign-initiative "$HELD_INIT" "released to step down" && check_tx_success "$TX_RESULT"; then :; else
                admin_fail "unassign-initiative failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
            fi
        else
            admin_fail "admin self-assignment failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
        fi
        tx_as alice close-initiative "$HELD_INIT" "admin test done"
    else
        admin_fail "create-initiative for the admin failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    fi

    # 13h. Stepping down ends the power.
    if tx_as bob resign-project-admin "$ADMIN_PID" && check_tx_success "$TX_RESULT"; then
        [ "$(project_ids "$($BINARY query rep projects-by-admin "$BOB_ADDR" --output json 2>/dev/null)" "$ADMIN_PID")" == "0" ] \
            || admin_fail "a resigned admin is still listed"
        tx_as bob update-project "$ADMIN_PID" "lifecycle-admins-v3" "after resigning"
        if check_tx_success "$TX_RESULT"; then admin_fail "a resigned admin updated the project"; fi
    else
        admin_fail "resign-project-admin failed: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
    fi

    tx_as alice cancel-project "$ADMIN_PID" "admin test done"
else
    admin_fail "could not create the permissionless project: $(echo "$TX_RESULT" | jq -r '.raw_log // ""')"
fi
[ "$ADMIN_OK" == "1" ] && record_result "TEST 13: project admins and initiative offers" "PASS" \
    || record_result "TEST 13: project admins and initiative offers" "FAIL"

# ========================================================================
# Results
# ========================================================================
echo "============================================"
echo "PROJECT LIFECYCLE TEST RESULTS"
echo "============================================"

for i in "${!TEST_NAMES[@]}"; do
    printf "  %-50s %s\n" "${TEST_NAMES[$i]}" "${RESULTS[$i]}"
done

echo ""
echo "  Passed: $PASS_COUNT / $((PASS_COUNT + FAIL_COUNT))"
echo ""

if [ $FAIL_COUNT -gt 0 ]; then
    echo ">>> SOME TESTS FAILED <<<"
    exit 1
else
    echo ">>> ALL TESTS PASSED <<<"
    exit 0
fi
