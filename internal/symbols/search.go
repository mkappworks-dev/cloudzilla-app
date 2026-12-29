package symbols

import (
	"bytes"
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	SearchMinRunes = 2
	SearchMaxBytes = maxNameBytes

	namesMax     = 256 << 10
	kindByte     = 0x10 // below every character of a name, so typed text can't match it
	searchKeep   = 1024
	searchHolds  = 4 * searchKeep
	nameEnd      = '\n'
	nameRepeated = '\t'
)

func (k Kind) class() int {
	switch k {
	case Constant, Variable:
		return 1
	case Field, Declaration, "":
		return 2
	}
	return 0
}

func packNames(f *File) []byte {
	type defined struct {
		name  string
		kind  Kind
		count int
	}
	byName := map[string]*defined{}
	for _, d := range f.Definitions {
		if strings.ContainsFunc(d.Name, unicode.IsControl) {
			continue
		}
		n := byName[d.Name]
		if n == nil {
			n = &defined{name: d.Name, kind: d.Kind}
			byName[d.Name] = n
		}
		if n.count++; d.Kind.class() < n.kind.class() {
			n.kind = d.Kind
		}
	}
	all := make([]*defined, 0, len(byName))
	for _, n := range byName {
		all = append(all, n)
	}
	slices.SortFunc(all, func(a, b *defined) int {
		return cmp.Or(cmp.Compare(a.kind.class(), b.kind.class()), strings.Compare(a.name, b.name))
	})
	var out []byte
	for _, n := range all {
		start := len(out)
		out = append(out, byte(kindByte+max(slices.Index(kinds, n.kind), 0)))
		out = append(out, n.name...)
		if n.count > 1 {
			out = strconv.AppendInt(append(out, nameRepeated), int64(n.count), 10)
		}
		if out = append(out, nameEnd); len(out) > namesMax {
			return out[:start]
		}
	}
	return out
}

type rank int

const (
	wholeName rank = iota
	nameStart
	wordStart
	anyPart
	wordStarts
	noMatch
)

// Search collects the names that match a text. It keeps a few thousand at most, whatever it is given.
type Search struct {
	limit   int
	text    []byte
	letters []byte
	folded  []byte
	found   map[string]*Found
	strong  int
	worst   *Found
}

type Found struct {
	Name     string
	Kind     Kind
	File     string
	Count    int
	AtLeast  bool
	rank     rank
	distance int
}

type Span struct{ Start, End int }

func NewSearch(text string, limit int) (*Search, bool) {
	if len(text) > SearchMaxBytes || !utf8.ValidString(text) || utf8.RuneCountInString(text) < SearchMinRunes {
		return nil, false
	}
	for _, r := range text {
		if !unicode.In(r, unicode.L, unicode.M, unicode.N) && !strings.ContainsRune("_$@#?!", r) {
			return nil, false
		}
	}
	s := &Search{limit: limit, text: fold(nil, []byte(text)), found: map[string]*Found{}}
	for _, b := range s.text {
		if !joins(rune(b)) {
			s.letters = append(s.letters, b)
		}
	}
	return s, true
}

func joins(r rune) bool { return r == '_' || r == '$' || r == '@' || r == '#' }

// A letter whose lower case has another length stays as it is, so a place in the folded text is one in the original.
func fold(dst, src []byte) []byte {
	dst = append(dst[:0], src...)
	for i := 0; i < len(dst); {
		if c := dst[i]; c < utf8.RuneSelf {
			if 'A' <= c && c <= 'Z' {
				dst[i] = c + 'a' - 'A'
			}
			i++
			continue
		}
		r, n := utf8.DecodeRune(dst[i:])
		if low := unicode.ToLower(r); low != r && utf8.RuneLen(low) == n {
			utf8.EncodeRune(dst[i:], low)
		}
		i += n
	}
	return dst
}

func startsWord(name []byte, i int) bool {
	if i == 0 {
		return true
	}
	at, n := utf8.DecodeRune(name[i:])
	before, _ := utf8.DecodeLastRune(name[:i])
	switch {
	case !utf8.RuneStart(name[i]) || joins(at):
		return false
	case joins(before):
		return true
	case unicode.IsDigit(at):
		return !unicode.IsDigit(before)
	case !unicode.IsUpper(at):
		return false
	}
	after, _ := utf8.DecodeRune(name[i+n:])
	return !unicode.IsUpper(before) || unicode.IsLower(after)
}

func (s *Search) find(name, folded []byte) (rank, int) {
	first := bytes.Index(folded, s.text)
	switch {
	case first < 0:
		return noMatch, 0
	case first == 0 && len(folded) == len(s.text):
		return wholeName, 0
	case first == 0:
		return nameStart, 0
	}
	for at := first; ; {
		if startsWord(name, at) {
			return wordStart, at
		}
		next := bytes.Index(folded[at+1:], s.text)
		if next < 0 {
			return anyPart, first
		}
		at += 1 + next
	}
}

type wordStep struct{ from, at int }

