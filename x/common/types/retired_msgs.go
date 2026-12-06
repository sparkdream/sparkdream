package types

import (
	"bytes"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/gogoproto/jsonpb"
)

// RetiredMsgTypeURLs are transaction messages that existed on a released
// chain and were removed. A node on a later binary cannot resolve them, so a
// stored record that still carries one as an Any (an x/session scheduled
// exec, an x/vault proposal, an x/commons proposal) decodes from the store
// but fails to marshal to JSON: the list queries that return it and a
// genesis export would error. The migration of every module that stores
// messages scrubs them: x/session v3 and x/vault v2 delete the record,
// x/commons v6 keeps the proposal (a permanent record) without the message
// and closes it if it was still open.
//
// Append a message here in the release that removes it, and never take one
// out.
var RetiredMsgTypeURLs = []string{
	// The x/name display name, retired for the moderated x/season one.
	"/sparkdream.name.v1.MsgSetDisplayName",
	// The x/season username: a member's handle is their x/name primary name.
	"/sparkdream.season.v1.MsgSetUsername",
}

// IsRetiredMsgTypeURL reports whether url names a removed message.
func IsRetiredMsgTypeURL(url string) bool {
	for _, r := range RetiredMsgTypeURLs {
		if r == url {
			return true
		}
	}
	return false
}

// CarriesRetiredMsg reports whether a stored message is, or wraps at any
// depth, a removed message. A wrapper counts: a session MsgCreateGrant holds
// the message a scheduled exec will run, a commons MsgSubmitProposal holds a
// proposal's messages, and the JSON encoding of the outer message resolves
// the inner one too.
//
// A wrapped message is found by its type URL in the outer message's bytes
// (a nested Any stores it verbatim) and confirmed by encoding the message to
// JSON with the chain's resolver, so a message that only mentions the URL in
// a text field does not count.
func CarriesRetiredMsg(a *codectypes.Any, resolver jsonpb.AnyResolver) bool {
	if a == nil {
		return false
	}
	if IsRetiredMsgTypeURL(a.TypeUrl) {
		return true
	}
	mentioned := false
	for _, url := range RetiredMsgTypeURLs {
		if bytes.Contains(a.Value, []byte(url)) {
			mentioned = true
			break
		}
	}
	if !mentioned {
		return false
	}
	_, err := codec.ProtoMarshalJSON(a, resolver)
	return err != nil
}
