package keeper_test

import (
	"crypto/sha256"
	"testing"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"sparkdream/x/federation/keeper"
	"sparkdream/x/federation/types"
	reptypes "sparkdream/x/rep/types"
)

// Item 10: Verifying multiple submissions from the same (peer_id, creator_identity)
// in one epoch is capped by MaxVerificationsPerSourcePerEpoch for reward eligibility.
func TestVerifyContentPerSourceEpochCap(t *testing.T) {
	f := initFixture(t)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.MaxVerificationsPerSourcePerEpoch = 1
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	ms := keeper.NewMsgServerImpl(f.keeper)
	registerTestPeer(t, f, ms, "src-peer")
	opStr := registerTestBridge(t, f, ms, "src-peer", "src-op")
	verifierStr := bondTestVerifier(t, f, ms, "src-verifier")

	// Submit two items from the SAME remote author "@same@peer" on "src-peer".
	h1 := sha256.Sum256([]byte("post-1"))
	c1 := submitTestContent(t, f, ms, opStr, "src-peer", h1[:])
	h2 := sha256.Sum256([]byte("post-2"))
	c2 := submitTestContent(t, f, ms, opStr, "src-peer", h2[:])

	// First verification counts toward ActionKindFederationVerify.
	_, err = ms.VerifyContent(f.ctx, &types.MsgVerifyContent{
		Creator: verifierStr, ContentId: c1, ContentHash: h1[:],
	})
	require.NoError(t, err)
	ra, err := f.repKeeper.GetRoleActivity(f.ctx, reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, verifierStr)
	require.NoError(t, err)
	require.Equal(t, uint64(1), ra.EpochActions[reptypes.ActionKindFederationVerify])

	// Second verification of the SAME (peer_id, creator_identity) still verifies
	// content but does NOT increment ActionKindFederationVerify.
	_, err = ms.VerifyContent(f.ctx, &types.MsgVerifyContent{
		Creator: verifierStr, ContentId: c2, ContentHash: h2[:],
	})
	require.NoError(t, err)
	ra, err = f.repKeeper.GetRoleActivity(f.ctx, reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, verifierStr)
	require.NoError(t, err)
	require.Equal(t, uint64(1), ra.EpochActions[reptypes.ActionKindFederationVerify],
		"second verification from same remote source in same epoch must not count toward MinEpochVerifications")

	// Advancing into the next epoch and running EndBlocker prunes closed-epoch
	// VerifierEpochSourceCount rows.
	sdkCtx := sdk.UnwrapSDKContext(f.ctx)
	nextHeight := sdkCtx.BlockHeight() + int64(params.OperatorRewardEpochBlocks) + 1
	require.NoError(t, f.keeper.EndBlocker(sdkCtx.WithBlockHeight(nextHeight)))
	remaining := 0
	require.NoError(t, f.keeper.VerifierEpochSourceCount.Walk(f.ctx, nil, func(_ collections.Triple[uint64, string, string], _ uint32) (bool, error) {
		remaining++
		return false, nil
	}))
	require.Equal(t, 0, remaining, "closed-epoch VerifierEpochSourceCount entries must be pruned in EndBlocker")
}

// Finding 3: A mid-epoch member key migration must NOT reset the verifier's
// per-source verification allowance for the same (peer_id, creator_identity).
func TestVerifyContentPerSourceEpochCapSurvivesKeyMigration(t *testing.T) {
	f := initFixture(t)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.MaxVerificationsPerSourcePerEpoch = 1
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	ms := keeper.NewMsgServerImpl(f.keeper)
	registerTestPeer(t, f, ms, "mig-peer")
	opStr := registerTestBridge(t, f, ms, "mig-peer", "mig-op")
	oldKey := bondTestVerifier(t, f, ms, "mig-ver-old")
	newKey := bondTestVerifier(t, f, ms, "mig-ver-new")

	// Submit two items from the SAME remote source on "mig-peer".
	h1 := sha256.Sum256([]byte("mig-post-1"))
	c1 := submitTestContent(t, f, ms, opStr, "mig-peer", h1[:])
	h2 := sha256.Sum256([]byte("mig-post-2"))
	c2 := submitTestContent(t, f, ms, opStr, "mig-peer", h2[:])

	// Pre-migration: oldKey uses its 1-per-source epoch allowance.
	_, err = ms.VerifyContent(f.ctx, &types.MsgVerifyContent{
		Creator: oldKey, ContentId: c1, ContentHash: h1[:],
	})
	require.NoError(t, err)
	ra, err := f.repKeeper.GetRoleActivity(f.ctx, reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, oldKey)
	require.NoError(t, err)
	require.Equal(t, uint64(1), ra.EpochActions[reptypes.ActionKindFederationVerify])

	// Mid-epoch key migration: oldKey -> newKey (RoleActivity lives on canonical newKey).
	if f.repKeeper.aliases == nil {
		f.repKeeper.aliases = map[string]string{}
	}
	f.repKeeper.aliases[oldKey] = newKey
	require.NoError(t, f.repKeeper.SeedRoleActivity(reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, newKey, ra))

	// Post-migration in the SAME epoch: newKey verifies the same remote source.
	// Must still verify content, but MUST NOT receive a second reward credit.
	_, err = ms.VerifyContent(f.ctx, &types.MsgVerifyContent{
		Creator: newKey, ContentId: c2, ContentHash: h2[:],
	})
	require.NoError(t, err)
	raAfter, err := f.repKeeper.GetRoleActivity(f.ctx, reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, newKey)
	require.NoError(t, err)
	require.Equal(t, uint64(1), raAfter.EpochActions[reptypes.ActionKindFederationVerify],
		"mid-epoch key migration must not reset per-source verification allowance")
}

