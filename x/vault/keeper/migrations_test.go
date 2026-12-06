package keeper_test

import (
	"testing"

	"cosmossdk.io/collections"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/stretchr/testify/require"

	commonstypes "sparkdream/x/commons/types"
	"sparkdream/x/vault/keeper"
	"sparkdream/x/vault/types"
)

// The v1 -> v2 migration removes the proposals that carry a message the
// chain no longer has, pending or resolved, with their index entries, and
// leaves every other proposal alone.
func TestMigrateV1ToV2RemovesProposalsWithRetiredMessages(t *testing.T) {
	f := initFixture(t)
	v := create2of3(t, f)

	// What a pre-upgrade chain holds: proposals carrying the x/name
	// display-name message this release removed.
	retire := func(id uint64) {
		p, err := f.keeper.VaultProposal.Get(f.ctx, id)
		require.NoError(t, err)
		p.Messages = append(p.Messages, &codectypes.Any{
			TypeUrl: "/sparkdream.name.v1.MsgSetDisplayName",
			Value:   []byte{0x0a, 0x01, 0x41},
		})
		require.NoError(t, f.keeper.VaultProposal.Set(f.ctx, id, p))
	}
	kept := propose(t, f, alice, v.VaultId, anySend(t, v.Address, dave, 1))
	pending := propose(t, f, alice, v.VaultId, anySend(t, v.Address, dave, 2))
	resolved := propose(t, f, bob, v.VaultId, anySend(t, v.Address, dave, 3))
	require.NoError(t, f.keeper.Cancel(f.ctx, bob, resolved.ProposalId))
	retire(pending.ProposalId)
	retire(resolved.ProposalId)

	require.NoError(t, f.keeper.MigrateV1ToV2(f.ctx))

	for _, id := range []uint64{pending.ProposalId, resolved.ProposalId} {
		_, err := f.keeper.VaultProposal.Get(f.ctx, id)
		require.ErrorIs(t, err, collections.ErrNotFound)
	}
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_PENDING, proposalStatus(t, f, kept.ProposalId))

	// The pending one no longer counts against its proposer or the vault.
	has, err := f.keeper.PendingByProposer.Has(f.ctx, collections.Join3(v.VaultId, alice, pending.ProposalId))
	require.NoError(t, err)
	require.False(t, has)
	has, err = f.keeper.PendingByProposer.Has(f.ctx, collections.Join3(v.VaultId, alice, kept.ProposalId))
	require.NoError(t, err)
	require.True(t, has)

	msg, broken := keeper.ProposalIndexesInvariant(f.keeper)(f.ctx)
	require.False(t, broken, msg)

	// The proposal that stays can still be approved and executed.
	_, err = f.srv.Approve(f.ctx, &types.MsgApprove{Signer: bob, ProposalId: kept.ProposalId, MessagesHash: kept.MessagesHash})
	require.NoError(t, err)

	// Running it again finds nothing to do.
	require.NoError(t, f.keeper.MigrateV1ToV2(f.ctx))
	msg, broken = keeper.ProposalIndexesInvariant(f.keeper)(f.ctx)
	require.False(t, broken, msg)
}

// A retired message inside a message that wraps others is found too: the
// JSON encoding of the outer message resolves the inner one. A wrapper whose
// inner message still exists, and a message that only mentions the retired
// type in a text field, are left alone.
func TestMigrateV1ToV2FindsRetiredMessagesInsideWrappers(t *testing.T) {
	f := initFixture(t)
	v := create2of3(t, f)
	const retiredURL = "/sparkdream.name.v1.MsgSetDisplayName"

	store := func(wrapped *codectypes.Any, metadata string) types.VaultProposal {
		p := propose(t, f, alice, v.VaultId, anySend(t, v.Address, dave, 1))
		p.Messages = []*codectypes.Any{anyMsg(t, &commonstypes.MsgSubmitProposal{
			Proposer: v.Address, PolicyAddress: v.Address, Messages: []*codectypes.Any{wrapped}, Metadata: metadata,
		})}
		require.NoError(t, f.keeper.VaultProposal.Set(f.ctx, p.ProposalId, p))
		return p
	}
	wrapsRetired := store(&codectypes.Any{TypeUrl: retiredURL, Value: []byte{0x0a, 0x01, 0x41}}, "")
	wrapsLive := store(anySend(t, v.Address, dave, 2), "")
	mentions := store(anySend(t, v.Address, dave, 3), "see "+retiredURL)

	require.NoError(t, f.keeper.MigrateV1ToV2(f.ctx))

	_, err := f.keeper.VaultProposal.Get(f.ctx, wrapsRetired.ProposalId)
	require.ErrorIs(t, err, collections.ErrNotFound)
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_PENDING, proposalStatus(t, f, wrapsLive.ProposalId))
	require.Equal(t, types.ProposalStatus_PROPOSAL_STATUS_PENDING, proposalStatus(t, f, mentions.ProposalId))

	msg, broken := keeper.ProposalIndexesInvariant(f.keeper)(f.ctx)
	require.False(t, broken, msg)
}
