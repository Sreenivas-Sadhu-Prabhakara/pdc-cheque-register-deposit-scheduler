package pdc

import (
	"strings"
	"testing"
)

func step(t *testing.T, tl Timeline, key string) Step {
	t.Helper()
	for _, s := range tl.Steps {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("no step %q in %+v", key, tl.Steps)
	return Step{}
}

func bounced(t *testing.T, r *Register, c Event, memo, presented string) ChequeView {
	t.Helper()
	must(t, r, Event{Kind: KindBounced, Cheque: c.ID, Date: MustDate(memo), Presented: MustDate(presented), Reason: "funds insufficient"}, memo)
	v, _ := r.View(c.ID)
	return v
}

// Hand calculation: memo 21 Oct 2026; notice by 21 Oct + 30 = 20 Nov.
// Delivered 2 Nov; drawer pays by 2 Nov + 15 = 17 Nov; complaint from 18 Nov;
// file by 17 Nov + one calendar month = 17 Dec 2026.
func TestSection138TimelineMatchesHandCalculation(t *testing.T) {
	r := New()
	c := must(t, r, received(India, "A Traders", "000123", 4500000, "2026-10-15", "CA"), "2026-10-15")
	bounced(t, r, c, "2026-10-21", "2026-10-20")
	must(t, r, Event{Kind: KindNoticeSent, Cheque: c.ID, Mode: "speed-post", Tracking: "EX123", Date: MustDate("2026-10-28")}, "2026-10-28")

	v, _ := r.View(c.ID)
	tl := BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-11-01"))
	if got := step(t, tl, "notice"); got.Date.String() != "2026-11-20" || got.State != StepDone {
		t.Fatalf("notice step %+v", got)
	}
	// Before delivery is recorded the dates assume delivery on the day sent: the earliest, so the safe side.
	if got := step(t, tl, "complaint"); got.Date.String() != "2026-12-12" {
		t.Fatalf("assumed-service complaint date %s, want 2026-12-12", got.Date)
	}
	// But the earliest date is the wrong side for "can be filed from": it must
	// say the real date is later, and the drawer's days must not read as ended.
	tl = BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-11-20"))
	if got := step(t, tl, "cause"); got.Date.String() != "2026-11-13" || got.State != StepWarn || !strings.Contains(got.Note, "real date may be later") {
		t.Fatalf("filing-from date counted from the sending not marked as too early: %+v", got)
	}
	if got := step(t, tl, "pay"); got.State != StepWarn || strings.Contains(got.Note, "Ended") {
		t.Fatalf("drawer's days read as ended with no delivery recorded: %+v", got)
	}
	must(t, r, Event{Kind: KindNoticeDelivered, Cheque: c.ID, Proof: "Speed Post POD", Date: MustDate("2026-11-02")}, "2026-11-03")
	v, _ = r.View(c.ID)
	tl = BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-12-10"))
	if got := step(t, tl, "pay"); got.Date.String() != "2026-11-17" || got.State != StepInfo || got.Note != "Ended with no payment recorded." {
		t.Fatalf("pay by %+v", got)
	}
	if got := step(t, tl, "cause"); got.Date.String() != "2026-11-18" {
		t.Fatalf("cause of action %s", got.Date)
	}
	if got := step(t, tl, "complaint"); got.Date.String() != "2026-12-17" || got.State != StepSoon {
		t.Fatalf("complaint %+v", got)
	}
	if tl.Next != "File the complaint by" || !tl.Draft {
		t.Fatalf("next %q draft %v", tl.Next, tl.Draft)
	}
	if !strings.Contains(step(t, tl, "notice").Note, "₹45,000.00") || !strings.Contains(step(t, tl, "notice").Note, "Speed Post") {
		t.Fatal("notice step does not name the exact amount and Speed Post")
	}
	tl = BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-12-18"))
	if step(t, tl, "complaint").State != StepMissed || !strings.Contains(strings.Join(tl.Warnings, " "), "has passed") {
		t.Fatal("a passed complaint date is not shown as missed")
	}
}

// One calendar month, not 30 days, and a month-end clamp that lands on a Sunday.
func TestComplaintMonthClampsAndFlagsASunday(t *testing.T) {
	r := New()
	c := must(t, r, received(India, "A", "1", 100000, "2026-12-20", ""), "2026-12-20")
	bounced(t, r, c, "2027-01-05", "2027-01-04")
	must(t, r, Event{Kind: KindNoticeSent, Cheque: c.ID, Mode: "speed-post", Date: MustDate("2027-01-10")}, "2027-01-10")
	must(t, r, Event{Kind: KindNoticeDelivered, Cheque: c.ID, Date: MustDate("2027-01-16")}, "2027-01-16")
	v, _ := r.View(c.ID)
	tl := BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2027-01-20"))
	if got := step(t, tl, "complaint").Date.String(); got != "2027-02-28" {
		t.Fatalf("31 Jan + 1 month = %s, want 2027-02-28 (30 days would say 2 Mar)", got)
	}
	if !strings.Contains(strings.Join(tl.Warnings, " "), "Sunday") {
		t.Fatal("no Sunday warning")
	}
}

// Trap 15: a figure edited after the bounce must not move its deadlines silently.
func TestBounceKeepsTheFiguresItWasRecordedWith(t *testing.T) {
	r := New()
	c := must(t, r, received(India, "A", "1", 100000, "2026-10-15", ""), "2026-10-15")
	v := bounced(t, r, c, "2026-10-21", "2026-10-20")
	r.Params.INNoticeDays = 15
	tl := BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-10-22"))
	if got := step(t, tl, "notice").Date.String(); got != "2026-11-20" {
		t.Fatalf("an edited figure moved a recorded bounce's deadline to %s", got)
	}
	if len(tl.Differ) != 1 || !strings.Contains(tl.Differ[0], "uses 30, your settings now say 15") || !tl.Draft {
		t.Fatalf("difference not named: %v", tl.Differ)
	}
	must(t, r, Event{Kind: KindRefigure, Cheque: c.ID, Target: v.Bounces[0].EventID}, "2026-10-22")
	v, _ = r.View(c.ID)
	tl = BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-10-22"))
	if got := step(t, tl, "notice").Date.String(); got != "2026-11-05" || len(tl.Differ) != 0 {
		t.Fatalf("refigure: %s %v", got, tl.Differ)
	}
}

func TestConfirmingEveryFigureLiftsTheDraftStamp(t *testing.T) {
	r := New()
	c := must(t, r, received(Philippines, "B Store", "77", 100000, "2026-11-01", ""), "2026-11-01")
	v := bounced(t, r, c, "2026-11-10", "2026-11-09")
	r.Params.Confirmed = map[string]bool{"phBestEvidenceDays": true, "phStaleDays": true, "phPayBankingDays": true}
	tl := BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-11-11"))
	if !tl.Draft || len(tl.Unconfirmed) != 1 || tl.Unconfirmed[0] != "the bank-holiday list" {
		t.Fatalf("unconfirmed %v", tl.Unconfirmed)
	}
	r.Params.Confirmed[HolidaysKey] = true
	if tl = BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-11-11")); tl.Draft {
		t.Fatalf("still draft: %v %v", tl.Unconfirmed, tl.Differ)
	}
}

