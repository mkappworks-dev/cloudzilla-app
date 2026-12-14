package model

import (
	"reflect"
	"testing"
)

func TestSnippetParts(t *testing.T) {
	r := CodeSearchResult{Snippet: "x := **p + " + SnippetMarkStart + "Router" + SnippetMarkEnd + "(a)"}
	want := []SnippetPart{{Text: "x := **p + "}, {Text: "Router", Match: true}, {Text: "(a)"}}
	if got := r.SnippetParts(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got := (CodeSearchResult{}).SnippetParts(); got != nil {
		t.Fatalf("empty snippet: got %+v", got)
	}
}

func TestSnippetLines_NumbersFromTheFirstLine(t *testing.T) {
	r := CodeSearchResult{Line: 12, Snippet: "a\nb " + SnippetMarkStart + "Router" + SnippetMarkEnd + "\nc"}
	lines := r.SnippetLines()

	if len(lines) != 3 || lines[0].Number != 12 || lines[2].Number != 14 {
		t.Fatalf("lines = %+v, want numbers 12..14", lines)
	}
	if got := lines[1].Parts; len(got) != 2 || got[1].Text != "Router" || !got[1].Match {
		t.Errorf("line 13 parts = %+v", got)
	}
}