// A verification by the operator's inviter or invitee is not independent and
// is refused, so the content stays open for a verifier at arm's length and
// the operator keeps its epoch_verified credit for the item (verification is
// first-verifier-wins).
func TestVerifyContentRefusesNonIndependentVerifier(t *testing.T) {
	tests := []struct {
		name string
		// invited returns the mock's invited_by map for (operator, verifier).
		invited         func(op, verifier string) map[string]string
		wantIndependent bool
	}{
		{
			name:            "unrelated verifier",
			invited:         func(_, _ string) map[string]string { return nil },
			wantIndependent: true,
		},
		{
			name:    "verifier invited by the operator",
			invited: func(op, verifier string) map[string]string { return map[string]string{verifier: op} },
		},
		{
			name:    "operator invited by the verifier",
			invited: func(op, verifier string) map[string]string { return map[string]string{op: verifier} },
		},
		{
			name: "both invited by a third member",
			invited: func(op, verifier string) map[string]string {
				third := sdk.AccAddress([]byte("zenith-third-member--")).String()
				return map[string]string{op: third, verifier: third}
			},
			wantIndependent: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := initFixture(t)
			ms := keeper.NewMsgServerImpl(f.keeper)
			registerTestPeer(t, f, ms, "ind-peer")
			opStr := registerTestBridge(t, f, ms, "ind-peer", "ind-op")
			verifierStr := bondTestVerifier(t, f, ms, "ind-verifier")
			f.repKeeper.invitedBy = tc.invited(opStr, verifierStr)

			h := sha256.Sum256([]byte("ind-post"))
			id := submitTestContent(t, f, ms, opStr, "ind-peer", h[:])
			_, err := ms.VerifyContent(f.ctx, &types.MsgVerifyContent{Creator: verifierStr, ContentId: id, ContentHash: h[:]})

			content, cErr := f.keeper.Content.Get(f.ctx, id)
			require.NoError(t, cErr)
			binding, bErr := f.keeper.BridgeBindings.Get(f.ctx, collections.Join(opStr, "ind-peer"))
			require.NoError(t, bErr)

			if !tc.wantIndependent {
				require.ErrorIs(t, err, types.ErrVerifierNotIndependent)
				require.Equal(t, types.FederatedContentStatus_FEDERATED_CONTENT_STATUS_PENDING_VERIFICATION, content.Status,
					"refused: the content is still open")
				require.Zero(t, binding.ContentVerified)
				require.Zero(t, binding.EpochVerified)

				// A verifier at arm's length can still verify it, and the
				// operator is credited.
				outsider := bondTestVerifier(t, f, ms, "ind-outsider")
				_, err = ms.VerifyContent(f.ctx, &types.MsgVerifyContent{Creator: outsider, ContentId: id, ContentHash: h[:]})
				require.NoError(t, err)
				binding, bErr = f.keeper.BridgeBindings.Get(f.ctx, collections.Join(opStr, "ind-peer"))
				require.NoError(t, bErr)
				require.Equal(t, uint64(1), binding.EpochVerified)
				return
			}
			require.NoError(t, err)
			require.Equal(t, types.FederatedContentStatus_FEDERATED_CONTENT_STATUS_VERIFIED, content.Status)
			require.Equal(t, uint64(1), binding.ContentVerified)
			require.Equal(t, uint64(1), binding.EpochVerified)
			ra, err := f.repKeeper.GetRoleActivity(f.ctx, reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, verifierStr)
			require.NoError(t, err)
			require.Equal(t, uint64(1), ra.EpochActions[reptypes.ActionKindFederationVerify])
		})
	}
}

// Records that name no remote author are each their own source: under a cap
// of 1 a verifier is still credited for every one of them, instead of once an
// epoch for the whole peer.
func TestVerifyContentPerSourceCapCountsUnattributedRecordsApart(t *testing.T) {
	f := initFixture(t)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.MaxVerificationsPerSourcePerEpoch = 1
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))

	ms := keeper.NewMsgServerImpl(f.keeper)
	registerTestPeer(t, f, ms, "anon-peer")
	opStr := registerTestBridge(t, f, ms, "anon-peer", "anon-op")
	verifierStr := bondTestVerifier(t, f, ms, "anon-verifier")

	for i, body := range []string{"anon-post-1", "anon-post-2", "anon-post-3"} {
		h := sha256.Sum256([]byte(body))
		resp, sErr := ms.SubmitFederatedContent(f.ctx, &types.MsgSubmitFederatedContent{
			License:         "CC0-1.0",
			Operator:        opStr,
			PeerId:          "anon-peer",
			RemoteContentId: body,
			ContentType:     "blog_post",
			Title:           "Test",
			Body:            "Content",
			ContentHash:     h[:],
		})
		require.NoError(t, sErr)
		_, err = ms.VerifyContent(f.ctx, &types.MsgVerifyContent{Creator: verifierStr, ContentId: resp.ContentId, ContentHash: h[:]})
		require.NoError(t, err)
		ra, rErr := f.repKeeper.GetRoleActivity(f.ctx, reptypes.RoleType_ROLE_TYPE_FEDERATION_VERIFIER, verifierStr)
		require.NoError(t, rErr)
		require.Equal(t, uint64(i+1), ra.EpochActions[reptypes.ActionKindFederationVerify])
	}
}
