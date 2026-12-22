package markdown

import (
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
)

// Excerpt is src as one line of plain text, for a preview too small for rendered Markdown. Raw HTML is left out, as
// Render does, so a src of nothing else gives "".
func Excerpt(src string) string {
	source := []byte(src)
	doc := parser.New(parser.WithExtensions(extension.NewGFMParser())).Parse(source)
	var b strings.Builder
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Text:
			b.WriteString(n.Value.Value(source))
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.CodeSpan:
			b.WriteString(n.Value.Value(source))
		case *ast.AutoLink:
			b.WriteString(n.Label.Value(source))
		case *ast.CodeBlock:
			b.WriteByte(' ')
			b.WriteString(n.Value.Str(source))
		case *ast.ListItem:
			if n.PreviousSibling() != nil {
				b.WriteString(" · ")
			} else {
				b.WriteByte(' ')
			}
		case ast.BlockNode:
			if _, ok := n.PreviousSibling().(*ast.List); ok {
				b.WriteString(" · ")
			} else {
				b.WriteByte(' ')
			}
		}
		return ast.WalkContinue, nil
	})
	return strings.Join(strings.Fields(b.String()), " ")
}
