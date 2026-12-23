package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestStackLinks_SwitchInPlaceAndStillWorkWithoutScripts(t *testing.T) {
	c := &StackChain{RepoPath: "/o/r", Base: "main", Current: 2, Tab: "/files", Members: []StackChainMember{{Number: 1}, {Number: 2}, {Number: 3}}}
	box := MergeStack{RepoPath: "/o/r", Rows: []MergeStackRow{{Number: 1}, {Number: 2}}, Above: []int{3}}
	for name, tc := range map[string]struct {
		render func(*bytes.Buffer) error
		path   string
	}{
		"card":      {func(b *bytes.Buffer) error { return StackSection(c).Render(context.Background(), b) }, "/files"},
		"menu":      {func(b *bytes.Buffer) error { return stackMenu(c).Render(context.Background(), b) }, "/files"},
		"merge box": {func(b *bytes.Buffer) error { return mergeStackSection(box).Render(context.Background(), b) }, ""},
	} {
		var buf bytes.Buffer
		if err := tc.render(&buf); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		for _, n := range []string{"1", "3"} {
			for _, attr := range []string{"href", "hx-get"} {
				if want := ` ` + attr + `="/o/r/pulls/` + n + tc.path + `"`; !strings.Contains(out, want) {
					t.Errorf("%s lacks %s", name, want)
				}
			}
		}
		if strings.Count(out, `hx-select="#main-content"`) != 2 || strings.Count(out, `hx-push-url="true"`) != 2 {
			t.Errorf("%s: want two links that swap the page: %s", name, out)
		}
	}
}
