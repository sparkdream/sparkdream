package types

import (
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/msgservice"
)

func RegisterInterfaces(registrar codectypes.InterfaceRegistry) {
	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnpinDiscussion{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgPinDiscussion{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSetThreadSubjects{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCancelPoll{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgVotePoll{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgOpenPoll{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSetThreadProposalsLock{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSetModerationPaused{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSetForumPaused{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgRejectProposedReply{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgConfirmProposedReply{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgMarkAcceptedReply{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgDisputePin{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnpinReply{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgPinReply{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAssignBountyToReply{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCancelBounty{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgIncreaseBounty{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAwardBounty{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCreateBounty{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAppealThreadMove{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAppealThreadLock{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAppealPost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgHidePost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnhidePost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgDismissFlags{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgFlagPost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgDownvotePost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil))

	registrar.RegisterImplementations((*sdk.Msg)(nil))

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUpvotePost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnfollowThread{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgFollowThread{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgMoveThread{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnlockThread{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgLockThread{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnpinPost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgPinPost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgMakePostPermanent{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnarchiveThread{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgFreezeThread{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgDeletePost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgEditPost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCreatePost{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUpdateParams{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUpdateOperationalParams{},
	)

	msgservice.RegisterMsgServiceDesc(registrar, &_Msg_serviceDesc)
}
