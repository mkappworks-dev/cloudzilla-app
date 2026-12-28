package components

import (
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

const (
	SymbolsOnBlob  = "blob"
	SymbolsOnBlame = "blame"
	SymbolsInDiff  = "diff"
)

// SymbolSource is where the names in one shown file are looked up. The zero value is a file with none to look up.
type SymbolSource struct {
	URL  string
	Path string
	// Ref is what links in the answer keep, such as the branch being read. In a diff they go to the commit itself.
	Ref  string
	View string
}

func (s SymbolSource) Attrs() templ.Attributes {
	if s.URL == "" {
		return nil
	}
	return templ.Attributes{"data-symbols": s.URL, "data-symbols-path": s.Path, "data-symbols-ref": s.Ref, "data-symbols-view": s.View}
}

// DiffSymbols says where the names in a diff are looked up. The two sides differ for a compare with a fork, whose commits
// the base repository doesn't have. The zero value turns it off.
type DiffSymbols struct {
	OldRepo, NewRepo string
	// Pull is the number of the pull request whose diff this is, if any.
	Pull int
}

func SymbolsPath(repoPath, sha string) string { return repoPath + "/symbols/" + sha }

func (d DiffSymbols) On() bool { return d.NewRepo != "" }

func (d DiffSymbols) Attrs(f service.FileDiff) templ.Attributes {
	if !d.On() {
		return nil
	}
	a := templ.Attributes{}
	if !f.IsNew && f.OldCommit != "" && symbols.Language(f.OldPath) != "" {
		a["data-symbols-old"], a["data-symbols-old-path"] = SymbolsPath(d.OldRepo, f.OldCommit), f.OldPath
	}
	if !f.IsDelete && f.NewCommit != "" && symbols.Language(f.NewPath) != "" {
		a["data-symbols-new"], a["data-symbols-new-path"] = SymbolsPath(d.NewRepo, f.NewCommit), f.NewPath
	}
	if len(a) == 0 {
		return nil
	}
	a["data-symbols"] = ""
	if d.Pull > 0 {
		a["data-symbols-pull"] = strconv.Itoa(d.Pull)
	}
	return a
}

type SymbolResults struct {
	*service.SymbolAnswer
	Owner, RepoName string
	Commit          string
	// Ref is a branch or tag that is still at Commit, or Commit.
	Ref  string
	Path string
	View string
	Old  bool
}

func (r SymbolResults) Title() string {
	if len(r.Definitions) == 0 {
		return ""
	}
	return string(r.Definitions[0].Kind)
}

func (r SymbolResults) Href(filePath string, line int) templ.SafeURL {
	kind := "blob"
	if r.View == SymbolsOnBlame && filePath == r.Path {
		kind = "blame"
	}
	return templ.SafeURL(codeurl.Path(r.Owner, r.RepoName, kind, r.Ref, filePath) + "#L" + strconv.Itoa(line))
}

func (r SymbolResults) InDiff() bool { return r.View == SymbolsInDiff }

func (r SymbolResults) Nothing() bool {
	return r.Scope == service.SymbolsComplete && len(r.Definitions) == 0 && len(r.References) == 0
}

func (r SymbolResults) place() string {
	switch r.Scope {
	case service.SymbolsReading:
		return "file"
	case service.SymbolsFolder:
		if r.FolderCut {
			return "part of the folder"
		}
		return "folder"
	}
	return "repository"
}

func (r SymbolResults) shortCommit() string { return r.Commit[:min(len(r.Commit), 7)] }

func countOrMore(n int, more bool) string {
	if more {
		return strconv.Itoa(n) + "+"
	}
	return strconv.Itoa(n)
}

func splitDir(filePath string) (dir, name string) {
	i := strings.LastIndexByte(filePath, '/') + 1
	return filePath[:i], filePath[i:]
}
