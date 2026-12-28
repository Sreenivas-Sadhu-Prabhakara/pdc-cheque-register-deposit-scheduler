package pdc

import (
	"fmt"
	"slices"
	"sort"
)

// Jurisdiction decides which law a bounced cheque is read under and which
// currency it is in. It is stored on every cheque, so changing the default
// later does not reinterpret a cheque already on the register.
type Jurisdiction string

const (
	India       Jurisdiction = "IN"
	Philippines Jurisdiction = "PH"
)

func (j Jurisdiction) Valid() bool { return j == India || j == Philippines }

func (j Jurisdiction) Currency() Currency {
	if j == India {
		return INR
	}
	return PHP
}

// Params are the statutory and banking-practice figures the timelines and
// the deposit calendar are computed from. Every one is editable, because
// law moves; every one carries its source in Figures; and every one must be
// confirmed by the operator before an output stops saying DRAFT.
//
// A copy of Params is stored inside each bounce entry when it is recorded, so
// editing a figure later cannot silently rewrite the deadlines of a bounce
// that has already happened.
type Params struct {
	INNoticeDays       int    `json:"inNoticeDays"`
	INPayDays          int    `json:"inPayDays"`
	INComplaintMonths  int    `json:"inComplaintMonths"`
	INValidityMonths   int    `json:"inValidityMonths"`
	PHBestEvidenceDays int    `json:"phBestEvidenceDays"`
	PHStaleDays        int    `json:"phStaleDays"`
	PHPayBankingDays   int    `json:"phPayBankingDays"`
	PHHolidays         []Date `json:"phHolidays"`
	// Confirmed lists the figure keys the operator has checked against the
	// current rules. It lives with the settings, not in a bounce snapshot.
	Confirmed map[string]bool `json:"confirmed,omitempty"`
}

// Figure describes one entry of Params for the settings screen and the
// DRAFT stamp. Source is where the default was read; Checked says whether a
// second reader confirmed it on 22 December 2026 (see the README table).
type Figure struct {
	Key          string       `json:"key"`
	Jurisdiction Jurisdiction `json:"jurisdiction"`
	Label        string       `json:"label"`
	Unit         string       `json:"unit"`
	Default      int          `json:"default"`
	Rule         string       `json:"rule"`
	Source       string       `json:"source"`
	SourceNote   string       `json:"sourceNote"`
}

// HolidaysKey is the confirmation key for the Philippine bank-holiday list.
const HolidaysKey = "phHolidays"

// Figures is the one table of every figure the tool uses. Nothing else in the
// code holds a statutory number.
func Figures() []Figure {
	return []Figure{
		{"inNoticeDays", India, "Send the written demand notice within", "days of the bank's return memo", 30,
			"Negotiable Instruments Act, 1881, s.138 proviso (b)",
			"https://www.scconline.com/blog/?p=366851",
			"Read in a law publisher's guide; the official copy of the Act would not open. Confirmed by a second reader on 22 Dec 2026."},
		{"inPayDays", India, "Drawer may pay within", "days of receiving the notice", 15,
			"Negotiable Instruments Act, 1881, s.138 proviso (c)",
			"https://www.scconline.com/blog/?p=366851",
			"Read in a law publisher's guide. Confirmed by a second reader on 22 Dec 2026."},
		{"inComplaintMonths", India, "File the complaint within", "calendar month(s) after the drawer's days end", 1,
			"Negotiable Instruments Act, 1881, s.142(1)(b)",
			"https://www.scconline.com/blog/?p=366851",
			"A calendar month, not 30 days. Read in a law publisher's guide. Confirmed by a second reader on 22 Dec 2026."},
		{"inValidityMonths", India, "A cheque can be presented for", "months from its date", 3,
			"RBI circular DBOD.AML BC.No.47/14.01.001/2011-12 (4 Nov 2011): from 1 Apr 2012 banks do not pay a cheque presented more than three months after its date; s.138 proviso (a) takes the earlier of validity and six months",
			"https://www.rbi.org.in/Scripts/NotificationUser.aspx?Id=6805",
			"The 2011 circular, found by a search on 29 Dec 2026; whether a later RBI direction changed it was not checked. Check current rules."},
		{"phBestEvidenceDays", Philippines, "Present within, for the presumption of knowledge", "days from the cheque date", 90,
			"Batas Pambansa Blg. 22 (1979), s.2",
			"https://lawphil.net/statutes/bataspam/bp1979/bp_22_1979.html",
			"Not a deadline after which the law stops applying: presented later, the drawer's knowledge must be proved another way."},
		{"phStaleDays", Philippines, "Cheque goes stale at", "days from its date (banking practice)", 180,
			"Banking practice: more than six months",
			"https://lawphil.net/judjuris/juri2001/feb2001/gr_117857_2001.html",
			"A banking practice, not a figure in BP 22, stated in the corrected law check of 22 Dec 2026; this tool did not re-read the page that states it. Check with your bank."},
		{"phPayBankingDays", Philippines, "Drawer may pay within", "banking days of receiving the notice of dishonor", 5,
			"Batas Pambansa Blg. 22 (1979), s.2",
			"https://lawphil.net/statutes/bataspam/bp1979/bp_22_1979.html",
			"Counted from proven receipt of the written notice. Confirmed by a second reader on 22 Dec 2026."},
	}
}

