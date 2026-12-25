package markdown

import (
	"cmp"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
)

// Rewrites changes the source of a document at the places its parsed form names, so code and escaped text stay as they
// are. Each func returns false to leave a place alone; a nil one is never asked.
type Rewrites struct {
	// A bare address becomes [label](to); a link keeps its own text.
	Link func(dest string) (to, label string, ok bool)
	// GitLab's !12.
	Bang func(number int) (to string, ok bool)
	// [[Page]], [[text|Page]] and [[picture.png|alt=text]], which only wikis of GitHub and GitLab have.
	Wiki func(target string) (to string, image, ok bool)
	// html is true for an <img> tag, which Render drops: it becomes a Markdown image.
	Image func(dest string, html bool) (to string, ok bool)
}

type edit struct {
	start, stop int
	with        string
}

var (
	bangRe    = regexp.MustCompile(`!(\d{1,9})\b`)
	addressRe = regexp.MustCompile("https?://[^\\s<>()\\[\\]\"'`*|]+")
	imgTagRe  = regexp.MustCompile(`(?i)<img\s[^>]*>`)
	imgAttrRe = regexp.MustCompile(`(?i)\s(src|alt)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

func Rewrite(src string, r Rewrites) string {
	source := []byte(src)
	p := parser.New(parser.WithExtensions(extension.NewGFMParser()))
	var edits []edit
	destination := func(v text.SingleLineValue, to string) {
		if !v.IsOwned() && !v.IsEmpty() {
			edits = append(edits, edit{v.Index().Start, v.Index().Stop, to})
		}
	}
	doc := p.Parse(source)
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.CodeSpan:
			return ast.WalkSkipChildren, nil
		case *ast.Image:
			if r.Image != nil {
				if to, ok := r.Image(n.Destination.Value(source), false); ok {
					destination(n.Destination, to)
				}
			}
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			if r.Link != nil {
				if to, _, ok := r.Link(n.Destination.Value(source)); ok {
					destination(n.Destination, to)
				}
			}
			if r.Image != nil {
				rewriteLinkedImages(n, source, r.Image, destination)
			}
			return ast.WalkSkipChildren, nil
		case *ast.AutoLink:
			if r.Link != nil && !n.Text.IsOwned() {
				if to, label, ok := r.Link(n.Destination.Value(source)); ok {
					edits = append(edits, edit{n.Text.Index().Start, n.Text.Index().Stop, "[" + label + "](" + to + ")"})
				}
			}
		case *ast.RawHTML:
			edits = append(edits, htmlImages(source, n.Value.Index(), r)...)
		case *ast.HTMLBlock:
			if lines := n.Value.Segments(); len(lines) > 0 {
				at := text.NewIndex(lines[0].Start, lines[len(lines)-1].Stop)
				images := htmlImages(source, at, r)
				// Blank lines end the HTML block, inside which Markdown stays unread.
				if len(images) > 0 && images[0].stop-images[0].start < len(strings.TrimSpace(src[at.Start:at.Stop])) {
					for i := range images {
						images[i].with = "\n\n" + images[i].with + "\n\n"
					}
				}
				edits = append(edits, images...)
			}
		case *ast.Text:
			at, ok := textRun(n)
			if ok && r.Wiki != nil {
				edits = append(edits, wikiLinks(src, at, r.Wiki)...)
			}
			if ok && r.Bang != nil {
				edits = append(edits, bangs(src, at, r.Bang)...)
			}
			if ok && r.Link != nil {
				edits = append(edits, plainAddresses(src, at, r.Link)...)
			}
		}
		return ast.WalkContinue, nil
	})
	return applyEdits(src, edits)
}

// textRun joins the text nodes from n on that touch: the parser splits text at a character that could have meant
// something, such as the underscore in merge_requests. It answers for the first node of a run only.
func textRun(n *ast.Text) (text.Index, bool) {
	if n.Value.IsOwned() {
		return text.Index{}, false
	}
	at := n.Value.Index()
	if prev, ok := n.PreviousSibling().(*ast.Text); ok && !prev.Value.IsOwned() && prev.Value.Index().Stop == at.Start {
		return at, false
	}
	for next, ok := n.NextSibling().(*ast.Text); ok && !next.Value.IsOwned() && next.Value.Index().Start == at.Stop; next, ok = next.NextSibling().(*ast.Text) {
		at.Stop = next.Value.Index().Stop
	}
	return at, true
}

func rewriteLinkedImages(link ast.Node, source []byte, image func(string, bool) (string, bool), destination func(text.SingleLineValue, string)) {
	_ = ast.Walk(link, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if img, ok := n.(*ast.Image); ok && entering {
			if to, ok := image(img.Destination.Value(source), false); ok {
				destination(img.Destination, to)
			}
		}
		return ast.WalkContinue, nil
	})
}

var wikiLinkRe = regexp.MustCompile(`\[\[([^\[\]\n]+)\]\]`)

func wikiLinks(src string, at text.Index, link func(string) (string, bool, bool)) []edit {
	var out []edit
	for _, m := range wikiLinkRe.FindAllStringSubmatchIndex(src[at.Start:at.Stop], -1) {
		start := at.Start + m[0]
		if start > 0 && src[start-1] == '\\' {
			continue
		}
		first, rest, both := strings.Cut(src[at.Start+m[2]:at.Start+m[3]], "|")
		first, rest = strings.TrimSpace(first), strings.TrimSpace(rest)
		if to, image, ok := link(first); ok && image {
			alt, _ := strings.CutPrefix(rest, "alt=")
			alt, _, _ = strings.Cut(alt, "|")
			out = append(out, edit{start, at.Start + m[1], "![" + alt + "](" + to + ")"})
			continue
		}
		target := first
		if both {
			target = rest
		}
		if to, image, ok := link(target); ok && !image {
			out = append(out, edit{start, at.Start + m[1], "[" + first + "](" + to + ")"})
		}
	}
	return out
}

func bangs(src string, at text.Index, link func(int) (string, bool)) []edit {
	var out []edit
	for _, m := range bangRe.FindAllStringSubmatchIndex(src[at.Start:at.Stop], -1) {
		start := at.Start + m[0]
		// Not group/project!12, an escaped \!12 or something that only looks like one.
		if start > 0 && (isWordByte(src[start-1]) || strings.IndexByte(`&/\!`, src[start-1]) >= 0) {
			continue
		}
		number, err := strconv.Atoi(src[at.Start+m[2] : at.Start+m[3]])
		if err != nil {
			continue
		}
		if to, ok := link(number); ok {
			stop := at.Start + m[1]
			out = append(out, edit{start, stop, "[" + src[start:stop] + "](" + to + ")"})
		}
	}
	return out
}

// plainAddresses finds what the parser takes for no address, such as one with a host without a dot or with a port.
func plainAddresses(src string, at text.Index, link func(string) (string, string, bool)) []edit {
	var out []edit
	for _, m := range addressRe.FindAllStringIndex(src[at.Start:at.Stop], -1) {
		start := at.Start + m[0]
		address := strings.TrimRight(src[start:at.Start+m[1]], ".,:;!?")
		if to, label, ok := link(address); ok {
			out = append(out, edit{start, start + len(address), "[" + label + "](" + to + ")"})
		}
	}
	return out
}

func isWordByte(b byte) bool {
	return b == '_' || b == '-' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

func htmlImages(source []byte, in text.Index, r Rewrites) []edit {
	if r.Image == nil {
		return nil
	}
	start, tags := in.Start, string(source[in.Start:in.Stop])
	var out []edit
	for _, at := range imgTagRe.FindAllStringIndex(tags, -1) {
		src, alt := imgAttrs(tags[at[0]:at[1]])
		if to, ok := r.Image(src, true); ok {
			alt = strings.NewReplacer("[", "", "]", "", "\\", "", "\n", " ").Replace(alt)
			out = append(out, edit{start + at[0], start + at[1], "![" + alt + "](" + to + ")"})
		}
	}
	return out
}

func imgAttrs(tag string) (src, alt string) {
	for _, m := range imgAttrRe.FindAllStringSubmatch(tag, -1) {
		if value := html.UnescapeString(m[2] + m[3]); strings.EqualFold(m[1], "src") {
			src = value
		} else {
			alt = value
		}
	}
	return src, alt
}

// ImageSources lists the addresses of the <img> tags in rendered HTML.
func ImageSources(rendered string) []string {
	var out []string
	for _, tag := range imgTagRe.FindAllString(rendered, -1) {
		if src, _ := imgAttrs(tag); src != "" {
			out = append(out, src)
		}
	}
	return out
}

// applyEdits keeps the first of two edits at one place: every use of a [reference] names the same definition.
func applyEdits(src string, edits []edit) string {
	slices.SortStableFunc(edits, func(a, b edit) int { return cmp.Compare(a.start, b.start) })
	var b strings.Builder
	last := 0
	for _, e := range edits {
		if e.start < last {
			continue
		}
		b.WriteString(src[last:e.start])
		b.WriteString(e.with)
		last = e.stop
	}
	b.WriteString(src[last:])
	return b.String()
}
