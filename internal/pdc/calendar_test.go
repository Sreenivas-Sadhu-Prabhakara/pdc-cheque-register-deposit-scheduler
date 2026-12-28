package pdc

import (
	"strings"
	"testing"
)

func item(t *testing.T, items []CalendarItem, id string) CalendarItem {
	t.Helper()
	for _, it := range items {
		if it.Cheque == id {
			return it
		}
	}
	t.Fatalf("cheque %s missing from the calendar", id)
	return CalendarItem{}
}

func TestCalendarKeepsEveryOutstandingChequeAndSaysWhatToDo(t *testing.T) {
	r := New()
	must(t, r, received(India, "Future", "1", 100, "2027-01-10", "CA"), "2026-12-20")      // E1 later
	must(t, r, received(India, "Soon", "2", 100, "2026-12-24", "CA"), "2026-12-20")        // E2 soon
	must(t, r, received(India, "Missed", "3", 100, "2026-12-01", "CA"), "2026-12-20")      // E3 overdue
	must(t, r, received(India, "Stale", "4", 100, "2026-09-01", "CA"), "2026-12-20")       // E4 past validity 2026-12-01
	must(t, r, received(Philippines, "Late PH", "5", 100, "2026-09-01", ""), "2026-12-20") // E5 past day 90, before 180
	must(t, r, received(India, "Deposited", "6", 100, "2026-12-10", "CA"), "2026-12-20")   // E6 awaiting
	must(t, r, Event{Kind: KindDeposit, Cheque: "E6", Date: MustDate("2026-12-11")}, "2026-12-20")
	must(t, r, issued(India, "Supplier", "7", 100, "2026-12-15", "CA"), "2026-12-20") // E8 issued, past date, not cleared
	items := Calendar(r.Views(), r.Params, r.Settings, MustDate("2026-12-20"))
	if len(items) != 7 {
		t.Fatalf("%d items", len(items))
	}
	want := map[string]string{"E1": GroupLater, "E2": GroupSoon, "E3": GroupOverdue, "E4": GroupOverdue, "E5": GroupOverdue, "E6": GroupAwaiting, "E8": GroupOverdue}
	for id, g := range want {
		if got := item(t, items, id).Group; got != g {
			t.Errorf("%s in %s, want %s", id, got, g)
		}
	}
	if !strings.Contains(item(t, items, "E1").Action, "not before") {
		t.Error("future cheque does not warn against early deposit")
	}
	if f := strings.Join(item(t, items, "E4").Flags, " "); !strings.Contains(f, "Past 2026-12-01") {
		t.Errorf("past-validity flag: %s", f)
	}
	f := strings.Join(item(t, items, "E5").Flags, " ")
	if !strings.Contains(f, "proved another way") || !strings.Contains(f, "still worth depositing") || strings.Contains(strings.ToLower(f), "lost") {
		t.Errorf("PH day-90 flag: %s", f)
	}
	if !strings.Contains(strings.Join(item(t, items, "E5").Flags, " "), "No deposit account") {
		t.Error("missing account not flagged")
	}
	if !strings.Contains(item(t, items, "E8").Action, "still counted") {
		t.Errorf("issued past-date: %s", item(t, items, "E8").Action)
	}
	if items[0].Group != GroupOverdue {
		t.Error("overdue lines are not first")
	}
}

func TestEarlyDepositIsFlaggedOnTheCheque(t *testing.T) {
	r := New()
	must(t, r, received(India, "A", "1", 100, "2026-12-31", "CA"), "2026-12-20")
	must(t, r, Event{Kind: KindDeposit, Cheque: "E1", Date: MustDate("2026-12-20")}, "2026-12-20")
	v, _ := r.View("E1")
	if !strings.Contains(strings.Join(v.Warnings, " "), "before the date on the cheque") {
		t.Fatalf("%v", v.Warnings)
	}
}

func TestCSVExportNeutralisesFormulas(t *testing.T) {
	r := New()
	must(t, r, received(India, "=HYPERLINK(\"x\")", "1", 123405, "2026-12-31", ""), "2026-12-20")
	var b strings.Builder
	if err := WriteCSV(&b, r.Views()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "'=HYPERLINK") || !strings.Contains(b.String(), "1234.05,INR") {
		t.Fatalf("%s", b.String())
	}
}
