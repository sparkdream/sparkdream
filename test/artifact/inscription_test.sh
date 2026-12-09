#!/bin/bash
# x/artifact: inscriptions. A member stores an image file on chain, classes
# and tokens name it with the uri inscription:<id>, the bytes are served by
# one query only, and nothing on chain hides or deletes them. (A node's own
# takedown list, which only changes what that node serves, is covered by the
# keeper unit tests: it needs a node restart.)

echo "--- TESTING ARTIFACT: INSCRIPTIONS ---"
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
source "$SCRIPT_DIR/_common.sh"

WORK=$(mktemp -d)
trap 'rm -f "$WORK"/*; rmdir "$WORK"' EXIT

# make_jpeg <path>: writes a small JPEG inside the storage file profile
# (SOI, DQT, a one-component baseline frame, DHT, one scan, EOI). The scan
# bytes are random, so every run inscribes a file the chain has not seen:
# an inscription is unique by hash and can never be deleted.
make_jpeg() {
    local scan
    scan=$(od -An -v -tx1 -N24 /dev/urandom | tr ' ' '\n' | grep -v '^$' | sed 's/^ff$/fe/' | sed 's/^/\\x/' | tr -d '\n')
    printf '\xff\xd8\xff\xdb\x00\x04\x00\x01' > "$1"
    printf '\xff\xc0\x00\x0b\x08\x00\x10\x00\x20\x01\x01\x11\x00' >> "$1"
    printf '\xff\xc4\x00\x04\x00\x00\xff\xda\x00\x08\x01\x01\x00\x00\x3f\x00' >> "$1"
    printf "$scan" >> "$1"
    printf '\xff\xd9' >> "$1"
}

make_jpeg "$WORK/aurora.jpg"
HASH=$(sha256sum "$WORK/aurora.jpg" | cut -d' ' -f1)
SIZE=$(stat -c %s "$WORK/aurora.jpg")
PARAMS=$(q params | jq '.params')
FEE_PER_BYTE=$(echo "$PARAMS" | jq -r '.inscription_fee_per_byte')

echo ""
echo "=== Inscribe ==="
expect_fail "a non-member cannot inscribe" "trust" inscribe "$WORK/aurora.jpg" "$LICENSE" --from artifact_outsider

# The command refuses a file outside the profile before anything is sent.
printf 'not an image' > "$WORK/bad.png"
OUT=$($BINARY tx artifact inscribe "$WORK/bad.png" "$LICENSE" --from bob --chain-id "$CHAIN_ID" --keyring-backend test -y 2>&1)
if echo "$OUT" | grep -qi "cannot be inscribed"; then
    pass "a file outside the profile is refused by the command"
else
    fail "a file outside the profile is refused by the command -- $(echo "$OUT" | head -c 200)"
fi

BOB_BEFORE=$(balance "$BOB_ADDR")
expect_fail "the license is stated by the sender, not assumed" "accepted-content-license" inscribe "$WORK/aurora.jpg" "CC-BY-4.0" --from bob
expect_ok "bob inscribes a JPEG" inscribe "$WORK/aurora.jpg" "$LICENSE" --from bob
INS_ID=$(tx_event inscription_id artifact_inscribed)
check "the per-byte fee is burned (plus gas)" "$((BOB_BEFORE - $(balance "$BOB_ADDR")))" "$((SIZE * FEE_PER_BYTE + 60000))"

INS=$(q inscription "$INS_ID" | jq '.inscription')
check "inscriber recorded" "$(echo "$INS" | jq -r '.inscriber')" "$BOB_ADDR"
check "content type recorded" "$(echo "$INS" | jq -r '.content_type')" "image/jpeg"
check "hash recorded" "$(echo "$INS" | jq -r '.hash')" "$HASH"
check "size recorded" "$(echo "$INS" | jq -r '.byte_size')" "$SIZE"
check "dimensions read from the header" "$(echo "$INS" | jq -r '"\(.width)x\(.height)"')" "32x16"

BODY=$(q inscription-body "$INS_ID")
check "the body query returns the file" "$(echo "$BODY" | jq -r '.data' | base64 -d | sha256sum | cut -d' ' -f1)" "$HASH"
check "body not withheld" "$(echo "$BODY" | jq -r '.withheld // false')" "false"
check "found by hash" "$(q inscription-by-hash "$HASH" | jq -r '.inscription.id')" "$INS_ID"
check "listed under the inscriber" \
    "$(q inscriptions-by-inscriber "$BOB_ADDR" | jq -r --arg id "$INS_ID" '[.inscriptions[] | select(.id==$id)] | length')" "1"
check "listed among all inscriptions" \
    "$(q inscriptions | jq -r --arg id "$INS_ID" '[.inscriptions[] | select(.id==$id)] | length')" "1"

