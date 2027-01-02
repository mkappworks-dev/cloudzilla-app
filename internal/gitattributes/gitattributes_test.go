package gitattributes

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const plenty = 1 << 20

// The expected answers are those of git check-attr.
func TestOf(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	for name, c := range map[string]struct {
		files map[string]string
		path  string
		want  Attributes
	}{
		"no file":                       {nil, "a.go", Attributes{}},
		"star":                          {map[string]string{"": "*.pb.go linguist-generated"}, "api/v1/a.pb.go", Attributes{Generated: true}},
		"value true":                    {map[string]string{"": "*.pb.go linguist-generated=true"}, "a.pb.go", Attributes{Generated: true}},
		"value false":                   {map[string]string{"": "* linguist-generated\n*.go linguist-generated=false"}, "a.go", Attributes{}},
		"name at any depth":             {map[string]string{"": "go.sum linguist-generated"}, "x/go.sum", Attributes{Generated: true}},
		"leading slash":                 {map[string]string{"": "/go.sum linguist-generated"}, "x/go.sum", Attributes{}},
		"folder pattern":                {map[string]string{"": "dist/ linguist-generated"}, "dist/a.js", Attributes{}},
		"everything below":              {map[string]string{"": "dist/** linguist-generated"}, "dist/x/a.js", Attributes{Generated: true}},
		"one level":                     {map[string]string{"": "dist/* linguist-generated"}, "dist/x/a.js", Attributes{}},
		"folders between":               {map[string]string{"": "a/**/b.js linguist-generated"}, "a/c/d/b.js", Attributes{Generated: true}},
		"no folders between":            {map[string]string{"": "a/**/b.js linguist-generated"}, "a/b.js", Attributes{Generated: true}},
		"diff off":                      {map[string]string{"": "*.lock -diff"}, "x.lock", Attributes{DiffOff: true}},
		"diff driver":                   {map[string]string{"": "*.psd filter=lfs diff=lfs merge=lfs -text"}, "x.psd", Attributes{}},
		"binary macro":                  {map[string]string{"": "*.lock binary"}, "x.lock", Attributes{DiffOff: true}},
		"own macro":                     {map[string]string{"": "[attr]made linguist-generated -diff\n*.x made"}, "a.x", Attributes{Generated: true, DiffOff: true}},
		"macro in a folder":             {map[string]string{"a": "[attr]made linguist-generated\n*.x made"}, "a/a.x", Attributes{}},
		"macro used in a folder":        {map[string]string{"": "[attr]made linguist-generated", "a": "*.x made"}, "a/a.x", Attributes{Generated: true}},
		"later line":                    {map[string]string{"": "* -diff\n*.go diff"}, "a.go", Attributes{}},
		"taken back":                    {map[string]string{"": "*.go -diff\n*.go !diff"}, "a.go", Attributes{}},
		"deeper file":                   {map[string]string{"": "*.go linguist-language=Go", "a": "*.go linguist-language=Templ"}, "a/b/x.go", Attributes{Language: "Templ"}},
		"deeper file is about below":    {map[string]string{"a": "/b.go -diff"}, "b.go", Attributes{}},
		"sibling with the same start":   {map[string]string{"a": "* -diff"}, "ab/b.go", Attributes{}},
		"vendored":                      {map[string]string{"": "lib/** linguist-vendored"}, "lib/a.js", Attributes{Vendored: &yes}},
		"not vendored":                  {map[string]string{"": "vendor/** -linguist-vendored"}, "vendor/a.js", Attributes{Vendored: &no}},
		"an invalid line drops itself":  {map[string]string{"": "*.x a$b\n\"\"\n!x -diff\n*.js -diff"}, "a.js", Attributes{DiffOff: true}},
		"quoted":                        {map[string]string{"": `"a b\303\251.txt" -diff`}, "a bé.txt", Attributes{DiffOff: true}},
		"comment, indent and CRLF":      {map[string]string{"": "# *.js -diff\r\n  *.go -diff\r\n"}, "a.go", Attributes{DiffOff: true}},
		"byte order mark":               {map[string]string{"": "\xef\xbb\xbf*.go -diff"}, "a.go", Attributes{DiffOff: true}},
		"class":                         {map[string]string{"": "[a-c]x[!0-9].[[:alpha:]] -diff"}, "bxy.c", Attributes{DiffOff: true}},
		"long line":                     {map[string]string{"": "*.go -diff " + strings.Repeat("x ", 1024)}, "a.go", Attributes{}},
		"a language without its value":  {map[string]string{"": "*.go linguist-language"}, "a.go", Attributes{}},
		"escaped star isn't a wildcard": {map[string]string{"": `\*.go -diff`}, "a.go", Attributes{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := New(plenty)
			for _, dir := range []string{"", "a"} {
				s.Add(dir, c.files[dir])
			}
			got, ok := s.Of(c.path)
			if !ok || got.DiffOff != c.want.DiffOff || got.Generated != c.want.Generated || got.Language != c.want.Language {
				t.Errorf("got %+v, %v, want %+v", got, ok, c.want)
			}
			if (got.Vendored == nil) != (c.want.Vendored == nil) || got.Vendored != nil && *got.Vendored != *c.want.Vendored {
				t.Errorf("vendored: got %v, want %v", got.Vendored, c.want.Vendored)
			}
		})
	}
}

