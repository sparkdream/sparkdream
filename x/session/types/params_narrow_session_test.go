package types_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"sparkdream/x/session/types"
	storagetypes "sparkdream/x/storage/types"
)

func TestParams_NarrowSessionMaxExpiration(t *testing.T) {
	p := types.DefaultParams()
	require.NoError(t, p.Validate())
	daemon := []string{"/sparkdream.service.v1.MsgSubmitCheckpoint", "/sparkdream.federation.v1.MsgSubmitFederatedContent"}
	require.Equal(t, p.NarrowSessionMaxExpiration, p.SessionMaxExpiration(daemon, false))
	require.Equal(t, p.NarrowSessionMaxExpiration, p.SessionMaxExpiration(daemon[:1], false))
	require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration(append(daemon, "/sparkdream.federation.v1.MsgVerifyContent"), false), "too many types")
	require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration(daemon[:1], true), "allow_self_revoke")
	require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration(nil, false), "no types")
	// SES-103: narrowness is judged by what the types do, not only how
	// many: a single value-moving or non-daemon type is not narrow.
	require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration([]string{"/sparkdream.artifact.v1.MsgMint"}, false))
	require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration([]string{"/sparkdream.blog.v1.MsgCreatePost"}, false))
	// A worker profile is narrow as a whole: the storage operator worker
	// names five types (x-storage-spec §10).
	checkpoint := "/sparkdream.service.v1.MsgSubmitCheckpoint"
	worker := append(storagetypes.OperatorWorkerMsgTypeURLs(), checkpoint)
	require.Len(t, worker, 5)
	require.Equal(t, p.NarrowSessionMaxExpiration, p.SessionMaxExpiration(worker, false))
	require.Equal(t, p.NarrowSessionMaxExpiration, p.SessionMaxExpiration(worker[:3], false), "part of a profile")
	require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration(worker, true), "allow_self_revoke")
	// A profile type beside anything else is not narrow: another daemon
	// type, the scanner's flag, or a member's own storage message.
	for _, other := range []string{
		"/sparkdream.federation.v1.MsgVerifyContent",
		"/sparkdream.storage.v1.MsgFlagRemoved",
		"/sparkdream.blog.v1.MsgCreatePost",
	} {
		require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration(append(worker[:1:1], other), false), other)
	}
	// The approved storage scanner's worker is its own profile: the flag
	// and the checkpoint, or either alone, but never the flag beside an
	// operator message (asserted above) or another daemon's type.
	scanner := append(storagetypes.ScannerWorkerMsgTypeURLs(), checkpoint)
	require.Len(t, scanner, 2)
	require.Equal(t, p.NarrowSessionMaxExpiration, p.SessionMaxExpiration(scanner, false))
	require.Equal(t, p.NarrowSessionMaxExpiration, p.SessionMaxExpiration(scanner[:1], false), "part of a profile")
	require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration(scanner, true), "allow_self_revoke")
	require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration(append(scanner[:1:1], "/sparkdream.federation.v1.MsgVerifyContent"), false))
	require.Equal(t, p.MaxExpiration, p.SessionMaxExpiration(append(append([]string{}, worker...), scanner[0]), false), "two profiles")

	// Every narrow type is in the default ceiling and delegable.
	allowed := map[string]bool{}
	for _, m := range types.DefaultAllowedMsgTypes {
		allowed[m] = true
	}
	for m := range types.NarrowSessionMsgTypes {
		require.True(t, allowed[m], "%s must be in DefaultAllowedMsgTypes", m)
		require.False(t, types.ForbiddenAllowlistMsgs[m], m)
	}
	for _, profile := range types.NarrowSessionProfiles {
		for m := range profile {
			require.True(t, allowed[m], "%s must be in DefaultAllowedMsgTypes", m)
			require.False(t, types.ForbiddenAllowlistMsgs[m], m)
		}
	}

	// The narrow cap may never be shorter than the general one.
	short := p
	short.NarrowSessionMaxExpiration = p.MaxExpiration - time.Second
	require.ErrorContains(t, short.Validate(), "narrow_session_max_expiration")

	// Nor longer than the compiled ceiling.
	long := p
	long.NarrowSessionMaxExpiration = types.MaxParamExpiration + time.Second
	require.ErrorContains(t, long.Validate(), "exceeds ceiling")

	// It round-trips through the operational params.
	op := p.ExtractOperationalParams()
	op.NarrowSessionMaxExpiration = 60 * 24 * time.Hour
	require.Equal(t, op.NarrowSessionMaxExpiration, p.ApplyOperationalParams(op).NarrowSessionMaxExpiration)
}
