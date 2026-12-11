package markdown

import (
	"context"
	"net/url"
	"path"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

// RepoLinks says where a repository file's relative links and images point.
type RepoLinks struct {
	// Blob and Raw are URL prefixes with no trailing slash; a link resolves under Blob, an image under Raw.
	Blob, Raw string
	// Dir is the folder of the file being rendered, which a relative destination starts from; "" is the root.
	Dir string
}

// RenderRepoFile is RenderCtx for a file in the repository, resolving its relative links and images.
func RenderRepoFile(ctx context.Context, src string, links RepoLinks) string {
	return render(ctx, src, parser.WithASTTransformers(
		util.Prioritized[parser.ASTTransformer](&repoLinker{links: links}, 998),
	))
}

type repoLinker struct{ links RepoLinks }

func (t *repoLinker) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link:
			if dest, ok := resolveRepoPath(t.links.Blob, t.links.Dir, n.Destination.Value(source)); ok {
				n.Destination = text.NewSingleLineValueFromString(dest, text.IdentityDecoder)
			}
		case *ast.Image:
			if dest, ok := resolveRepoPath(t.links.Raw, t.links.Dir, n.Destination.Value(source)); ok {
				n.Destination = text.NewSingleLineValueFromString(dest, text.IdentityDecoder)
			}
		}
		return ast.WalkContinue, nil
	})
}

// resolveRepoPath maps a destination onto prefix: one starting with / from the repository root, any other from dir. Anything with a scheme or host, a
// bare fragment, and an empty destination are left alone. A path that climbs above the root stops at the root, as
// it does on the code tab.
func resolveRepoPath(prefix, dir, dest string) (string, bool) {
	dest = strings.TrimSpace(dest)
	if dest == "" || strings.HasPrefix(dest, "#") || strings.HasPrefix(dest, "//") {
		return "", false
	}
	if u, err := url.Parse(dest); err != nil || u.Scheme != "" || u.Host != "" {
		return "", false
	}
	rel, suffix := dest, ""
	if i := strings.IndexAny(dest, "?#"); i >= 0 {
		rel, suffix = dest[:i], dest[i:]
	}
	if !strings.HasPrefix(rel, "/") {
		rel = dir + "/" + rel
	}
	return prefix + path.Clean("/"+rel) + suffix, true
}
