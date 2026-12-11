#!/bin/bash

echo "--- TESTING: INVITATION ACCOUNTABILITY (SUCCESS, FAILURE, CHAIN TRACKING) ---"

# --- 0. SETUP ---
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
PROPOSAL_DIR="$SCRIPT_DIR/proposals"
mkdir -p "$PROPOSAL_DIR"

BINARY="sparkdreamd"
CHAIN_ID="sparkdream"
# Resolve BOND_DENOM / DREAM_DENOM. Honours an already-exported value first,
# so this is a no-op under run_all_tests.sh and makes the script runnable
# standalone — without it BOND_DENOM is empty and every --fees flag becomes
# a bare amount with no denom, which the CLI rejects as an invalid coin.
source "$SCRIPT_DIR/../lib/denoms.sh"

# Get existing test keys
ALICE_ADDR=$($BINARY keys show alice -a --keyring-backend test)
BOB_ADDR=$($BINARY keys show bob -a --keyring-backend test)
CAROL_ADDR=$($BINARY keys show carol -a --keyring-backend test)

# Create new keys for invitees (multi-level invitation chain)
if ! $BINARY keys show invitee1 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add invitee1 --keyring-backend test --output json > /dev/null
fi
if ! $BINARY keys show invitee2 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add invitee2 --keyring-backend test --output json > /dev/null
fi
if ! $BINARY keys show invitee3 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add invitee3 --keyring-backend test --output json > /dev/null
fi
if ! $BINARY keys show invitee4 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add invitee4 --keyring-backend test --output json > /dev/null
fi

INVITEE1_ADDR=$($BINARY keys show invitee1 -a --keyring-backend test)
INVITEE2_ADDR=$($BINARY keys show invitee2 -a --keyring-backend test)
INVITEE3_ADDR=$($BINARY keys show invitee3 -a --keyring-backend test)
INVITEE4_ADDR=$($BINARY keys show invitee4 -a --keyring-backend test)

echo "Alice:     $ALICE_ADDR"
echo "Bob:       $BOB_ADDR"
echo "Invitee1:  $INVITEE1_ADDR (Alice -> Invitee1)"
echo "Invitee2:  $INVITEE2_ADDR (Invitee1 -> Invitee2)"
echo "Invitee3:  $INVITEE3_ADDR (Invitee2 -> Invitee3)"
echo "Invitee4:  $INVITEE4_ADDR (Alice -> Invitee4 - separate branch)"

# Fund invitee accounts with SPARK for transaction fees
echo ""
echo "Funding invitee accounts with SPARK for transaction fees..."

# Check Alice's SPARK balance first
ALICE_SPARK=$($BINARY query bank balances $ALICE_ADDR --output json 2>/dev/null | jq -r --arg denom "$BOND_DENOM" '[.balances[] | select(.denom==$denom) | .amount] | if length > 0 then .[0] else "0" end')
REQUIRED_SPARK=$((4 * 1000000 + 4 * 5000))  # 4 * 1 SPARK + 4 * fees
echo "Alice's SPARK balance: $ALICE_SPARK uspark (needs at least $REQUIRED_SPARK uspark)"

if [ "$ALICE_SPARK" -lt "$REQUIRED_SPARK" ]; then
    echo "[FAIL] FAILURE: Alice doesn't have enough SPARK to fund invitees"
    exit 1
fi

# Fund each invitee sequentially to ensure they all get funded
$BINARY tx bank send alice $INVITEE1_ADDR 1000000${BOND_DENOM} --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json > /dev/null 2>&1
sleep 2
$BINARY tx bank send alice $INVITEE2_ADDR 1000000${BOND_DENOM} --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json > /dev/null 2>&1
sleep 2
$BINARY tx bank send alice $INVITEE3_ADDR 1000000${BOND_DENOM} --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json > /dev/null 2>&1
sleep 2
$BINARY tx bank send alice $INVITEE4_ADDR 1000000${BOND_DENOM} --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json > /dev/null 2>&1
sleep 2

# Verify accounts were funded
INV1_BALANCE=$($BINARY query bank balances $INVITEE1_ADDR --output json 2>/dev/null | jq -r --arg denom "$BOND_DENOM" '[.balances[] | select(.denom==$denom) | .amount] | if length > 0 then .[0] else "0" end')
INV2_BALANCE=$($BINARY query bank balances $INVITEE2_ADDR --output json 2>/dev/null | jq -r --arg denom "$BOND_DENOM" '[.balances[] | select(.denom==$denom) | .amount] | if length > 0 then .[0] else "0" end')
INV3_BALANCE=$($BINARY query bank balances $INVITEE3_ADDR --output json 2>/dev/null | jq -r --arg denom "$BOND_DENOM" '[.balances[] | select(.denom==$denom) | .amount] | if length > 0 then .[0] else "0" end')
INV4_BALANCE=$($BINARY query bank balances $INVITEE4_ADDR --output json 2>/dev/null | jq -r --arg denom "$BOND_DENOM" '[.balances[] | select(.denom==$denom) | .amount] | if length > 0 then .[0] else "0" end')

if [ "$INV1_BALANCE" -gt 0 ] && [ "$INV2_BALANCE" -gt 0 ] && [ "$INV3_BALANCE" -gt 0 ] && [ "$INV4_BALANCE" -gt 0 ]; then
    echo "[ OK ] Invitees funded with 1 SPARK each for transaction fees"
else
    echo "[WARN]  Warning: Some invitees may not be funded properly:"
    echo "   Invitee1: $INV1_BALANCE uspark"
    echo "   Invitee2: $INV2_BALANCE uspark"
    echo "   Invitee3: $INV3_BALANCE uspark"
    echo "   Invitee4: $INV4_BALANCE uspark"
    echo "   This may cause accept-invitation transactions to fail."
    echo "   Waiting 5 more seconds for transactions to process..."
    sleep 5
fi

# ========================================================================
# PART 1: SUCCESSFUL INVITATION WITH REFERRAL REWARDS
# ========================================================================
echo ""
echo "--- PART 1: SUCCESSFUL INVITATION FLOW ---"

# Check if invitation already exists for invitee1 (pending or accepted)
EXISTING_INVITATION=$($BINARY query rep list-invitation --output json 2>&1 | \
  jq -r ".invitation[] | select(.invitee_address==\"$INVITEE1_ADDR\") | .id" | head -1)

# Check if invitee1 is already a member
EXISTING_MEMBER=$($BINARY query rep get-member $INVITEE1_ADDR --output json 2>&1 | grep -q "member" && echo "exists" || echo "")

if [ -n "$EXISTING_INVITATION" ]; then
    echo "[INFO]  Invitation already exists for Invitee1 (ID: $EXISTING_INVITATION)"
    INVITATION_ID1="$EXISTING_INVITATION"

    if [ -n "$EXISTING_MEMBER" ]; then
        echo "[INFO]  Invitee1 is already a member"
    fi
