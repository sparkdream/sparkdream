#!/bin/bash
# x/artifact: a body other than the Commons ones inscribes an image, owns a
# class that names it, and issues and revokes a badge, all by proposal. Every council and standing committee holds the artifact issuer
# messages and MsgInscribe in its x/commons allowlist (ArtifactIssuerMsgs),
# and pays the fees from its own policy address. The Technical Governance
# Committee is the hardest case: its other permissions are membership only
# and it has no treasury share, so it must be funded first.

echo "--- TESTING ARTIFACT: A COMMITTEE INSCRIBES, OWNS A CLASS, ISSUES AND REVOKES ---"
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
source "$SCRIPT_DIR/_common.sh"
source "$SCRIPT_DIR/../lib/ops_committee.sh"

WORK=$(mktemp -d)
trap 'rm -f "$WORK"/*; rmdir "$WORK"' EXIT

# A small JPEG inside the storage file profile; the scan bytes are random,
# so every run inscribes a file the chain has not seen (inscription_test.sh).
make_jpeg() {
    local scan
    scan=$(od -An -v -tx1 -N24 /dev/urandom | tr ' ' '\n' | grep -v '^$' | sed 's/^ff$/fe/' | sed 's/^/\\x/' | tr -d '\n')
    printf '\xff\xd8\xff\xdb\x00\x04\x00\x01' > "$1"
    printf '\xff\xc0\x00\x0b\x08\x00\x10\x00\x20\x01\x01\x11\x00' >> "$1"
    printf '\xff\xc4\x00\x04\x00\x00\xff\xda\x00\x08\x01\x01\x00\x00\x3f\x00' >> "$1"
    printf "$scan" >> "$1"
    printf '\xff\xd9' >> "$1"
}

policy_of() {
    $BINARY query commons get-group "$1" --output json 2>/dev/null | jq -r '.group.policy_address // empty'
}

# committee_exec <committee> <msg json> [signer field]: the committee
# executes one message signed by its policy (field "creator" unless named)
# through a proposal.
committee_exec() {
    local saved=$OPS_COMMITTEE_NAME rc
    OPS_COMMITTEE_NAME=$1
    ops_committee_exec "$2" "${3:-creator}"
    rc=$?
    OPS_COMMITTEE_NAME=$saved
    return $rc
}

echo ""
echo "=== Every council and committee holds the messages ==="
for BODY in "Commons Council" "Technical Council" "Ecosystem Council" \
    "Commons Operations Committee" "Technical Operations Committee" "Ecosystem Operations Committee" \
    "Commons Governance Committee" "Technical Governance Committee" "Ecosystem Governance Committee"; do
    POLICY=$(policy_of "$BODY")
    HELD=$($BINARY query commons get-policy-permissions "$POLICY" --output json 2>/dev/null | jq -r \
        '[.policy_permissions.allowed_messages[] | select(. == "/sparkdream.artifact.v1.MsgInscribe" or . == "/sparkdream.artifact.v1.MsgCreateClass")] | length')
    check "$BODY may inscribe and create a class" "${HELD:-0}" "2"
done
BOARD=$(policy_of "Commons Supervisory Board")
HELD=$($BINARY query commons get-policy-permissions "$BOARD" --output json 2>/dev/null | jq -r \
    '[.policy_permissions.allowed_messages[]? | select(startswith("/sparkdream.artifact.v1."))] | length')
check "the Supervisory Board holds no artifact message" "${HELD:-0}" "0"

COMMITTEE="Technical Governance Committee"
POLICY=$(policy_of "$COMMITTEE")
PARAMS=$(q params | jq '.params')
FEE_PER_BYTE=$(echo "$PARAMS" | jq -r '.inscription_fee_per_byte')
CLASS_FEE=$(echo "$PARAMS" | jq -r '.class_creation_fee')
DEPOSIT=$(echo "$PARAMS" | jq -r '.token_deposit')

make_jpeg "$WORK/zenith.jpg"
HASH=$(sha256sum "$WORK/zenith.jpg" | cut -d' ' -f1)
SIZE=$(stat -c %s "$WORK/zenith.jpg")
INSCRIBE=$(jq -nc --arg d "$(base64 -w0 "$WORK/zenith.jpg")" --arg l "$LICENSE" \
    '{"@type":"/sparkdream.artifact.v1.MsgInscribe",content_type:"image/jpeg",data:$d,accepted_content_license:$l}')

echo ""
echo "=== The committee pays from its own address ==="
check "the committee starts with no SPARK" "$(balance "$POLICY")" "0"
if committee_exec "$COMMITTEE" "$INSCRIBE"; then
    fail "a committee with no SPARK cannot pay the inscription fee (unexpectedly executed)"
elif echo "$OPS_COMMITTEE_ERROR" | grep -qi "insufficient"; then
    pass "a committee with no SPARK cannot pay the inscription fee"
else
    fail "a committee with no SPARK cannot pay the inscription fee -- wrong error: $OPS_COMMITTEE_ERROR"
fi
# A query for a record that does not exist fails and prints nothing.
FOUND=$(q inscription-by-hash "$HASH" | jq -r '.inscription.id // empty')
check "nothing was inscribed" "${FOUND:-none}" "none"

