package workflow

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCronNextAfter(t *testing.T) {
	tests := []struct {
		name, cron, after string
		want              []string
	}{
		{"every minute", "* * * * *", "2026-12-31 23:58", []string{"2026-12-31 23:59", "2027-01-01 00:00"}},
		{"strictly later", "30 4 * * *", "2026-01-01 04:30", []string{"2026-01-02 04:30"}},
		{"later today", "30 4 * * *", "2026-01-01 04:29", []string{"2026-01-01 04:30"}},
		{"hour passed, minute reset", "5,50 */6 * * *", "2026-01-01 06:51", []string{"2026-01-01 12:05", "2026-01-01 12:50", "2026-01-01 18:05"}},
		{"stepped range", "1-30/10 0 * * *", "2026-01-01 00:00", []string{"2026-01-01 00:01", "2026-01-01 00:11", "2026-01-01 00:21", "2026-01-02 00:01"}},
		{"step from a value", "20/15 0 * * *", "2026-01-01 00:00", []string{"2026-01-01 00:20", "2026-01-01 00:35", "2026-01-01 00:50", "2026-01-02 00:20"}},
		{"31st skips short months", "0 0 31 * *", "2026-01-31 00:00", []string{"2026-03-31 00:00", "2026-05-31 00:00"}},
		{"leap day", "0 0 29 2 *", "2026-01-01 00:00", []string{"2028-02-29 00:00", "2032-02-29 00:00"}},
		{"leap day over 2100", "0 0 29 2 *", "2096-03-01 00:00", []string{"2104-02-29 00:00"}},
		{"month names", "0 0 1 jan,JUL *", "2026-01-01 00:00", []string{"2026-07-01 00:00", "2027-01-01 00:00"}},
		{"sunday as 0", "0 0 * * 0", "2026-12-24 00:00", []string{"2026-12-27 00:00", "2027-01-03 00:00"}},
		{"sunday as 7", "0 0 * * 7", "2026-12-24 00:00", []string{"2026-12-27 00:00", "2027-01-03 00:00"}},
		{"range to 7", "0 0 * * 6-7", "2026-12-24 00:00", []string{"2026-12-26 00:00", "2026-12-27 00:00", "2027-01-02 00:00"}},
		{"weekday step has no extra sunday", "0 0 * * */5", "2026-12-24 00:00", []string{"2026-12-25 00:00", "2026-12-27 00:00", "2027-01-01 00:00"}},
		{"weekday names", "0 0 * * MON-fri", "2026-12-25 00:00", []string{"2026-12-28 00:00"}},
		{"either day field matches", "0 0 13 * FRI", "2026-12-01 00:00", []string{"2026-12-04 00:00", "2026-12-11 00:00", "2026-12-13 00:00", "2026-12-18 00:00"}},
		{"a starred step needs both", "0 0 */2 * MON", "2026-12-01 00:00", []string{"2026-12-07 00:00", "2026-12-21 00:00"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ParseCron(tc.cron)
			if err != nil {
				t.Fatal(err)
			}
			at, _ := time.Parse("2006-01-02 15:04", tc.after)
			var got []string
			for range tc.want {
				at = c.NextAfter(at)
				got = append(got, at.Format("2006-01-02 15:04"))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCronAcceptsOnlyWhatComes(t *testing.T) {
	for _, dom := range []string{"*", "29", "30", "31", "*/2"} {
		for _, month := range []string{"*", "2", "4", "2,4"} {
			for _, dow := range []string{"*", "MON", "*/3"} {
				s := "0 0 " + dom + " " + month + " " + dow
				c, err := ParseCron(s)
				if err != nil {
					continue
				}
				if c.NextAfter(time.Date(2072, 3, 1, 0, 0, 0, 0, time.UTC)).IsZero() {
					t.Errorf("%q is accepted and never comes", s)
				}
			}
		}
	}
}

func TestCronNextAfterIsInUTC(t *testing.T) {
	c, _ := ParseCron("0 0 * * *")
	got := c.NextAfter(time.Date(2026, 1, 1, 23, 0, 30, 0, time.FixedZone("", -5*3600)))
	if want := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCronErrors(t *testing.T) {
	for cron, want := range map[string]string{
		"":              "0 fields, not 5",
		"* * * *":       "4 fields, not 5",
		"0 * * * * *":   "6 fields, not 5",
		"@daily":        "write the five fields",
		"60 * * * *":    "minute: 60 is outside 0-59",
		"* 24 * * *":    "hour: 24 is outside 0-23",
		"* * 0 * *":     "day of month: 0 is outside 1-31",
		"* * * 13 *":    "month: 13 is outside 1-12",
		"* * * * 8":     "day of week: 8 is outside 0-7",
		"* * * * MO":    `day of week: "MO" is not a value`,
		"MON * * * *":   `minute: "MON" is not a value`,
		"+5 * * * *":    `minute: "+5" is not a value`,
		"1,,2 * * * *":  `minute: "" is not a value`,
		"5-1 * * * *":   "ends before it starts",
		"*/0 * * * *":   "needs a step of 1 or more",
		"*/ * * * *":    "needs a step of 1 or more",
		"0 0 30 2 *":    "never comes",
		"0 0 30 2 */2":  "never comes",
		"0 0 31 4,6 *":  "never comes",
		"1-2-3 * * * *": `minute: "2-3" is not a value`,
	} {
		if _, err := ParseCron(cron); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseCron(%q) = %v, want %q", cron, err, want)
		}
	}
}

func TestScheduleParse(t *testing.T) {
	const jobs = "jobs:\n  a:\n    runs-on: x\n    steps:\n      - run: x\n"
	wf, errs := Parse("a.yml", []byte("on:\n  schedule:\n    - cron: '30  4 * * *'\n    - cron: '0 0 * * MON'\n"+jobs))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if want := []string{"30 4 * * *", "0 0 * * MON"}; !slices.Equal(wf.On.Schedule, want) {
		t.Errorf("schedule = %q, want %q", wf.On.Schedule, want)
	}
	for name, want := range map[string]bool{"schedule": true, "push": false, "pull_request": false, "workflow_dispatch": false} {
		if got := wf.On.Matches(Event{Name: name, Ref: "refs/heads/main", Action: "opened"}); got != want {
			t.Errorf("Matches(%s) = %t, want %t", name, got, want)
		}
	}
	if (Triggers{Push: &PushTrigger{}}).Matches(Event{Name: "schedule"}) {
		t.Error("a push workflow matched schedule")
	}

	for _, tc := range []struct {
		on   string
		line int
		msg  string
	}{
		{"on: schedule\n", 1, "schedule needs a list"},
		{"on:\n  schedule:\n", 2, "schedule needs a list"},
		{"on:\n  schedule: []\n", 2, "schedule needs a list"},
		{"on:\n  schedule:\n    - '* * * * *'\n", 3, "schedule entry must be a mapping"},
		{"on:\n  schedule:\n    - {}\n", 3, "schedule entry needs a cron"},
		{"on:\n  schedule:\n    - cron: '0 0 * * *'\n    - cron: '61 * * * *'\n", 4, "cron minute: 61"},
		{"on:\n  schedule:\n    - cron: '0 0 * * *'\n    - cron: '0 0  * * *'\n", 4, "duplicate cron"},
		{"on:\n  schedule:\n    - cron: '0 0 * * *'\n  schedule:\n    - cron: '1 0 * * *'\n", 4, `duplicate key "schedule"`},
		{"on:\n  schedule:\n    - cron: '0 0 * * *'\n      tz: UTC\n", 4, `unknown key "tz"`},
		{"on:\n  schedule:\n" + strings.Repeat("    - cron: '0 0 * * *'\n", 21), 3, "over the limit of 20"},
	} {
		_, errs := Parse("a.yml", []byte(tc.on+jobs))
		if len(errs) != 1 || errs[0].Line != tc.line || !strings.Contains(errs[0].Message, tc.msg) {
			t.Errorf("%s: errors %v, want one at line %d with %q", fmt.Sprintf("%.60q", tc.on), errs, tc.line, tc.msg)
		}
	}
}
