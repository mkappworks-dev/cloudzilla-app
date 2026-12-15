package service

import (
	"reflect"
	"strings"
	"testing"
)

func TestMerge3(t *testing.T) {
	t.Parallel()
	conflict := func(base, head, other string) Merge3Chunk {
		return Merge3Chunk{Conflict: true, Base: lines(base), Head: lines(head), Other: lines(other)}
	}
	stable := func(s string) Merge3Chunk { return Merge3Chunk{Lines: lines(s)} }
	tests := []struct {
		name            string
		base, head, oth string
		want            []Merge3Chunk
	}{
		{"edits in different regions merge", "a\nb\nc\nd\ne\n", "A\nb\nc\nd\ne\n", "a\nb\nc\nd\nE\n",
			[]Merge3Chunk{stable("A\nb\nc\nd\nE\n")}},
		{"overlapping edits conflict", "a\nb\nc\n", "a\nH\nc\n", "a\nO\nc\n",
			[]Merge3Chunk{stable("a\n"), conflict("b\n", "H\n", "O\n"), stable("c\n")}},
		{"identical edits merge", "a\nb\n", "a\nX\n", "a\nX\n", []Merge3Chunk{stable("a\nX\n")}},
		{"one side only", "a\nb\n", "a\nb\n", "a\nB\n", []Merge3Chunk{stable("a\nB\n")}},
		{"insert at start on both sides conflicts", "a\n", "h\na\n", "o\na\n",
			[]Merge3Chunk{conflict("", "h\n", "o\n"), stable("a\n")}},
		{"insert at end on one side, edit on the other", "a\nb\n", "a\nb\nz\n", "A\nb\n",
			[]Merge3Chunk{stable("A\nb\nz\n")}},
		{"delete versus edit conflicts", "a\nb\nc\n", "a\nc\n", "a\nB\nc\n",
			[]Merge3Chunk{stable("a\n"), conflict("b\n", "", "B\n"), stable("c\n")}},
		{"missing final newline differs", "a\nb", "a\nb\n", "a\nB", []Merge3Chunk{stable("a\n"), conflict("b", "b\n", "B")}},
		{"CRLF is preserved", "a\r\nb\r\n", "A\r\nb\r\n", "a\r\nb\r\n", []Merge3Chunk{stable("A\r\nb\r\n")}},
		{"empty base, both add the same", "", "x\n", "x\n", []Merge3Chunk{stable("x\n")}},
		{"empty base, both add different", "", "h\n", "o\n", []Merge3Chunk{conflict("", "h\n", "o\n")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Merge3(tt.base, tt.head, tt.oth)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Merge3 = %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestMerge3_LargeFileFallsBackWithoutHanging(t *testing.T) {
	t.Parallel()
	base := strings.Repeat("x\n", 6000)
	head := strings.Repeat("h\n", 6000)
	other := strings.Repeat("o\n", 6000)
	got := Merge3(base, head, other)
	if len(got) != 1 || !got[0].Conflict {
		t.Fatalf("want one conflict chunk, got %d chunks", len(got))
	}
}

func lines(s string) []string {
	if s == "" {
		return nil
	}
	out := strings.SplitAfter(s, "\n")
	if out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}
