package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/season/types"
)

// ---------------------------------------------------------------------------
// Hook entry points (x-season-spec "Hook Implementations"). x/rep, x/commons
// and x/forum call these after their own state writes; every one is
// best-effort for the caller (log and continue), so nothing here may be
// tx-halting for the originating action. XP cap errors are swallowed.
// ---------------------------------------------------------------------------

func swallowCap(err error) error {
	if err != nil && errorsmod.IsOf(err, types.ErrXPCapReached) {
		return nil
	}
	return err
}

// --- x/rep -------------------------------------------------------------------

// onMemberCreated opens the member's profile and records the registration
// epoch the forum account-age check reads.
func (k Keeper) onMemberCreated(ctx context.Context, member sdk.AccAddress) error {
	memberStr, err := k.addressCodec.BytesToString(member)
	if err != nil {
		return err
	}
	env, err := k.loadXPEnv(ctx)
	if err != nil {
		return err
	}
	epoch := env.epoch
	if !k.HasMemberProfile(ctx, memberStr) {
		if err := k.MemberProfile.Set(ctx, memberStr, types.MemberProfile{
			Address: memberStr, SeasonLevel: 1, LastActiveEpoch: epoch,
		}); err != nil {
			return err
		}
	}
	if _, err := k.MemberRegistration.Get(ctx, memberStr); err != nil {
		if err := k.MemberRegistration.Set(ctx, memberStr, types.MemberRegistration{
			Member: memberStr, RegisteredEpoch: epoch,
		}); err != nil {
			return err
		}
	}
	season, getErr := k.Season.Get(ctx)
	if getErr != nil && !errors.Is(getErr, collections.ErrNotFound) {
		sdk.UnwrapSDKContext(ctx).Logger().Error("onMemberCreated: Season.Get failed", "err", getErr)
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent("member_profile_created",
		sdk.NewAttribute("member", memberStr),
		sdk.NewAttribute("season", fmt.Sprintf("%d", season.Number)),
	))
	return nil
}

// inviterOf returns the member's inviter, if any.
func (k Keeper) inviterOf(ctx context.Context, member sdk.AccAddress) (sdk.AccAddress, string, bool) {
	if k.late.repKeeper == nil {
		return nil, "", false
	}
	m, err := k.late.repKeeper.GetMember(ctx, member)
	if err != nil || m.InvitedBy == "" {
		return nil, "", false
	}
	inviter, err := k.addressCodec.StringToBytes(m.InvitedBy)
	if err != nil {
		return nil, "", false
	}
	return inviter, m.InvitedBy, true
}

// onMemberEstablished pays the inviter the mentorship XP and bumps their
// successful-invitation counter.
func (k Keeper) onMemberEstablished(ctx context.Context, member sdk.AccAddress) error {
	inviter, inviterStr, ok := k.inviterOf(ctx, member)
	if !ok {
		return nil
	}
	env, err := k.loadXPEnv(ctx)
	if err != nil {
		return err
	}
	memberStr, _ := k.addressCodec.BytesToString(member)
	if err := swallowCap(k.grantXP(ctx, env, inviter, env.params.XpInviteeEstablished, types.XPSourceInviteeEstablished, memberStr)); err != nil {
		return err
	}
	if err := k.profileCounter(ctx, inviterStr, env.epoch, func(p *types.MemberProfile) { p.InvitationsSuccessful++ }); err != nil {
		return err
	}
	if err := k.OnQuestObjectiveProgress(ctx, inviter, types.QuestObjectiveType_QUEST_OBJECTIVE_TYPE_INVITEE_MILESTONE, 1); err != nil {
		return err
	}
	return k.checkAchievements(ctx, env, inviter, []types.RequirementType{
		types.RequirementType_REQUIREMENT_TYPE_INVITATIONS_SUCCESSFUL, types.RequirementType_REQUIREMENT_TYPE_MIN_LEVEL,
	})
}

