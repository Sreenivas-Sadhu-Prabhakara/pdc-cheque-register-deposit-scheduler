package pdc

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Movement is one expected debit or credit on an account.
type Movement struct {
	Cheque   string `json:"cheque"`
	Date     Date   `json:"date"`
	Amount   Minor  `json:"amount"` // negative for a debit
	Label    string `json:"label"`
	Expected bool   `json:"expected"` // a credit not yet cleared: counted only in the hopeful line
	Note     string `json:"note,omitempty"`
}

// CoverDay is the account on one day with movements.
type CoverDay struct {
	Date       Date       `json:"date"`
	Moves      []Movement `json:"moves"`
	Safe       Minor      `json:"safe"`    // after debits, counting only money already cleared
	Hopeful    Minor      `json:"hopeful"` // also counting received cheques not yet cleared
	SafeFmt    string     `json:"safeFmt"`
	HopefulFmt string     `json:"hopefulFmt"`
	Short      bool       `json:"short"`
}

// Verdicts. "covered" is never printed bare: it always comes with the
// balance, its date and what was and was not counted.
const (
	CoverShort      = "short"       // short on recorded money alone
	CoverIfReceipts = "if-receipts" // covered only if received cheques clear in time
	CoverCovered    = "covered"
	CoverUnchecked  = "unchecked" // no balance recorded: cannot say
)

// AccountCover is the overdraw check for one of your accounts.
type AccountCover struct {
	Key          string     `json:"key"`
	Name         string     `json:"name"`
	Spellings    []string   `json:"spellings"` // every way the account was typed, when more than one
	Currency     Currency   `json:"currency"`
	Balance      string     `json:"balance"`
	BalanceDate  Date       `json:"balanceDate"`
	BalanceStale bool       `json:"balanceStale"`
	Verdict      string     `json:"verdict"`
	Headline     string     `json:"headline"`
	Basis        []string   `json:"basis"`
	FirstShort   Date       `json:"firstShort"`
	ShortBy      string     `json:"shortBy"`
	ShortCheques []string   `json:"shortCheques"`
	Days         []CoverDay `json:"days"`
}

type balanceEntry struct {
	date Date
	seq  int
	amt  Minor
	name string
}

