package pdc

import (
	"fmt"
	"strings"
	"time"
)

// StepState is how one step of a bounce timeline stands on the as-of date.
type StepState string

const (
	StepDone    StepState = "done"
	StepPending StepState = "pending"
	StepSoon    StepState = "soon"
	StepMissed  StepState = "missed"
	StepInfo    StepState = "info"
	StepWarn    StepState = "warn"
)

// Step is one line of a timeline, with the rule it comes from.
type Step struct {
	Key   string    `json:"key"`
	Label string    `json:"label"`
	Date  Date      `json:"date"`
	Rule  string    `json:"rule"`
	State StepState `json:"state"`
	Note  string    `json:"note,omitempty"`
}

// Timeline is what follows one bounce, from your side of the cheque.
type Timeline struct {
	Cheque       string       `json:"cheque"`
	Bounce       string       `json:"bounce"`
	Jurisdiction Jurisdiction `json:"jurisdiction"`
	Role         string       `json:"role"` // payee or drawer
	Amount       string       `json:"amount"`
	Steps        []Step       `json:"steps"`
	Warnings     []string     `json:"warnings"`
	Unconfirmed  []string     `json:"unconfirmed"`
	Differ       []string     `json:"differ"`
	Draft        bool         `json:"draft"`
	Settled      bool         `json:"settled"`
	Next         string       `json:"next"`
	NextDate     Date         `json:"nextDate"`
	ParamsFrom   string       `json:"paramsFrom"`
}

func earliest(ns []Notice) Date {
	var out Date
	for _, n := range ns {
		if out.Zero() || n.Date.Before(out) {
			out = n.Date
		}
	}
	return out
}