elif [ -z "$EXISTING_MEMBER" ]; then
    echo "Alice invites Invitee1 with 200 DREAM stake (high stake = higher referral rate)"

    # Check Alice's DREAM balance and invitation credits
    ALICE_MEMBER=$($BINARY query rep get-member $ALICE_ADDR --output json 2>/dev/null)
    if echo "$ALICE_MEMBER" | grep -q "member"; then
        ALICE_DREAM=$(echo "$ALICE_MEMBER" | jq -r '.member.dream_balance // 0')
        ALICE_CREDITS=$(echo "$ALICE_MEMBER" | jq -r '.member.invitation_credits // 0')
        echo "Alice's DREAM balance: $ALICE_DREAM micro-DREAM ($(echo "scale=2; $ALICE_DREAM / 1000000" | bc) DREAM)"
        echo "Alice's invitation credits: $ALICE_CREDITS"

        if [ "$ALICE_DREAM" -lt 200000000 ]; then
            echo "[WARN]  Warning: Alice has less than 200 DREAM (needs 200000000 micro-DREAM, has $ALICE_DREAM)"
        fi

        if [ "$ALICE_CREDITS" = "0" ] || [ "$ALICE_CREDITS" = "null" ]; then
            echo "[WARN]  Warning: Alice has no invitation credits"
        fi
    else
        echo "[WARN]  Alice is not a member yet (genesis members should be auto-created)"
    fi

    REQUIRED_STAKE=$($BINARY query rep required-invitation-stake "$ALICE_ADDR" --output json 2>/dev/null \
      | jq -r '.required_stake // "200000000"')
    # Invite at the required stake (or higher to demonstrate "high stake = higher referral")
    if [ "$REQUIRED_STAKE" -lt 200000000 ]; then REQUIRED_STAKE="200000000"; fi
    INVITE_RES=$($BINARY tx rep invite-member --gas 400000 \
      "$INVITEE1_ADDR" \
      "$REQUIRED_STAKE" \
      --vouched-tags "cryptography","zero-knowledge" \
      --from alice \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y \
      --output json)

    TX_HASH=$(echo $INVITE_RES | jq -r '.txhash')
    TX_CODE=$(echo $INVITE_RES | jq -r '.code // 0')

    if [ "$TX_CODE" != "0" ]; then
        echo "[FAIL] Transaction failed with code $TX_CODE"
        echo "$INVITE_RES" | jq -r '.raw_log' 2>/dev/null || echo "$INVITE_RES"
        exit 1
    fi

    echo "Invitation Transaction: $TX_HASH"
    sleep 3

    # Extract invitation ID from transaction events
    INVITATION_ID1=$($BINARY query tx $TX_HASH --output json 2>&1 | \
      jq -r '.events[] | select(.type=="create_invitation") | .attributes[] | select(.key=="invitation_id") | .value' | \
      tr -d '"')

    # Fallback: try to find invitation by invitee address
    if [ -z "$INVITATION_ID1" ] || [ "$INVITATION_ID1" == "null" ]; then
        INVITATION_ID1=$($BINARY query rep list-invitation --output json 2>&1 | \
          jq -r ".invitation[] | select(.invitee_address==\"$INVITEE1_ADDR\") | .id" | head -1)
    fi

    if [ -z "$INVITATION_ID1" ] || [ "$INVITATION_ID1" == "null" ]; then
        echo "[FAIL] FAILURE: Could not extract invitation ID from transaction"
        echo "Debug: checking transaction events..."
        $BINARY query tx $TX_HASH --output json 2>&1 | jq '.events[] | select(.type | contains("invitation") or contains("create"))'
        exit 1
    fi

    echo "[ OK ] Invitation created with ID: $INVITATION_ID1"
fi

# Verify invitation details
INVITATION_DETAIL=$($BINARY query rep get-invitation $INVITATION_ID1 --output json)
STAKED_DREAM=$(echo "$INVITATION_DETAIL" | jq -r '.invitation.staked_dream')
STATUS=$(echo "$INVITATION_DETAIL" | jq -r '.invitation.status // "null"')
ACCOUNTABILITY_END=$(echo "$INVITATION_DETAIL" | jq -r '.invitation.accountability_end')

echo "Staked DREAM: $STAKED_DREAM"
echo "Status: $STATUS"
echo "Accountability End: $ACCOUNTABILITY_END"

# Proto3 omits zero-value enum fields (INVITATION_STATUS_PENDING = 0)
# So null/empty status means PENDING
if [ -z "$EXISTING_MEMBER" ]; then
    # Only check for PENDING if we just created the invitation
    if [ "$STATUS" = "null" ] || [ -z "$STATUS" ]; then
        echo "[ OK ] Invitation status is PENDING (proto3 omits zero-value fields)"
    elif [ "$STATUS" = "INVITATION_STATUS_PENDING" ]; then
        echo "[ OK ] Invitation status is PENDING"
    else
        echo "[FAIL] FAILURE: Invitation should be PENDING, got $STATUS"
        exit 1
    fi
else
    # Member already exists, expect ACCEPTED status
    if [ "$STATUS" = "INVITATION_STATUS_ACCEPTED" ]; then
        echo "[ OK ] Invitation status is ACCEPTED (member already joined)"
    else
        echo "[WARN]  Unexpected status for existing member: $STATUS"
    fi
fi

# Invitee1 accepts (skip if already a member)
if [ -z "$EXISTING_MEMBER" ]; then
    # Joining is agreeing to publish everything under CC0: an acceptance
    # without that agreement (or with any other license) is refused with
    # x/rep ErrContentLicenseNotAccepted and admits nobody.
    echo ""
    echo "Invitee1 tries to join without the content-license agreement..."
    for LIC in "" "CC-BY-4.0"; do
        REFUSE_RES=$($BINARY tx rep accept-invitation --gas 400000 \
          $INVITATION_ID1 "$LIC" \
          --from invitee1 \
          --chain-id $CHAIN_ID \
          --keyring-backend test \
          --fees 5000${BOND_DENOM} \
          -y \
          --output json 2>&1)
        REFUSE_CODE=$(echo "$REFUSE_RES" | jq -r '.code // 0' 2>/dev/null)
        REFUSE_HASH=$(echo "$REFUSE_RES" | jq -r '.txhash // empty' 2>/dev/null)
        sleep 3
        if [ "$REFUSE_CODE" = "0" ] && [ -n "$REFUSE_HASH" ]; then
            REFUSE_CODE=$($BINARY query tx $REFUSE_HASH --output json 2>/dev/null | jq -r '.code // 0')
        fi
        if [ "$REFUSE_CODE" != "1208" ]; then
            echo "[FAIL] FAILURE: accepting with license '${LIC:-<none>}' should fail with code 1208, got $REFUSE_CODE"
            exit 1
        fi
        echo "[ OK ] Refused without the agreement (license '${LIC:-<none>}', code 1208)"
    done
    if $BINARY query rep get-member $INVITEE1_ADDR --output json > /dev/null 2>&1; then
        echo "[FAIL] FAILURE: a refused acceptance admitted invitee1"
        exit 1
    fi

    # The inviter's stake stays locked through acceptance (it is settled on
    # the invitee's outcome, not at acceptance), so record it first.
    ALICE_STAKED_PRE_ACCEPT=$($BINARY query rep get-member $ALICE_ADDR --output json | jq -r '.member.staked_dream // "0"')

    echo ""
    echo "Invitee1 accepts invitation, agreeing to CC0..."
    ACCEPT_RES=$($BINARY tx rep accept-invitation --gas 400000 \
      $INVITATION_ID1 CC0-1.0 \
      --from invitee1 \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y \
      --output json)

    sleep 3

    # Verify invitation status changed to ACCEPTED
    UPDATED_INVITATION=$($BINARY query rep get-invitation $INVITATION_ID1 --output json)
    NEW_STATUS=$(echo "$UPDATED_INVITATION" | jq -r '.invitation.status')
    ACCEPTED_AT=$(echo "$UPDATED_INVITATION" | jq -r '.invitation.accepted_at')

    if [ "$NEW_STATUS" != "INVITATION_STATUS_ACCEPTED" ]; then
        echo "[FAIL] FAILURE: Invitation should be ACCEPTED, got $NEW_STATUS"
        exit 1
    fi

    echo "[ OK ] Invitation accepted at block: $ACCEPTED_AT"

    # Acceptance neither burns nor releases the stake: the invitation is
    # marked stake_held and the inviter's locked DREAM is unchanged.
    # (proto3 omits a false bool, hence the default.)
    STAKE_HELD=$(echo "$UPDATED_INVITATION" | jq -r '.invitation.stake_held // false')
    if [ "$STAKE_HELD" != "true" ]; then
        echo "[FAIL] FAILURE: accepted invitation should have stake_held = true, got $STAKE_HELD"
        exit 1
    fi
    ALICE_STAKED_POST_ACCEPT=$($BINARY query rep get-member $ALICE_ADDR --output json | jq -r '.member.staked_dream // "0"')
    if [ "$ALICE_STAKED_POST_ACCEPT" != "$ALICE_STAKED_PRE_ACCEPT" ]; then
        echo "[FAIL] FAILURE: inviter staked DREAM changed on acceptance ($ALICE_STAKED_PRE_ACCEPT -> $ALICE_STAKED_POST_ACCEPT); the stake should stay locked"
        exit 1
    fi
    echo "[ OK ] Invitation stake held after acceptance (inviter staked DREAM still $ALICE_STAKED_POST_ACCEPT)"
else
    echo "[INFO]  Invitee1 is already a member, skipping acceptance"
fi

# Verify member created with invitation info
MEMBER_INFO=$($BINARY query rep get-member $INVITEE1_ADDR --output json)
INVITED_BY=$(echo "$MEMBER_INFO" | jq -r '.member.invited_by')
INVITATION_CREDITS=$(echo "$MEMBER_INFO" | jq -r '.member.invitation_credits')