// Cover projects every account you have named, day by day, from its latest
// recorded balance.
//
// It is built to err towards a warning. A debit is placed on the cheque date
// itself (less any lead days you set), because since 4 October 2025 Indian
// cheques clear continuously through the day and the payee may present on
// that date; no float is assumed. An issued cheque whose date is before the
// balance date but is not marked cleared is counted again, since the tool
// cannot know it is already in the balance. On a day with both, debits go
// first. A received cheque not yet cleared is counted only in the hopeful
// line: the safe line, which decides the verdict, counts money already in.
func Cover(r *Register, views []ChequeView, asOf Date) []AccountCover {
	voided := r.voided()
	type acct struct {
		c     AccountCover
		bal   *balanceEntry
		moves []Movement
		names []string
	}
	accts := map[string]*acct{}
	get := func(name string, cur Currency) *acct {
		k := Key(name) + "|" + string(cur)
		a := accts[k]
		if a == nil {
			a = &acct{c: AccountCover{Key: k, Name: name, Currency: cur}}
			accts[k] = a
		}
		if !slices.Contains(a.names, name) {
			a.names = append(a.names, name)
		}
		return a
	}
	for _, e := range r.Events {
		if e.Kind != KindBalance || voided[e.ID] != "" {
			continue
		}
		a := get(e.Account, e.Jurisdiction.Currency())
		if a.bal == nil || e.Date.After(a.bal.date) || (e.Date.Equal(a.bal.date) && e.Seq > a.bal.seq) {
			a.bal = &balanceEntry{date: e.Date, seq: e.Seq, amt: e.Amount, name: e.Account}
		}
	}
	type pending struct {
		a *acct
		v ChequeView
	}
	var todo []pending
	for _, v := range views {
		if v.Status == StatusVoided {
			continue
		}
		name := v.Details.Account
		if v.Details.Direction == Received {
			name = v.DepositAccount()
		}
		if Key(name) == "" {
			continue // shown on the calendar as having no account
		}
		todo = append(todo, pending{get(name, v.Currency), v})
	}
	for _, t := range todo {
		a, v, d := t.a, t.v, t.v.Details
		var balDate Date
		if a.bal != nil {
			balDate = a.bal.date
		}
		label := fmt.Sprintf("%s cheque %s, %s", map[Direction]string{Received: "from", Issued: "to"}[d.Direction]+" "+d.Party, d.ChequeNo, Format(d.Amount, v.Currency))
		if d.Direction == Issued {
			switch v.Status {
			case StatusPending, StatusBounced:
				day := d.ChequeDate.AddDays(-r.Settings.FundsLeadDays)
				note := ""
				if v.Status == StatusBounced {
					day, note = Later(asOf, balDate), "bounced and not settled: the payee can present it again"
				} else if !balDate.Zero() && day.Before(balDate) {
					note = "dated before your balance date and not marked cleared: counted in case it has not been debited yet"
				}
				a.moves = append(a.moves, Movement{Cheque: v.ID, Date: Later(day, balDate), Amount: -d.Amount, Label: label, Note: note})
			case StatusCleared:
				if v.StatusDate.After(balDate) {
					a.moves = append(a.moves, Movement{Cheque: v.ID, Date: v.StatusDate, Amount: -d.Amount, Label: label, Note: "cleared after your balance date"})
				}
			}
			continue
		}
		switch v.Status {
		case StatusCleared:
			if v.StatusDate.After(balDate) {
				a.moves = append(a.moves, Movement{Cheque: v.ID, Date: v.StatusDate, Amount: d.Amount, Label: label, Note: "cleared after your balance date"})
			}
		case StatusPending, StatusDeposited:
			w := DepositWindow(d, r.Params)
			day := Later(d.ChequeDate, asOf)
			if v.Status == StatusDeposited {
				day = Later(v.StatusDate, d.ChequeDate)
			}
			if v.Status == StatusPending && asOf.After(w.LastDay) {
				continue // past validity: not money anyone should plan on
			}
			a.moves = append(a.moves, Movement{Cheque: v.ID, Date: Later(day, balDate), Amount: d.Amount, Label: label, Expected: true, Note: "not cleared yet"})
		}
	}

	out := []AccountCover{}
	for _, a := range accts {
		c := a.c
		c.Basis, c.ShortCheques = []string{}, []string{}
		if len(a.names) > 1 {
			c.Spellings = a.names
		}
		hasDebit := false
		for _, m := range a.moves {
			if m.Amount < 0 {
				hasDebit = true
			}
		}
		if a.bal == nil {
			if !hasDebit {
				continue // only incoming money and no balance: nothing to warn about
			}
			c.Verdict = CoverUnchecked
			c.Headline = fmt.Sprintf("Not checked: no balance recorded for %s. Enter today's balance from your statement or passbook.", c.Name)
			c.Days = project(0, a.moves, false, c.Currency)
			out = append(out, c)
			continue
		}
		c.Name = a.bal.name
		c.Balance, c.BalanceDate = Format(a.bal.amt, c.Currency), a.bal.date
		c.BalanceStale = a.bal.date.DaysUntil(asOf) > r.Settings.BalanceStaleDays
		c.Days = project(a.bal.amt, a.moves, true, c.Currency)
		var debits, expected Minor
		for _, m := range a.moves {
			if m.Amount < 0 {
				debits -= m.Amount
			} else if m.Expected {
				expected += m.Amount
			}
		}
		c.Basis = []string{
			fmt.Sprintf("Starts from your balance of %s recorded for %s.", c.Balance, c.BalanceDate),
			fmt.Sprintf("Takes off %s in issued cheques not marked cleared, each on the date it can be presented.", Format(debits, c.Currency)),
			fmt.Sprintf("Does not count %s in received cheques not yet cleared; the hopeful column does.", Format(expected, c.Currency)),
			"Knows nothing about any other payment, standing instruction, charge or deposit on this account.",
		}
		if c.BalanceStale {
			c.Basis = append([]string{fmt.Sprintf("Your balance is from %s, more than %d days ago. Anything since then is not seen. Enter a fresh one.", c.BalanceDate, r.Settings.BalanceStaleDays)}, c.Basis...)
		}
		safeShort, hopeShort := -1, -1
		for i, day := range c.Days {
			if day.Safe < 0 && safeShort < 0 {
				safeShort = i
			}
			if day.Hopeful < 0 && hopeShort < 0 {
				hopeShort = i
			}
		}
		switch {
		case safeShort >= 0:
			day := c.Days[safeShort]
			c.Verdict, c.FirstShort, c.ShortBy = CoverShort, day.Date, Format(-day.Safe, c.Currency)
			for _, m := range day.Moves {
				if m.Amount < 0 {
					c.ShortCheques = append(c.ShortCheques, m.Cheque)
				}
			}
			if hopeShort < 0 {
				c.Headline = fmt.Sprintf("Short by %s on %s on money already in the account. It is covered only if every received cheque counted in the hopeful column clears in time.", c.ShortBy, day.Date)
				c.Verdict = CoverIfReceipts
			} else {
				c.Headline = fmt.Sprintf("Short by %s on %s, even if every received cheque clears.", c.ShortBy, day.Date)
			}
		default:
			c.Verdict = CoverCovered
			low := a.bal.amt
			for _, day := range c.Days {
				low = min(low, day.Safe)
			}
			c.Headline = fmt.Sprintf("On the money recorded, the lowest this account reaches is %s. Read what this counts below.", Format(low, c.Currency))
		}
		out = append(out, c)
	}
	rank := map[string]int{CoverShort: 0, CoverUnchecked: 1, CoverIfReceipts: 2, CoverCovered: 3}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Verdict] != rank[out[j].Verdict] {
			return rank[out[i].Verdict] < rank[out[j].Verdict]
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// project walks the movements in date order, debits before credits on a day.
func project(start Minor, moves []Movement, known bool, cur Currency) []CoverDay {
	sort.SliceStable(moves, func(i, j int) bool {
		if !moves[i].Date.Equal(moves[j].Date) {
			return moves[i].Date.Before(moves[j].Date)
		}
		return moves[i].Amount < moves[j].Amount
	})
	days := []CoverDay{}
	safe, hopeful := start, start
	for i := 0; i < len(moves); {
		day := CoverDay{Date: moves[i].Date}
		var credSafe, credHope Minor
		for ; i < len(moves) && moves[i].Date.Equal(day.Date); i++ {
			m := moves[i]
			day.Moves = append(day.Moves, m)
			switch {
			case m.Amount < 0:
				safe += m.Amount
				hopeful += m.Amount
			case m.Expected:
				credHope += m.Amount
			default:
				credSafe += m.Amount
			}
		}
		// The low point of the day is after its debits and before its credits.
		day.Short = known && safe < 0
		day.Safe, day.Hopeful = safe, hopeful
		day.SafeFmt, day.HopefulFmt = Format(safe, cur), Format(hopeful, cur)
		safe += credSafe
		hopeful += credSafe + credHope
		days = append(days, day)
	}
	return days
}
