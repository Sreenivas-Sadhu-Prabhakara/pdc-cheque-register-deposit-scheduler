package pdc

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Direction says which side of the cheque the business is on.
type Direction string

const (
	Received Direction = "received" // a customer's cheque in your drawer: you are the payee
	Issued   Direction = "issued"   // your own cheque in someone else's drawer: you are the drawer
)

// Details are the facts printed on a cheque, plus the account of yours it
// moves money in or out of.
type Details struct {
	Direction    Direction    `json:"direction"`
	Jurisdiction Jurisdiction `json:"jurisdiction"`
	Party        string       `json:"party"` // the drawer of a received cheque, the payee of an issued one
	Bank         string       `json:"bank"`  // the bank the cheque is drawn on
	Branch       string       `json:"branch"`
	ChequeNo     string       `json:"chequeNo"`
	Amount       Minor        `json:"amount"`
	ChequeDate   Date         `json:"chequeDate"`
	Account      string       `json:"account"` // yours: deposited into (received) or drawn on (issued)
	Note         string       `json:"note"`
}

func (d Details) Currency() Currency { return d.Jurisdiction.Currency() }

func (d Details) tidy() Details {
	for _, s := range []*string{&d.Party, &d.Bank, &d.Branch, &d.ChequeNo, &d.Account, &d.Note} {
		*s = strings.Join(strings.Fields(*s), " ")
	}
	return d
}

func (d Details) validate() error {
	switch {
	case d.Direction != Received && d.Direction != Issued:
		return fmt.Errorf("say whether the cheque was received or issued")
	case !d.Jurisdiction.Valid():
		return fmt.Errorf("say whether the cheque is drawn in India or the Philippines")
	case d.Party == "":
		if d.Direction == Received {
			return fmt.Errorf("enter who gave you the cheque (the drawer)")
		}
		return fmt.Errorf("enter who the cheque is made out to (the payee)")
	case d.Bank == "":
		return fmt.Errorf("enter the bank the cheque is drawn on")
	case d.ChequeNo == "":
		return fmt.Errorf("enter the cheque number")
	case d.Amount <= 0:
		return fmt.Errorf("enter the amount on the cheque")
	case d.Amount > maxMinor:
		return fmt.Errorf("that amount looks like a typing error; check it")
	case d.ChequeDate.Zero():
		return fmt.Errorf("enter the date written on the cheque")
	case d.Direction == Issued && d.Account == "":
		return fmt.Errorf("enter which of your bank accounts the cheque is drawn on, or the overdraw check cannot see it")
	}
	return nil
}

// Key folds case, spaces and punctuation away, so "HDFC CA-01" and
// "hdfc ca 01" are one account and "000123" and "000 123" one cheque number.
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Kind is what an entry records. The register is append-only: there is no
// edit and no delete, only new entries, and a mistake is put right by a
// correct or void entry that names the one it supersedes.
type Kind string

const (
	KindCheque          Kind = "cheque"           // a cheque is entered
	KindCorrect         Kind = "correct"          // its details are corrected
	KindDeposit         Kind = "deposit"          // a received cheque is presented to your bank
	KindCleared         Kind = "cleared"          // the money moved
	KindBounced         Kind = "bounced"          // the bank returned it unpaid (return memo)
	KindNoticeSent      Kind = "notice-sent"      // you sent or attempted the written notice (received cheques)
	KindNoticeDelivered Kind = "notice-delivered" // the drawer received the notice (proof of delivery)
	KindPaid            Kind = "paid"             // the drawer paid after the bounce
	KindClosed          Kind = "closed"           // replaced, cancelled, stopped or returned
	KindHandoff         Kind = "handoff"          // handed to an advocate or lawyer
	KindRefigure        Kind = "refigure"         // a bounce is re-read under the current figures
	KindBalance         Kind = "balance"          // your account balance on a date
	KindVoid            Kind = "void"             // an entry made in error
)

// ClosedReasons are the ways a cheque leaves the register without clearing.
var ClosedReasons = []string{"replaced", "cancelled", "stop-payment", "returned"}

// NoticeModes are the ways of serving the written notice, by jurisdiction.
// India: Registered Post merged into Speed Post on 1 September 2025.
// Philippines: Carlos v. People (2026), as reported, has personal service
// tried first, then registered mail or verified e-mail or chat.
var NoticeModes = map[Jurisdiction][]string{
	India:       {"speed-post", "courier", "hand-delivery", "email", "whatsapp", "other"},
	Philippines: {"personal", "registered-mail", "verified-email", "verified-chat", "other"},
}