// onInitiativeCompleted advances the member's initiative objectives and
// achievements; on their first completion it also pays the inviter.
func (k Keeper) onInitiativeCompleted(ctx context.Context, member sdk.AccAddress, initiativeID uint64) error {
	env, err := k.loadXPEnv(ctx)
	if err != nil {
		return err
	}
	if err := k.recordInitiativeCompletedStats(ctx); err != nil {
		return err
	}
	if err := k.OnQuestObjectiveProgress(ctx, member, types.QuestObjectiveType_QUEST_OBJECTIVE_TYPE_INITIATIVES_COMPLETED, 1); err != nil {
		return err
	}
	if err := k.checkAchievements(ctx, env, member, []types.RequirementType{
		types.RequirementType_REQUIREMENT_TYPE_INITIATIVES_COMPLETED, types.RequirementType_REQUIREMENT_TYPE_REPUTATION_EARNED,
	}); err != nil {
		return err
	}
	if k.late.repKeeper == nil {
		return nil
	}
	memberStr, _ := k.addressCodec.BytesToString(member)
	count, err := k.late.repKeeper.GetCompletedInitiativesCount(ctx, memberStr)
	if err != nil || count != 1 {
		return nil
	}
	inviter, _, ok := k.inviterOf(ctx, member)
	if !ok {
		return nil
	}
	if err := swallowCap(k.grantXP(ctx, env, inviter, env.params.XpInviteeFirstInitiative, types.XPSourceInviteeFirstInitiative, fmt.Sprintf("%s:initiative:%d", memberStr, initiativeID))); err != nil {
		return err
	}
	return k.OnQuestObjectiveProgress(ctx, inviter, types.QuestObjectiveType_QUEST_OBJECTIVE_TYPE_INVITEE_MILESTONE, 1)
}

// onChallengeResolved counts a won challenge toward the challenger's
// achievements. A lost challenge moves nothing.
func (k Keeper) onChallengeResolved(ctx context.Context, challenger, challengee sdk.AccAddress, challengerWon bool) error {
	if !challengerWon {
		return nil
	}
	challengerStr, err := k.addressCodec.BytesToString(challenger)
	if err != nil {
		return err
	}
	env, err := k.loadXPEnv(ctx)
	if err != nil {
		return err
	}
	if err := k.profileCounter(ctx, challengerStr, env.epoch, func(p *types.MemberProfile) { p.ChallengesWon++ }); err != nil {
		return err
	}
	return k.checkAchievements(ctx, env, challenger, []types.RequirementType{types.RequirementType_REQUIREMENT_TYPE_CHALLENGES_WON})
}

// onJuryDutyCompleted counts a served jury seat toward the juror's
// achievements.
func (k Keeper) onJuryDutyCompleted(ctx context.Context, juror sdk.AccAddress, juryReviewID uint64) error {
	jurorStr, err := k.addressCodec.BytesToString(juror)
	if err != nil {
		return err
	}
	env, err := k.loadXPEnv(ctx)
	if err != nil {
		return err
	}
	var seasonNumber uint64
	if s, err := k.Season.Get(ctx); err == nil {
		seasonNumber = s.Number
	}
	if err := k.profileCounter(ctx, jurorStr, env.epoch, func(p *types.MemberProfile) {
		p.JuryDutiesCompleted++
		// rep/jury retro-PGF refs need a duty in the current season (SEA-30).
		p.LastJuryDutySeason = seasonNumber
	}); err != nil {
		return err
	}
	return k.checkAchievements(ctx, env, juror, []types.RequirementType{types.RequirementType_REQUIREMENT_TYPE_JURY_DUTY})
}

