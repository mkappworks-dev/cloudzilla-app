package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	gogitdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	gitdiff "github.com/go-git/go-git/v5/utils/diff"
	"github.com/sergi/go-diff/diffmatchpatch"
)

const (
	// What a diff shown on a page may hold, unchanged lines around the changes included.
	maxDiffFiles = 10_000
	maxDiffLines = 100_000
	maxDiffBytes = 20 << 20

	// What any diff may read, both sides of every file together.
	maxDiffSourceBytes = 512 << 20

	// A file past one of these is listed without its lines. The first is for each side, the others for both together.
	maxDiffFileBytes = 20 << 20
	maxDiffFileLines = 1_000_000
	maxDiffFileTime  = 5 * time.Second

	// Time spent reading and comparing any diff, below the default server.write_timeout, after which no page arrives.
	maxDiffTime = 10 * time.Second

	// A diff that stays below all of these takes no slot.
	smallDiffFiles = 5_000
	smallDiffBytes = 2 << 20
	smallDiffLines = 20_000
)

var ErrDiffTooLarge = errors.New("too many changes to go through")

func IsTooLarge(err error) bool {
	return errors.Is(err, ErrDiffTooLarge) || errors.Is(err, ErrTreeTooLarge)
}

// diffBudget is shared by the files of one diff, which it reads one at a time.
type diffBudget struct {
	ctx context.Context
	st  storer.EncodedObjectStorer

	source              int64
	files, lines, bytes int
	fileBytes           int64
	fileTime            time.Duration
	deadline            time.Time

	readBytes int64
	readLines int
}

// ctx must come from HoldDiffSlot.
func newDiffBudget(ctx context.Context, st storer.EncodedObjectStorer) *diffBudget {
	return &diffBudget{
		ctx: ctx, st: st, source: maxDiffSourceBytes, files: maxDiffFiles, lines: maxDiffLines, bytes: maxDiffBytes,
		fileBytes: maxDiffFileBytes, fileTime: maxDiffFileTime, deadline: time.Now().Add(maxDiffTime),
	}
}

// takeSlot doesn't count the wait for a slot as time spent on the diff.
func (b *diffBudget) takeSlot() error {
	start := time.Now()
	err := takeDiffSlot(b.ctx)
	b.deadline = b.deadline.Add(time.Since(start))
	return err
}

func (b *diffBudget) timeLeft() error {
	if err := b.ctx.Err(); err != nil {
		return err
	}
	if !time.Now().Before(b.deadline) {
		return ErrDiffTooLarge
	}
	return nil
}

type sideText struct {
	text             string
	binary, tooLarge bool
}

func (b *diffBudget) read(h plumbing.Hash) (sideText, error) {
	if err := b.timeLeft(); err != nil {
		return sideText{}, err
	}
	size, err := diffedSize(b.st, h)
	if err != nil {
		return sideText{}, err
	}
	if size > b.fileBytes {
		return sideText{tooLarge: true}, nil
	}
	if b.source -= size; b.source < 0 {
		return sideText{}, ErrDiffTooLarge
	}
	if b.readBytes += size; b.readBytes > smallDiffBytes {
		if err := b.takeSlot(); err != nil {
			return sideText{}, err
		}
	}
	blob, err := object.GetBlob(b.st, h)
	if err != nil {
		return sideText{}, err
	}
	r, err := blob.Reader()
	if err != nil {
		return sideText{}, err
	}
	defer func() { _ = r.Close() }()
	var text strings.Builder
	text.Grow(int(size))
	if _, err := io.CopyN(&text, r, binarySniffBytes); err != nil && !errors.Is(err, io.EOF) {
		return sideText{}, err
	}
	if strings.IndexByte(text.String(), 0) >= 0 {
		return sideText{binary: true}, nil
	}
	if _, err := io.Copy(&text, r); err != nil {
		return sideText{}, err
	}
	return sideText{text: text.String()}, nil
}

// diffedSize also finds a file only the head repository of a comparison has, which objectSize leaves out.
func diffedSize(st storer.EncodedObjectStorer, h plumbing.Hash) (int64, error) {
	size, err := objectSize(st, h)
	if both, ok := st.(fallbackStorer); ok && errors.Is(err, plumbing.ErrObjectNotFound) {
		return objectSize(both.head, h)
	}
	return size, err
}

// compare returns no chunks for equal empty texts, and false for two texts too large to compare.
func (b *diffBudget) compare(old, now string) ([]gogitdiff.Chunk, bool, error) {
	lines := strings.Count(old, "\n") + strings.Count(now, "\n")
	if b.readLines += lines; b.readLines > smallDiffLines {
		if err := b.takeSlot(); err != nil {
			return nil, false, err
		}
	}
	switch {
	case old == now && old == "":
		return nil, true, nil
	case old == now:
		return []gogitdiff.Chunk{textChunk{now, gogitdiff.Equal}}, true, nil
	case old == "":
		return []gogitdiff.Chunk{textChunk{now, gogitdiff.Add}}, true, nil
	case now == "":
		return []gogitdiff.Chunk{textChunk{old, gogitdiff.Delete}}, true, nil
	case lines > maxDiffFileLines:
		return nil, false, nil
	}
	start := time.Now()
	limit := min(b.fileTime, b.deadline.Sub(start))
	if limit <= 0 {
		return nil, false, ErrDiffTooLarge
	}
	chunks := lineChunks(old, now, limit)
	return chunks, time.Since(start) < limit, nil
}

func lineChunks(old, now string, timeout time.Duration) []gogitdiff.Chunk {
	var chunks []gogitdiff.Chunk
	for _, d := range gitdiff.DoWithTimeout(old, now, timeout) {
		op := gogitdiff.Equal
		switch d.Type {
		case diffmatchpatch.DiffDelete:
			op = gogitdiff.Delete
		case diffmatchpatch.DiffInsert:
			op = gogitdiff.Add
		}
		chunks = append(chunks, textChunk{d.Text, op})
	}
	return chunks
}