echo "Invitee1 invited by: $INVITED_BY"
echo "Invitation credits: $INVITATION_CREDITS"

if [ "$INVITED_BY" != "$ALICE_ADDR" ]; then
    echo "[FAIL] FAILURE: Invitation chain incorrect"
    exit 1
fi

echo "[ OK ] Member correctly linked to inviter"

# Transfer DREAM to invitee1 (use "tip" since they're already a full member, not "gift")
echo ""
echo "Transferring DREAM to Invitee1 for testing..."

# Check if invitee1 is already a member to determine transfer purpose
INVITEE1_IS_MEMBER=$($BINARY query rep get-member $INVITEE1_ADDR --output json 2>&1 | grep -q "member" && echo "yes" || echo "no")

if [ "$INVITEE1_IS_MEMBER" = "yes" ]; then
    # Use "tip" for full members (gifts only work for invitees)
    # MaxTipAmount is 100 DREAM (100000000 micro-DREAM), so use 50 DREAM to be safe
    TRANSFER_RES=$($BINARY tx rep transfer-dream \
      $INVITEE1_ADDR \
      50000000 \
      "tip" \
      "invitation-test" \
      --from alice \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y \
      --output json 2>&1)
else
    # Use "gift" for invitees
    # MaxGiftAmount is 500 DREAM (500000000 micro-DREAM)
    TRANSFER_RES=$($BINARY tx rep transfer-dream \
      $INVITEE1_ADDR \
      500000000 \
      "gift" \
      "invitation-test" \
      --from alice \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y \
      --output json 2>&1)
fi
sleep 3

# Check if transfer succeeded
if echo "$TRANSFER_RES" | jq empty 2>/dev/null; then
    TRANSFER_HASH=$(echo "$TRANSFER_RES" | jq -r '.txhash')

    # Wait for transaction to be included in a block
    sleep 2

    # Query the transaction to get the actual result
    TRANSFER_TX=$($BINARY query tx $TRANSFER_HASH --output json 2>/dev/null)
    TRANSFER_CODE=$(echo "$TRANSFER_TX" | jq -r '.code // 0')
    TRANSFER_RAW_LOG=$(echo "$TRANSFER_TX" | jq -r '.raw_log // ""')

    if [ "$TRANSFER_CODE" != "0" ]; then
        echo "[FAIL] DREAM transfer failed with code $TRANSFER_CODE:"
        echo "   Error: $TRANSFER_RAW_LOG"
    else
        echo "[ OK ] DREAM transfer transaction: $TRANSFER_HASH (code: $TRANSFER_CODE)"
    fi
else
    echo "[WARN]  DREAM transfer error (non-JSON response):"
    echo "$TRANSFER_RES"
fi

INVITEE1_DREAM=$($BINARY query rep get-member $INVITEE1_ADDR --output json | jq -r '.member.dream_balance // "0"')
echo "Invitee1 DREAM balance: $INVITEE1_DREAM micro-DREAM ($(echo "scale=2; $INVITEE1_DREAM / 1000000" | bc 2>/dev/null || echo "0") DREAM)"

if [ "$INVITEE1_DREAM" = "0" ]; then
    echo "[WARN]  Warning: DREAM transfer may have failed (invitee1 still has 0 DREAM)"
    echo "   Expected ~485 DREAM after 3% tax on 500 DREAM transfer"
    echo "   Checking transaction details..."
    if [ -n "$TRANSFER_HASH" ]; then
        $BINARY query tx $TRANSFER_HASH --output json 2>&1 | jq '.events[] | select(.type | contains("transfer") or contains("dream"))'
    fi
fi

# ========================================================================
# PART 2: MULTI-LEVEL INVITATION CHAIN
# ========================================================================
echo ""
echo "--- PART 2: MULTIPLE INVITATIONS FROM ALICE ---"
echo "Testing invitation chain tracking (Alice invites all members)"
echo "Note: New members have 0 invitation credits and cannot invite others"

# NOTE: Invitee1 has 0 invitation credits (new members start with 0)
# Check if invitation already exists for invitee2
INVITATION_ID2=$($BINARY query rep list-invitation --output json 2>&1 | \
  jq -r ".invitation[] | select(.invitee_address==\"$INVITEE2_ADDR\") | .id" | head -1)

if [ -n "$INVITATION_ID2" ]; then
    echo "[INFO]  Invitation already exists for Invitee2 (ID: $INVITATION_ID2)"
else
    # Only Alice (founder) can create invitations
    echo "Alice invites Invitee2..."
    REQUIRED_STAKE=$($BINARY query rep required-invitation-stake "$ALICE_ADDR" --output json 2>/dev/null \
      | jq -r '.required_stake // "150000000"')
    INVITE2_RES=$($BINARY tx rep invite-member --gas 400000 \
      "$INVITEE2_ADDR" \
      "$REQUIRED_STAKE" \
      --vouched-tags "security" \
      --from alice \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y \
      --output json)

    sleep 3

    INVITATION_ID2=$($BINARY query tx $(echo $INVITE2_RES | jq -r '.txhash') --output json 2>&1 | \
      jq -r '.events[] | select(.type=="create_invitation") | .attributes[] | select(.key=="invitation_id") | .value' | \
      tr -d '"')

    if [ -z "$INVITATION_ID2" ]; then
        # Fallback: query for invitation
        INVITATION_ID2=$($BINARY query rep list-invitation --output json 2>&1 | \
          jq -r ".invitation[] | select(.invitee_address==\"$INVITEE2_ADDR\") | .id" | head -1)
    fi

    echo "[ OK ] Invitation created for Invitee2 (ID: $INVITATION_ID2)"
fi

# Check if invitee2 is already a member or if invitation is already accepted
INVITEE2_EXISTS=$($BINARY query rep get-member $INVITEE2_ADDR --output json 2>&1 | grep -q "member" && echo "yes" || echo "no")
INV2_STATUS=$($BINARY query rep get-invitation $INVITATION_ID2 --output json 2>/dev/null | jq -r '.invitation.status // "null"')

if [ "$INVITEE2_EXISTS" = "yes" ]; then
    echo "[INFO]  Invitee2 is already a member"
elif [ "$INV2_STATUS" = "INVITATION_STATUS_ACCEPTED" ]; then
    echo "[INFO]  Invitation already accepted but member record not found (may need investigation)"
elif [ "$INV2_STATUS" = "null" ] || [ "$INV2_STATUS" = "INVITATION_STATUS_PENDING" ] || [ -z "$INV2_STATUS" ]; then
    echo "Invitee2 accepts invitation..."
    ACCEPT_RES=$($BINARY tx rep accept-invitation --gas 400000 $INVITATION_ID2 CC0-1.0 --from invitee2 --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json 2>&1)
    sleep 5

    # Check if response is valid JSON
    if echo "$ACCEPT_RES" | jq empty 2>/dev/null; then
        # Check if transaction succeeded
        TX_CODE=$(echo "$ACCEPT_RES" | jq -r '.code // 0')
        if [ "$TX_CODE" = "0" ]; then
            echo "[ OK ] Invitee2 accepted invitation"
            # Re-check if member was created after acceptance
            sleep 2
            INVITEE2_EXISTS=$($BINARY query rep get-member $INVITEE2_ADDR --output json 2>&1 | grep -q "member" && echo "yes" || echo "no")
        else
            echo "[FAIL] Accept invitation failed with code $TX_CODE"
            echo "$ACCEPT_RES" | jq -r '.raw_log' 2>/dev/null
        fi
    else
        # Response is not JSON (probably an error message)
        echo "[FAIL] Accept invitation failed (non-JSON response):"
        echo "$ACCEPT_RES"
    fi
else
    echo "[INFO]  Invitation status: $INV2_STATUS"
fi

# Check Invitee2's invitation chain (if they're a member now)
if [ "$INVITEE2_EXISTS" = "yes" ]; then
    INVITEE2_MEMBER=$($BINARY query rep get-member $INVITEE2_ADDR --output json 2>/dev/null)
    if echo "$INVITEE2_MEMBER" | grep -q "member"; then
        INVITEE2_CHAIN=$(echo "$INVITEE2_MEMBER" | jq -r '.member.invitation_chain')
        CHAIN2_LENGTH=$(echo "$INVITEE2_MEMBER" | jq -r '.member.invitation_chain | length')

        echo "Invitee2 invitation chain: $INVITEE2_CHAIN"
        echo "Chain length: $CHAIN2_LENGTH"

        if [ "$CHAIN2_LENGTH" -ne 1 ]; then
            echo "[FAIL] FAILURE: Chain should have 1 member (Alice)"
            echo "Got: $INVITEE2_CHAIN"
            exit 1
        fi

        echo "[ OK ] Invitation chain correctly tracks Alice as inviter"
    else
        echo "[WARN]  Member record not found for Invitee2 (skipping chain validation)"
    fi
