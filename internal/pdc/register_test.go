package pdc

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// at is noon on a day, the clock used for recording in these tests.
func at(day string) time.Time { return MustDate(day).t.Add(12 * time.Hour) }

func must(t *testing.T, r *Register, e Event, now string) Event {
	t.Helper()
	out, err := r.Append(e, at(now), false)
	if err != nil {
		t.Fatalf("append %s: %v", e.Kind, err)
	}
	return out
}

func received(j Jurisdiction, party, no string, amount Minor, date, account string) Event {
	return Event{Kind: KindCheque, Details: &Details{Direction: Received, Jurisdiction: j, Party: party, Bank: "Sample Bank",
		ChequeNo: no, Amount: amount, ChequeDate: MustDate(date), Account: account}}
}

func issued(j Jurisdiction, party, no string, amount Minor, date, account string) Event {
	e := received(j, party, no, amount, date, account)
	e.Details.Direction = Issued
	e.Details.Bank = "Own Bank"
	return e
}

func TestRegisterHasNoEditOrDeletePath(t *testing.T) {
	r := New()
	c := must(t, r, received(India, "A Traders", "000123", 5000000, "2027-01-10", "Current A/c"), "2026-12-20")
	before := r.Events[0]
	fix := *c.Details
	fix.Amount = 4500000
	must(t, r, Event{Kind: KindCorrect, Cheque: c.ID, Details: &fix, Reason: "typed 50,000, cheque says 45,000"}, "2026-12-21")
	if len(r.Events) != 2 || r.Events[0].Details.Amount != before.Details.Amount {
		t.Fatal("a correction changed the original entry instead of adding one")
	}
	v, _ := r.View(c.ID)
	if v.Details.Amount != 4500000 || len(v.Corrections) != 1 || !strings.Contains(v.Corrections[0].Changes[0], "₹50,000.00") {
		t.Fatalf("correction not shown beside the original: %+v", v.Corrections)
	}
	if _, err := r.Append(Event{Kind: KindCorrect, Cheque: c.ID, Details: &fix}, at("2026-12-21"), false); err == nil {
		t.Fatal("a correction without a reason was accepted")
	}
	// Voiding the correction brings the original back, and both stay on the register.
	must(t, r, Event{Kind: KindVoid, Target: "E2", Reason: "the first figure was right"}, "2026-12-22")
	v, _ = r.View(c.ID)
	if v.Details.Amount != 5000000 || !v.Corrections[0].Voided || len(r.Events) != 3 {
		t.Fatalf("void did not supersede the correction visibly: %+v", v)
	}
	if _, err := r.Append(Event{Kind: KindVoid, Target: "E3", Reason: "x"}, at("2026-12-22"), false); err == nil {
		t.Fatal("a void was voided")
	}
}

func TestRecordingTimeIsTheMachinesAndFutureEventsAreRefused(t *testing.T) {
	r := New()
	c := must(t, r, received(India, "A", "1", 100, "2027-01-10", ""), "2026-12-20")
	if !r.Events[0].RecordedAt.Equal(at("2026-12-20").UTC()) {
		t.Fatalf("RecordedAt = %v", r.Events[0].RecordedAt)
	}
	if _, err := r.Append(Event{Kind: KindDeposit, Cheque: c.ID, Date: MustDate("2026-12-21")}, at("2026-12-20"), false); err == nil {
		t.Fatal("a deposit dated tomorrow was accepted")
	}
	d := must(t, r, Event{Kind: KindDeposit, Cheque: c.ID}, "2026-12-20")
	if d.Date.String() != "2026-12-20" {
		t.Fatalf("a blank date did not become today: %s", d.Date)
	}
}

