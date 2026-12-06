package keeper

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/x/forum/types"
)

// Discussion subjects (docs/x-forum-spec.md §19). A thread root carries up
// to MaxThreadSubjects content references; ThreadsBySubject indexes them and
// DiscussionPins holds what each subject's managers put first. Nothing is
// stored in the subject's own module and nothing is cleaned up when a
// subject is hidden, sold or deleted: visibility and management are asked
// again on every read.

// SetSubjectSource wires the module that answers for one subject kind.
// Called from app.go after depinject, once per kind in types.SubjectKinds.
func (k *Keeper) SetSubjectSource(kind string, src types.SubjectSource) {
	if k.late.subjectSources == nil {
		k.late.subjectSources = map[string]types.SubjectSource{}
	}
	k.late.subjectSources[kind] = src
}

// subjectVisible reports whether a well-formed subject exists and is shown.
// A kind with no source wired is never visible.
func (k Keeper) subjectVisible(ctx context.Context, subject string) bool {
	kind, ids, err := types.ParseSubject(subject)
	if err != nil {
		return false
	}
	src, ok := k.late.subjectSources[kind]
	return ok && src.SubjectVisible(ctx, ids)
}

// subjectManagers returns the addresses that manage the subject today.
func (k Keeper) subjectManagers(ctx context.Context, subject string) []string {
	kind, ids, err := types.ParseSubject(subject)
	if err != nil {
		return nil
	}
	src, ok := k.late.subjectSources[kind]
	if !ok {
		return nil
	}
	return src.SubjectManagers(ctx, ids)
}

// managesSubject reports whether signer, the address that signed a message,
// manages the subject today, read through member key migrations.
func (k Keeper) managesSubject(ctx context.Context, subject, signer string) bool {
	for _, m := range k.subjectManagers(ctx, subject) {
		if m != "" && k.canActAs(ctx, signer, m) {
			return true
		}
	}
	return false
}

// memberAmongManagers reports whether the member behind a stored address
// (a pin's pinned_by, a thread's author) manages the subject today. A
// stored address may be one the member has since migrated away from, which
// canActAs refuses as a signer, so the two are compared as members.
//
// managers is the subject's subjectManagers, read once by the caller: a
// list of pins or threads asks about many stored addresses of one subject.
func (k Keeper) memberAmongManagers(ctx context.Context, managers []string, stored string) bool {
	if stored == "" {
		return false
	}
	for _, m := range managers {
		if m != "" && k.sameMember(ctx, stored, m) {
			return true
		}
	}
	return false
}

// checkAddedSubjects validates a subject list and checks that every subject
// not already in kept exists and is visible. A subject that stays on a
// thread is not checked again: the author must be able to drop one subject
// of a thread whose other subject has since been hidden.
func (k Keeper) checkAddedSubjects(ctx context.Context, subjects, kept []string) error {
	if err := types.ValidateSubjects(subjects); err != nil {
		return err
	}
	for _, s := range subjects {
		if containsString(kept, s) {
			continue
		}
		if !k.subjectVisible(ctx, s) {
			return errorsmod.Wrapf(types.ErrSubjectNotFound, "%s", s)
		}
	}
	return nil
}

// indexSubjects moves a thread root's index entries from its old subjects
// to its new ones.
func (k Keeper) indexSubjects(ctx context.Context, postID uint64, old, updated []string) error {
	for _, s := range old {
		if containsString(updated, s) {
			continue
		}
		if err := k.ThreadsBySubject.Remove(ctx, collections.Join(s, postID)); err != nil {
			return err
		}
	}
	for _, s := range updated {
		if containsString(old, s) {
			continue
		}
		if err := k.ThreadsBySubject.Set(ctx, collections.Join(s, postID)); err != nil {
			return err
		}
	}
	return nil
}