// Event is one line of the register. RecordedAt is the machine's clock when
// the line was written and cannot be supplied by the user; Date is the day
// the user says the thing happened. They are separate on purpose.
type Event struct {
	Seq          int          `json:"seq"`
	ID           string       `json:"id"`
	Kind         Kind         `json:"kind"`
	RecordedAt   time.Time    `json:"recordedAt"`
	Date         Date         `json:"date"`
	Cheque       string       `json:"cheque,omitempty"`
	Target       string       `json:"target,omitempty"`
	Details      *Details     `json:"details,omitempty"`
	Account      string       `json:"account,omitempty"`
	Amount       Minor        `json:"amount,omitempty"`
	Jurisdiction Jurisdiction `json:"jurisdiction,omitempty"`
	Presented    Date         `json:"presented"`
	Reason       string       `json:"reason,omitempty"`
	Mode         string       `json:"mode,omitempty"`
	Tracking     string       `json:"tracking,omitempty"`
	Proof        string       `json:"proof,omitempty"`
	Sworn        bool         `json:"sworn,omitempty"`
	Note         string       `json:"note,omitempty"`
	Params       *Params      `json:"params,omitempty"`
}

// Settings are the tool's own conventions, not law.
type Settings struct {
	Business            string       `json:"business"`
	DefaultJurisdiction Jurisdiction `json:"defaultJurisdiction"`
	WarnDays            int          `json:"warnDays"`         // how far ahead "soon" reaches
	BalanceStaleDays    int          `json:"balanceStaleDays"` // a balance older than this is flagged
	FundsLeadDays       int          `json:"fundsLeadDays"`    // have funds this many days before the cheque date
}

func DefaultSettings() Settings {
	return Settings{DefaultJurisdiction: India, WarnDays: 7, BalanceStaleDays: 3, FundsLeadDays: 0}
}

func (s Settings) Validate() error {
	switch {
	case !s.DefaultJurisdiction.Valid():
		return fmt.Errorf("choose India or the Philippines as the default")
	case s.WarnDays < 0 || s.WarnDays > 120:
		return fmt.Errorf("warn days must be between 0 and 120")
	case s.BalanceStaleDays < 0 || s.BalanceStaleDays > 60:
		return fmt.Errorf("balance age must be between 0 and 60 days")
	case s.FundsLeadDays < 0 || s.FundsLeadDays > 30:
		return fmt.Errorf("funds lead time must be between 0 and 30 days")
	}
	return nil
}

// Register is everything in the data file.
type Register struct {
	Version  int      `json:"version"`
	Settings Settings `json:"settings"`
	Params   Params   `json:"params"`
	Events   []Event  `json:"events"`
}

func New() *Register {
	return &Register{Version: 1, Settings: DefaultSettings(), Params: DefaultParams(), Events: []Event{}}
}

// Normalise fills what an older or hand-edited file may lack.
func (r *Register) Normalise() {
	if r.Version == 0 {
		r.Version = 1
	}
	if r.Events == nil {
		r.Events = []Event{}
	}
	if !r.Settings.DefaultJurisdiction.Valid() {
		r.Settings.DefaultJurisdiction = India
	}
	if r.Params.Validate() != nil {
		// Missing or impossible figures are replaced by the defaults, and the
		// defaults were never confirmed: keeping old ticks would hide the DRAFT.
		r.Params = DefaultParams()
	}
	r.Params = r.Params.Tidy()
}

// DuplicateError is returned when a cheque looks like one already entered.
// The caller may append again with allowDuplicate set, having seen it.
type DuplicateError struct{ Existing string }

func (e DuplicateError) Error() string {
	return "this looks like a cheque already on the register: " + e.Existing + ". If it really is a different cheque, record it anyway."
}

func (r *Register) find(id string) (Event, bool) {
	for _, e := range r.Events {
		if e.ID == id {
			return e, true
		}
	}
	return Event{}, false
}

func (r *Register) voided() map[string]string {
	out := map[string]string{}
	for _, e := range r.Events {
		if e.Kind == KindVoid {
			out[e.Target] = e.Reason
		}
	}
	return out
}

// latestBounce is the bounce a notice or payment refers to when none is named.
func (r *Register) latestBounce(cheque string, voided map[string]string) (Event, bool) {
	var best Event
	found := false
	for _, e := range r.Events {
		if e.Kind != KindBounced || e.Cheque != cheque || voided[e.ID] != "" {
			continue
		}
		if !found || e.Date.After(best.Date) || (e.Date.Equal(best.Date) && e.Seq > best.Seq) {
			best, found = e, true
		}
	}
	return best, found
}