expect_fail "the same file cannot be inscribed twice" "already inscribed" inscribe "$WORK/aurora.jpg" "$LICENSE" --from carol

echo ""
echo "=== Naming an inscription ==="
URI="inscription:$INS_ID"
expect_ok "carol's class names bob's inscription as its cover" create-class "Zenith Portraits" "$LICENSE" \
    --flags '{"transferable":true,"token_metadata_mutable":true}' --uri "$URI" --uri-hash "$HASH" --from carol
CLASS_ID=$(tx_event class_id artifact_class_created)
check "class uri stored" "$(q class "$CLASS_ID" | jq -r '.class.class.uri')" "$URI"
expect_ok "a token names the inscription" mint "$CLASS_ID" "$LICENSE" \
    --entries "{\"metadata\":{\"name\":\"p1\",\"uri\":\"$URI\"}}" --from carol
check "token uri stored" "$(q token "$CLASS_ID" 1 | jq -r '.token.token.metadata.uri')" "$URI"
expect_fail "an unknown inscription cannot be named" "inscription not found" mint "$CLASS_ID" "$LICENSE" \
    --entries '{"metadata":{"name":"p2","uri":"inscription:99999999"}}' --from carol
expect_fail "only inscription:<id> is accepted" "inscription:<id>" mint "$CLASS_ID" "$LICENSE" \
    --entries '{"metadata":{"name":"p2","uri":"inscription://1"}}' --from carol
expect_fail "a uri_hash must be the inscription's" "uri_hash" mint "$CLASS_ID" "$LICENSE" \
    --entries "{\"metadata\":{\"name\":\"p2\",\"uri\":\"$URI\",\"uri_hash\":\"$(printf x | sha256sum | cut -d' ' -f1)\"}}" --from carol
# A schedule is written at mint and fixed from then on: its stages are checked too.
LATER=$(( $(block_time_unix) + 3600 ))
expect_fail "a schedule stage cannot name an unknown inscription" "inscription not found" mint "$CLASS_ID" "$LICENSE" \
    --entries "{\"metadata\":{\"name\":\"p2\"},\"schedule\":[{\"from_time\":\"$LATER\",\"metadata\":{\"name\":\"later\",\"uri\":\"inscription:99999999\"}}]}" --from carol
expect_ok "a schedule stage names the inscription" mint "$CLASS_ID" "$LICENSE" \
    --entries "{\"metadata\":{\"name\":\"p2\"},\"schedule\":[{\"from_time\":\"$LATER\",\"metadata\":{\"name\":\"later\",\"uri\":\"$URI\"}}]}" --from carol

echo ""
echo "=== Nobody hides or deletes an inscription ==="
# The chain has no message that withholds or removes one
# (no_moderation_test.sh covers the retired hide messages).
expect_ok "the token is edited and names the inscription again" update-token "$CLASS_ID" 1 \
    --metadata "{\"name\":\"p1\",\"description\":\"edited\",\"uri\":\"$URI\",\"uri_hash\":\"$HASH\"}" --from carol
check "the edit is stored" "$(q token "$CLASS_ID" 1 | jq -r '.token.token.metadata.description')" "edited"
BODY=$(q inscription-body "$INS_ID")
check "body still served" "$(echo "$BODY" | jq -r '.data' | base64 -d | sha256sum | cut -d' ' -f1)" "$HASH"
check "body not withheld" "$(echo "$BODY" | jq -r '.withheld // false')" "false"

echo ""
echo "=== The switch ==="
OP=$(echo "$PARAMS" | jq -c '{class_creation_fee, token_deposit, inbox_fee, pending_ttl, max_listing_duration,
    max_pending_per_pair, max_inbox_per_recipient, max_expirations_per_block, market_enabled, public_mint_enabled,
    renderers_enabled, inscription_fee_per_byte, inscriptions_enabled}')
make_jpeg "$WORK/zenith.jpg"
expect_ok "alice (Ops Committee) switches inscriptions off" \
    update-operational-params --operational-params "$(echo "$OP" | jq -c '.inscriptions_enabled = false')" --from alice
expect_fail "inscribing is refused while off" "disabled" inscribe "$WORK/zenith.jpg" "$LICENSE" --from bob
expect_fail "the fee cannot be zeroed" "inscription_fee_per_byte" \
    update-operational-params --operational-params "$(echo "$OP" | jq -c '.inscription_fee_per_byte = "0"')" --from alice
expect_ok "alice restores the operational params" update-operational-params --operational-params "$OP" --from alice
expect_ok "inscribing works again" inscribe "$WORK/zenith.jpg" "$LICENSE" --from bob

finish
