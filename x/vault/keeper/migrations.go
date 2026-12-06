package keeper

import (
	"context"
	"fmt"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/vault/types"
)

// MigrateV1ToV2 removes every stored proposal that carries a message the
// chain no longer has (commontypes.RetiredMsgTypeURLs), directly or inside a
// message that wraps others (a session MsgCreateGrant, a commons
// MsgSubmitProposal). Such a proposal can
// never execute, and its record no longer marshals to JSON, which would fail
// the proposal queries that return it and a genesis export. A pending one is
// cancelled first, which frees its proposer's slot under the pending caps.
func (k Keeper) MigrateV1ToV2(ctx context.Context) error {
	var retired []types.VaultProposal
	err := k.VaultProposal.Walk(ctx, nil, func(_ uint64, p types.VaultProposal) (bool, error) {
		for _, m := range p.Messages {
			if commontypes.CarriesRetiredMsg(m, k.cdc.InterfaceRegistry()) {
				retired = append(retired, p)
				break
			}
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	for _, p := range retired {
		wasPending := p.Status == types.ProposalStatus_PROPOSAL_STATUS_PENDING
		if wasPending {
			if err := k.resolveProposal(ctx, p, types.ProposalStatus_PROPOSAL_STATUS_CANCELLED); err != nil {
				return err
			}
			if p, err = k.VaultProposal.Get(ctx, p.ProposalId); err != nil {
				return err
			}
		}
		if err := k.RetentionQueue.Remove(ctx, collections.Join(p.ResolvedAt, p.ProposalId)); err != nil {
			return err
		}
		if err := k.ProposalsByVault.Remove(ctx, collections.Join(p.VaultId, p.ProposalId)); err != nil {
			return err
		}
		if err := k.ProposalsByProposer.Remove(ctx, collections.Join(p.Proposer, p.ProposalId)); err != nil {
			return err
		}
		if err := k.VaultProposal.Remove(ctx, p.ProposalId); err != nil {
			return err
		}
		sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent("vault_proposal_pruned",
			sdk.NewAttribute("proposal_id", fmt.Sprintf("%d", p.ProposalId)),
			sdk.NewAttribute("status", p.Status.String()),
			sdk.NewAttribute("reason", "message_retired"),
			sdk.NewAttribute("was_pending", fmt.Sprintf("%t", wasPending)),
		))
	}
	return nil
}