// fill sets what f says about the change from old to now.
func (b *diffBudget) fill(f *FileDiff, old, now sideText) ([]gogitdiff.Chunk, error) {
	if old.tooLarge || now.tooLarge {
		f.IsBinary, f.TooLarge = true, true
		return nil, nil
	}
	if old.binary || now.binary {
		f.IsBinary = true
		return nil, nil
	}
	chunks, ok, err := b.compare(old.text, now.text)
	if err != nil {
		return nil, err
	}
	f.IsBinary, f.TooLarge = len(chunks) == 0, !ok
	if !ok {
		f.IsBinary = true
		return nil, nil
	}
	f.Added, f.Deleted = countChunkLines(chunks)
	return chunks, nil
}

// show is fill with the changed lines, which it takes off the budget.
func (b *diffBudget) show(f *FileDiff, old, now sideText) error {
	chunks, err := b.fill(f, old, now)
	if err != nil {
		return err
	}
	if b.files--; b.files < 0 || f.Added+f.Deleted > b.lines {
		return ErrDiffTooLarge
	}
	f.Hunks, f.NewLines = buildHunks(chunks), newLineCount(chunks)
	for _, h := range f.Hunks {
		b.lines -= len(h.Lines)
		for _, l := range h.Lines {
			b.bytes -= len(l.Content)
		}
	}
	if b.lines < 0 || b.bytes < 0 {
		return ErrDiffTooLarge
	}
	return nil
}

func (b *diffBudget) sides(c *object.Change) (old, now sideText, err error) {
	for _, e := range []object.ChangeEntry{c.From, c.To} {
		if e.Name != "" && !e.TreeEntry.Mode.IsFile() {
			return old, now, nil
		}
	}
	for _, x := range []struct {
		side *sideText
		at   object.ChangeEntry
	}{{&old, c.From}, {&now, c.To}} {
		if x.at.Name == "" {
			continue
		}
		if *x.side, err = b.read(x.at.TreeEntry.Hash); err != nil {
			return old, now, err
		}
		if x.side.binary || x.side.tooLarge {
			return old, now, nil
		}
	}
	return old, now, nil
}

// listChange returns the paths and files of c, without reading them.
func listChange(c *object.Change) FileDiff {
	f := FileDiff{OldPath: c.From.Name, NewPath: c.To.Name, IsNew: c.From.Name == "", IsDelete: c.To.Name == ""}
	if f.IsNew {
		f.OldPath = f.NewPath
	}
	if f.IsDelete {
		f.NewPath = f.OldPath
	}
	if c.From.TreeEntry.Mode.IsFile() {
		f.OldBlob = c.From.TreeEntry.Hash
	}
	if c.To.TreeEntry.Mode.IsFile() {
		f.NewBlob = c.To.TreeEntry.Hash
	}
	return f
}

func listChanges(changes object.Changes) []FileDiff {
	files := make([]FileDiff, len(changes))
	for i, c := range changes {
		files[i] = listChange(c)
	}
	return files
}

// countChanges is showChanges without the lines, so without a limit on them.
func countChanges(ctx context.Context, st storer.EncodedObjectStorer, changes object.Changes) (*PRDiffResult, error) {
	return newDiffBudget(ctx, st).count(changes)
}

func (b *diffBudget) count(changes object.Changes) (*PRDiffResult, error) {
	return b.readChanges(changes, func(b *diffBudget, f *FileDiff, old, now sideText) error {
		_, err := b.fill(f, old, now)
		return err
	})
}

func showChanges(ctx context.Context, st storer.EncodedObjectStorer, changes object.Changes) (*PRDiffResult, error) {
	if len(changes) > maxDiffFiles {
		return nil, ErrDiffTooLarge
	}
	return newDiffBudget(ctx, st).readChanges(changes, (*diffBudget).show)
}

func (b *diffBudget) readChanges(changes object.Changes, read func(b *diffBudget, f *FileDiff, old, now sideText) error) (*PRDiffResult, error) {
	out := &PRDiffResult{Files: listChanges(changes)}
	for i, c := range changes {
		f := &out.Files[i]
		old, now, err := b.sides(c)
		if err == nil {
			err = read(b, f, old, now)
		}
		if err != nil {
			return nil, fmt.Errorf("diff %s: %w", f.DisplayPath(), err)
		}
		out.TotalAdded += f.Added
		out.TotalDeleted += f.Deleted
	}
	return out, nil
}

// changedFile is a change as go-git's patch encoder takes it.
type changedFile struct {
	change *object.Change
	chunks []gogitdiff.Chunk
}

func (f changedFile) IsBinary() bool            { return len(f.chunks) == 0 }
func (f changedFile) Chunks() []gogitdiff.Chunk { return f.chunks }
func (f changedFile) Files() (from, to gogitdiff.File) {
	if f.change.From.TreeEntry.Mode.IsFile() {
		from = changedSide(f.change.From)
	}
	if f.change.To.TreeEntry.Mode.IsFile() {
		to = changedSide(f.change.To)
	}
	return from, to
}

type changedSide object.ChangeEntry

func (s changedSide) Hash() plumbing.Hash     { return s.TreeEntry.Hash }
func (s changedSide) Mode() filemode.FileMode { return s.TreeEntry.Mode }
func (s changedSide) Path() string            { return s.Name }

type changedFiles []gogitdiff.FilePatch

func (p changedFiles) FilePatches() []gogitdiff.FilePatch { return p }
func (p changedFiles) Message() string                    { return "" }
