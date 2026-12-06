#!/bin/bash

echo "--- TESTING: SPARK PAY (PROJECT SPARK ESCROW + INITIATIVE SPONSORSHIP) ---"

# ============================================================================
# SPARK reaches contributors without being minted (docs/x-rep-spec.md,
# "SPARK Pay"). Two payers, both exercised here against real bank balances:
#
#   Sponsorship (part A): a member escrows their own SPARK against one
#   initiative under a permissionless project.
#     * the params are exposed (min_initiative_sponsorship, tier max_spark)
#     * the initiative's creator cannot sponsor it
#     * a sponsorship below the minimum is refused
#     * sponsoring moves the SPARK from the sponsor to the escrow
#     * a sponsor cannot be assigned the work
#     * reclaim is refused before initiative_bounty_reclaim_delay
#     * closing the initiative refunds the sponsor in full
#
#   Project SPARK (part B): a council treasury escrows SPARK when its
#   Operations Committee approves a budget-backed project.
#     * a proposal asking for SPARK and no DREAM is refused
#     * the approval moves approved_spark out of the committee treasury
#     * an initiative reserves SPARK (--spark-reward), bounded by its DREAM
#       share of the project
#     * closing the initiative releases the reservation
#     * cancelling the project returns every SPARK to the treasury
#
# Payment on completion needs a full conviction cycle and is covered by the
# keeper unit tests (x/rep/keeper/spark_pay_test.go).
# ============================================================================

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
BINARY="sparkdreamd"
CHAIN_ID="sparkdream"
source "$SCRIPT_DIR/../lib/denoms.sh"
source "$SCRIPT_DIR/../lib/ops_committee.sh"

TEST_1_RESULT="FAIL"    # params exposed
TEST_2_RESULT="FAIL"    # creator cannot sponsor
TEST_3_RESULT="FAIL"    # below the minimum refused
TEST_4_RESULT="FAIL"    # sponsoring escrows the SPARK
TEST_5_RESULT="FAIL"    # sponsor cannot be assigned
TEST_6_RESULT="FAIL"    # reclaim refused before the delay
TEST_7_RESULT="FAIL"    # close refunds the sponsor
TEST_8_RESULT="FAIL"    # SPARK without DREAM refused
TEST_9_RESULT="FAIL"    # approval escrows SPARK from the treasury
TEST_10_RESULT="FAIL"   # initiative reserves SPARK within its share
TEST_11_RESULT="FAIL"   # close releases the reservation
TEST_12_RESULT="FAIL"   # cancel returns the SPARK to the treasury
TEST_13_RESULT="FAIL"   # MsgReserveInitiativeSpark attaches SPARK post-creation
TEST_14_RESULT="FAIL"   # SPARK scales required_conviction via spark_conviction_weight

if [ ! -f "$SCRIPT_DIR/.test_env" ]; then
    echo "[FAIL] Test environment not initialized. Run: bash test/rep/setup_test_accounts.sh"
    exit 1
fi
source "$SCRIPT_DIR/.test_env"

wait_for_tx() {
    local TXHASH=$1 ATTEMPT=0 RESULT
    while [ $ATTEMPT -lt 20 ]; do
        RESULT=$($BINARY q tx "$TXHASH" --output json 2>&1)
        if echo "$RESULT" | jq -e '.code' > /dev/null 2>&1; then echo "$RESULT"; return 0; fi
        ATTEMPT=$((ATTEMPT + 1)); sleep 1
    done
    echo "{\"code\": 999, \"raw_log\": \"tx $TXHASH not found\"}"
}

# Broadcast, wait, echo the delivered result. CheckTx rejections are reshaped so
# callers have one thing to parse.
FEE=5000
send() {
    local RES TXHASH
    local GAS_FLAG=(--gas 400000)
    case " $* " in *" --gas "*) GAS_FLAG=() ;; esac
    RES=$("$@" "${GAS_FLAG[@]}" --chain-id $CHAIN_ID --keyring-backend test --fees ${FEE}${BOND_DENOM} -y --output json 2>&1)
    TXHASH=$(echo "$RES" | jq -r '.txhash // empty' 2>/dev/null)
    if [ -z "$TXHASH" ] || [ "$TXHASH" == "null" ]; then
        echo "{\"code\": 998, \"raw_log\": $(echo "$RES" | jq -Rs '.')}"
        return 0
    fi
    sleep 6
    wait_for_tx "$TXHASH"
}
code_of() { echo "$1" | jq -r '.code // "999"'; }
log_of()  { echo "$1" | jq -r '.raw_log // ""'; }
event_attr() { echo "$1" | jq -r --arg t "$2" --arg k "$3" \
    '[.events[]? | select(.type==$t) | .attributes[]? | select(.key==$k) | .value] | last // empty' | tr -d '"'; }
