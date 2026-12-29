package symbols

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the .want files")

func describe(a *analysis) string {
	var b strings.Builder
	line := 0
	for _, n := range a.names {
		if n.Line != line {
			line = n.Line
			fmt.Fprintf(&b, "\n%d:", line)
		}
		b.WriteString(" ")
		if n.owner != nil {
			b.WriteString("~")
		}
		b.WriteString(n.text)
		if n.kind != "" {
			fmt.Fprintf(&b, "[%s]", n.kind)
		}
	}
	return strings.TrimPrefix(b.String(), "\n") + "\n"
}

func TestLanguages(t *testing.T) {
	files, err := filepath.Glob("testdata/*ample.*")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, ".want") || strings.HasSuffix(file, ".outline") {
			continue
		}
		name := strings.TrimSuffix(file, ".txt")
		seen[Language(name)] = true
		t.Run(filepath.Base(file), func(t *testing.T) {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			a, err := analyse(context.Background(), name, src)
			if err != nil {
				t.Fatal(err)
			}
			got := describe(a)
			if *update {
				if err := os.WriteFile(file+".want", []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(file + ".want")
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			lines := strings.Split(string(src), "\n")
			for _, n := range a.names {
				if at := lines[n.Line-1][n.Col:]; !strings.HasPrefix(at, n.text) {
					t.Errorf("%s is not at %d:%d", n.text, n.Line, n.Col)
				}
			}
		})
	}
	for language := range grammars {
		if !seen[language] {
			t.Errorf("no sample for %s", language)
		}
	}
}

func places(f File) string {
	var out []string
	for _, d := range f.Definitions {
		out = append(out, fmt.Sprintf("%s@%d:%d", d.Kind, d.Line, d.Col))
	}
	for _, r := range f.References {
		out = append(out, fmt.Sprintf("%d:%d", r.Line, r.Col))
	}
	return strings.Join(out, " ")
}

func TestAt(t *testing.T) {
	const src = `package p

func outer(id int) {
	x := id
	func() {
		x := "é😀" + id
		use(x)
	}()
	use(x)
	if err := use(id); err != nil {
	}
}

type T struct{ id int } // id
`
	for _, tc := range []struct {
		name      string
		line, col int
		want      string
		local     bool
		places    string
	}{
		{"parameter from inside a closure", 6, 16, "id", true, "parameter@3:11 4:6 6:18 10:15"},
		{"outer variable leaves out the one that hides it", 9, 5, "x", true, "variable@4:1 9:5"},
		{"inner variable", 7, 6, "x", true, "variable@6:2 7:6"},
		{"field with a local's name", 14, 15, "id", false, "field@14:15"},
		{"called name", 9, 1, "use", false, "7:2 9:1 10:11"},
		{"end of a name is outside it", 9, 4, "", false, ""},
		{"comment", 14, 27, "", false, ""},
		{"past the end of a line", 4, 90, "", false, ""},
		{"past the end of the file", 400, 0, "", false, ""},
		{"line zero", 0, 0, "", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok, err := At(context.Background(), "p.go", []byte(src), tc.line, tc.col)
			if err != nil {
				t.Fatal(err)
			}
			if ok != (tc.want != "") || got.Name != tc.want {
				t.Fatalf("got %q, %v", got.Name, ok)
			}
			if got.Local != tc.local {
				t.Errorf("local: got %v", got.Local)
			}
			if p := places(got.Places); p != tc.places {
				t.Errorf("places: got %q, want %q", p, tc.places)
			}
		})
	}
}

func TestNamedPrefersWhatOthersSee(t *testing.T) {
	src := []byte("package p\n\nfunc a(Save int) { _ = Save }\n\nfunc b() { x.Save() }\n")
	got, ok, err := Named(context.Background(), "p.go", src, "Save")
	if err != nil || !ok || got.Local || got.Line != 5 {
		t.Fatalf("got %+v, %v, %v", got, ok, err)
	}
	got, ok, err = Named(context.Background(), "p.go", src, "x")
	if err != nil || !ok || got.Local {
		t.Fatalf("got %+v, %v, %v", got, ok, err)
	}
	if _, ok, _ = Named(context.Background(), "p.go", src, "save"); ok {
		t.Error("matched another case")
	}
}

