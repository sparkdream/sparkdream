package forum

import (
	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/forum/types"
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
					RpcMethod: "ListPost",
					Use:       "list-post",
					Short:     "List all post",
				},
				{
					RpcMethod:      "GetPost",
					Use:            "get-post [id]",
					Short:          "Gets a post",
					Alias:          []string{"show-post"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod: "ListUserRateLimit",
					Use:       "list-user-rate-limit",
					Short:     "List all user-rate-limit",
				},
				{
					RpcMethod:      "GetUserRateLimit",
					Use:            "get-user-rate-limit [id]",
					Short:          "Gets a user-rate-limit",
					Alias:          []string{"show-user-rate-limit"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "user_address"}},
				},
				{
					RpcMethod: "ListUserReactionLimit",
					Use:       "list-user-reaction-limit",
					Short:     "List all user-reaction-limit",
				},
				{
					RpcMethod:      "GetUserReactionLimit",
					Use:            "get-user-reaction-limit [id]",
					Short:          "Gets a user-reaction-limit",
					Alias:          []string{"show-user-reaction-limit"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "user_address"}},
				},
				{
					RpcMethod: "ListSentinelActivity",
					Use:       "list-sentinel-activity",
					Short:     "List all sentinel-activity",
				},
				{
					RpcMethod:      "GetSentinelActivity",
					Use:            "get-sentinel-activity [id]",
					Short:          "Gets a sentinel-activity",
					Alias:          []string{"show-sentinel-activity"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "address"}},
				},
				{
					RpcMethod: "ListHideRecord",
					Use:       "list-hide-record",
					Short:     "List all hide-record",
				},
				{
					RpcMethod:      "GetHideRecord",
					Use:            "get-hide-record [id]",
					Short:          "Gets a hide-record",
					Alias:          []string{"show-hide-record"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod: "ListThreadLockRecord",
					Use:       "list-thread-lock-record",
					Short:     "List all thread-lock-record",
				},
				{
					RpcMethod:      "GetThreadLockRecord",
					Use:            "get-thread-lock-record [id]",
					Short:          "Gets a thread-lock-record",
					Alias:          []string{"show-thread-lock-record"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},
				{
					RpcMethod: "ListThreadMoveRecord",
					Use:       "list-thread-move-record",
					Short:     "List all thread-move-record",
				},
				{
					RpcMethod:      "GetThreadMoveRecord",
					Use:            "get-thread-move-record [id]",
					Short:          "Gets a thread-move-record",
					Alias:          []string{"show-thread-move-record"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},
				{
					RpcMethod: "ListPostFlag",
					Use:       "list-post-flag",
					Short:     "List all post-flag",
				},
				{
					RpcMethod:      "GetPostFlag",
					Use:            "get-post-flag [id]",
					Short:          "Gets a post-flag",
					Alias:          []string{"show-post-flag"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod: "ListBounty",
					Use:       "list-bounty",
					Short:     "List all bounty",
				},
				{
					RpcMethod:      "GetBounty",
					Use:            "get-bounty [id]",
					Short:          "Gets a bounty by id",
					Alias:          []string{"show-bounty"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}},
				},
				{
					RpcMethod: "ListThreadMetadata",
					Use:       "list-thread-metadata",
					Short:     "List all thread-metadata",
				},
				{
					RpcMethod:      "GetThreadMetadata",
					Use:            "get-thread-metadata [id]",
					Short:          "Gets a thread-metadata",
					Alias:          []string{"show-thread-metadata"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}},
				},
				{
					RpcMethod: "ListThreadFollow",
					Use:       "list-thread-follow",
					Short:     "List all thread-follow",
				},
				{
					RpcMethod:      "GetThreadFollow",
					Use:            "get-thread-follow [id]",
					Short:          "Gets a thread-follow",
					Alias:          []string{"show-thread-follow"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "follower"}},
				},
				{
					RpcMethod: "ListThreadFollowCount",
					Use:       "list-thread-follow-count",
					Short:     "List all thread-follow-count",
				},
				{
					RpcMethod:      "GetThreadFollowCount",
					Use:            "get-thread-follow-count [id]",
					Short:          "Gets a thread-follow-count",
					Alias:          []string{"show-thread-follow-count"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}},
				},
				{
					RpcMethod: "ListArchiveMetadata",
					Use:       "list-archive-metadata",
					Short:     "List all archive-metadata",
				},
				{
					RpcMethod:      "GetArchiveMetadata",
					Use:            "get-archive-metadata [id]",
					Short:          "Gets a archive-metadata",
					Alias:          []string{"show-archive-metadata"},
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},
				{
					RpcMethod:      "Posts",
					Use:            "posts [category-id] [status]",
					Short:          "Query posts",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "category_id"}, {ProtoField: "status"}},
				},

				{
					RpcMethod:      "Thread",
					Use:            "thread [root-id]",
					Short:          "Query thread",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},

				{
					RpcMethod:      "UserPosts",
					Use:            "user-posts [author]",
					Short:          "Query user-posts",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "author"}},
				},

				{
					RpcMethod:      "ArchiveCooldown",
					Use:            "archive-cooldown [root-id]",
					Short:          "Query archive-cooldown",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},

				{
					RpcMethod:      "ForumStatus",
					Use:            "forum-status ",
					Short:          "Query forum-status",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{},
				},

				{
					RpcMethod:      "AppealCooldown",
					Use:            "appeal-cooldown [post-id]",
					Short:          "Query appeal-cooldown",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},

				{
					RpcMethod:      "PinnedPosts",
					Use:            "pinned-posts [category-id]",
					Short:          "Query pinned-posts",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "category_id"}},
				},

				{
					RpcMethod:      "LockedThreads",
					Use:            "locked-threads ",
					Short:          "Query locked-threads",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{},
				},

				{
					RpcMethod:      "ThreadLockStatus",
					Use:            "thread-lock-status [root-id]",
					Short:          "Query thread-lock-status",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},

				{
					RpcMethod:      "TopPosts",
					Use:            "top-posts [category-id] [time-range]",
					Short:          "Query top-posts",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "category_id"}, {ProtoField: "time_range"}},
				},

				{
					RpcMethod:      "ThreadFollowers",
					Use:            "thread-followers [thread-id]",
					Short:          "Query thread-followers",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}},
				},

				{
					RpcMethod:      "UserFollowedThreads",
					Use:            "user-followed-threads [user]",
					Short:          "Query user-followed-threads",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "user"}},
				},

				{
					RpcMethod:      "IsFollowingThread",
					Use:            "is-following-thread [thread-id] [user]",
					Short:          "Query is-following-thread",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}, {ProtoField: "user"}},
				},

				{
					RpcMethod:      "BountyByThread",
					Use:            "bounty-by-thread [thread-id]",
					Short:          "Query bounty-by-thread",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}},
				},

				{
					RpcMethod:      "ActiveBounties",
					Use:            "active-bounties ",
					Short:          "Query active-bounties",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{},
				},

				{
					RpcMethod:      "UserBounties",
					Use:            "user-bounties [user]",
					Short:          "Query user-bounties",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "user"}},
				},

				{
					RpcMethod:      "BountyExpiringSoon",
					Use:            "bounty-expiring-soon [within-seconds]",
					Short:          "Query bounty-expiring-soon",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "within_seconds"}},
				},

				{
					RpcMethod:      "PostFlags",
					Use:            "post-flags [post-id]",
					Short:          "Query post-flags",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},

				{
					RpcMethod:      "FlagReviewQueue",
					Use:            "flag-review-queue ",
					Short:          "Query flag-review-queue",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{},
				},

				{
					RpcMethod:      "PostContent",
					Use:            "post-content [post-id]",
					Short:          "Full content of one forum post, including media-flagged content withheld from list and show queries",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "Poll",
					Use:            "poll [post-id]",
					Short:          "Show the member poll attached to a thread root, with its tallies",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod: "Polls",
					Use:       "polls [--status status]",
					Short:     "List member polls by status (open polls when no status is given)",
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"status": {Name: "status", Usage: "poll status: open (default), closed or cancelled"},
					},
				},
				{
					RpcMethod:      "PollVotes",
					Use:            "poll-votes [post-id]",
					Short:          "List the open votes cast on a member poll (kept for a retention window after it closes)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "PollVote",
					Use:            "poll-vote [post-id] [voter]",
					Short:          "Show the open vote a member cast on a member poll",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}, {ProtoField: "voter"}},
				},
				{
					RpcMethod:      "Discussions",
					Use:            "discussions [subject]",
					Short:          "List the live threads about a subject, pinned ones first",
					Long:           "List the live forum threads about a subject. A subject is a content reference such as blog/post/42, collect/collection/3, rep/project/2, rep/initiative/5, artifact/class/4, artifact/token/4/17, commons/proposal/12, commons/poll/3, gov/proposal/1 or reveal/contribution/6.",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "subject"}},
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
					Skip:      true, // skipped because council-gated
				},
				{
					RpcMethod:      "CreatePost",
					Use:            "create-post [category-id] [parent-id] [content] [--tags tags] [--content-type type] [--subjects refs]",
					Short:          "Send a create-post tx",
					Long:           commontypes.ContentLicenseNotice,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "category_id"}, {ProtoField: "parent_id"}, {ProtoField: "content"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"content_type": {Name: "content-type", Usage: "content type hint, lowercase enum value (e.g. text, markdown, html)"},
					},
				},
				{
					RpcMethod:      "EditPost",
					Use:            "edit-post [post-id] [new-content] [--tags tags] [--content-type type]",
					Short:          "Send an edit-post tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}, {ProtoField: "new_content"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"content_type": {Name: "content-type", Usage: "content type hint, lowercase enum value (e.g. text, markdown, html)"},
					},
				},
				{
					RpcMethod:      "DeletePost",
					Use:            "delete-post [post-id]",
					Short:          "Send a delete-post tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "FreezeThread",
					Use:            "freeze-thread [root-id]",
					Short:          "Send a freeze-thread tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},
				{
					RpcMethod:      "UnarchiveThread",
					Use:            "unarchive-thread [root-id]",
					Short:          "Send a unarchive-thread tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},
				{
					RpcMethod:      "PinPost",
					Use:            "pin-post [post-id] [priority]",
					Short:          "Send a pin-post tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}, {ProtoField: "priority"}},
				},
				{
					RpcMethod:      "UnpinPost",
					Use:            "unpin-post [post-id]",
					Short:          "Send a unpin-post tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "MakePostPermanent",
					Use:            "make-post-permanent [post-id]",
					Short:          "Promote an ephemeral post (root or reply) to permanent",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "LockThread",
					Use:            "lock-thread [root-id] [reason]",
					Short:          "Send a lock-thread tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}, {ProtoField: "reason"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"authority": {Name: "authority", Usage: "moderation authority: auto (default, sentinel-first), sentinel (force sentinel), council (force committee)"},
					},
				},
				{
					RpcMethod:      "UnlockThread",
					Use:            "unlock-thread [root-id]",
					Short:          "Send a unlock-thread tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},
				{
					RpcMethod:      "MoveThread",
					Use:            "move-thread [root-id] [new-category-id] [reason]",
					Short:          "Send a move-thread tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}, {ProtoField: "new_category_id"}, {ProtoField: "reason"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"authority": {Name: "authority", Usage: "moderation authority: auto (default, sentinel-first), sentinel (force sentinel), council (force committee)"},
					},
				},
				{
					RpcMethod:      "FollowThread",
					Use:            "follow-thread [thread-id]",
					Short:          "Send a follow-thread tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}},
				},
				{
					RpcMethod:      "UnfollowThread",
					Use:            "unfollow-thread [thread-id]",
					Short:          "Send a unfollow-thread tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}},
				},
				{
					RpcMethod:      "UpvotePost",
					Use:            "upvote-post [post-id]",
					Short:          "Send a upvote-post tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "DownvotePost",
					Use:            "downvote-post [post-id]",
					Short:          "Send a downvote-post tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "FlagPost",
					Use:            "flag-post [post-id] [category] [reason]",
					Short:          "Send a flag-post tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}, {ProtoField: "category"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "DismissFlags",
					Use:            "dismiss-flags [post-id] [reason]",
					Short:          "Send a dismiss-flags tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "HidePost",
					Use:            "hide-post [post-id] [reason-code] [reason-text]",
					Short:          "Send a hide-post tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}, {ProtoField: "reason_code"}, {ProtoField: "reason_text"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"authority": {Name: "authority", Usage: "moderation authority: auto (default, sentinel-first), sentinel (force sentinel), council (force committee)"},
					},
				},
				{
					RpcMethod:      "UnhidePost",
					Use:            "unhide-post [post-id]",
					Short:          "Reverse a hide; sentinel within self-correction window OR Commons Operations Committee / governance anytime",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "AppealPost",
					Use:            "appeal-post [post-id]",
					Short:          "Send a appeal-post tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "AppealThreadLock",
					Use:            "appeal-thread-lock [root-id]",
					Short:          "Send a appeal-thread-lock tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},
				{
					RpcMethod:      "AppealThreadMove",
					Use:            "appeal-thread-move [root-id]",
					Short:          "Send a appeal-thread-move tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "root_id"}},
				},
				{
					RpcMethod:      "CreateBounty",
					Use:            "create-bounty [thread-id] [amount] [duration]",
					Short:          "Send a create-bounty tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}, {ProtoField: "amount"}, {ProtoField: "duration"}},
				},
				{
					RpcMethod:      "AwardBounty",
					Use:            "award-bounty [bounty-id]",
					Short:          "Send a award-bounty tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "bounty_id"}},
				},
				{
					RpcMethod:      "IncreaseBounty",
					Use:            "increase-bounty [bounty-id] [additional-amount]",
					Short:          "Send a increase-bounty tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "bounty_id"}, {ProtoField: "additional_amount"}},
				},
				{
					RpcMethod:      "CancelBounty",
					Use:            "cancel-bounty [bounty-id]",
					Short:          "Send a cancel-bounty tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "bounty_id"}},
				},
				{
					RpcMethod:      "AssignBountyToReply",
					Use:            "assign-bounty-to-reply [thread-id] [reply-id] [reason]",
					Short:          "Send a assign-bounty-to-reply tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}, {ProtoField: "reply_id"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "PinReply",
					Use:            "pin-reply [thread-id] [reply-id]",
					Short:          "Send a pin-reply tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}, {ProtoField: "reply_id"}},
				},
				{
					RpcMethod:      "UnpinReply",
					Use:            "unpin-reply [thread-id] [reply-id]",
					Short:          "Send a unpin-reply tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}, {ProtoField: "reply_id"}},
				},
				{
					RpcMethod:      "DisputePin",
					Use:            "dispute-pin [thread-id] [reply-id] [reason]",
					Short:          "Send a dispute-pin tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}, {ProtoField: "reply_id"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "MarkAcceptedReply",
					Use:            "mark-accepted-reply [thread-id] [reply-id]",
					Short:          "Send a mark-accepted-reply tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}, {ProtoField: "reply_id"}},
				},
				{
					RpcMethod:      "ConfirmProposedReply",
					Use:            "confirm-proposed-reply [thread-id]",
					Short:          "Send a confirm-proposed-reply tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}},
				},
				{
					RpcMethod:      "RejectProposedReply",
					Use:            "reject-proposed-reply [thread-id] [reason]",
					Short:          "Send a reject-proposed-reply tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}, {ProtoField: "reason"}},
				},
				{
					RpcMethod:      "SetForumPaused",
					Use:            "set-forum-paused [paused]",
					Short:          "Send a set-forum-paused tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "paused"}},
				},
				{
					RpcMethod:      "SetModerationPaused",
					Use:            "set-moderation-paused [paused]",
					Short:          "Send a set-moderation-paused tx",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "paused"}},
				},
				// this line is used by ignite scaffolding # autocli/tx
				{
					RpcMethod:      "SetThreadProposalsLock",
					Use:            "set-thread-proposals-lock [thread-id] [locked]",
					Short:          "Open or close a thread to sentinel accepted-reply proposals (author only)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "thread_id"}, {ProtoField: "locked"}},
				},
				{
					RpcMethod:      "OpenPoll",
					Use:            "open-poll [category-id] [duration-seconds] [content] [options]... [--min-trust-level level] [--secret-ballot] [--tags tags] [--content-type type] [--subjects refs]",
					Short:          "Open a non-binding member poll as a new thread",
					Long:           "Open a non-binding member poll as a new thread in a category. Give 2 to 10 options after the content. Active members at --min-trust-level (0-4, default 0: every member) or above may vote until duration-seconds have passed; the deadline cannot be changed afterwards.\n\n" + commontypes.ContentLicenseNotice,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "category_id"}, {ProtoField: "duration_seconds"}, {ProtoField: "content"}, {ProtoField: "options", Varargs: true}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"content_type":    {Name: "content-type", Usage: "content type hint, lowercase enum value (e.g. text, markdown, html)"},
						"min_trust_level": {Name: "min-trust-level", Usage: "audience: the lowest x/rep trust level (0-4) that may vote"},
						"secret_ballot":   {Name: "secret-ballot", Usage: "votes are cast through x/shield only and no voter is recorded"},
					},
				},
				{
					RpcMethod:      "VotePoll",
					Use:            "vote-poll [post-id] [option]",
					Short:          "Cast one final vote on a member poll (option is the index into its options, from 0)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}, {ProtoField: "option"}},
				},
				{
					RpcMethod:      "CancelPoll",
					Use:            "cancel-poll [post-id]",
					Short:          "Withdraw an open member poll nobody has voted on (the thread stays)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "SetThreadSubjects",
					Use:            "set-thread-subjects [post-id] [subjects]...",
					Short:          "Replace what your thread is about (no subjects clears the list)",
					Long:           "Replace the subjects of a thread you wrote: up to 3 content references such as rep/initiative/5 or commons/proposal/12. Give none to clear the list.",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "post_id"}, {ProtoField: "subjects", Varargs: true}},
				},
				{
					RpcMethod:      "PinDiscussion",
					Use:            "pin-discussion [subject] [post-id]",
					Short:          "Pin a thread to the top of the discussion list of content you manage",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "subject"}, {ProtoField: "post_id"}},
				},
				{
					RpcMethod:      "UnpinDiscussion",
					Use:            "unpin-discussion [subject] [post-id]",
					Short:          "Remove a pinned thread from the discussion list of content you manage",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "subject"}, {ProtoField: "post_id"}},
				},
			},
		},
	}
}