last_attr() { echo "$1" | jq -r --arg k "$2" \
    '[.events[]?.attributes[]? | select(.key==$k) | .value] | last // empty' | tr -d '"'; }
# proto3 omits zero values from CLI JSON: every read defaults to "0".
spark_of() { $BINARY query bank balance "$1" "$BOND_DENOM" --output json 2>/dev/null | jq -r '.balance.amount // "0"'; }
sponsored() { $BINARY query rep initiative-sponsorship "$1" --output json 2>/dev/null | jq -r '.sponsorship.amount // "0"'; }
project_field() { $BINARY query rep get-project "$1" --output json 2>/dev/null | jq -r --arg f "$2" '.project[$f] // "0"'; }
initiative_field() { $BINARY query rep get-initiative "$1" --output json 2>/dev/null | jq -r --arg f "$2" '.initiative[$f] // "0"'; }

SPARK_TAG="spark-pay-e2e"
SPONSOR_NAME="challenger"
SPONSOR_ADDR="$CHALLENGER_ADDR"
if [ -z "$SPONSOR_ADDR" ]; then
    echo "[FAIL] CHALLENGER_ADDR missing from .test_env; the sponsor must not be alice"
    exit 1
fi

# ========================================================================
# TEST 1: params
# ========================================================================
echo ""
echo "--- TEST 1: SPARK pay params ---"
PARAMS=$($BINARY query rep params --output json 2>&1)
MIN_SPONSOR=$(echo "$PARAMS" | jq -r '.params.min_initiative_sponsorship // "0"')
DELAY=$(echo "$PARAMS" | jq -r '.params.initiative_bounty_reclaim_delay // "0"')
CAP_APPRENTICE=$(echo "$PARAMS" | jq -r '.params.apprentice_tier.max_spark // "0"')
CAP_STANDARD=$(echo "$PARAMS" | jq -r '.params.standard_tier.max_spark // "0"')
CAP_EXPERT=$(echo "$PARAMS" | jq -r '.params.expert_tier.max_spark // "0"')
CAP_EPIC=$(echo "$PARAMS" | jq -r '.params.epic_tier.max_spark // "0"')
SPARK_CONV_WEIGHT=$(echo "$PARAMS" | jq -r '.params.spark_conviction_weight // "0"')
MAX_SESS_SPARK=$(echo "$PARAMS" | jq -r '.params.max_session_spark_reward // "0"')
MAX_SESS_STAKE=$(echo "$PARAMS" | jq -r '.params.max_session_stake_amount // "0"')
MAX_TREASURY_SLOTS=$(echo "$PARAMS" | jq -r '.params.max_treasury_sponsorship_slots // "0"')
echo "   min_initiative_sponsorship:      $MIN_SPONSOR"
echo "   initiative_bounty_reclaim_delay: $DELAY"
echo "   tier max_spark:                  $CAP_APPRENTICE / $CAP_STANDARD / $CAP_EXPERT / $CAP_EPIC"
echo "   spark_conviction_weight:         $SPARK_CONV_WEIGHT"
echo "   max_session_spark_reward:        $MAX_SESS_SPARK"
echo "   max_session_stake_amount:        $MAX_SESS_STAKE"
echo "   max_treasury_sponsorship_slots:  $MAX_TREASURY_SLOTS"
WEIGHT_POS=$(python3 -c "from decimal import Decimal; print(1 if Decimal('${SPARK_CONV_WEIGHT:-0}') > 0 else 0)" 2>/dev/null || echo 0)
if [ "$MIN_SPONSOR" -gt 0 ] 2>/dev/null && [ "$DELAY" -gt 0 ] 2>/dev/null && \
   [ "$CAP_APPRENTICE" -gt 0 ] 2>/dev/null && [ "$CAP_STANDARD" -gt "$CAP_APPRENTICE" ] 2>/dev/null && \
   [ "$CAP_EXPERT" -gt "$CAP_STANDARD" ] 2>/dev/null && [ "$CAP_EPIC" -gt "$CAP_EXPERT" ] 2>/dev/null && \
   [ "$WEIGHT_POS" == "1" ] && [ "$MAX_SESS_SPARK" -gt 0 ] 2>/dev/null && \
   [ "$MAX_SESS_STAKE" -gt 0 ] 2>/dev/null && [ "$MAX_TREASURY_SLOTS" -gt 0 ] 2>/dev/null; then
    echo "[ OK ] params exposed, caps rise with the tier, hardening params active"
    TEST_1_RESULT="PASS"