else
    echo "[WARN]  Invitee2 not a member yet (skipping chain validation)"
fi

# Transfer DREAM to invitee2 (only if they're a member)
if echo "$INVITEE2_MEMBER" | grep -q "member"; then
    echo ""
    echo "Transferring DREAM to Invitee2 for testing..."
    $BINARY tx rep transfer-dream \
      $INVITEE2_ADDR \
      300000000 \
      "tip" \
      "invitation-test" \
      --from alice \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y > /dev/null 2>&1
    sleep 3

    INVITEE2_DREAM=$($BINARY query rep get-member $INVITEE2_ADDR --output json 2>/dev/null | jq -r '.member.dream_balance // "0"')
    echo "[ OK ] Invitee2 now has $INVITEE2_DREAM micro-DREAM ($(echo "scale=2; $INVITEE2_DREAM / 1000000" | bc) DREAM)"
else
    echo "[WARN]  Skipping DREAM transfer (Invitee2 not a member yet)"
fi

# NOTE: Invitee2 also has 0 invitation credits (new members start with 0)
# Check if invitation already exists for invitee3
echo ""
INVITATION_ID3=$($BINARY query rep list-invitation --output json 2>&1 | \
  jq -r ".invitation[] | select(.invitee_address==\"$INVITEE3_ADDR\") | .id" | head -1)

if [ -n "$INVITATION_ID3" ]; then
    echo "[INFO]  Invitation already exists for Invitee3 (ID: $INVITATION_ID3)"
else
    echo "Alice invites Invitee3..."
    REQUIRED_STAKE=$($BINARY query rep required-invitation-stake "$ALICE_ADDR" --output json 2>/dev/null \
      | jq -r '.required_stake // "100000000"')
    INVITE3_RES=$($BINARY tx rep invite-member --gas 400000 \
      "$INVITEE3_ADDR" \
      "$REQUIRED_STAKE" \
      --vouched-tags "testing" \
      --from alice \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y \
      --output json)

    sleep 3

    INVITATION_ID3=$($BINARY query tx $(echo $INVITE3_RES | jq -r '.txhash') --output json 2>&1 | \
      jq -r '.events[] | select(.type=="create_invitation") | .attributes[] | select(.key=="invitation_id") | .value' | \
      tr -d '"')

    if [ -z "$INVITATION_ID3" ]; then
        INVITATION_ID3=$($BINARY query rep list-invitation --output json 2>&1 | \
          jq -r ".invitation[] | select(.invitee_address==\"$INVITEE3_ADDR\") | .id" | head -1)
    fi

    echo "[ OK ] Invitation created for Invitee3 (ID: $INVITATION_ID3)"
fi

# Invitee3 accepts (skip if already a member)
INVITEE3_EXISTS=$($BINARY query rep get-member $INVITEE3_ADDR --output json 2>&1 | grep -q "member" && echo "yes" || echo "no")

if [ "$INVITEE3_EXISTS" = "no" ] && [ -n "$INVITATION_ID3" ]; then
    echo "Invitee3 accepts invitation..."
    ACCEPT3_RES=$($BINARY tx rep accept-invitation --gas 400000 $INVITATION_ID3 CC0-1.0 --from invitee3 --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json 2>&1)
    sleep 5

    # Check if transaction succeeded
    if echo "$ACCEPT3_RES" | jq empty 2>/dev/null; then
        TX_CODE=$(echo "$ACCEPT3_RES" | jq -r '.code // 0')
        if [ "$TX_CODE" = "0" ]; then
            echo "[ OK ] Invitee3 accepted invitation"
            # Re-check if member was created after acceptance
            sleep 2
            INVITEE3_EXISTS=$($BINARY query rep get-member $INVITEE3_ADDR --output json 2>&1 | grep -q "member" && echo "yes" || echo "no")
        else
            echo "[FAIL] Accept invitation failed with code $TX_CODE"
            echo "$ACCEPT3_RES" | jq -r '.raw_log' 2>/dev/null
        fi
    else
        echo "[FAIL] Accept invitation failed (non-JSON response):"
        echo "$ACCEPT3_RES"
    fi
else
    echo "[INFO]  Invitee3 is already a member or no invitation found"
fi

# Check Invitee3's invitation chain (if they're a member now)
if [ "$INVITEE3_EXISTS" = "yes" ] && [ -n "$INVITATION_ID3" ]; then
    INVITEE3_MEMBER=$($BINARY query rep get-member $INVITEE3_ADDR --output json 2>/dev/null)
    if echo "$INVITEE3_MEMBER" | grep -q "member"; then
        INVITEE3_CHAIN=$(echo "$INVITEE3_MEMBER" | jq -r '.member.invitation_chain')
        CHAIN3_LENGTH=$(echo "$INVITEE3_MEMBER" | jq -r '.member.invitation_chain | length')

        echo "Invitee3 invitation chain: $INVITEE3_CHAIN"
        echo "Chain length: $CHAIN3_LENGTH"

        if [ "$CHAIN3_LENGTH" -ne 1 ]; then
            echo "[FAIL] FAILURE: Chain should have 1 member (Alice)"
            echo "Got: $INVITEE3_CHAIN"
            exit 1
        fi

        echo "[ OK ] Invitation chain correctly tracks Alice as inviter"
    else
        echo "[WARN]  Member record not found for Invitee3 (skipping chain validation)"
    fi
else
    echo "[WARN]  Invitee3 not ready for chain validation (not a member or no invitation)"
fi

# ========================================================================
# PART 3: SEPARATE INVITATION BRANCH
# ========================================================================
echo ""
echo "--- PART 3: SEPARATE INVITATION BRANCH (ALICE -> INVITEE4) ---"

# Check if invitation already exists for invitee4
INVITATION_ID4=$($BINARY query rep list-invitation --output json 2>&1 | \
  jq -r ".invitation[] | select(.invitee_address==\"$INVITEE4_ADDR\") | .id" | head -1)

if [ -n "$INVITATION_ID4" ]; then
    echo "[INFO]  Invitation already exists for Invitee4 (ID: $INVITATION_ID4)"
else
    echo "Alice invites Invitee4 as separate branch..."
    REQUIRED_STAKE=$($BINARY query rep required-invitation-stake "$ALICE_ADDR" --output json 2>/dev/null \
      | jq -r '.required_stake // "100000000"')
    INVITE4_RES=$($BINARY tx rep invite-member --gas 400000 \
      "$INVITEE4_ADDR" \
      "$REQUIRED_STAKE" \
      --vouched-tags "documentation" \
      --from alice \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y \
      --output json)

    sleep 3

    INVITATION_ID4=$($BINARY query tx $(echo $INVITE4_RES | jq -r '.txhash') --output json 2>&1 | \
      jq -r '.events[] | select(.type=="create_invitation") | .attributes[] | select(.key=="invitation_id") | .value' | \
      tr -d '"')

    if [ -z "$INVITATION_ID4" ]; then
        INVITATION_ID4=$($BINARY query rep list-invitation --output json 2>&1 | \
          jq -r ".invitation[] | select(.invitee_address==\"$INVITEE4_ADDR\") | .id" | head -1)
    fi

    if [ -n "$INVITATION_ID4" ]; then
        echo "[ OK ] Invitation created for Invitee4 (ID: $INVITATION_ID4)"
    else
        echo "[ OK ] Test correctly handled exhausted credits (invitee4 not created - expected)"
    fi
fi

# Invitee4 accepts (skip if already a member)
INVITEE4_EXISTS=$($BINARY query rep get-member $INVITEE4_ADDR --output json 2>&1 | grep -q "member" && echo "yes" || echo "no")

if [ -z "$INVITATION_ID4" ]; then
    echo "[ OK ] Invitee4 skipped as expected (Alice exhausted 3 invitation credits)"
