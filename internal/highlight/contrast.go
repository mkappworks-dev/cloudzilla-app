package highlight

import (
	"math"

	"github.com/alecthomas/chroma/v2"
)

// minContrast is WCAG AA for body text. Several catalog themes ship comments and keywords well under it (Solarized
// Light's keywords are 3:1), so the stylesheet lifts those colours to it.
const minContrast = 4.5

// diffTints are the add and delete row backgrounds the diff tables lay over a theme's background: bg-success/6 and
// bg-destructive/6 in light, /10 in dark. They must follow --success and --destructive in tailwind/input.css.
var diffTints = map[bool][]struct {
	colour chroma.Colour
	alpha  float64
}{
	false: {{hsl(142, 0.71, 0.26), 0.06}, {hsl(0, 0.70, 0.41), 0.06}},
	true:  {{hsl(142, 0.71, 0.56), 0.10}, {hsl(0, 0.89, 0.73), 0.10}},
}

// readable returns fg, or fg moved in lightness only, so it reaches minContrast against bg and against bg under each
// diff tint. Hue and saturation stay, so a theme keeps its palette.
func readable(fg, bg chroma.Colour, dark bool) chroma.Colour {
	grounds := []chroma.Colour{bg}
	for _, t := range diffTints[dark] {
		grounds = append(grounds, blend(t.colour, bg, t.alpha))
	}
	h, s, l := toHSL(fg)
	step := -0.005
	if contrast(chroma.NewColour(255, 255, 255), bg) > contrast(chroma.NewColour(0, 0, 0), bg) {
		step = 0.005
	}
	c := fg
	for i := 0; i < 200 && worstContrast(c, grounds) < minContrast; i++ {
		l = math.Max(0, math.Min(1, l+step))
		c = hsl(h, s, l)
	}
	return c
}

func worstContrast(fg chroma.Colour, grounds []chroma.Colour) float64 {
	worst := math.Inf(1)
	for _, g := range grounds {
		worst = math.Min(worst, contrast(fg, g))
	}
	return worst
}

func contrast(a, b chroma.Colour) float64 {
	x, y := luminance(a), luminance(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

func luminance(c chroma.Colour) float64 {
	ch := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.Red()) + 0.7152*ch(c.Green()) + 0.0722*ch(c.Blue())
}

func blend(top, bottom chroma.Colour, alpha float64) chroma.Colour {
	mix := func(a, b uint8) uint8 { return uint8(math.Round(alpha*float64(a) + (1-alpha)*float64(b))) }
	return chroma.NewColour(mix(top.Red(), bottom.Red()), mix(top.Green(), bottom.Green()), mix(top.Blue(), bottom.Blue()))
}

func toHSL(c chroma.Colour) (h, s, l float64) {
	r, g, b := float64(c.Red())/255, float64(c.Green())/255, float64(c.Blue())/255
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (hi + lo) / 2
	if hi == lo {
		return 0, 0, l
	}
	d := hi - lo
	if l > 0.5 {
		s = d / (2 - hi - lo)
	} else {
		s = d / (hi + lo)
	}
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

func hsl(h, s, l float64) chroma.Colour {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	to := func(v float64) uint8 { return uint8(math.Round((v + m) * 255)) }
	return chroma.NewColour(to(r), to(g), to(b))
}
