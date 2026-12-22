// Package timefmt is the one place a page turns a time.Time into text. Absolute output is always UTC so the same
// instant reads the same on every page, whatever zone the server or a git commit carries.
package timefmt

import (
	"math"
	"strconv"
	"time"
)

const (
	dateLayout      = "Jan 2, 2006"
	dateTimeLayout  = "Jan 2, 2006 15:04 UTC"
	monthYearLayout = "Jan 2006"
	relativeWindow  = 7 * 24 * time.Hour
)

// Relative is for activity: "3 minutes ago" within a week, then the absolute Date.
func Relative(t time.Time) string {
	return relativeAt(t, time.Now())
}

func relativeAt(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute") + " ago"
	case d < 24*time.Hour:
		return plural(int(d/time.Hour), "hour") + " ago"
	case d < 48*time.Hour:
		return "yesterday"
	case d < relativeWindow:
		return plural(int(d/(24*time.Hour)), "day") + " ago"
	default:
		return Date(t)
	}
}

// Ago is Relative that never falls back to a date, for a column whose rows span years: "3 weeks ago", "2 years ago".
// Mark the <time> data-local-time="ago" so local-time.js keeps it in this form.
func Ago(t time.Time) string {
	return agoAt(t, time.Now())
}

func agoAt(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < relativeWindow:
		return relativeAt(t, now)
	case d < 30*24*time.Hour:
		return plural(int(d/relativeWindow), "week") + " ago"
	case d < 365*24*time.Hour:
		return plural(int(d/(30*24*time.Hour)), "month") + " ago"
	default:
		return plural(int(d/(365*24*time.Hour)), "year") + " ago"
	}
}

// Short is Relative for a phone-width row: "37m", "5h", "3d", then "Nov 4", with the year once it is not this one.
func Short(t time.Time) string {
	return shortAt(t, time.Now())
}

func shortAt(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	case d < relativeWindow:
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	case t.UTC().Year() == now.UTC().Year():
		return t.UTC().Format("Jan 2")
	default:
		return Date(t)
	}
}

// Date is for a calendar day that stays true forever: "Nov 6, 2026".
func Date(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(dateLayout)
}

// DateTime is for moments where the clock matters, such as expiries, audit rows and commits: "Nov 6, 2026 17:55 UTC".
func DateTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(dateTimeLayout)
}

// DayRange names a period by its first and last day, the year once when both share it: "Nov 23 – Dec 22, 2026".
func DayRange(from, to time.Time) string {
	if from.IsZero() || to.IsZero() {
		return ""
	}
	if from.UTC().Year() == to.UTC().Year() {
		return from.UTC().Format("Jan 2") + " – " + Date(to)
	}
	return Date(from) + " – " + Date(to)
}

// ISO is the machine-readable instant for a <time datetime> attribute, never for visible text.
func ISO(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// DayISO is the machine-readable calendar day for a <time datetime> attribute or an anchor id: "2026-11-06".
func DayISO(t time.Time) string {
	return t.UTC().Format(time.DateOnly)
}

// Clock is the time of day under a heading that already names the date: "17:55 UTC".
func Clock(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("15:04 UTC")
}

// MonthYear is for coarse milestones such as "Joined Nov 2026".
func MonthYear(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(monthYearLayout)
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

// In is a future t relative to now: "in 6 hours".
func In(t time.Time) string {
	d := time.Until(t)
	if d < time.Minute {
		return "in a moment"
	}
	return "in " + Span(d)
}

// Span rounds d to the minute, then moves up a unit only when the
// rounded count fills it: 59m59s reads "1 hour", 40m stays "40 minutes".
func Span(d time.Duration) string {
	if m := round(d, time.Minute); m < 60 {
		return plural(max(m, 1), "minute")
	}
	if h := round(d, time.Hour); h < 24 {
		return plural(h, "hour")
	}
	return plural(round(d, 24*time.Hour), "day")
}

func round(d, unit time.Duration) int {
	return int(math.Round(float64(d) / float64(unit)))
}
