package keeper_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"sparkdream/x/commons/keeper"
	"sparkdream/x/commons/types"

	"github.com/stretchr/testify/require"
)

func TestSetElectoralDelegation_Success(t *testing.T) {
	k, ctx, _ := setupCommonsKeeper(t)

	parentName := "ParentCouncil"
	require.NoError(t, k.Groups.Set(ctx, parentName, types.Group{
		Index:         parentName,
		PolicyAddress: "parent_policy",
	}))

	childPolicy := "child_policy_addr"
	require.NoError(t, k.SetElectoralDelegation(ctx, parentName, childPolicy))

	got, err := k.Groups.Get(ctx, parentName)
	require.NoError(t, err)
	require.Equal(t, childPolicy, got.ElectoralPolicyAddress)
}

func TestSetElectoralDelegation_MissingParent(t *testing.T) {
	k, ctx, _ := setupCommonsKeeper(t)

	err := k.SetElectoralDelegation(ctx, "nonexistent", "child_policy")
	require.Error(t, err)
}

func TestBootstrapConstants(t *testing.T) {
	// Sanity: 5-month term duration matches 5 * 30 days in seconds.
	require.Equal(t, int64(5*30*24*60*60), int64(keeper.TermDuration5Months))
	// 1 year in seconds.
	require.Equal(t, int64(365*24*60*60), int64(keeper.TermDuration1Year))
}

// TestCommitteePercentageMajority pins the arithmetic the committee decision
// policies rely on.
//
// checkThreshold evaluates a "percentage" policy as yes-weight over TOTAL
// committee weight using >= -- non-voters count against, abstaining is
// equivalent to opposing. At weight 1 per member that makes 0.5 a simple
// majority, ceil(n/2), which is the property the policies were switched to
// percentage for: an absolute threshold of 1 never gains teeth as a committee
// grows.
//
// The n=1 row is the one that must not regress: a single-member committee has
// to stay unblocked, or a chain cannot be brought up.
func TestCommitteePercentageMajority(t *testing.T) {
	const threshold = 0.5
	// votesNeeded mirrors ratio.GTE(threshold) with weight 1 per member.
	votesNeeded := func(members int) int {
		for yes := 0; yes <= members; yes++ {
			if float64(yes)/float64(members) >= threshold {
				return yes
			}
		}
		return members
	}

	for _, tc := range []struct {
		members, want int
		note          string
	}{
		{1, 1, "single member stays unblocked -- chain bring-up depends on it"},
		{2, 1, "known gap: >= means one vote still carries at two members"},
		{3, 2, "real majority once a third member joins"},
		{4, 2, ""},
		{5, 3, "at MaxMembers, three of five"},
	} {
		require.Equalf(t, tc.want, votesNeeded(tc.members),
			"%d-member committee: %s", tc.members, tc.note)
	}
}

// TestSupervisoryBoardKeepsAbsoluteThreshold guards against a well-meant
// sweep converting every policy to percentage: the board's absolute 2 is a
// HIGHER bar than 0.5 would be at two members, so converting it would quietly
// lower it.
func TestSupervisoryBoardKeepsAbsoluteThreshold(t *testing.T) {
	src, err := os.ReadFile("genesis_bootstrap.go")
	require.NoError(t, err)
	require.Contains(t, string(src), `StandardValue:        "2"`,
		"the Commons Supervisory Board must keep its absolute threshold of 2")
	require.NotContains(t, string(src), `StandardValue:        "1"`,
		"committee policies should be percentage 0.5, not an absolute threshold of 1")
}