// BP 22: day 90 is the best-evidence date, not the end of the case.
func TestBP22LatePresentmentIsNotCalledALostCase(t *testing.T) {
	r := New()
	r.Params.PHHolidays = []Date{MustDate("2026-12-24"), MustDate("2026-12-25"), MustDate("2026-12-30"), MustDate("2026-12-31"), MustDate("2027-01-01")}
	c := must(t, r, received(Philippines, "B Store", "77", 8050000, "2026-09-01", "BDO"), "2026-09-01")
	bounced(t, r, c, "2026-12-07", "2026-12-05")
	must(t, r, Event{Kind: KindNoticeSent, Cheque: c.ID, Mode: "verified-email", Date: MustDate("2026-12-10")}, "2026-12-10")
	must(t, r, Event{Kind: KindNoticeSent, Cheque: c.ID, Mode: "personal", Sworn: true, Date: MustDate("2026-12-23")}, "2026-12-23")
	must(t, r, Event{Kind: KindNoticeDelivered, Cheque: c.ID, Date: MustDate("2026-12-23")}, "2026-12-23")
	v, _ := r.View(c.ID)
	tl := BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-12-28"))

	pres := step(t, tl, "presented")
	if pres.State != StepWarn || !strings.Contains(pres.Note, "2026-11-30") || !strings.Contains(pres.Note, "does not by itself end") {
		t.Fatalf("presented %+v", pres)
	}
	all := strings.ToLower(pres.Note + strings.Join(tl.Warnings, " "))
	for _, bad := range []string{"case is lost", "no longer applies", "too late to"} {
		if strings.Contains(all, bad) {
			t.Fatalf("timeline says %q", bad)
		}
	}
	if got := step(t, tl, "pay"); got.Date.String() != "2027-01-06" || !strings.Contains(got.Note, "2027-01-01") {
		t.Fatalf("five banking days from 23 Dec = %s (%s)", got.Date, got.Note)
	}
	w := strings.Join(tl.Warnings, " ")
	if !strings.Contains(w, "verified-email attempt of 2026-12-10 has no personal-service attempt") || !strings.Contains(w, "no sworn statement") {
		t.Fatalf("service warnings missing: %s", w)
	}
	if !strings.Contains(step(t, tl, "notice").Note, "not the notice") {
		t.Fatal("does not say the bank's message is not the notice")
	}
}

