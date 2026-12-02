package keeper

import (
	"fmt"
	"strings"

	"cosmossdk.io/collections"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/season/types"
)

// RegisterInvariants registers the x/season invariants (SEA-36). The chain
// does not wire x/crisis; app/invariants_test.go runs them against every
// e2e post-setup snapshot.
func RegisterInvariants(ir sdk.InvariantRegistry, k Keeper) {
	ir.RegisterRoute(types.ModuleName, "guild-membership", GuildMembershipInvariant(k))
	ir.RegisterRoute(types.ModuleName, "guild-invites", GuildInviteInvariant(k))
	ir.RegisterRoute(types.ModuleName, "nomination-support", NominationSupportInvariant(k))
	ir.RegisterRoute(types.ModuleName, "display-name-moderation", DisplayNameModerationInvariant(k))
}

// GuildMembershipInvariant: every active membership points at an existing,
// non-dissolved guild and agrees with the member's profile, and each
// guild's GuildMemberCount equals its active memberships (SEA-24).
func GuildMembershipInvariant(k Keeper) sdk.Invariant {
	return func(ctx sdk.Context) (string, bool) {
		var msgs []string
		active := map[uint64]uint64{}
		if err := k.GuildMembership.Walk(ctx, nil, func(member string, m types.GuildMembership) (bool, error) {
			gid := activeGuildOf(m)
			if gid == 0 {
				return false, nil
			}
			active[gid]++
			g, err := k.Guild.Get(ctx, gid)
			switch {
			case err != nil:
				msgs = append(msgs, fmt.Sprintf("%s is a member of missing guild %d", member, gid))
			case g.Status == types.GuildStatus_GUILD_STATUS_DISSOLVED:
				msgs = append(msgs, fmt.Sprintf("%s is a member of dissolved guild %d", member, gid))
			}
			if p, err := k.MemberProfile.Get(ctx, member); err == nil && p.GuildId != gid {
				msgs = append(msgs, fmt.Sprintf("%s: membership guild %d, profile guild %d", member, gid, p.GuildId))
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("GuildMembership.Walk failed: %v", err), true
		}
		if err := k.Guild.Walk(ctx, nil, func(id uint64, g types.Guild) (bool, error) {
			count, err := k.GuildMemberCount.Get(ctx, id)
			if err != nil {
				count = 0
			}
			if count != active[id] {
				msgs = append(msgs, fmt.Sprintf("guild %d: member counter %d, active memberships %d", id, count, active[id]))
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("Guild.Walk failed: %v", err), true
		}
		broken := len(msgs) > 0
		return sdk.FormatInvariant(types.ModuleName, "guild-membership",
			fmt.Sprintf("%d inconsistencies\n%s", len(msgs), strings.Join(msgs, "\n"))), broken
	}
}

// GuildInviteInvariant: every invite is stored under "<guild_id>:<invitee>"
// built from its own fields (SEA-25).
func GuildInviteInvariant(k Keeper) sdk.Invariant {
	return func(ctx sdk.Context) (string, bool) {
		var msgs []string
		if err := k.GuildInvite.Walk(ctx, nil, func(key string, inv types.GuildInvite) (bool, error) {
			if want := guildInviteKey(inv.GuildId, inv.GuildInvitee); key != want {
				msgs = append(msgs, fmt.Sprintf("invite stored under %q, fields give %q", key, want))
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("GuildInvite.Walk failed: %v", err), true
		}
		broken := len(msgs) > 0
		return sdk.FormatInvariant(types.ModuleName, "guild-invites",
			fmt.Sprintf("%d inconsistencies\n%s", len(msgs), strings.Join(msgs, "\n"))), broken
	}
}

// NominationSupportInvariant: every support references an existing
// nomination and each nomination's total_supporters equals its support
// records. While a season's nominations are open (the season in progress,
// before its payout) supporter_count also equals a recount under the
// support rules; from the payout on the count is history and is only
// required not to exceed the total.
func NominationSupportInvariant(k Keeper) sdk.Invariant {
	return func(ctx sdk.Context) (string, bool) {
		var msgs []string
		totals := map[uint64]uint64{}
		counted := map[uint64]uint64{}
		open := map[uint64]bool{}
		isOpen := func(season uint64) (bool, error) {
			if v, ok := open[season]; ok {
				return v, nil
			}
			v, err := k.nominationsOpen(ctx, season)
			if err != nil {
				return false, err
			}
			open[season] = v
			return v, nil
		}
		if err := k.NominationSupport.Walk(ctx, nil, func(key collections.Pair[uint64, string], sup types.NominationSupport) (bool, error) {
			has, err := k.Nomination.Has(ctx, sup.NominationId)
			if err != nil {
				return true, err
			}
			if !has {
				msgs = append(msgs, fmt.Sprintf("support of %s references missing nomination %d", key.K2(), sup.NominationId))
				return false, nil
			}
			totals[sup.NominationId]++
			live, err := isOpen(sup.Season)
			if err != nil {
				return true, err
			}
			if !live {
				return false, nil
			}
			counts, err := k.supportCountsAll(ctx, sup)
			if err != nil {
				return true, err
			}
			if counts {
				counted[sup.NominationId]++
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("NominationSupport.Walk failed: %v", err), true
		}
		if err := k.Nomination.Walk(ctx, nil, func(id uint64, nom types.Nomination) (bool, error) {
			if nom.TotalSupporters != totals[id] {
				msgs = append(msgs, fmt.Sprintf("nomination %d: total_supporters %d, %d support records", id, nom.TotalSupporters, totals[id]))
			}
			live, err := isOpen(nom.Season)
			if err != nil {
				return true, err
			}
			switch {
			case live && nom.SupporterCount != counted[id]:
				msgs = append(msgs, fmt.Sprintf("nomination %d: supporter_count %d, records give %d", id, nom.SupporterCount, counted[id]))
			case !live && nom.SupporterCount > nom.TotalSupporters:
				msgs = append(msgs, fmt.Sprintf("nomination %d: supporter_count %d exceeds total_supporters %d", id, nom.SupporterCount, nom.TotalSupporters))
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("Nomination.Walk failed: %v", err), true
		}
		broken := len(msgs) > 0
		return sdk.FormatInvariant(types.ModuleName, "nomination-support",
			fmt.Sprintf("%d inconsistencies\n%s", len(msgs), strings.Join(msgs, "\n"))), broken
	}
}

// DisplayNameModerationInvariant: every report or appeal stake belongs to
// an active moderation, and an active appealed moderation is in the appeal
// queue (SEA-23).
func DisplayNameModerationInvariant(k Keeper) sdk.Invariant {
	return func(ctx sdk.Context) (string, bool) {
		var msgs []string
		openReports := map[string]bool{}
		openAppeals := map[string]bool{}
		if err := k.DisplayNameModeration.Walk(ctx, nil, func(member string, m types.DisplayNameModeration) (bool, error) {
			if !m.Active {
				return false, nil
			}
			openReports[fmt.Sprintf("dn:%s:%d", m.Member, m.ModeratedAt)] = true
			if m.AppealChallengeId != "" {
				openAppeals[m.AppealChallengeId] = true
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("DisplayNameModeration.Walk failed: %v", err), true
		}
		if err := k.DisplayNameReportStake.Walk(ctx, nil, func(id string, _ types.DisplayNameReportStake) (bool, error) {
			if !openReports[id] {
				msgs = append(msgs, fmt.Sprintf("report stake %s has no active moderation", id))
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("DisplayNameReportStake.Walk failed: %v", err), true
		}
		if err := k.DisplayNameAppealStake.Walk(ctx, nil, func(id string, _ types.DisplayNameAppealStake) (bool, error) {
			if !openAppeals[id] {
				msgs = append(msgs, fmt.Sprintf("appeal stake %s has no active appealed moderation", id))
			}
			return false, nil
		}); err != nil {
			return fmt.Sprintf("DisplayNameAppealStake.Walk failed: %v", err), true
		}
		broken := len(msgs) > 0
		return sdk.FormatInvariant(types.ModuleName, "display-name-moderation",
			fmt.Sprintf("%d inconsistencies\n%s", len(msgs), strings.Join(msgs, "\n"))), broken
	}
}
