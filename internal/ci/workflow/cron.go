package workflow

import (
	"fmt"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const maxSchedules = 20

// Cron is five POSIX fields in UTC, each a set of the values it allows.
type Cron struct {
	minute, hour, dom, month, dow uint64
	// Set for a field that starts with *, */2 included, as in Vixie cron: a day then has to match both fields.
	anyDOM, anyDOW bool
}

type cronField struct {
	name     string
	min, max int
	names    []string
}

var (
	cronMinute = cronField{name: "minute", max: 59}
	cronHour   = cronField{name: "hour", max: 23}
	cronDOM    = cronField{name: "day of month", min: 1, max: 31}
	cronMonth  = cronField{name: "month", min: 1, max: 12, names: []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"}}
	cronDOW    = cronField{name: "day of week", max: 7, names: []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}}
)

func ParseCron(s string) (Cron, error) {
	var c Cron
	f := strings.Fields(s)
	if strings.HasPrefix(s, "@") {
		return c, fmt.Errorf("%q is not supported: write the five fields", s)
	}
	if len(f) != 5 {
		return c, fmt.Errorf("%q has %d fields, not 5 (minute, hour, day of month, month, day of week)", s, len(f))
	}
	for i, p := range []struct {
		field cronField
		set   *uint64
	}{{cronMinute, &c.minute}, {cronHour, &c.hour}, {cronDOM, &c.dom}, {cronMonth, &c.month}, {cronDOW, &c.dow}} {
		set, err := p.field.parse(f[i])
		if err != nil {
			return Cron{}, err
		}
		*p.set = set
	}
	if c.dow&(1<<7) != 0 {
		c.dow = c.dow&^(1<<7) | 1
	}
	c.anyDOM, c.anyDOW = f[2][0] == '*', f[4][0] == '*'
	if !c.possible() {
		return Cron{}, fmt.Errorf("%q names a day that never comes", s)
	}
	return c, nil
}

// Reads the fields and not the calendar: a file can hold many entries.
func (c Cron) possible() bool {
	if !c.anyDOM && !c.anyDOW {
		return true
	}
	for m, days := range [...]int{31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31} {
		if c.month&(1<<(m+1)) != 0 && c.dom&(1<<(days+1)-1) != 0 {
			return true
		}
	}
	return false
}

func (f cronField) parse(s string) (uint64, error) {
	var set uint64
	for _, item := range strings.Split(s, ",") {
		body, stepText, stepped := strings.Cut(item, "/")
		step := 1
		if stepped {
			n, err := cronNumber(stepText)
			if err != nil || n < 1 {
				return 0, fmt.Errorf("%s: %q needs a step of 1 or more", f.name, item)
			}
			step = n
		}
		lo, hi := f.min, f.max
		// Sunday's second number would add a day to a step over the whole week.
		if f.name == cronDOW.name {
			hi = 6
		}
		if body != "*" {
			from, to, ranged := strings.Cut(body, "-")
			var err error
			if lo, err = f.value(from); err != nil {
				return 0, err
			}
			switch {
			case ranged:
				if hi, err = f.value(to); err != nil {
					return 0, err
				}
				if hi < lo {
					return 0, fmt.Errorf("%s: the range %q ends before it starts", f.name, body)
				}
			case !stepped:
				hi = lo
			case lo > hi:
				hi = lo
			}
		}
		for v := lo; v <= hi; v += step {
			set |= 1 << v
		}
	}
	return set, nil
}

func (f cronField) value(s string) (int, error) {
	if i := slices.Index(f.names, strings.ToUpper(s)); i >= 0 {
		return i + f.min, nil
	}
	n, err := cronNumber(s)
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not a value", f.name, s)
	}
	if n < f.min || n > f.max {
		return 0, fmt.Errorf("%s: %d is outside %d-%d", f.name, n, f.min, f.max)
	}
	return n, nil
}

// Atoi alone takes a sign.
func cronNumber(s string) (int, error) {
	n, err := strconv.ParseUint(s, 10, 31)
	return int(n), err
}

func (c Cron) day(t time.Time) bool {
	if c.month&(1<<t.Month()) == 0 {
		return false
	}
	dom, dow := c.dom&(1<<t.Day()) != 0, c.dow&(1<<t.Weekday()) != 0
	if c.anyDOM || c.anyDOW {
		return dom && dow
	}
	return dom || dow
}

// A 29 February on a given weekday can be 40 years away, across a year like 2100 that is no leap year.
const cronHorizonDays = 41 * 366

// NextAfter returns the first matching minute later than t, or the zero time when none comes.
func (c Cron) NextAfter(t time.Time) time.Time {
	t = t.UTC().Truncate(time.Minute).Add(time.Minute)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	hour, minute := t.Hour(), t.Minute()
	for range cronHorizonDays {
		if c.day(day) {
			for h := nextBit(c.hour, hour); h < 64; h = nextBit(c.hour, h+1) {
				if h > hour {
					minute = 0
				}
				if m := nextBit(c.minute, minute); m < 64 {
					return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
				}
			}
		}
		day, hour, minute = day.AddDate(0, 0, 1), 0, 0
	}
	return time.Time{}
}

// 64 when no bit from i up is set.
func nextBit(set uint64, i int) int { return bits.TrailingZeros64(set >> i << i) }

func (d *decoder) schedule(at, n *yaml.Node) []string {
	n = deref(n)
	if n == nil || n.Kind != yaml.SequenceNode || len(n.Content) == 0 {
		d.errAt(at, "schedule needs a list of cron entries, such as - cron: '30 4 * * *'")
		return nil
	}
	if len(n.Content) > maxSchedules {
		d.errAt(n, "%d schedules is over the limit of %d", len(n.Content), maxSchedules)
		return nil
	}
	var out []string
	for _, item := range n.Content {
		seen := d.mapping(item, "schedule entry", map[string]func(k, v *yaml.Node){
			"cron": func(_, v *yaml.Node) {
				s := strings.Join(strings.Fields(d.str(v, "cron")), " ")
				if _, err := ParseCron(s); err != nil {
					d.errAt(v, "cron %v", err)
				} else if slices.Contains(out, s) {
					d.errAt(v, "duplicate cron %q", s)
				} else {
					out = append(out, s)
				}
			},
		})
		if deref(item).Kind == yaml.MappingNode && seen["cron"] == nil {
			d.errAt(item, "schedule entry needs a cron")
		}
	}
	return out
}
