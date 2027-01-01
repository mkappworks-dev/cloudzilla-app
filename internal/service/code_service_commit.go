package service

import (
	"context"
	"fmt"
	"html/template"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	gogitdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

type CommitSummary struct {
	Hash       string
	FullHash   string
	Message    string
	Author     string
	AuthorTime time.Time
	Signature  SignatureResult
	// Parents are full hashes, first parent first.
	Parents []string
}

func (c CommitSummary) IsMerge() bool { return len(c.Parents) > 1 }

type CommitLog struct {
	Commits  []CommitSummary
	Ref      string
	Page     int
	PrevPage int
	NextPage int
	HasMore  bool
}

type DiffLine struct {
	Type    string // "add", "del", "ctx"
	Content string
	OldNum  int
	NewNum  int
	HTML    template.HTML `json:"-"`
}

type DiffHunk struct {
	Header string
	Lines  []DiffLine
}

type FileDiff struct {
	OldPath string
	NewPath string
	// IsBinary also covers an empty file and one that is TooLarge.
	IsBinary bool
	TooLarge bool
	IsNew    bool
	IsDelete bool
	Added    int
	Deleted  int
	Hunks    []DiffHunk
	// NewLines counts the new side's lines, for expanding past the last hunk.
	NewLines  int
	OldCommit string
	NewCommit string
	OldBlob   plumbing.Hash
	NewBlob   plumbing.Hash
	Since     *FileSince
	// What .gitattributes says. Every line of the file is still here.
	Generated bool
	// DiffOff is "-diff" on a file that is text.
	DiffOff bool
	// Language is for the highlighter, as somebody pushed it.
	Language string
	oldText  string
}

// Marked tells whether .gitattributes wants the file's lines out of the way, when it has any.
func (f FileDiff) Marked() bool {
	return (f.Generated || f.DiffOff) && !f.IsBinary && len(f.Hunks) > 0
}

func (f FileDiff) DisplayPath() string {
	if f.IsDelete {
		return f.OldPath
	}
	return f.NewPath
}

type CommitDetail struct {
	Hash         string
	FullHash     string
	Message      string
	Body         string
	Author       string
	AuthorEmail  string
	AuthorTime   time.Time
	ParentHashes []string
	Files        []FileDiff
	TotalAdded   int
	TotalDeleted int
	// DiffTooLarge leaves Files and the totals empty.
	DiffTooLarge bool
	Signature    SignatureResult
	// Note is nil without one.
	Note *CommitNote
}

func (s *CodeService) GetCommits(ctx context.Context, v RefView, ref string, page, pageSize int) (*CommitLog, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	commit, resolvedRef, err := v.resolve(ctx, repo, ref)
	if err != nil {
		return nil, err
	}

	iter, err := repo.Log(&gogit.LogOptions{From: commit.Hash, Order: gogit.LogOrderCommitterTime})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	skip := (page - 1) * pageSize
	var commits []*object.Commit
	count := 0

	err = iter.ForEach(func(c *object.Commit) error {
		if count < skip {
			count++
			return nil
		}
		if len(commits) > pageSize {
			return storer.ErrStop
		}
		commits = append(commits, c)
		count++
		return nil
	})
	if err != nil {
		return nil, err
	}

	hasMore := len(commits) > pageSize
	if hasMore {
		commits = commits[:pageSize]
	}

	prevPage := 0
	if page > 1 {
		prevPage = page - 1
	}
	nextPage := 0
	if hasMore {
		nextPage = page + 1
	}

	return &CommitLog{
		Commits:  s.summarizeCommits(ctx, commits),
		Ref:      resolvedRef,
		Page:     page,
		PrevPage: prevPage,
		NextPage: nextPage,
		HasMore:  hasMore,
	}, nil
}

// GetCommit returns a commit whose files have their counts but no lines, and no signature verdict, note or attributes: post-receive
// stats call it per pushed commit. Pages use GetVerifiedCommit.
func (s *CodeService) GetCommit(ctx context.Context, v RefView, sha string) (*CommitDetail, error) {
	d, _, err := s.loadCommit(ctx, v, sha, countChanges, false)
	return d, err
}

func (s *CodeService) GetVerifiedCommit(ctx context.Context, v RefView, sha string) (*CommitDetail, error) {
	d, c, err := s.loadCommit(ctx, v, sha, showChanges, true)
	if err != nil {
		return nil, err
	}
	d.Signature = s.verifySignatures(ctx, []*object.Commit{c})[c.Hash]
	d.Note = s.note(ctx, v, c.Hash)
	return d, nil
}

func (s *CodeService) loadCommit(ctx context.Context, v RefView, sha string,
	read func(context.Context, storer.EncodedObjectStorer, object.Changes) (*PRDiffResult, error), mark bool) (*CommitDetail, *object.Commit, error) {
	ctx, free := HoldDiffSlot(ctx)
	defer free()
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, nil, err
	}

	commit, err := v.commitAt(ctx, repo, sha)
	if err != nil {
		return nil, nil, err
	}

	shortHash := sha
	if len(sha) > 7 {
		shortHash = sha[:7]
	}

	msg := strings.TrimSpace(commit.Message)
	firstLine := msg
	body := ""
	if idx := strings.Index(msg, "\n"); idx >= 0 {
		firstLine = strings.TrimSpace(msg[:idx])
		body = strings.TrimSpace(msg[idx+1:])
	}

	var parentHashes []string
	for _, ph := range commit.ParentHashes {
		parentHashes = append(parentHashes, ph.String())
	}

	diff := &PRDiffResult{}
	changes, err := firstParentChanges(ctx, repo, commit)
	if err == nil {
		diff, err = read(ctx, repo.Storer, changes)
	}
	tooLarge := IsTooLarge(err)
	if tooLarge {
		diff, err = &PRDiffResult{}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var parent string
	if len(parentHashes) > 0 {
		parent = parentHashes[0]
	}
	diff.from(parent, commit.Hash.String())
	if mark {
		markFiles(ctx, repo.Storer, commit.TreeHash, diff.Files)
	}

	return &CommitDetail{
		Hash:         shortHash,
		FullHash:     commit.Hash.String(),
		Message:      firstLine,
		Body:         body,
		Author:       commit.Author.Name,
		AuthorEmail:  commit.Author.Email,
		AuthorTime:   commit.Author.When,
		ParentHashes: parentHashes,
		Files:        diff.Files,
		TotalAdded:   diff.TotalAdded,
		TotalDeleted: diff.TotalDeleted,
		DiffTooLarge: tooLarge,
	}, commit, nil
}

func summarizeCommit(c *object.Commit) CommitSummary {
	hash := c.Hash.String()
	shortHash := hash
	if len(hash) > 7 {
		shortHash = hash[:7]
	}
	msg := strings.TrimSpace(c.Message)
	firstLine := msg
	if idx := strings.Index(msg, "\n"); idx >= 0 {
		firstLine = strings.TrimSpace(msg[:idx])
	}
	var parents []string
	for _, p := range c.ParentHashes {
		parents = append(parents, p.String())
	}
	return CommitSummary{
		Hash:       shortHash,
		FullHash:   hash,
		Message:    firstLine,
		Author:     c.Author.Name,
		AuthorTime: c.Author.When,
		Parents:    parents,
	}
}

func buildHunks(chunks []gogitdiff.Chunk) []DiffHunk {
	const ctx = 3

	type lineInfo struct {
		op      gogitdiff.Operation
		content string
		oldNum  int
		newNum  int
	}
	var lines []lineInfo
	oldN, newN := 1, 1
	for _, chunk := range chunks {
		for _, part := range chunkLines(chunk) {
			switch chunk.Type() {
			case gogitdiff.Equal:
				lines = append(lines, lineInfo{gogitdiff.Equal, part, oldN, newN})
				oldN++
				newN++
			case gogitdiff.Add:
				lines = append(lines, lineInfo{gogitdiff.Add, part, 0, newN})
				newN++
			case gogitdiff.Delete:
				lines = append(lines, lineInfo{gogitdiff.Delete, part, oldN, 0})
				oldN++
			}
		}
	}

	include := make([]bool, len(lines))
	for i, l := range lines {
		if l.op != gogitdiff.Equal {
			lo, hi := max(0, i-ctx), min(len(lines)-1, i+ctx)
			for j := lo; j <= hi; j++ {
				include[j] = true
			}
		}
	}

	var hunks []DiffHunk
	for i := 0; i < len(lines); {
		if !include[i] {
			i++
			continue
		}
		var hunkLines []DiffLine
		for i < len(lines) && include[i] {
			l := lines[i]
			opMap := map[gogitdiff.Operation]string{
				gogitdiff.Add:    "add",
				gogitdiff.Delete: "del",
				gogitdiff.Equal:  "ctx",
			}
			if len(chunks) > 1 {
				// Or the few lines shown keep the whole file in memory.
				l.content = strings.Clone(l.content)
			}
			hunkLines = append(hunkLines, DiffLine{Type: opMap[l.op], Content: l.content, OldNum: l.oldNum, NewNum: l.newNum})
			i++
		}
		oldStart, newStart, oldCount, newCount := 0, 0, 0, 0
		for _, hl := range hunkLines {
			if hl.Type != "add" {
				oldCount++
				if oldStart == 0 && hl.OldNum > 0 {
					oldStart = hl.OldNum
				}
			}
			if hl.Type != "del" {
				newCount++
				if newStart == 0 && hl.NewNum > 0 {
					newStart = hl.NewNum
				}
			}
		}
		header := fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart, oldCount, newStart, newCount)
		hunks = append(hunks, DiffHunk{Header: header, Lines: hunkLines})
	}
	return hunks
}

func chunkLines(chunk gogitdiff.Chunk) []string {
	return strings.Split(strings.TrimSuffix(chunk.Content(), "\n"), "\n")
}

// Statuses can name any string, so refs are never resolved: only a full SHA maps to its subject.
func (s *CodeService) CommitSubjects(ctx context.Context, v RefView, shas []string) map[string]string {
	subjects := make(map[string]string, len(shas))
	repo, err := s.openView(ctx, v)
	if err != nil {
		return subjects
	}
	sees := v.commitCheck(ctx, repo)
	for _, sha := range shas {
		if !plumbing.IsHash(sha) {
			continue
		}
		if ok, err := sees(plumbing.NewHash(sha)); err != nil || !ok {
			continue
		}
		if commit, err := repo.CommitObject(plumbing.NewHash(sha)); err == nil {
			subjects[sha] = commitSubject(commit.Message)
		}
	}
	return subjects
}