else
    echo "[FAIL] SPARK pay or hardening params missing/invalid"
fi

# ========================================================================
# PART A SETUP: a permissionless project and an initiative
# ========================================================================
echo ""
echo "--- SETUP A: permissionless project + initiative ---"
if ! $BINARY query rep list-tag --output json 2>&1 | jq -r '.tag[]?.name' | grep -qx "$SPARK_TAG"; then
    send $BINARY tx rep create-tag "$SPARK_TAG" --from alice > /dev/null
fi
PROJ_RES=$(send $BINARY tx rep propose-project "Sponsorship E2E" "sponsorship e2e" infrastructure technical 0 0 \
        --tags "$SPARK_TAG" --from alice)
OPEN_PROJECT_ID=$(last_attr "$PROJ_RES" project_id)
BUDGET=50000000   # 50 DREAM: below review_required_above_budget
if [ -n "$OPEN_PROJECT_ID" ]; then
    INIT_RES=$(send $BINARY tx rep create-initiative "$OPEN_PROJECT_ID" "Sponsored target" "d" 0 1 "$BUDGET" \
        --tags "$SPARK_TAG" --from alice)
    INIT_ID=$(last_attr "$INIT_RES" initiative_id)
fi
if [ -z "${INIT_ID:-}" ]; then
    echo "[FAIL] could not create project/initiative: $(log_of "${INIT_RES:-$PROJ_RES}" | head -c 200)"
    exit 1
fi
echo "[ OK ] project $OPEN_PROJECT_ID, initiative $INIT_ID"

# ========================================================================
# TEST 2: the creator cannot sponsor their own initiative
# ========================================================================
echo ""
echo "--- TEST 2: creator cannot sponsor ---"
R=$(send $BINARY tx rep sponsor-initiative "$INIT_ID" "$MIN_SPONSOR" --from alice)
if [ "$(code_of "$R")" != "0" ] && log_of "$R" | grep -q "cannot sponsor it"; then
    echo "[ OK ] creator refused: $(log_of "$R" | head -c 160)"
    TEST_2_RESULT="PASS"
else
    echo "[FAIL] creator was not refused (code $(code_of "$R")): $(log_of "$R" | head -c 200)"
fi

# ========================================================================
# TEST 3: below the minimum
# ========================================================================
echo ""
echo "--- TEST 3: below the minimum refused ---"
R=$(send $BINARY tx rep sponsor-initiative "$INIT_ID" "$((MIN_SPONSOR - 1))" --from "$SPONSOR_NAME")
if [ "$(code_of "$R")" != "0" ] && log_of "$R" | grep -q "below the minimum"; then
    echo "[ OK ] dust sponsorship refused"
    TEST_3_RESULT="PASS"
else
    echo "[FAIL] dust sponsorship was not refused (code $(code_of "$R")): $(log_of "$R" | head -c 200)"
fi

# ========================================================================
# TEST 4: sponsoring moves the SPARK into the escrow
# ========================================================================
echo ""
echo "--- TEST 4: $SPONSOR_NAME sponsors ---"
AMOUNT=$((MIN_SPONSOR * 2))
BEFORE=$(spark_of "$SPONSOR_ADDR")
R=$(send $BINARY tx rep sponsor-initiative "$INIT_ID" "$AMOUNT" --from "$SPONSOR_NAME")
if [ "$(code_of "$R")" == "0" ]; then
    AFTER=$(spark_of "$SPONSOR_ADDR")
    TOTAL=$(event_attr "$R" initiative_sponsored total)
    ESCROWED=$(sponsored "$INIT_ID")
    PAID=$((BEFORE - AFTER))
    # The sponsor's own list must show the same contribution.
    BY_SPONSOR=$($BINARY query rep initiative-sponsorships-by-sponsor "$SPONSOR_ADDR" --output json 2>/dev/null \
        | jq -r --arg id "$INIT_ID" '[(.sponsorships // [])[] | select((.initiative_id // "0") == $id) | .contribution.amount] | first // "0"')
    echo "   sponsor paid $PAID (amount $AMOUNT + fee $FEE), event total=$TOTAL, query amount=$ESCROWED, by-sponsor amount=$BY_SPONSOR"
    if [ "$PAID" == "$((AMOUNT + FEE))" ] && [ "$TOTAL" == "$AMOUNT" ] && [ "$ESCROWED" == "$AMOUNT" ] && [ "$BY_SPONSOR" == "$AMOUNT" ]; then
        echo "[ OK ] the sponsorship left the sponsor's balance and is escrowed"
        TEST_4_RESULT="PASS"
    else
        echo "[FAIL] expected the sponsor to pay $((AMOUNT + FEE)) and $AMOUNT escrowed"
    fi