// TestOpsCommitteeCanExecuteCommitteeGatedFederationMsgs closes the gap that
// deadlocked the devnet/testnet federation bring-up.
//
// Authorizing a message takes TWO independent grants that live in different
// modules, and satisfying only one makes the message unexecutable rather than
// unauthorized:
//
//  1. the federation keeper must accept the caller -- MsgResumePeer uses
//     IsCouncilOrCommitteePolicy, which accepts a committee policy address;
//  2. x/commons must let that policy carry the message -- msg_server_proposals.go
//     rejects anything outside the policy's AllowedMessages.
//
// The hardening did (1) and missed (2), so the Operations Committee was the
// only body that could pass the vote at n=1 and the only body forbidden from
// executing the result. The Commons Council could execute it but needs 0.51 of
// its entire membership, which no single operator can muster.
//
// So: every federation message gated on IsCouncilOrCommitteePolicy MUST appear
// in the committee's allowlist. This test derives that set from the handlers
// rather than hardcoding it, so a new committee-gated message fails here
// instead of on a live chain.
func TestOpsCommitteeCanExecuteCommitteeGatedFederationMsgs(t *testing.T) {
	keeperDir := filepath.Join("..", "..", "federation", "keeper")
	entries, err := os.ReadDir(keeperDir)
	require.NoError(t, err)

	msgRe := regexp.MustCompile(`func \(k msgServer\) (\w+)\(ctx context\.Context, msg \*types\.(Msg\w+)\)`)

	var gated []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(keeperDir, e.Name()))
		require.NoError(t, err)
		// Handlers gate on the commons helper directly or through
		// federation's isCouncilPolicy wrapper (keeper_helpers.go), which
		// is the same check: a wrapper must not hide a gated handler.
		if !strings.Contains(string(body), "IsCouncilOrCommitteePolicy") &&
			!strings.Contains(string(body), "isCouncilPolicy(") {
			continue
		}
		m := msgRe.FindStringSubmatch(string(body))
		if m == nil {
			// A shared helper (e.g. keeper_helpers.go), not a handler.
			continue
		}
		gated = append(gated, "/sparkdream.federation.v1."+m[2])
	}

	require.NotEmpty(t, gated,
		"no committee-gated federation handlers found -- if the gate was removed, delete this test deliberately")

	bootstrap, err := os.ReadFile("genesis_bootstrap.go")
	require.NoError(t, err)

	// Scope the search to the Operations Committee's own AllowedMessages
	// block: MsgResumePeer also appears in the Commons Council's list, so a
	// whole-file Contains would pass while the committee still could not
	// execute it -- exactly the bug this guards.
	src := string(bootstrap)
	start := strings.Index(src, `Name:        "Commons Operations Committee"`)
	require.NotEqual(t, -1, start, "Commons Operations Committee block not found")
	end := strings.Index(src[start:], "MaxSpendPerEpoch")
	require.NotEqual(t, -1, end, "could not find the end of the committee's config block")
	committeeBlock := src[start : start+end]

	for _, typeURL := range gated {
		require.Contains(t, committeeBlock, typeURL,
			"%s is gated on IsCouncilOrCommitteePolicy but is NOT in the Commons "+
				"Operations Committee AllowedMessages, so a passed committee proposal "+
				"cannot execute it (ErrUnauthorized from msg_server_proposals.go)", typeURL)
	}
}

// The Operations Committee owns federation author-curation lists (x/collect
// collections named by PeerPolicy.curation). x/collect accepts a group policy
// address as a collection owner, but, as above, that is only half of the
// grant: without these entries a passed committee proposal to create the list
// or add a curator fails with ErrUnauthorized.
func TestOpsCommitteeCanOwnCurationCollections(t *testing.T) {
	bootstrap, err := os.ReadFile("genesis_bootstrap.go")
	require.NoError(t, err)
	src := string(bootstrap)
	start := strings.Index(src, `Name:        "Commons Operations Committee"`)
	require.NotEqual(t, -1, start, "Commons Operations Committee block not found")
	end := strings.Index(src[start:], "MaxSpendPerEpoch")
	require.NotEqual(t, -1, end, "could not find the end of the committee's config block")
	committeeBlock := src[start : start+end]

	for _, msg := range []string{"MsgCreateCollection", "MsgAddCollaborator", "MsgRemoveCollaborator", "MsgAddItem", "MsgRemoveItem"} {
		require.Contains(t, committeeBlock, `"/sparkdream.collect.v1.`+msg+`"`,
			"the Operations Committee cannot execute %s, so it cannot run a federation curation list", msg)
	}
}