// Trap 20: the same cheque typed two ways must not become two cheques.
func TestDuplicateChequeIsCaughtAcrossSpacingAndCase(t *testing.T) {
	r := New()
	must(t, r, received(India, "A Traders", "000123", 5000000, "2027-01-10", ""), "2026-12-20")
	again := received(India, "A. Traders", "000 123", 5000000, "2027-01-10", "")
	again.Details.Bank = "SAMPLE-BANK"
	_, err := r.Append(again, at("2026-12-20"), false)
	var dup DuplicateError
	if !errors.As(err, &dup) || !strings.Contains(dup.Existing, "E1") {
		t.Fatalf("duplicate not caught: %v", err)
	}
	if _, err := r.Append(again, at("2026-12-20"), true); err != nil {
		t.Fatalf("an acknowledged duplicate was refused: %v", err)
	}
	// An issued cheque with the same number is a different cheque.
	if _, err := r.Append(issued(India, "Z", "000123", 100, "2027-01-10", "CA"), at("2026-12-20"), false); err != nil {
		t.Fatalf("issued cheque with the same number refused: %v", err)
	}
}

// Trap 16: a bounce typed in late gives the same status as one typed in order.
func TestReplayOrderDoesNotDependOnTypingOrder(t *testing.T) {
	inOrder, late := New(), New()
	for _, r := range []*Register{inOrder, late} {
		must(t, r, received(India, "A", "1", 100000, "2026-11-01", "CA"), "2026-11-01")
	}
	must(t, inOrder, Event{Kind: KindDeposit, Cheque: "E1", Date: MustDate("2026-11-02")}, "2026-11-02")
	must(t, inOrder, Event{Kind: KindBounced, Cheque: "E1", Date: MustDate("2026-11-04"), Presented: MustDate("2026-11-02")}, "2026-11-04")
	must(t, inOrder, Event{Kind: KindDeposit, Cheque: "E1", Date: MustDate("2026-11-10")}, "2026-11-10")
	must(t, inOrder, Event{Kind: KindCleared, Cheque: "E1", Date: MustDate("2026-11-11")}, "2026-11-11")

	// Same facts, typed in a muddle on one day.
	must(t, late, Event{Kind: KindCleared, Cheque: "E1", Date: MustDate("2026-11-11")}, "2026-11-12")
	must(t, late, Event{Kind: KindDeposit, Cheque: "E1", Date: MustDate("2026-11-10")}, "2026-11-12")
	must(t, late, Event{Kind: KindBounced, Cheque: "E1", Date: MustDate("2026-11-04"), Presented: MustDate("2026-11-02")}, "2026-11-12")
	must(t, late, Event{Kind: KindDeposit, Cheque: "E1", Date: MustDate("2026-11-02")}, "2026-11-12")

	a, _ := inOrder.View("E1")
	b, _ := late.View("E1")
	if a.Status != StatusCleared || b.Status != a.Status || !b.StatusDate.Equal(a.StatusDate) || len(b.Bounces) != 1 || len(b.Presentations) != 2 {
		t.Fatalf("in order %s %s, typed late %s %s", a.Status, a.StatusDate, b.Status, b.StatusDate)
	}
}

func TestPartPaymentDoesNotSettleABounce(t *testing.T) {
	r := New()
	must(t, r, received(India, "A", "1", 100000, "2026-11-01", ""), "2026-11-01")
	must(t, r, Event{Kind: KindBounced, Cheque: "E1", Date: MustDate("2026-11-04"), Presented: MustDate("2026-11-02")}, "2026-11-04")
	must(t, r, Event{Kind: KindPaid, Cheque: "E1", Amount: 60000, Date: MustDate("2026-11-20")}, "2026-11-20")
	v, _ := r.View("E1")
	if v.Status != StatusBounced || !strings.Contains(strings.Join(v.Warnings, " "), "Only ₹600.00 of ₹1,000.00") {
		t.Fatalf("part payment: %s %v", v.Status, v.Warnings)
	}
	must(t, r, Event{Kind: KindPaid, Cheque: "E1", Amount: 40000, Date: MustDate("2026-11-25")}, "2026-11-25")
	if v, _ = r.View("E1"); v.Status != StatusSettled || v.StatusDate.String() != "2026-11-25" {
		t.Fatalf("full payment: %s %s", v.Status, v.StatusDate)
	}
}