else
    echo "[FAIL] sponsorship rejected: $(log_of "$R" | head -c 200)"
fi

# ========================================================================
# TEST 5: a sponsor cannot be assigned the work
# ========================================================================
echo ""
echo "--- TEST 5: sponsor cannot be assigned ---"
R=$(send $BINARY tx rep assign-initiative "$INIT_ID" "$SPONSOR_ADDR" --from alice)
if [ "$(code_of "$R")" != "0" ] && log_of "$R" | grep -q "sponsor of this initiative"; then
    echo "[ OK ] assigning the sponsor refused"
    TEST_5_RESULT="PASS"
else
    echo "[FAIL] sponsor assignment was not refused (code $(code_of "$R")): $(log_of "$R" | head -c 200)"
fi

# ========================================================================
# TEST 6: reclaim refused before the delay
# ========================================================================
echo ""
echo "--- TEST 6: reclaim refused before the delay ---"
RECLAIMABLE=$($BINARY query rep initiative-sponsorship "$INIT_ID" --output json 2>/dev/null \
    | jq -r '[.reclaim_status[]? | select(.reclaimable == true)] | length')
R=$(send $BINARY tx rep reclaim-sponsorship "$INIT_ID" --from "$SPONSOR_NAME")
if [ "$(code_of "$R")" != "0" ] && [ "$RECLAIMABLE" == "0" ]; then
    echo "[ OK ] early reclaim refused and the query agreed"
    TEST_6_RESULT="PASS"
else
    echo "[FAIL] reclaim before the $DELAY-block delay: code $(code_of "$R"), query reclaimable=$RECLAIMABLE"
fi

# ========================================================================
# TEST 7: closing the initiative refunds the sponsor in full
# ========================================================================
echo ""
echo "--- TEST 7: close refunds the sponsorship ---"
BEFORE=$(spark_of "$SPONSOR_ADDR")
R=$(send $BINARY tx rep close-initiative "$INIT_ID" "no longer needed" --from alice)
if [ "$(code_of "$R")" == "0" ]; then
    AFTER=$(spark_of "$SPONSOR_ADDR")
    REFUNDED=$(event_attr "$R" sponsorship_refunded amount)
    LEFT=$(sponsored "$INIT_ID")
    echo "   sponsorship_refunded amount=$REFUNDED, sponsor balance +$((AFTER - BEFORE)), escrow left=$LEFT"
    if [ "$REFUNDED" == "$AMOUNT" ] && [ "$((AFTER - BEFORE))" == "$AMOUNT" ] && [ "$LEFT" == "0" ]; then
        echo "[ OK ] the sponsor got the whole sponsorship back"
        TEST_7_RESULT="PASS"
    else
        echo "[FAIL] expected a $AMOUNT refund and an empty escrow"
    fi
else
    echo "[FAIL] close rejected: $(log_of "$R" | head -c 200)"
fi

# ========================================================================
# TEST 8: SPARK without a DREAM budget is refused
# ========================================================================
echo ""
echo "--- TEST 8: SPARK-only proposal refused ---"
R=$(send $BINARY tx rep propose-project "SPARK only" "no DREAM budget" infrastructure technical 0 1000000 \
        --tags "$SPARK_TAG" --from alice)
if [ "$(code_of "$R")" != "0" ] && log_of "$R" | grep -q "requested_spark needs a positive requested_budget"; then
    echo "[ OK ] refused: SPARK rides on a DREAM budget"
    TEST_8_RESULT="PASS"
