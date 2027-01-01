package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

var (
	// ErrNothingLeft refuses a restack whose answers drop every commit.
	ErrNothingLeft = errors.New("nothing would be left of this pull request: close it instead")
	// ErrNoRestackNeeded refuses to resolve a pull request that isn't marked Needs restack.
	ErrNoRestackNeeded = errors.New("this pull request doesn't need a restack")
)

// RestackPins are the commits the answers were given against: the base branch's tip, the commit the pull request's own
// commits start after, and its head.
type RestackPins struct {
	Base, From, Head plumbing.Hash
}

type CommitAnswers struct {
	Commit      plumbing.Hash
	Resolutions []ConflictResolution
}

// RestackAnswers settle the conflicts of a restack.
type RestackAnswers struct {
	Pins    RestackPins
	Commits []CommitAnswers
	// Author is credited on a commit they answered for, unless Wrote says its author's email is theirs.
	Author GitAuthor
	Wrote  func(email string) bool
	// Vet may refuse edited content before any branch moves.
	Vet func(path string, content []byte) error
	// VetPath may refuse an answer that keeps the base's file from staying as it is.
	VetPath func(path string) error
}

type RestackCommitState string

const (
	RestackClean RestackCommitState = "clean"
	// RestackAuto is a commit whose conflicting files all merge line by line.
	RestackAuto     RestackCommitState = "auto"
	RestackResolved RestackCommitState = "resolved"
	// RestackDropped is a commit its settled conflicts left with no changes.
	RestackDropped RestackCommitState = "dropped"
	// RestackCurrent is the commit the replay stopped at; the ones after it are pending.
	RestackCurrent RestackCommitState = "current"
	RestackPending RestackCommitState = "pending"
)

type RestackCommit struct {
	Hash  plumbing.Hash
	Title string
	State RestackCommitState
	// Files are the paths that conflicted, for a commit already settled.
	Files []string
}

// RestackPreview is how far a restack gets with the answers it was given.
type RestackPreview struct {
	Pins RestackPins
	// Commits are oldest first.
	Commits []RestackCommit
	// Next is the index of the commit that needs answers, or -1 when nothing is left to settle.
	Next int
	// Conflicts are commit Next's: its Head is the commit, its Base what the commit is replayed onto.
	Conflicts PullConflicts
}

// needsAnswerError stops a replay at a commit whose conflicts have no answers.
type needsAnswerError struct {
	commit    plumbing.Hash
	conflicts PullConflicts
}

func (e *needsAnswerError) Error() string {
	if u := e.conflicts.Unresolvable; u.Cause != "" {
		return fmt.Sprintf("commit %s can't be resolved in the browser: %s", e.commit.String()[:7], u.Cause)
	}
	return fmt.Sprintf("commit %s has conflicts with no answers", e.commit.String()[:7])
}

// Unwrap makes a commit left unanswered at the end a mismatch, like any other missing answer.
func (e *needsAnswerError) Unwrap() error {
	if e.conflicts.Unresolvable.Cause != "" {
		return ErrConflictsUnresolvable
	}
	return ErrResolutionMismatch
}

// restackResolver settles the conflicts of one replay.
type restackResolver struct {
	RestackAnswers
	pins    RestackPins
	answers map[plumbing.Hash][]ConflictResolution
	used    map[plumbing.Hash]bool
	files   map[plumbing.Hash][]string
	dropped map[plumbing.Hash]bool
}

func newRestackResolver(pins RestackPins, a RestackAnswers) (*restackResolver, error) {
	r := &restackResolver{
		RestackAnswers: a, pins: pins, answers: map[plumbing.Hash][]ConflictResolution{}, used: map[plumbing.Hash]bool{},
		files: map[plumbing.Hash][]string{}, dropped: map[plumbing.Hash]bool{},
	}
	for _, c := range a.Commits {
		if _, dup := r.answers[c.Commit]; dup {
			return nil, fmt.Errorf("%w: commit %s is answered twice", ErrResolutionMismatch, c.Commit)
		}
		r.answers[c.Commit] = c.Resolutions
	}
	return r, nil
}

// settle returns the tree and message of c, whose changes since parent conflict with tip.
func (r *restackResolver) settle(ctx context.Context, repo *gogit.Repository, parent, tip, c *object.Commit) (plumbing.Hash, string, error) {
	conflicts, err := conflictsBetween(ctx, repo, parent, tip, c)
	if err != nil {
		return plumbing.ZeroHash, "", err
	}
	stop := &needsAnswerError{commit: c.Hash, conflicts: conflicts}
	if conflicts.Unresolvable.Cause != "" {
		return plumbing.ZeroHash, "", stop
	}
	resolutions, answered := r.answers[c.Hash]
	message := c.Message
	if answered {
		r.used[c.Hash] = true
		message = r.credit(c)
	} else {
		if slices.ContainsFunc(conflicts.Files, func(f ConflictFile) bool { return !f.MergedAutomatically }) {
			return plumbing.ZeroHash, "", stop
		}
		for _, f := range conflicts.Files {
			resolutions = append(resolutions, automaticResolution(f))
		}
	}
	if answered && r.VetPath != nil {
		for _, f := range conflicts.Files {
			for _, x := range resolutions {
				if x.Path != f.Path || x.Choice == ChoiceBase || x == automaticResolution(f) && f.MergedAutomatically {
					continue
				}
				if err := r.VetPath(x.Path); err != nil {
					return plumbing.ZeroHash, "", err
				}
			}
		}
	}
	if answered && r.Vet != nil {
		for _, x := range resolutions {
			if x.Choice != ChoiceContent {
				continue
			}
			if err := r.Vet(x.Path, []byte(x.Content)); err != nil {
				return plumbing.ZeroHash, "", err
			}
		}
	}
	for _, f := range conflicts.Files {
		r.files[c.Hash] = append(r.files[c.Hash], f.Path)
	}
	tree, err := resolvedTree(ctx, repo, parent, tip, c, conflicts.Files, resolutions)
	return tree, message, err
}

