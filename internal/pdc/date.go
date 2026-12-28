package pdc

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no time and no zone. Every period in this tool
// is counted in whole days, so a clock time would only invite an off-by-one
// at midnight.
type Date struct {
	t time.Time
}

// ISO is the only date form the tool reads or writes.
const ISO = "2006-01-02"

// NewDate builds a date; out-of-range parts roll over as time.Date does.
func NewDate(year int, month time.Month, day int) Date {
	return Date{time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

// Today is the local calendar day at the moment of the call. It is never
// cached: a page left open overnight must not keep offering yesterday.
func Today() Date {
	now := time.Now()
	return NewDate(now.Year(), now.Month(), now.Day())
}

// ParseDate reads YYYY-MM-DD. An empty string is the zero date; anything else
// that is not a real calendar day is refused, never guessed.
func ParseDate(raw string) (Date, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Date{}, nil
	}
	t, err := time.ParseInLocation(ISO, raw, time.UTC)
	if err != nil || t.Format(ISO) != raw {
		return Date{}, fmt.Errorf("%q is not a date in YYYY-MM-DD form", raw)
	}
	return Date{t}, nil
}

// MustDate is for tests and constants.
func MustDate(raw string) Date {
	d, err := ParseDate(raw)
	if err != nil {
		panic(err)
	}
	return d
}

func (d Date) Zero() bool { return d.t.IsZero() }

func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.t.Format(ISO)
}

// Pretty is the form printed on the hand-off sheet: Mon 02 Jan 2006.
func (d Date) Pretty() string {
	if d.Zero() {
		return "not recorded"
	}
	return d.t.Format("Mon 02 Jan 2006")
}

func (d Date) Weekday() time.Weekday { return d.t.Weekday() }
func (d Date) Before(o Date) bool    { return d.t.Before(o.t) }
func (d Date) After(o Date) bool     { return d.t.After(o.t) }
func (d Date) Equal(o Date) bool     { return d.t.Equal(o.t) }

// AddDays counts n whole days on. The day it starts from is excluded, which
// is how "within thirty days of" is read: the last day is the start plus 30.
func (d Date) AddDays(n int) Date {
	if d.Zero() {
		return d
	}
	return Date{d.t.AddDate(0, 0, n)}
}

// AddMonths moves by calendar months and clamps to the last day of a shorter
// month: 31 January plus one month is 28 or 29 February, never 2 or 3 March.
func (d Date) AddMonths(n int) Date {
	if d.Zero() {
		return d
	}
	y, m, dom := d.t.Date()
	first := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).AddDate(0, n, 0)
	ty, tm, _ := first.Date()
	if last := time.Date(ty, tm+1, 0, 0, 0, 0, 0, time.UTC).Day(); dom > last {
		dom = last
	}
	return NewDate(ty, tm, dom)
}

// DaysUntil is the signed number of days from d to o.
func (d Date) DaysUntil(o Date) int {
	return int(o.t.Sub(d.t).Hours() / 24)
}

// IsBankingDay is Monday to Friday and not in the holiday list the operator
// keeps. The tool ships no holiday list: holidays are declared by government
// each year and a wrong one moves a deadline.
func (d Date) IsBankingDay(holidays []Date) bool {
	if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return false
	}
	for _, h := range holidays {
		if h.Equal(d) {
			return false
		}
	}
	return true
}

// AddBankingDays counts n banking days after d, excluding d itself.
func (d Date) AddBankingDays(n int, holidays []Date) Date {
	if d.Zero() {
		return d
	}
	out := d
	for counted := 0; counted < n; {
		out = out.AddDays(1)
		if out.IsBankingDay(holidays) {
			counted++
		}
	}
	return out
}

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Date) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("could not read a date from %s", string(raw))
	}
	parsed, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// Later returns the later of two dates, ignoring a zero one.
func Later(a, b Date) Date {
	if a.Zero() || b.After(a) {
		return b
	}
	return a
}
