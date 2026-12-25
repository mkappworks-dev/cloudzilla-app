package markdown

import (
	"strconv"
	"strings"
	"testing"
)

func TestRewrite(t *testing.T) {
	const own = "https://git.example.com/octo/rocket/issues/"
	r := Rewrites{
		Link: func(dest string) (string, string, bool) {
			n, ok := strings.CutPrefix(strings.Replace(dest, "http://forge:81/a_b/issues/", own, 1), own)
			return "/me/rocket/issues/" + n, "#" + n, ok
		},
		Bang: func(n int) (string, bool) { return "/me/rocket/pulls/" + strconv.Itoa(n), n < 100 },
		Image: func(dest string, _ bool) (string, bool) {
			name, ok := strings.CutPrefix(dest, "https://img.example.com/")
			return "/attachments/" + name, ok
		},
	}
	for in, want := range map[string]string{
		"":                                     "",
		"see !12":                              "see [!12](/me/rocket/pulls/12)",
		"!12":                                  "[!12](/me/rocket/pulls/12)",
		"(!12), !13.":                          "([!12](/me/rocket/pulls/12)), [!13](/me/rocket/pulls/13).",
		"| a |\n|---|\n| !12 |":                "| a |\n|---|\n| [!12](/me/rocket/pulls/12) |",
		"- one\n- **!12**":                     "- one\n- **[!12](/me/rocket/pulls/12)**",
		"> quoted\n> !12":                      "> quoted\n> [!12](/me/rocket/pulls/12)",
		"`!12`":                                "`!12`",
		"```\n!12 " + own + "3\n```":           "```\n!12 " + own + "3\n```",
		"    !12":                              "    !12",
		`\!12`:                                 `\!12`,
		"group/project!12 a!12 é!12":           "group/project!12 a!12 é!12",
		"!100 !12a ! 12 !":                     "!100 !12a ! 12 !",
		"![alt](x.png) [!12](y)":               "![alt](x.png) [!12](y)",
		"wow!!12":                              "wow!!12",
		"in http://forge:81/a_b/issues/3, yes": "in [#3](/me/rocket/issues/3), yes",
		own + "3":                              "[#3](/me/rocket/issues/3)",
		"<" + own + "3>":                       "[#3](/me/rocket/issues/3)",
		"[the bug](" + own + "3)":              "[the bug](/me/rocket/issues/3)",
		"[a][x] [b][x]\n\n[x]: " + own + "3":   "[a][x] [b][x]\n\n[x]: /me/rocket/issues/3",
		"https://git.example.com/other/repo/issues/3":                       "https://git.example.com/other/repo/issues/3",
		"#12 other/repo#5 %3 ~bug":                                          "#12 other/repo#5 %3 ~bug",
		"![a](https://img.example.com/1.png)":                               "![a](/attachments/1.png)",
		"[![a](https://img.example.com/1.png)](https://e.org)":              "[![a](/attachments/1.png)](https://e.org)",
		"![a](https://else.example.com/1.png)":                              "![a](https://else.example.com/1.png)",
		`<img width="3" alt="A [b]" src="https://img.example.com/1.png" />`: "![A b](/attachments/1.png)",
		"text <img src='https://img.example.com/1.png'> more":               "text ![](/attachments/1.png) more",
		"`<img src=\"https://img.example.com/1.png\">`":                     "`<img src=\"https://img.example.com/1.png\">`",
		"<p>\n<img src=\"https://img.example.com/1.png\">\n</p>":            "<p>\n\n\n![](/attachments/1.png)\n\n\n</p>",
	} {
		if got := Rewrite(in, r); got != want {
			t.Errorf("Rewrite(%q)\n got %q\nwant %q", in, got, want)
		}
	}
	if got := Rewrite("!12 "+own+"3", Rewrites{}); got != "!12 "+own+"3" {
		t.Errorf("without rewrites: %q", got)
	}
}

func TestRewrite_WikiLinks(t *testing.T) {
	r := Rewrites{Wiki: func(target string) (string, bool, bool) {
		if target == "a.png" {
			return "/attachments/a.png", true, true
		}
		return "/w/" + strings.ReplaceAll(target, " ", "-"), false, target != "Gone"
	}}
	for in, want := range map[string]string{
		"see [[Set up]].":         "see [Set up](/w/Set-up).",
		"[[the guide|Set up]]":    "[the guide](/w/Set-up)",
		"[[a.png|alt=A cat|x=1]]": "![A cat](/attachments/a.png)",
		"[[a.png]] [[Home]]":      "![](/attachments/a.png) [Home](/w/Home)",
		"[[Gone]] [[]] [[a":       "[[Gone]] [[]] [[a",
		`\[[Home]]`:               `\[[Home]]`,
		"`[[Home]]`":              "`[[Home]]`",
	} {
		if got := Rewrite(in, r); got != want {
			t.Errorf("Rewrite(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}