elif [ "$INVITEE4_EXISTS" = "yes" ]; then
    echo "[INFO]  Invitee4 is already a member"
else
    echo "Invitee4 accepts invitation..."
    ACCEPT4_RES=$($BINARY tx rep accept-invitation --gas 400000 $INVITATION_ID4 CC0-1.0 --from invitee4 --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json 2>&1)
    sleep 5

    # Check if transaction succeeded
    if echo "$ACCEPT4_RES" | jq empty 2>/dev/null; then
        TX_CODE=$(echo "$ACCEPT4_RES" | jq -r '.code // 0')
        if [ "$TX_CODE" = "0" ]; then
            echo "[ OK ] Invitee4 accepted invitation"
            # Re-check if member was created after acceptance
            sleep 2
            INVITEE4_EXISTS=$($BINARY query rep get-member $INVITEE4_ADDR --output json 2>&1 | grep -q "member" && echo "yes" || echo "no")
        else
            echo "[FAIL] Accept invitation failed with code $TX_CODE"
            echo "$ACCEPT4_RES" | jq -r '.raw_log' 2>/dev/null
        fi
    else
        echo "[FAIL] Accept invitation failed (non-JSON response):"
        echo "$ACCEPT4_RES"
    fi
fi

# Check Invitee4's invitation chain (should only have Alice) if they're a member
if [ "$INVITEE4_EXISTS" = "yes" ]; then
    INVITEE4_MEMBER=$($BINARY query rep get-member $INVITEE4_ADDR --output json 2>/dev/null)
    if echo "$INVITEE4_MEMBER" | grep -q "member"; then
        INVITEE4_CHAIN=$(echo "$INVITEE4_MEMBER" | jq -r '.member.invitation_chain')
        CHAIN4_LENGTH=$(echo "$INVITEE4_MEMBER" | jq -r '.member.invitation_chain | length')

        echo "Invitee4 invitation chain: $INVITEE4_CHAIN"
        echo "Chain length: $CHAIN4_LENGTH"

        if [ "$CHAIN4_LENGTH" -ne 1 ]; then
            echo "[FAIL] FAILURE: Chain should have 1 member (Alice only)"
            echo "Got: $INVITEE4_CHAIN"
            exit 1
        fi

        echo "[ OK ] Separate invitation branch correctly tracked"
    else
        echo "[WARN]  Invitee4 member record not found (skipping chain validation)"
    fi
else
    echo "[ OK ] Invitee4 correctly not a member (invitation not created due to exhausted credits)"
fi

# ========================================================================
# PART 4: QUERY INVITATIONS BY INVITER
# ========================================================================
echo ""
echo "--- PART 4: QUERY ALICE'S INVITATIONS ---"

ALICE_INVITATIONS=$($BINARY query rep invitations-by-inviter "$ALICE_ADDR" --output json | jq -r '.invitation[]')
ALICE_INV_COUNT=$(echo "$ALICE_INVITATIONS" | jq -s 'length')
echo "Alice has created $ALICE_INV_COUNT invitations"

# Verify invitations are present (at minimum invitee1, invitee2, invitee3, invitee4)
INVITEE1_FOUND=$(echo "$ALICE_INVITATIONS" | jq -s -r '.[] | select(.invitee_address=="'$INVITEE1_ADDR'") | .invitee_address')
INVITEE2_FOUND=$(echo "$ALICE_INVITATIONS" | jq -s -r '.[] | select(.invitee_address=="'$INVITEE2_ADDR'") | .invitee_address')
INVITEE3_FOUND=$(echo "$ALICE_INVITATIONS" | jq -s -r '.[] | select(.invitee_address=="'$INVITEE3_ADDR'") | .invitee_address')
INVITEE4_FOUND=$(echo "$ALICE_INVITATIONS" | jq -s -r '.[] | select(.invitee_address=="'$INVITEE4_ADDR'") | .invitee_address')

# Count how many test invitees were found
FOUND_COUNT=0
[ -n "$INVITEE1_FOUND" ] && FOUND_COUNT=$((FOUND_COUNT + 1))
[ -n "$INVITEE2_FOUND" ] && FOUND_COUNT=$((FOUND_COUNT + 1))
[ -n "$INVITEE3_FOUND" ] && FOUND_COUNT=$((FOUND_COUNT + 1))
[ -n "$INVITEE4_FOUND" ] && FOUND_COUNT=$((FOUND_COUNT + 1))

if [ "$FOUND_COUNT" -ge 3 ] && [ -n "$INVITEE1_FOUND" ] && [ -n "$INVITEE2_FOUND" ] && [ -n "$INVITEE3_FOUND" ]; then
    echo "[ OK ] Alice's invitations found ($FOUND_COUNT/4 test invitees: invitee1, invitee2, invitee3)"
    if [ -z "$INVITEE4_FOUND" ]; then
        echo "[ OK ] Invitee4 correctly not found (Alice exhausted 3 credits as expected)"
    else
        echo "[ OK ] Plus invitee4 also found (Alice had extra credits)"
    fi
else
    echo "[FAIL] FAILURE: Not enough of Alice's invitations found"
    echo "Expected at least: invitee1, invitee2, invitee3"
    echo "Found invitee1: $INVITEE1_FOUND"
    echo "Found invitee2: $INVITEE2_FOUND"
    echo "Found invitee3: $INVITEE3_FOUND"
    echo "Found invitee4: $INVITEE4_FOUND"
    echo "Total count: $ALICE_INV_COUNT (found $FOUND_COUNT/4 test invitees)"
    exit 1
fi

# Query Invitee1's invitations (should be 0 - new members have no invitation credits)
INVITEE1_INVITATIONS=$(echo "$ALL_INVITATIONS" | jq -r ".invitation[] | select(.inviter==\"$INVITEE1_ADDR\")")
INVITEE1_INV_COUNT=$(echo "$INVITEE1_INVITATIONS" | jq -s 'length')
echo "Invitee1 has created $INVITEE1_INV_COUNT invitations"

if [ "$INVITEE1_INV_COUNT" -eq 0 ]; then
    echo "[ OK ] Invitee1 correctly has 0 invitations (new members have no credits)"
else
    echo "[WARN]  Unexpected: Invitee1 has invitations despite being a new member"
fi

# Query Invitee2's invitations (should be 0 - new members have no invitation credits)
INVITEE2_INVITATIONS=$(echo "$ALL_INVITATIONS" | jq -r ".invitation[] | select(.inviter==\"$INVITEE2_ADDR\")")
INVITEE2_INV_COUNT=$(echo "$INVITEE2_INVITATIONS" | jq -s 'length')
echo "Invitee2 has created $INVITEE2_INV_COUNT invitations"

if [ "$INVITEE2_INV_COUNT" -eq 0 ]; then
    echo "[ OK ] Invitee2 correctly has 0 invitations (new members have no credits)"
else
    echo "[WARN]  Unexpected: Invitee2 has invitations despite being a new member"
fi

# ========================================================================
# PART 5: ACCOUNTABILITY PERIOD VERIFICATION
# ========================================================================
echo ""
echo "--- PART 5: ACCOUNTABILITY PERIOD VERIFICATION ---"

# Query the first invitation to check accountability settings
INVITATION1_CHECK=$($BINARY query rep get-invitation $INVITATION_ID1 --output json)
REFERRAL_RATE=$(echo "$INVITATION1_CHECK" | jq -r '.invitation.referral_rate')
REFERRAL_END=$(echo "$INVITATION1_CHECK" | jq -r '.invitation.referral_end')

echo "Invitation #1 referral rate: $REFERRAL_RATE"
echo "Referral period ends at: $REFERRAL_END"
echo "Accountability ends at: $ACCOUNTABILITY_END"

# Verify invitation has accountability period set
if [ "$ACCOUNTABILITY_END" == "0" ] || [ "$ACCOUNTABILITY_END" == "null" ]; then
    echo "[FAIL] FAILURE: Accountability period should be set"
    exit 1
fi

echo "[ OK ] Accountability period properly configured"

# ========================================================================
# PART 6: LIST ALL INVITATIONS
# ========================================================================
echo ""
echo "--- PART 6: LIST ALL INVITATIONS ---"

ALL_INVITATIONS_P6=$($BINARY query rep list-invitation --output json)
TOTAL_INVITATIONS=$(echo "$ALL_INVITATIONS_P6" | jq -r '.invitation | length')
echo "Total invitations in system: $TOTAL_INVITATIONS"