func TestOf_StopsAtItsLimits(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"rules":    strings.Repeat("*a*b -diff\n", 40_000),
		"stars":    strings.Repeat(strings.Repeat("*a", 900)+"b -diff\n", 250),
		"brackets": strings.Repeat(strings.Repeat("[", 1900)+" -diff\n", 250),
		"classes":  strings.Repeat(strings.Repeat("[[:", 600)+" -diff\n", 250),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := New(20_000_000)
			start := time.Now()
			s.Add("", src)
			for range 10_000 {
				if _, ok := s.Of(strings.Repeat("a", 200)); !ok {
					break
				}
			}
			if _, ok := s.Of("x"); ok {
				t.Error("the steps never ran out")
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("took %v", took)
			}
		})
	}
}

func TestOf_ChargesForLongPaths(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{"names": strings.Repeat("x -diff\n", 9_000), "folders": "x -diff"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := New(20_000_000)
			s.Add("", src)
			path := strings.Repeat("a/", 20_000) + strings.Repeat("b", 100_000)
			start := time.Now()
			for range 100_000 {
				if _, ok := s.Of(path); !ok {
					break
				}
			}
			if _, ok := s.Of("x"); ok {
				t.Error("the steps never ran out")
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("took %v", took)
			}
		})
	}
}

func TestAdd_KeepsALimitedNumberOfAssignments(t *testing.T) {
	t.Parallel()
	s := New(200_000_000)
	var macros, uses strings.Builder
	for i := range 600 {
		fmt.Fprintf(&macros, "[attr]m%d x\n", i)
		if i < 400 {
			fmt.Fprintf(&uses, " m%d", i)
		}
	}
	s.Add("", macros.String()+strings.Repeat("*"+uses.String()+"\n", 9_000))
	kept := 0
	for _, r := range s.files[""] {
		kept += len(r.assigns)
	}
	if kept == 0 || kept > maxAssigns {
		t.Errorf("kept %d assignments, want at most %d", kept, maxAssigns)
	}
}

func TestOf_AnswersNothingPastTheRuleLimit(t *testing.T) {
	t.Parallel()
	for rules, want := range map[int]bool{maxRules: true, maxRules + 1: false} {
		s := New(200_000_000)
		s.Add("", strings.Repeat("a -diff\n", rules))
		if _, ok := s.Of("b/a"); ok != want {
			t.Errorf("%d rules: answered %v, want %v", rules, ok, want)
		}
	}
}

func FuzzOf(f *testing.F) {
	f.Add("dist/ linguist-generated\n\"\"\n[attr]a a b\n[ -diff", "dist/a.js")
	f.Add("[attr]a b\n[attr]b a\n* a", "x")
	f.Fuzz(func(t *testing.T, src, path string) {
		s := New(plenty)
		s.Add("", src)
		s.Add("a", src)
		s.Of(path)
	})
}
