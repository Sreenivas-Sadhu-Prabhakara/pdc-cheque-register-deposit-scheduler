package pdc

import "testing"

func TestAddMonthsClampsToMonthEnd(t *testing.T) {
	cases := [][3]string{
		{"2026-01-31", "1", "2026-02-28"},
		{"2028-01-31", "1", "2028-02-29"},
		{"2026-11-30", "3", "2027-02-28"},
		{"2026-12-01", "3", "2027-03-01"},
	}
	for _, c := range cases {
		n := map[string]int{"1": 1, "3": 3}[c[1]]
		if got := MustDate(c[0]).AddMonths(n); got.String() != c[2] {
			t.Errorf("%s + %d months = %s, want %s", c[0], n, got, c[2])
		}
	}
}

func TestBankingDaysSkipWeekendsAndListedHolidays(t *testing.T) {
	// Friday 2027-01-08 + 5 banking days, no holidays: Fri 2027-01-15.
	if got := MustDate("2027-01-08").AddBankingDays(5, nil); got.String() != "2027-01-15" {
		t.Errorf("no holidays: %s", got)
	}
	// Wed 2026-12-23; holidays 24, 25, 30, 31 Dec and 1 Jan.
	// Banking days after it: Mon 28, Tue 29, Fri 2027-01-01 is a holiday, Mon 4, Tue 5, Wed 6 -> the fifth is Wed 6 Jan.
	h := []Date{MustDate("2026-12-24"), MustDate("2026-12-25"), MustDate("2026-12-30"), MustDate("2026-12-31"), MustDate("2027-01-01")}
	if got := MustDate("2026-12-23").AddBankingDays(5, h); got.String() != "2027-01-06" {
		t.Errorf("with holidays: %s", got)
	}
}

func TestParseDateRefusesImpossibleDays(t *testing.T) {
	for _, in := range []string{"2026-02-30", "2026-13-01", "26-01-01", "01/02/2026"} {
		if _, err := ParseDate(in); err == nil {
			t.Errorf("%q parsed", in)
		}
	}
}