else
    echo "[FAIL] SPARK-only proposal was not refused (code $(code_of "$R")): $(log_of "$R" | head -c 200)"
fi

# ========================================================================
# PART B SETUP: a budget-backed proposal asking for SPARK, and a treasury
# that can pay for it
# ========================================================================
echo ""
echo "--- SETUP B: budget-backed proposal + funded committee treasury ---"
COMMITTEE="Technical Operations Committee"
TREASURY=$($BINARY query commons get-group "$COMMITTEE" --output json 2>/dev/null | jq -r '.group.policy_address // empty')
PROJECT_BUDGET=1000000000    # 1,000 DREAM
PROJECT_SPARK=10000000       # 10 SPARK: one SPARK per 100 DREAM
PART_B_READY=false
if [ -z "$TREASURY" ]; then
    echo "[FAIL] committee '$COMMITTEE' not found"
else
    # The treasury must hold what it escrows; top it up from alice.
    send $BINARY tx bank send alice "$TREASURY" "${PROJECT_SPARK}${BOND_DENOM}" > /dev/null
    PROJ_RES=$(send $BINARY tx rep propose-project "Project SPARK E2E" "project spark e2e" infrastructure technical \
        "$PROJECT_BUDGET" "$PROJECT_SPARK" --tags "$SPARK_TAG" --from alice)
    PROJECT_ID=$(last_attr "$PROJ_RES" project_id)
    if [ -n "$PROJECT_ID" ] && [ "$(code_of "$PROJ_RES")" == "0" ]; then
        echo "[ OK ] project $PROJECT_ID proposed, treasury $TREASURY holds $(spark_of "$TREASURY")"
        PART_B_READY=true
    else
        echo "[FAIL] could not propose the project: $(log_of "$PROJ_RES" | head -c 200)"
    fi
fi

# ========================================================================
# TEST 9: the approval escrows the SPARK from the treasury
# ========================================================================
echo ""
echo "--- TEST 9: approval escrows SPARK from the treasury ---"
if $PART_B_READY; then
    BEFORE=$(spark_of "$TREASURY")
    if ops_approve_project_budget "$PROJECT_ID" "$PROJECT_BUDGET" "$PROJECT_SPARK" "$COMMITTEE"; then
        AFTER=$(spark_of "$TREASURY")
        APPROVED=$(project_field "$PROJECT_ID" approved_spark)
        FUNDER=$($BINARY query rep get-project "$PROJECT_ID" --output json 2>/dev/null | jq -r '.project.spark_funder // ""')
        STATUS=$($BINARY query rep get-project "$PROJECT_ID" --output json 2>/dev/null | jq -r '.project.status // ""')
        echo "   treasury paid $((BEFORE - AFTER)), approved_spark=$APPROVED, spark_funder=$FUNDER, status=$STATUS"
        if [ "$((BEFORE - AFTER))" == "$PROJECT_SPARK" ] && [ "$APPROVED" == "$PROJECT_SPARK" ] && \
           [ "$FUNDER" == "$TREASURY" ] && [ "$STATUS" == "PROJECT_STATUS_ACTIVE" ]; then
            echo "[ OK ] the committee treasury paid the approved SPARK into the escrow"
            TEST_9_RESULT="PASS"
        else
            echo "[FAIL] expected the treasury to pay $PROJECT_SPARK and the project to record it"
        fi
    else
        echo "[FAIL] committee approval failed: $OPS_COMMITTEE_ERROR"
    fi
else
    echo "[FAIL] setup B did not complete"
fi