// removeSubjectIndex drops the index entries of a thread root that became
// DELETED or was pruned. Every path that calls removePoll calls this too.
// Pins naming the thread stop counting on the next read.
func (k Keeper) removeSubjectIndex(ctx context.Context, post types.Post) error {
	if post.ParentId != 0 {
		return nil
	}
	return k.indexSubjects(ctx, post.PostId, post.Subjects, nil)
}

// liveDiscussion reports whether post is a thread root that is shown and
// carries subject.
func liveDiscussion(post types.Post, subject string) bool {
	return post.ParentId == 0 &&
		post.Status == types.PostStatus_POST_STATUS_ACTIVE &&
		containsString(post.Subjects, subject)
}

// keptPin is a stored pin that can still count, and whether it counts now.
type keptPin struct {
	pin     types.DiscussionPin
	counted bool
}

// keptPins returns the stored pins of subject that can still count: the
// member who set each still manages the subject and the thread is still a
// root that carries the subject and is not DELETED. One counts right now
// when its thread is also shown; a hidden or archived thread may come back,
// so its pin is kept and waits.
func (k Keeper) keptPins(ctx context.Context, subject string) ([]keptPin, error) {
	stored, err := k.DiscussionPins.Get(ctx, subject)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	managers := k.subjectManagers(ctx, subject)
	var out []keptPin
	for _, pin := range stored.Pins {
		if !k.memberAmongManagers(ctx, managers, pin.PinnedBy) {
			continue
		}
		post, err := k.Post.Get(ctx, pin.PostId)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if post.ParentId != 0 || post.Status == types.PostStatus_POST_STATUS_DELETED ||
			!containsString(post.Subjects, subject) {
			continue
		}
		out = append(out, keptPin{pin: pin, counted: liveDiscussion(post, subject)})
	}
	return out, nil
}

// countedPins returns the pins of subject that count right now: the member
// who set each still manages the subject and the thread is still a live
// discussion of it. The subject itself must be visible.
func (k Keeper) countedPins(ctx context.Context, subject string) ([]types.DiscussionPin, error) {
	kept, err := k.keptPins(ctx, subject)
	if err != nil {
		return nil, err
	}
	var out []types.DiscussionPin
	for _, kp := range kept {
		if kp.counted {
			out = append(out, kp.pin)
		}
	}
	return out, nil
}

// savePins stores a subject's pinned list, or removes the record when the
// list is empty.
func (k Keeper) savePins(ctx context.Context, subject string, pins []types.DiscussionPin) error {
	if len(pins) == 0 {
		err := k.DiscussionPins.Remove(ctx, subject)
		if errors.Is(err, collections.ErrNotFound) {
			return nil
		}
		return err
	}
	return k.DiscussionPins.Set(ctx, subject, types.DiscussionPins{Subject: subject, Pins: pins})
}