// x/artifact authorizes its operational params with
// IsCouncilAuthorized(commons, operations), which accepts the committee
// policy -- and badge classes are issued by council bodies. As above, the
// keeper check is only half of the grant: the proposal must also clear the
// AllowedMessages gate (docs/x-artifact-spec.md §7.14).
func TestCouncilsCanRunArtifactBadges(t *testing.T) {
	bootstrap, err := os.ReadFile("genesis_bootstrap.go")
	require.NoError(t, err)
	// Every council and standing committee can own a class and inscribe an
	// image for it; the migration grants the same list on a running chain.
	require.Len(t, keeper.ArtifactIssuerBodies, 9)
	require.Contains(t, keeper.ArtifactIssuerMsgs, "/sparkdream.artifact.v1.MsgCreateClass")
	require.Contains(t, keeper.ArtifactIssuerMsgs, "/sparkdream.artifact.v1.MsgInscribe")
	for _, name := range keeper.ArtifactIssuerBodies {
		msgs := bootstrapMsgs(t, name)
		for _, m := range keeper.ArtifactIssuerMsgs {
			require.Contains(t, msgs, m, "%s cannot execute %s", name, m)
		}
		// The operational params stay with the Commons Operations Committee.
		holds := slices.Contains(msgs, "/sparkdream.artifact.v1.MsgUpdateOperationalParams")
		require.Equal(t, name == "Commons Operations Committee", holds, name)
	}
	// x/artifact has no moderation: no body is seeded with a hide message.
	for _, msg := range keeper.RetiredArtifactModerationMsgs {
		require.NotContains(t, string(bootstrap), `"`+msg+`"`)
	}
}

// x/rep accepts member-report and appeal resolutions, interim approvals and
// adjudication verdicts only from the Commons Operations Committee policy (or
// its council, or x/gov). Without these allowlist entries a passed committee
// proposal could not execute them.
func TestOpsCommitteeCanExecutePolicyGatedRepMsgs(t *testing.T) {
	bootstrap, err := os.ReadFile("genesis_bootstrap.go")
	require.NoError(t, err)
	src := string(bootstrap)
	start := strings.Index(src, `Name:        "Commons Operations Committee"`)
	require.NotEqual(t, -1, start)
	end := strings.Index(src[start:], "MaxSpendPerEpoch")
	require.NotEqual(t, -1, end)
	committeeBlock := src[start : start+end]
	for _, typeURL := range []string{
		"/sparkdream.rep.v1.MsgResolveMemberReport",
		"/sparkdream.rep.v1.MsgResolveGovActionAppeal",
		"/sparkdream.rep.v1.MsgApproveInterim",
		"/sparkdream.rep.v1.MsgCompleteInterim",
	} {
		require.Contains(t, committeeBlock, `"`+typeURL+`"`)
	}
}

// x/service accepts a tier-2 REDUCE verdict or a dissolve only from the
// Commons Operations Committee or Commons Council policy (SVC-201), and
// x/session gates its operational params on the same committee policy.
// Either keeper gate is dead without the matching allowlist entry.
func TestCouncilBodiesCanExecutePolicyGatedServiceAndSessionMsgs(t *testing.T) {
	bootstrap, err := os.ReadFile("genesis_bootstrap.go")
	require.NoError(t, err)
	src := string(bootstrap)
	block := func(name, endMarker string) string {
		start := strings.Index(src, `Name:        "`+name+`"`)
		require.NotEqual(t, -1, start, "%s block not found", name)
		end := strings.Index(src[start:], endMarker)
		require.NotEqual(t, -1, end, "end of %s block not found", name)
		return src[start : start+end]
	}
	council := block("Commons Council", "VetoPermissions")
	ops := block("Commons Operations Committee", "MaxSpendPerEpoch")
	for _, body := range []string{council, ops} {
		require.Contains(t, body, `"/sparkdream.service.v1.MsgResolveReportByJury"`)
	}
	require.Contains(t, ops, `"/sparkdream.session.v1.MsgUpdateOperationalParams"`)
	// FED-203: the stranded-peer recipe is one committee proposal that
	// suspends and removes the peer.
	require.Contains(t, ops, `"/sparkdream.federation.v1.MsgSuspendPeer"`)
	require.Contains(t, ops, `"/sparkdream.federation.v1.MsgRemovePeer"`)
}