// Append validates one new entry, stamps it, and adds it to the end. It never
// changes or removes an entry already there.
func (r *Register) Append(in Event, now time.Time, allowDuplicate bool) (Event, error) {
	today := NewDate(now.Year(), now.Month(), now.Day())
	voided := r.voided()
	ev := Event{Kind: in.Kind, Date: in.Date, Note: strings.TrimSpace(in.Note), Reason: strings.TrimSpace(in.Reason)}
	if ev.Date.Zero() {
		ev.Date = today // taken now, at the moment of entry
	}
	if ev.Date.After(today) {
		return Event{}, fmt.Errorf("%s has not happened yet: an entry records something that has happened", ev.Date)
	}

	var cheque Details
	if in.Kind != KindBalance && in.Kind != KindVoid {
		id := in.Cheque
		if in.Kind == KindCheque {
			id = ""
		}
		if id != "" {
			first, ok := r.find(id)
			if !ok || first.Kind != KindCheque {
				return Event{}, fmt.Errorf("there is no cheque %q on the register", id)
			}
			if voided[id] != "" {
				return Event{}, fmt.Errorf("cheque %s was voided as entered in error; enter the cheque again instead", id)
			}
			cheque = r.currentDetails(id)
			ev.Cheque = id
		} else if in.Kind != KindCheque {
			return Event{}, fmt.Errorf("say which cheque this is for")
		}
	}

	needBounce := func() error {
		target := in.Target
		if target == "" {
			b, ok := r.latestBounce(ev.Cheque, voided)
			if !ok {
				return fmt.Errorf("record the bounce (the bank's return memo) first")
			}
			target = b.ID
		}
		b, ok := r.find(target)
		if !ok || b.Kind != KindBounced || b.Cheque != ev.Cheque || voided[target] != "" {
			return fmt.Errorf("%q is not a bounce recorded for this cheque", target)
		}
		if ev.Date.Before(b.Date) {
			return fmt.Errorf("%s is before the return memo of %s that it follows", ev.Date, b.Date)
		}
		ev.Target = target
		return nil
	}

	switch in.Kind {
	case KindCheque, KindCorrect:
		if in.Details == nil {
			return Event{}, fmt.Errorf("enter the cheque's details")
		}
		d := in.Details.tidy()
		if err := d.validate(); err != nil {
			return Event{}, err
		}
		if in.Kind == KindCorrect {
			if ev.Reason == "" {
				return Event{}, fmt.Errorf("say why the details are being corrected; the correction is kept beside the original")
			}
			if d.Direction != cheque.Direction || d.Jurisdiction != cheque.Jurisdiction {
				return Event{}, fmt.Errorf("a correction cannot change whether a cheque was received or issued, or its country: void it and enter it again")
			}
		}
		if !allowDuplicate {
			if dup := r.duplicateOf(d, ev.Cheque, voided); dup != "" {
				return Event{}, DuplicateError{Existing: dup}
			}
		}
		ev.Details = &d
	case KindDeposit:
		if cheque.Direction != Received {
			return Event{}, fmt.Errorf("only a cheque you received is deposited; your own cheque is presented by the payee")
		}
		ev.Account = strings.Join(strings.Fields(in.Account), " ")
	case KindCleared:
	case KindBounced:
		ev.Presented = in.Presented
		if ev.Presented.Zero() {
			if cheque.Direction == Received {
				return Event{}, fmt.Errorf("enter the date the cheque was presented; the return memo shows it")
			}
			ev.Presented = ev.Date
		}
		if ev.Presented.After(ev.Date) {
			return Event{}, fmt.Errorf("the cheque cannot have been presented on %s, after the return memo of %s", ev.Presented, ev.Date)
		}
		snap := r.Params.Snapshot()
		ev.Params = &snap
	case KindNoticeSent:
		if cheque.Direction != Received {
			return Event{}, fmt.Errorf("the notice is sent by the payee; for your own cheque record when you received a notice")
		}
		if err := needBounce(); err != nil {
			return Event{}, err
		}
		ev.Mode = in.Mode
		if !slices.Contains(NoticeModes[cheque.Jurisdiction], ev.Mode) {
			return Event{}, fmt.Errorf("choose how the notice was sent")
		}
		ev.Tracking = strings.TrimSpace(in.Tracking)
		ev.Sworn = in.Sworn
	case KindNoticeDelivered:
		if err := needBounce(); err != nil {
			return Event{}, err
		}
		ev.Proof = strings.TrimSpace(in.Proof)
	case KindPaid:
		if err := needBounce(); err != nil {
			return Event{}, err
		}
		if in.Amount <= 0 {
			return Event{}, fmt.Errorf("enter the amount the drawer paid")
		}
		ev.Amount = in.Amount
	case KindClosed:
		if !slices.Contains(ClosedReasons, ev.Reason) {
			return Event{}, fmt.Errorf("say why the cheque is closed: %s", strings.Join(ClosedReasons, ", "))
		}
	case KindHandoff:
		if err := needBounce(); err != nil {
			return Event{}, err
		}
	case KindRefigure:
		if in.Target == "" {
			return Event{}, fmt.Errorf("say which bounce to re-read")
		}
		if err := needBounce(); err != nil {
			return Event{}, err
		}
		ev.Date = today
		snap := r.Params.Snapshot()
		ev.Params = &snap
	case KindBalance:
		ev.Account = strings.Join(strings.Fields(in.Account), " ")
		if Key(ev.Account) == "" {
			return Event{}, fmt.Errorf("enter which account this balance is for")
		}
		if !in.Jurisdiction.Valid() {
			return Event{}, fmt.Errorf("say whether the account is in India or the Philippines")
		}
		ev.Jurisdiction = in.Jurisdiction
		ev.Amount = in.Amount
	case KindVoid:
		target, ok := r.find(in.Target)
		switch {
		case !ok:
			return Event{}, fmt.Errorf("there is no entry %q to void", in.Target)
		case target.Kind == KindVoid:
			return Event{}, fmt.Errorf("a void cannot itself be voided; record the entry again instead")
		case voided[target.ID] != "":
			return Event{}, fmt.Errorf("entry %s is already voided", target.ID)
		case ev.Reason == "":
			return Event{}, fmt.Errorf("say why the entry was made in error; the reason is kept beside it")
		}
		ev.Target = target.ID
		ev.Cheque = target.Cheque
		ev.Date = today
	default:
		return Event{}, fmt.Errorf("%q is not something this register records", in.Kind)
	}

	ev.Seq = len(r.Events) + 1
	ev.ID = fmt.Sprintf("E%d", ev.Seq)
	ev.RecordedAt = now.UTC().Truncate(time.Second)
	if ev.Kind == KindCheque {
		ev.Cheque = ev.ID
	}
	r.Events = append(r.Events, ev)
	return ev, nil
}

