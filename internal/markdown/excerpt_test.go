package markdown_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
)

func TestExcerpt(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"plain":             {"Check for stale pins.", "Check for stale pins."},
		"emphasis":          {"A **design _decision_**, ~~not~~ urgent", "A design decision, not urgent"},
		"code":              {"Run `make migrate` first", "Run make migrate first"},
		"links":             {"See [the roadmap](/x) and https://a.example/b", "See the roadmap and https://a.example/b"},
		"image":             {"![Board at 820](/i.png)", "Board at 820"},
		"heading and text":  {"## Steps\n\nOpen\nthe page", "Steps Open the page"},
		"task list":         {"Do:\n\n- [x] Backup restored\n- [ ] Migrations timed", "Do: Backup restored · Migrations timed"},
		"text after a list": {"- One\n- Two\n\nOwner: @sofia", "One · Two · Owner: @sofia"},
		"code block":        {"Log:\n\n```text\nrefs=1\nbatch=2\n```", "Log: refs=1 batch=2"},
		"table":             {"| Tags | Time |\n| --- | --- |\n| 10 | 4 s |", "Tags Time 10 4 s"},
		"entities":          {"a &amp; b \\*c\\* <3", "a & b *c* <3"},
		"references":        {"Start with #3, snake_case_name and 2 * 3", "Start with #3, snake_case_name and 2 * 3"},
		"only raw HTML":     {"<div></div>", ""},
		"empty":             {"", ""},
	} {
		if got := markdown.Excerpt(c.src); got != c.want {
			t.Errorf("%s: Excerpt(%q) = %q, want %q", name, c.src, got, c.want)
		}
	}
}
