package types

import (
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/msgservice"
)

func RegisterInterfaces(registrar codectypes.InterfaceRegistry) {
	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUpdateProject{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgResignProjectAdmin{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAcceptProjectAdmin{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSetProjectAdmins{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAmendProject{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgReserveInitiativeSpark{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgReclaimSponsorship{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSponsorInitiative{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgEndorseExpertWitness{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgInviteExpertWitness{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCompleteProject{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgClearZkPublicKey{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgForceMigration{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSweepTombstone{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgObjectMigration{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgRevealRecovery{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCommitRecovery{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgRemoveRecoveryCommitment{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSetRecoveryCommitment{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCancelMigration{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAcceptMigration{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgRequestMigration{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgRevokeInvitation{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgReclaimInitiativeBounty{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgFundInitiativeBounty{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCloseInitiative{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgRegisterZkPublicKey{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCreateInterim{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCompleteInterim{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAbandonInterim{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgApproveInterim{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSubmitInterimWork{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAssignInterim{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSubmitExpertTestimony{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSubmitJurorVote{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgRespondToChallenge{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCreateChallenge{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnstake{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgStake{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCompleteInitiative{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnassignInitiative{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgApproveInitiative{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgSubmitInitiativeWork{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAssignInitiative{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCreateInitiative{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCancelProject{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgApproveProjectBudget{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgProposeProject{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgTransferDream{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAcceptInvitation{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgInviteMember{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUpdateParams{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUpdateOperationalParams{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgChallengeContent{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgRespondToContentChallenge{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCreateTagBudget{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAwardFromTagBudget{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgTopUpTagBudget{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgToggleTagBudget{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgWithdrawTagBudget{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgBondRole{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUnbondRole{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCancelUnbondRole{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgReportMember{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgCosignMemberReport{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgResolveMemberReport{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgDefendMemberReport{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgAppealGovAction{},
	)

	registrar.RegisterImplementations((*sdk.Msg)(nil),
		&MsgResolveGovActionAppeal{},
	)

	msgservice.RegisterMsgServiceDesc(registrar, &_Msg_serviceDesc)
}