func (r *restackResolver) drop(c *object.Commit) { r.dropped[c.Hash] = true }

// finish refuses a replay that ended at next when it left nothing on tip or passed over an answer.
func (r *restackResolver) finish(tip, next plumbing.Hash) error {
	for h := range r.answers {
		if !r.used[h] {
			return fmt.Errorf("%w: commit %s has no conflict to answer", ErrResolutionMismatch, h)
		}
	}
	if next == tip {
		return ErrNothingLeft
	}
	return nil
}

func (r *restackResolver) answered() int {
	n := 0
	for h := range r.used {
		if !r.dropped[h] {
			n++
		}
	}
	return n
}

func (r *restackResolver) state(h plumbing.Hash) RestackCommitState {
	switch {
	case r.dropped[h]:
		return RestackDropped
	case r.used[h]:
		return RestackResolved
	case r.files[h] != nil:
		return RestackAuto
	}
	return RestackClean
}

var trailerLine = regexp.MustCompile(`^(?:[A-Za-z0-9-]+: \S|\(cherry picked from commit )`)

// credit adds a Co-authored-by trailer to c's message for someone else's answers.
func (r *restackResolver) credit(c *object.Commit) string {
	if r.Author.Email == "" || strings.EqualFold(r.Author.Email, c.Author.Email) || r.Wrote != nil && r.Wrote(c.Author.Email) {
		return c.Message
	}
	trailer := fmt.Sprintf("Co-authored-by: %s <%s>", r.Author.Name, r.Author.Email)
	return withTrailer(c.Message, trailer)
}

// withTrailer adds line to the trailers a commit message ends with, unless it is there.
func withTrailer(original, line string) string {
	message := strings.TrimRight(original, "\n")
	paragraphs := strings.Split(message, "\n\n")
	last := strings.Split(paragraphs[len(paragraphs)-1], "\n")
	if slices.Contains(last, line) {
		return original
	}
	sep := "\n\n"
	if len(paragraphs) > 1 && !slices.ContainsFunc(last, func(l string) bool { return !trailerLine.MatchString(l) }) {
		sep = "\n"
	}
	return message + sep + line + "\n"
}

// automaticResolution settles a file that is MergedAutomatically.
func automaticResolution(f ConflictFile) ConflictResolution {
	switch {
	case f.Kind == ConflictModifyDelete:
		return ConflictResolution{Path: f.Path, Choice: ChoiceDelete}
	case len(f.Chunks) == 0:
		return ConflictResolution{Path: f.Path, Choice: ChoiceHead}
	}
	var b strings.Builder
	for _, c := range f.Chunks {
		for _, l := range c.Lines {
			b.WriteString(l)
		}
	}
	return ConflictResolution{Path: f.Path, Choice: ChoiceContent, Content: b.String()}
}

// previewRestack replays the commits resolver's pins name with its answers, in memory only. Conflicts with no answer
// stop it, which the preview says.
func (s *CodeService) previewRestack(ctx context.Context, v RefView, resolver *restackResolver) (RestackPreview, error) {
	out := RestackPreview{Pins: resolver.pins, Next: -1}
	repo, err := s.openScratch(ctx, v)
	if err != nil {
		return out, err
	}
	tip, err := repo.CommitObject(resolver.pins.Base)
	if err != nil {
		return out, err
	}
	commits, err := commitRange(repo, resolver.pins.From, resolver.pins.Head)
	if err != nil {
		return out, err
	}
	next, err := s.replay(ctx, repo, tip, commits, func(*object.Commit) bool { return false }, resolver)
	var stop *needsAnswerError
	if errors.As(err, &stop) {
		out.Conflicts = stop.conflicts
	} else if err == nil {
		err = resolver.finish(tip.Hash, next)
	}
	if err != nil && stop == nil {
		return out, err
	}
	for _, c := range slices.Backward(commits) {
		title, _, _ := strings.Cut(strings.TrimSpace(c.Message), "\n")
		rc := RestackCommit{Hash: c.Hash, Title: title, State: resolver.state(c.Hash), Files: resolver.files[c.Hash]}
		switch {
		case out.Next >= 0:
			rc.State = RestackPending
		case stop != nil && c.Hash == stop.commit:
			rc.State, out.Next = RestackCurrent, len(out.Commits)
		}
		out.Commits = append(out.Commits, rc)
	}
	return out, nil
}
