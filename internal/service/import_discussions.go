package service

import (
	"context"
	"strconv"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type discussionSource interface {
	newestDiscussion(ctx context.Context) (int, error)
	discussions(ctx context.Context, cursor string) ([]sourceDiscussion, string, error)
	discussionReplies(ctx context.Context, number int) ([]sourceReply, error)
	renderedBody(ctx context.Context, id string) (string, error)
}

type sourceDiscussion struct {
	id               string
	number           int
	title, body, url string
	author           sourcePerson
	created, updated time.Time
	category         string
	answerable       bool
	labels           []string
	locked, poll     bool
}

type sourceReply struct {
	sourceComment
	parent                  string
	replies                 int
	answer, deleted, hidden bool
}

const (
	importHiddenReply = "It was hidden at the source."
	importPollLeft    = "Polls have no place here. The text of the discussion was imported."
)

func (r *recordImporter) discussions(ctx context.Context) error {
	src, ok := r.src.(discussionSource)
	if !ok {
		return nil
	}
	return importPages(ctx, r, model.ImportDiscussion, src.discussions,
		func(d sourceDiscussion) model.ImportItem {
			return model.ImportItem{Key: strconv.Itoa(d.number), SourceURL: d.url}
		},
		func(ctx context.Context, it model.ImportItem, d sourceDiscussion) error {
			if ok, err := r.numbered(ctx, it, d.number, d.created); !ok {
				return err
			}
			title, body, err := r.words(ctx, importWords{kind: it.Kind, key: it.Key, title: d.title, body: d.body, url: d.url, nodeID: d.id})
			if err != nil {
				return err
			}
			if d.poll {
				if err := r.s.items.Note(ctx, r.repo.ID, model.ImportItem{Kind: model.ImportPoll, Key: it.Key, State: model.ImportItemLeftOut, Reason: importPollLeft, SourceURL: it.SourceURL}); err != nil {
					return err
				}
			}
			info := store.ImportedDiscussion{Author: r.person(d.author), Category: importLabelName(d.category), Answerable: d.answerable}
			for _, l := range d.labels {
				info.Labels = append(info.Labels, importLabelName(l))
			}
			return r.s.items.AddDiscussion(ctx, r.repo.ID, it, model.Discussion{
				Number: d.number, Title: title, Body: body, IsLocked: d.locked, CreatedAt: d.created, UpdatedAt: laterOf(d.updated, d.created),
			}, info)
		})
}

func (r *recordImporter) replies(ctx context.Context) error {
	src, ok := r.src.(discussionSource)
	if !ok {
		return nil
	}
	return r.talks(ctx, model.ImportDiscussion, func(ctx context.Context, number int) error {
		replies, err := src.discussionReplies(ctx, number)
		if err != nil {
			return err
		}
		return importAll(ctx, r, model.ImportReply, replies, func(c sourceReply) model.ImportItem { return commentItem(c.sourceComment) }, r.addReply)
	})
}

func (r *recordImporter) addReply(ctx context.Context, it model.ImportItem, c sourceReply) error {
	kept := c.replies > 0 || c.answer
	switch {
	case c.created.After(r.run.job.CreatedAt), c.deleted && !kept:
		return nil
	case c.deleted:
		c.author, c.body = sourceNobody, "*This comment was deleted.*"
	case c.hidden:
		note := it
		note.State, note.Reason = model.ImportItemLeftOut, importHiddenReply
		if kept {
			note.Key = "hidden:" + it.Key
		}
		if err := r.s.items.Note(ctx, r.repo.ID, note); err != nil || !kept {
			return err
		}
		c.author, c.body = sourceNobody, "*This comment was hidden at the source.*"
	}
	_, body, err := r.words(ctx, importWords{kind: it.Kind, key: it.Key, body: c.body, url: c.url, nodeID: c.key})
	if err != nil {
		return err
	}
	if c.answer {
		c.parent = ""
	}
	return r.s.items.AddReply(ctx, r.repo.ID, it, store.ImportedReply{
		Number: c.number, ParentKey: importItemKey(c.parent), Author: r.person(c.author), Body: body, Answer: c.answer,
		Created: c.created, Updated: laterOf(c.updated, c.created),
	})
}
