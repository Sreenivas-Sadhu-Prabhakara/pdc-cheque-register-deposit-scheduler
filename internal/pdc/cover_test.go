package pdc

import (
	"strings"
	"testing"
)

func coverOf(t *testing.T, r *Register, asOf, name string) AccountCover {
	t.Helper()
	for _, c := range Cover(r, r.Views(), MustDate(asOf)) {
		if Key(c.Name) == Key(name) {
			return c
		}
	}
	t.Fatalf("no cover for %q", name)
	return AccountCover{}
}

// Hand calculation. Balance ₹50,000 on 20 Dec. Issued ₹30,000 dated 24 Dec
// and ₹25,000 dated 28 Dec. Received ₹20,000 dated 26 Dec, not cleared.
// Safe line: 24 Dec 20,000; 28 Dec 20,000 - 25,000 = -5,000: short by ₹5,000.
// Hopeful line: 20,000 + 20,000 - 25,000 = 15,000: covered only if it clears.
func TestCoverIsShortOnMoneyAlreadyInEvenWhenAReceiptWouldSaveIt(t *testing.T) {
	r := New()
	must(t, r, Event{Kind: KindBalance, Account: "HDFC CA", Jurisdiction: India, Amount: 5000000, Date: MustDate("2026-12-20")}, "2026-12-20")
	must(t, r, issued(India, "Supplier 1", "11", 3000000, "2026-12-24", "HDFC CA"), "2026-12-20")
	must(t, r, issued(India, "Supplier 2", "12", 2500000, "2026-12-28", "hdfc-ca"), "2026-12-20")
	must(t, r, received(India, "Customer", "77", 2000000, "2026-12-26", "HDFC  CA"), "2026-12-20")
	c := coverOf(t, r, "2026-12-20", "HDFC CA")
	if c.Verdict != CoverIfReceipts || c.FirstShort.String() != "2026-12-28" || c.ShortBy != "₹5,000.00" {
		t.Fatalf("verdict %s, short %s by %s", c.Verdict, c.FirstShort, c.ShortBy)
	}
	if len(c.Spellings) != 2 {
		t.Fatalf("spellings not shown: %v", c.Spellings)
	}
	last := c.Days[len(c.Days)-1]
	if last.Safe != -500000 || last.Hopeful != 1500000 {
		t.Fatalf("28 Dec: safe %d hopeful %d", last.Safe, last.Hopeful)
	}
	// The receipt bounces: now short on both lines.
	must(t, r, Event{Kind: KindDeposit, Cheque: "E4", Date: MustDate("2026-12-26")}, "2026-12-26")
	must(t, r, Event{Kind: KindBounced, Cheque: "E4", Date: MustDate("2026-12-27"), Presented: MustDate("2026-12-26")}, "2026-12-27")
	if c = coverOf(t, r, "2026-12-27", "HDFC CA"); c.Verdict != CoverShort || !strings.Contains(c.Headline, "even if") {
		t.Fatalf("after the bounce: %s %s", c.Verdict, c.Headline)
	}
}

func TestCoverWithoutABalanceSaysNotChecked(t *testing.T) {
	r := New()
	must(t, r, issued(India, "Supplier", "11", 100, "2026-12-24", "SBI"), "2026-12-20")
	c := coverOf(t, r, "2026-12-20", "SBI")
	if c.Verdict != CoverUnchecked || !strings.HasPrefix(c.Headline, "Not checked") {
		t.Fatalf("%s %s", c.Verdict, c.Headline)
	}
	// A balance in the other currency is not this account's balance.
	must(t, r, Event{Kind: KindBalance, Account: "SBI", Jurisdiction: Philippines, Amount: 100000000, Date: MustDate("2026-12-20")}, "2026-12-20")
	for _, c := range Cover(r, r.Views(), MustDate("2026-12-20")) {
		if c.Currency == INR && c.Verdict != CoverUnchecked {
			t.Fatalf("a peso balance covered a rupee cheque: %+v", c)
		}
	}
}

func TestCoverCountsAnUnclearedOldChequeAndFlagsAStaleBalance(t *testing.T) {
	r := New()
	must(t, r, Event{Kind: KindBalance, Account: "CA", Jurisdiction: India, Amount: 100000, Date: MustDate("2026-12-10")}, "2026-12-10")
	must(t, r, issued(India, "Old", "1", 80000, "2026-12-05", "CA"), "2026-12-10")
	must(t, r, issued(India, "New", "2", 30000, "2026-12-22", "CA"), "2026-12-10")
	c := coverOf(t, r, "2026-12-20", "CA")
	if !c.BalanceStale || !strings.Contains(c.Basis[0], "more than 3 days ago") {
		t.Fatalf("stale balance not flagged: %v", c.Basis)
	}
	if c.Verdict != CoverShort || c.ShortBy != "₹100.00" || c.FirstShort.String() != "2026-12-22" {
		t.Fatalf("%s %s %s", c.Verdict, c.ShortBy, c.FirstShort)
	}
	if !strings.Contains(c.Days[0].Moves[0].Note, "dated before your balance date") {
		t.Fatalf("old cheque note: %+v", c.Days[0].Moves)
	}
	// Marked cleared on or before the balance date, it is already in the balance.
	must(t, r, Event{Kind: KindCleared, Cheque: "E2", Date: MustDate("2026-12-08")}, "2026-12-20")
	if c = coverOf(t, r, "2026-12-20", "CA"); c.Verdict != CoverCovered || !strings.Contains(c.Headline, "₹700.00") {
		t.Fatalf("%s %s", c.Verdict, c.Headline)
	}
}

func TestDebitsComeBeforeCreditsOnTheSameDayAndLeadDaysMoveDebitsEarlier(t *testing.T) {
	r := New()
	must(t, r, Event{Kind: KindBalance, Account: "CA", Jurisdiction: India, Amount: 1000, Date: MustDate("2026-12-20")}, "2026-12-20")
	must(t, r, issued(India, "S", "1", 5000, "2026-12-24", "CA"), "2026-12-20")
	must(t, r, received(India, "C", "2", 9000, "2026-12-24", "CA"), "2026-12-20")
	must(t, r, Event{Kind: KindDeposit, Cheque: "E3", Date: MustDate("2026-12-20")}, "2026-12-20")
	must(t, r, Event{Kind: KindCleared, Cheque: "E3", Date: MustDate("2026-12-24")}, "2026-12-24")
	c := coverOf(t, r, "2026-12-24", "CA")
	if c.Verdict != CoverShort || c.Days[0].Safe != -4000 {
		t.Fatalf("same-day credit hid the debit: %s %+v", c.Verdict, c.Days)
	}
	r.Settings.FundsLeadDays = 2
	if c = coverOf(t, r, "2026-12-24", "CA"); c.FirstShort.String() != "2026-12-22" {
		t.Fatalf("lead days: %s", c.FirstShort)
	}
}
