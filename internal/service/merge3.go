package service

import "strings"

// Merge3Chunk is a run of the merged file: stable Lines both sides agree on (or only one changed), or a Conflict where
// both sides changed the same region of the merge base differently.
type Merge3Chunk struct {
	Lines    []string
	Conflict bool
	Base     []string
	Head     []string
	Other    []string
}

// maxLCSCells bounds the line diff's table so a huge file costs a bounded amount of memory; past it the differing
// middle is treated as wholly changed.
const maxLCSCells = 4_000_000

// Merge3 is a line-level three-way merge of head and other against their merge base. Lines keep their line endings, so
// CRLF and a missing final newline survive. Adjacent conflicts stay separate hunks.
func Merge3(base, head, other string) []Merge3Chunk {
	o, h, b := splitKeepNewlines(base), splitKeepNewlines(head), splitKeepNewlines(other)
	mh, mb := lineMatches(o, h), lineMatches(o, b)

	var out []Merge3Chunk
	var stable []string
	flush := func() {
		if len(stable) > 0 {
			out = append(out, Merge3Chunk{Lines: stable})
			stable = nil
		}
	}
	oi, hi, bi := 0, 0, 0 // next unconsumed line of each side
	emitGap := func(oEnd, hEnd, bEnd int) {
		og, hg, bg := o[oi:oEnd], h[hi:hEnd], b[bi:bEnd]
		switch {
		case equalLines(og, hg):
			stable = append(stable, bg...)
		case equalLines(og, bg), equalLines(hg, bg):
			stable = append(stable, hg...)
		default:
			flush()
			out = append(out, Merge3Chunk{Conflict: true, Base: nilIfEmpty(og), Head: nilIfEmpty(hg), Other: nilIfEmpty(bg)})
		}
	}
	for i := range o {
		if mh[i] < 0 || mb[i] < 0 {
			continue
		}
		emitGap(i, mh[i], mb[i])
		stable = append(stable, o[i])
		oi, hi, bi = i+1, mh[i]+1, mb[i]+1
	}
	emitGap(len(o), len(h), len(b))
	flush()
	return out
}

func splitKeepNewlines(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.SplitAfter(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

// lineMatches maps each line of a to the index of its match in b along one longest common subsequence, or -1.
func lineMatches(a, b []string) []int {
	m := make([]int, len(a))
	for i := range m {
		m[i] = -1
	}
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		m[pre] = pre
		pre++
	}
	sa, sb := len(a), len(b)
	for sa > pre && sb > pre && a[sa-1] == b[sb-1] {
		sa--
		sb--
		m[sa] = sb
	}
	ma, mb := a[pre:sa], b[pre:sb]
	if len(ma) == 0 || len(mb) == 0 || (len(ma)+1)*(len(mb)+1) > maxLCSCells {
		return m
	}
	w := len(mb) + 1
	t := make([]int32, (len(ma)+1)*w)
	for i := len(ma) - 1; i >= 0; i-- {
		for j := len(mb) - 1; j >= 0; j-- {
			if ma[i] == mb[j] {
				t[i*w+j] = t[(i+1)*w+j+1] + 1
			} else {
				t[i*w+j] = max(t[(i+1)*w+j], t[i*w+j+1])
			}
		}
	}
	for i, j := 0, 0; i < len(ma) && j < len(mb); {
		switch {
		case ma[i] == mb[j]:
			m[pre+i] = pre + j
			i++
			j++
		case t[(i+1)*w+j] >= t[i*w+j+1]:
			i++
		default:
			j++
		}
	}
	return m
}
