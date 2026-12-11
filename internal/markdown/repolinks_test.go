package markdown_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
)

func TestRenderRepoFile_ResolvesFromTheFilesFolder(t *testing.T) {
	links := markdown.RepoLinks{Blob: "/o/r/blob/main", Raw: "/o/r/raw/main", Dir: "/docs/guide"}
	out := markdown.RenderRepoFile(context.Background(), "[a](setup.md) [b](../api.md#x) [c](/README.md) [d](../../../../x.md) ![i](img/a.png) [e](https://e.test/)", links)
	for _, want := range []string{
		`href="/o/r/blob/main/docs/guide/setup.md"`,
		`href="/o/r/blob/main/docs/api.md#x"`,
		`href="/o/r/blob/main/README.md"`,
		`href="/o/r/blob/main/x.md"`,
		`src="/o/r/raw/main/docs/guide/img/a.png"`,
		`href="https://e.test/"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %s in %s", want, out)
		}
	}
}
