package pdc

import (
	"fmt"
	"time"
)

// Status is derived by replaying entries. It is never stored.
type Status string

const (
	StatusPending   Status = "pending"   // not yet presented
	StatusDeposited Status = "deposited" // presented, no result recorded
	StatusCleared   Status = "cleared"
	StatusBounced   Status = "bounced"
	StatusSettled   Status = "settled" // paid in full after a bounce
	StatusClosed    Status = "closed"
	StatusVoided    Status = "voided"
)

// Correction is one correction entry shown beside the original.
type Correction struct {
	EventID    string    `json:"eventId"`
	RecordedAt time.Time `json:"recordedAt"`
	Reason     string    `json:"reason"`
	Changes    []string  `json:"changes"`
	Voided     bool      `json:"voided"`
}

// Notice is one notice sent, attempted or delivered.
type Notice struct {
	EventID  string `json:"eventId"`
	Date     Date   `json:"date"`
	Mode     string `json:"mode,omitempty"`
	Account  string `json:"account,omitempty"`
	Tracking string `json:"tracking,omitempty"`
	Proof    string `json:"proof,omitempty"`
	Sworn    bool   `json:"sworn"`
	Note     string `json:"note,omitempty"`
	// AmountAtTime is the cheque amount on record when the notice went out,
	// so a later correction of the amount is visible against it.
	AmountAtTime Minor `json:"amountAtTime"`
}

// Payment is money paid by the drawer after a bounce.
type Payment struct {
	EventID string `json:"eventId"`
	Date    Date   `json:"date"`
	Amount  Minor  `json:"amount"`
}

// Bounce is one return memo and what followed it. Each return memo starts its
// own clock.
type Bounce struct {
	EventID     string    `json:"eventId"`
	Memo        Date      `json:"memo"`
	Presented   Date      `json:"presented"`
	Reason      string    `json:"reason"`
	Params      Params    `json:"params"`
	ParamsFrom  string    `json:"paramsFrom"` // the entry whose figures are in force for this bounce
	Sent        []Notice  `json:"sent"`
	Delivered   []Notice  `json:"delivered"`
	Payments    []Payment `json:"payments"`
	PaidTotal   Minor     `json:"paidTotal"`
	HandedOff   Date      `json:"handedOff"`
	HandoffNote string    `json:"handoffNote"`
}

// ChequeView is one cheque as the replay of its entries shows it now.
type ChequeView struct {
	ID            string       `json:"id"`
	Details       Details      `json:"details"`
	Currency      Currency     `json:"currency"`
	EnteredOn     Date         `json:"enteredOn"`
	RecordedAt    time.Time    `json:"recordedAt"`
	Status        Status       `json:"status"`
	StatusDate    Date         `json:"statusDate"`
	ClosedReason  string       `json:"closedReason,omitempty"`
	VoidReason    string       `json:"voidReason,omitempty"`
	Corrections   []Correction `json:"corrections"`
	Presentations []Notice     `json:"presentations"` // deposits: date and account
	Bounces       []Bounce     `json:"bounces"`
	Warnings      []string     `json:"warnings"`
	Entries       []string     `json:"entries"`
}

// Outstanding reports whether money is still expected to move on this cheque.
func (v ChequeView) Outstanding() bool {
	return v.Status == StatusPending || v.Status == StatusDeposited || v.Status == StatusBounced
}

// LatestBounce is the newest bounce, or nil.
func (v ChequeView) LatestBounce() *Bounce {
	if len(v.Bounces) == 0 {
		return nil
	}
	return &v.Bounces[len(v.Bounces)-1]
}

// DepositAccount is where a received cheque was, or will be, deposited.
func (v ChequeView) DepositAccount() string {
	if n := len(v.Presentations); n > 0 && v.Presentations[n-1].Account != "" {
		return v.Presentations[n-1].Account
	}
	return v.Details.Account
}

func diff(old, new Details) []string {
	var out []string
	add := func(what, a, b string) {
		if a != b {
			out = append(out, fmt.Sprintf("%s: %q → %q", what, a, b))
		}
	}
	add("party", old.Party, new.Party)
	add("bank", old.Bank, new.Bank)
	add("branch", old.Branch, new.Branch)
	add("cheque no.", old.ChequeNo, new.ChequeNo)
	add("amount", Format(old.Amount, old.Currency()), Format(new.Amount, new.Currency()))
	add("cheque date", old.ChequeDate.String(), new.ChequeDate.String())
	add("account", old.Account, new.Account)
	add("note", old.Note, new.Note)
	return out
}

