package highlight

import (
	"slices"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/styles"
)

// ID is the chroma style name.
type Theme struct {
	ID   string
	Name string
	Dark bool
}

var Themes = []Theme{
	{"github", "GitHub", false},
	{"solarized-light", "Solarized Light", false},
	{"catppuccin-latte", "Catppuccin Latte", false},
	{"gruvbox-light", "Gruvbox Light", false},
	{"tokyonight-day", "Tokyo Night Day", false},
	{"rose-pine-dawn", "Rosé Pine Dawn", false},
	{"github-dark", "GitHub Dark", true},
	{"onedark", "One Dark", true},
	{"dracula", "Dracula", true},
	{"monokai", "Monokai", true},
	{"nord", "Nord", true},
	{"solarized-dark", "Solarized Dark", true},
	{"catppuccin-mocha", "Catppuccin Mocha", true},
	{"tokyonight-night", "Tokyo Night", true},
	{"gruvbox", "Gruvbox", true},
}

const (
	DefaultLight = "github"
	DefaultDark  = "github-dark"
)

const neutralBackground = "hsl(var(--background))"

// Leaves code in the site's own text and background colours. Offered in both modes, with no rules in code-themes.css.
const PlainTheme = "plain"

func LightThemes() []Theme { return append(themesFor(false), Theme{PlainTheme, "Plain", false}) }
func DarkThemes() []Theme  { return append(themesFor(true), Theme{PlainTheme, "Plain", true}) }

// The theme's background, then its keyword, string and function colours.
func Swatch(id string) []string {
	if id == PlainTheme {
		return []string{"hsl(var(--card))", "hsl(var(--foreground))"}
	}
	style := styles.Registry[id]
	if style == nil {
		return nil
	}
	bg := style.Get(chroma.Background)
	out := []string{bg.Background.String()}
	if id == DefaultDark {
		out[0] = neutralBackground
	}
	dark := slices.ContainsFunc(Themes, func(t Theme) bool { return t.ID == id && t.Dark })
	for _, tt := range []chroma.TokenType{chroma.Keyword, chroma.LiteralString, chroma.NameFunction} {
		if c := style.Get(tt).Colour; c.IsSet() {
			out = append(out, readable(c, themeGround(id, bg), dark).String())
		}
	}
	return out
}

func themesFor(dark bool) []Theme {
	var out []Theme
	for _, t := range Themes {
		if t.Dark == dark {
			out = append(out, t)
		}
	}
	return out
}

// An unknown id becomes the default, so a theme dropped from the catalog never needs a migration.
func NormalizeLight(id string) string { return normalize(id, false, DefaultLight) }

func NormalizeDark(id string) string { return normalize(id, true, DefaultDark) }

func normalize(id string, dark bool, fallback string) string {
	if id == PlainTheme {
		return id
	}
	for _, t := range Themes {
		if t.ID == id && t.Dark == dark {
			return id
		}
	}
	return fallback
}
