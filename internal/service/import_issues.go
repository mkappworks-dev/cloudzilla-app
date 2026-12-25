package service

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var labelColorRe = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

func importLabelName(name string) string { return clip(oneLine(name), importMaxNameLen) }

func (r *recordImporter) labels(ctx context.Context) error {
	return importPages(ctx, r, model.ImportLabel, r.src.labels,
		func(l importLabel) model.ImportItem { return model.ImportItem{Key: importLabelName(l.name)} },
		func(ctx context.Context, it model.ImportItem, l importLabel) error {
			if it.Key == "" {
				return nil
			}
			label := model.Label{Name: it.Key, Color: "#e5e5e5", Description: clip(cleanText(l.description), 1000)}
			if labelColorRe.MatchString(l.color) {
				label.Color = "#" + strings.ToLower(l.color)
			}
			return r.s.items.AddLabel(ctx, r.repo.ID, it, label)
		})
}

// milestones reads them all first: one without a number of its own must not take the number of a later one.
func (r *recordImporter) milestones(ctx context.Context) error {
	all, err := r.src.milestones(ctx)
	if err != nil {
		return r.listing(ctx, model.ImportMilestone, err)
	}
	slices.SortStableFunc(all, func(a, b sourceMilestone) int {
		switch {
		case a.number > 0 && b.number == 0:
			return -1
		case a.number == 0 && b.number > 0:
			return 1
		}
		return 0
	})
	return importAll(ctx, r, model.ImportMilestone, all,
		func(m sourceMilestone) model.ImportItem { return model.ImportItem{Key: m.key, SourceURL: m.url} },
		func(ctx context.Context, it model.ImportItem, m sourceMilestone) error {
			if m.number > importMaxFloor || m.created.After(r.run.job.CreatedAt) {
				return nil
			}
			ms := model.Milestone{Number: m.number, State: "open", DueDate: m.due, CreatedAt: m.created, UpdatedAt: m.updated}
			var err error
			ms.Title, ms.Description, err = r.words(ctx, importWords{kind: it.Kind, key: it.Key, title: m.title, body: m.description, url: m.url})
			if err != nil {
				return err
			}
			if m.closed {
				ms.State, ms.ClosedAt = "closed", orTime(m.closedAt, m.updated)
			}
			return r.s.items.AddMilestone(ctx, r.repo.ID, it, ms)
		})
}

func (r *recordImporter) issues(ctx context.Context) error {
	pinned, err := r.src.pinned(ctx)
	if err != nil && !sourceRefused(err) {
		return err
	}
	return importPages(ctx, r, model.ImportIssue, r.src.issues,
		func(i sourceIssue) model.ImportItem {
			return model.ImportItem{Key: strconv.Itoa(i.number), SourceURL: i.url}
		},
		func(ctx context.Context, it model.ImportItem, i sourceIssue) error {
			if ok, err := r.numbered(ctx, it, i.number, i.created); !ok {
				return err
			}
			issue := model.Issue{
				Number: i.number, State: model.IssueStateOpen, Visibility: "public", CreatedAt: i.created, UpdatedAt: i.updated,
				IsLocked: i.locked, IsPinned: slices.Contains(pinned, i.number),
			}
			var err error
			if issue.Title, issue.Body, err = r.words(ctx, i.words(it)); err != nil {
				return err
			}
			if i.private {
				issue.Visibility = "private"
			}
			if i.locked {
				issue.LockedAt = &i.updated
			}
			if i.closed {
				issue.State, issue.ClosedAt, issue.CloseReason = model.IssueStateClosed, orTime(i.closedAt, i.updated), model.IssueCloseCompleted
				if i.notPlanned {
					issue.CloseReason = model.IssueCloseNotPlanned
				}
			}
			return r.s.items.AddIssue(ctx, r.repo.ID, it, issue, r.thing(i), importMaxPinned)
		})
}

func (i sourceIssue) words(it model.ImportItem) importWords {
	return importWords{kind: it.Kind, key: it.Key, title: i.title, body: i.body, url: i.url, apiURL: i.apiURL}
}

func (r *recordImporter) thing(i sourceIssue) store.ImportedThing {
	t := store.ImportedThing{Author: r.person(i.author), ClosedBy: r.person(i.closedBy), Milestone: i.milestone}
	for _, l := range i.labels {
		t.Labels = append(t.Labels, importLabelName(l))
	}
	return t
}

func (r *recordImporter) comments(ctx context.Context) error {
	switch src := r.src.(type) {
	case repoCommentLister:
		return importPages(ctx, r, model.ImportComment, src.comments, commentItem, r.addComment)
	case issueCommentLister:
		if r.run.job.Issues {
			return r.talks(ctx, model.ImportIssue, func(ctx context.Context, number int) error {
				comments, err := src.issueComments(ctx, number)
				if err != nil {
					return err
				}
				return importAll(ctx, r, model.ImportComment, comments, commentItem, r.addComment)
			})
		}
	}
	return nil
}

const importInternalNote = "Internal notes have no place here."

func commentItem(c sourceComment) model.ImportItem {
	return model.ImportItem{Key: c.key, SourceURL: c.url}
}

func (r *recordImporter) addComment(ctx context.Context, it model.ImportItem, c sourceComment) error {
	if c.created.After(r.run.job.CreatedAt) {
		return nil
	}
	if c.internal {
		it.State, it.Reason = model.ImportItemLeftOut, importInternalNote
		return r.s.items.Note(ctx, r.repo.ID, it)
	}
	_, body, err := r.words(ctx, importWords{kind: it.Kind, key: it.Key, body: c.body, url: c.url, apiURL: c.apiURL})
	if err != nil {
		return err
	}
	return r.s.items.AddComment(ctx, r.repo.ID, it, store.ImportedComment{
		Number: c.number, OnPull: c.onPull, Author: r.person(c.author), Body: body, Created: c.created, Updated: laterOf(c.updated, c.created),
	})
}

func laterOf(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

// talks reads what was said about each imported issue or pull request, one at a time. The cursor is the last number.
func (r *recordImporter) talks(ctx context.Context, kind model.ImportKind, read func(ctx context.Context, number int) error) error {
	for {
		after, _ := strconv.Atoi(r.run.job.Cursor)
		numbers, err := r.s.items.NextNumbers(ctx, r.repo.ID, kind, after, 100)
		if err != nil || len(numbers) == 0 {
			return err
		}
		for _, n := range numbers {
			if err := r.talk(ctx, kind, n, read); err != nil {
				return err
			}
			if err := r.at(ctx, r.run.job.Stage, strconv.Itoa(n)); err != nil {
				return err
			}
		}
	}
}

func (r *recordImporter) talk(ctx context.Context, kind model.ImportKind, number int, read func(ctx context.Context, number int) error) error {
	it := model.ImportItem{Kind: model.ImportTalk, Key: string(kind) + ":" + strconv.Itoa(number)}
	settled, err := r.s.items.Settled(ctx, r.repo.ID, it.Kind, []string{it.Key})
	if err != nil || len(settled) > 0 {
		return err
	}
	before := r.problems
	switch err := read(ctx, number); {
	case err == nil && r.problems > before:
		// Left unmarked, so that a retry reads it again.
		return nil
	case err == nil:
		return r.s.items.Done(ctx, r.repo.ID, it)
	case sourceRefused(err), errors.Is(err, errSourceTooLarge), errors.Is(err, errSourceUnreadable):
		return r.problem(ctx, it, "Its comments couldn't be read.")
	default:
		return err
	}
}