func TestSkipped(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		src        []byte
		want       error
	}{
		{"other language", "a.sql", []byte("select 1"), ErrUnsupported},
		{"too large", "a.go", make([]byte, MaxBytes+1), ErrTooLarge},
		{"binary", "a.go", []byte("package\x00a"), ErrBinary},
	} {
		if _, err := Parse(context.Background(), tc.path, tc.src); !errors.Is(err, tc.want) || !Skipped(err) {
			t.Errorf("%s: got %v", tc.name, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Parse(ctx, "a.go", []byte("package a")); err == nil || Skipped(err) {
		t.Errorf("a cancelled parse says nothing about the file: got %v", err)
	}
}

func TestSyntaxErrorsStillGiveNames(t *testing.T) {
	f, err := Parse(context.Background(), "a.go", []byte("package a\n\nfunc Good() {}\n\nfunc Bad( {\n\nfunc After() {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Definitions {
		if d.Name == "Good" {
			return
		}
	}
	t.Errorf("got %+v", f.Definitions)
}

func TestHostileInput(t *testing.T) {
	if testing.Short() || raceSlowdown > 1 {
		t.Skip("slow")
	}
	fill := func(s string) []byte { return []byte(strings.Repeat(s, MaxBytes/len(s))) }
	inputs := map[string][]byte{
		"parens":    fill("("),
		"braces":    fill("{"),
		"brackets":  fill("[a,"),
		"quotes":    fill("\"'`"),
		"operators": fill("a+-*"),
		"generics":  fill("a<b,"),
		"functions": fill("func f(a){function g(b){def h(c):{"),
		"names":     fill("a b\n"),
		"lambdas":   fill("x=>{x;"),
		"dots":      fill("a.b"),
		"invalid":   fill("\xff\xfe("),
		"list":      []byte("enum E {" + strings.Repeat("A,", MaxBytes/2-10) + "}"),
		"variables": []byte("int " + strings.Repeat("a,", MaxBytes/2-10) + "a;"),
		"nested":    []byte(strings.Repeat("class A{void f(){", MaxBytes/17)),
	}
	const limit = 10 * time.Second
	for language := range grammars {
		ext := ""
		for e, l := range extensions {
			if l == language {
				ext = e
			}
		}
		for name, src := range inputs {
			start := time.Now()
			_, err := OutlineOf(context.Background(), "a"+ext, src)
			if took := time.Since(start); took > limit {
				t.Errorf("%s in %s took %v", name, language, took)
			} else if took > 1200*time.Millisecond {
				t.Logf("%s in %s took %v", name, language, took)
			}
			if err != nil && !Skipped(err) {
				t.Errorf("%s in %s: %v", name, language, err)
			}
		}
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("heap from the system: %d MB", m.HeapSys>>20)
	if m.HeapSys > 2<<30 {
		t.Errorf("heap grew to %d MB", m.HeapSys>>20)
	}
}

func TestPack(t *testing.T) {
	src, err := os.ReadFile("testdata/sample.go")
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(context.Background(), "sample.go", src)
	if err != nil {
		t.Fatal(err)
	}
	p := Pack(1, "go", f)
	names := map[string]*File{}
	of := func(name string) *File {
		if names[name] == nil {
			names[name] = &File{}
		}
		return names[name]
	}
	for _, d := range f.Definitions {
		of(d.Name).Definitions = append(of(d.Name).Definitions, d)
	}
	for _, r := range f.References {
		of(r.Name).References = append(of(r.Name).References, r)
	}
	for name, want := range names {
		got, err := p.Find(name, 1000)
		if err != nil {
			t.Fatal(err)
		}
		if places(got) != places(*want) {
			t.Errorf("%s: got %s, want %s", name, places(got), places(*want))
		}
		if slices.Contains(p.Defines, Key(1, "go", name)) != (len(want.Definitions) > 0) || slices.Contains(p.Uses, Key(1, "go", name)) != (len(want.References) > 0) {
			t.Errorf("%s: keys don't match", name)
		}
	}
	if got, err := p.Find("Absent", 1000); err != nil || places(got) != "" {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := (&Packed{Data: p.Data[:len(p.Data)/2]}).Find("Total", 1000); err == nil {
		t.Error("read half a row without an error")
	}
	if Key(1, "go", "Total") == Key(1, "java", "Total") {
		t.Error("families share a key")
	}
	if Key(1, "go", "Total") == Key(2, "go", "Total") {
		t.Error("repositories share a key")
	}
}

func TestMetered(t *testing.T) {
	var spent []time.Duration
	ctx := Metered(context.Background(), func(d time.Duration) { spent = append(spent, d) })
	parse := func(size int) (took time.Duration) {
		t.Helper()
		start := time.Now()
		if _, err := Parse(ctx, "a.go", []byte("package a\n//"+strings.Repeat("x", size))); err != nil {
			t.Fatal(err)
		}
		return time.Since(start)
	}
	if err := slots.Acquire(ctx, MaxParses); err != nil {
		t.Fatal(err)
	}
	const wait = 100 * time.Millisecond
	start := time.Now()
	time.AfterFunc(wait, func() { slots.Release(MaxParses) })
	parse(10)
	took := time.Since(start)
	if len(spent) != 1 || spent[0] <= 0 || spent[0] > took-wait {
		t.Errorf("spent %v of %v, most of it waiting", spent, took)
	}
	took = parse(aloneBytes)
	if len(spent) != 2 || spent[1] <= 0 || spent[1] > MaxParses*took {
		t.Errorf("a file parsed alone spent %v in %v", spent, took)
	}
	if _, err := Parse(ctx, "a.txt", nil); err == nil || len(spent) != 2 {
		t.Errorf("a file that isn't parsed: %v, %v", err, spent)
	}
}