// A project's council can be any of the three, and x/rep accepts budget
// approval above large_project_budget_threshold, cancellation of an approved
// project and completion only from that council's or its Operations
// Committee's policy (or x/gov). Each Operations Committee must therefore be
// able to carry all three messages in a proposal.
func TestOpsCommitteesCanRunProjectLifecycle(t *testing.T) {
	bootstrap, err := os.ReadFile("genesis_bootstrap.go")
	require.NoError(t, err)
	src := string(bootstrap)
	for _, name := range []string{"Commons Operations Committee", "Technical Operations Committee", "Ecosystem Operations Committee"} {
		start := strings.Index(src, `Name:        "`+name+`"`)
		require.NotEqual(t, -1, start, "%s block not found", name)
		end := strings.Index(src[start:], "\n\t\tMaxSpendPerEpoch:")
		require.NotEqual(t, -1, end, "end of %s block not found", name)
		block := src[start : start+end]
		for _, msg := range []string{"MsgApproveProjectBudget", "MsgCancelProject", "MsgCompleteProject"} {
			require.Contains(t, block, `"/sparkdream.rep.v1.`+msg+`"`, "%s cannot execute rep %s", name, msg)
		}
	}
}

// bootstrapMsgs returns the messages the genesis bootstrap gives a body on
// its standard policy, read from its config block.
func bootstrapMsgs(t *testing.T, group string) []string {
	t.Helper()
	bootstrap, err := os.ReadFile("genesis_bootstrap.go")
	require.NoError(t, err)
	src := string(bootstrap)
	loc := regexp.MustCompile(`Name:\s+"` + regexp.QuoteMeta(group) + `"`).FindStringIndex(src)
	require.NotNil(t, loc, "%s block not found", group)
	src = src[loc[0]:]
	loc = regexp.MustCompile(`StandardPermissions:\s+\[\]string\{`).FindStringIndex(src)
	require.NotNil(t, loc, "%s has no standard permissions", group)
	start := loc[0]
	end := strings.Index(src[start:], "\n\t\t},")
	require.NotEqual(t, -1, end, "could not find the end of %s's permissions", group)
	var out []string
	for _, m := range regexp.MustCompile(`"(/[a-z]+\.[A-Za-z0-9_.]+)"`).FindAllStringSubmatch(src[start:start+end], -1) {
		out = append(out, m[1])
	}
	return out
}