// onMemberZeroed removes the member from their guild, resets season XP and
// achievement progress counters and drops in-progress quests. Earned
// achievements, titles and lifetime XP are kept: "punish position, not
// person".
func (k Keeper) onMemberZeroed(ctx context.Context, member sdk.AccAddress) error {
	memberStr, err := k.addressCodec.BytesToString(member)
	if err != nil {
		return err
	}
	if err := k.clearMemberQuestProgress(ctx, memberStr); err != nil {
		return err
	}
	profile, err := k.MemberProfile.Get(ctx, memberStr)
	if err != nil {
		return nil
	}
	guildRemoved := uint64(0)
	if profile.GuildId != 0 {
		guildRemoved = profile.GuildId
		if err := k.removeFromGuildOnZeroing(ctx, memberStr, &profile); err != nil {
			return err
		}
	}
	if err := k.recordXPRemovedStats(ctx, profile.SeasonXp); err != nil {
		return err
	}
	profile.SeasonXp = 0
	profile.SeasonLevel = 1
	profile.ChallengesWon = 0
	profile.JuryDutiesCompleted = 0
	profile.VotesCast = 0
	profile.ForumHelpfulCount = 0
	profile.InvitationsSuccessful = 0
	if err := k.clearProfilePointers(ctx, &profile); err != nil {
		return err
	}
	if err := k.MemberProfile.Set(ctx, memberStr, profile); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent("member_zeroed_cleanup",
		sdk.NewAttribute("member", memberStr),
		sdk.NewAttribute("guild_removed", fmt.Sprintf("%d", guildRemoved)),
		sdk.NewAttribute("achievement_progress_reset", "true"),
	))
	return nil
}

// removeFromGuildOnZeroing takes a zeroed member out of their guild. A plain
// member or officer is removed like LeaveGuild would; a founder cannot leave
// through MsgLeaveGuild, so the guild is frozen instead and any remaining
// member may take it over with MsgClaimGuildFounder. The profile's guild
// field is cleared in place; the caller persists the profile.
func (k Keeper) removeFromGuildOnZeroing(ctx context.Context, memberStr string, profile *types.MemberProfile) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	guildID := profile.GuildId
	epoch := k.GetCurrentEpoch(ctx)
	profile.GuildId = 0

	if _, err := k.leaveGuildMembership(ctx, memberStr, epoch); err != nil {
		return err
	}

	guild, err := k.Guild.Get(ctx, guildID)
	if err != nil {
		return nil
	}
	officers := make([]string, 0, len(guild.Officers))
	for _, o := range guild.Officers {
		if o != memberStr {
			officers = append(officers, o)
		}
	}
	guild.Officers = officers

	params, getErr := k.Params.Get(ctx)
	if getErr != nil && !errors.Is(getErr, collections.ErrNotFound) {
		sdk.UnwrapSDKContext(ctx).Logger().Error("removeFromGuildOnZeroing: Params.Get failed", "err", getErr)
	}
	reason := ""
	switch {
	case guild.Founder == memberStr && guild.Status == types.GuildStatus_GUILD_STATUS_ACTIVE:
		reason = "founder_zeroed"
	case k.GetGuildMemberCount(ctx, guildID) < uint64(params.MinGuildMembers) && guild.Status == types.GuildStatus_GUILD_STATUS_ACTIVE:
		reason = "below_minimum_members"
	}
	if reason != "" {
		guild.Status = types.GuildStatus_GUILD_STATUS_FROZEN
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent("guild_frozen",
			sdk.NewAttribute("guild_id", fmt.Sprintf("%d", guildID)),
			sdk.NewAttribute("reason", reason),
		))
	}
	if err := k.Guild.Set(ctx, guildID, guild); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent("guild_left",
		sdk.NewAttribute("guild_id", fmt.Sprintf("%d", guildID)),
		sdk.NewAttribute("member", memberStr),
		sdk.NewAttribute("reason", "zeroed"),
	))
	return nil
}

// --- x/commons (governance) ------------------------------------------------

