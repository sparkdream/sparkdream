package types_test

import (
	"testing"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/types/registry"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"

	"sparkdream/x/artifact/types"
)

// TestRetiredModerationMsgs pins the two halves of retiring a message
// without breaking history: the three moderation messages are in no Msg
// service method, so the router has no handler and refuses a new
// transaction that carries one, and they are still registered, so a
// transaction already in a block decodes.
func TestRetiredModerationMsgs(t *testing.T) {
	retired := []string{
		"sparkdream.artifact.v1.MsgHideContent",
		"sparkdream.artifact.v1.MsgUnhideContent",
		"sparkdream.artifact.v1.MsgAppealHide",
	}

	desc, err := registry.MergedProtoRegistry().FindDescriptorByName(protoreflect.FullName("sparkdream.artifact.v1.Msg"))
	require.NoError(t, err)
	svc, ok := desc.(protoreflect.ServiceDescriptor)
	require.True(t, ok)
	served := map[string]bool{}
	for i := 0; i < svc.Methods().Len(); i++ {
		served[string(svc.Methods().Get(i).Input().FullName())] = true
	}

	reg := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(reg)
	for _, name := range retired {
		require.False(t, served[name], "%s is retired and must have no Msg service method", name)
		_, err := reg.Resolve("/" + name)
		require.NoError(t, err, "%s must stay registered so block history decodes", name)
	}
}
