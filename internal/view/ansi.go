package view

import (
	"regexp"
	"strconv"
	"strings"
)

// LogSpan is a run of log text with the colour class its ANSI codes selected; Class is empty for plain text.
type LogSpan struct {
	Text  string
	Class string
}

var ansiSeq = regexp.MustCompile("\x1b\\[([0-9;]*)([A-Za-z])")

// ansiTone is the token the eight standard colours stand for; index is the code's last digit.
var ansiTone = [8]string{"muted-foreground", "destructive", "success", "warning", "ring", "ring", "ring", "foreground"}

type ansiState struct {
	fg, bg                       string
	bold, dim, italic, underline bool
}

func (s ansiState) class() string {
	parts := make([]string, 0, 6)
	for _, c := range []string{s.fg, s.bg} {
		if c != "" {
			parts = append(parts, c)
		}
	}
	for _, a := range []struct {
		on    bool
		class string
	}{{s.bold, "font-medium"}, {s.dim, "opacity-70"}, {s.italic, "italic"}, {s.underline, "underline"}} {
		if a.on {
			parts = append(parts, a.class)
		}
	}
	return strings.Join(parts, " ")
}

func fgClass(tone int) string { return "text-" + ansiTone[tone] }

func bgClass(tone int) string {
	switch tone {
	case 0:
		return "bg-muted"
	case 7:
		return "bg-foreground/10"
	}
	return "bg-" + ansiTone[tone] + "/20"
}

// ANSIClasses lists every class ParseANSI can emit. Tailwind scans only .templ files, so each must also appear in one.
func ANSIClasses() []string {
	out := []string{"font-medium", "opacity-70", "italic", "underline"}
	for tone := range ansiTone {
		out = append(out, fgClass(tone), bgClass(tone))
	}
	return out
}

// toneOfRGB picks the standard colour nearest to a 24-bit one by hue; anything with little saturation is black or white.
func toneOfRGB(r, g, b int) int {
	hi, lo := max(r, g, b), min(r, g, b)
	if hi-lo < 40 {
		if hi < 128 {
			return 0
		}
		return 7
	}
	var h float64
	d := float64(hi - lo)
	switch hi {
	case r:
		h = float64(g-b) / d * 60
	case g:
		h = (float64(b-r)/d + 2) * 60
	default:
		h = (float64(r-g)/d + 4) * 60
	}
	if h < 0 {
		h += 360
	}
	switch {
	case h < 20 || h >= 340:
		return 1
	case h < 70:
		return 3
	case h < 170:
		return 2
	}
	return 4
}

// toneOf256 maps an xterm 256-colour index onto the eight standard tones.
func toneOf256(n int) int {
	switch {
	case n < 0 || n > 255:
		return -1
	case n < 16:
		return n % 8
	case n >= 232:
		return 0
	}
	n -= 16
	level := func(v int) int {
		if v == 0 {
			return 0
		}
		return 55 + v*40
	}
	return toneOfRGB(level(n/36), level(n/6%6), level(n%6))
}

// extendedTone reads the operands after a 38 or 48 and returns the tone (-1 when malformed) and how many parameters it
// consumed after the 38 or 48 itself.
func extendedTone(ps []int) (tone, used int) {
	if len(ps) == 0 {
		return -1, 0
	}
	switch ps[0] {
	case 5:
		if len(ps) < 2 {
			return -1, len(ps)
		}
		return toneOf256(ps[1]), 2
	case 2:
		if len(ps) < 4 {
			return -1, len(ps)
		}
		return toneOfRGB(ps[1], ps[2], ps[3]), 4
	}
	return -1, 0
}

// ParseANSI splits a log line at its SGR codes into spans that carry token classes. Every other escape sequence is
// dropped, and a stray ESC byte is removed, so a log cannot move the cursor or inject markup. Text before the last
// carriage return is dropped: a progress bar that rewrites its line shows its final state.
func ParseANSI(line string) []LogSpan {
	line = strings.TrimRight(line, "\r")
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	if !strings.Contains(line, "\x1b") {
		return []LogSpan{{Text: line}}
	}
	var out []LogSpan
	var st ansiState
	last := 0
	emit := func(end int) {
		if end > last {
			out = append(out, LogSpan{Text: strings.ReplaceAll(line[last:end], "\x1b", ""), Class: st.class()})
		}
	}
	for _, m := range ansiSeq.FindAllStringSubmatchIndex(line, -1) {
		emit(m[0])
		last = m[1]
		if line[m[4]:m[5]] != "m" {
			continue
		}
		params := line[m[2]:m[3]]
		if params == "" {
			params = "0"
		}
		ps := make([]int, 0, 8)
		for _, p := range strings.Split(params, ";") {
			n, err := strconv.Atoi(p)
			if err != nil {
				n = -1
			}
			ps = append(ps, n)
		}
		for i := 0; i < len(ps); i++ {
			n := ps[i]
			switch {
			case n == 0:
				st = ansiState{}
			case n == 1:
				st.bold = true
			case n == 2:
				st.dim = true
			case n == 3:
				st.italic = true
			case n == 4:
				st.underline = true
			case n == 22:
				st.bold, st.dim = false, false
			case n == 23:
				st.italic = false
			case n == 24:
				st.underline = false
			case n == 39:
				st.fg = ""
			case n == 49:
				st.bg = ""
			case n >= 30 && n <= 37:
				st.fg = fgClass(n - 30)
			case n >= 90 && n <= 97:
				st.fg = fgClass(n - 90)
			case n >= 40 && n <= 47:
				st.bg = bgClass(n - 40)
			case n >= 100 && n <= 107:
				st.bg = bgClass(n - 100)
			case n == 38 || n == 48:
				tone, used := extendedTone(ps[i+1:])
				i += used
				switch {
				case tone < 0:
				case n == 38:
					st.fg = fgClass(tone)
				default:
					st.bg = bgClass(tone)
				}
			}
		}
	}
	emit(len(line))
	return out
}