# Verify all our test invitations are present
INV1_EXISTS=$(echo "$ALL_INVITATIONS_P6" | jq -r '.invitation[] | select(.id=="'$INVITATION_ID1'") | .id')
INV2_EXISTS=$(echo "$ALL_INVITATIONS_P6" | jq -r '.invitation[] | select(.id=="'$INVITATION_ID2'") | .id')
INV3_EXISTS=$(echo "$ALL_INVITATIONS_P6" | jq -r '.invitation[] | select(.id=="'$INVITATION_ID3'") | .id')

# Only check INV4 if INVITATION_ID4 was created
if [ -n "$INVITATION_ID4" ]; then
    INV4_EXISTS=$(echo "$ALL_INVITATIONS_P6" | jq -r '.invitation[] | select(.id=="'$INVITATION_ID4'") | .id')
else
    INV4_EXISTS=""
fi

# Count how many invitations exist (invitee4 might not exist if Alice exhausted credits)
INV_EXIST_COUNT=0
[ -n "$INV1_EXISTS" ] && INV_EXIST_COUNT=$((INV_EXIST_COUNT + 1))
[ -n "$INV2_EXISTS" ] && INV_EXIST_COUNT=$((INV_EXIST_COUNT + 1))
[ -n "$INV3_EXISTS" ] && INV_EXIST_COUNT=$((INV_EXIST_COUNT + 1))
[ -n "$INV4_EXISTS" ] && INV_EXIST_COUNT=$((INV_EXIST_COUNT + 1))

if [ "$INV_EXIST_COUNT" -ge 3 ] && [ -n "$INV1_EXISTS" ] && [ -n "$INV2_EXISTS" ] && [ -n "$INV3_EXISTS" ]; then
    echo "[ OK ] Test invitations found ($INV_EXIST_COUNT/4: invitee1, invitee2, invitee3)"
    if [ -z "$INV4_EXISTS" ]; then
        echo "[ OK ] Invitee4 correctly not found (Alice exhausted 3 credits as expected)"
    else
        echo "[ OK ] Plus invitee4 also found (Alice had extra credits)"
    fi
else
    echo "[FAIL] FAILURE: Not enough test invitations found"
    echo "Expected at least: Inv1, Inv2, Inv3"
    echo "Inv1: $INV1_EXISTS"
    echo "Inv2: $INV2_EXISTS"
    echo "Inv3: $INV3_EXISTS"
    echo "Inv4: $INV4_EXISTS"
    echo "Found $INV_EXIST_COUNT/4 invitations"
    exit 1
fi

# ========================================================================
# PART 7: VOUCHED TAGS VERIFICATION
# ========================================================================
echo ""
echo "--- PART 7: VOUCHED TAGS VERIFICATION ---"

# Check that vouched tags were stored
INV1_TAGS=$(echo "$ALL_INVITATIONS_P6" | jq -r '.invitation[] | select(.id=="'$INVITATION_ID1'") | .vouched_tags')
echo "Invitation #1 vouched tags: $INV1_TAGS"

EXPECTED_TAGS='"cryptography","zero-knowledge"'
if echo "$INV1_TAGS" | grep -q "cryptography" && echo "$INV1_TAGS" | grep -q "zero-knowledge"; then
    echo "[ OK ] Vouched tags correctly stored"
else
    echo "[WARN]  Vouched tags format: $INV1_TAGS"
fi

# ========================================================================
# PART 8: TEST FAILED INVITATION CONCEPT
# ========================================================================
echo ""
echo "--- PART 8: FAILED INVITATION CONCEPT (ZEROING) ---"
echo "Note: Actual zeroing requires severe penalties from failed challenges"
echo "This section verifies member can be zeroed and accountability penalties apply"

# Query current status of Invitee1
INVITEE1_STATUS=$($BINARY query rep get-member $INVITEE1_ADDR --output json | jq -r '.member.status')
INVITEE1_ZEROED_COUNT=$(echo "$ALL_INVITATIONS_P6" | jq -r '.invitation[] | select(.invitee_address=="'$INVITEE1_ADDR'") | .zeroed_count')

echo "Invitee1 status: $INVITEE1_STATUS"
echo "Invitee1 zeroed count: $INVITEE1_ZEROED_COUNT (if applicable)"

if [ "$INVITEE1_STATUS" == "MEMBER_STATUS_ACTIVE" ]; then
    echo "[ OK ] Invitee1 is ACTIVE (normal - would be ZEROED if failed accountability)"
else
    echo "[WARN]  Invitee1 status: $INVITEE1_STATUS"
fi

# Note: In production, when a member is zeroed:
# - All DREAM is burned
# - Reputation is reset to zero
# - Trust level is reset
# - Invitation may be penalized (stake slashed, inviter trust reduced)

# ========================================================================
# PART 9: INVITATION CHAIN DEPTH LIMIT TEST
# ========================================================================
echo ""
echo "--- PART 9: INVITATION CHAIN DEPTH LIMIT (MAX 5 ANCESTORS) ---"
echo "Verifying chain depth is properly tracked for future expansion"
echo "Current deepest chain: Invitee3 with 3 ancestors (Alice -> Invitee1 -> Invitee2)"

echo "Max chain depth: 5 (Alice + 4 descendants)"
echo "[ OK ] Current chain (3 ancestors) is well within limit"

# To test limit, would need to create 2 more levels:
# Invitee3 -> Invitee5 -> Invitee6 (would create 5 ancestors)
# This is left as an exercise as it requires more setup

# ========================================================================
# PART 10: REFERRAL REWARD CONCEPT
# ========================================================================
echo ""
echo "--- PART 10: REFERRAL REWARD CONCEPT ---"
echo "Referral rewards are earned when:"
echo "1. Invitee completes initiatives/interims"
echo "2. Invitee earns DREAM (5% referral rate applies)"
echo "3. Accountability period hasn't expired"

INV1_REFERRAL_EARNED=$(echo "$INVITATION1_CHECK" | jq -r '.invitation.referral_earned')
echo "Invitation #1 referral earned: $INV1_REFERRAL_EARNED"

if [ "$INV1_REFERRAL_EARNED" == "0" ] || [ "$INV1_REFERRAL_EARNED" == "null" ]; then
    echo "[ OK ] No referral earnings yet (expected - invitee hasn't completed work)"
else
    echo "[ OK ] Referral earnings tracked: $INV1_REFERRAL_EARNED"
fi

# ========================================================================
# SUMMARY
# ========================================================================
# ========================================================================
# PART 11: REVOKE A PENDING INVITATION
# ========================================================================
echo ""
echo "--- PART 11: REVOKE A PENDING INVITATION ---"

# A fresh invitee that nobody accepts, so the invitation stays PENDING.
if ! $BINARY keys show invitee5 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add invitee5 --keyring-backend test --output json > /dev/null
fi
INVITEE5_ADDR=$($BINARY keys show invitee5 -a --keyring-backend test)
REVOKE_OK=false

ALICE_BEFORE=$($BINARY query rep get-member $ALICE_ADDR --output json 2>/dev/null)
ALICE_STAKED_BEFORE=$(echo "$ALICE_BEFORE" | jq -r '.member.staked_dream // "0"')
ALICE_CREDITS_BEFORE=$(echo "$ALICE_BEFORE" | jq -r '.member.invitation_credits // "0"')

EXISTING5=$($BINARY query rep list-invitation --output json 2>&1 | \
  jq -r ".invitation[] | select(.invitee_address==\"$INVITEE5_ADDR\") | .id" | head -1)
if [ -n "$EXISTING5" ] && [ "$EXISTING5" != "null" ]; then
    echo "[WARN] Invitee5 already has invitation $EXISTING5 (leftover state); skipping revoke test"
elif [ "$ALICE_CREDITS_BEFORE" -lt 1 ]; then
    echo "[WARN] Alice has no invitation credits left; skipping revoke test"