// onVoteCast grants vote XP once per (season, voter, proposal), at most
// max_vote_xp_per_epoch times per epoch, and advances vote objectives.
func (k Keeper) onVoteCast(ctx context.Context, voter sdk.AccAddress, proposalID uint64) error {
	voterStr, err := k.addressCodec.BytesToString(voter)
	if err != nil {
		return err
	}
	env, err := k.loadXPEnv(ctx)
	if err != nil {
		return err
	}
	params, epoch := env.params, env.epoch
	season, err := k.Season.Get(ctx)
	if err != nil {
		return err
	}
	// Checked under the signing address only: this hook runs inside a
	// council vote with ~50k gas of headroom (TestVoteHookGas), so no
	// RecentAddressesOf scan. Commons re-keys open-proposal votes on
	// migration, so a member cannot vote the same proposal twice anyway.
	if k.hasVoteXPRecord(ctx, season.Number, voterStr, proposalID) {
		return nil
	}
	if params.MaxVoteXpPerEpoch > 0 && k.voteXPCountThisEpoch(ctx, voterStr, epoch, params.XpVoteCast) >= uint64(params.MaxVoteXpPerEpoch) {
		return nil
	}
	// One profile load, one write: XP, counter and any achievement the
	// vote unlocks are applied in memory first.
	profile := k.getOrCreateProfile(ctx, voterStr, epoch)
	if err := swallowCap(k.grantXPToProfile(ctx, env, &profile, params.XpVoteCast, types.XPSourceVoteCast, fmt.Sprintf("proposal:%d", proposalID))); err != nil {
		return err
	}
	key := voteXPRecordKey(season.Number, voterStr, proposalID)
	if err := k.VoteXpRecord.Set(ctx, key, types.VoteXpRecord{
		SeasonMemberProposal: key, GrantedBlock: sdk.UnwrapSDKContext(ctx).BlockHeight(),
	}); err != nil {
		return err
	}
	profile.VotesCast++
	profile.LastActiveEpoch = epoch
	if _, err := k.checkAchievementsOnProfile(ctx, env, &profile, []types.RequirementType{
		types.RequirementType_REQUIREMENT_TYPE_VOTES_CAST, types.RequirementType_REQUIREMENT_TYPE_MIN_LEVEL,
	}); err != nil {
		return err
	}
	if err := k.MemberProfile.Set(ctx, voterStr, profile); err != nil {
		return err
	}
	// Vote objectives are applied in the EndBlocker, not here: each open
	// quest costs a quest read and a progress write, and at the default
	// quest cap that put the hook alone over a council vote's 200000 gas
	// (SEA-103). The hook records one key, and only when the voter has an
	// open quest.
	return k.addPendingVoteQuestProgress(ctx, voterStr, proposalID)
}

// onProposalCreated grants the proposer the proposal XP.
func (k Keeper) onProposalCreated(ctx context.Context, proposer sdk.AccAddress, proposalID uint64) error {
	env, err := k.loadXPEnv(ctx)
	if err != nil {
		return err
	}
	return swallowCap(k.grantXP(ctx, env, proposer, env.params.XpProposalCreated, types.XPSourceProposalCreated, fmt.Sprintf("proposal:%d", proposalID)))
}

// --- x/forum -----------------------------------------------------------------

// onForumReplyReceived grants the parent post's author reply XP under the
// forum anti-gaming rules.
func (k Keeper) onForumReplyReceived(ctx context.Context, postAuthor, replier string, postID uint64) error {
	env, err := k.loadXPEnv(ctx)
	if err != nil {
		return err
	}
	_, err = k.grantForumXP(ctx, env, postAuthor, replier, env.params.XpForumReplyReceived, types.XPSourceForumReply,
		fmt.Sprintf("post:%d:replier:%s", postID, replier))
	return err
}