// DefaultParams are the figures in Figures, none of them yet confirmed.
func DefaultParams() Params {
	p := Params{PHHolidays: []Date{}}
	for _, f := range Figures() {
		p.set(f.Key, f.Default)
	}
	return p
}

func (p Params) Get(key string) int {
	switch key {
	case "inNoticeDays":
		return p.INNoticeDays
	case "inPayDays":
		return p.INPayDays
	case "inComplaintMonths":
		return p.INComplaintMonths
	case "inValidityMonths":
		return p.INValidityMonths
	case "phBestEvidenceDays":
		return p.PHBestEvidenceDays
	case "phStaleDays":
		return p.PHStaleDays
	case "phPayBankingDays":
		return p.PHPayBankingDays
	}
	return 0
}

func (p *Params) set(key string, v int) {
	switch key {
	case "inNoticeDays":
		p.INNoticeDays = v
	case "inPayDays":
		p.INPayDays = v
	case "inComplaintMonths":
		p.INComplaintMonths = v
	case "inValidityMonths":
		p.INValidityMonths = v
	case "phBestEvidenceDays":
		p.PHBestEvidenceDays = v
	case "phStaleDays":
		p.PHStaleDays = v
	case "phPayBankingDays":
		p.PHPayBankingDays = v
	}
}

// Validate refuses figures no rule could have: a zero or negative period
// would compute a deadline in the past that looks authoritative.
func (p Params) Validate() error {
	for _, f := range Figures() {
		v := p.Get(f.Key)
		if v < 1 || v > 400 {
			return fmt.Errorf("%s: %d %s is not a figure this tool will compute with", f.Label, v, f.Unit)
		}
	}
	return nil
}

// Snapshot is the copy stored in a bounce entry: values and holidays only.
func (p Params) Snapshot() Params {
	out := p
	out.Confirmed = nil
	out.PHHolidays = slices.Clone(p.PHHolidays)
	return out
}

// Tidy sorts and de-duplicates the holiday list.
func (p Params) Tidy() Params {
	h := []Date{}
	for _, d := range p.PHHolidays {
		if !d.Zero() && !slices.ContainsFunc(h, d.Equal) {
			h = append(h, d)
		}
	}
	sort.Slice(h, func(i, j int) bool { return h[i].Before(h[j]) })
	p.PHHolidays = h
	return p
}

// Draft lists, for one jurisdiction, why an output computed from the snapshot
// s cannot be relied on yet: a figure the operator has not confirmed in the
// current settings, or a figure whose current value differs from the one the
// bounce was recorded with.
func Draft(s, current Params, j Jurisdiction) (unconfirmed, differ []string) {
	unconfirmed, differ = []string{}, []string{} // never null: the interface lists them
	for _, f := range Figures() {
		if f.Jurisdiction != j {
			continue
		}
		if !current.Confirmed[f.Key] {
			unconfirmed = append(unconfirmed, f.Label+" "+fmt.Sprint(s.Get(f.Key))+" "+f.Unit)
		}
		if s.Get(f.Key) != current.Get(f.Key) {
			differ = append(differ, fmt.Sprintf("%s: this bounce uses %d, your settings now say %d", f.Label, s.Get(f.Key), current.Get(f.Key)))
		}
	}
	if j == Philippines {
		if !current.Confirmed[HolidaysKey] {
			unconfirmed = append(unconfirmed, "the bank-holiday list")
		}
		if !slices.EqualFunc(s.PHHolidays, current.PHHolidays, Date.Equal) {
			differ = append(differ, "the bank-holiday list has changed since this bounce was recorded")
		}
	}
	return unconfirmed, differ
}
