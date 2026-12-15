package view

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseANSI(t *testing.T) {
	cases := []struct {
		name, in string
		want     []LogSpan
	}{
		{"plain", "ok  pkg", []LogSpan{{Text: "ok  pkg"}}},
		{"colour then reset", "\x1b[32mok\x1b[0m  pkg", []LogSpan{{Text: "ok", Class: "text-success"}, {Text: "  pkg"}}},
		{"bold red", "\x1b[1;31mFAIL\x1b[m", []LogSpan{{Text: "FAIL", Class: "text-destructive font-medium"}}},
		{"cursor codes dropped", "a\x1b[2Kb\x1b[1Ac", []LogSpan{{Text: "a"}, {Text: "b"}, {Text: "c"}}},
		{"underline dim italic", "\x1b[2;3;4mx\x1b[24my\x1b[22;23mz", []LogSpan{{Text: "x", Class: "opacity-70 italic underline"}, {Text: "y", Class: "opacity-70 italic"}, {Text: "z"}}},
		{"background", "\x1b[41;37mE\x1b[49mF", []LogSpan{{Text: "E", Class: "text-foreground bg-destructive/20"}, {Text: "F", Class: "text-foreground"}}},
		{"bright background", "\x1b[102mG", []LogSpan{{Text: "G", Class: "bg-success/20"}}},
		{"256 standard", "\x1b[38;5;1mR", []LogSpan{{Text: "R", Class: "text-destructive"}}},
		{"256 bright", "\x1b[38;5;10mG", []LogSpan{{Text: "G", Class: "text-success"}}},
		{"256 cube green", "\x1b[38;5;46mG", []LogSpan{{Text: "G", Class: "text-success"}}},
		{"256 grey", "\x1b[38;5;245mG", []LogSpan{{Text: "G", Class: "text-muted-foreground"}}},
		{"256 background", "\x1b[48;5;196mR", []LogSpan{{Text: "R", Class: "bg-destructive/20"}}},
		{"24-bit", "\x1b[38;2;250;20;10mR\x1b[38;2;10;240;20mG", []LogSpan{{Text: "R", Class: "text-destructive"}, {Text: "G", Class: "text-success"}}},
		{"truncated extended colour", "\x1b[38;5mx", []LogSpan{{Text: "x"}}},
		{"carriage return keeps last state", "10%\r50%\r100%\r", []LogSpan{{Text: "100%"}}},
		{"carriage return with colour", "a\r\x1b[32mdone\x1b[0m", []LogSpan{{Text: "done", Class: "text-success"}}},
		{"stray escape removed", "a\x1bb", []LogSpan{{Text: "ab"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ParseANSI(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("ParseANSI(%q) = %#v, want %#v", c.in, got, c.want)
			}
		})
	}
}

func TestANSIClassesAreInTemplates(t *testing.T) {
	var src strings.Builder
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".templ") {
			return err
		}
		b, err := os.ReadFile(path)
		src.Write(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ANSIClasses() {
		if !strings.Contains(src.String(), c) {
			t.Errorf("class %q can be emitted by ParseANSI but appears in no .templ file, so Tailwind will not generate it", c)
		}
	}
}