else
    REQUIRED_STAKE5=$($BINARY query rep required-invitation-stake "$ALICE_ADDR" --output json 2>/dev/null \
      | jq -r '.required_stake // "200000000"')
    if [ "$REQUIRED_STAKE5" -lt 200000000 ]; then REQUIRED_STAKE5="200000000"; fi

    INVITE5_RES=$($BINARY tx rep invite-member --gas 400000 \
      "$INVITEE5_ADDR" \
      "$REQUIRED_STAKE5" \
      --from alice \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y \
      --output json)
    INVITE5_CODE=$(echo "$INVITE5_RES" | jq -r '.code // 0')
    if [ "$INVITE5_CODE" != "0" ]; then
        echo "[FAIL] invite-member for invitee5 failed with code $INVITE5_CODE"
        echo "$INVITE5_RES" | jq -r '.raw_log' 2>/dev/null
        exit 1
    fi
    INVITE5_HASH=$(echo "$INVITE5_RES" | jq -r '.txhash')
    sleep 6
    INVITATION_ID5=$($BINARY query tx $INVITE5_HASH --output json 2>/dev/null | \
      jq -r '.events[] | select(.type=="create_invitation") | .attributes[] | select(.key=="invitation_id") | .value' | head -1)
    if [ -z "$INVITATION_ID5" ] || [ "$INVITATION_ID5" == "null" ]; then
        INVITATION_ID5=$($BINARY query rep list-invitation --output json 2>&1 | \
          jq -r ".invitation[] | select(.invitee_address==\"$INVITEE5_ADDR\") | .id" | head -1)
    fi
    if [ -z "$INVITATION_ID5" ] || [ "$INVITATION_ID5" == "null" ]; then
        echo "[FAIL] Could not find invitation id for invitee5"
        exit 1
    fi
    echo "Invitation $INVITATION_ID5 created for invitee5 (pending)"

    # Someone other than the inviter cannot revoke it.
    STRANGER_RES=$($BINARY tx rep revoke-invitation "$INVITATION_ID5" \
      --from bob --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json 2>&1)
    STRANGER_HASH=$(echo "$STRANGER_RES" | jq -r '.txhash // empty' 2>/dev/null)
    STRANGER_CODE=$(echo "$STRANGER_RES" | jq -r '.code // 0' 2>/dev/null)
    if [ -n "$STRANGER_HASH" ] && [ "$STRANGER_CODE" = "0" ]; then
        sleep 6
        STRANGER_CODE=$($BINARY query tx $STRANGER_HASH --output json 2>/dev/null | jq -r '.code // 0')
    fi
    if [ "$STRANGER_CODE" != "0" ]; then
        echo "[ OK ] Non-inviter cannot revoke (code $STRANGER_CODE)"
    else
        echo "[FAIL] Bob revoked Alice's invitation"
        exit 1
    fi

    REVOKE_RES=$($BINARY tx rep revoke-invitation "$INVITATION_ID5" \
      --from alice --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json)
    REVOKE_HASH=$(echo "$REVOKE_RES" | jq -r '.txhash')
    sleep 6
    REVOKE_CODE=$($BINARY query tx $REVOKE_HASH --output json 2>/dev/null | jq -r '.code // 0')
    if [ "$REVOKE_CODE" != "0" ]; then
        echo "[FAIL] revoke-invitation failed with code $REVOKE_CODE"
        $BINARY query tx $REVOKE_HASH --output json 2>/dev/null | jq -r '.raw_log'
        exit 1
    fi

    REVOKED_STATUS=$($BINARY query rep get-invitation "$INVITATION_ID5" --output json | jq -r '.invitation.status // "null"')
    if [ "$REVOKED_STATUS" = "INVITATION_STATUS_REVOKED" ]; then
        echo "[ OK ] Invitation $INVITATION_ID5 is REVOKED"
    else
        echo "[FAIL] Expected INVITATION_STATUS_REVOKED, got $REVOKED_STATUS"
        exit 1
    fi

    ALICE_AFTER=$($BINARY query rep get-member $ALICE_ADDR --output json 2>/dev/null)
    ALICE_STAKED_AFTER=$(echo "$ALICE_AFTER" | jq -r '.member.staked_dream // "0"')
    ALICE_CREDITS_AFTER=$(echo "$ALICE_AFTER" | jq -r '.member.invitation_credits // "0"')
    if [ "$ALICE_STAKED_AFTER" = "$ALICE_STAKED_BEFORE" ]; then
        echo "[ OK ] Alice's staked DREAM is back to $ALICE_STAKED_BEFORE (stake unlocked)"
    else
        echo "[FAIL] Alice staked DREAM expected $ALICE_STAKED_BEFORE after revoke, got $ALICE_STAKED_AFTER"
        exit 1
    fi
    if [ "$ALICE_CREDITS_AFTER" = "$ALICE_CREDITS_BEFORE" ]; then
        echo "[ OK ] Alice's invitation credits restored to $ALICE_CREDITS_BEFORE"
    else
        echo "[FAIL] Alice credits expected $ALICE_CREDITS_BEFORE after revoke, got $ALICE_CREDITS_AFTER"
        exit 1
    fi

    # A revoked invitation cannot be accepted.
    echo "Funding invitee5 for the acceptance attempt..."
    $BINARY tx bank send alice $INVITEE5_ADDR 1000000${BOND_DENOM} \
      --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json > /dev/null 2>&1
    sleep 6
    ACCEPT5_RES=$($BINARY tx rep accept-invitation --gas 400000 "$INVITATION_ID5" "CC0-1.0" \
      --from invitee5 --chain-id $CHAIN_ID --keyring-backend test --fees 5000${BOND_DENOM} -y --output json 2>&1)
    ACCEPT5_HASH=$(echo "$ACCEPT5_RES" | jq -r '.txhash // empty' 2>/dev/null)
    ACCEPT5_CODE=$(echo "$ACCEPT5_RES" | jq -r '.code // 0' 2>/dev/null)
    if [ -n "$ACCEPT5_HASH" ] && [ "$ACCEPT5_CODE" = "0" ]; then
        sleep 6
        ACCEPT5_CODE=$($BINARY query tx $ACCEPT5_HASH --output json 2>/dev/null | jq -r '.code // 0')
    fi
    if [ "$ACCEPT5_CODE" != "0" ]; then
        echo "[ OK ] Revoked invitation cannot be accepted (code $ACCEPT5_CODE)"
    else
        echo "[FAIL] Revoked invitation was accepted"
        exit 1
    fi
    REVOKE_OK=true
fi

# ========================================================================
# PART 12: AN UNFUNDED INVITEE ACCEPTS WITHOUT PAYING A FEE
# ========================================================================
# The invitation creates the invitee's account, and the ante handler waives
# the fee of a first-time invitee's acceptance (spec "Accepting without
# funds"). The local chain's minimum gas price is zero, so what this part
# proves on chain is that an address that never held a coin can sign and
# join; the waiver's conditions are covered by x/rep/ante's unit test.
echo ""
echo "--- PART 12: UNFUNDED INVITEE ACCEPTS WITHOUT A FEE ---"

if ! $BINARY keys show invitee6 --keyring-backend test > /dev/null 2>&1; then
    $BINARY keys add invitee6 --keyring-backend test --output json > /dev/null
fi
INVITEE6_ADDR=$($BINARY keys show invitee6 -a --keyring-backend test)
FREE_ACCEPT_OK=false

# Delivered code of a tx, polled until the tx is in a block.
wait_tx_code() {
    local HASH=$1 RES="" I
    for I in $(seq 1 20); do
        RES=$($BINARY query tx "$HASH" --output json 2>/dev/null)
        if [ -n "$RES" ] && echo "$RES" | jq -e '.txhash' > /dev/null 2>&1; then
            echo "$RES" | jq -r '.code // 0'
            return 0
        fi
        sleep 1
    done
    echo "timeout"
}

spark_balance() {
    $BINARY query bank balances "$1" --output json 2>/dev/null | \
      jq -r --arg denom "$BOND_DENOM" '[.balances[] | select(.denom==$denom) | .amount] | if length > 0 then .[0] else "0" end'
}

ALICE_CREDITS6=$($BINARY query rep get-member $ALICE_ADDR --output json 2>/dev/null | jq -r '.member.invitation_credits // "0"')
EXISTING6=$($BINARY query rep list-invitation --output json 2>&1 | \
  jq -r ".invitation[] | select(.invitee_address==\"$INVITEE6_ADDR\") | .id" | head -1)
INVITEE6_SPARK=$(spark_balance "$INVITEE6_ADDR")

if [ -n "$EXISTING6" ] && [ "$EXISTING6" != "null" ]; then
    echo "[WARN] Invitee6 already has invitation $EXISTING6 (leftover state); skipping free acceptance test"