func TestDrawerSideTimelines(t *testing.T) {
	r := New()
	c := must(t, r, issued(India, "Supplier", "5", 250000, "2026-11-01", "CA"), "2026-11-01")
	must(t, r, Event{Kind: KindBounced, Cheque: c.ID, Date: MustDate("2026-11-03")}, "2026-11-03")
	v, _ := r.View(c.ID)
	tl := BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-11-04"))
	if tl.Role != "drawer" || step(t, tl, "pay").State != StepPending || !step(t, tl, "pay").Date.Zero() {
		t.Fatalf("%+v", tl)
	}
	must(t, r, Event{Kind: KindNoticeDelivered, Cheque: c.ID, Date: MustDate("2026-11-10")}, "2026-11-10")
	v, _ = r.View(c.ID)
	tl = BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-11-20"))
	if got := step(t, tl, "pay"); got.Date.String() != "2026-11-25" || got.State != StepSoon {
		t.Fatalf("pay by %+v", got)
	}
	must(t, r, Event{Kind: KindPaid, Cheque: c.ID, Amount: 250000, Date: MustDate("2026-11-21")}, "2026-11-21")
	v, _ = r.View(c.ID)
	tl = BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-11-30"))
	if !tl.Settled || step(t, tl, "pay").State != StepDone {
		t.Fatalf("settled %v %+v", tl.Settled, step(t, tl, "pay"))
	}
}

func TestHandoffSheetCarriesTheFactsAndTheDraftStamp(t *testing.T) {
	r := New()
	r.Settings.Business = "My Shop"
	c := must(t, r, received(India, "A Traders", "000123", 4500000, "2026-10-15", "CA"), "2026-10-15")
	v := bounced(t, r, c, "2026-10-21", "2026-10-20")
	tl := BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-10-22"))
	sh := Handoff(v, v.Bounces[0], tl, r.Settings)
	text := ""
	for _, row := range sh.Rows {
		text += row[0] + "=" + row[1] + "\n"
	}
	for _, want := range []string{"Payee=My Shop", "Drawer=A Traders", "Cheque number=000123", "Amount=₹45,000.00", "Return memo date=Wed 21 Oct 2026", "Presented through your account=CA"} {
		if !strings.Contains(text, want) {
			t.Errorf("sheet lacks %q:\n%s", want, text)
		}
	}
	if !sh.Draft || len(sh.DraftWhy) == 0 || !strings.Contains(strings.Join(sh.Notes, " "), "does not import") {
		t.Fatalf("draft %v notes %v", sh.Draft, sh.Notes)
	}
}

// A cheque that bounced, was deposited again and cleared has been paid: its
// bounce must not keep asking for a demand notice or a complaint.
func TestClearedOnRepresentationSettlesTheBounce(t *testing.T) {
	r := New()
	c := must(t, r, received(India, "A Traders", "000777", 4000000, "2026-12-01", "CA"), "2026-12-01")
	bounced(t, r, c, "2026-12-04", "2026-12-03")
	must(t, r, Event{Kind: KindDeposit, Cheque: c.ID, Account: "CA", Date: MustDate("2026-12-20")}, "2026-12-20")
	must(t, r, Event{Kind: KindCleared, Cheque: c.ID, Date: MustDate("2026-12-22")}, "2026-12-22")
	v, _ := r.View(c.ID)
	tl := BuildTimeline(v, v.Bounces[0], r.Params, r.Settings, MustDate("2026-12-29"))
	if !tl.Settled || !strings.Contains(tl.Next, "cleared") {
		t.Fatalf("a cheque cleared on re-presentation still reads as owed: settled %v, next %q", tl.Settled, tl.Next)
	}
	for _, st := range tl.Steps {
		if st.State == StepSoon || st.State == StepMissed {
			t.Errorf("step %q still %s after the cheque cleared", st.Label, st.State)
		}
	}
}
