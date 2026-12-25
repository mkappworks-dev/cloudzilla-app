package main

import (
	"io"
	"strings"
	"unicode/utf8"
)

// safeWriter keeps text from a server from driving the terminal: it drops escape sequences and every control character
// but newline and tab.
type safeWriter struct {
	w     io.Writer
	state escapeState
	// partial is the start of a character whose other bytes come with the next write.
	partial []byte
}

type escapeState int

const (
	plainText escapeState = iota
	afterEscape
	escapeIntermediate
	inCSI
	inString
	stringAfterEscape
)

const (
	esc = 0x1b
	bel = 0x07
	can = 0x18
	sub = 0x1a
	del = 0x7f

	c1DCS = 0x90
	c1SOS = 0x98
	c1CSI = 0x9b
	c1ST  = 0x9c
	c1OSC = 0x9d
	c1PM  = 0x9e
	c1APC = 0x9f
)

func (s *safeWriter) Write(p []byte) (int, error) {
	in := append(s.partial, p...)
	s.partial = nil
	out := make([]byte, 0, len(in))
	for len(in) > 0 {
		if !utf8.FullRune(in) {
			s.partial = append([]byte(nil), in...)
			break
		}
		r, size := utf8.DecodeRune(in)
		if r == utf8.RuneError && size == 1 && in[0] <= c1APC {
			// A terminal that isn't in UTF-8 mode obeys a C1 control sent as one byte.
			r = rune(in[0])
		}
		if s.shows(r) {
			out = utf8.AppendRune(out, r)
		}
		in = in[size:]
	}
	if len(out) > 0 {
		if _, err := s.w.Write(out); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (s *safeWriter) shows(r rune) bool {
	switch s.state {
	case afterEscape:
		s.state = plainText
		switch {
		case r == '[':
			s.state = inCSI
			return false
		case strings.ContainsRune("]PX^_", r):
			s.state = inString
			return false
		case r >= 0x20 && r <= 0x2f:
			s.state = escapeIntermediate
			return false
		case r >= 0x30 && r <= 0x7e:
			return false
		}
	case escapeIntermediate:
		if r >= 0x20 && r <= 0x2f {
			return false
		}
		s.state = plainText
		if r >= 0x30 && r <= 0x7e {
			return false
		}
	case inCSI:
		if r >= 0x20 && r <= 0x3f {
			return false
		}
		s.state = plainText
		if r >= 0x40 && r <= 0x7e {
			return false
		}
	case stringAfterEscape:
		s.state = plainText
		if r == '\\' {
			return false
		}
		s.state = afterEscape
		return s.shows(r)
	case inString:
		switch r {
		case bel, can, sub, c1ST:
			s.state = plainText
			return false
		case esc:
			s.state = stringAfterEscape
			return false
		case '\n':
			// Without this, a string nobody ends would hide the rest of the output.
			s.state = plainText
			return true
		}
		return false
	}
	switch r {
	case '\n', '\t':
		return true
	case esc:
		s.state = afterEscape
	case c1CSI:
		s.state = inCSI
	case c1DCS, c1SOS, c1OSC, c1PM, c1APC:
		s.state = inString
	}
	return r >= 0x20 && r < del || r > c1APC
}

// realTerminal is what a program cz starts writes to: behind the filter it would see a pipe.
func realTerminal(w io.Writer) io.Writer {
	if s, ok := w.(*safeWriter); ok {
		return s.w
	}
	return w
}

// safeLine cleans one line of a log. Of a line rewritten with carriage returns, like a progress bar, it keeps the last
// state.
func safeLine(line string) string {
	line = strings.TrimRight(line, "\r\n")
	line = line[strings.LastIndexByte(line, '\r')+1:]
	var b strings.Builder
	_, _ = (&safeWriter{w: &b}).Write([]byte(line))
	return b.String()
}