// BuildTimeline pre-fills the notice timeline of one bounce. It computes with
// the figures stored in the bounce, and says so when the current settings
// differ or are not confirmed.
func BuildTimeline(v ChequeView, b Bounce, current Params, s Settings, asOf Date) Timeline {
	d, p := v.Details, b.Params
	t := Timeline{Cheque: v.ID, Bounce: b.EventID, Jurisdiction: d.Jurisdiction, Role: "payee",
		Amount: Format(d.Amount, v.Currency), Steps: []Step{}, Warnings: []string{}, ParamsFrom: b.ParamsFrom}
	if d.Direction == Issued {
		t.Role = "drawer"
	}
	t.Unconfirmed, t.Differ = Draft(p, current, d.Jurisdiction)
	t.Draft = len(t.Unconfirmed) > 0 || len(t.Differ) > 0
	var paidOn Date
	paidHow := "Paid in full"
	if b.PaidTotal >= d.Amount && len(b.Payments) > 0 {
		t.Settled, paidOn = true, b.Payments[len(b.Payments)-1].Date
	}
	if v.Status == StatusCleared {
		// Presented again after the bounce and honoured: nothing is owed on it.
		t.Settled, paidOn, paidHow = true, v.StatusDate, "Cleared when presented again"
	}
	deadline := func(due, done Date) StepState {
		switch {
		case !done.Zero() && done.After(due):
			return StepMissed
		case !done.Zero():
			return StepDone
		case t.Settled:
			return StepInfo
		case asOf.After(due):
			return StepMissed
		case asOf.DaysUntil(due) <= s.WarnDays:
			return StepSoon
		}
		return StepPending
	}
	add := func(st Step) { t.Steps = append(t.Steps, st) }
	sentOn, deliveredOn := earliest(b.Sent), earliest(b.Delivered)
	noticeDone := sentOn
	if noticeDone.Zero() {
		noticeDone = deliveredOn
	}

	memo := Step{Key: "memo", Label: "Returned unpaid (bank's return memo)", Date: b.Memo, State: StepDone,
		Rule: "The clock runs from the return memo date", Note: "Reason on the memo: " + orNone(b.Reason)}
	if t.Role == "drawer" {
		add(memo)
	}

	switch {
	case d.Jurisdiction == India && t.Role == "payee":
		valid := d.ChequeDate.AddMonths(p.INValidityMonths)
		pres := Step{Key: "presented", Label: "Presented within the cheque's validity", Date: b.Presented,
			Rule: fmt.Sprintf("NI Act s.138 proviso (a): within validity, taken here as %d months from the cheque date (to %s); check current rules", p.INValidityMonths, valid), State: StepDone}
		if b.Presented.After(valid) {
			pres.State = StepWarn
			pres.Note = fmt.Sprintf("Presented on %s, after the validity ended on %s. Section 138 needs presentation within validity: take advice before spending on a notice.", b.Presented, valid)
			t.Warnings = append(t.Warnings, pres.Note)
		}
		if b.Presented.Before(d.ChequeDate) {
			pres.State = StepWarn
			pres.Note = fmt.Sprintf("Presented on %s, before the date on the cheque (%s). It may have been returned for that reason rather than for want of funds: check the reason on the memo and take advice.", b.Presented, d.ChequeDate)
			t.Warnings = append(t.Warnings, pres.Note)
		}
		add(pres)
		add(memo)

		noticeBy := b.Memo.AddDays(p.INNoticeDays)
		add(Step{Key: "notice", Label: "Send the written demand notice by", Date: noticeBy, State: deadline(noticeBy, noticeDone),
			Rule: fmt.Sprintf("NI Act s.138 proviso (b): within %d days of the bank's information, counted here from the memo date, the earliest reading", p.INNoticeDays),
			Note: fmt.Sprintf("Demand exactly the cheque amount, %s. Registered Post merged into Speed Post on 1 September 2025: send by Speed Post, ask for delivery to the addressee only and an acknowledgement, and record the tracking number and the proof of delivery here.", t.Amount)})

		service, basis := deliveredOn, "the recorded proof of delivery"
		if service.Zero() && !sentOn.Zero() {
			service, basis = sentOn, "the day it was sent, because no delivery is recorded yet. That is the earliest the drawer can have received it, so the real dates can only be later"
		}
		if service.Zero() {
			add(Step{Key: "pay", Label: "Drawer's time to pay", State: StepPending,
				Rule: fmt.Sprintf("NI Act s.138 proviso (c): %d days from the drawer's receipt of the notice", p.INPayDays),
				Note: "Starts when the drawer receives your notice. Record the sending and the delivery to see the dates."})
			break
		}
		payBy := service.AddDays(p.INPayDays)
		// Counted from the sending, every date here is the earliest possible:
		// safe for a "by" date, but too early for the day a complaint may be filed.
		early := deliveredOn.Zero()
		payState, unpaid := StepPending, ""
		switch {
		case t.Settled:
			payState = StepDone
		case asOf.After(payBy) && early:
			payState = StepWarn
			unpaid = "No payment recorded, and no delivery either: the drawer's days may not have ended yet."
		case asOf.After(payBy):
			payState = StepInfo
			unpaid = "Ended with no payment recorded."
		case asOf.DaysUntil(payBy) <= s.WarnDays:
			payState = StepSoon
		}
		add(Step{Key: "pay", Label: "Drawer's time to pay ends", Date: payBy, State: payState,
			Rule: fmt.Sprintf("NI Act s.138 proviso (c): %d days from receipt of the notice, counted from %s", p.INPayDays, basis), Note: unpaid})
		if t.Settled {
			add(Step{Key: "paid", Label: paidHow, Date: paidOn, State: StepDone, Rule: "Recorded payment or clearance"})
			break
		}
		coa := payBy.AddDays(1)
		cause := Step{Key: "cause", Label: "Complaint can be filed from", Date: coa, State: StepInfo,
			Rule: "The day after the drawer's days end unpaid"}
		if early {
			cause.State = StepWarn
			cause.Note = fmt.Sprintf("Counted from the day the notice was sent, because no delivery is recorded. The drawer received it that day at the earliest, so the real date may be later than %s: record the delivery before filing. A complaint filed before the drawer's %d days end is filed too early.", coa, p.INPayDays)
			t.Warnings = append(t.Warnings, cause.Note)
		}
		add(cause)
		fileBy := payBy.AddMonths(p.INComplaintMonths)
		add(Step{Key: "complaint", Label: "File the complaint by", Date: fileBy, State: deadline(fileBy, Date{}),
			Rule: fmt.Sprintf("NI Act s.142(1)(b): within %d calendar month(s) after the drawer's days end, not 30 days", p.INComplaintMonths),
			Note: "Since the Supreme Court's 2025 directions (Sanjabij Tari v. Kishore S. Borcar) the complaint carries a case synopsis, and summons may go by e-mail and WhatsApp: note the drawer's e-mail and WhatsApp number. Track the filing in the Section 138 case tracker; this register does not."})
		if fileBy.Weekday() == time.Sunday {
			t.Warnings = append(t.Warnings, fmt.Sprintf("%s is a Sunday. Do not count on an extra day: file before it.", fileBy))
		}

	case d.Jurisdiction == India: // your own cheque bounced
		add(Step{Key: "notice", Label: "The payee can send a demand notice until about", Date: b.Memo.AddDays(p.INNoticeDays), State: StepInfo,
			Rule: fmt.Sprintf("NI Act s.138 proviso (b): %d days from the payee's information from the bank", p.INNoticeDays)})
		if deliveredOn.Zero() {
			add(Step{Key: "pay", Label: "Your time to pay", State: StepPending,
				Rule: fmt.Sprintf("NI Act s.138 proviso (c): %d days from the day you receive the notice", p.INPayDays),
				Note: "Record the day the payee's notice reaches you. Paying the cheque amount within those days avoids the offence."})
			break
		}
		payBy := deliveredOn.AddDays(p.INPayDays)
		add(Step{Key: "pay", Label: "Pay the cheque amount by", Date: payBy, State: deadline(payBy, paidOn),
			Rule: fmt.Sprintf("NI Act s.138 proviso (c): %d days from receiving the notice on %s", p.INPayDays, deliveredOn),
			Note: fmt.Sprintf("Pay %s, the cheque amount, and keep proof of the payment.", t.Amount)})

	case t.Role == "payee": // Philippines
		bestBy, stale := d.ChequeDate.AddDays(p.PHBestEvidenceDays), d.ChequeDate.AddDays(p.PHStaleDays)
		pres := Step{Key: "presented", Label: fmt.Sprintf("Presented by day %d (best evidence date)", p.PHBestEvidenceDays), Date: b.Presented, State: StepDone,
			Rule: fmt.Sprintf("BP 22 s.2: presented within %d days of its date (by %s), the drawer is presumed to have known the account was short", p.PHBestEvidenceDays, bestBy)}
		if b.Presented.After(bestBy) {
			pres.State = StepWarn
			pres.Note = fmt.Sprintf("Presented on %s, after day %d (%s). The presumption of knowledge is not available, so the drawer's knowledge must be proved another way. This does not by itself end a BP 22 case.", b.Presented, p.PHBestEvidenceDays, bestBy)
		}
		if b.Presented.After(stale) {
			pres.State = StepWarn
			pres.Note += fmt.Sprintf(" It was also presented after day %d (%s), when by banking practice a cheque is stale.", p.PHStaleDays, stale)
		}
		add(pres)
		add(memo)

		attempts := Step{Key: "notice", Label: "Serve a written notice of dishonor", Date: sentOn, State: StepPending,
			Rule: "Carlos v. People, G.R. No. 277047 (2026), as reported: personal service first, then registered mail or verified e-mail or chat, each with a sworn statement of service",
			Note: "A text message or e-mail from the bank is not the notice. Serve your own written notice and log every attempt."}
		if !deliveredOn.Zero() {
			attempts.State = StepDone
		}
		add(attempts)
		personalFrom := Date{}
		for _, n := range b.Sent {
			if n.Mode == "personal" && (personalFrom.Zero() || n.Date.Before(personalFrom)) {
				personalFrom = n.Date
			}
		}
		for _, n := range b.Sent {
			if n.Mode != "personal" && (personalFrom.Zero() || n.Date.Before(personalFrom)) {
				t.Warnings = append(t.Warnings, fmt.Sprintf("The %s attempt of %s has no personal-service attempt on or before it. As reported, the 2026 ruling has personal service tried first.", n.Mode, n.Date))
			}
			if !n.Sworn {
				t.Warnings = append(t.Warnings, fmt.Sprintf("The %s attempt of %s has no sworn statement of service recorded. Execute one for each attempt.", n.Mode, n.Date))
			}
		}
		if deliveredOn.Zero() {
			add(Step{Key: "pay", Label: "Drawer's banking days to pay", State: StepPending,
				Rule: fmt.Sprintf("BP 22 s.2: %d banking days from proven receipt of the notice", p.PHPayBankingDays),
				Note: "Starts on proven receipt. Record the date the drawer received the notice."})
			break
		}
		payBy := deliveredOn.AddBankingDays(p.PHPayBankingDays, p.PHHolidays)
		payState, unpaid := StepPending, ""
		switch {
		case t.Settled:
			payState = StepDone
		case asOf.After(payBy):
			payState = StepInfo
			unpaid = "Ended with no payment recorded."
		case asOf.DaysUntil(payBy) <= s.WarnDays:
			payState = StepSoon
		}
		add(Step{Key: "pay", Label: "Drawer's banking days end", Date: payBy, State: payState,
			Rule: fmt.Sprintf("BP 22 s.2: %d banking days from receipt on %s", p.PHPayBankingDays, deliveredOn),
			Note: strings.TrimSpace(unpaid + " " + holidayNote(deliveredOn, payBy, p.PHHolidays))})
		if t.Settled {
			add(Step{Key: "paid", Label: paidHow, Date: paidOn, State: StepDone, Rule: "Recorded payment or clearance"})
			break
		}
		add(Step{Key: "after", Label: "Unpaid from", Date: payBy.AddDays(1), State: StepInfo,
			Rule: "BP 22 s.2: failure to pay within the banking days is prima facie evidence of knowledge, if the cheque was presented within the 90 days",
			Note: "This tool computes no filing deadline for BP 22. Take the hand-off sheet to your lawyer."})

	default: // Philippines, your own cheque bounced
		if deliveredOn.Zero() {
			add(Step{Key: "pay", Label: "Your banking days to pay", State: StepPending,
				Rule: fmt.Sprintf("BP 22 s.2: %d banking days from receiving the notice of dishonor", p.PHPayBankingDays),
				Note: "Record the day a written notice of dishonor reaches you. Paying in full, or arranging payment, within those days removes the presumption of knowledge."})
			break
		}
		payBy := deliveredOn.AddBankingDays(p.PHPayBankingDays, p.PHHolidays)
		add(Step{Key: "pay", Label: "Pay or arrange payment by", Date: payBy, State: deadline(payBy, paidOn),
			Rule: fmt.Sprintf("BP 22 s.2: %d banking days from receiving the notice on %s", p.PHPayBankingDays, deliveredOn),
			Note: holidayNote(deliveredOn, payBy, p.PHHolidays)})
	}

	for _, st := range t.Steps {
		if st.State == StepMissed {
			t.Warnings = append(t.Warnings, fmt.Sprintf("%s %s has passed. Take advice now.", st.Label, st.Date))
		}
		if (st.State == StepPending || st.State == StepSoon) && t.Next == "" {
			t.Next, t.NextDate = st.Label, st.Date
		}
	}
	if t.Settled {
		t.Next = "Nothing: " + strings.ToLower(paidHow) + " on " + paidOn.String()
	}
	return t
}

