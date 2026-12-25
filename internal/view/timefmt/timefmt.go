// Package timefmt is the one place a page turns a time.Time into text. Absolute output is always UTC so the same
// instant reads the same on every page, whatever zone the server or a git commit carries.
package timefmt

import (
	"fmt"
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

// Never falls back to a date. Mark the <time> data-local-time="ago" so local-time.js keeps it in this form.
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

func Date(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(dateLayout)
}

func DayShort(t time.Time) string {
	return dayShortAt(t, time.Now())
}

func dayShortAt(t, now time.Time) string {
	if !t.IsZero() && t.UTC().Year() == now.UTC().Year() {
		return t.UTC().Format("Jan 2")
	}
	return Date(t)
}

func DateTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(dateTimeLayout)
}

func DayRange(from, to time.Time) string {
	if from.IsZero() || to.IsZero() {
		return ""
	}
	if from.UTC().Year() == to.UTC().Year() {
		return from.UTC().Format("Jan 2") + " – " + Date(to)
	}
	return Date(from) + " – " + Date(to)
}

func ISO(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func DayISO(t time.Time) string {
	return t.UTC().Format(time.DateOnly)
}

func Clock(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("15:04 UTC")
}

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

func In(t time.Time) string {
	d := time.Until(t)
	if d < time.Minute {
		return "in a moment"
	}
	return "in " + Span(d)
}

// Moves up a unit only when the rounded count fills it: 59m59s reads "1 hour", 40m stays "40 minutes".
func Span(d time.Duration) string {
	if m := round(d, time.Minute); m < 60 {
		return plural(max(m, 1), "minute")
	}
	if h := round(d, time.Hour); h < 24 {
		return plural(h, "hour")
	}
	return plural(round(d, 24*time.Hour), "day")
}

func Took(d time.Duration) string {
	s := int(max(d, 0).Round(time.Second) / time.Second)
	switch {
	case s < 60:
		return strconv.Itoa(s) + "s"
	case s < 60*60:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	case s < 24*60*60:
		return fmt.Sprintf("%dh %02dm", s/3600, s%3600/60)
	}
	return fmt.Sprintf("%dd %dh", s/86400, s%86400/3600)
}

func round(d, unit time.Duration) int {
	return int(math.Round(float64(d) / float64(unit)))
}

// Elapsed truncates where Span rounds, so an item reads "3 days" only once three days have passed.
func Elapsed(since time.Time) string {
	return elapsedAt(since, time.Now())
}

func elapsedAt(since, now time.Time) string {
	d := now.Sub(since)
	switch {
	case d < time.Hour:
		return plural(max(int(d/time.Minute), 1), "minute")
	case d < 24*time.Hour:
		return plural(int(d/time.Hour), "hour")
	default:
		return plural(int(d/(24*time.Hour)), "day")
	}
}

// Due compares calendar days in UTC, because a due date has no time of day.
func Due(due time.Time) string {
	return dueAt(due, time.Now())
}

func dueAt(due, now time.Time) string {
	switch days := daysUntil(due, now); {
	case days < 0:
		return "overdue"
	case days == 0:
		return "due today"
	case days == 1:
		return "due tomorrow"
	case days < 7:
		return "due " + due.UTC().Weekday().String()
	default:
		return "due " + dayShortAt(due, now)
	}
}

func DueSoon(due time.Time) bool {
	return daysUntil(due, time.Now()) < 7
}

func daysUntil(due, now time.Time) int {
	day := func(t time.Time) time.Time {
		y, m, d := t.UTC().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return int(day(due).Sub(day(now)) / (24 * time.Hour))
}
