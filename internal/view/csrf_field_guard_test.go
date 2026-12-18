package view

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var postMethod = regexp.MustCompile(`(?i)\smethod="post"`)

// postFormsWithoutCSRFField returns the line of every method="post" form in src whose first child is not the CSRF field.
func postFormsWithoutCSRFField(src string) []int {
	var lines []int
	for i := 0; ; {
		start := strings.Index(src[i:], "<form")
		if start < 0 {
			return lines
		}
		start += i
		end := formTagEnd(src, start)
		i = end
		if !postMethod.MatchString(src[start:end]) {
			continue
		}
		body := strings.TrimSpace(src[end:])
		if !strings.HasPrefix(body, "@components.CSRFField()") && !strings.HasPrefix(body, "@CSRFField()") {
			lines = append(lines, strings.Count(src[:start], "\n")+1)
		}
	}
}

// formTagEnd returns the index just past the '>' closing the tag at start, skipping quoted and braced attribute values.
func formTagEnd(src string, start int) int {
	inQuote, depth := false, 0
	for j := start + 1; j < len(src); j++ {
		switch c := src[j]; {
		case c == '"':
			inQuote = !inQuote
		case inQuote:
		case c == '{':
			depth++
		case c == '}':
			depth--
		case c == '>' && depth == 0:
			return j + 1
		}
	}
	return len(src)
}

func TestPostFormsWithoutCSRFFieldFindsAPlantedForm(t *testing.T) {
	src := `templ A() {
	<form method="post" action="/x">
		@components.CSRFField()
	</form>
	<form
		hx-on::after:request={ templ.JSUnsafeFuncCall("a > b") }
		method="POST"
		class="space-y-4"
	>
		<input name="body"/>
	</form>
	<form method="get"><input name="q"/></form>
}`
	if got := postFormsWithoutCSRFField(src); len(got) != 1 || got[0] != 5 {
		t.Errorf("got lines %v, want [5]", got)
	}
}

// With JavaScript off only a server-rendered field carries the token, so every POST form needs one.
func TestEveryPostFormHasCSRFField(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".templ") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, line := range postFormsWithoutCSRFField(string(b)) {
			t.Errorf("%s:%d: a method=\"post\" form must start with @components.CSRFField()", path, line)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
