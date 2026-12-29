package symbols

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func describeOutline(o *Outline) string {
	var b strings.Builder
	for _, e := range o.Entries {
		b.WriteString(strings.Repeat("  ", e.Depth) + e.Name)
		if e.Kind != "" {
			fmt.Fprintf(&b, " [%s] %d", e.Kind, e.Line)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestOutlineOfLanguages(t *testing.T) {
	files, err := filepath.Glob("testdata/*ample.*.want")
	if err != nil || len(files) < len(grammars) {
		t.Fatalf("%d samples, %v", len(files), err)
	}
	for _, file := range files {
		file = strings.TrimSuffix(file, ".want")
		t.Run(filepath.Base(file), func(t *testing.T) {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			o, err := OutlineOf(context.Background(), strings.TrimSuffix(file, ".txt"), src)
			if err != nil {
				t.Fatal(err)
			}
			got := describeOutline(o)
			if *update {
				if err := os.WriteFile(file+".outline", []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(file + ".outline")
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

func TestOutline(t *testing.T) {
	for _, tc := range []struct{ name, path, src, want string }{
		{"script in an unnamed function", "a.js", `(function () {
	const limit = 3;
	function open() { function inner() {} }
	const close = () => { let x = 1; };
	class Box { shut() {} }
})();`, `
open [function] 3
  inner [function] 3
close [function] 4
Box [class] 5
  shut [method] 5`},
		{"functions inside a named variable", "a.js", "const box = (() => { function open() {} return { open }; })();\nfunction next() {}", `
box [variable] 1
  open [function] 1
next [function] 2`},
		{"loop variable doesn't hold the loop", "a.py", "for x in y:\n    def f(): pass\n", `
x [variable] 1
f [function] 2`},
		{"class in a variable", "a.php", "<?php\n$a = new class { function m() {} };\nfunction g() {}", `
$a [variable] 2
  m [method] 2
g [function] 3`},
		{"methods apart from their type", "a.go", `package a

type A struct{}

func (a A) One() {}
func (a *A) Two() {}
func between() {}
func (a *A) Three() {}

type B[T any] struct{}

func (b *B[T]) Four() {}
func (A) Five() {}`, `
A [struct] 3
  One [method] 5
  Two [method] 6
between [function] 7
A
  Three [method] 8
B [struct] 10
  Four [method] 12
A
  Five [method] 13`},
		{"impl blocks in a module", "a.rs", "mod m {\n struct A;\n impl A { fn one() {} }\n impl Clone for A { fn clone(&self) {} }\n impl Clone for &'a x::B<u8> { fn clone(&self) {} }\n}", `
m [module] 1
  A [struct] 2
    one [method] 3
    clone [method] 4
  B
    clone [method] 5`},
		{"qualified names", "a.cpp", "void ns::A<int>::one() {}\nint ns::A<int>::two() { return 1; }\nvoid three() {}", `
A
  one [method] 1
  two [method] 2
three [function] 3`},
		{"typedef of a named struct", "a.c", "typedef struct Node { int a; } Node;\ntypedef struct Node Other;", `
Node [struct] 1
Other [type] 2`},
		{"members of a list are side by side", "a.ts", "enum E { A, B, C = 1, D }\nconst { x, y } = z;", `
E [enum] 1
  A [constant] 1
  B [constant] 1
  C [constant] 1
  D [constant] 1
x [variable] 2
y [variable] 2`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, err := OutlineOf(context.Background(), tc.path, []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			if got := "\n" + strings.TrimSuffix(describeOutline(o), "\n"); got != tc.want {
				t.Errorf("got:%s\nwant:%s", got, tc.want)
			}
			if o.Cut || o.Partly {
				t.Errorf("cut %v, partly %v", o.Cut, o.Partly)
			}
		})
	}
}

func TestOutlineSaysWhatIsMissing(t *testing.T) {
	functions := func(n int) []byte { return []byte("package a\n" + strings.Repeat("func f() {}\n", n)) }
	for _, tc := range []struct {
		src         []byte
		entries     int
		cut, partly bool
	}{
		{functions(OutlineMax), OutlineMax, false, false},
		{functions(OutlineMax + 1), OutlineMax, true, false},
		{[]byte("package a\n\nfunc Good() {}\n\nfunc Bad( {\n"), 1, false, true},
	} {
		o, err := OutlineOf(context.Background(), "a.go", tc.src)
		if err != nil {
			t.Fatal(err)
		}
		if len(o.Entries) < tc.entries || o.Cut != tc.cut || o.Partly != tc.partly {
			t.Errorf("got %d entries, cut %v, partly %v; want %+v", len(o.Entries), o.Cut, o.Partly, tc.entries)
		}
	}
}
