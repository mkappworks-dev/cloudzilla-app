package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path"
	"slices"
	"sort"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const (
	WorkflowDir          = ".cloudzilla/workflows"
	maxWorkflowFiles     = 20
	maxWorkflowFileBytes = 1 << 20
)

type WorkflowFile struct {
	Path    string
	Content []byte
	Err     string
}

func (s *CodeService) SameWorkflowsAsBranch(ctx context.Context, base *model.Repository, branch string, source *model.Repository, sha string) (bool, error) {
	repo, err := s.openRepo(ctx, base.OwnerName, base.Name)
	if err != nil {
		return false, err
	}
	tip, err := branchHeadCommit(repo, branch)
	if err != nil {
		return false, err
	}
	same, err := s.sameActions(ctx, repo, tip, source, sha)
	if err != nil || !same {
		return false, err
	}
	want, err := s.WorkflowFilesAt(ctx, base.OwnerName, base.Name, tip.Hash.String())
	if err != nil {
		return false, err
	}
	have, err := s.WorkflowFilesAt(ctx, source.OwnerName, source.Name, sha)
	if err != nil {
		return false, err
	}
	return slices.EqualFunc(want, have, func(a, b WorkflowFile) bool {
		return a.Path == b.Path && a.Err == b.Err && bytes.Equal(a.Content, b.Content)
	}), nil
}

func (s *CodeService) sameActions(ctx context.Context, base *gogit.Repository, tip *object.Commit, source *model.Repository, sha string) (bool, error) {
	head, err := s.openRepo(ctx, source.OwnerName, source.Name)
	if err != nil {
		return false, err
	}
	commit, err := head.CommitObject(plumbing.NewHash(sha))
	if err != nil {
		return false, err
	}
	want, err := entryHash(tip, ActionDir)
	if err != nil {
		return false, err
	}
	have, err := entryHash(commit, ActionDir)
	return want == have, err
}

func entryHash(c *object.Commit, p string) (plumbing.Hash, error) {
	tree, err := c.Tree()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	e, err := tree.FindEntry(p)
	if errors.Is(err, object.ErrDirectoryNotFound) || errors.Is(err, object.ErrEntryNotFound) {
		return plumbing.ZeroHash, nil
	}
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return e.Hash, nil
}

func (s *CodeService) WorkflowFilesAt(ctx context.Context, owner, repoName, sha string) ([]WorkflowFile, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(sha))
	if err != nil {
		return nil, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	dir, err := tree.Tree(WorkflowDir)
	if errors.Is(err, object.ErrDirectoryNotFound) || errors.Is(err, object.ErrEntryNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []WorkflowFile
	for _, e := range dir.Entries {
		ext := strings.ToLower(path.Ext(e.Name))
		if (ext != ".yml" && ext != ".yaml") || !e.Mode.IsFile() || e.Mode == filemode.Symlink {
			continue
		}
		f := WorkflowFile{Path: WorkflowDir + "/" + e.Name}
		blob, err := repo.BlobObject(e.Hash)
		if err != nil {
			return nil, err
		}
		if blob.Size > maxWorkflowFileBytes {
			f.Err = "workflow file is over 1 MiB"
		} else if f.Content, err = readWorkflowBlob(blob); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	if len(out) > maxWorkflowFiles {
		out = out[:maxWorkflowFiles]
	}
	return out, nil
}

func readWorkflowBlob(b *object.Blob) ([]byte, error) {
	r, err := b.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(r)
}
