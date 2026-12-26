package markdown

import (
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/renderer"
	ghtml "github.com/yuin/goldmark/v2/renderer/html"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var allowedHTML = map[atom.Atom][]string{
	atom.A:       {"href", "title"},
	atom.Br:      {},
	atom.Div:     {"align"},
	atom.H1:      {"align"},
	atom.H2:      {"align"},
	atom.H3:      {"align"},
	atom.H4:      {"align"},
	atom.H5:      {"align"},
	atom.H6:      {"align"},
	atom.Img:     {"align", "alt", "height", "sizes", "src", "srcset", "title", "width"},
	atom.P:       {"align"},
	atom.Picture: {},
	atom.Source:  {"media", "sizes", "srcset", "type"},
}

// The tokenizer returns the content of these as one text token, which is code or fallback markup and not prose.
var rawTextHTML = []atom.Atom{
	atom.Iframe, atom.Noembed, atom.Noframes, atom.Noscript, atom.Plaintext, atom.Script, atom.Style, atom.Textarea,
	atom.Title, atom.Xmp,
}

type repoHTML struct {
	links RepoLinks
	wrote bool
}

func (h *repoHTML) rendererOptions() []ghtml.Option {
	return []ghtml.Option{
		ghtml.WithNodeRendererDecorator(ast.KindHTMLBlock, h.decorate),
		ghtml.WithNodeRendererDecorator(ast.KindRawHTML, h.decorate),
	}
}

func (h *repoHTML) decorate(ghtml.NodeRenderer) ghtml.NodeRenderer {
	return ghtml.NodeRendererFunc(func(w io.Writer, source []byte, node ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkSkipChildren, nil
		}
		var raw string
		switch n := node.(type) {
		case *ast.HTMLBlock:
			raw = n.Value.Str(source)
		case *ast.RawHTML:
			raw = n.Value.Str(source)
		}
		h.wrote = true
		_, err := io.WriteString(w, h.sanitize(raw))
		return ast.WalkSkipChildren, err
	})
}

// Tags can come out unbalanced, because a node may hold only part of an element: balanceHTML must run on the document.
func (h *repoHTML) sanitize(raw string) string {
	var out strings.Builder
	z := html.NewTokenizer(strings.NewReader(raw))
	inRawText := false
	for z.Next() != html.ErrorToken {
		tok := z.Token()
		skip := inRawText
		inRawText = false
		switch tok.Type {
		case html.TextToken:
			if !skip {
				out.WriteString(tok.String())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			inRawText = slices.Contains(rawTextHTML, tok.DataAtom)
			if names, ok := allowedHTML[tok.DataAtom]; ok {
				tok.Type = html.StartTagToken
				tok.Attr = h.sanitizeAttrs(tok.Attr, names)
				out.WriteString(tok.String())
			}
		case html.EndTagToken:
			if _, ok := allowedHTML[tok.DataAtom]; ok {
				out.WriteString(tok.String())
			}
		}
	}
	return out.String()
}

func (h *repoHTML) sanitizeAttrs(attrs []html.Attribute, names []string) []html.Attribute {
	var kept []html.Attribute
	for _, attr := range attrs {
		if !slices.Contains(names, attr.Key) {
			continue
		}
		ok := true
		switch attr.Key {
		case "href":
			attr.Val, ok = h.resolveURL(h.links.Blob, attr.Val)
		case "src":
			attr.Val, ok = h.resolveURL(h.links.Raw, attr.Val)
		case "srcset":
			attr.Val = h.resolveSrcset(attr.Val)
			ok = attr.Val != ""
		}
		if ok {
			kept = append(kept, attr)
		}
	}
	return kept
}

// url.Parse rejects control characters, which a browser drops from inside a scheme such as "java\tscript:".
func (h *repoHTML) resolveURL(prefix, dest string) (string, bool) {
	dest = strings.TrimSpace(dest)
	u, err := url.Parse(dest)
	if err != nil || !slices.Contains([]string{"", "http", "https", "mailto"}, u.Scheme) {
		return "", false
	}
	if resolved, ok := resolveRepoPath(prefix, h.links.Dir, dest); ok {
		return resolved, true
	}
	return dest, true
}

// Splits candidates as browsers do: a comma ends one only after whitespace or at the end of the URL, so a URL may hold
// commas.
func (h *repoHTML) resolveSrcset(srcset string) string {
	const space = " \t\n\f\r"
	var out []string
	for {
		srcset = strings.TrimLeft(srcset, space+",")
		if srcset == "" {
			return strings.Join(out, ", ")
		}
		end := strings.IndexAny(srcset, space)
		if end < 0 {
			end = len(srcset)
		}
		dest, descriptor := srcset[:end], ""
		srcset = srcset[end:]
		if trimmed := strings.TrimRight(dest, ","); trimmed != dest {
			dest = trimmed
		} else {
			descriptor, srcset, _ = strings.Cut(srcset, ",")
			descriptor = strings.Trim(descriptor, space)
		}
		resolved, ok := h.resolveURL(h.links.Raw, dest)
		if !ok || !validDescriptor(descriptor) {
			continue
		}
		out = append(out, strings.TrimSpace(resolved+" "+descriptor))
	}
}

func validDescriptor(d string) bool {
	if d == "" {
		return true
	}
	number, unit := d[:len(d)-1], d[len(d)-1]
	_, err := strconv.ParseFloat(number, 64)
	return err == nil && (unit == 'w' || unit == 'x')
}

// Parsing the document as a browser would closes what was left open and drops stray end tags, so nothing in it can
// close an element of the page around it. It fails on nesting deeper than the parser's limit.
func balanceHTML(rendered string) (string, error) {
	root := &html.Node{Type: html.ElementNode, DataAtom: atom.Div, Data: "div"}
	nodes, err := html.ParseFragment(strings.NewReader(rendered), root)
	if err != nil {
		return "", err
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	headings := map[string]bool{}
	for n := range root.Descendants() {
		if id := attrOf(n, "id"); id != nil {
			headings[id.Val] = true
		}
	}
	for n := range root.Descendants() {
		if n.DataAtom != atom.A {
			continue
		}
		if href := attrOf(n, "href"); href != nil {
			if id, ok := strings.CutPrefix(href.Val, "#"); ok && headings[headingIDPrefix+id] {
				href.Val = "#" + headingIDPrefix + id
			}
		}
	}
	var out strings.Builder
	for n := range root.ChildNodes() {
		if err := html.Render(&out, n); err != nil {
			return "", err
		}
	}
	return out.String(), nil
}

func attrOf(n *html.Node, key string) *html.Attribute {
	for i := range n.Attr {
		if n.Attr[i].Key == key {
			return &n.Attr[i]
		}
	}
	return nil
}
