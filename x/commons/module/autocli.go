package commons

import (
	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"

	"sparkdream/x/commons/types"
)

// AutoCLIOptions implements the autocli.HasAutoCLIConfig interface.
func (am AppModule) AutoCLIOptions() *autocliv1.ModuleOptions {
	return &autocliv1.ModuleOptions{
		Query: &autocliv1.ServiceCommandDescriptor{
			Service: types.Query_serviceDesc.ServiceName,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{
					RpcMethod: "Params",
					Use:       "params",
					Short:     "Shows the parameters of the module",
				},
				{
					RpcMethod: "ListPolicyPermissions",
					Use:       "list-policy-permissions",
					Short:     "List all policyPermissions",
				},
				{
					RpcMethod:      "GetPolicyPermissions",
					Use:            "get-policy-permissions [id]",
					Short:          "Gets a policyPermissions",
					Alias:          []string{"show-policy-permissions"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "policy_address"}},
				},
				{
					RpcMethod:      "GetDecisionPolicy",
					Use:            "get-decision-policy [policy-address]",
					Short:          "Get the DecisionPolicy (voting threshold, voting period, min execution period) for a council policy address",
					Alias:          []string{"show-decision-policy"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "policy_address"}},
				},
				{
					RpcMethod: "ListDecisionPolicies",
					Use:       "list-decision-policies",
					Short:     "List every DecisionPolicy paired with its policy_address",
				},
				{
					RpcMethod: "ListGroups",
					Use:       "list-group",
					Short:     "List all groups",
				},
				{
					RpcMethod:      "GetGroup",
					Use:            "get-group [id]",
					Short:          "Gets a group",
					Alias:          []string{"show-group"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "index"}},
				},
				{
					RpcMethod:      "GetCouncilMembers",
					Use:            "get-council-members [council-name]",
					Short:          "Get members of a council",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "council_name"}},
				},
				{
					RpcMethod:      "GetProposal",
					Use:            "get-proposal [proposal-id]",
					Short:          "Get a proposal by ID with votes and tally",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "proposal_id"}},
				},
				{
					RpcMethod: "ListProposals",
					Use:       "list-proposals",
					Short:     "List all proposals",
				},
				{
					RpcMethod:      "GetProposalVotes",
					Use:            "get-proposal-votes [proposal-id]",
					Short:          "Get votes for a proposal",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "proposal_id"}},
				},
				{
					RpcMethod: "ListCategory",
					Use:       "list-category",
					Short:     "List all categories",
				},
				{
					RpcMethod:      "GetCategory",
					Use:            "get-category [id]",
					Short:          "Get a category by id",
					Alias:          []string{"show-category"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "category_id"}},
				},
				{
					RpcMethod:      "GetRecurringSpend",
					Use:            "get-recurring-spend [id]",
					Short:          "Get a recurring spend schedule by id",
					Alias:          []string{"show-recurring-spend"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListRecurringSpends",
					Use:       "list-recurring-spends",
					Short:     "List recurring spend schedules (filter with --authority or --recipient)",
				},
				// this line is used by ignite scaffolding # autocli/query
				{
					RpcMethod:      "GetPoll",
					Use:            "get-poll [poll-id]",
					Short:          "Show a poll and its tallies",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "poll_id"}},
				},
				{
					RpcMethod: "ListPolls",
					Use:       "list-polls",
					Short:     "List polls, newest first (filter with --council-name and --status)",
				},
				{
					RpcMethod:      "GetPollVotes",
					Use:            "get-poll-votes [poll-id]",
					Short:          "List the open votes on a poll",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "poll_id"}},
				},
				{
					RpcMethod:      "GetProposalVoterTree",
					Use:            "get-proposal-voter-tree [proposal-id]",
					Short:          "Show a secret-ballot proposal's voter snapshot (for building a shield proof)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "proposal_id"}},
				},
				{
					RpcMethod:      "GetPollVoterTree",
					Use:            "get-poll-voter-tree [poll-id]",
					Short:          "Show a secret-ballot poll's voter snapshot (for building a shield proof)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "poll_id"}},
				},
				{
					RpcMethod: "TreasuryStake",
					Use:       "treasury-stake",
					Short:     "Show the SPARK group treasuries have staked and the room left under the treasury stake cap",
				},
				{
					RpcMethod:      "GovTallyRecord",
					Use:            "gov-tally-record [proposal-id]",
					Short:          "Show what an x/gov proposal's votes were measured against when it was tallied, and the params it replaced",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "proposal_id"}},
				},
			},
		},
		Tx: &autocliv1.ServiceCommandDescriptor{
			Service:              types.Msg_serviceDesc.ServiceName,
			EnhanceCustomCommand: true, // only required if you want to use the custom command
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{
					RpcMethod: "UpdateParams",
					Skip:      true, // skipped because authority gated
				},
				{
					RpcMethod:      "SpendFromCommons",
					Use:            "spend-from-commons [recipient] [amount]",
					Short:          "Send a spend-from-commons tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "recipient"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "EmergencyCancelGovProposal",
					Use:            "emergency-cancel-proposal [proposal-id]",
					Short:          "Send a emergency_cancel_proposal tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "proposal_id"}},
				},
				{
					RpcMethod:      "CreatePolicyPermissions",
					Use:            "create-policy-permissions [policy_address] [allowed-messages]",
					Short:          "Create a new policyPermissions",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "policy_address"}, {ProtoField: "allowed_messages", Varargs: true}},
				},
				{
					RpcMethod:      "UpdatePolicyPermissions",
					Use:            "update-policy-permissions [policy_address] [allowed-messages]",
					Short:          "Update policyPermissions",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "policy_address"}, {ProtoField: "allowed_messages", Varargs: true}},
				},
				{
					RpcMethod:      "DeletePolicyPermissions",
					Use:            "delete-policy-permissions [policy_address]",
					Short:          "Delete policyPermissions",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "policy_address"}},
				},
				{
					RpcMethod:      "RegisterGroup",
					Use:            "register-group [name] [description] [members] [member-weights] [funding-weight] [max-spend-per-epoch] [update-cooldown] [vote-threshold] [futarchy-enabled] [intended-parent-address] [min-members] [max-members] [term-duration] [activation-time]",
					Short:          "Send a register-group tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "name"}, {ProtoField: "description"}, {ProtoField: "members"}, {ProtoField: "member_weights"}, {ProtoField: "funding_weight"}, {ProtoField: "max_spend_per_epoch"}, {ProtoField: "update_cooldown"}, {ProtoField: "vote_threshold"}, {ProtoField: "futarchy_enabled"}, {ProtoField: "intended_parent_address"}, {ProtoField: "min_members"}, {ProtoField: "max_members"}, {ProtoField: "term_duration"}, {ProtoField: "activation_time"}},
				},
				{
					RpcMethod:      "RenewGroup",
					Use:            "renew-group [group-name] [new-members] [new-member-weights]",
					Short:          "Send a renew-group tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "group_name"}, {ProtoField: "new_members"}, {ProtoField: "new_member_weights"}},
				},
				{
					RpcMethod:      "UpdateGroupConfig",
					Use:            "update-group-config [group-name] [max-spend-per-epoch] [update-cooldown] [futarchy-enabled] [min-members] [max-members] [term-duration]",
					Short:          "Send a update-group-config tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "group_name"}, {ProtoField: "max_spend_per_epoch"}, {ProtoField: "update_cooldown"}, {ProtoField: "futarchy_enabled"}, {ProtoField: "min_members"}, {ProtoField: "max_members"}, {ProtoField: "term_duration"}},
				},
				{
					RpcMethod:      "UpdateGroupMembers",
					Use:            "update-group-members [policy-address] [members-to-add] [weights-to-add] [members-to-remove]",
					Short:          "Send a update-group-members tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "group_policy_address"}, {ProtoField: "members_to_add"}, {ProtoField: "weights_to_add"}, {ProtoField: "members_to_remove"}},
				},
				{
					RpcMethod:      "ForceUpgrade",
					Use:            "force-upgrade [plan]",
					Short:          "Send a force-upgrade tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "plan"}},
				},
				{
					RpcMethod:      "DeleteGroup",
					Use:            "delete-group [group-name]",
					Short:          "Send a DeleteGroup tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "group_name"}},
				},
				{
					RpcMethod:      "VetoGroupProposals",
					Use:            "veto-group-proposals [group-name]",
					Short:          "Send a veto-group-proposals tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "group_name"}},
				},
				{
					RpcMethod: "SubmitProposal",
					Skip:      true, // custom CLI command (handles JSON file with Any messages)
				},
				{
					RpcMethod:      "VoteProposal",
					Use:            "vote-proposal [proposal-id] [option]",
					Short:          "Vote on a proposal (VOTE_OPTION_YES, VOTE_OPTION_NO, VOTE_OPTION_ABSTAIN, VOTE_OPTION_NO_WITH_VETO)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "proposal_id"}, {ProtoField: "option"}},
				},
				{
					RpcMethod:      "ExecuteProposal",
					Use:            "execute-proposal [proposal-id]",
					Short:          "Execute an accepted proposal",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "proposal_id"}},
				},
				{
					RpcMethod: "SubmitAnonymousProposal",
					Skip:      true, // routed through x/shield ShieldedExec, not directly invoked
				},
				{
					RpcMethod: "AnonymousVoteProposal",
					Skip:      true, // routed through x/shield ShieldedExec, not directly invoked
				},
				{
					RpcMethod:      "CreateCategory",
					Use:            "create-category [title] [description] [members-only-write] [admin-only-write]",
					Short:          "Create a shared content category (gov/council/operations only)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "title"}, {ProtoField: "description"}, {ProtoField: "members_only_write"}, {ProtoField: "admin_only_write"}},
				},
				{
					RpcMethod:      "DeleteCategory",
					Use:            "delete-category [category-id]",
					Short:          "Delete a shared content category (gov/council/operations only; rejected if forum posts still reference it)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "category_id"}},
				},
				{
					RpcMethod: "ScheduleRecurringSpend",
					Skip:      true, // signer is the council policy; submit via JSON inside MsgSubmitProposal
				},
				{
					RpcMethod: "CancelRecurringSpend",
					Skip:      true, // signer is the council policy; submit via JSON inside MsgSubmitProposal
				},
				{
					RpcMethod:      "ClaimRecurringSpend",
					Use:            "claim-recurring-spend [id]",
					Short:          "Claim one period of a recurring spend (signer = recipient)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod:      "DeclineRecurringSpend",
					Use:            "decline-recurring-spend [id]",
					Short:          "Permanently decline a recurring spend (signer = recipient)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				// this line is used by ignite scaffolding # autocli/tx
				{
					RpcMethod:      "OpenPoll",
					Use:            "open-poll [council-name] [duration-seconds] [question] [options...]",
					Short:          "Open a single-choice poll for a group's members (--secret-ballot for a shield-voted poll)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "council_name"}, {ProtoField: "duration_seconds"}, {ProtoField: "question"}, {ProtoField: "options", Varargs: true}},
				},
				{
					RpcMethod:      "VotePoll",
					Use:            "vote-poll [poll-id] [option-index]",
					Short:          "Vote on an open poll (one vote per member, final)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "poll_id"}, {ProtoField: "option"}},
				},
				{
					RpcMethod: "AnonymousVotePoll",
					Skip:      true, // routed through x/shield ShieldedExec, not directly invoked
				},
				{
					RpcMethod:      "CancelPoll",
					Use:            "cancel-poll [poll-id]",
					Short:          "Withdraw a poll nobody has voted on (creator only)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "poll_id"}},
				},
				{
					RpcMethod: "DelegateTreasury",
					Skip:      true, // signer is the group policy; submit via JSON inside MsgSubmitProposal
				},
				{
					RpcMethod: "UndelegateTreasury",
					Skip:      true, // signer is the group policy; submit via JSON inside MsgSubmitProposal
				},
				{
					RpcMethod: "RedelegateTreasury",
					Skip:      true, // signer is the group policy; submit via JSON inside MsgSubmitProposal
				},
				{
					RpcMethod:      "WithdrawTreasuryRewards",
					Use:            "withdraw-treasury-rewards [policy-address] [validator-address]",
					Short:          "Pay a group treasury's pending staking rewards into the treasury (anyone may send it)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "policy_address"}, {ProtoField: "validator_address"}},
				},
			},
		},
	}
}
