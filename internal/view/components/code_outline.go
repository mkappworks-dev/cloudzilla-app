package components

import (
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

type OutlineNote int

const (
	OutlineTooLarge OutlineNote = iota + 1
	OutlineUnreadable
)

// OutlineSource describes the outline of the open file. A Markdown file has no URL: the browser reads its headings from
// the page.
type OutlineSource struct {
	Shown bool
	URL   string
	Open  bool
}

const maxOutlineIndent = 8

func outlineIndent(depth int) string {
	return "padding-left: " + strconv.Itoa(10+min(depth, maxOutlineIndent)*14) + "px"
}

func outlineLetter(k symbols.Kind) string {
	switch k {
	case symbols.Function:
		return "f"
	case symbols.Method:
		return "m"
	case symbols.Class:
		return "C"
	case symbols.Struct:
		return "S"
	case symbols.Interface:
		return "I"
	case symbols.Enum:
		return "E"
	case symbols.Constant:
		return "c"
	case symbols.Variable:
		return "v"
	case symbols.Declaration:
		return "d"
	case symbols.Module:
		return "M"
	case symbols.Macro:
		return "#"
	}
	return "T"
}

func outlineColour(k symbols.Kind) string {
	switch {
	case k.Callable() && k != symbols.Class:
		return "hl-nf"
	case k.IsType():
		return "font-semibold text-foreground"
	}
	return "text-muted-foreground"
}
