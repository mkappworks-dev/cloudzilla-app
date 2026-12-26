package markdown_test

import (
	"context"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
)

func renderRepoFile(src string) string {
	return markdown.RenderRepoFile(context.Background(), src, markdown.RepoLinks{Blob: "/o/r/blob/main", Raw: "/o/r/raw/main", Dir: "/docs"})
}

func TestRenderRepoFile_OwnReadmeHeader(t *testing.T) {
	src := `<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo-dark.svg">
    <img src="docs/images/logo-light.svg" alt="Cloudzilla logo" width="96" height="96">
  </picture>
</p>

<h1 align="center">Cloudzilla</h1>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-BSL_1.1-blue.svg" alt="License: BSL 1.1"></a>
</p>

> **Alpha**: under development.
`
	want := `<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="/o/r/raw/main/docs/images/logo-dark.svg"/>
    <img src="/o/r/raw/main/docs/images/logo-light.svg" alt="Cloudzilla logo" width="96" height="96"/>
  </picture>
</p>
<h1 align="center">Cloudzilla</h1>
<p align="center">
  <a href="/o/r/blob/main/LICENSE"><img src="https://img.shields.io/badge/License-BSL_1.1-blue.svg" alt="License: BSL 1.1"/></a>
</p>
<blockquote>
<p><strong>Alpha</strong>: under development.</p>
</blockquote>
`
	got := markdown.RenderRepoFile(context.Background(), src, markdown.RepoLinks{Blob: "/o/r/blob/main", Raw: "/o/r/raw/main"})
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderRepoFile_HTML(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"relative src", `<img src="a.png">`, `<img src="/o/r/raw/main/docs/a.png"/>`},
		{"root src", `<img src="/a.png">`, `<img src="/o/r/raw/main/a.png"/>`},
		{"src above the root", `<img src="../../../a.png">`, `<img src="/o/r/raw/main/a.png"/>`},
		{"protocol-relative src", `<img src="//cdn.test/a.png">`, `<img src="//cdn.test/a.png"/>`},
		{"backslash and percent are escaped", `<img src="..\..\x.png" srcset="100%.png">`, `<img src="/o/r/raw/main/docs/..%5C..%5Cx.png" srcset="/o/r/raw/main/docs/100%25.png"/>`},
		{"escapes are not doubled", `<img src="a%20b c.png">`, `<img src="/o/r/raw/main/docs/a%20b%20c.png"/>`},
		{"query with an ampersand", `<img src="https://e.test/b?a=1&amp;b=2">`, `<img src="https://e.test/b?a=1&amp;b=2"/>`},
		{"href keeps its suffix", `<a href="b.md?plain=1#L2">b</a>`, `<p><a href="/o/r/blob/main/docs/b.md?plain=1#L2">b</a></p>` + "\n"},
		{"mailto href", `<a href="mailto:a@b.test">b</a>`, `<p><a href="mailto:a@b.test">b</a></p>` + "\n"},
		{
			"every srcset candidate", `<img srcset="a.png, /b,c.png 1.5x ,https://e.test/d.png 640w">`,
			`<img srcset="/o/r/raw/main/docs/a.png, /o/r/raw/main/b,c.png 1.5x, https://e.test/d.png 640w"/>`,
		},
		{"srcset without spaces", `<img srcset="a.png 1x,b.png 2x">`, `<img srcset="/o/r/raw/main/docs/a.png 1x, /o/r/raw/main/docs/b.png 2x"/>`},
		{"srcset drops bad candidates", `<img srcset="javascript:x 1x, a.png 2x, b.png nope, data:image/png;base64,AA 3x">`, `<img srcset="/o/r/raw/main/docs/a.png 2x"/>`},
		{"fragment to a markdown heading", "<a href=\"#setup\">go</a>\n\n# Setup", "<p><a href=\"#user-content-setup\">go</a></p>\n<h1 id=\"user-content-setup\">Setup</h1>\n"},
		{"markdown inside a centred div", "<div align=center>\n\n**x**\n\n</div>\n\nafter", "<div align=\"center\">\n<p><strong>x</strong></p>\n</div>\n<p>after</p>\n"},

		{"event handlers", `<img src=a.png onerror=alert(1) OnLoad=alert(1)>`, `<img src="/o/r/raw/main/docs/a.png"/>`},
		{"slash-separated handler", `<div><img/src="a.png"/onerror=alert(1)></div>`, `<div><img src="/o/r/raw/main/docs/a.png"/></div>`},
		{
			"style, class, id, name and script attributes",
			`<p style="position:fixed" class="hidden" id="main-content" name="x" hx-get="/x" x-data="{}" data-avatar>t</p>`, `<p>t</p>`,
		},
		{"javascript href", `<a href="javascript:alert(1)">x</a>`, "<p><a>x</a></p>\n"},
		{"mixed-case javascript href", `<a href=" JaVaScRiPt:alert(1)">x</a>`, "<p><a>x</a></p>\n"},
		{"entity-encoded javascript href", `<a href="&#106;avascript&colon;alert(1)">x</a>`, "<p><a>x</a></p>\n"},
		{"tab inside the scheme", `<a href="java&#9;script:alert(1)">x</a>`, "<p><a>x</a></p>\n"},
		{"newline inside the scheme", `<a href="java&#10;script:alert(1)">x</a>`, "<p><a>x</a></p>\n"},
		{"control character before the scheme", `<a href="&#1;javascript:alert(1)">x</a>`, "<p><a>x</a></p>\n"},
		{"vbscript href", `<a href="vbscript:x">x</a>`, "<p><a>x</a></p>\n"},
		{"data URLs", `<a href="data:text/html,x"><img src="data:image/svg+xml,x"></a>`, "<p><a><img/></a></p>\n"},
		{"quote in a value", `<img alt='"><script>alert(1)</script>'>`, `<img alt="&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;"/>`},

		{"script block", "<script>alert(1)</script>", ""},
		{"script inside an allowed block", "<div>a<script>alert(1)</script>b<style>*{}</style>c</div>", "<div>abc</div>"},
		{"noscript mutation", `<div><noscript><p title="</noscript><img src=x onerror=alert(1)>"></div>`, `<div><img src="/o/r/raw/main/docs/x"/>&#34;&gt;</div>`},
		{"unlisted tags keep their text", "<table><tr><td>a &lt;b&gt;</td></tr></table>", "a &lt;b&gt;"},
		{"form controls", `<form action=/x><input name=q><button>go</button></form>`, "go"},
		{"svg and iframe", `<svg onload=alert(1)></svg><iframe src=/x>y</iframe>`, "<p>y</p>\n"},
		{"comment", "<!-- secret -->", ""},

		{"stray end tags", "</div></div></p></section>\n\nafter", "<p></p>\n<p>after</p>\n"},
		{"unclosed tags", "<div><div align=center><a href=b.md>\n\nafter", "<div><div align=\"center\"><a href=\"/o/r/blob/main/docs/b.md\">\n<p>after</p>\n</a></div></div>"},
		{"unclosed tag in a quote", "> <div>\n\nafter", "<blockquote>\n<div>\n</div></blockquote>\n<p>after</p>\n"},
		{"tag cut off by the end of its block", "<div title=\"\n\nafter", "<p>after</p>\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := renderRepoFile(tc.src); strings.TrimSpace(got) != strings.TrimSpace(tc.want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestRenderRepoFile_HTMLKeepsWhatTheRendererEmits(t *testing.T) {
	md := "# Title\n\n- [x] done\n- [ ] todo\n\n```go\nfunc main() {}\n```\n\n```mermaid\ngraph TD; A-->B\n```\n\n| a | b |\n| :-: | - |\n| 1 | 2 |\n"
	want := strings.TrimSuffix(reparse(t, renderRepoFile(md)), "</body></html>")
	for _, s := range []string{`class="hl"`, `class="mermaid"`, `type="checkbox"`, `id="user-content-title"`} {
		if !strings.Contains(want, s) {
			t.Fatalf("fixture is missing %s: %s", s, want)
		}
	}
	if got := reparse(t, renderRepoFile(md+"\n<br>\n")); !strings.HasPrefix(got, want) {
		t.Errorf("got:\n%s\nwant prefix:\n%s", got, want)
	}
}

func reparse(t *testing.T, s string) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := html.Render(&out, doc); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestRenderRepoFile_DropsHTMLNestedTooDeep(t *testing.T) {
	got := renderRepoFile(strings.Repeat("<div>", 600) + "\n\nafter")
	if want := "<!-- raw HTML omitted -->\n<p>after</p>\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