// The Technical and Ecosystem Operations Committees can be controllers of
// x/service operators (the Technical one is the chain archivers',
// deploy/docs/archival-strategy.md). x/service lets any group policy be a
// controller, but a controller answers a report through a proposal carrying
// MsgResolveReport, and decides a REDUCE or a dissolve after a jury through
// one carrying MsgResolveReportByJury, which a body can only execute with
// these entries: without the first, every report against its operators
// times out. The migration grants the same messages on a running chain, so
// the two lists must agree.
func TestServiceControllersHoldTheirMessages(t *testing.T) {
	require.Len(t, keeper.ControllerGrants, 4)
	// The storage price moved with the storage operators' controller: the
	// Technical committee holds it (in its grant, checked below) and the
	// Commons committee, whose bootstrap list had it, no longer does.
	require.NotContains(t, bootstrapMsgs(t, "Commons Operations Committee"), keeper.StoragePriceMsg)
	require.Contains(t, bootstrapMsgs(t, "Technical Operations Committee"), keeper.StoragePriceMsg)
	// The scanner side of x/storage is a content decision and stays Commons.
	for _, m := range []string{"/sparkdream.storage.v1.MsgApproveScanner", "/sparkdream.storage.v1.MsgRemoveScanner", "/sparkdream.storage.v1.MsgUnflagRemoved"} {
		require.NotContains(t, bootstrapMsgs(t, "Technical Operations Committee"), m)
		require.Contains(t, bootstrapMsgs(t, "Commons Operations Committee"), m)
	}
	for _, grant := range keeper.ControllerGrants {
		msgs := bootstrapMsgs(t, grant.Group)
		for _, m := range grant.Msgs {
			require.Contains(t, msgs, m, "%s bootstrap list", grant.Group)
		}
	}
	// what the Commons bodies already held, and the others now match
	require.Contains(t, bootstrapMsgs(t, "Commons Operations Committee"), "/sparkdream.service.v1.MsgResolveReport")
	require.Contains(t, bootstrapMsgs(t, "Commons Operations Committee"), "/sparkdream.service.v1.MsgResolveReportByJury")
	require.Contains(t, bootstrapMsgs(t, "Commons Council"), "/sparkdream.service.v1.MsgResolveReportByJury")
}

// The testnet proposal that grants the messages ahead of the upgrade
// replaces each body's whole list, so each of its messages must carry
// exactly what the bootstrap gives that body: a message missing from it
// would be taken away.
func TestServiceControllerTestnetProposal(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "config", "network", "testnet", "proposals", "grant-service-controller-messages.json"))
	require.NoError(t, err)
	var prop struct {
		Messages []struct {
			Type            string   `json:"@type"`
			Authority       string   `json:"authority"`
			PolicyAddress   string   `json:"policy_address"`
			AllowedMessages []string `json:"allowed_messages"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(raw, &prop))
	require.Len(t, prop.Messages, len(keeper.ControllerGrants))
	policies := map[string]bool{}
	for i, grant := range keeper.ControllerGrants {
		msg := prop.Messages[i]
		require.Equal(t, "/sparkdream.commons.v1.MsgUpdatePolicyPermissions", msg.Type)
		require.Equal(t, prop.Messages[0].Authority, msg.Authority)
		require.NotEmpty(t, msg.PolicyAddress)
		policies[msg.PolicyAddress] = true
		// The sponsorship messages arrive with the upgrade itself: the
		// binary the proposal runs on does not know them, and the v4 -> v5
		// migration adds them to whatever list it finds.
		// The same goes for the project approval message a council gets
		// (its Operations Committee has always held it, and the proposal
		// carries it for the committees).
		council := slices.Contains(keeper.ProjectApprovalCouncils, grant.Group)
		var want []string
		for _, m := range bootstrapMsgs(t, grant.Group) {
			if slices.Contains(keeper.SponsorshipMsgs, m) || (council && m == keeper.ProjectApprovalMsg) {
				continue
			}
			// The v5 -> v6 migration adds the project management messages
			// a body did not hold: all three for a council, the recovery
			// one for a committee.
			if m == keeper.ProjectRecoveryMsg || (council && slices.Contains(keeper.ProjectManagementMsgs, m)) {
				continue
			}
			// The v6 -> v7 migration adds the artifact issuer messages a
			// body did not hold (ArtifactIssuerMsgs).
			if slices.Contains(keeper.ArtifactIssuerMsgs, m) && !slices.Contains(msg.AllowedMessages, m) {
				continue
			}
			want = append(want, m)
		}
		// The proposal ran before the v5 -> v6 migration took away the
		// entries a body cannot use (UnusableGrants), so it still carries
		// them where the bootstrap no longer does.
		got := slices.DeleteFunc(slices.Clone(msg.AllowedMessages), func(m string) bool {
			return slices.Contains(keeper.UnusableGrants, keeper.UnusableGrant{Group: grant.Group, Msg: m})
		})
		require.ElementsMatch(t, want, got, grant.Group)
	}
	require.Len(t, policies, len(prop.Messages), "each message must name a different body")
}