// currentDetails replays the corrections of one cheque in the order they were
// recorded: the last correction written is the one that stands.
func (r *Register) currentDetails(id string) Details {
	voided := r.voided()
	var d Details
	for _, e := range r.Events {
		if e.Cheque == id && (e.Kind == KindCheque || e.Kind == KindCorrect) && voided[e.ID] == "" && e.Details != nil {
			d = *e.Details
		}
	}
	return d
}

func (r *Register) duplicateOf(d Details, self string, voided map[string]string) string {
	for _, e := range r.Events {
		if e.Kind != KindCheque || e.ID == self || voided[e.ID] != "" {
			continue
		}
		o := r.currentDetails(e.ID)
		if o.Direction == d.Direction && Key(o.ChequeNo) == Key(d.ChequeNo) && Key(o.Bank) == Key(d.Bank) {
			return fmt.Sprintf("%s, cheque %s on %s, %s, %s", e.ID, o.ChequeNo, o.Bank, o.Party, Format(o.Amount, o.Currency()))
		}
	}
	return ""
}

// sortedByDate is the order status entries are replayed in: by the day they
// happened, and by the order written only within one day. A bounce typed in a
// week late lands where it happened, not where it was typed.
func sortedByDate(events []Event) []Event {
	out := slices.Clone(events)
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.Before(out[j].Date)
		}
		return out[i].Seq < out[j].Seq
	})
	return out
}

// Check refuses a data file whose entries are out of sequence or refer to
// entries that are not there: a hand-edited or damaged file must not open as
// though it were whole.
func (r *Register) Check() error {
	ids := map[string]Kind{}
	for i, e := range r.Events {
		if e.Seq != i+1 || e.ID != fmt.Sprintf("E%d", i+1) {
			return fmt.Errorf("entry %d of the register is numbered %q: the file has been edited or damaged", i+1, e.ID)
		}
		switch {
		case e.Kind == KindCheque && (e.Details == nil || e.Cheque != e.ID):
			return fmt.Errorf("entry %s is a cheque with no details", e.ID)
		case e.Kind != KindCheque && e.Kind != KindBalance && e.Kind != KindVoid && ids[e.Cheque] != KindCheque:
			return fmt.Errorf("entry %s refers to cheque %q, which is not earlier in the file", e.ID, e.Cheque)
		case e.Kind == KindVoid && ids[e.Target] == "":
			return fmt.Errorf("entry %s voids %q, which is not earlier in the file", e.ID, e.Target)
		}
		ids[e.ID] = e.Kind
	}
	return nil
}
