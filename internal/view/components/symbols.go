package components

import (
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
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

// SymbolResults is the content of the box.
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