# ========================================================================
# TEST 10: an initiative reserves SPARK, within its DREAM share
# ========================================================================
echo ""
echo "--- TEST 10: initiative reserves SPARK within its share ---"
SPARK_INIT_ID=""
if [ "$TEST_9_RESULT" == "PASS" ]; then
    INIT_BUDGET=100000000                                      # 100 DREAM: a tenth of the project
    SHARE=$((PROJECT_SPARK * INIT_BUDGET / PROJECT_BUDGET))    # so at most a tenth of its SPARK
    R=$(send $BINARY tx rep create-initiative "$PROJECT_ID" "Over the share" "d" 1 1 "$INIT_BUDGET" \
        --spark-reward "$((SHARE + 1))" --tags "$SPARK_TAG" --from alice)
    OVER_REFUSED=false
    if [ "$(code_of "$R")" != "0" ] && log_of "$R" | grep -q "DREAM share"; then
        OVER_REFUSED=true
    fi
    R=$(send $BINARY tx rep create-initiative "$PROJECT_ID" "Paid in SPARK" "d" 1 1 "$INIT_BUDGET" \
        --spark-reward "$SHARE" --tags "$SPARK_TAG" --from alice)
    SPARK_INIT_ID=$(last_attr "$R" initiative_id)
    if [ "$(code_of "$R")" == "0" ] && [ -n "$SPARK_INIT_ID" ]; then
        REWARD=$(initiative_field "$SPARK_INIT_ID" spark_reward)
        ALLOCATED=$(project_field "$PROJECT_ID" allocated_spark)
        echo "   over-share refused=$OVER_REFUSED, spark_reward=$REWARD, project allocated_spark=$ALLOCATED"
        if $OVER_REFUSED && [ "$REWARD" == "$SHARE" ] && [ "$ALLOCATED" == "$SHARE" ]; then
            echo "[ OK ] exactly the share is reserved, one unit more is refused"
            TEST_10_RESULT="PASS"
        else
            echo "[FAIL] expected $SHARE reserved and $((SHARE + 1)) refused"
        fi
    else
        echo "[FAIL] create-initiative with --spark-reward rejected: $(log_of "$R" | head -c 200)"
    fi
else
    echo "[FAIL] skipped: the project holds no SPARK"
fi

# ========================================================================
# TEST 11: closing the initiative releases the reservation
# ========================================================================
echo ""
echo "--- TEST 11: close releases the reservation ---"
if [ -n "$SPARK_INIT_ID" ]; then
    R=$(send $BINARY tx rep close-initiative "$SPARK_INIT_ID" "not needed" --from alice)
    ALLOCATED=$(project_field "$PROJECT_ID" allocated_spark)
    SPENT=$(project_field "$PROJECT_ID" spent_spark)
    echo "   close code=$(code_of "$R"), allocated_spark=$ALLOCATED, spent_spark=$SPENT"
    if [ "$(code_of "$R")" == "0" ] && [ "$ALLOCATED" == "0" ] && [ "$SPENT" == "0" ]; then
        echo "[ OK ] the SPARK is back with the project, nothing was paid"
        TEST_11_RESULT="PASS"
    else
        echo "[FAIL] expected allocated_spark 0 and spent_spark 0: $(log_of "$R" | head -c 200)"
    fi
else
    echo "[FAIL] skipped: no initiative reserved SPARK"
fi

