package components

import "github.com/a-h/templ"

// SortStripLink is one link of a SortStrip. Dir is "ascending", "descending" or "" when the list isn't sorted by it.
type SortStripLink struct {
	Label, Href, Dir string
}

func sortStripAttrs(l SortStripLink) templ.Attributes {
	if l.Dir == "" {
		return nil
	}
	return templ.Attributes{"aria-current": "true", "aria-label": l.Label + ", sorted " + l.Dir}
}
