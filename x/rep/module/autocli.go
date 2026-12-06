package rep

import (
	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/rep/types"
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
					RpcMethod: "ListMember",
					Use:       "list-member",
					Short:     "List all member",
				},
				{
					RpcMethod:      "GetMember",
					Use:            "get-member [id]",
					Short:          "Gets a member",
					Alias:          []string{"show-member"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "address"}},
				},
				{
					RpcMethod: "ListInvitation",
					Use:       "list-invitation",
					Short:     "List all invitation",
				},
				{
					RpcMethod:      "GetInvitation",
					Use:            "get-invitation [id]",
					Short:          "Gets a invitation by id",
					Alias:          []string{"show-invitation"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListProject",
					Use:       "list-project",
					Short:     "List all project",
				},
				{
					RpcMethod:      "GetProject",
					Use:            "get-project [id]",
					Short:          "Gets a project by id",
					Alias:          []string{"show-project"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListInitiative",
					Use:       "list-initiative",
					Short:     "List all initiative",
				},
				{
					RpcMethod:      "GetInitiative",
					Use:            "get-initiative [id]",
					Short:          "Gets a initiative by id",
					Alias:          []string{"show-initiative"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListStake",
					Use:       "list-stake",
					Short:     "List all stake",
				},
				{
					RpcMethod:      "GetStake",
					Use:            "get-stake [id]",
					Short:          "Gets a stake by id",
					Alias:          []string{"show-stake"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListChallenge",
					Use:       "list-challenge",
					Short:     "List all challenge",
				},
				{
					RpcMethod:      "GetChallenge",
					Use:            "get-challenge [id]",
					Short:          "Gets a challenge by id",
					Alias:          []string{"show-challenge"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListJuryReview",
					Use:       "list-jury-review",
					Short:     "List all jury-review",
				},
				{
					RpcMethod:      "JuryReviewsByJuror",
					Use:            "jury-reviews-by-juror [juror]",
					Short:          "List the jury reviews an address is seated on",
					Long:           "List the jury reviews an address is seated on. Pass --pending-only to show just the summons still awaiting a verdict.",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "juror"}},
				},
				{
					RpcMethod:      "GetJuryReview",
					Use:            "get-jury-review [id]",
					Short:          "Gets a jury-review by id",
					Alias:          []string{"show-jury-review"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListInterim",
					Use:       "list-interim",
					Short:     "List all interim",
				},
				{
					RpcMethod:      "GetInterim",
					Use:            "get-interim [id]",
					Short:          "Gets an interim by id",
					Alias:          []string{"show-interim"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod:      "RoleActivity",
					Use:            "role-activity [role-type] [address]",
					Short:          "Query a bonded role holder's accountability record",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "role_type"}, {ProtoField: "address"}},
				},
				{
					RpcMethod:      "MembersByTrustLevel",
					Use:            "members-by-trust-level [trust-level]",
					Short:          "Query members-by-trust-level",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "trust_level"}},
				},

				{
					RpcMethod:      "InvitationsByInviter",
					Use:            "invitations-by-inviter [inviter]",
					Short:          "Query invitations-by-inviter",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "inviter"}},
				},

				{
					RpcMethod:      "InterimsByAssignee",
					Use:            "interims-by-assignee [assignee]",
					Short:          "Query interims-by-assignee",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "assignee"}},
				},

				{
					RpcMethod:      "InterimsByType",
					Use:            "interims-by-type [interim-type]",
					Short:          "Query interims-by-type",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "interim_type"}},
				},

				{
					RpcMethod:      "InterimsByReference",
					Use:            "interims-by-reference [reference-type] [reference-id]",
					Short:          "Query interims-by-reference",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "reference_type"}, {ProtoField: "reference_id"}},
				},

				{
					RpcMethod:      "ProjectsByCouncil",
					Use:            "projects-by-council [council]",
					Short:          "Query projects-by-council",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "council"}},
				},

				{
					RpcMethod:      "InitiativesByProject",
					Use:            "initiatives-by-project [project-id]",
					Short:          "Query initiatives-by-project",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}},
				},

				{
					RpcMethod:      "InitiativesByAssignee",
					Use:            "initiatives-by-assignee [assignee]",
					Short:          "Query initiatives-by-assignee",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "assignee"}},
				},

				{
					RpcMethod:      "InitiativesByCreator",
					Use:            "initiatives-by-creator [creator]",
					Short:          "Query initiatives-by-creator",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "creator"}},
				},

				{
					RpcMethod:      "ProjectsByCreator",
					Use:            "projects-by-creator [creator]",
					Short:          "Query projects-by-creator",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "creator"}},
				},

				{
					RpcMethod:      "ProjectsByStatus",
					Use:            "projects-by-status [status]",
					Short:          "List the projects in one status (proposed, active, completed, cancelled or expired)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "status"}},
				},

				{
					RpcMethod:      "AvailableInitiatives",
					Use:            "available-initiatives ",
					Short:          "Query available-initiatives",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{},
				},

				{
					RpcMethod:      "StakesByStaker",
					Use:            "stakes-by-staker [staker]",
					Short:          "Query stakes-by-staker",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "staker"}},
				},

				{
					RpcMethod:      "StakesByTarget",
					Use:            "stakes-by-target [target-type] [target-id]",
					Short:          "Query stakes-by-target",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "target_type"}, {ProtoField: "target_id"}},
				},

				{
					RpcMethod:      "InitiativeConviction",
					Use:            "initiative-conviction [initiative-id]",
					Short:          "Query initiative-conviction",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},

				{
					RpcMethod:      "ChallengesByInitiative",
					Use:            "challenges-by-initiative [initiative-id]",
					Short:          "Query challenges-by-initiative",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},

				{
					RpcMethod:      "Reputation",
					Use:            "reputation [address] [tag]",
					Short:          "Query reputation",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "address"}, {ProtoField: "tag"}},
				},

				{
					RpcMethod:      "ContentConviction",
					Use:            "content-conviction [target-type] [target-id]",
					Short:          "Query content conviction score",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "target_type"}, {ProtoField: "target_id"}},
				},

				{
					RpcMethod:      "AuthorBond",
					Use:            "author-bond [target-type] [target-id]",
					Short:          "Query author bond for content",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "target_type"}, {ProtoField: "target_id"}},
				},

				{
					RpcMethod:      "GetContentChallenge",
					Use:            "get-content-challenge [id]",
					Short:          "Gets a content challenge by id",
					Alias:          []string{"show-content-challenge"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListContentChallenge",
					Use:       "list-content-challenge",
					Short:     "List all content challenges",
				},
				{
					RpcMethod:      "ContentChallengesByTarget",
					Use:            "content-challenges-by-target [target-type] [target-id]",
					Short:          "Query content challenges by target",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "target_type"}, {ProtoField: "target_id"}},
				},

				{
					RpcMethod:      "ContentByInitiative",
					Use:            "content-by-initiative [initiative-id]",
					Short:          "Query content items linked to an initiative for conviction propagation",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},
				{
					RpcMethod: "ListTag",
					Use:       "list-tag",
					Short:     "List all tags",
				},
				{
					RpcMethod:      "GetTag",
					Use:            "get-tag [name]",
					Short:          "Gets a tag",
					Alias:          []string{"show-tag"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "name"}},
				},
				{
					RpcMethod: "ListReservedTag",
					Use:       "list-reserved-tag",
					Short:     "List all reserved tags",
				},
				{
					RpcMethod:      "GetReservedTag",
					Use:            "get-reserved-tag [name]",
					Short:          "Gets a reserved tag",
					Alias:          []string{"show-reserved-tag"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "name"}},
				},
				{
					RpcMethod:      "TagExists",
					Use:            "tag-exists [tag-name]",
					Short:          "Check whether a tag exists",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "tag_name"}},
				},
				{
					RpcMethod: "ListTagReport",
					Use:       "list-tag-report",
					Short:     "List all tag reports",
				},
				{
					RpcMethod:      "GetTagReport",
					Use:            "get-tag-report [tag-name]",
					Short:          "Gets a tag report",
					Alias:          []string{"show-tag-report"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "tag_name"}},
				},
				{
					RpcMethod:      "TagReports",
					Use:            "tag-reports",
					Short:          "Query the first tag report (summary)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{},
				},
				{
					RpcMethod: "ListTagBudget",
					Use:       "list-tag-budget",
					Short:     "List all tag-budget",
				},
				{
					RpcMethod:      "GetTagBudget",
					Use:            "get-tag-budget [id]",
					Short:          "Gets a tag-budget by id",
					Alias:          []string{"show-tag-budget"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListTagBudgetAward",
					Use:       "list-tag-budget-award",
					Short:     "List all tag-budget-award",
				},
				{
					RpcMethod:      "GetTagBudgetAward",
					Use:            "get-tag-budget-award [id]",
					Short:          "Gets a tag-budget-award by id",
					Alias:          []string{"show-tag-budget-award"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod:      "TagBudgetByTag",
					Use:            "tag-budget-by-tag [tag]",
					Short:          "Query tag-budget-by-tag",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "tag"}},
				},
				{
					RpcMethod:      "TagBudgets",
					Use:            "tag-budgets",
					Short:          "Query tag-budgets (summary)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{},
				},
				{
					RpcMethod:      "TagBudgetAwards",
					Use:            "tag-budget-awards [budget-id]",
					Short:          "Query tag-budget-awards (summary)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "budget_id"}},
				},
				{
					RpcMethod:      "BondedRole",
					Use:            "bonded-role [role-type] [address]",
					Short:          "Query a BondedRole record by (role_type, address)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "role_type"}, {ProtoField: "address"}},
				},
				{
					RpcMethod:      "BondedRolesByType",
					Use:            "bonded-roles-by-type [role-type]",
					Short:          "List BondedRole records for a role_type",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "role_type"}},
				},
				{
					RpcMethod:      "BondedRoleConfig",
					Use:            "bonded-role-config [role-type]",
					Short:          "Query the policy config for a role_type",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "role_type"}},
				},
				{
					RpcMethod: "ListMemberReport",
					Use:       "list-member-report",
					Short:     "List all member-report",
				},
				{
					RpcMethod:      "GetMemberReport",
					Use:            "get-member-report [member]",
					Short:          "Gets a member-report",
					Alias:          []string{"show-member-report"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}},
				},
				{
					RpcMethod: "ListMemberWarning",
					Use:       "list-member-warning",
					Short:     "List all member-warning",
				},
				{
					RpcMethod:      "GetMemberWarning",
					Use:            "get-member-warning [id]",
					Short:          "Gets a member-warning by id",
					Alias:          []string{"show-member-warning"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListGovActionAppeal",
					Use:       "list-gov-action-appeal",
					Short:     "List all gov-action-appeal",
				},
				{
					RpcMethod:      "GetGovActionAppeal",
					Use:            "get-gov-action-appeal [id]",
					Short:          "Gets a gov-action-appeal by id",
					Alias:          []string{"show-gov-action-appeal"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListJuryParticipation",
					Use:       "list-jury-participation",
					Short:     "List all jury-participation",
				},
				{
					RpcMethod:      "GetJuryParticipation",
					Use:            "get-jury-participation [juror]",
					Short:          "Gets a jury-participation",
					Alias:          []string{"show-jury-participation"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "juror"}},
				},
				{
					RpcMethod:      "MemberReports",
					Use:            "member-reports",
					Short:          "Query first member report (summary)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{},
				},
				{
					RpcMethod:      "MemberWarnings",
					Use:            "member-warnings [member]",
					Short:          "Query first warning for a member (summary)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}},
				},
				{
					RpcMethod:      "MemberStanding",
					Use:            "member-standing [member]",
					Short:          "Query member standing (warning count, active report, trust tier)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}},
				},

				// this line is used by ignite scaffolding # autocli/query
				{
					RpcMethod:      "RequiredInvitationStake",
					Use:            "required-invitation-stake [inviter]",
					Short:          "Show the minimum DREAM stake required for an inviter's next invitation",
					Long:           "Reports the effective MinInvitationStake floor for an inviter's next MsgInviteMember, accounting for InvitationCostMultiplier escalation based on credits spent this season.",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "inviter"}},
				},
				{
					RpcMethod:      "AuthorBondsByType",
					Use:            "author-bonds-by-type [target-type]",
					Short:          "Query author-bonds-by-type",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "target_type"}},
				},
				{
					RpcMethod:      "InitiativeReviews",
					Use:            "initiative-reviews [initiative-id]",
					Short:          "Show the bonded reviewers' verdicts on an initiative and whether the gate is met",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},
				{
					RpcMethod:      "ReviewBounty",
					Use:            "review-bounty [initiative-id]",
					Short:          "Show the DREAM escrowed against an initiative and when it can be reclaimed",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},
				{
					RpcMethod: "EscalatedReviews",
					Use:       "escalated-reviews",
					Short:     "List review rounds awaiting an Operations Committee decision",
				},
				{
					RpcMethod: "RoleRewardPools",
					Use:       "role-reward-pools",
					Short:     "Show funding state of every bonded-role SPARK reward pool",
				},
				{
					RpcMethod:      "InitiativeBounty",
					Use:            "initiative-bounty [initiative-id]",
					Short:          "Show the DREAM escrowed against an initiative for its assignee",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},
				{
					RpcMethod: "TrustTree",
					Use:       "trust-tree",
					Short:     "Export the member trust tree root and its non-empty leaves",
				},
				{
					RpcMethod:      "Canonical",
					Use:            "canonical [address]",
					Short:          "Query Canonical",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "address"}},
				},
				{
					RpcMethod:      "Aliases",
					Use:            "aliases [member]",
					Short:          "Query Aliases",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}},
				},
				{
					RpcMethod:      "MemberMigration",
					Use:            "member-migration [id]",
					Short:          "Query MemberMigration",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod:      "MemberMigrations",
					Use:            "member-migrations ",
					Short:          "Query MemberMigrations",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{},
				},
				{
					RpcMethod:      "PendingMigration",
					Use:            "pending-migration [member]",
					Short:          "Query PendingMigration",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}},
				},
				{
					RpcMethod:      "RecoveryCommitments",
					Use:            "recovery-commitments [member]",
					Short:          "Query RecoveryCommitments",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}},
				},
				{
					RpcMethod:      "PendingMigrationByTarget",
					Use:            "pending-migration-by-target [address]",
					Short:          "Query PendingMigrationByTarget",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "address"}},
				},
				{
					RpcMethod:      "RecoveryCommit",
					Use:            "recovery-commit [sealed-hex]",
					Short:          "Query an unexpired sealed recovery commit by its seal (hex)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "sealed_hex"}},
				},
				{
					RpcMethod:      "RecoveryCommitsBySubmitter",
					Use:            "recovery-commits-by-submitter [submitter]",
					Short:          "List the unexpired sealed recovery commits an address submitted",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "submitter"}},
				},
				{
					RpcMethod:      "InitiativeSponsorship",
					Use:            "initiative-sponsorship [initiative-id]",
					Short:          "Show the SPARK sponsors escrowed against an initiative for its assignee",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},
				{
					RpcMethod:      "ContentRep",
					Use:            "content-rep [target-type] [target-id]",
					Short:          "Show the reputation the conviction stakes on a content item earned its author this season",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "target_type"}, {ProtoField: "target_id"}},
				},
				{
					RpcMethod:      "InitiativesByStatus",
					Use:            "initiatives-by-status [status]",
					Short:          "List the initiatives in one status (open, assigned, submitted, in-review, challenged, completed, rejected or closed)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "status"}},
				},
				{
					RpcMethod:      "InitiativesByTag",
					Use:            "initiatives-by-tag [tag]",
					Short:          "List the initiatives that carry a tag",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "tag"}},
				},
				{
					RpcMethod:      "ProjectsByTag",
					Use:            "projects-by-tag [tag]",
					Short:          "List the projects that carry a tag",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "tag"}},
				},
				{
					RpcMethod:      "InitiativeBountiesByFunder",
					Use:            "initiative-bounties-by-funder [funder]",
					Short:          "List the initiative bounties a member has funded and when each can be reclaimed",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "funder"}},
				},
				{
					RpcMethod:      "InitiativeSponsorshipsBySponsor",
					Use:            "initiative-sponsorships-by-sponsor [sponsor]",
					Short:          "List the initiatives a member or group sponsors with SPARK and when each can be reclaimed",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "sponsor"}},
				},
				{
					RpcMethod:      "ReviewBountiesByFunder",
					Use:            "review-bounties-by-funder [funder]",
					Short:          "List the review bounties a member has funded and when each can be reclaimed",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "funder"}},
				},
				{
					RpcMethod:      "ProjectsByAdmin",
					Use:            "projects-by-admin [admin]",
					Short:          "List the projects a member administers (--invited: is invited to administer)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "admin"}},
				},
				{
					RpcMethod:      "InitiativesOfferedTo",
					Use:            "initiatives-offered-to [member]",
					Short:          "List the open initiatives offered to a member and waiting for them to accept",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}},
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
					RpcMethod: "UpdateOperationalParams",
					Skip:      true, // skipped because authority gated
				},
				{
					RpcMethod:      "InviteMember",
					Use:            "invite-member [invitee-address] [staked-dream]",
					Short:          "Send a invite-member tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "invitee_address"}, {ProtoField: "staked_dream"}},
				},
				{
					RpcMethod: "AcceptInvitation",
					Use:       "accept-invitation [invitation-id] [accepted-content-license]",
					Short:     "Accept an invitation and join, agreeing to publish everything under CC0",
					Long: "Becoming a member is agreeing to the chain's open-content commitment: " + commontypes.ContentDedication +
						" Pass the chain's content license, " + commontypes.ChainContentLicense + ", as accepted-content-license to sign that agreement " +
						"(see `sparkdreamd query sparkdream content-license`).",
					Example:        "sparkdreamd tx rep accept-invitation 7 " + commontypes.ChainContentLicense + " --from alice --recovery-commitment <sha256 hex>",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "invitation_id"}, {ProtoField: "accepted_content_license"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"recovery_commitment": {
							Name:  "recovery-commitment",
							Usage: "Optional SHA-256(\"sparkdream/recovery/commit/v1\" || preimage) registered at onboarding as an immediately active recovery commitment (hex or base64)",
						},
					},
				},
				{
					RpcMethod:      "TransferDream",
					Use:            "transfer-dream [recipient] [amount] [purpose] [reference]",
					Short:          "Send a transfer-dream tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "recipient"}, {ProtoField: "amount"}, {ProtoField: "purpose"}, {ProtoField: "reference"}},
				},
				{
					RpcMethod:      "ProposeProject",
					Use:            "propose-project [name] [description] [category] [council] [requested-budget] [requested-spark]",
					Short:          "Send a propose-project tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "name"}, {ProtoField: "description"}, {ProtoField: "category_name"}, {ProtoField: "council"}, {ProtoField: "requested_budget"}, {ProtoField: "requested_spark"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"tags":         {Name: "tags"},
						"deliverables": {Name: "deliverables"},
						"milestones":   {Name: "milestones"},
					},
				},
				{
					RpcMethod:      "ApproveProjectBudget",
					Use:            "approve-project-budget [project-id] [approved-budget] [approved-spark]",
					Short:          "Send a approve-project-budget tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}, {ProtoField: "approved_budget"}, {ProtoField: "approved_spark"}},
				},
				{
					RpcMethod:      "CancelProject",
					Use:            "cancel-project [project-id] [reason]",
					Short:          "Send a cancel-project tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "CreateInitiative",
					Use:            "create-initiative [project-id] [title] [description] [tier] [category] [budget]",
					Short:          "Send a create-initiative tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}, {ProtoField: "title"}, {ProtoField: "description"}, {ProtoField: "tier"}, {ProtoField: "category"}, {ProtoField: "budget"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"tags":     {Name: "tags"},
						"offer_to": {Name: "offer-to", Usage: "reserve the initiative for this member, who accepts with assign-initiative"},
						// The definition of done, declared here or never:
						// acceptance_criteria is immutable after creation.
						"acceptance_criteria": {Name: "acceptance-criteria"},
					},
				},
				{
					RpcMethod:      "AssignInitiative",
					Use:            "assign-initiative [initiative-id] [assignee]",
					Short:          "Take an open initiative (your own address), or offer it to a member (someone else's)",
					Long:           "With your own address as assignee you take the initiative now. With another member's address (project creator, project admin or the project council's Operations Committee only) the initiative is offered: it stays OPEN and reserved for them for 7 days, and they accept by running this command with their own address.",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "assignee"}},
				},
				{
					RpcMethod:      "SubmitInitiativeWork",
					Use:            "submit-initiative-work [initiative-id] [deliverable-uri] [comments]",
					Short:          "Send a submit-initiative-work tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "deliverable_uri"}, {ProtoField: "comments"}},
				},
				{
					RpcMethod:      "ApproveInitiative",
					Use:            "approve-initiative [initiative-id] [approved] [comments]",
					Short:          "Send a approve-initiative tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "approved"}, {ProtoField: "comments"}},
				},
				{
					RpcMethod:      "UnassignInitiative",
					Use:            "unassign-initiative [initiative-id] [reason]",
					Short:          "Release an assignment and return the initiative to OPEN",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "CompleteInitiative",
					Use:            "complete-initiative [initiative-id] [completion-notes]",
					Short:          "Send a complete-initiative tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "completion_notes"}},
				},
				{
					RpcMethod:      "Stake",
					Use:            "stake [target-type] [target-id] [amount]",
					Short:          "Send a stake tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "target_type"}, {ProtoField: "target_id"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "Unstake",
					Use:            "unstake [stake-id] [amount]",
					Short:          "Send a unstake tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "stake_id"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "CreateChallenge",
					Use:            "create-challenge [initiative-id] [reason] [staked-dream]",
					Short:          "Send a create-challenge tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "reason"}, {ProtoField: "staked_dream"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						// Naming the criterion the work fails is what turns a
						// challenge into a question a jury can adjudicate.
						"criteria_id": {Name: "criteria-id"},
						"evidence":    {Name: "evidence"},
					},
				},
				{
					RpcMethod:      "RespondToChallenge",
					Use:            "respond-to-challenge [challenge-id] [response]",
					Short:          "Send a respond-to-challenge tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}, {ProtoField: "response"}},
				},
				{
					RpcMethod:      "SubmitJurorVote",
					Use:            "submit-juror-vote [jury-review-id] [verdict] [confidence] [reasoning]",
					Short:          "Send a submit-juror-vote tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "jury_review_id"}, {ProtoField: "verdict"}, {ProtoField: "confidence"}, {ProtoField: "reasoning"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"criteria_votes": {Name: "criteria-votes"},
					},
				},
				{
					RpcMethod:      "FundReviewBounty",
					Use:            "fund-review-bounty [initiative-id] [amount]",
					Short:          "Escrow DREAM against an initiative to attract reviewers",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "ReclaimReviewBounty",
					Use:            "reclaim-review-bounty [initiative-id]",
					Short:          "Withdraw your own unpaid review bounty (before any verdict is filed)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},
				{
					RpcMethod:      "SubmitInitiativeReview",
					Use:            "submit-initiative-review [initiative-id] [approved] [comments]",
					Short:          "File a bonded reviewer's verdict on submitted work",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "approved"}, {ProtoField: "comments"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"criteria_votes": {Name: "criteria-votes"},
					},
				},
				{
					RpcMethod:      "SetVerificationPolicy",
					Use:            "set-verification-policy [project-id] [policy-json]",
					Short:          "Set how a project's initiatives are reviewed",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}, {ProtoField: "policy"}},
				},
				{
					RpcMethod:      "ResolveReviewEscalation",
					Use:            "resolve-review-escalation [initiative-id] [resolution] [reason]",
					Short:          "Operations Committee: settle a stalled review round",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "resolution"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "AcceptJuryDuty",
					Use:            "accept-jury-duty [jury-review-id]",
					Short:          "Accept a jury summons, committing to vote on it",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "jury_review_id"}},
				},
				{
					RpcMethod:      "DeclineJuryDuty",
					Use:            "decline-jury-duty [jury-review-id]",
					Short:          "Decline a jury summons, releasing the seat to be redrawn",
					Long:           "Decline a jury summons. Free and immediate — declining is never recorded against your participation rate, unlike ignoring the summons.",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "jury_review_id"}},
				},
				{
					RpcMethod:      "SubmitExpertTestimony",
					Use:            "submit-expert-testimony [jury-review-id] [opinion] [reasoning]",
					Short:          "Send a submit-expert-testimony tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "jury_review_id"}, {ProtoField: "opinion"}, {ProtoField: "reasoning"}},
				},
				{
					RpcMethod:      "AssignInterim",
					Use:            "assign-interim [interim-id] [assignee]",
					Short:          "Send a assign-interim tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "interim_id"}, {ProtoField: "assignee"}},
				},
				{
					RpcMethod:      "SubmitInterimWork",
					Use:            "submit-interim-work [interim-id] [deliverable-uri] [comments]",
					Short:          "Send a submit-interim-work tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "interim_id"}, {ProtoField: "deliverable_uri"}, {ProtoField: "comments"}},
				},
				{
					RpcMethod:      "ApproveInterim",
					Use:            "approve-interim [interim-id] [approved] [comments]",
					Short:          "Send a approve-interim tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "interim_id"}, {ProtoField: "approved"}, {ProtoField: "comments"}},
				},
				{
					RpcMethod:      "AbandonInterim",
					Use:            "abandon-interim [interim-id] [reason]",
					Short:          "Send a abandon-interim tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "interim_id"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "CompleteInterim",
					Use:            "complete-interim [interim-id] [completion-notes]",
					Short:          "Send a complete-interim tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "interim_id"}, {ProtoField: "completion_notes"}},
				},
				{
					RpcMethod:      "CreateInterim",
					Use:            "create-interim [interim-type] [reference-id] [reference-type] [complexity] [deadline]",
					Short:          "Send a create-interim tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "interim_type"}, {ProtoField: "reference_id"}, {ProtoField: "reference_type"}, {ProtoField: "complexity"}, {ProtoField: "deadline"}},
				},
				{
					RpcMethod:      "ChallengeContent",
					Use:            "challenge-content [target-type] [target-id] [reason] [staked-dream]",
					Short:          "Challenge bonded content (blog post, forum post, collection)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "target_type"}, {ProtoField: "target_id"}, {ProtoField: "reason"}, {ProtoField: "staked_dream"}},
				},
				{
					RpcMethod:      "RespondToContentChallenge",
					Use:            "respond-to-content-challenge [content-challenge-id] [response]",
					Short:          "Respond to a content challenge as the author",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "content_challenge_id"}, {ProtoField: "response"}},
				},
				{
					RpcMethod:      "RegisterZkPublicKey",
					Use:            "register-zk-public-key [zk-public-key]",
					Short:          "Send a RegisterZkPublicKey tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "zk_public_key", Varargs: true}},
				},
				{
					RpcMethod:      "CreateTag",
					Use:            "create-tag [name]",
					Short:          "Register a new tag in the x/rep tag registry",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "name"}},
				},
				{
					RpcMethod:      "ReportTag",
					Use:            "report-tag [tag-name] [reason]",
					Short:          "Report a tag for moderation review",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "tag_name"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "ResolveTagReport",
					Use:            "resolve-tag-report [tag-name] [action] [reserve-authority] [reserve-members-can-use]",
					Short:          "Resolve a tag report (0=dismiss, 1=remove, 2=reserve)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "tag_name"}, {ProtoField: "action"}, {ProtoField: "reserve_authority"}, {ProtoField: "reserve_members_can_use"}},
				},
				{
					RpcMethod:      "CreateTagBudget",
					Use:            "create-tag-budget [tag] [initial-pool] [members-only]",
					Short:          "Send a create-tag-budget tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "tag"}, {ProtoField: "initial_pool"}, {ProtoField: "members_only"}},
				},
				{
					RpcMethod:      "AwardFromTagBudget",
					Use:            "award-from-tag-budget [budget-id] [post-id] [amount] [reason]",
					Short:          "Send a award-from-tag-budget tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "budget_id"}, {ProtoField: "post_id"}, {ProtoField: "amount"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "TopUpTagBudget",
					Use:            "top-up-tag-budget [budget-id] [amount]",
					Short:          "Send a top-up-tag-budget tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "budget_id"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "ToggleTagBudget",
					Use:            "toggle-tag-budget [budget-id] [active]",
					Short:          "Send a toggle-tag-budget tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "budget_id"}, {ProtoField: "active"}},
				},
				{
					RpcMethod:      "WithdrawTagBudget",
					Use:            "withdraw-tag-budget [budget-id]",
					Short:          "Send a withdraw-tag-budget tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "budget_id"}},
				},
				{
					RpcMethod:      "BondRole",
					Use:            "bond-role [role-type] [amount]",
					Short:          "Bond DREAM against a role_type (generic bonded-role registration)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "role_type"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "UnbondRole",
					Use:            "unbond-role [role-type] [amount]",
					Short:          "Unbond DREAM from a role_type (generic bonded-role withdrawal)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "role_type"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "CancelUnbondRole",
					Use:            "cancel-unbond-role [role-type] [amount]",
					Short:          "Cancel part or all of an in-flight unbond (return it to active bond)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "role_type"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "ReportMember",
					Use:            "report-member [member] [reason] [recommended-action]",
					Short:          "Send a report-member tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}, {ProtoField: "reason"}, {ProtoField: "recommended_action"}},
				},
				{
					RpcMethod:      "CosignMemberReport",
					Use:            "cosign-member-report [member]",
					Short:          "Send a cosign-member-report tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}},
				},
				{
					RpcMethod:      "ResolveMemberReport",
					Use:            "resolve-member-report [member] [action] [reason]",
					Short:          "Send a resolve-member-report tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}, {ProtoField: "action"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "DefendMemberReport",
					Use:            "defend-member-report [defense]",
					Short:          "Send a defend-member-report tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "defense"}},
				},
				{
					RpcMethod:      "AppealGovAction",
					Use:            "appeal-gov-action [action-type] [action-target] [appeal-reason]",
					Short:          "Send a appeal-gov-action tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "action_type"}, {ProtoField: "action_target"}, {ProtoField: "appeal_reason"}},
				},
				{
					RpcMethod:      "ResolveGovActionAppeal",
					Use:            "resolve-gov-action-appeal [appeal-id] [verdict] [reason]",
					Short:          "Resolve a pending gov-action appeal (verdict: UPHELD or OVERTURNED)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "appeal_id"}, {ProtoField: "verdict"}, {ProtoField: "reason"}},
				},
				// this line is used by ignite scaffolding # autocli/tx
				{
					RpcMethod:      "CloseInitiative",
					Use:            "close-initiative [initiative-id] [reason]",
					Short:          "Retire an initiative and return its budget to the project",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "FundInitiativeBounty",
					Use:            "fund-initiative-bounty [initiative-id] [amount]",
					Short:          "Escrow DREAM against an initiative, paid to its assignee on completion",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "ReclaimInitiativeBounty",
					Use:            "reclaim-initiative-bounty [initiative-id]",
					Short:          "Reclaim your matured initiative bounty contributions while it is unassigned",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},
				{
					RpcMethod:      "RevokeInvitation",
					Use:            "revoke-invitation [invitation-id]",
					Short:          "Withdraw a pending invitation you sent (unlocks the stake, restores the credit)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "invitation_id"}},
				},
				{
					RpcMethod:      "RequestMigration",
					Use:            "request-migration [new-address]",
					Short:          "Send a RequestMigration tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "new_address"}},
				},
				{
					RpcMethod:      "AcceptMigration",
					Use:            "accept-migration [migration-id]",
					Short:          "Send a AcceptMigration tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "migration_id"}},
				},
				{
					RpcMethod:      "CancelMigration",
					Use:            "cancel-migration [migration-id]",
					Short:          "Send a CancelMigration tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "migration_id"}},
				},
				{
					RpcMethod:      "SetRecoveryCommitment",
					Use:            "set-recovery-commitment [commitment] [replaces]",
					Short:          "Send a SetRecoveryCommitment tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "commitment"}, {ProtoField: "replaces", Varargs: true}},
				},
				{
					RpcMethod:      "RemoveRecoveryCommitment",
					Use:            "remove-recovery-commitment [commitment]",
					Short:          "Send a RemoveRecoveryCommitment tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "commitment", Varargs: true}},
				},
				{
					RpcMethod:      "CommitRecovery",
					Use:            "commit-recovery [sealed]",
					Short:          "Send a CommitRecovery tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "sealed", Varargs: true}},
				},
				{
					RpcMethod:      "RevealRecovery",
					Use:            "reveal-recovery [member] [new-address] [preimage]",
					Short:          "Send a RevealRecovery tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}, {ProtoField: "new_address"}, {ProtoField: "preimage", Varargs: true}},
				},
				{
					RpcMethod:      "ObjectMigration",
					Use:            "object-migration [migration-id] [reason]",
					Short:          "Send a ObjectMigration tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "migration_id"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "SweepTombstone",
					Use:            "sweep-tombstone [tombstone]",
					Short:          "Send a SweepTombstone tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "tombstone"}},
				},
				{
					RpcMethod:      "ForceMigration",
					Use:            "force-migration [member] [new-address] [evidence-uri]",
					Short:          "Open a council-path member migration (Commons HR committee policy or gov signs)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "member"}, {ProtoField: "new_address"}, {ProtoField: "evidence_uri"}},
				},
				{
					RpcMethod: "ClearZkPublicKey",
					Use:       "clear-zk-public-key",
					Short:     "Zero your ZK public key at once (leaked shield secret); no cooldown, the next registration waits the activation delay",
				},
				{
					RpcMethod:      "CompleteProject",
					Use:            "complete-project [project-id]",
					Short:          "Send a complete-project tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}},
				},
				{
					RpcMethod:      "InviteExpertWitness",
					Use:            "invite-expert-witness [jury-review-id] [expert]",
					Short:          "Call an expert witness onto a pending initiative jury review (seated juror)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "jury_review_id"}, {ProtoField: "expert"}},
				},
				{
					RpcMethod:      "EndorseExpertWitness",
					Use:            "endorse-expert-witness [jury-review-id] [expert]",
					Short:          "Endorse another juror's expert invitation on a pending initiative jury review (seated juror who accepted or voted; not the inviter)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "jury_review_id"}, {ProtoField: "expert"}},
				},
				{
					RpcMethod:      "SponsorInitiative",
					Use:            "sponsor-initiative [initiative-id] [amount]",
					Short:          "Escrow your SPARK against an initiative, paid to its assignee on completion",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "ReclaimSponsorship",
					Use:            "reclaim-sponsorship [initiative-id]",
					Short:          "Reclaim your matured sponsorship while the initiative is unassigned",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}},
				},
				{
					RpcMethod:      "ReserveInitiativeSpark",
					Use:            "reserve-initiative-spark [initiative-id] [amount]",
					Short:          "Send a reserve-initiative-spark tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "initiative_id"}, {ProtoField: "amount"}},
				},
				{
					RpcMethod:      "AmendProject",
					Use:            "amend-project [project-id]",
					Short:          "Re-point your PROPOSED project at another council, change its category, or both",
					Long:           "Corrects a PROPOSED project without paying the creation fee again. --council takes commons, technical or ecosystem; --category takes a name from params.project_categories. A flag left out keeps the stored value.",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"council":       {Name: "council", Usage: "council to review the project: commons, technical or ecosystem"},
						"category_name": {Name: "category", Usage: "project category, one of params.project_categories"},
					},
				},
				{
					RpcMethod:      "SetProjectAdmins",
					Use:            "set-project-admins [project-id] [admins]...",
					Short:          "Set the whole list of members who help run your project (none clears it); new names are invited",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}, {ProtoField: "admins", Varargs: true}},
				},
				{
					RpcMethod:      "AcceptProjectAdmin",
					Use:            "accept-project-admin [project-id]",
					Short:          "Accept an invitation to administer a project",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}},
				},
				{
					RpcMethod:      "ResignProjectAdmin",
					Use:            "resign-project-admin [project-id]",
					Short:          "Step down as a project admin, or decline an invitation",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}},
				},
				{
					RpcMethod:      "UpdateProject",
					Use:            "update-project [project-id] [name] [description]",
					Short:          "Replace a project's name, description, tags, deliverables and milestones (creator or admin)",
					Long:           "Every field is written as given: a flag left out clears that list, so pass the current values of what you want to keep.",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "project_id"}, {ProtoField: "name"}, {ProtoField: "description"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"tags":         {Name: "tags"},
						"deliverables": {Name: "deliverables"},
						"milestones":   {Name: "milestones"},
					},
				},
			},
		},
	}
}
