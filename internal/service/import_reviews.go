package service

import (
	"context"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func (r *recordImporter) reviews(ctx context.Context) error {
	return r.talks(ctx, model.ImportPull, func(ctx context.Context, number int) error {
		talk, err := r.src.pullTalk(ctx, number)
		if err != nil {
			return err
		}
		// The reviews come first, since a line comment names its author's.
		err = importAll(ctx, r, model.ImportReview, talk.reviews,
			func(v sourceReview) model.ImportItem { return model.ImportItem{Key: v.key, SourceURL: v.url} },
			func(ctx context.Context, it model.ImportItem, v sourceReview) error {
				return r.addReview(ctx, it, number, v)
			})
		if err != nil {
			return err
		}
		if err := importAll(ctx, r, model.ImportComment, talk.comments, commentItem, r.addComment); err != nil {
			return err
		}
		if len(talk.threads) == 0 {
			return nil
		}
		for _, t := range talk.threads {
			for _, c := range t.comments {
				if err := r.repairImages(ctx, c.lineWords()); err != nil {
					return err
				}
			}
		}
		files, err := r.pullFiles(ctx, number)
		if err != nil {
			return err
		}
		return importAll(ctx, r, model.ImportThread, talk.threads,
			func(t sourceThread) model.ImportItem {
				return model.ImportItem{Key: t.key, SourceURL: t.comments[0].url}
			},
			func(ctx context.Context, it model.ImportItem, t sourceThread) error {
				return r.addThread(ctx, it, number, files, t)
			})
	})
}

func (r *recordImporter) addReview(ctx context.Context, it model.ImportItem, number int, v sourceReview) error {
	if v.submitted.After(r.run.job.CreatedAt) {
		return nil
	}
	_, body, err := r.words(ctx, importWords{kind: it.Kind, key: it.Key, body: v.body, url: v.url, apiURL: v.apiURL})
	if err != nil {
		return err
	}
	review := store.ImportedReview{Number: number, Author: r.person(v.author), State: v.state, Body: body}
	if !v.submitted.IsZero() {
		review.Submitted = &v.submitted
	}
	if plumbing.IsHash(v.commit) {
		review.Commit = v.commit
	}
	return r.s.items.AddReview(ctx, r.repo.ID, it, review)
}

func (c sourceComment) lineWords() importWords {
	return importWords{kind: model.ImportComment, key: "line:" + c.key, body: c.body, url: c.url, apiURL: c.apiURL}
}

// pullFiles is the pull request's diff by path. It is empty when its commits aren't here, which outdates its threads.
func (r *recordImporter) pullFiles(ctx context.Context, number int) (map[string]FileDiff, error) {
	base, head, err := r.s.items.PullEnds(ctx, r.repo.ID, number)
	if err != nil || base == "" || head == "" {
		return nil, err
	}
	diff, err := r.s.repo.code.GetPullDiff(ctx, r.repo.OwnerName, r.repo.Name, base, head)
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if err != nil {
		return nil, nil
	}
	files := make(map[string]FileDiff, len(diff.Files))
	for _, f := range diff.Files {
		files[f.DisplayPath()] = f
	}
	return files, nil
}

func (r *recordImporter) addThread(ctx context.Context, it model.ImportItem, number int, files map[string]FileDiff, t sourceThread) error {
	if t.comments[0].created.After(r.run.job.CreatedAt) {
		return nil
	}
	if t.path = cleanText(t.path); t.path == "" || len(t.path) > maxLineCommentPath {
		return r.problem(ctx, it, "Its file has a name that isn't valid here.")
	}
	out := store.ImportedThread{Number: number, Path: t.path, Side: t.side}
	r.placeThread(ctx, &out, files, t)
	if t.resolved {
		out.ResolvedBy, out.ResolvedAt = model.ImportedName(r.person(t.resolvedBy).Login, r.origin.Host), &t.resolvedAt
		if t.resolvedAt.IsZero() {
			out.ResolvedAt = &t.comments[len(t.comments)-1].updated
		}
	}
	for _, c := range t.comments {
		words := c.lineWords()
		item := model.ImportItem{Kind: words.kind, Key: importItemKey(words.key), SourceURL: r.sourceLink(c.url)}
		if c.created.After(r.run.job.CreatedAt) {
			continue
		}
		if c.internal {
			item.State, item.Reason = model.ImportItemLeftOut, importInternalNote
			if err := r.s.items.Note(ctx, r.repo.ID, item); err != nil {
				return err
			}
			continue
		}
		_, body, err := r.words(ctx, words)
		if err != nil {
			return err
		}
		out.Comments = append(out.Comments, store.ImportedLineComment{
			Item: item, Author: r.person(c.author), Body: body, Created: c.created, Updated: laterOf(c.updated, c.created), InReview: c.review != "",
		})
	}
	return r.s.items.AddThread(ctx, r.repo.ID, it, out)
}

// placeThread follows the thread's line from the commit it was written on to the pull request's current files. Only an
// open pull request's threads are followed later on.
func (r *recordImporter) placeThread(ctx context.Context, out *store.ImportedThread, files map[string]FileDiff, t sourceThread) {
	code, owner, name := r.s.repo.code, r.repo.OwnerName, r.repo.Name
	out.Line, out.Outdated = max(t.line, 0), true
	if t.startLine > 0 && t.startLine < out.Line {
		out.StartLine = max(t.startLine, out.Line-maxCommentLines+1)
	}
	f, inDiff := files[t.path]
	path, current := t.path, f.NewBlob
	if t.side == "left" {
		if current = f.OldBlob; t.oldPath != "" {
			path = t.oldPath
		} else if inDiff {
			path = f.OldPath
		}
	}
	commit := t.commit
	if t.beforeCommit {
		base, _, err := r.s.items.PullEnds(ctx, r.repo.ID, out.Number)
		if err != nil || base == "" {
			return
		}
		if commit, err = code.PullBaseSHA(ctx, owner, name, base, commit); err != nil {
			return
		}
	}
	blob, err := code.CommitFileBlob(ctx, owner, name, commit, path)
	if err != nil || blob == "" {
		return
	}
	out.AnchorBlob = blob
	if t.outdated || !inDiff || current.IsZero() {
		return
	}
	if current.String() == blob {
		out.Outdated = false
		return
	}
	anchor := model.PullReviewThread{StartLine: out.StartLine, Line: out.Line}
	line, ok := followLine(ctx, code, owner, name, blob, current.String(), anchor.FirstLine(), out.Line)
	if !ok {
		return
	}
	if out.StartLine > 0 {
		out.StartLine += line - out.Line
	}
	out.Line, out.AnchorBlob, out.Outdated = line, current.String(), false
}