// setThreadSubjects is MsgSetThreadSubjects.
func (k Keeper) setThreadSubjects(ctx context.Context, msg *types.MsgSetThreadSubjects) error {
	params, err := k.Params.Get(ctx)
	if err != nil {
		return errorsmod.Wrap(err, "failed to read params")
	}
	if params.ForumPaused {
		return types.ErrForumPaused
	}
	post, err := k.Post.Get(ctx, msg.PostId)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return errorsmod.Wrapf(types.ErrPostNotFound, "post %d not found", msg.PostId)
		}
		return err
	}
	if post.ParentId != 0 {
		return errorsmod.Wrap(types.ErrSubjectsNotAllowed, "only a thread root has subjects")
	}
	// An anonymous thread has no author to answer for a change: its
	// subjects are the ones it was created with.
	if k.isAnonymous(post.Author) || k.isAnonymous(msg.Creator) {
		return errorsmod.Wrap(types.ErrSubjectsNotAllowed, "the subjects of an anonymous thread are fixed when it is created")
	}
	if !k.canActAs(ctx, msg.Creator, post.Author) {
		return errorsmod.Wrap(types.ErrNotPostAuthor, "only the author sets a thread's subjects")
	}
	if post.Status != types.PostStatus_POST_STATUS_ACTIVE {
		return errorsmod.Wrapf(types.ErrSubjectsNotAllowed, "thread %d is %s", post.PostId, post.Status)
	}
	// The question of a poll is fixed while it is open and once it has
	// votes; what the thread is about is part of the question.
	if err := k.checkPollAllowsEdit(ctx, post); err != nil {
		return err
	}
	// Validated first: sameStringSet assumes lists without duplicates.
	if err := types.ValidateSubjects(msg.Subjects); err != nil {
		return err
	}
	if sameStringSet(msg.Subjects, post.Subjects) {
		return types.ErrNoSubjectChange
	}
	if err := k.checkAddedSubjects(ctx, msg.Subjects, post.Subjects); err != nil {
		return err
	}
	// Pointing a thread at something new is a member's act, like opening
	// the thread with subjects; anyone may still take subjects away.
	if addsString(msg.Subjects, post.Subjects) && !k.IsMember(ctx, msg.Creator) {
		return errorsmod.Wrap(types.ErrNotMember, "only an active member adds subjects to a thread")
	}

	old := post.Subjects
	post.Subjects = append([]string(nil), msg.Subjects...)
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	post.SubjectsUpdatedAt = sdkCtx.BlockTime().Unix()
	if err := k.Post.Set(ctx, post.PostId, post); err != nil {
		return errorsmod.Wrap(err, "failed to store the thread")
	}
	if err := k.indexSubjects(ctx, post.PostId, old, post.Subjects); err != nil {
		return errorsmod.Wrap(err, "failed to index the thread's subjects")
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		"thread_subjects_set",
		sdk.NewAttribute("post_id", fmt.Sprintf("%d", post.PostId)),
		sdk.NewAttribute("author", post.Author),
		sdk.NewAttribute("subjects", strings.Join(post.Subjects, ",")),
		sdk.NewAttribute("previous_subjects", strings.Join(old, ",")),
	))
	return nil
}

// pinDiscussion is MsgPinDiscussion.
func (k Keeper) pinDiscussion(ctx context.Context, msg *types.MsgPinDiscussion) error {
	if err := k.requireForumNotPaused(ctx); err != nil {
		return err
	}
	if _, _, err := types.ParseSubject(msg.Subject); err != nil {
		return err
	}
	if !k.subjectVisible(ctx, msg.Subject) {
		return errorsmod.Wrapf(types.ErrSubjectNotFound, "%s", msg.Subject)
	}
	if !k.managesSubject(ctx, msg.Subject, msg.Creator) {
		return errorsmod.Wrapf(types.ErrNotSubjectManager, "%s", msg.Subject)
	}
	post, err := k.Post.Get(ctx, msg.PostId)
	if err != nil {
		if errors.Is(err, collections.ErrNotFound) {
			return errorsmod.Wrapf(types.ErrPostNotFound, "post %d not found", msg.PostId)
		}
		return err
	}
	if !liveDiscussion(post, msg.Subject) {
		return errorsmod.Wrapf(types.ErrThreadNotAboutSubject, "post %d, subject %s", msg.PostId, msg.Subject)
	}
	// Pins that can never count again (a past manager's, a thread that was
	// deleted or moved on) are dropped here. The pin of a hidden or
	// archived thread is kept, since the thread may come back, but holds no
	// seat: only pins that count now are counted against the limit.
	kept, err := k.keptPins(ctx, msg.Subject)
	if err != nil {
		return err
	}
	counted := 0
	for _, kp := range kept {
		if kp.pin.PostId == msg.PostId {
			return errorsmod.Wrapf(types.ErrDiscussionAlreadyPinned, "post %d", msg.PostId)
		}
		if kp.counted {
			counted++
		}
	}
	if counted >= types.MaxDiscussionPins {
		return errorsmod.Wrapf(types.ErrTooManyDiscussionPins, "at most %d pinned threads per subject", types.MaxDiscussionPins)
	}
	// The stored list never exceeds the limit either: when it is full, the
	// oldest waiting pin gives way to the new one. There is one, since
	// fewer than the limit count.
	pins := make([]types.DiscussionPin, 0, len(kept)+1)
	evict := len(kept) >= types.MaxDiscussionPins
	for _, kp := range kept {
		if evict && !kp.counted {
			evict = false
			continue
		}
		pins = append(pins, kp.pin)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	pins = append(pins, types.DiscussionPin{PostId: msg.PostId, PinnedBy: msg.Creator, PinnedAt: sdkCtx.BlockTime().Unix()})
	if err := k.savePins(ctx, msg.Subject, pins); err != nil {
		return errorsmod.Wrap(err, "failed to store the pinned list")
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		"discussion_pinned",
		sdk.NewAttribute("subject", msg.Subject),
		sdk.NewAttribute("post_id", fmt.Sprintf("%d", msg.PostId)),
		sdk.NewAttribute("pinned_by", msg.Creator),
	))
	return nil
}

