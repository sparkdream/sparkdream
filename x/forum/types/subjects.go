package types

import (
	"context"

	errorsmod "cosmossdk.io/errors"

	commontypes "sparkdream/x/common/types"
)

// Discussion subjects (docs/x-forum-spec.md §19): a thread says what it is
// about with up to MaxThreadSubjects content references, and the forum
// indexes them so that anything on the chain can list its discussions. The
// subject's own module stores nothing and is only asked two questions,
// through a SubjectSource: is it there and shown, and who manages it.
const (
	// MaxThreadSubjects is how many things one thread may be about.
	MaxThreadSubjects = 3
	// MaxDiscussionPins is how many threads a subject's managers may pin.
	MaxDiscussionPins = 5
)

// Subject kinds: "module/kind" of every content reference a thread may be
// about, and the number of ids the kind takes. Adding one is a line here
// and a SubjectSource wired in app.go; a kind with no source wired refuses
// every subject of that kind.
//
// Deliberately absent: members and profiles (a thread about a person
// invites pile-ons; conduct goes through member reports), jury cases,
// challenges and appeals (a public thread on an open case leans on the
// jurors), forum posts and forum polls (a thread is its own discussion).
const (
	SubjectBlogPost           = "blog/post"
	SubjectCollection         = "collect/collection"
	SubjectProject            = "rep/project"
	SubjectInitiative         = "rep/initiative"
	SubjectArtifactClass      = "artifact/class"
	SubjectArtifactToken      = "artifact/token"
	SubjectCommonsProposal    = "commons/proposal"
	SubjectCommonsPoll        = "commons/poll"
	SubjectGovProposal        = "gov/proposal"
	SubjectRevealContribution = "reveal/contribution"
)

// subjectKinds maps each kind to its id count.
var subjectKinds = map[string]int{
	SubjectBlogPost:           1,
	SubjectCollection:         1,
	SubjectProject:            1,
	SubjectInitiative:         1,
	SubjectArtifactClass:      1,
	SubjectArtifactToken:      2,
	SubjectCommonsProposal:    1,
	SubjectCommonsPoll:        1,
	SubjectGovProposal:        1,
	SubjectRevealContribution: 1,
}

// SubjectKinds returns every subject kind, for tests and wiring checks.
func SubjectKinds() []string {
	return []string{
		SubjectBlogPost, SubjectCollection, SubjectProject, SubjectInitiative,
		SubjectArtifactClass, SubjectArtifactToken, SubjectCommonsProposal,
		SubjectCommonsPoll, SubjectGovProposal, SubjectRevealContribution,
	}
}

// SubjectIDCount returns how many ids a subject kind takes, and false for a
// kind that is not a subject.
func SubjectIDCount(kind string) (int, bool) {
	n, ok := subjectKinds[kind]
	return n, ok
}

// SubjectSource answers for one subject kind on behalf of the module that
// owns the content. Both calls run inside forum transactions and queries:
// they must be one or two indexed reads, never a scan.
type SubjectSource interface {
	// SubjectVisible reports whether the content exists and is shown to
	// everyone (not hidden, deleted, pending or private).
	SubjectVisible(ctx context.Context, ids []uint64) bool
	// SubjectManagers returns the addresses that manage the content today:
	// its author, owner, proposer or the like. Empty when nobody does. It
	// answers whether or not the content is shown: the managers of
	// withheld content still unpin its discussions.
	SubjectManagers(ctx context.Context, ids []uint64) []string
}

// ParseSubject checks the spelling and kind of a subject and returns its
// kind and ids. It does not check that the content exists, and so accepts
// id 0: some ids start there (the first x/commons proposal is 0), and for a
// kind whose ids start at 1 the source finds nothing.
func ParseSubject(subject string) (string, []uint64, error) {
	ref, err := commontypes.ParseContentRef(subject)
	if err != nil {
		return "", nil, errorsmod.Wrap(ErrInvalidSubject, err.Error())
	}
	want, ok := subjectKinds[ref.KindKey()]
	if !ok {
		return "", nil, errorsmod.Wrapf(ErrInvalidSubject, "%q cannot be a discussion subject", ref.KindKey())
	}
	if len(ref.IDs) != want {
		return "", nil, errorsmod.Wrapf(ErrInvalidSubject, "%s takes %d id(s), got %q", ref.KindKey(), want, subject)
	}
	return ref.KindKey(), ref.IDs, nil
}

// ValidateSubjects checks a subject list on its own: at most
// MaxThreadSubjects well-formed subjects, no duplicates.
func ValidateSubjects(subjects []string) error {
	if len(subjects) > MaxThreadSubjects {
		return errorsmod.Wrapf(ErrTooManySubjects, "at most %d subjects per thread, got %d", MaxThreadSubjects, len(subjects))
	}
	seen := make(map[string]bool, len(subjects))
	for _, s := range subjects {
		if _, _, err := ParseSubject(s); err != nil {
			return err
		}
		if seen[s] {
			return errorsmod.Wrapf(ErrInvalidSubject, "duplicate subject %q", s)
		}
		seen[s] = true
	}
	return nil
}
