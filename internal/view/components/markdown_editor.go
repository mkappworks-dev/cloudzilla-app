package components

import (
	"path"
	"strconv"
	"strings"

	"github.com/a-h/templ"
)

// IsMarkdownFilename reports whether name gets Markdown tools in a file editor; cmd/server/frontend/static/file-editor-kind.js
// applies the same rule while the name is typed.
func IsMarkdownFilename(name string) bool {
	switch strings.ToLower(path.Ext(strings.TrimSpace(name))) {
	case ".md", ".markdown", ".mdx":
		return true
	}
	return false
}

func mdPaneHeight(o mdEditorOpts) string {
	if o.compact {
		return "height:" + strconv.Itoa(o.rows*20+16) + "px"
	}
	return "height:" + strconv.Itoa(o.rows*22+24) + "px"
}

func mdTabClass(compact bool) string {
	if compact {
		return "px-2 py-1.5 text-xs border-b-2 -mb-px"
	}
	return "px-3 py-2 text-[13px] border-b-2 -mb-px"
}

func mdTextareaAttrs(o mdEditorOpts, height string) templ.Attributes {
	base := "w-full font-mono leading-relaxed bg-transparent resize-none focus:outline-hidden placeholder:text-muted-foreground"
	if o.compact {
		base += " px-2.5 py-2 text-xs"
	} else {
		base += " px-3 py-3 text-[13px]"
	}
	return withClass(withDefaults(o.textarea, templ.Attributes{
		"id":          o.id,
		"name":        o.name,
		"rows":        strconv.Itoa(o.rows),
		"placeholder": o.placeholder,
		"style":       height,
	}), base)
}