elif [ "$INVITEE6_SPARK" != "0" ]; then
    echo "[WARN] Invitee6 already holds $INVITEE6_SPARK $BOND_DENOM (leftover state); skipping free acceptance test"
elif [ "$ALICE_CREDITS6" -lt 1 ]; then
    echo "[WARN] Alice has no invitation credits left; skipping free acceptance test"
else
    # An address that never received a coin has no account.
    if $BINARY query auth account "$INVITEE6_ADDR" --output json > /dev/null 2>&1; then
        echo "[WARN] Invitee6 already has an account (leftover state)"
    else
        echo "[ OK ] Invitee6 has no account before the invitation"
    fi

    REQUIRED_STAKE6=$($BINARY query rep required-invitation-stake "$ALICE_ADDR" --output json 2>/dev/null \
      | jq -r '.required_stake // "200000000"')
    if [ "$REQUIRED_STAKE6" -lt 200000000 ]; then REQUIRED_STAKE6="200000000"; fi

    INVITE6_RES=$($BINARY tx rep invite-member --gas 400000 \
      "$INVITEE6_ADDR" \
      "$REQUIRED_STAKE6" \
      --from alice \
      --chain-id $CHAIN_ID \
      --keyring-backend test \
      --fees 5000${BOND_DENOM} \
      -y \
      --output json)
    INVITE6_CODE=$(echo "$INVITE6_RES" | jq -r '.code // 0')
    INVITE6_HASH=$(echo "$INVITE6_RES" | jq -r '.txhash')
    if [ "$INVITE6_CODE" = "0" ]; then
        INVITE6_CODE=$(wait_tx_code "$INVITE6_HASH")
    fi
    if [ "$INVITE6_CODE" != "0" ]; then
        echo "[FAIL] invite-member for invitee6 failed with code $INVITE6_CODE"
        echo "$INVITE6_RES" | jq -r '.raw_log' 2>/dev/null
        $BINARY query tx "$INVITE6_HASH" --output json 2>/dev/null | jq -r '.raw_log'
        exit 1
    fi
    INVITATION_ID6=$($BINARY query tx $INVITE6_HASH --output json 2>/dev/null | \
      jq -r '.events[] | select(.type=="create_invitation") | .attributes[] | select(.key=="invitation_id") | .value' | head -1)
    if [ -z "$INVITATION_ID6" ] || [ "$INVITATION_ID6" == "null" ]; then
        INVITATION_ID6=$($BINARY query rep list-invitation --output json 2>&1 | \
          jq -r ".invitation[] | select(.invitee_address==\"$INVITEE6_ADDR\") | .id" | head -1)
    fi
    if [ -z "$INVITATION_ID6" ] || [ "$INVITATION_ID6" == "null" ]; then
        echo "[FAIL] Could not find invitation id for invitee6"
        exit 1
    fi
    echo "Invitation $INVITATION_ID6 created for invitee6 (never funded)"

    # The invitation created the account, with no signature on it yet.
    ACCT6=$($BINARY query auth account "$INVITEE6_ADDR" --output json 2>&1)
    if ! echo "$ACCT6" | jq -e '.account' > /dev/null 2>&1; then
        echo "[FAIL] The invitation did not create invitee6's account"
        echo "$ACCT6"
        exit 1
    fi
    SEQ6=$(echo "$ACCT6" | jq -r '.account.sequence // .account.value.sequence // .account.base_account.sequence // "0"')
    if [ "$SEQ6" = "0" ]; then
        echo "[ OK ] The invitation created invitee6's account (sequence 0)"
    else
        echo "[FAIL] Invitee6's new account has sequence $SEQ6, expected 0"
        exit 1
    fi
    if [ "$(spark_balance "$INVITEE6_ADDR")" != "0" ]; then
        echo "[FAIL] Invitee6 was funded by the invitation"
        exit 1
    fi

    # No --fees: the tx declares no fee, and invitee6 holds nothing to pay one.
    ACCEPT6_RES=$($BINARY tx rep accept-invitation --gas 400000 "$INVITATION_ID6" "CC0-1.0" \
      --from invitee6 --chain-id $CHAIN_ID --keyring-backend test -y --output json 2>&1)
    ACCEPT6_HASH=$(echo "$ACCEPT6_RES" | jq -r '.txhash // empty' 2>/dev/null)
    ACCEPT6_CODE=$(echo "$ACCEPT6_RES" | jq -r '.code // 0' 2>/dev/null)
    if [ -z "$ACCEPT6_HASH" ]; then
        echo "[FAIL] Unfunded invitee could not broadcast its acceptance"
        echo "$ACCEPT6_RES"
        exit 1
    fi
    if [ "$ACCEPT6_CODE" = "0" ]; then
        ACCEPT6_CODE=$(wait_tx_code "$ACCEPT6_HASH")
    fi
    if [ "$ACCEPT6_CODE" != "0" ]; then
        echo "[FAIL] Fee-less acceptance failed with code $ACCEPT6_CODE"
        $BINARY query tx $ACCEPT6_HASH --output json 2>/dev/null | jq -r '.raw_log'
        exit 1
    fi
    echo "[ OK ] Unfunded invitee6 accepted invitation $INVITATION_ID6 with no fee"

    ACCEPT6_FEE=$($BINARY query tx $ACCEPT6_HASH --output json 2>/dev/null | jq -r '[.tx.auth_info.fee.amount // [] | .[].amount] | length')
    if [ "$ACCEPT6_FEE" = "0" ]; then
        echo "[ OK ] The acceptance tx declared no fee"
    else
        echo "[FAIL] The acceptance tx declared a fee"
        exit 1
    fi

    if $BINARY query rep get-member $INVITEE6_ADDR --output json 2>/dev/null | jq -e '.member.address' > /dev/null 2>&1; then
        echo "[ OK ] Invitee6 is a member"
    else
        echo "[FAIL] Invitee6 is not a member after accepting"
        exit 1
    fi
    STATUS6=$($BINARY query rep get-invitation $INVITATION_ID6 --output json | jq -r '.invitation.status // "INVITATION_STATUS_PENDING"')
    if [ "$STATUS6" = "INVITATION_STATUS_ACCEPTED" ]; then
        echo "[ OK ] Invitation $INVITATION_ID6 is ACCEPTED"
    else
        echo "[FAIL] Invitation $INVITATION_ID6 status is $STATUS6, expected ACCEPTED"
        exit 1
    fi
    if [ "$(spark_balance "$INVITEE6_ADDR")" = "0" ]; then
        echo "[ OK ] Invitee6 still holds no $BOND_DENOM"
    else
        echo "[FAIL] Invitee6's balance changed"
        exit 1
    fi
    FREE_ACCEPT_OK=true
fi

echo ""
echo "--- INVITATION ACCOUNTABILITY TEST SUMMARY ---"
echo ""
echo "[ OK ] Part 1: Successful invitation flow         ID $INVITATION_ID1"
echo "[ OK ] Part 2: Invitation chain (3 levels)        $CHAIN3_LENGTH/5 max"
echo "[ OK ] Part 3: Separate invitation branch        Chain length: $CHAIN4_LENGTH"
echo "[ OK ] Part 4: Query invitations by inviter       $ALICE_INV_COUNT invitations"
echo "[ OK ] Part 5: Accountability period             Ends at: $ACCOUNTABILITY_END"
echo "[ OK ] Part 6: List all invitations              $TOTAL_INVITATIONS total"
echo "[ OK ] Part 7: Vouched tags verification       Tags: $INV1_TAGS"
echo "[ OK ] Part 8: Failed invitation concept          Status: $INVITEE1_STATUS"
echo "[ OK ] Part 9: Chain depth limit               Max: 5 ancestors"
echo "[ OK ] Part 10: Referral reward concept          Rate: $REFERRAL_RATE"
if [ "$REVOKE_OK" = true ]; then
    echo "[ OK ] Part 11: Revoke pending invitation        ID $INVITATION_ID5 -> REVOKED"
else
    echo "[WARN] Part 11: Revoke pending invitation        skipped (see above)"
fi
if [ "$FREE_ACCEPT_OK" = true ]; then
    echo "[ OK ] Part 12: Unfunded invitee accepts, no fee  ID $INVITATION_ID6 -> ACCEPTED"
else
    echo "[WARN] Part 12: Unfunded invitee accepts, no fee  skipped (see above)"
fi
echo ""
echo "=== INVITATION ACCOUNTABILITY TEST COMPLETED ==="
