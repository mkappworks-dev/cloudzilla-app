package view

import (
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// DiffPage is a diff of many files. Pull holds what only a pull request's Files tab draws, and is nil elsewhere.
type DiffPage struct {
	Files          []service.FileDiff
	Added, Deleted int
	Tree           []components.DiffFileTreeItem
	Symbols        components.DiffSymbols
	// Owner and RepoName are the repository that holds the new side, which is the fork for a fork's head.
	Owner, RepoName string
	Marks           ViewedMarks
	Pull            *PullFilesData
}

// ViewedMarks says where the browser keeps the files ticked as viewed. Name is a commit's SHA or a comparison's name.
type ViewedMarks struct {
	Kind, Name string
}

const (
	CommitMarks  = "commit"
	CompareMarks = "compare"
)

func NewDiffPage(owner, repoName string, files []service.FileDiff, symbols components.DiffSymbols, marks ViewedMarks) DiffPage {
	d := DiffPage{Owner: owner, RepoName: repoName, Files: files, Tree: components.DiffTreeItems(files), Symbols: symbols, Marks: marks}
	for i, f := range files {
		d.Tree[i].Title = components.DiffPathLabel(f)
		d.Added += f.Added
		d.Deleted += f.Deleted
	}
	return d
}

func (d DiffPage) StartsCollapsed(f service.FileDiff) bool {
	if f.Marked() {
		path := f.DisplayPath()
		return d.Pull == nil || d.Pull.HiddenThreads[path] == 0 && !d.Pull.HasOpenThread(path)
	}
	return d.Large(f)
}

func (d DiffPage) Large(f service.FileDiff) bool {
	return d.Pull == nil && !f.Marked() && CollapseByDefault(f)
}

func (d DiffPage) Expander(f service.FileDiff, layout, header string, gap DiffGap) DiffExpander {
	e := DiffExpander{Layout: layout, Path: f.NewPath, Blob: f.NewBlob.String(), Language: f.Language, Header: header, Gap: gap}
	if d.Pull == nil {
		e.Endpoint = CommitDiffExpandEndpoint(d.Owner, d.RepoName, f.NewCommit)
		return e
	}
	e.Endpoint = PullDiffExpandEndpoint(d.Pull.OwnerName, d.Pull.Repo.Name, d.Pull.Pull.Number)
	if d.Pull.Range.Old() {
		e.At = d.Pull.Range.To
	}
	return e
}

func CommitDiffExpandEndpoint(owner, repo, sha string) string {
	return "/fragments/" + owner + "/" + repo + "/commit/" + sha + "/expand"
}
