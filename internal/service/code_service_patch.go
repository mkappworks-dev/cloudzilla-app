package service

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"strconv"
	"strings"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	gogitdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// PatchFormat picks what WriteCommitPatch writes.
type PatchFormat int

const (
	// PatchFormatMail is the `git format-patch` mail shape, for `git am`.
	PatchFormatMail PatchFormat = iota
	// PatchFormatDiff is the unified diff alone, for `git apply`.
	PatchFormatDiff
)

const diffstatGraphWidth = 50

// maxPatchSourceBytes bounds the blob bytes a patch download may diff: go-git holds every changed blob in memory
// while it builds the patch, and the route is open to any reader.
var maxPatchSourceBytes int64 = 50 << 20

// ErrPatchTooLarge is returned before anything is written when a commit's changed blobs exceed maxPatchSourceBytes.
var ErrPatchTooLarge = errors.New("commit is too large to download as a patch")

// WriteCommitPatch writes the commit's first-parent diff (a root commit's against the empty tree) to w. sha must be a
// full hash; an abbreviated, unknown or non-commit one is ErrRefNotFound, returned before anything is written.
func (s *CodeService) WriteCommitPatch(ctx context.Context, owner, repoName, sha string, format PatchFormat, w io.Writer) error {
	if !plumbing.IsHash(sha) {
		return ErrRefNotFound
	}
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(sha))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return ErrRefNotFound
	}
	if err != nil {
		return err
	}
	changes, err := firstParentChanges(ctx, commit)
	if err != nil {
		return err
	}
	size, err := changedBlobBytes(repo, changes, maxPatchSourceBytes)
	if err != nil {
		return err
	}
	if size > maxPatchSourceBytes {
		return ErrPatchTooLarge
	}
	patch, err := changes.PatchContext(ctx)
	if err != nil {
		return err
	}

	out := bufio.NewWriter(w)
	if format == PatchFormatMail {
		var head bytes.Buffer
		writeMailHeader(&head, commit)
		writeDiffstat(&head, patch.FilePatches())
		head.WriteByte('\n')
		if _, err := out.Write(head.Bytes()); err != nil {
			return err
		}
	}
	if err := patch.Encode(out); err != nil {
		return err
	}
	if format == PatchFormatMail {
		if _, err := out.WriteString("-- \nCloudzilla\n\n"); err != nil {
			return err
		}
	}
	return out.Flush()
}

// changedBlobBytes sums both sides of every change from the object headers alone (EncodedObject would inflate each
// blob), stopping once the sum passes limit.
func changedBlobBytes(repo *gogit.Repository, changes object.Changes, limit int64) (int64, error) {
	var total int64
	for _, c := range changes {
		for _, e := range []object.ChangeEntry{c.From, c.To} {
			if e.Name == "" || !e.TreeEntry.Mode.IsFile() {
				continue
			}
			size, err := repo.Storer.EncodedObjectSize(e.TreeEntry.Hash)
			if err != nil {
				return 0, err
			}
			total += size
			if total > limit {
				return total, nil
			}
		}
	}
	return total, nil
}

func firstParentPatch(ctx context.Context, commit *object.Commit) (*object.Patch, error) {
	changes, err := firstParentChanges(ctx, commit)
	if err != nil {
		return nil, err
	}
	return changes.PatchContext(ctx)
}

func firstParentChanges(ctx context.Context, commit *object.Commit) (object.Changes, error) {
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	if commit.NumParents() == 0 {
		return object.DiffTreeWithOptions(ctx, nil, tree, object.DefaultDiffTreeOptions)
	}
	parent, err := commit.Parent(0)
	if err != nil {
		return nil, err
	}
	parentTree, err := parent.Tree()
	if err != nil {
		return nil, err
	}
	return parentTree.DiffContext(ctx, tree)
}

func writeMailHeader(buf *bytes.Buffer, c *object.Commit) {
	subject, body := splitPatchMessage(c.Message)
	fmt.Fprintf(buf, "From %s Mon Sep 17 00:00:00 2001\n", c.Hash)
	fmt.Fprintf(buf, "From: %s <%s>\n", mailName(c.Author.Name), c.Author.Email)
	fmt.Fprintf(buf, "Date: %s\n", c.Author.When.Format("Mon, 2 Jan 2006 15:04:05 -0700"))
	fmt.Fprintf(buf, "Subject: %s\n", mime.QEncoding.Encode("UTF-8", "[PATCH] "+subject))
	if !isASCII(c.Message) {
		buf.WriteString("MIME-Version: 1.0\nContent-Type: text/plain; charset=UTF-8\nContent-Transfer-Encoding: 8bit\n")
	}
	buf.WriteByte('\n')
	if body != "" {
		buf.WriteString(body)
		buf.WriteByte('\n')
	}
	buf.WriteString("---\n")
}