// words marks each length of the text that the words so far can spell, so its cost has a limit whatever the name is.
func (s *Search) words(name, folded []byte, steps *[SearchMaxBytes + 1]wordStep) bool {
	left := s.letters
	for _, b := range folded {
		if len(left) > 0 && b == left[0] {
			left = left[1:]
		}
	}
	if len(left) > 0 || len(s.letters) == 0 {
		return false
	}
	var spelled [SearchMaxBytes + 1]bool
	spelled[0] = true
	longest := 0
	for start := 0; start < len(name); {
		end := start + 1
		for end < len(name) && !startsWord(name, end) {
			end++
		}
		for from := longest; from >= 0; from-- {
			if !spelled[from] {
				continue
			}
			for k := 0; start+k < end && from+k < len(s.letters) && folded[start+k] == s.letters[from+k]; k++ {
				if to := from + k + 1; !spelled[to] {
					spelled[to] = true
					longest = max(longest, to)
					if steps != nil {
						steps[to] = wordStep{from, start}
					}
				}
			}
		}
		if spelled[len(s.letters)] {
			return true
		}
		start = end
	}
	return false
}

// Add takes the names of one file's content, which the commit may hold several times.
func (s *Search) Add(names []byte, file string, distance, copies int) {
	s.folded = fold(s.folded, names)
	folded := s.folded
	for at := 0; at < len(names); {
		if s.strong > s.limit {
			hit := bytes.Index(folded[at:], s.text)
			if hit < 0 {
				return
			}
			at += hit
			at = bytes.LastIndexByte(names[:at], nameEnd) + 1
		}
		end := at + bytes.IndexByte(names[at:], nameEnd)
		if end < at {
			return
		}
		s.addLine(names[at:end], folded[at:end], file, distance, copies)
		at = end + 1
	}
}

func (s *Search) addLine(line, folded []byte, file string, distance, copies int) {
	if len(line) < 2 || int(line[0]) < kindByte || int(line[0]) >= kindByte+len(kinds) {
		return
	}
	kind, count := kinds[line[0]-kindByte], 1
	name, repeated, _ := bytes.Cut(line[1:], []byte{nameRepeated})
	folded = folded[1 : 1+len(name)]
	r, _ := s.find(name, folded)
	if r == noMatch {
		if s.strong > s.limit || !s.words(name, folded, nil) {
			return
		}
		r = wordStarts
	}
	if len(repeated) > 0 {
		count, _ = strconv.Atoi(string(repeated))
	}
	f := Found{Kind: kind, File: file, Count: count * copies, rank: r, distance: distance}
	if old := s.found[string(name)]; old != nil {
		f.Count += old.Count
		if f.Name, f.AtLeast = old.Name, old.AtLeast; !f.before(old) {
			f.Kind, f.File, f.distance = old.Kind, old.File, old.distance
		}
		*old = f
		return
	}
	f.Name = string(name)
	if f.AtLeast = s.worst != nil; f.AtLeast && !f.before(s.worst) {
		return
	}
	s.found[f.Name] = &f
	if r < wordStarts {
		s.strong++
	}
	if len(s.found) > searchHolds {
		all := s.sorted()
		for _, drop := range all[searchKeep:] {
			delete(s.found, drop.Name)
		}
		last := *all[searchKeep-1]
		s.worst, s.strong = &last, 0
		for _, kept := range s.found {
			if kept.rank < wordStarts {
				s.strong++
			}
		}
	}
}

func (f *Found) before(o *Found) bool { return f.compare(o) < 0 }

func (f *Found) compare(o *Found) int {
	return cmp.Or(cmp.Compare(f.rank, o.rank), cmp.Compare(f.Kind.class(), o.Kind.class()), cmp.Compare(f.distance, o.distance),
		cmp.Compare(len(f.Name), len(o.Name)), strings.Compare(f.Name, o.Name), strings.Compare(f.File, o.File))
}

func (s *Search) sorted() []*Found {
	all := make([]*Found, 0, len(s.found))
	for _, f := range s.found {
		all = append(all, f)
	}
	slices.SortFunc(all, (*Found).compare)
	return all
}

func (s *Search) Results() (names []Found, more bool) {
	all := s.sorted()
	for _, f := range all[:min(len(all), s.limit)] {
		names = append(names, *f)
	}
	return names, len(all) > s.limit || s.worst != nil
}

// Matched gives the parts of a found name that the text matched.
func (s *Search) Matched(name string) []Span {
	folded := fold(nil, []byte(name))
	if r, at := s.find([]byte(name), folded); r != noMatch {
		return []Span{{at, at + len(s.text)}}
	}
	var steps [SearchMaxBytes + 1]wordStep
	if !s.words([]byte(name), folded, &steps) {
		return nil
	}
	var out []Span
	for to := len(s.letters); to > 0; to = steps[to].from {
		out = append(out, Span{steps[to].at, steps[to].at + to - steps[to].from})
	}
	slices.Reverse(out)
	return out
}