// Trap 24: a corrected amount names the notice that went out at the old one.
func TestCorrectingTheAmountAfterANoticeIsFlagged(t *testing.T) {
	r := New()
	c := must(t, r, received(India, "A", "1", 100000, "2026-11-01", ""), "2026-11-01")
	must(t, r, Event{Kind: KindBounced, Cheque: c.ID, Date: MustDate("2026-11-04"), Presented: MustDate("2026-11-02")}, "2026-11-04")
	must(t, r, Event{Kind: KindNoticeSent, Cheque: c.ID, Mode: "speed-post", Date: MustDate("2026-11-06")}, "2026-11-06")
	fix := *c.Details
	fix.Amount = 110000
	must(t, r, Event{Kind: KindCorrect, Cheque: c.ID, Details: &fix, Reason: "misread"}, "2026-11-07")
	v, _ := r.View(c.ID)
	if !strings.Contains(strings.Join(v.Warnings, " "), "₹1,000.00; the amount is now ₹1,100.00") {
		t.Fatalf("no warning about the notice at the old amount: %v", v.Warnings)
	}
}

func TestEntriesThatCannotHappenAreRefused(t *testing.T) {
	r := New()
	must(t, r, issued(India, "Supplier", "9", 100, "2027-01-10", "CA"), "2026-12-20")
	must(t, r, received(India, "A", "1", 100, "2026-12-01", ""), "2026-12-20")
	bad := []Event{
		{Kind: KindDeposit, Cheque: "E1"},                        // you do not deposit your own cheque
		{Kind: KindNoticeSent, Cheque: "E2", Mode: "speed-post"}, // no bounce yet
		{Kind: KindBounced, Cheque: "E2"},                        // no presented date
		{Kind: KindBounced, Cheque: "E2", Presented: MustDate("2026-12-21"), Date: MustDate("2026-12-20")},
		{Kind: KindClosed, Cheque: "E2", Reason: "lost"}, // not a closing reason
		{Kind: KindBalance, Account: "CA", Amount: 100},  // no country
		{Kind: KindCheque, Details: &Details{Direction: Issued, Jurisdiction: India, Party: "X", Bank: "B", ChequeNo: "1", Amount: 1, ChequeDate: MustDate("2027-01-01")}}, // no account
		{Kind: "edit", Cheque: "E1"},
	}
	for _, e := range bad {
		if _, err := r.Append(e, at("2026-12-20"), false); err == nil {
			t.Errorf("accepted %+v", e)
		}
	}
	fix := *r.Events[0].Details
	fix.Direction = Received
	if _, err := r.Append(Event{Kind: KindCorrect, Cheque: "E1", Details: &fix, Reason: "x"}, at("2026-12-20"), false); err == nil {
		t.Error("a correction turned an issued cheque into a received one")
	}
}

func TestVoidedChequeLeavesEverythingButTheRegister(t *testing.T) {
	r := New()
	must(t, r, issued(India, "Supplier", "9", 100000, "2027-01-10", "CA"), "2026-12-20")
	must(t, r, Event{Kind: KindVoid, Target: "E1", Reason: "entered twice"}, "2026-12-20")
	v, _ := r.View("E1")
	if v.Status != StatusVoided || v.VoidReason != "entered twice" {
		t.Fatalf("%+v", v)
	}
	if n := len(Calendar(r.Views(), r.Params, r.Settings, MustDate("2026-12-20"))); n != 0 {
		t.Fatalf("voided cheque on the calendar (%d items)", n)
	}
	if _, err := r.Append(Event{Kind: KindCleared, Cheque: "E1"}, at("2026-12-20"), false); err == nil {
		t.Fatal("an entry on a voided cheque was accepted")
	}
}

func TestReplacedFiguresAreNotLeftConfirmed(t *testing.T) {
	r := New()
	r.Params.INNoticeDays = 0 // a figure no form could save: a hand-edited file
	r.Params.Confirmed = map[string]bool{"inNoticeDays": true, "inPayDays": true}
	r.Normalise()
	if r.Params.INNoticeDays != 30 || len(r.Params.Confirmed) != 0 {
		t.Fatalf("figures %d, confirmed %v: defaults put back must say DRAFT", r.Params.INNoticeDays, r.Params.Confirmed)
	}
}
