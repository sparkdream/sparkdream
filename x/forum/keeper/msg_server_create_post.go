package keeper

import (
	"context"
	"fmt"
	"strings"

	commontypes "sparkdream/x/common/types"
	"sparkdream/x/forum/types"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	reptypes "sparkdream/x/rep/types"
)

// validatePostTags validates a list of tags for use on a post and bumps usage
// metadata for every tag in the list via the rep tag registry. Unknown tags
// are rejected (no auto-creation). Used on the create path where every tag is
// new to the post.
func (k msgServer) validatePostTags(ctx context.Context, tags []string, now int64) error {
	if err := k.validatePostTagsNoIncrement(ctx, tags); err != nil {
		return err
	}
	for _, tagName := range tags {
		if err := k.repKeeper.IncrementTagUsage(ctx, tagName, now); err != nil {
			return errorsmod.Wrap(err, "failed to update tag metadata")
		}
	}
	return nil
}

// validatePostTagsNoIncrement runs the same validation as validatePostTags
// (count, format, length, registry existence, reserved check, duplicates) but
// does not touch tag usage metadata. Update paths use this so they can
// selectively increment only tags genuinely new on this edit.
func (k msgServer) validatePostTagsNoIncrement(ctx context.Context, tags []string) error {
	if uint64(len(tags)) > types.DefaultMaxTagsPerPost {
		return errorsmod.Wrapf(types.ErrTagLimitExceeded, "max %d tags per post", types.DefaultMaxTagsPerPost)
	}
	if k.repKeeper == nil {
		return errorsmod.Wrap(types.ErrTagNotFound, "tag registry not available")
	}

	seen := make(map[string]bool, len(tags))
	for _, tagName := range tags {
		if seen[tagName] {
			return errorsmod.Wrapf(types.ErrInvalidTag, "duplicate tag: %s", tagName)
		}
		seen[tagName] = true

		if uint64(len(tagName)) > types.DefaultMaxTagLength {
			return errorsmod.Wrapf(types.ErrMaxTagLength, "tag %q exceeds max length %d", tagName, types.DefaultMaxTagLength)
		}

		if !commontypes.ValidateTagFormat(tagName) {
			return errorsmod.Wrapf(types.ErrInvalidTag, "tag %q does not match required format", tagName)
		}

		exists, err := k.repKeeper.TagExists(ctx, tagName)
		if err != nil {
			return errorsmod.Wrapf(err, "failed to check tag %q", tagName)
		}
		if !exists {
			return errorsmod.Wrapf(types.ErrTagNotFound, "tag %q not found", tagName)
		}

		reserved, err := k.repKeeper.IsReservedTag(ctx, tagName)
		if err != nil {
			return errorsmod.Wrapf(err, "failed to check reserved tag %q", tagName)
		}
		if reserved {
			return errorsmod.Wrapf(types.ErrReservedTag, "tag %q is reserved", tagName)
		}
	}

	return nil
}

func (k msgServer) CreatePost(ctx context.Context, msg *types.MsgCreatePost) (*types.MsgCreatePostResponse, error) {
	if _, err := k.createPost(ctx, msg); err != nil {
		return nil, err
	}
	return &types.MsgCreatePostResponse{}, nil
}

