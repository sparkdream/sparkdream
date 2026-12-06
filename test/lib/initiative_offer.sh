#!/bin/bash
# Accepting an initiative offer.
#
# `assign-initiative <id> <addr>` signed by anyone but <addr> (the project's
# creator, an admin, an Operations Committee member) no longer assigns: it
# offers. The initiative stays OPEN, reserved for <addr>, until that member
# takes it with the same command signed by their own key. Scripts that have
# alice hand work to a fixture account call this right after her tx.
#
# accept_initiative_offer <initiative-id> <assignee-address> [key-name]
#
#   Waits for the offer to land (the caller need not sleep first), accepts
#   it from the assignee's key and waits until the initiative is ASSIGNED.
#   The key name is looked up in the test keyring when not given.
#   Returns 1 when no offer to that address appears (the offering tx was
#   refused) or the acceptance fails; the reason is printed on stderr.
#
# Reads BINARY, CHAIN_ID and BOND_DENOM from the calling script.
accept_initiative_offer() {
    local init_id=$1 addr=$2 key=${3:-} offered="" status="" res code i
    init_id=${init_id//\"/}

    for i in $(seq 1 20); do
        offered=$($BINARY query rep get-initiative "$init_id" --output json 2>/dev/null | jq -r '.initiative.offered_to // ""')
        [ "$offered" == "$addr" ] && break
        sleep 1
    done
    if [ "$offered" != "$addr" ]; then
        echo "  accept_initiative_offer: initiative $init_id is not offered to $addr" >&2
        return 1
    fi

    if [ -z "$key" ]; then
        key=$($BINARY keys list --keyring-backend test --output json 2>/dev/null | jq -r --arg a "$addr" '.[] | select(.address == $a) | .name' | head -1)
    fi
    if [ -z "$key" ]; then
        echo "  accept_initiative_offer: no key in the test keyring for $addr" >&2
        return 1
    fi

    res=$($BINARY tx rep assign-initiative "$init_id" "$addr" --from "$key" \
        --chain-id "$CHAIN_ID" --keyring-backend test --gas 400000 --fees 5000${BOND_DENOM} -y --output json 2>&1)
    code=$(echo "$res" | jq -r '.code // 0' 2>/dev/null)
    if [ "$code" != "0" ]; then
        echo "  accept_initiative_offer: $key could not accept initiative $init_id: $(echo "$res" | jq -r '.raw_log // empty' 2>/dev/null)" >&2
        return 1
    fi
    for i in $(seq 1 20); do
        status=$($BINARY query rep get-initiative "$init_id" --output json 2>/dev/null | jq -r '.initiative.status // ""')
        [ "$status" == "INITIATIVE_STATUS_ASSIGNED" ] && return 0
        sleep 1
    done
    echo "  accept_initiative_offer: initiative $init_id is $status after $key accepted" >&2
    return 1
}