FUND=$((SIZE * FEE_PER_BYTE + CLASS_FEE + DEPOSIT))
RES=$($BINARY tx bank send alice "$POLICY" "${FUND}${BOND_DENOM}" --chain-id "$CHAIN_ID" --keyring-backend test \
    --fees 5000"$BOND_DENOM" -y --output json 2>&1)
wait_for_tx "$(echo "$RES" | jq -r '.txhash // empty')" > /dev/null
check "alice sends the committee the two fees and one token deposit" "$(balance "$POLICY")" "$FUND"

echo ""
echo "=== The committee inscribes ==="
if committee_exec "$COMMITTEE" "$INSCRIBE"; then
    pass "the committee inscribes an image by proposal"
else
    fail "the committee inscribes an image by proposal -- $OPS_COMMITTEE_ERROR"
fi
INS=$(q inscription-by-hash "$HASH" | jq '.inscription')
INS_ID=$(echo "$INS" | jq -r '.id // empty')
check "the record names the committee as inscriber" "$(echo "$INS" | jq -r '.inscriber')" "$POLICY"
check "the fee came out of the committee's address" "$(balance "$POLICY")" "$((CLASS_FEE + DEPOSIT))"
check "the body is served" \
    "$(q inscription-body "$INS_ID" | jq -r '.data' | base64 -d | sha256sum | cut -d' ' -f1)" "$HASH"

echo ""
echo "=== The committee owns a class that names it ==="
URI="inscription:$INS_ID"
CREATE=$(jq -nc --arg u "$URI" --arg h "$HASH" --arg l "$LICENSE" \
    '{"@type":"/sparkdream.artifact.v1.MsgCreateClass",name:"Zenith Milestone",symbol:"ZMS",uri:$u,uri_hash:$h,
      flags:{burn_authorization:"BURN_AUTHORIZATION_HOLDER_OR_ISSUER"},accepted_content_license:$l}')
if committee_exec "$COMMITTEE" "$CREATE"; then
    pass "the committee creates a class by proposal"
else
    fail "the committee creates a class by proposal -- $OPS_COMMITTEE_ERROR"
fi
CLASS_ID=$(echo "$OPS_COMMITTEE_TX" | jq -r \
    '[.events[] | select(.type=="artifact_class_created") | .attributes[] | select(.key=="class_id") | .value] | first // empty')
CLASS=$(q class "$CLASS_ID" | jq '.class.class')
check "the committee owns the class" "$(echo "$CLASS" | jq -r '.owner')" "$POLICY"
check "the class names the committee's inscription" "$(echo "$CLASS" | jq -r '.uri')" "$URI"
check "the class fee came out of the committee's address" "$(balance "$POLICY")" "$DEPOSIT"

echo ""
echo "=== The committee issues a badge and revokes it ==="
MINT=$(jq -nc --arg c "$CLASS_ID" --arg r "$BOB_ADDR" --arg u "$URI" --arg h "$HASH" --arg l "$LICENSE" \
    '{"@type":"/sparkdream.artifact.v1.MsgMint",class_id:$c,accepted_content_license:$l,
      entries:[{recipient:$r,metadata:{name:"milestone-1",uri:$u,uri_hash:$h}}]}')
if committee_exec "$COMMITTEE" "$MINT" minter; then
    pass "the committee mints a badge to bob by proposal"
else
    fail "the committee mints a badge to bob by proposal -- $OPS_COMMITTEE_ERROR"
fi
TOKEN=$(q token "$CLASS_ID" 1 | jq '.token.token')
check "bob holds the badge" "$(echo "$TOKEN" | jq -r '.owner')" "$BOB_ADDR"
check "the badge names the committee's inscription" "$(echo "$TOKEN" | jq -r '.metadata.uri')" "$URI"
check "the deposit came out of the committee's address" "$(balance "$POLICY")" "0"
expect_fail "the badge cannot be transferred" "not transferable" \
    transfer --entries "{\"class_id\":\"$CLASS_ID\",\"token_id\":\"1\",\"recipient\":\"$CAROL_ADDR\"}" --from bob
expect_fail "a member cannot revoke the committee's badge" "owner|unauthorized|not the" \
    revoke "$CLASS_ID" --token-ids 1 --reason "not mine to revoke" --from alice

BOB_B=$(balance "$BOB_ADDR")
REVOKE=$(jq -nc --arg c "$CLASS_ID" \
    '{"@type":"/sparkdream.artifact.v1.MsgRevoke",class_id:$c,token_ids:["1"],reason:"milestone withdrawn"}')
if committee_exec "$COMMITTEE" "$REVOKE" owner; then
    pass "the committee revokes the badge by proposal"
else
    fail "the committee revokes the badge by proposal -- $OPS_COMMITTEE_ERROR"
fi
FOUND=$(q token "$CLASS_ID" 1 | jq -r '.token.token.owner // empty')
check "the badge is gone" "${FOUND:-none}" "none"
check "the deposit goes to the holder, not the committee" "$(( $(balance "$BOB_ADDR") - BOB_B ))" "$DEPOSIT"
check "the committee is left with nothing" "$(balance "$POLICY")" "0"
check "the inscription outlives the badge" \
    "$(q inscription-body "$INS_ID" | jq -r '.data' | base64 -d | sha256sum | cut -d' ' -f1)" "$HASH"

finish
