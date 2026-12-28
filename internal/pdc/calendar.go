package pdc

import (
	"fmt"
	"sort"
)

// Window is when a received cheque can usefully be deposited.
type Window struct {
	From    Date   `json:"from"`    // the date on the cheque: not before
	BestBy  Date   `json:"bestBy"`  // Philippines: day 90, the best-evidence date
	LastDay Date   `json:"lastDay"` // India: end of validity; Philippines: day 180, last day before stale
	Basis   string `json:"basis"`
}

// DepositWindow works the window out from the cheque date and the figures.
func DepositWindow(d Details, p Params) Window {
	w := Window{From: d.ChequeDate}
	if d.Jurisdiction == India {
		w.LastDay = d.ChequeDate.AddMonths(p.INValidityMonths)
		w.Basis = fmt.Sprintf("valid %d months from its date (check current rules)", p.INValidityMonths)
	} else {
		w.BestBy = d.ChequeDate.AddDays(p.PHBestEvidenceDays)
		w.LastDay = d.ChequeDate.AddDays(p.PHStaleDays)
		w.Basis = fmt.Sprintf("BP 22 presumption if presented by day %d; stale after day %d by banking practice", p.PHBestEvidenceDays, p.PHStaleDays)
	}
	return w
}

// Calendar groups. Nothing outstanding ever drops off the calendar: a cheque
// whose date has passed without a deposit, or a deposit with no result, stays
// at the top until an entry says what happened to it.
const (
	GroupOverdue  = "overdue"  // needs action now: date passed, nothing recorded
	GroupToday    = "today"    // falls on the as-of date
	GroupSoon     = "soon"     // within WarnDays
	GroupLater    = "later"    // beyond
	GroupAwaiting = "awaiting" // deposited, no result yet
	GroupBounced  = "bounced"  // returned unpaid and not settled
)

// CalendarItem is one line on the deposit calendar.
type CalendarItem struct {
	Cheque     string    `json:"cheque"`
	Direction  Direction `json:"direction"`
	Party      string    `json:"party"`
	Bank       string    `json:"bank"`
	ChequeNo   string    `json:"chequeNo"`
	Amount     string    `json:"amount"`
	Account    string    `json:"account"`
	Date       Date      `json:"date"` // the day this line is about
	Group      string    `json:"group"`
	Action     string    `json:"action"`
	Window     *Window   `json:"window,omitempty"`
	Flags      []string  `json:"flags"`
	Status     Status    `json:"status"`
	ChequeDate Date      `json:"chequeDate"`
}

// Calendar lays out every outstanding cheque against asOf.
func Calendar(views []ChequeView, p Params, s Settings, asOf Date) []CalendarItem {
	out := []CalendarItem{}
	for _, v := range views {
		if !v.Outstanding() {
			continue
		}
		d := v.Details
		it := CalendarItem{Cheque: v.ID, Direction: d.Direction, Party: d.Party, Bank: d.Bank, ChequeNo: d.ChequeNo,
			Amount: Format(d.Amount, v.Currency), Account: d.Account, Flags: []string{}, Status: v.Status, ChequeDate: d.ChequeDate}
		group := func(day Date) string {
			switch n := asOf.DaysUntil(day); {
			case n < 0:
				return GroupOverdue
			case n == 0:
				return GroupToday
			case n <= s.WarnDays:
				return GroupSoon
			}
			return GroupLater
		}
		switch {
		case v.Status == StatusBounced:
			b := v.LatestBounce()
			it.Group, it.Date = GroupBounced, b.Memo
			it.Action = fmt.Sprintf("Returned unpaid on %s. Open its notice timeline under Bounces.", b.Memo)
		case d.Direction == Received && v.Status == StatusDeposited:
			last := v.Presentations[len(v.Presentations)-1]
			it.Group, it.Date, it.Account = GroupAwaiting, last.Date, v.DepositAccount()
			it.Action = fmt.Sprintf("Deposited on %s. No clearance or bounce recorded yet: check your statement and record what happened.", last.Date)
		case d.Direction == Received:
			w := DepositWindow(d, p)
			it.Window, it.Date = &w, w.From
			it.Group = group(w.From)
			if it.Group == GroupOverdue {
				// Past its date and still in the drawer: this is the line that must not be missed.
				it.Action = fmt.Sprintf("Dated %s and not deposited yet. Deposit it now.", w.From)
			} else {
				it.Action = fmt.Sprintf("Deposit on or after %s, not before: a bank may return a post-dated cheque presented early.", w.From)
			}
			if asOf.After(w.LastDay) {
				it.Group = GroupOverdue
				it.Flags = append(it.Flags, fmt.Sprintf("Past %s (%s). A bank may refuse it now: ask the drawer for a fresh cheque.", w.LastDay, w.Basis))
			} else if asOf.DaysUntil(w.LastDay) <= s.WarnDays {
				it.Flags = append(it.Flags, fmt.Sprintf("Last day %s (%s).", w.LastDay, w.Basis))
			}
			if d.Jurisdiction == Philippines && asOf.After(w.BestBy) && !asOf.After(w.LastDay) {
				it.Flags = append(it.Flags, fmt.Sprintf("Past day %d (%s). If it bounces now, BP 22 no longer presumes the drawer knew the account was short; that knowledge would have to be proved another way. The cheque is still worth depositing.", p.PHBestEvidenceDays, w.BestBy))
			} else if d.Jurisdiction == Philippines && !asOf.After(w.BestBy) {
				it.Flags = append(it.Flags, fmt.Sprintf("Deposit by %s (day %d) to keep the BP 22 presumption of knowledge if it bounces.", w.BestBy, p.PHBestEvidenceDays))
			}
			if d.Account == "" {
				it.Flags = append(it.Flags, "No deposit account given, so this money is not shown in any account's cover.")
			}
		default: // issued, not yet cleared
			hit := d.ChequeDate.AddDays(-s.FundsLeadDays)
			it.Date, it.Group = hit, group(hit)
			if it.Group == GroupOverdue {
				it.Action = fmt.Sprintf("Dated %s and not marked cleared. Check your statement: if it has cleared, record it; until then it is still counted against %s.", d.ChequeDate, d.Account)
			} else {
				it.Action = fmt.Sprintf("Can be presented from %s. Have %s in %s by then: with continuous cheque clearing it can be debited the same day.", d.ChequeDate, it.Amount, d.Account)
			}
		}
		out = append(out, it)
	}
	rank := map[string]int{GroupOverdue: 0, GroupBounced: 1, GroupToday: 2, GroupAwaiting: 3, GroupSoon: 4, GroupLater: 5}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Group] != rank[out[j].Group] {
			return rank[out[i].Group] < rank[out[j].Group]
		}
		return out[i].Date.Before(out[j].Date)
	})
	return out
}
