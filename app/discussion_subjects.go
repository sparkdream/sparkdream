package app

import (
	"context"

	"cosmossdk.io/collections"

	artifacttypes "sparkdream/x/artifact/types"
	blogtypes "sparkdream/x/blog/types"
	collecttypes "sparkdream/x/collect/types"
	commontypes "sparkdream/x/common/types"
	forumtypes "sparkdream/x/forum/types"
)

// Discussion subjects (docs/x-forum-spec.md §19): x/forum lets a thread say
// what it is about and asks the owning module two things, whether the
// content is there and shown and who manages it. The answers live here, in
// the one package that may read every keeper, so no module learns about the
// forum and the forum imports none of them. Every answer is one or two
// reads by key.

// subjectSource is a forumtypes.SubjectSource built from one lookup that
// returns the content's managers and whether it is visible. The two are
// independent: content that exists and is withheld still has managers, who
// must be able to unpin its discussions.
type subjectSource func(ctx context.Context, ids []uint64) (managers []string, visible bool)

var _ forumtypes.SubjectSource = subjectSource(nil)

func (s subjectSource) SubjectVisible(ctx context.Context, ids []uint64) bool {
	_, visible := s(ctx, ids)
	return visible
}

func (s subjectSource) SubjectManagers(ctx context.Context, ids []uint64) []string {
	managers, _ := s(ctx, ids)
	return managers
}

// contentSource adapts a subject source to commontypes.ContentSource for
// modules that only ask whether content is there and shown (x/collect
// on-chain items). It names how many ids the kind takes, which the forum
// checks itself before it asks.
type contentSource struct {
	ids int
	src forumtypes.SubjectSource
}

var _ commontypes.ContentSource = contentSource{}

func (c contentSource) IDCount() int { return c.ids }

func (c contentSource) ContentVisible(ctx context.Context, ids []uint64) bool {
	return len(ids) == c.ids && c.src.SubjectVisible(ctx, ids)
}

// discussionSubjectSources returns the source of every subject kind, keyed
// as forumtypes.SubjectKinds lists them. TestDiscussionSubjectSources fails
// when a kind has none.
func (app *App) discussionSubjectSources() map[string]forumtypes.SubjectSource {
	return map[string]forumtypes.SubjectSource{
		// A live blog post; its author pins.
		forumtypes.SubjectBlogPost: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			post, found := app.BlogKeeper.GetPost(ctx, ids[0])
			if !found {
				return nil, false
			}
			return []string{post.Creator}, post.Status == blogtypes.PostStatus_POST_STATUS_ACTIVE
		}),
		// An active, public, unencrypted collection; its owner pins.
		forumtypes.SubjectCollection: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			c, err := app.CollectKeeper.Collection.Get(ctx, ids[0])
			if err != nil {
				return nil, false
			}
			return []string{c.Owner}, c.Status == collecttypes.CollectionStatus_COLLECTION_STATUS_ACTIVE &&
				c.Visibility == collecttypes.Visibility_VISIBILITY_PUBLIC && !c.Encrypted
		}),
		// A project in any status (a proposed one is what gets discussed
		// most); its creator and its accepted admins pin.
		forumtypes.SubjectProject: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			p, err := app.RepKeeper.GetProject(ctx, ids[0])
			if err != nil {
				return nil, false
			}
			return append([]string{p.Creator}, p.Admins...), true
		}),
		// An initiative in any status; the project's creator and accepted
		// admins, the member who created the initiative and its assignee
		// pin.
		forumtypes.SubjectInitiative: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			ini, err := app.RepKeeper.GetInitiative(ctx, ids[0])
			if err != nil {
				return nil, false
			}
			managers := []string{ini.Creator, ini.Assignee}
			if p, err := app.RepKeeper.GetProject(ctx, ini.ProjectId); err == nil {
				managers = append(managers, p.Creator)
				managers = append(managers, p.Admins...)
			}
			return managers, true
		}),
		// A class that is not hidden; its owner (the issuer) pins.
		forumtypes.SubjectArtifactClass: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			c, found, err := app.ArtifactKeeper.GetClass(ctx, ids[0])
			if err != nil || !found {
				return nil, false
			}
			return []string{c.Owner}, c.Status != artifacttypes.ContentStatus_CONTENT_STATUS_HIDDEN
		}),
		// A visible token of a visible single-token class, the rule a
		// profile avatar follows; its current holder pins, so a sale hands
		// the pins to the buyer. An edition has many holders and is
		// discussed as its class.
		forumtypes.SubjectArtifactToken: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			if owner, ok := app.ArtifactKeeper.AvatarToken(ctx, ids[0], ids[1]); ok {
				return []string{owner}, true
			}
			// Withheld: the holder still manages what was pinned.
			t, err := app.ArtifactKeeper.Tokens.Get(ctx, collections.Join(ids[0], ids[1]))
			if err != nil {
				return nil, false
			}
			return []string{t.Owner}, false
		}),
		// A council proposal in any status (proposals are never deleted);
		// its proposer pins.
		forumtypes.SubjectCommonsProposal: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			p, err := app.CommonsKeeper.Proposals.Get(ctx, ids[0])
			if err != nil {
				return nil, false
			}
			return []string{p.Proposer}, true
		}),
		// A council poll; the member who opened it pins.
		forumtypes.SubjectCommonsPoll: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			p, err := app.CommonsKeeper.Polls.Get(ctx, ids[0])
			if err != nil {
				return nil, false
			}
			return []string{p.Creator}, true
		}),
		// A chain governance proposal still in x/gov's store (x/gov drops
		// some failed ones); its proposer pins.
		forumtypes.SubjectGovProposal: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			p, err := app.GovKeeper.Proposals.Get(ctx, ids[0])
			if err != nil {
				return nil, false
			}
			return []string{p.Proposer}, true
		}),
		// A reveal contribution in any status; its contributor pins.
		forumtypes.SubjectRevealContribution: subjectSource(func(ctx context.Context, ids []uint64) ([]string, bool) {
			c, err := app.RevealKeeper.Contribution.Get(ctx, ids[0])
			if err != nil {
				return nil, false
			}
			return []string{c.Contributor}, true
		}),
	}
}

// wireDiscussionSubjects hands every source to x/forum, and to x/collect as
// the check of an on-chain item's reference: whatever a thread may be about,
// a collection may hold, under the same spelling and the same visibility
// rule. Forum posts and replies are added for x/collect alone (a thread is
// its own discussion, never a subject); blog replies stay on x/collect's
// own existence check.
func (app *App) wireDiscussionSubjects() {
	for kind, src := range app.discussionSubjectSources() {
		app.ForumKeeper.SetSubjectSource(kind, src)
		if n, ok := forumtypes.SubjectIDCount(kind); ok {
			app.CollectKeeper.SetContentSource(kind, contentSource{ids: n, src: src})
		}
	}
	// Forum replies are posts with a parent, stored together.
	forumPost := contentSource{ids: 1, src: subjectSource(
		func(ctx context.Context, ids []uint64) ([]string, bool) {
			_, _, live := app.ForumKeeper.LivePost(ctx, ids[0])
			return nil, live
		})}
	app.CollectKeeper.SetContentSource("forum/post", forumPost)
	app.CollectKeeper.SetContentSource("forum/reply", forumPost)
}