// Views replays the register into one view per cheque, in the order entered.
// A bounce carries the figures stored with it, never the current ones.
func (r *Register) Views() []ChequeView {
	voided := r.voided()
	byID := map[string]*ChequeView{}
	var order []string
	amountNow := map[string]Minor{}

	// Pass 1, in the order written: details and corrections.
	for _, e := range r.Events {
		if e.Kind == KindCheque {
			v := &ChequeView{ID: e.ID, Details: *e.Details, Currency: e.Details.Currency(), EnteredOn: e.Date,
				RecordedAt: e.RecordedAt, Status: StatusPending, Corrections: []Correction{},
				Presentations: []Notice{}, Bounces: []Bounce{}, Warnings: []string{}, Entries: []string{}}
			if reason := voided[e.ID]; reason != "" {
				v.Status, v.VoidReason = StatusVoided, reason
			}
			byID[e.ID] = v
			order = append(order, e.ID)
			amountNow[e.ID] = e.Details.Amount
		}
		v := byID[e.Cheque]
		if v == nil {
			continue
		}
		v.Entries = append(v.Entries, e.ID)
		if e.Kind == KindCorrect {
			c := Correction{EventID: e.ID, RecordedAt: e.RecordedAt, Reason: e.Reason, Voided: voided[e.ID] != ""}
			c.Changes = diff(v.Details, *e.Details)
			if !c.Voided {
				v.Details = *e.Details
				amountNow[e.Cheque] = e.Details.Amount
			}
			v.Corrections = append(v.Corrections, c)
		}
		if e.Kind == KindNoticeSent && voided[e.ID] == "" {
			// remembered for pass 2: the amount on record when the notice went out
			amountNow[e.ID] = amountNow[e.Cheque]
		}
	}

	// Pass 2, in the order things happened: status.
	bounceAt := map[string]int{}
	for _, e := range sortedByDate(r.Events) {
		v := byID[e.Cheque]
		if v == nil || voided[e.ID] != "" || e.Kind == KindCheque || e.Kind == KindCorrect || e.Kind == KindVoid {
			continue
		}
		if v.Status == StatusVoided {
			continue
		}
		after := func(what string) {
			if v.Status == StatusClosed || v.Status == StatusSettled {
				v.Warnings = append(v.Warnings, fmt.Sprintf("A %s is recorded on %s, after the cheque was already %s on %s. Check the dates.", what, e.Date, v.Status, v.StatusDate))
			}
		}
		bounce := func() *Bounce {
			if i, ok := bounceAt[e.Target]; ok {
				return &v.Bounces[i]
			}
			v.Warnings = append(v.Warnings, fmt.Sprintf("Entry %s refers to bounce %s, which is voided or missing.", e.ID, e.Target))
			return nil
		}
		switch e.Kind {
		case KindDeposit:
			after("deposit")
			if v.Status == StatusCleared {
				v.Warnings = append(v.Warnings, fmt.Sprintf("A deposit is recorded on %s after the cheque cleared on %s.", e.Date, v.StatusDate))
			}
			if e.Date.Before(v.Details.ChequeDate) {
				v.Warnings = append(v.Warnings, fmt.Sprintf("Deposited on %s, before the date on the cheque (%s). A bank may return a post-dated cheque presented early, and it then shows as a bounce.", e.Date, v.Details.ChequeDate))
			}
			v.Presentations = append(v.Presentations, Notice{EventID: e.ID, Date: e.Date, Account: e.Account})
			v.Status, v.StatusDate = StatusDeposited, e.Date
		case KindCleared:
			after("clearance")
			v.Status, v.StatusDate = StatusCleared, e.Date
		case KindBounced:
			after("bounce")
			b := Bounce{EventID: e.ID, Memo: e.Date, Presented: e.Presented, Reason: e.Reason, ParamsFrom: e.ID,
				Sent: []Notice{}, Delivered: []Notice{}, Payments: []Payment{}}
			if e.Params != nil {
				b.Params = *e.Params
			}
			bounceAt[e.ID] = len(v.Bounces)
			v.Bounces = append(v.Bounces, b)
			v.Status, v.StatusDate = StatusBounced, e.Date
		case KindNoticeSent:
			if b := bounce(); b != nil {
				b.Sent = append(b.Sent, Notice{EventID: e.ID, Date: e.Date, Mode: e.Mode, Tracking: e.Tracking, Sworn: e.Sworn, Note: e.Note, AmountAtTime: amountNow[e.ID]})
			}
		case KindNoticeDelivered:
			if b := bounce(); b != nil {
				b.Delivered = append(b.Delivered, Notice{EventID: e.ID, Date: e.Date, Proof: e.Proof, Note: e.Note})
			}
		case KindPaid:
			if b := bounce(); b != nil {
				b.Payments = append(b.Payments, Payment{EventID: e.ID, Date: e.Date, Amount: e.Amount})
				b.PaidTotal += e.Amount
			}
		case KindHandoff:
			if b := bounce(); b != nil {
				b.HandedOff, b.HandoffNote = e.Date, e.Note
			}
		case KindRefigure:
			if b := bounce(); b != nil && e.Params != nil {
				b.Params, b.ParamsFrom = *e.Params, e.ID
			}
		case KindClosed:
			after("closure")
			v.Status, v.StatusDate, v.ClosedReason = StatusClosed, e.Date, e.Reason
		}
	}

	out := make([]ChequeView, 0, len(order))
	for _, id := range order {
		v := byID[id]
		// A bounce is settled only when the whole cheque amount has been paid
		// against the newest bounce; a part-payment leaves it bounced.
		if b := v.LatestBounce(); b != nil && v.Status == StatusBounced && b.PaidTotal > 0 {
			if b.PaidTotal >= v.Details.Amount {
				v.Status = StatusSettled
				v.StatusDate = b.Payments[len(b.Payments)-1].Date
			} else {
				v.Warnings = append(v.Warnings, fmt.Sprintf("Only %s of %s has been paid since the bounce. It stays open until the whole amount is paid.",
					Format(b.PaidTotal, v.Currency), Format(v.Details.Amount, v.Currency)))
			}
		}
		for _, b := range v.Bounces {
			for _, n := range b.Sent {
				if n.AmountAtTime != v.Details.Amount {
					v.Warnings = append(v.Warnings, fmt.Sprintf("The notice of %s (%s) went out when the amount on record was %s; the amount is now %s after a correction. A notice must demand the cheque amount: check what that notice said.",
						n.Date, n.EventID, Format(n.AmountAtTime, v.Currency), Format(v.Details.Amount, v.Currency)))
				}
			}
		}
		out = append(out, *v)
	}
	return out
}

// View returns one cheque's view.
func (r *Register) View(id string) (ChequeView, bool) {
	for _, v := range r.Views() {
		if v.ID == id {
			return v, true
		}
	}
	return ChequeView{}, false
}