// unpinDiscussion is MsgUnpinDiscussion. Any current manager of the subject
// removes any pin, whoever set it; the stored list is searched, so a pin
// that no longer counts can still be cleared.
func (k Keeper) unpinDiscussion(ctx context.Context, msg *types.MsgUnpinDiscussion) error {
	if err := k.requireForumNotPaused(ctx); err != nil {
		return err
	}
	if _, _, err := types.ParseSubject(msg.Subject); err != nil {
		return err
	}
	if !k.managesSubject(ctx, msg.Subject, msg.Creator) {
		return errorsmod.Wrapf(types.ErrNotSubjectManager, "%s", msg.Subject)
	}
	stored, err := k.DiscussionPins.Get(ctx, msg.Subject)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	kept := make([]types.DiscussionPin, 0, len(stored.Pins))
	found := false
	for _, pin := range stored.Pins {
		if pin.PostId == msg.PostId {
			found = true
			continue
		}
		kept = append(kept, pin)
	}
	if !found {
		return errorsmod.Wrapf(types.ErrDiscussionNotPinned, "post %d, subject %s", msg.PostId, msg.Subject)
	}
	if err := k.savePins(ctx, msg.Subject, kept); err != nil {
		return errorsmod.Wrap(err, "failed to store the pinned list")
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		"discussion_unpinned",
		sdk.NewAttribute("subject", msg.Subject),
		sdk.NewAttribute("post_id", fmt.Sprintf("%d", msg.PostId)),
		sdk.NewAttribute("unpinned_by", msg.Creator),
	))
	return nil
}

// discussionThread builds the list entry of one live discussion. managers
// is the subject's subjectManagers, read once per query.
func (k Keeper) discussionThread(ctx context.Context, post types.Post, managers []string, pinned bool) (types.DiscussionThread, error) {
	_, hasPoll, err := k.pollOf(ctx, post.PostId)
	if err != nil {
		return types.DiscussionThread{}, err
	}
	return types.DiscussionThread{
		PostId:            post.PostId,
		CategoryId:        post.CategoryId,
		Author:            post.Author,
		CreatedAt:         post.CreatedAt,
		SubjectsUpdatedAt: post.SubjectsUpdatedAt,
		Pinned:            pinned,
		ByManager:         !k.isAnonymous(post.Author) && k.memberAmongManagers(ctx, managers, post.Author),
		HasPoll:           hasPoll,
	}, nil
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// addsString reports whether updated holds a string old does not.
func addsString(updated, old []string) bool {
	for _, s := range updated {
		if !containsString(old, s) {
			return true
		}
	}
	return false
}

// sameStringSet reports whether two duplicate-free lists hold the same
// strings, in any order.
func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	return !addsString(a, b)
}