// createPost creates a post or reply and returns its id. It is the whole of
// MsgCreatePost; MsgOpenPoll creates its thread root through it, so a poll's
// thread passes exactly the gates, fees and limits of any other.
func (k msgServer) createPost(ctx context.Context, msg *types.MsgCreatePost) (uint64, error) {
	if _, err := k.addressCodec.StringToBytes(msg.Creator); err != nil {
		return 0, errorsmod.Wrap(err, "invalid creator address")
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().Unix()

	// Check forum_paused param
	params, err := k.Params.Get(ctx)
	if err != nil {
		params = types.DefaultParams()
	}
	if params.ForumPaused {
		return 0, types.ErrForumPaused
	}

	if k.commonsKeeper == nil {
		return 0, errorsmod.Wrap(types.ErrCategoryNotFound, "category registry unavailable")
	}

	// Variables for thread context
	var rootID uint64
	var parentPost types.Post
	var rootPost types.Post
	var depth uint64

	// A reply belongs to its thread's category: resolve the root first so the
	// write gates below are checked against the thread's real category, not
	// whatever the message claims.
	categoryID := msg.CategoryId
	if msg.ParentId != 0 {
		parentPost, err = k.Post.Get(ctx, msg.ParentId)
		if err != nil {
			return 0, errorsmod.Wrap(types.ErrParentPostNotFound, fmt.Sprintf("parent post %d not found", msg.ParentId))
		}
		if parentPost.ParentId == 0 {
			rootID = msg.ParentId
		} else {
			rootID = parentPost.RootId
		}
		rootPost, err = k.Post.Get(ctx, rootID)
		if err != nil {
			return 0, errorsmod.Wrap(types.ErrPostNotFound, fmt.Sprintf("root post %d not found", rootID))
		}
		if msg.CategoryId != 0 && msg.CategoryId != rootPost.CategoryId {
			return 0, errorsmod.Wrapf(types.ErrInvalidCategoryId,
				"reply category %d does not match thread category %d", msg.CategoryId, rootPost.CategoryId)
		}
		categoryID = rootPost.CategoryId
	}

	category, catOk := k.commonsKeeper.GetCategory(ctx, categoryID)
	if !catOk {
		return 0, errorsmod.Wrap(types.ErrCategoryNotFound, fmt.Sprintf("category %d not found", categoryID))
	}

	// Check category write permissions
	isMember := k.IsMember(ctx, msg.Creator)
	isAuthorized := k.isCouncilAuthorized(ctx, msg.Creator, "commons", "operations")

	if category.AdminOnlyWrite && !isAuthorized {
		return 0, types.ErrAdminOnlyWrite
	}
	if category.MembersOnlyWrite && !isMember && !isAuthorized {
		return 0, types.ErrMembersOnlyWrite
	}

	maxContentSize := params.MaxContentSize
	if maxContentSize == 0 {
		maxContentSize = types.DefaultMaxContentSize
	}
	maxReplyDepth := params.MaxReplyDepth
	if maxReplyDepth == 0 {
		maxReplyDepth = types.DefaultMaxReplyDepth
	}

	// Handle replies
	if msg.ParentId != 0 {
		// Check parent post status — cannot reply to hidden/deleted/archived posts
		switch parentPost.Status {
		case types.PostStatus_POST_STATUS_HIDDEN:
			return 0, errorsmod.Wrap(types.ErrPostAlreadyHidden, fmt.Sprintf("parent post %d is hidden", msg.ParentId))
		case types.PostStatus_POST_STATUS_DELETED:
			return 0, errorsmod.Wrap(types.ErrPostDeleted, fmt.Sprintf("parent post %d has been deleted", msg.ParentId))
		case types.PostStatus_POST_STATUS_ARCHIVED:
			return 0, errorsmod.Wrap(types.ErrPostArchived, fmt.Sprintf("parent post %d is archived", msg.ParentId))
		}

		// An archived or hidden thread takes no new replies.
		switch rootPost.Status {
		case types.PostStatus_POST_STATUS_ARCHIVED:
			return 0, errorsmod.Wrap(types.ErrPostArchived, fmt.Sprintf("thread %d is archived", rootID))
		case types.PostStatus_POST_STATUS_HIDDEN:
			return 0, errorsmod.Wrap(types.ErrPostAlreadyHidden, fmt.Sprintf("thread %d is hidden", rootID))
		}

		// Check if thread is locked
		if rootPost.Locked {
			return 0, types.ErrThreadLocked
		}

		// Check reply depth
		depth = parentPost.Depth + 1
		if depth > uint64(maxReplyDepth) {
			return 0, errorsmod.Wrapf(types.ErrMaxReplyDepthExceeded, "max depth is %d", maxReplyDepth)
		}
	}

	// Validate content
	if msg.Content == "" {
		return 0, types.ErrEmptyContent
	}
	if uint64(len(msg.Content)) > maxContentSize {
		return 0, errorsmod.Wrapf(types.ErrContentTooLarge, "max size is %d bytes", maxContentSize)
	}

	// Media rules + scan fee (docs/content-scanning.md §9).
	{
		creatorAddr, _ := sdk.AccAddressFromBech32(msg.Creator)
		if err := k.checkMediaWrite(ctx, msg.Creator, creatorAddr, commontypes.LabelBody(msg.ContentType, msg.Content).Flags, msg.AuthorBond, params); err != nil {
			return 0, err
		}
	}

	// Charge cost_per_byte storage fee (burned). An anonymous poster would be
	// spending the shield module's gas reserve, not their own SPARK, so the
	// fee doesn't apply.
	if !params.CostPerByteExempt && params.CostPerByteAmount.IsPositive() && !k.isAnonymous(msg.Creator) {
		contentBytes := int64(len(msg.Content))
		storageFee := sdk.NewCoin(k.BondDenom(ctx),
			params.CostPerByteAmount.MulRaw(contentBytes))
		if storageFee.IsPositive() {
			creatorAddr, _ := sdk.AccAddressFromBech32(msg.Creator)
			if err := k.bankKeeper.SendCoinsFromAccountToModule(ctx, creatorAddr, types.ModuleName, sdk.NewCoins(storageFee)); err != nil {
				return 0, errorsmod.Wrap(err, "failed to charge storage fee")
			}
			if err := k.bankKeeper.BurnCoins(ctx, types.ModuleName, sdk.NewCoins(storageFee)); err != nil {
				return 0, errorsmod.Wrap(err, "failed to burn storage fee")
			}
		}
	}

	// Validate tags
	if len(msg.Tags) > 0 {
		if err := k.validatePostTags(ctx, msg.Tags, now); err != nil {
			return 0, err
		}
	}

	// Check rate limit. Anonymous posts share the shield module address, so
	// x/shield's per-identity rate limit applies to them instead.
	if !k.isAnonymous(msg.Creator) {
		if err := k.checkAndUpdateRateLimit(ctx, msg.Creator, now, params.DailyPostLimit); err != nil {
			return 0, err
		}
	}

	// Discussion subjects (docs/x-forum-spec.md §19): what a new thread is
	// about. Only a thread root has them and only a member points a thread
	// at something (an anonymous poster is a proven member).
	if len(msg.Subjects) > 0 {
		if msg.ParentId != 0 {
			return 0, errorsmod.Wrap(types.ErrSubjectsNotAllowed, "only a thread root has subjects")
		}
		if !isMember {
			return 0, errorsmod.Wrap(types.ErrNotMember, "only an active member opens a thread about a subject")
		}
		if err := k.checkAddedSubjects(ctx, msg.Subjects, nil); err != nil {
			return 0, err
		}
	}

	// Validate initiative reference before creating the post
	if msg.InitiativeId > 0 && k.repKeeper != nil {
		if err := k.repKeeper.ValidateInitiativeReference(ctx, msg.InitiativeId); err != nil {
			return 0, errorsmod.Wrapf(types.ErrInvalidInitiativeRef, "initiative %d: %s", msg.InitiativeId, err.Error())
		}
	}

	// Generate post ID
	postID, err := k.PostSeq.Next(ctx)
	if err != nil {
		return 0, errorsmod.Wrap(err, "failed to generate post ID")
	}

	// Determine expiration (member = permanent, non-member = ephemeral)
	var expirationTime int64
	if !isMember {
		expirationTime = now + params.EphemeralTtl
		// Charge spam tax to non-members; split 50/50 burn / sentinel reward pool.
		// Anonymous posters count as members (IsMember), so they never reach
		// here; the explicit check keeps the shield gas reserve uncharged even
		// if that changes.
		if params.SpamTaxAmount.IsPositive() && !k.isAnonymous(msg.Creator) {
			creatorAddr, _ := sdk.AccAddressFromBech32(msg.Creator)
			spamTaxCoins := sdk.NewCoins(sdk.NewCoin(k.BondDenom(ctx), params.SpamTaxAmount))
			if err := k.bankKeeper.SendCoinsFromAccountToModule(ctx, creatorAddr, types.ModuleName, spamTaxCoins); err != nil {
				return 0, errorsmod.Wrap(err, "failed to charge spam tax")
			}
			if err := k.distributeSpamTax(ctx, spamTaxCoins, "post"); err != nil {
				return 0, err
			}
		}
	}

	// Create post
	post := types.Post{
		PostId:         postID,
		CategoryId:     categoryID,
		RootId:         rootID,
		ParentId:       msg.ParentId,
		Author:         msg.Creator,
		Content:        msg.Content,
		CreatedAt:      now,
		ExpirationTime: expirationTime,
		Status:         types.PostStatus_POST_STATUS_ACTIVE,
		Depth:          depth,
		Tags:           msg.Tags,
		ContentType:    msg.ContentType,
		InitiativeId:   msg.InitiativeId,
		Subjects:       msg.Subjects,
	}
	applyPostMediaLabels(&post)

	// Store post
	if err := k.Post.Set(ctx, postID, post); err != nil {
		return 0, errorsmod.Wrap(err, "failed to store post")
	}

	// Index replies under their thread so thread-wide operations (freeze /
	// unarchive) walk one thread, not the whole store; index roots under
	// their category for category-deletion checks.
	if msg.ParentId != 0 {
		if err := k.PostsByRoot.Set(ctx, collections.Join(rootID, postID)); err != nil {
			return 0, errorsmod.Wrap(err, "failed to index reply under thread")
		}
	} else if err := k.RootsByCategory.Set(ctx, collections.Join(post.CategoryId, postID)); err != nil {
		return 0, errorsmod.Wrap(err, "failed to index thread under category")
	}
	if err := k.indexSubjects(ctx, postID, nil, post.Subjects); err != nil {
		return 0, errorsmod.Wrap(err, "failed to index the thread's subjects")
	}

	// A reply is engagement the parent's author may earn XP for.
	if msg.ParentId != 0 {
		k.notifySeason(ctx, "OnForumReplyReceived", func(sk types.SeasonKeeper) error {
			return sk.OnForumReplyReceived(ctx, parentPost.Author, msg.Creator, parentPost.PostId)
		})
	}
	// FORUM-S2-8: seed PostsByUpvotes (root posts only) so newly-created
	// posts are eligible for the TopPosts query at zero votes.
	if post.ParentId == 0 {
		if err := k.PostsByUpvotes.Set(ctx, collections.Join(post.UpvoteCount, postID)); err != nil {
			return 0, errorsmod.Wrap(err, "failed to seed upvote index")
		}
	}

	// Register initiative reference link for conviction propagation
	if msg.InitiativeId > 0 && k.repKeeper != nil {
		if err := k.repKeeper.RegisterContentInitiativeLink(ctx, msg.InitiativeId, int32(reptypes.StakeTargetType_STAKE_TARGET_FORUM_CONTENT), postID); err != nil {
			return 0, errorsmod.Wrap(err, "failed to register content initiative link")
		}
	}

	// Create author bond if requested (requires repKeeper)
	if msg.AuthorBond != nil && msg.AuthorBond.IsPositive() && k.repKeeper != nil {
		creatorAddr, _ := sdk.AccAddressFromBech32(msg.Creator)
		if _, err := k.repKeeper.CreateAuthorBond(ctx, creatorAddr, reptypes.StakeTargetType_STAKE_TARGET_FORUM_AUTHOR_BOND, postID, *msg.AuthorBond); err != nil {
			return 0, errorsmod.Wrap(err, "failed to create author bond")
		}
	}

	// Enqueue ephemeral post for pruning
	if expirationTime > 0 {
		if err := k.ExpirationQueue.Set(ctx, collections.Join(expirationTime, postID)); err != nil {
			return 0, errorsmod.Wrap(err, "failed to enqueue post for expiration")
		}
		// Index by author so the membership-driven promotion queue can find
		// it in O(promoted) without scanning ExpirationQueue. No-op for
		// module-account (anonymous) authors.
		if err := k.AddEphemeralAuthorIndex(ctx, msg.Creator, postID); err != nil {
			return 0, errorsmod.Wrap(err, "failed to index ephemeral post by author")
		}
	}

	// Handle salvation for ephemeral parent posts
	if msg.ParentId != 0 && isMember && parentPost.ExpirationTime > 0 {
		// Member replying to ephemeral post - attempt salvation
		if err := k.salvageAncestors(ctx, msg.Creator, msg.ParentId, now); err != nil {
			// Log but don't fail - salvation is best effort
			sdkCtx.Logger().Info("salvation failed", "error", err)
		}
	}

	// Emit event
	sdkCtx.EventManager().EmitEvent(
		sdk.NewEvent(
			"post_created",
			sdk.NewAttribute("post_id", fmt.Sprintf("%d", postID)),
			sdk.NewAttribute("category_id", fmt.Sprintf("%d", categoryID)),
			sdk.NewAttribute("parent_id", fmt.Sprintf("%d", msg.ParentId)),
			sdk.NewAttribute("author", msg.Creator),
			sdk.NewAttribute("is_ephemeral", fmt.Sprintf("%t", expirationTime > 0)),
			sdk.NewAttribute("tags", strings.Join(msg.Tags, ",")),
			sdk.NewAttribute("subjects", strings.Join(msg.Subjects, ",")),
		),
	)

	return postID, nil
}

// checkAndUpdateRateLimit checks and updates the post rate limit for a user.
// limit==0 disables the gate.
func (k msgServer) checkAndUpdateRateLimit(ctx context.Context, addr string, now int64, limit uint64) error {
	if limit == 0 {
		return nil
	}

	rateLimit, err := k.UserRateLimit.Get(ctx, addr)
	if err != nil {
		// Create new rate limit record
		rateLimit = types.UserRateLimit{
			UserAddress:        addr,
			CurrentEpochCount:  0,
			PreviousEpochCount: 0,
			CurrentEpochStart:  now,
			LastPostTime:       0,
		}
	}

	// Epoch rotation (24h epochs)
	const epochDuration int64 = 86400
	if now-rateLimit.CurrentEpochStart >= epochDuration {
		rateLimit.PreviousEpochCount = rateLimit.CurrentEpochCount
		rateLimit.CurrentEpochCount = 0
		rateLimit.CurrentEpochStart = now
	}

	// Sliding-window count, evaluated in exact integer math.
	if slidingWindowAtLimit(uint64(rateLimit.CurrentEpochCount), uint64(rateLimit.PreviousEpochCount),
		now-rateLimit.CurrentEpochStart, epochDuration, limit) {
		return types.ErrRateLimitExceeded
	}

	// Update rate limit
	rateLimit.CurrentEpochCount++
	rateLimit.LastPostTime = now

	if err := k.UserRateLimit.Set(ctx, addr, rateLimit); err != nil {
		return errorsmod.Wrap(err, "failed to update rate limit")
	}

	return nil
}

// checkAndUpdateMakePermanentRateLimit mirrors checkAndUpdateRateLimit for the
// MakePermanent action class. Uses the parallel counter fields on the same
// UserRateLimit record so MakePermanent and CreatePost have independent
// per-day quotas. limit==0 disables the gate.
func (k msgServer) checkAndUpdateMakePermanentRateLimit(ctx context.Context, addr string, now int64, limit uint64) error {
	if limit == 0 {
		return nil
	}

	rateLimit, err := k.UserRateLimit.Get(ctx, addr)
	if err != nil {
		rateLimit = types.UserRateLimit{UserAddress: addr}
	}

	const epochDuration int64 = 86400
	if rateLimit.MakePermanentCurrentEpochStart == 0 {
		rateLimit.MakePermanentCurrentEpochStart = now
	}
	if now-rateLimit.MakePermanentCurrentEpochStart >= epochDuration {
		rateLimit.MakePermanentPreviousEpochCount = rateLimit.MakePermanentCurrentEpochCount
		rateLimit.MakePermanentCurrentEpochCount = 0
		rateLimit.MakePermanentCurrentEpochStart = now
	}

	if slidingWindowAtLimit(uint64(rateLimit.MakePermanentCurrentEpochCount), uint64(rateLimit.MakePermanentPreviousEpochCount),
		now-rateLimit.MakePermanentCurrentEpochStart, epochDuration, limit) {
		return types.ErrRateLimitExceeded
	}

	rateLimit.MakePermanentCurrentEpochCount++

	if err := k.UserRateLimit.Set(ctx, addr, rateLimit); err != nil {
		return errorsmod.Wrap(err, "failed to update make-permanent rate limit")
	}

	return nil
}

// salvageAncestors salvages ephemeral ancestor posts when a member replies.
func (k msgServer) salvageAncestors(ctx context.Context, memberAddr string, parentID uint64, now int64) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// Check if member is eligible to salvage (membership duration)
	memberSince := k.GetMemberSince(ctx, memberAddr)
	if now-memberSince < types.DefaultMinMembershipForSalvation {
		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(
				"salvation_denied",
				sdk.NewAttribute("reason", "membership_too_new"),
				sdk.NewAttribute("member", memberAddr),
			),
		)
		return nil // Not an error, just skip salvation
	}

	// Check salvation rate limit (counters stored on rep's Member record)
	epochSalvations, lastEpoch, err := k.GetSalvationCounters(ctx, memberAddr)
	if err != nil {
		return errorsmod.Wrap(err, "failed to load salvation counters")
	}
	if lastEpoch == 0 {
		lastEpoch = now
	}

	// Reset epoch if needed
	const salvationEpochDuration int64 = 86400 // 24h
	if now-lastEpoch >= salvationEpochDuration {
		epochSalvations = 0
		lastEpoch = now
	}

	if uint64(epochSalvations) >= types.DefaultMaxSalvationsPerDay {
		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(
				"salvation_denied",
				sdk.NewAttribute("reason", "rate_limit_exceeded"),
				sdk.NewAttribute("member", memberAddr),
			),
		)
		return nil
	}

	// Calculate effective depth limit based on remaining budget
	remainingSalvations := types.DefaultMaxSalvationsPerDay - uint64(epochSalvations)
	effectiveDepth := types.DefaultMaxSalvationDepth
	if remainingSalvations < effectiveDepth {
		effectiveDepth = remainingSalvations
	}

	// Salvage ancestors recursively
	currentID := parentID
	depth := uint64(0)
	salvagedCount := uint64(0)

	for currentID != 0 && depth < effectiveDepth {
		post, err := k.Post.Get(ctx, currentID)
		if err != nil {
			break
		}

		// Only salvage ephemeral posts
		if post.ExpirationTime > 0 {
			// Check if thread is locked
			var rootID uint64
			if post.ParentId == 0 {
				rootID = post.PostId
			} else {
				rootID = post.RootId
			}

			rootPost, err := k.Post.Get(ctx, rootID)
			if err == nil && rootPost.Locked {
				sdkCtx.EventManager().EmitEvent(
					sdk.NewEvent(
						"salvation_denied",
						sdk.NewAttribute("post_id", fmt.Sprintf("%d", post.PostId)),
						sdk.NewAttribute("reason", "thread_locked"),
					),
				)
				break
			}

			// Salvage: make permanent — remove from expiration queue + author index
			if err := k.ExpirationQueue.Remove(ctx, collections.Join(post.ExpirationTime, post.PostId)); err != nil {
				sdkCtx.Logger().Info("failed to remove from expiration queue", "post_id", post.PostId, "error", err)
			}
			k.RemoveEphemeralAuthorIndex(ctx, post.Author, post.PostId)
			post.ExpirationTime = 0
			if err := k.Post.Set(ctx, post.PostId, post); err != nil {
				return errorsmod.Wrap(err, "failed to salvage post")
			}
			salvagedCount++
		}

		currentID = post.ParentId
		depth++
	}

	// Update salvation counters via rep keeper
	epochSalvations += uint32(salvagedCount)
	if err := k.UpdateSalvationCounters(ctx, memberAddr, epochSalvations, lastEpoch); err != nil {
		return errorsmod.Wrap(err, "failed to update salvation counters")
	}

	if salvagedCount > 0 {
		sdkCtx.EventManager().EmitEvent(
			sdk.NewEvent(
				"posts_salvaged",
				sdk.NewAttribute("member", memberAddr),
				sdk.NewAttribute("count", fmt.Sprintf("%d", salvagedCount)),
			),
		)
	}

	return nil
}
