package symbols

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func packed(names ...string) []byte {
	f := &File{}
	for _, n := range names {
		kind := Function
		if name, k, ok := strings.Cut(n, ":"); ok {
			n, kind = name, Kind(k)
		}
		f.Definitions = append(f.Definitions, Definition{Name: n, Kind: kind})
	}
	return packNames(f)
}

func searched(t *testing.T, text string, names ...string) string {
	t.Helper()
	s, ok := NewSearch(text, 20)
	if !ok {
		t.Fatalf("%q isn't searched", text)
	}
	s.Add(packed(names...), "a.go", 0, 1)
	found, _ := s.Results()
	var out []string
	for _, f := range found {
		out = append(out, f.Name)
	}
	return strings.Join(out, " ")
}

func TestSearchMatches(t *testing.T) {
	for _, c := range []struct{ text, name, marked string }{
		{"parseconf", "parseConfigFile", "[parseConf]igFile"},
		{"configfile", "parseConfigFile", "parse[ConfigFile]"},
		{"pCF", "parseConfigFile", "[p]arse[C]onfig[F]ile"},
		{"parFile", "parseConfigFile", "[par]seConfig[File]"},
		{"CF", "parseConfigFile", "parse[C]onfig[F]ile"},
		{"mu_lo", "mutex_lock", "[mu]tex_[lo]ck"},
		{"mulo", "mutex_lock", "[mu]tex_[lo]ck"},
		{"parse_conf", "parseConfig", "[parse][Conf]ig"},
		{"hs", "HTTPServer", "[H]TTP[S]erver"},
		{"re2", "ResNet2", "[Re]sNet[2]"},
		{"sp", "$scopeParent", "$[s]cope[P]arent"},
		{"@na", "@name", "[@na]me"},
		{"na", "a_named_banana", "a_[na]med_banana"},
		{"save!", "save!", "[save!]"},
		{"__", "__init__", "[__]init__"},
		{"grösse", "maxGRÖSSE", "max[GRÖSSE]"},
		{"дч", "ДатаЧисло", "[Д]ата[Ч]исло"},
		{"aab", "a_ab_aB", "[a]_[ab]_aB"},
		{"rse", "parseConfig", "pa[rse]Config"},
		{"FC", "parseConfigFile", ""},
		{"arCo", "parseConfig", ""},
		{"pX", "parseConfig", ""},
		{"_$", "a_b$c", ""},
	} {
		got := searched(t, c.text, c.name)
		if (got != "") != (c.marked != "") {
			t.Errorf("%q in %q: found %q", c.text, c.name, got)
			continue
		}
		s, _ := NewSearch(c.text, 1)
		var marked strings.Builder
		at := 0
		for _, m := range s.Matched(c.name) {
			fmt.Fprintf(&marked, "%s[%s]", c.name[at:m.Start], c.name[m.Start:m.End])
			at = m.End
		}
		if c.marked != "" {
			marked.WriteString(c.name[at:])
		}
		if marked.String() != c.marked {
			t.Errorf("%q in %q: marked %q, want %q", c.text, c.name, marked.String(), c.marked)
		}
	}
}

func TestSearchOrder(t *testing.T) {
	for _, c := range []struct{ text, names, want string }{
		{"set", "sEveral_Tests offset reset_set onSet setup set Set", "Set set setup onSet reset_set offset sEveral_Tests"},
		{"run", "runC:field runA:constant runAa:struct runB", "runB runAa runA runC"},
	} {
		if got := searched(t, c.text, strings.Fields(c.names)...); got != c.want {
			t.Errorf("%q: got %q, want %q", c.text, got, c.want)
		}
	}
	s, _ := NewSearch("load", 20)
	s.Add(packed("loadAll", "loadZebra"), "far.go", 2, 1)
	s.Add(packed("loadZebra:field"), "nearest.go", 0, 1)
	s.Add(packed("loadZebra", "loadZebra", "loadNear"), "near.go", 1, 2)
	found, more := s.Results()
	if got := fmt.Sprintf("%v %v", found, more); got != "[{loadNear function near.go 2 false 1 1} {loadZebra function near.go 6 false 1 1} {loadAll function far.go 1 false 1 2}] false" {
		t.Errorf("got %s", got)
	}
}

func TestSearchRefusesWhatIsNoName(t *testing.T) {
	for _, text := range []string{"", "a", "é", "a b", "%%", "a%", ".*", `a\`, "a-b", "ab\n", "a\x00b", "a\xff", strings.Repeat("a", 201)} {
		if _, ok := NewSearch(text, 20); ok {
			t.Errorf("%q is searched", text)
		}
	}
}

func TestSearchKeepsFewNames(t *testing.T) {
	s, _ := NewSearch("na", 20)
	for file := range 200 {
		var names []string
		for i := range 500 {
			names = append(names, fmt.Sprintf("oneName%d", file*500+i))
		}
		s.Add(packed(append(names, "na", "nab")...), "a.go", 2, 1)
		if len(s.found) > searchHolds {
			t.Fatalf("holds %d", len(s.found))
		}
	}
	found, more := s.Results()
	if len(found) != 20 || !more || found[0].Name != "na" || found[0].Count != 200 || found[0].AtLeast || found[2].Name != "oneName0" {
		t.Errorf("got %+v, %v", found, more)
	}
}

func TestSearchHostileNames(t *testing.T) {
	var names []string
	for i := range 1000 {
		names = append(names, strings.Repeat("a_", 95)+fmt.Sprint(i))
	}
	s, _ := NewSearch(strings.Repeat("a", 90)+"b", 20)
	start := time.Now()
	s.Add(packed(names...), "a.go", 0, 1)
	s.Add([]byte("\x10no end"), "a.go", 0, 1)
	s.Add([]byte("\n\x10\n\xffbad\n"), "a.go", 0, 1)
	if took := time.Since(start); took > time.Second*raceSlowdown {
		t.Errorf("took %v", took)
	}
	if got := packed("a\nb", "ok"); string(got) != "\x11ok\n" {
		t.Errorf("packed %q", got)
	}
	long := &File{}
	for i := range 3000 {
		long.Definitions = append(long.Definitions, Definition{Name: strings.Repeat("a", 190) + fmt.Sprint(i), Kind: Field})
	}
	long.Definitions = append(long.Definitions, Definition{Name: "zz", Kind: Function})
	if got := packNames(long); len(got) > namesMax || got[len(got)-1] != nameEnd || !strings.HasPrefix(string(got), "\x11zz\n") {
		t.Errorf("%d bytes of names", len(got))
	}
}