# ========================================================================
# TEST 13: MsgReserveInitiativeSpark attaches SPARK post-creation
# ========================================================================
echo ""
echo "--- TEST 13: MsgReserveInitiativeSpark attaches SPARK post-creation ---"
if [ "$TEST_9_RESULT" == "PASS" ]; then
    INIT_BUDGET=100000000                                      # 100 DREAM (1/10th of project)
    SHARE=$((PROJECT_SPARK * INIT_BUDGET / PROJECT_BUDGET))    # 1 SPARK max share
    HALF_SHARE=$((SHARE / 2))
    REM_SHARE=$((SHARE - HALF_SHARE))
    R=$(send $BINARY tx rep create-initiative "$PROJECT_ID" "Deferred SPARK" "created at 0 SPARK" 1 1 "$INIT_BUDGET" \
        --tags "$SPARK_TAG" --from alice)
    RESERVE_INIT_ID=$(last_attr "$R" initiative_id)
    if [ "$(code_of "$R")" == "0" ] && [ -n "$RESERVE_INIT_ID" ]; then
        # Unauthorized caller (challenger is neither creator nor ops committee) must be refused
        R_UNAUTH=$(send $BINARY tx rep reserve-initiative-spark "$RESERVE_INIT_ID" "$HALF_SHARE" --from "$SPONSOR_NAME")
        UNAUTH_REFUSED=false
        [ "$(code_of "$R_UNAUTH")" != "0" ] && UNAUTH_REFUSED=true

        # Creator reserves first half
        R_HALF=$(send $BINARY tx rep reserve-initiative-spark "$RESERVE_INIT_ID" "$HALF_SHARE" --from alice)
        REWARD_HALF=$(initiative_field "$RESERVE_INIT_ID" spark_reward)
        ALLOC_HALF=$(project_field "$PROJECT_ID" allocated_spark)

        # Exceeding DREAM share by 1 must be refused
        R_OVER=$(send $BINARY tx rep reserve-initiative-spark "$RESERVE_INIT_ID" "$((REM_SHARE + 1))" --from alice)
        OVER_REFUSED=false
        if [ "$(code_of "$R_OVER")" != "0" ] && log_of "$R_OVER" | grep -q "DREAM share"; then
            OVER_REFUSED=true
        fi

        # Reserving exact remaining share succeeds
        R_REM=$(send $BINARY tx rep reserve-initiative-spark "$RESERVE_INIT_ID" "$REM_SHARE" --from alice)
        REWARD_FULL=$(initiative_field "$RESERVE_INIT_ID" spark_reward)
        ALLOC_FULL=$(project_field "$PROJECT_ID" allocated_spark)

        echo "   unauth_refused=$UNAUTH_REFUSED, half=$REWARD_HALF/$ALLOC_HALF, over_refused=$OVER_REFUSED, full=$REWARD_FULL/$ALLOC_FULL"
        if $UNAUTH_REFUSED && [ "$(code_of "$R_HALF")" == "0" ] && [ "$REWARD_HALF" == "$HALF_SHARE" ] && \
           [ "$ALLOC_HALF" == "$HALF_SHARE" ] && $OVER_REFUSED && [ "$(code_of "$R_REM")" == "0" ] && \
           [ "$REWARD_FULL" == "$SHARE" ] && [ "$ALLOC_FULL" == "$SHARE" ]; then
            echo "[ OK ] MsgReserveInitiativeSpark enforces auth, share cap, and incremental reservation"
            TEST_13_RESULT="PASS"
        else
            echo "[FAIL] MsgReserveInitiativeSpark check failed"
        fi
        # Cleanly close so allocated_spark returns to 0 before TEST 12 cancels the project
        send $BINARY tx rep close-initiative "$RESERVE_INIT_ID" "cleanup test 13" --from alice > /dev/null
    else
        echo "[FAIL] could not create zero-SPARK initiative: $(log_of "$R" | head -c 200)"
    fi
else
    echo "[FAIL] skipped: the project holds no SPARK"
fi

# ========================================================================
# TEST 14: SPARK scales required_conviction via spark_conviction_weight
# ========================================================================
echo ""
echo "--- TEST 14: SPARK scales required_conviction ---"
SMALL_BUDGET=10000000  # 10 DREAM
R_CONV=$(send $BINARY tx rep create-initiative "$OPEN_PROJECT_ID" "Conviction Scaling" "d" 0 1 "$SMALL_BUDGET" \
    --tags "$SPARK_TAG" --from alice)
CONV_INIT_ID=$(last_attr "$R_CONV" initiative_id)
if [ "$(code_of "$R_CONV")" == "0" ] && [ -n "$CONV_INIT_ID" ]; then
    CONV_BEFORE=$(initiative_field "$CONV_INIT_ID" required_conviction)
    # 5 SPARK * 10 (spark_conviction_weight) = 50 DREAM > 10 DREAM budget
    SPONSOR_CONV_AMT=5000000
    if [ "$MIN_SPONSOR" -gt "$SPONSOR_CONV_AMT" ] 2>/dev/null; then
        SPONSOR_CONV_AMT="$MIN_SPONSOR"
    fi
    R_SP=$(send $BINARY tx rep sponsor-initiative "$CONV_INIT_ID" "$SPONSOR_CONV_AMT" --from "$SPONSOR_NAME")
    if [ "$(code_of "$R_SP")" == "0" ]; then
        CONV_AFTER=$(initiative_field "$CONV_INIT_ID" required_conviction)
        SCALED=$(python3 -c "from decimal import Decimal; print(1 if Decimal('$CONV_AFTER') > Decimal('$CONV_BEFORE') else 0)" 2>/dev/null || echo 0)
        echo "   required_conviction: before=$CONV_BEFORE -> after=$CONV_AFTER (scaled=$SCALED)"
        if [ "$SCALED" == "1" ]; then
            echo "[ OK ] sponsoring SPARK raised required_conviction via spark_conviction_weight"
            TEST_14_RESULT="PASS"
        else
            echo "[FAIL] required_conviction did not increase after sponsoring $SPONSOR_CONV_AMT"
        fi
    else
        echo "[FAIL] sponsorship failed: $(log_of "$R_SP" | head -c 200)"
    fi
    # Refund sponsor cleanly
    send $BINARY tx rep close-initiative "$CONV_INIT_ID" "cleanup test 14" --from alice > /dev/null