// onForumPostMarkedHelpful grants the author helpful XP under the forum
// anti-gaming rules, counts it toward achievements and advances
// FORUM_HELPFUL objectives.
func (k Keeper) onForumPostMarkedHelpful(ctx context.Context, postAuthor, marker string, postID uint64, isReply bool) error {
	env, err := k.loadXPEnv(ctx)
	if err != nil {
		return err
	}
	granted, err := k.grantForumXP(ctx, env, postAuthor, marker, env.params.XpForumMarkedHelpful, types.XPSourceForumHelpful,
		fmt.Sprintf("post:%d:marker:%s", postID, marker))
	if err != nil || !granted {
		return err
	}
	if err := k.profileCounter(ctx, postAuthor, env.epoch, func(p *types.MemberProfile) { p.ForumHelpfulCount++ }); err != nil {
		return err
	}
	author, err := k.addressCodec.StringToBytes(postAuthor)
	if err != nil {
		return nil
	}
	if err := k.OnQuestObjectiveProgress(ctx, author, types.QuestObjectiveType_QUEST_OBJECTIVE_TYPE_FORUM_HELPFUL, 1); err != nil {
		return err
	}
	return k.checkAchievements(ctx, env, author, []types.RequirementType{
		types.RequirementType_REQUIREMENT_TYPE_FORUM_HELPFUL, types.RequirementType_REQUIREMENT_TYPE_MIN_LEVEL,
	})
}

// OnMemberCreated runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnMemberCreated(ctx context.Context, member sdk.AccAddress) error {
	return k.atomically(ctx, func(ctx context.Context) error { return k.onMemberCreated(ctx, member) })
}

// OnMemberEstablished runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnMemberEstablished(ctx context.Context, member sdk.AccAddress) error {
	return k.atomically(ctx, func(ctx context.Context) error { return k.onMemberEstablished(ctx, member) })
}

// OnInitiativeCompleted runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnInitiativeCompleted(ctx context.Context, member sdk.AccAddress, initiativeID uint64) error {
	return k.atomically(ctx, func(ctx context.Context) error { return k.onInitiativeCompleted(ctx, member, initiativeID) })
}

// OnChallengeResolved runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnChallengeResolved(ctx context.Context, challenger, challengee sdk.AccAddress, challengerWon bool) error {
	return k.atomically(ctx, func(ctx context.Context) error {
		return k.onChallengeResolved(ctx, challenger, challengee, challengerWon)
	})
}

// OnJuryDutyCompleted runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnJuryDutyCompleted(ctx context.Context, juror sdk.AccAddress, juryReviewID uint64) error {
	return k.atomically(ctx, func(ctx context.Context) error { return k.onJuryDutyCompleted(ctx, juror, juryReviewID) })
}

// OnMemberZeroed runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnMemberZeroed(ctx context.Context, member sdk.AccAddress) error {
	return k.atomically(ctx, func(ctx context.Context) error { return k.onMemberZeroed(ctx, member) })
}

// OnVoteCast runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnVoteCast(ctx context.Context, voter sdk.AccAddress, proposalID uint64) error {
	return k.atomically(ctx, func(ctx context.Context) error { return k.onVoteCast(ctx, voter, proposalID) })
}

// OnProposalCreated runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnProposalCreated(ctx context.Context, proposer sdk.AccAddress, proposalID uint64) error {
	return k.atomically(ctx, func(ctx context.Context) error { return k.onProposalCreated(ctx, proposer, proposalID) })
}

// OnForumReplyReceived runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnForumReplyReceived(ctx context.Context, postAuthor, replier string, postID uint64) error {
	return k.atomically(ctx, func(ctx context.Context) error { return k.onForumReplyReceived(ctx, postAuthor, replier, postID) })
}

// OnForumPostMarkedHelpful runs the hook atomically: a failure part-way leaves no partial
// state behind (SEA-15). The callers only log hook errors.
func (k Keeper) OnForumPostMarkedHelpful(ctx context.Context, postAuthor, marker string, postID uint64, isReply bool) error {
	return k.atomically(ctx, func(ctx context.Context) error {
		return k.onForumPostMarkedHelpful(ctx, postAuthor, marker, postID, isReply)
	})
}

// atomically runs fn in a cache context and commits only on success.
func (k Keeper) atomically(ctx context.Context, fn func(context.Context) error) error {
	cacheCtx, write := sdk.UnwrapSDKContext(ctx).CacheContext()
	if err := fn(cacheCtx); err != nil {
		return err
	}
	write()
	return nil
}