func orNone(s string) string {
	if s == "" {
		return "not recorded"
	}
	return s
}

func holidayNote(from, to Date, holidays []Date) string {
	var in []string
	for _, h := range holidays {
		if h.After(from) && !h.After(to) {
			in = append(in, h.String())
		}
	}
	listed := "none of your listed holidays fall in it"
	if len(in) > 0 {
		listed = "skipped your listed holidays " + strings.Join(in, ", ")
	}
	return "Saturdays and Sundays skipped; " + listed + ". Only holidays in your list are skipped: a holiday you have not listed makes the real date later."
}

// Sheet is the hand-off to an advocate or lawyer: the facts the case needs,
// in the order a case file wants them.
type Sheet struct {
	Title    string      `json:"title"`
	Draft    bool        `json:"draft"`
	DraftWhy []string    `json:"draftWhy"`
	Rows     [][2]string `json:"rows"`
	Steps    []Step      `json:"steps"`
	Warnings []string    `json:"warnings"`
	Notes    []string    `json:"notes"`
}

// Handoff builds the hand-off sheet for a bounce.
func Handoff(v ChequeView, b Bounce, t Timeline, s Settings) Sheet {
	d := v.Details
	law := "Negotiable Instruments Act, 1881, section 138"
	if d.Jurisdiction == Philippines {
		law = "Batas Pambansa Blg. 22"
	}
	sh := Sheet{Title: "Dishonoured cheque hand-off: " + law, Draft: t.Draft, DraftWhy: append(append([]string{}, t.Unconfirmed...), t.Differ...), Steps: t.Steps, Warnings: t.Warnings}
	you := s.Business
	if you == "" {
		you = "not recorded: add your business name under Figures & data"
	}
	payee, drawer := you, d.Party
	if d.Direction == Issued {
		payee, drawer = d.Party, you
	}
	row := func(k, v string) { sh.Rows = append(sh.Rows, [2]string{k, v}) }
	row("Register reference", v.ID+" / bounce "+b.EventID)
	row("Payee", payee)
	row("Drawer", drawer)
	row("Cheque number", d.ChequeNo)
	row("Amount", t.Amount)
	row("Drawn on (bank, branch)", strings.TrimSuffix(d.Bank+", "+d.Branch, ", "))
	row("Cheque date", d.ChequeDate.Pretty())
	row("Presented on", b.Presented.Pretty())
	if d.Direction == Received {
		row("Presented through your account", orNone(v.DepositAccount()))
	}
	row("Return memo date", b.Memo.Pretty())
	row("Reason on the memo", orNone(b.Reason))
	for i, n := range b.Sent {
		val := n.Date.Pretty() + " by " + n.Mode
		if n.Tracking != "" {
			val += ", tracking " + n.Tracking
		}
		if d.Jurisdiction == Philippines {
			val += map[bool]string{true: ", sworn statement of service made", false: ", no sworn statement recorded"}[n.Sworn]
		}
		row(fmt.Sprintf("Notice attempt %d", i+1), val)
	}
	for i, n := range b.Delivered {
		row(fmt.Sprintf("Notice received by the drawer (%d)", i+1), n.Date.Pretty()+map[bool]string{true: ", proof: " + n.Proof, false: ""}[n.Proof != ""])
	}
	for _, pay := range b.Payments {
		row("Paid after the bounce", pay.Date.Pretty()+", "+Format(pay.Amount, v.Currency))
	}
	if len(v.Corrections) > 0 {
		row("Corrections on the register", fmt.Sprint(len(v.Corrections))+" (see the register for each, beside the original)")
	}
	if d.Jurisdiction == India {
		sh.Notes = append(sh.Notes,
			"For the case itself use the Section 138 case tracker (Open MSME, cheque-bounce-s-138-case): https://sreenivas-sadhu-prabhakara.github.io/cheque-bounce-s-138-case/ . It does not import this sheet: type these facts into it.",
			"Keep the original cheque, the return memo, the notice, the Speed Post receipt and tracking record, and the proof of delivery together.")
	} else {
		sh.Notes = append(sh.Notes,
			"Bring the original cheque, the bank's return slip, each notice of dishonor with its sworn statement of service, and the proof the drawer received it.",
			"A text or e-mail from the bank is not the notice of dishonor.")
	}
	sh.Notes = append(sh.Notes, "Prepared from your own entries by the PDC & Cheque Register. It is not legal advice; check every date with your advocate or lawyer.")
	return sh
}
