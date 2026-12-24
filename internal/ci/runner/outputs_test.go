package runner

import (
	"io"
	"maps"
	"strings"
	"testing"
)

func TestCappedBuffer_StopsACopy(t *testing.T) {
	b := &cappedBuffer{max: 1 << 16}
	if _, err := io.Copy(b, io.LimitReader(neverEnding{}, 1<<20)); err != errOutputTooLarge || !b.over || b.buf.Len() > b.max {
		t.Errorf("err %v, over %v, %d bytes kept", err, b.over, b.buf.Len())
	}
}

type neverEnding struct{}

func (neverEnding) Read(p []byte) (int, error) { return len(p), nil }

func TestParseOutputs(t *testing.T) {
	for name, tt := range map[string]struct {
		file string
		want map[string]string
	}{
		"empty":                   {"", map[string]string{}},
		"lines":                   {"a=1\n\nb-c_d=x y\n", map[string]string{"a": "1", "b-c_d": "x y"}},
		"no final newline":        {"a=1", map[string]string{"a": "1"}},
		"empty value":             {"a=\n", map[string]string{"a": ""}},
		"value with = and <<":     {"a=b=c<<d\n", map[string]string{"a": "b=c<<d"}},
		"last value wins":         {"a=1\na=2\n", map[string]string{"a": "2"}},
		"block":                   {"a<<EOF\none\n\ntwo=2\nEOF\nb=3\n", map[string]string{"a": "one\n\ntwo=2", "b": "3"}},
		"empty block":             {"a<<EOF\nEOF\n", map[string]string{"a": ""}},
		"delimiter with =":        {"a<<x=y\n1\nx=y\n", map[string]string{"a": "1"}},
		"indented delimiter":      {"a<<EOF\n EOF\nEOF\n", map[string]string{"a": " EOF"}},
		"CRLF":                    {"a=1\r\nb<<EOF\r\none\r\ntwo\r\nEOF\r\n", map[string]string{"a": "1", "b": "one\r\ntwo"}},
		"as large as is accepted": {"a=" + strings.Repeat("x", maxOutputBytes-2), map[string]string{"a": strings.Repeat("x", maxOutputBytes-2)}},
	} {
		got, err := parseOutputs(tt.file)
		if err != nil || !maps.Equal(got, tt.want) {
			t.Errorf("%s: got %.80q, %v", name, got, err)
		}
	}
}

func TestParseOutputs_Malformed(t *testing.T) {
	for name, tt := range map[string]struct{ file, want string }{
		"no separator":        {"a=1\nhunter2\n", "line 2"},
		"no name":             {"=hunter2\n", "line 1"},
		"space in name":       {"a b=hunter2\n", "line 1"},
		"digit first":         {"1a=hunter2\n", "line 1"},
		"block without name":  {"<<EOF\nhunter2\nEOF\n", "line 1"},
		"empty delimiter":     {"a<<\nhunter2\n\n", "delimiter is empty"},
		"unclosed block":      {"b=1\na<<EOF\nhunter2\n", "line 2: the closing delimiter is missing"},
		"NUL":                 {"a=hunter2\x00\n", "NUL"},
		"one byte over 1 MiB": {"a=" + strings.Repeat("x", maxOutputBytes-1), "1 MiB"},
	} {
		got, err := parseOutputs(tt.file)
		if err == nil || got != nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %.80q, %v", name, got, err)
			continue
		}
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: the error repeats the file: %v", name, err)
		}
	}
}
