package timefmt

import (
	"testing"
	"time"
)

func TestRelativeAt(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		age  time.Duration
		want string
	}{
		{"seconds", 30 * time.Second, "just now"},
		{"future skew", -time.Minute, "just now"},
		{"one minute", time.Minute, "1 minute ago"},
		{"minutes", 3 * time.Minute, "3 minutes ago"},
		{"one hour", time.Hour, "1 hour ago"},
		{"hours", 5 * time.Hour, "5 hours ago"},
		{"yesterday", 30 * time.Hour, "yesterday"},
		{"days", 3 * 24 * time.Hour, "3 days ago"},
		{"past the window", 8 * 24 * time.Hour, "Nov 4, 2026"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := relativeAt(now.Add(-tc.age), now); got != tc.want {
				t.Errorf("relativeAt(-%s) = %q, want %q", tc.age, got, tc.want)
			}
		})
	}
	if got := relativeAt(time.Time{}, now); got != "" {
		t.Errorf("zero time = %q, want empty", got)
	}
}

func TestAbsoluteIsUTC(t *testing.T) {
	cest := time.FixedZone("CET", 3600)
	ts := time.Date(2026, 11, 3, 17, 55, 0, 0, cest)
	if got, want := Date(ts), "Nov 3, 2026"; got != want {
		t.Errorf("Date = %q, want %q", got, want)
	}
	if got, want := DateTime(ts), "Nov 3, 2026 16:55 UTC"; got != want {
		t.Errorf("DateTime = %q, want %q", got, want)
	}
	if got, want := MonthYear(ts), "Nov 2026"; got != want {
		t.Errorf("MonthYear = %q, want %q", got, want)
	}
}

func TestISOAndDayISOAreUTC(t *testing.T) {
	ts := time.Date(2026, 11, 6, 23, 55, 0, 0, time.FixedZone("x", 3600))
	if got := ISO(ts); got != "2026-11-06T22:55:00Z" {
		t.Errorf("ISO = %q", got)
	}
	if got := DayISO(ts); got != "2026-11-06" {
		t.Errorf("DayISO = %q", got)
	}
}

func TestAgoAt(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	cases := []struct {
		age  time.Duration
		want string
	}{
		{3 * day, "3 days ago"},
		{8 * day, "1 week ago"},
		{21 * day, "3 weeks ago"},
		{65 * day, "2 months ago"},
		{400 * day, "1 year ago"},
		{800 * day, "2 years ago"},
	}
	for _, tc := range cases {
		if got := agoAt(now.Add(-tc.age), now); got != tc.want {
			t.Errorf("agoAt(-%s) = %q, want %q", tc.age, got, tc.want)
		}
	}
	if got := agoAt(time.Time{}, now); got != "" {
		t.Errorf("zero time = %q, want empty", got)
	}
}

func TestShortAt(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		age  time.Duration
		want string
	}{
		{"seconds", 30 * time.Second, "now"},
		{"future skew", -time.Minute, "now"},
		{"minutes", 37 * time.Minute, "37m"},
		{"hours", 5 * time.Hour, "5h"},
		{"yesterday", 30 * time.Hour, "1d"},
		{"days", 3 * 24 * time.Hour, "3d"},
		{"past the window", 8 * 24 * time.Hour, "Nov 4"},
		{"last year", 400 * 24 * time.Hour, "Oct 8, 2025"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shortAt(now.Add(-tc.age), now); got != tc.want {
				t.Errorf("shortAt(-%s) = %q, want %q", tc.age, got, tc.want)
			}
		})
	}
	if got := shortAt(time.Time{}, now); got != "" {
		t.Errorf("zero time = %q, want empty", got)
	}
}

func TestDayRange(t *testing.T) {
	dec := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		from, to time.Time
		want     string
	}{
		{dec.AddDate(0, 0, -29), dec, "Nov 23 – Dec 22, 2026"},
		{dec, dec.AddDate(0, 0, 14), "Dec 22, 2026 – Jan 5, 2027"},
		{time.Time{}, dec, ""},
	} {
		if got := DayRange(c.from, c.to); got != c.want {
			t.Errorf("DayRange = %q, want %q", got, c.want)
		}
	}
}

func TestElapsed_NeverRoundsUp(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		age  time.Duration
		want string
	}{
		{10 * time.Second, "1 minute"},
		{59*time.Minute + 59*time.Second, "59 minutes"},
		{47 * time.Hour, "1 day"},
		{71 * time.Hour, "2 days"},
		{72 * time.Hour, "3 days"},
	} {
		if got := elapsedAt(now.Add(-c.age), now); got != c.want {
			t.Errorf("elapsedAt(-%s) = %q, want %q", c.age, got, c.want)
		}
	}
}

func TestDue_CountsCalendarDays(t *testing.T) {
	now := time.Date(2026, 11, 12, 23, 0, 0, 0, time.UTC) // a Thursday
	for _, c := range []struct {
		days int
		want string
	}{
		{-1, "overdue"}, {0, "due today"}, {1, "due tomorrow"}, {2, "due Saturday"}, {6, "due Wednesday"}, {7, "due Nov 19"}, {60, "due Jan 11, 2027"},
	} {
		due := time.Date(2026, 11, 12+c.days, 0, 0, 0, 0, time.UTC)
		if got := dueAt(due, now); got != c.want {
			t.Errorf("dueAt(%+d days) = %q, want %q", c.days, got, c.want)
		}
	}
}

func TestTook(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second: "0s", 42 * time.Second: "42s", 20*time.Minute + 4*time.Second: "20m 04s", 65 * time.Minute: "1h 05m", 27 * time.Hour: "1d 3h",
	} {
		if got := Took(d); got != want {
			t.Errorf("Took(%v) = %q, want %q", d, got, want)
		}
	}
}
