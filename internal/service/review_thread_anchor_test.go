package service

import "testing"

func TestReanchorLine(t *testing.T) {
	const base = "one\ntwo\nthree\nfour\n"
	tests := []struct {
		name          string
		line          int
		anchored, cur string
		want          int
		ok            bool
	}{
		{"identical text", 3, base, base, 3, true},
		{"insert above", 3, base, "new\nnew2\none\ntwo\nthree\nfour\n", 5, true},
		{"insert below", 2, base, "one\ntwo\nthree\nfour\nfive\n", 2, true},
		{"delete above", 3, base, "two\nthree\nfour\n", 2, true},
		{"delete below", 2, base, "one\ntwo\n", 2, true},
		{"edit the line", 2, base, "one\nTWO\nthree\nfour\n", 0, false},
		{"edit another line", 3, base, "one\nTWO\nthree\nfour\n", 3, true},
		{"delete the line", 3, base, "one\ntwo\nfour\n", 0, false},
		{"file emptied", 1, base, "", 0, false},
		{"line past the end", 9, base, base, 0, false},
		{"line zero", 0, base, base, 0, false},
		{"final newline added", 2, "a\nb", "a\nb\n", 2, true},
		{"insert above a later line", 4, base, "one\ntwo\nx\nthree\nfour\n", 5, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ReanchorLines(tt.line, tt.line, tt.anchored, tt.cur)
			if got != tt.want || ok != tt.ok {
				t.Errorf("ReanchorLines(%d) = %d, %v; want %d, %v", tt.line, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestReanchorLines_ARangeMovesWholeOrNotAtAll(t *testing.T) {
	const anchored = "a\nb\nc\nd\ne\n"
	for name, tt := range map[string]struct {
		cur  string
		want int
		ok   bool
	}{
		"unchanged":             {anchored, 4, true},
		"lines added above":     {"x\ny\na\nb\nc\nd\ne\n", 6, true},
		"first line changed":    {"a\nB\nc\nd\ne\n", 0, false},
		"middle line changed":   {"a\nb\nC\nd\ne\n", 0, false},
		"last line removed":     {"a\nb\nc\ne\n", 0, false},
		"line added in between": {"a\nb\nx\nc\nd\ne\n", 0, false},
	} {
		if got, ok := ReanchorLines(2, 4, anchored, tt.cur); got != tt.want || ok != tt.ok {
			t.Errorf("%s: ReanchorLines(2, 4) = %d, %v; want %d, %v", name, got, ok, tt.want, tt.ok)
		}
	}
}
