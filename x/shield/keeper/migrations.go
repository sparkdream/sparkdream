package keeper

import (
	"context"

	"sparkdream/x/shield/types"
)

// MigrateV1ToV2 activates /sparkdream.rep.v1.MsgCreateChallenge for anonymous
// whistleblower challenges (ESTABLISHED+ trust tree, per-epoch nullifier scope,
// immediate or encrypted batch execution).
//
// This rescopes nullifier domain 41 from GLOBAL to EPOCH in place and
// overwrites the stored registration, which the shield spec otherwise forbids
// (a rescope needs a new domain, because nullifiers written under the old
// rule would be pruned or reinterpreted under the new one). It is safe here
// because nothing of value was ever written under the old rule:
//
//   - The op is alone in domain 41, and v1 shipped it inactive, so
//     MsgShieldedExec refused it and no domain-41 nullifier was recorded.
//   - Had governance activated it on a v1 network, x/rep still refused every
//     challenge whose creator is the shield module. An immediate submission
//     then failed as a whole and recorded nothing. An encrypted-batch
//     submission did record a GLOBAL (scope 0) nullifier before its inner
//     message was dropped, but that nullifier guards an action that never
//     took effect: epoch pruning deleting it, or a member being able to
//     challenge again, re-admits nothing.
//
// The write goes through SetShieldedOp directly, so the in-place rescope
// check applied to a governance registration does not run. Do not copy this pattern for
// an op that has ever executed: move it to a new nullifier domain instead.
func (k Keeper) MigrateV1ToV2(ctx context.Context) error {
	const typeURL = "/sparkdream.rep.v1.MsgCreateChallenge"
	reg := types.ShieldedOpRegistration{
		MessageTypeUrl:     typeURL,
		ProofDomain:        types.ProofDomain_PROOF_DOMAIN_TRUST_TREE,
		MinTrustLevel:      2, // TRUST_LEVEL_ESTABLISHED
		NullifierDomain:    41,
		NullifierScopeType: types.NullifierScopeType_NULLIFIER_SCOPE_EPOCH,
		Active:             true,
		BatchMode:          types.ShieldBatchMode_SHIELD_BATCH_MODE_EITHER,
	}
	return k.SetShieldedOp(ctx, reg)
}

// MigrateV2ToV3 registers /sparkdream.forum.v1.MsgVotePoll, the secret-ballot
// vote on an x/forum member poll (types.ForumPollVoteShieldedOp). The
// message and its nullifier domain (13) are new with this release, so there
// is nothing to rescope. A network whose governance registered the message
// ahead of the upgrade keeps its own registration.
func (k Keeper) MigrateV2ToV3(ctx context.Context) error {
	reg := types.ForumPollVoteShieldedOp()
	if _, found := k.GetShieldedOp(ctx, reg.MessageTypeUrl); found {
		return nil
	}
	return k.SetShieldedOp(ctx, reg)
}