// splitPatchMessage follows format-patch: the subject is the first paragraph on one line, the body the rest.
func splitPatchMessage(msg string) (subject, body string) {
	msg = strings.Trim(strings.ReplaceAll(msg, "\r\n", "\n"), "\n")
	para, rest, _ := strings.Cut(msg, "\n\n")
	subject = strings.Join(strings.Fields(para), " ")
	return subject, strings.Trim(rest, "\n")
}

func mailName(name string) string {
	if !isASCII(name) {
		return mime.QEncoding.Encode("UTF-8", name)
	}
	if strings.ContainsAny(name, "()<>@,;:\\\".[]") {
		return strconv.Quote(name)
	}
	return name
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

type diffstatRow struct {
	name     string
	added    int
	deleted  int
	isBinary bool
}

func writeDiffstat(buf *bytes.Buffer, fps []gogitdiff.FilePatch) {
	rows := make([]diffstatRow, 0, len(fps))
	var summary []string
	nameWidth, maxChange, totalAdded, totalDeleted := 0, 0, 0, 0
	for _, fp := range fps {
		from, to := fp.Files()
		row := diffstatRow{isBinary: fp.IsBinary()}
		switch {
		case from == nil:
			row.name = to.Path()
			summary = append(summary, fmt.Sprintf(" create mode %o %s", to.Mode(), to.Path()))
		case to == nil:
			row.name = from.Path()
			summary = append(summary, fmt.Sprintf(" delete mode %o %s", from.Mode(), from.Path()))
		default:
			row.name = to.Path()
			if from.Path() != to.Path() {
				row.name = from.Path() + " => " + to.Path()
				summary = append(summary, fmt.Sprintf(" rename %s => %s", from.Path(), to.Path()))
			}
			if from.Mode() != to.Mode() {
				summary = append(summary, fmt.Sprintf(" mode change %o => %o %s", from.Mode(), to.Mode(), to.Path()))
			}
		}
		if !row.isBinary {
			row.added, row.deleted = countChunkLines(fp.Chunks())
		}
		totalAdded += row.added
		totalDeleted += row.deleted
		nameWidth = max(nameWidth, utf8.RuneCountInString(row.name))
		maxChange = max(maxChange, row.added+row.deleted)
		rows = append(rows, row)
	}
	countWidth := len(strconv.Itoa(maxChange))
	for _, r := range rows {
		if r.isBinary {
			countWidth = max(countWidth, len("Bin"))
		}
	}
	for _, r := range rows {
		pad := strings.Repeat(" ", nameWidth-utf8.RuneCountInString(r.name))
		if r.isBinary {
			fmt.Fprintf(buf, " %s%s | %*s\n", r.name, pad, countWidth, "Bin")
			continue
		}
		plus, minus := scaleGraph(r.added, r.deleted, maxChange)
		graph := strings.Repeat("+", plus) + strings.Repeat("-", minus)
		if graph != "" {
			graph = " " + graph
		}
		fmt.Fprintf(buf, " %s%s | %*d%s\n", r.name, pad, countWidth, r.added+r.deleted, graph)
	}
	buf.WriteString(diffstatSummary(len(rows), totalAdded, totalDeleted))
	for _, line := range summary {
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
}

func scaleGraph(added, deleted, maxChange int) (int, int) {
	if maxChange <= diffstatGraphWidth {
		return added, deleted
	}
	scale := func(n int) int {
		if n == 0 {
			return 0
		}
		return max(1, n*diffstatGraphWidth/maxChange)
	}
	return scale(added), scale(deleted)
}

func diffstatSummary(files, added, deleted int) string {
	s := fmt.Sprintf(" %d %s changed", files, plural(files, "file", "files"))
	if added > 0 || deleted == 0 {
		s += fmt.Sprintf(", %d %s(+)", added, plural(added, "insertion", "insertions"))
	}
	if deleted > 0 || added == 0 {
		s += fmt.Sprintf(", %d %s(-)", deleted, plural(deleted, "deletion", "deletions"))
	}
	return s + "\n"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func countChunkLines(chunks []gogitdiff.Chunk) (added, deleted int) {
	for _, c := range chunks {
		s := c.Content()
		if s == "" {
			continue
		}
		n := strings.Count(s, "\n")
		if !strings.HasSuffix(s, "\n") {
			n++
		}
		switch c.Type() {
		case gogitdiff.Add:
			added += n
		case gogitdiff.Delete:
			deleted += n
		}
	}
	return added, deleted
}