else
    echo "[FAIL] could not create initiative for conviction test: $(log_of "$R_CONV" | head -c 200)"
fi

# ========================================================================
# TEST 12: cancelling the project returns the SPARK to the treasury
# ========================================================================
echo ""
echo "--- TEST 12: cancel returns the SPARK to the treasury ---"
if [ "$TEST_9_RESULT" == "PASS" ]; then
    BEFORE=$(spark_of "$TREASURY")
    SAVED_COMMITTEE=$OPS_COMMITTEE_NAME
    OPS_COMMITTEE_NAME=$COMMITTEE
    if ops_committee_exec "$(jq -nc --arg id "$PROJECT_ID" \
        '{"@type":"/sparkdream.rep.v1.MsgCancelProject",project_id:$id,reason:"spark pay e2e done"}')" creator; then
        AFTER=$(spark_of "$TREASURY")
        STATUS=$($BINARY query rep get-project "$PROJECT_ID" --output json 2>/dev/null | jq -r '.project.status // ""')
        echo "   treasury received $((AFTER - BEFORE)), status=$STATUS"
        if [ "$((AFTER - BEFORE))" == "$PROJECT_SPARK" ] && [ "$STATUS" == "PROJECT_STATUS_CANCELLED" ]; then
            echo "[ OK ] every SPARK the project never paid is back in the treasury"
            TEST_12_RESULT="PASS"
        else
            echo "[FAIL] expected $PROJECT_SPARK returned to the treasury"
        fi
    else
        echo "[FAIL] committee cancel failed: $OPS_COMMITTEE_ERROR"
    fi
    OPS_COMMITTEE_NAME=$SAVED_COMMITTEE
else
    echo "[FAIL] skipped: the project holds no SPARK"
fi

# ========================================================================
# SUMMARY
# ========================================================================
echo ""
echo "================================================================================"
echo "SPARK PAY TEST COMPLETED"
echo "================================================================================"
print_result() {
    case "$2" in
        PASS) echo "[ OK ] $1" ;;
        SKIP) echo "[SKIP] $1" ;;
        *)    echo "[FAIL] $1" ;;
    esac
}
print_result "TEST 1: params exposed"                              "$TEST_1_RESULT"
print_result "TEST 2: creator cannot sponsor"                      "$TEST_2_RESULT"
print_result "TEST 3: below the minimum refused"                   "$TEST_3_RESULT"
print_result "TEST 4: sponsoring escrows the SPARK"                "$TEST_4_RESULT"
print_result "TEST 5: sponsor cannot be assigned the work"         "$TEST_5_RESULT"
print_result "TEST 6: reclaim refused before the delay"            "$TEST_6_RESULT"
print_result "TEST 7: close refunds the sponsor in full"           "$TEST_7_RESULT"
print_result "TEST 8: SPARK without DREAM refused"                 "$TEST_8_RESULT"
print_result "TEST 9: approval escrows SPARK from the treasury"    "$TEST_9_RESULT"
print_result "TEST 10: initiative reserves SPARK within its share" "$TEST_10_RESULT"
print_result "TEST 11: close releases the reservation"             "$TEST_11_RESULT"
print_result "TEST 12: cancel returns the SPARK to the treasury"   "$TEST_12_RESULT"
print_result "TEST 13: MsgReserveInitiativeSpark post-creation"    "$TEST_13_RESULT"
print_result "TEST 14: SPARK scales required_conviction"           "$TEST_14_RESULT"
echo "================================================================================"

FAIL_COUNT=0
for R in "$TEST_1_RESULT" "$TEST_2_RESULT" "$TEST_3_RESULT" "$TEST_4_RESULT" \
         "$TEST_5_RESULT" "$TEST_6_RESULT" "$TEST_7_RESULT" "$TEST_8_RESULT" \
         "$TEST_9_RESULT" "$TEST_10_RESULT" "$TEST_11_RESULT" "$TEST_12_RESULT" \
         "$TEST_13_RESULT" "$TEST_14_RESULT"; do
    [ "$R" == "FAIL" ] && FAIL_COUNT=$((FAIL_COUNT + 1))
done
if [ "$FAIL_COUNT" -gt 0 ]; then
    echo "FAILURES: $FAIL_COUNT test(s) failed"
    exit 1
fi
exit 0
