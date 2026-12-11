package highlight

import (
	"regexp"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
)

// Every colour the stylesheet emits must stay readable on the background it is drawn on, including diff rows.
func TestStylesheet_TokensMeetAAOnTheirBackground(t *testing.T) {
	rule := regexp.MustCompile(`^(html\S+) \.(hl(?:-\w+)?) \{ (.*) \}$`)
	colour := regexp.MustCompile(`(?:^|; )color: (#[0-9a-f]{6})`)
	background := regexp.MustCompile(`background-color: (#[0-9a-f]{6})`)
	grounds := map[string]chroma.Colour{}
	for _, line := range strings.Split(string(Stylesheet()), "\n") {
		m := rule.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		scope, class, decl := m[1], m[2], m[3]
		dark := strings.HasPrefix(scope, "html.dark")
		if class == "hl" {
			grounds[scope] = chroma.NewColour(0, 0, 0)
			if b := background.FindStringSubmatch(decl); b != nil {
				grounds[scope] = chroma.MustParseColour(b[1])
			}
		}
		c := colour.FindStringSubmatch(decl)
		if c == nil {
			continue
		}
		on := grounds[scope]
		if b := background.FindStringSubmatch(decl); b != nil && class != "hl" {
			on = chroma.MustParseColour(b[1])
		}
		fg := chroma.MustParseColour(c[1])
		grounds := []chroma.Colour{on}
		for _, tint := range diffTints[dark] {
			grounds = append(grounds, blend(tint.colour, on, tint.alpha))
		}
		if got := worstContrast(fg, grounds); got < minContrast-0.01 {
			t.Errorf("%s .%s: %s on %s is %.2f:1, want %.1f", scope, class, fg, on, got, minContrast)
		}
	}
	if len(grounds) != len(Themes) {
		t.Errorf("checked %d themes, want %d", len(grounds), len(Themes))
	}
}

func TestReadable_KeepsHueAndLeavesPassingColoursAlone(t *testing.T) {
	bg := chroma.MustParseColour("#fdf6e3")
	if got := readable(chroma.MustParseColour("#073642"), bg, false); got != chroma.MustParseColour("#073642") {
		t.Errorf("a colour that already passes changed to %s", got)
	}
	got := readable(chroma.MustParseColour("#859900"), bg, false)
	h1, _, _ := toHSL(chroma.MustParseColour("#859900"))
	h2, _, _ := toHSL(got)
	if contrast(got, bg) < minContrast || h2 < h1-3 || h2 > h1+3 {
		t.Errorf("Solarized keyword became %s: contrast %.2f, hue %.0f from %.0f", got, contrast(got, bg), h2, h1)
	}
}
